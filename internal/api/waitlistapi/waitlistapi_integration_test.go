package waitlistapi_test

import (
	"context"
	"net/http"
	"sync"
	"testing"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/bookingjson/bjtest"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit/confronto"
)

// TestIntegrazioneRiscattoConcorrente: richieste di riscatto parallele della
// stessa voce creano una sola prenotazione; le altre ricevono 409.
func TestIntegrazioneRiscattoConcorrente(t *testing.T) {
	g := bjtest.NewEnv(t, register, bjtest.Seed())
	g.JSON(t, "POST", "/api/bookings/waitlist", "studente", slot(1, 14, 15), http.StatusCreated)
	g.JSON(t, "POST", "/api/bookings/waitlist", "docente2", slot(1, 14, 15), http.StatusCreated)
	g.JSON(t, "DELETE", "/api/bookings/1", "docente", nil, http.StatusOK)

	const n = 12
	statuses := make([]int, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() {
			statuses[i] = g.Do(t, "POST", "/api/bookings/waitlist/1/claim", "studente", nil).Status
		})
	}
	wg.Wait()
	created := 0
	for _, s := range statuses {
		switch s {
		case http.StatusCreated:
			created++
		case http.StatusConflict:
		default:
			t.Errorf("stato inatteso %d", s)
		}
	}
	if created != 1 {
		t.Fatalf("%d riscatti riusciti su %d, atteso 1 (%v)", created, n, statuses)
	}
	var bookings, claimed, pos int
	ctx := context.Background()
	if err := g.Pool.QueryRow(ctx, `SELECT count(*) FROM bookings WHERE "userId" = 2 AND status = 'confirmed'`).Scan(&bookings); err != nil {
		t.Fatal(err)
	}
	if err := g.Pool.QueryRow(ctx, `SELECT count(*) FROM booking_waitlist WHERE "claimedAt" IS NOT NULL`).Scan(&claimed); err != nil {
		t.Fatal(err)
	}
	if err := g.Pool.QueryRow(ctx, `SELECT position FROM booking_waitlist WHERE id = 2`).Scan(&pos); err != nil {
		t.Fatal(err)
	}
	if bookings != 1 || claimed != 1 || pos != 0 {
		t.Fatalf("prenotazioni %d, voci riscattate %d, posizione del secondo %d; attesi 1, 1, 0", bookings, claimed, pos)
	}
}

// TestIntegrazioneScadenzaListaAttesa: il job del worker (CleanupExpired)
// chiude la voce scaduta e avvisa il successivo con la mail.
func TestIntegrazioneScadenzaListaAttesa(t *testing.T) {
	g := bjtest.NewEnv(t, register, bjtest.Seed())
	g.JSON(t, "POST", "/api/bookings/waitlist", "studente", slot(1, 14, 15), http.StatusCreated)
	g.JSON(t, "POST", "/api/bookings/waitlist", "docente2", slot(1, 14, 15), http.StatusCreated)
	g.JSON(t, "DELETE", "/api/bookings/1", "docente", nil, http.StatusOK)
	bjtest.Exec(t, `UPDATE booking_waitlist SET "expiresAt" = now() - interval '1 minute' WHERE id = 1`, g.Pool)

	ctx := context.Background()
	conn, err := g.Pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	n, err := g.Waitlist.CleanupExpired(ctx, conn)
	if err != nil || n != 1 {
		t.Fatalf("CleanupExpired: %d, %v; atteso 1", n, err)
	}
	var reason string
	var notified bool
	if err := g.Pool.QueryRow(ctx, `SELECT "cancelReason" FROM booking_waitlist WHERE id = 1`).Scan(&reason); err != nil {
		t.Fatal(err)
	}
	if err := g.Pool.QueryRow(ctx, `SELECT "notifiedAt" IS NOT NULL FROM booking_waitlist WHERE id = 2`).Scan(&notified); err != nil {
		t.Fatal(err)
	}
	if reason != "auto: claim window expired" || !notified {
		t.Fatalf("motivo %q, successivo avvisato %v", reason, notified)
	}
	var mails int
	if err := g.Pool.QueryRow(ctx, `SELECT count(*) FROM mail_outbox WHERE kind = 'claim_waitlist' AND "to" = $1`,
		confronto.Users["docente2"].Email).Scan(&mails); err != nil {
		t.Fatal(err)
	}
	if mails != 1 {
		t.Fatalf("%d mail al successivo, attesa 1", mails)
	}
	// Un secondo giro non trova nulla.
	if n, err := g.Waitlist.CleanupExpired(ctx, conn); err != nil || n != 0 {
		t.Fatalf("secondo giro: %d, %v", n, err)
	}
}

// TestIntegrazioneListaAttesaPostaSpenta: con la posta spenta nessuna mail
// di avviso (emailEnabled() della 1.x), ma la voce è avvisata lo stesso.
func TestIntegrazioneListaAttesaPostaSpenta(t *testing.T) {
	g := bjtest.NewEnv(t, register, bjtest.Seed(), `UPDATE mail_settings SET "isEnabled" = false`)
	g.JSON(t, "POST", "/api/bookings/waitlist", "studente", slot(1, 14, 15), http.StatusCreated)
	g.JSON(t, "DELETE", "/api/bookings/1", "docente", nil, http.StatusOK)
	var mails int
	var notified bool
	ctx := context.Background()
	if err := g.Pool.QueryRow(ctx, `SELECT count(*) FROM mail_outbox WHERE kind = 'claim_waitlist'`).Scan(&mails); err != nil {
		t.Fatal(err)
	}
	if err := g.Pool.QueryRow(ctx, `SELECT "notifiedAt" IS NOT NULL FROM booking_waitlist WHERE id = 1`).Scan(&notified); err != nil {
		t.Fatal(err)
	}
	if mails != 0 || !notified {
		t.Fatalf("mail %d, avvisata %v; attese 0, true", mails, notified)
	}
}
