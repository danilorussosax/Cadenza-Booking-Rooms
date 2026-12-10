// Package bookingadapter collega il generatore del Monte Ore
// (monteore.Bookings) al dominio delle prenotazioni della 2.0: la
// validazione di internal/booking/validate e il ciclo di vita di
// internal/booking/lifecycle (Book, Cancel, CancelMany con origine
// monte_ore), senza modificare quei pacchetti.
//
// lifecycle apre una propria transazione SERIALIZABLE per operazione; qui la
// apre come SAVEPOINT dentro la transazione del Monte Ore (savepointDB), così
// prenotazioni create e annullate restano atomiche con il piano: se
// l'approvazione fallisce dopo, il ROLLBACK le cancella tutte. I tentativi
// sugli errori di serializzazione li fa la transazione esterna: il Service
// del ciclo di vita interno non ritenta (un 40001 condanna comunque l'intera
// transazione).
//
// Differenze rispetto alla 1.x, dovute all'API di lifecycle:
//
//   - BookInput non ha ignoreBookingId: la seconda validazione dentro Book
//     non esclude la prenotazione già collegata allo slot. Il generatore la
//     annulla sempre prima di ricrearla (cancelExisting), quindi l'unico
//     caso diverso sarebbe uno slot collegato a una prenotazione ancora in
//     attesa di approvazione, che il percorso con calendario non produce;
//   - lo stato 'confirmed' esplicito della 1.x si ottiene passando come
//     attore il docente con ruolo admin (bookingStatus non chiede
//     approvazione agli admin); il proprietario resta il docente, con le sue
//     regole, e nessuna mail parte (SilenceOwner, SilenceAdmins);
//   - la lista d'attesa è promossa dentro la transazione invece che dopo il
//     commit, come in tutto lifecycle.
package bookingadapter

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/booking"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/booking/lifecycle"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/booking/waitlist"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/monteore"
)

// Config configura l'adattatore.
type Config struct {
	// Validator applica le regole delle prenotazioni. Obbligatorio.
	Validator booking.Validator
	// Waitlist promuove la lista d'attesa dopo un annullo; nil → default.
	Waitlist *waitlist.Promoter
	// Now è l'orologio (righe createdAt/cancelledAt); nil → time.Now.
	Now    func() time.Time
	Logger *slog.Logger
}

// Adapter implementa monteore.Bookings.
type Adapter struct {
	validator booking.Validator
	life      *lifecycle.Service
}

var _ monteore.Bookings = (*Adapter)(nil)

// New crea l'adattatore.
func New(cfg Config) (*Adapter, error) {
	if cfg.Validator == nil {
		return nil, errors.New("bookingadapter: Validator obbligatorio")
	}
	life, err := lifecycle.New(lifecycle.Config{
		Validator: cfg.Validator,
		Waitlist:  cfg.Waitlist,
		Now:       cfg.Now,
		Logger:    cfg.Logger,
		// Nessun nuovo tentativo dentro il savepoint: ritenta la transazione
		// del Monte Ore. Il valore zero vorrebbe dire DefaultRetry.
		Retry: lifecycle.RetryPolicy{MaxRetries: 0, BaseDelay: time.Nanosecond, MaxDelay: time.Nanosecond},
	})
	if err != nil {
		return nil, err
	}
	return &Adapter{validator: cfg.Validator, life: life}, nil
}

// savepointDB apre le "transazioni" di lifecycle come savepoint di tx.
type savepointDB struct{ tx pgx.Tx }

func (s savepointDB) BeginTx(ctx context.Context, _ pgx.TxOptions) (pgx.Tx, error) {
	return s.tx.Begin(ctx)
}

func request(r monteore.BookingRequest) booking.Request {
	return booking.Request{
		User: r.Owner, RoomID: r.RoomID, Start: r.Start, End: r.End, Type: r.Type,
		IgnoreBookingID: r.IgnoreBookingID,
		BypassQuotas:    r.Bypass.Quotas, BypassAdvance: r.Bypass.Advance,
		BypassPastDates: r.Bypass.PastDates, BypassDuration: r.Bypass.Duration,
	}
}

// Check implementa monteore.Bookings.
func (a *Adapter) Check(ctx context.Context, tx pgx.Tx, r monteore.BookingRequest) (booking.Result, error) {
	return a.validator.Validate(ctx, tx, request(r))
}

// Create implementa monteore.Bookings.
func (a *Adapter) Create(ctx context.Context, tx pgx.Tx, r monteore.BookingRequest) (int64, error) {
	owner := r.Owner
	actor := owner
	actor.Role = auth.RoleAdmin // solo per lo stato iniziale: confermata
	b, err := a.life.Book(ctx, savepointDB{tx}, lifecycle.BookInput{
		Actor: actor, Owner: &owner, RoomID: r.RoomID, Start: r.Start, End: r.End, Type: r.Type,
		Purpose: r.Purpose, Notes: r.Notes, Origin: lifecycle.OriginMonteOre,
		Bypass: lifecycle.Bypass{Quotas: r.Bypass.Quotas, Advance: r.Bypass.Advance,
			PastDates: r.Bypass.PastDates, Duration: r.Bypass.Duration},
		SilenceOwner: true, SilenceAdmins: true,
	})
	if err != nil {
		return 0, toMonteOre(err)
	}
	return int64(b.ID), nil
}

// Cancel implementa monteore.Bookings.
func (a *Adapter) Cancel(ctx context.Context, tx pgx.Tx, bookingID int64, reason string) error {
	_, err := a.life.Cancel(ctx, savepointDB{tx}, lifecycle.CancelInput{BookingID: bookingID, Reason: &reason})
	return toMonteOre(err)
}

// CancelMany implementa monteore.Bookings.
func (a *Adapter) CancelMany(ctx context.Context, tx pgx.Tx, ids []int64, reason string) (int, error) {
	done, err := a.life.CancelMany(ctx, savepointDB{tx}, lifecycle.CancelManyInput{
		BookingIDs: ids, Reason: &reason, NoPromote: true,
	})
	if err != nil {
		return 0, toMonteOre(err)
	}
	return len(done), nil
}

// toMonteOre rende un *lifecycle.Error come errore di dominio del Monte Ore
// (stesso stato, codice e messaggio); i guasti restano invariati, così la
// transazione esterna riconosce e ritenta i conflitti di serializzazione.
func toMonteOre(err error) error {
	var le *lifecycle.Error
	if err == nil || !errors.As(err, &le) || lifecycle.IsRetryable(err) {
		return err
	}
	return &monteore.Error{Status: le.Status, Code: le.Code, Message: le.Message}
}
