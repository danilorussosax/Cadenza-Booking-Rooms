package docsapi_test

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/docsapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
)

// users sono le identità messe da fakeAuth ("Authorization: Bearer <chi>").
var users = map[string]auth.User{
	"admin":    {ID: 1, Role: auth.RoleAdmin, Status: auth.StatusApproved, IsActive: true},
	"pending":  {ID: 2, Role: auth.RoleAdmin, Status: auth.StatusPending, IsActive: true},
	"docente":  {ID: 3, Role: auth.RoleDocente, Status: auth.StatusApproved, IsActive: true},
	"studente": {ID: 4, Role: auth.RoleStudente, Status: auth.StatusApproved, IsActive: true},
	// Docente con il ruolo Segreteria (ADR-001): legge anche il manuale admin.
	"segreteria": {ID: 5, Role: auth.RoleDocente, Status: auth.StatusApproved, IsActive: true, Perms: []string{"bookings.manage", "users.manage"}},
	// Docente con un ruolo in attesa di approvazione: nessun potere in più.
	"segreteria-attesa": {ID: 6, Role: auth.RoleDocente, Status: auth.StatusPending, IsActive: true, Perms: []string{"users.manage"}},
}

func fakeAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		who, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		u, ok := users[who]
		if !ok {
			apierror.Write(w, apierror.HTTP(http.StatusUnauthorized, "Token mancante"))
			return
		}
		next.ServeHTTP(w, r.WithContext(auth.ContextWithIdentity(r.Context(), auth.Identity{User: u})))
	})
}

// logBuffer raccoglie i log in modo sicuro fra goroutine.
type logBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (l *logBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.Write(p)
}

func (l *logBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.String()
}

type env struct {
	h       http.Handler
	docs    string
	icons   string
	outside string
	log     *logBuffer
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func newEnv(t *testing.T) *env {
	t.Helper()
	base := t.TempDir()
	e := &env{
		docs:    filepath.Join(base, "docs"),
		icons:   filepath.Join(base, "logo-app"),
		outside: filepath.Join(base, "fuori"),
		log:     &logBuffer{},
	}
	write(t, filepath.Join(e.docs, "MANUALE_ADMIN.md"), "# Admin\n")
	write(t, filepath.Join(e.docs, "MANUALE_DOCENTE.md"), "# Docente è qui\n")
	// Manca MANUALE_STUDENTE.md.
	write(t, filepath.Join(e.docs, "screenshots", "home.png"), "\x89PNGhome")
	write(t, filepath.Join(e.docs, "screenshots", "Upper.PNG"), "\x89PNGupper")
	write(t, filepath.Join(e.docs, "screenshots", ".nascosto.png"), "\x89PNGdot")
	write(t, filepath.Join(e.outside, "segreto.png"), "segreto")
	write(t, filepath.Join(e.docs, "segreto2.png"), "fuori da screenshots")
	if err := os.Mkdir(filepath.Join(e.docs, "screenshots", "cartella.png"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(e.outside, "segreto.png"), filepath.Join(e.docs, "screenshots", "link.png")); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(filepath.Join(e.docs, "screenshots", "fifo.png"), 0o644); err != nil {
		t.Fatal(err)
	}

	for _, n := range []string{"b.png", "a.svg", "C.webp", "logo3.png", ".DS_Store", ".x.png", "note.txt", "foto.JPEG", "😀.png", ".png"} {
		write(t, filepath.Join(e.icons, n), "x")
	}
	if err := os.Mkdir(filepath.Join(e.icons, "dir.png"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(e.outside, "segreto.png"), filepath.Join(e.icons, "link.png")); err != nil {
		t.Fatal(err)
	}
	mt := time.Date(2026, 3, 4, 5, 6, 7, 891_234_567, time.UTC)
	if err := os.Chtimes(filepath.Join(e.icons, "b.png"), mt, mt); err != nil {
		t.Fatal(err)
	}

	mux := http.NewServeMux()
	docsapi.Register(mux, docsapi.Deps{
		Authenticate: fakeAuth,
		DocsDir:      e.docs,
		AppIconsDir:  e.icons,
		Logger:       slog.New(slog.NewJSONHandler(e.log, nil)),
	})
	e.h = apierror.JSONFallback(mux)
	return e
}

type resp struct {
	status int
	header http.Header
	body   string
}

func (e *env) do(t *testing.T, method, target, who string, body []byte, header ...string) resp {
	t.Helper()
	req := httptest.NewRequest(method, target, bytes.NewReader(body))
	if who != "" {
		req.Header.Set("Authorization", "Bearer "+who)
	}
	for i := 0; i+1 < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	return resp{rec.Code, rec.Header(), rec.Body.String()}
}

func errorOf(t *testing.T, r resp) apierror.Envelope {
	t.Helper()
	var env apierror.Envelope
	if err := json.Unmarshal([]byte(r.body), &env); err != nil {
		t.Fatalf("corpo non JSON: %v\n%s", err, r.body)
	}
	return env
}

func TestRegisterSenzaAuthenticate(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("atteso panic senza Authenticate")
		}
	}()
	docsapi.Register(http.NewServeMux(), docsapi.Deps{})
}

func TestElencoManuali(t *testing.T) {
	e := newEnv(t)
	want := map[string]string{
		"admin":             `{"manuals":[{"slug":"admin","title":"Manuale Amministratore"},{"slug":"docente","title":"Manuale Docente"},{"slug":"studente","title":"Manuale Studente"}]}`,
		"pending":           `{"manuals":[{"slug":"admin","title":"Manuale Amministratore"},{"slug":"docente","title":"Manuale Docente"},{"slug":"studente","title":"Manuale Studente"}]}`,
		"docente":           `{"manuals":[{"slug":"docente","title":"Manuale Docente"}]}`,
		"studente":          `{"manuals":[{"slug":"studente","title":"Manuale Studente"}]}`,
		"segreteria":        `{"manuals":[{"slug":"admin","title":"Manuale Amministratore"},{"slug":"docente","title":"Manuale Docente"}]}`,
		"segreteria-attesa": `{"manuals":[{"slug":"docente","title":"Manuale Docente"}]}`,
	}
	for who, body := range want {
		for _, p := range []string{"/api/docs", "/api/docs/"} {
			r := e.do(t, "GET", p, who, nil)
			if r.status != 200 || r.body != body {
				t.Errorf("%s %s: %d %s", who, p, r.status, r.body)
			}
			if ct := r.header.Get("Content-Type"); ct != "application/json; charset=utf-8" {
				t.Errorf("Content-Type %q", ct)
			}
		}
	}
	if r := e.do(t, "GET", "/api/docs", "", nil); r.status != 401 {
		t.Errorf("anonimo: %d", r.status)
	}
}

func TestManuale(t *testing.T) {
	e := newEnv(t)
	cases := []struct {
		name, path, who string
		status          int
		body, code      string
	}{
		{"admin", "/api/docs/admin", "admin", 200, "# Admin\n", ""},
		{"barra finale", "/api/docs/admin/", "admin", 200, "# Admin\n", ""},
		{"slug codificato", "/api/docs/adm%69n", "admin", 200, "# Admin\n", ""},
		{"admin in attesa (solo ruolo, come la 1.x)", "/api/docs/admin", "pending", 200, "# Admin\n", ""},
		{"admin legge docente", "/api/docs/docente", "admin", 200, "# Docente è qui\n", ""},
		{"docente", "/api/docs/docente", "docente", 200, "# Docente è qui\n", ""},
		{"segreteria legge l'admin", "/api/docs/admin", "segreteria", 200, "# Admin\n", ""},
		{"segreteria non legge lo studente", "/api/docs/studente", "segreteria", 403, "Manuale non disponibile per il tuo ruolo", "FORBIDDEN"},
		{"ruolo non approvato non legge l'admin", "/api/docs/admin", "segreteria-attesa", 403, "Manuale non disponibile per il tuo ruolo", "FORBIDDEN"},
		{"docente su admin", "/api/docs/admin", "docente", 403, "Manuale non disponibile per il tuo ruolo", "FORBIDDEN"},
		{"studente su docente", "/api/docs/docente", "studente", 403, "Manuale non disponibile per il tuo ruolo", "FORBIDDEN"},
		{"file mancante", "/api/docs/studente", "studente", 404, "File manuale non disponibile", "NOT_FOUND"},
		{"slug ignoto", "/api/docs/ignoto", "studente", 404, "Manuale non trovato", "NOT_FOUND"},
		{"slug del prototipo", "/api/docs/__proto__", "admin", 404, "Manuale non trovato", "NOT_FOUND"},
		{"slug con slash codificato", "/api/docs/..%2fMANUALE_ADMIN.md", "admin", 404, "Manuale non trovato", "NOT_FOUND"},
		{"screenshots come slug", "/api/docs/screenshots", "admin", 404, "Manuale non trovato", "NOT_FOUND"},
		{"anonimo", "/api/docs/admin", "", 401, "Token mancante", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := e.do(t, "GET", c.path, c.who, nil)
			if r.status != c.status {
				t.Fatalf("stato %d, atteso %d: %s", r.status, c.status, r.body)
			}
			if c.status == 200 {
				if r.body != c.body {
					t.Errorf("corpo %q", r.body)
				}
				if ct := r.header.Get("Content-Type"); ct != "text/markdown; charset=utf-8" {
					t.Errorf("Content-Type %q", ct)
				}
				if cc := r.header.Get("Cache-Control"); cc != "private, max-age=300" {
					t.Errorf("Cache-Control %q", cc)
				}
				return
			}
			env := errorOf(t, r)
			if env.Error != c.body || string(env.Code) != c.code {
				t.Errorf("errore %+v", env)
			}
		})
	}
}

func TestManualeETag(t *testing.T) {
	e := newEnv(t)
	r := e.do(t, "GET", "/api/docs/admin", "admin", nil)
	// ETag di Express per "# Admin\n" (8 byte): W/"8-" + sha1 base64[:27].
	const want = `W/"8-Yzw+AwIh9VQLKoK4rVUvtFuMqBw"`
	if got := r.header.Get("ETag"); got != want {
		t.Fatalf("ETag %q, atteso %q", got, want)
	}
	r = e.do(t, "GET", "/api/docs/admin", "admin", nil, "If-None-Match", want)
	if r.status != 304 || r.body != "" {
		t.Errorf("If-None-Match: %d %q", r.status, r.body)
	}
	r = e.do(t, "GET", "/api/docs/admin", "admin", nil, "If-None-Match", want, "Cache-Control", "no-cache")
	if r.status != 200 {
		t.Errorf("no-cache: %d", r.status)
	}
}

func TestManualeFuoriDallaCartella(t *testing.T) {
	e := newEnv(t)
	// Un manuale che è un symlink verso fuori non si legge.
	if err := os.Remove(filepath.Join(e.docs, "MANUALE_ADMIN.md")); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(e.outside, "admin.md"), "segreto")
	if err := os.Symlink(filepath.Join(e.outside, "admin.md"), filepath.Join(e.docs, "MANUALE_ADMIN.md")); err != nil {
		t.Fatal(err)
	}
	r := e.do(t, "GET", "/api/docs/admin", "admin", nil)
	if r.status != 404 || strings.Contains(r.body, "segreto") {
		t.Errorf("symlink verso fuori: %d %s", r.status, r.body)
	}
	// Un manuale che è una cartella: 404 come la 1.x (readFile fallisce).
	if err := os.Mkdir(filepath.Join(e.docs, "MANUALE_STUDENTE.md"), 0o755); err != nil {
		t.Fatal(err)
	}
	if r := e.do(t, "GET", "/api/docs/studente", "studente", nil); r.status != 404 {
		t.Errorf("cartella: %d", r.status)
	}
}

func TestScreenshot(t *testing.T) {
	e := newEnv(t)
	cases := []struct {
		name, path string
		status     int
		body       string
	}{
		{"pubblico", "/api/docs/screenshots/home.png", 200, "\x89PNGhome"},
		{"con slug", "/api/docs/qualunque/screenshots/home.png", 200, "\x89PNGhome"},
		{"barra finale", "/api/docs/screenshots/home.png/", 200, "\x89PNGhome"},
		{"estensione maiuscola", "/api/docs/screenshots/Upper.PNG", 200, "\x89PNGupper"},
		{"nome nascosto", "/api/docs/screenshots/.nascosto.png", 200, "\x89PNGdot"},
		{"mancante", "/api/docs/screenshots/manca.png", 404, "Screenshot non trovato"},
		{"non png", "/api/docs/screenshots/home.jpg", 400, "Filename non valido"},
		{"traversal codificato", "/api/docs/screenshots/..%2fsegreto2.png", 400, "Filename non valido"},
		{"punti codificati", "/api/docs/screenshots/%2e%2e%2fsegreto2.png", 400, "Filename non valido"},
		{"solo punti", "/api/docs/screenshots/%2e%2e", 400, "Filename non valido"},
		{"backslash", "/api/docs/screenshots/..%5csegreto2.png", 400, "Filename non valido"},
		{"slash nel nome", "/api/docs/x/screenshots/a%2Fb.png", 400, "Filename non valido"},
		{"byte non UTF-8", "/api/docs/screenshots/%E0.png", 400, "Filename non valido"},
		{"symlink verso fuori", "/api/docs/screenshots/link.png", 404, "Screenshot non trovato"},
		{"cartella", "/api/docs/screenshots/cartella.png", 404, "Screenshot non trovato"},
		{"fifo", "/api/docs/screenshots/fifo.png", 404, "Screenshot non trovato"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := e.do(t, "GET", c.path, "", nil)
			if r.status != c.status {
				t.Fatalf("stato %d, atteso %d: %q", r.status, c.status, r.body)
			}
			if c.status != 200 {
				if env := errorOf(t, r); env.Error != c.body || env.Code != "" {
					t.Errorf("errore %+v", env)
				}
				return
			}
			if r.body != c.body {
				t.Errorf("corpo %q", r.body)
			}
			if ct := r.header.Get("Content-Type"); ct != "image/png" {
				t.Errorf("Content-Type %q", ct)
			}
			if cc := r.header.Get("Cache-Control"); cc != "public, max-age=86400" {
				t.Errorf("Cache-Control %q", cc)
			}
			if r.header.Get("Last-Modified") == "" || !strings.HasPrefix(r.header.Get("ETag"), `W/"`) {
				t.Errorf("header di send mancanti: %v", r.header)
			}
		})
	}

	r := e.do(t, "GET", "/api/docs/screenshots/home.png", "", nil)
	r = e.do(t, "GET", "/api/docs/screenshots/home.png", "", nil, "If-None-Match", r.header.Get("ETag"))
	if r.status != 304 {
		t.Errorf("If-None-Match: %d", r.status)
	}
	r = e.do(t, "GET", "/api/docs/screenshots/home.png", "", nil, "Range", "bytes=1-3")
	if r.status != 206 || r.body != "PNG" {
		t.Errorf("Range: %d %q", r.status, r.body)
	}
}

func TestCartelleVuote(t *testing.T) {
	mux := http.NewServeMux()
	docsapi.Register(mux, docsapi.Deps{Authenticate: fakeAuth})
	h := apierror.JSONFallback(mux)
	for path, want := range map[string]int{
		"/api/docs/admin":                404,
		"/api/docs/screenshots/home.png": 404,
		"/api/app-icons":                 200,
	} {
		req := httptest.NewRequest("GET", path, nil)
		req.Header.Set("Authorization", "Bearer admin")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Errorf("%s: %d, atteso %d", path, rec.Code, want)
		}
		if path == "/api/app-icons" && rec.Body.String() != `{"icons":[]}` {
			t.Errorf("icone: %s", rec.Body.String())
		}
	}
}

func TestAppIcons(t *testing.T) {
	e := newEnv(t)
	r := e.do(t, "GET", "/api/app-icons", "", nil)
	if r.status != 200 {
		t.Fatalf("stato %d", r.status)
	}
	if cc := r.header.Get("Cache-Control"); cc != "public, max-age=60" {
		t.Errorf("Cache-Control %q", cc)
	}
	var out struct {
		Icons []struct {
			Name, URL, MTime string
			Size             int64
		}
	}
	if err := json.Unmarshal([]byte(r.body), &out); err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, ic := range out.Icons {
		names = append(names, ic.Name)
		if ic.URL != "/logo-app/"+ic.Name {
			t.Errorf("url %q", ic.URL)
		}
		if ic.Name == "b.png" && (ic.MTime != "2026-03-04T05:06:07.891Z" || ic.Size != 1) {
			t.Errorf("b.png: %+v", ic)
		}
		if ic.Name == "link.png" && ic.Size != int64(len("segreto")) {
			t.Errorf("link.png: dimensione del bersaglio attesa, %d", ic.Size)
		}
	}
	// Ordine per unità UTF-16: maiuscole prima, poi minuscole; 😀 (surrogati
	// D83D…) prima di U+E000 (nell'ordine UTF-8 sarebbe il contrario).
	want := "C.webp,a.svg,b.png,foto.JPEG,link.png,😀.png,.png"
	if got := strings.Join(names, ","); got != want {
		t.Errorf("icone %q, attese %q", got, want)
	}
}

func TestCSPReport(t *testing.T) {
	e := newEnv(t)
	big := `{"csp-report":{"blocked-uri":"` + strings.Repeat("x", 110<<10) + `"}}`
	cases := []struct {
		name, ct, body string
		status         int
		logs           int
	}{
		{"legacy", "application/csp-report", `{"csp-report":{"document-uri":"https://x/","violated-directive":"script-src","blocked-uri":"inline","line-number":3}}`, 204, 1},
		{"moderno", "application/reports+json", `[{"type":"csp-violation","body":{"documentURL":"https://x/","effectiveDirective":"img-src","blockedURL":"https://evil/","lineNumber":0}},{"type":"altro"},null,5,{"type":"csp-violation"}]`, 204, 2},
		{"array vuoto", "application/reports+json", `[]`, 204, 0},
		{"oggetto singolo json", "application/json; charset=utf-8", `{"document-uri":"https://x/"}`, 204, 1},
		{"corpo vuoto", "application/csp-report", ``, 204, 1},
		{"testo", "text/plain", `ciao`, 204, 1},
		{"json oltre 100 KB", "application/json", big, 204, 1},
		{"csp oltre 100 KB", "application/csp-report", big, 413, 0},
		{"malformato", "application/csp-report", `{"csp-report":`, 400, 0},
		{"non oggetto", "application/json", `"stringa"`, 400, 0},
		{"solo spazi", "application/json", `   `, 400, 0},
		{"charset latin1", "application/csp-report; charset=latin1", `{}`, 415, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			before := strings.Count(e.log.String(), "CSP violation")
			r := e.do(t, "POST", "/api/csp-report", "", []byte(c.body), "Content-Type", c.ct, "User-Agent", "prova")
			if r.status != c.status {
				t.Fatalf("stato %d, atteso %d: %s", r.status, c.status, r.body)
			}
			if c.status == 204 && r.body != "" {
				t.Errorf("corpo %q", r.body)
			}
			if got := strings.Count(e.log.String(), "CSP violation") - before; got != c.logs {
				t.Errorf("violazioni registrate %d, attese %d", got, c.logs)
			}
		})
	}
	if !strings.Contains(e.log.String(), `"violatedDirective":"script-src"`) ||
		!strings.Contains(e.log.String(), `"blockedURI":"https://evil/"`) ||
		!strings.Contains(e.log.String(), `"lineNumber":null`) ||
		!strings.Contains(e.log.String(), `"disposition":"enforce"`) ||
		!strings.Contains(e.log.String(), `"userAgent":"prova"`) {
		t.Errorf("campi del log:\n%s", e.log.String())
	}
	if r := e.do(t, "POST", "/api/csp-report/", "", []byte(`{}`), "Content-Type", "application/csp-report"); r.status != 204 {
		t.Errorf("barra finale: %d", r.status)
	}
}
