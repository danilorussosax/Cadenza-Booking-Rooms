package lifecycle

// Lavoro dei job pianificati sulle prenotazioni (reminderScheduler della
// 1.x): annullo automatico dei check-in mancati e promemoria. Il worker li
// chiama a ogni giro per ciascun istituto; qui c'è solo la logica, senza
// pianificazione né elezione del leader.

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/booking"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/booking/checkin"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// GhostReason è il motivo dell'annullo automatico di un check-in mancato.
const GhostReason = "auto: ghost booking"

// SweepGhostsInput configura SweepGhosts.
type SweepGhostsInput struct {
	Thresholds checkin.Thresholds
	// MailEnabled: la posta dell'istituto è attiva (emailEnabled della
	// 1.x); solo allora parte la mail ghost_cancellation.
	MailEnabled bool
}

// SweepGhosts annulla le prenotazioni "fantasma" (tickGhostCancel della
// 1.x): confermate, senza check-in, con la finestra chiusa e in un'aula che
// richiede il check-in. Ognuna è annullata nella propria transazione con
// autoCancelledAt e il motivo GhostReason, la mail ghost_cancellation (se la
// posta è attiva e il proprietario esiste) e la promozione della lista
// d'attesa. Restituisce quante ne ha annullate; un errore su una
// prenotazione non ferma le altre e viene restituito alla fine.
func (s *Service) SweepGhosts(ctx context.Context, db interface {
	TxBeginner
	tenantdb.DBTX
}, in SweepGhostsInput) (int, error) {
	now := s.now()
	rows, err := tenantdb.New(db).BxGhostCandidates(ctx, in.Thresholds.GhostCutoff(now))
	if err != nil {
		return 0, err
	}
	n := 0
	var firstErr error
	for _, r := range rows {
		if !in.Thresholds.IsGhost(checkin.Booking{
			Status: StatusConfirmed, Start: r.StartTime,
			RoomRequire: r.RequireCheckIn, BuildingDefault: r.BuildingCheckInDefault,
		}, now) {
			continue
		}
		reason := GhostReason
		at := s.now()
		var kind booking.MailKind
		if in.MailEnabled && r.HasUser {
			kind = booking.MailGhostCancellation
		}
		res, err := s.Cancel(ctx, db, CancelInput{
			BookingID:       int64(r.ID),
			Reason:          &reason,
			AutoCancelledAt: &at,
			Mail:            kind,
		})
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		if res.Cancelled {
			n++
		}
	}
	return n, firstErr
}

// Finestra del promemoria (WINDOW_AFTER_MS e WINDOW_BEFORE_MS della 1.x):
// le prenotazioni che iniziano fra 55 e 65 minuti.
const (
	reminderFrom = 55 * time.Minute
	reminderTo   = 65 * time.Minute
)

// ReminderSender accoda la mail "reminder" della prenotazione nella
// transazione ricevuta (sendBookingEmail con kind 'reminder').
type ReminderSender interface {
	Reminder(ctx context.Context, db tenantdb.DBTX, bookingID int64) error
}

// SendReminders manda i promemoria delle prenotazioni confermate che
// iniziano fra 55 e 65 minuti e non l'hanno ancora ricevuto (tick della
// 1.x). Chi non ha un utente, ha le email disattivate o non vuole i
// promemoria viene solo marcato (reminderSentAt), così non è riconsiderato.
// Mail e marcatura stanno nella stessa transazione: un promemoria non parte
// due volte e non va perso. Il chiamante salta il giro se la posta
// dell'istituto è spenta, come la 1.x.
func (s *Service) SendReminders(ctx context.Context, db interface {
	TxBeginner
	tenantdb.DBTX
}, sender ReminderSender) (int, error) {
	if sender == nil {
		return 0, errors.New("lifecycle: SendReminders senza ReminderSender")
	}
	now := s.now()
	due, err := tenantdb.New(db).BxRemindersDue(ctx, tenantdb.BxRemindersDueParams{
		FromTime: now.Add(reminderFrom), ToTime: now.Add(reminderTo),
	})
	if err != nil {
		return 0, err
	}
	sent := 0
	for _, d := range due {
		skip := !d.HasUser || isFalse(d.EmailNotifications) || isFalse(d.NotifyOnReminder)
		err := runOnce(ctx, db, func(ctx context.Context, tx pgx.Tx) error {
			if !skip {
				if err := sender.Reminder(ctx, tx, int64(d.ID)); err != nil {
					return err
				}
			}
			at := s.now()
			return tenantdb.New(tx).BxMarkReminderSent(ctx, tenantdb.BxMarkReminderSentParams{At: &at, ID: d.ID})
		})
		if err != nil {
			return sent, err
		}
		if !skip {
			sent++
		}
	}
	return sent, nil
}

func isFalse(p *bool) bool { return p != nil && !*p }
