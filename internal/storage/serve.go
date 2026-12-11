package storage

import (
	"errors"
	"io"
	"log/slog"
	"net/http"
	"path"
	"strconv"
	"strings"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
)

// ServePattern è il pattern da montare per Handler (GET vale anche per HEAD).
const ServePattern = "GET /storage/{name}"

// Header di express.static nella 1.x (app.js: maxAge '7d', etag):
//
//	Cache-Control: public, max-age=604800   (no-store per le foto del profilo, user-*)
//	Content-Disposition: attachment          (un file caricato non si apre mai inline)
//	ETag: W/"<dimensione hex>-<mtime ms hex>" e Last-Modified
//	Accept-Ranges: bytes
const (
	cacheControl        = "public, max-age=604800"
	cacheControlProfile = "no-store"
	profilePrefix       = "user-"
)

// contentTypes sono i tipi dei file che le rotte salvano (mime della 1.x,
// senza dipendere dal database dei MIME del sistema).
var contentTypes = map[string]string{
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".png":  "image/png",
	".webp": "image/webp",
	".gif":  "image/gif",
	".svg":  "image/svg+xml",
}

// Handler serve GET e HEAD /storage/{name} dallo spazio dell'istituto della
// richiesta: va montato dietro la risoluzione del tenant dall'host (nel
// core: Router.Tenant). Un file di un altro istituto, un nome non valido o
// un file assente rispondono 404 in JSON.
//
// Differenza dalla 1.x: un file assente lì passa al fallback della SPA (200
// con index.html); qui è 404.
func (f *Files) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := r.PathValue("name")
		obj, err := f.OpenName(r.Context(), name)
		if err != nil {
			if !errors.Is(err, ErrNotFound) && !errors.Is(err, ErrInvalidName) {
				slog.Default().ErrorContext(r.Context(), "storage: lettura di un file caricato non riuscita", "name", name, "err", err)
			}
			apierror.Write(w, apierror.New(apierror.CodeNotFound, "File non trovato", apierror.WithStatus(http.StatusNotFound)))
			return
		}
		defer obj.Body.Close()
		h := w.Header()
		ct, ok := contentTypes[strings.ToLower(path.Ext(name))]
		if !ok {
			ct = "application/octet-stream"
		}
		h.Set("Content-Type", ct)
		if strings.HasPrefix(name, profilePrefix) {
			h.Set("Cache-Control", cacheControlProfile)
		} else {
			h.Set("Cache-Control", cacheControl)
		}
		h.Set("Content-Disposition", "attachment")
		h.Set("Accept-Ranges", "bytes")
		h.Set("ETag", `W/"`+strconv.FormatInt(obj.Size, 16)+"-"+strconv.FormatInt(obj.ModTime.UnixMilli(), 16)+`"`)
		if rs, ok := obj.Body.(io.ReadSeeker); ok {
			http.ServeContent(w, r, "", obj.ModTime, rs)
			return
		}
		// Archivio senza seek (oggetti remoti): niente Range, intero file.
		if !obj.ModTime.IsZero() {
			h.Set("Last-Modified", obj.ModTime.UTC().Format(http.TimeFormat))
		}
		h.Set("Content-Length", strconv.FormatInt(obj.Size, 10))
		if r.Method == http.MethodHead {
			return
		}
		_, _ = io.Copy(w, obj.Body)
	})
}
