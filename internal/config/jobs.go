package config

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/tenancy"
)

// Default dei job pianificati del worker. Intervalli e soglie sono quelli
// della 1.x: reminderScheduler ogni 5 minuti (TICK_MS), retentionScheduler
// alle 03:00 nel fuso dell'istituto (TICK_HOUR), CHECKIN_EARLY_MINUTES,
// GHOST_GRACE_MINUTES, WAITLIST_CLAIM_MINUTES e
// GDPR_AUDIT_LOG_RETENTION_DAYS di lib/config.js.
const (
	DefaultJobsReminderTick     = 5 * time.Minute
	DefaultJobsRetentionHour    = 3
	DefaultJobsRetentionMinute  = 0
	DefaultJobsPoll             = 30 * time.Second
	DefaultJobsLeaseTTL         = 10 * time.Minute
	DefaultJobsConcurrency      = 2
	DefaultCheckInEarlyMinutes  = 5
	DefaultGhostGraceMinutes    = 15
	DefaultWaitlistClaimMinutes = 30
	DefaultAuditRetentionDays   = 730
	DefaultAuditArchiveDir      = "backups/audit"
)

// Jobs regola i job pianificati del worker (vedi cmd/worker).
//
// Stessa politica del resto del pacchetto: variabile assente o vuota →
// default; presente ma non valida → errore. AuditArchiveHMACKey è un segreto:
// mai nei log né in String().
type Jobs struct {
	// Enabled accende i job (JOBS_ENABLED, default true). Spenti, il worker
	// spedisce solo la coda delle mail.
	Enabled bool
	// ReminderTick è l'intervallo del job "reminder": promemoria, check-in
	// mancati, prestiti, lista d'attesa (JOBS_REMINDER_TICK, 1m–1h,
	// default 5m come TICK_MS della 1.x).
	ReminderTick time.Duration
	// RetentionHour e RetentionMinute sono l'orario del job "retention" nel
	// fuso dell'istituto (JOBS_RETENTION_HOUR 0–23, default 3;
	// JOBS_RETENTION_MINUTE 0–59, default 0).
	RetentionHour, RetentionMinute int
	// Poll è ogni quanto un istituto controlla i suoi turni (JOBS_POLL,
	// 1s–5m, default 30s): il ritardo massimo di un job dovuto.
	Poll time.Duration
	// LeaseTTL è la durata del turno preso da un worker (JOBS_LEASE_TTL,
	// 1m–1h, default 10m), rinnovato ogni terzo: se il worker cade, un altro
	// riprende il job dopo al più LeaseTTL.
	LeaseTTL time.Duration
	// Concurrency è il numero di job eseguiti in parallelo fra tutti gli
	// istituti (JOBS_CONCURRENCY, 1–100, default 2).
	Concurrency int

	// CheckInEarlyMinutes e GhostGraceMinutes sono le soglie del check-in
	// (CHECKIN_EARLY_MINUTES 0–60, default 5; GHOST_GRACE_MINUTES 1–120,
	// default 15).
	CheckInEarlyMinutes, GhostGraceMinutes int
	// WaitlistClaim è la finestra di conferma dell'avvisato
	// (WAITLIST_CLAIM_MINUTES, 5–1440 minuti, default 30).
	WaitlistClaim time.Duration
	// AuditRetentionDays è la conservazione del registro di audit
	// (GDPR_AUDIT_LOG_RETENTION_DAYS, 30–3650, default 730).
	AuditRetentionDays int
	// AuditArchiveDir è la cartella degli archivi firmati del registro di
	// audit, una sottocartella per istituto (AUDIT_ARCHIVE_DIR, default
	// "backups/audit" come la 1.x).
	AuditArchiveDir string
	// AuditArchiveHMACKey firma gli archivi: AUDIT_ARCHIVE_HMAC_KEY o, come
	// la 1.x, l'hex di SHA-256(JWT_SECRET). In produzione serve uno dei due.
	AuditArchiveHMACKey string
}

// String descrive la configurazione dei job senza segreti.
func (j Jobs) String() string {
	return fmt.Sprintf("enabled=%t reminderTick=%s retention=%02d:%02d poll=%s leaseTTL=%s concurrency=%d "+
		"checkInEarly=%d ghostGrace=%d waitlistClaim=%s auditRetentionDays=%d auditArchiveDir=%s",
		j.Enabled, j.ReminderTick, j.RetentionHour, j.RetentionMinute, j.Poll, j.LeaseTTL, j.Concurrency,
		j.CheckInEarlyMinutes, j.GhostGraceMinutes, j.WaitlistClaim, j.AuditRetentionDays, j.AuditArchiveDir)
}

// LoadJobs legge la configurazione dei job del worker con getenv.
func LoadJobs(getenv func(string) string) (Jobs, error) {
	r := reader{getenv: getenv}
	var j Jobs
	prod := Env(r.enum("CADENZA_ENV", string(EnvDevelopment), string(EnvDevelopment), string(EnvProduction))) == EnvProduction

	j.Enabled = r.bool("JOBS_ENABLED", true)
	j.ReminderTick = r.duration("JOBS_REMINDER_TICK", DefaultJobsReminderTick, time.Minute, time.Hour)
	j.RetentionHour = r.int("JOBS_RETENTION_HOUR", DefaultJobsRetentionHour, 0, 23)
	j.RetentionMinute = r.int("JOBS_RETENTION_MINUTE", DefaultJobsRetentionMinute, 0, 59)
	j.Poll = r.duration("JOBS_POLL", DefaultJobsPoll, time.Second, 5*time.Minute)
	j.LeaseTTL = r.duration("JOBS_LEASE_TTL", DefaultJobsLeaseTTL, time.Minute, time.Hour)
	j.Concurrency = r.int("JOBS_CONCURRENCY", DefaultJobsConcurrency, 1, 100)

	j.CheckInEarlyMinutes = r.int("CHECKIN_EARLY_MINUTES", DefaultCheckInEarlyMinutes, 0, 60)
	j.GhostGraceMinutes = r.int("GHOST_GRACE_MINUTES", DefaultGhostGraceMinutes, 1, 120)
	j.WaitlistClaim = time.Duration(r.int("WAITLIST_CLAIM_MINUTES", DefaultWaitlistClaimMinutes, 5, 1440)) * time.Minute
	j.AuditRetentionDays = r.int("GDPR_AUDIT_LOG_RETENTION_DAYS", DefaultAuditRetentionDays, 30, 3650)
	j.AuditArchiveDir = r.str("AUDIT_ARCHIVE_DIR", DefaultAuditArchiveDir)

	// getAuditArchiveHmacKey della 1.x: chiave dedicata o derivata dal
	// segreto dei JWT.
	if v := getenv("AUDIT_ARCHIVE_HMAC_KEY"); v != "" {
		j.AuditArchiveHMACKey = v
	} else if secret, err := auth.ResolveSecret(getenv("JWT_SECRET"), prod); err != nil {
		r.errs = append(r.errs, &Error{Var: "AUDIT_ARCHIVE_HMAC_KEY",
			Msg: "in produzione serve AUDIT_ARCHIVE_HMAC_KEY o JWT_SECRET: " + err.Error(), Err: err})
	} else {
		sum := sha256.Sum256(secret)
		j.AuditArchiveHMACKey = hex.EncodeToString(sum[:])
	}

	if len(r.errs) > 0 {
		return Jobs{}, errors.Join(r.errs...)
	}
	return j, nil
}

// TenantURL è l'origine pubblica degli istituti (il FRONTEND_URL della 1.x,
// uno per istituto): <schema>://<slug>.<TENANT_BASE_DOMAIN>[:porta].
type TenantURL struct {
	// Domain viene da TENANT_BASE_DOMAIN (default "localhost" in sviluppo,
	// obbligatoria in produzione), come in Core.
	Domain tenancy.Domain
	// Scheme viene da TENANT_PUBLIC_SCHEME: https o http (default https in
	// produzione, http in sviluppo).
	Scheme string
	// Port viene da TENANT_PUBLIC_PORT (0–65535; 0 = porta implicita dello
	// schema). Default 0 in produzione, 5173 (Vite) in sviluppo.
	Port int
}

// DefaultDevPublicPort è la porta del frontend di sviluppo (Vite).
const DefaultDevPublicPort = 5173

// LoadTenantURL legge l'origine pubblica degli istituti. La usano il core
// (link delle mail e redirect) e il worker (mail dei job).
func LoadTenantURL(getenv func(string) string) (TenantURL, error) {
	r := reader{getenv: getenv}
	var u TenantURL
	prod := Env(r.enum("CADENZA_ENV", string(EnvDevelopment), string(EnvDevelopment), string(EnvProduction))) == EnvProduction
	if r.mode() == ModeSelfHost {
		// Un solo istituto: l'origine è PUBLIC_URL.
		s := r.selfHost()
		if len(r.errs) > 0 {
			return TenantURL{}, errors.Join(r.errs...)
		}
		return TenantURL{Domain: s.Domain, Scheme: s.Scheme, Port: s.Port}, nil
	}
	domainDefault, schemeDefault, portDefault := DefaultDevBaseDomain, "http", DefaultDevPublicPort
	if prod {
		domainDefault, schemeDefault, portDefault = "", "https", 0
	}
	if base := r.str("TENANT_BASE_DOMAIN", domainDefault); base == "" {
		r.fail("TENANT_BASE_DOMAIN", "obbligatoria in produzione")
	} else if d, err := tenancy.ParseDomain(base); err != nil {
		r.fail("TENANT_BASE_DOMAIN", err.Error())
	} else {
		u.Domain = d
	}
	u.Scheme = r.enum("TENANT_PUBLIC_SCHEME", schemeDefault, "https", "http")
	u.Port = r.int("TENANT_PUBLIC_PORT", portDefault, 0, 65535)
	if len(r.errs) > 0 {
		return TenantURL{}, errors.Join(r.errs...)
	}
	return u, nil
}

// SecurityMail regola l'invio sincrono delle mail di sicurezza dal core
// (codici 2FA, reset password): il server SMTP di ripiego SMTP_* (lo stesso
// del worker), la chiave delle password in mail_settings e il tempo massimo
// dell'invio.
type SecurityMail struct {
	// Enabled accende l'invio sincrono (SECURITY_MAIL_SYNC, default true):
	// spento, le mail di sicurezza vanno solo in coda.
	Enabled bool
	// Timeout limita connessione e invio (SECURITY_MAIL_TIMEOUT, 1s–30s,
	// default 5s): oltre, la mail resta in coda per il worker.
	Timeout time.Duration
	// SMTP è il ripiego SMTP_* come in Worker.
	SMTP SMTPEnv
}

// DefaultSecurityMailTimeout è il tempo concesso all'invio sincrono.
const DefaultSecurityMailTimeout = 5 * time.Second

// LoadSecurityMail legge la configurazione dell'invio sincrono del core.
func LoadSecurityMail(getenv func(string) string) (SecurityMail, error) {
	r := reader{getenv: getenv}
	var s SecurityMail
	s.Enabled = r.bool("SECURITY_MAIL_SYNC", true)
	s.Timeout = r.duration("SECURITY_MAIL_TIMEOUT", DefaultSecurityMailTimeout, time.Second, 30*time.Second)
	s.SMTP = readSMTPEnv(&r)
	if len(r.errs) > 0 {
		return SecurityMail{}, errors.Join(r.errs...)
	}
	return s, nil
}

// readSMTPEnv legge le variabili SMTP_* come LoadWorker (readConfig di
// services/emailService.js).
func readSMTPEnv(r *reader) SMTPEnv {
	var s SMTPEnv
	s.Host = r.raw("SMTP_HOST")
	s.Port = r.int("SMTP_PORT", DefaultSMTPPort, 1, 65535)
	s.Secure = r.enum("SMTP_SECURE", "false", "true", "false") == "true"
	s.User = r.raw("SMTP_USER")
	s.Password = r.getenv("SMTP_PASS") // segreto: senza trim, come la 1.x
	from := r.str("SMTP_FROM", DefaultSMTPFrom)
	if addr, err := ParseMailFrom(from); err != nil {
		r.fail("SMTP_FROM", fmt.Sprintf("%q non è un indirizzo valido (es. \"Cadenza <noreply@example.it>\")", from))
	} else {
		s.FromName, s.FromAddress = addr.Name, addr.Address
	}
	return s
}
