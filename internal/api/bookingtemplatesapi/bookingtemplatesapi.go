// Package bookingtemplatesapi espone i template di prenotazione rapida con le
// stesse risposte della 1.x (backend/routes/bookingTemplates.js):
//
//	GET    /api/bookings/templates                 i propri template ({ templates })
//	POST   /api/bookings/templates                 crea (201 { template })
//	PUT    /api/bookings/templates/{id}            modifica ({ template })
//	DELETE /api/bookings/templates/{id}            elimina ({ ok: true })
//	POST   /api/bookings/templates/{id}/quick-book prenota la prossima occorrenza
//	                                               (201 { booking, scheduled })
//
// Ognuno vede e modifica solo i propri template (403 "Non autorizzato" anche
// per gli admin, come la 1.x). La prenotazione rapida passa dal ciclo di vita
// (internal/booking/lifecycle): stessa validazione, stato iniziale, mail e
// retry di POST /api/bookings.
//
// Differenze volute rispetto alla 1.x:
//
//   - un id di percorso non numerico (DELETE, quick-book) risponde 404 come
//     un id inesistente (la 1.x su PostgreSQL risponde 500 per il cast);
//   - roomId, dayOfWeek, startMinutes, durationMinutes e type passati come
//     array di valori validi, e gli interi oltre il massimo di INTEGER, sono
//     rifiutati con 400 "Validazione fallita" (la 1.x li lascia passare a
//     Sequelize e a PostgreSQL, che rispondono 500).
package bookingtemplatesapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/bookingjson"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/booking"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/booking/lifecycle"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/jsonx"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/reqctx"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// FavoriteLimit è FAVORITE_LIMIT della 1.x: al più 3 template favoriti.
const FavoriteLimit = 3

// Messaggi della 1.x.
const (
	msgNotFound      = "Template non trovato"
	msgForbidden     = "Non autorizzato"
	msgRoomNotFound  = "Aula non trovata"
	msgRoomGone      = "Aula del template non disponibile"
	msgDuplicateName = "Esiste già un template con questo nome"
	msgValidation    = "Validazione fallita"
)

// Deps sono le dipendenze delle rotte.
type Deps struct {
	// Authenticate verifica il token e mette l'identità nel contesto
	// (authenticate della 1.x). Obbligatorio.
	Authenticate func(http.Handler) http.Handler
	// Lifecycle crea le prenotazioni rapide. Obbligatorio.
	Lifecycle *lifecycle.Service
	// Location forza il fuso dell'istituto; nil → quello del tenant della
	// richiesta (Europe/Rome di riserva).
	Location *time.Location
	// Now è l'orologio; nil → time.Now.
	Now func() time.Time
	// Logger; nil → slog.Default().
	Logger *slog.Logger
}

// Mux è ciò su cui Register monta le rotte.
type Mux = configkit.Mux

type handlers struct {
	life *lifecycle.Service
	loc  *time.Location
	now  func() time.Time
	log  *slog.Logger
}

// Register monta le rotte. Il database dell'istituto (reqctx) deve essere già
// nel contesto e saper aprire transazioni (lifecycle.TxBeginner).
func Register(mux Mux, deps Deps) {
	if deps.Lifecycle == nil {
		panic("bookingtemplatesapi: Deps.Lifecycle obbligatorio")
	}
	rt := configkit.NewRoutes("bookingtemplatesapi", mux, deps.Authenticate)
	h := &handlers{life: deps.Lifecycle, loc: deps.Location, now: deps.Now, log: deps.Logger}
	if h.now == nil {
		h.now = time.Now
	}
	if h.log == nil {
		h.log = slog.Default()
	}
	writer := func(pattern string, fn apierror.HandlerFunc) {
		// authenticate, requireApproved, requireCompleteProfile della 1.x.
		mux.Handle(pattern, deps.Authenticate(auth.RequireApproved(auth.RequireCompleteProfile(apierror.Handler(fn)))))
	}
	rt.Authed("GET /api/bookings/templates", h.list)
	// Express (strict: false) serve anche la barra finale.
	rt.Authed("GET /api/bookings/templates/{$}", h.list)
	writer("POST /api/bookings/templates", h.create)
	writer("POST /api/bookings/templates/{$}", h.create)
	writer("PUT /api/bookings/templates/{id}", h.update)
	rt.Authed("DELETE /api/bookings/templates/{id}", h.remove)
	writer("POST /api/bookings/templates/{id}/quick-book", h.quickBook)
}

// ---------------------------------------------------------------------------
// Serializzazione
// ---------------------------------------------------------------------------

type templateJSON struct {
	ID              int32                              `json:"id"`
	Name            string                             `json:"name"`
	RoomID          int32                              `json:"roomId"`
	DayOfWeek       int32                              `json:"dayOfWeek"`
	StartMinutes    int32                              `json:"startMinutes"`
	DurationMinutes int32                              `json:"durationMinutes"`
	Type            *tenantdb.EnumBookingTemplatesType `json:"type"`
	Purpose         *string                            `json:"purpose"`
	IsFavorite      *bool                              `json:"isFavorite"`
	CreatedAt       jsonx.Time                         `json:"createdAt"`
	UpdatedAt       jsonx.Time                         `json:"updatedAt"`
	Room            *roomJSON                          `json:"room"`
}

type roomJSON struct {
	ID       int32         `json:"id"`
	Name     *string       `json:"name"`
	Code     *string       `json:"code"`
	Floor    *string       `json:"floor"`
	Building *buildingJSON `json:"building"`
}

type buildingJSON struct {
	ID   int32   `json:"id"`
	Name *string `json:"name"`
}

// row è il template con l'include room → building.
type row struct {
	t                  tenantdb.BookingTemplate
	roomID             *int32
	roomName, roomCode *string
	roomFloor          *string
	buildingID         *int32
	buildingName       *string
}

func fromByID(r tenantdb.TplByIDRow) row {
	return row{t: r.BookingTemplate, roomID: r.RoomID, roomName: r.RoomName, roomCode: r.RoomCode,
		roomFloor: r.RoomFloor, buildingID: r.BuildingID, buildingName: r.BuildingName}
}

func fromList(r tenantdb.TplListByUserRow) row {
	return row{t: r.BookingTemplate, roomID: r.RoomID, roomName: r.RoomName, roomCode: r.RoomCode,
		roomFloor: r.RoomFloor, buildingID: r.BuildingID, buildingName: r.BuildingName}
}

// serialize è serialize() della 1.x.
func serialize(r row) templateJSON {
	t := r.t
	out := templateJSON{
		ID: t.ID, Name: t.Name, RoomID: t.RoomId, DayOfWeek: t.DayOfWeek,
		StartMinutes: t.StartMinutes, DurationMinutes: t.DurationMinutes,
		Type: t.Type, Purpose: t.Purpose, IsFavorite: t.IsFavorite,
		CreatedAt: jsonx.NewTime(t.CreatedAt), UpdatedAt: jsonx.NewTime(t.UpdatedAt),
	}
	if r.roomID != nil {
		out.Room = &roomJSON{ID: *r.roomID, Name: r.roomName, Code: r.roomCode, Floor: r.roomFloor}
		if r.buildingID != nil {
			out.Room.Building = &buildingJSON{ID: *r.buildingID, Name: r.buildingName}
		}
	}
	return out
}

// ---------------------------------------------------------------------------
// Utilità
// ---------------------------------------------------------------------------

var errNoTenantDB = errors.New("bookingtemplatesapi: nessun database dell'istituto nel contesto")

func tenantDB(r *http.Request) (tenantdb.DBTX, lifecycle.TxBeginner, error) {
	db, ok := reqctx.TenantDB(r.Context())
	if !ok {
		return nil, nil, errNoTenantDB
	}
	tx, _ := db.(lifecycle.TxBeginner)
	return db, tx, nil
}

func loadTemplate(ctx context.Context, q *tenantdb.Queries, id int32) (*row, error) {
	if id <= 0 {
		return nil, nil
	}
	r, err := q.TplByID(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	out := fromByID(r)
	return &out, nil
}

// ownTemplate carica il template dell'utente: 404 se non c'è, 403 se è
// d'altri (solo { error }, come la 1.x).
func ownTemplate(ctx context.Context, q *tenantdb.Queries, id int32, user auth.User) (*row, error) {
	t, err := loadTemplate(ctx, q, id)
	if err != nil {
		return nil, err
	}
	if t == nil {
		return nil, apierror.HTTP(http.StatusNotFound, msgNotFound)
	}
	if int64(t.t.UserId) != user.ID {
		return nil, apierror.HTTP(http.StatusForbidden, msgForbidden)
	}
	return t, nil
}

func isUniqueViolation(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "23505"
}

func duplicateName() error {
	return apierror.New(apierror.CodeTemplateNameDuplicate, msgDuplicateName, apierror.WithStatus(http.StatusConflict))
}

func favoriteLimit() error {
	return apierror.New(apierror.CodeFavoriteLimitReached, "Hai già 3 template tra i favoriti",
		apierror.WithStatus(http.StatusConflict), apierror.WithExtra("limit", FavoriteLimit))
}

// ---------------------------------------------------------------------------
// GET /api/bookings/templates
// ---------------------------------------------------------------------------

func (h *handlers) list(w http.ResponseWriter, r *http.Request) error {
	q, err := configkit.Queries(r)
	if err != nil {
		return err
	}
	rows, err := q.TplListByUser(r.Context(), int32(configkit.Identity(r).ID))
	if err != nil {
		return err
	}
	out := make([]templateJSON, 0, len(rows))
	for _, rw := range rows {
		out = append(out, serialize(fromList(rw)))
	}
	return configkit.WriteJSON(w, http.StatusOK, map[string]any{"templates": out})
}

// ---------------------------------------------------------------------------
// POST e PUT
// ---------------------------------------------------------------------------

// fields sono i valori del corpo dopo i validatori e i sanitizer.
type fields struct {
	name                                     string
	roomID, dayOfWeek, startMin, durationMin int32
	typ                                      string // "" = non indicato
	purpose                                  *string
	wantsFavorite                            bool
}

func validationFailed(errs []configkit.FieldError) error {
	return apierror.HTTP(http.StatusBadRequest, msgValidation, apierror.WithDetails(errs))
}

// create è POST /api/bookings/templates.
func (h *handlers) create(w http.ResponseWriter, r *http.Request) error {
	b, err := configkit.ReadBody(w, r)
	if err != nil {
		return err
	}
	v := &configkit.Validation{Location: "body"}
	f, ok := validateBody(v, b)
	if v.Failed() || !ok {
		return validationFailed(v.Errors)
	}
	q, err := configkit.Queries(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	user := configkit.Identity(r)
	exists, err := q.TplRoomExists(ctx, f.roomID)
	if err != nil {
		return err
	}
	if !exists {
		return apierror.New(apierror.CodeRoomNotFound, msgRoomNotFound)
	}
	if f.wantsFavorite {
		n, err := q.TplFavoriteCount(ctx, tenantdb.TplFavoriteCountParams{UserID: int32(user.ID)})
		if err != nil {
			return err
		}
		if n >= FavoriteLimit {
			return favoriteLimit()
		}
	}
	typ := f.typ
	if typ == "" {
		typ = booking.TypeStudioIndividuale
	}
	fav := f.wantsFavorite
	id, err := q.TplInsert(ctx, tenantdb.TplInsertParams{
		UserID: int32(user.ID), Name: f.name, RoomID: f.roomID, DayOfWeek: f.dayOfWeek,
		StartMinutes: f.startMin, DurationMinutes: f.durationMin,
		Type: tenantdb.EnumBookingTemplatesType(typ), Purpose: f.purpose, IsFavorite: &fav,
		Now: configkit.JSMillis(h.now()),
	})
	if isUniqueViolation(err) {
		return duplicateName()
	}
	if err != nil {
		return configkit.MapDBError(err)
	}
	full, err := loadTemplate(ctx, q, id)
	if err != nil {
		return err
	}
	return configkit.WriteJSON(w, http.StatusCreated, map[string]any{"template": serialize(*full)})
}

// update è PUT /api/bookings/templates/{id}.
func (h *handlers) update(w http.ResponseWriter, r *http.Request) error {
	b, err := configkit.ReadBody(w, r)
	if err != nil {
		return err
	}
	pv := &configkit.Validation{Location: "params"}
	params := configkit.Body{"id": configkit.JSON(r.PathValue("id"))}
	pv.Standard(params, "id", configkit.Required, configkit.IsInt(configkit.F(1), nil))
	v := &configkit.Validation{Location: "body"}
	f, ok := validateBody(v, b)
	if all := append(pv.Errors, v.Errors...); len(all) > 0 || !ok {
		return validationFailed(all)
	}
	q, err := configkit.Queries(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	user := configkit.Identity(r)
	tpl, err := ownTemplate(ctx, q, configkit.PathInt32(r, "id"), user)
	if err != nil {
		return err
	}
	if f.wantsFavorite && (tpl.t.IsFavorite == nil || !*tpl.t.IsFavorite) {
		n, err := q.TplFavoriteCount(ctx, tenantdb.TplFavoriteCountParams{UserID: int32(user.ID), ExcludeID: tpl.t.ID})
		if err != nil {
			return err
		}
		if n >= FavoriteLimit {
			return favoriteLimit()
		}
	}
	// req.body.type || tpl.type.
	typ := tenantdb.EnumBookingTemplatesType(f.typ)
	if f.typ == "" {
		if tpl.t.Type != nil {
			typ = *tpl.t.Type
		} else {
			typ = tenantdb.EnumBookingTemplatesTypeStudioIndividuale
		}
	}
	fav := f.wantsFavorite
	err = q.TplUpdate(ctx, tenantdb.TplUpdateParams{
		ID: tpl.t.ID, Name: f.name, RoomID: f.roomID, DayOfWeek: f.dayOfWeek,
		StartMinutes: f.startMin, DurationMinutes: f.durationMin,
		Type: typ, Purpose: f.purpose, IsFavorite: fav, Now: configkit.JSMillis(h.now()),
	})
	if isUniqueViolation(err) {
		return duplicateName()
	}
	if err != nil {
		return configkit.MapDBError(err)
	}
	full, err := loadTemplate(ctx, q, tpl.t.ID)
	if err != nil {
		return err
	}
	if full == nil {
		return configkit.WriteJSON(w, http.StatusOK, map[string]any{"template": nil})
	}
	return configkit.WriteJSON(w, http.StatusOK, map[string]any{"template": serialize(*full)})
}

// ---------------------------------------------------------------------------
// DELETE /api/bookings/templates/{id}
// ---------------------------------------------------------------------------

func (h *handlers) remove(w http.ResponseWriter, r *http.Request) error {
	q, err := configkit.Queries(r)
	if err != nil {
		return err
	}
	tpl, err := ownTemplate(r.Context(), q, configkit.PathInt32(r, "id"), configkit.Identity(r))
	if err != nil {
		return err
	}
	if err := q.TplDelete(r.Context(), tpl.t.ID); err != nil {
		return configkit.MapDBError(err)
	}
	return configkit.WriteJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// ---------------------------------------------------------------------------
// POST /api/bookings/templates/{id}/quick-book
// ---------------------------------------------------------------------------

func (h *handlers) quickBook(w http.ResponseWriter, r *http.Request) error {
	db, txb, err := tenantDB(r)
	if err != nil {
		return err
	}
	if txb == nil {
		return errors.New("bookingtemplatesapi: la connessione del tenant non apre transazioni")
	}
	ctx := r.Context()
	q := tenantdb.New(db)
	user := configkit.Identity(r)
	tpl, err := ownTemplate(ctx, q, configkit.PathInt32(r, "id"), user)
	if err != nil {
		return err
	}
	start, end := NextOccurrence(tpl.t.DayOfWeek, tpl.t.StartMinutes, tpl.t.DurationMinutes, h.now(), configkit.Location(r, h.loc))
	if tpl.roomID == nil {
		return apierror.New(apierror.CodeRoomNotFound, msgRoomGone)
	}
	typ := booking.TypeStudioIndividuale
	if tpl.t.Type != nil && *tpl.t.Type != "" {
		typ = string(*tpl.t.Type)
	}
	created, err := h.life.Book(ctx, txb, lifecycle.BookInput{
		Actor:   user,
		RoomID:  int64(tpl.t.RoomId),
		Start:   start,
		End:     end,
		Type:    typ,
		Purpose: tpl.t.Purpose,
	})
	if err != nil {
		return bookingError(err)
	}
	full, err := lifecycle.LoadFull(ctx, db, int64(created.ID))
	if err != nil {
		return err
	}
	var bj any
	if full != nil {
		bj = bookingjson.NewFull(full)
	}
	return configkit.WriteJSON(w, http.StatusCreated, map[string]any{
		"booking":   bj,
		"scheduled": map[string]any{"startTime": jsonx.NewTime(start), "endTime": jsonx.NewTime(end)},
	})
}

// bookingError è la risposta di un BookingError della 1.x:
// { error, issues?, code } con code BOOKING_INVALID se vuoto.
func bookingError(err error) error {
	var le *lifecycle.Error
	if !errors.As(err, &le) {
		return err
	}
	code := le.Code
	if code == "" {
		code = string(apierror.CodeBookingInvalid)
	}
	var opts []apierror.Option
	opts = append(opts, apierror.WithStatus(le.Status), apierror.WithCause(le))
	if le.Issues != nil {
		opts = append(opts, apierror.WithExtra("issues", le.Issues))
	}
	return apierror.New(apierror.Code(code), le.Message, opts...)
}

// NextOccurrence è nextOccurrence della 1.x: la prima data a partire da oggi
// (nel fuso dell'istituto) con il giorno della settimana del template
// (0 = domenica); se è oggi e l'orario è già passato, la settimana dopo.
func NextOccurrence(dayOfWeek, startMinutes, durationMinutes int32, from time.Time, loc *time.Location) (start, end time.Time) {
	local := from.In(loc)
	daysAhead := (int(dayOfWeek) - int(local.Weekday()) + 7) % 7
	at := func(days int) time.Time {
		d := local.AddDate(0, 0, days)
		return time.Date(d.Year(), d.Month(), d.Day(), int(startMinutes)/60, int(startMinutes)%60, 0, 0, loc)
	}
	start = at(daysAhead)
	if daysAhead == 0 && !start.After(from) {
		start = at(7)
	}
	return start, start.Add(time.Duration(durationMinutes) * time.Minute)
}
