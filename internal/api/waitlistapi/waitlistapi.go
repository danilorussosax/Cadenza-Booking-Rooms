// Package waitlistapi espone la lista d'attesa delle prenotazioni con le
// stesse risposte della 1.x (backend/routes/waitlist.js):
//
//	GET    /api/bookings/waitlist/me         le proprie code aperte ({ entries })
//	POST   /api/bookings/waitlist            iscrive a uno slot occupato
//	                                         (201 { entry }, 200 se già in coda)
//	POST   /api/bookings/waitlist/{id}/claim riscatta l'avviso: crea la
//	                                         prenotazione (201 { booking, message })
//	DELETE /api/bookings/waitlist/{id}       esce dalla coda ({ message })
//
// L'iscrizione è ammessa solo se lo slot è davvero occupato (il validatore
// delle prenotazioni lo dice con "Aula già prenotata…"). Il riscatto passa
// dal ciclo di vita (lifecycle.BookWithHooks) con la voce bloccata e chiusa
// nella stessa transazione SERIALIZABLE della prenotazione; l'uscita dalla
// coda e l'avviso al successivo stanno in waitlist.Promoter.CloseEntry.
//
// Differenze volute rispetto alla 1.x:
//
//   - un id di percorso non numerico risponde 404 come un id inesistente (la
//     1.x su PostgreSQL risponde 500 per il cast);
//   - startTime/endTime: numeri (millisecondi) e date ISO 8601 (anche con lo
//     spazio al posto di "T"); le altre forme accettate da new Date() di V8
//     sono "Date non valide". Un'ora senza fuso è nel fuso dell'istituto
//     invece che in quello del processo Node;
//   - un roomId che non è un intero positivo vale come aula inesistente (409
//     WAITLIST_NOT_NEEDED: il validatore non trova un conflitto) invece del
//     500 dell'errore di cast;
//   - dopo l'uscita dalla coda il successivo è avvisato nella stessa
//     transazione (la 1.x lo fa dopo il commit).
package waitlistapi

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/access"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/bookingjson"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/booking"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/booking/lifecycle"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/booking/waitlist"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/jsonx"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/reqctx"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// Deps sono le dipendenze delle rotte.
type Deps struct {
	// Authenticate verifica il token (authenticate della 1.x). Obbligatorio.
	Authenticate func(http.Handler) http.Handler
	// Lifecycle crea la prenotazione del riscatto. Obbligatorio.
	Lifecycle *lifecycle.Service
	// Validator controlla che lo slot sia occupato prima dell'iscrizione
	// (validateBooking della 1.x). Obbligatorio.
	Validator booking.Validator
	// Waitlist chiude le voci e avvisa il successivo; deve essere lo stesso
	// Promoter (con lo stesso Notifier) dato al ciclo di vita. nil →
	// waitlist.New senza mail.
	Waitlist *waitlist.Promoter
	// Location forza il fuso degli orari senza fuso; nil → quello del
	// tenant della richiesta.
	Location *time.Location
	// Now è l'orologio; nil → time.Now.
	Now func() time.Time
	// Logger; nil → slog.Default().
	Logger *slog.Logger
}

// Mux è ciò su cui Register monta le rotte.
type Mux = configkit.Mux

type handlers struct {
	life      *lifecycle.Service
	validator booking.Validator
	promoter  *waitlist.Promoter
	loc       *time.Location
	now       func() time.Time
	log       *slog.Logger
}

// Register monta le rotte. Il database dell'istituto (reqctx) deve essere già
// nel contesto e saper aprire transazioni (*pgxpool.Conn nel core).
func Register(mux Mux, deps Deps) {
	if deps.Lifecycle == nil {
		panic("waitlistapi: Deps.Lifecycle obbligatorio")
	}
	if deps.Validator == nil {
		panic("waitlistapi: Deps.Validator obbligatorio")
	}
	rt := configkit.NewRoutes("waitlistapi", mux, deps.Authenticate)
	h := &handlers{life: deps.Lifecycle, validator: deps.Validator, promoter: deps.Waitlist,
		loc: deps.Location, now: deps.Now, log: deps.Logger}
	if h.now == nil {
		h.now = time.Now
	}
	if h.promoter == nil {
		h.promoter = waitlist.New(waitlist.Config{Now: h.now})
	}
	if h.log == nil {
		h.log = slog.Default()
	}
	writer := func(pattern string, fn apierror.HandlerFunc) {
		mux.Handle(pattern, deps.Authenticate(auth.RequireApproved(auth.RequireCompleteProfile(apierror.Handler(fn)))))
	}
	rt.Authed("GET /api/bookings/waitlist/me", h.mine)
	writer("POST /api/bookings/waitlist", h.join)
	writer("POST /api/bookings/waitlist/{$}", h.join)
	writer("POST /api/bookings/waitlist/{id}/claim", h.claim)
	rt.Authed("DELETE /api/bookings/waitlist/{id}", h.leave)
}

// ---------------------------------------------------------------------------
// Serializzazione
// ---------------------------------------------------------------------------

// entryJSON è una BookingWaitlist con l'include room → building.
type entryJSON struct {
	ID           int32                             `json:"id"`
	UserID       int32                             `json:"userId"`
	RoomID       int32                             `json:"roomId"`
	StartTime    jsonx.Time                        `json:"startTime"`
	EndTime      jsonx.Time                        `json:"endTime"`
	Position     int32                             `json:"position"`
	Type         *tenantdb.EnumBookingWaitlistType `json:"type"`
	Purpose      *string                           `json:"purpose"`
	NotifiedAt   *jsonx.Time                       `json:"notifiedAt"`
	ExpiresAt    *jsonx.Time                       `json:"expiresAt"`
	ClaimedAt    *jsonx.Time                       `json:"claimedAt"`
	CancelledAt  *jsonx.Time                       `json:"cancelledAt"`
	CancelReason *string                           `json:"cancelReason"`
	CreatedAt    jsonx.Time                        `json:"createdAt"`
	UpdatedAt    jsonx.Time                        `json:"updatedAt"`
	DeletedAt    *jsonx.Time                       `json:"deletedAt"`
	Room         *bookingjson.Room                 `json:"room"`
}

func newEntry(e tenantdb.BookingWaitlist, room *bookingjson.Room) entryJSON {
	return entryJSON{
		ID: e.ID, UserID: e.UserId, RoomID: e.RoomId,
		StartTime: jsonx.NewTime(e.StartTime), EndTime: jsonx.NewTime(e.EndTime),
		Position: e.Position, Type: e.Type, Purpose: e.Purpose,
		NotifiedAt: jsonx.TimePtr(e.NotifiedAt), ExpiresAt: jsonx.TimePtr(e.ExpiresAt),
		ClaimedAt: jsonx.TimePtr(e.ClaimedAt), CancelledAt: jsonx.TimePtr(e.CancelledAt),
		CancelReason: e.CancelReason,
		CreatedAt:    jsonx.NewTime(e.CreatedAt), UpdatedAt: jsonx.NewTime(e.UpdatedAt),
		DeletedAt: jsonx.TimePtr(e.DeletedAt), Room: room,
	}
}

// withRooms serializza le voci con le loro aule (due query in tutto).
func withRooms(ctx context.Context, q *tenantdb.Queries, entries []tenantdb.BookingWaitlist) ([]entryJSON, error) {
	var roomIDs []int32
	for _, e := range entries {
		if !slices.Contains(roomIDs, e.RoomId) {
			roomIDs = append(roomIDs, e.RoomId)
		}
	}
	rooms := map[int32]tenantdb.Room{}
	buildings := map[int32]tenantdb.Building{}
	if len(roomIDs) > 0 {
		rs, err := q.WlApiRoomsByIDs(ctx, roomIDs)
		if err != nil {
			return nil, err
		}
		var bIDs []int32
		for _, r := range rs {
			rooms[r.ID] = r
			if !slices.Contains(bIDs, r.BuildingId) {
				bIDs = append(bIDs, r.BuildingId)
			}
		}
		if len(bIDs) > 0 {
			bs, err := q.WlApiBuildingsByIDs(ctx, bIDs)
			if err != nil {
				return nil, err
			}
			for _, b := range bs {
				buildings[b.ID] = b
			}
		}
	}
	out := make([]entryJSON, 0, len(entries))
	for _, e := range entries {
		var room *bookingjson.Room
		if r, ok := rooms[e.RoomId]; ok {
			var b *tenantdb.Building
			if bb, ok := buildings[r.BuildingId]; ok {
				b = &bb
			}
			room = bookingjson.NewRoom(r, b)
		}
		out = append(out, newEntry(e, room))
	}
	return out, nil
}

// ---------------------------------------------------------------------------
// Utilità
// ---------------------------------------------------------------------------

var errNoTenantDB = errors.New("waitlistapi: nessun database dell'istituto nel contesto")

type txDB interface {
	tenantdb.DBTX
	lifecycle.TxBeginner
}

func tenantDB(r *http.Request) (txDB, error) {
	db, ok := reqctx.TenantDB(r.Context())
	if !ok {
		return nil, errNoTenantDB
	}
	t, ok := db.(txDB)
	if !ok {
		return nil, errors.New("waitlistapi: la connessione del tenant non apre transazioni")
	}
	return t, nil
}

func coded(status int, code apierror.Code, msg string) error {
	return apierror.New(code, msg, apierror.WithStatus(status))
}

// loadEntry è BookingWaitlist.findByPk: 404 NOT_FOUND se non c'è.
func loadEntry(ctx context.Context, q *tenantdb.Queries, id int32) (tenantdb.BookingWaitlist, error) {
	if id <= 0 {
		return tenantdb.BookingWaitlist{}, coded(http.StatusNotFound, apierror.CodeNotFound, "Coda non trovata")
	}
	e, err := q.WlApiByID(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return e, coded(http.StatusNotFound, apierror.CodeNotFound, "Coda non trovata")
	}
	return e, err
}

// ---------------------------------------------------------------------------
// GET /api/bookings/waitlist/me
// ---------------------------------------------------------------------------

func (h *handlers) mine(w http.ResponseWriter, r *http.Request) error {
	q, err := configkit.Queries(r)
	if err != nil {
		return err
	}
	entries, err := q.WlApiListMine(r.Context(), int32(configkit.Identity(r).ID))
	if err != nil {
		return err
	}
	out, err := withRooms(r.Context(), q, entries)
	if err != nil {
		return err
	}
	return configkit.WriteJSON(w, http.StatusOK, map[string]any{"entries": out})
}

// ---------------------------------------------------------------------------
// POST /api/bookings/waitlist
// ---------------------------------------------------------------------------

var conflictRE = regexp.MustCompile(`(?i)già prenotata`)

func (h *handlers) join(w http.ResponseWriter, r *http.Request) error {
	b, err := configkit.ReadBody(w, r)
	if err != nil {
		return err
	}
	if !configkit.Truthy(b["roomId"]) || !configkit.Truthy(b["startTime"]) || !configkit.Truthy(b["endTime"]) {
		return coded(http.StatusBadRequest, apierror.CodeValidationFailed, "roomId, startTime e endTime obbligatori")
	}
	loc := configkit.Location(r, h.loc)
	start, okS := jsDate(b["startTime"], loc)
	end, okE := jsDate(b["endTime"], loc)
	if !okS || !okE || !end.After(start) {
		return coded(http.StatusBadRequest, apierror.CodeValidationFailed, "Date non valide")
	}
	if start.Before(h.now()) {
		return coded(http.StatusBadRequest, apierror.CodeWaitlistPast, "Lo slot deve essere nel futuro")
	}
	db, err := tenantDB(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	user := configkit.Identity(r)
	roomID := positiveInt(b["roomId"])
	typ := booking.TypeStudioIndividuale
	if configkit.Truthy(b["type"]) {
		typ = configkit.ToString(b["type"])
	}
	res, err := h.validator.Validate(ctx, db, booking.Request{User: user, RoomID: roomID, Start: start, End: end, Type: typ})
	if err != nil {
		return err
	}
	conflict := false
	for _, is := range res.Issues {
		if conflictRE.MatchString(is.Message) {
			conflict = true
			break
		}
	}
	if res.Valid() || !conflict {
		return coded(http.StatusConflict, apierror.CodeWaitlistNotNeeded, "Lo slot è disponibile, prenota direttamente")
	}
	if !slices.Contains([]string{booking.TypeStudioIndividuale, booking.TypeLezione, booking.TypeProva, booking.TypeConcerto, booking.TypeAltro}, typ) {
		// L'ENUM di PostgreSQL rifiuterebbe la riga (500 nella 1.x).
		return coded(http.StatusBadRequest, apierror.CodeValidationFailed, "Tipo di prenotazione non valido")
	}
	q := tenantdb.New(db)
	rid := int32(roomID)
	existing, err := q.WlApiFindOpen(ctx, tenantdb.WlApiFindOpenParams{UserID: int32(user.ID), RoomID: rid, StartTime: start, EndTime: end})
	switch {
	case err == nil:
		out, err := withRooms(ctx, q, []tenantdb.BookingWaitlist{existing})
		if err != nil {
			return err
		}
		return configkit.WriteJSON(w, http.StatusOK, map[string]any{"entry": out[0], "message": "Già in coda"})
	case !errors.Is(err, pgx.ErrNoRows):
		return err
	}
	var purpose *string
	if configkit.Truthy(b["purpose"]) {
		p := configkit.JSTrim(configkit.ToString(b["purpose"]))
		purpose = &p
	}
	var created tenantdb.BookingWaitlist
	err = configkit.InTx(r, func(q *tenantdb.Queries, _ pgx.Tx) error {
		pos, err := q.WlApiNextPosition(ctx, rid)
		if err != nil {
			return err
		}
		created, err = q.WlApiInsert(ctx, tenantdb.WlApiInsertParams{
			UserID: int32(user.ID), RoomID: rid, StartTime: start, EndTime: end, Position: pos,
			Type: tenantdb.EnumBookingWaitlistType(typ), Purpose: purpose, Now: configkit.JSMillis(h.now()),
		})
		return err
	})
	if err != nil {
		return configkit.MapDBError(err)
	}
	out, err := withRooms(ctx, q, []tenantdb.BookingWaitlist{created})
	if err != nil {
		return err
	}
	return configkit.WriteJSON(w, http.StatusCreated, map[string]any{"entry": out[0]})
}

// positiveInt è l'id dell'aula se il valore è un intero positivo (numero o
// stringa di cifre), altrimenti 0.
func positiveInt(raw []byte) int64 {
	k := configkit.KindOf(raw)
	if k != configkit.KindNumber && k != configkit.KindString {
		return 0
	}
	s := strings.TrimSpace(configkit.ToString(raw))
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n <= 0 || n > math.MaxInt32 {
		return 0
	}
	return n
}

// ---------------------------------------------------------------------------
// POST /api/bookings/waitlist/{id}/claim
// ---------------------------------------------------------------------------

func (h *handlers) claim(w http.ResponseWriter, r *http.Request) error {
	db, err := tenantDB(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	q := tenantdb.New(db)
	user := configkit.Identity(r)
	entry, err := loadEntry(ctx, q, configkit.PathInt32(r, "id"))
	if err != nil {
		return err
	}
	if int64(entry.UserId) != user.ID {
		return coded(http.StatusForbidden, apierror.CodeForbidden, "Non sei il proprietario della coda")
	}
	if err := claimable(entry, h.now(), false); err != nil {
		return err
	}
	typ := booking.TypeStudioIndividuale
	if entry.Type != nil && *entry.Type != "" {
		typ = string(*entry.Type)
	}
	created, err := h.life.BookWithHooks(ctx, db, lifecycle.BookInput{
		Actor: user, RoomID: int64(entry.RoomId), Start: entry.StartTime, End: entry.EndTime,
		Type: typ, Purpose: entry.Purpose,
	}, lifecycle.BookHooks{
		Before: func(ctx context.Context, tx pgx.Tx) error {
			cur, err := tenantdb.New(tx).WlApiByIDForUpdate(ctx, entry.ID)
			if err != nil {
				return err
			}
			entry = cur
			return claimable(cur, h.now(), true)
		},
		Within: func(ctx context.Context, tx pgx.Tx, _ tenantdb.Booking) error {
			tq := tenantdb.New(tx)
			now := configkit.JSMillis(h.now())
			if err := tq.WlApiMarkClaimed(ctx, tenantdb.WlApiMarkClaimedParams{Now: now, ID: entry.ID}); err != nil {
				return err
			}
			return tq.WlApiShiftPositions(ctx, tenantdb.WlApiShiftPositionsParams{Now: now, RoomID: entry.RoomId, Position: entry.Position})
		},
		InvalidStatus:  http.StatusConflict,
		InvalidCode:    string(apierror.CodeBookingConflict),
		InvalidMessage: "Slot non più disponibile",
	})
	if err != nil {
		// err.status → { error, code } (senza issues).
		var le *lifecycle.Error
		if errors.As(err, &le) {
			e := apierror.HTTP(le.Status, le.Message, apierror.WithCause(le))
			e.Code = apierror.Code(le.Code)
			return e
		}
		return err
	}
	full, err := lifecycle.LoadFull(ctx, db, int64(created.ID))
	if err != nil {
		return err
	}
	var bj any
	if full != nil {
		bj = bookingjson.NewFull(full)
	}
	return configkit.WriteJSON(w, http.StatusCreated, map[string]any{"booking": bj, "message": "Coda riscattata"})
}

// claimable controlla lo stato della voce: fuori dalla transazione con i
// codici di ciascun caso, dentro (inTx) con WAITLIST_INVALID_STATE.
func claimable(e tenantdb.BookingWaitlist, now time.Time, inTx bool) error {
	expired := e.ExpiresAt != nil && e.ExpiresAt.Before(now)
	if inTx {
		if e.ClaimedAt != nil || e.CancelledAt != nil || e.NotifiedAt == nil || expired {
			return coded(http.StatusConflict, apierror.CodeWaitlistInvalidState, "Coda non più riscattabile")
		}
		return nil
	}
	switch {
	case e.ClaimedAt != nil:
		return coded(http.StatusConflict, apierror.CodeWaitlistAlreadyClaimed, "Coda già riscattata")
	case e.CancelledAt != nil:
		return coded(http.StatusConflict, apierror.CodeWaitlistCancelled, "Coda annullata")
	case e.NotifiedAt == nil:
		return coded(http.StatusConflict, apierror.CodeWaitlistNotYourTurn, "Non sei ancora il prossimo in coda")
	case expired:
		return coded(http.StatusConflict, apierror.CodeWaitlistExpired, "Tempo per il claim scaduto")
	}
	return nil
}

// ---------------------------------------------------------------------------
// DELETE /api/bookings/waitlist/{id}
// ---------------------------------------------------------------------------

func (h *handlers) leave(w http.ResponseWriter, r *http.Request) error {
	db, err := tenantDB(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	user := configkit.Identity(r)
	entry, err := loadEntry(ctx, tenantdb.New(db), configkit.PathInt32(r, "id"))
	if err != nil {
		return err
	}
	// can(user, 'waitlist:remove', entry): proprietario o admin approvato.
	if int64(entry.UserId) != user.ID && !access.Can(user, access.BookingsManage) {
		return coded(http.StatusForbidden, apierror.CodeForbidden, "Non autorizzato")
	}
	if _, err := h.promoter.CloseEntry(ctx, db, int64(entry.ID), waitlist.ReasonManualCancel, false); err != nil {
		return err
	}
	return configkit.WriteJSON(w, http.StatusOK, map[string]any{"message": "Iscrizione alla coda cancellata"})
}
