package opsapi

import (
	"encoding/json"
	"net/url"
	"testing"
	"time"
)

// TestStatisticheDisponibili: con pg_stat_statements le istruzioni oltre
// la soglia (tempo massimo) diventano le voci, dalla più lenta, con le
// statistiche della finestra; un filtro per rotta non trova nulla.
func TestStatisticheDisponibili(t *testing.T) {
	started := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	window := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
	h := &handlers{threshold: 500 * time.Millisecond, started: started}
	stmts := []statement{
		{Query: "SELECT 1", Calls: 100, Total: 10, Mean: 0.1, Min: 0.05, Max: 0.4},
		{Query: `SELECT * FROM bookings WHERE "userId" = $1`, Calls: 7, Total: 2100, Mean: 300, Min: 10, Max: 650.4},
		{Query: "UPDATE rooms SET name = 'x' WHERE id = 3", Calls: 2, Total: 1800, Mean: 900, Min: 800, Max: 1000.5},
	}
	d := h.classify(stmts, &window, true)
	b, _ := json.Marshal(recentItems(d, url.Values{"since": {"24h"}}, 50))
	want := `[{"at":"2026-12-01T08:00:00.000Z","durationMs":1001,"sql":"UPDATE rooms SET name = ? WHERE id = ?","pattern":"UPDATE rooms SET name = ? WHERE id = ?","model":null,"route":null,"method":null,"userId":null,"requestId":null},` +
		`{"at":"2026-12-01T08:00:00.000Z","durationMs":650,"sql":"SELECT * FROM bookings WHERE \"userId\" = $?","pattern":"SELECT * FROM bookings WHERE \"userId\" = $?","model":null,"route":null,"method":null,"userId":null,"requestId":null}]`
	if string(b) != want {
		t.Errorf("voci:\n got %s\nwant %s", b, want)
	}
	if got := recentItems(d, url.Values{}, 1); len(got) != 1 || got[0].DurationMs != 1001 {
		t.Errorf("limit 1: %+v", got)
	}
	for _, q := range []url.Values{{"route": {"/api/x"}}, {"route": {"a", "b"}}} {
		if got := recentItems(d, q, 50); len(got) != 0 {
			t.Errorf("route %v: %+v", q, got)
		}
	}
	if got := recentItems(d, url.Values{"route": {""}}, 50); len(got) != 2 {
		t.Errorf("route vuota: %d voci", len(got))
	}
	s, _ := json.Marshal(h.stats(d))
	if want := `{"thresholdMs":500,"bufferSize":500,"bufferUsed":2,"observed":109,"recorded":9,"startedAt":"2026-12-01T08:00:00.000Z"}`; string(s) != want {
		t.Errorf("stats %s, attese %s", s, want)
	}
	// Senza statistiche: buffer vuoto dall'avvio del processo.
	s, _ = json.Marshal(h.stats(h.classify(nil, nil, false)))
	if want := `{"thresholdMs":500,"bufferSize":500,"bufferUsed":0,"observed":0,"recorded":0,"startedAt":"2026-01-01T00:00:00.000Z"}`; string(s) != want {
		t.Errorf("stats senza statistiche %s", s)
	}
}

func TestNormalizeSQL(t *testing.T) {
	for in, want := range map[string]string{
		`Executing (default): SELECT * FROM users WHERE email = 'a''b@x' AND id = 42 AND ok = TRUE`: `SELECT * FROM users WHERE email = ? AND id = ? AND ok = ?`,
		`SELECT $1, $22 FROM t WHERE x IS NULL`:                                                     `SELECT $?, $? FROM t WHERE x IS ?`,
	} {
		if got := normalizeSQL(in); got != want {
			t.Errorf("normalizeSQL(%q) = %q, atteso %q", in, got, want)
		}
	}
	long := normalizeSQL(string(make([]rune, 2000)))
	if n := len([]rune(long)); n != maxSQLStored {
		t.Errorf("lunghezza %d", n)
	}
	if p := pattern(long); len([]rune(p)) != patternLen {
		t.Errorf("pattern di %d caratteri", len([]rune(p)))
	}
}

func TestParseLimit(t *testing.T) {
	for _, c := range []struct {
		q    string
		want int
	}{
		{"", 50}, {"limit=10", 10}, {"limit=0", 50}, {"limit=-5", 1}, {"limit=0.5", 1}, {"limit=2.9", 2},
		{"limit=abc", 50}, {"limit=9999", 500}, {"limit=7x", 7}, {"limit=1&limit=2", 50}, {"limit=Infinity", 50},
	} {
		q, _ := url.ParseQuery(c.q)
		if got := parseLimit(q, "limit", 50, 500); got != c.want {
			t.Errorf("%q → %d, atteso %d", c.q, got, c.want)
		}
	}
}

// TestAggregate: gruppi per pattern o in «(none)», stime dei percentili
// fra minimo e massimo, ordine per p95.
func TestAggregate(t *testing.T) {
	slow := []statement{
		{Query: "SELECT * FROM bookings WHERE id = $1", Calls: 10, Total: 6000, Mean: 600, Min: 100, Max: 2000, Stddev: 300},
		{Query: "SELECT * FROM bookings WHERE id = $2", Calls: 10, Total: 4000, Mean: 400, Min: 50, Max: 900, Stddev: 100},
		{Query: "UPDATE rooms SET name = $1", Calls: 1, Total: 5000, Mean: 5000, Min: 5000, Max: 5000, Stddev: 0},
	}
	got := aggregate(slow, "pattern")
	b, _ := json.Marshal(got)
	// Le prime due hanno lo stesso pattern ($1 e $2 → $?): media 500,
	// varianza (10·(300²+100²) + 10·(100²+100²)) / 20 = 60000.
	want := `[{"key":"UPDATE rooms SET name = $?","count":1,"avgMs":5000,"p50":5000,"p95":5000,"p99":5000,"maxMs":5000},` +
		`{"key":"SELECT * FROM bookings WHERE id = $?","count":20,"avgMs":500,"p50":500,"p95":903,"p99":1070,"maxMs":2000}]`
	if string(b) != want {
		t.Errorf("per pattern:\n got %s\nwant %s", b, want)
	}
	for _, by := range []string{"route", "model"} {
		rows := aggregate(slow, by)
		if len(rows) != 1 || rows[0].Key != noneKey || rows[0].Count != 21 || rows[0].MaxMs != 5000 {
			t.Errorf("per %s: %+v", by, rows)
		}
	}
	if rows := aggregate(nil, "route"); rows == nil || len(rows) != 0 {
		t.Errorf("senza query: %#v", rows)
	}
}
