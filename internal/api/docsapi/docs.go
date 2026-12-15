package docsapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"math"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/access"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
)

// Messaggi della 1.x (routes/docs.js).
const (
	msgManualNotFound     = "Manuale non trovato"
	msgManualForbidden    = "Manuale non disponibile per il tuo ruolo"
	msgManualFileMissing  = "File manuale non disponibile"
	msgBadFilename        = "Filename non valido"
	msgScreenshotNotFound = "Screenshot non trovato"
)

// screenshotsDir è la sottocartella di DocsDir con gli screenshot.
const screenshotsDir = "screenshots"

// manual è una voce di MANUALS della 1.x.
type manual struct {
	slug, file, title string
	roles             []string // ruoli che lo leggono; admin c'è sempre
}

// manuals sono i manuali della 1.x, nell'ordine di Object.entries(MANUALS).
var manuals = []manual{
	{"admin", "MANUALE_ADMIN.md", "Manuale Amministratore", []string{auth.RoleAdmin}},
	{"docente", "MANUALE_DOCENTE.md", "Manuale Docente", []string{auth.RoleAdmin, auth.RoleDocente}},
	{"studente", "MANUALE_STUDENTE.md", "Manuale Studente", []string{auth.RoleAdmin, auth.RoleStudente}},
}

func findManual(slug string) (manual, bool) {
	for _, m := range manuals {
		if m.slug == slug {
			return m, true
		}
	}
	return manual{}, false
}

// canRead è canRead della 1.x: conta il ruolo (vedi il doc del pacchetto per
// l'admin non approvato). In più, chi ha permessi di amministrazione da un ruolo
// configurabile (ADR-001) legge il manuale dell'amministratore.
func (m manual) canRead(u auth.User) bool {
	for _, r := range m.roles {
		if r == u.Role {
			return true
		}
	}
	return m.slug == "admin" && access.HasAdminArea(u)
}

// screenshotRe è la whitelist del nome dello screenshot della 1.x
// (/^[a-z0-9._-]+\.png$/i): niente separatori, quindi niente traversal.
var screenshotRe = regexp.MustCompile(`(?i)^[a-z0-9._-]+\.png$`)

type docs struct {
	dir string
}

// list è GET /api/docs: i manuali leggibili dal ruolo dell'utente.
func (d *docs) list(w http.ResponseWriter, r *http.Request) error {
	type item struct {
		Slug  string `json:"slug"`
		Title string `json:"title"`
	}
	user := configkit.Identity(r)
	items := []item{}
	for _, m := range manuals {
		if m.canRead(user) {
			items = append(items, item{m.slug, m.title})
		}
	}
	return sendJSON(w, r, map[string]any{"manuals": items})
}

// manual è GET /api/docs/{slug}: il Markdown del manuale, se il ruolo lo
// può leggere.
func (d *docs) manual(w http.ResponseWriter, r *http.Request) error {
	m, ok := findManual(r.PathValue("slug"))
	if !ok {
		return apierror.New(apierror.CodeNotFound, msgManualNotFound, apierror.WithStatus(http.StatusNotFound))
	}
	if !m.canRead(configkit.Identity(r)) {
		return apierror.New(apierror.CodeForbidden, msgManualForbidden, apierror.WithStatus(http.StatusForbidden))
	}
	content, err := readConfined(d.dir, m.file)
	if err != nil {
		return apierror.New(apierror.CodeNotFound, msgManualFileMissing, apierror.WithStatus(http.StatusNotFound))
	}
	// Cache 5 minuti: l'admin che pubblica un manuale corretto lo vede
	// entro 5 minuti.
	w.Header().Set("Cache-Control", "private, max-age=300")
	return send(w, r, "text/markdown; charset=utf-8", content)
}

// screenshot è GET /api/docs/screenshots/{file} e
// GET /api/docs/{slug}/screenshots/{file} (slug ignorato): pubblico, perché
// gli <img> non mandano l'header Authorization. Gli screenshot mostrano la
// UI generica, senza dati personali.
func (d *docs) screenshot(w http.ResponseWriter, r *http.Request) error {
	name := r.PathValue("file")
	if !screenshotRe.MatchString(name) {
		return apierror.HTTP(http.StatusBadRequest, msgBadFilename)
	}
	notFound := apierror.HTTP(http.StatusNotFound, msgScreenshotNotFound)
	f, info, err := openConfined(d.dir, screenshotsDir, name)
	if err != nil {
		return notFound
	}
	defer f.Close()
	// Intestazioni di res.sendFile (modulo send): tipo dall'estensione,
	// ETag debole da dimensione e mtime, Last-Modified e Range li gestisce
	// ServeContent.
	h := w.Header()
	h.Set("Cache-Control", "public, max-age=86400")
	h.Set("Content-Type", "image/png")
	h.Set("ETag", `W/"`+strconv.FormatInt(info.Size(), 16)+"-"+strconv.FormatInt(jsMtimeMs(info.ModTime()), 16)+`"`)
	http.ServeContent(w, r, name, info.ModTime().Truncate(time.Second), f)
	return nil
}

// readConfined legge name dentro dir senza uscirne (os.Root: niente "..",
// niente symlink verso fuori). Solo file regolari.
func readConfined(dir, name string) ([]byte, error) {
	f, _, err := openConfined(dir, ".", name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(f)
}

// errNotRegular: il nome esiste ma non è un file regolare.
var errNotRegular = errors.New("docsapi: non è un file regolare")

// openConfined apre sub/name dentro dir con os.Root. dir vuota → nessun file.
func openConfined(dir, sub, name string) (*os.File, fs.FileInfo, error) {
	if dir == "" {
		return nil, nil, fs.ErrNotExist
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, nil, err
	}
	defer root.Close()
	path := sub + "/" + name
	// Prima lo stat: aprire una FIFO in lettura bloccherebbe la richiesta
	// finché qualcuno non ci scrive.
	if st, err := root.Stat(path); err != nil {
		return nil, nil, err
	} else if !st.Mode().IsRegular() {
		return nil, nil, errNotRegular
	}
	f, err := root.Open(path)
	if err != nil {
		return nil, nil, err
	}
	info, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, nil, err
	}
	if !info.Mode().IsRegular() {
		f.Close()
		return nil, nil, errNotRegular
	}
	return f, info, nil
}

// sendJSON è res.json di Express per una GET: JSON.stringify (niente escape
// HTML, nessun a capo finale), Content-Type con charset ed ETag.
func sendJSON(w http.ResponseWriter, r *http.Request, v any) error {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return err
	}
	return send(w, r, "application/json; charset=utf-8", bytes.TrimSuffix(buf.Bytes(), []byte("\n")))
}

// jsMtimeMs è il mtime in millisecondi come lo vede Node: fs.Stats.mtime è
// new Date(Math.round(sec*1e3 + nsec/1e6)), quindi arrotondato e non
// troncato. Serve a ETag e date identici a quelli della 1.x.
func jsMtimeMs(t time.Time) int64 {
	return int64(math.Round(float64(t.Unix())*1e3 + float64(t.Nanosecond())/1e6))
}
