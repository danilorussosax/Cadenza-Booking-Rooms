package ratelimit

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/reqctx"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/testpg"
)

var ok200 = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })

func TestIPKey(t *testing.T) {
	// Valori di ipKeyGenerator di express-rate-limit 8 (vedi anche il confronto con Node).
	casi := map[string]string{
		"127.0.0.1":                  "127.0.0.1",
		"::ffff:127.0.0.1":           "127.0.0.1",
		"::127.0.0.1":                "127.0.0.1",
		"2001:db8:abcd:12ff:1:2:3:4": "2001:db8:abcd:1200::/56",
		"::1":                        "::/56",
		"fe80::1%lo0":                "fe80::/56",
		"":                           "",
		"non-un-ip":                  "non-un-ip",
	}
	for in, want := range casi {
		if got := IPKey(in); got != want {
			t.Errorf("IPKey(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestLimiterRispostaEHeader(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	l, err := New(Policy{Name: "loginLimiter", Limit: 2, Window: 15 * time.Minute, Hint: "auth_login"},
		Options{Store: NewMemoryStore(clock), Now: clock, ClientIP: func(*http.Request) string { return "::ffff:10.0.0.1" }})
	if err != nil {
		t.Fatal(err)
	}
	h := l.Middleware(ok200)
	var rec *httptest.ResponseRecorder
	for i := range 3 {
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("POST", "/api/auth/login", nil))
		want := []string{"limit=2, remaining=1, reset=900", "limit=2, remaining=0, reset=900", "limit=2, remaining=0, reset=900"}[i]
		if got := rec.Header().Get("RateLimit"); got != want {
			t.Errorf("richiesta %d: RateLimit = %q, want %q", i+1, got, want)
		}
		if got := rec.Header().Get("RateLimit-Policy"); got != "2;w=900" {
			t.Errorf("RateLimit-Policy = %q", got)
		}
	}
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") != "900" {
		t.Fatalf("terza richiesta = %d, Retry-After %q", rec.Code, rec.Header().Get("Retry-After"))
	}
	if body := rec.Body.String(); body != `{"error":"Troppe richieste, riprova più tardi","code":"RATE_LIMITED","retryAfter":900}`+"\n" &&
		body != `{"error":"Troppe richieste, riprova più tardi","code":"RATE_LIMITED","retryAfter":900}` {
		t.Errorf("corpo = %q", body)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json; charset=utf-8" {
		t.Errorf("Content-Type = %q", ct)
	}
	// Retry-After resta la finestra intera anche a metà finestra, come la 1.x;
	// reset invece conta i secondi che mancano.
	now = now.Add(10*time.Minute + 500*time.Millisecond)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/api/auth/login", nil))
	if rec.Header().Get("Retry-After") != "900" || rec.Header().Get("RateLimit") != "limit=2, remaining=0, reset=300" {
		t.Errorf("a metà finestra: %v", rec.Header())
	}
	// Finestra scaduta: si riparte.
	now = now.Add(5 * time.Minute)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/api/auth/login", nil))
	if rec.Code != http.StatusOK {
		t.Errorf("dopo la finestra = %d", rec.Code)
	}
}

func TestLimiterCSPReportDraft6(t *testing.T) {
	s, err := NewSet(Config{APIPerMin: 300}, mustTokens(t), Options{Store: NewMemoryStore(nil)})
	if err != nil {
		t.Fatal(err)
	}
	h := s.CSPReport.Middleware(ok200)
	var rec *httptest.ResponseRecorder
	for range 61 {
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("POST", "/api/csp-report", nil))
	}
	hd := rec.Header()
	if rec.Code != 429 || rec.Body.String() != MsgDefault || hd.Get("RateLimit-Limit") != "60" ||
		hd.Get("RateLimit-Remaining") != "0" || hd.Get("RateLimit-Policy") != "60;w=60" || hd.Get("RateLimit") != "" {
		t.Errorf("CSP: %d %q %v", rec.Code, rec.Body.String(), hd)
	}
}

type failingStore struct{ MemoryStore }

func (*failingStore) Increment(context.Context, string, time.Duration) (Result, error) {
	return Result{}, errors.New("giù")
}

// Con l'archivio in errore la richiesta passa (express-rate-limit darebbe 500).
func TestLimiterArchivioInErrore(t *testing.T) {
	l, _ := New(Policy{Name: "x", Limit: 1, Window: time.Minute}, Options{Store: &failingStore{}})
	rec := httptest.NewRecorder()
	l.Middleware(ok200).ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	if rec.Code != http.StatusOK {
		t.Errorf("status = %d", rec.Code)
	}
}

func mustTokens(t *testing.T) *auth.Tokens {
	t.Helper()
	tk, err := auth.NewTokens([]byte("segreto-di-test-lungo-abbastanza-32c"), 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	return tk
}

// tfaKey: con un tempToken pre-2FA valido la chiave è l'utente, altrimenti
// l'IP; il body resta leggibile per l'handler.
func TestTFAKey(t *testing.T) {
	tk := mustTokens(t)
	pre, err := tk.SignPre2FA(77, 0)
	if err != nil {
		t.Fatal(err)
	}
	sess, err := tk.Sign(auth.User{ID: 77})
	if err != nil {
		t.Fatal(err)
	}
	key := TFAKey(tk)
	for _, c := range []struct{ ct, body, want string }{
		{"application/json", `{"tempToken":"` + pre + `","code":"123456"}`, "tfa-u:77"},
		{"application/x-www-form-urlencoded", "tempToken=" + pre, "tfa-u:77"},
		{"application/json", `{"tempToken":"` + sess + `"}`, "1.2.3.4"}, // token di sessione: non pre-2FA
		{"application/json", `{"tempToken":123}`, "1.2.3.4"},
		{"text/plain", `{"tempToken":"` + pre + `"}`, "1.2.3.4"},
	} {
		r := httptest.NewRequest("POST", "/api/auth/2fa/verify", strings.NewReader(c.body))
		r.Header.Set("Content-Type", c.ct)
		if got := key(r, "1.2.3.4"); got != c.want {
			t.Errorf("%s %s: chiave %q, want %q", c.ct, c.body[:min(30, len(c.body))], got, c.want)
		}
		if b, err := io.ReadAll(r.Body); err != nil || string(b) != c.body {
			t.Errorf("body consumato: %q", b)
		}
	}
	// Chiave per utente.
	r := httptest.NewRequest("POST", "/x", nil)
	r = r.WithContext(auth.ContextWithIdentity(r.Context(), auth.Identity{User: auth.User{ID: 5}}))
	if got := UserOrIP(r, "1.2.3.4"); got != "u:5" {
		t.Errorf("UserOrIP = %q", got)
	}
}

func TestLoadConfig(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	if c, err := LoadConfig(env(nil), true); err != nil || c.APIPerMin != 300 || c.Disabled {
		t.Errorf("default = %+v, %v", c, err)
	}
	if c, err := LoadConfig(env(map[string]string{EnvAPIPerMin: "120", EnvDisable: "true"}), false); err != nil || c.APIPerMin != 120 || !c.Disabled {
		t.Errorf("impostata = %+v, %v", c, err)
	}
	for _, bad := range []map[string]string{
		{EnvAPIPerMin: "9"}, {EnvAPIPerMin: "10001"}, {EnvAPIPerMin: "300abc"}, {EnvDisable: "sì"},
	} {
		if _, err := LoadConfig(env(bad), false); err == nil {
			t.Errorf("%v accettata", bad)
		}
	}
	if _, err := LoadConfig(env(map[string]string{EnvDisable: "true"}), true); err == nil {
		t.Error("DISABLE_RATE_LIMIT accettata in produzione")
	}
}

// PGStore sulla tabella rate_limit_buckets del DB del tenant: stessa chiave
// della 1.x (sha256 di "<limiter>:<chiave>"), finestra fissa, reset.
func TestIntegrazionePGStore(t *testing.T) {
	pool := testpg.TenantDB(t)
	ctx := reqctx.WithTenantDB(context.Background(), pool)
	var s PGStore
	for i := 1; i <= 3; i++ {
		res, err := s.Increment(ctx, "loginLimiter:127.0.0.1", 300*time.Millisecond)
		if err != nil || res.Hits != i {
			t.Fatalf("Increment %d = %+v, %v", i, res, err)
		}
	}
	var hits int
	// Chiave della 1.x: sha256("loginLimiter:127.0.0.1").
	err := pool.QueryRow(context.Background(), `SELECT hits FROM rate_limit_buckets
		WHERE key = encode(sha256('loginLimiter:127.0.0.1'::bytea), 'hex')`).Scan(&hits)
	if err != nil || hits != 3 {
		t.Fatalf("riga della 1.x: %d, %v", hits, err)
	}
	if err := s.Decrement(ctx, "loginLimiter:127.0.0.1"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(350 * time.Millisecond)
	if res, err := s.Increment(ctx, "loginLimiter:127.0.0.1", time.Minute); err != nil || res.Hits != 1 ||
		time.Until(res.ResetAt) < 50*time.Second {
		t.Fatalf("dopo la finestra = %+v, %v", res, err)
	}
	if err := s.Reset(ctx, "loginLimiter:127.0.0.1"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Increment(context.Background(), "x", time.Minute); !errors.Is(err, ErrNoTenantDB) {
		t.Errorf("senza DB: %v", err)
	}

	// Limiter completo su PostgreSQL: 429 al sesto login.
	l, _ := New(Policy{Name: "loginLimiter", Limit: 5, Window: 15 * time.Minute}, Options{Store: s})
	h := l.Middleware(ok200)
	var rec *httptest.ResponseRecorder
	for range 6 {
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("POST", "/api/auth/login", nil).WithContext(ctx))
	}
	var body map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	if rec.Code != 429 || body["code"] != "RATE_LIMITED" || body["retryAfter"] != float64(900) {
		t.Errorf("sesto login = %d %s", rec.Code, rec.Body)
	}
}
