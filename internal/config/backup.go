package config

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Configurazione dei backup per istituto (internal/backup): la leggono il
// core (rotte /api/admin/backups*), il worker (backup pianificati) e il
// comando di ripristino del control-plane. Stessa politica di Core: assente
// o vuota → default; presente ma non valida → errore e avvio fallito.
//
// Le chiavi della 1.x (lib/config.js, scripts/backup.js) mantengono nome,
// default e limiti; BACKUP_KEEP_* nella 1.x non erano validate (un valore
// non numerico disattivava in silenzio la rotazione): qui sì. Le chiavi
// nuove riguardano solo la 2.0 (worker, tempi, strumenti).

// Default dei backup.
const (
	DefaultBackupDir            = "/var/cadenza/backups"
	DefaultBackupHour           = 2
	DefaultBackupMinute         = 30
	DefaultBackupKeepDaily      = 30
	DefaultBackupKeepWeekly     = 12
	DefaultBackupKeepMonthly    = 12
	DefaultBackupTimeout        = 30 * time.Minute
	DefaultBackupMinSQLBytes    = 1024
	DefaultBackupTableTolerance = 2
	DefaultBackupUploadMaxMB    = 200
	DefaultBackupWorkerTick     = time.Minute
	DefaultBackupConcurrency    = 1
	DefaultBackupCatchUp        = 6 * time.Hour
	DefaultRestoreDrain         = 35 * time.Second
	// DefaultUploadsDir è UPLOADS_DIR del core (relativa alla cartella di
	// lavoro; l'immagine Docker la imposta a /data/uploads).
	DefaultUploadsDir = "uploads"
)

// Backup regola dump, rotazione, verifica e pianificazione dei backup.
type Backup struct {
	// Dir è la cartella base (BACKUP_DIR, percorso assoluto, default
	// /var/cadenza/backups): i file di un istituto stanno in
	// <Dir>/<id istituto>/. Core e worker devono vedere la stessa cartella.
	Dir string

	// Valori di partenza delle impostazioni di un istituto senza riga in
	// backup_settings (la riga, modificabile dall'admin, vince):
	// BACKUP_AUTO_ENABLED (default true), BACKUP_TICK_HOUR (0–23, default 2),
	// BACKUP_TICK_MINUTE (0–59, default 30), BACKUP_KEEP_DAILY (1–365,
	// default 30), BACKUP_KEEP_WEEKLY (1–104, default 12),
	// BACKUP_KEEP_MONTHLY (1–60, default 12), AUTO_RESTART_ENABLED (default
	// false; nella 2.0 si conserva soltanto: il riavvio non è per istituto).
	AutoEnabled        bool
	Hour, Minute       int
	KeepDaily          int
	KeepWeekly         int
	KeepMonthly        int
	AutoRestartEnabled bool

	// PgDumpPath e PsqlPath sono gli eseguibili (PG_DUMP_PATH, PSQL_PATH;
	// vuoti = ricerca nel PATH e nelle installazioni note, come lib/pgBin.js).
	PgDumpPath, PsqlPath string
	// Timeout limita un singolo dump o ripristino (BACKUP_TIMEOUT, 10s–24h,
	// default 30m).
	Timeout time.Duration

	// Verifica d'integrità dopo ogni backup, come backupVerifyScheduler.js:
	// BACKUP_VERIFY_MIN_SQL_BYTES (1–10 MiB, default 1024) e
	// BACKUP_VERIFY_TABLE_TOLERANCE (0–100, default 2).
	MinSQLBytes    int
	TableTolerance int

	// UploadMaxBytes è il limite di un archivio caricato
	// (BACKUP_UPLOAD_MAX_MB, 1–10240, default 200 come la 1.x).
	UploadMaxBytes int64

	// Worker: WorkerEnabled (BACKUP_WORKER_ENABLED, default true) accende il
	// job nel worker; Tick (BACKUP_WORKER_TICK, 10s–1h, default 1m) è
	// l'intervallo dei controlli; Concurrency (BACKUP_CONCURRENCY, 1–16,
	// default 1) i dump in parallelo; CatchUp (BACKUP_CATCHUP, 1m–24h,
	// default 6h) quanto tempo dopo l'orario pianificato un backup mancato
	// (worker fermo, orario appena cambiato) si recupera ancora.
	WorkerEnabled bool
	Tick          time.Duration
	Concurrency   int
	CatchUp       time.Duration

	// UploadsDir è la cartella dei file caricati (UPLOADS_DIR, la stessa del
	// core, default "uploads" rispetto alla cartella di lavoro; resa
	// assoluta): i file di un istituto stanno in <UploadsDir>/<id istituto>/.
	// IncludeUploads (BACKUP_INCLUDE_UPLOADS, default true) mette quei file
	// nell'archivio sotto uploads/, come la 1.x: l'archivio cresce della loro
	// dimensione (già compressa: foto e loghi quasi non si riducono). Con
	// false il backup contiene solo il database e i file vanno copiati a
	// parte; il ripristino di un archivio con uploads/ li ripristina
	// comunque.
	UploadsDir     string
	IncludeUploads bool
}

// String descrive la configurazione (nessun segreto).
func (b Backup) String() string {
	return fmt.Sprintf("dir=%s auto=%t at=%02d:%02d keep=%d/%d/%d timeout=%s worker=%t tick=%s concurrency=%d catchUp=%s uploads=%t",
		b.Dir, b.AutoEnabled, b.Hour, b.Minute, b.KeepDaily, b.KeepWeekly, b.KeepMonthly,
		b.Timeout, b.WorkerEnabled, b.Tick, b.Concurrency, b.CatchUp, b.IncludeUploads)
}

// LoadBackup legge la configurazione dei backup.
func LoadBackup(getenv func(string) string) (Backup, error) {
	r := reader{getenv: getenv}
	b := readBackup(&r)
	if len(r.errs) > 0 {
		return Backup{}, errors.Join(r.errs...)
	}
	return b, nil
}

func readBackup(r *reader) Backup {
	var b Backup
	b.Dir = r.str("BACKUP_DIR", DefaultBackupDir)
	if !filepath.IsAbs(b.Dir) {
		r.fail("BACKUP_DIR", fmt.Sprintf("%q non è un percorso assoluto", b.Dir))
	} else {
		b.Dir = filepath.Clean(b.Dir)
	}
	b.AutoEnabled = asBool(r, "BACKUP_AUTO_ENABLED", true)
	b.Hour = r.int("BACKUP_TICK_HOUR", DefaultBackupHour, 0, 23)
	b.Minute = r.int("BACKUP_TICK_MINUTE", DefaultBackupMinute, 0, 59)
	b.KeepDaily = r.int("BACKUP_KEEP_DAILY", DefaultBackupKeepDaily, 1, 365)
	b.KeepWeekly = r.int("BACKUP_KEEP_WEEKLY", DefaultBackupKeepWeekly, 1, 104)
	b.KeepMonthly = r.int("BACKUP_KEEP_MONTHLY", DefaultBackupKeepMonthly, 1, 60)
	b.AutoRestartEnabled = asBool(r, "AUTO_RESTART_ENABLED", false)

	b.PgDumpPath = r.raw("PG_DUMP_PATH")
	b.PsqlPath = r.raw("PSQL_PATH")
	for _, v := range [][2]string{{"PG_DUMP_PATH", b.PgDumpPath}, {"PSQL_PATH", b.PsqlPath}} {
		if v[1] != "" && !filepath.IsAbs(v[1]) {
			r.fail(v[0], fmt.Sprintf("%q non è un percorso assoluto", v[1]))
		}
	}
	b.Timeout = r.duration("BACKUP_TIMEOUT", DefaultBackupTimeout, 10*time.Second, 24*time.Hour)
	b.MinSQLBytes = r.int("BACKUP_VERIFY_MIN_SQL_BYTES", DefaultBackupMinSQLBytes, 1, 10*1024*1024)
	b.TableTolerance = r.int("BACKUP_VERIFY_TABLE_TOLERANCE", DefaultBackupTableTolerance, 0, 100)
	b.UploadMaxBytes = int64(r.int("BACKUP_UPLOAD_MAX_MB", DefaultBackupUploadMaxMB, 1, 10240)) << 20

	b.WorkerEnabled = asBool(r, "BACKUP_WORKER_ENABLED", true)
	b.Tick = r.duration("BACKUP_WORKER_TICK", DefaultBackupWorkerTick, 10*time.Second, time.Hour)
	b.Concurrency = r.int("BACKUP_CONCURRENCY", DefaultBackupConcurrency, 1, 16)
	b.CatchUp = r.duration("BACKUP_CATCHUP", DefaultBackupCatchUp, time.Minute, 24*time.Hour)

	b.UploadsDir = r.str("UPLOADS_DIR", DefaultUploadsDir)
	if abs, err := filepath.Abs(b.UploadsDir); err != nil {
		r.fail("UPLOADS_DIR", fmt.Sprintf("%q non è un percorso valido", b.UploadsDir))
	} else {
		b.UploadsDir = abs
	}
	b.IncludeUploads = asBool(r, "BACKUP_INCLUDE_UPLOADS", true)
	return b
}

// asBool è asBool di lib/config.js: true/1 o false/0, senza distinzione di
// maiuscole; qualsiasi altro valore è un errore.
func asBool(r *reader, name string, def bool) bool {
	switch v := strings.ToLower(r.raw(name)); v {
	case "":
		return def
	case "true", "1":
		return true
	case "false", "0":
		return false
	default:
		r.fail(name, fmt.Sprintf("%q deve essere 'true'/'1' o 'false'/'0'", v))
		return def
	}
}

// BackupRestore è la configurazione del comando di ripristino del
// control-plane (control-plane ripristina).
type BackupRestore struct {
	// PlatformDatabaseURL è la DSN del registro (obbligatoria).
	PlatformDatabaseURL string
	// SecretStore e TenantDSNTemplate come in Core.
	SecretStore       string
	TenantDSNTemplate string
	// Backup sono cartella, strumenti e tempi dei backup.
	Backup Backup
	// Drain è l'attesa dopo la sospensione dell'istituto, perché core e
	// worker smettano di servirlo (RESTORE_DRAIN, 0–10m, default 35s: la
	// cache del registro del core dura REGISTRY_CACHE_TTL, 30s, e il worker
	// rilegge gli istituti ogni WORKER_REGISTRY_REFRESH, 30s).
	Drain time.Duration
}

// LoadBackupRestore legge la configurazione del ripristino.
func LoadBackupRestore(getenv func(string) string) (BackupRestore, error) {
	r := reader{getenv: getenv}
	var c BackupRestore
	c.PlatformDatabaseURL = r.required("PLATFORM_DATABASE_URL")
	if c.PlatformDatabaseURL != "" {
		if _, err := pgxpool.ParseConfig(c.PlatformDatabaseURL); err != nil {
			r.fail("PLATFORM_DATABASE_URL", "DSN non valida") // il dettaglio può contenere la password
		}
	}
	c.SecretStore = r.enum("TENANT_SECRET_STORE", SecretStoreDSNTemplate, SecretStoreDSNTemplate)
	if c.SecretStore == SecretStoreDSNTemplate {
		c.TenantDSNTemplate = r.tenantDSNTemplate(c.PlatformDatabaseURL, r.mode() == ModeSelfHost)
	}
	c.Backup = readBackup(&r)
	if v := r.raw("RESTORE_DRAIN"); v == "0" {
		c.Drain = 0
	} else {
		c.Drain = r.duration("RESTORE_DRAIN", DefaultRestoreDrain, time.Second, 10*time.Minute)
	}
	if len(r.errs) > 0 {
		return BackupRestore{}, errors.Join(r.errs...)
	}
	return c, nil
}
