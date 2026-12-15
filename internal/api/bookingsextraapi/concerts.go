package bookingsextraapi

import (
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/access"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/booking"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// Tipi di evento ammessi per la scheda (ConcertInfo.eventType).
var concertEventTypes = []string{"concerto", "saggio", "masterclass", "conferenza", "lezione_aperta"}

// Formati accettati per la locandina (ALLOWED_POSTER_MIME).
var posterMIME = []string{"image/png", "image/jpeg", "image/webp", "image/heic", "image/heif"}

var langRE = regexp.MustCompile(`^[a-z]{2}$`)

// concertContext è loadConcertContext della 1.x: la prenotazione (404), il
// permesso concert:modify (proprietario o admin, 403), il tipo concerto
// (400) e la scheda se esiste (nil altrimenti).
func concertContext(r *http.Request, q *tenantdb.Queries) (*tenantdb.Booking, *tenantdb.ConcertInfo, error) {
	ctx := r.Context()
	b, err := loadBooking(ctx, q, pathID(r, "id"))
	if err != nil {
		return nil, nil, err
	}
	if b == nil {
		return nil, nil, apierror.New(apierror.CodeNotFound, "Prenotazione non trovata", apierror.WithStatus(http.StatusNotFound))
	}
	user := configkit.Identity(r)
	if !access.Can(user, access.BookingsManage) && user.ID != int64(b.UserId) {
		return nil, nil, apierror.New(apierror.CodeForbidden, "Non autorizzato", apierror.WithStatus(http.StatusForbidden))
	}
	if b.Type == nil || string(*b.Type) != booking.TypeConcerto {
		return nil, nil, apierror.New(apierror.CodeConcertInvalidType, "La prenotazione non è di tipo concerto")
	}
	c, err := q.BxConcertByBooking(ctx, b.ID)
	if errors.Is(err, pgx.ErrNoRows) {
		return b, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	return b, &c, nil
}

// getConcert è GET /api/bookings/{id}/concert.
func (h *handlers) getConcert(w http.ResponseWriter, r *http.Request) error {
	q, err := configkit.Queries(r)
	if err != nil {
		return err
	}
	_, c, err := concertContext(r, q)
	if err != nil {
		return err
	}
	if c == nil {
		return apierror.New(apierror.CodeConcertNotFound, "Scheda concerto non presente", apierror.WithStatus(http.StatusNotFound))
	}
	return configkit.WriteJSON(w, http.StatusOK, map[string]any{"concertInfo": newConcert(*c)})
}

// putConcert è PUT /api/bookings/{id}/concert: crea (201) o aggiorna (200)
// la scheda. title obbligatorio; eventType fra i tipi ammessi; language di
// due lettere; description tagliata a 500 caratteri.
func (h *handlers) putConcert(w http.ResponseWriter, r *http.Request) error {
	body, err := configkit.ReadBody(w, r)
	if err != nil {
		return err
	}
	q, err := configkit.Queries(r)
	if err != nil {
		return err
	}
	b, c, err := concertContext(r, q)
	if err != nil {
		return err
	}
	// (req.body?.title || '').toString().trim()
	title := ""
	if configkit.Truthy(body["title"]) {
		title = configkit.JSTrim(configkit.ToString(body["title"]))
	}
	if title == "" {
		return apierror.New(apierror.CodeConcertTitleRequired, "Titolo obbligatorio")
	}
	// (x ?? '').toString()
	orEmpty := func(raw []byte) string {
		if configkit.Nullish(raw) {
			return ""
		}
		return configkit.ToString(raw)
	}
	performers, program := orEmpty(body["performers"]), orEmpty(body["program"])
	var eventType *string
	if raw := body["eventType"]; !configkit.Nullish(raw) && !isEmptyString(raw) {
		s := configkit.ToString(raw)
		if !slices.Contains(concertEventTypes, s) {
			return apierror.New(apierror.CodeConcertInvalidType, "eventType non valido")
		}
		eventType = &s
	}
	var description *string
	if configkit.Truthy(body["description"]) {
		s := configkit.SliceUTF16(configkit.ToString(body["description"]), 500)
		description = &s
	}
	var language *string
	if raw := body["language"]; !configkit.Nullish(raw) && !isEmptyString(raw) {
		s := strings.ToLower(configkit.ToString(raw))
		if !langRE.MatchString(s) {
			return apierror.New(apierror.CodeConcertInvalidLang, "language deve essere ISO 639-1 (2 lettere)")
		}
		language = &s
	}
	ctx := r.Context()
	now := configkit.JSMillis(h.now())
	if c != nil {
		// Sequelize scrive (e aggiorna updatedAt) solo se un campo cambia.
		if c.Title == title && eqStr(c.Performers, &performers) && eqStr(c.Program, &program) &&
			eqStr(c.EventType, eventType) && eqStr(c.Description, description) && eqStr(c.Language, language) {
			return configkit.WriteJSON(w, http.StatusOK, map[string]any{"concertInfo": newConcert(*c)})
		}
		upd, err := q.BxConcertUpdate(ctx, tenantdb.BxConcertUpdateParams{
			Title: title, Performers: &performers, Program: &program, EventType: eventType,
			Description: description, Language: language, Now: now, ID: c.ID,
		})
		if err != nil {
			return err
		}
		return configkit.WriteJSON(w, http.StatusOK, map[string]any{"concertInfo": newConcert(upd)})
	}
	var created tenantdb.ConcertInfo
	err = configkit.InTx(r, func(tq *tenantdb.Queries, _ pgx.Tx) error {
		row, err := tq.BxConcertRevive(ctx, tenantdb.BxConcertReviveParams{
			Title: title, Performers: &performers, Program: &program, EventType: eventType,
			Description: description, Language: language, Now: now, BookingID: b.ID,
		})
		if err == nil {
			created = row
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		created, err = tq.BxConcertInsert(ctx, tenantdb.BxConcertInsertParams{
			BookingID: b.ID, Title: title, Performers: &performers, Program: &program, EventType: eventType,
			Description: description, Language: language, Now: now,
		})
		return err
	})
	if err != nil {
		return configkit.MapDBError(err)
	}
	return configkit.WriteJSON(w, http.StatusCreated, map[string]any{"concertInfo": newConcert(created)})
}

// deleteConcert è DELETE /api/bookings/{id}/concert: rimuove la locandina e
// cancella (logicamente) la scheda.
func (h *handlers) deleteConcert(w http.ResponseWriter, r *http.Request) error {
	if _, err := configkit.ReadBody(w, r); err != nil {
		return err
	}
	q, err := configkit.Queries(r)
	if err != nil {
		return err
	}
	_, c, err := concertContext(r, q)
	if err != nil {
		return err
	}
	if c == nil {
		return configkit.WriteJSON(w, http.StatusOK, map[string]any{"message": "Nessuna scheda da cancellare"})
	}
	if h.posters != nil {
		h.posters.Remove(r.Context(), c.PosterUrl)
	}
	now := configkit.JSMillis(h.now())
	if err := q.BxConcertSoftDelete(r.Context(), tenantdb.BxConcertSoftDeleteParams{Now: &now, ID: c.ID}); err != nil {
		return err
	}
	return configkit.WriteJSON(w, http.StatusOK, map[string]any{"message": "Scheda concerto cancellata"})
}

// deletePoster è DELETE /api/bookings/{id}/concert/poster.
func (h *handlers) deletePoster(w http.ResponseWriter, r *http.Request) error {
	if _, err := configkit.ReadBody(w, r); err != nil {
		return err
	}
	q, err := configkit.Queries(r)
	if err != nil {
		return err
	}
	_, c, err := concertContext(r, q)
	if err != nil {
		return err
	}
	if c == nil {
		return configkit.WriteJSON(w, http.StatusOK, map[string]any{"message": "Nessuna locandina"})
	}
	if h.posters != nil {
		h.posters.Remove(r.Context(), c.PosterUrl)
	}
	if c.PosterUrl == nil {
		// Nessun cambiamento: Sequelize non scrive.
		return configkit.WriteJSON(w, http.StatusOK, map[string]any{"concertInfo": newConcert(*c)})
	}
	upd, err := q.BxConcertSetPoster(r.Context(), tenantdb.BxConcertSetPosterParams{
		PosterUrl: nil, Now: configkit.JSMillis(h.now()), ID: c.ID,
	})
	if err != nil {
		return err
	}
	return configkit.WriteJSON(w, http.StatusOK, map[string]any{"concertInfo": newConcert(upd)})
}

// uploadPoster è POST /api/bookings/{id}/concert/poster (multipart, campo
// "file"), montata solo con Deps.Posters. Come multer della 1.x il file è
// letto prima dei controlli sulla prenotazione: formato non ammesso o file
// troppo grande → 400.
func (h *handlers) uploadPoster(w http.ResponseWriter, r *http.Request) error {
	data, err := h.readPoster(w, r)
	if err != nil {
		return err
	}
	q, err := configkit.Queries(r)
	if err != nil {
		return err
	}
	b, c, err := concertContext(r, q)
	if err != nil {
		return err
	}
	if c == nil {
		return apierror.New(apierror.CodeConcertNotFound, "Crea prima la scheda concerto")
	}
	if data == nil {
		return apierror.New(apierror.CodeValidationFailed, "Nessun file caricato")
	}
	url, err := h.posters.Replace(r.Context(), c.PosterUrl, data, int64(b.ID))
	if err != nil {
		if h.posters.IsFormatError(err) {
			return apierror.New(apierror.CodeFileFormatUnsupported, "Immagine non valida o formato non supportato")
		}
		return err
	}
	upd, err := q.BxConcertSetPoster(r.Context(), tenantdb.BxConcertSetPosterParams{
		PosterUrl: &url, Now: configkit.JSMillis(h.now()), ID: c.ID,
	})
	if err != nil {
		return err
	}
	return configkit.WriteJSON(w, http.StatusOK, map[string]any{"concertInfo": newConcert(upd), "posterUrl": url})
}

// readPoster legge il campo "file" del multipart; nil se assente.
func (h *handlers) readPoster(w http.ResponseWriter, r *http.Request) ([]byte, error) {
	mt, params, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if mt != "multipart/form-data" || params["boundary"] == "" {
		return nil, nil
	}
	limit := h.posters.MaxBytes()
	mr := multipart.NewReader(http.MaxBytesReader(w, r.Body, limit+1<<20), params["boundary"])
	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			return nil, nil
		}
		if err != nil {
			return nil, apierror.HTTP(http.StatusBadRequest, "Corpo della richiesta non valido")
		}
		if part.FormName() != "file" || part.FileName() == "" {
			_ = part.Close()
			continue
		}
		if !slices.Contains(posterMIME, part.Header.Get("Content-Type")) {
			return nil, apierror.HTTP(http.StatusBadRequest, "Formato non supportato (usa PNG, JPG, WEBP o HEIC)")
		}
		data, err := io.ReadAll(io.LimitReader(part, limit+1))
		if err != nil {
			return nil, apierror.HTTP(http.StatusBadRequest, "Corpo della richiesta non valido")
		}
		if int64(len(data)) > limit {
			return nil, apierror.New(apierror.CodeFileTooLarge, "File troppo grande", apierror.WithStatus(http.StatusRequestEntityTooLarge))
		}
		return data, nil
	}
}

func isEmptyString(raw []byte) bool {
	s, ok := configkit.StringOf(raw)
	return ok && s == ""
}

func eqStr(a, b *string) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}
