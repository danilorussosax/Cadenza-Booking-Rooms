package main

import (
	"context"
	"log/slog"
	"net/url"
	"os"
	"testing"
	"time"
	"uuid"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/backup"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/config"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/platform"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/testpg"
)

// tzLister è un registro con istituti dal fuso dato.
type tzLister struct{ insts []platform.Institute }

func (f tzLister) List(_ context.Context, opt platform.ListOptions) ([]platform.Institute, error) {
	var out []platform.Institute
	for _, i := range f.insts {
		if i.Slug > opt.AfterSlug && len(out) < opt.Limit {
			out = append(out, i)
		}
	}
	return out, nil
}

func TestBackupTenantsFuso(t *testing.T) {
	a, b := uuid.NewV4(), uuid.NewV4()
	f := tzLister{[]platform.Institute{{ID: a, Slug: "a", Timezone: "Europe/Rome"}, {ID: b, Slug: "b", Timezone: "Marte/Olimpo"}}}
	got, err := activeTenantsTZ(f, slog.Default())(context.Background())
	if err != nil || len(got) != 2 || got[0].Loc.String() != "Europe/Rome" || got[1].Loc != time.UTC {
		t.Fatalf("istituti %+v %v", got, err)
	}
}

func TestStartBackupsConfig(t *testing.T) {
	stop, err := startBackups(context.Background(), func(k string) string {
		if k == "BACKUP_WORKER_ENABLED" {
			return "false"
		}
		return ""
	}, slog.Default(), nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	stop()
	if _, err := startBackups(context.Background(), func(k string) string {
		if k == "BACKUP_CONCURRENCY" {
			return "0"
		}
		return ""
	}, slog.Default(), nil, nil, nil); err == nil {
		t.Fatal("configurazione non valida accettata")
	}
}

// TestIntegrazioneBackupWorker: il job composto dal worker fa il backup
// dell'istituto all'orario e scrive lo stato letto dal core.
func TestIntegrazioneBackupWorker(t *testing.T) {
	pool := testpg.TenantDB(t)
	u, err := url.Parse(os.Getenv(testpg.EnvURL))
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + pool.Config().ConnConfig.Database
	id := uuid.NewV4()
	cfg, err := config.LoadBackup(func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	cfg.Dir = t.TempDir()
	cfg.UploadsDir = t.TempDir()
	// Orario dell'istituto: un minuto fa, nel suo fuso.
	loc, _ := time.LoadLocation("America/New_York")
	now := time.Now().In(loc).Add(-time.Minute)
	if _, err := pool.Exec(context.Background(), `INSERT INTO backup_settings (id, "autoEnabled", "scheduledHour", "scheduledMinute", "createdAt", "updatedAt") VALUES (1, true, $1, $2, now(), now())`,
		now.Hour(), now.Minute()); err != nil {
		t.Fatal(err)
	}
	s := newBackupScheduler(cfg, slog.Default(), tzLister{[]platform.Institute{{ID: id, Slug: "ny", Timezone: "America/New_York"}}},
		func(context.Context, uuid.UUID) (string, error) { return u.String(), nil },
		func(ctx context.Context, _ uuid.UUID) (tenantdb.DBTX, func(), error) {
			c, err := pool.Acquire(ctx)
			if err != nil {
				return nil, nil, err
			}
			return c, c.Release, nil
		})
	n, err := s.RunOnce(context.Background())
	if err != nil || n != 1 {
		t.Fatalf("giro: %d %v", n, err)
	}
	dir, _ := backup.TenantDir(cfg.Dir, id.String())
	st, err := backup.ReadState(dir)
	if err != nil || st.LastRun == nil || st.LastRun.Status != "ok" || st.LastRun.File != backup.FileName(time.Now(), loc) && st.LastRun.File != backup.FileName(time.Now().Add(-time.Minute), loc) {
		t.Fatalf("stato %+v %v", st.LastRun, err)
	}
}
