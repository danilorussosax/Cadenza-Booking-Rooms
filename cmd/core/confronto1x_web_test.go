package main

import (
	"bytes"
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/backup"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/config"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/httpx"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/storage"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/tenancy"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/web"
)

// webSecurityHeaders sono gli header di sicurezza che le pagine e i file
// dell'interfaccia devono avere identici alla 1.x.
var webSecurityHeaders = []string{
	"Content-Security-Policy", "Cross-Origin-Opener-Policy", "Cross-Origin-Resource-Policy",
	"Origin-Agent-Cluster", "Referrer-Policy", "X-Content-Type-Options", "X-Dns-Prefetch-Control",
	"X-Download-Options", "X-Frame-Options", "X-Permitted-Cross-Domain-Policies", "X-Xss-Protection",
	"Reporting-Endpoints", "Permissions-Policy", "Strict-Transport-Security",
}

// startNodeWebScript avvia buildApp({ serveFrontend: true }) della 1.x con
// frontend/dist e frontend/public/logo-app sostituiti da cartelle di prova
// (path.join intercettato prima di caricare app.js), così il confronto non
// dipende da una build del frontend. Nessun accesso al database: i file
// statici e il fallback non lo toccano.
const startNodeWebScript = `
const path = require('node:path');
const [root, dist, logo] = process.argv.slice(2);
const realDist = path.join(root, 'frontend', 'dist');
const realLogo = path.join(root, 'frontend', 'public', 'logo-app');
const join = path.join;
path.join = (...a) => {
  const p = join(...a);
  for (const [from, to] of [[realDist, dist], [realLogo, logo]]) {
    if (p === from || p.startsWith(from + path.sep)) return to + p.slice(from.length);
  }
  return p;
};
process.chdir(join(root, 'backend'));
const { buildApp } = require(join(root, 'backend', 'app'));
buildApp({ serveFrontend: true }).listen(Number(process.env.PORT), () => console.log('[1.x] in ascolto'));
`

// TestIntegrazioneConfronto1xWeb confronta l'interfaccia web servita dal
// core con quella della 1.x (backend/app.js) sugli stessi file: stato, corpo,
// Content-Type, Cache-Control e header di sicurezza. Differenze volute:
//
//   - gli asset con l'hash (assets/…) hanno cache lunga immutable (nella 1.x
//     la aggiungeva nginx; express.static dà public, max-age=0);
//
//   - le /api/* sconosciute rispondono 404 JSON, non la pagina HTML di
//     Express (busta d'errore uniforme della 2.0);
//
//   - nessun ETag (bastano Last-Modified e If-Modified-Since).
//
//     CADENZA_CONFRONTO_1X=1 go test ./cmd/core -run Confronto1xWeb
func TestIntegrazioneConfronto1xWeb(t *testing.T) {
	if os.Getenv("CADENZA_CONFRONTO_1X") != "1" {
		t.Skip("CADENZA_CONFRONTO_1X non impostata: confronto con la 1.x saltato")
	}
	dist, logo := webFixture(t)
	node := startNodeWeb(t, dist, logo)

	// Core Go con gli stessi middleware esterni della produzione
	// (NewSecurity: request id, header di sicurezza, limite del body).
	d, err := tenancy.ParseDomain("localhost")
	if err != nil {
		t.Fatal(err)
	}
	reg, _ := tenancy.NewStaticRegistry(d)
	svc, err := auth.New(auth.Config{Secret: []byte("segreto-di-test")})
	if err != nil {
		t.Fatal(err)
	}
	secCfg, err := httpx.LoadSecurityConfig(func(string) string { return "" }, false)
	if err != nil {
		t.Fatal(err)
	}
	sec, err := httpx.NewSecurity(secCfg, httpx.SecurityDeps{Domain: d, Tokens: svc.Tokens})
	if err != nil {
		t.Fatal(err)
	}
	stack, err := httpx.NewStack(httpx.Options{Registry: reg, Tenancy: tenancy.Options{Domain: d},
		Conns: noConns{t}, Auth: svc, Middlewares: sec.Middlewares})
	if err != nil {
		t.Fatal(err)
	}
	fs, err := storage.NewFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ui, err := web.New(web.Options{Dir: dist, LogoAppDir: logo})
	if err != nil {
		t.Fatal(err)
	}
	gosrv := httptest.NewServer(routes(routeDeps{
		Stack: stack, Auth: svc, DB: fakePinger{}, SettingsSecret: []byte("segreto-impostazioni-di-test"),
		Files:   storage.NewFiles(fs, storage.Options{}),
		Backups: &backup.Service{Config: config.Backup{Dir: t.TempDir()}},
		Web:     ui,
	}))
	t.Cleanup(gosrv.Close)

	for _, c := range []struct {
		path      string
		sameCache bool // Cache-Control uguale alla 1.x
		wantCache string
	}{
		{"/", true, web.CacheIndex},
		{"/index.html", true, web.CacheIndex},
		{"/prenotazioni/42?vista=settimana", true, web.CacheIndex},
		{"/admin/utenti", true, web.CacheIndex},
		{"/assets/index-Bx12ab34.js", false, web.CacheImmutable},
		{"/assets/index-Cc56de78.css", false, web.CacheImmutable},
		{"/assets/inesistente-00000000.js", true, web.CacheIndex},
		{"/sw.js", true, web.CacheDefault},
		{"/manifest.webmanifest", true, web.CacheDefault},
		{"/logo3.png", true, web.CacheDefault},
		{"/theme-init.js", true, web.CacheDefault},
		{"/logo-app/logo1.png", true, web.CacheLogoApp},
		{"/.env", true, web.CacheIndex},
	} {
		n, g := fetch(t, node+c.path), fetch(t, gosrv.URL+c.path)
		if n.status != g.status || !bytes.Equal(n.body, g.body) {
			t.Errorf("%s: 1.x %d (%d byte), Go %d (%d byte)", c.path, n.status, len(n.body), g.status, len(g.body))
		}
		if got := g.header.Get("Cache-Control"); got != c.wantCache {
			t.Errorf("%s: Cache-Control Go %q, want %q", c.path, got, c.wantCache)
		}
		if c.sameCache && n.header.Get("Cache-Control") != g.header.Get("Cache-Control") {
			t.Errorf("%s: Cache-Control 1.x %q, Go %q", c.path, n.header.Get("Cache-Control"), g.header.Get("Cache-Control"))
		}
		if !sameType(n.header.Get("Content-Type"), g.header.Get("Content-Type")) {
			t.Errorf("%s: Content-Type 1.x %q, Go %q", c.path, n.header.Get("Content-Type"), g.header.Get("Content-Type"))
		}
		for _, h := range webSecurityHeaders {
			if n.header.Get(h) != g.header.Get(h) {
				t.Errorf("%s: header %s 1.x %q, Go %q", c.path, h, n.header.Get(h), g.header.Get(h))
			}
		}
		if n.header.Get("X-Request-Id") == "" || g.header.Get("X-Request-Id") == "" {
			t.Errorf("%s: X-Request-Id mancante", c.path)
		}
		if n.header.Get("Last-Modified") != "" && g.header.Get("Last-Modified") == "" {
			t.Errorf("%s: Last-Modified mancante nel Go", c.path)
		}
		if c.path == "/" {
			var onlyN, onlyG []string
			for k := range n.header {
				if _, ok := g.header[k]; !ok {
					onlyN = append(onlyN, k)
				}
			}
			for k := range g.header {
				if _, ok := n.header[k]; !ok {
					onlyG = append(onlyG, k)
				}
			}
			t.Logf("header di /: solo 1.x %v; solo Go %v", onlyN, onlyG)
		}
	}

	// /api/* sconosciute: 404 in entrambe, JSON nel Go.
	n, g := fetch(t, node+"/api/rotta-inesistente"), fetch(t, gosrv.URL+"/api/rotta-inesistente")
	if n.status != http.StatusNotFound || g.status != http.StatusNotFound ||
		!strings.HasPrefix(g.header.Get("Content-Type"), "application/json") {
		t.Errorf("/api sconosciuta: 1.x %d, Go %d %q", n.status, g.status, g.header.Get("Content-Type"))
	}
	// Le sonde restano API anche con l'interfaccia montata.
	if g := fetch(t, gosrv.URL+"/api/health"); g.status != 200 || !strings.Contains(string(g.body), `"status":"ok"`) {
		t.Errorf("/api/health: %d %s", g.status, g.body)
	}
	// Metodi diversi da GET/HEAD fuori da /api: nessun fallback.
	req, _ := http.NewRequest(http.MethodPost, gosrv.URL+"/prenotazioni", nil)
	if res, err := http.DefaultClient.Do(req); err != nil || res.StatusCode != http.StatusNotFound {
		t.Errorf("POST /prenotazioni: %v %v", res, err)
	} else {
		_ = res.Body.Close()
	}
}

// sameType confronta i Content-Type ignorando le maiuscole del charset
// (Express scrive UTF-8, Go utf-8) e javascript/text contro application.
func sameType(a, b string) bool {
	norm := func(s string) string {
		s = strings.ToLower(strings.ReplaceAll(s, " ", ""))
		return strings.Replace(s, "application/javascript", "text/javascript", 1)
	}
	return norm(a) == norm(b)
}

type webRes struct {
	status int
	header http.Header
	body   []byte
}

func fetch(t *testing.T, url string) webRes {
	t.Helper()
	res, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return webRes{res.StatusCode, res.Header, body}
}

func webFixture(t *testing.T) (dist, logo string) {
	t.Helper()
	dist, logo = t.TempDir(), t.TempDir()
	files := map[string]string{
		filepath.Join(dist, "index.html"):                   "<!doctype html><title>Cadenza</title><script type=module src=/assets/index-Bx12ab34.js></script>",
		filepath.Join(dist, "assets", "index-Bx12ab34.js"):  "console.log('cadenza')",
		filepath.Join(dist, "assets", "index-Cc56de78.css"): "body{margin:0}",
		filepath.Join(dist, "sw.js"):                        "self.addEventListener('install',()=>{})",
		filepath.Join(dist, "manifest.webmanifest"):         `{"name":"Cadenza","start_url":"/"}`,
		filepath.Join(dist, "logo3.png"):                    "\x89PNG\r\n\x1a\nlogo",
		filepath.Join(dist, "theme-init.js"):                "document.documentElement.dataset.theme='light'",
		filepath.Join(dist, ".env"):                         "SEGRETO=1",
		filepath.Join(logo, "logo1.png"):                    "\x89PNG\r\n\x1a\nicona",
	}
	for p, body := range files {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dist, logo
}

// startNodeWeb avvia la 1.x e restituisce l'URL base.
func startNodeWeb(t *testing.T, dist, logo string) string {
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
	port := l.Addr().(*net.TCPAddr).Port
	_ = l.Close()

	tmp := t.TempDir()
	script := filepath.Join(tmp, "start-web-1x.js")
	if err := os.WriteFile(script, []byte(startNodeWebScript), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(ctx, nodeBin, script, root, dist, logo)
	cmd.Dir = root
	cmd.Env = append(os.Environ(),
		"NODE_ENV=development",
		"PORT="+strconv.Itoa(port),
		"DB_DIALECT=sqlite",
		"DB_STORAGE="+filepath.Join(tmp, "web.sqlite"),
		"DB_LOGGING=false",
		"JWT_SECRET=confronto-web-0123456789abcdef0123456789abcdef",
		"SESSION_SECRET=confronto",
		"LOG_LEVEL=silent",
	)
	logFile, err := os.Create(filepath.Join(tmp, "node1x.log"))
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
				t.Logf("log della 1.x:\n%s", out)
			}
		}
	})
	base := "http://127.0.0.1:" + strconv.Itoa(port)
	deadline := time.Now().Add(60 * time.Second)
	for {
		if res, err := http.Get(base + "/api/health"); err == nil {
			_ = res.Body.Close()
			if res.StatusCode == http.StatusOK {
				return base
			}
		}
		select {
		case <-exited:
			t.Fatal("la 1.x è uscita durante l'avvio")
		default:
		}
		if time.Now().After(deadline) {
			t.Fatal("la 1.x non risponde")
		}
		time.Sleep(200 * time.Millisecond)
	}
}
