// Package booking contiene i tipi e le interfacce comuni del dominio delle
// prenotazioni della 2.0. Le implementazioni stanno in sottopacchetti:
//
//   - booking/validate: regole della 1.x (services/bookingValidator.js,
//     bookingRules.js, bookingPolicy.js) e alternative in caso di conflitto
//     (services/bookingSuggestions.js);
//   - booking/lifecycle: creazione, annullo, approvazione in transazione
//     SERIALIZABLE con retry (services/bookingLifecycle.js);
//   - mail: righe di mail_outbox per le notifiche (services/emailService.js).
//
// Le interfacce lasciano che i pezzi si sviluppino e si testino separatamente;
// tutte lavorano sulla connessione o transazione passata (tenantdb.DBTX), mai
// su un pool proprio, così stanno nella stessa transazione del chiamante.
package booking

import (
	"context"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// Tipi di prenotazione ammessi dalla 1.x (enum_bookings_type).
const (
	TypeStudioIndividuale = "studio_individuale"
	TypeLezione           = "lezione"
	TypeProva             = "prova"
	TypeConcerto          = "concerto"
	TypeAltro             = "altro"
)

// Request sono i parametri di validateBooking della 1.x.
type Request struct {
	// User è il proprietario della prenotazione (non l'admin che agisce per
	// suo conto): regole, quote e conflitti logici sono i suoi.
	User   auth.User
	RoomID int64
	Start  time.Time
	End    time.Time
	// Type è uno dei Type*; "" = non indicato (null nella 1.x).
	Type string
	// IgnoreBookingID esclude una prenotazione dai conflitti (modifica di una
	// prenotazione esistente).
	IgnoreBookingID *int64

	BypassQuotas    bool
	BypassAdvance   bool
	BypassPastDates bool
	BypassDuration  bool
}

// Issue è un motivo di rifiuto: messaggio in italiano come nella 1.x e codice
// stabile ("" = null nella 1.x).
type Issue struct {
	Message string
	Code    string
}

// Result è l'esito della validazione (buildResult della 1.x).
type Result struct {
	Issues []Issue
}

// Valid è vero se non ci sono motivi di rifiuto.
func (r Result) Valid() bool { return len(r.Issues) == 0 }

// Messages restituisce i messaggi nell'ordine (campo errors/issues della 1.x).
func (r Result) Messages() []string {
	out := make([]string, len(r.Issues))
	for i, is := range r.Issues {
		out[i] = is.Message
	}
	return out
}

// Codes restituisce i codici nell'ordine ("" dove la 1.x ha null).
func (r Result) Codes() []string {
	out := make([]string, len(r.Issues))
	for i, is := range r.Issues {
		out[i] = is.Code
	}
	return out
}

// Validator applica le regole della 1.x a una richiesta. db è la connessione
// o la transazione del chiamante; un errore restituito è un guasto, non un
// rifiuto (i rifiuti stanno in Result).
type Validator interface {
	Validate(ctx context.Context, db tenantdb.DBTX, req Request) (Result, error)
}

// Suggestion è una fascia alternativa proposta dopo un conflitto
// (findAlternatives della 1.x): stessa aula spostata o aula simile.
type Suggestion struct {
	RoomID int64
	Start  time.Time
	End    time.Time
	Reason string // es. "same_room_shifted_30_after"
}

// Suggester propone alternative a una richiesta in conflitto. È best-effort:
// il chiamante applica un tempo massimo (200 ms nella 1.x) e in caso di
// errore o timeout risponde con una lista vuota.
type Suggester interface {
	Alternatives(ctx context.Context, db tenantdb.DBTX, req Request) ([]Suggestion, error)
}

// MailKind è il tipo di notifica di prenotazione (kind di sendBookingEmail).
type MailKind string

// Notifiche di prenotazione della 1.x.
const (
	MailConfirmation      MailKind = "confirmation"
	MailCancellation      MailKind = "cancellation"
	MailBookingApproved   MailKind = "booking_approved"
	MailBookingRejected   MailKind = "booking_rejected"
	MailGhostCancellation MailKind = "ghost_cancellation"
)

// Mailer accoda le notifiche in mail_outbox nella stessa transazione del
// dominio (outbox: se la transazione fallisce, nessuna mail parte). Rispetta
// le preferenze dell'utente come sendBookingEmail della 1.x: se l'utente le ha
// disattivate non scrive nulla e non è un errore.
type Mailer interface {
	// BookingEmail notifica il proprietario della prenotazione.
	BookingEmail(ctx context.Context, db tenantdb.DBTX, bookingID int64, kind MailKind) error
	// AdminsPending avvisa gli admin che una o più prenotazioni (una serie
	// conta come una sola notifica) attendono approvazione.
	AdminsPending(ctx context.Context, db tenantdb.DBTX, bookingIDs []int64) error
}
