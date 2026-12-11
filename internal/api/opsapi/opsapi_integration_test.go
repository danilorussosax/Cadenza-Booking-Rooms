package opsapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit/confronto"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/opsapi"
)

// mailSeed mette in mail_outbox n mail in attesa (la più vecchia del
// 2026-01-01), una inviata e una morta.
func mailSeed(pending int) string {
	s := confronto.SeedUsers
	for i := range pending {
		s += `INSERT INTO mail_outbox (id, kind, "to", subject, "bodyHtml", status, "nextAttemptAt", "createdAt", "updatedAt") VALUES
		  (gen_random_uuid(), 'test', 'x@test.local', 's', 'b', 'pending', now(), '2026-01-01'::timestamptz + interval '` + string(rune('0'+i)) + ` hours', now());`
	}
	return s + `INSERT INTO mail_outbox (id, kind, "to", subject, "bodyHtml", status, "nextAttemptAt", "createdAt", "updatedAt") VALUES
	  (gen_random_uuid(), 'test', 'x@test.local', 's', 'b', 'sent', now(), now(), now()),
	  (gen_random_uuid(), 'test', 'x@test.local', 's', 'b', 'dead', now(), now(), now());`
}

func newEnv(t *testing.T, deps opsapi.Deps, seed string) *confronto.GoEnv {
	t.Helper()
	return confronto.NewGoEnv(t, func(mux *http.ServeMux, authenticate func(http.Handler) http.Handler) {
		deps.Authenticate = authenticate
		opsapi.Register(mux, deps)
	}, seed)
}

var now = time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)

// TestIntegrazionePermessiESentry: solo admin approvati; Sentry assente.
func TestIntegrazionePermessiESentry(t *testing.T) {
	env := newEnv(t, opsapi.Deps{}, confronto.SeedUsers)
	for _, r := range []struct{ method, path string }{
		{"GET", "/api/admin/ops/snapshot"}, {"GET", "/api/admin/ops/slow-queries"},
		{"GET", "/api/admin/ops/slow-queries/aggregate"}, {"POST", "/api/admin/_sentry/test"},
	} {
		for who, want := range map[string]int{"": 401, "studente": 403, "pending": 403} {
			if res := env.Do(t, r.method, r.path, who, nil); res.Status != want {
				t.Errorf("%s %s come %q: %d, atteso %d", r.method, r.path, who, res.Status, want)
			}
		}
	}
	res := env.Do(t, "POST", "/api/admin/_sentry/test", "admin", nil)
	if res.Status != 503 || string(res.Body) != `{"ok":false,"message":"Sentry non inizializzato (SENTRY_DSN non impostato)"}` {
		t.Errorf("sentry: %d %s", res.Status, res.Body)
	}
}

// TestIntegrazioneSnapshotPerIstituto (SaaS, Deps senza Host, Backups e
// Schedulers): ogni istituto vede il suo database e la sua coda delle
// mail; macchina, backup e turni del worker non sono esposti anche se ci
// sono; cache e force.
func TestIntegrazioneSnapshotPerIstituto(t *testing.T) {
	clock := now
	deps := opsapi.Deps{Now: func() time.Time { return clock }, StartedAt: now.Add(-90 * time.Second)}
	a := newEnv(t, deps, mailSeed(3)+leaseSeed)
	b := newEnv(t, deps, mailSeed(0)+`CREATE TABLE solo_b (id int); INSERT INTO solo_b SELECT generate_series(1, 500); ANALYZE solo_b;`)

	snap := func(env *confronto.GoEnv, q string) map[string]any {
		t.Helper()
		return env.JSON(t, "GET", "/api/admin/ops/snapshot"+q, "admin", nil, 200)
	}
	sa, sb := snap(a, ""), snap(b, "")

	mail := func(m map[string]any) string { j, _ := json.Marshal(m["mailOutbox"]); return string(j) }
	if got := mail(sa); got != `{"dead":1,"oldestPendingAgeSec":86400,"oldestPendingAt":"2026-01-01T00:00:00.000Z","pending":3,"sent":1,"total":5}` {
		t.Errorf("mailOutbox A: %s", got)
	}
	if got := mail(sb); got != `{"dead":1,"oldestPendingAgeSec":null,"oldestPendingAt":null,"pending":0,"sent":1,"total":2}` {
		t.Errorf("mailOutbox B: %s", got)
	}

	tables := func(m map[string]any) []string {
		var out []string
		for _, x := range m["postgres"].(map[string]any)["topTables"].([]any) {
			out = append(out, x.(map[string]any)["table"].(string))
		}
		return out
	}
	// Le statistiche delle tabelle arrivano in modo asincrono: si
	// riprova senza cache per qualche secondo.
	for i := 0; i < 30 && (len(tables(sb)) == 0 || tables(sb)[0] != "solo_b"); i++ {
		time.Sleep(200 * time.Millisecond)
		sb = snap(b, "?force=1")
	}
	if tb := tables(sb); len(tb) == 0 || tb[0] != "solo_b" {
		t.Errorf("tabelle di B: %v", tb)
	}
	for _, name := range tables(sa) {
		if name == "solo_b" {
			t.Errorf("A vede una tabella di B: %v", tables(sa))
		}
	}
	pg := sa["postgres"].(map[string]any)
	if pg["dialect"] != "postgres" || pg["available"] != true || pg["dbSizeBytes"].(float64) <= 0 {
		t.Errorf("postgres A: %v", pg)
	}
	if c := pg["connections"].(map[string]any); c["total"].(float64) < 1 {
		t.Errorf("connessioni A: %v", c)
	}
	vps := sa["vps"].(map[string]any)
	if vps["hostname"] != "" || vps["disk"] != nil || vps["processUptimeSec"].(float64) != 90 {
		t.Errorf("vps: %v", vps)
	}
	if vps["uptimeSec"].(float64) != 0 || jsonOf(vps["memory"]) != `{"freeBytes":0,"totalBytes":0,"usedBytes":0,"usedPercent":null}` {
		t.Errorf("vps esposta: %v", vps)
	}
	if sa["backups"].(map[string]any)["error"] != "Backup gestiti dalla piattaforma: stato non disponibile per l'istituto" {
		t.Errorf("backups: %v", sa["backups"])
	}
	if s := sa["schedulers"].([]any); len(s) != 0 {
		t.Errorf("schedulers: %v", s)
	}

	// Cache: entro 5 s lo stesso snapshot, anche se la coda cambia; force
	// la salta.
	if _, err := a.Pool.Exec(context.Background(), `UPDATE mail_outbox SET status = 'sent'`); err != nil {
		t.Fatal(err)
	}
	clock = now.Add(2 * time.Second)
	if got := mail(snap(a, "")); got != mail(sa) {
		t.Errorf("cache: %s", got)
	}
	if got := mail(snap(a, "?force=1")); got != `{"dead":0,"oldestPendingAgeSec":null,"oldestPendingAt":null,"pending":0,"sent":5,"total":5}` {
		t.Errorf("force: %s", got)
	}
}

// TestIntegrazioneQueryLenteNonDisponibili: senza pg_stat_statements
// caricata (anche con l'estensione creata nel database) la risposta è
// quella della 1.x a buffer vuoto.
func TestIntegrazioneQueryLenteNonDisponibili(t *testing.T) {
	env := newEnv(t, opsapi.Deps{Now: func() time.Time { return now }, StartedAt: now}, confronto.SeedUsers)
	var loaded bool
	_ = env.Pool.QueryRow(context.Background(), `SELECT current_setting('shared_preload_libraries') LIKE '%pg_stat_statements%'`).Scan(&loaded)
	if loaded {
		t.Skip("pg_stat_statements caricata in questo cluster: il caso «non disponibile» non si riproduce")
	}
	if _, err := env.Pool.Exec(context.Background(), `CREATE EXTENSION IF NOT EXISTS pg_stat_statements`); err != nil {
		t.Logf("estensione non creata (%v): solo il caso senza vista", err)
	}
	const stats = `{"thresholdMs":500,"bufferSize":500,"bufferUsed":0,"observed":0,"recorded":0,"startedAt":"2026-01-02T00:00:00.000Z"}`
	for path, want := range map[string]string{
		"/api/admin/ops/slow-queries?limit=10&since=24h":                    `{"items":[],"stats":` + stats + `}`,
		"/api/admin/ops/slow-queries/aggregate?by=route&since=24h&limit=10": `{"aggregate":[],"by":"route","stats":` + stats + `}`,
		"/api/admin/ops/slow-queries/aggregate?by=altro":                    `{"aggregate":[],"by":"route","stats":` + stats + `}`,
	} {
		res := env.Do(t, "GET", path, "admin", nil)
		if res.Status != 200 || string(res.Body) != want {
			t.Errorf("%s: %d %s\natteso %s", path, res.Status, res.Body, want)
		}
	}
}
