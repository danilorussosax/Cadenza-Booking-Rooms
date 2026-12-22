package config

import (
	"errors"
	"strings"
	"testing"
)

func TestLoadModeDefault(t *testing.T) {
	m, err := LoadMode(env())
	if err != nil || m != ModeSaaS {
		t.Fatalf("LoadMode = %q, %v; want saas", m, err)
	}
	if _, err := LoadMode(env("CADENZA_MODE", "cloud")); err == nil {
		t.Error("CADENZA_MODE=cloud accettata")
	}
	// La build self-hosted cambia il default con -ldflags -X.
	old := defaultMode
	defaultMode = string(ModeSelfHost)
	t.Cleanup(func() { defaultMode = old })
	if m, _ := LoadMode(env()); m != ModeSelfHost {
		t.Errorf("default della build selfhost: %q", m)
	}
	if m, _ := LoadMode(env("CADENZA_MODE", "saas")); m != ModeSaaS {
		t.Errorf("CADENZA_MODE=saas con build selfhost: %q", m)
	}
}

func TestLoadSelfHost(t *testing.T) {
	c, err := Load(env("CADENZA_MODE", "selfhost", "PUBLIC_URL", "https://Prenotazioni.Conservatorio.it/",
		"PUBLIC_HOST_ALIASES", " aule.conservatorio.it , ", "TENANT_DSN_TEMPLATE", ""))
	if err != nil {
		t.Fatal(err)
	}
	s := c.SelfHost
	if c.Mode != ModeSelfHost || s.PublicURL != "https://prenotazioni.conservatorio.it" || s.Scheme != "https" ||
		s.Host != "prenotazioni.conservatorio.it" || s.Port != 0 || s.Slug != DefaultSelfHostSlug {
		t.Errorf("SelfHost = %+v", s)
	}
	if !c.BaseDomain.SingleHost() || c.BaseDomain.Host(s.Slug) != "prenotazioni.conservatorio.it" {
		t.Errorf("BaseDomain = %+v", c.BaseDomain)
	}
	for _, h := range []string{"prenotazioni.conservatorio.it", "aule.conservatorio.it:443"} {
		if slug, err := c.BaseDomain.SlugFromHost(h); err != nil || slug != "istituto" {
			t.Errorf("SlugFromHost(%q) = %q, %v", h, slug, err)
		}
	}
	// Modello dei database ricavato dal registro: stesso server.
	if c.TenantDSNTemplate != "postgres://cadenza:segretissima@127.0.0.1:5432/{db}?sslmode=disable" {
		t.Errorf("TenantDSNTemplate ricavato = %q", c.TenantDSNTemplate)
	}
	if !strings.Contains(c.String(), "mode=selfhost") {
		t.Errorf("String() = %s", c.String())
	}

	// Porta non standard e http (prova in locale).
	c, err = Load(env("CADENZA_MODE", "selfhost", "PUBLIC_URL", "http://cadenza.localhost:8080", "INSTITUTE_SLUG", "conservatorio"))
	if err != nil {
		t.Fatal(err)
	}
	if c.SelfHost.Port != 8080 || c.SelfHost.PublicURL != "http://cadenza.localhost:8080" || c.BaseDomain.Host("conservatorio") != "cadenza.localhost" {
		t.Errorf("SelfHost = %+v", c.SelfHost)
	}
}

func TestLoadSelfHostRifiuta(t *testing.T) {
	for _, tc := range []struct {
		name string
		kv   []string
		vars []string
	}{
		{"PUBLIC_URL mancante", nil, []string{"PUBLIC_URL"}},
		{"IP", []string{"PUBLIC_URL", "https://192.168.1.10"}, []string{"PUBLIC_URL"}},
		{"una sola etichetta", []string{"PUBLIC_URL", "http://localhost:8080"}, []string{"PUBLIC_URL"}},
		{"percorso", []string{"PUBLIC_URL", "https://cadenza.example.it/app"}, []string{"PUBLIC_URL"}},
		{"schema", []string{"PUBLIC_URL", "ftp://cadenza.example.it"}, []string{"PUBLIC_URL"}},
		{"credenziali", []string{"PUBLIC_URL", "https://u:p@cadenza.example.it"}, []string{"PUBLIC_URL"}},
		{"query", []string{"PUBLIC_URL", "https://cadenza.example.it/?a=1"}, []string{"PUBLIC_URL"}},
		{"slug", []string{"PUBLIC_URL", "https://cadenza.example.it", "INSTITUTE_SLUG", "Bad Slug"}, []string{"INSTITUTE_SLUG"}},
		{"alias", []string{"PUBLIC_URL", "https://cadenza.example.it", "PUBLIC_HOST_ALIASES", "localhost"}, []string{"PUBLIC_HOST_ALIASES"}},
		{"variabile saas", []string{"PUBLIC_URL", "https://cadenza.example.it", "TENANT_BASE_DOMAIN", "cadenza.it"}, []string{"TENANT_BASE_DOMAIN"}},
		{"DSN non ricavabile", []string{"PUBLIC_URL", "https://cadenza.example.it", "TENANT_DSN_TEMPLATE", "",
			"PLATFORM_DATABASE_URL", "host=127.0.0.1 dbname=cadenza_platform"}, []string{"TENANT_DSN_TEMPLATE"}},
	} {
		kv := append([]string{"CADENZA_MODE", "selfhost"}, tc.kv...)
		_, err := Load(env(kv...))
		if err == nil {
			t.Errorf("%s: nessun errore", tc.name)
			continue
		}
		for _, v := range tc.vars {
			var ce *Error
			found := false
			for _, e := range unwrapAll(err) {
				if errors.As(e, &ce) && ce.Var == v {
					found = true
				}
			}
			if !found {
				t.Errorf("%s: manca l'errore su %s: %v", tc.name, v, err)
			}
		}
		if strings.Contains(err.Error(), "segretissima") {
			t.Errorf("%s: segreto nel messaggio: %v", tc.name, err)
		}
	}
	// In saas TENANT_DSN_TEMPLATE resta obbligatoria.
	if _, err := Load(env("TENANT_DSN_TEMPLATE", "")); err == nil {
		t.Error("saas senza TENANT_DSN_TEMPLATE accettata")
	}
}

func unwrapAll(err error) []error {
	if j, ok := err.(interface{ Unwrap() []error }); ok {
		return j.Unwrap()
	}
	return []error{err}
}

// TestLoadTenantURLModalita: l'origine dei link è PUBLIC_URL in selfhost,
// <slug>.<dominio> in saas.
func TestLoadTenantURLModalita(t *testing.T) {
	u, err := LoadTenantURL(env("CADENZA_MODE", "selfhost", "PUBLIC_URL", "https://prenotazioni.conservatorio.it"))
	if err != nil {
		t.Fatal(err)
	}
	if u.Scheme != "https" || u.Port != 0 || u.Domain.Host("istituto") != "prenotazioni.conservatorio.it" {
		t.Errorf("selfhost: %+v", u)
	}
	u, err = LoadTenantURL(env())
	if err != nil {
		t.Fatal(err)
	}
	if u.Scheme != "http" || u.Port != DefaultDevPublicPort || u.Domain.Host("e2e") != "e2e.localhost" {
		t.Errorf("saas: %+v", u)
	}
	if _, err := LoadTenantURL(env("CADENZA_MODE", "selfhost", "PUBLIC_URL", "https://x.example.it", "TENANT_PUBLIC_PORT", "8443")); err == nil {
		t.Error("TENANT_PUBLIC_PORT accettata in selfhost")
	}
}

func TestLoadWorkerSelfHostRicavaDSN(t *testing.T) {
	c, err := LoadWorker(env("CADENZA_MODE", "selfhost", "PUBLIC_URL", "https://x.example.it", "TENANT_DSN_TEMPLATE", ""))
	if err != nil {
		t.Fatal(err)
	}
	if c.TenantDSNTemplate != testTemplate {
		t.Errorf("TenantDSNTemplate = %q", c.TenantDSNTemplate)
	}
	b, err := LoadBackupRestore(env("CADENZA_MODE", "selfhost", "TENANT_DSN_TEMPLATE", ""))
	if err != nil {
		t.Fatal(err)
	}
	if b.TenantDSNTemplate != testTemplate {
		t.Errorf("BackupRestore.TenantDSNTemplate = %q", b.TenantDSNTemplate)
	}
}

func TestDeriveDSNTemplate(t *testing.T) {
	for in, want := range map[string]string{
		"postgres://u:p%40ss@db:5432/cadenza_platform?sslmode=require": "postgres://u:p%40ss@db:5432/{db}?sslmode=require",
		"postgresql://u@db/x": "postgresql://u@db/{db}",
	} {
		got, err := DeriveDSNTemplate(in)
		if err != nil || got != want {
			t.Errorf("DeriveDSNTemplate(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"", "host=db dbname=x", "mysql://u@db/x", "postgres:///x"} {
		if _, err := DeriveDSNTemplate(in); err == nil {
			t.Errorf("DeriveDSNTemplate(%q) accettata", in)
		}
	}
}

func TestLoadSelfHostPortalURL(t *testing.T) {
	load := func(v string) (SelfHost, error) {
		return LoadSelfHost(func(k string) string {
			return map[string]string{"PUBLIC_URL": "https://aule.scuola.test", "PORTAL_URL": v}[k]
		})
	}
	for v, want := range map[string]string{"": "", "https://servizi.scuola.test/": "https://servizi.scuola.test"} {
		if s, err := load(v); err != nil || s.PortalURL != want || s.PublicURL != "https://aule.scuola.test" {
			t.Errorf("PORTAL_URL=%q: %+v, %v", v, s, err)
		}
	}
	for _, v := range []string{"servizi.scuola.test", "https://servizi.scuola.test/pagina"} {
		if _, err := load(v); err == nil || !strings.Contains(err.Error(), "PORTAL_URL") {
			t.Errorf("PORTAL_URL=%q: errore atteso, avuto %v", v, err)
		}
	}
}
