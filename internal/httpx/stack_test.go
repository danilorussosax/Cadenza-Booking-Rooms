package httpx

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/platform"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/reqctx"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/tenancy"
)

const tenantID = "0b9e6a52-3c1f-4d7e-9a41-5f2c8e7d1a30"

// fakeDB è una DBTX finta: basta che sia riconoscibile nel contesto.
type fakeDB struct{ name string }

func (fakeDB) Exec(context.Context, string, ...any) (pgconn.CommandTag, error) {
	return pgconn.CommandTag{}, nil
}
func (fakeDB) Query(context.Context, string, ...any) (pgx.Rows, error) { return nil, errors.New("no") }
func (fakeDB) QueryRow(context.Context, string, ...any) pgx.Row        { return nil }

// fakeConns conta prestiti e rilasci.
type fakeConns struct {
	mu       sync.Mutex
	acquired int
	released int
	err      error
	lastID   uuid.UUID
}

type fakeConn struct {
	c    *fakeConns
	once sync.Once
}

func (f *fakeConn) DB() tenantdb.DBTX { return fakeDB{name: "tenant"} }
func (f *fakeConn) Release() {
	f.once.Do(func() {
		f.c.mu.Lock()
		f.c.released++
		f.c.mu.Unlock()
	})
}

func (f *fakeConns) Acquire(_ context.Context, id uuid.UUID) (TenantConn, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastID = id
	if f.err != nil {
		return nil, f.err
	}
	f.acquired++
	return &fakeConn{c: f}, nil
}

func (f *fakeConns) counts() (int, int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.acquired, f.released
}

type fixture struct {
	conns *fakeConns
	auth  *auth.Service
	stack *Stack
	users auth.UserStoreFunc
}

func newFixture(t *testing.T, users auth.UserStoreFunc) *fixture {
	t.Helper()
	d, err := tenancy.ParseDomain("localhost")
	if err != nil {
		t.Fatal(err)
	}
	active, err := tenancy.New(tenancy.Spec{ID: tenantID, Slug: "e2e", Status: tenancy.StatusActive})
	if err != nil {
		t.Fatal(err)
	}
	suspended, err := tenancy.New(tenancy.Spec{ID: "7d3c2b1a-0f9e-4c8d-b7a6-1e2f3a4b5c6d", Slug: "sospeso", Status: tenancy.StatusSuspended})
	if err != nil {
		t.Fatal(err)
	}
	reg, err := tenancy.NewStaticRegistry(d, active, suspended)
	if err != nil {
		t.Fatal(err)
	}
	svc, err := auth.New(auth.Config{Secret: []byte("segreto-di-test"), TwoFAGraceDays: 7})
	if err != nil {
		t.Fatal(err)
	}
	f := &fixture{conns: &fakeConns{}, auth: svc, users: users}
	var store auth.UserStore
	if users != nil {
		store = users
	}
	f.stack, err = NewStack(Options{
		Registry: reg,
		Tenancy:  tenancy.Options{Domain: d},
		Conns:    f.conns,
		Auth:     svc,
		Users:    store,
	})
	if err != nil {
		t.Fatal(err)
	}
	return f
}

type response struct {
	status int
	header http.Header
	body   map[string]any
	raw    string
}

func serve(t *testing.T, h http.Handler, host, path, token string) response {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.Host = host
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	r := response{status: rec.Code, header: rec.Header(), raw: rec.Body.String()}
	_ = json.Unmarshal(rec.Body.Bytes(), &r.body)
	return r
}

// echo risponde con ciò che trova nel contesto.
var echo = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
	t, _ := tenancy.FromContext(r.Context())
	_, hasDB := reqctx.TenantDB(r.Context())
	id, hasID := auth.IdentityFromContext(r.Context())
	out := map[string]any{"tenant": t.Slug(), "db": hasDB, "identity": hasID}
	if hasID {
		out["email"] = id.User.Email
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(out)
})

func adminUser() *auth.User {
	return &auth.User{ID: 1, Email: "admin@test.local", Role: auth.RoleAdmin, Status: auth.StatusApproved,
		IsActive: true, TwoFAEnabled: true, CreatedAt: time.Now()}
}

func TestPublicMetteTenantEDB(t *testing.T) {
	f := newFixture(t, nil)
	rt := NewRouter(f.stack)
	rt.Public("GET /api/pubblica", echo)
	h := rt.Handler()

	r := serve(t, h, "e2e.localhost:3100", "/api/pubblica", "")
	if r.status != http.StatusOK || r.body["tenant"] != "e2e" || r.body["db"] != true || r.body["identity"] != false {
		t.Fatalf("risposta = %d %s", r.status, r.raw)
	}
	if acq, rel := f.conns.counts(); acq != 1 || rel != 1 {
		t.Errorf("prestiti = %d, rilasci = %d; want 1, 1", acq, rel)
	}
	if f.conns.lastID != uuid.MustParse(tenantID) {
		t.Errorf("connessione chiesta per %s", f.conns.lastID)
	}
}

func TestHostSconosciutoESospeso(t *testing.T) {
	f := newFixture(t, nil)
	rt := NewRouter(f.stack)
	rt.Public("GET /api/pubblica", echo)
	rt.Authenticated("GET /api/privata", echo)
	h := rt.Handler()

	for _, path := range []string{"/api/pubblica", "/api/privata"} {
		r := serve(t, h, "ignoto.localhost", path, "")
		if r.status != http.StatusNotFound || r.body["code"] != tenancy.CodeTenantNotFound {
			t.Errorf("%s host sconosciuto = %d %s", path, r.status, r.raw)
		}
		r = serve(t, h, "sospeso.localhost", path, "")
		if r.status != http.StatusServiceUnavailable || r.body["code"] != tenancy.CodeTenantUnavailable {
			t.Errorf("%s tenant sospeso = %d %s", path, r.status, r.raw)
		}
	}
	if acq, _ := f.conns.counts(); acq != 0 {
		t.Errorf("connessioni prese per host non serviti: %d", acq)
	}
	// Rotta sconosciuta: 404 JSON senza registro né DB.
	r := serve(t, h, "e2e.localhost", "/api/non-esiste", "")
	if r.status != http.StatusNotFound || r.body["code"] != "NOT_FOUND" {
		t.Errorf("rotta sconosciuta = %d %s", r.status, r.raw)
	}
}

func TestAuthenticated(t *testing.T) {
	user := adminUser()
	var calls int
	f := newFixture(t, func(ctx context.Context, id int64) (*auth.User, error) {
		calls++
		// L'utente si carica dopo che la connessione è nel contesto.
		if _, ok := reqctx.TenantDB(ctx); !ok {
			return nil, errors.New("UserStore chiamato senza DB del tenant")
		}
		if id != user.ID {
			return nil, auth.ErrUserNotFound
		}
		u := *user
		return &u, nil
	})
	rt := NewRouter(f.stack)
	rt.Public("GET /api/pubblica", echo)
	rt.Authenticated("GET /api/privata", echo)
	h := rt.Handler()

	// La rotta pubblica non chiede il token.
	if r := serve(t, h, "e2e.localhost", "/api/pubblica", ""); r.status != http.StatusOK {
		t.Errorf("pubblica = %d %s", r.status, r.raw)
	}
	if r := serve(t, h, "e2e.localhost", "/api/privata", ""); r.status != http.StatusUnauthorized || r.body["error"] != "Token mancante" {
		t.Errorf("senza token = %d %s", r.status, r.raw)
	}
	if r := serve(t, h, "e2e.localhost", "/api/privata", "non.un.token"); r.status != http.StatusUnauthorized {
		t.Errorf("token malformato = %d %s", r.status, r.raw)
	}
	token, err := f.auth.Sign(*user)
	if err != nil {
		t.Fatal(err)
	}
	r := serve(t, h, "e2e.localhost", "/api/privata", token)
	if r.status != http.StatusOK || r.body["email"] != user.Email || r.body["db"] != true || r.body["tenant"] != "e2e" {
		t.Errorf("con token = %d %s", r.status, r.raw)
	}
	if calls != 1 {
		t.Errorf("UserStore chiamato %d volte, want 1", calls)
	}
	if acq, rel := f.conns.counts(); acq != rel || acq != 4 {
		t.Errorf("prestiti = %d, rilasci = %d; want 4, 4", acq, rel)
	}
}

func TestRilascioAncheConPanic(t *testing.T) {
	f := newFixture(t, nil)
	rt := NewRouter(f.stack)
	rt.Public("GET /api/panico", http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic("handler rotto")
	}))
	r := serve(t, rt.Handler(), "e2e.localhost", "/api/panico", "")
	if r.status != http.StatusInternalServerError || r.body["code"] != "INTERNAL" {
		t.Errorf("panic = %d %s", r.status, r.raw)
	}
	if acq, rel := f.conns.counts(); acq != 1 || rel != 1 {
		t.Errorf("prestiti = %d, rilasci = %d; want 1, 1", acq, rel)
	}
}

func TestAcquireFallito(t *testing.T) {
	cases := []struct {
		name       string
		err        error
		retryAfter string
	}{
		{"timeout", fmt.Errorf("%w: %w", platform.ErrAcquireTimeout, context.DeadlineExceeded), "1"},
		{"gestore chiuso", platform.ErrPoolClosed, ""},
		{"DB irraggiungibile", errors.New("dial tcp 127.0.0.1:5432: password=segreta"), ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newFixture(t, nil)
			f.conns.err = c.err
			rt := NewRouter(f.stack)
			rt.Authenticated("GET /api/privata", echo)
			r := serve(t, rt.Handler(), "e2e.localhost", "/api/privata", "")
			if r.status != http.StatusServiceUnavailable || r.body["error"] == "" {
				t.Errorf("risposta = %d %s", r.status, r.raw)
			}
			if got := r.header.Get("Retry-After"); got != c.retryAfter {
				t.Errorf("Retry-After = %q, want %q", got, c.retryAfter)
			}
			if strings.Contains(r.raw, "segreta") || strings.Contains(r.raw, "dial tcp") {
				t.Errorf("dettaglio interno esposto: %s", r.raw)
			}
		})
	}
}

// Senza Resolve davanti (errore di cablaggio) il middleware del DB risponde
// 500 invece di prendere una connessione a caso.
func TestTenantDBSenzaTenant(t *testing.T) {
	f := newFixture(t, nil)
	rec := httptest.NewRecorder()
	f.stack.tenantDB(echo).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/x", nil))
	if rec.Code != http.StatusInternalServerError {
		t.Errorf("status = %d", rec.Code)
	}
	if acq, _ := f.conns.counts(); acq != 0 {
		t.Errorf("connessione presa senza tenant")
	}
}

func TestNewStackValida(t *testing.T) {
	if _, err := NewStack(Options{}); err == nil {
		t.Error("Options vuote accettate")
	}
}

// Recover non tocca una risposta già iniziata oltre a troncarla, e lascia
// passare http.ErrAbortHandler.
func TestRecoverRispostaIniziata(t *testing.T) {
	h := Recover(nil)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusAccepted)
		panic("dopo l'intestazione")
	}))
	defer func() {
		if v := recover(); v != http.ErrAbortHandler {
			t.Errorf("recover = %v, want http.ErrAbortHandler", v)
		}
	}()
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
}
