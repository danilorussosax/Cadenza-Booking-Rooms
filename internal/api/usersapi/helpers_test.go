package usersapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/usersapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/authstore"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/reqctx"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/testpg"
)

// jwtSecret è condiviso con la 1.x del confronto: gli stessi token valgono
// sulle due versioni.
const jwtSecret = "confronto-usersapi-segreto-lungo-almeno-32-caratteri"

const (
	frontendURL  = "https://aule.example.it/"
	userAgent    = "confronto-usersapi/1"
	testPassword = "Password1!"
)

// seedSQL sono i dati di partenza, uguali per la 1.x e per il Go. Tutti i
// timestamp sono fissi nel passato: nel confronto un istante successivo
// all'avvio del test è scritto dalla richiesta. $1 è l'hash bcrypt di
// testPassword.
//
//	1 admin (2FA)            7 docente con hard-bounce
//	2 studente con 3 pren.   8 studente cancellato (DEL001)
//	3 docente titolare       9 docente in attesa senza password, gruppi M365
//	4 docente in attesa     10 studente con corso cancellato
//	5 secondo admin (2FA)   11 admin in attesa (2FA)
//	6 studente OAuth         12 docente collaborazione 120 h
const seedSQL = `
INSERT INTO institutes (id, name, city, timezone, "initialSetupLinkTtlDays", "createdAt", "updatedAt")
VALUES (1, 'Conservatorio E2E', 'Roma', 'Europe/Rome', 14, '2026-01-15 10:00:00+00', '2026-01-15 10:00:00+00');

INSERT INTO courses (id, code, name, levels, "isActive", "createdAt", "updatedAt", "deletedAt")
VALUES (1, 'PIA', 'Pianoforte', NULL, true, '2026-01-15 10:00:00+00', '2026-01-15 10:00:00+00', NULL),
       (2, 'ARC', 'Arpa', '["biennio"]', true, '2026-01-15 10:00:00+00', '2026-01-15 10:00:00+00', NULL),
       (3, 'ZZZ', 'Corso eliminato', NULL, true, '2026-01-15 10:00:00+00', '2026-01-15 10:00:00+00', '2026-01-15 10:00:00+00');
SELECT setval('courses_id_seq', 10);

INSERT INTO buildings (id, "instituteId", name, "createdAt", "updatedAt")
VALUES (1, 1, 'Edificio A', '2026-01-15 10:00:00+00', '2026-01-15 10:00:00+00');
INSERT INTO rooms (id, "buildingId", name, floor, "createdAt", "updatedAt")
VALUES (1, 1, 'Aula 101', 'Piano terra', '2026-01-15 10:00:00+00', '2026-01-15 10:00:00+00');

INSERT INTO contract_types (id, "instituteId", code, label, "requiresIndividualHours", "isSystem", "isActive", "createdAt", "updatedAt", "deletedAt")
VALUES (1, 1, 'titolare', 'Titolare', false, true, true, '2026-01-15 10:00:00+00', '2026-01-15 10:00:00+00', NULL),
       (2, 1, 'collaborazione', 'Collaborazione', true, false, true, '2026-01-15 10:00:00+00', '2026-01-15 10:00:00+00', NULL),
       (3, 1, 'speciale', 'Speciale', false, false, false, '2026-01-15 10:00:00+00', '2026-01-15 10:00:00+00', NULL),
       (4, 1, 'vecchio', 'Vecchio', true, false, true, '2026-01-15 10:00:00+00', '2026-01-15 10:00:00+00', '2026-01-15 10:00:00+00');
SELECT setval('contract_types_id_seq', 10);

-- SMTP del database attivo: la 1.x prova l'invio sincrono (impossibile nel
-- confronto) e ripiega sulla coda con il replyTo delle impostazioni.
INSERT INTO mail_settings (id, "isEnabled", host, port, "replyTo", "createdAt", "updatedAt")
VALUES (1, true, '127.0.0.1', 1, 'segreteria@example.it', '2026-01-15 10:00:00+00', '2026-01-15 10:00:00+00');

INSERT INTO oauth_settings (id, "groupDocenti", "createdAt", "updatedAt")
VALUES (1, 'Docenti', '2026-01-15 10:00:00+00', '2026-01-15 10:00:00+00');

INSERT INTO users (id, email, "passwordHash", "firstName", "lastName", role, status, "isActive", "courseId",
                   matricola, "contractType", "monteOreAnnualHoursOverride", "twoFaEnabled", "m365Groups",
                   "googleId", "emailBouncedAt", "emailBouncedReason", "createdAt", "updatedAt", "deletedAt")
VALUES
 (1, 'admin@test.local', $1, 'Admin', 'E2E', 'admin', 'approved', true, NULL, NULL, NULL, NULL, true, '[]', NULL, NULL, NULL, '2026-01-15 10:00:00+00', '2026-01-15 10:00:00+00', NULL),
 (2, 'studente@test.local', $1, 'Stud', 'Ente', 'studente', 'approved', true, 1, 'STU001', NULL, NULL, false, '[]', NULL, NULL, NULL, '2026-01-15 10:00:00+00', '2026-01-15 10:00:00+00', NULL),
 (3, 'docente@test.local', $1, 'Doc', 'Approved', 'docente', 'approved', true, 1, NULL, 'titolare', NULL, false, '["Docenti"]', NULL, NULL, NULL, '2026-01-15 10:00:00+00', '2026-01-15 10:00:00+00', NULL),
 (4, 'pending@test.local', $1, 'Doc', 'Pending', 'docente', 'pending', true, NULL, NULL, NULL, NULL, false, '[]', NULL, NULL, NULL, '2026-01-15 10:00:00+00', '2026-01-15 10:00:00+00', NULL),
 (5, 'admin2@test.local', $1, 'Seconda', 'Amministratrice', 'admin', 'approved', true, NULL, NULL, NULL, NULL, true, '["Direzione"]', NULL, NULL, NULL, '2026-01-15 10:00:00+00', '2026-01-15 10:00:00+00', NULL),
 (6, 'oauth@test.local', NULL, 'Olga', 'Auth', 'studente', 'approved', true, 1, 'OA006', NULL, NULL, false, '["Studenti"," studenti "]', 'g-6', NULL, NULL, '2026-01-15 10:00:00+00', '2026-01-15 10:00:00+00', NULL),
 (7, 'rimbalzato@test.local', $1, 'Rita', 'Rimbalzo', 'docente', 'approved', true, 1, NULL, NULL, NULL, false, '[]', NULL, '2026-01-15 10:00:00+00', '550 mailbox unavailable', '2026-01-15 10:00:00+00', '2026-01-15 10:00:00+00', NULL),
 (8, 'cancellato@test.local', $1, 'Carlo', 'Cancellato', 'studente', 'approved', true, 1, 'DEL001', NULL, NULL, false, '[]', NULL, NULL, NULL, '2026-01-15 10:00:00+00', '2026-01-15 10:00:00+00', '2026-01-15 10:00:00+00'),
 (9, 'senzapw@test.local', NULL, 'Sara', 'Senzapw', 'docente', 'pending', true, NULL, NULL, NULL, NULL, false, '["Docenti","Direzione"]', NULL, NULL, NULL, '2026-01-15 10:00:00+00', '2026-01-15 10:00:00+00', NULL),
 (10, 'corsovecchio@test.local', $1, 'Vito', 'Vecchio', 'studente', 'approved', true, 3, 'VV010', NULL, NULL, false, '[]', NULL, NULL, NULL, '2026-01-15 10:00:00+00', '2026-01-15 10:00:00+00', NULL),
 (11, 'adminattesa@test.local', $1, 'Ada', 'Attesa', 'admin', 'pending', true, NULL, NULL, NULL, NULL, true, '[]', NULL, NULL, NULL, '2026-01-15 10:00:00+00', '2026-01-15 10:00:00+00', NULL),
 (12, 'collab@test.local', $1, 'Cora', 'Collab', 'docente', 'approved', true, 1, NULL, 'collaborazione', 120, false, '[]', NULL, NULL, NULL, '2026-01-15 10:00:00+00', '2026-01-15 10:00:00+00', NULL);
SELECT setval('users_id_seq', 20);

INSERT INTO bookings (id, "userId", "roomId", "startTime", "endTime", type, status, "createdAt", "updatedAt", "deletedAt")
VALUES (1, 2, 1, '2026-02-01 09:00:00+00', '2026-02-01 10:00:00+00', 'studio_individuale', 'confirmed', '2026-01-15 10:00:00+00', '2026-01-15 10:00:00+00', NULL),
       (2, 2, 1, '2027-02-02 09:00:00+00', '2027-02-02 10:00:00+00', 'studio_individuale', 'confirmed', '2026-01-15 10:00:00+00', '2026-01-15 10:00:00+00', NULL),
       (3, 2, 1, '2027-02-03 09:00:00+00', '2027-02-03 10:00:00+00', 'studio_individuale', 'cancelled', '2026-01-15 10:00:00+00', '2026-01-15 10:00:00+00', '2026-01-15 10:00:00+00'),
       (4, 3, 1, '2027-02-04 09:00:00+00', '2027-02-04 10:00:00+00', 'lezione', 'confirmed', '2026-01-15 10:00:00+00', '2026-01-15 10:00:00+00', NULL);
SELECT setval('bookings_id_seq', 10);

INSERT INTO monte_ore_proposals (id, "userId", "academicYear", "validFrom", "validTo", status, "createdAt", "updatedAt")
VALUES (1, 3, '2026/2027', '2026-11-01', '2027-10-31', 'submitted', '2026-01-15 10:00:00+00', '2026-01-15 10:00:00+00'),
       (2, 3, '2025/2026', '2025-11-01', '2026-10-31', 'draft', '2026-01-15 10:00:00+00', '2026-01-15 10:00:00+00'),
       (3, 12, '2026/2027', '2026-11-01', '2027-10-31', 'approved', '2026-01-15 10:00:00+00', '2026-01-15 10:00:00+00');
SELECT setval('monte_ore_proposals_id_seq', 10);

INSERT INTO password_reset_tokens (id, "userId", "tokenHash", "expiresAt", purpose, "createdAt")
VALUES (1, 6, 'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa', '2030-01-01 00:00:00+00', 'initial_setup', '2026-01-15 10:00:00+00'),
       (2, 6, 'bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb', '2030-01-01 00:00:00+00', 'reset', '2026-01-15 10:00:00+00');
SELECT setval('password_reset_tokens_id_seq', 10);
`

// seedUsers sono gli utenti con cui il test firma i token.
var seedUsers = map[string]auth.User{
	"admin":       {ID: 1, Email: "admin@test.local", Role: auth.RoleAdmin},
	"studente":    {ID: 2, Email: "studente@test.local", Role: auth.RoleStudente},
	"docente":     {ID: 3, Email: "docente@test.local", Role: auth.RoleDocente},
	"adminattesa": {ID: 11, Email: "adminattesa@test.local", Role: auth.RoleAdmin},
	"admin2":      {ID: 5, Email: "admin2@test.local", Role: auth.RoleAdmin},
}

// newSeededDB crea un database del tenant con lo schema e seedSQL.
func newSeededDB(t *testing.T, hash string) *pgxpool.Pool {
	t.Helper()
	pool := testpg.TenantDB(t) // salta il test senza CADENZA_TEST_DATABASE_URL
	// Più istruzioni non ammettono parametri: l'hash (solo [$./A-Za-z0-9])
	// va nel testo.
	if _, err := pool.Exec(context.Background(), strings.ReplaceAll(seedSQL, "$1", "'"+hash+"'")); err != nil {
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

// goServer è il server httptest con le rotte del pacchetto e
// l'autenticazione vera del core (token, tokenVersion, ruoli).
type goServer struct {
	srv    *httptest.Server
	auth   *auth.Service
	pool   *pgxpool.Pool
	photos []string
}

func newGoServer(t *testing.T, pool *pgxpool.Pool) *goServer {
	t.Helper()
	svc, err := auth.New(auth.Config{Secret: []byte(jwtSecret), TwoFAGraceDays: auth.DefaultTwoFAGraceDays})
	if err != nil {
		t.Fatal(err)
	}
	rome, err := time.LoadLocation("Europe/Rome")
	if err != nil {
		t.Fatal(err)
	}
	g := &goServer{auth: svc, pool: pool}
	mux := http.NewServeMux()
	usersapi.Register(mux, usersapi.Deps{
		Authenticate: svc.Authenticate(authstore.Store{}),
		BcryptCost:   4,
		FrontendURL:  frontendURL,
		Location:     rome,
		RemoveProfilePhoto: func(_ context.Context, url string) error {
			g.photos = append(g.photos, url)
			return nil
		},
	})
	handler := apierror.JSONFallback(mux)
	g.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := pool.Acquire(r.Context())
		if err != nil {
			apierror.Write(w, err)
			return
		}
		defer conn.Release()
		handler.ServeHTTP(w, r.WithContext(reqctx.WithTenantDB(r.Context(), conn)))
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

// upload è un file da mandare in multipart/form-data.
type upload struct {
	field, name, contentType string
	data                     []byte
}

// doRequest manda una richiesta a base: body è JSON (any), un upload
// (multipart) o nil.
func doRequest(t *testing.T, client *http.Client, base, method, path, token string, body any) response {
	t.Helper()
	var rd io.Reader
	contentType := ""
	switch b := body.(type) {
	case nil:
	case upload:
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		h := make(textproto.MIMEHeader)
		h.Set("Content-Disposition", fmt.Sprintf(`form-data; name="%s"; filename="%s"`, b.field, b.name))
		h.Set("Content-Type", b.contentType)
		part, err := mw.CreatePart(h)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = part.Write(b.data)
		_ = mw.Close()
		rd, contentType = &buf, mw.FormDataContentType()
	case rawBody:
		rd, contentType = strings.NewReader(b.data), b.contentType
	default:
		data, err := json.Marshal(body)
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

// rawBody è un corpo già serializzato con il suo Content-Type.
type rawBody struct {
	contentType, data string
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
	switch d := tok.(type) {
	case json.Delim:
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
	if len(s) > 300 {
		s = s[:300] + "…"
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
	bcryptRE   = regexp.MustCompile(`^\$2[aby]\$\d\d\$[./A-Za-z0-9]{53}$`)
	resetURLRE = regexp.MustCompile(`/reset-password/[0-9a-f]{64}`)
	dateTimeRE = regexp.MustCompile(`\d{2}/\d{2}/\d{4} \d{2}:\d{2}`)
	uuidRE     = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	sha256RE   = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// normalizer sostituisce gli istanti scritti durante il test (dopo start)
// con "<adesso+Ng>" (N = giorni dopo l'avvio), gli hash bcrypt, i token dei
// link e le date-ora delle mail.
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
	if bcryptRE.MatchString(s) {
		return "<bcrypt>"
	}
	if uuidRE.MatchString(s) {
		return "<uuid>"
	}
	if sha256RE.MatchString(s) {
		return "<sha256>"
	}
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05.999999-07:00", "2006-01-02T15:04:05.999999Z07:00"} {
		if ts, err := time.Parse(layout, s); err == nil {
			if d := ts.Sub(n.start); d >= -5*time.Second {
				return fmt.Sprintf("<adesso+%dg>", int((d+12*time.Hour)/(24*time.Hour)))
			}
			return s
		}
	}
	if strings.Contains(s, "/reset-password/") || dateTimeRE.MatchString(s) {
		s = resetURLRE.ReplaceAllString(s, "/reset-password/<token>")
		s = dateTimeRE.ReplaceAllString(s, "<gg/mm/aaaa hh:mm>")
	}
	return s
}

// ---------------------------------------------------------------------------
// Stato del database
// ---------------------------------------------------------------------------

// dumpTables sono le tabelle che le rotte toccano, con l'ordine delle righe.
var dumpTables = []struct{ name, order string }{
	{"users", "id"},
	{"bookings", "id"},
	{"monte_ore_proposals", "id"},
	{"password_reset_tokens", "id"},
	{"mail_outbox", `"to", subject, "createdAt"`},
}

// dumpDB legge le tabelle come JSON (row_to_json), già normalizzate. Le
// righe di mail_outbox perdono l'id (UUID casuale) e sono ordinate per
// destinatario e corpo.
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
		if tb.name == "mail_outbox" {
			sort.SliceStable(list, func(i, j int) bool { return show(list[i]) < show(list[j]) })
		}
		out[tb.name] = list
	}
	return out
}
