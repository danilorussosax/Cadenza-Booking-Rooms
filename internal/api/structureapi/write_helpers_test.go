package structureapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/structureapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/reqctx"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/tenancy"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/testpg"
)

// t0 è l'istante di tutte le righe del seed delle scritture: dopo una
// richiesta un istante diverso è stato scritto dalla richiesta.
var t0 = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

// seedScritture è il punto di partenza dei test delle scritture, uguale per
// la 1.x e per la 2.0 nel confronto: due istituti (il secondo da eliminare
// con edificio, aula e prenotazioni), edifici e aule anche già cancellati,
// prenotazioni in vari stati, attrezzature, dotazioni, corsi con utenti
// iscritti (anche un utente cancellato) e livelli.
const seedScritture = `
SET TIME ZONE 'UTC';
INSERT INTO courses (id, code, name, department, levels, description, "isActive", "createdAt", "updatedAt", "deletedAt") VALUES
  (1, 'PIA', 'Pianoforte', 'Tastiere', '["triennio","biennio"]', NULL, true, '2026-01-01', '2026-01-01', NULL),
  (2, 'ARC', 'Arpa', NULL, '["biennio"]', 'Corso di arpa', false, '2026-01-01', '2026-01-01', NULL),
  (3, 'CHI', 'Chitarra', NULL, NULL, NULL, true, '2026-01-01', '2026-01-01', NULL),
  (4, 'ZZZ', 'Corso cancellato', NULL, '[]', NULL, true, '2026-01-01', '2026-01-01', '2026-01-01');
SELECT setval('courses_id_seq', 4);

INSERT INTO users (id, email, "firstName", "lastName", role, status, "isActive", "twoFaEnabled", "courseId", "createdAt", "updatedAt", "deletedAt") VALUES
  (1, 'admin@test.local', 'Admin', 'E2E', 'admin', 'approved', true, true, NULL, '2026-01-01', '2026-01-01', NULL),
  (2, 'studente@test.local', 'Stud', 'Ente', 'studente', 'approved', true, false, 1, '2026-01-01', '2026-01-01', NULL),
  (3, 'docente@test.local', 'Doc', 'Ente', 'docente', 'approved', true, false, 3, '2026-01-01', '2026-01-01', NULL),
  (4, 'ex@test.local', 'Ex', 'Utente', 'studente', 'approved', true, false, 1, '2026-01-01', '2026-01-01', '2026-01-01'),
  (5, 'altro@test.local', 'Altro', 'Studente', 'studente', 'approved', true, false, 2, '2026-01-01', '2026-01-01', NULL);
SELECT setval('users_id_seq', 5);

INSERT INTO course_levels (id, code, name, "sortOrder", "createdAt", "updatedAt") VALUES
  (1, 'triennio', 'Triennio', 1, '2026-01-01', '2026-01-01'),
  (2, 'biennio', 'Biennio', 2, '2026-01-01', '2026-01-01'),
  (3, 'master', 'Master', 3, '2026-01-01', '2026-01-01');
SELECT setval('course_levels_id_seq', 3);

INSERT INTO institutes (id, name, code, city, "logoUrl", "subProcessors", "instituteNetworkCidrs", "createdAt", "updatedAt") VALUES
  (1, 'Conservatorio E2E', 'CE2E', 'Roma', '/storage/institute-1-1700000000000.png', '[{"name":"Hosting"}]', '["10.0.0.0/8"]', '2026-01-01', '2026-01-01'),
  (2, 'Sede staccata', 'SS', 'Monopoli', '/storage/institute-2-1700000000000.png', NULL, '[]', '2026-01-01', '2026-01-01');
SELECT setval('institutes_id_seq', 2);

INSERT INTO buildings (id, "instituteId", name, code, floors, "checkInDefault", "createdAt", "updatedAt", "deletedAt") VALUES
  (1, 1, 'Edificio A', 'A', '["Piano terra","Primo piano"]', false, '2026-01-01', '2026-01-01', NULL),
  (2, 1, 'Edificio B', 'B', '["Terra"]', true, '2026-01-01', '2026-01-01', NULL),
  (3, 2, 'Sede 2', NULL, '["Terra"]', false, '2026-01-01', '2026-01-01', NULL),
  (4, 1, 'Edificio cancellato', NULL, '["Terra"]', false, '2026-01-01', '2026-01-01', '2026-01-01');
SELECT setval('buildings_id_seq', 4);

INSERT INTO rooms (id, "buildingId", name, code, floor, capacity, type, "isBookable", "requireCheckIn", "photoUrl", "qrToken", "createdAt", "updatedAt", "deletedAt") VALUES
  (1, 1, 'Aula 101', '101', 'Piano terra', 5, 'studio', true, true, NULL, 'e2e-room-101-qr-fixed-token-12345', '2026-01-01', '2026-01-01', NULL),
  (2, 1, 'Sala concerti', NULL, 'Primo piano', 100, 'aula_concerti', true, NULL, '/storage/room-2-1700000000000.webp', NULL, '2026-01-01', '2026-01-01', NULL),
  (3, 2, 'Aula B1', NULL, 'Terra', 20, 'sala_prove', true, false, NULL, NULL, '2026-01-01', '2026-01-01', NULL),
  (4, 2, 'Aula B2', NULL, 'Terra', 10, 'classe', false, NULL, '/storage/room-4-1700000000000.webp', NULL, '2026-01-01', '2026-01-01', NULL),
  (5, 1, 'Aula cancellata', NULL, 'Terra', 1, 'studio', true, NULL, NULL, NULL, '2026-01-01', '2026-01-01', '2026-01-01'),
  (6, 3, 'Aula Sede 2', NULL, 'Terra', 8, 'studio', true, NULL, NULL, NULL, '2026-01-01', '2026-01-01', NULL),
  (7, 4, 'Aula di un edificio cancellato', NULL, 'Terra', 1, 'studio', true, NULL, NULL, NULL, '2026-01-01', '2026-01-01', NULL);
SELECT setval('rooms_id_seq', 7);

INSERT INTO equipment (id, "roomId", name, type, brand, quantity, "isWorking", "createdAt", "updatedAt") VALUES
  (1, 1, 'Steinway', 'pianoforte_a_coda', 'Steinway', 1, true, '2026-01-01', '2026-01-01'),
  (2, 1, 'Leggio', 'leggio', NULL, 2, false, '2026-01-01', '2026-01-01');
SELECT setval('equipment_id_seq', 2);

INSERT INTO equipment_templates (id, name, type, "createdAt", "updatedAt") VALUES
  (1, 'Pianoforte', 'pianoforte', '2026-01-01', '2026-01-01'),
  (2, 'Leggio', 'leggio', '2026-01-01', '2026-01-01'),
  (3, 'Mixer', 'mixer', '2026-01-01', '2026-01-01');
SELECT setval('equipment_templates_id_seq', 3);

INSERT INTO bookings (id, "userId", "roomId", "startTime", "endTime", type, status, origin, "createdAt", "updatedAt", "deletedAt") VALUES
  (1, 2, 3, '2026-02-01 10:00', '2026-02-01 11:00', 'studio_individuale', 'confirmed', 'manual', '2026-01-01', '2026-01-01', NULL),
  (2, 2, 3, '2026-02-02 10:00', '2026-02-02 11:00', 'studio_individuale', 'cancelled', 'manual', '2026-01-01', '2026-01-01', NULL),
  (3, 3, 4, '2026-02-01 10:00', '2026-02-01 11:00', 'lezione', 'pending_approval', 'manual', '2026-01-01', '2026-01-01', NULL),
  (4, 3, 4, '2026-02-03 10:00', '2026-02-03 11:00', 'lezione', 'confirmed', 'manual', '2026-01-01', '2026-01-01', '2026-01-01'),
  (5, 2, 6, '2026-02-01 10:00', '2026-02-01 11:00', 'studio_individuale', 'confirmed', 'manual', '2026-01-01', '2026-01-01', NULL),
  (6, 2, 1, '2026-02-01 10:00', '2026-02-01 11:00', 'studio_individuale', 'confirmed', 'manual', '2026-01-01', '2026-01-01', NULL),
  (7, 2, 5, '2026-02-01 12:00', '2026-02-01 13:00', 'studio_individuale', 'confirmed', 'manual', '2026-01-01', '2026-01-01', NULL);
SELECT setval('bookings_id_seq', 7);
`

// seedFiles sono i file caricati che il seed referenzia.
var seedFiles = []string{"institute-1-1700000000000.png", "institute-2-1700000000000.png", "room-2-1700000000000.webp", "room-4-1700000000000.webp"}

// writeEnv è un server httptest con le rotte del pacchetto, una cartella dei
// caricamenti e una connessione del pool per richiesta (come il core).
type writeEnv struct {
	pool    *pgxpool.Pool
	srv     *httptest.Server
	uploads string
}

func newWriteEnv(t *testing.T, seed ...string) *writeEnv {
	t.Helper()
	return newWriteEnvTenant(t, nil, seed...)
}

// newWriteEnvTenant è newWriteEnv con l'istituto della richiesta dato (nil →
// testpg.WithEntitledTenant, tutti i moduli acquistati).
func newWriteEnvTenant(t *testing.T, tn *tenancy.Tenant, seed ...string) *writeEnv {
	t.Helper()
	pool := testpg.TenantDB(t)
	for _, s := range seed {
		if _, err := pool.Exec(context.Background(), s); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	uploads := t.TempDir()
	for _, f := range seedFiles {
		if err := os.WriteFile(filepath.Join(uploads, f), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mux := http.NewServeMux()
	structureapi.Register(mux, structureapi.Deps{Authenticate: fakeAuthenticate, UploadsDir: uploads})
	handler := apierror.JSONFallback(mux)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := pool.Acquire(r.Context())
		if err != nil {
			apierror.Write(w, err)
			return
		}
		defer conn.Release()
		ctx := r.Context()
		if tn != nil {
			ctx = tenancy.NewContext(ctx, *tn)
		}
		handler.ServeHTTP(w, r.WithContext(reqctx.WithTenantDB(testpg.WithEntitledTenant(ctx), conn)))
	}))
	t.Cleanup(srv.Close)
	return &writeEnv{pool: pool, srv: srv, uploads: uploads}
}

// rawBody è un corpo già serializzato (JSON malformato, multipart, …) con il
// suo Content-Type.
type rawBody struct {
	contentType string
	data        []byte
}

// doRequest fa una richiesta su base con il token dato ("" = anonimo).
func doRequest(t *testing.T, client *http.Client, base, method, path, token string, body any) response {
	t.Helper()
	var rd io.Reader
	contentType := ""
	switch b := body.(type) {
	case nil:
	case rawBody:
		rd, contentType = bytes.NewReader(b.data), b.contentType
	default:
		data, err := json.Marshal(b)
		if err != nil {
			t.Fatal(err)
		}
		rd, contentType = bytes.NewReader(data), "application/json"
	}
	req, err := http.NewRequest(method, base+path, rd)
	if err != nil {
		t.Fatal(err)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := client.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return response{status: res.StatusCode, header: res.Header, body: data}
}

// do fa una richiesta come role ("" = anonimo).
func (e *writeEnv) do(t *testing.T, method, path, role string, body any) response {
	t.Helper()
	return doRequest(t, e.srv.Client(), e.srv.URL, method, path, role, body)
}

// doJSON fa una richiesta, verifica lo stato e decodifica il corpo.
func (e *writeEnv) doJSON(t *testing.T, method, path, role string, body any, wantStatus int) map[string]any {
	t.Helper()
	res := e.do(t, method, path, role, body)
	if res.status != wantStatus {
		t.Fatalf("%s %s (%s): stato %d, atteso %d; corpo %s", method, path, role, res.status, wantStatus, res.body)
	}
	var out map[string]any
	if err := json.Unmarshal(res.body, &out); err != nil {
		t.Fatalf("%s %s: JSON non valido: %v\n%s", method, path, err, res.body)
	}
	return out
}

// snapshotTables sono le tabelle confrontate dopo ogni richiesta, con le
// colonne che contano (degli utenti solo il legame col corso).
var snapshotTables = []struct{ name, query string }{
	{"institutes", `SELECT to_jsonb(t) FROM institutes t ORDER BY id`},
	{"buildings", `SELECT to_jsonb(t) FROM buildings t ORDER BY id`},
	{"rooms", `SELECT to_jsonb(t) FROM rooms t ORDER BY id`},
	{"equipment", `SELECT to_jsonb(t) FROM equipment t ORDER BY id`},
	{"equipment_templates", `SELECT to_jsonb(t) FROM equipment_templates t ORDER BY id`},
	{"courses", `SELECT to_jsonb(t) FROM courses t ORDER BY id`},
	{"course_levels", `SELECT to_jsonb(t) FROM course_levels t ORDER BY id`},
	{"users", `SELECT jsonb_build_object('id', id, 'courseId', "courseId", 'updatedAt', "updatedAt", 'deletedAt', "deletedAt") FROM users ORDER BY id`},
	{"bookings", `SELECT jsonb_build_object('id', id, 'roomId', "roomId", 'status', status, 'updatedAt', "updatedAt", 'deletedAt', "deletedAt") FROM bookings ORDER BY id`},
}

// snapshot legge lo stato delle tabelle, normalizzato (vedi normalizeValue).
func snapshot(t *testing.T, pool *pgxpool.Pool) map[string]any {
	t.Helper()
	out := map[string]any{}
	for _, tb := range snapshotTables {
		rows, err := pool.Query(context.Background(), tb.query)
		if err != nil {
			t.Fatalf("snapshot %s: %v", tb.name, err)
		}
		var list []any
		for rows.Next() {
			var raw []byte
			if err := rows.Scan(&raw); err != nil {
				t.Fatal(err)
			}
			var v any
			if err := json.Unmarshal(raw, &v); err != nil {
				t.Fatal(err)
			}
			list = append(list, normalizeValues(v))
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		out[tb.name] = list
	}
	return out
}

var (
	instantRe   = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(\.\d+)?(Z|[+-]\d{2}:\d{2})$`)
	uploadMsRe  = regexp.MustCompile(`^(/storage/)?(institute|room)-(\d+)-\d{13}(\..*)?$`)
	qrTokenRe   = regexp.MustCompile(`^[0-9a-f]{32}$`)
	qrURLHostRe = regexp.MustCompile(`^https?://[^/]+/check-in/room/(\d+)\?t=[0-9a-f]{32}$`)
)

// normalizeValues rende confrontabili i valori che dipendono dall'orologio o
// dal caso: un istante uguale a t0 diventa "T0", ogni altro "<nuovo>"; i
// token QR nuovi "<token>"; i nomi dei file caricati perdono il timestamp;
// gli URL dei QR perdono host e token.
func normalizeValues(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			out[k] = normalizeValues(val)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, val := range x {
			out[i] = normalizeValues(val)
		}
		return out
	case string:
		switch {
		case instantRe.MatchString(x):
			if ts, err := time.Parse(time.RFC3339Nano, x); err == nil && ts.Equal(t0) {
				return "T0"
			}
			return "<nuovo>"
		case uploadMsRe.MatchString(x):
			m := uploadMsRe.FindStringSubmatch(x)
			return m[1] + m[2] + "-" + m[3] + "-<ms>" + m[4]
		case qrTokenRe.MatchString(x):
			return "<token>"
		case qrURLHostRe.MatchString(x):
			return "/check-in/room/" + qrURLHostRe.FindStringSubmatch(x)[1] + "?t=<token>"
		}
	}
	return v
}

// uploadsListing elenca i file della cartella dei caricamenti, normalizzati.
func uploadsListing(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		out = append(out, normalizeValues(e.Name()).(string))
	}
	slices.Sort(out)
	return out
}

// multipartFile costruisce un corpo multipart con un file nel campo field.
func multipartFile(field, filename, contentType string, data []byte) rawBody {
	var buf bytes.Buffer
	boundary := "confrontoBoundary7MA4YWxkTrZu0gW"
	buf.WriteString("--" + boundary + "\r\n")
	buf.WriteString(`Content-Disposition: form-data; name="` + field + `"; filename="` + filename + "\"\r\n")
	buf.WriteString("Content-Type: " + contentType + "\r\n\r\n")
	buf.Write(data)
	buf.WriteString("\r\n--" + boundary + "--\r\n")
	return rawBody{contentType: "multipart/form-data; boundary=" + boundary, data: buf.Bytes()}
}

// countRows conta le righe di una query.
func countRows(t *testing.T, pool *pgxpool.Pool, query string, args ...any) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(), query, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	return n
}
