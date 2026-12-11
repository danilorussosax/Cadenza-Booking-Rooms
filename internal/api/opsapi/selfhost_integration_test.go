package opsapi_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
	"uuid"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit/confronto"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/opsapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/backup"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/config"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/testpg"
)

// leaseSeed sono i turni del worker: reminder rilasciato (inizio 23:55,
// prossimo 00:00 → intervallo 5 min), retention finita con errore, e una
// riga della 1.x (leaderElection) che non è del worker.
const leaseSeed = `INSERT INTO scheduler_leases (name, "holderId", "acquiredAt", "renewedAt", "leaseUntil", "lastReleaseReason") VALUES
  ('worker:reminder', '', '2026-01-01T23:55:00Z', '2026-01-01T23:55:02Z', '2026-01-02T00:00:00Z', 'done'),
  ('worker:retention', '', '2026-01-01T02:00:00Z', '2026-01-01T02:00:05Z', '2026-01-02T02:00:00Z', 'error'),
  ('leader', 'pm2-0', now(), now(), now(), NULL);`

// newBackupService è il servizio dei backup su una cartella temporanea.
func newBackupService(t *testing.T) *backup.Service {
	t.Helper()
	cfg, err := config.LoadBackup(func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	cfg.Dir = t.TempDir()
	return &backup.Service{Config: cfg, Now: func() time.Time { return now }}
}

// backupService ha due archivi e lo stato dell'ultimo backup pianificato
// (verificato).
func backupService(t *testing.T) *backup.Service {
	t.Helper()
	svc := newBackupService(t)
	dir := svc.Dir(backup.Tenant{ID: uuid.MustParse(testpg.EntitledTenantID)})
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for name, size := range map[string]int{"backup-2026-01-01-0230.tar.gz": 2048, "backup-2025-12-31-0230.tar.gz": 1024} {
		if err := os.WriteFile(filepath.Join(dir, name), make([]byte, size), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := backup.WriteState(dir, backup.State{LastRun: &backup.LastRun{
		Status: "ok", File: "backup-2026-01-01-0230.tar.gz", SizeBytes: 2048, DurationMs: 900,
		FinishedAt: "2026-01-01T01:30:05.000Z", Verify: &backup.Report{OK: true, Checks: []backup.Check{}},
	}}); err != nil {
		t.Fatal(err)
	}
	return svc
}

func selfHostDeps(svc *backup.Service) opsapi.Deps {
	clock := func() time.Time { return now }
	return opsapi.Deps{
		Now: clock, StartedAt: now.Add(-90 * time.Second),
		Host: func(context.Context) opsapi.HostStats {
			return opsapi.HostStats{Hostname: "conservatorio", MemTotal: 4 << 30, MemFree: 1 << 30, UptimeSec: 3600,
				Disk: &opsapi.DiskStats{Total: 100 << 30, Avail: 60 << 30}}
		},
		Backups:    opsapi.SelfHostBackups(svc, clock),
		Schedulers: opsapi.SelfHostSchedulers(svc, clock),
	}
}

func jsonOf(v any) string { b, _ := json.Marshal(v); return string(b) }

// TestIntegrazioneSnapshotSelfHost: in self-hosted lo snapshot mostra la
// macchina, i backup della cartella dell'istituto e i turni del worker
// nella forma della 1.x.
func TestIntegrazioneSnapshotSelfHost(t *testing.T) {
	env := newEnv(t, selfHostDeps(backupService(t)), confronto.SeedUsers+leaseSeed)
	snap := env.JSON(t, "GET", "/api/admin/ops/snapshot", "admin", nil, 200)

	vps := snap["vps"].(map[string]any)
	if vps["hostname"] != "conservatorio" || vps["uptimeSec"].(float64) != 3600 || vps["disk"] == nil ||
		jsonOf(vps["memory"]) != `{"freeBytes":1073741824,"totalBytes":4294967296,"usedBytes":3221225472,"usedPercent":75}` {
		t.Errorf("vps: %v", vps)
	}

	bk := snap["backups"].(map[string]any)
	dir, _ := bk["dir"].(string)
	delete(bk, "dir")
	if got := jsonOf(bk); got != `{"count":2,"lastBackup":{"createdAt":"2026-01-01T01:30:00.000Z","file":"backup-2026-01-01-0230.tar.gz","sizeBytes":2048},"lastBackupAgeHours":22.5,"totalSizeBytes":3072,"verify":{"enabled":true,"lastOk":true,"lastReason":null,"lastTickAt":"2026-01-01T01:30:05.000Z","nextTickAt":"2026-01-02T01:30:00.000Z"}}` {
		t.Errorf("backups: %s", got)
	}
	if filepath.Base(dir) != testpg.EntitledTenantID {
		t.Errorf("cartella: %s", dir)
	}

	want := `[{"enabled":true,"intervalMs":300000,"lastError":null,"lastTickAt":"2026-01-01T23:55:00.000Z","name":"reminder","nextTickAt":"2026-01-02T00:00:00.000Z","running":false},` +
		`{"enabled":true,"intervalMs":86400000,"lastError":"Ultima esecuzione terminata con errore (dettagli nel log del worker)","lastTickAt":"2026-01-01T02:00:00.000Z","name":"retention","nextTickAt":"2026-01-02T02:00:00.000Z","running":false},` +
		`{"enabled":true,"intervalMs":86400000,"lastError":null,"lastTickAt":"2026-01-01T01:30:05.000Z","name":"backup","nextTickAt":"2026-01-02T01:30:00.000Z","running":false}]`
	if got := jsonOf(snap["schedulers"]); got != want {
		t.Errorf("schedulers:\n%s\natteso\n%s", got, want)
	}
}

// TestIntegrazioneSnapshotSelfHostVuoto: istituto appena installato,
// nessun backup e worker mai partito.
func TestIntegrazioneSnapshotSelfHostVuoto(t *testing.T) {
	env := newEnv(t, selfHostDeps(newBackupService(t)), confronto.SeedUsers)
	snap := env.JSON(t, "GET", "/api/admin/ops/snapshot", "admin", nil, 200)
	bk := snap["backups"].(map[string]any)
	delete(bk, "dir")
	if got := jsonOf(bk); got != `{"count":0,"lastBackup":null,"lastBackupAgeHours":null,"totalSizeBytes":0,"verify":{"enabled":true,"lastOk":null,"lastReason":null,"lastTickAt":null,"nextTickAt":"2026-01-02T01:30:00.000Z"}}` {
		t.Errorf("backups: %s", got)
	}
	s := snap["schedulers"].([]any)
	if len(s) != 3 || jsonOf(s[0]) != `{"enabled":false,"intervalMs":300000,"lastError":null,"lastTickAt":null,"name":"reminder","nextTickAt":null,"running":false}` {
		t.Errorf("schedulers: %s", jsonOf(s))
	}
}
