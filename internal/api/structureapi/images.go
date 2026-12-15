package structureapi

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"mime"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/access"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/booking/checkin"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/storage"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/storage/imaging"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// Rotte con immagini, montate solo con Deps.Files (archivio per istituto):
//
//   - POST /api/structure/rooms/{id}/photo (routes/structure/roomsAdmin.js):
//     foto dell'aula ridimensionata a 1200×675 (imaging.Room);
//   - GET /api/structure/rooms/{id}/qr e GET /api/structure/rooms/qr/download-all
//     (routes/structure/roomQr.js): cartello PNG del QR di check-in di
//     un'aula e ZIP con i cartelli di tutte le aule (qr.go).
//
// Differenze volute rispetto alla 1.x:
//
//   - La foto si salva in JPEG (/storage/room-<id>-<ms>.jpg) invece che in
//     WEBP: vedi il pacchetto imaging.
//   - Un formato non ammesso dal filtro di multer e un file oltre gli 8 MB
//     rispondono 400 FILE_FORMAT_UNSUPPORTED e 413 FILE_TOO_LARGE (nella 1.x
//     l'errore di multer non gestito è un 500), come le locandine in
//     bookingsextraapi.
//   - Con Deps.Files anche logo dell'istituto e rimozioni (aule, edifici,
//     istituti, DELETE …/photo) passano dall'archivio dell'istituto invece
//     che da UploadsDir.

// Messaggi delle foto delle aule (roomsAdmin.js e il fileFilter di multer).
const (
	msgPhotoFormat  = "Formato non supportato (usa PNG, JPG, WEBP o HEIC)"
	msgImageInvalid = "Immagine non valida o formato non supportato"
	msgNoFile       = "Nessun file caricato"
	msgTooLarge     = "File troppo grande"
)

// allowedRoomPhotoMIME è ALLOWED_ROOM_PHOTO_MIME.
var allowedRoomPhotoMIME = []string{"image/png", "image/jpeg", "image/webp", "image/heic", "image/heif"}

// newWriter compone le dipendenze delle scritture.
func newWriter(deps Deps) *writer {
	w := &writer{uploads: deps.UploadsDir, files: deps.Files, log: deps.Logger, baseURL: deps.PublicBaseURL}
	if w.log == nil {
		w.log = slog.Default()
	}
	return w
}

// registerImages monta le rotte delle immagini (solo con Deps.Files).
func registerImages(mux Mux, deps Deps) {
	if deps.Files == nil {
		return
	}
	im := &images{writer: newWriter(deps), grace: checkin.Default.GraceMinutes}
	if deps.CheckIn != nil {
		im.grace = deps.CheckIn.GraceMinutes
	}
	adminOnly := access.Require(access.StructureManage)
	admin := func(pattern string, fn apierror.HandlerFunc) {
		mux.Handle(pattern, deps.Authenticate(adminOnly(requireIdentity(fn))))
	}
	admin("POST /api/structure/rooms/{id}/photo", im.uploadRoomPhoto)
	admin("GET /api/structure/rooms/{id}/qr", im.roomQr)
	admin("GET /api/structure/rooms/qr/download-all", im.downloadAllQr)
}

// images porta le dipendenze delle rotte con immagini.
type images struct {
	*writer
	grace int // minuti di tolleranza del check-in stampati nel cartello
}

// saveFile salva un file caricato senza elaborazione (il logo) e
// restituisce l'URL: nell'archivio dell'istituto con Deps.Files, altrimenti
// in UploadsDir come la 1.x.
func (wr *writer) saveFile(ctx context.Context, name string, data []byte) (string, error) {
	if wr.files != nil {
		if !storage.ValidName(name) {
			name = sanitizeName(name)
		}
		return wr.files.Save(ctx, name, data)
	}
	if err := os.MkdirAll(wr.uploads, 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(wr.uploads, name), data, 0o644); err != nil {
		return "", err
	}
	return storagePrefix + name, nil
}

// sanitizeName sostituisce con "_" i caratteri che l'archivio non ammette
// (un'estensione strana nel nome del logo caricato).
func sanitizeName(name string) string {
	b := []byte(name)
	for i, c := range b {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '.' || c == '_' || c == '-') {
			b[i] = '_'
		}
	}
	return string(b)
}

// removeFile è removeStored sull'archivio dell'istituto: best effort.
func (wr *writer) removeFile(ctx context.Context, url *string) {
	if url == nil || *url == "" {
		return
	}
	if err := wr.files.Remove(ctx, *url); err != nil {
		wr.log.WarnContext(ctx, "rimozione di un file caricato non riuscita", "url", *url, "err", err)
	}
}

// uploadRoomPhoto è POST /api/structure/rooms/{id}/photo (campo "file"):
// come multer il file si legge prima di cercare l'aula. { room, photoUrl }.
func (im *images) uploadRoomPhoto(w http.ResponseWriter, r *http.Request) error {
	data, err := readImagePart(w, r, imaging.Room.MaxBytes, allowedRoomPhotoMIME)
	if err != nil {
		return err
	}
	errNotFound := apierror.New(apierror.CodeNotFound, msgRoomNotFound, apierror.WithStatus(http.StatusNotFound))
	id, err := pathID(r, errNotFound)
	if err != nil {
		return err
	}
	q, err := queries(r)
	if err != nil {
		return err
	}
	room, err := q.ImgRoomForPhoto(r.Context(), id)
	if err != nil {
		return notFound(err, errNotFound)
	}
	if data == nil {
		return apierror.New(apierror.CodeValidationFailed, msgNoFile)
	}
	old := ""
	if room.PhotoUrl != nil {
		old = *room.PhotoUrl
	}
	url, err := im.files.ReplaceImage(r.Context(), old, data, imaging.Room, int64(room.ID))
	if errors.Is(err, storage.ErrImageFormat) {
		return apierror.New(apierror.CodeFileFormatUnsupported, msgImageInvalid)
	}
	if err != nil {
		return err
	}
	saved, err := q.SetRoomPhoto(r.Context(), tenantdb.SetRoomPhotoParams{ID: id, PhotoUrl: &url, Now: now()})
	if err != nil {
		return err
	}
	return writeJSON(w, map[string]any{"room": newRoom(saved), "photoUrl": url})
}

// readImagePart legge il campo "file" del multipart come multer (memoria,
// limite fileSize, fileFilter sul MIME dichiarato): nil se manca.
func readImagePart(w http.ResponseWriter, r *http.Request, limit int64, allowed []string) ([]byte, error) {
	mt, params, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if mt != "multipart/form-data" || params["boundary"] == "" {
		return nil, nil
	}
	mr := multipart.NewReader(http.MaxBytesReader(w, r.Body, limit+1<<20), params["boundary"])
	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			return nil, nil
		}
		if err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				return nil, errFileTooLarge()
			}
			return nil, apierror.HTTP(http.StatusBadRequest, "Corpo della richiesta non valido")
		}
		if part.FormName() != "file" || part.FileName() == "" {
			_ = part.Close()
			continue
		}
		if !slices.Contains(allowed, part.Header.Get("Content-Type")) {
			_ = part.Close()
			return nil, apierror.New(apierror.CodeFileFormatUnsupported, msgPhotoFormat)
		}
		data, err := io.ReadAll(io.LimitReader(part, limit+1))
		_ = part.Close()
		if err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				return nil, errFileTooLarge()
			}
			return nil, apierror.HTTP(http.StatusBadRequest, "Corpo della richiesta non valido")
		}
		if int64(len(data)) > limit {
			return nil, errFileTooLarge()
		}
		return data, nil
	}
}

func errFileTooLarge() error {
	return apierror.New(apierror.CodeFileTooLarge, msgTooLarge, apierror.WithStatus(http.StatusRequestEntityTooLarge))
}

// roomIDString è l'id dell'aula nel percorso dell'URL del QR.
func roomIDString(id int32) string { return strconv.FormatInt(int64(id), 10) }
