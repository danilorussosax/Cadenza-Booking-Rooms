package structureapi_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/structureapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/reqctx"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/testpg"
)

// seedE2E carica nel database del tenant gli stessi dati di
// e2e/fixtures/seed-e2e.js (parte di struttura e corsi) più le aggiunte che
// il test di confronto applica alla 1.x tramite le sue API (confronto1xSetup):
// id e valori coincidono, così le risposte si confrontano valore per valore.
//
// Unica differenza nel seed: la 1.x crea "Sala concerti" con type
// 'concerto', che non è nell'ENUM (SQLite non lo controlla); qui è
// 'aula_concerti', e il confronto lo corregge prima sulla 1.x con una PUT.
const seedE2E = `
INSERT INTO courses (id, code, name, "isActive", "createdAt", "updatedAt")
VALUES (1, 'PIA', 'Pianoforte', true, now(), now());

INSERT INTO institutes (id, name, city, "moduleMonteOreEnabled", "createdAt", "updatedAt")
VALUES (1, 'Conservatorio E2E', 'Roma', true, now(), now());

INSERT INTO buildings (id, "instituteId", name, floors, "createdAt", "updatedAt")
VALUES (1, 1, 'Edificio A', '["Piano terra","Primo piano"]', now(), now());

INSERT INTO rooms (id, "buildingId", name, floor, capacity, type, "isBookable", "requireCheckIn", "qrToken", "createdAt", "updatedAt")
VALUES (1, 1, 'Aula 101', 'Piano terra', 5, 'studio', true, true, 'e2e-room-101-qr-fixed-token-12345', now(), now()),
       (2, 1, 'Sala concerti', 'Primo piano', 100, 'aula_concerti', true, false, NULL, now(), now());

-- Aggiunte del confronto (stesse chiamate in confronto1xSetup).
UPDATE institutes SET code = 'CE2E', "logoUrl" = '/storage/logo-e2e.png', copyright = '© Conservatorio E2E',
       "legalName" = 'Conservatorio di musica E2E', "dpoEmail" = 'dpo@test.local',
       "subProcessors" = '[{"name":"Hosting","purpose":"server","country":"IT"}]'
WHERE id = 1;

INSERT INTO equipment (id, "roomId", name, type, brand, quantity, "isWorking", "createdAt", "updatedAt")
VALUES (1, 1, 'Steinway', 'pianoforte_a_coda', 'Steinway', 1, true, now(), now());
INSERT INTO equipment (id, "roomId", name, type, quantity, notes, "isWorking", "createdAt", "updatedAt")
VALUES (2, 1, 'Leggio', 'leggio', 2, 'uno da riparare', false, now(), now());

INSERT INTO rooms (id, "buildingId", name, code, floor, capacity, type, "allowedRoles", "allowedCourseIds", "isBookable", "requireCheckIn", notes, "createdAt", "updatedAt")
VALUES (3, 1, 'Aula docenti', 'D1', 'Primo piano', 3, 'classe', '["docente"]', '[1]', false, NULL, 'solo docenti', now(), now());
INSERT INTO rooms (id, "buildingId", name, floor, "createdAt", "updatedAt", "deletedAt")
VALUES (4, 1, 'Aula eliminata', 'Piano terra', now(), now(), now());

INSERT INTO buildings (id, "instituteId", name, code, address, floors, "displayViewMode", "checkInDefault", "createdAt", "updatedAt")
VALUES (2, 1, 'Edificio B', 'B', 'Via Roma 1', '["Terra"]', 'daily', true, now(), now());
INSERT INTO rooms (id, "buildingId", name, floor, capacity, type, "requiresApproval", "createdAt", "updatedAt")
VALUES (5, 2, 'Aula B1', 'Terra', 20, 'sala_prove', true, now(), now());

INSERT INTO courses (id, code, name, department, levels, description, "isActive", "createdAt", "updatedAt")
VALUES (2, 'ARC', 'Arpa', 'Corde', '["biennio"]', 'Corso di arpa', false, now(), now()),
       (3, 'ZZZ', 'Corso eliminato', NULL, '[]', NULL, true, now(), now());
UPDATE courses SET "deletedAt" = now() WHERE id = 3;

INSERT INTO course_levels (id, code, name, "sortOrder", "createdAt", "updatedAt")
VALUES (1, 'triennio', 'Triennio', 1, now(), now()),
       (2, 'master', 'Master', 2, now(), now()),
       (3, 'biennio', 'Biennio', 2, now(), now());
`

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

// Begin apre una transazione come la connessione del core (le scritture).
func (c *countingDB) Begin(ctx context.Context) (pgx.Tx, error) {
	c.n.Add(1)
	return c.pool.Begin(ctx)
}

// testEnv è un server httptest con le rotte del pacchetto su un DB tenant.
type testEnv struct {
	pool *pgxpool.Pool
	db   *countingDB
	srv  *httptest.Server
}

// newEnv crea un database tenant (le migrazioni della 1.x), esegue seed e
// monta le rotte. Il ruolo dell'utente arriva da "Authorization: Bearer
// <ruolo>": fakeAuthenticate lo mette nel contesto al posto del middleware
// vero del core.
func newEnv(t *testing.T, seed ...string) *testEnv {
	t.Helper()
	pool := testpg.TenantDB(t)
	for _, s := range seed {
		if _, err := pool.Exec(context.Background(), s); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	db := &countingDB{pool: pool}
	mux := http.NewServeMux()
	structureapi.Register(mux, structureapi.Deps{Authenticate: fakeAuthenticate})
	handler := apierror.JSONFallback(mux)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handler.ServeHTTP(w, r.WithContext(reqctx.WithTenantDB(testpg.WithEntitledTenant(r.Context()), db)))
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

// get fa una GET come role ("" = anonimo) e restituisce stato e corpo.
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

func names(items []map[string]any) []string {
	out := make([]string, len(items))
	for i, it := range items {
		out[i], _ = it["name"].(string)
	}
	return out
}
