package monteore_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/monteore"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/testpg"
)

// Integrazione su PostgreSQL senza la 1.x: atomicità dell'approvazione
// (tutte le prenotazioni o nessuna) e approvazioni concorrenti.

// submittedPlan prepara la proposta 1 del docente 2 (anno A) inviata, con
// le date del lunedì in Aula 1 (il secondo lunedì è occupato da uno
// studente) e del mercoledì in Aula 2.
func submittedPlan(t *testing.T) (*goEnv, years) {
	t.Helper()
	y := newYears()
	pool := testpg.TenantDB(t)
	seedFor(y)(t, pool)
	e := newGoEnv(t, pool, "Europe/Rome")
	before := at(time.Date(y.Y, 10, 15, 0, 0, 0, 0, time.UTC), 10, 0)
	steps := []step{
		{Op: "me", UserID: 2, Year: y.A},
		{Op: "createSchedule", UserID: 2, Year: y.A, Body: raw(map[string]any{"dayOfWeek": 1, "startTime": "09:00", "endTime": "11:00", "roomId": 1})},
		{Op: "createSchedule", UserID: 2, Year: y.A, Body: raw(map[string]any{"dayOfWeek": 3, "startTime": "14:00", "endTime": "16:00", "roomId": 2})},
		{Op: "regenerate", UserID: 2, Year: y.A},
	}
	for id := int64(1); id <= 10; id++ {
		if id != 4 && id != 7 { // il 29 (docente già impegnato) e il ponte
			steps = append(steps, step{Op: "toggle", UserID: 2, SlotID: id})
		}
	}
	steps = append(steps, step{Op: "submit", UserID: 2, Year: y.A})
	for i := range steps {
		steps[i].Now = before
	}
	for i, o := range e.run(steps) {
		if o.Error != nil {
			t.Fatalf("passo %d %s: %+v", i, steps[i].Op, o.Error)
		}
	}
	return e, y
}

func countMonteOreBookings(t *testing.T, e *goEnv) (total, confirmed int) {
	t.Helper()
	err := e.pool.QueryRow(context.Background(), `SELECT count(*), count(*) FILTER (WHERE status = 'confirmed')
		FROM bookings WHERE origin = 'monte_ore'`).Scan(&total, &confirmed)
	if err != nil {
		t.Fatal(err)
	}
	return total, confirmed
}

func TestIntegrazioneApprovazioneAtomica(t *testing.T) {
	e, y := submittedPlan(t)
	ctx := context.Background()
	e.now = at(time.Date(y.Y, 10, 15, 0, 0, 0, 0, time.UTC), 10, 0)
	admin := auth.User{ID: 1, Role: auth.RoleAdmin, Status: auth.StatusApproved}
	// Il secondo lunedì l'Aula 1 è occupata: l'approvazione fallisce dopo
	// aver già creato la prenotazione del primo lunedì, e non deve restare
	// nulla.
	_, err := e.svc.Approve(ctx, e.pool, 1, admin, nil)
	if me, ok := monteore.AsError(err); !ok || me.Code != monteore.CodeBookingConflict {
		t.Fatalf("approvazione con conflitto: %v", err)
	}
	if n, _ := countMonteOreBookings(t, e); n != 0 {
		t.Fatalf("%d prenotazioni rimaste dopo un'approvazione fallita", n)
	}
	var status string
	_ = e.pool.QueryRow(ctx, `SELECT status::text FROM monte_ore_proposals WHERE id = 1`).Scan(&status)
	if status != monteore.StatusSubmitted {
		t.Fatalf("stato dopo il fallimento = %s", status)
	}
	// Con l'aula del secondo lunedì riassegnata va a buon fine.
	p, err := e.svc.Approve(ctx, e.pool, 1, admin, raw([]any{map[string]any{"slotId": 2, "roomId": 2}}))
	if err != nil {
		t.Fatal(err)
	}
	if p.Status != monteore.StatusGenerated {
		t.Fatalf("stato = %s", p.Status)
	}
	if _, c := countMonteOreBookings(t, e); c != 8 {
		t.Fatalf("prenotazioni confermate = %d, want 8", c)
	}
	// Lo sblocco annulla tutte le prenotazioni future in un colpo solo.
	r, err := e.svc.Unlock(ctx, e.pool, 1)
	if err != nil || r.Cleared != 8 {
		t.Fatalf("sblocco: %+v %v", r, err)
	}
	if _, c := countMonteOreBookings(t, e); c != 0 {
		t.Fatalf("prenotazioni confermate dopo lo sblocco = %d", c)
	}
}

func TestIntegrazioneApprovazioneConcorrente(t *testing.T) {
	e, y := submittedPlan(t)
	e.now = at(time.Date(y.Y, 10, 15, 0, 0, 0, 0, time.UTC), 10, 0)
	admin := auth.User{ID: 1, Role: auth.RoleAdmin, Status: auth.StatusApproved}
	const n = 8
	var wg sync.WaitGroup
	errs := make([]error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, errs[i] = e.svc.Approve(context.Background(), e.pool, 1, admin, raw([]any{map[string]any{"slotId": 2, "roomId": 2}}))
		}(i)
	}
	wg.Wait()
	ok := 0
	for _, err := range errs {
		if err == nil {
			ok++
			continue
		}
		if me, isDomain := monteore.AsError(err); !isDomain || (me.Code != monteore.CodeInvalidState && me.Code != "TOO_MUCH_CONTENTION") {
			t.Errorf("errore inatteso: %v", err)
		}
	}
	if ok != 1 {
		t.Fatalf("%d approvazioni riuscite su %d, want 1", ok, n)
	}
	if _, c := countMonteOreBookings(t, e); c != 8 {
		t.Fatalf("prenotazioni confermate = %d, want 8 (nessun doppione)", c)
	}
}

// TestIntegrazioneNessunoDecideIlProprioPiano è la regola 2 dell'ADR-001: chi
// ha monteore.approve non approva né rifiuta il piano di cui è titolare;
// un altro responsabile sì, anche senza essere admin.
func TestIntegrazioneNessunoDecideIlProprioPiano(t *testing.T) {
	e, y := submittedPlan(t)
	ctx := context.Background()
	e.now = at(time.Date(y.Y, 10, 15, 0, 0, 0, 0, time.UTC), 10, 0)
	// Il piano 1 è del docente 2, che qui è anche delegato della direzione.
	titolare := auth.User{ID: 2, Role: auth.RoleDocente, Status: auth.StatusApproved, Perms: []string{"monteore.approve"}}
	if _, err := e.svc.Approve(ctx, e.pool, 1, titolare, raw([]any{map[string]any{"slotId": 2, "roomId": 2}})); err == nil {
		t.Fatal("il titolare ha approvato il proprio piano")
	} else if me, ok := monteore.AsError(err); !ok || me.Status != 403 || me.Code != monteore.CodeForbidden {
		t.Fatalf("approvazione del proprio piano: %v", err)
	}
	if _, err := e.svc.Reject(ctx, e.pool, 1, titolare, nil); err == nil {
		t.Fatal("il titolare ha rifiutato il proprio piano")
	}
	var status string
	if err := e.pool.QueryRow(ctx, `SELECT status::text FROM monte_ore_proposals WHERE id = 1`).Scan(&status); err != nil || status != monteore.StatusSubmitted {
		t.Fatalf("stato dopo i rifiuti = %q, %v", status, err)
	}
	// Un delegato che non è admin e non è il titolare approva.
	delegato := auth.User{ID: 1, Role: auth.RoleDocente, Status: auth.StatusApproved, Perms: []string{"monteore.approve"}}
	p, err := e.svc.Approve(ctx, e.pool, 1, delegato, raw([]any{map[string]any{"slotId": 2, "roomId": 2}}))
	if err != nil || p.Status != monteore.StatusGenerated {
		t.Fatalf("il delegato approva: %v %+v", err, p)
	}
}
