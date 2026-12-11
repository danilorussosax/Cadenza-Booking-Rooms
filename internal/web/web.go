// Package web serve l'interfaccia React (frontend/dist) dal core, come
// backend/app.js della 1.x con serveFrontend:
//
//   - i file di dist con lo stesso Content-Type, Last-Modified e richieste
//     condizionali (If-Modified-Since, Range) di express.static;
//   - index.html, anche come fallback della SPA, con
//     "Cache-Control: no-cache, no-store, must-revalidate": un rilascio nuovo
//     arriva al primo caricamento;
//   - gli asset di Vite con l'hash nel nome (assets/…) con cache lunga e
//     immutable (nella 1.x la metteva nginx davanti al backend); gli altri
//     file con "public, max-age=0", il default di express.static;
//   - /logo-app/ prima dalla cartella delle icone (LogoAppDir, 5 minuti di
//     cache come la 1.x), poi da dist;
//   - ogni percorso che non è un file (o è nascosto: un segmento che inizia
//     con ".", come i dotfile ignorati da express.static) riceve index.html,
//     così il router del frontend gestisce /prenotazioni, /admin/… .
//
// Le /api/* non arrivano mai qui: chi monta l'handler (httpx.Router.Web) lo
// usa solo per GET e HEAD fuori da /api che nessuna rotta ha riconosciuto, e
// le /api/* sconosciute restano 404 JSON. Gli header di sicurezza (CSP,
// HSTS, …) li mette il middleware esterno del core, uguale per API e pagine.
//
// I file si aprono con os.Root sulla cartella: "..", percorsi assoluti e link
// simbolici che escono da dist sono rifiutati dal kernel.
package web

import (
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// Valori di Cache-Control.
const (
	CacheIndex     = "no-cache, no-store, must-revalidate"
	CacheImmutable = "public, max-age=31536000, immutable"
	CacheDefault   = "public, max-age=0"
	CacheLogoApp   = "public, max-age=300"
)

// Options configura New.
type Options struct {
	// Dir è la cartella della build del frontend (WEB_DIR, di solito
	// frontend/dist); deve contenere index.html.
	Dir string
	// LogoAppDir è la cartella delle icone dell'app (APP_ICONS_DIR), servita
	// su /logo-app/ prima di dist; vuota o inesistente = solo dist.
	LogoAppDir string
}

// Handler serve l'interfaccia web.
type Handler struct {
	dir     string
	logoDir string
}

// New controlla la cartella e restituisce l'handler.
func New(o Options) (*Handler, error) {
	if o.Dir == "" {
		return nil, errors.New("web: cartella dell'interfaccia non indicata")
	}
	dir, err := filepath.Abs(o.Dir)
	if err != nil {
		return nil, err
	}
	if info, err := os.Stat(filepath.Join(dir, "index.html")); err != nil || !info.Mode().IsRegular() {
		return nil, fmt.Errorf("web: %s/index.html non trovato (build del frontend mancante?)", dir)
	}
	h := &Handler{dir: dir}
	if o.LogoAppDir != "" {
		if info, err := os.Stat(o.LogoAppDir); err == nil && info.IsDir() {
			h.logoDir, _ = filepath.Abs(o.LogoAppDir)
		}
	}
	return h, nil
}

// Dir è la cartella servita (assoluta).
func (h *Handler) Dir() string { return h.dir }

// Accepts dice se la richiesta è per l'interfaccia: GET o HEAD fuori da /api.
func Accepts(r *http.Request) bool {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return false
	}
	p := r.URL.Path
	return p != "/api" && !strings.HasPrefix(p, "/api/")
}

// ServeHTTP serve un file di dist o, in mancanza, index.html.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	rel := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
	if rel != "" && !hidden(rel) {
		if h.logoDir != "" {
			if name, ok := strings.CutPrefix(rel, "logo-app/"); ok && serveFile(w, r, h.logoDir, name, CacheLogoApp) {
				return
			}
		}
		if serveFile(w, r, h.dir, rel, cacheControl(rel)) {
			return
		}
	}
	// Fallback della SPA (e "/"): index.html.
	if !serveFile(w, r, h.dir, "index.html", CacheIndex) {
		http.Error(w, "interfaccia non disponibile", http.StatusServiceUnavailable)
	}
}

// cacheControl sceglie la cache di un file di dist.
func cacheControl(rel string) string {
	switch {
	case path.Base(rel) == "index.html":
		return CacheIndex
	case strings.HasPrefix(rel, "assets/"):
		return CacheImmutable
	default:
		return CacheDefault
	}
}

// extraTypes sono i Content-Type dei file della build che la tabella
// interna di Go non conosce, con i valori di mime-types (express.static).
var extraTypes = map[string]string{
	".webmanifest": "application/manifest+json; charset=utf-8",
	".ico":         "image/x-icon",
	".woff":        "font/woff",
	".woff2":       "font/woff2",
	".ttf":         "font/ttf",
	".map":         "application/json; charset=utf-8",
	".txt":         "text/plain; charset=utf-8",
	".md":          "text/markdown; charset=utf-8",
}

// hidden dice se un segmento del percorso inizia con "." (dotfile).
func hidden(rel string) bool {
	for seg := range strings.SplitSeq(rel, "/") {
		if strings.HasPrefix(seg, ".") {
			return true
		}
	}
	return false
}

// serveFile serve dir/rel se è un file regolare dentro dir; false se non
// esiste (o è una cartella), così il chiamante passa al fallback.
func serveFile(w http.ResponseWriter, r *http.Request, dir, rel, cache string) bool {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return false
	}
	defer func() { _ = root.Close() }()
	f, err := root.Open(filepath.FromSlash(rel))
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Mode()&fs.ModeSymlink != 0 {
		return false
	}
	w.Header().Set("Cache-Control", cache)
	if ct, ok := extraTypes[strings.ToLower(path.Ext(rel))]; ok {
		w.Header().Set("Content-Type", ct)
	}
	// ServeContent sceglie il Content-Type dall'estensione (tabella di Go,
	// che nell'immagine non ha /etc/mime.types) e gestisce If-Modified-Since,
	// If-None-Match e Range.
	http.ServeContent(w, r, info.Name(), info.ModTime(), f)
	return true
}
