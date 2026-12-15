// Package lifecycle è il ciclo di vita delle prenotazioni della 2.0: crea,
// modifica, annulla, approva e rifiuta, con le stesse regole di
// backend/services/bookingLifecycle.js della 1.x.
//
// Garanzie:
//
//   - ogni operazione gira in una transazione SERIALIZABLE, ritentata sugli
//     errori di serializzazione (40001) e di deadlock (40P01) con backoff
//     esponenziale e jitter; esauriti i tentativi risponde 409
//     TOO_MUCH_CONTENTION;
//   - la validazione (booking.Validator) gira dentro la stessa transazione
//     dell'INSERT/UPDATE: due richieste concorrenti sullo stesso slot non
//     possono entrambe passare il controllo dei conflitti, e l'eventuale
//     violazione del vincolo EXCLUDE bookings_no_overlap diventa comunque
//     BOOKING_CONFLICT, mai un 500;
//   - le mail (booking.Mailer) e la promozione della lista d'attesa stanno
//     nella stessa transazione (outbox): se l'operazione fallisce o viene
//     ritentata non resta nessuna riga di mail_outbox. Sono best-effort come
//     nella 1.x: un loro errore si annulla con un SAVEPOINT e non fa fallire
//     l'operazione;
//   - annullare una prenotazione già annullata non scrive nulla e non manda
//     mail.
//
// Differenze volute rispetto alla 1.x:
//
//   - mail e promozione della lista d'attesa partono nella transazione
//     invece che dopo il commit (afterCommit), quindi non vanno mai perse né
//     duplicate da un retry;
//   - l'annullo (cancel) gira anch'esso in SERIALIZABLE con retry: nella 1.x
//     usava READ COMMITTED, e due DELETE concorrenti potevano annullare due
//     volte la stessa prenotazione mandando due mail;
//   - una violazione del vincolo EXCLUDE nata da un inserimento concorrente
//     viene ritentata una volta (vedi runSerializable), così chi perde la
//     corsa riceve 400 BOOKING_CONFLICT con issues dal validatore, come nel
//     contratto e2e/contract/bookings.spec.ts; la 1.x su PostgreSQL dava a
//     una parte dei perdenti 409.
package lifecycle

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/access"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/authstore"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/booking"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/booking/waitlist"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// Stati e origini della 1.x.
const (
	StatusConfirmed       = string(tenantdb.EnumBookingsStatusConfirmed)
	StatusCancelled       = string(tenantdb.EnumBookingsStatusCancelled)
	StatusPendingApproval = string(tenantdb.EnumBookingsStatusPendingApproval)

	OriginManual   = "manual"
	OriginMonteOre = "monte_ore"
)

// Error è il BookingError della 1.x: stato HTTP, codice stabile ("" = null
// nella 1.x), messaggio italiano ed eventuali motivi di rifiuto della
// validazione (issues). Le rotte lo rendono ciascuna come la 1.x.
type Error struct {
	Status  int
	Code    string
	Message string
	// Issues sono i messaggi della validazione; nil = campo assente.
	Issues []string
	Cause  error
}

func (e *Error) Error() string {
	s := e.Message
	if e.Code != "" {
		s = e.Code + ": " + s
	}
	if e.Cause != nil {
		s += ": " + e.Cause.Error()
	}
	return s
}

func (e *Error) Unwrap() error { return e.Cause }

// Messaggi della 1.x.
const (
	msgNotFound       = "Prenotazione non trovata"
	msgNotAuthorized  = "Non autorizzato"
	msgNotModifiable  = "Prenotazione non modificabile (già cancellata o conclusa)"
	msgNotPending     = "La prenotazione non è in attesa di approvazione"
	msgSlotTaken      = "Slot non più disponibile: nel frattempo è stata confermata un'altra prenotazione"
	msgNotOwner       = "Non sei il proprietario della prenotazione"
	msgMonteOreLocked = "Le lezioni del Monte Ore si cambiano con la richiesta di variazione o da chi autorizza il Monte Ore"
	msgInvalidDates   = "Date non valide"
	msgTargetNotFound = "Utente target non trovato"
	msgTargetNotAvail = "Utente target non approvato o non attivo"
	msgDefaultReject  = "Richiesta non approvata"
)

// Config configura il Service.
type Config struct {
	// Validator applica le regole della 1.x. Obbligatorio.
	Validator booking.Validator
	// Mailer accoda le notifiche in mail_outbox; nil → nessuna mail.
	Mailer booking.Mailer
	// Waitlist promuove il primo in coda dopo un annullo; nil →
	// waitlist.New con la finestra di default e senza mail al candidato.
	Waitlist *waitlist.Promoter
	// Now è l'orologio; nil → time.Now.
	Now func() time.Time
	// Retry; il valore zero → DefaultRetry.
	Retry RetryPolicy
	// Logger; nil → slog.Default().
	Logger *slog.Logger
}

// Service esegue le operazioni del ciclo di vita. È sicuro per l'uso
// concorrente: non tiene stato fra le chiamate.
type Service struct {
	validator booking.Validator
	mailer    booking.Mailer
	waitlist  *waitlist.Promoter
	now       func() time.Time
	retry     RetryPolicy
	log       *slog.Logger
}

// New crea il Service.
func New(cfg Config) (*Service, error) {
	if cfg.Validator == nil {
		return nil, errors.New("lifecycle: Validator obbligatorio")
	}
	s := &Service{
		validator: cfg.Validator,
		mailer:    cfg.Mailer,
		waitlist:  cfg.Waitlist,
		now:       cfg.Now,
		retry:     cfg.Retry,
		log:       cfg.Logger,
	}
	if s.now == nil {
		s.now = time.Now
	}
	if s.retry == (RetryPolicy{}) {
		s.retry = DefaultRetry
	}
	if s.log == nil {
		s.log = slog.Default()
	}
	if s.waitlist == nil {
		s.waitlist = waitlist.New(waitlist.Config{Now: s.now})
	}
	return s, nil
}

// Bypass salta alcune regole della validazione (prenotazioni per conto di
// altri, generatore Monte Ore).
type Bypass struct {
	Quotas, Advance, PastDates, Duration bool
}

// bookingStatus è bookingPolicy.bookingStatus della 1.x: un'aula che
// richiede approvazione parte in attesa, salvo che a prenotare sia un admin.
func bookingStatus(room *tenantdb.Room, actor auth.User) string {
	if room != nil && room.RequiresApproval && !access.Can(actor, access.BookingsManage) {
		return StatusPendingApproval
	}
	return StatusConfirmed
}

// invalid è throwInvalid della 1.x: primo messaggio (o fallback), primo
// codice valorizzato (o BOOKING_INVALID), tutti i messaggi in Issues.
func invalid(res booking.Result, fallback string) *Error {
	msg := fallback
	if m := res.Messages(); len(m) > 0 && m[0] != "" {
		msg = m[0]
	}
	code := string(apierror.CodeBookingInvalid)
	for _, c := range res.Codes() {
		if c != "" {
			code = c
			break
		}
	}
	return &Error{Status: 400, Code: code, Message: msg, Issues: res.Messages()}
}

// int32ID porta un id nell'intervallo di INTEGER; false se fuori (nessuna
// riga può avere quell'id).
func int32ID(id int64) (int32, bool) {
	if id <= 0 || id > math.MaxInt32 {
		return 0, false
	}
	return int32(id), true
}

// optRoom carica l'aula; nil se non esiste.
func optRoom(ctx context.Context, q *tenantdb.Queries, id int64) (*tenantdb.Room, error) {
	rid, ok := int32ID(id)
	if !ok {
		return nil, nil
	}
	r, err := q.LifecycleRoomByID(ctx, rid)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &r, nil
}

// optBooking carica la prenotazione (non cancellata logicamente); nil se
// non esiste.
func optBooking(ctx context.Context, q *tenantdb.Queries, id int64) (*tenantdb.Booking, error) {
	bid, ok := int32ID(id)
	if !ok {
		return nil, nil
	}
	b, err := q.LifecycleBookingByID(ctx, bid)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &b, nil
}

func optUser(ctx context.Context, q *tenantdb.Queries, id int64) (*tenantdb.User, error) {
	uid, ok := int32ID(id)
	if !ok {
		return nil, nil
	}
	u, err := q.GetUserByID(ctx, uid)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &u, nil
}

// targetAvailable: status approvato e isActive non esplicitamente false
// (owner.isActive === false nella 1.x: NULL passa).
func targetAvailable(u *tenantdb.User) bool {
	return u.Status == tenantdb.EnumUsersStatusApproved && (u.IsActive == nil || *u.IsActive)
}

// ResolveOwner risolve il proprietario di una nuova prenotazione come
// POST /api/bookings della 1.x: un admin con onBehalfOf diverso dal proprio id
// prenota per quell'utente, che deve esistere (400 USER_NOT_FOUND), essere
// approvato e non disattivato (400 USER_NOT_AVAILABLE). Per i non-admin il
// campo è ignorato. onBehalf dice se la prenotazione è per conto di altri.
func ResolveOwner(ctx context.Context, db tenantdb.DBTX, actor auth.User, onBehalfOf *int64) (owner auth.User, onBehalf bool, err error) {
	if !access.Can(actor, access.BookingsManage) || onBehalfOf == nil || *onBehalfOf == actor.ID {
		return actor, false, nil
	}
	u, err := optUser(ctx, tenantdb.New(db), *onBehalfOf)
	if err != nil {
		return auth.User{}, false, err
	}
	if u == nil {
		return auth.User{}, false, &Error{Status: 400, Code: string(apierror.CodeUserNotFound), Message: msgTargetNotFound}
	}
	if !targetAvailable(u) {
		return auth.User{}, false, &Error{Status: 400, Code: string(apierror.CodeUserNotAvailable), Message: msgTargetNotAvail}
	}
	return authstore.ToAuthUser(*u), true, nil
}

// ---------------------------------------------------------------------------
// Book
// ---------------------------------------------------------------------------

// BookInput sono i parametri di book della 1.x.
type BookInput struct {
	// Actor è chi agisce: decide lo stato iniziale (gli admin non passano
	// dall'approvazione).
	Actor auth.User
	// Owner è il proprietario (nil → Actor): regole, quote e conflitti sono
	// i suoi.
	Owner      *auth.User
	RoomID     int64
	Start, End time.Time
	// Type è uno dei booking.Type*; "" = non indicato (default
	// studio_individuale nella riga, "" al Validator).
	Type    string
	Purpose *string // nil o "" = null
	Notes   *string // nil o "" = null
	// Origin: OriginManual (default) o OriginMonteOre.
	Origin string
	Bypass Bypass
	// SilenceOwner non manda la conferma al proprietario; SilenceAdmins non
	// avvisa gli admin di una richiesta in attesa.
	SilenceOwner, SilenceAdmins bool
}

// Book valida e crea una prenotazione. Errori: *Error con i codici della 1.x
// (validazione 400 con Issues, BOOKING_CONFLICT 409 dal vincolo, FK_CONSTRAINT
// 400, TOO_MUCH_CONTENTION 409), altrimenti un guasto.
func (s *Service) Book(ctx context.Context, db TxBeginner, in BookInput) (tenantdb.Booking, error) {
	owner := in.Actor
	if in.Owner != nil {
		owner = *in.Owner
	}
	origin := in.Origin
	if origin == "" {
		origin = OriginManual
	}
	if origin != OriginManual && origin != OriginMonteOre {
		return tenantdb.Booking{}, &Error{Status: 400, Code: string(apierror.CodeBookingInvalid), Message: "Origine non valida: " + origin}
	}
	var out tenantdb.Booking
	err := s.runSerializable(ctx, db, func(ctx context.Context, tx pgx.Tx) error {
		q := tenantdb.New(tx)
		room, err := optRoom(ctx, q, in.RoomID)
		if err != nil {
			return err
		}
		res, err := s.validator.Validate(ctx, tx, booking.Request{
			User:            owner,
			RoomID:          in.RoomID,
			Start:           in.Start,
			End:             in.End,
			Type:            in.Type,
			BypassQuotas:    in.Bypass.Quotas,
			BypassAdvance:   in.Bypass.Advance,
			BypassPastDates: in.Bypass.PastDates,
			BypassDuration:  in.Bypass.Duration,
		})
		if err != nil {
			return fmt.Errorf("lifecycle: validazione: %w", err)
		}
		if !res.Valid() {
			return invalid(res, "Prenotazione non valida")
		}
		rid, ok := int32ID(in.RoomID)
		if !ok || owner.ID <= 0 || owner.ID > math.MaxInt32 {
			// Il Validator avrebbe dovuto rifiutare un'aula inesistente.
			return &Error{Status: 400, Code: string(apierror.CodeFKConstraint), Message: "Riferimento non valido (aula o utente inesistenti)"}
		}
		typ := in.Type
		if typ == "" {
			typ = booking.TypeStudioIndividuale
		}
		status := bookingStatus(room, in.Actor)
		b, err := q.LifecycleInsertBooking(ctx, tenantdb.LifecycleInsertBookingParams{
			UserID:    int32(owner.ID),
			RoomID:    rid,
			StartTime: in.Start,
			EndTime:   in.End,
			Purpose:   emptyToNil(in.Purpose),
			Type:      tenantdb.EnumBookingsType(typ),
			Notes:     emptyToNil(in.Notes),
			Status:    tenantdb.EnumBookingsStatus(status),
			Origin:    origin,
			Now:       s.now(),
		})
		if err != nil {
			return err
		}
		if err := s.creationEffects(ctx, tx, b, in.SilenceOwner, in.SilenceAdmins); err != nil {
			return err
		}
		out = b
		return nil
	})
	if err != nil {
		return tenantdb.Booking{}, toBookingError(err)
	}
	return out, nil
}

// creationEffects: richiesta in attesa → avviso agli admin, altrimenti
// conferma al proprietario (deliverCreationEffects della 1.x).
func (s *Service) creationEffects(ctx context.Context, tx pgx.Tx, b tenantdb.Booking, silenceOwner, silenceAdmins bool) error {
	if s.mailer == nil {
		return nil
	}
	id := int64(b.ID)
	if b.Status != nil && string(*b.Status) == StatusPendingApproval {
		if silenceAdmins {
			return nil
		}
		return s.bestEffort(ctx, tx, "avviso agli admin", func(db pgx.Tx) error {
			return s.mailer.AdminsPending(ctx, db, []int64{id})
		})
	}
	if silenceOwner {
		return nil
	}
	return s.bestEffort(ctx, tx, "mail di conferma", func(db pgx.Tx) error {
		return s.mailer.BookingEmail(ctx, db, id, booking.MailConfirmation)
	})
}

func emptyToNil(s *string) *string {
	if s == nil || *s == "" {
		return nil
	}
	return s
}

// ---------------------------------------------------------------------------
// Move
// ---------------------------------------------------------------------------

// MoveChanges sono i campi di PUT /api/bookings/:id. nil = invariato (anche
// null nel corpo: `changes.x ?? booking.x` nella 1.x).
type MoveChanges struct {
	Start, End *time.Time
	RoomID     *int64
	// UserID è il nuovo proprietario; vale solo per gli admin.
	UserID  *int64
	Purpose *string
	Type    *string
	Notes   *string
	// InvalidDates: il corpo aveva un orario non interpretabile. La 1.x lo
	// scopre nella validazione ("Date non valide"), dopo i controlli di
	// permesso e stato: qui avviene nello stesso punto.
	InvalidDates bool
}

// MoveInput sono i parametri di move della 1.x.
type MoveInput struct {
	BookingID int64
	Actor     auth.User
	Changes   MoveChanges
}

// Move modifica una prenotazione confermata: orari, aula, tipo, descrizione
// e (solo admin) proprietario. Rivalida, ricalcola lo stato (aula con
// approvazione → di nuovo in attesa per i non-admin) e avvisa gli admin.
//
// Errori della 1.x: 404 e 403 senza codice, 400 senza codice se non è
// confermata, USER_NOT_FOUND/USER_NOT_AVAILABLE per la riassegnazione,
// validazione 400 con Issues, BOOKING_CONFLICT 409 dal vincolo.
func (s *Service) Move(ctx context.Context, db TxBeginner, in MoveInput) (tenantdb.Booking, error) {
	actor := in.Actor
	ch := in.Changes
	var out tenantdb.Booking
	err := s.runSerializable(ctx, db, func(ctx context.Context, tx pgx.Tx) error {
		q := tenantdb.New(tx)
		b, err := optBooking(ctx, q, in.BookingID)
		if err != nil {
			return err
		}
		if b == nil {
			return &Error{Status: 404, Message: msgNotFound}
		}
		if !access.Can(actor, access.BookingsManage) && actor.ID != int64(b.UserId) {
			return &Error{Status: 403, Message: msgNotAuthorized}
		}
		if MonteOreLocked(actor, *b) {
			return &Error{Status: 403, Message: msgMonteOreLocked}
		}
		if b.Status == nil || string(*b.Status) != StatusConfirmed {
			return &Error{Status: 400, Message: msgNotModifiable}
		}
		newStart, newEnd := b.StartTime, b.EndTime
		if ch.Start != nil {
			newStart = *ch.Start
		}
		if ch.End != nil {
			newEnd = *ch.End
		}
		newRoomID := int64(b.RoomId)
		if ch.RoomID != nil {
			newRoomID = *ch.RoomID
		}

		ownerRow, err := optUser(ctx, q, int64(b.UserId))
		if err != nil {
			return err
		}
		if ownerRow == nil {
			// La 1.x qui va in errore (validateBooking con user null): 500.
			return fmt.Errorf("lifecycle: proprietario %d della prenotazione %d non trovato", b.UserId, b.ID)
		}
		reassign := access.Can(actor, access.BookingsManage) && ch.UserID != nil && *ch.UserID != int64(b.UserId)
		if reassign {
			cand, err := optUser(ctx, q, *ch.UserID)
			if err != nil {
				return err
			}
			if cand == nil {
				return &Error{Status: 400, Code: string(apierror.CodeUserNotFound), Message: msgTargetNotFound}
			}
			if !targetAvailable(cand) {
				return &Error{Status: 400, Code: string(apierror.CodeUserNotAvailable), Message: msgTargetNotAvail}
			}
			ownerRow = cand
		}
		owner := authstore.ToAuthUser(*ownerRow)
		adminOnOther := access.Can(actor, access.BookingsManage) && owner.ID != actor.ID

		if ch.InvalidDates {
			return &Error{Status: 400, Code: string(apierror.CodeBookingInvalid), Message: msgInvalidDates, Issues: []string{msgInvalidDates}}
		}
		typ := ""
		if b.Type != nil {
			typ = string(*b.Type)
		}
		if ch.Type != nil {
			typ = *ch.Type
		}
		ignore := int64(b.ID)
		res, err := s.validator.Validate(ctx, tx, booking.Request{
			User:            owner,
			RoomID:          newRoomID,
			Start:           newStart,
			End:             newEnd,
			Type:            typ,
			IgnoreBookingID: &ignore,
			BypassQuotas:    adminOnOther,
		})
		if err != nil {
			return fmt.Errorf("lifecycle: validazione: %w", err)
		}
		if !res.Valid() {
			return invalid(res, "Modifica non valida")
		}
		dest, err := optRoom(ctx, q, newRoomID)
		if err != nil {
			return err
		}
		if dest == nil {
			return &Error{Status: 400, Code: string(apierror.CodeFKConstraint), Message: "Riferimento non valido (aula o utente inesistenti)"}
		}
		purpose, notes := b.Purpose, b.Notes
		if ch.Purpose != nil {
			purpose = ch.Purpose
		}
		if ch.Notes != nil {
			notes = ch.Notes
		}
		var typArg *tenantdb.EnumBookingsType
		if typ != "" {
			t := tenantdb.EnumBookingsType(typ)
			typArg = &t
		}
		updated, err := q.LifecycleMoveBooking(ctx, tenantdb.LifecycleMoveBookingParams{
			ID:        b.ID,
			Status:    tenantdb.EnumBookingsStatus(bookingStatus(dest, actor)),
			StartTime: newStart,
			EndTime:   newEnd,
			RoomID:    dest.ID,
			UserID:    ownerRow.ID,
			Purpose:   purpose,
			Type:      typArg,
			Notes:     notes,
			Now:       s.now(),
		})
		if err != nil {
			return err
		}
		if updated.Status != nil && string(*updated.Status) == StatusPendingApproval && s.mailer != nil {
			if err := s.bestEffort(ctx, tx, "avviso agli admin", func(db pgx.Tx) error {
				return s.mailer.AdminsPending(ctx, db, []int64{int64(updated.ID)})
			}); err != nil {
				return err
			}
		}
		out = updated
		return nil
	})
	if err != nil {
		return tenantdb.Booking{}, toBookingError(err)
	}
	return out, nil
}

// ---------------------------------------------------------------------------
// Approve / Reject
// ---------------------------------------------------------------------------

// Approve conferma una richiesta in attesa, se nel frattempo nessuna
// prenotazione confermata ha occupato lo slot (409 BOOKING_CONFLICT), e
// manda la mail booking_approved. 404 NOT_FOUND, 400 BOOKING_INVALID_STATE.
func (s *Service) Approve(ctx context.Context, db TxBeginner, bookingID int64) (tenantdb.Booking, error) {
	var out tenantdb.Booking
	err := s.runSerializable(ctx, db, func(ctx context.Context, tx pgx.Tx) error {
		q := tenantdb.New(tx)
		b, err := optBooking(ctx, q, bookingID)
		if err != nil {
			return err
		}
		if b == nil {
			return &Error{Status: 404, Code: string(apierror.CodeNotFound), Message: msgNotFound}
		}
		if b.Status == nil || string(*b.Status) != StatusPendingApproval {
			return &Error{Status: 400, Code: string(apierror.CodeBookingInvalidState), Message: msgNotPending}
		}
		_, err = q.LifecycleConfirmedOverlap(ctx, tenantdb.LifecycleConfirmedOverlapParams{
			RoomID: b.RoomId, ExcludeID: b.ID, StartTime: b.StartTime, EndTime: b.EndTime,
		})
		if err == nil {
			return &Error{Status: 409, Code: string(apierror.CodeBookingConflict), Message: msgSlotTaken}
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		updated, err := q.LifecycleConfirmBooking(ctx, tenantdb.LifecycleConfirmBookingParams{ID: b.ID, Now: s.now()})
		if err != nil {
			return err
		}
		if s.mailer != nil {
			if err := s.bestEffort(ctx, tx, "mail di approvazione", func(db pgx.Tx) error {
				return s.mailer.BookingEmail(ctx, db, int64(updated.ID), booking.MailBookingApproved)
			}); err != nil {
				return err
			}
		}
		out = updated
		return nil
	})
	if err != nil {
		return tenantdb.Booking{}, toBookingError(err)
	}
	return out, nil
}

// Reject rifiuta una richiesta in attesa: la annulla con il motivo (default
// "Richiesta non approvata"), manda la mail booking_rejected e promuove la
// lista d'attesa. 404 NOT_FOUND, 400 BOOKING_INVALID_STATE (anche se lo stato
// cambia mentre la richiesta è in corso).
func (s *Service) Reject(ctx context.Context, db TxBeginner, bookingID int64, reason string) (tenantdb.Booking, error) {
	if reason == "" {
		reason = msgDefaultReject
	}
	var out tenantdb.Booking
	err := s.runSerializable(ctx, db, func(ctx context.Context, tx pgx.Tx) error {
		q := tenantdb.New(tx)
		b, err := optBooking(ctx, q, bookingID)
		if err != nil {
			return err
		}
		if b == nil {
			return &Error{Status: 404, Code: string(apierror.CodeNotFound), Message: msgNotFound}
		}
		notPending := &Error{Status: 400, Code: string(apierror.CodeBookingInvalidState), Message: msgNotPending}
		if b.Status == nil || string(*b.Status) != StatusPendingApproval {
			return notPending
		}
		res, err := s.cancelLocked(ctx, tx, *b, cancelOpts{
			reason:         &reason,
			expectStatuses: []string{StatusPendingApproval},
			mail:           booking.MailBookingRejected,
			promote:        true,
		})
		if err != nil {
			return err
		}
		if !res.Cancelled {
			return notPending
		}
		out = res.Booking
		return nil
	})
	if err != nil {
		return tenantdb.Booking{}, err
	}
	return out, nil
}

// ---------------------------------------------------------------------------
// Cancel
// ---------------------------------------------------------------------------

// CancelInput sono i parametri di cancel della 1.x.
type CancelInput struct {
	BookingID int64
	// Actor è richiesto con CheckPermission.
	Actor *auth.User
	// CheckPermission applica canCancel: proprietario o admin, ed entro la
	// scadenza di cancellazione del ruolo (403 senza codice).
	CheckPermission bool
	Reason          *string
	// ExpectStatuses rende l'update condizionale: se lo stato non è più uno
	// di questi la prenotazione non viene annullata (Cancelled false).
	ExpectStatuses []string
	// AutoCancelledAt valorizza la colonna omonima (annullo automatico).
	AutoCancelledAt *time.Time
	// Mail è la notifica al proprietario ("" = nessuna).
	Mail booking.MailKind
	// NoPromote non promuove la lista d'attesa.
	NoPromote bool
}

// CancelResult è l'esito di Cancel. Cancelled è false anche quando la
// prenotazione era già annullata: nessuna scrittura, nessuna mail.
type CancelResult struct {
	Cancelled bool
	Booking   tenantdb.Booking
	// Promoted è la voce della lista d'attesa avvisata, se c'è.
	Promoted *waitlist.Promoted
}

// Cancel annulla una prenotazione (status cancelled). Errori: 404 e 403
// senza codice, come la 1.x.
func (s *Service) Cancel(ctx context.Context, db TxBeginner, in CancelInput) (CancelResult, error) {
	opts := cancelOpts{
		reason:          in.Reason,
		autoCancelledAt: in.AutoCancelledAt,
		mail:            in.Mail,
		promote:         !in.NoPromote,
	}
	for _, st := range in.ExpectStatuses {
		opts.expectStatuses = append(opts.expectStatuses, st)
	}
	var out CancelResult
	err := s.runSerializable(ctx, db, func(ctx context.Context, tx pgx.Tx) error {
		q := tenantdb.New(tx)
		b, err := optBooking(ctx, q, in.BookingID)
		if err != nil {
			return err
		}
		if b == nil {
			return &Error{Status: 404, Message: msgNotFound}
		}
		if in.CheckPermission {
			if in.Actor == nil {
				return errors.New("lifecycle: CheckPermission senza Actor")
			}
			reason, err := s.canCancel(ctx, q, *in.Actor, *b)
			if err != nil {
				return err
			}
			if reason != "" {
				return &Error{Status: 403, Message: reason}
			}
		}
		res, err := s.cancelLocked(ctx, tx, *b, opts)
		if err != nil {
			return err
		}
		out = res
		return nil
	})
	if err != nil {
		return CancelResult{}, err
	}
	return out, nil
}

// CancelManyInput sono i parametri di cancelMany della 1.x (annullo in
// blocco: admin, serie, GDPR). Nessun controllo di permesso: lo fa il
// chiamante.
type CancelManyInput struct {
	BookingIDs      []int64
	Reason          *string
	AutoCancelledAt *time.Time
	Mail            booking.MailKind
	NoPromote       bool
}

// CancelMany annulla più prenotazioni in un'unica transazione e restituisce
// quelle effettivamente annullate (le già annullate e le inesistenti sono
// saltate).
func (s *Service) CancelMany(ctx context.Context, db TxBeginner, in CancelManyInput) ([]tenantdb.Booking, error) {
	opts := cancelOpts{
		reason:          in.Reason,
		autoCancelledAt: in.AutoCancelledAt,
		mail:            in.Mail,
		promote:         !in.NoPromote,
	}
	var done []tenantdb.Booking
	err := s.runSerializable(ctx, db, func(ctx context.Context, tx pgx.Tx) error {
		done = done[:0]
		q := tenantdb.New(tx)
		for _, id := range in.BookingIDs {
			b, err := optBooking(ctx, q, id)
			if err != nil {
				return err
			}
			if b == nil {
				continue
			}
			res, err := s.cancelLocked(ctx, tx, *b, opts)
			if err != nil {
				return err
			}
			if res.Cancelled {
				done = append(done, res.Booking)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return done, nil
}

type cancelOpts struct {
	reason          *string
	expectStatuses  []string
	autoCancelledAt *time.Time
	mail            booking.MailKind
	promote         bool
}

// cancelLocked è il lavoro di cancel della 1.x dentro la transazione tx.
func (s *Service) cancelLocked(ctx context.Context, tx pgx.Tx, b tenantdb.Booking, o cancelOpts) (CancelResult, error) {
	// Già annullata (doppio clic, retry del client): nessuna riscrittura di
	// cancelledAt/cancelReason e nessuna seconda mail.
	if b.Status != nil && string(*b.Status) == StatusCancelled {
		return CancelResult{Booking: b}, nil
	}
	q := tenantdb.New(tx)
	updated, err := q.LifecycleCancelBooking(ctx, tenantdb.LifecycleCancelBookingParams{
		ID:              b.ID,
		Now:             s.now(),
		Reason:          o.reason,
		AutoCancelledAt: o.autoCancelledAt,
		ExpectStatuses:  o.expectStatuses,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return CancelResult{Booking: b}, nil
	}
	if err != nil {
		return CancelResult{}, err
	}
	res := CancelResult{Cancelled: true, Booking: updated}
	if o.mail != "" && s.mailer != nil {
		if err := s.bestEffort(ctx, tx, "mail di annullo", func(db pgx.Tx) error {
			return s.mailer.BookingEmail(ctx, db, int64(updated.ID), o.mail)
		}); err != nil {
			return CancelResult{}, err
		}
	}
	if o.promote {
		if err := s.bestEffort(ctx, tx, "lista d'attesa", func(db pgx.Tx) error {
			p, err := s.waitlist.NotifyNext(ctx, db, waitlist.Slot{
				RoomID: int64(updated.RoomId), Start: updated.StartTime, End: updated.EndTime,
			})
			res.Promoted = p
			return err
		}); err != nil {
			return CancelResult{}, err
		}
	}
	return res, nil
}

// canCancel è canCancel di bookingValidator.js: "" se l'attore può annullare,
// altrimenti il motivo del 403.
func (s *Service) canCancel(ctx context.Context, q *tenantdb.Queries, actor auth.User, b tenantdb.Booking) (string, error) {
	if access.Can(actor, access.BookingsManage) {
		if MonteOreLocked(actor, b) {
			return msgMonteOreLocked, nil
		}
		return "", nil
	}
	if actor.ID != int64(b.UserId) {
		return msgNotOwner, nil
	}
	deadline, err := q.LifecycleCancellationDeadline(ctx, tenantdb.EnumBookingRulesRole(actor.Role))
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	hoursUntilStart := b.StartTime.Sub(s.now()).Hours()
	// `hours < null` in JavaScript confronta con 0 e il messaggio stampa "null".
	limit, label := 0.0, "null"
	if deadline != nil {
		limit, label = float64(*deadline), fmt.Sprint(*deadline)
	}
	if hoursUntilStart < limit {
		return "Le cancellazioni vanno fatte almeno " + label + "h prima dell'inizio", nil
	}
	return "", nil
}

// ---------------------------------------------------------------------------
// Lettura completa (loadFull)
// ---------------------------------------------------------------------------

// Full è la prenotazione con gli include di loadFull della 1.x: utente (con
// le preferenze di notifica), aula ed edificio. Ogni include è nil se la riga
// non esiste più.
type Full struct {
	Booking  tenantdb.Booking
	User     *tenantdb.LifecycleBookingUserRow
	Room     *tenantdb.Room
	Building *tenantdb.Building
}

// LoadFull carica la prenotazione con i suoi include; nil se non esiste.
func LoadFull(ctx context.Context, db tenantdb.DBTX, bookingID int64) (*Full, error) {
	q := tenantdb.New(db)
	b, err := optBooking(ctx, q, bookingID)
	if err != nil || b == nil {
		return nil, err
	}
	f := &Full{Booking: *b}
	u, err := q.LifecycleBookingUser(ctx, b.UserId)
	switch {
	case err == nil:
		f.User = &u
	case !errors.Is(err, pgx.ErrNoRows):
		return nil, err
	}
	if f.Room, err = optRoom(ctx, q, int64(b.RoomId)); err != nil {
		return nil, err
	}
	if f.Room != nil {
		bu, err := q.LifecycleBuildingByID(ctx, f.Room.BuildingId)
		switch {
		case err == nil:
			f.Building = &bu
		case !errors.Is(err, pgx.ErrNoRows):
			return nil, err
		}
	}
	return f, nil
}

// ConflictWith è la prima prenotazione confermata che occupa lo slot
// richiesto (conflictsWith della risposta di conflitto).
type ConflictWith struct {
	BookingID int64
	UserID    int64
}

// FindConflict cerca una prenotazione confermata sovrapposta a
// [start, end) nell'aula; nil se non c'è.
func FindConflict(ctx context.Context, db tenantdb.DBTX, roomID int64, start, end time.Time) (*ConflictWith, error) {
	rid, ok := int32ID(roomID)
	if !ok {
		return nil, nil
	}
	row, err := tenantdb.New(db).LifecycleConfirmedOverlap(ctx, tenantdb.LifecycleConfirmedOverlapParams{
		RoomID: rid, ExcludeID: 0, StartTime: start, EndTime: end,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &ConflictWith{BookingID: int64(row.ID), UserID: int64(row.UserId)}, nil
}

// OwnerLabel è "Nome Cognome" dell'utente, "" se non esiste o è vuoto.
func OwnerLabel(ctx context.Context, db tenantdb.DBTX, userID int64) (string, error) {
	uid, ok := int32ID(userID)
	if !ok {
		return "", nil
	}
	row, err := tenantdb.New(db).LifecycleUserNames(ctx, uid)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return jsTrimSpace(row.FirstName + " " + row.LastName), nil
}

// jsTrimSpace replica String.prototype.trim di JavaScript.
func jsTrimSpace(s string) string {
	return strings.TrimFunc(s, func(r rune) bool {
		switch r {
		case 0x09, 0x0a, 0x0b, 0x0c, 0x0d, 0x20, 0xa0, 0x1680, 0x2028, 0x2029,
			0x202f, 0x205f, 0x3000, 0xfeff:
			return true
		}
		return r >= 0x2000 && r <= 0x200a
	})
}

// MonteOreLocked dice se la prenotazione è una lezione generata dal Monte Ore
// che l'attore non può cambiare (ADR-001, regola 3): chi gestisce le
// prenotazioni (la Segreteria) la vede e non la sposta né la annulla; serve
// monteore.approve, o la richiesta di variazione del Monte Ore. Il
// proprietario della lezione e chi approva il Monte Ore non sono toccati, quindi
// per l'admin e per i docenti il comportamento resta quello della 1.x.
func MonteOreLocked(actor auth.User, b tenantdb.Booking) bool {
	return b.Origin == OriginMonteOre && actor.ID != int64(b.UserId) && !access.Can(actor, access.MonteOreApprove)
}

// EnsureNotMonteOreLocked rifiuta con 403 se fra le prenotazioni indicate ce
// n'è una che l'attore non può cambiare (MonteOreLocked). Per le operazioni
// in blocco, che non passano da canCancel. Gli id inesistenti si ignorano.
func EnsureNotMonteOreLocked(ctx context.Context, db tenantdb.DBTX, actor auth.User, ids []int64) error {
	if access.Can(actor, access.MonteOreApprove) {
		return nil
	}
	q := tenantdb.New(db)
	for _, id := range ids {
		b, err := optBooking(ctx, q, id)
		if err != nil {
			return err
		}
		if b != nil && MonteOreLocked(actor, *b) {
			return &Error{Status: 403, Message: msgMonteOreLocked}
		}
	}
	return nil
}
