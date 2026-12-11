// Comando control-plane: console SaaS (admin.cadenza.it): registro istituti, piani, provisioning, stato delle migrazioni. Ha credenziali proprie e nessun accesso ordinario ai dati personali dei tenant.
//
// Espone le API di internal/api/controlapi (elenco e creazione degli
// istituti con provisioning automatico, stato, sospensione e riattivazione,
// moduli, abbandono), protette dal token degli operatori. Nessuna interfaccia
// web per ora.
//
// Variabili (vedi internal/config.LoadControlPlane):
//
//	CONTROL_PLANE_TOKEN              obbligatoria, almeno 32 caratteri
//	PLATFORM_DATABASE_URL            obbligatoria: registro cadenza_platform
//	PROVISIONING_ADMIN_DATABASE_URL  DSN di manutenzione con CREATEROLE/CREATEDB
//	                                 (obbligatoria in produzione; altrimenti il
//	                                 registro sul database "postgres")
//	TENANT_DSN_TEMPLATE              modello della DSN dei tenant con {db}
//	TENANT_BASE_DOMAIN               dominio degli istituti (default localhost
//	                                 fuori produzione)
//	CONTROL_PLANE_ADDR               default :3102
//	PROVISIONING_LEASE_TTL           default 2m
//	PLATFORM_DB_MAX_CONNS, TENANT_SECRET_STORE, CADENZA_ENV, LOG_LEVEL
package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/controlapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/config"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/platform"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/provisioning"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/service"
)

// drainTimeout è il tempo concesso ai provisioning in corso alla chiusura;
// poi vengono annullati e si riprendono con un nuovo tentativo.
const drainTimeout = 30 * time.Second

func main() {
	service.Main("control-plane", func(ctx context.Context, log *slog.Logger) error {
		return run(ctx, log, os.Getenv, nil)
	})
}

// run avvia il control-plane; ready, se non nil, riceve l'indirizzo in ascolto.
func run(ctx context.Context, log *slog.Logger, getenv func(string) string, ready chan<- string) error {
	cfg, err := config.LoadControlPlane(getenv)
	if err != nil {
		return err
	}
	log.Info("configurazione", "config", cfg.String())

	pcfg, err := pgxpool.ParseConfig(cfg.PlatformDatabaseURL)
	if err != nil {
		return fmt.Errorf("control-plane: DSN del registro non valida")
	}
	pcfg.MaxConns = cfg.PlatformMaxConns
	ppool, err := pgxpool.NewWithConfig(ctx, pcfg)
	if err != nil {
		return fmt.Errorf("control-plane: pool del registro: %w", err)
	}
	defer ppool.Close()
	v, err := platform.Migrate(ctx, ppool, log)
	if err != nil {
		return err
	}
	log.Info("registro migrato", "versione", v)

	acfg, err := cfg.AdminPoolConfig()
	if err != nil {
		return err
	}
	acfg.MaxConns = 4
	apool, err := pgxpool.NewWithConfig(ctx, acfg)
	if err != nil {
		return fmt.Errorf("control-plane: pool di manutenzione: %w", err)
	}
	defer apool.Close()

	creds, err := provisioning.NewDSNTemplateCredentials(cfg.TenantDSNTemplate)
	if err != nil {
		return err
	}
	repo := platform.NewRepository(ppool)
	runner := &provisioning.Runner{Admin: apool, Registry: repo, Credentials: creds, Log: log}
	svc := provisioning.New(repo, runner, provisioning.Options{LeaseTTL: cfg.LeaseTTL, Log: log})
	defer func() {
		dctx, cancel := context.WithTimeout(context.Background(), drainTimeout)
		defer cancel()
		if err := svc.Close(dctx); err != nil {
			log.Warn("provisioning interrotti alla chiusura: riprenderli con /provision", "err", err)
		}
	}()

	h, err := controlapi.New(controlapi.Deps{Service: svc, Token: cfg.Token, Domain: cfg.BaseDomain, Log: log})
	if err != nil {
		return err
	}
	return service.ServeHTTP(ctx, log, cfg.Addr, h, ready)
}
