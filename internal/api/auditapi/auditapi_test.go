package auditapi

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/audit"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/reqctx"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/testpg"
)

func TestJSNumber(t *testing.T) {
	casi := map[string]float64{"": 0, " 12 ": 12, "0x1F": 31, "1e2": 100, "-0": 0, "0.5": 0.5, "+3": 3, "0b11": 3, ".5": 0.5, "5.": 5}
	for in, want := range casi {
		if got := jsNumber(in); got != want {
			t.Errorf("Number(%q) = %v, want %v", in, got, want)
		}
	}
	for _, in := range []string{"12abc", "+0x10", "1_000", "abc", "1e", "--1"} {
		if got := jsNumber(in); !math.IsNaN(got) {
			t.Errorf("Number(%q) = %v, want NaN", in, got)
		}
	}
	if !math.IsInf(jsNumber("-Infinity"), -1) || jsParseFloat("12abc") != 12 || jsParseFloat(" 1e3x") != 1000 ||
		!math.IsNaN(jsParseFloat("x1")) || jsParseFloat("0x10") != 0 {
		t.Error("Infinity / parseFloat")
	}
}

func TestParseIntParam(t *testing.T) {
	type caso struct {
		in   []string
		want float64
		ok   bool
	}
	for _, c := range []caso{
		{nil, 0, false}, {[]string{"3"}, 3, true}, {[]string{"2.7"}, 2, true}, {[]string{"0"}, 0, false},
		{[]string{"-5"}, 1, true}, {[]string{"0.5"}, 1, true}, {[]string{"999"}, 200, true},
		{[]string{"abc"}, 0, false}, {[]string{"1", "2"}, 0, false}, {[]string{"Infinity"}, 0, false},
	} {
		got, ok := parseIntParam(c.in, 1, 200)
		if got != c.want || ok != c.ok {
			t.Errorf("parseIntParam(%q) = %v %v", c.in, got, ok)
		}
	}
}

func TestParseJSDate(t *testing.T) {
	rome, _ := time.LoadLocation("Europe/Rome")
	// Valori di new Date(s).toISOString() in Node con TZ=Europe/Rome.
	casi := map[string]string{
		"2026-02-30":                  "2026-03-02T00:00:00.000Z",
		"2026-12-10":                  "2026-12-10T00:00:00.000Z",
		"2026-12":                     "2026-12-01T00:00:00.000Z",
		"2026":                        "2026-01-01T00:00:00.000Z",
		"2026-12-10T10:00":            "2026-12-10T09:00:00.000Z",
		"2026-12-10 10:00":            "2026-12-10T09:00:00.000Z",
		"2026-12-10T24:00":            "2026-12-10T23:00:00.000Z",
		"2026-12-10Z":                 "2026-12-10T00:00:00.000Z",
		"2026-12-10T10:00:00.123456Z": "2026-12-10T10:00:00.123Z",
		"2026-12-10t10:00z":           "2026-12-10T10:00:00.000Z",
		"+002026-12-10":               "2026-12-10T00:00:00.000Z",
		"2026-12-10T10:00+0100":       "2026-12-10T09:00:00.000Z",
		"2026-07-01T10:00:00+02:00":   "2026-07-01T08:00:00.000Z",
	}
	for in, want := range casi {
		d, ok := parseJSDate(in, rome)
		if !ok || d.UTC().Format("2006-01-02T15:04:05.000Z") != want {
			t.Errorf("new Date(%q) = %v %v, want %s", in, d.UTC(), ok, want)
		}
	}
	for _, in := range []string{"2026-12-10T24:01", "2026-12-10T10", "abc", "2026-13-01", "2026-1-5"} {
		if _, ok := parseJSDate(in, rome); ok {
			t.Errorf("new Date(%q) accettata", in)
		}
	}
}

// fakeAuth autentica come l'utente indicato da X-Test-User ("admin:<id>").
func fakeAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		role, id, ok := strings.Cut(r.Header.Get("X-Test-User"), ":")
		if !ok {
			http.Error(w, `{"error":"Token mancante"}`, http.StatusUnauthorized)
			return
		}
		uid := int64(len(id))
		next.ServeHTTP(w, r.WithContext(auth.ContextWithIdentity(r.Context(), auth.Identity{User: auth.User{ID: uid, Role: role, Status: auth.StatusApproved}})))
	})
}

func get(t *testing.T, h http.Handler, pool *pgxpool.Pool, path, user string) (int, map[string]any, string) {
	t.Helper()
	r := httptest.NewRequest("GET", path, nil)
	if user != "" {
		r.Header.Set("X-Test-User", user)
	}
	r = r.WithContext(reqctx.WithTenantDB(r.Context(), pool))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	var body map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	return rec.Code, body, rec.Body.String()
}

func TestIntegrazioneAuditAPI(t *testing.T) {
	pool := testpg.TenantDB(t)
	ctx := context.Background()
	var alive, gone int64
	for i, q := range []string{
		`INSERT INTO users (email, "firstName", "lastName", role, "createdAt", "updatedAt") VALUES ('a@x', 'Ada', 'L', 'admin', now(), now()) RETURNING id`,
		`INSERT INTO users (email, "firstName", "lastName", role, "createdAt", "updatedAt", "deletedAt") VALUES ('b@x', 'Bo', 'C', 'docente', now(), now(), now()) RETURNING id`,
	} {
		dst := []*int64{&alive, &gone}[i]
		if err := pool.QueryRow(ctx, q).Scan(dst); err != nil {
			t.Fatal(err)
		}
	}
	base := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	add := func(i int, actor *int64, method, typ string, target *int64, path string) {
		_, _, err := audit.Append(ctx, pool, audit.Entry{Record: audit.Record{
			ActorID: actor, Action: method, TargetType: typ, TargetID: target, Path: path, StatusCode: 200,
			Payload: audit.ObjectValue(audit.Member{Key: "i", Val: audit.NumberValue(float64(i))},
				audit.Member{Key: "s", Val: audit.StringValue("<&> ")}),
		}}, base.Add(time.Duration(i)*time.Hour))
		if err != nil {
			t.Fatal(err)
		}
	}
	seven := int64(7)
	add(0, &alive, "POST", "room", nil, "/api/structure/rooms")
	add(1, &alive, "PUT", "room", &seven, "/api/structure/rooms/7")
	add(2, &gone, "DELETE", "course", &seven, "/api/courses/7")
	add(3, nil, "PATCH", "user", nil, "/api/users/1_x%")

	mux := http.NewServeMux()
	Register(mux, Deps{Authenticate: fakeAuth})

	if code, _, _ := get(t, mux, pool, "/api/admin/audit-log", ""); code != 401 {
		t.Errorf("anonimo = %d", code)
	}
	if code, _, _ := get(t, mux, pool, "/api/admin/audit-log", "docente:1"); code != 403 {
		t.Errorf("docente = %d", code)
	}
	code, body, raw := get(t, mux, pool, "/api/admin/audit-log/", "admin:1")
	if code != 200 || body["total"] != float64(4) || body["page"] != float64(1) || body["pageSize"] != float64(50) || body["totalPages"] != float64(1) {
		t.Fatalf("elenco = %d %s", code, raw)
	}
	entries := body["entries"].([]any)
	first := entries[0].(map[string]any)
	if first["action"] != "PATCH" || first["actor"] != nil || entries[3].(map[string]any)["actor"].(map[string]any)["firstName"] != "Ada" {
		t.Errorf("ordine o actor: %s", raw)
	}
	// L'autore soft-deleted non compare (paranoid nella 1.x).
	if entries[1].(map[string]any)["actor"] != nil || entries[1].(map[string]any)["actorId"] != float64(gone) {
		t.Errorf("autore cancellato: %v", entries[1])
	}
	// payload come JSON.stringify: niente escape di <, > e U+2028.
	if !strings.Contains(raw, `"payload":{"i":3,"s":"<&>`+" "+`"}`) {
		t.Errorf("payload serializzato diversamente da Node: %s", raw)
	}
	// Chiavi nell'ordine del modello Sequelize.
	if i, j := strings.Index(raw, `"rowHash"`), strings.Index(raw, `"createdAt"`); i < 0 || j < i {
		t.Errorf("ordine delle chiavi: %s", raw[:300])
	}

	filtri := map[string]float64{
		"?action=put": 1,
		"?action=GET": 4,
		"?actorId=" + strconv.FormatInt(alive, 10): 2,
		"?actorId=abc":                           4,
		"?actorId=1&actorId=2":                   4,
		"?targetType=room&targetId=7":            1,
		"?targetId=0x7":                          2,
		"?dateFrom=2026-12-01T11:00:00Z":         3,
		"?dateTo=2026-12-01T11:00:00.000Z":       2,
		"?dateFrom=nonvalida":                    4,
		"?q=COURSES":                             1,
		"?q=1_x":                                 1,
		"?q=%25":                                 4, // % non è protetto, come nella 1.x
		"?pageSize=1&page=3":                     4,
		"?actorId=99999999999999999999999":       0,
		"?targetType=" + strings.Repeat("x", 60): 0,
	}
	for q, want := range filtri {
		code, body, raw := get(t, mux, pool, "/api/admin/audit-log"+q, "admin:1")
		if code != 200 || body["total"] != want {
			t.Errorf("%s: %d total=%v, want %v (%s)", q, code, body["total"], want, raw[:min(200, len(raw))])
		}
	}
	_, body, _ = get(t, mux, pool, "/api/admin/audit-log?pageSize=1&page=3", "admin:1")
	if len(body["entries"].([]any)) != 1 || body["totalPages"] != float64(4) || body["entries"].([]any)[0].(map[string]any)["action"] != "PUT" {
		t.Errorf("paginazione: %v", body)
	}

	_, body, raw = get(t, mux, pool, "/api/admin/audit-log/target-types", "admin:1")
	if raw != `{"targetTypes":["course","room","user"]}` {
		t.Errorf("target-types = %s", raw)
	}
	_, _, raw = get(t, mux, pool, "/api/admin/audit-log/verify-integrity", "admin:1")
	if raw != `{"ok":true,"scanned":4,"issuesCount":0,"tamperingCount":0,"issues":[]}` {
		t.Errorf("verify = %s", raw)
	}
	_, _, raw = get(t, mux, pool, "/api/admin/audit-log/verify-integrity?limit=2", "admin:1")
	if !strings.Contains(raw, `"scanned":2`) {
		t.Errorf("verify limit = %s", raw)
	}
	if _, err := pool.Exec(ctx, `UPDATE audit_log SET "statusCode" = 201 WHERE path = '/api/courses/7'`); err != nil {
		t.Fatal(err)
	}
	_, body, raw = get(t, mux, pool, "/api/admin/audit-log/verify-integrity", "admin:1")
	if body["ok"] != false || body["tamperingCount"] != float64(1) ||
		!strings.Contains(raw, `"type":"hash_mismatch"`) || !strings.Contains(raw, `"message":"rowHash ricalcolato non corrisponde`) {
		t.Errorf("verify dopo manomissione = %s", raw)
	}
}
