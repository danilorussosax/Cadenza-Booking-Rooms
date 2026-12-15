package httpx

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/auditapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/audit"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/platform"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/ratelimit"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/tenancy"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/testpg"
	tenantmigrations "github.com/danilorussosax/Cadenza-Booking-Rooms/migrations/tenant"
)

// TestIntegrazioneConfronto1xMiddleware confronta i middleware trasversali
// con la 1.x VERA: il server E2E Node (e2e/fixtures/start-e2e.js) gira in
// modalità development su PostgreSQL, così ha attivi origin guard, rate
// limiting (PgRateLimitStore) e audit, e condivide il database con il core
// Go. Per ogni richiesta che modifica, la stessa richiesta va prima alla 1.x
// e poi al Go, il cui handler restituisce la risposta della 1.x: i
// middleware di audit dei due lati vedono richiesta e risposta identiche e
// accodano le righe alla STESSA catena, alternandosi.
//
// Si confrontano: le righe di audit (campo per campo, payload e response
// come testo), la verifica della catena mista fatta dalla 1.x e dal Go
// (anche dopo una manomissione), l'elenco e i tipi dell'API admin, gli
// header di sicurezza, i 403 dell'origin guard e i 429 del login con il
// contatore condiviso in rate_limit_buckets.
//
//	CADENZA_CONFRONTO_1X=1 CADENZA_TEST_DATABASE_URL=… go test ./internal/httpx -run Confronto1x
func TestIntegrazioneConfronto1xMiddleware(t *testing.T) {
	if os.Getenv("CADENZA_CONFRONTO_1X") != "1" {
		t.Skip("CADENZA_CONFRONTO_1X non impostata: confronto con la 1.x saltato")
	}
	dsn := os.Getenv(testpg.EnvURL)
	if dsn == "" {
		t.Skipf("%s non impostata", testpg.EnvURL)
	}
	pool, dbcfg := emptyDB(t, dsn)
	node := startNode(t, dbcfg)
	applyTenantExtras(t, pool)
	ctx := context.Background()

	// --- core Go sullo stesso database ---------------------------------
	pm, err := platform.NewPoolManager(func(context.Context, uuid.UUID) (platform.TenantPool[*pgxpool.Conn], error) {
		return sharedPool{pool}, nil
	}, platform.PoolConfig{MaxConns: 4, MaxConnsPerTenant: 4, AcquireTimeout: 2 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pm.Close(context.Background()) })
	d, _ := tenancy.ParseDomain("localhost")
	tn, _ := tenancy.New(tenancy.Spec{ID: tenantID, Slug: "e2e", Status: tenancy.StatusActive, TimeZone: "Europe/Rome"})
	reg, _ := tenancy.NewStaticRegistry(d, tn)
	svc, err := auth.New(auth.Config{Secret: []byte(nodeJWTSecret), TwoFAGraceDays: auth.DefaultTwoFAGraceDays})
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadSecurityConfig(func(k string) string {
		return map[string]string{ratelimit.EnvAPIPerMin: "5000"}[k]
	}, false)
	if err != nil {
		t.Fatal(err)
	}
	sec, err := NewSecurity(cfg, SecurityDeps{Domain: d, Tokens: svc.Tokens})
	if err != nil {
		t.Fatal(err)
	}
	stack, err := NewStack(Options{Registry: reg, Tenancy: tenancy.Options{Domain: d}, Conns: PoolConns(pm),
		Auth: svc, Middlewares: sec.Middlewares})
	if err != nil {
		t.Fatal(err)
	}
	rp := &replay{}
	rt := NewRouter(stack)
	tr := WithRoutes(rt.Tenant(), sec.Routes)
	tr.Handle("POST /api/auth/login", rp)
	tr.Handle("/api/", stack.RequireUser(rp))
	auditapi.Register(rt.Tenant(), auditapi.Deps{Authenticate: stack.RequireUser})
	gosrv := httptest.NewServer(rt.Handler())
	t.Cleanup(gosrv.Close)
	goc := &client{base: gosrv.URL, host: "e2e.localhost:" + port(gosrv.URL), origin: "http://e2e.localhost:" + port(gosrv.URL)}

	admin := node.login(t, "admin@test.local", "Password1!")
	if admin == "" {
		t.Fatal("login admin 1.x fallito")
	}

	// --- 1. stesse richieste, catena mista -------------------------------
	steps := []struct {
		method, path string
		body         any
	}{
		{"POST", "/api/structure/buildings", map[string]any{"instituteId": 1, "name": "Edificio B", "code": "B",
			"address": "Via Roma 1", "floors": []string{"Terra"}, "password": "non-deve-uscire"}},
		{"PUT", "/api/structure/buildings/2?via=confronto", map[string]any{"name": "Edificio B2", "nested": map[string]any{"token": "t", "b": 1, "a": []any{1.5, "😀", nil}}}},
		{"POST", "/api/courses", map[string]any{"code": "ARC", "name": "Arpa", "levels": []string{"biennio"}, "description": strings.Repeat("é", 1200)}},
		{"PUT", "/api/courses/1", map[string]any{"name": "Pianoforte <principale> & \u2028"}},
		{"POST", "/api/course-levels", map[string]any{"code": "master", "name": "Master", "sortOrder": 2}},
		{"POST", "/api/courses", map[string]any{"name": ""}}, // 400: nessuna riga
		{"PUT", "/api/structure/institutes/1", map[string]any{"code": "CE2E", "dpoEmail": "dpo@test.local"}},
		{"DELETE", "/api/courses/2", nil},
		{"POST", "/api/structure/equipment", map[string]any{"roomId": 1, "name": "Leggio", "type": "leggio", "quantity": 2}},
		{"DELETE", "/api/structure/buildings/2", nil},
	}
	audited := 0
	for _, s := range steps {
		before := countAudit(t, pool)
		resN := node.do(t, s.method, s.path, admin, s.body, node.origin)
		_, willAudit := audit.Match(s.method, s.path)
		willAudit = willAudit && resN.status < 400
		if willAudit {
			waitAudit(t, pool, before+1) // la 1.x scrive dopo la risposta
		}
		rp.set(resN)
		resG := goc.do(t, s.method, s.path, admin, s.body, goc.origin)
		if resG.status != resN.status {
			t.Errorf("%s %s: stato 1.x %d, Go %d (%s)", s.method, s.path, resN.status, resG.status, resG.body)
		}
		if willAudit {
			audited++
		}
	}
	rows := auditRows(t, pool)
	if len(rows) != 2*audited {
		t.Fatalf("righe di audit = %d, want %d", len(rows), 2*audited)
	}
	for i := 0; i < len(rows); i += 2 {
		n, g := rows[i], rows[i+1]
		n.IP = strings.TrimPrefix(n.IP, "::ffff:") // Node in ascolto su :: vede gli IPv4 mappati
		if diff := rowDiff(n, g); diff != "" {
			t.Errorf("riga %d (%s %s): 1.x ≠ Go: %s", i/2, n.Action, n.Path, diff)
		}
	}
	t.Logf("%d richieste registrate da entrambi: righe identiche salvo id, createdAt, IP e hash", audited)

	// --- 2. verifica della catena mista: 1.x e Go ------------------------
	compareJSON(t, "verify-integrity", node, goc, admin, "/api/admin/audit-log/verify-integrity", func(v map[string]any) {
		if v["ok"] != true || v["scanned"] != float64(len(rows)) {
			t.Errorf("verifica della catena mista: %v", v)
		}
	})
	for _, q := range []string{"", "?pageSize=3&page=2", "?targetType=building", "?action=put", "?q=COURSES",
		"?actorId=1", "?targetId=2", "?dateFrom=2000-01-01", "?dateTo=2000-01-01T10:00:00Z", "?pageSize=999"} {
		compareJSON(t, "audit-log"+q, node, goc, admin, "/api/admin/audit-log"+q, nil)
	}
	compareJSON(t, "target-types", node, goc, admin, "/api/admin/audit-log/target-types", nil)

	// Manomissione e cancellazione: stesse anomalie per la 1.x e per il Go.
	if _, err := pool.Exec(ctx, `UPDATE audit_log SET payload = '{"name":"falso"}' WHERE id = $1`, rows[2].ID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM audit_log WHERE id = $1`, rows[5].ID); err != nil {
		t.Fatal(err)
	}
	compareJSON(t, "verify-integrity dopo manomissione", node, goc, admin, "/api/admin/audit-log/verify-integrity", func(v map[string]any) {
		if v["ok"] != false || v["tamperingCount"] != float64(2) {
			t.Errorf("anomalie attese: hash_mismatch e chain_gap, trovato %v", v)
		}
	})

	// --- 3. header di sicurezza ------------------------------------------
	resN := node.do(t, "GET", "/api/structure/rooms", admin, nil, "")
	rp.set(resN)
	resG := goc.do(t, "GET", "/api/structure/rooms", admin, nil, "")
	compareHeaders(t, resN.header, resG.header)

	// --- 4. origin guard --------------------------------------------------
	for _, origin := range []string{"http://evil.example", ""} {
		resN := node.do(t, "POST", "/api/structure/buildings", admin, map[string]any{"name": "X"}, origin)
		resG := goc.do(t, "POST", "/api/structure/buildings", admin, map[string]any{"name": "X"}, origin)
		if resN.status != 403 || resG.status != 403 || !sameJSON(resN.body, resG.body) ||
			resN.header.Get("Content-Type") != resG.header.Get("Content-Type") {
			t.Errorf("origin %q: 1.x %d %s / Go %d %s", origin, resN.status, resN.body, resG.status, resG.body)
		}
	}
	// Solo Go: l'origine di un altro istituto sullo stesso dominio base.
	if res := goc.do(t, "POST", "/api/structure/buildings", admin, map[string]any{}, "http://altro.localhost:"+port(gosrv.URL)); res.status != 403 {
		t.Errorf("origine di un altro istituto: %d", res.status)
	}

	// --- 5. rate limit del login con il contatore condiviso ---------------
	if _, err := pool.Exec(ctx, `DELETE FROM rate_limit_buckets`); err != nil {
		t.Fatal(err)
	}
	bad := map[string]any{"email": "admin@test.local", "password": "sbagliata"}
	var last risposta
	for i := range 7 {
		c := map[bool]*client{true: &node.client, false: goc}[i%2 == 0]
		if i == 5 {
			c = goc
		}
		if i == 6 {
			c = &node.client
		}
		res := c.do(t, "POST", "/api/auth/login", "", bad, c.origin)
		if i == 0 {
			rp.set(res) // il Go risponde come la 1.x a una password sbagliata
		}
		want := 401
		if i >= 5 {
			want = 429
		}
		if res.status != want {
			t.Fatalf("login %d (%s): %d %s, want %d", i+1, c.name(), res.status, res.body, want)
		}
		if i == 5 {
			last = res
		}
		if i == 6 {
			if !sameJSON(res.body, last.body) {
				t.Errorf("corpo del 429: 1.x %s, Go %s", res.body, last.body)
			}
			for _, h := range []string{"Retry-After", "RateLimit-Policy", "Content-Type"} {
				if res.header.Get(h) != last.header.Get(h) {
					t.Errorf("429 %s: 1.x %q, Go %q", h, res.header.Get(h), last.header.Get(h))
				}
			}
			re := regexp.MustCompile(`^limit=5, remaining=0, reset=(899|900)$`)
			if !re.MatchString(res.header.Get("RateLimit")) || !re.MatchString(last.header.Get("RateLimit")) {
				t.Errorf("RateLimit: 1.x %q, Go %q", res.header.Get("RateLimit"), last.header.Get("RateLimit"))
			}
			t.Logf("429 identici: %s, Retry-After %s, %s", res.body, res.header.Get("Retry-After"), res.header.Get("RateLimit"))
		}
	}
	var hits int
	if err := pool.QueryRow(ctx, `SELECT hits FROM rate_limit_buckets WHERE key = encode(sha256('loginLimiter:127.0.0.1'::bytea), 'hex')`).Scan(&hits); err != nil || hits != 7 {
		t.Errorf("contatore condiviso del login = %d, %v (want 7)", hits, err)
	}

	// --- 6. body oltre il limite ------------------------------------------
	big := map[string]any{"x": strings.Repeat("a", 2<<20)}
	resN = node.do(t, "PUT", "/api/courses/1", admin, big, node.origin)
	resG = goc.do(t, "PUT", "/api/courses/1", admin, big, goc.origin)
	if resN.status != 413 || resG.status != 413 {
		t.Errorf("body oltre 2 MB: 1.x %d, Go %d", resN.status, resG.status)
	}
	t.Logf("413: 1.x %s / Go %s", firstLine(resN.body), firstLine(resG.body))
}

// ---------------------------------------------------------------------------
// Righe di audit
// ---------------------------------------------------------------------------

type auditRow struct {
	ID                               int32
	ActorID, TargetID                *int32
	Action, TargetType, Path, IP, UA string
	Status                           int32
	Payload, Response                *string
	RowHash, PrevHash                *string
}

func auditRows(t *testing.T, pool *pgxpool.Pool) []auditRow {
	t.Helper()
	rs, err := pool.Query(context.Background(), `SELECT id, "actorId", "targetId", action, "targetType", path,
		COALESCE(ip, ''), COALESCE("userAgent", ''), "statusCode", payload::text, response::text, "rowHash", "prevHash"
		FROM audit_log ORDER BY "createdAt", id`)
	if err != nil {
		t.Fatal(err)
	}
	out, err := pgx.CollectRows(rs, func(r pgx.CollectableRow) (auditRow, error) {
		var a auditRow
		err := r.Scan(&a.ID, &a.ActorID, &a.TargetID, &a.Action, &a.TargetType, &a.Path, &a.IP, &a.UA,
			&a.Status, &a.Payload, &a.Response, &a.RowHash, &a.PrevHash)
		return a, err
	})
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i < len(out); i++ {
		if out[i].PrevHash == nil || out[i-1].RowHash == nil || *out[i].PrevHash != *out[i-1].RowHash {
			t.Errorf("catena spezzata alla riga %d", out[i].ID)
		}
	}
	return out
}

func rowDiff(a, b auditRow) string {
	a.ID, b.ID = 0, 0
	a.RowHash, b.RowHash, a.PrevHash, b.PrevHash = nil, nil, nil, nil
	if reflect.DeepEqual(a, b) {
		return ""
	}
	ja, _ := json.Marshal(a)
	jb, _ := json.Marshal(b)
	return fmt.Sprintf("\n 1.x %s\n  Go %s", ja, jb)
}

func countAudit(t *testing.T, pool *pgxpool.Pool) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM audit_log`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func waitAudit(t *testing.T, pool *pgxpool.Pool, want int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for countAudit(t, pool) < want {
		if time.Now().After(deadline) {
			t.Fatalf("la 1.x non ha scritto la riga di audit (%d)", want)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// ---------------------------------------------------------------------------
// Confronti delle risposte
// ---------------------------------------------------------------------------

func compareJSON(t *testing.T, name string, node *nodeServer, goc *client, token, path string, check func(map[string]any)) {
	t.Helper()
	n := node.do(t, "GET", path, token, nil, "")
	g := goc.do(t, "GET", path, token, nil, "")
	if n.status != 200 || g.status != 200 {
		t.Errorf("%s: stato 1.x %d, Go %d: %s", name, n.status, g.status, g.body)
		return
	}
	if !bytes.Equal(n.body, g.body) {
		// Stesso JSON ma byte diversi è comunque una differenza da segnalare.
		if sameJSON(n.body, g.body) {
			t.Errorf("%s: stesso JSON, byte diversi:\n 1.x %s\n  Go %s", name, abbrev(n.body), abbrev(g.body))
		} else {
			t.Errorf("%s: risposte diverse:\n 1.x %s\n  Go %s", name, abbrev(n.body), abbrev(g.body))
		}
	}
	if check != nil {
		var v map[string]any
		_ = json.Unmarshal(g.body, &v)
		check(v)
	}
}

// securityHeaders sono gli header che devono coincidere byte per byte.
var securityHeaders = []string{
	"Content-Security-Policy", "Cross-Origin-Opener-Policy", "Cross-Origin-Resource-Policy",
	"Origin-Agent-Cluster", "Referrer-Policy", "X-Content-Type-Options", "X-Dns-Prefetch-Control",
	"X-Download-Options", "X-Frame-Options", "X-Permitted-Cross-Domain-Policies", "X-Xss-Protection",
	"Reporting-Endpoints", "Permissions-Policy", "Strict-Transport-Security", "RateLimit-Policy",
}

func compareHeaders(t *testing.T, n, g http.Header) {
	t.Helper()
	for _, h := range securityHeaders {
		if n.Get(h) != g.Get(h) {
			t.Errorf("header %s: 1.x %q, Go %q", h, n.Get(h), g.Get(h))
		}
	}
	re := regexp.MustCompile(`^limit=5000, remaining=\d+, reset=\d+$`)
	if !re.MatchString(n.Get("RateLimit")) || !re.MatchString(g.Get("RateLimit")) {
		t.Errorf("RateLimit: 1.x %q, Go %q", n.Get("RateLimit"), g.Get("RateLimit"))
	}
	if n.Get("X-Request-Id") == "" || g.Get("X-Request-Id") == "" {
		t.Error("X-Request-Id mancante")
	}
	var onlyN, onlyG []string
	for k := range n {
		if _, ok := g[k]; !ok {
			onlyN = append(onlyN, k)
		}
	}
	for k := range g {
		if _, ok := n[k]; !ok {
			onlyG = append(onlyG, k)
		}
	}
	sort.Strings(onlyN)
	sort.Strings(onlyG)
	t.Logf("header uguali: %d; solo 1.x: %v; solo Go: %v", len(securityHeaders)+2, onlyN, onlyG)
}

func sameJSON(a, b []byte) bool {
	var x, y any
	return json.Unmarshal(a, &x) == nil && json.Unmarshal(b, &y) == nil && reflect.DeepEqual(x, y)
}

func abbrev(b []byte) string {
	if len(b) > 600 {
		return string(b[:600]) + "…"
	}
	return string(b)
}

func firstLine(b []byte) string {
	s, _, _ := strings.Cut(string(b), "\n")
	if len(s) > 120 {
		s = s[:120]
	}
	return s
}

// ---------------------------------------------------------------------------
// Client HTTP e risposta registrata
// ---------------------------------------------------------------------------

// risposta è una risposta HTTP letta per intero.
type risposta struct {
	status int
	header http.Header
	body   []byte
}

// replay è l'handler Go: restituisce l'ultima risposta della 1.x.
type replay struct {
	mu  sync.Mutex
	res risposta
}

func (p *replay) set(r risposta) { p.mu.Lock(); p.res = r; p.mu.Unlock() }

func (p *replay) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	_, _ = io.Copy(io.Discard, r.Body)
	p.mu.Lock()
	res := p.res
	p.mu.Unlock()
	if ct := res.header.Get("Content-Type"); ct != "" {
		w.Header().Set("Content-Type", ct)
	}
	w.WriteHeader(res.status)
	_, _ = w.Write(res.body)
}

type client struct {
	base, host, origin string
	http               http.Client
}

func (c *client) name() string {
	if c.host == "" {
		return "1.x"
	}
	return "Go"
}

func (c *client) do(t *testing.T, method, path, token string, body any, origin string) risposta {
	t.Helper()
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, c.base+path, rd)
	if err != nil {
		t.Fatal(err)
	}
	if c.host != "" {
		req.Host = c.host
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (confronto 1.x)")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	c.http.Timeout = 30 * time.Second
	res, err := c.http.Do(req)
	if err != nil {
		t.Fatalf("%s %s %s: %v", c.name(), method, path, err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return risposta{status: res.StatusCode, header: res.Header, body: b}
}

func port(rawURL string) string {
	u, _ := url.Parse(rawURL)
	return u.Port()
}

// ---------------------------------------------------------------------------
// Server Node della 1.x su PostgreSQL
// ---------------------------------------------------------------------------

const nodeJWTSecret = "confronto-1x-segreto-jwt-lungo-almeno-32-caratteri"

type nodeServer struct {
	client
}

func (n *nodeServer) login(t *testing.T, email, password string) string {
	t.Helper()
	res := n.do(t, "POST", "/api/auth/login", "", map[string]string{"email": email, "password": password}, n.origin)
	var b struct {
		Token string `json:"token"`
	}
	if res.status != 200 || json.Unmarshal(res.body, &b) != nil {
		t.Fatalf("login 1.x %s: %d %s", email, res.status, res.body)
	}
	return b.Token
}

// emptyDB crea un database vuoto (lo schema lo crea la 1.x con
// sequelize.sync) e restituisce un pool Go collegato.
func emptyDB(t *testing.T, dsn string) (*pgxpool.Pool, *pgx.ConnConfig) {
	t.Helper()
	ctx := context.Background()
	admin, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	name := "confronto_mw_" + strings.ReplaceAll(uuid.NewV4().String()[:8], "-", "")
	ident := pgx.Identifier{name}.Sanitize()
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+ident); err != nil {
		t.Fatal(err)
	}
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.Database = name
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		pool.Close()
		_, _ = admin.Exec(context.Background(), "DROP DATABASE IF EXISTS "+ident+" WITH (FORCE)")
		_ = admin.Close(context.Background())
	})
	return pool, cfg.ConnConfig
}

// applyTenantExtras porta lo schema creato dalla 1.x (sequelize.sync) allo
// schema dei tenant della 2.0: applica la sezione Up delle migrazioni dalla
// 00002 in poi, scritte per rigirare su uno schema della 1.x (IF NOT EXISTS).
// Senza, le tabelle che il Go legge a ogni richiesta (ruoli e permessi,
// 00004) non esistono.
func applyTenantExtras(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	entries, err := tenantmigrations.FS.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		name := e.Name()
		if !strings.HasSuffix(name, ".sql") || strings.HasPrefix(name, "00001_") {
			continue
		}
		raw, err := tenantmigrations.FS.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		up := string(raw)
		if i := strings.Index(up, "-- +goose Down"); i >= 0 {
			up = up[:i]
		}
		up = strings.Replace(up, "-- +goose Up", "", 1)
		if _, err := pool.Exec(context.Background(), up); err != nil {
			t.Fatalf("migrazione %s sullo schema della 1.x: %v", name, err)
		}
	}
}

// startNodeScript è e2e/fixtures/start-e2e.js con una correzione: il seed
// E2E crea la «Sala concerti» con type 'concerto', che PostgreSQL rifiuta
// (non è nell'enum; SQLite non controlla). Qui diventa 'aula_concerti', come
// nel seed Go.
const startNodeScript = `
const path = require('node:path');
const root = process.argv[2];
const backend = path.join(root, 'backend');
process.chdir(backend);
(async () => {
  const models = require(path.join(backend, 'models'));
  const create = models.Room.create.bind(models.Room);
  models.Room.create = (v, o) => create(v && v.type === 'concerto' ? { ...v, type: 'aula_concerti' } : v, o);
  const { buildApp } = require(path.join(backend, 'app'));
  const { seedE2E } = require(path.join(root, 'e2e', 'fixtures', 'seed-e2e'));
  await models.sequelize.sync({ force: true });
  await seedE2E();
  buildApp({ serveFrontend: false }).listen(Number(process.env.PORT), () => console.log('[1.x] in ascolto'));
})().catch((err) => {
  console.error('[1.x] avvio fallito:', err);
  process.exit(1);
});
`

// startNode avvia la 1.x (Express, NODE_ENV=development) sul database db.
func startNode(t *testing.T, db *pgx.ConnConfig) *nodeServer {
	t.Helper()
	nodeBin, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node non trovato")
	}
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "backend", "node_modules")); err != nil {
		t.Skip("backend/node_modules assente")
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	p := l.Addr().(*net.TCPAddr).Port
	_ = l.Close()

	ctx, cancel := context.WithCancel(context.Background())
	script := filepath.Join(t.TempDir(), "start-1x.js")
	if err := os.WriteFile(script, []byte(startNodeScript), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, nodeBin, script, root)
	cmd.Dir = root
	cmd.Env = append(os.Environ(),
		"NODE_ENV=development", // origin guard, rate limit e audit attivi come in produzione
		"PORT="+strconv.Itoa(p),
		"DB_DIALECT=postgres",
		"DB_HOST="+db.Host,
		"DB_PORT="+strconv.Itoa(int(db.Port)),
		"DB_NAME="+db.Database,
		"DB_USER="+db.User,
		"DB_PASSWORD="+db.Password,
		"DB_LOGGING=false",
		"DB_SEED=false",
		"DB_ALLOW_DESTRUCTIVE=1", // database usa e getta creato da emptyDB
		"JWT_SECRET="+nodeJWTSecret,
		"SESSION_SECRET=confronto",
		"BCRYPT_COST=4",
		"RATE_LIMIT_API_PER_MIN=5000",
		"LOG_LEVEL=silent",
		"TZ=Europe/Rome",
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
		t.Fatal(err)
	}
	exited := make(chan struct{})
	go func() { _ = cmd.Wait(); close(exited) }()
	t.Cleanup(func() {
		cancel()
		<-exited
		_ = logFile.Close()
		if t.Failed() {
			if out, err := os.ReadFile(logFile.Name()); err == nil {
				s := string(out)
				if len(s) > 4000 {
					s = s[len(s)-4000:]
				}
				t.Logf("log della 1.x:\n%s", s)
			}
		}
	})
	base := "http://127.0.0.1:" + strconv.Itoa(p)
	n := &nodeServer{client: client{base: base, origin: base}}
	deadline := time.Now().Add(90 * time.Second)
	for {
		res, err := http.Get(base + "/api/health")
		if err == nil {
			_ = res.Body.Close()
			if res.StatusCode == 200 {
				return n
			}
		}
		select {
		case <-exited:
			t.Fatal("la 1.x è terminata all'avvio")
		default:
		}
		if time.Now().After(deadline) {
			t.Fatalf("la 1.x non risponde: %v", err)
		}
		time.Sleep(300 * time.Millisecond)
	}
}
