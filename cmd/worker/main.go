// Comando worker: spedisce le mail accodate in mail_outbox dai database degli
// istituti (internal/outbox), come services/mailOutboxScheduler.js della 1.x,
// ed esegue per ogni istituto attivo i job periodici (jobs.go: promemoria,
// check-in mancati, prestiti, lista d'attesa, retention) e i backup
// pianificati (backups.go), senza duplicare le regole del core.
//
// Composizione: configurazione (config.LoadWorker, LoadJobs, LoadTenantURL,
// LoadBackup) → pool del registro cadenza_platform (senza migrazioni: le
// applica il core) → gestore dei pool dei tenant con le credenziali
// dall'archivio dei segreti → backup, job e worker della coda.
//
// Variabili d'ambiente principali (elenco completo in internal/config/worker.go):
//
//	PLATFORM_DATABASE_URL, TENANT_DSN_TEMPLATE   registro e database degli istituti (obbligatorie)
//	SETTINGS_ENCRYPTION_KEY                      chiave delle password SMTP in mail_settings (obbligatoria in produzione)
//	SMTP_HOST, SMTP_PORT, SMTP_SECURE, SMTP_USER, SMTP_PASS, SMTP_FROM   ripiego SMTP per gli istituti senza mail_settings
//	MAIL_OUTBOX_TICK, MAIL_OUTBOX_BATCH_SIZE, MAIL_OUTBOX_CLAIM_TTL, MAIL_OUTBOX_MAX_BACKOFF,
//	MAIL_OUTBOX_RETENTION_DAYS, MAIL_OUTBOX_PRUNE_EVERY, MAIL_WORKER_CONCURRENCY,
//	WORKER_REGISTRY_REFRESH, SMTP_TIMEOUT, TENANT_DB_*, CADENZA_ENV, LOG_LEVEL
//	JOBS_ENABLED, JOBS_REMINDER_TICK, JOBS_RETENTION_HOUR, JOBS_RETENTION_MINUTE, JOBS_POLL,
//	JOBS_LEASE_TTL, JOBS_CONCURRENCY, CHECKIN_EARLY_MINUTES, GHOST_GRACE_MINUTES,
//	WAITLIST_CLAIM_MINUTES, GDPR_AUDIT_LOG_RETENTION_DAYS, AUDIT_ARCHIVE_DIR,
//	AUDIT_ARCHIVE_HMAC_KEY                       job periodici (internal/config/jobs.go)
//	TENANT_BASE_DOMAIN, TENANT_PUBLIC_SCHEME, TENANT_PUBLIC_PORT   origine degli istituti nei link delle mail
//	BACKUP_DIR, BACKUP_WORKER_ENABLED, BACKUP_*, PG_DUMP_PATH       backup pianificati (internal/config/backup.go)
//
// Connessioni: TENANT_DB_MAX_CONNS deve coprire MAIL_WORKER_CONCURRENCY +
// 2×JOBS_CONCURRENCY (ogni job in corso tiene la sua connessione e il
// rinnovo del turno, ogni LeaseTTL/3, ne prende un'altra) più
// BACKUP_CONCURRENCY per le letture dei backup (pg_dump usa una connessione
// sua, fuori dal pool): con i default 4 + 2×2 + 1 = 9 ≤ 16.
//
// Arresto ordinato su SIGTERM: l'invio in corso si conclude e viene
// registrato, le righe prelevate e non tentate tornano disponibili, poi si
// chiudono i pool.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"sync"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/config"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/outbox"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/platform"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/service"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// closeTimeout è il tempo concesso alla chiusura dei pool.
const closeTimeout = 10 * time.Second

func main() {
	service.Main("worker", func(ctx context.Context, log *slog.Logger) error {
		cfg, err := config.LoadWorker(os.Getenv)
		if err != nil {
			return err
		}
		return run(ctx, cfg, log)
	})
}

func run(ctx context.Context, cfg config.Worker, log *slog.Logger) error {
	log.Info("configurazione", "config", cfg.String())
	jobsCfg, err := config.LoadJobs(os.Getenv)
	if err != nil {
		return err
	}
	tu, err := config.LoadTenantURL(os.Getenv)
	if err != nil {
		return err
	}

	pcfg, err := pgxpool.ParseConfig(cfg.PlatformDatabaseURL)
	if err != nil {
		return errors.New("PLATFORM_DATABASE_URL non valida") // il dettaglio può contenere la password
	}
	pcfg.MaxConns = cfg.PlatformMaxConns
	ppool, err := pgxpool.NewWithConfig(ctx, pcfg)
	if err != nil {
		return fmt.Errorf("pool del registro: %w", err)
	}
	defer ppool.Close()
	pingCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	err = ppool.Ping(pingCtx)
	cancel()
	if err != nil {
		return fmt.Errorf("registro irraggiungibile: %w", err)
	}
	repo := platform.NewRepository(ppool)

	secrets, err := config.NewDSNTemplateStore(cfg.TenantDSNTemplate)
	if err != nil {
		return err
	}
	tp := cfg.TenantPools
	pools, err := platform.NewPoolManager(platform.NewPgxOpener(tenantDSN(repo, secrets), platform.PgxPoolSettings{
		MaxConns:        int32(tp.MaxConnsPerTenant),
		MaxConnIdleTime: tp.ConnIdleTime,
		MaxConnLifetime: tp.ConnMaxLifetime,
	}), platform.PoolConfig{
		MaxConns:          tp.MaxConns,
		MaxConnsPerTenant: tp.MaxConnsPerTenant,
		AcquireTimeout:    tp.AcquireTimeout,
		IdleTimeout:       tp.IdleTimeout,
	})
	if err != nil {
		return err
	}
	defer func() {
		cctx, cancel := context.WithTimeout(context.Background(), closeTimeout)
		defer cancel()
		if err := pools.Close(cctx); err != nil {
			log.Warn("chiusura pool dei tenant", "err", err)
		}
	}()

	// Backup pianificati per istituto: si fermano (e si attendono) prima
	// della chiusura dei pool.
	stopBackups, err := startBackups(ctx, os.Getenv, log, repo, secrets, pools)
	if err != nil {
		return err
	}
	defer stopBackups()

	// Job periodici: girano accanto al worker delle mail e lo spegnimento ne
	// attende la fine prima di chiudere i pool.
	var wg sync.WaitGroup
	defer wg.Wait()
	jctx, cancelJobs := context.WithCancel(ctx)
	defer cancelJobs() // prima di wg.Wait, anche se il worker delle mail esce con errore
	if jobsCfg.Enabled {
		log.Info("job periodici", "config", jobsCfg.String())
		sched, err := NewJobsScheduler(JobsWiring{
			Jobs:            jobsCfg,
			TenantURL:       tu,
			SMTP:            &cfg.SMTP,
			Registry:        repo,
			Pools:           pools,
			RegistryRefresh: cfg.Outbox.RegistryRefresh,
			Logger:          log.With("component", "jobs"),
		})
		if err != nil {
			return err
		}
		wg.Go(func() {
			if err := sched.Run(jctx); err != nil && !errors.Is(err, context.Canceled) {
				log.Error("job periodici terminati", "err", err)
			}
		})
	} else {
		log.Info("job periodici disabilitati (JOBS_ENABLED=false)")
	}

	key, err := outbox.DeriveKey(cfg.SettingsEncryptionKey)
	if err != nil {
		return fmt.Errorf("chiave delle impostazioni: %w", err)
	}
	w, err := outbox.New(outbox.Options{
		Tenants: registryTenants{repo},
		Conns:   poolConns{pools},
		Sender:  outbox.GoMailSender{Timeout: cfg.Outbox.SMTPTimeout},
		Outbox:  cfg.Outbox,
		SMTPEnv: &cfg.SMTP,
		Key:     key,
		Logger:  log,
	})
	if err != nil {
		return err
	}
	return w.Run(ctx)
}

// tenantDSN risolve la DSN di un istituto dal registro, come nel core.
func tenantDSN(repo *platform.Repository, secrets config.SecretStore) platform.DSNFunc {
	return func(ctx context.Context, id uuid.UUID) (string, error) {
		inst, err := repo.Get(ctx, id)
		if err != nil {
			return "", fmt.Errorf("istituto %s: %w", id, err)
		}
		if !inst.Status.Serviceable() {
			return "", fmt.Errorf("istituto %s in stato %s: database non servibile", id, inst.Status)
		}
		return secrets.TenantDSN(ctx, inst.DBSecretRef, inst.DBName)
	}
}

// lister è la parte del registro usata da registryTenants.
type lister interface {
	List(ctx context.Context, opt platform.ListOptions) ([]platform.Institute, error)
}

// registryTenants elenca gli istituti attivi del registro, a pagine.
type registryTenants struct{ repo lister }

const listPage = 1000

func (r registryTenants) ActiveTenants(ctx context.Context) ([]uuid.UUID, error) {
	var ids []uuid.UUID
	after := ""
	for {
		page, err := r.repo.List(ctx, platform.ListOptions{Status: platform.StatusActive, AfterSlug: after, Limit: listPage})
		if err != nil {
			return nil, err
		}
		for _, inst := range page {
			ids = append(ids, inst.ID)
		}
		if len(page) < listPage {
			return ids, nil
		}
		after = page[len(page)-1].Slug
	}
}

// poolConns presta le connessioni dal gestore dei pool dei tenant.
type poolConns struct {
	pools *platform.PoolManager[*pgxpool.Conn]
}

func (p poolConns) Acquire(ctx context.Context, id uuid.UUID) (tenantdb.DBTX, func(), error) {
	l, err := p.pools.Acquire(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	return l.Conn(), l.Release, nil
}
