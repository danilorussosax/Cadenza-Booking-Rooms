package bookingsreadapi_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/bookingsreadapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/reqctx"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/testpg"
)

// countingDB conta le query mandate al database: serve a verificare che le
// liste con include non facciano N+1.
type countingDB struct {
	pool *pgxpool.Pool
	n    atomic.Int64
}

func (c *countingDB) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	c.n.Add(1)
	return c.pool.Exec(ctx, sql, args...)
}

func (c *countingDB) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	c.n.Add(1)
	return c.pool.Query(ctx, sql, args...)
}

func (c *countingDB) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	c.n.Add(1)
	return c.pool.QueryRow(ctx, sql, args...)
}

// testEnv è un server httptest con le rotte del pacchetto su un DB tenant.
type testEnv struct {
	pool *pgxpool.Pool
	db   *countingDB
	srv  *httptest.Server
}

// newEnv crea un database tenant (le migrazioni della 1.x), esegue seed e
// monta le rotte con l'orologio now (zero = orologio di sistema). Il ruolo
// dell'utente arriva da "Authorization: Bearer <ruolo>" (fakeAuthenticate).
func newEnv(t *testing.T, now time.Time, seed ...string) *testEnv {
	t.Helper()
	deps := bookingsreadapi.Deps{Authenticate: fakeAuthenticate}
	if !now.IsZero() {
		deps.Now = func() time.Time { return now }
	}
	return newEnvDeps(t, deps, seed...)
}

// newEnvDeps è newEnv con dipendenze scelte dal chiamante.
func newEnvDeps(t *testing.T, deps bookingsreadapi.Deps, seed ...string) *testEnv {
	t.Helper()
	pool := testpg.TenantDB(t)
	for _, s := range seed {
		if _, err := pool.Exec(context.Background(), s); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	db := &countingDB{pool: pool}
	mux := http.NewServeMux()
	bookingsreadapi.Register(mux, deps)
	handler := apierror.JSONFallback(mux)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handler.ServeHTTP(w, r.WithContext(reqctx.WithTenantDB(r.Context(), db)))
	}))
	t.Cleanup(srv.Close)
	return &testEnv{pool: pool, db: db, srv: srv}
}

// Utenti finti con gli id del seed E2E della 1.x.
var testUsers = map[string]auth.User{
	auth.RoleAdmin:    {ID: 1, Email: "admin@test.local", Role: auth.RoleAdmin, Status: auth.StatusApproved, IsActive: true},
	auth.RoleStudente: {ID: 2, Email: "studente@test.local", Role: auth.RoleStudente, Status: auth.StatusApproved, IsActive: true},
	auth.RoleDocente:  {ID: 3, Email: "docente@test.local", Role: auth.RoleDocente, Status: auth.StatusApproved, IsActive: true},
}

func fakeAuthenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		role, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		user, ok := testUsers[role]
		if !ok {
			apierror.Write(w, apierror.HTTP(http.StatusUnauthorized, "Token mancante"))
			return
		}
		next.ServeHTTP(w, r.WithContext(auth.ContextWithIdentity(r.Context(), auth.Identity{User: user})))
	})
}

type response struct {
	status int
	header http.Header
	body   []byte
}

// get fa una GET come role ("" = anonimo).
func (e *testEnv) get(t *testing.T, path, role string) response {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, e.srv.URL+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	if role != "" {
		req.Header.Set("Authorization", "Bearer "+role)
	}
	res, err := e.srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return response{status: res.StatusCode, header: res.Header, body: body}
}

// getJSON fa una GET, verifica lo stato e decodifica il corpo.
func (e *testEnv) getJSON(t *testing.T, path, role string, wantStatus int) map[string]any {
	t.Helper()
	res := e.get(t, path, role)
	if res.status != wantStatus {
		t.Fatalf("GET %s (%s): stato %d, atteso %d; corpo %s", path, role, res.status, wantStatus, res.body)
	}
	if ct := res.header.Get("Content-Type"); ct != "application/json; charset=utf-8" {
		t.Errorf("GET %s: Content-Type %q", path, ct)
	}
	var out map[string]any
	if err := json.Unmarshal(res.body, &out); err != nil {
		t.Fatalf("GET %s: JSON non valido: %v\n%s", path, err, res.body)
	}
	return out
}

// list estrae body[key] come lista di oggetti.
func list(t *testing.T, body map[string]any, key string) []map[string]any {
	t.Helper()
	raw, ok := body[key].([]any)
	if !ok {
		t.Fatalf("%q non è una lista: %v", key, body[key])
	}
	out := make([]map[string]any, len(raw))
	for i, v := range raw {
		m, ok := v.(map[string]any)
		if !ok {
			t.Fatalf("%q[%d] non è un oggetto: %v", key, i, v)
		}
		out[i] = m
	}
	return out
}

// ids estrae gli id di una lista di oggetti.
func ids(items []map[string]any) []int {
	out := make([]int, len(items))
	for i, it := range items {
		f, _ := it["id"].(float64)
		out[i] = int(f)
	}
	return out
}

func asMap(t *testing.T, v any) map[string]any {
	t.Helper()
	m, ok := v.(map[string]any)
	if !ok {
		t.Fatalf("atteso un oggetto, trovato %T %v", v, v)
	}
	return m
}

var isoInstant = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}\.\d{3}Z$`)

// Chiavi dei modelli della 1.x.
var (
	bookingKeys = []string{"id", "userId", "roomId", "startTime", "endTime", "purpose", "type",
		"status", "notes", "cancelledAt", "cancelReason", "reminderSentAt", "checkedInAt",
		"autoCancelledAt", "recurrenceId", "origin", "createdAt", "updatedAt", "deletedAt"}
	roomKeys = []string{"id", "buildingId", "name", "code", "floor", "capacity", "type",
		"allowedRoles", "allowedCourseIds", "isBookable", "requireCheckIn", "requiresApproval",
		"notes", "photoUrl", "createdAt", "updatedAt", "deletedAt"} // qrToken mai esposto
	buildingKeys = []string{"id", "instituteId", "name", "code", "address", "floors", "description",
		"displayEnabled", "displayIntervalSec", "displayConcertsDays", "displayConcertsEnabled",
		"displayConcertsCount", "displayConcertsIntervalSec", "displayBookingsEnabled",
		"displayAnnouncementsEnabled", "displayAnnouncementsCount", "displayAnnouncementsIntervalSec",
		"displayAnnouncementsPinnedOnly", "displayViewMode", "checkInDefault",
		"createdAt", "updatedAt", "deletedAt"}
	instituteKeys = []string{"id", "name", "code", "address", "city", "country", "timezone",
		"description", "logoUrl", "appIconUrl", "copyright", "legalName", "vatNumber", "fiscalCode",
		"pecEmail", "contactEmail", "dpoName", "dpoEmail", "jurisdictionCity", "subProcessors",
		"checkInRequireInstituteNetwork", "instituteNetworkCidrs", "moduleMonteOreEnabled",
		"moduleInstrumentLoansEnabled", "initialSetupLinkTtlDays", "createdAt", "updatedAt", "deletedAt"}
	equipmentKeys = []string{"id", "roomId", "name", "type", "brand", "model", "quantity",
		"serialNumber", "notes", "isWorking", "createdAt", "updatedAt", "deletedAt"}
)

// expectExactKeys verifica che obj abbia esattamente le chiavi indicate.
func expectExactKeys(t *testing.T, what string, obj map[string]any, keys ...[]string) {
	t.Helper()
	var want []string
	for _, k := range keys {
		want = append(want, k...)
	}
	got := make([]string, 0, len(obj))
	for k := range obj {
		got = append(got, k)
	}
	slices.Sort(got)
	want = slices.Clone(want)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("%s: chiavi %v\nattese %v", what, got, want)
	}
	for _, k := range []string{"createdAt", "updatedAt", "startTime", "endTime"} {
		if v, ok := obj[k]; ok {
			if s, _ := v.(string); !isoInstant.MatchString(s) {
				t.Errorf("%s.%s = %v, atteso formato toISOString", what, k, v)
			}
		}
	}
}
