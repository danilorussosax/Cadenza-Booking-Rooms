package waitlist

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// TxBeginner apre transazioni con livello di isolamento esplicito
// (*pgxpool.Conn, *pgxpool.Pool, *pgx.Conn).
type TxBeginner interface {
	BeginTx(ctx context.Context, opts pgx.TxOptions) (pgx.Tx, error)
}

// Motivi di chiusura della 1.x.
const (
	ReasonManualCancel = "manual cancel"
	ReasonExpired      = "auto: claim window expired"
)

// Closed è l'esito di CloseEntry.
type Closed struct {
	// Entry è la voce chiusa (com'era prima della chiusura).
	Entry tenantdb.BookingWaitlist
	// Promoted è la voce avvisata al suo posto, se c'è.
	Promoted *Promoted
}

// CloseEntry è closeEntry di services/waitlistService.js: in una
// transazione SERIALIZABLE (ritentata come withSerializableRetry) blocca la
// voce, la annulla con il motivo, fa salire di un posto le voci aperte dopo
// di lei nella stessa aula e avvisa il prossimo in coda sullo stesso slot.
// Restituisce nil se la voce non c'è, è già chiusa o (expiredOnly) non è
// ancora scaduta.
//
// Differenza voluta: l'avviso al prossimo gira nella stessa transazione (la
// 1.x lo fa dopo il commit, in una transazione propria), come nel ciclo di
// vita delle prenotazioni.
func (p *Promoter) CloseEntry(ctx context.Context, db TxBeginner, id int64, reason string, expiredOnly bool) (*Closed, error) {
	if id <= 0 || id > maxInt32 {
		return nil, nil
	}
	var out *Closed
	err := runSerializable(ctx, db, func(ctx context.Context, tx pgx.Tx) error {
		out = nil
		q := tenantdb.New(tx)
		cur, err := q.WlApiByIDForUpdate(ctx, int32(id))
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if cur.CancelledAt != nil || cur.ClaimedAt != nil {
			return nil
		}
		now := p.now()
		if expiredOnly && (cur.ExpiresAt == nil || !cur.ExpiresAt.Before(now)) {
			return nil
		}
		ts := now.UTC().Truncate(time.Millisecond)
		if err := q.WlApiClose(ctx, tenantdb.WlApiCloseParams{Now: ts, Reason: reason, ID: cur.ID}); err != nil {
			return err
		}
		if err := q.WlApiShiftPositions(ctx, tenantdb.WlApiShiftPositionsParams{Now: ts, RoomID: cur.RoomId, Position: cur.Position}); err != nil {
			return err
		}
		promoted, err := p.NotifyNext(ctx, tx, Slot{RoomID: int64(cur.RoomId), Start: cur.StartTime, End: cur.EndTime})
		if err != nil {
			return err
		}
		out = &Closed{Entry: cur, Promoted: promoted}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// CleanupExpired è cleanupExpired della 1.x, per il job periodico del worker
// (ogni 5 minuti nella 1.x): chiude al più 50 voci avvisate e non riscattate
// entro la finestra, le più vecchie prima, e per ciascuna avvisa il
// successivo. Restituisce quante ne ha chiuse.
func (p *Promoter) CleanupExpired(ctx context.Context, db interface {
	TxBeginner
	tenantdb.DBTX
}) (int, error) {
	now := p.now()
	ids, err := tenantdb.New(db).WlApiExpiredOpen(ctx, now)
	if err != nil {
		return 0, fmt.Errorf("waitlist: voci scadute: %w", err)
	}
	n := 0
	for _, id := range ids {
		c, err := p.CloseEntry(ctx, db, int64(id), ReasonExpired, true)
		if err != nil {
			return n, err
		}
		if c != nil {
			n++
		}
	}
	return n, nil
}

// Politica dei retry di withSerializableRetry della 1.x (come
// lifecycle.DefaultRetry).
const (
	maxRetries = 10
	baseDelay  = 5 * time.Millisecond
	maxDelay   = 250 * time.Millisecond
	jitter     = 40 * time.Millisecond
)

// ErrContention: tentativi esauriti (TOO_MUCH_CONTENTION nella 1.x).
var ErrContention = errors.New("waitlist: troppe richieste concorrenti")

func runSerializable(ctx context.Context, db TxBeginner, fn func(ctx context.Context, tx pgx.Tx) error) error {
	for attempt := 0; ; attempt++ {
		err := runOnce(ctx, db, fn)
		if err == nil || !retryable(err) {
			return err
		}
		if attempt >= maxRetries {
			return fmt.Errorf("%w: %w", ErrContention, err)
		}
		d := min(baseDelay<<min(attempt, 20), maxDelay) + rand.N(jitter)
		t := time.NewTimer(d)
		select {
		case <-ctx.Done():
			t.Stop()
			return ctx.Err()
		case <-t.C:
		}
	}
}

func runOnce(ctx context.Context, db TxBeginner, fn func(ctx context.Context, tx pgx.Tx) error) error {
	tx, err := db.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.Serializable})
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

func retryable(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && (pg.Code == "40001" || pg.Code == "40P01")
}
