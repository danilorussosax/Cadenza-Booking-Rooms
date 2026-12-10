package bookingsapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/bookingsapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/booking/lifecycle"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/booking/lifecycle/lifecycletest"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/booking/waitlist"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/reqctx"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/testpg"
)

// testEnv è un server httptest con le rotte del pacchetto su un DB tenant.
type testEnv struct {
	pool      *pgxpool.Pool
	srv       *httptest.Server
	validator *lifecycletest.Validator
	mailer    *lifecycletest.Mailer
	suggester *lifecycletest.Suggester
}

type envOptions struct {
	validator      *lifecycletest.Validator
	suggester      *lifecycletest.Suggester
	suggestTimeout time.Duration
	seed           []string
}

// testUsers sono gli utenti finti: il ruolo arriva da "Authorization:
// Bearer <chiave>" e fakeAuthenticate lo mette nel contesto al posto del
// middleware vero del core.
var testUsers = map[string]auth.User{
	auth.RoleAdmin:    lifecycletest.Users[auth.RoleAdmin],
	auth.RoleStudente: lifecycletest.Users[auth.RoleStudente],
	auth.RoleDocente:  lifecycletest.Users[auth.RoleDocente],
	"pending":         {ID: 4, Email: "pending@test.local", Role: auth.RoleDocente, Status: auth.StatusPending, IsActive: true},
	"senzacorso":      {ID: 3, Email: "docente@test.local", Role: auth.RoleDocente, Status: auth.StatusApproved, IsActive: true},
}

func fakeAuthenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		user, ok := testUsers[key]
		if !ok {
			apierror.Write(w, apierror.HTTP(http.StatusUnauthorized, "Token mancante"))
			return
		}
		next.ServeHTTP(w, r.WithContext(auth.ContextWithIdentity(r.Context(), auth.Identity{User: user})))
	})
}

func newEnv(t *testing.T, opts envOptions) *testEnv {
	t.Helper()
	pool := testpg.TenantDB(t)
	for _, s := range append([]string{lifecycletest.Seed}, opts.seed...) {
		if _, err := pool.Exec(context.Background(), s); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	e := &testEnv{pool: pool, validator: opts.validator, mailer: &lifecycletest.Mailer{}, suggester: opts.suggester}
	if e.validator == nil {
		e.validator = &lifecycletest.Validator{CheckConflicts: true}
	}
	if e.suggester == nil {
		e.suggester = &lifecycletest.Suggester{}
	}
	life, err := lifecycle.New(lifecycle.Config{
		Validator: e.validator,
		Mailer:    e.mailer,
		Waitlist:  waitlist.New(waitlist.Config{}),
	})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	bookingsapi.Register(mux, bookingsapi.Deps{
		Authenticate:   fakeAuthenticate,
		Lifecycle:      life,
		Suggester:      e.suggester,
		SuggestTimeout: opts.suggestTimeout,
	})
	handler := apierror.JSONFallback(mux)
	// Come httpx in produzione: una connessione (*pgxpool.Conn) per
	// richiesta, restituita al pool a fine richiesta.
	e.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := pool.Acquire(r.Context())
		if err != nil {
			apierror.Write(w, err)
			return
		}
		defer conn.Release()
		handler.ServeHTTP(w, r.WithContext(reqctx.WithTenantDB(r.Context(), conn)))
	}))
	t.Cleanup(e.srv.Close)
	return e
}

type response struct {
	status int
	header http.Header
	body   []byte
}

func (r response) json(t *testing.T) map[string]any {
	t.Helper()
	var v map[string]any
	if err := json.Unmarshal(r.body, &v); err != nil {
		t.Fatalf("corpo non JSON (%d): %s", r.status, r.body)
	}
	return v
}

func (e *testEnv) do(t *testing.T, method, path, who string, body any) response {
	t.Helper()
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, e.srv.URL+path, rd)
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if who != "" {
		req.Header.Set("Authorization", "Bearer "+who)
	}
	res, err := e.srv.Client().Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return response{status: res.StatusCode, header: res.Header, body: b}
}

// slotBody è una fascia di un'ora fra days giorni alle hour UTC, come la
// manda il frontend (toISOString).
func slotBody(days, hour int) map[string]any {
	d := time.Now().UTC().AddDate(0, 0, days)
	start := time.Date(d.Year(), d.Month(), d.Day(), hour, 0, 0, 0, time.UTC)
	return map[string]any{
		"startTime": start.Format("2006-01-02T15:04:05.000Z"),
		"endTime":   start.Add(time.Hour).Format("2006-01-02T15:04:05.000Z"),
	}
}

func with(m map[string]any, kv ...any) map[string]any {
	out := map[string]any{}
	for k, v := range m {
		out[k] = v
	}
	for i := 0; i+1 < len(kv); i += 2 {
		out[kv[i].(string)] = kv[i+1]
	}
	return out
}
