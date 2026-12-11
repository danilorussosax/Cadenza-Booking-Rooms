package bookingsapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
)

// EnvConfronto1x attiva il confronto con la 1.x: il test avvia il server E2E
// Node (e2e/fixtures/start-e2e.js, SQLite in memoria) su una porta libera,
// esegue sulle due versioni la stessa sequenza di scritture (creazioni,
// conflitti, approvazioni, modifiche, annulli) e confronta stato e corpo JSON
// di ogni risposta. Richiede node e backend/node_modules.
//
//	CADENZA_CONFRONTO_1X=1 CADENZA_TEST_DATABASE_URL=… go test ./internal/api/bookingsapi -run Confronto1x
const EnvConfronto1x = "CADENZA_CONFRONTO_1X"

// seedConfronto allinea il database Go al seed E2E della 1.x: la prenotazione
// 1 del docente (fra 2 minuti) e gli utenti 5 e 6 (admin 2FA e docente Monte
// Ore) che la 1.x crea; l'aula 3 con approvazione la 1.x la crea via API in
// confronto1xSetup.
const seedConfronto = `
INSERT INTO bookings (id, "userId", "roomId", "startTime", "endTime", type, status, origin, "createdAt", "updatedAt")
VALUES (1, 3, 1, now() + interval '2 minutes', now() + interval '62 minutes', 'lezione', 'confirmed', 'manual', now(), now());
SELECT setval('bookings_id_seq', 1);
`

// adattaRisposta1x applica le differenze volute alla risposta della 1.x:
//
//   - qrToken delle aule: la 2.0 non lo espone mai (la 1.x lo mandava fino a
//     19e883b, che il ramo della 2.0 non contiene ancora);
//   - suggestions: le calcola il Suggester vero, qui sostituito da un fake;
//     si confronta solo che sia una lista.
func adattaRisposta1x(t *testing.T, v any) any {
	v = dropKey(v, "qrToken")
	if m, ok := v.(map[string]any); ok {
		if s, has := m["suggestions"]; has {
			if _, isList := s.([]any); !isList {
				t.Errorf("1.x: suggestions non è una lista: %v", s)
			}
			m["suggestions"] = []any{}
		}
	}
	return v
}

func TestIntegrazioneConfronto1xScritture(t *testing.T) {
	if os.Getenv(EnvConfronto1x) != "1" {
		t.Skipf("%s non impostata: confronto con la 1.x saltato", EnvConfronto1x)
	}
	env := newEnv(t, envOptions{seed: []string{seedConfronto}}) // salta se manca il Postgres dei test
	node := startNode1x(t)

	tokens := map[string]string{}
	for _, role := range []string{auth.RoleAdmin, auth.RoleStudente, auth.RoleDocente} {
		tokens[role] = node.login(t, role+"@test.local")
	}
	confronto1xSetup(t, node, tokens[auth.RoleAdmin])

	s1 := slotBody(40, 10)
	s2 := slotBody(40, 15)
	s3 := slotBody(41, 10)
	s4 := slotBody(42, 10)
	s5 := slotBody(43, 10)
	type caso struct {
		name, method, path, who string
		body                    any
	}
	casi := []caso{
		{"crea", "POST", "/api/bookings", auth.RoleStudente, with(s1, "roomId", 1, "type", "studio_individuale", "purpose", "  ripasso  ", "notes", "note")}, // id 2
		{"conflitto visto dal docente", "POST", "/api/bookings", auth.RoleDocente, with(s1, "roomId", 1, "type", "lezione")},
		{"conflitto visto dall'admin", "POST", "/api/bookings", auth.RoleAdmin, with(s1, "roomId", "1")},
		{"campi mancanti", "POST", "/api/bookings", auth.RoleStudente, map[string]any{}},
		{"tipo e onBehalfOf non validi", "POST", "/api/bookings", auth.RoleStudente, with(s3, "roomId", "x", "type", "studio", "onBehalfOfUserId", "a")},
		{"date non ISO", "POST", "/api/bookings", auth.RoleStudente, map[string]any{"roomId": 1, "startTime": "domani", "endTime": 5}},
		{"per conto dello studente", "POST", "/api/bookings", auth.RoleAdmin, with(s3, "roomId", 2, "onBehalfOfUserId", 2)}, // id 3
		{"per conto di un inesistente", "POST", "/api/bookings", auth.RoleAdmin, with(s3, "roomId", 1, "onBehalfOfUserId", 999)},
		{"per conto di un utente in attesa", "POST", "/api/bookings", auth.RoleAdmin, with(s3, "roomId", 1, "onBehalfOfUserId", "4")},
		{"richiesta in attesa (studente)", "POST", "/api/bookings", auth.RoleStudente, with(s4, "roomId", 3, "type", "prova")}, // id 4
		{"richiesta in attesa (docente)", "POST", "/api/bookings", auth.RoleDocente, with(s4, "roomId", 3)},                    // id 5
		{"approva come studente", "POST", "/api/bookings/4/approve", auth.RoleStudente, nil},
		{"approva", "POST", "/api/bookings/4/approve", auth.RoleAdmin, nil},
		{"approva di nuovo", "POST", "/api/bookings/4/approve", auth.RoleAdmin, nil},
		{"approva in conflitto", "POST", "/api/bookings/5/approve", auth.RoleAdmin, nil},
		{"approva inesistente", "POST", "/api/bookings/999/approve", auth.RoleAdmin, nil},
		{"rifiuta", "POST", "/api/bookings/5/reject", auth.RoleAdmin, map[string]any{"reason": "  sala occupata  "}},
		{"rifiuta di nuovo", "POST", "/api/bookings/5/reject", auth.RoleAdmin, nil},
		{"rifiuta inesistente", "POST", "/api/bookings/999/reject", auth.RoleAdmin, nil},
		{"modifica altrui", "PUT", "/api/bookings/2", auth.RoleDocente, with(s2)},
		{"modifica inesistente", "PUT", "/api/bookings/999", auth.RoleStudente, with(s2)},
		{"modifica", "PUT", "/api/bookings/2", auth.RoleStudente, with(s2, "notes", "spostata", "purpose", nil)},
		{"modifica con date non valide", "PUT", "/api/bookings/2", auth.RoleStudente, map[string]any{"startTime": "ieri"}},
		{"riassegna a un inesistente", "PUT", "/api/bookings/2", auth.RoleAdmin, map[string]any{"userId": 999}},
		{"modifica annullata", "PUT", "/api/bookings/5", auth.RoleAdmin, map[string]any{}},
		{"annulla altrui", "DELETE", "/api/bookings/2", auth.RoleDocente, nil},
		{"annulla inesistente", "DELETE", "/api/bookings/999", auth.RoleStudente, nil},
		{"annulla", "DELETE", "/api/bookings/2", auth.RoleStudente, map[string]any{"reason": "malato"}},
		{"annulla di nuovo", "DELETE", "/api/bookings/2", auth.RoleStudente, nil},
		{"slot liberato", "POST", "/api/bookings", auth.RoleDocente, with(s2, "roomId", 1)}, // id 6
		{"admin annulla altrui", "DELETE", "/api/bookings/6", auth.RoleAdmin, nil},
		{"crea senza tipo", "POST", "/api/bookings", auth.RoleDocente, with(s5, "roomId", 2)}, // id 7
		// Ritiro di una richiesta in attesa da parte del proprietario (6d0656c).
		{"richiesta da ritirare", "POST", "/api/bookings", auth.RoleStudente, with(s5, "roomId", 3, "type", "prova")}, // id 8
		{"ritira la richiesta in attesa", "DELETE", "/api/bookings/8", auth.RoleStudente, map[string]any{"reason": "non serve più"}},
	}
	for _, c := range casi {
		t.Run(c.name, func(t *testing.T) {
			want := node.do(t, c.method, c.path, tokens[c.who], c.body)
			got := env.do(t, c.method, c.path, c.who, c.body)
			if got.status != want.status {
				t.Fatalf("stato: 1.x %d, 2.0 %d\n1.x %s\n2.0 %s", want.status, got.status, want.body, got.body)
			}
			if a, b := mediaType(want.header), mediaType(got.header); a != b {
				t.Errorf("Content-Type: 1.x %q, 2.0 %q", a, b)
			}
			wantJSON := adattaRisposta1x(t, normalize(t, "1.x", want.body))
			gotJSON := normalize(t, "2.0", got.body)
			if diffs := jsonDiff("", wantJSON, gotJSON); len(diffs) > 0 {
				t.Errorf("%d differenze (1.x → 2.0):\n%s\n1.x %s\n2.0 %s", len(diffs), strings.Join(diffs, "\n"), want.body, got.body)
			}
		})
	}
}

// confronto1xSetup porta la 1.x agli stessi dati di lifecycletest.Seed.
func confronto1xSetup(t *testing.T, node *node1x, admin string) {
	t.Helper()
	steps := []struct {
		method, path string
		body         any
	}{
		// Il seed E2E usa type 'concerto', fuori dall'ENUM: si allinea al valore valido.
		{"PUT", "/api/structure/rooms/2", map[string]any{"type": "aula_concerti"}},
		{"POST", "/api/structure/rooms", map[string]any{
			"buildingId": 1, "name": "Sala prove", "floor": "Primo piano", "capacity": 10,
			"type": "sala_prove", "isBookable": true, "requireCheckIn": false, "requiresApproval": true,
		}},
	}
	for _, s := range steps {
		res := node.do(t, s.method, s.path, admin, s.body)
		if res.status >= 300 {
			t.Fatalf("setup 1.x %s %s: %d %s", s.method, s.path, res.status, res.body)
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
	if _, err := os.Stat(filepath.Join(root, "backend", "node_modules")); err != nil {
		t.Skip("backend/node_modules assente (npm ci in backend/): confronto con la 1.x saltato")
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
		"JWT_SECRET=e2e-secret",
		"SESSION_SECRET=e2e-session",
		"BCRYPT_COST=4",
		"DISABLE_RATE_LIMIT=true",
	)
	logFile, err := os.Create(filepath.Join(t.TempDir(), "node1x.log"))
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

var isoInstant = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}\.\d{3}Z$`)

// normalize decodifica il corpo e sostituisce gli istanti che dipendono
// dall'orologio (createdAt, updatedAt, cancelledAt) con un segnaposto, dopo
// averne verificato il formato toISOString.
func normalize(t *testing.T, who string, body []byte) any {
	t.Helper()
	var v any
	if err := json.Unmarshal(body, &v); err != nil {
		t.Fatalf("%s: corpo non JSON: %v\n%s", who, err, body)
	}
	return walk(v, func(key string, val any) any {
		switch key {
		case "createdAt", "updatedAt", "cancelledAt":
			if val == nil {
				return nil
			}
			if s, ok := val.(string); ok && isoInstant.MatchString(s) {
				return "<istante>"
			}
			t.Errorf("%s: %s = %v, atteso un istante toISOString", who, key, val)
		}
		return val
	})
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

// jsonDiff elenca le differenze fra a (1.x) e b (2.0).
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

func pathOr(p string) string {
	if p == "" {
		return "(radice)"
	}
	return p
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
