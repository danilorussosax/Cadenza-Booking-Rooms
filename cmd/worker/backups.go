package main

// Job dei backup pianificati per istituto (internal/backup.Scheduler): ogni
// BACKUP_WORKER_TICK guarda gli istituti attivi e fa il backup di quelli il
// cui orario (backup_settings dell'istituto, nel suo fuso) è arrivato, con
// rotazione e verifica d'integrità. Variabili: BACKUP_* e PG_DUMP_PATH
// (internal/config/backup.go); BACKUP_WORKER_ENABLED=false lo spegne.
//
// Si collega in run (main.go), dopo pools e prima di w.Run:
//
//	stopBackups, err := startBackups(ctx, os.Getenv, log, repo, secrets, pools)
//	if err != nil {
//		return err
//	}
//	defer stopBackups()

import (
	"context"
	"fmt"
	"log/slog"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/backup"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/config"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/platform"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// startBackups avvia il job in una goroutine; stop lo ferma e ne attende la
// fine (un dump in corso si interrompe con il contesto).
func startBackups(ctx context.Context, getenv func(string) string, log *slog.Logger,
	repo *platform.Repository, secrets config.SecretStore, pools *platform.PoolManager[*pgxpool.Conn],
) (stop func(), err error) {
	cfg, err := config.LoadBackup(getenv)
	if err != nil {
		return nil, err
	}
	log = log.With("job", "backup")
	if !cfg.WorkerEnabled {
		log.Info("backup pianificati disabilitati (BACKUP_WORKER_ENABLED=false)")
		return func() {}, nil
	}
	log.Info("backup pianificati", "config", cfg.String())
	s := newBackupScheduler(cfg, log, repo, tenantDSN(repo, secrets), poolAcquire(pools))
	jctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = s.Run(jctx)
	}()
	return func() { cancel(); <-done }, nil
}

// newBackupScheduler compone il job.
func newBackupScheduler(cfg config.Backup, log *slog.Logger, repo lister, dsn platform.DSNFunc,
	acquire func(ctx context.Context, id uuid.UUID) (tenantdb.DBTX, func(), error),
) *backup.Scheduler {
	svc := &backup.Service{Config: cfg, Log: log, DSN: backup.DSNFunc(dsn)}
	return &backup.Scheduler{
		Service: svc, Tenants: activeTenantsTZ(repo, log), Acquire: acquire,
		Concurrency: cfg.Concurrency, Tick: cfg.Tick, CatchUp: cfg.CatchUp, Log: log,
	}
}

// activeTenantsTZ elenca gli istituti attivi con il loro fuso.
func activeTenantsTZ(repo lister, log *slog.Logger) func(ctx context.Context) ([]backup.Tenant, error) {
	return func(ctx context.Context) ([]backup.Tenant, error) {
		var out []backup.Tenant
		after := ""
		for {
			page, err := repo.List(ctx, platform.ListOptions{Status: platform.StatusActive, AfterSlug: after, Limit: listPage})
			if err != nil {
				return nil, err
			}
			for _, inst := range page {
				loc, err := time.LoadLocation(inst.Timezone)
				if err != nil {
					log.WarnContext(ctx, "backup: fuso dell'istituto non valido, uso UTC", "istituto", inst.ID, "fuso", inst.Timezone)
					loc = time.UTC
				}
				out = append(out, backup.Tenant{ID: inst.ID, Loc: loc})
			}
			if len(page) < listPage {
				return out, nil
			}
			after = page[len(page)-1].Slug
		}
	}
}

// poolAcquire presta connessioni dal gestore dei pool dei tenant.
func poolAcquire(pools *platform.PoolManager[*pgxpool.Conn]) func(ctx context.Context, id uuid.UUID) (tenantdb.DBTX, func(), error) {
	return func(ctx context.Context, id uuid.UUID) (tenantdb.DBTX, func(), error) {
		l, err := pools.Acquire(ctx, id)
		if err != nil {
			return nil, nil, fmt.Errorf("istituto %s: %w", id, err)
		}
		return l.Conn(), l.Release, nil
	}
}
