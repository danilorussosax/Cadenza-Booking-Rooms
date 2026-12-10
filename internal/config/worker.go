package config

import (
	"errors"
	"fmt"
	"net/mail"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
)

// Default del processo worker (invio delle mail di mail_outbox). Tick, batch,
// lease, backoff massimo e retention sono i valori fissi della 1.x
// (services/mailOutboxScheduler.js, MAIL_OUTBOX_RETENTION_DAYS di
// lib/config.js).
const (
	DefaultWorkerTenantMaxConns    = 16
	DefaultMailOutboxTick          = 15 * time.Second
	DefaultMailOutboxBatchSize     = 20
	DefaultMailOutboxClaimTTL      = 5 * time.Minute
	DefaultMailOutboxMaxBackoff    = time.Hour
	DefaultMailOutboxRetentionDays = 30
	DefaultMailOutboxPruneEvery    = time.Hour
	DefaultMailWorkerConcurrency   = 4
	DefaultWorkerRegistryRefresh   = 30 * time.Second
	DefaultSMTPPort                = 587
	DefaultSMTPTimeout             = 10 * time.Second
	// DefaultSMTPFrom è il mittente predefinito della 1.x.
	DefaultSMTPFrom = "Cadenza <noreply@cadenza.local>"
)

// Worker è la configurazione del processo worker.
//
// Stessa politica di Core: variabile assente o vuota → default; presente ma
// non valida → errore e avvio fallito. I segreti (PLATFORM_DATABASE_URL,
// TENANT_DSN_TEMPLATE, SETTINGS_ENCRYPTION_KEY, JWT_SECRET, SMTP_PASS) non
// compaiono mai nei messaggi d'errore né in String().
type Worker struct {
	// Env viene da CADENZA_ENV: development (default) o production.
	Env Env

	// PlatformDatabaseURL è la DSN del registro (PLATFORM_DATABASE_URL,
	// obbligatoria); PlatformMaxConns il suo pool (PLATFORM_DB_MAX_CONNS,
	// 1–100, default 4).
	PlatformDatabaseURL string
	PlatformMaxConns    int32

	// SecretStore e TenantDSNTemplate come in Core (TENANT_SECRET_STORE,
	// TENANT_DSN_TEMPLATE).
	SecretStore       string
	TenantDSNTemplate string

	// TenantPools come in Core, con le stesse variabili TENANT_DB_*; il
	// tetto globale predefinito è più basso (16): il worker tiene una
	// connessione solo per le singole query.
	TenantPools TenantPools

	// SettingsEncryptionKey è il segreto da cui si deriva la chiave AES della
	// password SMTP in mail_settings, come lib/crypto.js e lib/secrets.js:
	// SETTINGS_ENCRYPTION_KEY, obbligatoria in produzione; fuori produzione
	// ricade su JWT_SECRET (e questo sul default insicuro di sviluppo).
	SettingsEncryptionKey string

	// Outbox è il tuning della coda.
	Outbox MailOutbox

	// SMTP è il server di ripiego dalle variabili SMTP_* della 1.x, usato
	// per gli istituti senza mail_settings abilitata. Host vuoto = nessun
	// ripiego: quegli istituti accumulano la coda senza inviare.
	SMTP SMTPEnv
}

// MailOutbox regola il worker della coda mail_outbox.
type MailOutbox struct {
	// Tick è l'attesa fra due giri di un istituto senza arretrati
	// (MAIL_OUTBOX_TICK, 1s–1h, default 15s).
	Tick time.Duration
	// BatchSize è il numero di righe prelevate per giro e per istituto
	// (MAIL_OUTBOX_BATCH_SIZE, 1–500, default 20).
	BatchSize int
	// ClaimTTL è la durata del lease su una riga prelevata
	// (MAIL_OUTBOX_CLAIM_TTL, 30s–1h, default 5m): deve coprire un batch
	// intero, cioè (BatchSize+2) × SMTP_TIMEOUT (connessione compresa).
	ClaimTTL time.Duration
	// MaxBackoff è il tetto dell'attesa fra due tentativi
	// (MAIL_OUTBOX_MAX_BACKOFF, 1m–24h, default 1h).
	MaxBackoff time.Duration
	// RetentionDays è l'età oltre cui le righe 'sent' si eliminano
	// (MAIL_OUTBOX_RETENTION_DAYS, 1–3650, default 30, come la 1.x).
	RetentionDays int
	// PruneEvery è l'intervallo della pulizia per istituto
	// (MAIL_OUTBOX_PRUNE_EVERY, 1m–24h, default 1h).
	PruneEvery time.Duration
	// Concurrency è il numero di istituti serviti in parallelo
	// (MAIL_WORKER_CONCURRENCY, 1–100, default 4, ≤ TENANT_DB_MAX_CONNS).
	Concurrency int
	// RegistryRefresh è l'intervallo di rilettura degli istituti attivi
	// (WORKER_REGISTRY_REFRESH, 1s–1h, default 30s).
	RegistryRefresh time.Duration
	// SMTPTimeout limita connessione e singolo invio (SMTP_TIMEOUT,
	// 1s–5m, default 10s, il socketTimeout della 1.x).
	SMTPTimeout time.Duration
}

// SMTPEnv è il server SMTP di ripiego (variabili SMTP_* della 1.x).
type SMTPEnv struct {
	Host     string // SMTP_HOST
	Port     int    // SMTP_PORT, 1–65535, default 587
	Secure   bool   // SMTP_SECURE: "true" = TLS implicito, "false" (default) = STARTTLS se offerto
	User     string // SMTP_USER
	Password string // SMTP_PASS: segreto, mai nei log
	// FromName e FromAddress vengono da SMTP_FROM (default
	// "Cadenza <noreply@cadenza.local>").
	FromName    string
	FromAddress string
}

// Production dice se il processo gira in produzione.
func (c Worker) Production() bool { return c.Env == EnvProduction }

// String descrive la configurazione senza segreti, per il log d'avvio.
func (c Worker) String() string {
	o := c.Outbox
	smtp := "nessuno"
	if c.SMTP.Host != "" {
		smtp = fmt.Sprintf("%s:%d secure=%t", c.SMTP.Host, c.SMTP.Port, c.SMTP.Secure)
	}
	return fmt.Sprintf("env=%s secretStore=%s platformMaxConns=%d tenantMaxConns=%d tenantMaxConnsPerTenant=%d "+
		"tick=%s batch=%d claimTTL=%s maxBackoff=%s retentionDays=%d pruneEvery=%s concurrency=%d "+
		"registryRefresh=%s smtpTimeout=%s smtpEnv=%s",
		c.Env, c.SecretStore, c.PlatformMaxConns, c.TenantPools.MaxConns, c.TenantPools.MaxConnsPerTenant,
		o.Tick, o.BatchSize, o.ClaimTTL, o.MaxBackoff, o.RetentionDays, o.PruneEvery, o.Concurrency,
		o.RegistryRefresh, o.SMTPTimeout, smtp)
}

// LoadWorker legge la configurazione del worker con getenv (di solito
// os.Getenv). Restituisce tutti gli errori trovati, uniti con errors.Join;
// ognuno è un *Error.
func LoadWorker(getenv func(string) string) (Worker, error) {
	r := reader{getenv: getenv}
	var c Worker

	c.Env = Env(r.enum("CADENZA_ENV", string(EnvDevelopment), string(EnvDevelopment), string(EnvProduction)))

	c.PlatformDatabaseURL = r.required("PLATFORM_DATABASE_URL")
	if c.PlatformDatabaseURL != "" {
		if _, err := pgxpool.ParseConfig(c.PlatformDatabaseURL); err != nil {
			r.fail("PLATFORM_DATABASE_URL", "DSN non valida") // il dettaglio può contenere la password
		}
	}
	c.PlatformMaxConns = int32(r.int("PLATFORM_DB_MAX_CONNS", DefaultPlatformMaxConns, 1, 100))

	c.SecretStore = r.enum("TENANT_SECRET_STORE", SecretStoreDSNTemplate, SecretStoreDSNTemplate)
	if c.SecretStore == SecretStoreDSNTemplate {
		c.TenantDSNTemplate = r.required("TENANT_DSN_TEMPLATE")
		if c.TenantDSNTemplate != "" {
			if err := ValidateDSNTemplate(c.TenantDSNTemplate); err != nil {
				r.fail("TENANT_DSN_TEMPLATE", err.Error())
			}
		}
	}

	p := &c.TenantPools
	p.MaxConns = r.int("TENANT_DB_MAX_CONNS", DefaultWorkerTenantMaxConns, 1, 1000)
	p.MaxConnsPerTenant = r.int("TENANT_DB_MAX_CONNS_PER_TENANT", DefaultTenantMaxConnsPer, 1, 100)
	if p.MaxConnsPerTenant > p.MaxConns {
		r.fail("TENANT_DB_MAX_CONNS_PER_TENANT", fmt.Sprintf("%d supera TENANT_DB_MAX_CONNS=%d", p.MaxConnsPerTenant, p.MaxConns))
	}
	p.AcquireTimeout = r.duration("TENANT_DB_ACQUIRE_TIMEOUT", DefaultTenantAcquireTimeout, 10*time.Millisecond, time.Minute)
	p.IdleTimeout = r.duration("TENANT_DB_POOL_IDLE_TIMEOUT", DefaultTenantPoolIdle, time.Second, 24*time.Hour)
	p.ConnIdleTime = r.duration("TENANT_DB_CONN_IDLE_TIME", DefaultTenantConnIdle, time.Second, 24*time.Hour)
	p.ConnMaxLifetime = r.duration("TENANT_DB_CONN_MAX_LIFETIME", DefaultTenantConnLifetime, time.Second, 7*24*time.Hour)

	// Chiave delle impostazioni: getSettingsEncryptionSecret di lib/secrets.js.
	if v := getenv("SETTINGS_ENCRYPTION_KEY"); v != "" {
		c.SettingsEncryptionKey = v
	} else if c.Production() {
		r.fail("SETTINGS_ENCRYPTION_KEY", "obbligatoria in produzione (es. openssl rand -hex 64)")
	} else {
		// Fuori produzione ripiega su JWT_SECRET come la 1.x.
		secret, err := auth.ResolveSecret(getenv("JWT_SECRET"), false)
		if err != nil {
			r.errs = append(r.errs, &Error{Var: "JWT_SECRET", Msg: err.Error(), Err: err})
		}
		c.SettingsEncryptionKey = string(secret)
	}

	o := &c.Outbox
	o.Tick = r.duration("MAIL_OUTBOX_TICK", DefaultMailOutboxTick, time.Second, time.Hour)
	o.BatchSize = r.int("MAIL_OUTBOX_BATCH_SIZE", DefaultMailOutboxBatchSize, 1, 500)
	o.ClaimTTL = r.duration("MAIL_OUTBOX_CLAIM_TTL", DefaultMailOutboxClaimTTL, 30*time.Second, time.Hour)
	o.MaxBackoff = r.duration("MAIL_OUTBOX_MAX_BACKOFF", DefaultMailOutboxMaxBackoff, time.Minute, 24*time.Hour)
	o.RetentionDays = r.int("MAIL_OUTBOX_RETENTION_DAYS", DefaultMailOutboxRetentionDays, 1, 3650)
	o.PruneEvery = r.duration("MAIL_OUTBOX_PRUNE_EVERY", DefaultMailOutboxPruneEvery, time.Minute, 24*time.Hour)
	o.Concurrency = r.int("MAIL_WORKER_CONCURRENCY", DefaultMailWorkerConcurrency, 1, 100)
	if o.Concurrency > p.MaxConns {
		r.fail("MAIL_WORKER_CONCURRENCY", fmt.Sprintf("%d supera TENANT_DB_MAX_CONNS=%d", o.Concurrency, p.MaxConns))
	}
	o.RegistryRefresh = r.duration("WORKER_REGISTRY_REFRESH", DefaultWorkerRegistryRefresh, time.Second, time.Hour)
	o.SMTPTimeout = r.duration("SMTP_TIMEOUT", DefaultSMTPTimeout, time.Second, 5*time.Minute)
	if need := time.Duration(o.BatchSize+2) * o.SMTPTimeout; o.ClaimTTL < need {
		// Un lease più corto di un batch potrebbe scadere a metà invio e far
		// riprendere la riga da un'altra istanza.
		r.fail("MAIL_OUTBOX_CLAIM_TTL", fmt.Sprintf("%s < (MAIL_OUTBOX_BATCH_SIZE+2) × SMTP_TIMEOUT = %s", o.ClaimTTL, need))
	}

	// Ripiego SMTP_* di readConfig in services/emailService.js.
	s := &c.SMTP
	s.Host = r.raw("SMTP_HOST")
	s.Port = r.int("SMTP_PORT", DefaultSMTPPort, 1, 65535)
	s.Secure = r.enum("SMTP_SECURE", "false", "true", "false") == "true"
	s.User = r.raw("SMTP_USER")
	s.Password = getenv("SMTP_PASS") // segreto: senza trim, come la 1.x
	from := r.str("SMTP_FROM", DefaultSMTPFrom)
	if addr, err := ParseMailFrom(from); err != nil {
		r.fail("SMTP_FROM", fmt.Sprintf("%q non è un indirizzo valido (es. \"Cadenza <noreply@example.it>\")", from))
	} else {
		s.FromName, s.FromAddress = addr.Name, addr.Address
	}

	if len(r.errs) > 0 {
		return Worker{}, errors.Join(r.errs...)
	}
	return c, nil
}

// ParseMailFrom interpreta un mittente nel formato di nodemailer: un
// indirizzo semplice o "Nome <indirizzo>".
func ParseMailFrom(s string) (*mail.Address, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, errors.New("mittente vuoto")
	}
	return mail.ParseAddress(s)
}
