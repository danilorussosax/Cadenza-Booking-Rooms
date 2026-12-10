package httpx

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/secheaders"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/tenancy"
)

var okHandler = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })

func guardFor(t *testing.T, production bool, extra ...string) http.Handler {
	t.Helper()
	d, err := tenancy.ParseDomain("cadenza.it")
	if err != nil {
		t.Fatal(err)
	}
	tn, err := tenancy.New(tenancy.Spec{ID: tenantID, Slug: "monopoli", Status: tenancy.StatusActive})
	if err != nil {
		t.Fatal(err)
	}
	g := OriginGuard(OriginGuardOptions{Domain: d, Production: production, ExtraOrigins: extra})(okHandler)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		g.ServeHTTP(w, r.WithContext(tenancy.NewContext(r.Context(), tn)))
	})
}

func TestOriginGuard(t *testing.T) {
	type caso struct {
		method, path, host, origin, referer string
		prod                                bool
		want                                int
	}
	casi := []caso{
		{"GET", "/api/x", "monopoli.cadenza.it", "https://evil.example", "", true, 200},
		{"OPTIONS", "/api/x", "monopoli.cadenza.it", "", "", true, 200},
		{"POST", "/api/x", "monopoli.cadenza.it", "", "", true, 403},
		{"POST", "/api/x", "monopoli.cadenza.it", "https://evil.example", "", true, 403},
		{"POST", "/api/x", "monopoli.cadenza.it", "null", "", true, 403},
		// same-origin come la 1.x (il processo vede http dietro il proxy)
		{"POST", "/api/x", "monopoli.cadenza.it", "http://monopoli.cadenza.it", "", false, 200},
		// origine canonica dell'istituto: https sull'host del tenant
		{"POST", "/api/x", "monopoli.cadenza.it", "https://monopoli.cadenza.it", "", true, 200},
		{"POST", "/api/x", "monopoli.cadenza.it", "https://MONOPOLI.cadenza.it:443", "", true, 200},
		{"DELETE", "/api/x", "monopoli.cadenza.it", "", "https://monopoli.cadenza.it/prenotazioni?x=1", true, 200},
		// un altro istituto non è mai ammesso
		{"POST", "/api/x", "monopoli.cadenza.it", "https://bari.cadenza.it", "", true, 403},
		{"POST", "/api/x", "monopoli.cadenza.it", "https://cadenza.it", "", true, 403},
		{"POST", "/api/x", "monopoli.cadenza.it", "https://monopoli.cadenza.it.evil.example", "", true, 403},
		// in produzione solo https sulla porta predefinita
		{"POST", "/api/x", "monopoli.cadenza.it", "https://monopoli.cadenza.it:8443", "", true, 403},
		{"POST", "/api/x", "monopoli.cadenza.it", "http://monopoli.cadenza.it", "", true, 200}, // same-origin (Host)
		{"POST", "/api/x", "monopoli.cadenza.it:8080", "http://monopoli.cadenza.it:9090", "", true, 403},
		{"POST", "/api/x", "monopoli.cadenza.it:8080", "http://monopoli.cadenza.it:9090", "", false, 200},
		// localhost solo fuori produzione
		{"POST", "/api/x", "monopoli.cadenza.it", "http://localhost:5173", "", false, 200},
		{"POST", "/api/x", "monopoli.cadenza.it", "http://127.0.0.1", "", false, 200},
		{"POST", "/api/x", "monopoli.cadenza.it", "http://localhost:5173", "", true, 403},
		// esenzioni
		{"POST", "/api/messaging/whatsapp", "monopoli.cadenza.it", "", "", true, 200},
		{"POST", "/api/csp-report", "monopoli.cadenza.it", "", "", true, 200},
		{"POST", "/api/messagingx", "monopoli.cadenza.it", "", "", true, 403},
		// origini in più
		{"POST", "/api/x", "monopoli.cadenza.it", "https://app.example.org", "", true, 200},
	}
	for _, c := range casi {
		h := guardFor(t, c.prod, "https://app.example.org/")
		r := httptest.NewRequest(c.method, c.path, nil)
		r.Host = c.host
		if c.origin != "" {
			r.Header.Set("Origin", c.origin)
		}
		if c.referer != "" {
			r.Header.Set("Referer", c.referer)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		if rec.Code != c.want {
			t.Errorf("%s %s host=%s origin=%q referer=%q prod=%v: %d, want %d", c.method, c.path, c.host, c.origin, c.referer, c.prod, rec.Code, c.want)
		}
		if rec.Code == 403 && strings.TrimSpace(rec.Body.String()) != `{"error":"Origine della richiesta non autorizzata","code":"ORIGIN_FORBIDDEN"}` {
			t.Errorf("corpo del 403: %s", rec.Body)
		}
	}
}

func TestBodyLimit(t *testing.T) {
	echo := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := io.ReadAll(r.Body); err != nil {
			http.Error(w, err.Error(), http.StatusRequestEntityTooLarge)
			return
		}
		w.WriteHeader(http.StatusOK)
	})
	h := BodyLimit(10, 5)(echo)
	for _, c := range []struct {
		ct, body string
		chunked  bool
		want     int
	}{
		{"application/json", `{"a":1}`, false, 200},
		{"application/json; charset=utf-8", `{"a":12345}`, false, 413},
		{"application/json", `{"a":12345}`, true, 413},
		{"application/x-www-form-urlencoded", "a=123", false, 200},
		{"application/x-www-form-urlencoded", "a=1234", false, 413},
		{"multipart/form-data; boundary=x", strings.Repeat("x", 100), false, 200},
	} {
		r := httptest.NewRequest("POST", "/", strings.NewReader(c.body))
		r.Header.Set("Content-Type", c.ct)
		if c.chunked {
			r.ContentLength = -1
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		if rec.Code != c.want {
			t.Errorf("%s %q chunked=%v: %d, want %d", c.ct, c.body, c.chunked, rec.Code, c.want)
		}
	}
}

func TestRequestID(t *testing.T) {
	var seen string
	h := RequestID(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { seen = RequestIDFromContext(r.Context()) }))
	rec := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set(HeaderRequestID, "abc-123")
	h.ServeHTTP(rec, r)
	if rec.Header().Get(HeaderRequestID) != "abc-123" || seen != "abc-123" {
		t.Errorf("id ripreso: %q %q", rec.Header().Get(HeaderRequestID), seen)
	}
	rec = httptest.NewRecorder()
	r = httptest.NewRequest("GET", "/", nil)
	r.Header.Set(HeaderRequestID, "a b\x01")
	h.ServeHTTP(rec, r)
	if got := rec.Header().Get(HeaderRequestID); len(got) != 36 || got != seen {
		t.Errorf("id generato: %q", got)
	}
}

func TestWithRoutesEChain(t *testing.T) {
	var order []string
	mw := func(name string) Middleware {
		return func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				order = append(order, name)
				next.ServeHTTP(w, r)
			})
		}
	}
	mux := http.NewServeMux()
	reg := WithRoutes(mux, map[string]Middleware{"POST /a": mw("limiter")})
	reg.Handle("POST /a", Chain(mw("uno"), nil, mw("due"))(okHandler))
	reg.Handle("POST /b", okHandler)
	mux.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("POST", "/a", nil))
	mux.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("POST", "/b", nil))
	if strings.Join(order, ",") != "limiter,uno,due" {
		t.Errorf("ordine = %v", order)
	}
}

func TestLoadSecurityConfig(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	c, err := LoadSecurityConfig(env(nil), true)
	if err != nil || !c.TrustProxy || c.OriginGuardOff || c.RateLimit.APIPerMin != 300 {
		t.Errorf("produzione = %+v, %v", c, err)
	}
	c, err = LoadSecurityConfig(env(map[string]string{EnvTrustProxy: "false", EnvExtraOrigins: "https://a.example, http://b.example:8080",
		EnvDisableOriginGuard: "true", "DISABLE_RATE_LIMIT": "true"}), false)
	if err != nil || c.TrustProxy || !c.OriginGuardOff || len(c.ExtraOrigins) != 2 || !c.RateLimit.Disabled {
		t.Errorf("sviluppo = %+v, %v", c, err)
	}
	for _, bad := range []map[string]string{{EnvTrustProxy: "1"}, {EnvExtraOrigins: "nonunurl"}, {EnvDisableOriginGuard: "true"}} {
		if _, err := LoadSecurityConfig(env(bad), true); err == nil {
			t.Errorf("%v accettata in produzione", bad)
		}
	}
}

// Gli header di sicurezza valgono per ogni risposta, anche i 404 JSON.
func TestSecheadersSuOgniRisposta(t *testing.T) {
	h := Chain(RequestID, secheaders.Middleware(secheaders.Options{Production: true}))(http.NotFoundHandler())
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/ignota", nil))
	want := secheaders.Headers(secheaders.Options{Production: true})
	for k := range want {
		if rec.Header().Get(k) != want.Get(k) {
			t.Errorf("%s = %q, want %q", k, rec.Header().Get(k), want.Get(k))
		}
	}
	if !strings.HasSuffix(rec.Header().Get("Content-Security-Policy"), ";upgrade-insecure-requests") ||
		rec.Header().Get("Strict-Transport-Security") == "" {
		t.Error("in produzione mancano HSTS o upgrade-insecure-requests")
	}
	dev := secheaders.Headers(secheaders.Options{})
	if dev.Get("Strict-Transport-Security") != "" || strings.Contains(dev.Get("Content-Security-Policy"), "upgrade") {
		t.Error("HSTS fuori produzione")
	}
}
