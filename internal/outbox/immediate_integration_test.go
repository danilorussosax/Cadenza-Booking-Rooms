package outbox_test

import (
	"context"
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/outbox"
)

func pgUUID(id uuid.UUID) pgtype.UUID { return pgtype.UUID{Bytes: id, Valid: true} }

func rowExists(t *testing.T, tn tenant, id uuid.UUID) bool {
	t.Helper()
	var n int
	if err := tn.pool.QueryRow(context.Background(), `SELECT count(*) FROM mail_outbox WHERE id = $1`, id).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n == 1
}

// TestIntegrazioneInvioImmediato: sendSecurityEmail della 1.x. Consegnata
// subito → nessuna riga; SMTP assente, guasto o riga già presa dal worker →
// la riga resta in coda com'era e il worker la spedisce una volta sola.
func TestIntegrazioneInvioImmediato(t *testing.T) {
	tn := newTenant(t)
	ctx := context.Background()
	clk := newClock()
	fs := &fakeSender{}
	imm := &outbox.Immediate{Sender: fs, Key: chiave1x(t), Timeout: time.Second, Now: clk.Now, Logger: quietLogger()}
	conn, err := tn.pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	nuova := func(to string) (uuid.UUID, time.Time) {
		at := clk.Now().Add(-time.Second)
		return insertRow(t, tn.pool, riga{To: to, Priority: 1, NextAttempt: at}), at
	}

	// Senza SMTP: resta in coda.
	id, at := nuova("mario@prova.test")
	if err := imm.DeliverNow(ctx, conn, pgUUID(id)); !errors.Is(err, outbox.ErrNotDelivered) {
		t.Fatalf("senza SMTP: %v", err)
	}
	if r := getRow(t, tn.pool, id); r.Status != "pending" || !r.NextAttemptAt.Equal(at) || r.Attempts != 0 {
		t.Errorf("senza SMTP la riga è cambiata: %+v", r)
	}
	exec(t, tn.pool, `DELETE FROM mail_outbox`)

	setSMTP(t, tn.pool, "smtp.prova.test", 587, "")

	// Invio riuscito: la mail parte con oggetto e mittente, la riga sparisce.
	id, _ = nuova("mario@prova.test")
	if err := imm.DeliverNow(ctx, conn, pgUUID(id)); err != nil {
		t.Fatalf("invio: %v", err)
	}
	if rowExists(t, tn, id) {
		t.Error("mail consegnata ma ancora in coda")
	}
	if s := fs.all(); len(s) != 1 || s[0].Msg.To != "mario@prova.test" || s[0].Msg.FromAddress != "segreteria@prova.test" {
		t.Errorf("invii: %+v", s)
	}

	// Invio fallito (errore temporaneo): la riga torna com'era, il worker la
	// spedisce al giro successivo.
	id, at = nuova("temp@prova.test")
	if err := imm.DeliverNow(ctx, conn, pgUUID(id)); !errors.Is(err, outbox.ErrNotDelivered) {
		t.Fatalf("invio fallito: %v", err)
	}
	if r := getRow(t, tn.pool, id); r.Status != "pending" || !r.NextAttemptAt.Equal(at) || r.Attempts != 0 || r.LastError != nil {
		t.Errorf("dopo il fallimento: %+v", r)
	}
	exec(t, tn.pool, `DELETE FROM mail_outbox`)

	// Riga già prelevata dal worker (lease nel futuro): non si tocca.
	id = insertRow(t, tn.pool, riga{To: "mario@prova.test", NextAttempt: clk.Now().Add(5 * time.Minute)})
	before := len(fs.all())
	if err := imm.DeliverNow(ctx, conn, pgUUID(id)); !errors.Is(err, outbox.ErrNotDelivered) {
		t.Fatalf("riga del worker: %v", err)
	}
	if len(fs.all()) != before {
		t.Error("spedita una riga già prelevata dal worker")
	}
	if r := getRow(t, tn.pool, id); !r.NextAttemptAt.Equal(clk.Now().Add(5 * time.Minute)) {
		t.Errorf("riga del worker modificata: %+v", r)
	}
}
