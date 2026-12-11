package authapi

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"path"
	"strconv"
	"strings"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// Foto del profilo (POST/DELETE /api/auth/me/photo): multipart con il campo
// "file", PNG, JPEG o WEBP fino a 2 MB, salvata senza elaborazione come
// nella 1.x (profilo "profile" di services/storage.js) con il nome
// user-<id>-<millisecondi><estensione dal MIME> e servita da /storage/.

// PhotoStore salva e rimuove le foto del profilo dell'istituto della
// richiesta. Nel core è NewPhotoStore sopra internal/storage (una cartella
// per istituto); senza PhotoStore le rotte non sono montate.
type PhotoStore interface {
	// Save salva data con il nome dato e restituisce l'URL pubblico
	// (nella 1.x "/storage/<nome>").
	Save(ctx context.Context, name string, data []byte) (url string, err error)
	// Remove elimina una foto salvata in precedenza; un URL non gestito
	// (esterno, vuoto) non è un errore.
	Remove(ctx context.Context, url string) error
}

const maxPhotoBytes = 2 << 20

// photoExt è MIME_TO_EXT della 1.x: l'estensione salvata deriva dal MIME,
// non dal nome del file scelto dal client.
var photoExt = map[string]string{"image/png": ".png", "image/jpeg": ".jpg", "image/webp": ".webp"}

var photoClaimedExt = map[string]bool{".png": true, ".jpg": true, ".jpeg": true, ".webp": true}

// Messaggi. Formato ed estensione non validi e file troppo grande nella 1.x
// sono 500 (errori di multer non gestiti): qui sono 400 e 413.
const (
	msgNoFile        = "Nessun file caricato"
	msgPhotoFormat   = "Formato non supportato (usa PNG, JPG o WEBP)"
	msgPhotoExt      = "Estensione non valida"
	msgPhotoTooLarge = "File troppo grande (massimo 2 MB)"
)

// uploadPhoto è POST /api/auth/me/photo: salva la nuova foto, rimuove la
// vecchia e aggiorna profilePhotoUrl. { user, profilePhotoUrl }.
func (h *handler) uploadPhoto(w http.ResponseWriter, r *http.Request) error {
	u, q, err := currentUser(r)
	if err != nil {
		return err
	}
	mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if mt != "multipart/form-data" {
		return apierror.HTTP(http.StatusBadRequest, msgNoFile)
	}
	mr, err := r.MultipartReader()
	if err != nil {
		return apierror.HTTP(http.StatusBadRequest, msgNoFile)
	}
	var data []byte
	var ext string
	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return apierror.HTTP(http.StatusBadRequest, "Corpo multipart non valido")
		}
		if part.FormName() != "file" || part.FileName() == "" || data != nil {
			_ = part.Close()
			continue
		}
		pmt, _, _ := mime.ParseMediaType(part.Header.Get("Content-Type"))
		var ok bool
		if ext, ok = photoExt[pmt]; !ok {
			return apierror.HTTP(http.StatusBadRequest, msgPhotoFormat)
		}
		if claimed := strings.ToLower(path.Ext(part.FileName())); claimed != "" && !photoClaimedExt[claimed] {
			return apierror.HTTP(http.StatusBadRequest, msgPhotoExt)
		}
		data, err = io.ReadAll(io.LimitReader(part, maxPhotoBytes+1))
		if err != nil {
			return apierror.HTTP(http.StatusBadRequest, "Corpo multipart non valido")
		}
		if len(data) > maxPhotoBytes {
			return apierror.HTTP(http.StatusRequestEntityTooLarge, msgPhotoTooLarge)
		}
	}
	if data == nil {
		return apierror.HTTP(http.StatusBadRequest, msgNoFile)
	}
	ctx := r.Context()
	now := h.clock()
	name := "user-" + strconv.Itoa(int(u.ID)) + "-" + strconv.FormatInt(now.UnixMilli(), 10) + ext
	url, err := h.photos.Save(ctx, name, data)
	if err != nil {
		return err
	}
	h.removePhoto(ctx, u.ProfilePhotoUrl)
	fresh, err := q.AuthFlowSetProfilePhoto(ctx, tenantdb.AuthFlowSetProfilePhotoParams{PhotoUrl: &url, Now: now, ID: u.ID})
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, struct {
		User            SafeUser `json:"user"`
		ProfilePhotoURL string   `json:"profilePhotoUrl"`
	}{NewSafeUser(fresh), url})
}

// deletePhoto è DELETE /api/auth/me/photo: rimuove la foto. { user }.
func (h *handler) deletePhoto(w http.ResponseWriter, r *http.Request) error {
	u, q, err := currentUser(r)
	if err != nil {
		return err
	}
	h.removePhoto(r.Context(), u.ProfilePhotoUrl)
	out := u
	if u.ProfilePhotoUrl != nil {
		// save() della 1.x: senza modifiche non scrive.
		if out, err = q.AuthFlowSetProfilePhoto(r.Context(), tenantdb.AuthFlowSetProfilePhotoParams{Now: h.clock(), ID: u.ID}); err != nil {
			return err
		}
	}
	return writeJSON(w, http.StatusOK, struct {
		User SafeUser `json:"user"`
	}{NewSafeUser(out)})
}

// removePhoto è removeStored della 1.x: non fallisce mai.
func (h *handler) removePhoto(ctx context.Context, url *string) {
	if url == nil || *url == "" {
		return
	}
	if err := h.photos.Remove(ctx, *url); err != nil {
		slog.Default().WarnContext(ctx, "rimozione della vecchia foto del profilo fallita", "url", *url, "err", err)
	}
}
