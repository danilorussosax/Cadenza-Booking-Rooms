package authapi

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/reqctx"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/testpg"
)

// stubImmediate registra le righe passate all'invio immediato.
type stubImmediate struct {
	ids []pgtype.UUID
	err error
}

func (s *stubImmediate) DeliverNow(_ context.Context, _ tenantdb.DBTX, id pgtype.UUID) error {
	s.ids = append(s.ids, id)
	return s.err
}

// TestIntegrazioneOutboxSenderImmediato: la riga è accodata come prima e
// poi passata all'invio immediato; un invio immediato fallito non è un
// errore (la mail resta in coda, { ok: true, queued: true } della 1.x), il
// 503 resta per la mail non accodabile.
func TestIntegrazioneOutboxSenderImmediato(t *testing.T) {
	pool := testpg.TenantDB(t)
	ctx := reqctx.WithTenantDB(context.Background(), pool)
	now := time.Now().UTC().Truncate(time.Millisecond)
	for _, stubErr := range []error{nil, errors.New("smtp giù")} {
		imm := &stubImmediate{err: stubErr}
		s := OutboxSender{Now: func() time.Time { return now }, Immediate: imm}
		if err := s.SendSecurityEmail(ctx, SecurityEmail{To: "mario@test.local", Subject: "Codice", HTML: "<p>123456</p>"}); err != nil {
			t.Fatalf("errore %v dell'invio immediato propagato: %v", stubErr, err)
		}
		if len(imm.ids) != 1 {
			t.Fatalf("invio immediato chiamato %d volte", len(imm.ids))
		}
		var kind string
		var prio int
		if err := pool.QueryRow(context.Background(), `SELECT kind, priority FROM mail_outbox WHERE id = $1`, imm.ids[0]).Scan(&kind, &prio); err != nil {
			t.Fatalf("riga passata all'invio immediato non trovata: %v", err)
		}
		if kind != "security" || prio != 0 {
			t.Errorf("riga %s/%d", kind, prio)
		}
	}
	// Senza database dell'istituto la mail non si accoda: errore (503).
	imm := &stubImmediate{}
	s := OutboxSender{Immediate: imm}
	if err := s.SendSecurityEmail(context.Background(), SecurityEmail{To: "mario@test.local", Subject: "x", HTML: "y"}); err == nil {
		t.Error("mail non accodata ma nessun errore")
	}
	if len(imm.ids) != 0 {
		t.Error("invio immediato senza riga")
	}
}
