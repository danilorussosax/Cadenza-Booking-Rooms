package loansapi

import (
	"context"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// PhotoStore conserva le foto degli strumenti (storage.replaceImage e
// storage.removeStored della 1.x: ridimensionamento 1200×675 in WEBP e file
// sotto /storage). Nel core è NewPhotoStore sopra internal/storage (una
// cartella per istituto); senza PhotoStore le rotte delle foto non sono
// montate.
type PhotoStore interface {
	// Replace salva data come foto dello strumento, rimuove oldURL (se non
	// vuoto) e restituisce l'URL pubblico della nuova foto. Un'immagine non
	// valida restituisce ErrImageFormat.
	Replace(ctx context.Context, oldURL string, data []byte, instrumentID int32) (string, error)
	// Remove elimina la foto (best-effort: un file mancante non è un errore).
	Remove(ctx context.Context, url string) error
}

// ErrImageFormat: l'immagine non è valida o il formato non è supportato.
var ErrImageFormat = errors.New("loansapi: immagine non valida o formato non supportato")

// Limiti dell'upload (PROFILES.instrument e il fileFilter della 1.x).
const maxPhotoBytes = 8 << 20

var allowedPhotoMIME = []string{"image/png", "image/jpeg", "image/webp", "image/heic", "image/heif"}

// removePhoto è tryDeleteOldPhoto: best-effort, gli errori finiscono nel log.
func (h *handlers) removePhoto(r *http.Request, url *string) {
	if h.photos == nil || url == nil || *url == "" {
		return
	}
	if err := h.photos.Remove(r.Context(), *url); err != nil {
		h.log.WarnContext(r.Context(), "loansapi: foto dello strumento non rimossa", "url", *url, "err", err)
	}
}

// uploadPhoto è POST /api/instruments/{id}/photo (campo "file"). Un formato
// non ammesso o un file oltre gli 8 MB rispondono 400/413 (nella 1.x
// l'errore di multer diventa un 500).
func (h *handlers) uploadPhoto(w http.ResponseWriter, r *http.Request) error {
	data, err := readPhoto(w, r)
	if err != nil {
		return err
	}
	db, err := conn(r)
	if err != nil {
		return err
	}
	q := tenantdb.New(db)
	id := configkit.PathInt32(r, "id")
	cur, err := q.LoansInstrumentByID(r.Context(), id)
	if errors.Is(err, pgx.ErrNoRows) {
		return notFound(msgInstrumentNotFound)
	}
	if err != nil {
		return err
	}
	if data == nil {
		return apierror.New(apierror.CodeValidationFailed, "Nessun file caricato")
	}
	url, err := h.photos.Replace(r.Context(), deref(cur.PhotoUrl), data, cur.ID)
	if errors.Is(err, ErrImageFormat) {
		return apierror.New(apierror.CodeFileFormatUnsupported, "Immagine non valida o formato non supportato")
	}
	if err != nil {
		return err
	}
	out := cur
	if !strEq(cur.PhotoUrl, &url) {
		cur.PhotoUrl = &url
		if out, err = q.LoansInstrumentUpdate(r.Context(), updateParams(cur, h.loans.Now())); err != nil {
			return err
		}
	}
	return configkit.WriteJSON(w, http.StatusOK, map[string]any{"instrument": newInstrumentJSON(out), "photoUrl": url})
}

// readPhoto legge il campo "file" del multipart (nil se manca).
func readPhoto(w http.ResponseWriter, r *http.Request) ([]byte, error) {
	r.Body = http.MaxBytesReader(w, r.Body, maxPhotoBytes+1<<20)
	mr, err := r.MultipartReader()
	if err != nil {
		return nil, nil // nessun multipart: req.file assente
	}
	for {
		part, err := mr.NextPart()
		if err == io.EOF {
			return nil, nil
		}
		if err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				return nil, apierror.HTTP(http.StatusRequestEntityTooLarge, "File troppo grande")
			}
			return nil, apierror.HTTP(http.StatusBadRequest, "Corpo della richiesta non valido")
		}
		if part.FormName() != "file" || part.FileName() == "" {
			_ = part.Close()
			continue
		}
		return readPart(part)
	}
}

func readPart(part *multipart.Part) ([]byte, error) {
	defer part.Close()
	if !slices.Contains(allowedPhotoMIME, part.Header.Get("Content-Type")) {
		return nil, apierror.New(apierror.CodeFileFormatUnsupported, "Formato non supportato (usa PNG, JPG, WEBP o HEIC)")
	}
	data, err := io.ReadAll(io.LimitReader(part, maxPhotoBytes+1))
	if err != nil {
		return nil, apierror.HTTP(http.StatusBadRequest, "Corpo della richiesta non valido")
	}
	if len(data) > maxPhotoBytes {
		return nil, apierror.HTTP(http.StatusRequestEntityTooLarge, "File troppo grande")
	}
	return data, nil
}

// deletePhoto è DELETE /api/instruments/{id}/photo.
func (h *handlers) deletePhoto(w http.ResponseWriter, r *http.Request) error {
	q, err := queries(r)
	if err != nil {
		return err
	}
	id := configkit.PathInt32(r, "id")
	cur, err := q.LoansInstrumentByID(r.Context(), id)
	if errors.Is(err, pgx.ErrNoRows) {
		return notFound(msgInstrumentNotFound)
	}
	if err != nil {
		return err
	}
	h.removePhoto(r, cur.PhotoUrl)
	out := cur
	if cur.PhotoUrl != nil {
		cur.PhotoUrl = nil
		if out, err = q.LoansInstrumentUpdate(r.Context(), updateParams(cur, h.loans.Now())); err != nil {
			return err
		}
	}
	return configkit.WriteJSON(w, http.StatusOK, map[string]any{"instrument": newInstrumentJSON(out)})
}
