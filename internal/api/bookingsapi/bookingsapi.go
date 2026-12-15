// Package bookingsapi espone le API di scrittura delle prenotazioni con le
// stesse risposte della 1.x (backend/routes/bookings/create.js,
// updateAndCancel.js, approvals.js):
//
//	POST   /api/bookings              crea (201 { booking })
//	PUT    /api/bookings/{id}         modifica ({ booking })
//	DELETE /api/bookings/{id}         annulla ({ message, booking })
//	POST   /api/bookings/{id}/approve approva, solo admin ({ booking })
//	POST   /api/bookings/{id}/reject  rifiuta, solo admin ({ booking })
//
// Le regole stanno in internal/booking/lifecycle; qui ci sono i validatori del
// corpo (express-validator → details), i middleware di accesso della 1.x
// (requireApproved, requireCompleteProfile, requireRole) e la forma delle
// risposte, che cambia da rotta a rotta come nella 1.x:
//
//   - POST: { error, issues?, code, suggestions?, conflictsWith? }, con
//     alternative e prenotazione in conflitto solo per BOOKING_CONFLICT;
//   - PUT: { error, code?, issues? };
//   - DELETE: solo { error } (anche il 403 "Non sei il proprietario della
//     prenotazione" non ha code);
//   - approve/reject: { error, code }.
//
// Le rotte di lettura (GET) stanno in un altro pacchetto.
//
// Differenze volute rispetto alla 1.x:
//
//   - un id non numerico risponde 404 come un id inesistente (la 1.x su
//     PostgreSQL risponde 500 per l'errore di cast);
//   - startTime/endTime: accettate le date ISO 8601 di calendario (vedi
//     parseISO); le forme per settimana e ordinali, che nessun client usa,
//     sono rifiutate come non valide;
//   - PUT con un type fuori dall'elenco risponde 400 VALIDATION_FAILED invece
//     del 500 dell'ENUM di PostgreSQL;
//   - roomId, startTime ed endTime passati come array sono rifiutati
//     (express-validator della 1.x valida un array elemento per elemento e
//     poi lo passa così com'è al modello).
package bookingsapi

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/access"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/booking"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/booking/lifecycle"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/reqctx"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// DefaultSuggestTimeout è il tempo massimo per le alternative
// (findAlternativesWithTimeout della 1.x).
const DefaultSuggestTimeout = 200 * time.Millisecond

// Deps sono le dipendenze delle rotte.
type Deps struct {
	// Authenticate verifica il token e mette l'identità nel contesto
	// (authenticate della 1.x). Obbligatorio.
	Authenticate func(http.Handler) http.Handler
	// Lifecycle esegue le operazioni. Obbligatorio.
	Lifecycle *lifecycle.Service
	// Suggester propone alternative dopo un conflitto; nil → nessuna.
	Suggester booking.Suggester
	// SuggestTimeout; 0 → DefaultSuggestTimeout.
	SuggestTimeout time.Duration
	// Location è il fuso degli orari senza fuso nel corpo (il fuso del
	// processo nella 1.x); nil → time.Local.
	Location *time.Location
	// Logger; nil → slog.Default().
	Logger *slog.Logger
}

// Mux è ciò su cui Register monta le rotte: *http.ServeMux (test) oppure il
// Registrar di httpx.Router.Tenant, che le avvolge con tenant e DB.
type Mux interface {
	Handle(pattern string, handler http.Handler)
}

type handlers struct {
	life      *lifecycle.Service
	suggester booking.Suggester
	timeout   time.Duration
	loc       *time.Location
	log       *slog.Logger
}

// Register monta le rotte di scrittura su mux. La connessione al database
// dell'istituto (reqctx) deve essere già nel contesto e deve saper aprire
// transazioni (lifecycle.TxBeginner: *pgxpool.Conn nella composizione del
// core).
func Register(mux Mux, deps Deps) {
	if deps.Authenticate == nil {
		panic("bookingsapi: Deps.Authenticate obbligatorio")
	}
	if deps.Lifecycle == nil {
		panic("bookingsapi: Deps.Lifecycle obbligatorio")
	}
	h := &handlers{
		life:      deps.Lifecycle,
		suggester: deps.Suggester,
		timeout:   deps.SuggestTimeout,
		loc:       deps.Location,
		log:       deps.Logger,
	}
	if h.timeout <= 0 {
		h.timeout = DefaultSuggestTimeout
	}
	if h.loc == nil {
		h.loc = time.Local
	}
	if h.log == nil {
		h.log = slog.Default()
	}
	authed := func(fn apierror.HandlerFunc, mw ...func(http.Handler) http.Handler) http.Handler {
		var next http.Handler = requireIdentity(fn)
		for i := len(mw) - 1; i >= 0; i-- {
			next = mw[i](next)
		}
		return deps.Authenticate(next)
	}
	adminOnly := access.Require(access.BookingsManage)

	mux.Handle("POST /api/bookings", authed(h.create, auth.RequireApproved, auth.RequireCompleteProfile))
	mux.Handle("PUT /api/bookings/{id}", authed(h.update, auth.RequireApproved, auth.RequireCompleteProfile))
	mux.Handle("DELETE /api/bookings/{id}", authed(h.cancel))
	mux.Handle("POST /api/bookings/{id}/approve", authed(h.approve, adminOnly))
	mux.Handle("POST /api/bookings/{id}/reject", authed(h.reject, adminOnly))
}

// requireIdentity è una seconda difesa dietro Authenticate.
func requireIdentity(next apierror.HandlerFunc) apierror.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		if _, ok := auth.IdentityFromContext(r.Context()); !ok {
			return apierror.HTTP(http.StatusUnauthorized, "Non autenticato")
		}
		return next(w, r)
	}
}

var errNoTenantDB = errors.New("bookingsapi: nessun database dell'istituto nel contesto")

// tenantDB restituisce la connessione del tenant, che deve saper aprire
// transazioni.
func tenantDB(r *http.Request) (tenantdb.DBTX, lifecycle.TxBeginner, error) {
	db, ok := reqctx.TenantDB(r.Context())
	if !ok {
		return nil, nil, errNoTenantDB
	}
	tx, ok := db.(lifecycle.TxBeginner)
	if !ok {
		return nil, nil, fmt.Errorf("bookingsapi: la connessione del tenant (%T) non apre transazioni", db)
	}
	return db, tx, nil
}

func identity(r *http.Request) auth.User {
	id, _ := auth.IdentityFromContext(r.Context())
	return id.User
}

// pathID legge {id}: un valore non numerico o fuori intervallo vale 0, che
// non trova nessuna prenotazione (404).
func pathID(r *http.Request) int64 {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		return 0
	}
	return id
}

// lifecycleError converte un *lifecycle.Error nella busta della rotta;
// withCode=false toglie il codice (DELETE della 1.x), withIssues aggiunge
// issues. Gli altri errori restano invariati (500 generico).
func lifecycleError(err error, withCode, withIssues bool) error {
	var le *lifecycle.Error
	if !errors.As(err, &le) {
		return err
	}
	opts := []apierror.Option{apierror.WithCause(le)}
	if withIssues && le.Issues != nil {
		opts = append(opts, apierror.WithExtra("issues", le.Issues))
	}
	e := apierror.HTTP(le.Status, le.Message, opts...)
	if withCode {
		e.Code = apierror.Code(le.Code)
	}
	return e
}

// ---------------------------------------------------------------------------
// POST /api/bookings
// ---------------------------------------------------------------------------

var bookingTypes = []string{
	booking.TypeStudioIndividuale, booking.TypeLezione, booking.TypeProva, booking.TypeConcerto, booking.TypeAltro,
}

// validateCreate replica i validatori di create.js, nell'ordine.
func validateCreate(b body) []fieldError {
	isISO := func(s string) bool { _, ok := parseISO(s, time.UTC); return ok }
	var errs []fieldError
	errs = append(errs, validateField(b, "roomId", required, isInt)...)
	errs = append(errs, validateField(b, "startTime", required, isISO)...)
	errs = append(errs, validateField(b, "endTime", required, isISO)...)
	errs = append(errs, validateField(b, "type", optional, isIn(bookingTypes...))...)
	errs = append(errs, validateField(b, "onBehalfOfUserId", optionalNull, isInt)...)
	return errs
}

func validationFailed(details any) error {
	return apierror.HTTP(http.StatusBadRequest, "Validazione fallita", apierror.WithDetails(details))
}

// sequelizeString è il valore di una colonna STRING/TEXT come la scrive
// Sequelize: stringhe così come sono, numeri e booleani come testo; oggetti e
// array sono un errore di validazione (400 VALIDATION_FAILED nella 1.x).
func sequelizeString(b body, field string) (*string, error) {
	raw := b[field]
	switch kindOf(raw) {
	case kindAbsent, kindNull:
		return nil, nil
	case kindObject, kindArray:
		return nil, apierror.New(apierror.CodeValidationFailed, "Validazione fallita",
			apierror.WithDetails([]map[string]string{{"field": field, "message": field + " cannot be an array or an object"}}))
	}
	s := jsString(raw)
	return &s, nil
}

// create è POST /api/bookings.
func (h *handlers) create(w http.ResponseWriter, r *http.Request) error {
	b, err := readBody(w, r)
	if err != nil {
		return err
	}
	if errs := validateCreate(b); len(errs) > 0 {
		return validationFailed(errs)
	}
	var arrays []fieldError
	for _, f := range []string{"roomId", "startTime", "endTime"} {
		if kindOf(b[f]) == kindArray {
			arrays = append(arrays, newFieldError(f, b[f]))
		}
	}
	if len(arrays) > 0 {
		return validationFailed(arrays)
	}
	db, txb, err := tenantDB(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	caller := identity(r)

	roomID, _ := strconv.ParseInt(jsString(b["roomId"]), 10, 64)
	start, okS := parseISO(jsString(b["startTime"]), h.loc)
	end, okE := parseISO(jsString(b["endTime"]), h.loc)
	typ, _ := stringOf(b["type"])
	// purpose: .optional().trim() → stringa ripulita; `purpose || null`.
	var purpose *string
	if k := kindOf(b["purpose"]); k != kindAbsent {
		if k == kindArray {
			if _, err := sequelizeString(b, "purpose"); err != nil {
				return err
			}
		}
		p := jsTrim(jsString(b["purpose"]))
		purpose = &p
	}
	var notes *string
	if jsTruthy(b["notes"]) {
		if notes, err = sequelizeString(b, "notes"); err != nil {
			return err
		}
	}

	var onBehalfOf *int64
	if id, ok := jsInteger(b["onBehalfOfUserId"]); ok && kindOf(b["onBehalfOfUserId"]) != kindAbsent && kindOf(b["onBehalfOfUserId"]) != kindNull {
		onBehalfOf = &id
	}
	owner, onBehalf, err := lifecycle.ResolveOwner(ctx, db, caller, onBehalfOf)
	if err != nil {
		return lifecycleError(err, true, true)
	}
	if !okS || !okE {
		// isISO8601 passa ma la data non esiste: è il "Date non valide" del
		// validatore della 1.x.
		return lifecycleError(&lifecycle.Error{Status: 400, Code: string(apierror.CodeBookingInvalid),
			Message: "Date non valide", Issues: []string{"Date non valide"}}, true, true)
	}

	created, err := h.life.Book(ctx, txb, lifecycle.BookInput{
		Actor:   caller,
		Owner:   &owner,
		RoomID:  roomID,
		Start:   start,
		End:     end,
		Type:    typ,
		Purpose: purpose,
		Notes:   notes,
		Bypass:  lifecycle.Bypass{Quotas: onBehalf},
	})
	var le *lifecycle.Error
	if errors.As(err, &le) {
		if le.Code == "" {
			le.Code = string(apierror.CodeBookingInvalid)
		}
		if le.Code != string(apierror.CodeBookingConflict) {
			return lifecycleError(le, true, true)
		}
		return h.writeConflict(w, r, db, le, booking.Request{
			User: owner, RoomID: roomID, Start: start, End: end, Type: typ,
		})
	}
	if err != nil {
		return err
	}
	full, err := lifecycle.LoadFull(ctx, db, int64(created.ID))
	if err != nil {
		return err
	}
	if full == nil {
		return fmt.Errorf("bookingsapi: prenotazione %d appena creata non trovata", created.ID)
	}
	return writeJSON(w, http.StatusCreated, map[string]any{"booking": newFullBooking(full)})
}

// writeConflict risponde al conflitto con le alternative (Suggester, al più
// h.timeout) e la prenotazione che occupa lo slot (buildConflictExtras della
// 1.x). Privacy: solo docenti e admin vedono il nome del proprietario.
//
// Il Suggester usa la stessa connessione della richiesta: se sfora il tempo
// la risposta parte subito con suggestions: [], ma l'handler aspetta che il
// Suggester (il cui contesto è già annullato) restituisca la connessione prima
// di terminare, perché la connessione torna al pool solo a fine richiesta.
func (h *handlers) writeConflict(w http.ResponseWriter, r *http.Request, db tenantdb.DBTX, le *lifecycle.Error, req booking.Request) error {
	ctx := r.Context()
	caller := identity(r)

	// conflictsWith prima delle alternative: è una query sola e la
	// connessione è sicuramente libera. Un errore dà null, come la 1.x.
	conflicts, err := h.conflictsWith(ctx, db, caller, req)
	if err != nil {
		h.log.WarnContext(ctx, "conflictsWith non disponibile", "err", err)
		conflicts = nil
	}

	suggestions, wait := h.suggest(ctx, db, req)
	defer wait()
	e := lifecycleError(le, true, true).(*apierror.Error)
	if e.Extra == nil {
		e.Extra = map[string]any{}
	}
	e.Extra["suggestions"] = newSuggestions(suggestions)
	e.Extra["conflictsWith"] = conflicts // *conflictJSON nil → null
	apierror.Write(w, e)
	// La risposta parte ora, anche se wait deve ancora aspettare il Suggester.
	_ = http.NewResponseController(w).Flush()
	return nil
}

// conflictsWith è la prenotazione confermata che occupa lo slot; nil se non
// c'è.
func (h *handlers) conflictsWith(ctx context.Context, db tenantdb.DBTX, caller auth.User, req booking.Request) (*conflictJSON, error) {
	c, err := lifecycle.FindConflict(ctx, db, req.RoomID, req.Start, req.End)
	if err != nil || c == nil {
		return nil, err
	}
	cj := &conflictJSON{BookingID: c.BookingID}
	if caller.Role == auth.RoleAdmin || caller.Role == auth.RoleDocente {
		label, err := lifecycle.OwnerLabel(ctx, db, c.UserID)
		if err != nil {
			return nil, err
		}
		if label != "" {
			cj.OwnerLabel = &label
		}
	}
	return cj, nil
}

// suggest chiama il Suggester con un tempo massimo. Restituisce le
// alternative (vuote su errore, panic o tempo scaduto) e una funzione da
// chiamare prima di lasciare la connessione: aspetta che il Suggester abbia
// finito.
func (h *handlers) suggest(ctx context.Context, db tenantdb.DBTX, req booking.Request) ([]booking.Suggestion, func()) {
	if h.suggester == nil {
		return nil, func() {}
	}
	sctx, cancel := context.WithTimeout(ctx, h.timeout)
	type result struct {
		s   []booking.Suggestion
		err error
	}
	done := make(chan result, 1)
	go func() {
		defer func() {
			if p := recover(); p != nil {
				done <- result{err: fmt.Errorf("panic nel Suggester: %v", p)}
			}
		}()
		s, err := h.suggester.Alternatives(sctx, db, req)
		done <- result{s, err}
	}()
	select {
	case res := <-done:
		cancel()
		if res.err != nil {
			h.log.WarnContext(ctx, "alternative non disponibili", "err", res.err)
			return nil, func() {}
		}
		return res.s, func() {}
	case <-sctx.Done():
		cancel()
		return nil, func() { <-done }
	}
}

// ---------------------------------------------------------------------------
// PUT /api/bookings/{id}
// ---------------------------------------------------------------------------

// timeChange interpreta startTime/endTime della PUT: `changes.x || booking.x`
// (un valore falso lascia l'orario com'è), poi dayjs: stringa ISO o numero
// di millisecondi. invalid=true se il valore non è un istante.
func (h *handlers) timeChange(raw []byte) (t *time.Time, invalid bool) {
	if !jsTruthy(raw) {
		return nil, false
	}
	switch kindOf(raw) {
	case kindString:
		s, _ := stringOf(raw)
		v, ok := parseISO(s, h.loc)
		if !ok {
			return nil, true
		}
		return &v, false
	case kindNumber:
		f, _ := numberOf(raw)
		if math.Abs(f) > 8.64e15 {
			return nil, true
		}
		v := time.UnixMilli(int64(f))
		return &v, false
	}
	return nil, true
}

// update è PUT /api/bookings/{id}.
func (h *handlers) update(w http.ResponseWriter, r *http.Request) error {
	b, err := readBody(w, r)
	if err != nil {
		return err
	}
	_, txb, err := tenantDB(r)
	if err != nil {
		return err
	}
	var ch lifecycle.MoveChanges
	var badStart, badEnd bool
	ch.Start, badStart = h.timeChange(b["startTime"])
	ch.End, badEnd = h.timeChange(b["endTime"])
	ch.InvalidDates = badStart || badEnd
	if jsTruthy(b["roomId"]) {
		id, _ := jsInteger(b["roomId"]) // non intero → nessuna aula
		ch.RoomID = &id
	}
	if k := kindOf(b["userId"]); k != kindAbsent {
		if id, ok := jsInteger(b["userId"]); ok {
			ch.UserID = &id
		}
	}
	if ch.Purpose, err = sequelizeString(b, "purpose"); err != nil {
		return err
	}
	if ch.Notes, err = sequelizeString(b, "notes"); err != nil {
		return err
	}
	if k := kindOf(b["type"]); k != kindAbsent && k != kindNull {
		t := jsString(b["type"])
		if !isIn(bookingTypes...)(t) || k == kindObject || k == kindArray {
			return apierror.New(apierror.CodeValidationFailed, "Validazione fallita",
				apierror.WithDetails([]map[string]string{{"field": "type", "message": "Tipo di prenotazione non valido"}}))
		}
		ch.Type = &t
	}
	updated, err := h.life.Move(r.Context(), txb, lifecycle.MoveInput{
		BookingID: pathID(r),
		Actor:     identity(r),
		Changes:   ch,
	})
	if err != nil {
		return lifecycleError(err, true, true)
	}
	return writeJSON(w, http.StatusOK, map[string]any{"booking": newBooking(updated)})
}

// ---------------------------------------------------------------------------
// DELETE /api/bookings/{id}
// ---------------------------------------------------------------------------

// cancel è DELETE /api/bookings/{id}: solo il proprietario (entro la scadenza
// del suo ruolo) o un admin. Annullare due volte risponde 200 con la
// prenotazione com'è, senza scrivere nulla.
func (h *handlers) cancel(w http.ResponseWriter, r *http.Request) error {
	b, err := readBody(w, r)
	if err != nil {
		return err
	}
	_, txb, err := tenantDB(r)
	if err != nil {
		return err
	}
	// req.body.reason || null; la colonna è VARCHAR(255).
	var reason *string
	if jsTruthy(b["reason"]) {
		if reason, err = sequelizeString(b, "reason"); err != nil {
			return err
		}
	}
	actor := identity(r)
	res, err := h.life.Cancel(r.Context(), txb, lifecycle.CancelInput{
		BookingID:       pathID(r),
		Actor:           &actor,
		CheckPermission: true,
		Reason:          reason,
		Mail:            booking.MailCancellation,
	})
	if err != nil {
		return lifecycleError(err, false, false)
	}
	return writeJSON(w, http.StatusOK, map[string]any{
		"message": "Prenotazione cancellata",
		"booking": newBooking(res.Booking),
	})
}

// ---------------------------------------------------------------------------
// POST /api/bookings/{id}/approve e /reject
// ---------------------------------------------------------------------------

// approve è POST /api/bookings/{id}/approve.
func (h *handlers) approve(w http.ResponseWriter, r *http.Request) error {
	db, txb, err := tenantDB(r)
	if err != nil {
		return err
	}
	if _, err := readBody(w, r); err != nil {
		return err
	}
	b, err := h.life.Approve(r.Context(), txb, pathID(r))
	if err != nil {
		return lifecycleError(err, true, false)
	}
	return h.writeFull(w, r, db, int64(b.ID))
}

// reject è POST /api/bookings/{id}/reject. Corpo facoltativo { reason }:
// solo una stringa, ripulita e tagliata a 255 caratteri.
func (h *handlers) reject(w http.ResponseWriter, r *http.Request) error {
	db, txb, err := tenantDB(r)
	if err != nil {
		return err
	}
	b, err := readBody(w, r)
	if err != nil {
		return err
	}
	reason := ""
	if s, ok := stringOf(b["reason"]); ok {
		reason = truncateUTF16(jsTrim(s), 255)
	}
	rejected, err := h.life.Reject(r.Context(), txb, pathID(r), reason)
	if err != nil {
		return lifecycleError(err, true, false)
	}
	return h.writeFull(w, r, db, int64(rejected.ID))
}

func (h *handlers) writeFull(w http.ResponseWriter, r *http.Request, db tenantdb.DBTX, id int64) error {
	full, err := lifecycle.LoadFull(r.Context(), db, id)
	if err != nil {
		return err
	}
	if full == nil {
		// Cancellata logicamente subito dopo il commit: la 1.x risponde
		// { booking: null }.
		return writeJSON(w, http.StatusOK, map[string]any{"booking": nil})
	}
	return writeJSON(w, http.StatusOK, map[string]any{"booking": newFullBooking(full)})
}

// truncateUTF16 è String.prototype.slice(0, n): n unità UTF-16, senza
// spezzare una coppia surrogata a metà (la 1.x la spezzerebbe).
func truncateUTF16(s string, n int) string {
	units := 0
	for i, r := range s {
		w := 1
		if r >= 0x10000 {
			w = 2
		}
		if units+w > n {
			return s[:i]
		}
		units += w
	}
	return s
}
