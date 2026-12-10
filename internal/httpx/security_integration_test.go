package httpx

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/audit"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/httpx/clientip"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/platform"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/ratelimit"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/tenancy"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/testpg"
)

func TestClientIP(t *testing.T) {
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = "10.0.0.1:5555"
	r.Header.Add("X-Forwarded-For", "1.1.1.1, 2.2.2.2")
	r.Header.Add("X-Forwarded-For", "3.3.3.3")
	if got := (clientip.Resolver{}).IP(r); got != "10.0.0.1" {
		t.Errorf("senza proxy = %q", got)
	}
	if got := (clientip.Resolver{TrustProxy: true}).IP(r); got != "3.3.3.3" {
		t.Errorf("con proxy = %q", got)
	}
}

// Catena completa con NewSecurity su PostgreSQL: header di sicurezza, rate
// limit di default e per rotta sulla tabella del tenant, origin guard,
// audit con l'autore preso dall'autenticazione della rotta.
func TestIntegrazioneSecurity(t *testing.T) {
	pool := testpg.TenantDB(t)
	ctx := context.Background()
	var uid int64
	if err := pool.QueryRow(ctx, `INSERT INTO users (email, "firstName", "lastName", role, status, "isActive",
			"twoFaEnabled", "createdAt", "updatedAt")
		VALUES ('admin@test.local', 'A', 'B', 'admin', 'approved', true, true, now(), now()) RETURNING id`).Scan(&uid); err != nil {
		t.Fatal(err)
	}
	pm, err := platform.NewPoolManager(func(context.Context, uuid.UUID) (platform.TenantPool[*pgxpool.Conn], error) {
		return sharedPool{pool}, nil
	}, platform.PoolConfig{MaxConns: 4, MaxConnsPerTenant: 4, AcquireTimeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pm.Close(context.Background()) })

	d, _ := tenancy.ParseDomain("localhost")
	tn, _ := tenancy.New(tenancy.Spec{ID: tenantID, Slug: "e2e", Status: tenancy.StatusActive})
	reg, _ := tenancy.NewStaticRegistry(d, tn)
	svc, _ := auth.New(auth.Config{Secret: []byte("segreto-di-test")})

	cfg, err := LoadSecurityConfig(func(k string) string {
		return map[string]string{ratelimit.EnvAPIPerMin: "10"}[k]
	}, false)
	if err != nil {
		t.Fatal(err)
	}
	sec, err := NewSecurity(cfg, SecurityDeps{Domain: d, Tokens: svc.Tokens})
	if err != nil {
		t.Fatal(err)
	}
	stack, err := NewStack(Options{Registry: reg, Tenancy: tenancy.Options{Domain: d}, Conns: PoolConns(pm),
		Auth: svc, Middlewares: sec.Middlewares})
	if err != nil {
		t.Fatal(err)
	}
	rt := NewRouter(stack)
	tr := WithRoutes(rt.Tenant(), sec.Routes)
	tr.Handle("POST /api/auth/login", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	tr.Handle("PUT /api/structure/rooms/{id}", stack.RequireUser(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_, _ = w.Write([]byte(`{"room":{"id":` + r.PathValue("id") + `},"echo":` + string(b) + `}`))
	})))
	tr.Handle("GET /api/ping", okHandler)
	h := rt.Handler()
	token, _ := svc.Sign(auth.User{ID: uid, Role: auth.RoleAdmin})

	do := func(method, path, origin, body, ip string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "http://e2e.localhost:3100"+path, strings.NewReader(body))
		r.RemoteAddr = ip + ":1234"
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Authorization", "Bearer "+token)
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		return rec
	}

	// Modifica ammessa: 200, header di sicurezza e rate limit, riga di audit
	// con l'autore.
	rec := do("PUT", "/api/structure/rooms/3", "http://e2e.localhost:3100", `{"name":"Aula","password":"x"}`, "10.0.0.1")
	if rec.Code != 200 || rec.Header().Get("Content-Security-Policy") == "" || rec.Header().Get("X-Request-Id") == "" ||
		rec.Header().Get("RateLimit") != "limit=10, remaining=9, reset=60" {
		t.Fatalf("PUT = %d %v %s", rec.Code, rec.Header(), rec.Body)
	}
	var actor *int64
	var payload, response string
	if err := pool.QueryRow(ctx, `SELECT "actorId", payload::text, response::text FROM audit_log`).Scan(&actor, &payload, &response); err != nil {
		t.Fatal(err)
	}
	if actor == nil || *actor != uid || payload != `{"name":"Aula","password":"[REDACTED]"}` ||
		response != `{"entityId":3,"entityKey":"room"}` {
		t.Errorf("audit: actor=%v payload=%s response=%s", actor, payload, response)
	}

	// Origine di un altro istituto: 403, nessuna riga, ma la richiesta conta.
	rec = do("PUT", "/api/structure/rooms/3", "http://altro.localhost:3100", `{}`, "10.0.0.1")
	if rec.Code != 403 || rec.Header().Get("RateLimit") != "limit=10, remaining=8, reset=60" {
		t.Errorf("origine estranea = %d %v", rec.Code, rec.Header())
	}

	// Login: limiter per rotta (5 / 15 min) dentro il limiter di default.
	for i := range 6 {
		rec = do("POST", "/api/auth/login", "http://e2e.localhost:3100", `{}`, "10.0.0.2")
		if i < 5 && rec.Code != 401 {
			t.Fatalf("login %d = %d", i+1, rec.Code)
		}
	}
	if rec.Code != 429 || rec.Header().Get("Retry-After") != "900" || rec.Header().Get("RateLimit") != "limit=5, remaining=0, reset=900" {
		t.Errorf("sesto login = %d %v %s", rec.Code, rec.Header(), rec.Body)
	}

	// Limiter di default: oltre 10 richieste al minuto dallo stesso IP.
	for range 10 {
		rec = do("GET", "/api/ping", "", "", "10.0.0.3")
	}
	rec = do("GET", "/api/ping", "", "", "10.0.0.3")
	if rec.Code != 429 || rec.Header().Get("Retry-After") != "60" {
		t.Errorf("undicesima richiesta = %d %v", rec.Code, rec.Header())
	}

	var n int
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM audit_log`).Scan(&n)
	if n != 1 {
		t.Errorf("righe di audit = %d, want 1", n)
	}
	if rep, err := audit.Verify(ctx, pool, 0); err != nil || !rep.OK {
		t.Errorf("Verify = %+v %v", rep, err)
	}
	if s := pm.Stats(); s.InUse != 0 {
		t.Errorf("connessioni in prestito: %d", s.InUse)
	}
}
