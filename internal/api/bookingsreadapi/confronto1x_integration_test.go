package bookingsreadapi_test

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/bookingsreadapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/authstore"
)

// EnvConfronto1x attiva il confronto con la 1.x: il test avvia il server E2E
// Node (e2e/fixtures/start-e2e.js, SQLite in memoria) su una porta libera,
// crea con le API della 1.x quote e prenotazioni di ogni stato, copia gli
// stessi dati nel database Go e confronta, per anonimo, studente, docente e
// admin, stato, header e corpo JSON delle risposte delle due versioni.
// Le richieste alla 2.0 usano gli stessi JWT della 1.x, verificati dal
// middleware vero (auth.Service + authstore) con lo stesso JWT_SECRET.
// Richiede node, backend/node_modules ed e2e/node_modules.
//
//	CADENZA_CONFRONTO_1X=1 CADENZA_TEST_DATABASE_URL=… go test ./internal/api/bookingsreadapi -run Confronto1x
const EnvConfronto1x = "CADENZA_CONFRONTO_1X"

// jwtSecretE2E è JWT_SECRET del server E2E (e2e/playwright.config.ts).
const jwtSecretE2E = "e2e-secret"

// seedConfronto carica nel database Go gli stessi dati di
// e2e/fixtures/seed-e2e.js (utenti, struttura, regole) più le aggiunte che
// confronto1xSetup applica alla 1.x tramite le sue API. Le prenotazioni e le
// quote, che dipendono dall'ora del test, si copiano dopo dalla 1.x
// (copiaPrenotazioni).
//
// Unica differenza nel seed: la 1.x crea "Sala concerti" con type
// 'concerto', fuori dall'ENUM (SQLite non lo controlla); qui è
// 'aula_concerti', e il setup lo corregge prima sulla 1.x con una PUT.
const seedConfronto = `
INSERT INTO courses (id, code, name, "isActive", "createdAt", "updatedAt")
VALUES (1, 'PIA', 'Pianoforte', true, now(), now());

INSERT INTO users (id, email, "firstName", "lastName", role, status, "isActive", matricola, "courseId", "createdAt", "updatedAt")
VALUES (1, 'admin@test.local', 'Admin', 'E2E', 'admin', 'approved', true, NULL, NULL, now(), now()),
       (2, 'studente@test.local', 'Stud', 'Ente', 'studente', 'approved', true, 'STU001', 1, now(), now()),
       (3, 'docente@test.local', 'Doc', 'Approved', 'docente', 'approved', true, NULL, 1, now(), now()),
       (4, 'pending@test.local', 'Doc', 'Pending', 'docente', 'pending', true, NULL, NULL, now(), now()),
       (5, 'admin2fa@test.local', 'Admin', '2FA', 'admin', 'approved', true, NULL, NULL, now(), now()),
       (6, 'monte@test.local', 'Monte', 'Workflow', 'docente', 'approved', true, NULL, 1, now(), now());

INSERT INTO institutes (id, name, city, "moduleMonteOreEnabled", "createdAt", "updatedAt")
VALUES (1, 'Conservatorio E2E', 'Roma', true, now(), now());

INSERT INTO buildings (id, "instituteId", name, floors, "createdAt", "updatedAt")
VALUES (1, 1, 'Edificio A', '["Piano terra","Primo piano"]', now(), now());

INSERT INTO rooms (id, "buildingId", name, floor, capacity, type, "isBookable", "requireCheckIn", "qrToken", "createdAt", "updatedAt")
VALUES (1, 1, 'Aula 101', 'Piano terra', 5, 'studio', true, true, 'e2e-room-101-qr-fixed-token-12345', now(), now()),
       (2, 1, 'Sala concerti', 'Primo piano', 100, 'aula_concerti', true, false, NULL, now(), now());

INSERT INTO booking_rules (id, role, "maxActiveBookings", "maxHoursPerWeek", "maxHoursPerDay",
       "maxBookingDurationMinutes", "minBookingDurationMinutes", "maxAdvanceDays", "minAdvanceHours",
       "cancellationDeadlineHours", "allowRecurring", "allowNightHours", "allowedStartTime", "allowedEndTime",
       "createdAt", "updatedAt")
VALUES (1, 'admin', 50, 100, 12, 480, 15, 90, 0, 0, true, true, '00:00', '23:59', now(), now()),
       (2, 'studente', 50, 100, 12, 480, 15, 90, 0, 0, true, true, '00:00', '23:59', now(), now()),
       (3, 'docente', 50, 100, 12, 480, 15, 90, 0, 0, true, true, '00:00', '23:59', now(), now());

-- Aggiunte del confronto (stesse chiamate in confronto1xSetup).
INSERT INTO equipment (id, "roomId", name, type, brand, quantity, "isWorking", "createdAt", "updatedAt")
VALUES (1, 1, 'Steinway', 'pianoforte_a_coda', 'Steinway', 1, true, now(), now());
INSERT INTO equipment (id, "roomId", name, type, quantity, notes, "isWorking", "createdAt", "updatedAt")
VALUES (2, 1, 'Leggio', 'leggio', 2, 'uno da riparare', false, now(), now());

INSERT INTO buildings (id, "instituteId", name, code, address, floors, "displayViewMode", "checkInDefault", "createdAt", "updatedAt")
VALUES (2, 1, 'Edificio B', 'B', 'Via Roma 1', '["Terra"]', 'daily', true, now(), now());
INSERT INTO rooms (id, "buildingId", name, floor, capacity, type, "requiresApproval", "createdAt", "updatedAt")
VALUES (3, 2, 'Aula B1', 'Terra', 20, 'sala_prove', true, now(), now());
`

// Differenze volute fra 1.x e 2.0 (vedi il commento del pacchetto). Il
// confronto le applica alla risposta della 1.x prima di confrontare.
//
//   - qrToken: la 2.0 non lo espone mai; la 1.x del ramo lo manda ancora
//     nelle aule annidate (la correzione 19e883b non è in questo ramo).
func adattaRisposta1x(v any) any {
	return dropKey(v, "qrToken")
}

func TestIntegrazioneConfronto1xPrenotazioni(t *testing.T) {
	if os.Getenv(EnvConfronto1x) != "1" {
		t.Skipf("%s non impostata: confronto con la 1.x saltato", EnvConfronto1x)
	}
	svc, err := auth.New(auth.Config{Secret: []byte(jwtSecretE2E), TwoFAGraceDays: auth.DefaultTwoFAGraceDays})
	if err != nil {
		t.Fatal(err)
	}
	// Salta anche se manca il Postgres dei test.
	env := newEnvDeps(t, bookingsreadapi.Deps{Authenticate: svc.Authenticate(authstore.Store{})}, seedConfronto)
	node := startNode1x(t)

	tokens := map[string]string{"": ""}
	for _, role := range []string{auth.RoleAdmin, auth.RoleStudente, auth.RoleDocente} {
		tokens[role] = node.login(t, role+"@test.local")
	}
	s := confronto1xSetup(t, node, tokens)
	copiaDati(t, env, node, tokens[auth.RoleAdmin])

	rome, _ := time.LoadLocation("Europe/Rome")
	day := s.t0.In(rome).Format("2006-01-02")
	dayAfter := s.t0.Add(24 * time.Hour).In(rome).Format("2006-01-02")
	from := url.QueryEscape(s.t0.Add(23 * time.Hour).UTC().Format("2006-01-02T15:04:05.000Z"))
	to := url.QueryEscape(s.t0.Add(72 * time.Hour).UTC().Format("2006-01-02T15:04:05.000Z"))

	tutti := []string{"", auth.RoleStudente, auth.RoleDocente, auth.RoleAdmin}
	casi := []string{
		"/api/bookings",
		"/api/bookings/",
		"/api/bookings?limit=3",
		"/api/bookings?limit=3&offset=2",
		"/api/bookings?limit=2.9&offset=abc",
		"/api/bookings?limit=0&offset=-4",
		"/api/bookings?offset=50",
		"/api/bookings?mine=true",
		"/api/bookings?userId=2",
		"/api/bookings?userId=3&mine=true",
		"/api/bookings?roomId=1",
		"/api/bookings?roomId=2x",
		"/api/bookings?roomId=abc",
		"/api/bookings?status=cancelled",
		"/api/bookings?status=pending_approval",
		"/api/bookings?status=inesistente",
		"/api/bookings?from=" + from + "&to=" + to,
		"/api/bookings?from=" + day,
		"/api/bookings?from=nonunadata",
		"/api/bookings/1",
		"/api/bookings/2",
		"/api/bookings/3",
		"/api/bookings/4",
		"/api/bookings/5",
		"/api/bookings/6",
		"/api/bookings/7",
		"/api/bookings/8",
		"/api/bookings/999",
		"/api/bookings/abc",
		"/api/bookings/0",
		"/api/bookings/0x2",
		"/api/bookings/2.0",
		"/api/bookings/availability/1",
		"/api/bookings/availability/1?date=" + day,
		"/api/bookings/availability/2?date=" + day,
		"/api/bookings/availability/2?date=" + dayAfter,
		"/api/bookings/availability/1?date=boh",
		"/api/bookings/availability/2abc?date=" + day,
		"/api/bookings/availability/3?date=" + s.t0.Add(48*time.Hour).In(rome).Format("2006-01-02"),
		"/api/bookings/availability/abc",
		"/api/bookings/usage/me",
	}
	identiche, totali := 0, 0
	for _, path := range casi {
		for _, role := range tutti {
			totali++
			name := path + " come " + cmpOr(role, "anonimo")
			ok := t.Run(name, func(t *testing.T) {
				want := node.get(t, path, tokens[role])
				got := env.get(t, path, tokens[role])
				if got.status != want.status {
					t.Fatalf("stato: 1.x %d, 2.0 %d\n1.x %s\n2.0 %s", want.status, got.status, want.body, got.body)
				}
				if a, b := mediaType(want.header), mediaType(got.header); a != b {
					t.Errorf("Content-Type: 1.x %q, 2.0 %q", a, b)
				}
				for _, h := range []string{"X-Total-Count", "X-Limit", "X-Offset", "Access-Control-Expose-Headers"} {
					if a, b := want.header.Get(h), got.header.Get(h); a != b {
						t.Errorf("%s: 1.x %q, 2.0 %q", h, a, b)
					}
				}
				wantJSON := adattaRisposta1x(normalize(t, "1.x", want.body))
				gotJSON := normalize(t, "2.0", got.body)
				if diffs := jsonDiff("", wantJSON, gotJSON); len(diffs) > 0 {
					t.Errorf("%d differenze (1.x → 2.0):\n%s", len(diffs), strings.Join(diffs, "\n"))
				}
			})
			if ok {
				identiche++
			}
		}
	}
	t.Logf("confronto con la 1.x: %d risposte identiche su %d", identiche, totali)
}

// setup1x sono i dati del setup che servono ai casi del confronto.
type setup1x struct {
	t0 time.Time // inizio della prima prenotazione creata dal test
}

// confronto1xSetup porta la 1.x ai dati di seedConfronto con le sue API di
// amministrazione (gli id assegnati coincidono) e crea quote e prenotazioni
// di ogni stato, come le crea l'interfaccia:
//
//	1 docente, Aula 101, fra 2 minuti (seed E2E) → check-in fatto
//	2 studente, Aula 101, t0, confermata con purpose
//	3 studente, Sala concerti, t0+1g, prova
//	4 docente, Sala concerti, t0, concerto con concertInfo
//	5 studente, Aula B1 (richiede approvazione), t0+2g → pending_approval
//	6 studente, Aula 101, t0+3h, annullata con motivo
//	7 admin, Aula 101, t0+1g+3h, altro con note
//	8 docente, Aula 101, t0+4g, lezione
func confronto1xSetup(t *testing.T, node *node1x, tokens map[string]string) setup1x {
	t.Helper()
	admin := tokens[auth.RoleAdmin]
	t0 := time.Now().UTC().Truncate(time.Hour).Add(3 * time.Hour)
	iso := func(d time.Duration) string { return t0.Add(d).Format("2006-01-02T15:04:05.000Z") }
	booking := func(roomID int, start, end time.Duration, extra map[string]any) map[string]any {
		b := map[string]any{"roomId": roomID, "startTime": iso(start), "endTime": iso(end)}
		for k, v := range extra {
			b[k] = v
		}
		return b
	}
	steps := []struct {
		token        string
		method, path string
		body         any
	}{
		// Il seed E2E usa type 'concerto', fuori dall'ENUM: si allinea al valore valido.
		{admin, "PUT", "/api/structure/rooms/2", map[string]any{"type": "aula_concerti"}},
		{admin, "POST", "/api/structure/equipment", map[string]any{
			"roomId": 1, "name": "Steinway", "type": "pianoforte_a_coda", "brand": "Steinway", "quantity": 1, "isWorking": true,
		}},
		{admin, "POST", "/api/structure/equipment", map[string]any{
			"roomId": 1, "name": "Leggio", "type": "leggio", "quantity": 2, "notes": "uno da riparare", "isWorking": false,
		}},
		{admin, "POST", "/api/structure/buildings", map[string]any{
			"instituteId": 1, "name": "Edificio B", "code": "B", "address": "Via Roma 1", "floors": []string{"Terra"},
			"displayViewMode": "daily", "checkInDefault": true,
		}},
		{admin, "POST", "/api/structure/rooms", map[string]any{
			"buildingId": 2, "name": "Aula B1", "floor": "Terra", "capacity": 20, "type": "sala_prove", "requiresApproval": true,
		}},
		{admin, "POST", "/api/admin/quotas", map[string]any{"role": "studente", "scopeKind": "global", "maxHoursPerWeek": 50, "maxHoursPerDay": 10}},
		{admin, "POST", "/api/admin/quotas", map[string]any{"role": "studente", "scopeKind": "roomType", "scopeValue": "studio", "maxHoursPerWeek": 20}},
		{admin, "POST", "/api/admin/quotas", map[string]any{"role": "studente", "scopeKind": "equipmentType", "scopeValue": "pianoforte_a_coda", "maxHoursPerWeek": 5, "maxHoursPerDay": 3}},
		{admin, "POST", "/api/admin/quotas", map[string]any{"role": "studente", "scopeKind": "room", "scopeValue": "1", "maxHoursPerWeek": 7}},
		{admin, "POST", "/api/admin/quotas", map[string]any{"role": "docente", "scopeKind": "global", "maxHoursPerWeek": 30, "maxHoursPerDay": 8}},
		{admin, "POST", "/api/admin/quotas", map[string]any{"role": "docente", "scopeKind": "roomType", "scopeValue": "aula_concerti", "maxHoursPerWeek": 10, "isActive": false}},
		// Check-in della prenotazione del seed (docente, Aula 101, fra 2 minuti).
		{tokens[auth.RoleDocente], "POST", "/api/bookings/1/checkin", map[string]any{"qrToken": "e2e-room-101-qr-fixed-token-12345"}},
		{tokens[auth.RoleStudente], "POST", "/api/bookings", booking(1, 0, 90*time.Minute, map[string]any{"purpose": "Studio Bach", "type": "studio_individuale"})},
		{tokens[auth.RoleStudente], "POST", "/api/bookings", booking(2, 24*time.Hour, 25*time.Hour, map[string]any{"type": "prova"})},
		{tokens[auth.RoleDocente], "POST", "/api/bookings", booking(2, 0, 2*time.Hour, map[string]any{"type": "concerto", "purpose": "Recital"})},
		{tokens[auth.RoleStudente], "POST", "/api/bookings", booking(3, 48*time.Hour, 49*time.Hour, nil)},
		{tokens[auth.RoleStudente], "POST", "/api/bookings", booking(1, 3*time.Hour, 4*time.Hour, nil)},
		{admin, "POST", "/api/bookings", booking(1, 27*time.Hour, 28*time.Hour, map[string]any{"type": "altro", "notes": "Manutenzione <pianoforte> & accordatura"})},
		{tokens[auth.RoleDocente], "POST", "/api/bookings", booking(1, 96*time.Hour, 97*time.Hour, map[string]any{"type": "lezione"})},
		{tokens[auth.RoleDocente], "PUT", "/api/bookings/4/concert", map[string]any{"title": "Recital di primavera", "performers": "Quartetto"}},
		{tokens[auth.RoleStudente], "DELETE", "/api/bookings/6", map[string]any{"reason": "Imprevisto"}},
	}
	for _, s := range steps {
		res := node.do(t, s.method, s.path, s.token, s.body)
		if res.status >= 300 {
			t.Fatalf("setup 1.x %s %s: %d %s", s.method, s.path, res.status, res.body)
		}
	}
	return setup1x{t0: t0}
}

// copiaDati copia nel database Go quote, prenotazioni e titoli dei concerti
// della 1.x, letti con le sue API di amministrazione: stessi id, stessi
// istanti (startTime, cancelledAt, checkedInAt…), stessi valori.
func copiaDati(t *testing.T, env *testEnv, node *node1x, admin string) {
	t.Helper()
	ctx := context.Background()

	res := node.get(t, "/api/admin/quotas", admin)
	var quotas struct {
		Quotas []struct {
			ID              int     `json:"id"`
			Role            string  `json:"role"`
			ScopeKind       string  `json:"scopeKind"`
			ScopeValue      string  `json:"scopeValue"`
			MaxHoursPerWeek int     `json:"maxHoursPerWeek"`
			MaxHoursPerDay  int     `json:"maxHoursPerDay"`
			IsActive        bool    `json:"isActive"`
			TimeFrom        *string `json:"timeFrom"`
		} `json:"quotas"`
	}
	if res.status != http.StatusOK || json.Unmarshal(res.body, &quotas) != nil || len(quotas.Quotas) == 0 {
		t.Fatalf("quote della 1.x: %d %s", res.status, res.body)
	}
	for _, q := range quotas.Quotas {
		if _, err := env.pool.Exec(ctx, `INSERT INTO booking_quotas (id, role, "scopeKind", "scopeValue",
			"maxHoursPerWeek", "maxHoursPerDay", "isActive", "createdAt", "updatedAt")
			VALUES ($1, $2, $3, $4, $5, $6, $7, now(), now())`,
			q.ID, q.Role, q.ScopeKind, q.ScopeValue, q.MaxHoursPerWeek, q.MaxHoursPerDay, q.IsActive); err != nil {
			t.Fatalf("quota %d: %v", q.ID, err)
		}
	}

	res = node.get(t, "/api/bookings?limit=500", admin)
	var list struct {
		Bookings []struct {
			ID              int        `json:"id"`
			UserID          int        `json:"userId"`
			RoomID          int        `json:"roomId"`
			StartTime       time.Time  `json:"startTime"`
			EndTime         time.Time  `json:"endTime"`
			Purpose         *string    `json:"purpose"`
			Type            *string    `json:"type"`
			Status          *string    `json:"status"`
			Notes           *string    `json:"notes"`
			CancelledAt     *time.Time `json:"cancelledAt"`
			CancelReason    *string    `json:"cancelReason"`
			ReminderSentAt  *time.Time `json:"reminderSentAt"`
			CheckedInAt     *time.Time `json:"checkedInAt"`
			AutoCancelledAt *time.Time `json:"autoCancelledAt"`
			RecurrenceID    *int       `json:"recurrenceId"`
			Origin          string     `json:"origin"`
			ConcertInfo     *struct {
				Title string `json:"title"`
			} `json:"concertInfo"`
		} `json:"bookings"`
	}
	if res.status != http.StatusOK || json.Unmarshal(res.body, &list) != nil || len(list.Bookings) < 8 {
		t.Fatalf("prenotazioni della 1.x: %d %s", res.status, res.body)
	}
	for _, b := range list.Bookings {
		if _, err := env.pool.Exec(ctx, `INSERT INTO bookings (id, "userId", "roomId", "startTime", "endTime",
			purpose, type, status, notes, "cancelledAt", "cancelReason", "reminderSentAt", "checkedInAt",
			"autoCancelledAt", "recurrenceId", origin, "createdAt", "updatedAt")
			VALUES ($1, $2, $3, $4, $5, $6, $7::enum_bookings_type, $8::enum_bookings_status, $9, $10, $11,
			        $12, $13, $14, $15, $16, now(), now())`,
			b.ID, b.UserID, b.RoomID, b.StartTime, b.EndTime, b.Purpose, b.Type, b.Status, b.Notes,
			b.CancelledAt, b.CancelReason, b.ReminderSentAt, b.CheckedInAt, b.AutoCancelledAt,
			b.RecurrenceID, b.Origin); err != nil {
			t.Fatalf("prenotazione %d: %v", b.ID, err)
		}
		if b.ConcertInfo != nil {
			if _, err := env.pool.Exec(ctx, `INSERT INTO concert_info ("bookingId", title, "createdAt", "updatedAt")
				VALUES ($1, $2, now(), now())`, b.ID, b.ConcertInfo.Title); err != nil {
				t.Fatalf("concerto %d: %v", b.ID, err)
			}
		}
	}
}

// ---------------------------------------------------------------------------
// Server Node della 1.x
// ---------------------------------------------------------------------------

type node1x struct {
	base   string
	client *http.Client
}

// startNode1x avvia il backend E2E della 1.x con le env di
// e2e/playwright.config.ts (porta libera, mai la 3199 di Playwright) e lo
// spegne a fine test.
func startNode1x(t *testing.T) *node1x {
	t.Helper()
	root := moduleRoot(t)
	nodeBin, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node non trovato: confronto con la 1.x saltato")
	}
	for _, dir := range []string{"backend", "e2e"} {
		if _, err := os.Stat(filepath.Join(root, dir, "node_modules")); err != nil {
			t.Skipf("%s/node_modules assente (npm ci in %s/): confronto con la 1.x saltato", dir, dir)
		}
	}
	port := freePort(t)

	ctx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(ctx, nodeBin, filepath.Join(root, "e2e", "fixtures", "start-e2e.js"))
	cmd.Dir = root
	cmd.Env = append(os.Environ(),
		"NODE_ENV=test",
		"PORT="+strconv.Itoa(port),
		"DB_DIALECT=sqlite",
		"DB_STORAGE=:memory:",
		"DB_LOGGING=false",
		"DB_SEED=false",
		"DB_SYNC_MODE=force",
		"JWT_SECRET="+jwtSecretE2E,
		"SESSION_SECRET=e2e-session",
		"BCRYPT_COST=4",
		"DISABLE_RATE_LIMIT=true",
		"INSTITUTION_TZ=Europe/Rome",
	)
	logFile, err := os.Create(filepath.Join(t.TempDir(), "node1x.log"))
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	cmd.Stdout, cmd.Stderr = logFile, logFile
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = 5 * time.Second
	if err := cmd.Start(); err != nil {
		cancel()
		t.Fatalf("avvio node: %v", err)
	}
	t.Cleanup(func() {
		cancel()
		_ = cmd.Wait()
		_ = logFile.Close()
		if t.Failed() {
			if out, err := os.ReadFile(logFile.Name()); err == nil {
				t.Logf("log della 1.x:\n%s", tail(string(out), 4000))
			}
		}
	})

	n := &node1x{base: fmt.Sprintf("http://127.0.0.1:%d", port), client: &http.Client{Timeout: 30 * time.Second}}
	deadline := time.Now().Add(90 * time.Second)
	for {
		res, err := n.client.Get(n.base + "/api/health")
		if err == nil {
			_ = res.Body.Close()
			if res.StatusCode == http.StatusOK {
				return n
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("la 1.x non risponde su %s: %v", n.base, err)
		}
		time.Sleep(300 * time.Millisecond)
	}
}

func (n *node1x) do(t *testing.T, method, path, token string, body any) response {
	t.Helper()
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, n.base+path, rd)
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := n.client.Do(req)
	if err != nil {
		t.Fatalf("1.x %s %s: %v", method, path, err)
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return response{status: res.StatusCode, header: res.Header, body: b}
}

func (n *node1x) get(t *testing.T, path, token string) response {
	t.Helper()
	return n.do(t, http.MethodGet, path, token, nil)
}

func (n *node1x) login(t *testing.T, email string) string {
	t.Helper()
	res := n.do(t, http.MethodPost, "/api/auth/login", "", map[string]string{"email": email, "password": "Password1!"})
	var body struct {
		Token string `json:"token"`
	}
	if res.status != http.StatusOK || json.Unmarshal(res.body, &body) != nil || body.Token == "" {
		t.Fatalf("login 1.x %s: %d %s", email, res.status, res.body)
	}
	return body.Token
}

// ---------------------------------------------------------------------------
// Confronto JSON
// ---------------------------------------------------------------------------

// normalize decodifica il corpo e:
//
//   - sostituisce gli istanti createdAt/updatedAt (diversi fra i due
//     database) con un segnaposto, dopo averne verificato il formato
//     toISOString;
//   - ordina per id le liste degli include annidati ("equipment"): la 1.x
//     non le ordina e il loro ordine dipende dal piano di esecuzione.
//     L'ordine delle liste di primo livello, fissato da ORDER BY, si
//     confronta così com'è.
func normalize(t *testing.T, who string, body []byte) any {
	t.Helper()
	var v any
	if err := json.Unmarshal(body, &v); err != nil {
		t.Fatalf("%s: corpo non JSON: %v\n%s", who, err, body)
	}
	fn := func(key string, val any) any {
		switch key {
		case "createdAt", "updatedAt":
			if s, ok := val.(string); ok && isoInstant.MatchString(s) {
				return "<istante>"
			}
			t.Errorf("%s: %s = %v, atteso un istante toISOString", who, key, val)
		case "equipment":
			return sortByID(val)
		}
		return val
	}
	root, ok := v.(map[string]any)
	if !ok {
		return walk(v, fn)
	}
	out := make(map[string]any, len(root))
	for k, val := range root {
		out[k] = walk(val, fn) // le chiavi di primo livello non passano da fn
	}
	return out
}

func sortByID(v any) any {
	items, ok := v.([]any)
	if !ok {
		return v
	}
	out := slices.Clone(items)
	id := func(x any) float64 {
		m, _ := x.(map[string]any)
		f, _ := m["id"].(float64)
		return f
	}
	slices.SortStableFunc(out, func(a, b any) int { return cmp.Compare(id(a), id(b)) })
	return out
}

// walk applica fn a ogni coppia chiave/valore degli oggetti, in profondità.
func walk(v any, fn func(key string, val any) any) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			out[k] = fn(k, walk(val, fn))
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, val := range x {
			out[i] = walk(val, fn)
		}
		return out
	}
	return v
}

func dropKey(v any, key string) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			if k != key {
				out[k] = dropKey(val, key)
			}
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, val := range x {
			out[i] = dropKey(val, key)
		}
		return out
	}
	return v
}

// jsonDiff elenca le differenze fra a (1.x) e b (2.0): chiavi mancanti o in
// più, tipi diversi, valori diversi, lunghezze delle liste.
func jsonDiff(path string, a, b any) []string {
	switch x := a.(type) {
	case map[string]any:
		y, ok := b.(map[string]any)
		if !ok {
			return []string{fmt.Sprintf("%s: 1.x oggetto, 2.0 %s", pathOr(path), describe(b))}
		}
		keys := make([]string, 0, len(x)+len(y))
		for k := range x {
			keys = append(keys, k)
		}
		for k := range y {
			if _, ok := x[k]; !ok {
				keys = append(keys, k)
			}
		}
		sort.Strings(keys)
		var out []string
		for _, k := range keys {
			p := path + "." + k
			av, inA := x[k]
			bv, inB := y[k]
			switch {
			case !inB:
				out = append(out, fmt.Sprintf("%s: manca nella 2.0 (1.x %s)", p, describe(av)))
			case !inA:
				out = append(out, fmt.Sprintf("%s: in più nella 2.0 (%s)", p, describe(bv)))
			default:
				out = append(out, jsonDiff(p, av, bv)...)
			}
		}
		return out
	case []any:
		y, ok := b.([]any)
		if !ok {
			return []string{fmt.Sprintf("%s: 1.x lista, 2.0 %s", pathOr(path), describe(b))}
		}
		var out []string
		if len(x) != len(y) {
			out = append(out, fmt.Sprintf("%s: 1.x %d elementi, 2.0 %d", pathOr(path), len(x), len(y)))
		}
		for i := range min(len(x), len(y)) {
			out = append(out, jsonDiff(fmt.Sprintf("%s[%d]", path, i), x[i], y[i])...)
		}
		return out
	}
	if !reflect.DeepEqual(a, b) {
		return []string{fmt.Sprintf("%s: 1.x %s, 2.0 %s", pathOr(path), describe(a), describe(b))}
	}
	return nil
}

func describe(v any) string {
	b, _ := json.Marshal(v)
	s := string(b)
	if len(s) > 120 {
		s = s[:120] + "…"
	}
	return s
}

func pathOr(p string) string { return cmpOr(p, "(radice)") }

func cmpOr(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

func mediaType(h http.Header) string {
	ct, _, _ := strings.Cut(h.Get("Content-Type"), ";")
	return strings.TrimSpace(ct)
}

func tail(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return "…" + s[len(s)-n:]
}

func freePort(t *testing.T) int {
	t.Helper()
	for {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		port := l.Addr().(*net.TCPAddr).Port
		_ = l.Close()
		if port != 3199 {
			return port
		}
	}
}

// moduleRoot risale dalla cartella del test fino al go.mod.
func moduleRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("go.mod non trovato")
		}
		dir = parent
	}
}
