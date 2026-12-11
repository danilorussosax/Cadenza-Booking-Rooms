package tenancy

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
)

func TestSingleHostDomainValidates(t *testing.T) {
	for _, tc := range []struct {
		name, slug, primary string
		aliases             []string
	}{
		{"slug non valido", "Istituto", "prenotazioni.conservatorio.it", nil},
		{"slug riservato", "www", "prenotazioni.conservatorio.it", nil},
		{"host IP", "istituto", "192.168.1.10", nil},
		{"host vuoto", "istituto", "", nil},
		{"alias non valido", "istituto", "prenotazioni.conservatorio.it", []string{"a..b"}},
	} {
		if _, err := SingleHostDomain(tc.slug, tc.primary, tc.aliases...); err == nil {
			t.Errorf("%s: errore atteso", tc.name)
		}
	}
	d, err := SingleHostDomain("istituto", "Prenotazioni.Conservatorio.IT:443", "aule.conservatorio.it.", "prenotazioni.conservatorio.it")
	if err != nil {
		t.Fatal(err)
	}
	if !d.SingleHost() || d.Base() != "prenotazioni.conservatorio.it" {
		t.Errorf("dominio = %+v", d)
	}
	if got := d.Hosts(); !slices.Equal(got, []string{"aule.conservatorio.it", "prenotazioni.conservatorio.it"}) {
		t.Errorf("Hosts() = %v", got)
	}
	if d.Host("istituto") != "prenotazioni.conservatorio.it" || d.Host("altro") != "" {
		t.Errorf("Host: %q %q", d.Host("istituto"), d.Host("altro"))
	}
	if p, _ := ParseDomain("cadenza.it"); p.SingleHost() || p.Hosts() != nil {
		t.Error("ParseDomain non deve dare la forma a istituto singolo")
	}
}

// TestResolveMatriceModalitaHost è la matrice modalità × host: con i
// sottodomini (SaaS) e con l'istituto singolo (self-hosted) ogni host o
// risolve l'istituto atteso o è rifiutato con 404 TENANT_NOT_FOUND, senza
// istituto di default.
func TestResolveMatriceModalitaHost(t *testing.T) {
	saas, err := ParseDomain("cadenza.it")
	if err != nil {
		t.Fatal(err)
	}
	single, err := SingleHostDomain("istituto", "prenotazioni.conservatorio.it", "aule.conservatorio.it")
	if err != nil {
		t.Fatal(err)
	}
	monopoli := mustTenant(t, validSpec())
	istituto := mustTenant(t, Spec{ID: "20000000-0000-4000-8000-000000000001", Slug: "istituto", Status: StatusActive})

	type caso struct {
		host string
		slug string // "" = 404
	}
	matrice := []struct {
		modo    string
		domain  Domain
		tenants []Tenant
		casi    []caso
	}{
		{"saas", saas, []Tenant{monopoli}, []caso{
			{"monopoli.cadenza.it", "monopoli"},
			{"MONOPOLI.cadenza.it:8443", "monopoli"},
			{"bari.cadenza.it", ""},
			{"cadenza.it", ""},
			{"www.cadenza.it", ""},
			{"prenotazioni.conservatorio.it", ""},
			{"127.0.0.1", ""},
			{"", ""},
		}},
		{"selfhost", single, []Tenant{istituto}, []caso{
			{"prenotazioni.conservatorio.it", "istituto"},
			{"Prenotazioni.Conservatorio.it:443", "istituto"},
			{"prenotazioni.conservatorio.it.", "istituto"},
			{"aule.conservatorio.it", "istituto"},
			{"conservatorio.it", ""},
			{"istituto.prenotazioni.conservatorio.it", ""},
			{"www.prenotazioni.conservatorio.it", ""},
			{"monopoli.cadenza.it", ""},
			{"localhost", ""},
			{"192.168.1.10", ""},
			{"", ""},
		}},
	}
	for _, m := range matrice {
		reg, err := NewStaticRegistry(m.domain, m.tenants...)
		if err != nil {
			t.Fatal(err)
		}
		h := Resolve(reg, Options{Domain: m.domain, Logger: quietLog})(echoTenant)
		for _, c := range m.casi {
			req := httptest.NewRequest(http.MethodGet, "/api/x", nil)
			req.Host = c.host
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			switch {
			case c.slug == "" && rec.Code != http.StatusNotFound:
				t.Errorf("%s %q: stato %d (%s), atteso 404", m.modo, c.host, rec.Code, rec.Body)
			case c.slug != "" && (rec.Code != http.StatusOK || rec.Body.String() != c.slug):
				t.Errorf("%s %q: stato %d corpo %q, atteso 200 %q", m.modo, c.host, rec.Code, rec.Body, c.slug)
			}
		}
	}
}

func TestFullEntitlement(t *testing.T) {
	d, err := SingleHostDomain("istituto", "prenotazioni.conservatorio.it")
	if err != nil {
		t.Fatal(err)
	}
	// Nessun modulo nel registro: con FullEntitlement li ha tutti.
	tn := mustTenant(t, Spec{ID: "20000000-0000-4000-8000-000000000001", Slug: "istituto", Status: StatusActive})
	reg, err := NewStaticRegistry(d, tn)
	if err != nil {
		t.Fatal(err)
	}
	got, err := FullEntitlement(reg).LookupByHost(context.Background(), "prenotazioni.conservatorio.it")
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range ModuleCatalog() {
		if !got.Entitled(m.Key) || !got.Entitled(m.LegacyKey) {
			t.Errorf("modulo %s non acquistato", m.Key)
		}
		// L'admin può sempre spegnerlo.
		if ModuleEnabled(got, m.LegacyKey, false) {
			t.Errorf("modulo %s spento dall'admin ma abilitato", m.Key)
		}
	}
	if tn.Entitled(EntitlementMonteOre) {
		t.Error("il tenant originale non deve cambiare")
	}
	if _, err := FullEntitlement(reg).LookupByHost(context.Background(), "altro.example.it"); !errors.Is(err, ErrUnknownHost) {
		t.Errorf("host sconosciuto: %v", err)
	}
}
