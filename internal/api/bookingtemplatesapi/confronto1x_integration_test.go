package bookingtemplatesapi_test

import (
	"net/http"
	"testing"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/bookingjson/bjtest"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/bookingtemplatesapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit/confronto"
)

func register(mux *http.ServeMux, e *bjtest.Env, authenticate func(http.Handler) http.Handler) {
	bookingtemplatesapi.Register(mux, bookingtemplatesapi.Deps{
		Authenticate: authenticate,
		Lifecycle:    e.Lifecycle,
		Location:     bjtest.Rome,
	})
}

// tomorrow è il giorno della settimana di domani (0 = domenica), a Roma.
func tomorrow() int { return int(bjtest.Day(1).Weekday()) }

func tpl(name string, room, dow, start, dur any, extra ...any) map[string]any {
	m := map[string]any{"name": name, "roomId": room, "dayOfWeek": dow, "startMinutes": start, "durationMinutes": dur}
	for i := 0; i+1 < len(extra); i += 2 {
		m[extra[i].(string)] = extra[i+1]
	}
	return m
}

func TestIntegrazioneConfronto1xTemplate(t *testing.T) {
	seed := bjtest.Seed()
	node := bjtest.StartNode1x(t, seed)
	g := bjtest.NewEnv(t, register, seed)
	d := tomorrow()
	const base = "/api/bookings/templates"

	casi := []bjtest.Case{
		{Name: "lista senza login", Method: "GET", Path: base},
		{Name: "lista vuota", Method: "GET", Path: base, Who: "studente"},
		{Name: "crea: corpo vuoto", Method: "POST", Path: base, Who: "studente", Body: map[string]any{}},
		{Name: "crea: tutto non valido", Method: "POST", Path: base, Who: "studente", Body: map[string]any{
			"name": 5, "roomId": "03", "dayOfWeek": 7, "startMinutes": -1, "durationMinutes": "x",
			"type": "foo", "purpose": 7, "isFavorite": "yes"}},
		{Name: "crea: null e array", Method: "POST", Path: base, Who: "studente", Body: map[string]any{
			"name": []any{"a", " b "}, "roomId": nil, "dayOfWeek": []any{1, "x"}, "startMinutes": true,
			"durationMinutes": 0, "purpose": nil, "isFavorite": nil}},
		{Name: "crea: array validi", Method: "POST", Path: base, Who: "studente", Body: tpl("Arr", []any{1}, d, 600, 60)},
		{Name: "crea: nome di soli spazi", Method: "POST", Path: base, Who: "studente", Body: tpl("   ", 1, d, 600, 60)},
		{Name: "crea: aula inesistente", Method: "POST", Path: base, Who: "studente", Body: tpl("X", 99, d, 600, 60)},
		{Name: "crea: aula cancellata", Method: "POST", Path: base, Who: "studente", Body: tpl("X", 3, d, 600, 60)},
		{Name: "crea come admin in attesa", Method: "POST", Path: base, Who: "pending", Body: tpl("X", 1, d, 600, 60)},
		{Name: "crea", Method: "POST", Path: base, Who: "studente", Body: tpl("  Studio  ", 1, d, 600, 60, "purpose", "Ripasso", "isFavorite", true)},
		{Name: "crea: nome doppio", Method: "POST", Path: base, Who: "studente", Body: tpl("Studio", 2, d, 600, 60)},
		{Name: "crea favorito 2", Method: "POST", Path: base, Who: "studente", Body: tpl("B", "2", "1", "480", "90", "isFavorite", "1", "type", "prova")},
		{Name: "crea favorito 3", Method: "POST", Path: base, Who: "studente", Body: tpl("C", 2, 2, 480, 90, "isFavorite", 1, "purpose", nil)},
		{Name: "crea favorito oltre il limite", Method: "POST", Path: base, Who: "studente", Body: tpl("D", 2, 3, 480, 90, "isFavorite", "true")},
		{Name: "crea non favorito", Method: "POST", Path: base, Who: "studente", Body: tpl("D", 2, 3, 480, 90, "isFavorite", "false", "type", "altro")},
		{Name: "crea del docente", Method: "POST", Path: base, Who: "docente", Body: tpl("Lezione", 1, d, 720, 30, "type", "lezione")},
		{Name: "lista dello studente", Method: "GET", Path: base, Who: "studente"},
		{Name: "lista con barra finale", Method: "GET", Path: base + "/", Who: "docente"},
		{Name: "modifica altrui", Method: "PUT", Path: base + "/1", Who: "docente", Body: tpl("Y", 1, d, 600, 60)},
		{Name: "modifica altrui come admin", Method: "PUT", Path: base + "/1", Who: "admin", Body: tpl("Y", 1, d, 600, 60)},
		{Name: "modifica inesistente", Method: "PUT", Path: base + "/999", Who: "studente", Body: tpl("Y", 1, d, 600, 60)},
		{Name: "modifica con id non valido", Method: "PUT", Path: base + "/abc", Who: "studente", Body: map[string]any{}},
		{Name: "modifica senza cambiare nulla", Method: "PUT", Path: base + "/1", Who: "studente", Body: tpl("Studio", 1, d, 600, 60, "purpose", "Ripasso", "isFavorite", true)},
		{Name: "modifica", Method: "PUT", Path: base + "/4", Who: "studente", Body: tpl(" D2 ", 1, 5, 900, 45, "purpose", "Note")},
		{Name: "modifica: favorito oltre il limite", Method: "PUT", Path: base + "/4", Who: "studente", Body: tpl("D2", 1, 5, 900, 45, "isFavorite", true)},
		{Name: "modifica: nome doppio", Method: "PUT", Path: base + "/4", Who: "studente", Body: tpl("B", 1, 5, 900, 45)},
		{Name: "modifica: aula inesistente", Method: "PUT", Path: base + "/4", Who: "studente", Body: tpl("D2", 99, 5, 900, 45)},
		{Name: "prenotazione rapida altrui", Method: "POST", Path: base + "/1/quick-book", Who: "docente"},
		{Name: "prenotazione rapida inesistente", Method: "POST", Path: base + "/999/quick-book", Who: "studente"},
		{Name: "prenotazione rapida", Method: "POST", Path: base + "/1/quick-book", Who: "studente"},
		{Name: "prenotazione rapida di nuovo", Method: "POST", Path: base + "/1/quick-book", Who: "studente"},
		{Name: "prenotazione rapida in conflitto col docente", Method: "POST", Path: base + "/5/quick-book", Who: "docente"},
		{Name: "elimina altrui", Method: "DELETE", Path: base + "/2", Who: "admin"},
		{Name: "elimina", Method: "DELETE", Path: base + "/2", Who: "studente"},
		{Name: "elimina di nuovo", Method: "DELETE", Path: base + "/2", Who: "studente"},
		{Name: "lista finale", Method: "GET", Path: base, Who: "studente"},
	}
	volute := map[string]confronto.Voluta{
		"crea: array validi": {Reason: "array di interi validi rifiutati (la 1.x li passa a Sequelize)", GoStatus: 400},
	}
	bjtest.Run(t, node, g, casi, volute)

	// Aula del template cancellata dopo la creazione: la prenotazione rapida
	// risponde ROOM_NOT_FOUND.
	bjtest.Exec(t, `UPDATE rooms SET "deletedAt" = '2026-01-02' WHERE id = 2`, node.Pool, g.Pool)
	bjtest.Run(t, node, g, []bjtest.Case{
		{Name: "prenotazione rapida su aula cancellata", Method: "POST", Path: base + "/3/quick-book", Who: "studente"},
		{Name: "lista con aula cancellata", Method: "GET", Path: base, Who: "studente"},
	}, nil)
}
