package main

// Comando di ripristino offline del backup di un istituto:
//
//	control-plane ripristina -istituto <uuid|slug> -file backup-YYYY-MM-DD-HHmm.tar.gz
//	control-plane ripristina -istituto <uuid|slug> -archivio /percorso/backup.tar.gz -consenti-esterni [-schema-1x]
//
// Opzioni: -verifica (controlla soltanto l'archivio), -senza-snapshot,
// -consenti-esterni (archivi caricati da un admin o esterni: contenuto non
// prodotto da Cadenza), -schema-1x (dump della 1.x senza goose_db_version).
//
// Passi (backup.Restorer): sospende l'istituto nel registro, attende
// RESTORE_DRAIN che core e worker smettano di servirlo, chiude le
// connessioni residue, salva uno snapshot del database attuale in
// <BACKUP_DIR>/<id>/snapshots/, carica il dump in una sola transazione,
// sostituisce i file caricati (<UPLOADS_DIR>/<id>/) con quelli dell'archivio
// se ne contiene, applica le migrazioni e riattiva l'istituto. Se fallisce
// dopo la sospensione l'istituto resta sospeso.
//
// Variabili: PLATFORM_DATABASE_URL, TENANT_DSN_TEMPLATE, BACKUP_DIR, UPLOADS_DIR,
// PSQL_PATH, PG_DUMP_PATH, BACKUP_TIMEOUT, RESTORE_DRAIN (internal/config,
// LoadBackupRestore), LOG_LEVEL.
//
// Il sottocomando si intercetta in init, prima di main, così main.go (il
// server HTTP della console) resta com'è; quando la console avrà più
// comandi, il dispatch andrà in main.

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"uuid"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/backup"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/config"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/platform"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/service"
)

func init() {
	if len(os.Args) > 1 && os.Args[1] == "ripristina" {
		log := service.NewLogger("control-plane")
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		err := runRipristina(ctx, os.Args[2:], os.Getenv, os.Stdout, log)
		stop()
		if err != nil {
			fmt.Fprintln(os.Stderr, "control-plane ripristina:", err)
			os.Exit(1)
		}
		os.Exit(0)
	}
}

// runRipristina esegue il comando con gli argomenti dopo "ripristina".
func runRipristina(ctx context.Context, args []string, getenv func(string) string, out io.Writer, log *slog.Logger) error {
	fs := flag.NewFlagSet("ripristina", flag.ContinueOnError)
	fs.SetOutput(out)
	istituto := fs.String("istituto", "", "istituto: id (uuid) o slug")
	file := fs.String("file", "", "backup nella cartella dell'istituto (backup-YYYY-MM-DD-HHmm.tar.gz)")
	archivio := fs.String("archivio", "", "percorso di un archivio esterno (per esempio un backup della 1.x)")
	esterni := fs.Bool("consenti-esterni", false, "accetta archivi caricati da un admin o esterni (contenuto non prodotto da Cadenza)")
	schema1x := fs.Bool("schema-1x", false, "dump della 1.x senza goose_db_version: registra la migrazione 00001 come applicata")
	senzaSnapshot := fs.Bool("senza-snapshot", false, "non salvare lo snapshot del database attuale")
	verifica := fs.Bool("verifica", false, "controlla soltanto l'archivio, senza toccare nulla")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *istituto == "" || (*file == "") == (*archivio == "") {
		return errors.New("servono -istituto e uno fra -file e -archivio")
	}
	cfg, err := config.LoadBackupRestore(getenv)
	if err != nil {
		return err
	}
	pool, err := pgxpool.New(ctx, cfg.PlatformDatabaseURL)
	if err != nil {
		return errors.New("PLATFORM_DATABASE_URL non valida") // il dettaglio può contenere la password
	}
	defer pool.Close()
	repo := platform.NewRepository(pool)
	inst, err := findInstitute(ctx, repo, *istituto)
	if err != nil {
		return err
	}
	secrets, err := config.NewDSNTemplateStore(cfg.TenantDSNTemplate)
	if err != nil {
		return err
	}
	svc := &backup.Service{Config: cfg.Backup, Log: log, DSN: func(ctx context.Context, id uuid.UUID) (string, error) {
		i, err := repo.Get(ctx, id)
		if err != nil {
			return "", err
		}
		return secrets.TenantDSN(ctx, i.DBSecretRef, i.DBName)
	}}
	r := &backup.Restorer{Service: svc, Registry: repo, Secrets: secrets, Drain: cfg.Drain, Log: log}
	res, err := r.Restore(ctx, backup.RestoreOptions{
		Institute: inst.ID, File: *file, Archive: *archivio, AllowUploaded: *esterni,
		Schema1x: *schema1x, NoSnapshot: *senzaSnapshot, DryRun: *verifica,
	})
	if err != nil {
		return err
	}
	if res.DryRun {
		fmt.Fprintf(out, "archivio valido: %s (creato %s, versione %s)\n", res.Archive, res.Manifest.CreatedAt, res.Manifest.AppVersion)
		fmt.Fprintln(out, res.UploadsSummary())
		return nil
	}
	fmt.Fprintf(out, "ripristino completato: istituto %s (%s) da %s\n", inst.Slug, inst.ID, res.Archive)
	if res.Snapshot != "" {
		fmt.Fprintf(out, "snapshot precedente: %s\n", res.Snapshot)
	}
	fmt.Fprintf(out, "versione dello schema: %d; connessioni chiuse: %d; riattivato: %t\n", res.SchemaVersion, res.Terminated, res.Reactivated)
	fmt.Fprintln(out, res.UploadsSummary())
	return nil
}

// findInstitute cerca l'istituto per id o per slug.
func findInstitute(ctx context.Context, repo *platform.Repository, key string) (platform.Institute, error) {
	if id, err := uuid.Parse(key); err == nil {
		return repo.Get(ctx, id)
	}
	after := ""
	for {
		page, err := repo.List(ctx, platform.ListOptions{AfterSlug: after, Limit: 1000})
		if err != nil {
			return platform.Institute{}, err
		}
		for _, inst := range page {
			if inst.Slug == key {
				return inst, nil
			}
		}
		if len(page) < 1000 {
			return platform.Institute{}, fmt.Errorf("istituto %q: %w", key, platform.ErrNotFound)
		}
		after = page[len(page)-1].Slug
	}
}
