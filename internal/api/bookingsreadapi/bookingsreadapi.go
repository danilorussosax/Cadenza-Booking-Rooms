// Package bookingsreadapi espone in sola lettura le prenotazioni, con le
// stesse risposte della 1.x:
//
//   - backend/routes/bookings/read.js: GET /api/bookings (filtri,
//     paginazione con X-Total-Count, include) e GET /api/bookings/:id;
//   - backend/routes/bookings/availability.js: GET /api/bookings/usage/me e
//     GET /api/bookings/availability/:roomId.
//
// Stessi stati HTTP, messaggi e codici d'errore, stessi campi JSON e stesso
// annidamento degli include di Sequelize (vedi dto.go). Le query sono in
// queries/tenant/booking_read.sql e girano sul database dell'istituto della
// richiesta (reqctx): il pacchetto non apre connessioni da sé. Ogni rotta fa
// un numero di query costante, qualunque sia il numero di prenotazioni.
//
// Visibilità, come nella 1.x: la lista mostra a ogni utente autenticato le
// prenotazioni di tutti (serve al calendario delle aule), con l'include user;
// solo l'admin può filtrare per userId (per gli altri il parametro è
// ignorato). Il dettaglio è visibile al proprietario e all'admin
// (booking:view di lib/access.js), agli altri 403 FORBIDDEN.
//
// Differenze volute rispetto alla 1.x:
//
//   - qrToken delle aule annidate non esce mai (correzione 19e883b della 1.x).
//   - Un id di percorso fuori dall'intervallo di INTEGER risponde 404 come un
//     id inesistente (la 1.x su PostgreSQL risponde 500 per l'errore di cast).
//   - ?status= con un valore fuori dall'ENUM restituisce una lista vuota (la
//     1.x su PostgreSQL risponde 500 per l'errore dell'ENUM; su SQLite vuota).
//   - from/to: solo il formato ISO di ECMAScript (quello di toISOString del
//     frontend); un'ora senza offset è nel fuso dell'istituto invece che in
//     quello del processo Node. Vedi parseJSDate.
//   - A parità di startTime l'ordine è per id (la 1.x lascia l'ordine al
//     database), così le pagine non si sovrappongono.
//
// Non sono qui (altri pacchetti): le rotte di scrittura, GET /pending,
// /pending/count, /mine/pending (approvazioni), /checkin-candidates
// (check-in), /ical, /:id/concert, /recurrences/:id, /templates, /waitlist.
package bookingsreadapi

import (
	"errors"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/access"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/reqctx"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/tenancy"
)

// Messaggi d'errore identici alla 1.x.
const (
	msgBookingNotFound  = "Prenotazione non trovata"
	msgForbidden        = "Non autorizzato"
	msgNotAuthenticated = "Non autenticato"
	msgInvalidRoomID    = "roomId non valido"
)

// Soglie di check-in predefinite della 1.x (CHECKIN_EARLY_MINUTES,
// GHOST_GRACE_MINUTES in lib/config.js).
const (
	DefaultCheckInEarlyMinutes = 5
	DefaultGhostGraceMinutes   = 15
)

// CheckInThresholds sono le soglie di check-in riportate in checkInConfig
// di GET /api/bookings.
type CheckInThresholds struct {
	EarlyMinutes int // CHECKIN_EARLY_MINUTES (0–60)
	GraceMinutes int // GHOST_GRACE_MINUTES (1–120)
}

// Deps sono le dipendenze delle rotte.
type Deps struct {
	// Authenticate avvolge tutte le rotte: verifica il token e mette
	// l'identità nel contesto (auth.ContextWithIdentity), come authenticate
	// della 1.x. Nella composizione del core è auth.Service.Authenticate(store).
	// Obbligatorio: senza, Register va in panic.
	Authenticate func(http.Handler) http.Handler
	// CheckIn sono le soglie di check-in; nil = i default della 1.x (5, 15).
	CheckIn *CheckInThresholds
	// Now è l'orologio (usage/me, availability senza data); nil = time.Now.
	Now func() time.Time
}

// Mux è ciò su cui Register monta le rotte: *http.ServeMux (test) oppure il
// Registrar di httpx.Router.Tenant, che le avvolge con tenant e DB.
type Mux interface {
	Handle(pattern string, handler http.Handler)
}

// Register monta le rotte su mux, tutte con login (deps.Authenticate):
//
//	GET /api/bookings                      (anche /api/bookings/)
//	GET /api/bookings/{id}
//	GET /api/bookings/usage/me
//	GET /api/bookings/availability/{roomId}
//
// Il database dell'istituto (reqctx) deve essere già nel contesto della
// richiesta; il fuso orario è quello del tenant (tenancy), altrimenti
// Europe/Rome come INSTITUTION_TZ della 1.x.
func Register(mux Mux, deps Deps) {
	if deps.Authenticate == nil {
		panic("bookingsreadapi: Deps.Authenticate obbligatorio")
	}
	h := &handlers{
		checkIn: checkInConfigJSON{EarlyMinutes: DefaultCheckInEarlyMinutes, GraceMinutes: DefaultGhostGraceMinutes},
		now:     deps.Now,
	}
	if deps.CheckIn != nil {
		h.checkIn = checkInConfigJSON(*deps.CheckIn)
	}
	if h.now == nil {
		h.now = time.Now
	}
	private := func(pattern string, fn apierror.HandlerFunc) {
		mux.Handle(pattern, deps.Authenticate(requireIdentity(fn)))
	}
	private("GET /api/bookings", h.listBookings)
	// Express (strict: false) serve la lista anche con la barra finale.
	private("GET /api/bookings/{$}", h.listBookings)
	private("GET /api/bookings/{id}", h.getBooking)
	private("GET /api/bookings/usage/me", h.usageMe)
	private("GET /api/bookings/availability/{roomId}", h.availability)
}

type handlers struct {
	checkIn checkInConfigJSON
	now     func() time.Time
}

// requireIdentity è una seconda difesa dietro Authenticate: una rotta
// riservata non risponde mai senza identità nel contesto.
func requireIdentity(next apierror.HandlerFunc) apierror.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		if _, ok := auth.IdentityFromContext(r.Context()); !ok {
			return apierror.HTTP(http.StatusUnauthorized, msgNotAuthenticated)
		}
		return next(w, r)
	}
}

// errNoTenantDB: manca il database dell'istituto nel contesto. È un errore di
// composizione, quindi un 500 generico.
var errNoTenantDB = errors.New("bookingsreadapi: nessun database dell'istituto nel contesto")

func queries(r *http.Request) (*tenantdb.Queries, error) {
	q, ok := reqctx.Queries(r.Context())
	if !ok {
		return nil, errNoTenantDB
	}
	return q, nil
}

func currentUser(r *http.Request) auth.User {
	id, _ := auth.IdentityFromContext(r.Context())
	return id.User
}

// defaultLocation è il fuso di riserva, lo stesso default di INSTITUTION_TZ.
var defaultLocation = func() *time.Location {
	loc, err := time.LoadLocation(tenancy.DefaultTimeZone)
	if err != nil {
		return time.UTC
	}
	return loc
}()

// location è il fuso dell'istituto della richiesta.
func location(r *http.Request) *time.Location {
	if t, ok := tenancy.FromContext(r.Context()); ok {
		if loc := t.TimeZone(); loc != nil {
			return loc
		}
	}
	return defaultLocation
}

// ---------------------------------------------------------------------------
// GET /api/bookings
// ---------------------------------------------------------------------------

// listBookings è GET /api/bookings. Filtri (read.js):
//
//   - from: startTime >= from; to: endTime <= to (date non valide ignorate);
//   - roomId: parseInt, ignorato se NaN;
//   - status: confronto esatto;
//   - mine=true: solo le proprie; altrimenti userId, solo per l'admin.
//
// Paginazione: limit (100, max 500) e offset (max 100000), con gli header
// X-Total-Count, X-Limit, X-Offset e Access-Control-Expose-Headers.
//
// Query: al più 7 (conteggio, pagina, utenti, aule, edifici, istituti,
// concerti), qualunque sia la dimensione della pagina.
func (h *handlers) listBookings(w http.ResponseWriter, r *http.Request) error {
	q, err := queries(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	query := r.URL.Query()
	loc := location(r)
	user := currentUser(r)

	var f tenantdb.CountBookingsParams
	if v := joined(query, "from"); v != "" {
		if t, ok := parseJSDate(v, loc); ok {
			f.From = pgtype.Timestamptz{Time: clampPG(t), Valid: true}
		}
	}
	if v := joined(query, "to"); v != "" {
		if t, ok := parseJSDate(v, loc); ok {
			f.To = pgtype.Timestamptz{Time: clampPG(t), Valid: true}
		}
	}
	if v := joined(query, "roomId"); v != "" {
		if n, ok := jsParseInt(v); ok {
			f.RoomID = &n
		}
	}
	if v := joined(query, "status"); v != "" {
		f.Status = &v
	}
	if singleValue(query, "mine") == "true" {
		me := user.ID
		f.UserID = &me
	} else if v := joined(query, "userId"); v != "" && access.Can(user, access.BookingsManage) {
		if n, ok := jsParseInt(v); ok {
			f.UserID = &n
		}
	}
	limit, offset := parsePagination(query["limit"], query["offset"])

	total, err := q.CountBookings(ctx, f)
	if err != nil {
		return err
	}
	var rows []tenantdb.ListBookingsRow
	if total > int64(offset) {
		rows, err = q.ListBookings(ctx, tenantdb.ListBookingsParams{
			From: f.From, To: f.To, RoomID: f.RoomID, Status: f.Status, UserID: f.UserID,
			Lim: int32(limit), Off: int32(offset),
		})
		if err != nil {
			return err
		}
	}

	items := make([]listBookingJSON, 0, len(rows))
	if len(rows) > 0 {
		inc, err := loadIncludes(r, q, rows, includeOptions{concertTitles: true})
		if err != nil {
			return err
		}
		for _, b := range rows {
			item := listBookingJSON{bookingJSON: newBooking(b), Room: inc.rooms[b.RoomId]}
			if u, ok := inc.users[b.UserId]; ok {
				item.User = newListUser(u)
			}
			if title, ok := inc.concertTitles[b.ID]; ok {
				item.ConcertInfo = &concertTitleJSON{Title: title}
			}
			items = append(items, item)
		}
	}

	hd := w.Header()
	hd.Set("X-Total-Count", strconv.FormatInt(total, 10))
	hd.Set("X-Limit", strconv.Itoa(limit))
	hd.Set("X-Offset", strconv.Itoa(offset))
	hd.Set("Access-Control-Expose-Headers", "X-Total-Count, X-Limit, X-Offset")
	return writeJSON(w, struct {
		Bookings      []listBookingJSON `json:"bookings"`
		CheckInConfig checkInConfigJSON `json:"checkInConfig"`
	}{items, h.checkIn})
}

// ---------------------------------------------------------------------------
// GET /api/bookings/{id}
// ---------------------------------------------------------------------------

// getBooking è GET /api/bookings/{id}: 404 NOT_FOUND per un id non intero
// positivo (Number() della 1.x: "0x10" vale 16, "1e2" vale 100) o
// inesistente, 403 FORBIDDEN se l'utente non è il proprietario né admin.
// Query: al più 6 (prenotazione, utente, aula, edificio, istituto,
// attrezzature).
func (h *handlers) getBooking(w http.ResponseWriter, r *http.Request) error {
	q, err := queries(r)
	if err != nil {
		return err
	}
	notFound := apierror.New(apierror.CodeNotFound, msgBookingNotFound, apierror.WithStatus(http.StatusNotFound))
	id, ok := parseBookingID(r.PathValue("id"))
	if !ok {
		return notFound
	}
	row, err := q.GetBooking(r.Context(), id)
	if errors.Is(err, pgx.ErrNoRows) {
		return notFound
	}
	if err != nil {
		return err
	}
	b := tenantdb.ListBookingsRow(row)
	if user := currentUser(r); !canView(user, b) {
		return apierror.New(apierror.CodeForbidden, msgForbidden, apierror.WithStatus(http.StatusForbidden))
	}
	inc, err := loadIncludes(r, q, []bookingRow{b}, includeOptions{equipment: true})
	if err != nil {
		return err
	}
	out := detailBookingJSON{bookingJSON: newBooking(b), Room: inc.rooms[b.RoomId]}
	if u, ok := inc.users[b.UserId]; ok {
		out.User = newDetailUser(u)
	}
	return writeJSON(w, map[string]any{"booking": out})
}

// canView è can(user, 'booking:view', booking): proprietario o admin.
func canView(u auth.User, b bookingRow) bool {
	return access.Can(u, access.BookingsManage) || u.ID == int64(b.UserId)
}

// parseBookingID replica il controllo della 1.x: Number(id) intero e > 0.
// Un valore oltre INTEGER non esiste (vedi il commento del pacchetto).
func parseBookingID(s string) (int32, bool) {
	n := jsNumberOf(s)
	if math.IsNaN(n) || n <= 0 || n > math.MaxInt32 || n != math.Trunc(n) {
		return 0, false
	}
	return int32(n), true
}

// ---------------------------------------------------------------------------
// GET /api/bookings/availability/{roomId}
// ---------------------------------------------------------------------------

// availability è GET /api/bookings/availability/{roomId}: le prenotazioni
// confermate dell'aula che iniziano nel giorno istituzionale di ?date=
// (oggi se assente o non valida), con l'include user. roomId non intero →
// 400 senza codice. Query: al più 2.
func (h *handlers) availability(w http.ResponseWriter, r *http.Request) error {
	q, err := queries(r)
	if err != nil {
		return err
	}
	roomID, ok := jsParseInt(r.PathValue("roomId"))
	if !ok {
		return apierror.HTTP(http.StatusBadRequest, msgInvalidRoomID)
	}
	loc := location(r)
	date := h.now()
	if v := joined(r.URL.Query(), "date"); v != "" {
		if t, ok := toInstant(v, loc); ok {
			date = t
		}
	}
	rows, err := q.ListConfirmedBookingsForRoomDay(r.Context(), tenantdb.ListConfirmedBookingsForRoomDayParams{
		RoomID:   roomID,
		DayStart: pgtype.Timestamptz{Time: clampPG(startOfDay(date, loc)), Valid: true},
		DayEnd:   pgtype.Timestamptz{Time: clampPG(endOfDay(date, loc)), Valid: true},
	})
	if err != nil {
		return err
	}
	items := make([]availabilityBookingJSON, 0, len(rows))
	if len(rows) > 0 {
		ids := make([]int32, 0, len(rows))
		for _, b := range rows {
			ids = append(ids, b.UserId)
		}
		users, err := loadUsers(r, q, ids)
		if err != nil {
			return err
		}
		for _, row := range rows {
			b := tenantdb.ListBookingsRow(row)
			item := availabilityBookingJSON{bookingJSON: newBooking(b)}
			if u, ok := users[b.UserId]; ok {
				item.User = newAvailabilityUser(u)
			}
			items = append(items, item)
		}
	}
	return writeJSON(w, struct {
		Date     string                    `json:"date"`
		Bookings []availabilityBookingJSON `json:"bookings"`
	}{todayISO(date, loc), items})
}

// ---------------------------------------------------------------------------
// Include
// ---------------------------------------------------------------------------

type includeOptions struct {
	concertTitles bool // concertInfo (solo il titolo), per la lista
	equipment     bool // room.equipment, per il dettaglio
}

type includes struct {
	users         map[int32]userRow
	rooms         map[int32]*roomJSON
	concertTitles map[int32]string
}

// loadIncludes carica per lotti gli include delle prenotazioni: utenti, aule
// con edificio e istituto, e a scelta attrezzature o titoli dei concerti.
// Un'aula o un edificio cancellati mancano dalle mappe (include null).
func loadIncludes(r *http.Request, q *tenantdb.Queries, rows []bookingRow, opt includeOptions) (includes, error) {
	ctx := r.Context()
	var inc includes
	userIDs := make([]int32, 0, len(rows))
	roomIDs := make([]int32, 0, len(rows))
	bookingIDs := make([]int32, 0, len(rows))
	for _, b := range rows {
		userIDs = append(userIDs, b.UserId)
		roomIDs = append(roomIDs, b.RoomId)
		bookingIDs = append(bookingIDs, b.ID)
	}
	var err error
	if inc.users, err = loadUsers(r, q, userIDs); err != nil {
		return inc, err
	}

	roomRows, err := q.ListRoomsByIDs(ctx, uniqueIDs(roomIDs))
	if err != nil {
		return inc, err
	}
	buildingIDs := make([]int32, 0, len(roomRows))
	for _, room := range roomRows {
		buildingIDs = append(buildingIDs, room.BuildingId)
	}
	buildings := map[int32]*buildingJSON{}
	if len(buildingIDs) > 0 {
		buildingRows, err := q.ListBuildingsByIDs(ctx, uniqueIDs(buildingIDs))
		if err != nil {
			return inc, err
		}
		instituteIDs := make([]int32, 0, len(buildingRows))
		for _, b := range buildingRows {
			instituteIDs = append(instituteIDs, b.InstituteId)
		}
		institutes := map[int32]*instituteJSON{}
		if len(instituteIDs) > 0 {
			instRows, err := q.ListInstitutesByIDs(ctx, uniqueIDs(instituteIDs))
			if err != nil {
				return inc, err
			}
			for _, i := range instRows {
				institutes[i.ID] = newInstitute(i)
			}
		}
		for _, b := range buildingRows {
			buildings[b.ID] = newBuilding(b, institutes[b.InstituteId])
		}
	}

	var equipment map[int32][]equipmentJSON
	if opt.equipment && len(roomRows) > 0 {
		ids := make([]int32, 0, len(roomRows))
		for _, room := range roomRows {
			ids = append(ids, room.ID)
		}
		eqRows, err := q.ListEquipmentByRoomIDs(ctx, ids)
		if err != nil {
			return inc, err
		}
		equipment = make(map[int32][]equipmentJSON, len(ids))
		for _, e := range eqRows {
			equipment[e.RoomId] = append(equipment[e.RoomId], newEquipment(e))
		}
	}

	// Un'aula condivisa da più prenotazioni si serializza una volta sola.
	inc.rooms = make(map[int32]*roomJSON, len(roomRows))
	for _, room := range roomRows {
		out := newRoom(room, buildings[room.BuildingId])
		if opt.equipment {
			eq := nonNil(equipment[room.ID])
			out.Equipment = &eq
		}
		inc.rooms[room.ID] = out
	}

	if opt.concertTitles {
		titles, err := q.ListConcertTitlesByBookingIDs(ctx, bookingIDs)
		if err != nil {
			return inc, err
		}
		inc.concertTitles = make(map[int32]string, len(titles))
		for _, c := range titles {
			inc.concertTitles[c.BookingId] = c.Title
		}
	}
	return inc, nil
}

// loadUsers carica in una query gli utenti indicati (non cancellati).
func loadUsers(r *http.Request, q *tenantdb.Queries, ids []int32) (map[int32]userRow, error) {
	rows, err := q.ListUsersForBookings(r.Context(), uniqueIDs(ids))
	if err != nil {
		return nil, err
	}
	out := make(map[int32]userRow, len(rows))
	for _, u := range rows {
		out[u.ID] = u
	}
	return out, nil
}

// ---------------------------------------------------------------------------
// Parametri e risposta
// ---------------------------------------------------------------------------

// joined restituisce un parametro come lo vede la 1.x quando lo converte in
// stringa: un parametro ripetuto è un array in Express e String(array)
// unisce i valori con la virgola. "" se assente.
func joined(query map[string][]string, name string) string {
	return strings.Join(query[name], ",")
}

// singleValue restituisce il valore di un parametro solo se compare una volta:
// in Express un parametro ripetuto diventa un array e il confronto della 1.x
// con una stringa (mine === 'true') fallisce.
func singleValue(query map[string][]string, name string) string {
	if values := query[name]; len(values) == 1 {
		return values[0]
	}
	return ""
}

func uniqueIDs(ids []int32) []int32 {
	out := slices.Clone(ids)
	slices.Sort(out)
	return slices.Compact(out)
}

func nonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

// writeJSON risponde 200 come res.json di Express: JSON.stringify (niente
// escape HTML, nessun a capo finale) e Content-Type con charset.
func writeJSON(w http.ResponseWriter, v any) error {
	body, err := marshalJSON(v)
	if err != nil {
		return err
	}
	h := w.Header()
	h.Set("Content-Type", "application/json; charset=utf-8")
	h.Set("Content-Length", strconv.Itoa(len(body)))
	w.WriteHeader(http.StatusOK)
	// Un errore di scrittura qui è il client che ha chiuso: niente da fare.
	_, _ = w.Write(body)
	return nil
}
