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

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/config"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// Lock di sessione del backup (BkTryLock): due interi fissi, "CA" "BK".
const (
	lockClass int32 = 0x4341
	lockObj   int32 = 0x424b
)

// ErrLocked: un altro backup dello stesso istituto è in corso.
var ErrLocked = errors.New("backup: un altro backup dell'istituto è in corso")

// DSNFunc risolve la DSN del database di un istituto (platform.DSNFunc).
type DSNFunc func(ctx context.Context, id uuid.UUID) (string, error)

// Service esegue i backup degli istituti. È sicuro per l'uso concorrente.
type Service struct {
	// Config sono cartella, strumenti, rotazione e verifica.
	Config config.Backup
	// DSN risolve la DSN del database dell'istituto per pg_dump.
	DSN DSNFunc
	// Now è l'orologio; nil = time.Now.
	Now func() time.Time
	// Log; nil = slog.Default().
	Log *slog.Logger
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Service) log() *slog.Logger {
	if s.Log != nil {
		return s.Log
	}
	return slog.Default()
}

// Tenant è l'istituto su cui si lavora.
type Tenant struct {
	ID  uuid.UUID
	Loc *time.Location
}

// Dir è la cartella dei backup dell'istituto.
func (s *Service) Dir(t Tenant) string {
	d, err := TenantDir(s.Config.Dir, TenantID(t.ID))
	if err != nil {
		panic(err) // un uuid.UUID è sempre canonico
	}
	return d
}

func (t Tenant) loc() *time.Location {
	if t.Loc != nil {
		return t.Loc
	}
	return time.UTC
}

// ---------------------------------------------------------------------------
// Impostazioni
// ---------------------------------------------------------------------------

// Settings è la configurazione effettiva (loadEffectiveConfig della 1.x).
type Settings struct {
	AutoEnabled        bool
	Hour, Minute       int
	KeepDaily          int
	KeepWeekly         int
	KeepMonthly        int
	AutoRestartEnabled bool
	// Source è "db" (riga di backup_settings) o "env" (valori di partenza).
	Source string
}

// Keep sono le soglie della rotazione.
func (st Settings) Keep() Keep { return Keep{st.KeepDaily, st.KeepWeekly, st.KeepMonthly} }

// Baseline sono le impostazioni dalle variabili d'ambiente.
func (s *Service) Baseline() Settings {
	c := s.Config
	return Settings{
		AutoEnabled: c.AutoEnabled, Hour: c.Hour, Minute: c.Minute,
		KeepDaily: c.KeepDaily, KeepWeekly: c.KeepWeekly, KeepMonthly: c.KeepMonthly,
		AutoRestartEnabled: c.AutoRestartEnabled, Source: "env",
	}
}

// Settings legge le impostazioni dell'istituto: la riga di backup_settings
// se c'è (un campo NULL prende il valore di partenza), altrimenti i valori
// di partenza. exists dice se la riga c'è.
func (s *Service) Settings(ctx context.Context, db tenantdb.DBTX) (st Settings, exists bool, err error) {
	st = s.Baseline()
	row, err := tenantdb.New(db).BkGetSettings(ctx)
	if errors.Is(err, pgx.ErrNoRows) {
		return st, false, nil
	}
	if err != nil {
		return st, false, err
	}
	setB := func(dst *bool, v *bool) {
		if v != nil {
			*dst = *v
		}
	}
	setI := func(dst *int, v *int32) {
		if v != nil {
			*dst = int(*v)
		}
	}
	setB(&st.AutoEnabled, row.AutoEnabled)
	setI(&st.Hour, row.ScheduledHour)
	setI(&st.Minute, row.ScheduledMinute)
	setI(&st.KeepDaily, row.KeepDaily)
	setI(&st.KeepWeekly, row.KeepWeekly)
	setI(&st.KeepMonthly, row.KeepMonthly)
	setB(&st.AutoRestartEnabled, row.AutoRestartEnabled)
	st.Source = "db"
	return st, true, nil
}

// SaveSettings scrive le impostazioni (riga id 1). Una riga nuova parte
// dai valori effettivi, non dai default del modello come
// BackupSettings.create della 1.x (che con BACKUP_AUTO_ENABLED=false
// riaccendeva il backup automatico al primo salvataggio di un altro
// campo). Se nulla cambia la riga non si tocca, come row.update di
// Sequelize.
func (s *Service) SaveSettings(ctx context.Context, db tenantdb.DBTX, st Settings, exists bool, changed bool) error {
	q := tenantdb.New(db)
	b := func(v bool) *bool { return &v }
	i := func(v int) *int32 { x := int32(v); return &x }
	now := s.now().UTC().Truncate(time.Millisecond)
	if !exists {
		return q.BkInsertSettings(ctx, tenantdb.BkInsertSettingsParams{
			AutoEnabled: b(st.AutoEnabled), ScheduledHour: i(st.Hour), ScheduledMinute: i(st.Minute),
			KeepDaily: i(st.KeepDaily), KeepWeekly: i(st.KeepWeekly), KeepMonthly: i(st.KeepMonthly),
			AutoRestartEnabled: b(st.AutoRestartEnabled), Now: now,
		})
	}
	if !changed {
		return nil
	}
	return q.BkUpdateSettings(ctx, tenantdb.BkUpdateSettingsParams{
		AutoEnabled: b(st.AutoEnabled), ScheduledHour: i(st.Hour), ScheduledMinute: i(st.Minute),
		KeepDaily: i(st.KeepDaily), KeepWeekly: i(st.KeepWeekly), KeepMonthly: i(st.KeepMonthly),
		AutoRestartEnabled: b(st.AutoRestartEnabled), Now: now,
	})
}

// ---------------------------------------------------------------------------
// Stato
// ---------------------------------------------------------------------------

// Status è getStatus() di backupScheduler.js.
type Status struct {
	Enabled         bool         `json:"enabled"`
	AutoEnabledEnv  bool         `json:"autoEnabledEnv"`
	NextRunAt       *string      `json:"nextRunAt"`
	ScheduledHour   int          `json:"scheduledHour"`
	ScheduledMinute int          `json:"scheduledMinute"`
	InProgress      bool         `json:"inProgress"`
	LastRun         *LastRun     `json:"lastRun"`
	Config          StatusConfig `json:"config"`
}

// StatusConfig è status.config.
type StatusConfig struct {
	BackupDir          string `json:"backupDir"`
	KeepDaily          int    `json:"keepDaily"`
	KeepWeekly         int    `json:"keepWeekly"`
	KeepMonthly        int    `json:"keepMonthly"`
	AutoRestartEnabled bool   `json:"autoRestartEnabled"`
	Source             string `json:"source"`
}

// NextRun è il prossimo orario hh:mm nel fuso loc strettamente dopo now
// (msToNext del job giornaliero della 1.x).
func NextRun(now time.Time, hour, minute int, loc *time.Location) time.Time {
	l := now.In(loc)
	t := time.Date(l.Year(), l.Month(), l.Day(), hour, minute, 0, 0, loc)
	if !t.After(now) {
		t = time.Date(l.Year(), l.Month(), l.Day()+1, hour, minute, 0, 0, loc)
	}
	return t
}

// LastSlot è l'ultimo orario hh:mm nel fuso loc non successivo a now.
func LastSlot(now time.Time, hour, minute int, loc *time.Location) time.Time {
	l := now.In(loc)
	t := time.Date(l.Year(), l.Month(), l.Day(), hour, minute, 0, 0, loc)
	if t.After(now) {
		t = time.Date(l.Year(), l.Month(), l.Day()-1, hour, minute, 0, 0, loc)
	}
	return t
}

// Status calcola lo stato della pianificazione dell'istituto: impostazioni
// dal database, esito dell'ultimo backup pianificato dal file di stato del
// worker, «in corso» dal lock. enabled vale autoEnabled: il job gira nel
// worker, che il core non vede.
func (s *Service) Status(ctx context.Context, db tenantdb.DBTX, t Tenant) (Status, error) {
	st, _, err := s.Settings(ctx, db)
	if err != nil {
		return Status{}, err
	}
	held, err := tenantdb.New(db).BkLockHeld(ctx, tenantdb.BkLockHeldParams{Class: lockClass, Obj: lockObj})
	if err != nil {
		return Status{}, err
	}
	state, err := ReadState(s.Dir(t))
	if err != nil {
		s.log().WarnContext(ctx, "backup: stato della pianificazione illeggibile", "istituto", t.ID, "err", err)
	}
	out := Status{
		Enabled: st.AutoEnabled, AutoEnabledEnv: st.AutoEnabled,
		ScheduledHour: st.Hour, ScheduledMinute: st.Minute,
		InProgress: held, LastRun: state.LastRun,
		Config: StatusConfig{
			BackupDir: s.Dir(t), KeepDaily: st.KeepDaily, KeepWeekly: st.KeepWeekly,
			KeepMonthly: st.KeepMonthly, AutoRestartEnabled: st.AutoRestartEnabled, Source: st.Source,
		},
	}
	if st.AutoEnabled {
		next := JSTime(NextRun(s.now(), st.Hour, st.Minute, t.loc()))
		out.NextRunAt = &next
	}
	return out, nil
}

// ---------------------------------------------------------------------------
// Backup
// ---------------------------------------------------------------------------

// Result è il risultato di performBackup della 1.x.
type Result struct {
	File      string   `json:"file"`
	Path      string   `json:"path"`
	SizeBytes int64    `json:"sizeBytes"`
	Dialect   string   `json:"dialect"`
	Kept      int      `json:"kept"`
	Deleted   []string `json:"deleted"`
}

// CreateOptions regola Create.
type CreateOptions struct {
	// Keep sono le soglie della rotazione.
	Keep Keep
	// Wait aspetta un backup già in corso (core) invece di rinunciare con
	// ErrLocked (worker).
	Wait bool
}

// Create esegue il backup dell'istituto: lock, pg_dump, archivio scritto
// in un file temporaneo e rinominato, rotazione. db è una connessione al
// database dell'istituto, tenuta per tutta la durata (porta il lock).
// Come la 1.x, un secondo backup nello stesso minuto sostituisce il primo.
func (s *Service) Create(ctx context.Context, db tenantdb.DBTX, t Tenant, opt CreateOptions) (Result, error) {
	unlock, err := s.lock(ctx, db, opt.Wait)
	if err != nil {
		return Result{}, err
	}
	defer unlock()

	dsn, err := s.DSN(ctx, t.ID)
	if err != nil {
		return Result{}, err
	}
	dir := s.Dir(t)
	name := FileName(s.now(), t.loc())
	final := filepath.Join(dir, name)
	if err := s.dumpArchive(ctx, dsn, t, final, s.Config.IncludeUploads); err != nil {
		return Result{}, err
	}
	_ = os.Remove(uploadedMarker(dir, name))
	kept, deleted, err := Rotate(dir, t.loc(), opt.Keep)
	if err != nil {
		return Result{}, fmt.Errorf("backup: rotazione: %w", err)
	}
	info, err := os.Stat(final)
	if err != nil {
		return Result{}, err
	}
	return Result{File: name, Path: final, SizeBytes: info.Size(), Dialect: "postgres", Kept: len(kept), Deleted: deleted}, nil
}

// lock prende il lock del backup sulla connessione db.
func (s *Service) lock(ctx context.Context, db tenantdb.DBTX, wait bool) (func(), error) {
	q := tenantdb.New(db)
	args := tenantdb.BkTryLockParams{Class: lockClass, Obj: lockObj}
	deadline := time.Now().Add(s.timeout())
	for {
		ok, err := q.BkTryLock(ctx, args)
		if err != nil {
			return nil, err
		}
		if ok {
			break
		}
		if !wait || time.Now().After(deadline) {
			return nil, ErrLocked
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
	return func() {
		// Il lock è della sessione: va rilasciato anche se la richiesta è
		// annullata, prima che la connessione torni al pool.
		uctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		if _, err := q.BkUnlock(uctx, tenantdb.BkUnlockParams{Class: lockClass, Obj: lockObj}); err != nil {
			s.log().ErrorContext(ctx, "backup: rilascio del lock fallito", "err", err)
		}
	}, nil
}

func (s *Service) timeout() time.Duration {
	if s.Config.Timeout > 0 {
		return s.Config.Timeout
	}
	return config.DefaultBackupTimeout
}

// dumpArchive scrive in final l'archivio del database dsn e, con
// includeUploads (e lo storage configurato), dei file caricati
// dell'istituto.
func (s *Service) dumpArchive(ctx context.Context, dsn string, t Tenant, final string, includeUploads bool) error {
	dir := filepath.Dir(final)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	work, err := os.MkdirTemp(dir, ".lavoro-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(work) }()

	bin, err := resolveTool(s.Config.PgDumpPath, "pg_dump", "PG_DUMP_PATH")
	if err != nil {
		return err
	}
	args, env, err := connArgs(dsn)
	if err != nil {
		return err
	}
	sqlPath := filepath.Join(work, entrySQL)
	args = append(args, "--no-owner", "--no-acl", "--clean", "--if-exists", "-f", sqlPath)
	dctx, cancel := context.WithTimeout(ctx, s.timeout())
	defer cancel()
	if err := runTool(dctx, bin, args, env); err != nil {
		return err
	}
	tmp := filepath.Join(work, "archivio.tar.gz")
	m := Manifest{
		Version: 1, CreatedAt: JSTime(s.now()), Dialect: "postgres",
		Contents: []string{"db", "manifest"}, AppVersion: AppVersion,
		TenantID: TenantID(t.ID), Generator: "cadenza-2",
	}
	var uploads *uploadsSource
	if dir := s.uploadsDir(t); includeUploads && dir != "" {
		uploads = &uploadsSource{dir: dir}
	}
	if err := writeArchive(tmp, m, sqlPath, uploads); err != nil {
		return fmt.Errorf("backup: archivio: %w", err)
	}
	return os.Rename(tmp, final)
}

// ---------------------------------------------------------------------------
// Caricamento
// ---------------------------------------------------------------------------

// SaveUpload salva in dir un archivio caricato da un admin col nome name
// (già validato con ValidName). Il contenuto si controlla come prima di un
// ripristino (Extract: nessun link o percorso non sicuro, manifest
// PostgreSQL, dump senza meta-comandi di psql) e il file è marcato come
// caricato: il ripristino lo accetta solo con un'opzione esplicita.
// ErrExists se il nome è già usato.
func (s *Service) SaveUpload(t Tenant, name string, src io.Reader) (int64, error) {
	if !ValidName(name) {
		return 0, ErrInvalidName
	}
	dir := s.Dir(t)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return 0, err
	}
	final := filepath.Join(dir, name)
	if _, err := os.Lstat(final); err == nil {
		return 0, ErrExists // prima del contenuto, come la 1.x
	}
	work, err := os.MkdirTemp(dir, ".lavoro-")
	if err != nil {
		return 0, err
	}
	defer func() { _ = os.RemoveAll(work) }()
	tmp := filepath.Join(work, "caricato.tar.gz")
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return 0, err
	}
	n, err := io.Copy(f, src)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return 0, err
	}
	staging := filepath.Join(work, "estratto")
	if err := os.Mkdir(staging, 0o700); err != nil {
		return 0, err
	}
	if _, err := Extract(tmp, staging); err != nil {
		// I rifiuti con un motivo preciso restano tali; ogni altro errore di
		// lettura dell'archivio è BACKUP_INVALID_ARCHIVE, come nella 1.x.
		for _, known := range []error{ErrUnsafeSymlink, ErrUnsafeHardlink, ErrUnsafePath, ErrBadManifest, ErrUnsafeSQL} {
			if errors.Is(err, known) {
				return 0, err
			}
		}
		return 0, fmt.Errorf("%w: %v", ErrInvalidArchive, err)
	}
	// Link (la cartella di lavoro si rimuove poi): non sovrascrive un file
	// comparso nel frattempo.
	if err := os.Link(tmp, final); err != nil {
		if errors.Is(err, os.ErrExist) {
			return 0, ErrExists
		}
		return 0, err
	}
	if err := os.WriteFile(uploadedMarker(dir, name), nil, 0o600); err != nil {
		_ = os.Remove(final)
		return 0, err
	}
	return n, nil
}
