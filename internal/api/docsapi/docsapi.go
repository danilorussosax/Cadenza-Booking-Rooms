// Package docsapi porta tre piccole aree della 1.x che non toccano il
// database dell'istituto:
//
//   - la documentazione in-app (backend/routes/docs.js): GET /api/docs,
//     GET /api/docs/{slug} (manuale Markdown) e gli screenshot pubblici
//     GET /api/docs/screenshots/{file} e GET /api/docs/{slug}/screenshots/{file};
//   - l'elenco delle icone dell'app (backend/routes/appIcons.js):
//     GET /api/app-icons, pubblico;
//   - i report delle violazioni CSP (backend/routes/cspReport.js):
//     POST /api/csp-report, pubblico, sempre 204.
//
// Stessi stati, messaggi, codici, header di cache e corpi della 1.x. Le
// cartelle sono nelle Deps: DocsDir è la docs/ del repository (MANUALE_*.md
// e screenshots/), AppIconsDir è frontend/public/logo-app.
//
// Permessi dei manuali: come la 1.x conta solo il ruolo (req.user.role),
// non lo stato di approvazione. Un admin in attesa o rifiutato legge quindi
// il manuale admin: è documentazione del prodotto, uguale per tutti gli
// istituti e senza dati, e la regola «admin non approvato = non admin»
// riguarda i poteri sui dati (auth.User.IsAdmin), non la lettura del
// manuale. Con la regola applicata un admin non approvato non vedrebbe
// nessun manuale, nemmeno quello che gli serve per capire l'attesa.
//
// Differenze volute rispetto alla 1.x:
//
//   - I file si aprono con os.Root confinato alla cartella: un symlink o un
//     nome che porta fuori da DocsDir (o da screenshots/) non si segue, e
//     uno screenshot che non è un file regolare (cartella, FIFO) risponde
//     404 "Screenshot non trovato". La 1.x controlla solo il percorso
//     testuale: segue un symlink verso fuori e, per una cartella chiamata
//     x.png, passa la richiesta alle rotte successive (404 HTML di Express).
//     Un nome che comincia col punto (".x.png") è servito se esiste: la 1.x
//     lo rifiuta con un 404 di send ("Not Found", dotfiles: 'ignore').
//   - Un parametro con una codifica percentuale non UTF-8 (es. %E0) non
//     trova il manuale (404 dopo l'autenticazione) o non supera la regex del
//     nome (400); la 1.x risponde 400 "Failed to decode param" prima di
//     tutto, anche agli anonimi.
//   - POST /api/csp-report con JSON malformato, non oggetto/array o oltre il
//     limite risponde come la 1.x (400, 413, 415 per un charset non UTF)
//     ma con il messaggio italiano fisso degli altri pacchetti invece di
//     quello di body-parser (e senza stack). Content-Encoding (gzip,
//     deflate) non è decompresso: i browser non comprimono i report.
//   - Le rotte della 1.x sono senza distinzione fra maiuscole e minuscole
//     (/API/DOCS); qui, come nel resto della 2.0, il percorso è esatto.
package docsapi

import (
	"crypto/sha1"
	"encoding/base64"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
)

// Deps sono le dipendenze delle rotte.
type Deps struct {
	// Authenticate è authenticate della 1.x (nel core
	// Stack.RequireUser). Obbligatorio: senza, Register va in panic.
	Authenticate func(http.Handler) http.Handler

	// DocsDir contiene MANUALE_ADMIN.md, MANUALE_DOCENTE.md,
	// MANUALE_STUDENTE.md e la cartella screenshots/ (docs/ del
	// repository nella 1.x). Vuota: manuali e screenshot rispondono 404
	// come con i file mancanti.
	DocsDir string

	// AppIconsDir è la cartella delle icone dell'app selezionabili
	// (frontend/public/logo-app nella 1.x), servite come /logo-app/<nome>.
	// Vuota o assente: elenco vuoto.
	AppIconsDir string

	// Logger riceve i report CSP; nil → slog.Default().
	Logger *slog.Logger
}

// Register monta le rotte su mux.
//
// Pubbliche:
//
//	GET  /api/docs/screenshots/{file}
//	GET  /api/docs/{slug}/screenshots/{file}
//	GET  /api/app-icons
//	POST /api/csp-report
//
// Con login (deps.Authenticate):
//
//	GET /api/docs
//	GET /api/docs/{slug}
//
// Come Express (strict: false) ogni rotta risponde anche con la barra
// finale (/api/docs/, /api/docs/admin/, /api/csp-report/).
func Register(mux configkit.Mux, deps Deps) {
	rt := configkit.NewRoutes("docsapi", mux, deps.Authenticate)
	log := deps.Logger
	if log == nil {
		log = slog.Default()
	}
	d := &docs{dir: deps.DocsDir}
	public := func(pattern string, fn apierror.HandlerFunc) { mux.Handle(pattern, fn) }

	rt.Authed("GET /api/docs", d.list)
	rt.Authed("GET /api/docs/{$}", d.list)
	rt.Authed("GET /api/docs/{slug}", d.manual)
	rt.Authed("GET /api/docs/{slug}/{$}", d.manual)
	public("GET /api/docs/screenshots/{file}", d.screenshot)
	public("GET /api/docs/screenshots/{file}/{$}", d.screenshot)
	public("GET /api/docs/{slug}/screenshots/{file}", d.screenshot)
	public("GET /api/docs/{slug}/screenshots/{file}/{$}", d.screenshot)

	icons := &appIcons{dir: deps.AppIconsDir}
	public("GET /api/app-icons", icons.list)
	public("GET /api/app-icons/{$}", icons.list)

	csp := &cspReport{log: log.With("scope", "csp.violation")}
	public("POST /api/csp-report", csp.handle)
	public("POST /api/csp-report/{$}", csp.handle)
}

// ---------------------------------------------------------------------------
// Risposte con l'ETag di Express
// ---------------------------------------------------------------------------

// weakETag è l'ETag che res.send di Express mette su ogni corpo (impostazione
// 'etag' = 'weak', modulo etag): W/"<lunghezza esadecimale>-<SHA-1 base64,
// primi 27 caratteri>".
func weakETag(body []byte) string {
	sum := sha1.Sum(body)
	hash := base64.StdEncoding.EncodeToString(sum[:])[:27]
	return `W/"` + strconv.FormatInt(int64(len(body)), 16) + "-" + hash + `"`
}

// fresh è req.fresh di Express (modulo fresh) per una risposta con solo
// l'ETag: If-None-Match "*" o un tag uguale (confronto debole), salvo
// Cache-Control: no-cache nella richiesta.
func fresh(r *http.Request, etag string) bool {
	inm := r.Header.Get("If-None-Match")
	if inm == "" {
		return false
	}
	if cc := r.Header.Get("Cache-Control"); cc != "" && strings.Contains(strings.ToLower(cc), "no-cache") {
		return false
	}
	if strings.TrimSpace(inm) == "*" {
		return true
	}
	for _, m := range strings.Split(inm, ",") {
		m = strings.TrimSpace(m)
		if m == etag || "W/"+m == etag || m == "W/"+etag {
			return true
		}
	}
	return false
}

// send è res.send di Express per una GET riuscita: Content-Type dato, ETag
// debole, 304 se il client ha già il corpo, Content-Length.
func send(w http.ResponseWriter, r *http.Request, contentType string, body []byte) error {
	h := w.Header()
	h.Set("Content-Type", contentType)
	etag := weakETag(body)
	h.Set("ETag", etag)
	if (r.Method == http.MethodGet || r.Method == http.MethodHead) && fresh(r, etag) {
		h.Del("Content-Type")
		w.WriteHeader(http.StatusNotModified)
		return nil
	}
	h.Set("Content-Length", strconv.Itoa(len(body)))
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(body)
	}
	return nil
}
