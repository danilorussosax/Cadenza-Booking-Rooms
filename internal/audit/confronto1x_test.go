package audit

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// EnvConfronto1x attiva i confronti con il codice Node della 1.x.
const EnvConfronto1x = "CADENZA_CONFRONTO_1X"

// nodeAudit carica le funzioni della 1.x (anche sanitize e summarizeResponse,
// che middleware/audit.js non esporta) e le applica ai casi letti da stdin.
const nodeAudit = `
const path = require('path');
const fs = require('fs');
const Module = require('module');
const backend = process.argv[1];
process.chdir(backend);
const file = path.join(backend, 'middleware', 'audit.js');
const m = new Module(file, module);
m.filename = file;
m.paths = Module._nodeModulePaths(path.dirname(file));
m._compile(fs.readFileSync(file, 'utf8') + '\nmodule.exports.__t = { sanitize, summarizeResponse };', file);
const { matchAudit } = m.exports;
const { sanitize, summarizeResponse } = m.exports.__t;
const { Sequelize } = m.require('sequelize');
const AuditLog = require(path.join(backend, 'models', 'AuditLog'))(new Sequelize({ dialect: 'sqlite', storage: ':memory:', logging: false }));

let input = '';
process.stdin.setEncoding('utf8');
process.stdin.on('data', (d) => (input += d));
process.stdin.on('end', () => {
  const { cases, routes } = JSON.parse(input);
  const out = { cases: [], routes: [] };
  for (const c of cases) {
    const v = JSON.parse(c.raw);
    const payload = sanitize(v);
    const response = summarizeResponse(v);
    const rec = { ...c.record, payload, response };
    out.cases.push({
      stringify: JSON.stringify(v),
      canonical: AuditLog.canonicalString({ payload: v, statusCode: 0 }),
      sanitized: JSON.stringify(payload),
      summary: JSON.stringify(response),
      hash: AuditLog.computeRowHash(rec, c.prev),
    });
  }
  for (const [method, url] of routes) {
    out.routes.push(matchAudit({ method, originalUrl: url }));
  }
  process.stdout.write(JSON.stringify(out));
});
`

type nodeCase struct {
	Raw    string         `json:"raw"`
	Record map[string]any `json:"record"`
	Prev   *string        `json:"prev"`
}

type nodeResult struct {
	Stringify string `json:"stringify"`
	Canonical string `json:"canonical"`
	Sanitized string `json:"sanitized"`
	Summary   string `json:"summary"`
	Hash      string `json:"hash"`
}

// TestIntegrazioneConfronto1xHash confronta, sugli stessi documenti JSON,
// JSON.stringify, stableStringify (canonicalString), sanitize,
// summarizeResponse e computeRowHash della 1.x con le funzioni Go, e
// matchAudit con Match. I casi sono quelli limite scritti a mano più alcune
// migliaia di documenti casuali (numeri qualsiasi, chiavi Unicode,
// surrogati isolati, stringhe lunghe, annidamenti profondi).
func TestIntegrazioneConfronto1xHash(t *testing.T) {
	backend := nodeBackend(t)
	rng := rand.New(rand.NewPCG(1, 2))
	raws := []string{
		`{}`, `[]`, `{"password":"x","newPassword":"y","nested":[{"token":"z"}]}`,
		`{"a":1,"a":2}`, `{"__proto__":{"x":1},"y":2}`, `{"constructor":1}`,
		`{"2":1,"1":2,"b":3,"a":4,"-1":5,"01":6,"4294967295":7,"4294967294":8}`,
		`{"x":"` + strings.Repeat("é", 999) + `😀"}`, `{"x":"` + strings.Repeat("a", 1000) + `"}`,
		`{"x":"\ud800","y":"\udc00\ud800","z":"\u0000\u001f\u007f\u2028<>&'"}`,
		`[1e21,1e-7,-0,0.1,0.30000000000000004,5e-324,1.7976931348623157e308,123e-20,1E400]`,
		`{"room":{"id":7},"message":"ok","code":"X","deleted":0}`, `{"code":false,"deleted":-1}`,
		`{"user":{"id":0},"room":{"id":1}}`, `{"booking":[],"room":{"id":"7"}}`,
		`{"a":{"b":{"c":{"d":{"e":{"f":1}}}}},"l":[[[[[[1]]]]]]}`,
		`{"😀":1,"\ue000":2,"Z":3,"a":4,"é":5,"":6}`,
	}
	for range 3000 {
		raws = append(raws, randomJSON(rng, 0))
	}
	ip := "::ffff:127.0.0.1"
	var cases []nodeCase
	for i, raw := range raws {
		rec := map[string]any{
			"actorId": i % 7, "action": "PUT", "targetType": "room", "targetId": nil,
			"path": "/api/structure/rooms?x=" + strconv.Itoa(i), "statusCode": 200 + i%3,
			"ip": ip, "userAgent": nil,
		}
		if i%2 == 0 {
			rec["targetId"] = i
			rec["userAgent"] = "Mozilla/5.0 é"
		}
		var prev *string
		if i%3 != 0 {
			p := fmt.Sprintf("%064x", i)
			prev = &p
		}
		cases = append(cases, nodeCase{Raw: raw, Record: rec, Prev: prev})
	}
	routes := [][2]string{}
	for _, m := range []string{"GET", "POST", "PUT", "PATCH", "DELETE"} {
		for _, u := range []string{
			"/api/structure/buildings", "/api/structure/buildings/3?x=1", "/api/structure/rooms/4/qr",
			"/api/structure/equipment-templates/2", "/api/structure/import/preview", "/api/users/12/role",
			"/api/users/me/gdpr/export", "/api/admin/audit-log/verify-integrity", "/api/admin/mail-templates/abc",
			"/api/admin/mail-templates/12", "/api/admin/monte-ore/7/approve", "/api/rules/exceptions/9",
			"/api/instruments/5/photo", "/api/bookings/1", "/api/courses/99999999999", "/api/course-levels/3",
			"/api/admin/announcements/4/resend", "/api/structure/module-settings", "/api/admin/quotas/x",
		} {
			routes = append(routes, [2]string{m, u})
		}
	}

	in, err := json.Marshal(map[string]any{"cases": cases, "routes": routes})
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("node", "-e", nodeAudit, backend)
	cmd.Stdin = bytes.NewReader(in)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	outb, err := cmd.Output()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, stderr.String())
	}
	var out struct {
		Cases  []nodeResult      `json:"cases"`
		Routes []json.RawMessage `json:"routes"`
	}
	if err := json.Unmarshal(outb, &out); err != nil {
		t.Fatal(err)
	}

	diff := 0
	for i, c := range cases {
		v, err := ParseJSON([]byte(c.Raw))
		if err != nil {
			t.Fatalf("caso %d: %v", i, err)
		}
		want := out.Cases[i]
		rec := Record{
			Action: "PUT", TargetType: "room", Path: c.Record["path"].(string),
			StatusCode: c.Record["statusCode"].(int), Payload: Sanitize(v), Response: SummarizeResponse(v), IP: &ip,
		}
		a := int64(c.Record["actorId"].(int))
		rec.ActorID = &a
		if id, ok := c.Record["targetId"].(int); ok {
			x := int64(id)
			rec.TargetID = &x
			ua := c.Record["userAgent"].(string)
			rec.UserAgent = &ua
		}
		prev := ""
		if c.Prev != nil {
			prev = *c.Prev
		}
		got := nodeResult{
			Stringify: Stringify(v),
			Canonical: CanonicalString(Record{Payload: v, Response: NullValue()}),
			Sanitized: Stringify(rec.Payload),
			Summary:   Stringify(rec.Response),
			Hash:      RowHash(rec, prev),
		}
		if got != want {
			diff++
			if diff <= 5 {
				t.Errorf("caso %d %s:\n 1.x %+v\n  Go %+v", i, abbrev(c.Raw), want, got)
			}
		}
	}
	for i, r := range routes {
		tg, ok := Match(r[0], r[1])
		var want *struct {
			TargetType string   `json:"targetType"`
			TargetID   *float64 `json:"targetId"`
		}
		if err := json.Unmarshal(out.Routes[i], &want); err != nil {
			t.Fatal(err)
		}
		switch {
		case want == nil && !ok:
		case want == nil || !ok:
			t.Errorf("%s %s: 1.x %s, Go %v %+v", r[0], r[1], out.Routes[i], ok, tg)
		case want.TargetType != tg.Type || !sameID(want.TargetID, tg):
			t.Errorf("%s %s: 1.x %s, Go %+v", r[0], r[1], out.Routes[i], tg)
		}
	}
	t.Logf("%d documenti, %d differenze; %d rotte confrontate", len(cases), diff, len(routes))
}

func sameID(want *float64, tg Target) bool {
	if want == nil {
		return tg.Raw == ""
	}
	return tg.Raw != "" && strconv.FormatFloat(*want, 'f', -1, 64) == strings.TrimLeft(tg.Raw, "0")
}

func abbrev(s string) string {
	if len(s) > 120 {
		return s[:120] + "…"
	}
	return s
}

// nodeBackend restituisce la cartella backend/ della 1.x o salta il test.
func nodeBackend(t *testing.T) string {
	t.Helper()
	if os.Getenv(EnvConfronto1x) != "1" {
		t.Skipf("%s non impostata: confronto con la 1.x saltato", EnvConfronto1x)
	}
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node non trovato")
	}
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			break
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("go.mod non trovato")
		}
		dir = parent
	}
	backend := filepath.Join(dir, "backend")
	if _, err := os.Stat(filepath.Join(backend, "node_modules")); err != nil {
		t.Skip("backend/node_modules assente")
	}
	return backend
}

// ---------------------------------------------------------------------------
// Documenti JSON casuali
// ---------------------------------------------------------------------------

var keyPool = []string{"a", "b", "Z", "id", "password", "token", "message", "code", "deleted", "room", "user",
	"booking", "0", "1", "10", "01", "é", "😀", "\ue000", "", "__proto__", "x y", "a\"b", "newPassword"}

func randomJSON(rng *rand.Rand, depth int) string {
	k := rng.IntN(10)
	if depth > 6 {
		k = rng.IntN(5)
	}
	switch k {
	case 0:
		return "null"
	case 1:
		return strconv.FormatBool(rng.IntN(2) == 0)
	case 2:
		return randomNumber(rng)
	case 3, 4:
		return randomString(rng)
	case 5, 6:
		n := rng.IntN(6)
		if rng.IntN(20) == 0 {
			n = 45 + rng.IntN(15)
		}
		parts := make([]string, n)
		for i := range parts {
			parts[i] = randomJSON(rng, depth+1)
		}
		return "[" + strings.Join(parts, ",") + "]"
	default:
		n := rng.IntN(6)
		parts := make([]string, n)
		for i := range parts {
			key := keyPool[rng.IntN(len(keyPool))]
			kb, _ := json.Marshal(key)
			parts[i] = string(kb) + ":" + randomJSON(rng, depth+1)
		}
		return "{" + strings.Join(parts, ",") + "}"
	}
}

func randomNumber(rng *rand.Rand) string {
	switch rng.IntN(4) {
	case 0:
		return strconv.Itoa(rng.IntN(2000) - 1000)
	case 1:
		f := math.Float64frombits(rng.Uint64())
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return "1"
		}
		return strconv.FormatFloat(f, 'g', -1, 64)
	case 2:
		return strconv.FormatFloat(rng.NormFloat64()*math.Pow10(rng.IntN(60)-30), 'e', rng.IntN(20), 64)
	}
	return fmt.Sprintf("%d.%de%d", rng.IntN(100), rng.IntN(1000), rng.IntN(50)-25)
}

func randomString(rng *rand.Rand) string {
	var b strings.Builder
	b.WriteByte('"')
	n := rng.IntN(12)
	if rng.IntN(10) == 0 {
		n = 990 + rng.IntN(30)
	}
	units := []string{"a", "Z", " ", "é", "😀", `\ud83d`, `\ude00`, `\u0001`, `\n`, `\"`, `\\`, "<", "\u2028", "…", "中"}
	for range n {
		b.WriteString(units[rng.IntN(len(units))])
	}
	b.WriteByte('"')
	return b.String()
}
