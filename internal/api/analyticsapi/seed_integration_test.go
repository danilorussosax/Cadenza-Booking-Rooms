package analyticsapi_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/analyticsapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit/confronto"
)

// Dati di prova delle statistiche: gli utenti di confronto.SeedUsers più
// un utente cancellato (6) e uno senza matricola (7); due edifici (il 2
// cancellato) e cinque aule (la 3 nell'edificio cancellato, la 4
// cancellata, la 2 con virgola e virgolette nel nome per il CSV).
//
// Prenotazioni fisse a marzo 2026, scelte per i bordi:
//   - 3: domenica 8 marzo 23:30 UTC = lunedì 00:30 a Roma, domenica 19:30
//     a New York (giorno del cambio d'ora negli USA);
//   - 4 e 5: la notte del cambio d'ora in Europa (29 marzo);
//   - 11: 28 febbraio 23:15 UTC = 1° marzo a Roma (dentro il periodo di
//     marzo solo a Roma); 12: 31 marzo 22:30 UTC = 1° aprile a Roma (dentro
//     solo a New York);
//   - stati: annullata, auto-cancellata (anche una confermata con
//     autoCancelledAt), in attesa di approvazione, no_show, cancellata logicamente;
//   - 5 dura 25 minuti e 30 secondi (minuti non interi);
//   - aula e utente cancellati (9), aula di un edificio cancellato (10).
//
// Più prenotazioni relative a now (ultime 8 settimane) per il trend e il
// periodo di default.
func seedSQL(now time.Time) string {
	var b strings.Builder
	b.WriteString(confronto.SeedUsers)
	b.WriteString(`
UPDATE users SET matricola = 'STU001' WHERE id = 2;
UPDATE users SET matricola = 'DOC,01' WHERE id = 3;
INSERT INTO users (id, email, "firstName", "lastName", role, status, "isActive", matricola, "createdAt", "updatedAt", "deletedAt") VALUES
  (6, 'ex@test.local', 'Ex', 'Utente', 'studente', 'approved', true, 'EX001', '2026-01-01', '2026-01-01', '2026-02-01'),
  (7, 'senza@test.local', 'Senza', 'Matricola', 'docente', 'approved', true, NULL, '2026-01-01', '2026-01-01', NULL);
SELECT setval('users_id_seq', 7);
INSERT INTO buildings (id, "instituteId", name, "createdAt", "updatedAt", "deletedAt") VALUES
  (1, 1, 'Sede Centrale', '2026-01-01', '2026-01-01', NULL),
  (2, 1, 'Sede Vecchia', '2026-01-01', '2026-01-01', '2026-02-01');
SELECT setval('buildings_id_seq', 2);
INSERT INTO rooms (id, "buildingId", name, floor, "createdAt", "updatedAt", "deletedAt") VALUES
  (1, 1, 'Aula 1', 'Piano Terra', '2026-01-01', '2026-01-01', NULL),
  (2, 1, 'Aula, "Grande"', 'Primo', '2026-01-01', '2026-01-01', NULL),
  (3, 2, 'Aula Vecchia', 'Terra', '2026-01-01', '2026-01-01', NULL),
  (4, 1, 'Aula Rimossa', 'Secondo', '2026-01-01', '2026-01-01', '2026-02-01'),
  (5, 1, 'Sala Concerti', 'Terra', '2026-01-01', '2026-01-01', NULL);
SELECT setval('rooms_id_seq', 5);
`)
	type bk struct {
		id                  int
		start               string
		dur                 string
		status              string
		autoCancel, deleted bool
		user, room          int
	}
	fixed := []bk{
		{1, "2026-03-02 08:00:00+00", "60 minutes", "confirmed", false, false, 2, 1},
		{2, "2026-03-02 09:30:00+00", "90 minutes", "confirmed", false, false, 3, 1},
		{3, "2026-03-08 23:30:00+00", "45 minutes", "confirmed", false, false, 2, 2},
		{4, "2026-03-29 00:30:00+00", "50 minutes", "confirmed", false, false, 5, 2},
		{5, "2026-03-29 01:30:00+00", "1530 seconds", "confirmed", false, false, 5, 5},
		{6, "2026-03-10 14:00:00+00", "120 minutes", "no_show", false, false, 2, 1},
		{7, "2026-03-11 14:00:00+00", "60 minutes", "cancelled", true, false, 2, 1},
		{8, "2026-03-12 14:00:00+00", "60 minutes", "confirmed", false, true, 3, 1},
		{9, "2026-03-13 10:00:00+00", "200 minutes", "confirmed", false, false, 6, 4},
		{10, "2026-03-14 10:00:00+00", "75 minutes", "confirmed", false, false, 7, 3},
		{11, "2026-02-28 23:15:00+00", "30 minutes", "confirmed", false, false, 3, 5},
		{12, "2026-03-31 22:30:00+00", "60 minutes", "confirmed", false, false, 2, 5},
		{13, "2026-03-20 10:00:00+00", "60 minutes", "pending_approval", false, false, 3, 1},
		{14, "2026-03-21 10:00:00+00", "60 minutes", "confirmed", true, false, 5, 2},
	}
	// Ultime 8 settimane: una ogni 5 giorni alle 10:00 UTC, più una la
	// domenica sera tardi (UTC) della settimana scorsa.
	day := time.Date(now.Year(), now.Month(), now.Day(), 10, 0, 0, 0, time.UTC)
	id := 100
	for i := 1; i <= 11; i++ {
		start := day.AddDate(0, 0, -5*i)
		fixed = append(fixed, bk{id, start.Format("2006-01-02 15:04:05+00"), fmt.Sprintf("%d minutes", 30+7*i), "confirmed", i%4 == 0, false, 2 + i%2, 1 + i%2})
		id++
	}
	sunday := day.AddDate(0, 0, -int(day.Weekday())-7)
	fixed = append(fixed, bk{id, time.Date(sunday.Year(), sunday.Month(), sunday.Day(), 23, 10, 0, 0, time.UTC).Format("2006-01-02 15:04:05+00"),
		"40 minutes", "confirmed", false, false, 7, 5})

	b.WriteString(`INSERT INTO bookings (id, "userId", "roomId", "startTime", "endTime", status, "autoCancelledAt", "createdAt", "updatedAt", "deletedAt") VALUES` + "\n")
	for i, x := range fixed {
		auto, del := "NULL", "NULL"
		if x.autoCancel {
			auto = fmt.Sprintf("'%s'::timestamptz + interval '15 minutes'", x.start)
		}
		if x.deleted {
			del = "'2026-01-02'"
		}
		sep := ","
		if i == len(fixed)-1 {
			sep = ";"
		}
		fmt.Fprintf(&b, "  (%d, %d, %d, '%s', '%s'::timestamptz + interval '%s', '%s', %s, '2026-01-01', '2026-01-01', %s)%s\n",
			x.id, x.user, x.room, x.start, x.start, x.dur, x.status, auto, del, sep)
	}
	b.WriteString("SELECT setval('bookings_id_seq', 1000);\n")
	return b.String()
}

// newGoEnv è la 2.0 con le rotte di analyticsapi nel fuso loc.
func newGoEnv(t *testing.T, loc *time.Location, seed string) *confronto.GoEnv {
	t.Helper()
	return confronto.NewGoEnv(t, func(mux *http.ServeMux, authenticate func(http.Handler) http.Handler) {
		analyticsapi.Register(mux, analyticsapi.Deps{Authenticate: authenticate, Location: loc})
	}, seed)
}

func mustLoc(t testing.TB, name string) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation(name)
	if err != nil {
		t.Fatal(err)
	}
	return loc
}
