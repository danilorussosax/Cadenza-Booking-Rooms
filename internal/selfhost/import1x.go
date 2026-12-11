package selfhost

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"strings"
	"uuid"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/backup"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/config"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/platform"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/storage"
)

// maxUploadSize è la dimensione massima di un file caricato importato: i
// limiti della 1.x sono molto più bassi (foto e locandine di pochi MB).
const maxUploadSize = 64 << 20

// Import1xOptions configura Import1x.
type Import1xOptions struct {
	// Archive è il percorso del backup (della 1.x o della 2.0,
	// backup-YYYY-MM-DD-HHmm.tar.gz); in alternativa File è il nome di un
	// backup nella cartella dei backup dell'istituto («cadenza restore»).
	Archive, File string
	// UploadsDir è la cartella uploads/ della 1.x (backend/uploads); vuota =
	// i file caricati contenuti nell'archivio, se ci sono.
	UploadsDir string
	// NoSnapshot salta lo snapshot del database attuale.
	NoSnapshot bool
	// DryRun controlla soltanto l'archivio.
	DryRun bool

	Repo     *platform.Repository
	Secrets  config.SecretStore
	SelfHost config.SelfHost
	Restore  config.BackupRestore
	// Files è l'archivio dei file caricati (UPLOADS_DIR).
	Files *storage.FS
	Log   *slog.Logger
}

// Import1xResult descrive l'importazione.
type Import1xResult struct {
	Restore backup.RestoreResult
	// Uploads è il numero di file copiati; Skipped quelli scartati (nome non
	// ammesso, sottocartelle, link, troppo grandi).
	Uploads, Skipped int
	// UploadsFrom dice da dove vengono: "cartella", "archivio" o "".
	UploadsFrom string
}

// Import1x carica un backup della 1.x nel database dell'istituto con il
// ripristino esistente (backup.Restorer: istituto sospeso durante il
// caricamento, snapshot del database attuale, dump controllato dallo
// sqlguard e caricato in una transazione, migrazione 00001 registrata come
// applicata) e copia i file caricati nella cartella dell'istituto. I nomi
// dei file non cambiano, quindi nemmeno gli URL /storage/<file> salvati nel
// database.
//
// Dopo l'importazione valgono utenti e password della 1.x: l'amministratore
// creato dal setup non esiste più, se non c'era anche nella 1.x.
//
// Lo stesso percorso ripristina un backup della 2.0 (con goose_db_version):
// lo usa «cadenza restore».
func Import1x(ctx context.Context, o Import1xOptions) (Import1xResult, error) {
	var res Import1xResult
	log := o.Log
	if log == nil {
		log = slog.Default()
	}
	if o.UploadsDir != "" {
		info, err := os.Stat(o.UploadsDir)
		if err != nil || !info.IsDir() {
			return res, fmt.Errorf("cartella dei file caricati %s non trovata", o.UploadsDir)
		}
	}
	inst, err := Find(ctx, o.Repo, o.SelfHost.Slug)
	if err != nil {
		return res, err
	}
	svc := &backup.Service{Config: o.Restore.Backup, Log: log, DSN: func(ctx context.Context, _ uuid.UUID) (string, error) {
		i, err := o.Repo.Get(ctx, inst.ID)
		if err != nil {
			return "", err
		}
		return o.Secrets.TenantDSN(ctx, i.DBSecretRef, i.DBName)
	}}
	r := &backup.Restorer{Service: svc, Registry: o.Repo, Secrets: o.Secrets, Drain: o.Restore.Drain, Log: log}
	res.Restore, err = r.Restore(ctx, backup.RestoreOptions{
		Institute: inst.ID, Archive: o.Archive, File: o.File, AllowUploaded: true, Schema1x: true,
		NoSnapshot: o.NoSnapshot, DryRun: o.DryRun,
	})
	if err != nil || o.DryRun {
		return res, err
	}

	tenant := inst.ID.String()
	switch {
	case o.UploadsDir != "":
		res.UploadsFrom = "cartella"
		res.Uploads, res.Skipped, err = copyUploadsDir(ctx, o.Files, tenant, o.UploadsDir, log)
	case res.Restore.UploadsSkipped:
		res.UploadsFrom = "archivio"
		res.Uploads, res.Skipped, err = copyUploadsArchive(ctx, o.Files, tenant, res.Restore.Archive, log)
	}
	if err != nil {
		return res, fmt.Errorf("database importato, ma copia dei file caricati interrotta: %w", err)
	}
	return res, nil
}

// copyUploadsDir copia i file regolari della cartella (non le sottocartelle:
// lo storage della 1.x è piatto).
func copyUploadsDir(ctx context.Context, files *storage.FS, tenant, dir string, log *slog.Logger) (copied, skipped int, err error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0, 0, err
	}
	for _, e := range entries {
		name := e.Name()
		if !e.Type().IsRegular() || !storage.ValidName(name) {
			if !strings.HasPrefix(name, ".") {
				log.Warn("file caricato scartato", "nome", name, "motivo", "non è un file regolare con un nome ammesso")
				skipped++
			}
			continue
		}
		data, err := readLimited(filepath.Join(dir, name))
		if err != nil {
			log.Warn("file caricato scartato", "nome", name, "err", err)
			skipped++
			continue
		}
		if err := files.Put(ctx, tenant, name, data); err != nil {
			return copied, skipped, err
		}
		copied++
	}
	return copied, skipped, nil
}

func readLimited(p string) ([]byte, error) {
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, maxUploadSize+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxUploadSize {
		return nil, errors.New("file troppo grande")
	}
	return data, nil
}

// copyUploadsArchive copia le voci uploads/<nome> dell'archivio (file
// regolari, direttamente nella cartella uploads/). L'archivio è già stato
// controllato dal ripristino (niente link, percorsi assoluti o traversal);
// qui si rifanno comunque i controlli sulle voci usate.
func copyUploadsArchive(ctx context.Context, files *storage.FS, tenant, archive string, log *slog.Logger) (copied, skipped int, err error) {
	f, err := os.Open(archive)
	if err != nil {
		return 0, 0, err
	}
	defer func() { _ = f.Close() }()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return 0, 0, err
	}
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return copied, skipped, nil
		}
		if err != nil {
			return copied, skipped, err
		}
		name := path.Clean(strings.TrimPrefix(h.Name, "./"))
		rest, ok := strings.CutPrefix(name, "uploads/")
		if !ok || h.Typeflag == tar.TypeDir {
			continue
		}
		if h.Typeflag != tar.TypeReg || strings.Contains(rest, "/") || !storage.ValidName(rest) || h.Size > maxUploadSize {
			if !strings.HasPrefix(path.Base(rest), ".") {
				log.Warn("file caricato scartato", "voce", h.Name)
				skipped++
			}
			continue
		}
		data, err := io.ReadAll(io.LimitReader(tr, maxUploadSize))
		if err != nil {
			return copied, skipped, err
		}
		if err := files.Put(ctx, tenant, rest, data); err != nil {
			return copied, skipped, err
		}
		copied++
	}
}
