package waitlistapi_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/bookingjson/bjtest"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/bookingsapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit/confronto"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/waitlistapi"
)

// register monta la lista d'attesa e, per liberare gli slot, l'annullo
// delle prenotazioni (bookingsapi) con lo stesso ciclo di vita.
func register(mux *http.ServeMux, e *bjtest.Env, authenticate func(http.Handler) http.Handler) {
	waitlistapi.Register(mux, waitlistapi.Deps{
		Authenticate: authenticate,
		Lifecycle:    e.Lifecycle,
		Validator:    e.Validator,
		Waitlist:     e.Waitlist,
		Location:     bjtest.Rome,
	})
	bookingsapi.Register(mux, bookingsapi.Deps{Authenticate: authenticate, Lifecycle: e.Lifecycle, Location: bjtest.Rome})
}

func slot(room any, startH, endH int) map[string]any {
	return map[string]any{"roomId": room, "startTime": bjtest.At(1, startH, 0), "endTime": bjtest.At(1, endH, 0)}
}

func with(m map[string]any, kv ...any) map[string]any {
	for i := 0; i+1 < len(kv); i += 2 {
		m[kv[i].(string)] = kv[i+1]
	}
	return m
}

func TestIntegrazioneConfronto1xListaAttesa(t *testing.T) {
	seed := bjtest.Seed()
	node := bjtest.StartNode1x(t, seed)
	g := bjtest.NewEnv(t, register, seed)
	const base = "/api/bookings/waitlist"

	casi := []bjtest.Case{
		{Name: "le mie senza login", Method: "GET", Path: base + "/me"},
		{Name: "le mie vuote", Method: "GET", Path: base + "/me", Who: "studente"},
		{Name: "iscrizione senza login", Method: "POST", Path: base, Body: slot(1, 14, 15)},
		{Name: "iscrizione come admin in attesa", Method: "POST", Path: base, Who: "pending", Body: slot(1, 14, 15)},
		{Name: "campi mancanti", Method: "POST", Path: base, Who: "studente", Body: map[string]any{"roomId": 1}},
		{Name: "date non valide", Method: "POST", Path: base, Who: "studente", Body: map[string]any{"roomId": 1, "startTime": "x", "endTime": "y"}},
		{Name: "fine prima dell'inizio", Method: "POST", Path: base, Who: "studente", Body: slot(1, 15, 14)},
		{Name: "slot passato", Method: "POST", Path: base, Who: "studente", Body: map[string]any{"roomId": 1, "startTime": bjtest.At(-1, 14, 0), "endTime": bjtest.At(-1, 15, 0)}},
		{Name: "slot libero", Method: "POST", Path: base, Who: "studente", Body: slot(1, 10, 11)},
		{Name: "aula cancellata", Method: "POST", Path: base, Who: "studente", Body: slot(3, 14, 15)},
		{Name: "iscrizione", Method: "POST", Path: base, Who: "studente", Body: with(slot(1, 14, 15), "purpose", "  esame  ")},
		{Name: "iscrizione di nuovo", Method: "POST", Path: base, Who: "studente", Body: slot("1", 14, 15)},
		{Name: "iscrizione di un altro docente", Method: "POST", Path: base, Who: "docente2", Body: with(slot(1, 14, 15), "type", "prova")},
		{Name: "iscrizione dell'admin", Method: "POST", Path: base, Who: "admin", Body: slot(1, 14, 15)},
		{Name: "iscrizione su un'altra aula", Method: "POST", Path: base, Who: "docente2", Body: slot(2, 16, 17)},
		{Name: "le mie", Method: "GET", Path: base + "/me", Who: "studente"},
		{Name: "riscatto altrui", Method: "POST", Path: base + "/1/claim", Who: "docente2"},
		{Name: "riscatto prima del turno", Method: "POST", Path: base + "/1/claim", Who: "studente"},
		{Name: "riscatto inesistente", Method: "POST", Path: base + "/999/claim", Who: "studente"},
		{Name: "uscita altrui", Method: "DELETE", Path: base + "/2", Who: "docente"},
		{Name: "uscita come admin in attesa", Method: "DELETE", Path: base + "/2", Who: "pending"},
		{Name: "uscita inesistente", Method: "DELETE", Path: base + "/999", Who: "studente"},
		{Name: "l'admin toglie un iscritto", Method: "DELETE", Path: base + "/2", Who: "admin"},
		{Name: "uscita già fatta", Method: "DELETE", Path: base + "/2", Who: "admin"},
		{Name: "lo slot si libera", Method: "DELETE", Path: "/api/bookings/1", Who: "docente"},
		{Name: "le mie dopo l'avviso", Method: "GET", Path: base + "/me", Who: "studente"},
		{Name: "riscatto", Method: "POST", Path: base + "/1/claim", Who: "studente"},
		{Name: "riscatto di nuovo", Method: "POST", Path: base + "/1/claim", Who: "studente"},
		{Name: "uscita dopo il riscatto", Method: "DELETE", Path: base + "/1", Who: "studente"},
		{Name: "riscatto di una voce annullata", Method: "POST", Path: base + "/2/claim", Who: "docente2"},
		{Name: "l'admin esce dalla coda", Method: "DELETE", Path: base + "/3", Who: "admin"},
		{Name: "secondo slot liberato", Method: "DELETE", Path: "/api/bookings/2", Who: "docente"},
		{Name: "le mie del docente", Method: "GET", Path: base + "/me", Who: "docente2"},
	}
	volute := map[string]confronto.Voluta{}
	bjtest.Run(t, node, g, casi, volute)

	// Finestra di riscatto scaduta.
	bjtest.Exec(t, `UPDATE booking_waitlist SET "expiresAt" = now() - interval '1 minute' WHERE id = 4`, node.Pool, g.Pool)
	bjtest.Run(t, node, g, []bjtest.Case{
		{Name: "riscatto scaduto", Method: "POST", Path: base + "/4/claim", Who: "docente2"},
		{Name: "id non numerico", Method: "DELETE", Path: base + "/abc", Who: "docente2"},
	}, map[string]confronto.Voluta{
		"id non numerico": {Reason: "404 come un id inesistente (la 1.x: 500 per il cast)", GoStatus: 404},
	})

	// Il confronto delle tabelle ha senso solo se le mail di avviso ci sono:
	// una per ciascuno slot liberato.
	for name, pool := range map[string]*pgxpool.Pool{"1.x": node.Pool, "2.0": g.Pool} {
		var n int
		if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM mail_outbox WHERE kind = 'claim_waitlist'`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 2 {
			t.Errorf("%s: %d mail claim_waitlist, attese 2", name, n)
		}
	}
}
