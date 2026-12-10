package config

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
)

func TestLoadWorkerDefault(t *testing.T) {
	c, err := LoadWorker(env())
	if err != nil {
		t.Fatal(err)
	}
	o := c.Outbox
	checks := []struct {
		name      string
		got, want any
	}{
		{"Env", c.Env, EnvDevelopment},
		{"PlatformMaxConns", c.PlatformMaxConns, int32(DefaultPlatformMaxConns)},
		{"TenantMaxConns", c.TenantPools.MaxConns, DefaultWorkerTenantMaxConns},
		{"Tick", o.Tick, 15 * time.Second},
		{"BatchSize", o.BatchSize, 20},
		{"ClaimTTL", o.ClaimTTL, 5 * time.Minute},
		{"MaxBackoff", o.MaxBackoff, time.Hour},
		{"RetentionDays", o.RetentionDays, 30},
		{"PruneEvery", o.PruneEvery, time.Hour},
		{"Concurrency", o.Concurrency, DefaultMailWorkerConcurrency},
		{"RegistryRefresh", o.RegistryRefresh, DefaultWorkerRegistryRefresh},
		{"SMTPTimeout", o.SMTPTimeout, 10 * time.Second},
		// Fuori produzione la chiave ripiega su JWT_SECRET (qui il default).
		{"SettingsEncryptionKey", c.SettingsEncryptionKey, auth.InsecureDefaultSecret},
		{"SMTP.Host", c.SMTP.Host, ""},
		{"SMTP.Port", c.SMTP.Port, 587},
		{"SMTP.Secure", c.SMTP.Secure, false},
		{"SMTP.FromName", c.SMTP.FromName, "Cadenza"},
		{"SMTP.FromAddress", c.SMTP.FromAddress, "noreply@cadenza.local"},
	}
	for _, ch := range checks {
		if ch.got != ch.want {
			t.Errorf("%s = %v, atteso %v", ch.name, ch.got, ch.want)
		}
	}
}

func TestLoadWorkerValori(t *testing.T) {
	c, err := LoadWorker(env(
		"JWT_SECRET", "jwt-di-prova",
		"MAIL_OUTBOX_TICK", "5s",
		"MAIL_OUTBOX_BATCH_SIZE", "50",
		"MAIL_OUTBOX_CLAIM_TTL", "10m",
		"MAIL_OUTBOX_RETENTION_DAYS", "7",
		"MAIL_WORKER_CONCURRENCY", "8",
		"SMTP_HOST", "smtp.example.it",
		"SMTP_PORT", "465",
		"SMTP_SECURE", "true",
		"SMTP_USER", "utente",
		"SMTP_PASS", " pass con spazi ",
		"SMTP_FROM", "Segreteria <info@example.it>",
	))
	if err != nil {
		t.Fatal(err)
	}
	if c.SettingsEncryptionKey != "jwt-di-prova" {
		t.Errorf("ripiego su JWT_SECRET: %q", c.SettingsEncryptionKey)
	}
	if c.Outbox.Tick != 5*time.Second || c.Outbox.BatchSize != 50 || c.Outbox.ClaimTTL != 10*time.Minute ||
		c.Outbox.RetentionDays != 7 || c.Outbox.Concurrency != 8 {
		t.Errorf("outbox %+v", c.Outbox)
	}
	want := SMTPEnv{Host: "smtp.example.it", Port: 465, Secure: true, User: "utente", Password: " pass con spazi ",
		FromName: "Segreteria", FromAddress: "info@example.it"}
	if c.SMTP != want {
		t.Errorf("SMTP %+v", c.SMTP)
	}
	s := c.String()
	for _, segreto := range []string{"segretissima", "pass con spazi", "jwt-di-prova"} {
		if strings.Contains(s, segreto) {
			t.Errorf("String() contiene un segreto: %s", s)
		}
	}
}

func TestLoadWorkerChiaveDedicata(t *testing.T) {
	c, err := LoadWorker(env("SETTINGS_ENCRYPTION_KEY", "chiave", "JWT_SECRET", "altro"))
	if err != nil || c.SettingsEncryptionKey != "chiave" {
		t.Fatalf("%q %v", c.SettingsEncryptionKey, err)
	}
}

func TestLoadWorkerErrori(t *testing.T) {
	casi := map[string][]string{
		"MAIL_OUTBOX_TICK":               {"MAIL_OUTBOX_TICK", "quindici"},
		"MAIL_OUTBOX_BATCH_SIZE":         {"MAIL_OUTBOX_BATCH_SIZE", "0"},
		"MAIL_OUTBOX_RETENTION_DAYS":     {"MAIL_OUTBOX_RETENTION_DAYS", "5000"},
		"MAIL_OUTBOX_MAX_BACKOFF":        {"MAIL_OUTBOX_MAX_BACKOFF", "1s"},
		"MAIL_WORKER_CONCURRENCY":        {"MAIL_WORKER_CONCURRENCY", "20", "TENANT_DB_MAX_CONNS", "10"},
		"MAIL_OUTBOX_CLAIM_TTL":          {"MAIL_OUTBOX_CLAIM_TTL", "1m"}, // < 22 × 10s
		"SMTP_PORT":                      {"SMTP_PORT", "porta"},
		"SMTP_SECURE":                    {"SMTP_SECURE", "1"},
		"SMTP_FROM":                      {"SMTP_FROM", "non un indirizzo"},
		"TENANT_DSN_TEMPLATE":            {"TENANT_DSN_TEMPLATE", ""},
		"PLATFORM_DATABASE_URL":          {"PLATFORM_DATABASE_URL", ""},
		"TENANT_DB_MAX_CONNS_PER_TENANT": {"TENANT_DB_MAX_CONNS_PER_TENANT", "50", "TENANT_DB_MAX_CONNS", "10"},
		"SETTINGS_ENCRYPTION_KEY":        {"CADENZA_ENV", "production", "JWT_SECRET", "jwt-forte"},
	}
	for v, kv := range casi {
		_, err := LoadWorker(env(kv...))
		var ce *Error
		if !errors.As(err, &ce) || !strings.Contains(err.Error(), v) {
			t.Errorf("%s: errore %v", v, err)
		}
	}
}

func TestLoadWorkerProduzione(t *testing.T) {
	c, err := LoadWorker(env("CADENZA_ENV", "production", "SETTINGS_ENCRYPTION_KEY", "chiave-forte"))
	if err != nil {
		t.Fatal(err)
	}
	if !c.Production() || c.SettingsEncryptionKey != "chiave-forte" {
		t.Fatalf("%+v", c)
	}
}
