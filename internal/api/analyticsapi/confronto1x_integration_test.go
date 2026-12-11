package analyticsapi_test

import (
	"encoding/json"
	"net/http"
	"os"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/analyticsapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit/confronto"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/opsapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/backup"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/config"
)

// TestIntegrazioneConfronto1xAnalytics confronta le statistiche con la 1.x
// vera (backend/app.js su PostgreSQL, stesso seed) in tre configurazioni
// di fuso: istituto e processo a Roma (come in produzione), istituto a
// Tokyo, istituto a New York con il processo Node in UTC (un VPS in UTC).
//
//   - JSON: stato, Content-Type e corpo identici, senza normalizzazioni;
//   - CSV: stato, Content-Type, Content-Disposition e byte identici;
//   - PDF: stessi testi (sezioni, etichette, cifre, nomi), confrontati come
//     multinsieme; normalizzati solo l'ora di generazione e «undefined»
//     (aula cancellata nella 1.x) → «—»;
//   - con il processo in un fuso diverso da quello dell'istituto, il nome
//     del file e il periodo nell'intestazione del PDF della 1.x seguono il
//     fuso del processo (difetto, vedi il commento del pacchetto): il test
//     lo verifica e non lo conta come differenza.
//
// Inoltre la prova di Sentry (identica) e la forma dello snapshot di ops,
// anche in self-hosted (backup e scheduler interni come la 1.x).
//
//	CADENZA_CONFRONTO_1X=1 CADENZA_TEST_DATABASE_URL=… go test ./internal/api/analyticsapi -run Confronto1x
func TestIntegrazioneConfronto1xAnalytics(t *testing.T) {
	if os.Getenv(confronto.Env) != "1" {
		t.Skipf("%s non impostata: confronto con la 1.x saltato", confronto.Env)
	}
	for _, cfg := range []struct{ name, institute, process string }{
		{"Roma", "Europe/Rome", "Europe/Rome"},
		{"Tokyo", "Asia/Tokyo", "Asia/Tokyo"},
		{"NewYork-processo-UTC", "America/New_York", "UTC"},
	} {
		t.Run(cfg.name, func(t *testing.T) {
			seed := seedSQL(time.Now())
			loc := mustLoc(t, cfg.institute)
			goEnv := confronto.NewGoEnv(t, func(mux *http.ServeMux, authenticate func(http.Handler) http.Handler) {
				analyticsapi.Register(mux, analyticsapi.Deps{Authenticate: authenticate, Location: loc})
				opsapi.Register(mux, opsapi.Deps{Authenticate: authenticate})
			}, seed)
			node := startNode1x(t, seed, cfg.institute, cfg.process)
			sameTZ := cfg.institute == cfg.process
			confrontaAnalytics(t, node, goEnv, sameTZ)
			confrontaOps(t, node, goEnv)
			if cfg.name == "Roma" {
				goSelf := confronto.NewGoEnv(t, func(mux *http.ServeMux, authenticate func(http.Handler) http.Handler) {
					opsapi.Register(mux, selfHostOpsDeps(t, authenticate))
				}, seed)
				confrontaOpsSelfHost(t, node, goSelf)
			}
		})
	}
}

var queries = []string{
	"",
	"?dateFrom=2026-03-01&dateTo=2026-03-31",
	"?dateFrom=2026-03-29&dateTo=2026-03-29",
	"?dateFrom=2026-03-08&dateTo=2026-03-09",
	"?dateFrom=2026-10-25&dateTo=2026-11-01",
	"?dateFrom=2025-01-01&dateTo=2026-03-31",
	"?dateFrom=2026-02-01",
	"?dateTo=2026-03-15",
	"?dateFrom=2026-03-01T10:00&dateTo=2026-03-02T09:00:30",
	"?dateFrom=2026-03-01T10:00:00%2B05:00&dateTo=2026-03-31T23:59:59Z",
	"?dateFrom=2026-03&dateTo=2026-04",
	"?dateFrom=%202026-03-01%20&dateTo=2026-03-31",
	"?dateFrom=&dateTo=",
	"?dateFrom=2026-03-31T23:00&dateTo=2026-03-31",
	"?dateFrom=2026-04-01&dateTo=2026-03-31",
	"?dateFrom=ieri",
	"?dateTo=31/03/2026",
	"?dateTo=2026-03-01&dateTo=2026-03-02",
}

func confrontaAnalytics(t *testing.T, node *node1x, goEnv *confronto.GoEnv, sameTZ bool) {
	t.Helper()
	type caso struct{ path, who string }
	var casi []caso
	for _, ep := range []string{"/api/admin/analytics", "/api/admin/analytics/export.csv", "/api/admin/analytics/export.pdf"} {
		for _, who := range []string{"", "studente", "docente", "pending"} {
			casi = append(casi, caso{ep, who})
		}
		for _, q := range queries {
			casi = append(casi, caso{ep + q, "admin"})
		}
	}
	casi = append(casi, caso{"/api/admin/analytics/", "admin"})
	diffs := 0
	for _, c := range casi {
		t.Run(c.who+" "+c.path, func(t *testing.T) {
			want := node.do(t, "GET", c.path, c.who)
			got := goEnv.Do(t, "GET", c.path, c.who, nil)
			defer func() {
				if t.Failed() {
					diffs++
				}
			}()
			if got.Status != want.Status {
				t.Fatalf("stato: 1.x %d, 2.0 %d\n1.x %.300s\n2.0 %.300s", want.Status, got.Status, want.Body, got.Body)
			}
			ctW, ctG := want.Header.Get("Content-Type"), got.Header.Get("Content-Type")
			if !strings.EqualFold(strings.ReplaceAll(ctW, " ", ""), strings.ReplaceAll(ctG, " ", "")) {
				t.Errorf("Content-Type: 1.x %q, 2.0 %q", ctW, ctG)
			}
			if cdW, cdG := want.Header.Get("Content-Disposition"), got.Header.Get("Content-Disposition"); cdW != cdG {
				if sameTZ {
					t.Errorf("Content-Disposition: 1.x %q, 2.0 %q", cdW, cdG)
				} else {
					t.Logf("difetto della 1.x (fuso del processo): Content-Disposition 1.x %q, 2.0 %q", cdW, cdG)
				}
			}
			switch {
			case strings.HasPrefix(ctW, "application/json"):
				var a, b any
				if err := json.Unmarshal(want.Body, &a); err != nil {
					t.Fatalf("1.x: %v", err)
				}
				if err := json.Unmarshal(got.Body, &b); err != nil {
					t.Fatalf("2.0: %v", err)
				}
				d := confronto.Diff("", a, b)
				if !sameTZ && len(d) == 1 && strings.HasPrefix(d[0], ".range.from:") && !strings.Contains(c.path, "dateFrom=") {
					// dateTo − 30 giorni: la 1.x sottrae nel fuso del
					// processo, e un cambio d'ora in mezzo sposta l'inizio
					// di un giorno (difetto, vedi parseRange).
					t.Logf("difetto della 1.x (fuso del processo): %s", d[0])
					d = nil
				}
				if len(d) > 0 {
					t.Errorf("%d differenze (1.x → 2.0):\n%s", len(d), strings.Join(d, "\n"))
				}
			case strings.HasPrefix(ctW, "text/csv"):
				if string(want.Body) != string(got.Body) {
					t.Errorf("CSV diverso:\n1.x %q\n2.0 %q", want.Body, got.Body)
				}
			case strings.HasPrefix(ctW, "application/pdf"):
				confrontaPDF(t, want.Body, got.Body, sameTZ)
			default:
				t.Errorf("Content-Type inatteso %q", ctW)
			}
		})
	}
	t.Logf("%d casi, %d con differenze", len(casi), diffs)
}

var (
	reGenerated = regexp.MustCompile(`^Generato il \d{2}/\d{2}/\d{4} \d{2}:\d{2}$`)
	rePeriod    = regexp.MustCompile(`^\d{2} [a-z]{3} \d{4} – \d{2} [a-z]{3} \d{4}$`)
)

func confrontaPDF(t *testing.T, want, got []byte, sameTZ bool) {
	t.Helper()
	norm := func(s string) string {
		switch {
		case reGenerated.MatchString(s):
			return "Generato il <ora>"
		case s == "undefined":
			return "—"
		case !sameTZ && rePeriod.MatchString(s):
			return "<periodo>"
		}
		return s
	}
	w, g := sortedTexts(pdfTexts(t, want), norm), sortedTexts(pdfTexts(t, got), norm)
	if len(w) < 40 {
		t.Fatalf("PDF della 1.x: solo %d testi estratti: %q", len(w), w)
	}
	if !slices.Equal(w, g) {
		t.Errorf("testi del PDF diversi:\nsolo 1.x %q\nsolo 2.0 %q", minus(w, g), minus(g, w))
	}
	if !sameTZ {
		for _, s := range pdfTexts(t, want) {
			if rePeriod.MatchString(s) {
				for _, s2 := range pdfTexts(t, got) {
					if rePeriod.MatchString(s2) && s != s2 {
						t.Logf("difetto della 1.x (fuso del processo): periodo del PDF 1.x %q, 2.0 %q", s, s2)
					}
				}
			}
		}
	}
}

// minus è il multinsieme a − b (entrambi ordinati).
func minus(a, b []string) []string {
	var out []string
	i, j := 0, 0
	for i < len(a) {
		switch {
		case j >= len(b) || a[i] < b[j]:
			out = append(out, a[i])
			i++
		case a[i] == b[j]:
			i++
			j++
		default:
			j++
		}
	}
	return out
}

// confrontaOps: prova di Sentry identica; snapshot con le stesse chiavi e
// la stessa coda delle mail; query lente con la stessa forma.
func confrontaOps(t *testing.T, node *node1x, goEnv *confronto.GoEnv) {
	t.Helper()
	t.Run("sentry", func(t *testing.T) {
		for _, who := range []string{"", "studente", "pending", "admin"} {
			want := node.do(t, "POST", "/api/admin/_sentry/test", who)
			got := goEnv.Do(t, "POST", "/api/admin/_sentry/test", who, nil)
			var a, b any
			_ = json.Unmarshal(want.Body, &a)
			_ = json.Unmarshal(got.Body, &b)
			if want.Status != got.Status || len(confronto.Diff("", a, b)) > 0 {
				t.Errorf("%q: 1.x %d %s, 2.0 %d %s", who, want.Status, want.Body, got.Status, got.Body)
			}
		}
	})
	t.Run("snapshot", func(t *testing.T) {
		var a, b map[string]any
		want := node.do(t, "GET", "/api/admin/ops/snapshot?force=1", "admin")
		got := goEnv.Do(t, "GET", "/api/admin/ops/snapshot?force=1", "admin", nil)
		if want.Status != 200 || got.Status != 200 {
			t.Fatalf("stato: 1.x %d, 2.0 %d", want.Status, got.Status)
		}
		_ = json.Unmarshal(want.Body, &a)
		_ = json.Unmarshal(got.Body, &b)
		for _, k := range []string{"", "vps", "vps.memory", "postgres", "mailOutbox"} {
			if ka, kb := keysAt(a, k), keysAt(b, k); !slices.Equal(ka, kb) {
				t.Errorf("chiavi di %q: 1.x %v, 2.0 %v", k, ka, kb)
			}
		}
		if d := confronto.Diff("mailOutbox", a["mailOutbox"], b["mailOutbox"]); len(d) > 0 {
			t.Errorf("mailOutbox: %v", d)
		}
	})
	t.Run("slow-queries", func(t *testing.T) {
		for _, p := range []string{"/api/admin/ops/slow-queries?route=/nessuna", "/api/admin/ops/slow-queries/aggregate?by=model&limit=5"} {
			var a, b map[string]any
			_ = json.Unmarshal(node.do(t, "GET", p, "admin").Body, &a)
			_ = json.Unmarshal(goEnv.Do(t, "GET", p, "admin", nil).Body, &b)
			for _, k := range []string{"", "stats"} {
				if ka, kb := keysAt(a, k), keysAt(b, k); !slices.Equal(ka, kb) {
					t.Errorf("%s chiavi di %q: 1.x %v, 2.0 %v", p, k, ka, kb)
				}
			}
		}
	})
}

// selfHostOpsDeps sono le dipendenze di ops di cmd/core in self-hosted.
func selfHostOpsDeps(t *testing.T, authenticate func(http.Handler) http.Handler) opsapi.Deps {
	t.Helper()
	cfg, err := config.LoadBackup(func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	cfg.Dir = t.TempDir()
	svc := &backup.Service{Config: cfg}
	return opsapi.Deps{Authenticate: authenticate, Host: opsapi.SystemHost,
		Backups: opsapi.SelfHostBackups(svc, nil), Schedulers: opsapi.SelfHostSchedulers(svc, nil)}
}

// confrontaOpsSelfHost: in self-hosted lo snapshot ha le chiavi della 1.x
// anche in backups e negli scheduler (differenza voluta: la 2.0 non ha gli
// scheduler mailOutbox, backupVerify ed excelExport, vedi opsapi).
func confrontaOpsSelfHost(t *testing.T, node *node1x, goEnv *confronto.GoEnv) {
	t.Helper()
	var a, b map[string]any
	_ = json.Unmarshal(node.do(t, "GET", "/api/admin/ops/snapshot?force=1", "admin").Body, &a)
	_ = json.Unmarshal(goEnv.Do(t, "GET", "/api/admin/ops/snapshot?force=1", "admin", nil).Body, &b)
	for _, k := range []string{"", "vps", "vps.memory", "backups", "backups.verify"} {
		if ka, kb := keysAt(a, k), keysAt(b, k); !slices.Equal(ka, kb) {
			t.Errorf("self-hosted, chiavi di %q: 1.x %v, 2.0 %v", k, ka, kb)
		}
	}
	byName := func(m map[string]any) map[string]map[string]any {
		out := map[string]map[string]any{}
		l, _ := m["schedulers"].([]any)
		for _, x := range l {
			if s, ok := x.(map[string]any); ok {
				out[s["name"].(string)] = s
			}
		}
		return out
	}
	sa, sb := byName(a), byName(b)
	for _, name := range []string{"reminder", "retention", "backup"} {
		if _, ok := sb[name]; !ok {
			t.Errorf("self-hosted: scheduler %q assente nella 2.0", name)
			continue
		}
		if ka, kb := keysAt(sa[name], ""), keysAt(sb[name], ""); !slices.Equal(ka, kb) {
			t.Errorf("self-hosted, chiavi dello scheduler %q: 1.x %v, 2.0 %v", name, ka, kb)
		}
	}
}

func keysAt(m map[string]any, path string) []string {
	var v any = m
	if path != "" {
		for _, p := range strings.Split(path, ".") {
			mm, _ := v.(map[string]any)
			v = mm[p]
		}
	}
	mm, _ := v.(map[string]any)
	keys := make([]string, 0, len(mm))
	for k := range mm {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
