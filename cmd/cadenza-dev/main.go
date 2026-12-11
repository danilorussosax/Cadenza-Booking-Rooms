// Comando cadenza-dev: strumenti di sviluppo per il backend Go. Non va mai
// eseguito contro la produzione.
//
//	cadenza-dev bootstrap [-slug e2e] [-admin-url DSN]
//
// bootstrap è idempotente: crea o migra il registro, registra l'istituto
// attivo <slug>.<TENANT_BASE_DOMAIN>, crea e migra il suo database e carica
// il seed equivalente a e2e/fixtures/seed-e2e.js. Vedi README.md.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/config"
)

func main() {
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx, os.Args[1:], os.Getenv, log)
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, "cadenza-dev:", err)
		os.Exit(1)
	}
}

const usage = `uso: cadenza-dev <comando> [opzioni]

comandi:
  bootstrap   crea o aggiorna registro, istituto di sviluppo e seed E2E`

func run(ctx context.Context, args []string, getenv func(string) string, log *slog.Logger) error {
	if len(args) == 0 {
		return errors.New(usage)
	}
	switch args[0] {
	case "bootstrap":
		return runBootstrap(ctx, args[1:], getenv, log)
	case "-h", "-help", "--help", "help":
		fmt.Println(usage)
		return nil
	default:
		return fmt.Errorf("comando sconosciuto %q\n%s", args[0], usage)
	}
}

func runBootstrap(ctx context.Context, args []string, getenv func(string) string, log *slog.Logger) error {
	fs := flag.NewFlagSet("bootstrap", flag.ContinueOnError)
	slug := fs.String("slug", "", "slug dell'istituto di sviluppo (default e2e; con CADENZA_MODE=selfhost quello di INSTITUTE_SLUG)")
	adminURL := fs.String("admin-url", getenv("BOOTSTRAP_ADMIN_DATABASE_URL"),
		"DSN di manutenzione del server, per CREATE DATABASE (default: PLATFORM_DATABASE_URL sul database postgres)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg, err := config.Load(getenv)
	if err != nil {
		return err
	}
	if cfg.Production() {
		return errors.New("bootstrap rifiutato con CADENZA_ENV=production: è un comando di sviluppo")
	}
	if cfg.SecretStore != config.SecretStoreDSNTemplate {
		return fmt.Errorf("bootstrap supporta solo TENANT_SECRET_STORE=%s", config.SecretStoreDSNTemplate)
	}
	secrets, err := config.NewDSNTemplateStore(cfg.TenantDSNTemplate)
	if err != nil {
		return err
	}
	res, err := bootstrap(ctx, bootstrapOptions{
		PlatformURL: cfg.PlatformDatabaseURL,
		AdminURL:    *adminURL,
		Domain:      cfg.BaseDomain,
		Slug:        devSlug(*slug, cfg),
		Secrets:     secrets,
		BcryptCost:  cfg.BcryptCost,
		Log:         log,
	})
	if err != nil {
		return err
	}
	log.Info("bootstrap completato", "host", res.Host, "istituto", res.InstituteID,
		"database", res.DBName, "schema_version", res.SchemaVersion)
	return nil
}

// devSlug sceglie lo slug: quello indicato, altrimenti e2e; in modalità
// selfhost l'unico istituto (INSTITUTE_SLUG), così il seed E2E si carica
// sull'istituto creato da «cadenza setup» (CI dell'immagine Docker).
func devSlug(flagSlug string, cfg config.Core) string {
	switch {
	case flagSlug != "":
		return flagSlug
	case cfg.Mode == config.ModeSelfHost:
		return cfg.SelfHost.Slug
	default:
		return "e2e"
	}
}
