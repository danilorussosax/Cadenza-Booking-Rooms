package opsapi

// Sezioni backups e schedulers dello snapshot per l'installazione
// self-hosted (CADENZA_MODE=selfhost): un solo istituto che possiede il
// server, quindi il worker che fa i backup e i job pianificati è suo e lo
// stato si mostra come nella 1.x. In SaaS cmd/core non le monta (vedi il
// commento del pacchetto).

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"uuid"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/backup"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/jsonx"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/tenancy"
)

// Backups è la sezione backups (gatherBackups della 1.x).
type Backups struct {
	Count              int          `json:"count"`
	LastBackup         *LastBackup  `json:"lastBackup"`
	LastBackupAgeHours *float64     `json:"lastBackupAgeHours"`
	TotalSizeBytes     int64        `json:"totalSizeBytes"`
	Dir                string       `json:"dir"`
	Verify             *BackupCheck `json:"verify"`
}

// LastBackup è il backup più recente della cartella dell'istituto.
type LastBackup struct {
	File      string `json:"file"`
	SizeBytes int64  `json:"sizeBytes"`
	CreatedAt string `json:"createdAt"`
}

// BackupCheck è la verifica d'integrità (verify della 1.x). Nella 2.0 la
// verifica segue ogni backup pianificato: abilitata se lo è il backup
// automatico, ultima verifica = fine dell'ultimo backup pianificato,
// prossima = prossimo backup.
type BackupCheck struct {
	Enabled    bool    `json:"enabled"`
	LastTickAt *string `json:"lastTickAt"`
	LastOk     *bool   `json:"lastOk"`
	LastReason *string `json:"lastReason"`
	NextTickAt *string `json:"nextTickAt"`
}

// Scheduler è una voce degli scheduler interni (getStatus() dei job della
// 1.x).
type Scheduler struct {
	Name       string      `json:"name"`
	Enabled    bool        `json:"enabled"`
	Running    bool        `json:"running"`
	IntervalMs int64       `json:"intervalMs"`
	LastTickAt *jsonx.Time `json:"lastTickAt"`
	LastError  *string     `json:"lastError"`
	NextTickAt *jsonx.Time `json:"nextTickAt"`
}

// schedulerError è una voce il cui stato non si è potuto leggere.
type schedulerError struct {
	Name    string `json:"name"`
	Enabled bool   `json:"enabled"`
	Error   string `json:"error"`
}

// workerJob è un job pianificato del worker (cmd/worker/jobs.go) con
// l'intervallo nominale: per reminder è JOBS_REMINDER_TICK, che il core
// non legge, quindi si ricava dal turno quando si può (vedi interval).
type workerJob struct {
	name     string
	interval time.Duration
	daily    bool
}

// workerJobs sono i job del worker nell'ordine della 1.x.
var workerJobs = []workerJob{
	{name: "reminder", interval: 5 * time.Minute},
	{name: "retention", interval: 24 * time.Hour, daily: true},
}

const (
	leasePrefix = "worker:"
	day         = 24 * time.Hour
	// msgJobError è lastError di un job la cui ultima esecuzione è finita
	// con errore: il turno conserva solo l'esito, il dettaglio è nel log.
	msgJobError = "Ultima esecuzione terminata con errore (dettagli nel log del worker)"
)

// backupTenant è l'istituto del contesto per il servizio dei backup.
func backupTenant(ctx context.Context) (backup.Tenant, error) {
	t, ok := tenancy.FromContext(ctx)
	if !ok {
		return backup.Tenant{}, errors.New("opsapi: nessun istituto nel contesto")
	}
	id, err := uuid.Parse(t.ID())
	if err != nil {
		return backup.Tenant{}, fmt.Errorf("opsapi: id istituto %q: %w", t.ID(), err)
	}
	return backup.Tenant{ID: id, Loc: t.TimeZone()}, nil
}

// SelfHostBackups è Deps.Backups per il self-hosted: i backup della
// cartella dell'istituto e l'esito dell'ultimo backup pianificato (file
// .stato.json del worker), dalla stessa fonte di GET /api/admin/backups e
// scheduler-status.
func SelfHostBackups(svc *backup.Service, now func() time.Time) func(ctx context.Context, db tenantdb.DBTX) any {
	if now == nil {
		now = time.Now
	}
	return func(ctx context.Context, db tenantdb.DBTX) any {
		t, err := backupTenant(ctx)
		if err != nil {
			return sectionError{Error: shortMsg(err)}
		}
		dir := svc.Dir(t)
		items, err := backup.List(dir, t.Loc)
		if err != nil {
			return sectionError{Error: shortMsg(err)}
		}
		out := Backups{Count: len(items), Dir: dir}
		for _, it := range items {
			out.TotalSizeBytes += it.SizeBytes
		}
		if len(items) > 0 {
			last := items[0]
			out.LastBackup = &LastBackup{File: last.File, SizeBytes: last.SizeBytes, CreatedAt: last.CreatedAt}
			if created, err := time.Parse(time.RFC3339Nano, last.CreatedAt); err == nil {
				age := jsRound(float64(now().Sub(created).Milliseconds())/3_600_000*10) / 10
				out.LastBackupAgeHours = &age
			}
		}
		if st, err := svc.Status(ctx, db, t); err == nil {
			v := &BackupCheck{Enabled: st.Enabled, NextTickAt: st.NextRunAt}
			if lr := st.LastRun; lr != nil && lr.Verify != nil {
				finished, ok := lr.FinishedAt, lr.Verify.OK
				v.LastTickAt, v.LastOk = &finished, &ok
				if r := lr.Verify.Reason; r != "" {
					v.LastReason = &r
				}
			}
			out.Verify = v
		}
		return out
	}
}

// SelfHostSchedulers è Deps.Schedulers per il self-hosted: i job del
// worker dai turni in scheduler_leases del database dell'istituto, più il
// backup pianificato (adaptBackupStatus della 1.x).
func SelfHostSchedulers(svc *backup.Service, now func() time.Time) func(ctx context.Context, db tenantdb.DBTX) []any {
	if now == nil {
		now = time.Now
	}
	return func(ctx context.Context, db tenantdb.DBTX) []any {
		out := []any{}
		leases, err := tenantdb.New(db).OpsSchedulerLeases(ctx)
		if err != nil {
			for _, j := range workerJobs {
				out = append(out, schedulerError{Name: j.name, Error: shortMsg(err)})
			}
		} else {
			byName := map[string]tenantdb.SchedulerLease{}
			for _, l := range leases {
				byName[strings.TrimPrefix(l.Name, leasePrefix)] = l
			}
			for _, j := range workerJobs {
				l, ok := byName[j.name]
				out = append(out, leaseScheduler(j, l, ok, now()))
			}
		}
		out = append(out, backupScheduler(ctx, svc, db))
		return out
	}
}

// leaseScheduler traduce il turno di un job. Riga assente: il worker non
// ha mai preso in carico il job (spento o mai avviato). Riga libera
// ("holderId" vuoto): "leaseUntil" è la prossima esecuzione. Riga presa e
// non scaduta: job in corso.
func leaseScheduler(j workerJob, l tenantdb.SchedulerLease, ok bool, now time.Time) Scheduler {
	s := Scheduler{Name: j.name, Enabled: ok, IntervalMs: j.interval.Milliseconds()}
	if !ok {
		return s
	}
	s.LastTickAt = jsonx.TimePtr(l.AcquiredAt)
	free := l.HolderId == ""
	if free {
		s.NextTickAt = jsonx.TimePtr(l.LeaseUntil)
		if iv := interval(j, l); iv > 0 {
			s.IntervalMs = iv.Milliseconds()
		}
	} else {
		s.Running = l.LeaseUntil != nil && l.LeaseUntil.After(now)
	}
	if l.LastReleaseReason != nil && *l.LastReleaseReason == "error" {
		msg := msgJobError
		s.LastError = &msg
	}
	return s
}

// interval ricava l'intervallo di un job a intervallo fisso da un turno
// rilasciato normalmente: la prossima esecuzione è l'inizio della
// precedente più l'intervallo (cmd/worker Every.Next). 0 se non si può.
func interval(j workerJob, l tenantdb.SchedulerLease) time.Duration {
	if j.daily || l.AcquiredAt == nil || l.LeaseUntil == nil || l.LastReleaseReason == nil ||
		(*l.LastReleaseReason != "done" && *l.LastReleaseReason != "error") {
		return 0
	}
	d := l.LeaseUntil.Sub(*l.AcquiredAt).Round(time.Second)
	if d <= 0 || d > day {
		return 0
	}
	return d
}

// backupScheduler è la voce del backup pianificato (adaptBackupStatus
// della 1.x).
func backupScheduler(ctx context.Context, svc *backup.Service, db tenantdb.DBTX) any {
	t, err := backupTenant(ctx)
	if err != nil {
		return schedulerError{Name: "backup", Error: shortMsg(err)}
	}
	st, err := svc.Status(ctx, db, t)
	if err != nil {
		return schedulerError{Name: "backup", Error: shortMsg(err)}
	}
	s := Scheduler{Name: "backup", Enabled: st.Enabled, Running: st.InProgress, IntervalMs: day.Milliseconds()}
	if st.NextRunAt != nil {
		if next, err := time.Parse(time.RFC3339Nano, *st.NextRunAt); err == nil {
			s.NextTickAt = jsonx.TimePtr(&next)
		}
	}
	if lr := st.LastRun; lr != nil {
		if fin, err := time.Parse(time.RFC3339Nano, lr.FinishedAt); err == nil {
			s.LastTickAt = jsonx.TimePtr(&fin)
		}
		if lr.Status == "error" {
			e := lr.Error
			s.LastError = &e
		}
	}
	return s
}
