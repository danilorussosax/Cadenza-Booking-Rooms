package icalapi_test

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/bookingjson/bjtest"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/icalapi"
)

// register monta la rotta con un orologio fermo all'istante della
// registrazione: il DTSTAMP entra nell'ETag, e con time.Now due richieste a
// cavallo di un secondo davano ETag diversi (If-None-Match → 200, non 304).
func register(mux *http.ServeMux, e *bjtest.Env, _ func(http.Handler) http.Handler) {
	adesso := time.Now()
	icalapi.Register(mux, icalapi.Deps{
		Tokens: e.Tokens, Location: bjtest.Rome,
		Now: func() time.Time { return adesso },
	})
}

// seedIcal aggiunge le prenotazioni dello studente (id 2):
//
//	10–12  serie settimanale (giorni 2, 9, 16, 10:00–11:00, aula 1): RRULE COUNT=3
//	13     singola con titolo lungo e note su più righe (piegatura, escape)
//	14–15  serie della 1.x (recurrenceId): restano eventi singoli
//	16     annullata (esclusa)   17  passata (esclusa)   18  oltre i 90 giorni
//	19     aula cancellata: SUMMARY "Aula · …", senza LOCATION
//	20     tipo "altro" nell'aula 2, a 14 giorni dalla 13 ma con altro orario
//
// Il docente 5 (docente2) è disattivato.
func seedIcal() string {
	at := bjtest.At
	return fmt.Sprintf(`
INSERT INTO booking_recurrences (id, "userId", "roomId", frequency, "interval", "byWeekday", "startDate", "endDate", "createdAt", "updatedAt")
  VALUES (1, 2, 2, 'weekly', 1, '["MO"]', '2026-01-01', '2027-12-31', '2026-01-01', '2026-01-01');
INSERT INTO bookings (id, "userId", "roomId", "startTime", "endTime", purpose, notes, type, status, origin, "recurrenceId", "createdAt", "updatedAt") VALUES
  (10, 2, 1, '%s', '%s', 'Scale, arpeggi; studi', NULL, 'studio_individuale', 'confirmed', 'manual', NULL, '2026-01-01', '2026-01-01'),
  (11, 2, 1, '%s', '%s', 'Scale, arpeggi; studi', NULL, 'studio_individuale', 'confirmed', 'manual', NULL, '2026-01-01', '2026-01-01'),
  (12, 2, 1, '%s', '%s', 'Scale, arpeggi; studi', NULL, 'studio_individuale', 'confirmed', 'manual', NULL, '2026-01-01', '2026-01-01'),
  (13, 2, 2, '%s', '%s', 'Prova generale del concerto di fine anno con l''orchestra del conservatorio e il coro', E'prima riga\nseconda riga con \\ barra', 'prova', 'confirmed', 'manual', NULL, '2026-01-01', '2026-01-01'),
  (14, 2, 2, '%s', '%s', NULL, NULL, 'lezione', 'confirmed', 'manual', 1, '2026-01-01', '2026-01-01'),
  (15, 2, 2, '%s', '%s', NULL, NULL, 'lezione', 'confirmed', 'manual', 1, '2026-01-01', '2026-01-01'),
  (16, 2, 1, '%s', '%s', NULL, NULL, 'studio_individuale', 'cancelled', 'manual', NULL, '2026-01-01', '2026-01-01'),
  (17, 2, 1, '%s', '%s', NULL, NULL, 'studio_individuale', 'confirmed', 'manual', NULL, '2026-01-01', '2026-01-01'),
  (18, 2, 1, '%s', '%s', NULL, NULL, 'studio_individuale', 'confirmed', 'manual', NULL, '2026-01-01', '2026-01-01'),
  (19, 2, 3, '%s', '%s', NULL, NULL, 'concerto', 'confirmed', 'manual', NULL, '2026-01-01', '2026-01-01'),
  (20, 2, 2, '%s', '%s', 'Prova generale del concerto di fine anno con l''orchestra del conservatorio e il coro', NULL, 'altro', 'confirmed', 'manual', NULL, '2026-01-01', '2026-01-01');
UPDATE users SET "isActive" = false WHERE id = 5;
`,
		at(2, 10, 0), at(2, 11, 0), at(9, 10, 0), at(9, 11, 0), at(16, 10, 0), at(16, 11, 0),
		at(13, 18, 30), at(13, 20, 0),
		at(14, 9, 0), at(14, 10, 0), at(21, 9, 0), at(21, 10, 0),
		at(5, 8, 0), at(5, 9, 0), at(-2, 8, 0), at(-2, 9, 0), at(100, 8, 0), at(100, 9, 0),
		at(6, 12, 0), at(6, 13, 15), at(27, 9, 0), at(27, 10, 0))
}

func TestIntegrazioneConfronto1xIcal(t *testing.T) {
	seed := bjtest.Seed() + seedIcal()
	node := bjtest.StartNode1x(t, seed)
	g := bjtest.NewEnv(t, register, seed)
	const p = "/api/bookings/ical"
	casi := []bjtest.Case{
		{Name: "senza token", Method: "GET", Path: p},
		{Name: "token corto", Method: "GET", Path: p + "?token=abc"},
		{Name: "token sbagliato", Method: "GET", Path: p + "?token=ffffffffffffffffffffffffffffffffffffffffffffffff"},
		{Name: "token iCal", Method: "GET", Path: p + "?token=" + bjtest.IcalToken},
		{Name: "token iCal con spazi", Method: "GET", Path: p + "?token=%20" + bjtest.IcalToken + "%20"},
		{Name: "token doppio", Method: "GET", Path: p + "?token=" + bjtest.IcalToken + "&token=" + bjtest.IcalToken},
		{Name: "JWT dello studente", Method: "GET", Path: p, Who: "studente"},
		{Name: "token corto e JWT", Method: "GET", Path: p + "?token=abc", Who: "studente"},
		{Name: "JWT dell'admin (calendario vuoto)", Method: "GET", Path: p, Who: "admin"},
		{Name: "JWT dell'admin in attesa", Method: "GET", Path: p, Who: "pending"},
		{Name: "JWT di un utente disattivato", Method: "GET", Path: p, Who: "docente2"},
	}
	bjtest.Run(t, node, g, casi, nil)
}
