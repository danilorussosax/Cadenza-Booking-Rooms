// Package config legge la configurazione del processo core dalle variabili
// d'ambiente, una volta sola all'avvio.
//
// Politica, la stessa di backend/lib/config.js della 1.x: variabile assente o
// vuota → valore di default; presente ma non valida (non numerica, fuori dai
// limiti, durata malformata, valore fuori elenco) → errore e avvio fallito.
// Nessun ripiego silenzioso. Load raccoglie tutti gli errori insieme, così chi
// avvia il processo li vede in un colpo solo.
//
// I valori segreti (PLATFORM_DATABASE_URL, TENANT_DSN_TEMPLATE, JWT_SECRET)
// non compaiono mai nei messaggi d'errore né in String().
package config

import (
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/tenancy"
)

// Env è l'ambiente di esecuzione (CADENZA_ENV).
type Env string

// Ambienti ammessi.
const (
	EnvDevelopment Env = "development"
	EnvProduction  Env = "production"
)

// Default delle variabili facoltative.
const (
	DefaultAddr                 = ":3100"
	DefaultDevBaseDomain        = "localhost"
	DefaultPlatformMaxConns     = 4
	DefaultTenantMaxConns       = 40
	DefaultTenantMaxConnsPer    = 4
	DefaultTenantAcquireTimeout = 5 * time.Second
	DefaultTenantPoolIdle       = 5 * time.Minute
	DefaultTenantConnIdle       = time.Minute
	DefaultTenantConnLifetime   = 30 * time.Minute
	DefaultRegistryCacheTTL     = 30 * time.Second
	DefaultRegistryNegativeTTL  = 5 * time.Second
)

// Core è la configurazione del processo core.
type Core struct {
	// Env viene da CADENZA_ENV: development (default) o production.
	Env Env
	// Addr è l'indirizzo di ascolto (CORE_ADDR, default :3100).
	Addr string

	// Mode viene da CADENZA_MODE (saas o selfhost, default della build).
	// In selfhost BaseDomain è il dominio a istituto singolo di SelfHost
	// (PUBLIC_URL) e TENANT_BASE_DOMAIN non si usa.
	Mode     Mode
	SelfHost SelfHost

	// PlatformDatabaseURL è la DSN del registro cadenza_platform
	// (PLATFORM_DATABASE_URL, obbligatoria). Contiene credenziali: mai nei log.
	PlatformDatabaseURL string
	// PlatformMaxConns è il massimo di connessioni al registro
	// (PLATFORM_DB_MAX_CONNS, 1–100, default 4).
	PlatformMaxConns int32

	// BaseDomain è il dominio base degli istituti (TENANT_BASE_DOMAIN):
	// <slug>.<dominio>. In sviluppo il default è "localhost"; in produzione
	// è obbligatorio.
	BaseDomain tenancy.Domain
	// TrustForwardedHost legge l'host da X-Forwarded-Host
	// (TRUST_FORWARDED_HOST, true/false, default false). Vedi i rischi in
	// tenancy.Options.
	TrustForwardedHost bool

	// SecretStore è il tipo di archivio delle credenziali dei DB tenant
	// (TENANT_SECRET_STORE). Oggi esiste solo "dsn-template", provvisorio.
	SecretStore string
	// TenantDSNTemplate è il modello di DSN con il segnaposto {db}
	// (TENANT_DSN_TEMPLATE, obbligatorio con dsn-template). Contiene
	// credenziali: mai nei log.
	TenantDSNTemplate string

	// Pool dei database degli istituti.
	TenantPools TenantPools

	// RegistryCacheTTL è la durata di un istituto in cache
	// (REGISTRY_CACHE_TTL, default 30s); RegistryCacheNegativeTTL quella di
	// un host sconosciuto (REGISTRY_CACHE_NEGATIVE_TTL, default 5s).
	RegistryCacheTTL         time.Duration
	RegistryCacheNegativeTTL time.Duration

	// JWTSecret viene da JWT_SECRET con le regole di auth.ResolveSecret.
	JWTSecret []byte
	// JWTTTL viene da JWT_EXPIRES_IN (formato `ms`, default 2h).
	JWTTTL time.Duration
	// TwoFAGraceDays viene da TWO_FA_GRACE_DAYS (0–90, default 7).
	TwoFAGraceDays int
	// BcryptCost viene da BCRYPT_COST (4–15, default 12).
	BcryptCost int
}

// TenantPools configura platform.PoolManager e i pool pgx dei tenant.
type TenantPools struct {
	// MaxConns è il tetto di connessioni in uso nel processo, sommando tutti
	// gli istituti (TENANT_DB_MAX_CONNS, 1–1000, default 40).
	MaxConns int
	// MaxConnsPerTenant è il tetto per istituto, anche MaxConns del pool pgx
	// (TENANT_DB_MAX_CONNS_PER_TENANT, 1–100, default 4, ≤ MaxConns).
	MaxConnsPerTenant int
	// AcquireTimeout è l'attesa massima di una connessione per richiesta
	// (TENANT_DB_ACQUIRE_TIMEOUT, default 5s).
	AcquireTimeout time.Duration
	// IdleTimeout chiude il pool di un istituto inattivo
	// (TENANT_DB_POOL_IDLE_TIMEOUT, default 5m).
	IdleTimeout time.Duration
	// ConnIdleTime chiude la singola connessione inattiva
	// (TENANT_DB_CONN_IDLE_TIME, default 1m).
	ConnIdleTime time.Duration
	// ConnMaxLifetime ricicla le connessioni (TENANT_DB_CONN_MAX_LIFETIME,
	// default 30m).
	ConnMaxLifetime time.Duration
}

// Production dice se il processo gira in produzione.
func (c Core) Production() bool { return c.Env == EnvProduction }

// String descrive la configurazione senza segreti, per il log d'avvio.
func (c Core) String() string {
	mode := c.Mode
	if mode == "" {
		mode = ModeSaaS
	}
	return fmt.Sprintf("env=%s mode=%s addr=%s domain=%s trustForwardedHost=%t secretStore=%s "+
		"platformMaxConns=%d tenantMaxConns=%d tenantMaxConnsPerTenant=%d acquireTimeout=%s "+
		"poolIdle=%s registryTTL=%s registryNegativeTTL=%s jwtTTL=%s",
		c.Env, mode, c.Addr, c.BaseDomain.Base(), c.TrustForwardedHost, c.SecretStore,
		c.PlatformMaxConns, c.TenantPools.MaxConns, c.TenantPools.MaxConnsPerTenant,
		c.TenantPools.AcquireTimeout, c.TenantPools.IdleTimeout,
		c.RegistryCacheTTL, c.RegistryCacheNegativeTTL, c.JWTTTL)
}

// Error è un errore di configurazione: l'avvio deve fallire.
type Error struct {
	Var string // nome della variabile
	Msg string // motivo, senza il valore se è un segreto
	Err error  // causa, se c'è (es. auth.ErrInsecureSecret)
}

func (e *Error) Error() string { return "config: " + e.Var + ": " + e.Msg }

// Unwrap restituisce la causa.
func (e *Error) Unwrap() error { return e.Err }

// Load legge la configurazione con getenv (di solito os.Getenv). Restituisce
// tutti gli errori trovati, uniti con errors.Join; ognuno è un *Error.
func Load(getenv func(string) string) (Core, error) {
	r := reader{getenv: getenv}
	var c Core

	c.Env = Env(r.enum("CADENZA_ENV", string(EnvDevelopment), string(EnvDevelopment), string(EnvProduction)))
	c.Addr = r.addr("CORE_ADDR", DefaultAddr)

	c.PlatformDatabaseURL = r.required("PLATFORM_DATABASE_URL")
	if c.PlatformDatabaseURL != "" {
		if _, err := pgxpool.ParseConfig(c.PlatformDatabaseURL); err != nil {
			// Il messaggio di pgx può contenere la DSN: non propagarlo.
			r.fail("PLATFORM_DATABASE_URL", "DSN non valida")
		}
	}
	c.PlatformMaxConns = int32(r.int("PLATFORM_DB_MAX_CONNS", DefaultPlatformMaxConns, 1, 100))

	c.Mode = r.mode()
	if c.Mode == ModeSelfHost {
		c.SelfHost = r.selfHost()
		c.BaseDomain = c.SelfHost.Domain
	} else {
		domainDefault := DefaultDevBaseDomain
		if c.Env == EnvProduction {
			domainDefault = "" // in produzione un dominio di sviluppo non va bene
		}
		if base := r.str("TENANT_BASE_DOMAIN", domainDefault); base == "" {
			r.fail("TENANT_BASE_DOMAIN", "obbligatoria in produzione")
		} else if d, err := tenancy.ParseDomain(base); err != nil {
			r.fail("TENANT_BASE_DOMAIN", err.Error())
		} else {
			c.BaseDomain = d
		}
	}
	c.TrustForwardedHost = r.bool("TRUST_FORWARDED_HOST", false)

	c.SecretStore = r.enum("TENANT_SECRET_STORE", SecretStoreDSNTemplate, SecretStoreDSNTemplate)
	if c.SecretStore == SecretStoreDSNTemplate {
		c.TenantDSNTemplate = r.tenantDSNTemplate(c.PlatformDatabaseURL, c.Mode == ModeSelfHost)
	}

	p := &c.TenantPools
	p.MaxConns = r.int("TENANT_DB_MAX_CONNS", DefaultTenantMaxConns, 1, 1000)
	p.MaxConnsPerTenant = r.int("TENANT_DB_MAX_CONNS_PER_TENANT", DefaultTenantMaxConnsPer, 1, 100)
	if p.MaxConnsPerTenant > p.MaxConns {
		r.fail("TENANT_DB_MAX_CONNS_PER_TENANT", fmt.Sprintf("%d supera TENANT_DB_MAX_CONNS=%d", p.MaxConnsPerTenant, p.MaxConns))
	}
	p.AcquireTimeout = r.duration("TENANT_DB_ACQUIRE_TIMEOUT", DefaultTenantAcquireTimeout, 10*time.Millisecond, time.Minute)
	p.IdleTimeout = r.duration("TENANT_DB_POOL_IDLE_TIMEOUT", DefaultTenantPoolIdle, time.Second, 24*time.Hour)
	p.ConnIdleTime = r.duration("TENANT_DB_CONN_IDLE_TIME", DefaultTenantConnIdle, time.Second, 24*time.Hour)
	p.ConnMaxLifetime = r.duration("TENANT_DB_CONN_MAX_LIFETIME", DefaultTenantConnLifetime, time.Second, 7*24*time.Hour)

	c.RegistryCacheTTL = r.duration("REGISTRY_CACHE_TTL", DefaultRegistryCacheTTL, time.Second, time.Hour)
	c.RegistryCacheNegativeTTL = r.duration("REGISTRY_CACHE_NEGATIVE_TTL", DefaultRegistryNegativeTTL, 100*time.Millisecond, 10*time.Minute)

	// JWT_SECRET: si passa il valore grezzo, anche vuoto, perché le regole
	// (default di sviluppo, rifiuto in produzione) sono di auth.ResolveSecret.
	secret, err := auth.ResolveSecret(getenv("JWT_SECRET"), c.Production())
	if err != nil {
		// Il messaggio di ResolveSecret non contiene il valore.
		r.errs = append(r.errs, &Error{Var: "JWT_SECRET", Msg: err.Error(), Err: err})
	}
	c.JWTSecret = secret
	if ttl, err := auth.ParseExpiresIn(getenv("JWT_EXPIRES_IN")); err != nil {
		r.fail("JWT_EXPIRES_IN", err.Error())
	} else {
		c.JWTTTL = ttl
	}
	c.TwoFAGraceDays = r.int("TWO_FA_GRACE_DAYS", auth.DefaultTwoFAGraceDays, 0, 90)
	c.BcryptCost = r.int("BCRYPT_COST", auth.DefaultBcryptCost, auth.MinBcryptCost, auth.MaxBcryptCost)

	if len(r.errs) > 0 {
		return Core{}, errors.Join(r.errs...)
	}
	return c, nil
}

// reader legge le variabili e accumula gli errori.
type reader struct {
	getenv func(string) string
	errs   []error
}

func (r *reader) fail(name, msg string) { r.errs = append(r.errs, &Error{Var: name, Msg: msg}) }

// raw restituisce il valore senza spazi ai bordi; "" = assente.
func (r *reader) raw(name string) string { return strings.TrimSpace(r.getenv(name)) }

func (r *reader) str(name, def string) string {
	if v := r.raw(name); v != "" {
		return v
	}
	return def
}

func (r *reader) required(name string) string {
	v := r.raw(name)
	if v == "" {
		r.fail(name, "mancante (richiesta, nessun default)")
	}
	return v
}

func (r *reader) int(name string, def, lo, hi int) int {
	v := r.raw(name)
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	switch {
	case err != nil:
		r.fail(name, fmt.Sprintf("%q non è un intero", v))
		return def
	case n < lo:
		r.fail(name, fmt.Sprintf("%d < minimo %d", n, lo))
		return def
	case n > hi:
		r.fail(name, fmt.Sprintf("%d > massimo %d", n, hi))
		return def
	}
	return n
}

// duration accetta il formato di time.ParseDuration ("500ms", "30s", "5m").
func (r *reader) duration(name string, def, lo, hi time.Duration) time.Duration {
	v := r.raw(name)
	if v == "" {
		return def
	}
	d, err := time.ParseDuration(v)
	switch {
	case err != nil:
		r.fail(name, fmt.Sprintf("%q non è una durata valida (es. \"500ms\", \"30s\", \"5m\")", v))
		return def
	case d < lo:
		r.fail(name, fmt.Sprintf("%s < minimo %s", d, lo))
		return def
	case d > hi:
		r.fail(name, fmt.Sprintf("%s > massimo %s", d, hi))
		return def
	}
	return d
}

func (r *reader) bool(name string, def bool) bool {
	switch v := strings.ToLower(r.raw(name)); v {
	case "":
		return def
	case "true", "1", "yes":
		return true
	case "false", "0", "no":
		return false
	default:
		r.fail(name, fmt.Sprintf("%q non è un booleano (true/false)", v))
		return def
	}
}

func (r *reader) enum(name, def string, allowed ...string) string {
	v := r.raw(name)
	if v == "" {
		return def
	}
	for _, a := range allowed {
		if v == a {
			return v
		}
	}
	r.fail(name, fmt.Sprintf("%q non ammesso (valori: %s)", v, strings.Join(allowed, ", ")))
	return def
}

func (r *reader) addr(name, def string) string {
	v := r.str(name, def)
	_, port, err := net.SplitHostPort(v)
	if err != nil {
		r.fail(name, fmt.Sprintf("%q non è un indirizzo host:porta", v))
		return def
	}
	if n, err := strconv.Atoi(port); err != nil || n < 0 || n > 65535 {
		r.fail(name, fmt.Sprintf("porta non valida in %q", v))
		return def
	}
	return v
}
