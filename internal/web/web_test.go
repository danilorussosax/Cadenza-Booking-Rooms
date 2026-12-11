package web

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeDist crea una build finta del frontend con i file tipici di Vite.
func fakeDist(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"index.html":                 "<!doctype html><title>Cadenza</title>",
		"assets/index-Bx12ab34.js":   "console.log('app')",
		"assets/index-Cc56de78.css":  "body{}",
		"sw.js":                      "self.addEventListener('install',()=>{})",
		"manifest.webmanifest":       `{"name":"Cadenza"}`,
		"logo3.png":                  "\x89PNG\r\n\x1a\n",
		"logo-app/logo1.png":         "\x89PNG\r\n\x1a\ndist",
		".env":                       "SEGRETO=1",
		"assets/.nascosto":           "x",
		"theme-init.js":              "document.documentElement.dataset.t='l'",
		"sub/index.html":             "<!doctype html><title>sub</title>",
		"assets/fonts/inter-abc.wof": "font",
	}
	for name, body := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func get(t *testing.T, h http.Handler, method, target string, hdr ...string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, target, nil)
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestNewRichiedeIndex(t *testing.T) {
	if _, err := New(Options{}); err == nil {
		t.Error("cartella vuota accettata")
	}
	if _, err := New(Options{Dir: t.TempDir()}); err == nil {
		t.Error("cartella senza index.html accettata")
	}
}

func TestServe(t *testing.T) {
	dist := fakeDist(t)
	logo := t.TempDir()
	if err := os.WriteFile(filepath.Join(logo, "logo1.png"), []byte("\x89PNG\r\n\x1a\nsorgente"), 0o644); err != nil {
		t.Fatal(err)
	}
	h, err := New(Options{Dir: dist, LogoAppDir: logo})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		target, body, cache, ctype string
	}{
		{"/", "<title>Cadenza</title>", CacheIndex, "text/html; charset=utf-8"},
		{"/index.html", "<title>Cadenza</title>", CacheIndex, "text/html; charset=utf-8"},
		{"/prenotazioni/123", "<title>Cadenza</title>", CacheIndex, "text/html; charset=utf-8"},
		{"/assets/manca-123.js", "<title>Cadenza</title>", CacheIndex, ""},
		{"/assets", "<title>Cadenza</title>", CacheIndex, ""},
		{"/.env", "<title>Cadenza</title>", CacheIndex, ""},
		{"/assets/.nascosto", "<title>Cadenza</title>", CacheIndex, ""},
		{"/../../etc/passwd", "<title>Cadenza</title>", CacheIndex, ""},
		{"/sub/index.html", "<title>sub</title>", CacheIndex, ""},
		{"/assets/index-Bx12ab34.js", "console.log", CacheImmutable, "text/javascript; charset=utf-8"},
		{"/assets/index-Cc56de78.css", "body{}", CacheImmutable, "text/css; charset=utf-8"},
		{"/sw.js", "install", CacheDefault, "text/javascript; charset=utf-8"},
		{"/manifest.webmanifest", `"Cadenza"`, CacheDefault, "application/manifest+json; charset=utf-8"},
		{"/logo3.png", "PNG", CacheDefault, "image/png"},
		{"/logo-app/logo1.png", "sorgente", CacheLogoApp, "image/png"},
	} {
		rec := get(t, h, http.MethodGet, tc.target)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), tc.body) {
			t.Errorf("%s: %d %q", tc.target, rec.Code, rec.Body)
			continue
		}
		if got := rec.Header().Get("Cache-Control"); got != tc.cache {
			t.Errorf("%s: Cache-Control %q, want %q", tc.target, got, tc.cache)
		}
		if tc.ctype != "" && rec.Header().Get("Content-Type") != tc.ctype {
			t.Errorf("%s: Content-Type %q, want %q", tc.target, rec.Header().Get("Content-Type"), tc.ctype)
		}
	}

	// HEAD e richieste condizionali.
	if rec := get(t, h, http.MethodHead, "/assets/index-Bx12ab34.js"); rec.Code != 200 || rec.Body.Len() != 0 {
		t.Errorf("HEAD: %d %q", rec.Code, rec.Body)
	}
	lm := get(t, h, http.MethodGet, "/logo3.png").Header().Get("Last-Modified")
	if lm == "" {
		t.Fatal("Last-Modified mancante")
	}
	if rec := get(t, h, http.MethodGet, "/logo3.png", "If-Modified-Since", lm); rec.Code != http.StatusNotModified {
		t.Errorf("If-Modified-Since: %d", rec.Code)
	}
	future := time.Now().Add(time.Hour).UTC().Format(http.TimeFormat)
	if rec := get(t, h, http.MethodGet, "/logo3.png", "If-Modified-Since", future); rec.Code != http.StatusNotModified {
		t.Errorf("If-Modified-Since futuro: %d", rec.Code)
	}
}

// TestSymlinkFuori: un link simbolico che esce da dist non si segue.
func TestSymlinkFuori(t *testing.T) {
	dist := fakeDist(t)
	secret := filepath.Join(t.TempDir(), "segreto.txt")
	if err := os.WriteFile(secret, []byte("SEGRETO"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secret, filepath.Join(dist, "fuori.txt")); err != nil {
		t.Skip("symlink non supportati:", err)
	}
	h, err := New(Options{Dir: dist})
	if err != nil {
		t.Fatal(err)
	}
	if rec := get(t, h, http.MethodGet, "/fuori.txt"); strings.Contains(rec.Body.String(), "SEGRETO") {
		t.Error("link simbolico fuori da dist seguito")
	}
}

func TestAccepts(t *testing.T) {
	for target, want := range map[string]bool{
		"GET /":                 true,
		"GET /prenotazioni":     true,
		"HEAD /assets/x.js":     true,
		"GET /apix":             true,
		"GET /api":              false,
		"GET /api/":             false,
		"GET /api/sconosciuta":  false,
		"POST /prenotazioni":    false,
		"DELETE /":              false,
		"OPTIONS /index.html":   false,
		"GET /api/health/extra": false,
	} {
		method, p, _ := strings.Cut(target, " ")
		if got := Accepts(httptest.NewRequest(method, p, nil)); got != want {
			t.Errorf("Accepts(%s) = %t, want %t", target, got, want)
		}
	}
}
