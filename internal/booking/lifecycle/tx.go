package lifecycle

import (
	"context"
	"errors"
	"math/rand/v2"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
)

// TxBeginner apre transazioni con livello di isolamento esplicito. Lo
// soddisfano *pgxpool.Conn (la connessione del tenant messa nel contesto
// della richiesta da httpx), *pgxpool.Pool e *pgx.Conn.
type TxBeginner interface {
	BeginTx(ctx context.Context, opts pgx.TxOptions) (pgx.Tx, error)
}

// SQLSTATE che PostgreSQL raccomanda di ritentare (lib/serializableTx.js).
const (
	sqlstateSerialization = "40001" // serialization_failure
	sqlstateDeadlock      = "40P01" // deadlock_detected
)

// SQLSTATE dei vincoli mappati sui codici della 1.x (toBookingError).
const (
	sqlstateUnique     = "23505"
	sqlstateExclusion  = "23P01"
	sqlstateForeignKey = "23503"
)

// IsRetryable dice se err (anche avvolto) è un fallimento di serializzazione
// o un deadlock: la transazione è già stata annullata e basta ritentarla.
func IsRetryable(err error) bool {
	var pg *pgconn.PgError
	if !errors.As(err, &pg) {
		return false
	}
	return pg.Code == sqlstateSerialization || pg.Code == sqlstateDeadlock
}

func isExclusionViolation(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == sqlstateExclusion
}

// RetryPolicy regola i tentativi delle transazioni SERIALIZABLE.
type RetryPolicy struct {
	// MaxRetries è il numero di nuovi tentativi dopo il primo.
	MaxRetries int
	// BaseDelay raddoppia a ogni tentativo fino a MaxDelay.
	BaseDelay time.Duration
	MaxDelay  time.Duration
	// Jitter è il ritardo casuale aggiunto (0..Jitter) contro le ondate
	// sincronizzate di retry.
	Jitter time.Duration
}

// DefaultRetry è la politica di withSerializableRetry della 1.x: 10 retry,
// backoff esponenziale da 5 ms con tetto a 250 ms più 0–40 ms di jitter
// (circa 2 s di attesa nel caso peggiore).
var DefaultRetry = RetryPolicy{MaxRetries: 10, BaseDelay: 5 * time.Millisecond, MaxDelay: 250 * time.Millisecond, Jitter: 40 * time.Millisecond}

func (p RetryPolicy) delay(attempt int) time.Duration {
	d := p.BaseDelay << min(attempt, 20)
	if d > p.MaxDelay || d <= 0 {
		d = p.MaxDelay
	}
	if p.Jitter > 0 {
		d += rand.N(p.Jitter)
	}
	return d
}

// msgContention è il messaggio della 1.x quando i retry si esauriscono.
const msgContention = "Troppe richieste concorrenti su questa risorsa, riprova fra qualche istante"

// runSerializable esegue fn in una transazione SERIALIZABLE e la ritenta
// sugli errori di serializzazione e di deadlock, anche quelli del COMMIT.
// fn deve ricalcolare da capo il proprio risultato a ogni tentativo. Esauriti
// i tentativi restituisce 409 TOO_MUCH_CONTENTION, come la 1.x.
//
// Una violazione del vincolo EXCLUDE viene ritentata una volta sola: quando
// due transazioni inseriscono insieme lo stesso slot, PostgreSQL fa
// aspettare la seconda sull'indice del vincolo e, al commit della prima, le
// dà 23P01 invece di 40001 (la sua istantanea non vedeva la riga). Ritentata
// con un'istantanea nuova, la validazione vede la prenotazione vincente e
// risponde con il suo conflitto (400 BOOKING_CONFLICT con issues), come fa
// la 1.x quando le richieste arrivano in serie. Se il vincolo scatta di
// nuovo, il conflitto è reale e diventa 409 BOOKING_CONFLICT.
func (s *Service) runSerializable(ctx context.Context, db TxBeginner, fn func(ctx context.Context, tx pgx.Tx) error) error {
	exclusionRetried := false
	for attempt := 0; ; attempt++ {
		err := runOnce(ctx, db, fn)
		if err != nil && !exclusionRetried && isExclusionViolation(err) {
			exclusionRetried = true
			attempt--
			continue
		}
		if err == nil || !IsRetryable(err) {
			return err
		}
		if attempt >= s.retry.MaxRetries {
			return &Error{Status: 409, Code: string(apierror.CodeTooMuchContention), Message: msgContention, Cause: err}
		}
		t := time.NewTimer(s.retry.delay(attempt))
		select {
		case <-ctx.Done():
			t.Stop()
			return ctx.Err()
		case <-t.C:
		}
	}
}

// runOnce è un singolo tentativo: BEGIN, fn, COMMIT; ROLLBACK su qualunque
// errore o panic.
func runOnce(ctx context.Context, db TxBeginner, fn func(ctx context.Context, tx pgx.Tx) error) error {
	tx, err := db.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.Serializable})
	if err != nil {
		return err
	}
	committed := false
	defer func() {
		if !committed {
			// Anche se ctx è scaduto il ROLLBACK deve partire: la connessione
			// torna al pool e non può restare a metà transazione.
			_ = tx.Rollback(context.WithoutCancel(ctx))
		}
	}()
	if err := fn(ctx, tx); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	committed = true
	return nil
}

// bestEffort esegue un effetto collaterale (mail in outbox, promozione della
// lista d'attesa) in un SAVEPOINT della transazione: se fallisce per un
// motivo qualunque l'effetto si annulla e l'operazione principale prosegue,
// come gli effetti best-effort della 1.x. Gli errori di serializzazione e la
// cancellazione del contesto invece risalgono, perché l'intera transazione va
// ritentata o abbandonata.
func (s *Service) bestEffort(ctx context.Context, tx pgx.Tx, what string, fn func(db pgx.Tx) error) error {
	sp, err := tx.Begin(ctx)
	if err != nil {
		return err
	}
	if err := fn(sp); err != nil {
		_ = sp.Rollback(context.WithoutCancel(ctx))
		if IsRetryable(err) || ctx.Err() != nil {
			return err
		}
		s.log.WarnContext(ctx, "effetto della prenotazione non riuscito", "effetto", what, "err", err)
		return nil
	}
	return sp.Commit(ctx)
}

// toBookingError traduce gli errori dei vincoli del database negli stessi
// codici della 1.x (toBookingError di bookingLifecycle.js). Gli altri errori
// restano invariati.
func toBookingError(err error) error {
	if err == nil {
		return nil
	}
	var le *Error
	if errors.As(err, &le) {
		return err
	}
	var pg *pgconn.PgError
	if !errors.As(err, &pg) {
		return err
	}
	switch pg.Code {
	case sqlstateUnique:
		return &Error{Status: 409, Code: string(apierror.CodeBookingConflict), Message: "Conflitto: prenotazione già esistente", Cause: err}
	case sqlstateExclusion:
		return &Error{Status: 409, Code: string(apierror.CodeBookingConflict), Message: "Aula già occupata in questa fascia oraria", Cause: err}
	case sqlstateForeignKey:
		return &Error{Status: 400, Code: string(apierror.CodeFKConstraint), Message: "Riferimento non valido (aula o utente inesistenti)", Cause: err}
	}
	return err
}
