package monteoreapi_test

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
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/monteoreapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/structureapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/authstore"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/monteore"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/reqctx"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/testpg"
)

// jwtSecret è condiviso con la 1.x del confronto: gli stessi token valgono
// sulle due versioni.
const jwtSecret = "confronto-monteoreapi-segreto-lungo-almeno-32-caratteri"

var rome = func() *time.Location {
	l, err := time.LoadLocation("Europe/Rome")
	if err != nil {
		panic(err)
	}
	return l
}()

// calendario sono le date del seed, calcolate dall'ora reale: la 1.x usa
// l'orologio di sistema (anno corrente, finestra di invio, date trascorse),
// quindi le lezioni stanno tutte nel futuro e la finestra comprende oggi.
type calendario struct {
	Cur, Next, Arch, NoSettings string // anni accademici
	// Inizio (lunedì) e fine (sabato della sesta settimana) delle lezioni
	// dell'anno corrente.
	Start, End time.Time
	// Ponte (mercoledì della seconda settimana, sospensione parziale) e
	// settimana bianca (quarta settimana).
	Ponte, BiancaFrom, BiancaTo time.Time
}

func newCalendario() calendario {
	now := time.Now().In(rome)
	y := now.Year()
	if now.Month() < time.November {
		y--
	}
	ay := func(a int) string { return fmt.Sprintf("%d/%d", a, a+1) }
	d := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC).AddDate(0, 0, 7)
	for d.Weekday() != time.Monday {
		d = d.AddDate(0, 0, 1)
	}
	return calendario{
		Cur: ay(y), Next: ay(y + 1), Arch: ay(y + 2), NoSettings: ay(y + 4),
		Start: d, End: d.AddDate(0, 0, 40),
		Ponte: d.AddDate(0, 0, 9), BiancaFrom: d.AddDate(0, 0, 21), BiancaTo: d.AddDate(0, 0, 26),
	}
}

func ds(t time.Time) string { return t.Format("2006-01-02") }

// seedSQL sono i dati di partenza, uguali per la 1.x e per il Go:
//
//	1 admin (2FA)               6 admin in attesa (2FA)
//	2 studente                  7 docente con piano da approvare
//	3 docente                   8 docente collaborazione senza ore
//	4 docente in attesa         9 docente con deroga d'invio
//	5 docente rifiutato
//
// Anni: corrente pubblicato e attivato per i docenti (finestra aperta,
// sospensioni), prossimo in bozza, uno archiviato.
func seedSQL(c calendario) string {
	today := time.Now().In(rome)
	r := strings.NewReplacer(
		"{CUR}", c.Cur, "{NEXT}", c.Next, "{ARCH}", c.Arch,
		"{CUR_Y}", c.Cur[:4], "{CUR_Y1}", c.Cur[5:], "{NEXT_Y}", c.Next[:4], "{NEXT_Y1}", c.Next[5:],
		"{ARCH_Y}", c.Arch[:4], "{ARCH_Y1}", c.Arch[5:],
		"{START}", ds(c.Start), "{END}", ds(c.End), "{PONTE}", ds(c.Ponte),
		"{BIANCA_FROM}", ds(c.BiancaFrom), "{BIANCA_TO}", ds(c.BiancaTo),
		"{WIN_FROM}", ds(today.AddDate(0, 0, -10)), "{WIN_TO}", ds(today.AddDate(0, 0, 30)),
		"{GRANT}", ds(today.AddDate(0, 0, 60)),
	)
	return r.Replace(`
INSERT INTO institutes (id, name, city, timezone, "moduleMonteOreEnabled", "createdAt", "updatedAt")
VALUES (1, 'Conservatorio E2E', 'Roma', 'Europe/Rome', true, '2026-01-15 10:00:00+00', '2026-01-15 10:00:00+00');

INSERT INTO buildings (id, "instituteId", name, "createdAt", "updatedAt")
VALUES (1, 1, 'Edificio A', '2026-01-15 10:00:00+00', '2026-01-15 10:00:00+00');
INSERT INTO rooms (id, "buildingId", name, floor, capacity, type, "allowedRoles", "isBookable", "createdAt", "updatedAt", "deletedAt")
VALUES (1, 1, 'Aula 1', 'Piano terra', 10, 'classe', '["admin","docente","studente"]', true, '2026-01-15 10:00:00+00', '2026-01-15 10:00:00+00', NULL),
       (2, 1, 'Aula 2', 'Piano terra', 10, 'classe', '["admin","docente"]', true, '2026-01-15 10:00:00+00', '2026-01-15 10:00:00+00', NULL),
       (3, 1, 'Aula cancellata', 'Primo piano', 4, 'studio', '["admin","docente"]', true, '2026-01-15 10:00:00+00', '2026-01-15 10:00:00+00', '2026-01-15 10:00:00+00');
SELECT setval('rooms_id_seq', 10);

INSERT INTO users (id, email, "passwordHash", "firstName", "lastName", role, status, "isActive", "contractType",
                   "monteOreAnnualHoursOverride", "monteOreSubmissionAllowedUntil", "twoFaEnabled", "createdAt", "updatedAt")
VALUES
 (1, 'admin@test.local', NULL, 'Ada', 'Admin', 'admin', 'approved', true, NULL, NULL, NULL, true, '2026-01-15 10:00:00+00', '2026-01-15 10:00:00+00'),
 (2, 'studente@test.local', NULL, 'Sara', 'Studente', 'studente', 'approved', true, NULL, NULL, NULL, false, '2026-01-15 10:00:00+00', '2026-01-15 10:00:00+00'),
 (3, 'docente@test.local', NULL, 'Bruno', 'Docente', 'docente', 'approved', true, NULL, NULL, NULL, false, '2026-01-15 10:00:00+00', '2026-01-15 10:00:00+00'),
 (4, 'pending@test.local', NULL, 'Pia', 'Attesa', 'docente', 'pending', true, NULL, NULL, NULL, false, '2026-01-15 10:00:00+00', '2026-01-15 10:00:00+00'),
 (5, 'rifiutato@test.local', NULL, 'Rino', 'Rifiutato', 'docente', 'rejected', true, NULL, NULL, NULL, false, '2026-01-15 10:00:00+00', '2026-01-15 10:00:00+00'),
 (6, 'adminattesa@test.local', NULL, 'Ugo', 'Attesa', 'admin', 'pending', true, NULL, NULL, NULL, true, '2026-01-15 10:00:00+00', '2026-01-15 10:00:00+00'),
 (7, 'vera@test.local', NULL, 'Vera', 'Variazioni', 'docente', 'approved', true, NULL, NULL, NULL, false, '2026-01-15 10:00:00+00', '2026-01-15 10:00:00+00'),
 (8, 'collab@test.local', NULL, 'Cora', 'Collab', 'docente', 'approved', true, 'collaborazione', NULL, NULL, false, '2026-01-15 10:00:00+00', '2026-01-15 10:00:00+00'),
 (9, 'deroga@test.local', NULL, 'Dino', 'Deroga', 'docente', 'approved', true, NULL, 12, '{GRANT}', false, '2026-01-15 10:00:00+00', '2026-01-15 10:00:00+00');
SELECT setval('users_id_seq', 20);

INSERT INTO monte_ore_settings (id, "instituteId", "academicYear", status, "academicYearStart", "academicYearEnd",
  "lessonsStartDate", "lessonsEndDate", "submissionWindowStart", "submissionWindowEnd", "minRequiredHours",
  "maxAmendmentsPerYear", "isActiveForTeachers", "maxHoursPerDay", "dailyBreakAfterHours", "dailyBreakMinutes",
  "createdAt", "updatedAt")
VALUES
 (1, 1, '{CUR}', 'published', '{CUR_Y}-11-01', '{CUR_Y1}-10-31', '{START}', '{END}', '{WIN_FROM}', '{WIN_TO}', 2, 3, true, 6, 4, 30,
  '2026-01-15 10:00:00+00', '2026-01-15 10:00:00+00'),
 (2, 1, '{NEXT}', 'draft', '{NEXT_Y}-11-01', '{NEXT_Y1}-10-31', '{NEXT_Y}-11-06', '{NEXT_Y1}-05-30', '{NEXT_Y}-09-01', '{NEXT_Y}-10-31', 324, 3, false, NULL, NULL, NULL,
  '2026-01-15 10:00:00+00', '2026-01-15 10:00:00+00'),
 (3, 1, '{ARCH}', 'archived', '{ARCH_Y}-11-01', '{ARCH_Y1}-10-31', '{ARCH_Y}-11-06', '{ARCH_Y1}-05-30', '{ARCH_Y}-09-01', '{ARCH_Y}-10-31', 324, 3, false, NULL, NULL, NULL,
  '2026-01-15 10:00:00+00', '2026-01-15 10:00:00+00');
SELECT setval('monte_ore_settings_id_seq', 10);

INSERT INTO monte_ore_suspensions (id, "instituteId", "academicYear", name, "dateFrom", "dateTo", kind, category, "createdAt", "updatedAt")
VALUES (1, 1, '{CUR}', 'Ponte', '{PONTE}', '{PONTE}', 'partial', 'holiday', '2026-01-15 10:00:00+00', '2026-01-15 10:00:00+00'),
       (2, 1, '{CUR}', 'Settimana bianca', '{BIANCA_FROM}', '{BIANCA_TO}', 'full_week', 'holiday', '2026-01-15 10:00:00+00', '2026-01-15 10:00:00+00');
SELECT setval('monte_ore_suspensions_id_seq', 10);

INSERT INTO mail_outbox (id, kind, "to", subject, "bodyHtml", status, "idempotencyKey", "nextAttemptAt", "createdAt", "updatedAt")
VALUES ('00000000-0000-4000-8000-000000000001', 'monte_ore_decision', 'vera@test.local', 'Decisione', '<p>ok</p>', 'sent',
        'monte-ore:1:decision', '2026-01-15 10:00:00+00', '2026-01-15 10:00:00+00', '2026-01-15 10:00:00+00');
`)
}

// seedUsers sono gli utenti con cui il test firma i token.
var seedUsers = map[string]auth.User{
	"admin":       {ID: 1, Email: "admin@test.local", Role: auth.RoleAdmin},
	"studente":    {ID: 2, Email: "studente@test.local", Role: auth.RoleStudente},
	"docente":     {ID: 3, Email: "docente@test.local", Role: auth.RoleDocente},
	"pending":     {ID: 4, Email: "pending@test.local", Role: auth.RoleDocente},
	"rifiutato":   {ID: 5, Email: "rifiutato@test.local", Role: auth.RoleDocente},
	"adminattesa": {ID: 6, Email: "adminattesa@test.local", Role: auth.RoleAdmin},
	"vera":        {ID: 7, Email: "vera@test.local", Role: auth.RoleDocente},
	"collab":      {ID: 8, Email: "collab@test.local", Role: auth.RoleDocente},
	"deroga":      {ID: 9, Email: "deroga@test.local", Role: auth.RoleDocente},
}

// newSeededDB crea un database del tenant con lo schema e il seed.
func newSeededDB(t *testing.T, c calendario) *pgxpool.Pool {
	t.Helper()
	pool := testpg.TenantDB(t) // salta il test senza CADENZA_TEST_DATABASE_URL
	if _, err := pool.Exec(context.Background(), seedSQL(c)); err != nil {
		t.Fatalf("seed: %v", err)
	}
	return pool
}

// goServer è il server httptest con le rotte del pacchetto (e quelle di
// struttura, per spegnere e riaccendere il modulo) e l'autenticazione vera
// del core.
type goServer struct {
	srv  *httptest.Server
	auth *auth.Service
	pool *pgxpool.Pool
}

func newGoServer(t *testing.T, pool *pgxpool.Pool) *goServer {
	t.Helper()
	svc, err := auth.New(auth.Config{Secret: []byte(jwtSecret), TwoFAGraceDays: auth.DefaultTwoFAGraceDays})
	if err != nil {
		t.Fatal(err)
	}
	g := &goServer{auth: svc, pool: pool}
	mux := http.NewServeMux()
	monteoreapi.Register(mux, monteoreapi.Deps{
		Authenticate: svc.Authenticate(authstore.Store{}),
		Service:      monteore.New(monteore.Config{}),
	})
	structureapi.Register(mux, structureapi.Deps{Authenticate: svc.Authenticate(authstore.Store{})})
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

func (g *goServer) do(t *testing.T, method, path, who string, body any) response {
	t.Helper()
	return doRequest(t, g.srv.Client(), g.srv.URL, method, path, g.token(t, who), body)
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

// doRequest manda una richiesta a base con body JSON (nil = nessun corpo).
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
	req.Header.Set("User-Agent", "confronto-monteoreapi/1")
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

// ---------------------------------------------------------------------------
// JSON con l'ordine delle chiavi
// ---------------------------------------------------------------------------

// object è un oggetto JSON che ricorda l'ordine delle chiavi.
type object struct {
	keys []string
	vals map[string]any
}

// decodeOrdered decodifica un JSON conservando l'ordine delle chiavi degli
// oggetti (*object); i numeri restano json.Number.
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
				o.keys = append(o.keys, k)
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

// diffJSON elenca le differenze fra a (1.x) e b (2.0), ordine delle chiavi
// compreso.
func diffJSON(path string, a, b any) []string {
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
			out = append(out, diffJSON(path+"."+k, x.vals[k], y.vals[k])...)
		}
		for _, k := range y.keys {
			if _, ok := x.vals[k]; !ok {
				out = append(out, fmt.Sprintf("%s.%s: in più nella 2.0 (%s)", path, k, show(y.vals[k])))
			}
		}
		if len(out) == 0 && !slices.Equal(x.keys, y.keys) {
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
			out = append(out, diffJSON(fmt.Sprintf("%s[%d]", path, i), x[i], y[i])...)
		}
		return out
	}
	if fmt.Sprint(a) != fmt.Sprint(b) || fmt.Sprintf("%T", a) != fmt.Sprintf("%T", b) {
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

// plain converte *object in map per la stampa.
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
	uuidRE       = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	requestKeyRE = regexp.MustCompile(`^(\d+):[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
)

// normalizer sostituisce gli istanti scritti durante il test (dopo start)
// con "<adesso>", gli UUID e le chiavi di idempotenza generate.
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

func (n normalizer) str(s string) string {
	if uuidRE.MatchString(s) {
		return "<uuid>"
	}
	if m := requestKeyRE.FindStringSubmatch(s); m != nil {
		return m[1] + ":<uuid>"
	}
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05.999999-07:00", "2006-01-02T15:04:05.999999Z07:00"} {
		if ts, err := time.Parse(layout, s); err == nil {
			if ts.Sub(n.start) >= -5*time.Second {
				return "<adesso>"
			}
			return s
		}
	}
	return s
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
	{"institutes", "id"},
}

// dumpDB legge le tabelle come JSON (row_to_json), già normalizzate.
func dumpDB(t *testing.T, pool *pgxpool.Pool, n normalizer) map[string][]any {
	t.Helper()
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
			list = append(list, n.value(v))
		}
		rows.Close()
		out[tb.name] = list
	}
	return out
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
			out = append(out, diffJSON(fmt.Sprintf("%s[%d]", tb.name, i), x[i], y[i])...)
		}
	}
	return out
}

// queryInt legge un intero dal database (id di slot e pattern per i casi).
func queryInt(t *testing.T, pool *pgxpool.Pool, sql string, args ...any) int64 {
	t.Helper()
	var v int64
	if err := pool.QueryRow(context.Background(), sql, args...).Scan(&v); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return v
}
