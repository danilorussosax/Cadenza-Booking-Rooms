package lifecycle_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/booking"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/booking/lifecycle"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/booking/lifecycle/lifecycletest"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/booking/waitlist"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/testpg"
)

type env struct {
	pool      *pgxpool.Pool
	svc       *lifecycle.Service
	validator *lifecycletest.Validator
	mailer    *lifecycletest.Mailer
	notifier  *lifecycletest.Notifier
}

func newEnv(t *testing.T, v *lifecycletest.Validator, retry lifecycle.RetryPolicy) *env {
	t.Helper()
	pool := testpg.TenantDB(t)
	if _, err := pool.Exec(context.Background(), lifecycletest.Seed); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if v == nil {
		v = &lifecycletest.Validator{CheckConflicts: true}
	}
	e := &env{pool: pool, validator: v, mailer: &lifecycletest.Mailer{}, notifier: &lifecycletest.Notifier{}}
	svc, err := lifecycle.New(lifecycle.Config{
		Validator: v,
		Mailer:    e.mailer,
		Waitlist:  waitlist.New(waitlist.Config{Notifier: e.notifier}),
		Retry:     retry,
	})
	if err != nil {
		t.Fatal(err)
	}
	e.svc = svc
	return e
}

func user(role string) auth.User { return lifecycletest.Users[role] }

// slot è una fascia di un'ora fra days giorni alle hour (UTC).
func slot(days, hour int) (time.Time, time.Time) {
	d := time.Now().UTC().AddDate(0, 0, days)
	start := time.Date(d.Year(), d.Month(), d.Day(), hour, 0, 0, 0, time.UTC)
	return start, start.Add(time.Hour)
}

func (e *env) book(t *testing.T, role string, room int64, start, end time.Time) tenantdb.Booking {
	t.Helper()
	b, err := e.svc.Book(context.Background(), e.pool, lifecycle.BookInput{Actor: user(role), RoomID: room, Start: start, End: end})
	if err != nil {
		t.Fatalf("Book: %v", err)
	}
	return b
}

func (e *env) count(t *testing.T, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := e.pool.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func (e *env) outbox(t *testing.T, kind string) int {
	return e.count(t, `SELECT count(*) FROM mail_outbox WHERE kind = $1`, kind)
}

func lifecycleErr(t *testing.T, err error) *lifecycle.Error {
	t.Helper()
	var le *lifecycle.Error
	if !errors.As(err, &le) {
		t.Fatalf("atteso *lifecycle.Error, ottenuto %T: %v", err, err)
	}
	return le
}

func serializationFailure() error { return &pgconn.PgError{Code: "40001", Message: "iniettato"} }

// ---------------------------------------------------------------------------
// Concorrenza
// ---------------------------------------------------------------------------

// concurrentBook lancia n Book sullo stesso slot e restituisce le riuscite e
// gli errori.
func concurrentBook(t *testing.T, e *env, n int, room int64, start, end time.Time) (ok int, errs []error) {
	t.Helper()
	roles := []string{auth.RoleStudente, auth.RoleDocente, auth.RoleAdmin}
	var mu sync.Mutex
	var wg sync.WaitGroup
	gate := make(chan struct{})
	for i := range n {
		wg.Go(func() {
			<-gate
			_, err := e.svc.Book(context.Background(), e.pool, lifecycle.BookInput{
				Actor: user(roles[i%len(roles)]), RoomID: room, Start: start, End: end, Type: booking.TypeProva,
			})
			mu.Lock()
			defer mu.Unlock()
			if err == nil {
				ok++
			} else {
				errs = append(errs, err)
			}
		})
	}
	close(gate)
	wg.Wait()
	return ok, errs
}

func TestIntegrazioneConcorrenzaValidator(t *testing.T) {
	e := newEnv(t, &lifecycletest.Validator{CheckConflicts: true}, lifecycle.RetryPolicy{})
	start, end := slot(27, 9)
	const n = 16
	ok, errs := concurrentBook(t, e, n, 2, start, end)
	if ok != 1 {
		t.Fatalf("riuscite %d, attesa 1 (errori: %v)", ok, errs)
	}
	for _, err := range errs {
		le := lifecycleErr(t, err)
		if le.Status != 400 || le.Code != "BOOKING_CONFLICT" || le.Message != lifecycletest.MsgConflict {
			t.Errorf("perdente: %d %s %q, atteso 400 BOOKING_CONFLICT dal validatore", le.Status, le.Code, le.Message)
		}
	}
	if got := e.count(t, `SELECT count(*) FROM bookings WHERE "roomId" = 2`); got != 1 {
		t.Fatalf("prenotazioni nel DB: %d", got)
	}
	// Una sola conferma in outbox: i tentativi annullati non lasciano righe.
	if got := e.outbox(t, "confirmation"); got != 1 {
		t.Fatalf("mail di conferma: %d, attesa 1", got)
	}
}

func TestIntegrazioneConcorrenzaVincoloExclude(t *testing.T) {
	// Validatore che non controlla i conflitti: resta solo il vincolo EXCLUDE.
	e := newEnv(t, &lifecycletest.Validator{CheckConflicts: false}, lifecycle.RetryPolicy{})
	start, end := slot(27, 9)
	const n = 16
	ok, errs := concurrentBook(t, e, n, 2, start, end)
	if ok != 1 {
		t.Fatalf("riuscite %d, attesa 1 (errori: %v)", ok, errs)
	}
	for _, err := range errs {
		le := lifecycleErr(t, err)
		if le.Status != 409 || le.Code != "BOOKING_CONFLICT" || le.Message != "Aula già occupata in questa fascia oraria" {
			t.Errorf("perdente: %d %s %q, atteso 409 BOOKING_CONFLICT dal vincolo", le.Status, le.Code, le.Message)
		}
	}
	if got := e.outbox(t, "confirmation"); got != 1 {
		t.Fatalf("mail di conferma: %d, attesa 1", got)
	}
	// Sovrapposizione parziale: anche questa la ferma il vincolo.
	_, err := e.svc.Book(context.Background(), e.pool, lifecycle.BookInput{
		Actor: user(auth.RoleStudente), RoomID: 2, Start: start.Add(30 * time.Minute), End: end.Add(30 * time.Minute),
	})
	if le := lifecycleErr(t, err); le.Status != 409 || le.Code != "BOOKING_CONFLICT" {
		t.Fatalf("sovrapposizione parziale: %v", err)
	}
}

// ---------------------------------------------------------------------------
// Retry
// ---------------------------------------------------------------------------

func TestIntegrazioneRetrySerializzazione(t *testing.T) {
	v := &lifecycletest.Validator{CheckConflicts: true, Hook: func(call int, _ booking.Request) ([]booking.Issue, error) {
		if call <= 2 {
			return nil, fmt.Errorf("validatore: %w", serializationFailure())
		}
		return nil, nil
	}}
	e := newEnv(t, v, lifecycle.RetryPolicy{MaxRetries: 3, BaseDelay: time.Millisecond, MaxDelay: 2 * time.Millisecond})
	start, end := slot(20, 10)
	b := e.book(t, auth.RoleStudente, 1, start, end)
	if v.Calls() != 3 {
		t.Fatalf("chiamate al validatore: %d, attese 3 (2 fallite + 1)", v.Calls())
	}
	if b.ID == 0 || e.outbox(t, "confirmation") != 1 {
		t.Fatalf("prenotazione %d, conferme %d", b.ID, e.outbox(t, "confirmation"))
	}
}

func TestIntegrazioneRetryDeadlockEsaurito(t *testing.T) {
	v := &lifecycletest.Validator{Hook: func(int, booking.Request) ([]booking.Issue, error) {
		return nil, &pgconn.PgError{Code: "40P01", Message: "deadlock iniettato"}
	}}
	e := newEnv(t, v, lifecycle.RetryPolicy{MaxRetries: 2, BaseDelay: time.Millisecond, MaxDelay: time.Millisecond})
	start, end := slot(20, 10)
	_, err := e.svc.Book(context.Background(), e.pool, lifecycle.BookInput{Actor: user(auth.RoleStudente), RoomID: 1, Start: start, End: end})
	le := lifecycleErr(t, err)
	if le.Status != 409 || le.Code != "TOO_MUCH_CONTENTION" || !lifecycle.IsRetryable(le.Cause) {
		t.Fatalf("esauriti i tentativi: %+v", le)
	}
	if v.Calls() != 3 {
		t.Fatalf("tentativi: %d, attesi 3", v.Calls())
	}
	if n := e.count(t, `SELECT count(*) FROM bookings`); n != 0 {
		t.Fatalf("prenotazioni: %d", n)
	}
}

func TestIntegrazioneRetry40001AlCommit(t *testing.T) {
	// Due transazioni che leggono e scrivono in modo incrociato: una delle
	// due riceve 40001 al COMMIT e il retry la porta a termine.
	e := newEnv(t, &lifecycletest.Validator{CheckConflicts: true}, lifecycle.RetryPolicy{})
	a1, a2 := slot(30, 9)
	b1, b2 := slot(30, 11)
	var wg sync.WaitGroup
	errs := make([]error, 2)
	gate := make(chan struct{})
	for i, s := range [][2]time.Time{{a1, a2}, {b1, b2}} {
		wg.Go(func() {
			<-gate
			_, errs[i] = e.svc.Book(context.Background(), e.pool, lifecycle.BookInput{Actor: user(auth.RoleStudente), RoomID: 1, Start: s[0], End: s[1]})
		})
	}
	close(gate)
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			t.Fatalf("slot diversi devono riuscire entrambi: %v", err)
		}
	}
}

// ---------------------------------------------------------------------------
// Outbox
// ---------------------------------------------------------------------------

func TestIntegrazioneOutboxNellaTransazione(t *testing.T) {
	t.Run("retry: la riga del tentativo annullato sparisce", func(t *testing.T) {
		e := newEnv(t, nil, lifecycle.RetryPolicy{MaxRetries: 3, BaseDelay: time.Millisecond, MaxDelay: time.Millisecond})
		e.mailer.Hook = func(call int) error {
			if call == 1 {
				return serializationFailure() // dopo aver scritto la riga
			}
			return nil
		}
		start, end := slot(21, 10)
		e.book(t, auth.RoleStudente, 1, start, end)
		if e.mailer.Calls() != 2 || e.outbox(t, "confirmation") != 1 {
			t.Fatalf("chiamate %d, righe %d: attese 2 e 1", e.mailer.Calls(), e.outbox(t, "confirmation"))
		}
	})
	t.Run("transazione fallita: nessuna riga", func(t *testing.T) {
		e := newEnv(t, nil, lifecycle.RetryPolicy{MaxRetries: 1, BaseDelay: time.Millisecond, MaxDelay: time.Millisecond})
		e.mailer.Hook = func(int) error { return serializationFailure() }
		start, end := slot(21, 10)
		_, err := e.svc.Book(context.Background(), e.pool, lifecycle.BookInput{Actor: user(auth.RoleStudente), RoomID: 1, Start: start, End: end})
		if lifecycleErr(t, err).Code != "TOO_MUCH_CONTENTION" {
			t.Fatal(err)
		}
		if n := e.count(t, `SELECT count(*) FROM mail_outbox`); n != 0 {
			t.Fatalf("righe in outbox dopo il rollback: %d", n)
		}
		if n := e.count(t, `SELECT count(*) FROM bookings`); n != 0 {
			t.Fatalf("prenotazioni dopo il rollback: %d", n)
		}
	})
	t.Run("mail fallita: la prenotazione resta, la riga no", func(t *testing.T) {
		e := newEnv(t, nil, lifecycle.RetryPolicy{})
		e.mailer.Hook = func(int) error { return errors.New("SMTP giù") }
		start, end := slot(21, 10)
		b := e.book(t, auth.RoleStudente, 1, start, end)
		if b.ID == 0 || e.count(t, `SELECT count(*) FROM mail_outbox`) != 0 {
			t.Fatal("l'errore della mail deve annullare solo la sua riga (SAVEPOINT)")
		}
	})
}

// ---------------------------------------------------------------------------
// Stato iniziale, approvazione, rifiuto
// ---------------------------------------------------------------------------

func TestIntegrazioneApprovazione(t *testing.T) {
	e := newEnv(t, nil, lifecycle.RetryPolicy{})
	ctx := context.Background()
	start, end := slot(22, 15)

	// Aula 3 richiede approvazione: pending per lo studente, avviso agli admin.
	p1 := e.book(t, auth.RoleStudente, 3, start, end)
	p2 := e.book(t, auth.RoleDocente, 3, start, end) // le pending non bloccano lo slot
	if string(*p1.Status) != lifecycle.StatusPendingApproval || e.outbox(t, "booking_pending_admin") != 2 || e.outbox(t, "confirmation") != 0 {
		t.Fatalf("stato %s, avvisi admin %d", *p1.Status, e.outbox(t, "booking_pending_admin"))
	}
	// L'admin prenota confermato anche su un'aula con approvazione.
	if b := e.book(t, auth.RoleAdmin, 3, start.Add(4*time.Hour), end.Add(4*time.Hour)); string(*b.Status) != lifecycle.StatusConfirmed {
		t.Fatalf("admin: %s", *b.Status)
	}

	ok, err := e.svc.Approve(ctx, e.pool, int64(p1.ID))
	if err != nil || string(*ok.Status) != lifecycle.StatusConfirmed || e.outbox(t, "booking_approved") != 1 {
		t.Fatalf("approve: %v %v", err, ok.Status)
	}
	_, err = e.svc.Approve(ctx, e.pool, int64(p1.ID))
	if le := lifecycleErr(t, err); le.Status != 400 || le.Code != "BOOKING_INVALID_STATE" {
		t.Fatalf("doppia approvazione: %+v", le)
	}
	_, err = e.svc.Approve(ctx, e.pool, int64(p2.ID))
	if le := lifecycleErr(t, err); le.Status != 409 || le.Code != "BOOKING_CONFLICT" ||
		le.Message != "Slot non più disponibile: nel frattempo è stata confermata un'altra prenotazione" {
		t.Fatalf("approvazione in conflitto: %+v", le)
	}
	_, err = e.svc.Approve(ctx, e.pool, 999999)
	if le := lifecycleErr(t, err); le.Status != 404 || le.Code != "NOT_FOUND" {
		t.Fatalf("approvazione inesistente: %+v", le)
	}

	rej, err := e.svc.Reject(ctx, e.pool, int64(p2.ID), "")
	if err != nil || string(*rej.Status) != lifecycle.StatusCancelled || *rej.CancelReason != "Richiesta non approvata" ||
		e.outbox(t, "booking_rejected") != 1 {
		t.Fatalf("reject: %v %+v", err, rej)
	}
	_, err = e.svc.Reject(ctx, e.pool, int64(p2.ID), "motivo")
	if le := lifecycleErr(t, err); le.Status != 400 || le.Code != "BOOKING_INVALID_STATE" {
		t.Fatalf("doppio rifiuto: %+v", le)
	}
	if e.outbox(t, "booking_rejected") != 1 {
		t.Fatal("il secondo rifiuto non deve mandare mail")
	}
}

func TestIntegrazioneApprovazioneConcorrente(t *testing.T) {
	// Due richieste in attesa sullo stesso slot approvate in parallelo:
	// una sola diventa confermata.
	e := newEnv(t, nil, lifecycle.RetryPolicy{})
	start, end := slot(23, 15)
	p1 := e.book(t, auth.RoleStudente, 3, start, end)
	p2 := e.book(t, auth.RoleDocente, 3, start, end)
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i, id := range []int32{p1.ID, p2.ID} {
		wg.Go(func() { _, errs[i] = e.svc.Approve(context.Background(), e.pool, int64(id)) })
	}
	wg.Wait()
	if (errs[0] == nil) == (errs[1] == nil) {
		t.Fatalf("attesa esattamente un'approvazione: %v", errs)
	}
	for _, err := range errs {
		if err != nil && lifecycleErr(t, err).Code != "BOOKING_CONFLICT" {
			t.Fatalf("perdente: %v", err)
		}
	}
}

// ---------------------------------------------------------------------------
// Annullo
// ---------------------------------------------------------------------------

func TestIntegrazioneAnnulloIdempotente(t *testing.T) {
	e := newEnv(t, nil, lifecycle.RetryPolicy{})
	ctx := context.Background()
	start, end := slot(24, 10)
	b := e.book(t, auth.RoleStudente, 1, start, end)
	owner := user(auth.RoleStudente)
	reason := "imprevisto"
	in := lifecycle.CancelInput{BookingID: int64(b.ID), Actor: &owner, CheckPermission: true, Reason: &reason, Mail: booking.MailCancellation}

	first, err := e.svc.Cancel(ctx, e.pool, in)
	if err != nil || !first.Cancelled || string(*first.Booking.Status) != lifecycle.StatusCancelled || first.Booking.CancelledAt == nil {
		t.Fatalf("primo annullo: %v %+v", err, first)
	}
	other := "secondo motivo"
	in.Reason = &other
	second, err := e.svc.Cancel(ctx, e.pool, in)
	if err != nil || second.Cancelled {
		t.Fatalf("secondo annullo: %v cancelled=%v", err, second.Cancelled)
	}
	if !second.Booking.CancelledAt.Equal(*first.Booking.CancelledAt) || *second.Booking.CancelReason != reason ||
		!second.Booking.UpdatedAt.Equal(first.Booking.UpdatedAt) {
		t.Fatal("il secondo annullo non deve riscrivere nulla")
	}
	if e.outbox(t, "cancellation") != 1 {
		t.Fatalf("mail di annullo: %d, attesa 1", e.outbox(t, "cancellation"))
	}
	// Lo slot è di nuovo libero.
	e.book(t, auth.RoleDocente, 1, start, end)
}

func TestIntegrazioneAnnulliConcorrenti(t *testing.T) {
	e := newEnv(t, nil, lifecycle.RetryPolicy{})
	start, end := slot(24, 12)
	b := e.book(t, auth.RoleStudente, 1, start, end)
	owner := user(auth.RoleStudente)
	var wg sync.WaitGroup
	var mu sync.Mutex
	cancelled := 0
	for range 8 {
		wg.Go(func() {
			res, err := e.svc.Cancel(context.Background(), e.pool, lifecycle.CancelInput{
				BookingID: int64(b.ID), Actor: &owner, CheckPermission: true, Mail: booking.MailCancellation,
			})
			if err != nil {
				t.Error(err)
				return
			}
			mu.Lock()
			if res.Cancelled {
				cancelled++
			}
			mu.Unlock()
		})
	}
	wg.Wait()
	if cancelled != 1 || e.outbox(t, "cancellation") != 1 {
		t.Fatalf("annulli effettivi %d, mail %d: attesi 1 e 1", cancelled, e.outbox(t, "cancellation"))
	}
}

func TestIntegrazionePermessiAnnullo(t *testing.T) {
	e := newEnv(t, nil, lifecycle.RetryPolicy{})
	ctx := context.Background()
	start, end := slot(25, 10)
	b := e.book(t, auth.RoleStudente, 1, start, end)

	other := user(auth.RoleDocente)
	_, err := e.svc.Cancel(ctx, e.pool, lifecycle.CancelInput{BookingID: int64(b.ID), Actor: &other, CheckPermission: true})
	if le := lifecycleErr(t, err); le.Status != 403 || le.Code != "" || le.Message != "Non sei il proprietario della prenotazione" {
		t.Fatalf("annullo altrui: %+v", le)
	}
	_, err = e.svc.Cancel(ctx, e.pool, lifecycle.CancelInput{BookingID: 999999, Actor: &other, CheckPermission: true})
	if le := lifecycleErr(t, err); le.Status != 404 || le.Code != "" {
		t.Fatalf("inesistente: %+v", le)
	}

	// Scadenza di cancellazione del ruolo.
	if _, err := e.pool.Exec(ctx, `UPDATE booking_rules SET "cancellationDeadlineHours" = 1000 WHERE role = 'studente'`); err != nil {
		t.Fatal(err)
	}
	owner := user(auth.RoleStudente)
	_, err = e.svc.Cancel(ctx, e.pool, lifecycle.CancelInput{BookingID: int64(b.ID), Actor: &owner, CheckPermission: true})
	if le := lifecycleErr(t, err); le.Status != 403 || le.Message != "Le cancellazioni vanno fatte almeno 1000h prima dell'inizio" {
		t.Fatalf("scadenza: %+v", le)
	}
	// L'admin non ha scadenze.
	admin := user(auth.RoleAdmin)
	if res, err := e.svc.Cancel(ctx, e.pool, lifecycle.CancelInput{BookingID: int64(b.ID), Actor: &admin, CheckPermission: true}); err != nil || !res.Cancelled {
		t.Fatalf("admin: %v", err)
	}
}

// ---------------------------------------------------------------------------
// Lista d'attesa
// ---------------------------------------------------------------------------

func TestIntegrazionePromozioneListaAttesa(t *testing.T) {
	e := newEnv(t, nil, lifecycle.RetryPolicy{})
	ctx := context.Background()
	start, end := slot(26, 10)
	b := e.book(t, auth.RoleStudente, 1, start, end)

	// In coda: un utente disattivato (saltato), poi docente e admin.
	if _, err := e.pool.Exec(ctx, `INSERT INTO users (id, email, "firstName", "lastName", role, status, "isActive", "createdAt", "updatedAt")
		VALUES (5, 'spento@test.local', 'Spento', 'X', 'studente', 'approved', false, now(), now())`); err != nil {
		t.Fatal(err)
	}
	for i, uid := range []int{5, 3, 1} {
		if _, err := e.pool.Exec(ctx, `INSERT INTO booking_waitlist (id, "userId", "roomId", "startTime", "endTime", position, "createdAt", "updatedAt")
			VALUES ($1, $2, 1, $3, $4, $5, now(), now())`, 100+i, uid, start, end, i+1); err != nil {
			t.Fatal(err)
		}
	}
	owner := user(auth.RoleStudente)
	res, err := e.svc.Cancel(ctx, e.pool, lifecycle.CancelInput{BookingID: int64(b.ID), Actor: &owner, CheckPermission: true, Mail: booking.MailCancellation})
	if err != nil || res.Promoted == nil {
		t.Fatalf("annullo: %v, promosso %+v", err, res.Promoted)
	}
	if res.Promoted.Entry.ID != 101 || res.Promoted.Entry.UserId != 3 {
		t.Fatalf("promosso %d (utente %d), atteso 101 (docente)", res.Promoted.Entry.ID, res.Promoted.Entry.UserId)
	}
	exp := *res.Promoted.Entry.ExpiresAt
	if d := exp.Sub(*res.Promoted.Entry.NotifiedAt); d != waitlist.DefaultClaimWindow {
		t.Fatalf("finestra %v", d)
	}
	if len(e.notifier.Calls) != 1 || e.notifier.Calls[0].EntryID != 101 {
		t.Fatalf("avvisi: %+v", e.notifier.Calls)
	}
	if n := e.count(t, `SELECT count(*) FROM booking_waitlist WHERE "notifiedAt" IS NOT NULL`); n != 1 {
		t.Fatalf("voci avvisate: %d", n)
	}

	// Un secondo slot liberato sovrapposto non avvisa altri finché l'avviso
	// del docente è valido.
	b2 := e.book(t, auth.RoleDocente, 1, start, end)
	doc := user(auth.RoleDocente)
	res, err = e.svc.Cancel(ctx, e.pool, lifecycle.CancelInput{BookingID: int64(b2.ID), Actor: &doc, CheckPermission: true})
	if err != nil || res.Promoted != nil {
		t.Fatalf("secondo annullo: %v, promosso %+v", err, res.Promoted)
	}
}

func TestIntegrazionePromozioneNellaTransazione(t *testing.T) {
	// L'annullo fallisce dopo la promozione (mail di annullo che dà 40001 a
	// ogni tentativo): nessuno resta avvisato.
	e := newEnv(t, nil, lifecycle.RetryPolicy{MaxRetries: 1, BaseDelay: time.Millisecond, MaxDelay: time.Millisecond})
	ctx := context.Background()
	start, end := slot(26, 14)
	b := e.book(t, auth.RoleStudente, 1, start, end)
	if _, err := e.pool.Exec(ctx, `INSERT INTO booking_waitlist ("userId", "roomId", "startTime", "endTime", position, "createdAt", "updatedAt")
		VALUES (3, 1, $1, $2, 1, now(), now())`, start, end); err != nil {
		t.Fatal(err)
	}
	e.mailer.Hook = func(int) error { return serializationFailure() }
	owner := user(auth.RoleStudente)
	_, err := e.svc.Cancel(ctx, e.pool, lifecycle.CancelInput{BookingID: int64(b.ID), Actor: &owner, CheckPermission: true, Mail: booking.MailCancellation})
	if lifecycleErr(t, err).Code != "TOO_MUCH_CONTENTION" {
		t.Fatal(err)
	}
	if n := e.count(t, `SELECT count(*) FROM booking_waitlist WHERE "notifiedAt" IS NOT NULL`); n != 0 {
		t.Fatalf("avvisati dopo il rollback: %d", n)
	}
	if n := e.count(t, `SELECT count(*) FROM bookings WHERE status = 'cancelled'`); n != 0 {
		t.Fatalf("annullate dopo il rollback: %d", n)
	}
}

// ---------------------------------------------------------------------------
// Modifica
// ---------------------------------------------------------------------------

func TestIntegrazioneModifica(t *testing.T) {
	e := newEnv(t, nil, lifecycle.RetryPolicy{})
	ctx := context.Background()
	start, end := slot(28, 10)
	b := e.book(t, auth.RoleStudente, 1, start, end)
	other := e.book(t, auth.RoleDocente, 1, start.Add(2*time.Hour), end.Add(2*time.Hour))

	ns, ne := start.Add(time.Hour), end.Add(time.Hour)
	purpose := "prova generale"
	moved, err := e.svc.Move(ctx, e.pool, lifecycle.MoveInput{BookingID: int64(b.ID), Actor: user(auth.RoleStudente),
		Changes: lifecycle.MoveChanges{Start: &ns, End: &ne, Purpose: &purpose}})
	if err != nil || !moved.StartTime.Equal(ns) || *moved.Purpose != purpose {
		t.Fatalf("modifica: %v %+v", err, moved)
	}
	// Sovrapposta all'altra: conflitto del validatore (400).
	ns2 := start.Add(90 * time.Minute)
	ne2 := ns2.Add(time.Hour)
	_, err = e.svc.Move(ctx, e.pool, lifecycle.MoveInput{BookingID: int64(b.ID), Actor: user(auth.RoleStudente),
		Changes: lifecycle.MoveChanges{Start: &ns2, End: &ne2}})
	if le := lifecycleErr(t, err); le.Status != 400 || le.Code != "BOOKING_CONFLICT" || len(le.Issues) != 1 {
		t.Fatalf("conflitto: %+v", le)
	}
	// Non proprietario: 403 senza codice.
	_, err = e.svc.Move(ctx, e.pool, lifecycle.MoveInput{BookingID: int64(other.ID), Actor: user(auth.RoleStudente)})
	if le := lifecycleErr(t, err); le.Status != 403 || le.Code != "" || le.Message != "Non autorizzato" {
		t.Fatalf("altrui: %+v", le)
	}
	// Riassegnazione admin: utente inesistente e utente in attesa.
	for uid, code := range map[int64]string{999: "USER_NOT_FOUND", 4: "USER_NOT_AVAILABLE"} {
		_, err = e.svc.Move(ctx, e.pool, lifecycle.MoveInput{BookingID: int64(b.ID), Actor: user(auth.RoleAdmin),
			Changes: lifecycle.MoveChanges{UserID: &uid}})
		if le := lifecycleErr(t, err); le.Status != 400 || le.Code != code {
			t.Fatalf("riassegnazione a %d: %+v", uid, le)
		}
	}
	doc := int64(3)
	re, err := e.svc.Move(ctx, e.pool, lifecycle.MoveInput{BookingID: int64(b.ID), Actor: user(auth.RoleAdmin),
		Changes: lifecycle.MoveChanges{UserID: &doc}})
	if err != nil || re.UserId != 3 {
		t.Fatalf("riassegnazione: %v %+v", err, re)
	}
	// Spostata su un'aula con approvazione da un non-admin: torna in attesa.
	room3 := int64(3)
	pend, err := e.svc.Move(ctx, e.pool, lifecycle.MoveInput{BookingID: int64(b.ID), Actor: user(auth.RoleDocente),
		Changes: lifecycle.MoveChanges{RoomID: &room3}})
	if err != nil || string(*pend.Status) != lifecycle.StatusPendingApproval || e.outbox(t, "booking_pending_admin") != 1 {
		t.Fatalf("aula con approvazione: %v %v", err, pend.Status)
	}
	// Non più confermata: non modificabile.
	_, err = e.svc.Move(ctx, e.pool, lifecycle.MoveInput{BookingID: int64(b.ID), Actor: user(auth.RoleAdmin)})
	if le := lifecycleErr(t, err); le.Status != 400 || le.Message != "Prenotazione non modificabile (già cancellata o conclusa)" {
		t.Fatalf("pending: %+v", le)
	}
}

func TestIntegrazioneResolveOwner(t *testing.T) {
	e := newEnv(t, nil, lifecycle.RetryPolicy{})
	ctx := context.Background()
	admin := user(auth.RoleAdmin)
	id := int64(2)
	owner, onBehalf, err := lifecycle.ResolveOwner(ctx, e.pool, admin, &id)
	if err != nil || !onBehalf || owner.ID != 2 || owner.Role != auth.RoleStudente {
		t.Fatalf("per conto di: %v %+v", err, owner)
	}
	// Un non-admin non può: il campo è ignorato.
	if owner, onBehalf, _ = lifecycle.ResolveOwner(ctx, e.pool, user(auth.RoleDocente), &id); onBehalf || owner.ID != 3 {
		t.Fatal("docente: onBehalfOf va ignorato")
	}
	pending := int64(4)
	if _, _, err = lifecycle.ResolveOwner(ctx, e.pool, admin, &pending); lifecycleErr(t, err).Code != "USER_NOT_AVAILABLE" {
		t.Fatal(err)
	}
}
