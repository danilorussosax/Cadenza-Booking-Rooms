package config

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Configurazione del processor (cmd/processor) e dell'export Excel di
// continuità operativa, condivisa col core che ne serve le rotte
// (/api/admin/excel-export/*). Sta in questo pacchetto per riusare il
// lettore delle variabili con la stessa politica di Core e Worker: assente o
// vuota → default; presente ma non valida → errore e avvio fallito.

// Default dell'export Excel (lib/config.js e services/excelExporter.js della
// 1.x). La 1.x scrive un solo file in EXCEL_EXPORT_PATH; la 2.0 uno per
// istituto in <EXCEL_EXPORT_DIR>/<id istituto>/cadenza-prenotazioni.xlsx.
const (
	DefaultExcelExportDir           = "/var/cadenza/sync"
	DefaultExcelExportTickMin       = 10
	DefaultExcelExportLookaheadDays = 30
	DefaultProcessorTenantMaxConns  = 8
	DefaultProcessorRegistryRefresh = 30 * time.Second
	DefaultProcessorConcurrency     = 2
)

// ExcelExport regola l'export Excel.
type ExcelExport struct {
	// Enabled viene da EXCEL_EXPORT_ENABLED (true/1, false/0; default false).
	Enabled bool
	// Dir è la cartella base dei file (EXCEL_EXPORT_DIR, percorso assoluto).
	Dir string
	// Tick è l'intervallo dell'export periodico (EXCEL_EXPORT_TICK_MIN in
	// minuti, 1–60, default 10).
	Tick time.Duration
	// LookaheadDays sono i giorni del foglio "Prenotazioni"
	// (EXCEL_EXPORT_LOOKAHEAD_DAYS, 1–365, default 30).
	LookaheadDays int
}

// Processor è la configurazione del processo processor.
type Processor struct {
	Env                 Env
	PlatformDatabaseURL string
	PlatformMaxConns    int32
	SecretStore         string
	TenantDSNTemplate   string
	TenantPools         TenantPools
	ExcelExport         ExcelExport
	// Concurrency sono gli istituti elaborati in parallelo
	// (PROCESSOR_CONCURRENCY, 1–32, default 2, ≤ TENANT_DB_MAX_CONNS).
	Concurrency int
	// RegistryRefresh è l'intervallo di rilettura degli istituti attivi
	// (PROCESSOR_REGISTRY_REFRESH, 1s–1h, default 30s).
	RegistryRefresh time.Duration
}

// String descrive la configurazione senza segreti.
func (c Processor) String() string {
	e := c.ExcelExport
	return fmt.Sprintf("env=%s secretStore=%s platformMaxConns=%d tenantMaxConns=%d concurrency=%d registryRefresh=%s "+
		"excelExport=%t dir=%s tick=%s lookaheadDays=%d",
		c.Env, c.SecretStore, c.PlatformMaxConns, c.TenantPools.MaxConns, c.Concurrency, c.RegistryRefresh,
		e.Enabled, e.Dir, e.Tick, e.LookaheadDays)
}

// LoadExcelExport legge solo le variabili dell'export Excel (per il core).
func LoadExcelExport(getenv func(string) string) (ExcelExport, error) {
	r := reader{getenv: getenv}
	e := readExcelExport(&r)
	if len(r.errs) > 0 {
		return ExcelExport{}, errors.Join(r.errs...)
	}
	return e, nil
}

func readExcelExport(r *reader) ExcelExport {
	var e ExcelExport
	// asBool della 1.x: true/1, false/0 senza distinzione di maiuscole.
	switch v := strings.ToLower(r.raw("EXCEL_EXPORT_ENABLED")); v {
	case "", "false", "0":
	case "true", "1":
		e.Enabled = true
	default:
		r.fail("EXCEL_EXPORT_ENABLED", fmt.Sprintf("%q deve essere 'true'/'1' o 'false'/'0'", v))
	}
	e.Dir = r.str("EXCEL_EXPORT_DIR", DefaultExcelExportDir)
	if !filepath.IsAbs(e.Dir) {
		r.fail("EXCEL_EXPORT_DIR", fmt.Sprintf("%q non è un percorso assoluto", e.Dir))
	}
	e.Tick = time.Duration(r.int("EXCEL_EXPORT_TICK_MIN", DefaultExcelExportTickMin, 1, 60)) * time.Minute
	e.LookaheadDays = r.int("EXCEL_EXPORT_LOOKAHEAD_DAYS", DefaultExcelExportLookaheadDays, 1, 365)
	return e
}

// LoadProcessor legge la configurazione del processor.
func LoadProcessor(getenv func(string) string) (Processor, error) {
	r := reader{getenv: getenv}
	var c Processor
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
	p.MaxConns = r.int("TENANT_DB_MAX_CONNS", DefaultProcessorTenantMaxConns, 1, 1000)
	p.MaxConnsPerTenant = r.int("TENANT_DB_MAX_CONNS_PER_TENANT", DefaultTenantMaxConnsPer, 1, 100)
	if p.MaxConnsPerTenant > p.MaxConns {
		r.fail("TENANT_DB_MAX_CONNS_PER_TENANT", fmt.Sprintf("%d supera TENANT_DB_MAX_CONNS=%d", p.MaxConnsPerTenant, p.MaxConns))
	}
	p.AcquireTimeout = r.duration("TENANT_DB_ACQUIRE_TIMEOUT", DefaultTenantAcquireTimeout, 10*time.Millisecond, time.Minute)
	p.IdleTimeout = r.duration("TENANT_DB_POOL_IDLE_TIMEOUT", DefaultTenantPoolIdle, time.Second, 24*time.Hour)
	p.ConnIdleTime = r.duration("TENANT_DB_CONN_IDLE_TIME", DefaultTenantConnIdle, time.Second, 24*time.Hour)
	p.ConnMaxLifetime = r.duration("TENANT_DB_CONN_MAX_LIFETIME", DefaultTenantConnLifetime, time.Second, 7*24*time.Hour)
	c.ExcelExport = readExcelExport(&r)
	c.Concurrency = r.int("PROCESSOR_CONCURRENCY", DefaultProcessorConcurrency, 1, 32)
	if c.Concurrency > p.MaxConns {
		r.fail("PROCESSOR_CONCURRENCY", fmt.Sprintf("%d supera TENANT_DB_MAX_CONNS=%d", c.Concurrency, p.MaxConns))
	}
	c.RegistryRefresh = r.duration("PROCESSOR_REGISTRY_REFRESH", DefaultProcessorRegistryRefresh, time.Second, time.Hour)
	if len(r.errs) > 0 {
		return Processor{}, errors.Join(r.errs...)
	}
	return c, nil
}
