package publicapi_test

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit/confronto"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/publicapi"
)

// seedOraLegale: domenica 29 marzo 2026, il giorno del passaggio all'ora
// legale a Roma (02:00 → 03:00). Due aule con gli stessi minuti nella
// settimana (pari merito: vince l'ordine fisico delle righe).
const seedOraLegale = confronto.SeedUsers + `
INSERT INTO buildings (id, "instituteId", name, floors, "createdAt", "updatedAt") VALUES (1, 1, 'Edificio A', '[]', '2026-01-01', '2026-01-01');
INSERT INTO rooms (id, "buildingId", name, floor, "isBookable", "createdAt", "updatedAt") VALUES
  (1, 1, 'Zeta', 'T', true, '2026-01-01', '2026-01-01'),
  (2, 1, 'Alfa', 'T', true, '2026-01-01', '2026-01-01');
INSERT INTO bookings (id, "userId", "roomId", "startTime", "endTime", type, status, "createdAt", "updatedAt") VALUES
  (1, 3, 1, '2026-03-28T23:30:00Z', '2026-03-29T01:30:00Z', 'lezione', 'confirmed', '2026-01-01', '2026-01-01'),
  (2, 2, 2, '2026-03-29T07:30:00Z', '2026-03-29T09:30:00Z', 'prova', 'confirmed', '2026-01-01', '2026-01-01'),
  (3, 3, 1, '2026-03-29T12:00:00Z', '2026-03-29T13:00:00Z', 'concerto', 'confirmed', '2026-01-01', '2026-01-01'),
  (4, 3, 2, '2026-03-29T11:00:00Z', '2026-03-29T12:00:00Z', 'concerto', 'confirmed', '2026-01-01', '2026-01-01');
`

func TestIntegrazionePubblico(t *testing.T) {
	now := time.Date(2026, 3, 29, 8, 0, 0, 0, time.UTC) // 10:00 a Roma
	env := confronto.NewGoEnv(t, func(mux *http.ServeMux, _ func(http.Handler) http.Handler) {
		publicapi.Register(mux, publicapi.Deps{Now: func() time.Time { return now }})
	}, seedOraLegale)

	var stats struct {
		Today struct {
			Bookings, InUse, RoomsTotal int
			Hours, OccupancyPct         float64
		}
		TopRooms []struct {
			ID      int
			Minutes float64
		}
		ByType []struct {
			Type  string
			Count int
		}
		BookingsByHour []struct{ Hour, Count int }
		NextConcert    *struct{ StartTime string }
	}
	res := env.Do(t, "GET", "/api/public/stats", "", nil)
	if res.Status != http.StatusOK {
		t.Fatalf("stats: %d %s", res.Status, res.Body)
	}
	if err := json.Unmarshal(res.Body, &stats); err != nil {
		t.Fatal(err)
	}
	if stats.Today.Bookings != 4 || stats.Today.InUse != 1 || stats.Today.RoomsTotal != 2 ||
		stats.Today.Hours != 6 || stats.Today.OccupancyPct != 50 {
		t.Errorf("oggi: %+v", stats.Today)
	}
	// Pari merito a 180 minuti: prima l'aula della prima riga (Zeta).
	if len(stats.TopRooms) != 2 || stats.TopRooms[0].ID != 1 || stats.TopRooms[1].ID != 2 {
		t.Errorf("topRooms: %+v", stats.TopRooms)
	}
	if len(stats.ByType) != 3 || stats.ByType[0].Type != "concerto" || stats.ByType[1].Type != "lezione" {
		t.Errorf("byType: %+v", stats.ByType)
	}
	// Prova 09:30–11:30 ora legale: fasce 9, 10, 11.
	hours := map[int]int{}
	for _, h := range stats.BookingsByHour {
		hours[h.Hour] = h.Count
	}
	if hours[9] != 1 || hours[10] != 1 || hours[11] != 1 || hours[12] != 0 || hours[13] != 1 || hours[14] != 1 {
		t.Errorf("fasce: %+v", hours)
	}
	if stats.NextConcert == nil || stats.NextConcert.StartTime != "2026-03-29T11:00:00.000Z" {
		t.Errorf("prossimo concerto: %+v", stats.NextConcert)
	}

	// 14 giorni attraverso il cambio d'ora sono ammessi, 15 no.
	if r := env.Do(t, "GET", "/api/public/agenda?from=2026-03-22&to=2026-04-05", "", nil); r.Status != http.StatusOK {
		t.Errorf("14 giorni: %d %s", r.Status, r.Body)
	}
	if r := env.Do(t, "GET", "/api/public/agenda?from=2026-03-22&to=2026-04-06", "", nil); r.Status != http.StatusBadRequest {
		t.Errorf("15 giorni: %d %s", r.Status, r.Body)
	}
	// Il giorno dell'istituto comincia alle 00:00 di Roma (23:00Z del 28).
	var agenda struct {
		Date      string
		Buildings []struct {
			Rooms []struct {
				ID       int
				Bookings []struct{ ID int }
			}
		}
	}
	r := env.Do(t, "GET", "/api/public/agenda", "", nil)
	if err := json.Unmarshal(r.Body, &agenda); err != nil {
		t.Fatal(err)
	}
	if agenda.Date != "2026-03-29" || len(agenda.Buildings) != 1 || len(agenda.Buildings[0].Rooms) != 2 {
		t.Fatalf("agenda: %s", r.Body)
	}
	// Aule per nome: Alfa (2) poi Zeta (1).
	if rooms := agenda.Buildings[0].Rooms; rooms[0].ID != 2 || len(rooms[1].Bookings) != 2 || rooms[1].Bookings[0].ID != 1 {
		t.Errorf("aule: %s", r.Body)
	}
	if r := env.Do(t, "GET", "/api/public/concerts?days=0", "", nil); string(r.Body) != `{"concerts":[]}` {
		t.Errorf("concerti spenti: %s", r.Body)
	}
}
