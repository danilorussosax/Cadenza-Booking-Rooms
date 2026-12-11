package loansapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit/confronto"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/loanconfigapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/loansapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/authstore"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/loan"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/reqctx"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/testpg"
)

// utenti sono gli utenti del seed (seedSQL) con cui si firmano i token.
var utenti = map[string]int64{"admin": 1, "studente": 2, "docente": 3, "pending": 4, "docente2": 5, "muto": 6}

// goServer è la 2.0 sotto test: le rotte dei due pacchetti, il nucleo
// vero (mail comprese) e l'autenticazione del core, con una connessione del
// pool per richiesta come il core.
type goServer struct {
	srv   *httptest.Server
	pool  *pgxpool.Pool
	auth  *auth.Service
	loans *loan.Service
}

func newAuth(t *testing.T) *auth.Service {
	t.Helper()
	svc, err := auth.New(auth.Config{Secret: []byte(confronto.JWTSecret), TwoFAGraceDays: auth.DefaultTwoFAGraceDays})
	if err != nil {
		t.Fatal(err)
	}
	return svc
}

// newSeededDB crea un database del tenant con lo schema e il seed (salta
// il test senza CADENZA_TEST_DATABASE_URL).
func newSeededDB(t *testing.T, seed string) *pgxpool.Pool {
	t.Helper()
	pool := testpg.TenantDB(t)
	if _, err := pool.Exec(context.Background(), seed); err != nil {
		t.Fatalf("seed: %v", err)
	}
	return pool
}

func newGoServer(t *testing.T, pool *pgxpool.Pool, deps func(*loansapi.Deps)) *goServer {
	t.Helper()
	g := &goServer{pool: pool, auth: newAuth(t)}
	g.loans = loan.New(loan.Config{Notifier: &loan.Mailer{Location: rome}, Location: rome})
	mux := http.NewServeMux()
	authn := g.auth.Authenticate(authstore.Store{})
	d := loansapi.Deps{Authenticate: authn, Loans: g.loans}
	if deps != nil {
		deps(&d)
	}
	loansapi.Register(mux, d)
	loanconfigapi.Register(mux, loanconfigapi.Deps{Authenticate: authn})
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

// token firma il token di sessione di un utente del seed ("" = anonimo).
func token(t *testing.T, svc *auth.Service, who string) string {
	t.Helper()
	if who == "" {
		return ""
	}
	id, ok := utenti[who]
	if !ok {
		t.Fatalf("utente %q sconosciuto", who)
	}
	tok, err := svc.Sign(auth.User{ID: id})
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

func (g *goServer) do(t *testing.T, method, path, who string, body any) confronto.Response {
	t.Helper()
	return confronto.DoRequest(t, g.srv.Client(), g.srv.URL, method, path, token(t, g.auth, who), body)
}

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

func count(t *testing.T, pool *pgxpool.Pool, query string, args ...any) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(), query, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// ---------------------------------------------------------------------------
// Confronto per contenuto
// ---------------------------------------------------------------------------

// Soglie degli id del seed: gli id oltre sono generati dalle sequenze e si
// confrontano per contenuto (un INSERT fallito consuma un numero nella 1.x
// e non nella 2.0, che rifiuta prima).
const (
	seedMaxInstrument = 20
	seedMaxLoan       = 100
	seedMaxQuota      = 20
)

// refs dà una firma stabile agli strumenti, ai prestiti e alle quote creati
// durante il test.
type refs struct {
	instruments, loans, quotas map[string]string
}

func loadRefs(t *testing.T, pool *pgxpool.Pool) refs {
	t.Helper()
	r := refs{instruments: map[string]string{}, loans: map[string]string{}, quotas: map[string]string{}}
	scan := func(query string, m map[string]string, label func(id int64, sig string) string) {
		rows, err := pool.Query(context.Background(), query)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		for rows.Next() {
			var id int64
			var sig string
			if err := rows.Scan(&id, &sig); err != nil {
				t.Fatal(err)
			}
			m[strconv.FormatInt(id, 10)] = label(id, sig)
		}
	}
	scan(fmt.Sprintf(`SELECT id, coalesce(code, '') || '|' || name FROM instruments WHERE id > %d`, seedMaxInstrument), r.instruments,
		func(_ int64, sig string) string { return "<strumento " + sig + ">" })
	scan(fmt.Sprintf(`SELECT l.id, l."instrumentId" || '|' || l."userId" || '|' || l."fromDate" || '|' || l."toDate" FROM instrument_loans l WHERE l.id > %d`, seedMaxLoan), r.loans,
		func(_ int64, sig string) string { return "<prestito " + sig + ">" })
	scan(fmt.Sprintf(`SELECT id, role || '|' || "scopeKind" || '|' || "scopeValue" FROM instrument_loan_quotas WHERE id > %d`, seedMaxQuota), r.quotas,
		func(_ int64, sig string) string { return "<quota " + sig + ">" })
	return r
}

var loanKeyRE = regexp.MustCompile(`loan:(\d+):`)

// remap sostituisce gli id generati con la firma del contenuto.
func (r refs) remap(v any) any {
	ref := func(m map[string]string, x any) any {
		if f, ok := x.(float64); ok {
			if s, ok := m[strconv.FormatFloat(f, 'f', -1, 64)]; ok {
				return s
			}
		}
		return x
	}
	switch x := v.(type) {
	case map[string]any:
		_, isInstrument := x["isLoanable"]
		_, isLoan := x["fromDate"]
		_, isQuota := x["maxConcurrent"]
		for k, val := range x {
			switch {
			case k == "id" && isInstrument:
				x[k] = ref(r.instruments, val)
			case k == "id" && isLoan:
				x[k] = ref(r.loans, val)
			case k == "id" && isQuota:
				x[k] = ref(r.quotas, val)
			case k == "instrumentId":
				x[k] = ref(r.instruments, val)
			case k == "idempotencyKey":
				if s, ok := val.(string); ok {
					x[k] = loanKeyRE.ReplaceAllStringFunc(s, func(m string) string {
						id := loanKeyRE.FindStringSubmatch(m)[1]
						if sig, ok := r.loans[id]; ok {
							return "loan:" + sig + ":"
						}
						return m
					})
				}
			default:
				x[k] = r.remap(val)
			}
		}
	case []any:
		for i := range x {
			x[i] = r.remap(x[i])
		}
	}
	return v
}

// tabelle sono le tabelle che le rotte toccano: una riga jsonb per record.
var tabelle = []confronto.Table{
	{Name: "instruments", Query: `SELECT to_jsonb(t) FROM instruments t ORDER BY id`},
	{Name: "instrument_loans", Query: `SELECT to_jsonb(t) FROM instrument_loans t ORDER BY id`},
	{Name: "instrument_loan_quotas", Query: `SELECT to_jsonb(t) FROM instrument_loan_quotas t ORDER BY id`},
	{Name: "instrument_loan_rules", Query: `SELECT to_jsonb(t) FROM instrument_loan_rules t ORDER BY family`},
	{Name: "mail_outbox", Query: `SELECT to_jsonb(t) - 'id' FROM mail_outbox t`},
}

// snapshot legge le tabelle con gli id generati rimappati e le righe nuove
// (e le mail) ordinate per contenuto.
func snapshot(t *testing.T, pool *pgxpool.Pool) map[string]any {
	t.Helper()
	r := loadRefs(t, pool)
	snap := confronto.Snapshot(t, pool, tabelle)
	for name, v := range snap {
		list, _ := v.([]any)
		for i := range list {
			list[i] = r.remap(list[i])
		}
		sort.SliceStable(list, func(i, j int) bool {
			a, b := sortKey(list[i]), sortKey(list[j])
			return a < b
		})
		snap[name] = list
	}
	return snap
}

// sortKey: le righe del seed per id, poi le nuove per contenuto.
func sortKey(v any) string {
	if m, ok := v.(map[string]any); ok {
		if f, ok := m["id"].(float64); ok {
			return fmt.Sprintf("0|%012.0f", f)
		}
	}
	b, _ := json.Marshal(v)
	return "1|" + string(b)
}

// ---------------------------------------------------------------------------
// Esecuzione dei casi
// ---------------------------------------------------------------------------

// caso è una richiesta da mandare alle due versioni. Method "SQL" esegue
// Path sui due database. In Path, {nuovo} è l'id dell'ultimo prestito
// creato (201) da quella versione.
type caso struct {
	name, method, path, who string
	body                    any
}

// voluta è una differenza voluta: si controlla solo lo stato della 2.0
// (oltre al database).
type voluta struct {
	reason   string
	goStatus int
}

type versione struct {
	name   string
	client *http.Client
	base   string
	pool   *pgxpool.Pool
	nuovo  string
}

func (v *versione) do(t *testing.T, svc *auth.Service, c caso) confronto.Response {
	t.Helper()
	path := strings.ReplaceAll(c.path, "{nuovo}", v.nuovo)
	res := confronto.DoRequest(t, v.client, v.base, c.method, path, token(t, svc, c.who), c.body)
	if res.Status == http.StatusCreated && strings.HasPrefix(path, "/api/loans") {
		var out struct {
			Loan struct {
				ID int64 `json:"id"`
			} `json:"loan"`
		}
		if json.Unmarshal(res.Body, &out) == nil && out.Loan.ID > 0 {
			v.nuovo = strconv.FormatInt(out.Loan.ID, 10)
		}
	}
	return res
}

// mailCount è il numero di righe di mail_outbox.
func mailCount(t *testing.T, pool *pgxpool.Pool) int {
	return count(t, pool, `SELECT count(*)::int FROM mail_outbox`)
}

// waitMail aspetta che la 1.x abbia accodato le mail della richiesta: le
// accoda dopo la risposta (notify senza await).
func waitMail(t *testing.T, pool *pgxpool.Pool, want int) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for mailCount(t, pool) < want && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	time.Sleep(30 * time.Millisecond) // eventuali mail in più
}

var headersConfrontati = []string{"X-Total-Count", "X-Limit", "X-Offset", "Access-Control-Expose-Headers", "Content-Disposition"}

func run(t *testing.T, svc *auth.Service, node, goV *versione, casi []caso, volute map[string]voluta) {
	t.Helper()
	for _, c := range casi {
		t.Run(c.name, func(t *testing.T) {
			if c.method == "SQL" {
				for _, v := range []*versione{node, goV} {
					if _, err := v.pool.Exec(context.Background(), c.path); err != nil {
						t.Fatalf("%s: %v", v.name, err)
					}
				}
				return
			}
			want := node.do(t, svc, c)
			got := goV.do(t, svc, c)
			waitMail(t, node.pool, mailCount(t, goV.pool))
			if v, ok := volute[c.name]; ok {
				t.Logf("differenza voluta: %s (1.x %d %s)", v.reason, want.Status, clip(want.Body))
				if got.Status != v.goStatus {
					t.Errorf("stato 2.0 %d, atteso %d\n%s", got.Status, v.goStatus, got.Body)
				}
			} else {
				compareResponse(t, node, goV, want, got)
			}
			wantDB, gotDB := snapshot(t, node.pool), snapshot(t, goV.pool)
			if diffs := confronto.Diff("db", wantDB, gotDB); len(diffs) > 0 {
				t.Errorf("%d differenze nel database (1.x → 2.0):\n%s", len(diffs), strings.Join(diffs, "\n"))
			}
		})
	}
}

func compareResponse(t *testing.T, node, goV *versione, want, got confronto.Response) {
	t.Helper()
	if got.Status != want.Status {
		t.Fatalf("stato: 1.x %d, 2.0 %d\n1.x %s\n2.0 %s", want.Status, got.Status, clip(want.Body), got.Body)
	}
	wantCT, gotCT := mediaType(want.Header), mediaType(got.Header)
	if wantCT != gotCT {
		t.Errorf("Content-Type: 1.x %q, 2.0 %q", wantCT, gotCT)
	}
	for _, h := range headersConfrontati {
		if a, b := want.Header.Get(h), got.Header.Get(h); a != b {
			t.Errorf("header %s: 1.x %q, 2.0 %q", h, a, b)
		}
	}
	switch {
	case wantCT == "application/pdf":
		if !bytes.HasPrefix(got.Body, []byte("%PDF-")) {
			t.Errorf("la 2.0 non restituisce un PDF: %q", clip(got.Body))
		}
	case wantCT == "text/csv":
		if !bytes.Equal(want.Body, got.Body) {
			t.Errorf("CSV diverso:\n1.x %q\n2.0 %q", want.Body, got.Body)
		}
	case want.Status >= 500 && !isRouteError(want.Body):
		// errore inatteso della 1.x (con stack): conta lo stato
	default:
		a := node.remapBody(t, want.Body)
		b := goV.remapBody(t, got.Body)
		if diffs := confronto.Diff("", a, b); len(diffs) > 0 {
			t.Errorf("%d differenze nel corpo (1.x → 2.0):\n%s\n1.x %s\n2.0 %s", len(diffs), strings.Join(diffs, "\n"), clip(want.Body), clip(got.Body))
		}
	}
}

func (v *versione) remapBody(t *testing.T, body []byte) any {
	t.Helper()
	return loadRefs(t, v.pool).remap(confronto.NormalizeBody(t, v.name, body))
}

func isRouteError(body []byte) bool {
	var m map[string]any
	if json.Unmarshal(body, &m) != nil {
		return false
	}
	_, hasStack := m["stack"]
	return !hasStack
}

func mediaType(h http.Header) string {
	ct, _, _ := strings.Cut(h.Get("Content-Type"), ";")
	return strings.TrimSpace(ct)
}

func clip(b []byte) string {
	if len(b) > 400 {
		return string(b[:400]) + "…"
	}
	return string(b)
}
