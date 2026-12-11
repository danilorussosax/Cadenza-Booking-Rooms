package config

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func envMap(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestLoadBackupDefault(t *testing.T) {
	b, err := LoadBackup(envMap(map[string]string{}))
	if err != nil {
		t.Fatal(err)
	}
	if b.Dir != DefaultBackupDir || !b.AutoEnabled || b.Hour != 2 || b.Minute != 30 ||
		b.KeepDaily != 30 || b.KeepWeekly != 12 || b.KeepMonthly != 12 || b.AutoRestartEnabled ||
		b.Timeout != 30*time.Minute || b.MinSQLBytes != 1024 || b.TableTolerance != 2 ||
		b.UploadMaxBytes != 200<<20 || !b.WorkerEnabled || b.Tick != time.Minute ||
		b.Concurrency != 1 || b.CatchUp != 6*time.Hour || !b.IncludeUploads ||
		!filepath.IsAbs(b.UploadsDir) || filepath.Base(b.UploadsDir) != "uploads" {
		t.Fatalf("default inattesi: %+v", b)
	}
}

func TestLoadBackupValori(t *testing.T) {
	b, err := LoadBackup(envMap(map[string]string{
		"BACKUP_DIR": "/srv/bk/", "BACKUP_AUTO_ENABLED": "FALSE", "BACKUP_TICK_HOUR": "23",
		"BACKUP_TICK_MINUTE": "0", "BACKUP_KEEP_DAILY": "365", "BACKUP_KEEP_WEEKLY": "1",
		"BACKUP_KEEP_MONTHLY": "60", "AUTO_RESTART_ENABLED": "1", "PG_DUMP_PATH": "/opt/pg/bin/pg_dump",
		"BACKUP_TIMEOUT": "10s", "BACKUP_UPLOAD_MAX_MB": "1", "BACKUP_WORKER_ENABLED": "0",
		"BACKUP_CONCURRENCY": "16", "BACKUP_CATCHUP": "1m", "UPLOADS_DIR": "/data/uploads/", "BACKUP_INCLUDE_UPLOADS": "false",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if b.Dir != "/srv/bk" || b.AutoEnabled || b.Hour != 23 || b.Minute != 0 || b.KeepDaily != 365 ||
		b.KeepWeekly != 1 || b.KeepMonthly != 60 || !b.AutoRestartEnabled || b.PgDumpPath != "/opt/pg/bin/pg_dump" ||
		b.Timeout != 10*time.Second || b.UploadMaxBytes != 1<<20 || b.WorkerEnabled || b.Concurrency != 16 ||
		b.CatchUp != time.Minute || b.UploadsDir != "/data/uploads" || b.IncludeUploads {
		t.Fatalf("valori inattesi: %+v", b)
	}
}

func TestLoadBackupErrori(t *testing.T) {
	_, err := LoadBackup(envMap(map[string]string{
		"BACKUP_DIR": "relativa", "BACKUP_AUTO_ENABLED": "yes", "BACKUP_TICK_HOUR": "24",
		"BACKUP_KEEP_DAILY": "abc", "BACKUP_KEEP_WEEKLY": "0", "PSQL_PATH": "psql",
		"BACKUP_TIMEOUT": "1s", "BACKUP_CONCURRENCY": "17", "BACKUP_CATCHUP": "domani", "BACKUP_INCLUDE_UPLOADS": "si",
	}))
	if err == nil {
		t.Fatal("attesi errori")
	}
	for _, v := range []string{"BACKUP_DIR", "BACKUP_AUTO_ENABLED", "BACKUP_TICK_HOUR", "BACKUP_KEEP_DAILY",
		"BACKUP_KEEP_WEEKLY", "PSQL_PATH", "BACKUP_TIMEOUT", "BACKUP_CONCURRENCY", "BACKUP_CATCHUP", "BACKUP_INCLUDE_UPLOADS"} {
		if !strings.Contains(err.Error(), v+":") {
			t.Errorf("manca l'errore di %s in %v", v, err)
		}
	}
	var ce *Error
	if !errors.As(err, &ce) {
		t.Fatalf("errore di tipo %T", err)
	}
}

func TestLoadBackupRestore(t *testing.T) {
	_, err := LoadBackupRestore(envMap(map[string]string{}))
	if err == nil || !strings.Contains(err.Error(), "PLATFORM_DATABASE_URL") || !strings.Contains(err.Error(), "TENANT_DSN_TEMPLATE") {
		t.Fatalf("attese le variabili obbligatorie: %v", err)
	}
	c, err := LoadBackupRestore(envMap(map[string]string{
		"PLATFORM_DATABASE_URL": "postgres://u:segreto@h/p",
		"TENANT_DSN_TEMPLATE":   "postgres://u:segreto@h/{db}",
		"RESTORE_DRAIN":         "0",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if c.Drain != 0 || c.Backup.Dir != DefaultBackupDir {
		t.Fatalf("config inattesa: %+v", c)
	}
	c, err = LoadBackupRestore(envMap(map[string]string{
		"PLATFORM_DATABASE_URL": "postgres://u:segreto@h/p",
		"TENANT_DSN_TEMPLATE":   "postgres://u:segreto@h/{db}",
	}))
	if err != nil || c.Drain != DefaultRestoreDrain {
		t.Fatalf("drain di default: %v %v", c.Drain, err)
	}
	if _, err := LoadBackupRestore(envMap(map[string]string{
		"PLATFORM_DATABASE_URL": "postgres://u:segreto@h/p",
		"TENANT_DSN_TEMPLATE":   "postgres://u:segreto@h/{db}",
		"RESTORE_DRAIN":         "11m",
	})); err == nil || strings.Contains(err.Error(), "segreto") {
		t.Fatalf("atteso errore senza segreti: %v", err)
	}
}
