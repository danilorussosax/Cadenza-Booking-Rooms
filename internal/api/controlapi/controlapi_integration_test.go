package controlapi_test

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/controlapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/provisioning"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/provisioning/provisioningtest"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/tenancy"
)

const token = "token-operatore-di-prova-lungo-almeno-32"

type client struct {
	t     *testing.T
	base  string
	token string
}

func (c client) do(method, path string, body any) (int, map[string]any) {
	c.t.Helper()
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			c.t.Fatal(err)
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(c.t.Context(), method, c.base+path, rd)
	if err != nil {
		c.t.Fatal(err)
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer res.Body.Close()
	var out map[string]any
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
		c.t.Fatalf("%s %s: risposta non JSON: %v", method, path, err)
	}
	return res.StatusCode, out
}

func field(m map[string]any, path ...string) any {
	var cur any = m
	for _, p := range path {
		mm, ok := cur.(map[string]any)
		if !ok {
			return nil
		}
		cur = mm[p]
	}
	return cur
}

func TestIntegrazioneControlAPI(t *testing.T) {
	env := provisioningtest.New(t)
	quiet := slog.New(slog.DiscardHandler)
	svc := provisioning.New(env.Repo, env.Runner, provisioning.Options{Holder: "control-plane-test", LeaseTTL: 3 * time.Second, Log: quiet})
	t.Cleanup(func() { _ = svc.Close(t.Context()) })
	domain, err := tenancy.ParseDomain("cadenza.test")
	if err != nil {
		t.Fatal(err)
	}
	h, err := controlapi.New(controlapi.Deps{Service: svc, Token: token, Domain: domain, Log: quiet})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	api := client{t: t, base: srv.URL, token: token}

	// Token mancante, errato o di lunghezza diversa: 401 senza dettagli.
	for _, bad := range []string{"", "sbagliato", token + "x", strings.ToUpper(token)} {
		code, body := client{t: t, base: srv.URL, token: bad}.do("GET", "/api/control/institutes", nil)
		if code != http.StatusUnauthorized || body["code"] != "UNAUTHORIZED" {
			t.Fatalf("token %q: %d %v", bad, code, body)
		}
	}
	// Anche le rotte inesistenti chiedono il token prima del 404.
	if code, _ := (client{t: t, base: srv.URL}).do("GET", "/api/control/nulla", nil); code != http.StatusUnauthorized {
		t.Fatalf("rotta inesistente senza token: %d", code)
	}
	if code, _ := (client{t: t, base: srv.URL}).do("GET", "/api/health", nil); code != http.StatusOK {
		t.Fatalf("health: %d", code)
	}

	// Catalogo dei moduli.
	if code, body := api.do("GET", "/api/control/modules", nil); code != 200 || len(body["modules"].([]any)) != 2 {
		t.Fatalf("moduli: %d %v", code, body)
	}

	// Creazione con avvio del provisioning.
	code, body := api.do("POST", "/api/control/institutes", map[string]any{"slug": "monopoli", "modules": []string{"monte_ore"}})
	if code != http.StatusAccepted {
		t.Fatalf("creazione: %d %v", code, body)
	}
	id, _ := field(body, "institute", "id").(string)
	if id == "" || field(body, "institute", "canonicalHost") != "monopoli.cadenza.test" {
		t.Fatalf("istituto creato: %v", body)
	}
	// Stato fino ad active.
	deadline := time.Now().Add(30 * time.Second)
	for {
		code, body = api.do("GET", "/api/control/institutes/"+id, nil)
		if code != 200 {
			t.Fatalf("stato: %d %v", code, body)
		}
		if field(body, "institute", "status") == "active" {
			break
		}
		if field(body, "provisioning", "state") == "failed" || time.Now().After(deadline) {
			t.Fatalf("provisioning non completato: %v", body)
		}
		time.Sleep(50 * time.Millisecond)
	}
	if field(body, "provisioning", "state") != "succeeded" || len(body["checkpoints"].([]any)) != 5 ||
		field(body, "institute", "serviceable") != true || field(body, "institute", "hasDbSecret") != true {
		t.Fatalf("stato finale: %v", body)
	}
	// Riprovare su un attivo: 200, nessuna nuova esecuzione.
	if code, body = api.do("POST", "/api/control/institutes/"+id+"/provision", nil); code != 200 {
		t.Fatalf("provision su attivo: %d %v", code, body)
	}

	// Duplicati e input non validi.
	if code, body = api.do("POST", "/api/control/institutes", map[string]any{"slug": "monopoli", "provision": false}); code != 409 || body["code"] != "SLUG_TAKEN" {
		t.Fatalf("slug duplicato: %d %v", code, body)
	}
	for _, b := range []map[string]any{
		{"slug": "admin"},
		{"slug": "bari", "modules": []string{"monteOre"}},
		{"slug": "bari", "timezone": "Marte/Olimpo"},
		{"slug": "bari", "sconosciuto": 1},
	} {
		if code, body = api.do("POST", "/api/control/institutes", b); code != 400 || body["code"] != "VALIDATION_ERROR" {
			t.Fatalf("input %v: %d %v", b, code, body)
		}
	}

	// Elenco.
	code, body = api.do("GET", "/api/control/institutes?status=active", nil)
	if list, _ := body["institutes"].([]any); code != 200 || len(list) != 1 {
		t.Fatalf("elenco: %d %v", code, body)
	}
	if code, _ = api.do("GET", "/api/control/institutes?status=boh", nil); code != 400 {
		t.Fatalf("stato sconosciuto: %d", code)
	}

	// Moduli.
	code, body = api.do("PUT", "/api/control/institutes/"+id+"/modules", map[string]any{"modules": []string{"prestiti", "monte_ore"}, "reason": "upgrade"})
	if mods, _ := field(body, "institute", "modules").([]any); code != 200 || len(mods) != 2 {
		t.Fatalf("moduli: %d %v", code, body)
	}
	if code, body = api.do("PUT", "/api/control/institutes/"+id+"/modules", map[string]any{"modules": []string{"analytics"}}); code != 400 {
		t.Fatalf("modulo fuori catalogo: %d %v", code, body)
	}
	if code, _ = api.do("PUT", "/api/control/institutes/"+id+"/modules", map[string]any{}); code != 400 {
		t.Fatalf("moduli assenti: %d", code)
	}

	// Sospensione e riattivazione.
	if code, body = api.do("POST", "/api/control/institutes/"+id+"/suspend", map[string]any{"reason": "morosità"}); code != 200 ||
		field(body, "institute", "status") != "suspended" || field(body, "institute", "serviceable") != false {
		t.Fatalf("sospensione: %d %v", code, body)
	}
	if code, body = api.do("POST", "/api/control/institutes/"+id+"/suspend", nil); code != 409 || body["code"] != "INVALID_TRANSITION" {
		t.Fatalf("doppia sospensione: %d %v", code, body)
	}
	if code, body = api.do("POST", "/api/control/institutes/"+id+"/resume", nil); code != 200 || field(body, "institute", "status") != "active" {
		t.Fatalf("riattivazione: %d %v", code, body)
	}
	if code, body = api.do("POST", "/api/control/institutes/"+id+"/abandon", nil); code != 409 || body["code"] != "NOT_COMPENSABLE" {
		t.Fatalf("abbandono di un attivo: %d %v", code, body)
	}

	// Istituto registrato senza provisioning, poi abbandonato.
	code, body = api.do("POST", "/api/control/institutes", map[string]any{"slug": "bari", "provision": false, "modules": []string{}})
	if code != 201 || field(body, "institute", "status") != "pending" || len(field(body, "institute", "modules").([]any)) != 0 {
		t.Fatalf("creazione senza provisioning: %d %v", code, body)
	}
	bari := field(body, "institute", "id").(string)
	if code, body = api.do("POST", "/api/control/institutes/"+bari+"/abandon", map[string]any{"reason": "prova"}); code != 200 || field(body, "institute", "status") != "archived" {
		t.Fatalf("abbandono: %d %v", code, body)
	}

	// Id inesistenti o malformati.
	for _, p := range []string{"/api/control/institutes/00000000-0000-4000-8000-000000000001", "/api/control/institutes/nonuuid"} {
		if code, body = api.do("GET", p, nil); code != 404 || body["code"] != "NOT_FOUND" {
			t.Fatalf("%s: %d %v", p, code, body)
		}
	}

	// Il dettaglio non espone il riferimento al segreto né la DSN.
	code, body = api.do("GET", "/api/control/institutes/"+id, nil)
	raw, _ := json.Marshal(body)
	if code != 200 || strings.Contains(string(raw), "dsn-template:") || strings.Contains(string(raw), "postgres://") {
		t.Fatalf("dettaglio con segreti: %s", raw)
	}
	if mods, _ := field(body, "institute", "modules").([]any); !slices.Equal(toStrings(mods), []string{"monte_ore", "prestiti"}) {
		t.Fatalf("moduli finali %v", mods)
	}
}

func toStrings(in []any) []string {
	out := make([]string, 0, len(in))
	for _, v := range in {
		s, _ := v.(string)
		out = append(out, s)
	}
	return out
}

func TestNewValida(t *testing.T) {
	d, _ := tenancy.ParseDomain("cadenza.test")
	if _, err := controlapi.New(controlapi.Deps{Token: token, Domain: d}); err == nil {
		t.Fatal("Service mancante accettato")
	}
}
