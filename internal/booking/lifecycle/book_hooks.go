package lifecycle

import (
	"context"
	"fmt"
	"math"

	"github.com/jackc/pgx/v5"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/booking"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// BookHooks sono le opzioni di book della 1.x che servono a chi collega la
// prenotazione a un'altra riga nella stessa transazione (riscatto della lista
// d'attesa): before, within e il rifiuto della validazione con stato, codice
// e messaggio propri.
type BookHooks struct {
	// Before gira per primo dentro la transazione (a ogni tentativo): può
	// bloccare righe e rifiutare l'operazione restituendo un errore, che
	// risale invariato.
	Before func(ctx context.Context, tx pgx.Tx) error
	// Within gira dopo l'INSERT, nella stessa transazione.
	Within func(ctx context.Context, tx pgx.Tx, b tenantdb.Booking) error
	// InvalidStatus è lo stato HTTP della validazione fallita (0 → 400).
	InvalidStatus int
	// InvalidCode è il codice se il validatore non ne dà uno ("" →
	// BOOKING_INVALID).
	InvalidCode string
	// InvalidMessage è il messaggio se il validatore non ne dà uno ("" →
	// "Prenotazione non valida").
	InvalidMessage string
}

// BookWithHooks è Book con i punti di collegamento before/within e la forma
// del rifiuto di book({ before, within, invalidStatus, invalidCode,
// invalidMessage }) della 1.x. Stesse garanzie di Book: SERIALIZABLE con
// retry, effetti (mail, avviso agli admin) nella stessa transazione.
func (s *Service) BookWithHooks(ctx context.Context, db TxBeginner, in BookInput, h BookHooks) (tenantdb.Booking, error) {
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
		if h.Before != nil {
			if err := h.Before(ctx, tx); err != nil {
				return err
			}
		}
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
			e := invalid(res, "Prenotazione non valida")
			if h.InvalidStatus != 0 {
				e.Status = h.InvalidStatus
			}
			if h.InvalidMessage != "" && (len(res.Messages()) == 0 || res.Messages()[0] == "") {
				e.Message = h.InvalidMessage
			}
			if h.InvalidCode != "" && !hasCode(res) {
				e.Code = h.InvalidCode
			}
			return e
		}
		rid, ok := int32ID(in.RoomID)
		if !ok || owner.ID <= 0 || owner.ID > math.MaxInt32 {
			return &Error{Status: 400, Code: string(apierror.CodeFKConstraint), Message: "Riferimento non valido (aula o utente inesistenti)"}
		}
		typ := in.Type
		if typ == "" {
			typ = booking.TypeStudioIndividuale
		}
		b, err := q.LifecycleInsertBooking(ctx, tenantdb.LifecycleInsertBookingParams{
			UserID:    int32(owner.ID),
			RoomID:    rid,
			StartTime: in.Start,
			EndTime:   in.End,
			Purpose:   emptyToNil(in.Purpose),
			Type:      tenantdb.EnumBookingsType(typ),
			Notes:     emptyToNil(in.Notes),
			Status:    tenantdb.EnumBookingsStatus(bookingStatus(room, in.Actor)),
			Origin:    origin,
			Now:       s.now(),
		})
		if err != nil {
			return err
		}
		if h.Within != nil {
			if err := h.Within(ctx, tx, b); err != nil {
				return err
			}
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

// hasCode dice se il validatore ha dato almeno un codice.
func hasCode(res booking.Result) bool {
	for _, c := range res.Codes() {
		if c != "" {
			return true
		}
	}
	return false
}
