package config

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
)

func TestLoadJobsDefault(t *testing.T) {
	j, err := LoadJobs(env())
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte(auth.InsecureDefaultSecret))
	for _, ch := range []struct {
		name      string
		got, want any
	}{
		{"Enabled", j.Enabled, true},
		{"ReminderTick", j.ReminderTick, 5 * time.Minute},
		{"RetentionHour", j.RetentionHour, 3},
		{"RetentionMinute", j.RetentionMinute, 0},
		{"Poll", j.Poll, 30 * time.Second},
		{"LeaseTTL", j.LeaseTTL, 10 * time.Minute},
		{"Concurrency", j.Concurrency, 2},
		{"CheckInEarlyMinutes", j.CheckInEarlyMinutes, 5},
		{"GhostGraceMinutes", j.GhostGraceMinutes, 15},
		{"WaitlistClaim", j.WaitlistClaim, 30 * time.Minute},
		{"AuditRetentionDays", j.AuditRetentionDays, 730},
		{"AuditArchiveDir", j.AuditArchiveDir, "backups/audit"},
		// getAuditArchiveHmacKey della 1.x: hex di SHA-256(JWT_SECRET).
		{"AuditArchiveHMACKey", j.AuditArchiveHMACKey, hex.EncodeToString(sum[:])},
	} {
		if ch.got != ch.want {
			t.Errorf("%s = %v, atteso %v", ch.name, ch.got, ch.want)
		}
	}
}

func TestLoadJobsValoriEErrori(t *testing.T) {
	j, err := LoadJobs(env("JOBS_REMINDER_TICK", "2m", "JOBS_RETENTION_HOUR", "4", "GHOST_GRACE_MINUTES", "20",
		"WAITLIST_CLAIM_MINUTES", "60", "GDPR_AUDIT_LOG_RETENTION_DAYS", "365", "AUDIT_ARCHIVE_HMAC_KEY", "chiave",
		"JOBS_ENABLED", "false"))
	if err != nil {
		t.Fatal(err)
	}
	if j.ReminderTick != 2*time.Minute || j.RetentionHour != 4 || j.GhostGraceMinutes != 20 ||
		j.WaitlistClaim != time.Hour || j.AuditRetentionDays != 365 || j.AuditArchiveHMACKey != "chiave" || j.Enabled {
		t.Errorf("valori espliciti non letti: %+v", j)
	}
	if strings.Contains(j.String(), "chiave") {
		t.Error("la chiave HMAC compare in String()")
	}

	for _, c := range [][2]string{
		{"JOBS_REMINDER_TICK", "30s"},
		{"JOBS_REMINDER_TICK", "abc"},
		{"JOBS_RETENTION_HOUR", "24"},
		{"JOBS_RETENTION_MINUTE", "-1"},
		{"JOBS_POLL", "10m"},
		{"JOBS_LEASE_TTL", "5s"},
		{"JOBS_CONCURRENCY", "0"},
		{"CHECKIN_EARLY_MINUTES", "61"},
		{"GHOST_GRACE_MINUTES", "0"},
		{"WAITLIST_CLAIM_MINUTES", "4"},
		{"GDPR_AUDIT_LOG_RETENTION_DAYS", "29"},
		{"JOBS_ENABLED", "forse"},
	} {
		_, err := LoadJobs(env(c[0], c[1]))
		var ce *Error
		if !errors.As(err, &ce) || ce.Var != c[0] {
			t.Errorf("%s=%q: errore %v", c[0], c[1], err)
		}
	}

	// In produzione senza chiave dedicata serve un JWT_SECRET vero.
	if _, err := LoadJobs(env("CADENZA_ENV", "production")); err == nil {
		t.Error("produzione senza AUDIT_ARCHIVE_HMAC_KEY né JWT_SECRET accettata")
	}
	if _, err := LoadJobs(env("CADENZA_ENV", "production", "JWT_SECRET", "segreto-vero")); err != nil {
		t.Errorf("produzione con JWT_SECRET: %v", err)
	}
}

func TestLoadTenantURL(t *testing.T) {
	u, err := LoadTenantURL(env())
	if err != nil {
		t.Fatal(err)
	}
	if u.Domain.Base() != "localhost" || u.Scheme != "http" || u.Port != 5173 {
		t.Errorf("sviluppo: %+v", u)
	}
	u, err = LoadTenantURL(env("CADENZA_ENV", "production", "TENANT_BASE_DOMAIN", "cadenza.it"))
	if err != nil {
		t.Fatal(err)
	}
	if u.Domain.Base() != "cadenza.it" || u.Scheme != "https" || u.Port != 0 {
		t.Errorf("produzione: %+v", u)
	}
	for _, c := range [][]string{
		{"CADENZA_ENV", "production"},
		{"TENANT_PUBLIC_SCHEME", "ftp"},
		{"TENANT_PUBLIC_PORT", "70000"},
		{"TENANT_BASE_DOMAIN", "cadenza.it:443"},
	} {
		if _, err := LoadTenantURL(env(c...)); err == nil {
			t.Errorf("%v accettata", c)
		}
	}
}

func TestLoadSecurityMail(t *testing.T) {
	s, err := LoadSecurityMail(env("SMTP_HOST", "smtp.example.it", "SMTP_FROM", "Segreteria <s@example.it>"))
	if err != nil {
		t.Fatal(err)
	}
	if !s.Enabled || s.Timeout != 5*time.Second || s.SMTP.Host != "smtp.example.it" || s.SMTP.Port != 587 ||
		s.SMTP.FromName != "Segreteria" || s.SMTP.FromAddress != "s@example.it" {
		t.Errorf("%+v", s)
	}
	for _, c := range [][2]string{{"SECURITY_MAIL_TIMEOUT", "1m"}, {"SECURITY_MAIL_SYNC", "x"}, {"SMTP_FROM", "<<"}} {
		if _, err := LoadSecurityMail(env(c[0], c[1])); err == nil {
			t.Errorf("%s=%q accettata", c[0], c[1])
		}
	}
}
