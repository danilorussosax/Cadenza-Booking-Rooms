package backup

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/config"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/platform"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// Registry è la parte del registro usata dal ripristino
// (*platform.Repository).
type Registry interface {
	Get(ctx context.Context, id uuid.UUID) (platform.Institute, error)
	Transition(ctx context.Context, id uuid.UUID, to platform.Status, reason string) (platform.Institute, error)
	SetSchemaVersion(ctx context.Context, id uuid.UUID, version int64) error
}

// Restorer ripristina un backup sul database di un istituto, fuori dal
// core: è performRestore({ offline: true }) di services/backupRestore.js
// con la manutenzione nel registro al posto del file di lock.
type Restorer struct {
	// Service porta cartella, strumenti e tempi (e fa lo snapshot).
	Service *Service
	// Registry è il registro degli istituti.
	Registry Registry
	// Secrets risolve la DSN del database dell'istituto.
	Secrets config.SecretStore
	// Drain è l'attesa dopo la sospensione (config.BackupRestore.Drain).
	Drain time.Duration
	// Sleep attende d (nil = attesa vera); i test la sostituiscono.
	Sleep func(ctx context.Context, d time.Duration) error
	Log   *slog.Logger
}

// RestoreOptions sceglie archivio e comportamento.
type RestoreOptions struct {
	// Institute è l'istituto da ripristinare.
	Institute uuid.UUID
	// File è un backup della cartella dell'istituto; in alternativa Archive
	// è il percorso di un archivio esterno (per esempio un backup della 1.x).
	File, Archive string
	// AllowUploaded accetta un file caricato da un admin dell'istituto (o un
	// archivio esterno): contenuto che Cadenza non ha prodotto. Il dump è
	// comunque controllato (nessun meta-comando di psql).
	AllowUploaded bool
	// Schema1x accetta un dump senza goose_db_version (backup della 1.x): dopo
	// il caricamento registra la migrazione 00001 come già applicata e
	// applica le successive.
	Schema1x bool
	// NoSnapshot salta lo snapshot del database attuale (e dei file
	// caricati che il ripristino sostituisce).
	NoSnapshot bool
	// SkipUploads non tocca i file caricati dell'istituto anche se l'archivio
	// li contiene (import-1x con -uploads: i file arrivano da una cartella).
	SkipUploads bool
	// DryRun controlla soltanto l'archivio.
	DryRun bool
}

// RestoreResult descrive il ripristino.
type RestoreResult struct {
	Archive       string
	Manifest      Manifest
	Snapshot      string // percorso dello snapshot pre-ripristino ("" se saltato)
	Terminated    int    // connessioni chiuse dopo l'attesa
	SchemaVersion int64
	Reactivated   bool
	// HasUploads: l'archivio contiene uploads/ (i file caricati).
	HasUploads bool
	// Uploads sono i file ripristinabili dell'archivio; UploadsIgnored le
	// voci di uploads/ non ripristinabili (sottocartelle, nomi non ammessi).
	Uploads        UploadsStats
	UploadsIgnored int
	// UploadsRestored: la cartella dei file dell'istituto è stata sostituita
	// con i file dell'archivio. Falso se l'archivio non li contiene (i file
	// attuali restano), con SkipUploads o senza storage configurato.
	UploadsRestored bool
	// UploadsLeftover è la cartella dei file precedenti che non si è potuta
	// cancellare dopo la sostituzione (da rimuovere a mano).
	UploadsLeftover string
	DryRun          bool
}

// UploadsSummary descrive in una riga, per una persona, cosa è successo
// (o, con DryRun, cosa succederebbe) ai file caricati.
func (r RestoreResult) UploadsSummary() string {
	ignored := ""
	if r.UploadsIgnored > 0 {
		ignored = fmt.Sprintf(" (%d voci non ripristinabili scartate)", r.UploadsIgnored)
	}
	switch {
	case !r.HasUploads:
		return "file caricati: non contenuti nell'archivio, quelli attuali restano invariati"
	case r.DryRun:
		return fmt.Sprintf("file caricati nell'archivio: %d (%d byte)%s", r.Uploads.Files, r.Uploads.Bytes, ignored)
	case r.UploadsRestored:
		s := fmt.Sprintf("file caricati ripristinati: %d (%d byte)%s", r.Uploads.Files, r.Uploads.Bytes, ignored)
		if r.UploadsLeftover != "" {
			s += "; cartella dei file precedenti da rimuovere a mano: " + r.UploadsLeftover
		}
		return s
	default:
		return "file caricati: presenti nell'archivio ma non ripristinati"
	}
}

func (r *Restorer) log() *slog.Logger {
	if r.Log != nil {
		return r.Log
	}
	return slog.Default()
}

func (r *Restorer) sleep(ctx context.Context, d time.Duration) error {
	if r.Sleep != nil {
		return r.Sleep(ctx, d)
	}
	if d <= 0 {
		return nil
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}

// Restore esegue il ripristino:
//
//  1. controlla l'istituto (attivo o sospeso) e l'archivio, copiato in una
//     cartella privata ed estratto (Extract: struttura sicura, dump senza
//     meta-comandi);
//  2. sospende l'istituto nel registro (se attivo), aspetta Drain e chiude
//     le connessioni residue al suo database;
//  3. salva uno snapshot del database attuale (e dei file caricati, se
//     l'archivio li sostituisce) in <dir>/snapshots/;
//  4. carica il dump con psql in una sola transazione, dopo aver svuotato
//     lo schema public: un errore lascia il database com'era;
//  5. se l'archivio contiene uploads/, sostituisce la cartella dei file
//     dell'istituto con quelli estratti al punto 1 (rename atomico); un
//     archivio senza uploads/ lascia i file attuali;
//  6. allinea le migrazioni (e la versione nel registro) e riattiva
//     l'istituto se era attivo.
//
// Se qualcosa fallisce dopo la sospensione l'istituto resta sospeso: va
// verificato a mano (snapshot nel risultato e nel log) prima di riattivarlo
// con una transizione suspended → active.
func (r *Restorer) Restore(ctx context.Context, opt RestoreOptions) (res RestoreResult, err error) {
	log := r.log().With("istituto", opt.Institute)
	inst, err := r.Registry.Get(ctx, opt.Institute)
	if err != nil {
		return res, err
	}
	if inst.Status != platform.StatusActive && inst.Status != platform.StatusSuspended {
		return res, fmt.Errorf("istituto in stato %s: si ripristina solo un istituto attivo o sospeso", inst.Status)
	}
	loc, err := time.LoadLocation(inst.Timezone)
	if err != nil {
		loc = time.UTC
	}
	t := Tenant{ID: inst.ID, Loc: loc}
	dir := r.Service.Dir(t)

	src, err := r.archivePath(dir, opt)
	if err != nil {
		return res, err
	}
	res.Archive = src

	work, err := os.MkdirTemp("", "cadenza-ripristino-")
	if err != nil {
		return res, err
	}
	defer func() { _ = os.RemoveAll(work) }()
	// Copia privata, come restore.js: lo snapshot e la rotazione non
	// possono toccarla.
	private := filepath.Join(work, "archivio.tar.gz")
	if err := copyFile(src, private); err != nil {
		return res, err
	}
	// I file caricati si estraggono subito, prima di toccare qualcosa, in
	// una cartella temporanea accanto a quella dell'istituto (stesso
	// filesystem): dopo il caricamento del dump la sostituzione è un rename.
	var stage *uploadsStage
	if !opt.DryRun && !opt.SkipUploads && r.Service.Config.UploadsDir != "" {
		if stage, err = r.Service.newUploadsStage(t); err != nil {
			return res, fmt.Errorf("cartella dei file caricati: %w", err)
		}
		defer stage.discard()
	}
	var ex Extracted
	if stage != nil {
		ex, err = ExtractUploads(private, work, stage.Dir)
	} else {
		ex, err = Extract(private, work)
	}
	if err != nil {
		return res, err
	}
	res.Manifest, res.HasUploads = ex.Manifest, ex.HasUploads
	res.Uploads, res.UploadsIgnored = ex.Uploads, ex.UploadsSkipped
	if m := ex.Manifest.Uploads; m != nil && *m != ex.Uploads {
		return res, fmt.Errorf("%w: file caricati diversi dal manifest (%d file, %d byte; il manifest dice %d file, %d byte)",
			ErrBadManifest, ex.Uploads.Files, ex.Uploads.Bytes, m.Files, m.Bytes)
	}
	if !ex.HasUploads {
		stage.discard() // archivio senza file caricati: quelli attuali restano
		stage = nil
	}
	hasGoose := ex.SQL.Tables["goose_db_version"]
	if !hasGoose && !opt.Schema1x {
		return res, errors.New("il dump non contiene goose_db_version (backup della 1.x): ripetere con -schema-1x")
	}
	if opt.DryRun {
		res.DryRun = true
		return res, nil
	}

	dsn, err := r.Secrets.TenantDSN(ctx, inst.DBSecretRef, inst.DBName)
	if err != nil {
		return res, err
	}

	wasActive := inst.Status == platform.StatusActive
	if wasActive {
		if _, err := r.Registry.Transition(ctx, inst.ID, platform.StatusSuspended, "manutenzione: ripristino di "+filepath.Base(src)); err != nil {
			return res, fmt.Errorf("sospensione dell'istituto: %w", err)
		}
		log.Info("istituto sospeso per il ripristino", "attesa", r.Drain)
	}
	defer func() {
		if err != nil && wasActive {
			msg := "ripristino fallito: l'istituto resta SOSPESO; verificare il database"
			if res.Snapshot != "" {
				msg += " (snapshot precedente: " + res.Snapshot + ")"
			}
			log.Error(msg+" e riattivarlo a mano", "err", err)
		}
	}()
	if err := r.sleep(ctx, r.Drain); err != nil {
		return res, err
	}

	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		return res, fmt.Errorf("connessione al database dell'istituto: %w", err)
	}
	defer func() { _ = conn.Close(context.WithoutCancel(ctx)) }()
	if err := conn.QueryRow(ctx, `
		SELECT count(pg_terminate_backend(pid)) FROM pg_stat_activity
		WHERE datname = current_database() AND pid <> pg_backend_pid()`).Scan(&res.Terminated); err != nil {
		return res, fmt.Errorf("chiusura delle connessioni: %w", err)
	}
	if res.Terminated > 0 {
		log.Warn("connessioni residue chiuse", "n", res.Terminated)
	}
	// Il lock del backup per tutta la durata: il worker non fa un dump a metà.
	unlock, err := r.Service.lock(ctx, conn, true)
	if err != nil {
		return res, err
	}
	defer unlock()

	if !opt.NoSnapshot {
		snap := filepath.Join(dir, "snapshots", "pre-restore-"+time.Now().In(loc).Format("20060102-150405")+".tar.gz")
		// Con i file che stanno per essere sostituiti, lo snapshot li
		// contiene sempre (anche con BACKUP_INCLUDE_UPLOADS=false).
		if err := r.Service.dumpArchive(ctx, dsn, t, snap, stage != nil || r.Service.Config.IncludeUploads); err != nil {
			return res, fmt.Errorf("snapshot del database attuale: %w", err)
		}
		res.Snapshot = snap
		log.Info("snapshot del database attuale", "file", snap)
	}

	if err := r.load(ctx, dsn, work, ex.SQLPath); err != nil {
		return res, err
	}
	log.Info("dump caricato", "archivio", src)

	if stage != nil {
		leftover, err := stage.swap()
		if err != nil {
			return res, fmt.Errorf("database ripristinato, ma sostituzione dei file caricati fallita (file precedenti invariati): %w", err)
		}
		res.UploadsRestored, res.UploadsLeftover = true, leftover
		log.Info("file caricati ripristinati", "file", res.Uploads.Files, "byte", res.Uploads.Bytes, "scartati", res.UploadsIgnored)
		if leftover != "" {
			log.Warn("cartella dei file precedenti non cancellata: rimuoverla a mano", "cartella", leftover)
		}
	}

	res.SchemaVersion, err = r.migrate(ctx, dsn, !hasGoose)
	if err != nil {
		return res, err
	}
	if err := r.Registry.SetSchemaVersion(ctx, inst.ID, res.SchemaVersion); err != nil {
		return res, err
	}
	if wasActive {
		if _, err := r.Registry.Transition(ctx, inst.ID, platform.StatusActive, "ripristino completato: "+filepath.Base(src)); err != nil {
			return res, fmt.Errorf("riattivazione dell'istituto: %w", err)
		}
		res.Reactivated = true
	}
	return res, nil
}

// archivePath sceglie e controlla l'archivio.
func (r *Restorer) archivePath(dir string, opt RestoreOptions) (string, error) {
	switch {
	case (opt.File == "") == (opt.Archive == ""):
		return "", errors.New("indicare un backup dell'istituto oppure un archivio esterno")
	case opt.Archive != "":
		if !opt.AllowUploaded {
			return "", errors.New("un archivio esterno richiede l'opzione che accetta contenuti non prodotti da Cadenza")
		}
		info, err := os.Stat(opt.Archive)
		if err != nil || !info.Mode().IsRegular() {
			return "", fmt.Errorf("archivio %s non trovato", opt.Archive)
		}
		return opt.Archive, nil
	}
	p, _, err := Path(dir, opt.File)
	if err != nil {
		return "", fmt.Errorf("%s: %w", opt.File, err)
	}
	if Uploaded(dir, opt.File) && !opt.AllowUploaded {
		return "", fmt.Errorf("%s è stato caricato da un admin dell'istituto: ripetere con l'opzione che accetta contenuti non prodotti da Cadenza", opt.File)
	}
	return p, nil
}

// schemaPrelude svuota lo schema public prima del dump, nella stessa
// transazione: il risultato è esattamente il contenuto del backup, anche se
// il database ha tabelle più nuove.
const schemaPrelude = "DROP SCHEMA IF EXISTS public CASCADE;\nCREATE SCHEMA public;\n"

// load carica il dump con psql in una transazione sola.
func (r *Restorer) load(ctx context.Context, dsn, work, sqlPath string) error {
	bin, err := resolveTool(r.Service.Config.PsqlPath, "psql", "PSQL_PATH")
	if err != nil {
		return err
	}
	prelude := filepath.Join(work, "prelude.sql")
	if err := os.WriteFile(prelude, []byte(schemaPrelude), 0o600); err != nil {
		return err
	}
	args, env, err := connArgs(dsn)
	if err != nil {
		return err
	}
	args = append(args, "--no-psqlrc", "-q", "-v", "ON_ERROR_STOP=1", "--single-transaction", "-f", prelude, "-f", sqlPath)
	lctx, cancel := context.WithTimeout(ctx, r.Service.timeout())
	defer cancel()
	if err := runTool(lctx, bin, args, env); err != nil {
		return fmt.Errorf("caricamento del dump (nessuna modifica applicata): %w", err)
	}
	return nil
}

// migrate allinea lo schema alle migrazioni della 2.0. baseline1x registra
// prima la 00001 come applicata (il dump della 1.x è quello schema, senza la
// tabella di Goose), come previsto per il cutover.
func (r *Restorer) migrate(ctx context.Context, dsn string, baseline1x bool) (int64, error) {
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return 0, err
	}
	defer pool.Close()
	if baseline1x {
		if _, err := pool.Exec(ctx, `
			CREATE TABLE goose_db_version (
				id integer PRIMARY KEY GENERATED BY DEFAULT AS IDENTITY,
				version_id bigint NOT NULL,
				is_applied boolean NOT NULL,
				tstamp timestamp NOT NULL DEFAULT now()
			);
			INSERT INTO goose_db_version (version_id, is_applied) VALUES (0, true), (1, true);`); err != nil {
			return 0, fmt.Errorf("registrazione dello schema della 1.x: %w", err)
		}
	}
	// Verifica minima: il dump ha davvero le tabelle del dominio.
	if _, err := tenantdb.New(pool).BkCountTables(ctx); err != nil {
		return 0, err
	}
	return platform.MigrateTenant(ctx, pool, r.log())
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}
