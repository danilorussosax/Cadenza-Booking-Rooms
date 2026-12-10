package loan

import (
	"context"
	"encoding/json"
	"errors"
	"math/rand/v2"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
)

// RetryPolicy regola i tentativi delle transazioni SERIALIZABLE.
type RetryPolicy struct {
	// MaxRetries è il numero di nuovi tentativi dopo il primo.
	MaxRetries int
	// BaseDelay raddoppia a ogni tentativo fino a MaxDelay.
	BaseDelay, MaxDelay time.Duration
	// Jitter è il ritardo casuale aggiunto (0..Jitter).
	Jitter time.Duration
}

// DefaultRetry è withSerializableRetry della 1.x: 10 retry, backoff
// esponenziale da 5 ms con tetto a 250 ms più 0–40 ms di jitter.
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

// IsRetryable dice se err è un fallimento di serializzazione o un deadlock:
// la transazione è già annullata e basta ritentarla.
func IsRetryable(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && (pg.Code == "40001" || pg.Code == "40P01")
}

// runSerializable esegue fn in una transazione SERIALIZABLE e la ritenta
// sugli errori di serializzazione (anche del COMMIT). Esauriti i tentativi:
// 409 TOO_MUCH_CONTENTION, come la 1.x.
func (s *Service) runSerializable(ctx context.Context, db TxBeginner, fn func(ctx context.Context, tx pgx.Tx) error) error {
	for attempt := 0; ; attempt++ {
		err := runOnce(ctx, db, pgx.TxOptions{IsoLevel: pgx.Serializable}, fn)
		if err == nil || !IsRetryable(err) {
			return err
		}
		if attempt >= s.retry.MaxRetries {
			return apierror.New(apierror.CodeTooMuchContention,
				"Troppe richieste concorrenti su questa risorsa, riprova fra qualche istante",
				apierror.WithStatus(http.StatusConflict), apierror.WithCause(err))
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

// runTx esegue fn in una transazione READ COMMITTED (le transizioni sono
// UPDATE condizionati: la riga bloccata serializza le richieste).
func (s *Service) runTx(ctx context.Context, db TxBeginner, fn func(ctx context.Context, tx pgx.Tx) error) error {
	return runOnce(ctx, db, pgx.TxOptions{}, fn)
}

func runOnce(ctx context.Context, db TxBeginner, opts pgx.TxOptions, fn func(ctx context.Context, tx pgx.Tx) error) error {
	tx, err := db.BeginTx(ctx, opts)
	if err != nil {
		return err
	}
	committed := false
	defer func() {
		if !committed {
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

// jsonNumbers restituisce i numeri di una lista JSON (nil se raw non è una
// lista).
func jsonNumbers(raw []byte) []float64 {
	var items []json.RawMessage
	if json.Unmarshal(raw, &items) != nil {
		return nil
	}
	out := make([]float64, 0, len(items))
	for _, it := range items {
		var f float64
		if len(it) > 0 && (it[0] == '-' || (it[0] >= '0' && it[0] <= '9')) && json.Unmarshal(it, &f) == nil {
			out = append(out, f)
		}
	}
	return out
}
