// Comando processor: elaborazioni lunghe e periodiche sui file, separate
// dal core. Oggi esegue l'export Excel di continuità operativa di tutti gli
// istituti attivi (services/excelExportScheduler.js della 1.x), che scrive
// <EXCEL_EXPORT_DIR>/<id istituto>/cadenza-prenotazioni.xlsx ogni
// EXCEL_EXPORT_TICK_MIN minuti.
//
// Gli import di file (Monte Ore, corsi, Isidata/ESSE3) restano nel core:
// nella 1.x rispondono in modo sincrono e il frontend aspetta l'esito nella
// stessa richiesta (internal/api/importapi).
//
// Composizione: configurazione (config.LoadProcessor) → pool del registro
// cadenza_platform (senza migrazioni: le applica il core) → gestore dei pool
// dei tenant → job dell'export (internal/importer.ExportJob).
//
// Variabili d'ambiente (elenco completo in internal/config/processor.go):
//
//	PLATFORM_DATABASE_URL, TENANT_DSN_TEMPLATE   registro e database degli istituti (obbligatorie)
//	EXCEL_EXPORT_ENABLED, EXCEL_EXPORT_DIR, EXCEL_EXPORT_TICK_MIN, EXCEL_EXPORT_LOOKAHEAD_DAYS
//	PROCESSOR_CONCURRENCY, PROCESSOR_REGISTRY_REFRESH, TENANT_DB_*, CADENZA_ENV, LOG_LEVEL
//
// Arresto ordinato su SIGTERM: l'export in corso termina (o si annulla con
// il contesto), poi si chiudono i pool.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/config"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/importer"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/platform"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/service"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/tenancy"
)

// closeTimeout è il tempo concesso alla chiusura dei pool.
const closeTimeout = 10 * time.Second

// initialDelay è l'attesa prima del primo export (30 s nella 1.x).
const initialDelay = 30 * time.Second

func main() {
	service.Main("processor", func(ctx context.Context, log *slog.Logger) error {
		cfg, err := config.LoadProcessor(os.Getenv)
		if err != nil {
			return err
		}
		return run(ctx, cfg, log)
	})
}

func run(ctx context.Context, cfg config.Processor, log *slog.Logger) error {
	log.Info("configurazione", "config", cfg.String())
	if !cfg.ExcelExport.Enabled {
		log.Info("export Excel disabilitato (EXCEL_EXPORT_ENABLED=false): nessun job attivo")
		<-ctx.Done()
		return nil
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

	job := &importer.ExportJob{
		Exporter:     &importer.Exporter{Config: cfg.ExcelExport, Logger: log},
		Tenants:      activeTenants(repo),
		Acquire:      acquire(pools),
		Concurrency:  cfg.Concurrency,
		InitialDelay: initialDelay,
	}
	return job.Run(ctx)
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

// lister è la parte del registro usata da activeTenants.
type lister interface {
	List(ctx context.Context, opt platform.ListOptions) ([]platform.Institute, error)
}

const listPage = 1000

// activeTenants elenca gli istituti attivi del registro, a pagine, con il
// loro fuso (Europe/Rome se assente o non valido).
func activeTenants(repo lister) func(ctx context.Context) ([]importer.ExportTenant, error) {
	return func(ctx context.Context) ([]importer.ExportTenant, error) {
		var out []importer.ExportTenant
		after := ""
		for {
			page, err := repo.List(ctx, platform.ListOptions{Status: platform.StatusActive, AfterSlug: after, Limit: listPage})
			if err != nil {
				return nil, err
			}
			for _, inst := range page {
				out = append(out, importer.ExportTenant{ID: inst.ID.String(), Location: location(inst.Timezone)})
			}
			if len(page) < listPage {
				return out, nil
			}
			after = page[len(page)-1].Slug
		}
	}
}

func location(tz string) *time.Location {
	if tz != "" {
		if l, err := time.LoadLocation(tz); err == nil {
			return l
		}
	}
	l, err := time.LoadLocation(tenancy.DefaultTimeZone)
	if err != nil {
		return time.UTC
	}
	return l
}

// acquire presta una connessione dal gestore dei pool dei tenant.
func acquire(pools *platform.PoolManager[*pgxpool.Conn]) func(ctx context.Context, tenant string) (tenantdb.DBTX, func(), error) {
	return func(ctx context.Context, tenant string) (tenantdb.DBTX, func(), error) {
		id, err := uuid.Parse(tenant)
		if err != nil {
			return nil, nil, err
		}
		l, err := pools.Acquire(ctx, id)
		if err != nil {
			return nil, nil, err
		}
		return l.Conn(), l.Release, nil
	}
}
