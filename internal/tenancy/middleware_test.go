package tenancy

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
)

var quietLog = slog.New(slog.NewTextHandler(io.Discard, nil))

// echoTenant risponde 200 con lo slug del tenant trovato nel context.
var echoTenant = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
	t, ok := FromContext(r.Context())
	if !ok {
		http.Error(w, "nessun tenant", http.StatusTeapot)
		return
	}
	_, _ = io.WriteString(w, t.Slug())
})

func statusTenants(t *testing.T) []Tenant {
	t.Helper()
	ids := []string{
		"10000000-0000-4000-8000-000000000001",
		"10000000-0000-4000-8000-000000000002",
		"10000000-0000-4000-8000-000000000003",
		"10000000-0000-4000-8000-000000000004",
		"10000000-0000-4000-8000-000000000005",
		"10000000-0000-4000-8000-000000000006",
	}
	statuses := []Status{StatusPending, StatusProvisioning, StatusMigrating, StatusVerifying, StatusSuspended, StatusArchived}
	out := []Tenant{mustTenant(t, validSpec())}
	for i, s := range statuses {
		out = append(out, mustTenant(t, Spec{ID: ids[i], Slug: string(s), Status: s}))
	}
	return out
}

type errorBody struct {
	Error string `json:"error"`
	Code  string `json:"code"`
}

func serve(h http.Handler, host string, header http.Header) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, "/api/rooms", nil)
	req.Host = host
	for k, vs := range header {
		for _, v := range vs {
			req.Header.Add(k, v)
		}
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func checkError(t *testing.T, rec *httptest.ResponseRecorder, status int, code, msg string) {
	t.Helper()
	if rec.Code != status {
		t.Fatalf("status = %d, atteso %d (corpo %q)", rec.Code, status, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json; charset=utf-8" {
		t.Errorf("Content-Type = %q", ct)
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
		t.Errorf("Cache-Control = %q", cc)
	}
	var body errorBody
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("corpo non JSON %q: %v", rec.Body.String(), err)
	}
	if body.Code != code || (msg != "" && body.Error != msg) {
		t.Errorf("corpo = %+v, atteso code %q error %q", body, code, msg)
	}
}

func TestResolve(t *testing.T) {
	d := testDomain(t)
	reg, err := NewStaticRegistry(d, statusTenants(t)...)
	if err != nil {
		t.Fatal(err)
	}
	direct := Resolve(reg, Options{Domain: d, Logger: quietLog})(echoTenant)
	proxied := Resolve(reg, Options{Domain: d, TrustForwardedHost: true, Logger: quietLog})(echoTenant)

	const (
		ok          = 0
		notFound    = http.StatusNotFound
		unavailable = http.StatusServiceUnavailable
	)
	tests := []struct {
		name   string
		h      http.Handler
		host   string
		xfh    []string // X-Forwarded-Host
		status int      // ok = 200 con lo slug wantSlug
		slug   string
	}{
		{"tenant attivo", direct, "monopoli.cadenza.it", nil, ok, "monopoli"},
		{"tenant attivo con porta e maiuscole", direct, "MonoPoli.Cadenza.it:8443", nil, ok, "monopoli"},
		{"tenant attivo con punto finale", direct, "monopoli.cadenza.it.", nil, ok, "monopoli"},

		{"host sconosciuto", direct, "foggia.cadenza.it", nil, notFound, ""},
		{"apex", direct, "cadenza.it", nil, notFound, ""},
		{"console admin", direct, "admin.cadenza.it", nil, notFound, ""},
		{"www", direct, "www.cadenza.it", nil, notFound, ""},
		{"api", direct, "api.cadenza.it", nil, notFound, ""},
		{"altro dominio", direct, "monopoli.evil.com", nil, notFound, ""},
		{"sottodominio annidato", direct, "x.monopoli.cadenza.it", nil, notFound, ""},
		{"host vuoto", direct, "", nil, notFound, ""},
		{"IPv4", direct, "127.0.0.1:3100", nil, notFound, ""},
		{"IPv6", direct, "[::1]:3100", nil, notFound, ""},
		{"caratteri non validi", direct, "mono_poli.cadenza.it", nil, notFound, ""},

		{"pending", direct, "pending.cadenza.it", nil, unavailable, ""},
		{"provisioning", direct, "provisioning.cadenza.it", nil, unavailable, ""},
		{"migrating", direct, "migrating.cadenza.it", nil, unavailable, ""},
		{"verifying", direct, "verifying.cadenza.it", nil, unavailable, ""},
		{"suspended", direct, "suspended.cadenza.it", nil, unavailable, ""},
		{"archived", direct, "archived.cadenza.it", nil, unavailable, ""},

		// Senza fiducia esplicita X-Forwarded-Host non conta mai.
		{"XFH ignorato verso altro tenant", direct, "foggia.cadenza.it", []string{"monopoli.cadenza.it"}, notFound, ""},
		{"XFH ignorato da host valido", direct, "monopoli.cadenza.it", []string{"admin.cadenza.it"}, ok, "monopoli"},

		// Con fiducia esplicita vince l'header; se manca si usa r.Host.
		{"XFH fidato", proxied, "127.0.0.1:3100", []string{"monopoli.cadenza.it"}, ok, "monopoli"},
		{"XFH fidato sconosciuto", proxied, "monopoli.cadenza.it", []string{"foggia.cadenza.it"}, notFound, ""},
		{"XFH fidato assente", proxied, "monopoli.cadenza.it", nil, ok, "monopoli"},
		{"XFH fidato con spazi", proxied, "x", []string{" monopoli.cadenza.it "}, ok, "monopoli"},
		{"XFH fidato lista", proxied, "x", []string{"monopoli.cadenza.it, evil.com"}, notFound, ""},
		{"XFH fidato ripetuto", proxied, "x", []string{"monopoli.cadenza.it", "monopoli.cadenza.it"}, notFound, ""},
		{"XFH fidato vuoto", proxied, "monopoli.cadenza.it", []string{""}, notFound, ""},
		{"XFH fidato tenant sospeso", proxied, "x", []string{"suspended.cadenza.it"}, unavailable, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var hdr http.Header
			if tc.xfh != nil {
				hdr = http.Header{"X-Forwarded-Host": tc.xfh}
			}
			rec := serve(tc.h, tc.host, hdr)
			switch tc.status {
			case ok:
				if rec.Code != http.StatusOK || rec.Body.String() != tc.slug {
					t.Fatalf("risposta = %d %q, attesa 200 %q", rec.Code, rec.Body.String(), tc.slug)
				}
			case notFound:
				checkError(t, rec, notFound, CodeTenantNotFound, "Istituto non trovato")
			case unavailable:
				checkError(t, rec, unavailable, CodeTenantUnavailable, "Istituto non disponibile")
			}
		})
	}
}

// Il corpo deve essere identico per ogni stato non attivo: nessuna
// informazione su sospensioni o archiviazioni trapela all'esterno.
func TestResolveUnavailableBodyIsUniform(t *testing.T) {
	d := testDomain(t)
	reg, err := NewStaticRegistry(d, statusTenants(t)...)
	if err != nil {
		t.Fatal(err)
	}
	h := Resolve(reg, Options{Domain: d, Logger: quietLog})(echoTenant)
	var first string
	for _, s := range []Status{StatusPending, StatusProvisioning, StatusMigrating, StatusVerifying, StatusSuspended, StatusArchived} {
		body := serve(h, string(s)+".cadenza.it", nil).Body.String()
		if first == "" {
			first = body
		} else if body != first {
			t.Errorf("%s: corpo %q diverso da %q", s, body, first)
		}
	}
	if want := `{"error":"Istituto non trovato","code":"TENANT_NOT_FOUND"}` + "\n"; serve(h, "nessuno.cadenza.it", nil).Body.String() != want {
		t.Errorf("corpo 404 diverso dal contratto %q", want)
	}
}

// fakeRegistry permette di simulare guasti e incoerenze del registro.
type fakeRegistry struct {
	calls  atomic.Int32
	tenant Tenant
	err    error
	hosts  sync.Map // host ricevuti
}

func (f *fakeRegistry) LookupByHost(_ context.Context, host string) (Tenant, error) {
	f.calls.Add(1)
	f.hosts.Store(host, true)
	return f.tenant, f.err
}

func TestResolveRegistryFailures(t *testing.T) {
	d := testDomain(t)
	monopoli := mustTenant(t, validSpec())
	bari := mustTenant(t, Spec{ID: bariID, Slug: "bari", Status: StatusActive})

	tests := []struct {
		name   string
		reg    *fakeRegistry
		status int
		code   string
	}{
		{"guasto del registro", &fakeRegistry{err: errors.New("connessione rifiutata")}, http.StatusServiceUnavailable, CodeTenantLookupFailed},
		{"context annullato", &fakeRegistry{err: context.Canceled}, http.StatusServiceUnavailable, CodeTenantLookupFailed},
		{"ErrUnknownHost avvolto", &fakeRegistry{err: errors.Join(errors.New("x"), ErrUnknownHost)}, http.StatusNotFound, CodeTenantNotFound},
		{"tenant di un altro host", &fakeRegistry{tenant: bari}, http.StatusInternalServerError, CodeTenantLookupFailed},
		{"tenant zero senza errore", &fakeRegistry{}, http.StatusInternalServerError, CodeTenantLookupFailed},
		{"tenant corretto", &fakeRegistry{tenant: monopoli}, http.StatusOK, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			h := Resolve(tc.reg, Options{Domain: d, Logger: quietLog})(echoTenant)
			rec := serve(h, "MONOPOLI.cadenza.it:443", nil)
			if tc.status == http.StatusOK {
				if rec.Code != http.StatusOK || rec.Body.String() != "monopoli" {
					t.Fatalf("risposta = %d %q", rec.Code, rec.Body.String())
				}
			} else {
				checkError(t, rec, tc.status, tc.code, "")
			}
			// Il registro riceve sempre l'host canonico.
			if _, ok := tc.reg.hosts.Load("monopoli.cadenza.it"); !ok || tc.reg.calls.Load() != 1 {
				t.Errorf("registro chiamato %d volte, host canonico ricevuto: %v", tc.reg.calls.Load(), ok)
			}
		})
	}
}

// Host riservati e malformati vengono scartati prima di interrogare il
// registro: scanner e bot non arrivano al database della piattaforma.
func TestResolveSkipsRegistryForRejectedHosts(t *testing.T) {
	d := testDomain(t)
	reg := &fakeRegistry{tenant: mustTenant(t, validSpec())}
	h := Resolve(reg, Options{Domain: d, Logger: quietLog})(echoTenant)
	for _, host := range []string{"", "cadenza.it", "admin.cadenza.it", "www.cadenza.it", "api.cadenza.it", "10.0.0.1", "a.b.cadenza.it", "evil.com"} {
		if rec := serve(h, host, nil); rec.Code != http.StatusNotFound {
			t.Errorf("%q: status %d", host, rec.Code)
		}
	}
	if n := reg.calls.Load(); n != 0 {
		t.Errorf("registro interrogato %d volte per host rifiutati", n)
	}
}

func TestResolvePanicsOnMisconfiguration(t *testing.T) {
	d := testDomain(t)
	reg, _ := NewStaticRegistry(d)
	for name, f := range map[string]func(){
		"registry nil": func() { Resolve(nil, Options{Domain: d}) },
		"dominio zero": func() { Resolve(reg, Options{}) },
	} {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Error("atteso panic")
				}
			}()
			f()
		})
	}
}

func TestResolveConcurrentRequests(t *testing.T) {
	d := testDomain(t)
	reg, err := NewStaticRegistry(d, mustTenant(t, validSpec()),
		mustTenant(t, Spec{ID: bariID, Slug: "bari", Status: StatusActive}))
	if err != nil {
		t.Fatal(err)
	}
	h := Resolve(reg, Options{Domain: d, Logger: quietLog})(echoTenant)
	var wg sync.WaitGroup
	for i := range 100 {
		wg.Go(func() {
			slug := []string{"monopoli", "bari"}[i%2]
			rec := serve(h, slug+".cadenza.it", nil)
			if rec.Code != http.StatusOK || rec.Body.String() != slug {
				t.Errorf("%s: %d %q", slug, rec.Code, rec.Body.String())
			}
		})
	}
	wg.Wait()
}

func TestContext(t *testing.T) {
	tn := mustTenant(t, validSpec())

	if _, ok := FromContext(context.Background()); ok {
		t.Error("context vuoto: atteso nessun tenant")
	}
	ctx := NewContext(context.Background(), tn)
	got, ok := FromContext(ctx)
	if !ok || got.ID() != tn.ID() {
		t.Fatalf("FromContext = %v, %v", got, ok)
	}
	if MustFromContext(ctx).Slug() != "monopoli" {
		t.Error("MustFromContext: slug errato")
	}

	// Un tenant zero non entra nel context e non ne oscura uno già presente.
	if NewContext(ctx, Tenant{}) != ctx {
		t.Error("NewContext con tenant zero deve restituire ctx invariato")
	}
	if _, ok := FromContext(NewContext(context.Background(), Tenant{})); ok {
		t.Error("tenant zero visto come presente")
	}

	// Una chiave con lo stesso aspetto ma di un altro tipo non interferisce.
	type ctxKey struct{}
	spoofed := context.WithValue(context.Background(), ctxKey{}, tn)
	if _, ok := FromContext(spoofed); ok {
		t.Error("una chiave esterna non deve essere letta come tenant")
	}

	defer func() {
		if recover() == nil {
			t.Error("MustFromContext senza tenant: atteso panic")
		}
	}()
	MustFromContext(context.Background())
}
