package bookingtemplatesapi_test

import (
	"context"
	"net/http"
	"strconv"
	"sync"
	"testing"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/bookingjson/bjtest"
)

// TestIntegrazioneTemplate: creazione, prenotazione rapida con la mail di
// conferma, prenotazioni rapide parallele dello stesso template (una sola
// passa, le altre trovano lo slot occupato).
func TestIntegrazioneTemplate(t *testing.T) {
	g := bjtest.NewEnv(t, register, bjtest.Seed())
	d := tomorrow()
	created := g.JSON(t, "POST", "/api/bookings/templates", "studente", tpl("Studio", 1, d, 600, 60, "isFavorite", true), http.StatusCreated)
	id := created["template"].(map[string]any)["id"].(float64)

	res := g.JSON(t, "POST", "/api/bookings/templates/"+jsInt(id)+"/quick-book", "studente", nil, http.StatusCreated)
	b := res["booking"].(map[string]any)
	if b["status"] != "confirmed" || b["userId"].(float64) != 2 {
		t.Fatalf("prenotazione: %v", b)
	}
	sched := res["scheduled"].(map[string]any)
	if sched["startTime"] != bjtest.At(1, 10, 0) || sched["endTime"] != bjtest.At(1, 11, 0) {
		t.Fatalf("scheduled: %v", sched)
	}
	var mails int
	if err := g.Pool.QueryRow(context.Background(), `SELECT count(*) FROM mail_outbox WHERE kind = 'confirmation'`).Scan(&mails); err != nil {
		t.Fatal(err)
	}
	if mails != 1 {
		t.Fatalf("%d mail di conferma, attesa 1", mails)
	}

	// Prenotazioni rapide parallele dello stesso template: una sola passa.
	g.JSON(t, "DELETE", "/api/bookings/templates/"+jsInt(id), "studente", nil, http.StatusOK)
	created = g.JSON(t, "POST", "/api/bookings/templates", "docente", tpl("Lezione", 2, d, 600, 60), http.StatusCreated)
	id = created["template"].(map[string]any)["id"].(float64)
	const n = 8
	statuses := make([]int, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() {
			statuses[i] = g.Do(t, "POST", "/api/bookings/templates/"+jsInt(id)+"/quick-book", "docente", nil).Status
		})
	}
	wg.Wait()
	ok := 0
	for _, s := range statuses {
		if s == http.StatusCreated {
			ok++
		} else if s != http.StatusBadRequest && s != http.StatusConflict {
			t.Errorf("stato inatteso %d", s)
		}
	}
	if ok != 1 {
		t.Fatalf("%d prenotazioni rapide riuscite, attesa 1 (%v)", ok, statuses)
	}
}

func jsInt(f float64) string { return strconv.Itoa(int(f)) }
