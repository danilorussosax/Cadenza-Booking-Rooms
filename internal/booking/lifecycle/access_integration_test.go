package lifecycle_test

import (
	"context"
	"testing"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/booking/lifecycle"
)

// segreteria è un docente di base con il ruolo di sistema Segreteria
// (ADR-001): gestisce le prenotazioni altrui, ma non il Monte Ore.
func segreteria() auth.User {
	return auth.User{ID: 20, Email: "segreteria@test.local", Role: auth.RoleDocente, Status: auth.StatusApproved, IsActive: true,
		Perms: []string{"bookings.manage", "loans.manage", "users.manage"}}
}

// delegato ha anche monteore.approve.
func delegato() auth.User {
	u := segreteria()
	u.ID = 21
	u.Perms = append(u.Perms, "monteore.approve")
	return u
}

// TestIntegrazioneSegreteriaGestisceLePrenotazioni: con bookings.manage si
// sposta e si annulla la prenotazione di un altro, senza essere admin.
func TestIntegrazioneSegreteriaGestisceLePrenotazioni(t *testing.T) {
	e := newEnv(t, nil, lifecycle.RetryPolicy{})
	ctx := context.Background()
	start, end := slot(30, 10)
	b := e.book(t, auth.RoleStudente, 1, start, end)

	ns, ne := start.Add(time.Hour), end.Add(time.Hour)
	seg := segreteria()
	moved, err := e.svc.Move(ctx, e.pool, lifecycle.MoveInput{BookingID: int64(b.ID), Actor: seg,
		Changes: lifecycle.MoveChanges{Start: &ns, End: &ne}})
	if err != nil || !moved.StartTime.Equal(ns) {
		t.Fatalf("la segreteria sposta: %v", err)
	}
	res, err := e.svc.Cancel(ctx, e.pool, lifecycle.CancelInput{BookingID: int64(b.ID), Actor: &seg, CheckPermission: true})
	if err != nil || !res.Cancelled {
		t.Fatalf("la segreteria annulla: %v", err)
	}
	// Un docente senza ruoli resta escluso.
	b2 := e.book(t, auth.RoleStudente, 1, start, end)
	other := user(auth.RoleDocente)
	if _, err := e.svc.Cancel(ctx, e.pool, lifecycle.CancelInput{BookingID: int64(b2.ID), Actor: &other, CheckPermission: true}); lifecycleErr(t, err).Status != 403 {
		t.Fatal("un docente senza ruoli non annulla le prenotazioni altrui")
	}
}

// TestIntegrazioneLezioniMonteOreProtette è la regola 3 dell'ADR-001: la
// Segreteria vede le lezioni del Monte Ore ma non le sposta né le annulla;
// il Delegato, l'admin e il docente proprietario sì.
func TestIntegrazioneLezioniMonteOreProtette(t *testing.T) {
	e := newEnv(t, nil, lifecycle.RetryPolicy{})
	ctx := context.Background()
	start, end := slot(32, 10)
	b := e.book(t, auth.RoleDocente, 1, start, end)
	if _, err := e.pool.Exec(ctx, `UPDATE bookings SET origin = 'monte_ore' WHERE id = $1`, b.ID); err != nil {
		t.Fatal(err)
	}
	ns, ne := start.Add(time.Hour), end.Add(time.Hour)
	seg := segreteria()

	_, err := e.svc.Move(ctx, e.pool, lifecycle.MoveInput{BookingID: int64(b.ID), Actor: seg,
		Changes: lifecycle.MoveChanges{Start: &ns, End: &ne}})
	if le := lifecycleErr(t, err); le.Status != 403 {
		t.Fatalf("la segreteria sposta una lezione del Monte Ore: %+v", le)
	}
	_, err = e.svc.Cancel(ctx, e.pool, lifecycle.CancelInput{BookingID: int64(b.ID), Actor: &seg, CheckPermission: true})
	if le := lifecycleErr(t, err); le.Status != 403 {
		t.Fatalf("la segreteria annulla una lezione del Monte Ore: %+v", le)
	}
	if err := lifecycle.EnsureNotMonteOreLocked(ctx, e.pool, seg, []int64{int64(b.ID)}); err == nil {
		t.Fatal("le operazioni in blocco devono rifiutare la lezione del Monte Ore")
	}
	// Una prenotazione normale (origine manual) resta gestibile.
	free := e.book(t, auth.RoleStudente, 1, start.Add(5*time.Hour), end.Add(5*time.Hour))
	if err := lifecycle.EnsureNotMonteOreLocked(ctx, e.pool, seg, []int64{int64(free.ID)}); err != nil {
		t.Fatalf("prenotazione manuale: %v", err)
	}

	// Chi può cambiarla: delegato, admin, proprietario.
	del := delegato()
	if _, err := e.svc.Move(ctx, e.pool, lifecycle.MoveInput{BookingID: int64(b.ID), Actor: del,
		Changes: lifecycle.MoveChanges{Start: &ns, End: &ne}}); err != nil {
		t.Fatalf("il delegato sposta: %v", err)
	}
	owner := user(auth.RoleDocente)
	if _, err := e.svc.Move(ctx, e.pool, lifecycle.MoveInput{BookingID: int64(b.ID), Actor: owner,
		Changes: lifecycle.MoveChanges{Start: &start, End: &end}}); err != nil {
		t.Fatalf("il proprietario sposta la sua lezione: %v", err)
	}
	admin := user(auth.RoleAdmin)
	if res, err := e.svc.Cancel(ctx, e.pool, lifecycle.CancelInput{BookingID: int64(b.ID), Actor: &admin, CheckPermission: true}); err != nil || !res.Cancelled {
		t.Fatalf("l'admin annulla: %v", err)
	}
}
