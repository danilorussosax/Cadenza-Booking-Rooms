package monteoreadminapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/monteoreadminapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/authstore"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/booking/validate"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/mail"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/monteore"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/monteore/bookingadapter"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/reqctx"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/testpg"
)

// jwtSecret è condiviso con la 1.x del confronto: gli stessi token valgono
// sulle due versioni.
const jwtSecret = "confronto-monteoreadmin-segreto-lungo-almeno-32-caratteri"

const (
	frontendURL  = "https://aule.example.it/"
	userAgent    = "confronto-monteoreadmin/1"
	testPassword = "Password1!"
)

var rome = func() *time.Location {
	l, err := time.LoadLocation("Europe/Rome")
	if err != nil {
		panic(err)
	}
	return l
}()

// years sono gli anni accademici del seed, relativi all'ora reale: la 1.x
// confronta anno corrente, prenotazioni future e anni passati con new Date().
//
//	Cur   anno corrente (pubblicato, nessun piano)
//	Past  anno precedente (pubblicato: si può archiviare)
//	A     prossimo anno (pubblicato, sei settimane di lezioni, i piani)
//	Draft anno in bozza       Arch anno archiviato con una proposta
//	Legacy anno senza calendario (generazione dai pattern)
//	New   anno creato dai test
type years struct {
	c                                 int
	Cur, Past, A, Draft, Arch, Legacy string
	New, New2                         string
	AStart                            time.Time // lunedì della prima settimana di A
	LStart                            time.Time // lunedì della prima settimana di Legacy
}

func ay(a int) string { return fmt.Sprintf("%d/%d", a, a+1) }

func firstMonday(year int) time.Time {
	d := time.Date(year, 11, 1, 0, 0, 0, 0, time.UTC)
	for d.Weekday() != time.Monday {
		d = d.AddDate(0, 0, 1)
	}
	return d
}

func newYears() years {
	n := time.Now().In(rome)
	c := n.Year()
	if n.Month() < time.November {
		c--
	}
	return years{
		c: c, Cur: ay(c), Past: ay(c - 1), A: ay(c + 1), Draft: ay(c + 2), Arch: ay(c + 3),
		Legacy: ay(c + 4), New: ay(c + 5), New2: ay(c + 6),
		AStart: firstMonday(c + 1), LStart: firstMonday(c + 4),
	}
}

func ds(t time.Time) string { return t.Format("2006-01-02") }

// lastFeb è l'ultimo giorno di febbraio (il 29 negli anni bisestili: la
// copia da un anno all'altro lo porta al 28).
func lastFeb(year int) string {
	return ds(time.Date(year, 3, 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, -1))
}

// at è l'istante di un'ora locale di Roma in una data.
func at(d time.Time, h, m int) time.Time {
	return time.Date(d.Year(), d.Month(), d.Day(), h, m, 0, 0, rome)
}

// seedSQL sono i dati di partenza, uguali per la 1.x e per il Go.
//
//	1 admin (2FA)          4 docente Dora         6 docente Ezio
//	2 studente             5 admin in attesa
//	3 docente Doc
//
// Proposte: 1 (Doc, A, inviata: lunedì 9–11 Aula 101, mercoledì 14–16
// Aula 102), 2 (Dora, A, inviata: martedì in Aula 101, giovedì senza aula),
// 3 (Ezio, A, bozza), 1000 (Dora, anno archiviato), 2000 (Doc, anno senza
// calendario, approvata), 2001 (Dora, anno senza calendario, inviata).
func seedSQL(y years, hash string) string {
	ts := "'2026-01-15 10:00:00+00'"
	var b strings.Builder
	w := func(format string, args ...any) { fmt.Fprintf(&b, format+";\n", args...) }
	w(`INSERT INTO institutes (id, name, city, timezone, "moduleMonteOreEnabled", "createdAt", "updatedAt")
	   VALUES (1, 'Conservatorio E2E', 'Roma', 'Europe/Rome', true, %s, %s)`, ts, ts)
	w(`INSERT INTO mail_settings (id, "isEnabled", host, port, "replyTo", "createdAt", "updatedAt")
	   VALUES (1, true, '127.0.0.1', 1, 'segreteria@example.it', %s, %s)`, ts, ts)
	w(`INSERT INTO courses (id, code, name, "isActive", "createdAt", "updatedAt") VALUES (1, 'PIA', 'Pianoforte', true, %s, %s)`, ts, ts)
	users := []struct {
		id                 int
		email, first, last string
		role, status       string
		twofa              bool
	}{
		{1, "admin@test.local", "Admin", "E2E", "admin", "approved", true},
		{2, "studente@test.local", "Stud", "Ente", "studente", "approved", false},
		{3, "docente@test.local", "Doc", "Approved", "docente", "approved", false},
		{4, "dora@test.local", "Dora", "Due", "docente", "approved", false},
		{5, "adminattesa@test.local", "Ada", "Attesa", "admin", "pending", true},
		{6, "ezio@test.local", "Ezio", "Tre", "docente", "approved", false},
	}
	for _, u := range users {
		course, matricola := "NULL", "NULL"
		if u.role == "studente" {
			course, matricola = "1", "'STU001'"
		}
		w(`INSERT INTO users (id, email, "passwordHash", "firstName", "lastName", role, status, "isActive", "courseId",
		   matricola, "twoFaEnabled", "createdAt", "updatedAt")
		   VALUES (%d, '%s', '%s', '%s', '%s', '%s', '%s', true, %s, %s, %t, %s, %s)`,
			u.id, u.email, hash, u.first, u.last, u.role, u.status, course, matricola, u.twofa, ts, ts)
	}
	w(`SELECT setval('users_id_seq', 20)`)
	w(`INSERT INTO buildings (id, "instituteId", name, "createdAt", "updatedAt") VALUES (1, 1, 'Edificio A', %s, %s)`, ts, ts)
	w(`INSERT INTO rooms (id, "buildingId", name, floor, capacity, type, "allowedRoles", "allowedCourseIds", "isBookable",
	   "requiresApproval", "createdAt", "updatedAt") VALUES
	   (1, 1, 'Aula 101', 'T', 10, 'classe', '["admin","docente","studente"]', '[]', true, false, %s, %s),
	   (2, 1, 'Aula 102', 'T', 10, 'classe', '["admin","docente"]', '[]', true, false, %s, %s)`, ts, ts, ts, ts)
	w(`SELECT setval('rooms_id_seq', 20)`)
	w(`INSERT INTO booking_rules (role, "maxActiveBookings", "maxHoursPerWeek", "maxHoursPerDay",
	   "maxBookingDurationMinutes", "minBookingDurationMinutes", "maxAdvanceDays", "minAdvanceHours",
	   "minIntervalBetweenBookingsMinutes", "allowedStartTime", "allowedEndTime", "createdAt", "updatedAt") VALUES
	   ('admin', 1000, 1000, 24, 600, 15, 999, 0, 0, NULL, NULL, %s, %s),
	   ('docente', 1000, 1000, 24, 600, 15, 999, 0, 0, '07:30', '22:00', %s, %s),
	   ('studente', 6, 10, 4, 180, 30, 14, 1, 30, '08:00', '22:00', %s, %s)`, ts, ts, ts, ts, ts, ts)
	// Lo studente occupa l'Aula 101 il lunedì della quarta settimana di A.
	mon4 := y.AStart.AddDate(0, 0, 21)
	w(`INSERT INTO bookings (id, "userId", "roomId", "startTime", "endTime", status, type, origin, "createdAt", "updatedAt")
	   VALUES (1, 2, 1, '%s', '%s', 'confirmed', 'studio_individuale', 'manual', %s, %s)`,
		at(mon4, 9, 0).UTC().Format(time.RFC3339), at(mon4, 10, 0).UTC().Format(time.RFC3339), ts, ts)
	w(`SELECT setval('bookings_id_seq', 100)`)
	settings := func(id int, year string, start int, status, from, to string, min float64) {
		w(`INSERT INTO monte_ore_settings (id, "instituteId", "academicYear", status, "academicYearStart", "academicYearEnd",
		   "lessonsStartDate", "lessonsEndDate", "submissionWindowStart", "submissionWindowEnd", "minRequiredHours",
		   "maxAmendmentsPerYear", "isActiveForTeachers", "createdAt", "updatedAt")
		   VALUES (%d, 1, '%s', '%s', '%d-11-01', '%d-10-31', '%s', '%s', '%d-09-01', '%d-10-31', %g, 3, false, %s, %s)`,
			id, year, status, start, start+1, from, to, start, start, min, ts, ts)
	}
	c := y.c
	settings(1, y.Cur, c, "published", ds(firstMonday(c)), fmt.Sprintf("%d-10-31", c+1), 324)
	settings(2, y.Past, c-1, "published", ds(firstMonday(c-1)), fmt.Sprintf("%d-10-31", c), 324)
	settings(3, y.A, c+1, "published", ds(y.AStart), ds(y.AStart.AddDate(0, 0, 40)), 10)
	settings(4, y.Draft, c+2, "draft", ds(firstMonday(c+2)), fmt.Sprintf("%d-05-31", c+3), 324)
	settings(5, y.Arch, c+3, "archived", ds(firstMonday(c+3)), fmt.Sprintf("%d-05-31", c+4), 324)
	w(`SELECT setval('monte_ore_settings_id_seq', 100)`)
	w(`INSERT INTO monte_ore_suspensions (id, "instituteId", "academicYear", name, "dateFrom", "dateTo", kind, category, notes,
	   "createdAt", "updatedAt") VALUES
	   (1, 1, '%s', 'Ponte', '%s', '%s', 'partial', 'holiday', NULL, %s, %s),
	   (2, 1, '%s', 'Sessione invernale', '%s', '%s', 'partial', 'exam_session', 'Aule al piano terra', %s, %s),
	   (3, 1, '%s', 'Giornata aperta', '%s', '%s', 'partial', 'custom', NULL, %s, %s)`,
		y.A, ds(y.AStart.AddDate(0, 0, 9)), ds(y.AStart.AddDate(0, 0, 9)), ts, ts,
		y.A, ds(y.AStart.AddDate(0, 0, 5)), ds(y.AStart.AddDate(0, 0, 5)), ts, ts,
		y.A, lastFeb(c+2), lastFeb(c+2), ts, ts)
	w(`SELECT setval('monte_ore_suspensions_id_seq', 100)`)
	aFrom, aTo := fmt.Sprintf("%d-11-01", c+1), fmt.Sprintf("%d-10-31", c+2)
	lFrom, lTo := ds(y.LStart), ds(y.LStart.AddDate(0, 0, 13))
	w(`INSERT INTO monte_ore_proposals (id, "userId", "academicYear", "validFrom", "validTo", status, "createdAt", "updatedAt") VALUES
	   (1, 3, '%s', '%s', '%s', 'submitted', %s, %s),
	   (2, 4, '%s', '%s', '%s', 'submitted', %s, '2026-01-16 10:00:00+00'),
	   (3, 6, '%s', '%s', '%s', 'draft', %s, '2026-01-17 10:00:00+00'),
	   (1000, 4, '%s', '%d-11-01', '%d-10-31', 'submitted', %s, %s),
	   (2000, 3, '%s', '%s', '%s', 'approved', %s, '2026-01-18 10:00:00+00'),
	   (2001, 4, '%s', '%s', '%s', 'submitted', %s, '2026-01-19 10:00:00+00')`,
		y.A, aFrom, aTo, ts, ts, y.A, aFrom, aTo, ts, y.A, aFrom, aTo, ts,
		y.Arch, c+3, c+4, ts, ts, y.Legacy, lFrom, lTo, ts, y.Legacy, lFrom, lTo, ts)
	w(`SELECT setval('monte_ore_proposals_id_seq', 3000)`)
	w(`INSERT INTO monte_ore_schedules (id, "proposalId", "roomId", "dayOfWeek", "startTime", "endTime", "bookingType",
	   purpose, notes, "excludeDates", "generatedBookingIds", "createdAt", "updatedAt") VALUES
	   (1, 1, 1, 1, '09:00', '11:00', 'lezione', 'Pianoforte', NULL, '[]', '[]', %s, %s),
	   (2, 1, 2, 3, '14:00', '16:00', 'lezione', NULL, 'Portare gli spartiti', '[]', '[]', %s, %s),
	   (3, 2, 1, 2, '10:00', '12:00', 'lezione', NULL, NULL, '[]', '[]', %s, %s),
	   (4, 2, NULL, 4, '10:00', '12:00', 'prova', NULL, NULL, '[]', '[]', %s, %s),
	   (5, 3, 2, 5, '09:00', '10:00', 'lezione', NULL, NULL, '[]', '[]', %s, %s),
	   (10, 2000, 1, 1, '10:00', '12:00', 'lezione', 'Storico', 'Note storiche', '[]', '[]', %s, %s),
	   (11, 2000, 2, 4, '15:00', '17:00', 'lezione', NULL, NULL, '["%s"]', '[]', %s, %s),
	   (12, 2001, 2, 1, '10:00', '12:00', 'lezione', NULL, NULL, '[]', '[]', %s, %s)`,
		ts, ts, ts, ts, ts, ts, ts, ts, ts, ts, ts, ts, ds(y.LStart.AddDate(0, 0, 10)), ts, ts, ts, ts)
	w(`SELECT setval('monte_ore_schedules_id_seq', 100)`)
	return b.String()
}

// seedUsers sono gli utenti con cui il test firma i token.
var seedUsers = map[string]auth.User{
	"admin":       {ID: 1, Email: "admin@test.local", Role: auth.RoleAdmin},
	"studente":    {ID: 2, Email: "studente@test.local", Role: auth.RoleStudente},
	"docente":     {ID: 3, Email: "docente@test.local", Role: auth.RoleDocente},
	"adminattesa": {ID: 5, Email: "adminattesa@test.local", Role: auth.RoleAdmin},
}

// newSeededDB crea un database del tenant con lo schema e il seed.
func newSeededDB(t *testing.T, y years, hash string) *pgxpool.Pool {
	t.Helper()
	pool := testpg.TenantDB(t) // salta il test senza CADENZA_TEST_DATABASE_URL
	if _, err := pool.Exec(context.Background(), seedSQL(y, hash)); err != nil {
		t.Fatalf("seed: %v", err)
	}
	return pool
}

// passwordHash è l'hash bcrypt (costo 4) di testPassword.
func passwordHash(t *testing.T) string {
	t.Helper()
	h, err := auth.HashPassword(testPassword, 4)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

// goServer è il server httptest con le rotte del pacchetto, il nucleo vero
// (prenotazioni e mail comprese) e l'autenticazione del core.
type goServer struct {
	srv  *httptest.Server
	auth *auth.Service
	pool *pgxpool.Pool
}

func newMonteOre(t *testing.T) *monteore.Service {
	t.Helper()
	v := validate.New(validate.WithLocation(rome))
	adapter, err := bookingadapter.New(bookingadapter.Config{Validator: v})
	if err != nil {
		t.Fatal(err)
	}
	return monteore.New(monteore.Config{
		Bookings: adapter,
		Notifier: &mail.Mailer{BaseURL: frontendURL, Location: rome},
		Location: rome,
	})
}

// newGoServer monta le rotte; extra, se c'è, registra altre rotte sullo
// stesso mux (il test del contratto aggiunge il login).
func newGoServer(t *testing.T, pool *pgxpool.Pool, extra func(*http.ServeMux, *auth.Service)) *goServer {
	t.Helper()
	svc, err := auth.New(auth.Config{Secret: []byte(jwtSecret), TwoFAGraceDays: auth.DefaultTwoFAGraceDays})
	if err != nil {
		t.Fatal(err)
	}
	g := &goServer{auth: svc, pool: pool}
	mux := http.NewServeMux()
	monteoreadminapi.Register(mux, monteoreadminapi.Deps{
		Authenticate: svc.Authenticate(authstore.Store{}),
		MonteOre:     newMonteOre(t),
	})
	if extra != nil {
		extra(mux, svc)
	}
	handler := apierror.JSONFallback(mux)
	g.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := pool.Acquire(r.Context())
		if err != nil {
			apierror.Write(w, err)
			return
		}
		defer conn.Release()
		handler.ServeHTTP(w, r.WithContext(reqctx.WithTenantDB(testpg.WithEntitledTenant(r.Context()), conn)))
	}))
	t.Cleanup(g.srv.Close)
	return g
}

// token firma il token di sessione dell'utente del seed (tokenVersion 0).
func (g *goServer) token(t *testing.T, who string) string {
	t.Helper()
	if who == "" {
		return ""
	}
	u, ok := seedUsers[who]
	if !ok {
		t.Fatalf("utente %q sconosciuto", who)
	}
	tok, err := g.auth.Sign(u)
	if err != nil {
		t.Fatal(err)
	}
	return tok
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

// doRequest manda una richiesta JSON (body nil = senza corpo).
func doRequest(t *testing.T, client *http.Client, base, method, path, token string, body any) response {
	t.Helper()
	var rd io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		rd = bytes.NewReader(data)
	}
	req, err := http.NewRequest(method, base+path, rd)
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("User-Agent", userAgent)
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

func (g *goServer) do(t *testing.T, method, path, who string, body any) response {
	t.Helper()
	return doRequest(t, g.srv.Client(), g.srv.URL, method, path, g.token(t, who), body)
}

// ---------------------------------------------------------------------------
// JSON con l'ordine delle chiavi
// ---------------------------------------------------------------------------

// object è un oggetto JSON che ricorda l'ordine delle chiavi.
type object struct {
	keys []string
	vals map[string]any
}

func decodeOrdered(data []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	v, err := decodeValue(dec)
	if err != nil {
		return nil, err
	}
	if dec.More() {
		return nil, fmt.Errorf("dati dopo il JSON")
	}
	return v, nil
}

func decodeValue(dec *json.Decoder) (any, error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	if d, ok := tok.(json.Delim); ok {
		switch d {
		case '{':
			o := &object{vals: map[string]any{}}
			for dec.More() {
				kt, err := dec.Token()
				if err != nil {
					return nil, err
				}
				k := kt.(string)
				v, err := decodeValue(dec)
				if err != nil {
					return nil, err
				}
				if _, dup := o.vals[k]; !dup {
					o.keys = append(o.keys, k)
				}
				o.vals[k] = v
			}
			_, err := dec.Token()
			return o, err
		case '[':
			arr := []any{}
			for dec.More() {
				v, err := decodeValue(dec)
				if err != nil {
					return nil, err
				}
				arr = append(arr, v)
			}
			_, err := dec.Token()
			return arr, err
		}
	}
	return tok, nil
}

// diffJSON elenca le differenze fra a (1.x) e b (2.0); con ordered conta
// anche l'ordine delle chiavi.
func diffJSON(path string, a, b any, ordered bool) []string {
	switch x := a.(type) {
	case *object:
		y, ok := b.(*object)
		if !ok {
			return []string{fmt.Sprintf("%s: 1.x oggetto, 2.0 %s", path, show(b))}
		}
		var out []string
		for _, k := range x.keys {
			if _, ok := y.vals[k]; !ok {
				out = append(out, fmt.Sprintf("%s.%s: manca nella 2.0 (1.x %s)", path, k, show(x.vals[k])))
				continue
			}
			out = append(out, diffJSON(path+"."+k, x.vals[k], y.vals[k], ordered)...)
		}
		for _, k := range y.keys {
			if _, ok := x.vals[k]; !ok {
				out = append(out, fmt.Sprintf("%s.%s: in più nella 2.0 (%s)", path, k, show(y.vals[k])))
			}
		}
		if ordered && len(out) == 0 && !slices.Equal(x.keys, y.keys) {
			out = append(out, fmt.Sprintf("%s: ordine delle chiavi\n  1.x %v\n  2.0 %v", path, x.keys, y.keys))
		}
		return out
	case []any:
		y, ok := b.([]any)
		if !ok {
			return []string{fmt.Sprintf("%s: 1.x array, 2.0 %s", path, show(b))}
		}
		if len(x) != len(y) {
			return []string{fmt.Sprintf("%s: lunghezza 1.x %d, 2.0 %d\n  1.x %s\n  2.0 %s", path, len(x), len(y), show(x), show(y))}
		}
		var out []string
		for i := range x {
			out = append(out, diffJSON(fmt.Sprintf("%s[%d]", path, i), x[i], y[i], ordered)...)
		}
		return out
	}
	if fmt.Sprint(a) != fmt.Sprint(b) || fmt.Sprintf("%T", a) != fmt.Sprintf("%T", b) {
		// Numeri: 4 e 4.0 sono lo stesso valore JSON.
		if na, ok := a.(json.Number); ok {
			if nb, ok := b.(json.Number); ok {
				fa, _ := na.Float64()
				fb, _ := nb.Float64()
				if fa == fb {
					return nil
				}
			}
		}
		return []string{fmt.Sprintf("%s: 1.x %s, 2.0 %s", path, show(a), show(b))}
	}
	return nil
}

func show(v any) string {
	b, _ := json.Marshal(plain(v))
	s := string(b)
	if len(s) > 400 {
		s = s[:400] + "…"
	}
	return s
}

func plain(v any) any {
	switch x := v.(type) {
	case *object:
		m := map[string]any{}
		for k, val := range x.vals {
			m[k] = plain(val)
		}
		return m
	case []any:
		out := make([]any, len(x))
		for i, val := range x {
			out[i] = plain(val)
		}
		return out
	}
	return v
}

// ---------------------------------------------------------------------------
// Normalizzazione dei valori che dipendono dall'orologio o dal caso
// ---------------------------------------------------------------------------

var (
	uuidRE   = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	hexRE    = regexp.MustCompile(`^[0-9a-f]{32,128}$`)
	isoInRE  = regexp.MustCompile(`\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:\d{2})`)
	nowTxtRE = regexp.MustCompile(`\d{2} [a-z]{3} \d{4} · \d{2}:\d{2}`)
)

// normalizer sostituisce gli istanti scritti durante il test (dopo start)
// con "<adesso>", UUID e token casuali; dentro i testi JSON (snapshot) e
// le mail fa lo stesso.
type normalizer struct{ start time.Time }

func (n normalizer) value(v any) any {
	switch x := v.(type) {
	case *object:
		out := &object{keys: x.keys, vals: map[string]any{}}
		for k, val := range x.vals {
			out.vals[k] = n.value(val)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, val := range x {
			out[i] = n.value(val)
		}
		return out
	case string:
		return n.str(x)
	}
	return v
}

func (n normalizer) instant(s string) string {
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05.999999-07:00", "2006-01-02T15:04:05.999999Z07:00"} {
		if ts, err := time.Parse(layout, s); err == nil {
			if ts.Sub(n.start) >= -5*time.Second {
				return "<adesso>"
			}
			return ts.UTC().Format("2006-01-02T15:04:05.000Z")
		}
	}
	return s
}

func (n normalizer) str(s string) string {
	if uuidRE.MatchString(s) {
		return "<uuid>"
	}
	if hexRE.MatchString(s) {
		return "<token>"
	}
	if isoInRE.MatchString(s) && isoInRE.FindString(s) == s {
		return n.instant(s)
	}
	s = isoInRE.ReplaceAllStringFunc(s, n.instant)
	return nowTxtRE.ReplaceAllString(s, "<adesso testo>")
}

// ---------------------------------------------------------------------------
// Stato del database
// ---------------------------------------------------------------------------

// dumpTables sono le tabelle che le rotte toccano, con l'ordine delle righe.
var dumpTables = []struct{ name, order string }{
	{"monte_ore_proposals", "id"},
	{"monte_ore_schedules", "id"},
	{"monte_ore_slots", "id"},
	{"monte_ore_amendments", "id"},
	{"monte_ore_settings", "id"},
	{"monte_ore_suspensions", "id"},
	{"booking_rule_exceptions", "id"},
	{"bookings", "id"},
	{"booking_waitlist", "id"},
	{"mail_outbox", `"to", subject, "createdAt"`},
}

// dumpDB legge le tabelle come JSON (row_to_json), già normalizzate. Le
// righe di mail_outbox sono ordinate per contenuto (l'id è casuale). Le
// colonne JSON (snapshot) sono testi: si normalizzano anche gli istanti
// che contengono.
func dumpDB(t *testing.T, pool *pgxpool.Pool, n normalizer) map[string][]any {
	t.Helper()
	refs := bookingRefs(t, pool)
	out := map[string][]any{}
	for _, tb := range dumpTables {
		rows, err := pool.Query(context.Background(),
			fmt.Sprintf(`SELECT row_to_json(t)::text FROM %s t ORDER BY %s`, tb.name, tb.order))
		if err != nil {
			t.Fatal(err)
		}
		var list []any
		for rows.Next() {
			var s string
			if err := rows.Scan(&s); err != nil {
				t.Fatal(err)
			}
			v, err := decodeOrdered([]byte(s))
			if err != nil {
				t.Fatal(err)
			}
			if tb.name == "bookings" {
				v = remapBookingID(v, refs)
			}
			list = append(list, remapBookings(n.value(v), refs))
		}
		rows.Close()
		if tb.name == "mail_outbox" || tb.name == "bookings" {
			sort.SliceStable(list, func(i, j int) bool { return show(list[i]) < show(list[j]) })
		}
		out[tb.name] = list
	}
	return out
}

// bookingRefs dà a ogni prenotazione una firma stabile (aula, utente,
// inizio, fine). Gli id delle prenotazioni non sono confrontabili: la 1.x e
// la 2.0 le creano in ordine diverso, e i ritentativi delle transazioni
// SERIALIZABLE consumano numeri della sequenza in modo non deterministico
// (si vede sui runner carichi della CI).
func bookingRefs(t *testing.T, pool *pgxpool.Pool) map[string]string {
	t.Helper()
	rows, err := pool.Query(context.Background(), `SELECT id, "roomId", "userId",
		to_char("startTime" AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI'),
		to_char("endTime" AT TIME ZONE 'UTC', 'HH24:MI') FROM bookings`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	refs := map[string]string{}
	for rows.Next() {
		var id, room, user int64
		var start, end string
		if err := rows.Scan(&id, &room, &user, &start, &end); err != nil {
			t.Fatal(err)
		}
		refs[strconv.FormatInt(id, 10)] = fmt.Sprintf("<prenotazione aula %d utente %d %s-%s>", room, user, start, end)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return refs
}

// remapBookingID sostituisce l'id di una riga di bookings con la sua firma.
func remapBookingID(v any, refs map[string]string) any {
	if o, ok := v.(*object); ok {
		if id, ok := o.vals["id"].(json.Number); ok {
			if ref, ok := refs[id.String()]; ok {
				o.vals["id"] = ref
			}
		}
	}
	return v
}

// remapBookings sostituisce con la firma gli id di prenotazione citati
// altrove (bookingId degli slot e delle liste d'attesa, generatedBookingIds
// dei pattern, prenotazioni annidate nelle risposte).
func remapBookings(v any, refs map[string]string) any {
	ref := func(x any) any {
		if id, ok := x.(json.Number); ok {
			if r, ok := refs[id.String()]; ok {
				return r
			}
		}
		return x
	}
	switch x := v.(type) {
	case *object:
		for k, val := range x.vals {
			switch k {
			case "bookingId":
				x.vals[k] = ref(val)
			case "generatedBookingIds":
				if list, ok := val.([]any); ok {
					for i := range list {
						list[i] = ref(list[i])
					}
				}
			case "booking":
				x.vals[k] = remapBookings(remapBookingID(val, refs), refs)
			case "bookings":
				if list, ok := val.([]any); ok {
					for i := range list {
						list[i] = remapBookings(remapBookingID(list[i], refs), refs)
					}
				}
			default:
				x.vals[k] = remapBookings(val, refs)
			}
		}
	case []any:
		for i := range x {
			x[i] = remapBookings(x[i], refs)
		}
	}
	return v
}

// diffDB confronta i dump tabella per tabella.
func diffDB(a, b map[string][]any) []string {
	var out []string
	for _, tb := range dumpTables {
		x, y := a[tb.name], b[tb.name]
		if len(x) != len(y) {
			out = append(out, fmt.Sprintf("%s: righe 1.x %d, 2.0 %d", tb.name, len(x), len(y)))
			continue
		}
		for i := range x {
			out = append(out, diffJSON(fmt.Sprintf("%s[%d]", tb.name, i), x[i], y[i], true)...)
		}
	}
	return out
}

// mailRows sono le righe di mail_outbox (normalizzate).
func mailRows(t *testing.T, pool *pgxpool.Pool, n normalizer) []any {
	t.Helper()
	return dumpDB(t, pool, n)["mail_outbox"]
}
