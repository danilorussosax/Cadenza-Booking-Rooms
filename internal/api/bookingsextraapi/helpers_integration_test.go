package bookingsextraapi_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/bookingsextraapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit/confronto"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/authstore"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/booking/lifecycle"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/booking/validate"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/mail"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/reqctx"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/testpg"
)

// frontendURL è FRONTEND_URL della 1.x e BaseURL del Mailer: i link delle
// mail sono uguali.
const frontendURL = "https://aule.example.it"

var rome = func() *time.Location {
	l, err := time.LoadLocation("Europe/Rome")
	if err != nil {
		panic(err)
	}
	return l
}()

// fixture sono gli istanti del seed, calcolati una volta e scritti come
// letterali in entrambi i database: le due versioni vedono gli stessi dati.
type fixture struct {
	base time.Time // adesso, al minuto (UTC)
}

// newFixture ancora le prenotazioni al minuto corrente. Se il minuto è quasi
// finito si aspetta il successivo: su una macchina lenta il test altrimenti
// attraversa il cambio di minuto, e le prenotazioni «in corso» (che finiscono
// a base+1 min) passano da una chiamata all'altra, cioè fra la risposta della
// 1.x e quella della 2.0, falsando il confronto.
func newFixture() fixture {
	now := time.Now().UTC()
	if now.Second() >= 45 {
		time.Sleep(time.Until(now.Truncate(time.Minute).Add(time.Minute)) + time.Second)
		now = time.Now().UTC()
	}
	return fixture{base: now.Truncate(time.Minute)}
}

// rel è base + d, come letterale SQL.
func (f fixture) rel(d time.Duration) string { return lit(f.base.Add(d)) }

// day è il giorno base+n alle ore h locali di Roma.
func (f fixture) day(n, h int) time.Time {
	d := f.base.In(rome).AddDate(0, 0, n)
	return time.Date(d.Year(), d.Month(), d.Day(), h, 0, 0, 0, rome)
}

// date è la data (YYYY-MM-DD, Roma) del giorno base+n.
func (f fixture) date(n int) string { return f.day(n, 12).Format("2006-01-02") }

func lit(t time.Time) string { return "'" + t.UTC().Format("2006-01-02 15:04:05Z") + "'" }

func iso(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000Z") }

// seedSQL: utenti di confronto.SeedUsers (con corso e matricola, così il
// profilo è completo), due edifici (check-in predefinito sì/no), quattro
// aule, regole generose, posta attiva e le prenotazioni dei casi.
//
//	aule: 1 Aula 101 (eredita il check-in, QR "qr-101"), 2 Sala concerti
//	(check-in spento), 3 Aula 201 (edificio senza check-in), 4 Sala prove
//	(approvazione, check-in esplicito)
func seedSQL(f fixture) string {
	d := func(n, h int) string { return lit(f.day(n, h)) }
	var b strings.Builder
	w := func(format string, args ...any) { fmt.Fprintf(&b, format+";\n", args...) }
	b.WriteString(confronto.SeedUsers)
	w(`INSERT INTO courses (id, code, name, "isActive", "createdAt", "updatedAt") VALUES (1, 'PIA', 'Pianoforte', true, '2026-01-01', '2026-01-01')`)
	w(`UPDATE users SET "courseId" = 1, matricola = 'STU001' WHERE id = 2`)
	w(`UPDATE users SET "courseId" = 1 WHERE id IN (3, 5)`)
	w(`INSERT INTO mail_settings (id, "isEnabled", host, port, "replyTo", "createdAt", "updatedAt")
	   VALUES (1, true, '127.0.0.1', 1, 'segreteria@example.it', '2026-01-01', '2026-01-01')`)
	w(`INSERT INTO buildings (id, "instituteId", name, "checkInDefault", "createdAt", "updatedAt") VALUES
	   (1, 1, 'Edificio A', true, '2026-01-01', '2026-01-01'),
	   (2, 1, 'Edificio B', false, '2026-01-01', '2026-01-01')`)
	w(`INSERT INTO rooms (id, "buildingId", name, floor, capacity, type, "isBookable", "requireCheckIn", "requiresApproval", "qrToken", "createdAt", "updatedAt") VALUES
	   (1, 1, 'Aula 101', 'Terra', 5, 'studio', true, NULL, false, 'qr-101', '2026-01-01', '2026-01-01'),
	   (2, 1, 'Sala concerti', 'Primo', 100, 'aula_concerti', true, false, false, NULL, '2026-01-01', '2026-01-01'),
	   (3, 2, 'Aula 201', 'Terra', 5, 'studio', true, NULL, false, NULL, '2026-01-01', '2026-01-01'),
	   (4, 1, 'Sala prove', 'Primo', 10, 'sala_prove', true, true, true, NULL, '2026-01-01', '2026-01-01')`)
	w(`SELECT setval('rooms_id_seq', 10)`)
	w(`INSERT INTO booking_rules (role, "maxActiveBookings", "maxHoursPerWeek", "maxHoursPerDay", "maxBookingDurationMinutes",
	   "minBookingDurationMinutes", "maxAdvanceDays", "minAdvanceHours", "cancellationDeadlineHours",
	   "minIntervalBetweenBookingsMinutes", "allowRecurring", "allowNightHours", "allowedStartTime", "allowedEndTime", "createdAt", "updatedAt") VALUES
	   ('admin', 100, 200, 24, 600, 15, 400, 0, 0, 0, true, true, '00:00', '23:59', '2026-01-01', '2026-01-01'),
	   ('docente', 100, 200, 24, 600, 15, 400, 0, 0, 0, true, true, '00:00', '23:59', '2026-01-01', '2026-01-01'),
	   ('studente', 100, 200, 24, 600, 15, 400, 0, 0, 0, true, true, '00:00', '23:59', '2026-01-01', '2026-01-01')`)
	w(`INSERT INTO booking_recurrences (id, "userId", "roomId", frequency, "interval", "byWeekday", "startDate", "endDate", "excludeDates", "createdAt", "updatedAt")
	   VALUES (1, 2, 3, 'weekly', 1, '["MO"]', '%s', '%s', '[]', '2026-01-01', '2026-01-01')`, f.date(-7), f.date(21))
	w(`SELECT setval('booking_recurrences_id_seq', 1)`)
	type bk struct {
		id, user, room int
		start, end     string
		typ, status    string
		extra          string // checkedInAt, recurrenceId
	}
	rows := []bk{
		{1, 2, 1, f.rel(3 * time.Minute), f.rel(63 * time.Minute), "studio_individuale", "confirmed", "NULL, NULL"},
		{2, 2, 3, f.rel(3 * time.Minute), f.rel(63 * time.Minute), "studio_individuale", "confirmed", "NULL, NULL"},
		{3, 3, 1, f.rel(2 * time.Hour), f.rel(3 * time.Hour), "lezione", "confirmed", "NULL, NULL"},
		{4, 3, 1, f.rel(-90 * time.Minute), f.rel(-70 * time.Minute), "lezione", "confirmed", "NULL, NULL"},
		{5, 2, 1, d(10, 9), d(10, 10), "studio_individuale", "pending_approval", "NULL, NULL"},
		{6, 2, 1, f.rel(5 * time.Hour), f.rel(6 * time.Hour), "studio_individuale", "confirmed", "'2026-01-01', NULL"},
		{7, 3, 2, d(12, 18), d(12, 20), "concerto", "confirmed", "NULL, NULL"},
		{8, 2, 2, d(13, 18), d(13, 20), "concerto", "confirmed", "NULL, NULL"},
		{9, 2, 1, d(14, 9), d(14, 10), "lezione", "confirmed", "NULL, NULL"},
		{10, 5, 4, d(15, 9), d(15, 10), "prova", "pending_approval", "NULL, NULL"},
		{11, 2, 1, d(16, 9), d(16, 10), "studio_individuale", "confirmed", "NULL, NULL"},
		{12, 3, 3, d(16, 9), d(16, 10), "lezione", "confirmed", "NULL, NULL"},
		{13, 3, 1, d(17, 11), d(17, 12), "lezione", "confirmed", "NULL, NULL"},
		{14, 3, 1, d(-3, 11), d(-3, 12), "lezione", "confirmed", "NULL, NULL"},
		{20, 2, 3, d(-7, 15), d(-7, 16), "studio_individuale", "confirmed", "NULL, 1"},
		{21, 2, 3, d(7, 15), d(7, 16), "studio_individuale", "confirmed", "NULL, 1"},
		{22, 2, 3, d(14, 15), d(14, 16), "studio_individuale", "confirmed", "NULL, 1"},
		{23, 2, 3, d(21, 15), d(21, 16), "studio_individuale", "cancelled", "NULL, 1"},
	}
	for _, r := range rows {
		w(`INSERT INTO bookings (id, "userId", "roomId", "startTime", "endTime", type, status, origin, "checkedInAt", "recurrenceId", "createdAt", "updatedAt")
		   VALUES (%d, %d, %d, %s, %s, '%s', '%s', 'manual', %s, '2026-01-01', '2026-01-01')`,
			r.id, r.user, r.room, r.start, r.end, r.typ, r.status, r.extra)
	}
	w(`SELECT setval('bookings_id_seq', 100)`)
	w(`INSERT INTO concert_info (id, "bookingId", title, performers, program, "posterUrl", "eventType", description, language, "createdAt", "updatedAt")
	   VALUES (1, 7, 'Concerto di primavera', 'Coro', 'Bach', '/storage/poster-7-1.webp', 'concerto', NULL, 'it', '2026-01-01', '2026-01-01')`)
	w(`SELECT setval('concert_info_id_seq', 10)`)
	return b.String()
}

// goServer è la 2.0 sotto test: le rotte del pacchetto con il ciclo di vita
// vero (validatore e mail in mail_outbox) e l'autenticazione del core, che
// legge l'utente dal database. Il token arriva come "Bearer <chi>" (chiave di
// confronto.Users) e viene sostituito da un JWT firmato.
type goServer struct {
	pool *pgxpool.Pool
	srv  *httptest.Server
}

func newGoServer(t *testing.T, seed string, opts ...func(*bookingsextraapi.Deps)) *goServer {
	t.Helper()
	pool := testpg.TenantDB(t) // salta il test senza CADENZA_TEST_DATABASE_URL
	if _, err := pool.Exec(context.Background(), seed); err != nil {
		t.Fatalf("seed: %v", err)
	}
	svc, err := auth.New(auth.Config{Secret: []byte(confronto.JWTSecret), TwoFAGraceDays: auth.DefaultTwoFAGraceDays})
	if err != nil {
		t.Fatal(err)
	}
	life, err := lifecycle.New(lifecycle.Config{
		Validator: validate.New(validate.WithLocation(rome)),
		Mailer:    &mail.Mailer{BaseURL: frontendURL, Location: rome},
	})
	if err != nil {
		t.Fatal(err)
	}
	deps := bookingsextraapi.Deps{
		Authenticate: svc.Authenticate(authstore.Store{}),
		Lifecycle:    life,
		Location:     rome,
	}
	for _, o := range opts {
		o(&deps)
	}
	mux := http.NewServeMux()
	bookingsextraapi.Register(mux, deps)
	handler := apierror.JSONFallback(mux)
	tokens := map[string]string{}
	for who, u := range confronto.Users {
		if tokens[who], err = svc.Tokens.Sign(u); err != nil {
			t.Fatal(err)
		}
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if who, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); ok {
			if tok, ok := tokens[who]; ok {
				r.Header.Set("Authorization", "Bearer "+tok)
			}
		}
		conn, err := pool.Acquire(r.Context())
		if err != nil {
			apierror.Write(w, err)
			return
		}
		defer conn.Release()
		handler.ServeHTTP(w, r.WithContext(reqctx.WithTenantDB(r.Context(), conn)))
	}))
	t.Cleanup(srv.Close)
	return &goServer{pool: pool, srv: srv}
}

func (g *goServer) do(t *testing.T, method, path, who string, body any) confronto.Response {
	t.Helper()
	return confronto.DoRequest(t, g.srv.Client(), g.srv.URL, method, path, who, body)
}

// json fa una richiesta, verifica lo stato e decodifica il corpo.
func (g *goServer) json(t *testing.T, method, path, who string, body any, want int) map[string]any {
	t.Helper()
	res := g.do(t, method, path, who, body)
	if res.Status != want {
		t.Fatalf("%s %s (%s): stato %d, atteso %d; corpo %s", method, path, who, res.Status, want, res.Body)
	}
	var out map[string]any
	if err := json.Unmarshal(res.Body, &out); err != nil {
		t.Fatalf("%s %s: JSON non valido: %v\n%s", method, path, err, res.Body)
	}
	return out
}

// ---------------------------------------------------------------------------
// Confronto
// ---------------------------------------------------------------------------

// caso è una richiesta da confrontare. setup è SQL eseguito su entrambi i
// database prima della richiesta. Con voluta (differenza voluta) si
// controlla solo lo stato della 2.0 (goStatus) e non il database: questi
// casi vanno in fondo a una sequenza.
type caso struct {
	name, method, path, who string
	body                    any
	setup                   string
	voluta                  string
	goStatus                int
}

// tables sono le tabelle confrontate dopo ogni richiesta.
var tables = []struct{ name, query string }{
	{"bookings", `SELECT row_to_json(b)::text FROM bookings b ORDER BY "roomId", "userId", "startTime", status`},
	{"concert_info", `SELECT row_to_json(c)::text FROM concert_info c ORDER BY id`},
	{"booking_recurrences", `SELECT row_to_json(r)::text FROM booking_recurrences r ORDER BY id`},
	{"mail_outbox", `SELECT (to_jsonb(m) - 'id')::text FROM mail_outbox m`},
}

// runConfronto esegue i casi in sequenza sulle due versioni.
func runConfronto(t *testing.T, node *confronto.Node1x, g *goServer, casi []caso) {
	t.Helper()
	for _, c := range casi {
		t.Run(c.name, func(t *testing.T) {
			if c.setup != "" {
				for _, p := range []*pgxpool.Pool{node.Pool, g.pool} {
					if _, err := p.Exec(context.Background(), c.setup); err != nil {
						t.Fatalf("setup: %v", err)
					}
				}
			}
			want := node.Do(t, c.method, c.path, c.who, c.body)
			got := g.do(t, c.method, c.path, c.who, c.body)
			if os.Getenv("CADENZA_CONFRONTO_DUMP") != "" {
				t.Logf("1.x %d %s\n2.0 %d %s", want.Status, want.Body, got.Status, got.Body)
			}
			if c.voluta != "" {
				t.Logf("differenza voluta: %s (1.x %d %s)", c.voluta, want.Status, clip(want.Body))
				if got.Status != c.goStatus {
					t.Errorf("stato 2.0 %d, atteso %d\n%s", got.Status, c.goStatus, got.Body)
				}
				return
			}
			if got.Status != want.Status {
				t.Fatalf("stato: 1.x %d, 2.0 %d\n1.x %s\n2.0 %s", want.Status, got.Status, want.Body, got.Body)
			}
			if a, b := mediaType(want.Header), mediaType(got.Header); a != b {
				t.Errorf("Content-Type: 1.x %q, 2.0 %q", a, b)
			}
			refsA, refsB := bookingRefs(t, node.Pool), bookingRefs(t, g.pool)
			wantJSON := normalize(decode(t, "1.x", want.Body), refsA)
			gotJSON := normalize(decode(t, "2.0", got.Body), refsB)
			if diffs := diff("", wantJSON, gotJSON); len(diffs) > 0 {
				t.Errorf("%d differenze nel corpo (1.x → 2.0):\n%s\n1.x %s\n2.0 %s", len(diffs), strings.Join(diffs, "\n"), want.Body, got.Body)
			}
			dbA, dbB := snapshot(t, node.Pool, refsA), snapshot(t, g.pool, refsB)
			if diffs := diff("db", dbA, dbB); len(diffs) > 0 {
				t.Errorf("%d differenze nel database (1.x → 2.0):\n%s", len(diffs), strings.Join(diffs, "\n"))
			}
		})
	}
}

func clip(b []byte) string {
	if len(b) > 300 {
		return string(b[:300]) + "…"
	}
	return string(b)
}

func mediaType(h http.Header) string {
	ct, _, _ := strings.Cut(h.Get("Content-Type"), ";")
	return strings.TrimSpace(ct)
}

func decode(t *testing.T, who string, body []byte) any {
	t.Helper()
	var v any
	if err := json.Unmarshal(body, &v); err != nil {
		t.Fatalf("%s: corpo non JSON: %v\n%s", who, err, body)
	}
	return v
}

// bookingRefs dà a ogni prenotazione una firma stabile (aula, utente,
// inizio): gli id non sono confrontabili fra le due versioni quando l'ordine
// di creazione o i ritentativi consumano la sequenza in modo diverso.
func bookingRefs(t *testing.T, pool *pgxpool.Pool) map[string]string {
	t.Helper()
	rows, err := pool.Query(context.Background(), `SELECT id, "roomId", "userId",
		to_char("startTime" AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI'), status::text FROM bookings`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	refs := map[string]string{}
	for rows.Next() {
		var id, room, user int64
		var start, status string
		if err := rows.Scan(&id, &room, &user, &start, &status); err != nil {
			t.Fatal(err)
		}
		refs[strconv.FormatInt(id, 10)] = fmt.Sprintf("<prenotazione aula %d utente %d %s>", room, user, start)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return refs
}

var (
	isoRE     = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(\.\d+)?(Z|[+-]\d{2}(:\d{2})?)$`)
	bookingRE = regexp.MustCompile(`booking:(\d+)`)
	nowTxtRE  = regexp.MustCompile(`\d{2} [a-z]{3} \d{4} · \d{2}:\d{2}`)
)

// normalize sostituisce gli istanti scritti durante il test (entro 30 s da
// adesso) con "<adesso>", porta tutti gli altri in UTC e sostituisce gli id
// di prenotazione con la loro firma.
func normalize(v any, refs map[string]string) any {
	ref := func(x any) any {
		if f, ok := x.(float64); ok {
			if r, ok := refs[strconv.FormatInt(int64(f), 10)]; ok {
				return r
			}
		}
		return x
	}
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		_, bookingLike := x["startTime"]
		for k, val := range x {
			switch {
			case k == "id" && bookingLike:
				out[k] = ref(val)
			case k == "bookingId":
				out[k] = ref(val)
			case k == "bookingIds":
				list, _ := val.([]any)
				ids := make([]any, len(list))
				for i, it := range list {
					ids[i] = ref(it)
				}
				sort.Slice(ids, func(i, j int) bool { return fmt.Sprint(ids[i]) < fmt.Sprint(ids[j]) })
				out[k] = ids
			default:
				out[k] = normalize(val, refs)
			}
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, val := range x {
			out[i] = normalize(val, refs)
		}
		return out
	case string:
		if isoRE.MatchString(x) {
			for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05.999999-07", "2006-01-02T15:04:05.999999-07:00"} {
				if ts, err := time.Parse(layout, x); err == nil {
					if d := time.Since(ts); d > -30*time.Second && d < 30*time.Second {
						return "<adesso>"
					}
					return ts.UTC().Format(time.RFC3339Nano)
				}
			}
		}
		x = bookingRE.ReplaceAllStringFunc(x, func(m string) string {
			if r, ok := refs[m[len("booking:"):]]; ok {
				return "booking:" + r
			}
			return m
		})
		return nowTxtRE.ReplaceAllString(x, "<adesso testo>")
	}
	return v
}

// snapshot legge le tabelle, normalizzate; le prenotazioni e le mail sono
// ordinate per contenuto.
func snapshot(t *testing.T, pool *pgxpool.Pool, refs map[string]string) map[string]any {
	t.Helper()
	out := map[string]any{}
	for _, tb := range tables {
		rows, err := pool.Query(context.Background(), tb.query)
		if err != nil {
			t.Fatalf("snapshot %s: %v", tb.name, err)
		}
		var list []any
		for rows.Next() {
			var s string
			if err := rows.Scan(&s); err != nil {
				t.Fatal(err)
			}
			var v any
			if err := json.Unmarshal([]byte(s), &v); err != nil {
				t.Fatal(err)
			}
			list = append(list, normalize(v, refs))
		}
		rows.Close()
		if tb.name == "mail_outbox" || tb.name == "bookings" {
			sort.SliceStable(list, func(i, j int) bool { return show(list[i]) < show(list[j]) })
		}
		out[tb.name] = list
	}
	return out
}

func show(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// diff elenca le differenze fra due valori JSON decodificati.
func diff(path string, a, b any) []string {
	switch x := a.(type) {
	case map[string]any:
		y, ok := b.(map[string]any)
		if !ok {
			return []string{fmt.Sprintf("%s: 1.x oggetto, 2.0 %s", path, clip([]byte(show(b))))}
		}
		keys := map[string]bool{}
		for k := range x {
			keys[k] = true
		}
		for k := range y {
			keys[k] = true
		}
		sorted := make([]string, 0, len(keys))
		for k := range keys {
			sorted = append(sorted, k)
		}
		sort.Strings(sorted)
		var out []string
		for _, k := range sorted {
			av, inA := x[k]
			bv, inB := y[k]
			switch {
			case !inB:
				out = append(out, fmt.Sprintf("%s.%s: manca nella 2.0 (1.x %s)", path, k, clip([]byte(show(av)))))
			case !inA:
				out = append(out, fmt.Sprintf("%s.%s: in più nella 2.0 (%s)", path, k, clip([]byte(show(bv)))))
			default:
				out = append(out, diff(path+"."+k, av, bv)...)
			}
		}
		return out
	case []any:
		y, ok := b.([]any)
		if !ok {
			return []string{fmt.Sprintf("%s: 1.x lista, 2.0 %s", path, clip([]byte(show(b))))}
		}
		if len(x) != len(y) {
			return []string{fmt.Sprintf("%s: 1.x %d elementi, 2.0 %d\n  1.x %s\n  2.0 %s", path, len(x), len(y), clip([]byte(show(x))), clip([]byte(show(y))))}
		}
		var out []string
		for i := range x {
			out = append(out, diff(fmt.Sprintf("%s[%d]", path, i), x[i], y[i])...)
		}
		return out
	}
	if !reflect.DeepEqual(a, b) {
		return []string{fmt.Sprintf("%s: 1.x %s, 2.0 %s", path, clip([]byte(show(a))), clip([]byte(show(b))))}
	}
	return nil
}
