package mail

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// KindReminder è il promemoria un'ora prima della prenotazione (job
// "reminder" del worker).
const KindReminder = "reminder"

// Reminder implementa lifecycle.ReminderSender (internal/booking/lifecycle,
// non importabile da qui per il ciclo con waitlist) come tick() di
// services/reminderScheduler.js → sendBookingEmail({ user, booking, kind:
// 'reminder' }): stessa riga di mail_outbox delle altre notifiche di
// prenotazione (priorità 5, chiave "booking:<id>:reminder", filtri bounce e
// throttle), ma con l'utente intero come lo carica lo scheduler della 1.x,
// quindi {{user.matricola}} è valorizzata. Nessuna mail (e nessun errore) se
// la prenotazione o il proprietario non ci sono, se l'utente ha disattivato
// le email o i promemoria.
func (m *Mailer) Reminder(ctx context.Context, db tenantdb.DBTX, bookingID int64) error {
	q := tenantdb.New(db)
	b, found, err := loadBooking(ctx, q, bookingID)
	if err != nil || !found {
		return err
	}
	if b.UserID == nil || b.UserEmail == nil || *b.UserEmail == "" || isFalse(b.UserEmailNotifications) {
		return nil
	}
	u, err := q.MailReminderUser(ctx, *b.UserID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("mail: lettura dell'utente %d: %w", *b.UserID, err)
	}
	if isFalse(u.NotifyOnReminder) {
		return nil
	}
	user := Recipient{
		FirstName: deref(b.UserFirstName), LastName: deref(b.UserLastName),
		Email: *b.UserEmail, Matricola: deref(u.Matricola),
	}
	return m.send(ctx, q, KindReminder, user, user, b, nil, "")
}
