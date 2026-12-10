// Package bjtest è l'attrezzatura dei test d'integrazione e di confronto con
// la 1.x delle rotte dei template, della lista d'attesa e dell'iCal
// (bookingtemplatesapi, waitlistapi, icalapi). Riusa
// internal/api/configkit/confronto (database, avvio della 1.x, istantanee)
// ma, a differenza di confronto.NewGoEnv, autentica con i JWT veri e
// l'utente letto dal database: le rotte di scrittura richiedono il profilo
// completo (corso e matricola) e l'iCal legge il token da sé.
//
// Solo per i test: importa testing.
package bjtest

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit/confronto"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/authstore"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/booking/lifecycle"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/booking/validate"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/booking/waitlist"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/mail"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/reqctx"
)

// FrontendURL è FRONTEND_URL di entrambe le versioni (link delle mail).
const FrontendURL = "https://aule.example.it"

// IcalToken è il token iCal dello studente (nel database c'è il suo SHA-256).
const IcalToken = "0123456789abcdef0123456789abcdef0123456789abcdef"

// Rome è il fuso dell'istituto (e del processo Node della 1.x).
var Rome = func() *time.Location {
	l, err := time.LoadLocation("Europe/Rome")
	if err != nil {
		panic(err)
	}
	return l
}()

// Day è mezzanotte (Roma) di oggi più n giorni.
func Day(n int) time.Time {
	now := time.Now().In(Rome)
	return time.Date(now.Year(), now.Month(), now.Day()+n, 0, 0, 0, 0, Rome)
}

// At è l'istante h:m (Roma) del giorno Day(n), in formato ISO UTC.
func At(n, h, m int) string {
	d := Day(n)
	return time.Date(d.Year(), d.Month(), d.Day(), h, m, 0, 0, Rome).UTC().Format("2006-01-02T15:04:05.000Z")
}

// Seed sono i dati comuni: gli utenti di confronto.Users con corso e
// matricola (profilo completo), il token iCal dello studente, la posta
// attiva, un edificio, tre aule (la 3 cancellata), regole permissive e
// alcune prenotazioni del docente e dello studente.
//
//	prenotazione 1  docente, aula 1, domani 14–15 (slot occupato per la coda)
//	prenotazione 2  docente, aula 2, domani 16–17
func Seed() string {
	sum := sha256.Sum256([]byte(IcalToken))
	hash := hex.EncodeToString(sum[:])
	return confronto.SeedUsers + fmt.Sprintf(`
INSERT INTO courses (id, code, name, "createdAt", "updatedAt") VALUES (1, 'PIA', 'Pianoforte', '2026-01-01', '2026-01-01');
UPDATE users SET "courseId" = 1, matricola = 'M' || id, "icalTokenHash" = CASE WHEN id = 2 THEN '%s' END;
INSERT INTO mail_settings (id, "isEnabled", host, port, "replyTo", "createdAt", "updatedAt")
  VALUES (1, true, 'smtp.ok.test', 587, 'segreteria@example.it', '2026-01-01', '2026-01-01');
INSERT INTO buildings (id, "instituteId", name, "createdAt", "updatedAt") VALUES (1, 1, 'Edificio A', '2026-01-01', '2026-01-01');
INSERT INTO rooms (id, "buildingId", name, code, floor, capacity, type, "allowedRoles", "allowedCourseIds", "isBookable",
  "requiresApproval", "createdAt", "updatedAt", "deletedAt") VALUES
  (1, 1, 'Aula 101', 'A101', 'Terra', 10, 'classe', '["admin","docente","studente"]', '[]', true, false, '2026-01-01', '2026-01-01', NULL),
  (2, 1, 'Aula 102', NULL, 'Primo', 20, 'classe', '["admin","docente","studente"]', '[]', true, false, '2026-01-01', '2026-01-01', NULL),
  (3, 1, 'Aula chiusa', NULL, 'Terra', 5, 'classe', '["admin","docente","studente"]', '[]', true, false, '2026-01-01', '2026-01-01', '2026-01-01');
SELECT setval('rooms_id_seq', 3);
INSERT INTO booking_rules (id, role, "maxActiveBookings", "maxHoursPerWeek", "maxHoursPerDay", "maxBookingDurationMinutes",
  "minBookingDurationMinutes", "maxAdvanceDays", "minAdvanceHours", "cancellationDeadlineHours",
  "minIntervalBetweenBookingsMinutes", "allowRecurring", "allowNightHours", "allowedStartTime", "allowedEndTime", "createdAt", "updatedAt") VALUES
  (1, 'admin', 100, 100, 24, 600, 15, 365, 0, 0, 0, true, true, '00:00', '23:59', '2026-01-01', '2026-01-01'),
  (2, 'docente', 100, 100, 24, 600, 15, 365, 0, 0, 0, true, true, '00:00', '23:59', '2026-01-01', '2026-01-01'),
  (3, 'studente', 100, 100, 24, 600, 15, 365, 0, 0, 0, true, true, '00:00', '23:59', '2026-01-01', '2026-01-01');
SELECT setval('booking_rules_id_seq', 3);
INSERT INTO bookings (id, "userId", "roomId", "startTime", "endTime", purpose, type, status, origin, "createdAt", "updatedAt") VALUES
  (1, 3, 1, '%s', '%s', 'Lezione', 'lezione', 'confirmed', 'manual', '2026-01-01', '2026-01-01'),
  (2, 3, 2, '%s', '%s', NULL, 'lezione', 'confirmed', 'manual', '2026-01-01', '2026-01-01');
SELECT setval('bookings_id_seq', 100);
`, hash, At(1, 14, 0), At(1, 15, 0), At(1, 16, 0), At(1, 17, 0))
}

// Env è la 2.0 sotto test: server httptest con le rotte, una connessione del
// pool per richiesta (come il core) e l'autenticazione vera.
type Env struct {
	Pool      *pgxpool.Pool
	Srv       *httptest.Server
	Tokens    *auth.Tokens
	Lifecycle *lifecycle.Service
	Validator *validate.Validator
	Waitlist  *waitlist.Promoter
}

// Register monta le rotte del pacchetto sotto test.
type Register func(mux *http.ServeMux, e *Env, authenticate func(http.Handler) http.Handler)

// NewEnv crea il database del tenant con i seed e monta le rotte.
func NewEnv(t *testing.T, register Register, seed ...string) *Env {
	t.Helper()
	pool := confronto.NewGoEnv(t, func(*http.ServeMux, func(http.Handler) http.Handler) {}, seed...).Pool
	svc, err := auth.New(auth.Config{Secret: []byte(confronto.JWTSecret), TwoFAGraceDays: auth.DefaultTwoFAGraceDays})
	if err != nil {
		t.Fatal(err)
	}
	v := validate.New(validate.WithLocation(Rome))
	promoter := waitlist.New(waitlist.Config{Notifier: &waitlist.MailNotifier{BaseURL: FrontendURL, Location: Rome}})
	life, err := lifecycle.New(lifecycle.Config{
		Validator: v,
		Mailer:    &mail.Mailer{BaseURL: FrontendURL, Location: Rome},
		Waitlist:  promoter,
	})
	if err != nil {
		t.Fatal(err)
	}
	e := &Env{Pool: pool, Tokens: svc.Tokens, Lifecycle: life, Validator: v, Waitlist: promoter}
	mux := http.NewServeMux()
	register(mux, e, svc.Authenticate(authstore.Store{}))
	handler := apierror.JSONFallback(mux)
	e.Srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := pool.Acquire(r.Context())
		if err != nil {
			apierror.Write(w, err)
			return
		}
		defer conn.Release()
		handler.ServeHTTP(w, r.WithContext(reqctx.WithTenantDB(r.Context(), conn)))
	}))
	t.Cleanup(e.Srv.Close)
	return e
}

// Token firma il JWT di sessione dell'utente di confronto.Users ("" = nessuno).
func (e *Env) Token(t *testing.T, who string) string {
	t.Helper()
	if who == "" {
		return ""
	}
	u, ok := confronto.Users[who]
	if !ok {
		t.Fatalf("utente %q sconosciuto", who)
	}
	tok, err := e.Tokens.Sign(u)
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

// Do fa una richiesta alla 2.0 come who.
func (e *Env) Do(t *testing.T, method, path, who string, body any) confronto.Response {
	t.Helper()
	return confronto.DoRequest(t, e.Srv.Client(), e.Srv.URL, method, path, e.Token(t, who), body)
}

// JSON fa una richiesta, controlla lo stato e decodifica il corpo.
func (e *Env) JSON(t *testing.T, method, path, who string, body any, want int) map[string]any {
	t.Helper()
	res := e.Do(t, method, path, who, body)
	if res.Status != want {
		t.Fatalf("%s %s (%s): stato %d, atteso %d\n%s", method, path, who, res.Status, want, res.Body)
	}
	var out map[string]any
	if err := json.Unmarshal(res.Body, &out); err != nil {
		t.Fatalf("%s %s: corpo non JSON: %s", method, path, res.Body)
	}
	return out
}

// ---------------------------------------------------------------------------
// Confronto con la 1.x
// ---------------------------------------------------------------------------

// StartNode1x avvia la 1.x con FRONTEND_URL uguale a quello della 2.0.
// Salta il test senza CADENZA_CONFRONTO_1X=1.
func StartNode1x(t *testing.T, seed ...string) *confronto.Node1x {
	t.Helper()
	if os.Getenv(confronto.Env) != "1" {
		t.Skipf("%s non impostata: confronto con la 1.x saltato", confronto.Env)
	}
	t.Setenv("FRONTEND_URL", FrontendURL)
	return confronto.StartNode1x(t, seed...)
}

// Case è una richiesta da mandare alle due versioni.
type Case struct {
	Name, Method, Path, Who string
	Body                    any
}

// Tables sono le tabelle confrontate: per contenuto, senza gli id delle
// prenotazioni (le due versioni possono numerarle diversamente) e con la
// chiave di idempotenza delle mail ripulita dall'id della prenotazione.
var Tables = []confronto.Table{
	{Name: "bookings", Query: `SELECT to_jsonb(b) - 'id' FROM bookings b ORDER BY "roomId", "startTime", "userId", status`},
	{Name: "booking_templates", Query: `SELECT to_jsonb(t) FROM booking_templates t ORDER BY id`},
	{Name: "booking_waitlist", Query: `SELECT to_jsonb(w) FROM booking_waitlist w ORDER BY id`},
	{Name: "mail_outbox", Query: `SELECT jsonb_build_object('kind', kind, 'to', "to", 'subject', subject, 'bodyHtml', "bodyHtml",
		'replyTo', "replyTo", 'priority', priority, 'status', status,
		'key', regexp_replace("idempotencyKey", '^booking:\d+:(confirmation|cancellation|booking_pending_admin)', 'booking:<id>:\1'))
		FROM mail_outbox ORDER BY kind, "to", subject, "bodyHtml"`},
}

var (
	clockRE   = regexp.MustCompile(`\d{2} [a-z]{3} \d{4} · \d{2}:\d{2}`)
	dtstampRE = regexp.MustCompile(`DTSTAMP:\d{8}T\d{6}Z`)
)

// normalize applica confronto.Normalize, toglie l'id delle prenotazioni
// annidate ("booking") e gli orari della composizione delle mail.
func normalize(v any) any {
	v = confronto.Normalize(v)
	var walk func(v any, key string) any
	walk = func(v any, key string) any {
		switch x := v.(type) {
		case map[string]any:
			if key == "booking" {
				delete(x, "id")
			}
			for k, val := range x {
				x[k] = walk(val, k)
			}
		case []any:
			for i := range x {
				x[i] = walk(x[i], key)
			}
		case string:
			return clockRE.ReplaceAllString(x, "<ora>")
		}
		return v
	}
	return walk(v, "")
}

// Run manda i casi in sequenza alle due versioni e confronta stato,
// Content-Type, corpo (JSON o testo iCal) e tabelle. volute sono le
// differenze volute: per quei casi si controlla solo lo stato della 2.0.
func Run(t *testing.T, node *confronto.Node1x, g *Env, cases []Case, volute map[string]confronto.Voluta) {
	t.Helper()
	for _, c := range cases {
		t.Run(c.Name, func(t *testing.T) {
			want := node.Do(t, c.Method, c.Path, c.Who, c.Body)
			got := g.Do(t, c.Method, c.Path, c.Who, c.Body)
			if os.Getenv("CADENZA_CONFRONTO_DUMP") != "" {
				t.Logf("1.x %d %s\n2.0 %d %s", want.Status, want.Body, got.Status, got.Body)
			}
			if v, ok := volute[c.Name]; ok {
				t.Logf("differenza voluta: %s (1.x %d %.200s)", v.Reason, want.Status, want.Body)
				if got.Status != v.GoStatus {
					t.Errorf("stato 2.0 %d, atteso %d\n%s", got.Status, v.GoStatus, got.Body)
				}
			} else {
				if got.Status != want.Status {
					t.Fatalf("stato: 1.x %d, 2.0 %d\n1.x %s\n2.0 %s", want.Status, got.Status, want.Body, got.Body)
				}
				ctW, ctG := want.Header.Get("Content-Type"), got.Header.Get("Content-Type")
				if !strings.EqualFold(strings.ReplaceAll(ctW, " ", ""), strings.ReplaceAll(ctG, " ", "")) {
					t.Errorf("Content-Type: 1.x %q, 2.0 %q", ctW, ctG)
				}
				if strings.HasPrefix(ctW, "text/calendar") {
					a := dtstampRE.ReplaceAllString(string(want.Body), "DTSTAMP:<ora>")
					b := dtstampRE.ReplaceAllString(string(got.Body), "DTSTAMP:<ora>")
					if a != b {
						t.Errorf("iCal diverso:\n1.x %q\n2.0 %q", a, b)
					}
				} else if want.Status < 500 {
					var a, b any
					if err := json.Unmarshal(want.Body, &a); err != nil {
						t.Fatalf("1.x: corpo non JSON: %s", want.Body)
					}
					if err := json.Unmarshal(got.Body, &b); err != nil {
						t.Fatalf("2.0: corpo non JSON: %s", got.Body)
					}
					if d := confronto.Diff("", normalize(a), normalize(b)); len(d) > 0 {
						t.Errorf("%d differenze nel corpo (1.x → 2.0):\n%s\n1.x %s\n2.0 %s", len(d), strings.Join(d, "\n"), want.Body, got.Body)
					}
				}
			}
			// La 1.x accoda alcune mail dopo la risposta (fire-and-forget):
			// si riprova per qualche istante prima di dichiarare la differenza.
			var diffs []string
			for range 30 {
				a := normalize(snapshot(t, node.Pool))
				b := normalize(snapshot(t, g.Pool))
				if diffs = confronto.Diff("db", a, b); len(diffs) == 0 {
					break
				}
				time.Sleep(100 * time.Millisecond)
			}
			if len(diffs) > 0 {
				t.Errorf("%d differenze nel database (1.x → 2.0):\n%s", len(diffs), strings.Join(diffs, "\n"))
			}
		})
	}
}

func snapshot(t *testing.T, pool *pgxpool.Pool) any {
	t.Helper()
	m := confronto.Snapshot(t, pool, Tables)
	// Andata e ritorno in JSON: Snapshot restituisce map[string]any con
	// liste di valori già normalizzati.
	data, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	var out any
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// Exec esegue SQL di preparazione su entrambe le versioni (pool nil saltati).
func Exec(t *testing.T, sql string, pools ...*pgxpool.Pool) {
	t.Helper()
	for _, p := range pools {
		if p == nil {
			continue
		}
		if _, err := p.Exec(context.Background(), sql); err != nil {
			t.Fatalf("exec: %v", err)
		}
	}
}
