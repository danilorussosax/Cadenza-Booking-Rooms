// Package confronto è l'attrezzatura dei test TestIntegrazioneConfronto1x*
// dei pacchetti delle API di configurazione (rulesapi, quotasapi,
// mailadminapi, typesapi). Due database tenant PostgreSQL con lo schema
// della 1.x e lo stesso seed: uno servito dall'app Express vera
// (testdata/server1x.js), l'altro dal Go. Ogni caso manda la stessa
// richiesta alle due versioni e confronta stato HTTP, Content-Type, corpo
// JSON, stato delle tabelle e mail di prova inviate.
//
// Solo per i test: importa testing.
package confronto

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/reqctx"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/testpg"
)

// Env attiva il confronto con la 1.x.
const Env = "CADENZA_CONFRONTO_1X"

// JWTSecret e SettingsSecret sono i segreti di entrambe le versioni.
const (
	JWTSecret      = "confronto-1x-config-segreto-lungo-32+"
	SettingsSecret = "confronto-1x-chiave-impostazioni"
)

// T0 è l'istante delle righe del seed: un istante diverso nelle risposte
// o nel database è stato scritto dalla richiesta.
var T0 = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

// Utenti del seed (SeedUsers): id → identità.
var Users = map[string]auth.User{
	"admin":    {ID: 1, Email: "admin@test.local", Role: auth.RoleAdmin, Status: auth.StatusApproved, IsActive: true},
	"studente": {ID: 2, Email: "studente@test.local", Role: auth.RoleStudente, Status: auth.StatusApproved, IsActive: true},
	"docente":  {ID: 3, Email: "docente@test.local", Role: auth.RoleDocente, Status: auth.StatusApproved, IsActive: true},
	"pending":  {ID: 4, Email: "pending@test.local", Role: auth.RoleAdmin, Status: auth.StatusPending, IsActive: true},
	"docente2": {ID: 5, Email: "docente2@test.local", Role: auth.RoleDocente, Status: auth.StatusApproved, IsActive: true},
}

// SeedUsers sono gli utenti di Users (gli admin con la 2FA attiva, come
// richiede la 1.x), più un istituto.
const SeedUsers = `
SET TIME ZONE 'UTC';
INSERT INTO institutes (id, name, code, "createdAt", "updatedAt") VALUES (1, 'Conservatorio', 'CE2E', '2026-01-01', '2026-01-01');
SELECT setval('institutes_id_seq', 1);
INSERT INTO users (id, email, "firstName", "lastName", role, status, "isActive", "twoFaEnabled", "contractType", "monteOreAnnualHoursOverride", "createdAt", "updatedAt") VALUES
  (1, 'admin@test.local', 'Admin', 'E2E', 'admin', 'approved', true, true, NULL, NULL, '2026-01-01', '2026-01-01'),
  (2, 'studente@test.local', 'Stud', 'Ente', 'studente', 'approved', true, false, NULL, NULL, '2026-01-01', '2026-01-01'),
  (3, 'docente@test.local', 'Doc', 'Ente', 'docente', 'approved', true, false, 'supplente', NULL, '2026-01-01', '2026-01-01'),
  (4, 'pending@test.local', 'Admin', 'Pending', 'admin', 'pending', true, true, NULL, NULL, '2026-01-01', '2026-01-01'),
  (5, 'docente2@test.local', 'Doc', 'Due', 'docente', 'approved', true, false, 'supplente', 300, '2026-01-01', '2026-01-01');
SELECT setval('users_id_seq', 5);
`

// Case è una richiesta da mandare alle due versioni: nome, metodo,
// percorso, chi la fa ("" = anonimo, altrimenti una chiave di Users) e
// corpo (nil, Raw o un valore da serializzare in JSON). È un array e non
// una struct perché le tabelle dei casi restino compatte senza che go vet
// segnali i letterali senza nomi dei campi.
type Case [5]any

// Name è il nome del caso.
func (c Case) Name() string { return c[0].(string) }

// Method è il metodo HTTP.
func (c Case) Method() string { return c[1].(string) }

// Path è il percorso con la query string.
func (c Case) Path() string { return c[2].(string) }

// Who è l'utente che fa la richiesta.
func (c Case) Who() string { return c[3].(string) }

// Body è il corpo.
func (c Case) Body() any { return c[4] }

// Raw è un corpo già serializzato con il suo Content-Type.
type Raw struct {
	ContentType string
	Data        []byte
}

// Voluta è una differenza voluta della 2.0 per un caso: si controlla solo
// lo stato della 2.0 (oltre al database).
type Voluta struct {
	Reason   string
	GoStatus int
}

// Response è una risposta HTTP.
type Response struct {
	Status int
	Header http.Header
	Body   []byte
}

// Sent è una mail inviata da un invio di prova, con la configurazione SMTP
// usata (la password in chiaro: prova che le due versioni decifrano allo
// stesso modo).
type Sent struct {
	Host    string `json:"host"`
	Port    int    `json:"port"`
	Secure  bool   `json:"secure"`
	User    string `json:"user"`
	Pass    string `json:"pass"`
	From    string `json:"from"`
	To      string `json:"to"`
	ReplyTo string `json:"replyTo"`
	Subject string `json:"subject"`
	HTML    string `json:"html"`
}

// FakeSMTP è il comportamento dei due finti SMTP: verify riesce solo con
// l'host smtp.ok.test (altrimenti "getaddrinfo ENOTFOUND <host>"), l'invio
// fallisce con un errore di autenticazione se il destinatario contiene
// "rifiuta".
const (
	FakeOKHost      = "smtp.ok.test"
	FakeRejectToken = "rifiuta"
)

// GoEnv è la 2.0 sotto test: un server httptest con le rotte del pacchetto
// e una connessione del pool per richiesta, come il core.
type GoEnv struct {
	Pool *pgxpool.Pool
	Srv  *httptest.Server
}

// NewGoEnv crea un database tenant con il seed e monta le rotte con
// register. L'utente arriva da "Authorization: Bearer <chi>" (Users).
func NewGoEnv(t *testing.T, register func(mux *http.ServeMux, authenticate func(http.Handler) http.Handler), seed ...string) *GoEnv {
	t.Helper()
	pool := testpg.TenantDB(t)
	for _, s := range seed {
		if _, err := pool.Exec(context.Background(), s); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	mux := http.NewServeMux()
	register(mux, FakeAuthenticate)
	handler := apierror.JSONFallback(mux)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := pool.Acquire(r.Context())
		if err != nil {
			apierror.Write(w, err)
			return
		}
		defer conn.Release()
		handler.ServeHTTP(w, r.WithContext(reqctx.WithTenantDB(testpg.WithEntitledTenant(r.Context()), conn)))
	}))
	t.Cleanup(srv.Close)
	return &GoEnv{Pool: pool, Srv: srv}
}

// FakeAuthenticate mette nel contesto l'utente di Users indicato dal token.
func FakeAuthenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		who, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		user, ok := Users[who]
		if !ok {
			apierror.Write(w, apierror.HTTP(http.StatusUnauthorized, "Token mancante"))
			return
		}
		next.ServeHTTP(w, r.WithContext(auth.ContextWithIdentity(r.Context(), auth.Identity{User: user})))
	})
}

// Do fa una richiesta alla 2.0 come who ("" = anonimo).
func (e *GoEnv) Do(t *testing.T, method, path, who string, body any) Response {
	t.Helper()
	return DoRequest(t, e.Srv.Client(), e.Srv.URL, method, path, who, body)
}

// JSON fa una richiesta alla 2.0, verifica lo stato e decodifica il corpo.
func (e *GoEnv) JSON(t *testing.T, method, path, who string, body any, want int) map[string]any {
	t.Helper()
	res := e.Do(t, method, path, who, body)
	if res.Status != want {
		t.Fatalf("%s %s (%s): stato %d, atteso %d; corpo %s", method, path, who, res.Status, want, res.Body)
	}
	var out map[string]any
	if err := json.Unmarshal(res.Body, &out); err != nil {
		t.Fatalf("%s %s: JSON non valido: %v\n%s", method, path, err, res.Body)
	}
	return out
}

// DoRequest fa una richiesta su base con il token dato ("" = anonimo).
func DoRequest(t *testing.T, client *http.Client, base, method, path, token string, body any) Response {
	t.Helper()
	var rd io.Reader
	contentType := ""
	switch b := body.(type) {
	case nil:
	case Raw:
		rd, contentType = bytes.NewReader(b.Data), b.ContentType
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
	return Response{Status: res.StatusCode, Header: res.Header, Body: data}
}

// FakeSender è il finto SMTP della 2.0 (stesso comportamento di quello di
// server1x.js). Va adattato all'interfaccia Sender del pacchetto.
type FakeSender struct {
	mu   sync.Mutex
	sent []Sent
}

// Verify è transporter.verify() del finto SMTP.
func (f *FakeSender) Verify(host string) error {
	if host == FakeOKHost {
		return nil
	}
	return fmt.Errorf("getaddrinfo ENOTFOUND %s", host)
}

// Send registra il messaggio e fallisce per i destinatari "rifiuta".
func (f *FakeSender) Send(s Sent) error {
	f.mu.Lock()
	f.sent = append(f.sent, s)
	f.mu.Unlock()
	if strings.Contains(s.To, FakeRejectToken) {
		return fmt.Errorf("Invalid login: 535 Authentication failed")
	}
	return nil
}

// Take restituisce e azzera le mail registrate.
func (f *FakeSender) Take() []Sent {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := f.sent
	f.sent = nil
	return out
}

// Node1x è la 1.x avviata sul suo database PostgreSQL.
type Node1x struct {
	Base    string
	Client  *http.Client
	Pool    *pgxpool.Pool
	mailLog string
	tokens  map[string]string
}

// StartNode1x crea il database della 1.x con lo stesso seed della 2.0 e
// avvia testdata/server1x.js su una porta libera (TZ Europe/Rome); lo
// spegne a fine test. Senza node o backend/node_modules il test è saltato.
func StartNode1x(t *testing.T, seed ...string) *Node1x {
	t.Helper()
	root := moduleRoot(t)
	nodeBin, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node non trovato: confronto con la 1.x saltato")
	}
	if _, err := os.Stat(filepath.Join(root, "backend", "node_modules")); err != nil {
		t.Skip("backend/node_modules assente (npm ci in backend/): confronto con la 1.x saltato")
	}
	pool := testpg.TenantDB(t)
	for _, s := range seed {
		if _, err := pool.Exec(context.Background(), s); err != nil {
			t.Fatalf("seed 1.x: %v", err)
		}
	}
	cc := pool.Config().ConnConfig
	port := freePort(t)
	dir := t.TempDir()
	mailLog := filepath.Join(dir, "mail.jsonl")

	_, self, _, _ := runtime.Caller(0)
	script := filepath.Join(filepath.Dir(self), "testdata", "server1x.js")
	ctx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(ctx, nodeBin, script, filepath.Join(root, "backend"))
	cmd.Dir = root
	cmd.Env = append(os.Environ(),
		"NODE_ENV=test", "PORT="+strconv.Itoa(port), "UPLOADS_DIR="+dir,
		"DB_DIALECT=postgres", "DB_LOGGING=false", "DB_SYNC_MODE=none",
		"DB_HOST="+cc.Host, "DB_PORT="+strconv.Itoa(int(cc.Port)),
		"DB_NAME="+cc.Database, "DB_USER="+cc.User, "DB_PASSWORD="+cc.Password,
		"JWT_SECRET="+JWTSecret, "SETTINGS_ENCRYPTION_KEY="+SettingsSecret,
		"SESSION_SECRET=confronto", "BCRYPT_COST=4", "DISABLE_RATE_LIMIT=true",
		"TZ=Europe/Rome", "SMTP_HOST=", "CONFRONTO_MAIL_LOG="+mailLog,
		"CONFRONTO_OK_HOST="+FakeOKHost, "CONFRONTO_REJECT="+FakeRejectToken,
	)
	logFile, err := os.Create(filepath.Join(dir, "node1x.log"))
	if err != nil {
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
				s := string(out)
				if len(s) > 4000 {
					s = "…" + s[len(s)-4000:]
				}
				t.Logf("log della 1.x:\n%s", s)
			}
		}
	})

	signer, err := auth.NewTokens([]byte(JWTSecret), time.Hour, nil)
	if err != nil {
		t.Fatal(err)
	}
	n := &Node1x{
		Base: fmt.Sprintf("http://127.0.0.1:%d", port), Client: &http.Client{Timeout: 30 * time.Second},
		Pool: pool, mailLog: mailLog, tokens: map[string]string{},
	}
	for who, u := range Users {
		if n.tokens[who], err = signer.Sign(u); err != nil {
			t.Fatal(err)
		}
	}
	deadline := time.Now().Add(90 * time.Second)
	for {
		res, err := n.Client.Get(n.Base + "/api/health")
		if err == nil {
			_ = res.Body.Close()
			if res.StatusCode == http.StatusOK {
				return n
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("la 1.x non risponde su %s: %v", n.Base, err)
		}
		time.Sleep(300 * time.Millisecond)
	}
}

// Do fa una richiesta alla 1.x come who ("" = anonimo) e attende che le
// scritture di audit lanciate dopo la risposta siano finite (Idle).
func (n *Node1x) Do(t *testing.T, method, path, who string, body any) Response {
	t.Helper()
	res := DoRequest(t, n.Client, n.Base, method, path, n.tokens[who], body)
	n.Idle(t)
	return res
}

// Idle attende la fine del lavoro che la 1.x fa dopo aver risposto: il
// middleware di audit scrive la riga sull'evento "finish", quindi senza
// attesa il database letto subito dopo può non averla ancora (sotto carico
// la riga compariva a volte nel confronto successivo).
func (n *Node1x) Idle(t *testing.T) {
	t.Helper()
	res, err := n.Client.Get(n.Base + "/__confronto/idle")
	if err != nil {
		t.Fatalf("idle della 1.x: %v", err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("idle della 1.x: stato %d", res.StatusCode)
	}
}

// TakeSent restituisce e azzera le mail inviate dal finto SMTP della 1.x.
func (n *Node1x) TakeSent(t *testing.T) []Sent {
	t.Helper()
	data, err := os.ReadFile(n.mailLog)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	_ = os.Remove(n.mailLog)
	var out []Sent
	for _, line := range bytes.Split(bytes.TrimSpace(data), []byte("\n")) {
		if len(line) == 0 {
			continue
		}
		var s Sent
		if err := json.Unmarshal(line, &s); err != nil {
			t.Fatalf("log delle mail: %v", err)
		}
		out = append(out, s)
	}
	return out
}

// Table è una tabella confrontata dopo ogni richiesta: query che restituisce
// una riga jsonb per record, in un ordine stabile.
type Table struct{ Name, Query string }

// Run esegue i casi in sequenza sulle due versioni e confronta risposte,
// database (tables) e mail di prova (sent della 2.0, nil = non confrontate).
// adapt1x, se non nil, applica alla risposta della 1.x le differenze volute
// che non cambiano lo stato.
func Run(t *testing.T, node *Node1x, goEnv *GoEnv, tables []Table, sent *FakeSender, cases []Case, volute map[string]Voluta, adapt1x func(c Case, v any) any) {
	t.Helper()
	for _, c := range cases {
		t.Run(c.Name(), func(t *testing.T) {
			v, voluta := volute[c.Name()]
			want := node.Do(t, c.Method(), c.Path(), c.Who(), c.Body())
			got := goEnv.Do(t, c.Method(), c.Path(), c.Who(), c.Body())
			if os.Getenv("CADENZA_CONFRONTO_DUMP") != "" {
				t.Logf("1.x %d %s\n2.0 %d %s", want.Status, want.Body, got.Status, got.Body)
			}
			if voluta {
				t.Logf("differenza voluta: %s (1.x %d %s)", v.Reason, want.Status, clip(want.Body))
				if got.Status != v.GoStatus {
					t.Errorf("stato 2.0 %d, atteso %d\n%s", got.Status, v.GoStatus, got.Body)
				}
			} else {
				if got.Status != want.Status {
					t.Fatalf("stato: 1.x %d, 2.0 %d\n1.x %s\n2.0 %s", want.Status, got.Status, want.Body, got.Body)
				}
				if a, b := mediaType(want.Header), mediaType(got.Header); a != b {
					t.Errorf("Content-Type: 1.x %q, 2.0 %q", a, b)
				}
				if want.Status < 500 || isRouteError(want.Body) {
					var wantJSON any = NormalizeBody(t, "1.x", want.Body)
					if adapt1x != nil {
						wantJSON = adapt1x(c, wantJSON)
					}
					gotJSON := NormalizeBody(t, "2.0", got.Body)
					if diffs := Diff("", wantJSON, gotJSON); len(diffs) > 0 {
						t.Errorf("%d differenze nel corpo (1.x → 2.0):\n%s\n1.x %s\n2.0 %s", len(diffs), strings.Join(diffs, "\n"), want.Body, got.Body)
					}
				}
			}
			wantDB, gotDB := Snapshot(t, node.Pool, tables), Snapshot(t, goEnv.Pool, tables)
			if diffs := Diff("db", wantDB, gotDB); len(diffs) > 0 {
				t.Errorf("%d differenze nel database (1.x → 2.0):\n%s", len(diffs), strings.Join(diffs, "\n"))
			}
			if sent != nil {
				a, b := node.TakeSent(t), sent.Take()
				if !reflect.DeepEqual(normalizeSent(a), normalizeSent(b)) {
					t.Errorf("mail inviate:\n1.x %+v\n2.0 %+v", a, b)
				}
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

// normalizeSent rende confrontabili le mail: gli orari di invio nel corpo
// (HH:mm:ss) dipendono dall'istante della richiesta.
func normalizeSent(list []Sent) []Sent {
	out := make([]Sent, len(list))
	for i, s := range list {
		s.HTML = clockRE.ReplaceAllString(s.HTML, "<ora>")
		out[i] = s
	}
	return out
}

var clockRE = regexp.MustCompile(`\d{2}:\d{2}:\d{2}`)

// isRouteError dice se un 500 della 1.x è un errore della rotta (corpo
// {"error": …} senza stack) e non un errore inatteso.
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

// NormalizeBody decodifica un corpo JSON e normalizza gli istanti.
func NormalizeBody(t *testing.T, who string, body []byte) any {
	t.Helper()
	var v any
	if err := json.Unmarshal(body, &v); err != nil {
		t.Fatalf("%s: corpo non JSON: %v\n%s", who, err, body)
	}
	return Normalize(v)
}

var instantRe = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(\.\d+)?(Z|[+-]\d{2}(:\d{2})?)$`)

// Normalize: un istante uguale a T0 diventa "T0", ogni altro "<nuovo>".
func Normalize(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			out[k] = Normalize(val)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, val := range x {
			out[i] = Normalize(val)
		}
		return out
	case string:
		if instantRe.MatchString(x) {
			if ts, err := time.Parse(time.RFC3339Nano, x); err == nil && ts.Equal(T0) {
				return "T0"
			}
			if ts, err := time.Parse("2006-01-02T15:04:05.999999-07", x); err == nil && ts.Equal(T0) {
				return "T0"
			}
			return "<nuovo>"
		}
	}
	return v
}

// Snapshot legge le tabelle, normalizzate.
func Snapshot(t *testing.T, pool *pgxpool.Pool, tables []Table) map[string]any {
	t.Helper()
	out := map[string]any{}
	for _, tb := range tables {
		rows, err := pool.Query(context.Background(), tb.Query)
		if err != nil {
			t.Fatalf("snapshot %s: %v", tb.Name, err)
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
			list = append(list, Normalize(v))
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		out[tb.Name] = list
	}
	return out
}

// Diff elenca le differenze fra due valori JSON decodificati.
func Diff(path string, a, b any) []string {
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
				out = append(out, Diff(p, av, bv)...)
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
			out = append(out, Diff(fmt.Sprintf("%s[%d]", path, i), x[i], y[i])...)
		}
		return out
	}
	if !reflect.DeepEqual(a, b) {
		return []string{fmt.Sprintf("%s: 1.x %s, 2.0 %s", pathOr(path), describe(a), describe(b))}
	}
	return nil
}

func describe(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprintf("%v", v)
	}
	if len(b) > 200 {
		return string(b[:200]) + "…"
	}
	return string(b)
}

func pathOr(p string) string {
	if p == "" {
		return "(radice)"
	}
	return p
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
