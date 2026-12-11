package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"path/filepath"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/config"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/platform"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/selfhost"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/storage"
)

// runImport1x esegue «cadenza import-1x <backup.tar.gz> [-uploads <dir>]»
// e, con restore, «cadenza restore <backup>»: lo stesso ripristino offline,
// con un backup della 2.0 che può essere anche solo il nome di un file della
// cartella dei backup dell'istituto. Le opzioni possono stare prima o dopo
// il file.
func runImport1x(ctx context.Context, args []string, getenv func(string) string, out io.Writer, log *slog.Logger, restore bool) error {
	name := "import-1x"
	if restore {
		name = "restore"
	}
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(out)
	uploads := fs.String("uploads", "", "cartella uploads/ della 1.x (default: i file caricati contenuti nel backup)")
	verifica := fs.Bool("verifica", false, "controlla soltanto il backup, senza toccare il database")
	senzaSnapshot := fs.Bool("senza-snapshot", false, "non salvare uno snapshot del database attuale prima di sostituirlo")
	var files []string
	for {
		if err := fs.Parse(args); err != nil {
			return err
		}
		if fs.NArg() == 0 {
			break
		}
		files = append(files, fs.Arg(0))
		args = fs.Args()[1:]
	}
	if len(files) != 1 {
		return fmt.Errorf("uso: cadenza %s <backup.tar.gz> [-uploads <cartella>] [-verifica] [-senza-snapshot]", name)
	}
	var archive, file string
	if restore && !strings.ContainsRune(files[0], '/') {
		file = files[0] // backup-YYYY-MM-DD-HHmm.tar.gz nella cartella dell'istituto
	} else {
		abs, err := filepath.Abs(files[0])
		if err != nil {
			return err
		}
		archive = abs
	}

	mode, err := config.LoadMode(getenv)
	if err != nil {
		return err
	}
	if mode != config.ModeSelfHost {
		return fmt.Errorf("%s è un comando della modalità selfhost; in saas: control-plane ripristina", name)
	}
	sh, err := config.LoadSelfHost(getenv)
	if err != nil {
		return err
	}
	rcfg, err := config.LoadBackupRestore(getenv)
	if err != nil {
		return err
	}
	pool, err := pgxpool.New(ctx, rcfg.PlatformDatabaseURL)
	if err != nil {
		return errors.New("PLATFORM_DATABASE_URL non valida") // il dettaglio può contenere la password
	}
	defer pool.Close()
	secrets, err := config.NewDSNTemplateStore(rcfg.TenantDSNTemplate)
	if err != nil {
		return err
	}
	uploadsDir := getenv("UPLOADS_DIR")
	if uploadsDir == "" {
		uploadsDir = "uploads"
	}
	files2, err := storage.NewFS(uploadsDir)
	if err != nil {
		return err
	}

	res, err := selfhost.Import1x(ctx, selfhost.Import1xOptions{
		Archive: archive, File: file, UploadsDir: *uploads, NoSnapshot: *senzaSnapshot, DryRun: *verifica,
		Repo: platform.NewRepository(pool), Secrets: secrets, SelfHost: sh, Restore: rcfg, Files: files2, Log: log,
	})
	if err != nil {
		return err
	}
	r := res.Restore
	if r.DryRun {
		fmt.Fprintf(out, "backup valido: %s (creato %s, versione %s)\n", r.Archive, r.Manifest.CreatedAt, r.Manifest.AppVersion)
		fmt.Fprintln(out, r.UploadsSummary())
		return nil
	}
	fmt.Fprintf(out, "ripristino completato da %s (backup del %s, versione %s)\n", r.Archive, r.Manifest.CreatedAt, r.Manifest.AppVersion)
	if r.Snapshot != "" {
		fmt.Fprintf(out, "snapshot del database precedente: %s\n", r.Snapshot)
	}
	fmt.Fprintf(out, "versione dello schema: %d; istituto riattivato: %t\n", r.SchemaVersion, r.Reactivated)
	switch res.UploadsFrom {
	case "":
		fmt.Fprintln(out, "file caricati: nessuno nel backup, quelli attuali restano (si copiano con -uploads <cartella>)")
	case "archivio":
		fmt.Fprintln(out, r.UploadsSummary())
	default:
		fmt.Fprintf(out, "file caricati copiati (%s): %d (scartati: %d)\n", res.UploadsFrom, res.Uploads, res.Skipped)
	}
	if !restore {
		fmt.Fprintln(out, "Da ora valgono gli utenti e le password della 1.x.")
	}
	return nil
}
