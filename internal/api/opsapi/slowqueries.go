package opsapi

import (
	"cmp"
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/jsonx"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// Query lente dell'istituto da pg_stat_statements.
//
// La 1.x tiene in memoria le singole esecuzioni oltre la soglia, con la
// rotta e l'utente che le hanno causate. pg_stat_statements ha invece
// statistiche cumulative per istruzione (chiamate, tempo medio, minimo,
// massimo, deviazione standard) dall'ultimo azzeramento. La corrispondenza
// con le risposte della 1.x è questa:
//
//   - «query lenta» = istruzione del database dell'istituto il cui tempo
//     massimo ha raggiunto la soglia (500 ms di default, come SLOW_QUERY_MS);
//   - items: una voce per istruzione, dalla più lenta (tempo massimo),
//     con durationMs = tempo massimo; at = inizio della finestra delle
//     statistiche (minmax_stats_since da PostgreSQL 17, altrimenti
//     l'ultimo azzeramento); sql e pattern normalizzati come nella 1.x;
//     model, route, method, userId e requestId null (PostgreSQL non li
//     conosce: nella 1.x sono null per le query fuori da una richiesta);
//   - since non filtra: le statistiche non dicono quando è avvenuta
//     l'esecuzione più lenta; route filtra come nella 1.x (nessuna voce ha
//     una rotta, quindi un filtro per rotta dà un elenco vuoto);
//   - aggregate: per pattern raggruppa le istruzioni per pattern, per route
//     e model tutto finisce in «(none)» come le query senza contesto della
//     1.x. count = esecuzioni, avgMs = media, maxMs = massimo; p50/p95/p99
//     non esistono in pg_stat_statements e sono stimati dalla media e dalla
//     deviazione standard (distribuzione normale), limitati fra minimo e
//     massimo;
//   - stats: bufferSize 500 (il massimo di voci), bufferUsed = istruzioni
//     lente, observed = esecuzioni di tutte le istruzioni del database,
//     recorded = esecuzioni delle istruzioni lente, startedAt = inizio della
//     finestra.
//
// Senza pg_stat_statements (estensione non caricata in
// shared_preload_libraries o non creata nel database dell'istituto) la
// risposta è quella della 1.x a buffer vuoto.

const (
	bufferSize     = 500
	maxSQLStored   = 1000
	patternLen     = 80
	noneKey        = "(none)"
	zP95, zP99     = 1.6448536269514722, 2.3263478740408408
	defaultLimit   = 50
	defaultAggrLim = 20
	maxAggrLimit   = 100
)

// statement è una riga di pg_stat_statements (tempi in millisecondi).
type statement struct {
	Query                         string
	Calls                         int64
	Total, Mean, Min, Max, Stddev float64
}

// slowItem è una voce di items (shape della 1.x).
type slowItem struct {
	At         jsonx.Time `json:"at"`
	DurationMs int64      `json:"durationMs"`
	SQL        string     `json:"sql"`
	Pattern    string     `json:"pattern"`
	Model      *string    `json:"model"`
	Route      *string    `json:"route"`
	Method     *string    `json:"method"`
	UserID     *int64     `json:"userId"`
	RequestID  *string    `json:"requestId"`
}

// slowStats è stats della 1.x.
type slowStats struct {
	ThresholdMs int64      `json:"thresholdMs"`
	BufferSize  int        `json:"bufferSize"`
	BufferUsed  int        `json:"bufferUsed"`
	Observed    int64      `json:"observed"`
	Recorded    int64      `json:"recorded"`
	StartedAt   jsonx.Time `json:"startedAt"`
}

// aggregateRow è una riga di aggregate.
type aggregateRow struct {
	Key   string `json:"key"`
	Count int64  `json:"count"`
	AvgMs int64  `json:"avgMs"`
	P50   int64  `json:"p50"`
	P95   int64  `json:"p95"`
	P99   int64  `json:"p99"`
	MaxMs int64  `json:"maxMs"`
}

// slowData sono le statistiche lette per una richiesta.
type slowData struct {
	all     []statement // tutte le istruzioni del database
	slow    []statement // quelle oltre la soglia, dalla più lenta
	started time.Time   // inizio della finestra
}

func (h *handlers) readSlow(r *http.Request) (slowData, error) {
	db, err := configkit.DB(r)
	if err != nil {
		return slowData{}, err
	}
	stmts, window, ok := readStatements(r.Context(), db)
	return h.classify(stmts, window, ok), nil
}

// classify separa le istruzioni lente (tempo massimo oltre la soglia),
// dalla più lenta. Senza statistiche (ok falso) la finestra parte
// dall'avvio del processo, come lo startedAt della 1.x.
func (h *handlers) classify(stmts []statement, window *time.Time, ok bool) slowData {
	d := slowData{started: h.started}
	if !ok {
		return d
	}
	if window != nil {
		d.started = *window
	}
	d.all = stmts
	thr := float64(h.threshold) / float64(time.Millisecond)
	for _, s := range stmts {
		if s.Max >= thr {
			d.slow = append(d.slow, s)
		}
	}
	slices.SortStableFunc(d.slow, func(a, b statement) int {
		return cmp.Or(cmp.Compare(b.Max, a.Max), cmp.Compare(a.Query, b.Query))
	})
	return d
}

// recentItems è getRecent della 1.x sulle istruzioni lente: un filtro per
// rotta (anche ripetuto, un array in Express) non trova nulla, perché
// nessuna voce ha una rotta.
func recentItems(d slowData, q url.Values, limit int) []slowItem {
	items := []slowItem{}
	if routes, ok := q["route"]; ok && (len(routes) != 1 || routes[0] != "") {
		return items
	}
	for _, s := range d.slow {
		n := normalizeSQL(s.Query)
		items = append(items, slowItem{At: jsonx.NewTime(d.started), DurationMs: int64(jsRound(s.Max)), SQL: n, Pattern: pattern(n)})
	}
	return items[:min(len(items), max(1, min(limit, bufferSize)))]
}

func (h *handlers) stats(d slowData) slowStats {
	s := slowStats{
		ThresholdMs: h.threshold.Milliseconds(),
		BufferSize:  bufferSize,
		BufferUsed:  min(len(d.slow), bufferSize),
		StartedAt:   jsonx.NewTime(d.started),
	}
	for _, st := range d.all {
		s.Observed += st.Calls
	}
	for _, st := range d.slow {
		s.Recorded += st.Calls
	}
	return s
}

func (h *handlers) slowQueries(w http.ResponseWriter, r *http.Request) error {
	q := r.URL.Query()
	limit := parseLimit(q, "limit", defaultLimit, bufferSize)
	d, err := h.readSlow(r)
	if err != nil {
		return err
	}
	items := recentItems(d, q, limit)
	return configkit.WriteJSON(w, http.StatusOK, struct {
		Items []slowItem `json:"items"`
		Stats slowStats  `json:"stats"`
	}{items, h.stats(d)})
}

func (h *handlers) slowQueriesAggregate(w http.ResponseWriter, r *http.Request) error {
	q := r.URL.Query()
	by, _ := oneString(q, "by")
	if by != "route" && by != "model" && by != "pattern" {
		by = "route"
	}
	limit := parseLimit(q, "limit", defaultAggrLim, maxAggrLimit)
	d, err := h.readSlow(r)
	if err != nil {
		return err
	}
	rows := aggregate(d.slow, by)
	rows = rows[:min(len(rows), max(1, min(limit, maxAggrLimit)))]
	return configkit.WriteJSON(w, http.StatusOK, struct {
		Aggregate []aggregateRow `json:"aggregate"`
		By        string         `json:"by"`
		Stats     slowStats      `json:"stats"`
	}{rows, by, h.stats(d)})
}

// aggregate raggruppa le istruzioni lente (vedi il commento in testa).
func aggregate(slow []statement, by string) []aggregateRow {
	type group struct {
		key   string
		stmts []statement
	}
	var groups []*group
	index := map[string]*group{}
	for _, s := range slow {
		key := noneKey
		if by == "pattern" {
			if key = pattern(normalizeSQL(s.Query)); key == "" {
				key = noneKey
			}
		}
		g, ok := index[key]
		if !ok {
			g = &group{key: key}
			index[key] = g
			groups = append(groups, g)
		}
		g.stmts = append(g.stmts, s)
	}
	out := []aggregateRow{}
	for _, g := range groups {
		var calls int64
		var total, maxMs float64
		minMs := math.Inf(1)
		for _, s := range g.stmts {
			calls += s.Calls
			total += s.Total
			maxMs = max(maxMs, s.Max)
			minMs = min(minMs, s.Min)
		}
		if calls <= 0 {
			continue
		}
		mean := total / float64(calls)
		// Varianza dell'unione dei gruppi: media delle varianze più la
		// varianza delle medie, pesate per le chiamate.
		var variance float64
		for _, s := range g.stmts {
			variance += float64(s.Calls) * (s.Stddev*s.Stddev + (s.Mean-mean)*(s.Mean-mean))
		}
		sd := math.Sqrt(variance / float64(calls))
		est := func(z float64) int64 { return int64(jsRound(max(minMs, min(maxMs, mean+z*sd)))) }
		out = append(out, aggregateRow{
			Key: g.key, Count: calls, AvgMs: int64(jsRound(mean)),
			P50: est(0), P95: est(zP95), P99: est(zP99), MaxMs: int64(jsRound(maxMs)),
		})
	}
	slices.SortStableFunc(out, func(a, b aggregateRow) int { return cmp.Compare(b.P95, a.P95) })
	return out
}

// readStatements legge pg_stat_statements del database della connessione.
// ok è falso se la vista non esiste o non è leggibile (estensione non
// caricata): la risposta diventa quella a buffer vuoto. to_jsonb rende la
// lettura indipendente dalla versione (mean_time fino a PostgreSQL 12,
// mean_exec_time dopo; minmax_stats_since da 17).
func readStatements(ctx context.Context, db tenantdb.DBTX) (stmts []statement, window *time.Time, ok bool) {
	var exists bool
	if err := db.QueryRow(ctx, `SELECT to_regclass('pg_stat_statements') IS NOT NULL`).Scan(&exists); err != nil || !exists {
		return nil, nil, false
	}
	rows, err := db.Query(ctx, `SELECT left(s.query, 4000), to_jsonb(s) - 'query'
	  FROM pg_stat_statements s
	  WHERE s.dbid = (SELECT oid FROM pg_database WHERE datname = current_database())`)
	if err != nil {
		return nil, nil, false
	}
	defer rows.Close()
	for rows.Next() {
		var query string
		var raw []byte
		if err := rows.Scan(&query, &raw); err != nil {
			return nil, nil, false
		}
		var m map[string]any
		if err := json.Unmarshal(raw, &m); err != nil {
			return nil, nil, false
		}
		st := statement{
			Query:  query,
			Calls:  int64(number(m, "calls")),
			Total:  number(m, "total_exec_time", "total_time"),
			Mean:   number(m, "mean_exec_time", "mean_time"),
			Min:    number(m, "min_exec_time", "min_time"),
			Max:    number(m, "max_exec_time", "max_time"),
			Stddev: number(m, "stddev_exec_time", "stddev_time"),
		}
		stmts = append(stmts, st)
		if s, ok := m["minmax_stats_since"].(string); ok {
			if t, err := time.Parse(time.RFC3339Nano, s); err == nil && (window == nil || t.Before(*window)) {
				window = &t
			}
		}
	}
	if rows.Err() != nil {
		return nil, nil, false
	}
	if window == nil {
		var reset *time.Time
		if err := db.QueryRow(ctx, `SELECT stats_reset FROM pg_stat_statements_info`).Scan(&reset); err == nil && reset != nil {
			window = reset
		}
	}
	return stmts, window, true
}

// number è il primo dei campi numerici presenti.
func number(m map[string]any, keys ...string) float64 {
	for _, k := range keys {
		if v, ok := m[k].(float64); ok {
			return v
		}
	}
	return 0
}

var (
	reQuoted   = regexp.MustCompile(`'(?:[^']|'')*'`)
	reNumber   = regexp.MustCompile(`\b\d+\b`)
	reLiteral  = regexp.MustCompile(`(?i)\b(true|false|null)\b`)
	reExecutng = regexp.MustCompile(`(?i)^Executing \([^)]+\):\s*`)
)

// normalizeSQL è normalizeSql della 1.x: stringhe, numeri e
// NULL/TRUE/FALSE diventano "?", al massimo 1000 caratteri (UTF-16 nella
// 1.x, rune qui).
func normalizeSQL(sql string) string {
	s := reExecutng.ReplaceAllString(sql, "")
	s = reQuoted.ReplaceAllString(s, "?")
	s = reNumber.ReplaceAllString(s, "?")
	s = reLiteral.ReplaceAllString(s, "?")
	return truncateRunes(s, maxSQLStored)
}

// pattern è patternKey della 1.x: i primi 80 caratteri.
func pattern(normalized string) string { return truncateRunes(normalized, patternLen) }

func truncateRunes(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}

// oneString è req.query[key] quando è una stringa (non ripetuto).
func oneString(q url.Values, key string) (string, bool) {
	v, ok := q[key]
	if !ok || len(v) != 1 {
		return "", false
	}
	return v[0], true
}

var reFloatPrefix = regexp.MustCompile(`^[+-]?(?:Infinity|(?:\d+\.?\d*|\.\d+)(?:[eE][+-]?\d+)?)`)

// parseLimit è parseLimit di lib/pagination.js: parseFloat, 0 o non
// finito → def, decimali troncati, < 1 → 1, > maxV → maxV; ripetuto → def.
func parseLimit(q url.Values, key string, def, maxV int) int {
	s, ok := oneString(q, key)
	if !ok {
		return def
	}
	m := reFloatPrefix.FindString(strings.TrimLeftFunc(s, isJSSpace))
	if m == "" || strings.Contains(m, "Infinity") {
		return def
	}
	n, err := strconv.ParseFloat(m, 64)
	if err != nil || n == 0 || math.IsInf(n, 0) || math.IsNaN(n) {
		return def
	}
	v := math.Floor(n)
	switch {
	case v < 1:
		return 1
	case v > float64(maxV):
		return maxV
	}
	return int(v)
}
