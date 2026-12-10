package docsapi_test

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit/confronto"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/docsapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
)

// repoRoot è la radice del repository: la 1.x legge docs/ e
// frontend/public/logo-app da lì, e la 2.0 del confronto le stesse cartelle.
func repoRoot(t *testing.T) string {
	t.Helper()
	_, self, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(self), "..", "..", "..")
}

// TestIntegrazioneConfronto1xDocs confronta documentazione in-app, icone
// dell'app e report CSP della 1.x (app Express vera su PostgreSQL) e della
// 2.0 sugli stessi file del repository: stato, Content-Type, Cache-Control,
// ETag e corpo (byte per byte per Markdown e PNG, JSON per il resto), per
// anonimo, studente, docente, admin e admin in attesa.
//
//	CADENZA_CONFRONTO_1X=1 CADENZA_TEST_DATABASE_URL=… go test ./internal/api/docsapi -run Confronto1x
func TestIntegrazioneConfronto1xDocs(t *testing.T) {
	if os.Getenv(confronto.Env) != "1" {
		t.Skipf("%s non impostata: confronto con la 1.x saltato", confronto.Env)
	}
	root := repoRoot(t)
	// Vedi testdata/sendfile-root.cjs: senza, nel worktree la 1.x non
	// servirebbe nessuno screenshot.
	patch, err := filepath.Abs(filepath.Join("testdata", "sendfile-root.cjs"))
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("NODE_OPTIONS", strings.TrimSpace(os.Getenv("NODE_OPTIONS")+" --require "+patch))
	node := confronto.StartNode1x(t, confronto.SeedUsers)

	mux := http.NewServeMux()
	docsapi.Register(mux, docsapi.Deps{
		Authenticate: confronto.FakeAuthenticate,
		DocsDir:      filepath.Join(root, "docs"),
		AppIconsDir:  filepath.Join(root, "frontend", "public", "logo-app"),
		Logger:       slog.New(slog.DiscardHandler),
	})
	goSrv := httptest.NewServer(apierror.JSONFallback(mux))
	defer goSrv.Close()

	signer, err := auth.NewTokens([]byte(confronto.JWTSecret), time.Hour, nil)
	if err != nil {
		t.Fatal(err)
	}
	tokens := map[string]string{}
	for who, u := range confronto.Users {
		if tokens[who], err = signer.Sign(u); err != nil {
			t.Fatal(err)
		}
	}

	shots, err := filepath.Glob(filepath.Join(root, "docs", "screenshots", "*.png"))
	if err != nil || len(shots) == 0 {
		t.Fatalf("nessuno screenshot in docs/screenshots: %v", err)
	}
	shot := filepath.Base(shots[0])

	type caso struct {
		name, method, path, who string
		ct                      string // Content-Type del corpo
		body                    string
		header                  []string // coppie nome, valore
		// soloStato: il corpo d'errore differisce di proposito (messaggio
		// italiano fisso invece di quello di body-parser).
		soloStato bool
	}
	var casi []caso
	for _, who := range []string{"", "studente", "docente", "admin", "pending"} {
		for _, p := range []string{
			"/api/docs", "/api/docs/", "/api/docs/admin", "/api/docs/docente", "/api/docs/studente",
			"/api/docs/admin/", "/api/docs/adm%69n", "/api/docs/ignoto", "/api/docs/__proto__",
			"/api/docs/screenshots", "/api/docs/..%2fREADME.md",
		} {
			casi = append(casi, caso{name: who + " " + p, method: "GET", path: p, who: who})
		}
	}
	for _, p := range []string{
		"/api/docs/screenshots/" + shot,
		"/api/docs/screenshots/" + shot + "/",
		"/api/docs/admin/screenshots/" + shot,
		"/api/docs/qualunque/screenshots/" + shot,
		"/api/docs/screenshots/manca.png",
		"/api/docs/screenshots/x.jpg",
		"/api/docs/screenshots/..%2fMANUALE_ADMIN.md",
		"/api/docs/screenshots/..%2f..%2fREADME.png",
		"/api/docs/screenshots/%2e%2e",
		"/api/docs/screenshots/a%2Fb.png",
		"/api/app-icons",
		"/api/app-icons/",
	} {
		casi = append(casi, caso{name: "anonimo " + p, method: "GET", path: p})
	}
	casi = append(casi,
		caso{name: "app-icons admin", method: "GET", path: "/api/app-icons", who: "admin"},
		caso{name: "screenshot Range", method: "GET", path: "/api/docs/screenshots/" + shot, header: []string{"Range", "bytes=0-9"}},
		caso{name: "manuale If-None-Match", method: "GET", path: "/api/docs/admin", who: "admin", header: []string{"If-None-Match", "<etag:/api/docs/admin>"}},
		caso{name: "screenshot If-None-Match", method: "GET", path: "/api/docs/screenshots/" + shot, header: []string{"If-None-Match", "<etag:/api/docs/screenshots/" + shot + ">"}},

		caso{name: "csp legacy", method: "POST", path: "/api/csp-report", ct: "application/csp-report",
			body: `{"csp-report":{"document-uri":"https://x/","violated-directive":"script-src","blocked-uri":"inline"}}`},
		caso{name: "csp moderno", method: "POST", path: "/api/csp-report", ct: "application/reports+json",
			body: `[{"type":"csp-violation","body":{"documentURL":"https://x/","effectiveDirective":"img-src"}},null,3]`},
		caso{name: "csp json", method: "POST", path: "/api/csp-report/", ct: "application/json", body: `{"a":1}`},
		caso{name: "csp vuoto", method: "POST", path: "/api/csp-report", ct: "application/csp-report"},
		caso{name: "csp testo", method: "POST", path: "/api/csp-report", ct: "text/plain", body: "ciao"},
		caso{name: "csp json oltre 100 KB", method: "POST", path: "/api/csp-report", ct: "application/json",
			body: `{"x":"` + strings.Repeat("y", 110<<10) + `"}`},
		caso{name: "csp oltre 100 KB", method: "POST", path: "/api/csp-report", ct: "application/csp-report",
			body: `{"x":"` + strings.Repeat("y", 110<<10) + `"}`, soloStato: true},
		caso{name: "csp malformato", method: "POST", path: "/api/csp-report", ct: "application/csp-report", body: `{"csp-report":`, soloStato: true},
		caso{name: "csp json malformato", method: "POST", path: "/api/csp-report", ct: "application/json", body: `{`, soloStato: true},
		caso{name: "csp non oggetto", method: "POST", path: "/api/csp-report", ct: "application/reports+json", body: `"x"`, soloStato: true},
		caso{name: "csp charset", method: "POST", path: "/api/csp-report", ct: "application/csp-report; charset=latin1", body: `{}`},
	)

	type risposta struct {
		status int
		header http.Header
		body   []byte
	}
	do := func(t *testing.T, base, token string, c caso, etags map[string]string) risposta {
		t.Helper()
		var rd io.Reader
		if c.body != "" {
			rd = strings.NewReader(c.body)
		}
		req, err := http.NewRequest(c.method, base+c.path, rd)
		if err != nil {
			t.Fatal(err)
		}
		if c.ct != "" {
			req.Header.Set("Content-Type", c.ct)
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		for i := 0; i+1 < len(c.header); i += 2 {
			v := c.header[i+1]
			if k, ok := strings.CutPrefix(v, "<etag:"); ok {
				v = etags[strings.TrimSuffix(k, ">")]
			}
			req.Header.Set(c.header[i], v)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s %s: %v", c.method, c.path, err)
		}
		defer res.Body.Close()
		data, err := io.ReadAll(res.Body)
		if err != nil {
			t.Fatal(err)
		}
		return risposta{res.StatusCode, res.Header, data}
	}

	// ETag delle due versioni, per le richieste condizionali.
	etags1x, etagsGo := map[string]string{}, map[string]string{}
	for _, p := range []string{"/api/docs/admin", "/api/docs/screenshots/" + shot} {
		c := caso{method: "GET", path: p, who: "admin"}
		etags1x[p] = do(t, node.Base, tokens["admin"], c, nil).header.Get("ETag")
		etagsGo[p] = do(t, goSrv.URL, "admin", c, nil).header.Get("ETag")
	}

	for _, c := range casi {
		t.Run(c.name, func(t *testing.T) {
			want := do(t, node.Base, tokens[c.who], c, etags1x)
			got := do(t, goSrv.URL, c.who, c, etagsGo)
			if os.Getenv("CADENZA_CONFRONTO_DUMP") != "" {
				t.Logf("1.x %d %v %.300s\n2.0 %d %v %.300s", want.status, want.header, want.body, got.status, got.header, got.body)
			}
			if got.status != want.status {
				t.Fatalf("stato: 1.x %d, 2.0 %d\n1.x %.500s\n2.0 %.500s", want.status, got.status, want.body, got.body)
			}
			if c.soloStato {
				return
			}
			for _, h := range []string{"Content-Type", "Cache-Control", "ETag", "Last-Modified", "Content-Range"} {
				a, b := want.header.Get(h), got.header.Get(h)
				if h == "Content-Type" {
					a, b = strings.ReplaceAll(a, " ", ""), strings.ReplaceAll(b, " ", "")
				}
				// Gli errori JSON della 1.x hanno l'ETag di res.json, la 2.0
				// non lo mette sugli errori.
				if h == "ETag" && want.status >= 400 {
					continue
				}
				// Sul 304 net/http toglie Last-Modified quando c'è l'ETag
				// (RFC 9110 § 15.4.5); send della 1.x lo lascia.
				if h == "Last-Modified" && want.status == http.StatusNotModified {
					continue
				}
				if a != b {
					t.Errorf("%s: 1.x %q, 2.0 %q", h, a, b)
				}
			}
			if !strings.HasPrefix(want.header.Get("Content-Type"), "application/json") {
				if !bytes.Equal(want.body, got.body) {
					t.Errorf("corpo diverso: 1.x %d byte, 2.0 %d byte", len(want.body), len(got.body))
				}
				return
			}
			var a, b map[string]any
			if err := json.Unmarshal(want.body, &a); err != nil {
				t.Fatalf("1.x: %v %s", err, want.body)
			}
			if err := json.Unmarshal(got.body, &b); err != nil {
				t.Fatalf("2.0: %v %s", err, got.body)
			}
			delete(a, "stack") // la 1.x in NODE_ENV=test espone lo stack
			if diffs := confronto.Diff("", a, b); len(diffs) > 0 {
				t.Errorf("%d differenze:\n%s\n1.x %s\n2.0 %s", len(diffs), strings.Join(diffs, "\n"), want.body, got.body)
			}
		})
	}
}
