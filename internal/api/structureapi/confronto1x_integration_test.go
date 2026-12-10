package structureapi_test

import (
	"bytes"
	"cmp"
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
	"slices"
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
// gli applica via API le stesse aggiunte del seed Go (seedE2E) e confronta,
// per ogni ruolo, stato e corpo JSON delle risposte delle due versioni.
// Richiede node e backend/node_modules; altrimenti il test è saltato.
//
//	CADENZA_CONFRONTO_1X=1 CADENZA_TEST_DATABASE_URL=… go test ./internal/api/structureapi -run Confronto1x
const EnvConfronto1x = "CADENZA_CONFRONTO_1X"

// Differenze volute fra 1.x e 2.0 (vedi il commento del pacchetto). Il
// confronto le applica alla risposta della 1.x prima di confrontare.
//
//   - qrToken: la 2.0 non lo espone mai; la 1.x lo mandava a tutti fino a 19e883b.
func adattaRisposta1x(role string, v any) any {
	if role == auth.RoleAdmin {
		return v
	}
	return dropKey(v, "qrToken")
}

func TestIntegrazioneConfronto1x(t *testing.T) {
	if os.Getenv(EnvConfronto1x) != "1" {
		t.Skipf("%s non impostata: confronto con la 1.x saltato", EnvConfronto1x)
	}
	env := newEnv(t, seedE2E) // salta anche se manca il Postgres dei test
	node := startNode1x(t)

	tokens := map[string]string{}
	for _, role := range []string{auth.RoleAdmin, auth.RoleStudente, auth.RoleDocente} {
		tokens[role] = node.login(t, role+"@test.local")
	}
	confronto1xSetup(t, node, tokens[auth.RoleAdmin])

	type caso struct {
		path  string
		roles []string // "" = anonimo
	}
	pubblici := []string{"", auth.RoleStudente}
	riservati := []string{auth.RoleStudente, auth.RoleDocente, auth.RoleAdmin}
	casi := []caso{
		{"/api/structure/institutes/public", pubblici},
		{"/api/public/institute", pubblici},
		{"/api/courses", pubblici},
		{"/api/courses?active=false", pubblici},
		{"/api/courses/1", pubblici},
		{"/api/courses/2", pubblici},
		{"/api/courses/3", pubblici}, // cancellato
		{"/api/courses/999", pubblici},
		{"/api/courses/abc", pubblici},
		{"/api/course-levels", pubblici},
		{"/api/structure/rooms", riservati},
		{"/api/structure/rooms?bookable=true", riservati},
		{"/api/structure/rooms?buildingId=2", riservati},
		{"/api/structure/rooms?buildingId=1&bookable=true", riservati},
		{"/api/structure/buildings", riservati},
		{"/api/structure/buildings?instituteId=1", riservati},
		{"/api/structure/buildings/1", riservati},
		{"/api/structure/buildings/2", riservati},
		{"/api/structure/buildings/999", riservati},
		{"/api/structure/buildings/abc", riservati},
	}
	for _, c := range casi {
		for _, role := range c.roles {
			name := c.path + " come " + cmpOr(role, "anonimo")
			t.Run(name, func(t *testing.T) {
				want := node.get(t, c.path, tokens[role])
				got := env.get(t, c.path, role)
				if got.status != want.status {
					t.Fatalf("stato: 1.x %d, 2.0 %d\n1.x %s\n2.0 %s", want.status, got.status, want.body, got.body)
				}
				if a, b := mediaType(want.header), mediaType(got.header); a != b {
					t.Errorf("Content-Type: 1.x %q, 2.0 %q", a, b)
				}
				wantJSON := adattaRisposta1x(role, normalize(t, "1.x", want.body))
				gotJSON := normalize(t, "2.0", got.body)
				if diffs := jsonDiff("", wantJSON, gotJSON); len(diffs) > 0 {
					t.Errorf("%d differenze (1.x → 2.0):\n%s", len(diffs), strings.Join(diffs, "\n"))
				}
			})
		}
	}
}

// confronto1xSetup porta la 1.x agli stessi dati di seedE2E, con le sue API
// di amministrazione: gli id assegnati coincidono con quelli del seed Go.
func confronto1xSetup(t *testing.T, node *node1x, admin string) {
	t.Helper()
	steps := []struct {
		method, path string
		body         any
	}{
		// Il seed E2E usa type 'concerto', fuori dall'ENUM: si allinea al valore valido.
		{"PUT", "/api/structure/rooms/2", map[string]any{"type": "aula_concerti"}},
		{"PUT", "/api/structure/institutes/1", map[string]any{
			"code": "CE2E", "logoUrl": "/storage/logo-e2e.png", "copyright": "© Conservatorio E2E",
			"legalName": "Conservatorio di musica E2E", "dpoEmail": "dpo@test.local",
			"subProcessors": []any{map[string]any{"name": "Hosting", "purpose": "server", "country": "IT"}},
		}},
		{"POST", "/api/structure/equipment", map[string]any{
			"roomId": 1, "name": "Steinway", "type": "pianoforte_a_coda", "brand": "Steinway", "quantity": 1, "isWorking": true,
		}},
		{"POST", "/api/structure/equipment", map[string]any{
			"roomId": 1, "name": "Leggio", "type": "leggio", "quantity": 2, "notes": "uno da riparare", "isWorking": false,
		}},
		{"POST", "/api/structure/rooms", map[string]any{
			"buildingId": 1, "name": "Aula docenti", "code": "D1", "floor": "Primo piano", "capacity": 3,
			"type": "classe", "allowedRoles": []string{"docente"}, "allowedCourseIds": []int{1},
			"isBookable": false, "notes": "solo docenti",
		}},
		{"POST", "/api/structure/rooms", map[string]any{"buildingId": 1, "name": "Aula eliminata", "floor": "Piano terra"}},
		{"DELETE", "/api/structure/rooms/4", nil},
		{"POST", "/api/structure/buildings", map[string]any{
			"instituteId": 1, "name": "Edificio B", "code": "B", "address": "Via Roma 1", "floors": []string{"Terra"},
			"displayViewMode": "daily", "checkInDefault": true,
		}},
		{"POST", "/api/structure/rooms", map[string]any{
			"buildingId": 2, "name": "Aula B1", "floor": "Terra", "capacity": 20, "type": "sala_prove", "requiresApproval": true,
		}},
		{"POST", "/api/courses", map[string]any{
			"code": "ARC", "name": "Arpa", "department": "Corde", "levels": []string{"biennio"},
			"description": "Corso di arpa", "isActive": false,
		}},
		{"POST", "/api/courses", map[string]any{"code": "ZZZ", "name": "Corso eliminato", "levels": []string{}}},
		{"DELETE", "/api/courses/3", nil},
		{"POST", "/api/course-levels", map[string]any{"code": "triennio", "name": "Triennio", "sortOrder": 1}},
		{"POST", "/api/course-levels", map[string]any{"code": "master", "name": "Master", "sortOrder": 2}},
		{"POST", "/api/course-levels", map[string]any{"code": "biennio", "name": "Biennio", "sortOrder": 2}},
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
//   - ordina per id le liste degli include annidati ("rooms" dentro un
//     edificio, "equipment"): la 1.x non le ordina e il loro ordine dipende
//     dal piano di esecuzione (lo stesso server E2E le dà per nome in
//     /buildings e per id in /buildings/:id). L'ordine delle liste di primo
//     livello, fissato da ORDER BY, si confronta così com'è.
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
		case "rooms", "equipment":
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
