package config

import (
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/tenancy"
)

// Default del processo control-plane.
const (
	DefaultControlPlaneAddr     = ":3102"
	DefaultProvisioningLeaseTTL = 2 * time.Minute
	// MinControlPlaneTokenLen è la lunghezza minima del token degli operatori.
	MinControlPlaneTokenLen = 32
)

// ControlPlane è la configurazione del processo control-plane (console SaaS:
// registro degli istituti, provisioning, moduli).
//
// Stessa politica di Core: variabile assente o vuota → default; presente ma
// non valida → errore e avvio fallito. I segreti (PLATFORM_DATABASE_URL,
// PROVISIONING_ADMIN_DATABASE_URL, TENANT_DSN_TEMPLATE, CONTROL_PLANE_TOKEN)
// non compaiono mai nei messaggi d'errore né in String().
type ControlPlane struct {
	// Env viene da CADENZA_ENV: development (default) o production.
	Env Env
	// Addr è l'indirizzo di ascolto (CONTROL_PLANE_ADDR, default :3102).
	Addr string

	// Token è il token statico degli operatori (CONTROL_PLANE_TOKEN,
	// obbligatorio, almeno 32 caratteri). Provvisorio: andrà sostituito da
	// un'autenticazione per operatore.
	Token string

	// PlatformDatabaseURL e PlatformMaxConns come in Core.
	PlatformDatabaseURL string
	PlatformMaxConns    int32

	// AdminDatabaseURL è la DSN di manutenzione del cluster dei tenant, con
	// CREATEROLE e CREATEDB (PROVISIONING_ADMIN_DATABASE_URL). Fuori
	// produzione, se assente, vale PLATFORM_DATABASE_URL sul database
	// "postgres" (come cadenza-dev bootstrap); in produzione è obbligatoria.
	AdminDatabaseURL string

	// BaseDomain dà l'host predefinito di un istituto nuovo: <slug>.<dominio>
	// (TENANT_BASE_DOMAIN, come in Core).
	BaseDomain tenancy.Domain

	// SecretStore e TenantDSNTemplate come in Core (TENANT_SECRET_STORE,
	// TENANT_DSN_TEMPLATE).
	SecretStore       string
	TenantDSNTemplate string

	// LeaseTTL è la durata del lock di provisioning nel registro
	// (PROVISIONING_LEASE_TTL, 10s–1h, default 2m).
	LeaseTTL time.Duration
}

// Production dice se il processo gira in produzione.
func (c ControlPlane) Production() bool { return c.Env == EnvProduction }

// String descrive la configurazione senza segreti, per il log d'avvio.
func (c ControlPlane) String() string {
	return fmt.Sprintf("env=%s addr=%s domain=%s secretStore=%s platformMaxConns=%d leaseTTL=%s",
		c.Env, c.Addr, c.BaseDomain.Base(), c.SecretStore, c.PlatformMaxConns, c.LeaseTTL)
}

// LoadControlPlane legge la configurazione del control-plane con getenv.
// Restituisce tutti gli errori trovati, uniti con errors.Join.
func LoadControlPlane(getenv func(string) string) (ControlPlane, error) {
	r := reader{getenv: getenv}
	var c ControlPlane

	c.Env = Env(r.enum("CADENZA_ENV", string(EnvDevelopment), string(EnvDevelopment), string(EnvProduction)))
	c.Addr = r.addr("CONTROL_PLANE_ADDR", DefaultControlPlaneAddr)

	c.Token = r.required("CONTROL_PLANE_TOKEN")
	if c.Token != "" && len(c.Token) < MinControlPlaneTokenLen {
		r.fail("CONTROL_PLANE_TOKEN", fmt.Sprintf("troppo corto (minimo %d caratteri)", MinControlPlaneTokenLen))
	}

	c.PlatformDatabaseURL = r.required("PLATFORM_DATABASE_URL")
	if c.PlatformDatabaseURL != "" {
		if _, err := pgxpool.ParseConfig(c.PlatformDatabaseURL); err != nil {
			// Il messaggio di pgx può contenere la DSN: non propagarlo.
			r.fail("PLATFORM_DATABASE_URL", "DSN non valida")
		}
	}
	c.PlatformMaxConns = int32(r.int("PLATFORM_DB_MAX_CONNS", DefaultPlatformMaxConns, 1, 100))

	c.AdminDatabaseURL = r.raw("PROVISIONING_ADMIN_DATABASE_URL")
	switch {
	case c.AdminDatabaseURL != "":
		if _, err := pgxpool.ParseConfig(c.AdminDatabaseURL); err != nil {
			r.fail("PROVISIONING_ADMIN_DATABASE_URL", "DSN non valida")
		}
	case c.Env == EnvProduction:
		r.fail("PROVISIONING_ADMIN_DATABASE_URL", "obbligatoria in produzione")
	}

	domainDefault := DefaultDevBaseDomain
	if c.Env == EnvProduction {
		domainDefault = ""
	}
	if base := r.str("TENANT_BASE_DOMAIN", domainDefault); base == "" {
		r.fail("TENANT_BASE_DOMAIN", "obbligatoria in produzione")
	} else if d, err := tenancy.ParseDomain(base); err != nil {
		r.fail("TENANT_BASE_DOMAIN", err.Error())
	} else {
		c.BaseDomain = d
	}

	c.SecretStore = r.enum("TENANT_SECRET_STORE", SecretStoreDSNTemplate, SecretStoreDSNTemplate)
	if c.SecretStore == SecretStoreDSNTemplate {
		c.TenantDSNTemplate = r.required("TENANT_DSN_TEMPLATE")
		if c.TenantDSNTemplate != "" {
			if err := ValidateDSNTemplate(c.TenantDSNTemplate); err != nil {
				r.fail("TENANT_DSN_TEMPLATE", err.Error())
			}
		}
	}

	c.LeaseTTL = r.duration("PROVISIONING_LEASE_TTL", DefaultProvisioningLeaseTTL, 10*time.Second, time.Hour)

	if len(r.errs) > 0 {
		return ControlPlane{}, errors.Join(r.errs...)
	}
	return c, nil
}

// AdminPoolConfig restituisce la configurazione del pool di manutenzione:
// PROVISIONING_ADMIN_DATABASE_URL se indicata, altrimenti la DSN del registro
// sul database "postgres". Gli errori non riportano la DSN.
func (c ControlPlane) AdminPoolConfig() (*pgxpool.Config, error) {
	if c.AdminDatabaseURL != "" {
		cfg, err := pgxpool.ParseConfig(c.AdminDatabaseURL)
		if err != nil {
			return nil, &Error{Var: "PROVISIONING_ADMIN_DATABASE_URL", Msg: "DSN non valida"}
		}
		return cfg, nil
	}
	cfg, err := pgxpool.ParseConfig(c.PlatformDatabaseURL)
	if err != nil {
		return nil, &Error{Var: "PLATFORM_DATABASE_URL", Msg: "DSN non valida"}
	}
	cfg.ConnConfig.Database = "postgres"
	return cfg, nil
}
