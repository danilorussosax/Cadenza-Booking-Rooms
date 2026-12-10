package lifecycle

// Operazioni del ciclo di vita oltre a crea/modifica/annulla/approva:
// check-in, scambio di due prenotazioni (admin), serie ricorrenti
// (bookSeries e annullo della serie della 1.x).

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/booking"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// ---------------------------------------------------------------------------
// Check-in
// ---------------------------------------------------------------------------

// MarkCheckedIn registra il check-in con un UPDATE condizionale (POST
// /:id/checkin della 1.x): riesce solo se la prenotazione è ancora
// confermata e senza check-in. Due richieste concorrenti non passano
// entrambe: la seconda riceve false. I controlli (proprietario, finestra,
// QR, rete) li fa il chiamante prima.
func MarkCheckedIn(ctx context.Context, db tenantdb.DBTX, bookingID int64, at time.Time) (bool, error) {
	id, ok := int32ID(bookingID)
	if !ok {
		return false, nil
	}
	n, err := tenantdb.New(db).BxMarkCheckedIn(ctx, tenantdb.BxMarkCheckedInParams{At: &at, ID: id})
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

// ---------------------------------------------------------------------------
// Scambio
// ---------------------------------------------------------------------------

// Messaggi di POST /api/bookings/swap della 1.x.
const (
	msgSwapNotFound = "Prenotazione/i non trovate"
	msgSwapState    = "Entrambe le prenotazioni devono essere confermate"
	msgSwapPast     = "Non puoi scambiare prenotazioni iniziate o passate"
	msgSwapChecked  = "Non puoi scambiare prenotazioni con check-in"
	msgSwapConflict = "Lo scambio creerebbe un conflitto con un'altra prenotazione"
)

// Swap scambia aula e orari di due prenotazioni confermate, future e senza
// check-in (POST /api/bookings/swap della 1.x). Le due righe sono bloccate
// (FOR UPDATE); A passa per un momento in "cancelled" per uscire dal vincolo
// EXCLUDE, B prende i dati di A, A torna confermata con quelli di B. Se lo
// scambio crea una sovrapposizione con una terza prenotazione il vincolo
// annulla tutto: 409 BOOKING_CONFLICT. Nessuna mail, nessuna validazione
// delle regole, come nella 1.x.
//
// Errori (*Error): 404 NOT_FOUND, 400 INVALID_STATE, PAST_BOOKING,
// CHECKED_IN, 409 BOOKING_CONFLICT.
func (s *Service) Swap(ctx context.Context, db TxBeginner, aID, bID int64) (a, b tenantdb.Booking, err error) {
	err = s.runSerializable(ctx, db, func(ctx context.Context, tx pgx.Tx) error {
		q := tenantdb.New(tx)
		lock := func(id int64) (*tenantdb.Booking, error) {
			bid, ok := int32ID(id)
			if !ok {
				return nil, nil
			}
			row, err := q.BxLockBooking(ctx, bid)
			if errors.Is(err, pgx.ErrNoRows) {
				return nil, nil
			}
			if err != nil {
				return nil, err
			}
			return &row, nil
		}
		ra, err := lock(aID)
		if err != nil {
			return err
		}
		rb, err := lock(bID)
		if err != nil {
			return err
		}
		if ra == nil || rb == nil {
			return &Error{Status: 404, Code: string(apierror.CodeNotFound), Message: msgSwapNotFound}
		}
		if statusOf(*ra) != StatusConfirmed || statusOf(*rb) != StatusConfirmed {
			return &Error{Status: 400, Code: "INVALID_STATE", Message: msgSwapState}
		}
		now := s.now()
		if !ra.StartTime.After(now) || !rb.StartTime.After(now) {
			return &Error{Status: 400, Code: "PAST_BOOKING", Message: msgSwapPast}
		}
		if ra.CheckedInAt != nil || rb.CheckedInAt != nil {
			return &Error{Status: 400, Code: "CHECKED_IN", Message: msgSwapChecked}
		}
		if err := q.BxSetBookingStatus(ctx, tenantdb.BxSetBookingStatusParams{
			Status: tenantdb.EnumBookingsStatusCancelled, Now: now, ID: ra.ID,
		}); err != nil {
			return err
		}
		nb, err := q.BxSetBookingSlot(ctx, tenantdb.BxSetBookingSlotParams{
			RoomID: ra.RoomId, StartTime: ra.StartTime, EndTime: ra.EndTime,
			Status: tenantdb.EnumBookingsStatusConfirmed, Now: now, ID: rb.ID,
		})
		if err != nil {
			return err
		}
		na, err := q.BxSetBookingSlot(ctx, tenantdb.BxSetBookingSlotParams{
			RoomID: rb.RoomId, StartTime: rb.StartTime, EndTime: rb.EndTime,
			Status: tenantdb.EnumBookingsStatusConfirmed, Now: now, ID: ra.ID,
		})
		if err != nil {
			return err
		}
		a, b = na, nb
		return nil
	})
	if isExclusionViolation(err) {
		return a, b, &Error{Status: 409, Code: string(apierror.CodeBookingConflict), Message: msgSwapConflict, Cause: err}
	}
	return a, b, err
}

func statusOf(b tenantdb.Booking) string {
	if b.Status == nil {
		return ""
	}
	return string(*b.Status)
}

// ---------------------------------------------------------------------------
// Serie ricorrenti
// ---------------------------------------------------------------------------

// Occurrence è un'occorrenza di una serie.
type Occurrence struct {
	Start, End time.Time
}

// OccurrenceCheck è l'esito della pre-validazione di un'occorrenza
// (checkOccurrences della 1.x): Message e Code sono il primo motivo di
// rifiuto e il primo codice ("" = null).
type OccurrenceCheck struct {
	Occurrence
	Valid   bool
	Message string
	Code    string
}

// CheckOccurrences valida ogni occorrenza per l'attore, fuori da
// transazioni e senza scrivere (checkOccurrences della 1.x).
func (s *Service) CheckOccurrences(ctx context.Context, db tenantdb.DBTX, actor auth.User, roomID int64, typ string, occs []Occurrence) ([]OccurrenceCheck, error) {
	out := make([]OccurrenceCheck, 0, len(occs))
	for _, o := range occs {
		res, err := s.validator.Validate(ctx, db, booking.Request{
			User: actor, RoomID: roomID, Start: o.Start, End: o.End, Type: typ,
		})
		if err != nil {
			return nil, fmt.Errorf("lifecycle: validazione dell'occorrenza: %w", err)
		}
		c := OccurrenceCheck{Occurrence: o, Valid: res.Valid()}
		if m := res.Messages(); len(m) > 0 {
			c.Message = m[0]
		}
		for _, code := range res.Codes() {
			if code != "" {
				c.Code = code
				break
			}
		}
		out = append(out, c)
	}
	return out, nil
}

// SeriesRule è la riga di booking_recurrences da creare.
type SeriesRule struct {
	Frequency string // daily | weekly
	Interval  int32
	// ByWeekday è il JSON dei giorni (nil = null); ExcludeDates il JSON
	// delle date escluse (mai nil).
	ByWeekday          []byte
	StartDate, EndDate time.Time
	ExcludeDates       []byte
}

// SeriesInput sono i parametri di bookSeries della 1.x: l'attore è anche il
// proprietario.
type SeriesInput struct {
	Actor       auth.User
	RoomID      int64
	Type        string  // "" = studio_individuale
	Purpose     *string // nil o "" = null
	Notes       *string // nil o "" = null
	Rule        SeriesRule
	Occurrences []Occurrence
}

// SeriesResult è l'esito di BookSeries.
type SeriesResult struct {
	Series  tenantdb.BookingRecurrence
	Created []tenantdb.Booking
	// Status è lo stato iniziale delle occorrenze (confirmed o
	// pending_approval, dall'aula e dall'attore).
	Status string
}

// BookSeries crea la serie e le occorrenze in una transazione SERIALIZABLE
// (bookSeries della 1.x): ogni occorrenza è rivalidata nella transazione e,
// se nel frattempo ha perso la corsa, saltata senza far fallire la serie.
// Se le occorrenze partono in attesa, gli admin ricevono una sola notifica
// (sulla prima); il proprietario non riceve conferme.
func (s *Service) BookSeries(ctx context.Context, db TxBeginner, in SeriesInput) (SeriesResult, error) {
	rid, ok := int32ID(in.RoomID)
	if !ok || in.Actor.ID <= 0 || in.Actor.ID > math.MaxInt32 {
		return SeriesResult{}, &Error{Status: 400, Code: string(apierror.CodeFKConstraint), Message: "Riferimento non valido (aula o utente inesistenti)"}
	}
	typ := in.Type
	if typ == "" {
		typ = booking.TypeStudioIndividuale
	}
	var out SeriesResult
	err := s.runSerializable(ctx, db, func(ctx context.Context, tx pgx.Tx) error {
		q := tenantdb.New(tx)
		now := s.now()
		series, err := q.BxSeriesInsert(ctx, tenantdb.BxSeriesInsertParams{
			UserID:       int32(in.Actor.ID),
			RoomID:       rid,
			Frequency:    tenantdb.EnumBookingRecurrencesFrequency(in.Rule.Frequency),
			Interval:     in.Rule.Interval,
			ByWeekday:    in.Rule.ByWeekday,
			StartDate:    in.Rule.StartDate,
			EndDate:      in.Rule.EndDate,
			ExcludeDates: in.Rule.ExcludeDates,
			Now:          now,
		})
		if err != nil {
			return err
		}
		room, err := optRoom(ctx, q, in.RoomID)
		if err != nil {
			return err
		}
		status := bookingStatus(room, in.Actor)
		created := make([]tenantdb.Booking, 0, len(in.Occurrences))
		for _, o := range in.Occurrences {
			res, err := s.validator.Validate(ctx, tx, booking.Request{
				User: in.Actor, RoomID: in.RoomID, Start: o.Start, End: o.End, Type: in.Type,
			})
			if err != nil {
				return fmt.Errorf("lifecycle: validazione: %w", err)
			}
			if !res.Valid() {
				s.log.WarnContext(ctx, "occorrenza della serie saltata: conflitto nato nel frattempo",
					"start", o.Start, "motivo", res.Messages())
				continue
			}
			sid := series.ID
			b, err := q.BxInsertSeriesBooking(ctx, tenantdb.BxInsertSeriesBookingParams{
				UserID:       int32(in.Actor.ID),
				RoomID:       rid,
				StartTime:    o.Start,
				EndTime:      o.End,
				Purpose:      emptyToNil(in.Purpose),
				Type:         tenantdb.EnumBookingsType(typ),
				Notes:        emptyToNil(in.Notes),
				Status:       tenantdb.EnumBookingsStatus(status),
				RecurrenceID: &sid,
				Now:          s.now(),
			})
			if err != nil {
				return err
			}
			created = append(created, b)
		}
		if len(created) > 0 && status == StatusPendingApproval && s.mailer != nil {
			first := int64(created[0].ID)
			if err := s.bestEffort(ctx, tx, "avviso agli admin", func(db pgx.Tx) error {
				return s.mailer.AdminsPending(ctx, db, []int64{first})
			}); err != nil {
				return err
			}
		}
		out = SeriesResult{Series: series, Created: created, Status: status}
		return nil
	})
	if err != nil {
		return SeriesResult{}, toBookingError(err)
	}
	return out, nil
}

// msgSeriesCancelled è il motivo dell'annullo delle occorrenze di una serie.
const msgSeriesCancelled = "Cancellazione serie ricorrente"

// CancelSeries annulla le occorrenze della serie che iniziano da adesso in
// poi (anche quelle già annullate contano) ed elimina la serie, in un'unica
// transazione (DELETE /recurrences/:id della 1.x). Le occorrenze passate
// restano, con recurrenceId azzerato dal vincolo. Nessuna mail; lo slot
// liberato promuove la lista d'attesa. Restituisce il numero di occorrenze
// future trovate (cancelledCount della 1.x). Permessi a carico del chiamante.
func (s *Service) CancelSeries(ctx context.Context, db TxBeginner, seriesID int32) (int, error) {
	count := 0
	reason := msgSeriesCancelled
	err := s.runSerializable(ctx, db, func(ctx context.Context, tx pgx.Tx) error {
		q := tenantdb.New(tx)
		sid := seriesID
		future, err := q.BxSeriesFutureBookings(ctx, tenantdb.BxSeriesFutureBookingsParams{
			RecurrenceID: &sid, Now: s.now(),
		})
		if err != nil {
			return err
		}
		for _, b := range future {
			if _, err := s.cancelLocked(ctx, tx, b, cancelOpts{reason: &reason, promote: true}); err != nil {
				return err
			}
		}
		if err := q.BxSeriesDelete(ctx, seriesID); err != nil {
			return err
		}
		count = len(future)
		return nil
	})
	return count, err
}

// ---------------------------------------------------------------------------
// Annullo in blocco (admin)
// ---------------------------------------------------------------------------

// BulkCancel annulla in un'unica transazione le prenotazioni indicate che
// sono ancora confermate (POST /bulk-cancel della 1.x: cancelMany sulle
// confermate), con la mail mail a ogni proprietario e la promozione della
// lista d'attesa. Restituisce quelle annullate.
func (s *Service) BulkCancel(ctx context.Context, db TxBeginner, ids []int64, reason string, mail booking.MailKind) ([]tenantdb.Booking, error) {
	opts := cancelOpts{reason: &reason, expectStatuses: []string{StatusConfirmed}, mail: mail, promote: true}
	var done []tenantdb.Booking
	err := s.runSerializable(ctx, db, func(ctx context.Context, tx pgx.Tx) error {
		done = done[:0]
		q := tenantdb.New(tx)
		for _, id := range ids {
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
