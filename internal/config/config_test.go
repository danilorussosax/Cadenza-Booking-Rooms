package config

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
)

const (
	testPlatformURL = "postgres://cadenza:segretissima@127.0.0.1:5432/cadenza_platform?sslmode=disable"
	testTemplate    = "postgres://cadenza:segretissima@127.0.0.1:5432/{db}?sslmode=disable"
)

// env costruisce un getenv dalle coppie date, con le variabili obbligatorie
// già valorizzate (sovrascrivibili, anche con "" per simularne l'assenza).
func env(kv ...string) func(string) string {
	m := map[string]string{
		"PLATFORM_DATABASE_URL": testPlatformURL,
		"TENANT_DSN_TEMPLATE":   testTemplate,
	}
	for i := 0; i+1 < len(kv); i += 2 {
		m[kv[i]] = kv[i+1]
	}
	return func(k string) string { return m[k] }
}

func TestLoadDefault(t *testing.T) {
	c, err := Load(env())
	if err != nil {
		t.Fatal(err)
	}
	checks := []struct {
		name      string
		got, want any
	}{
		{"Env", c.Env, EnvDevelopment},
		{"Addr", c.Addr, DefaultAddr},
		{"BaseDomain", c.BaseDomain.Base(), "localhost"},
		{"TrustForwardedHost", c.TrustForwardedHost, false},
		{"SecretStore", c.SecretStore, SecretStoreDSNTemplate},
		{"PlatformMaxConns", c.PlatformMaxConns, int32(DefaultPlatformMaxConns)},
		{"MaxConns", c.TenantPools.MaxConns, DefaultTenantMaxConns},
		{"MaxConnsPerTenant", c.TenantPools.MaxConnsPerTenant, DefaultTenantMaxConnsPer},
		{"AcquireTimeout", c.TenantPools.AcquireTimeout, DefaultTenantAcquireTimeout},
		{"IdleTimeout", c.TenantPools.IdleTimeout, DefaultTenantPoolIdle},
		{"ConnIdleTime", c.TenantPools.ConnIdleTime, DefaultTenantConnIdle},
		{"ConnMaxLifetime", c.TenantPools.ConnMaxLifetime, DefaultTenantConnLifetime},
		{"RegistryCacheTTL", c.RegistryCacheTTL, DefaultRegistryCacheTTL},
		{"RegistryCacheNegativeTTL", c.RegistryCacheNegativeTTL, DefaultRegistryNegativeTTL},
		{"JWTSecret", string(c.JWTSecret), auth.InsecureDefaultSecret},
		{"JWTTTL", c.JWTTTL, auth.DefaultTTL},
		{"TwoFAGraceDays", c.TwoFAGraceDays, auth.DefaultTwoFAGraceDays},
		{"BcryptCost", c.BcryptCost, auth.DefaultBcryptCost},
	}
	for _, ch := range checks {
		if ch.got != ch.want {
			t.Errorf("%s = %v, want %v", ch.name, ch.got, ch.want)
		}
	}
}

func TestLoadValoriEspliciti(t *testing.T) {
	c, err := Load(env(
		"CADENZA_ENV", "production",
		"CORE_ADDR", "127.0.0.1:8080",
		"TENANT_BASE_DOMAIN", "Cadenza.IT",
		"TRUST_FORWARDED_HOST", "true",
		"JWT_SECRET", "un-segreto-forte",
		"JWT_EXPIRES_IN", "30m",
		"TWO_FA_GRACE_DAYS", "0",
		"BCRYPT_COST", "10",
		"PLATFORM_DB_MAX_CONNS", "8",
		"TENANT_DB_MAX_CONNS", "100",
		"TENANT_DB_MAX_CONNS_PER_TENANT", "10",
		"TENANT_DB_ACQUIRE_TIMEOUT", "2s",
		"TENANT_DB_POOL_IDLE_TIMEOUT", "10m",
		"REGISTRY_CACHE_TTL", "1m",
		"REGISTRY_CACHE_NEGATIVE_TTL", "500ms",
	))
	if err != nil {
		t.Fatal(err)
	}
	if !c.Production() || c.Addr != "127.0.0.1:8080" || c.BaseDomain.Base() != "cadenza.it" ||
		!c.TrustForwardedHost || string(c.JWTSecret) != "un-segreto-forte" || c.JWTTTL != 30*time.Minute ||
		c.TwoFAGraceDays != 0 || c.BcryptCost != 10 || c.PlatformMaxConns != 8 ||
		c.TenantPools.MaxConns != 100 || c.TenantPools.MaxConnsPerTenant != 10 ||
		c.TenantPools.AcquireTimeout != 2*time.Second || c.TenantPools.IdleTimeout != 10*time.Minute ||
		c.RegistryCacheTTL != time.Minute || c.RegistryCacheNegativeTTL != 500*time.Millisecond {
		t.Errorf("configurazione = %+v", c)
	}
}

// Una variabile presente ma non valida fa fallire l'avvio: nessun ripiego.
func TestLoadValoriNonValidi(t *testing.T) {
	cases := []struct {
		name, key, val string
	}{
		{"env sconosciuto", "CADENZA_ENV", "staging"},
		{"indirizzo senza porta", "CORE_ADDR", "localhost"},
		{"porta non numerica", "CORE_ADDR", ":http"},
		{"platform mancante", "PLATFORM_DATABASE_URL", ""},
		{"platform malformata", "PLATFORM_DATABASE_URL", "postgres://a:b@host:notaport/db"},
		{"dominio con porta", "TENANT_BASE_DOMAIN", "cadenza.it:443"},
		{"dominio IP", "TENANT_BASE_DOMAIN", "10.0.0.1"},
		{"booleano", "TRUST_FORWARDED_HOST", "forse"},
		{"archivio sconosciuto", "TENANT_SECRET_STORE", "vault"},
		{"template mancante", "TENANT_DSN_TEMPLATE", ""},
		{"template senza segnaposto", "TENANT_DSN_TEMPLATE", "postgres://u:p@h/db"},
		{"segnaposto fuori posto", "TENANT_DSN_TEMPLATE", "postgres://u:p@h/x?application_name={db}"},
		{"JWT durata", "JWT_EXPIRES_IN", "due ore"},
		{"JWT durata nulla", "JWT_EXPIRES_IN", "0"},
		{"grazia fuori limite", "TWO_FA_GRACE_DAYS", "91"},
		{"grazia non intera", "TWO_FA_GRACE_DAYS", "7.5"},
		{"bcrypt basso", "BCRYPT_COST", "3"},
		{"pool zero", "TENANT_DB_MAX_CONNS", "0"},
		{"pool non numerico", "PLATFORM_DB_MAX_CONNS", "molti"},
		{"per tenant oltre il totale", "TENANT_DB_MAX_CONNS_PER_TENANT", "50"},
		{"durata Go malformata", "TENANT_DB_ACQUIRE_TIMEOUT", "5"},
		{"durata troppo breve", "REGISTRY_CACHE_TTL", "10ms"},
		{"durata negativa", "TENANT_DB_POOL_IDLE_TIMEOUT", "-1m"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := Load(env(c.key, c.val))
			if err == nil {
				t.Fatalf("%s=%q accettato", c.key, c.val)
			}
			var ce *Error
			if !errors.As(err, &ce) || ce.Var != c.key {
				t.Errorf("err = %v, atteso un *Error su %s", err, c.key)
			}
		})
	}
}

// In produzione JWT_SECRET e TENANT_BASE_DOMAIN sono obbligatori; gli errori
// arrivano tutti insieme.
func TestLoadProduzioneRichiedeSegretoEDominio(t *testing.T) {
	_, err := Load(env("CADENZA_ENV", "production"))
	if err == nil {
		t.Fatal("produzione senza JWT_SECRET né dominio accettata")
	}
	msg := err.Error()
	for _, v := range []string{"JWT_SECRET", "TENANT_BASE_DOMAIN"} {
		if !strings.Contains(msg, v) {
			t.Errorf("errore senza %s: %v", v, err)
		}
	}
	if !errors.Is(err, auth.ErrInsecureSecret) {
		t.Errorf("err = %v, atteso auth.ErrInsecureSecret nella catena", err)
	}
	_, err = Load(env("CADENZA_ENV", "production", "TENANT_BASE_DOMAIN", "cadenza.it", "JWT_SECRET", auth.InsecureDefaultSecret))
	if err == nil || !strings.Contains(err.Error(), "JWT_SECRET") {
		t.Errorf("segreto di default in produzione: err = %v", err)
	}
}

// Nessun segreto nei messaggi d'errore né in String().
func TestNessunSegretoNeiMessaggi(t *testing.T) {
	_, err := Load(env(
		"PLATFORM_DATABASE_URL", "postgres://u:segretissima@h:xx/db",
		"TENANT_DSN_TEMPLATE", "postgres://u:segretissima@h/db",
	))
	if err == nil {
		t.Fatal("attesi errori")
	}
	if strings.Contains(err.Error(), "segretissima") {
		t.Errorf("password nel messaggio: %v", err)
	}
	c, err := Load(env("JWT_SECRET", "jwt-segretissimo"))
	if err != nil {
		t.Fatal(err)
	}
	if s := c.String(); strings.Contains(s, "segretissim") {
		t.Errorf("segreti in String(): %s", s)
	}
}

func TestDSNTemplateStore(t *testing.T) {
	s, err := NewDSNTemplateStore(testTemplate)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	db := "cadenza_0123456789abcdef0123456789abcdef"
	dsn, err := s.TenantDSN(ctx, DSNTemplateRef(db), db)
	if err != nil {
		t.Fatal(err)
	}
	if want := strings.ReplaceAll(testTemplate, "{db}", db); dsn != want {
		t.Errorf("dsn = %q, want %q", dsn, want)
	}

	other := "cadenza_ffffffffffffffffffffffffffffffff"
	bad := []struct{ name, ref, db string }{
		{"riferimento vuoto", "", db},
		{"altro archivio", "vault:secret/cadenza/" + db, db},
		{"riferimento di un altro istituto", DSNTemplateRef(other), db},
		{"nome database non conforme", DSNTemplateRef("postgres"), "postgres"},
		{"iniezione nel nome", DSNTemplateRef(db + "?host=evil"), db + "?host=evil"},
	}
	for _, b := range bad {
		if _, err := s.TenantDSN(ctx, b.ref, b.db); !errors.Is(err, ErrSecretRef) {
			t.Errorf("%s: err = %v, atteso ErrSecretRef", b.name, err)
		} else if strings.Contains(err.Error(), "segretissima") {
			t.Errorf("%s: password nell'errore: %v", b.name, err)
		}
	}

	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := s.TenantDSN(cctx, DSNTemplateRef(db), db); !errors.Is(err, context.Canceled) {
		t.Errorf("context annullato: err = %v", err)
	}

	// Anche la forma chiave=valore è ammessa.
	if err := ValidateDSNTemplate("host=127.0.0.1 user=postgres dbname={db} sslmode=disable"); err != nil {
		t.Errorf("forma chiave=valore: %v", err)
	}
}
