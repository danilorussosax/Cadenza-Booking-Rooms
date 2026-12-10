package bookingsreadapi_test

import (
	"context"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
)

// seedPrenotazioni: struttura minima, utenti con gli id del seed E2E e
// prenotazioni attorno a mercoledì 11 marzo 2026 (Roma = UTC+1), con i casi
// di soft delete: prenotazione, utente, aula, edificio, concerto, quota e
// attrezzatura cancellati.
const seedPrenotazioni = `
INSERT INTO institutes (id, name, city, "createdAt", "updatedAt")
VALUES (1, 'Conservatorio', 'Roma', now(), now());
INSERT INTO buildings (id, "instituteId", name, floors, "createdAt", "updatedAt", "deletedAt")
VALUES (1, 1, 'Edificio A', '["Terra"]', now(), now(), NULL),
       (2, 1, 'Edificio chiuso', '[]', now(), now(), now());
INSERT INTO rooms (id, "buildingId", name, floor, type, "qrToken", "createdAt", "updatedAt", "deletedAt")
VALUES (1, 1, 'Aula 101', 'Terra', 'studio', 'segreto-qr-101', now(), now(), NULL),
       (2, 1, 'Sala concerti', 'Terra', 'aula_concerti', 'segreto-qr-2', now(), now(), NULL),
       (3, 2, 'Aula orfana', 'Terra', 'classe', NULL, now(), now(), NULL),
       (4, 1, 'Aula eliminata', 'Terra', 'studio', NULL, now(), now(), now());
INSERT INTO equipment (id, "roomId", name, type, "createdAt", "updatedAt", "deletedAt")
VALUES (1, 1, 'Steinway', 'pianoforte_a_coda', now(), now(), NULL),
       (2, 1, 'Leggio', 'leggio', now(), now(), NULL),
       (3, 1, 'Leggio rotto', 'leggio', now(), now(), now()),
       (4, 3, 'Organo', 'organo', now(), now(), NULL);

INSERT INTO users (id, email, "firstName", "lastName", role, status, matricola, "createdAt", "updatedAt", "deletedAt")
VALUES (1, 'admin@test.local', 'Admin', 'E2E', 'admin', 'approved', NULL, now(), now(), NULL),
       (2, 'studente@test.local', 'Stud', 'Ente', 'studente', 'approved', 'STU001', now(), now(), NULL),
       (3, 'docente@test.local', 'Doc', 'Approved', 'docente', 'approved', NULL, now(), now(), NULL),
       (4, 'ex@test.local', 'Ex', 'Utente', 'studente', 'approved', 'STU004', now(), now(), now());

INSERT INTO bookings (id, "userId", "roomId", "startTime", "endTime", purpose, type, status, origin, "cancelledAt", "checkInToken", "createdAt", "updatedAt", "deletedAt")
VALUES
  (1, 2, 1, '2026-03-11T09:00:00Z', '2026-03-11T10:30:00Z', 'Studio', 'studio_individuale', 'confirmed', 'manual', NULL, 'token-morto', now(), now(), NULL),
  (2, 3, 2, '2026-03-11T14:00:00Z', '2026-03-11T16:00:00Z', 'Recital', 'concerto', 'confirmed', 'manual', NULL, NULL, now(), now(), NULL),
  (3, 2, 2, '2026-03-09T08:00:00Z', '2026-03-09T09:00:00Z', NULL, 'prova', 'cancelled', 'manual', '2026-03-08T10:00:00.123Z', NULL, now(), now(), NULL),
  (4, 2, 1, '2026-03-12T08:00:00Z', '2026-03-12T10:00:00Z', NULL, 'studio_individuale', 'pending_approval', 'manual', NULL, NULL, now(), now(), NULL),
  (5, 2, 4, '2026-03-13T08:00:00Z', '2026-03-13T09:00:00Z', NULL, 'studio_individuale', 'confirmed', 'manual', NULL, NULL, now(), now(), NULL),
  (6, 4, 1, '2026-03-10T08:00:00Z', '2026-03-10T09:00:00Z', NULL, 'studio_individuale', 'confirmed', 'manual', NULL, NULL, now(), now(), NULL),
  (7, 2, 1, '2026-03-10T12:00:00Z', '2026-03-10T13:00:00Z', NULL, 'studio_individuale', 'confirmed', 'manual', NULL, NULL, now(), now(), now()),
  (8, 2, 3, '2026-03-14T08:00:00Z', '2026-03-14T09:00:00Z', NULL, 'studio_individuale', 'confirmed', 'manual', NULL, NULL, now(), now(), NULL),
  (9, 2, 1, '2026-03-11T15:00:00Z', '2026-03-11T16:00:00Z', NULL, 'lezione', 'confirmed', 'monte_ore', NULL, NULL, now(), now(), NULL),
  (10, 3, 2, '2026-03-15T18:00:00Z', '2026-03-15T20:00:00Z', NULL, 'concerto', 'confirmed', 'manual', NULL, NULL, now(), now(), NULL),
  (11, 2, 2, '2026-03-16T08:00:00Z', '2026-03-16T09:00:00Z', NULL, 'studio_individuale', 'confirmed', 'manual', NULL, NULL, now(), now(), NULL);

INSERT INTO concert_info (id, "bookingId", title, performers, "createdAt", "updatedAt", "deletedAt")
VALUES (1, 2, 'Recital di primavera', 'Quartetto', now(), now(), NULL),
       (2, 10, 'Concerto annullato', NULL, now(), now(), now());

INSERT INTO booking_rules (id, role, "maxHoursPerWeek", "maxHoursPerDay", "createdAt", "updatedAt")
VALUES (1, 'studente', 10, 4, now(), now()),
       (2, 'admin', 100, 12, now(), now());

INSERT INTO booking_quotas (id, role, "scopeKind", "scopeValue", "maxHoursPerWeek", "maxHoursPerDay", "isActive", "createdAt", "updatedAt", "deletedAt")
VALUES (1, 'studente', 'global', '*', 8, 0, true, now(), now(), NULL),
       (2, 'studente', 'roomType', 'studio', 5, 1, true, now(), now(), NULL),
       (3, 'studente', 'equipmentType', 'pianoforte_a_coda', 2, 0, true, now(), now(), NULL),
       (4, 'studente', 'room', '1', 3, 0, true, now(), now(), NULL),
       (5, 'studente', 'roomType', 'classe', 1, 0, false, now(), now(), NULL),
       (6, 'studente', 'equipmentType', 'leggio', 1, 0, true, now(), now(), now()),
       (7, 'docente', 'global', '*', 1, 1, true, now(), now(), NULL),
       (8, 'studente', 'equipmentType', 'organo', 0, 2, true, now(), now(), NULL);
`

// Mercoledì 11 marzo 2026, 13:00 a Roma.
var adesso = time.Date(2026, 3, 11, 12, 0, 0, 0, time.UTC)

func TestIntegrazioneListaPrenotazioni(t *testing.T) {
	env := newEnv(t, adesso, seedPrenotazioni)

	t.Run("forma, include, header e ordine", func(t *testing.T) {
		res := env.get(t, "/api/bookings", auth.RoleStudente)
		if res.status != http.StatusOK {
			t.Fatalf("stato %d: %s", res.status, res.body)
		}
		for h, want := range map[string]string{
			"X-Total-Count": "10", "X-Limit": "100", "X-Offset": "0",
			"Access-Control-Expose-Headers": "X-Total-Count, X-Limit, X-Offset",
		} {
			if got := res.header.Get(h); got != want {
				t.Errorf("%s = %q, atteso %q", h, got, want)
			}
		}
		if strings.Contains(string(res.body), "segreto-qr") || strings.Contains(string(res.body), "token-morto") {
			t.Fatal("la risposta contiene qrToken o checkInToken")
		}
		body := env.getJSON(t, "/api/bookings", auth.RoleStudente, http.StatusOK)
		if cfg := asMap(t, body["checkInConfig"]); cfg["earlyMinutes"] != 5.0 || cfg["graceMinutes"] != 15.0 {
			t.Errorf("checkInConfig = %v", cfg)
		}
		items := list(t, body, "bookings")
		// La 7 è cancellata (deletedAt); visibili a tutti anche quelle altrui.
		if got, want := ids(items), []int{3, 6, 1, 2, 9, 4, 5, 8, 10, 11}; !reflect.DeepEqual(got, want) {
			t.Fatalf("ordine %v, atteso %v", got, want)
		}
		byID := map[int]map[string]any{}
		for _, it := range items {
			byID[int(it["id"].(float64))] = it
			expectExactKeys(t, "booking", it, bookingKeys, []string{"user", "room", "concertInfo"})
		}
		b1 := byID[1]
		if b1["startTime"] != "2026-03-11T09:00:00.000Z" || b1["status"] != "confirmed" || b1["origin"] != "manual" {
			t.Errorf("booking 1 = %v", b1)
		}
		user := asMap(t, b1["user"])
		if !reflect.DeepEqual(user, map[string]any{"id": 2.0, "firstName": "Stud", "lastName": "Ente",
			"email": "studente@test.local", "role": "studente", "matricola": "STU001"}) {
			t.Errorf("user = %v", user)
		}
		room := asMap(t, b1["room"])
		expectExactKeys(t, "room", room, roomKeys, []string{"building"})
		building := asMap(t, room["building"])
		expectExactKeys(t, "building", building, buildingKeys, []string{"institute"})
		expectExactKeys(t, "institute", asMap(t, building["institute"]), instituteKeys)
		if b1["concertInfo"] != nil {
			t.Errorf("concertInfo di una prenotazione senza concerto = %v", b1["concertInfo"])
		}
		if ci := asMap(t, byID[2]["concertInfo"]); !reflect.DeepEqual(ci, map[string]any{"title": "Recital di primavera"}) {
			t.Errorf("concertInfo = %v", ci)
		}
		if byID[3]["cancelledAt"] != "2026-03-08T10:00:00.123Z" {
			t.Errorf("cancelledAt = %v", byID[3]["cancelledAt"])
		}
		// Include cancellati → null.
		if byID[10]["concertInfo"] != nil {
			t.Errorf("concerto cancellato: %v", byID[10]["concertInfo"])
		}
		if byID[5]["room"] != nil {
			t.Errorf("aula cancellata: %v", byID[5]["room"])
		}
		if byID[6]["user"] != nil {
			t.Errorf("utente cancellato: %v", byID[6]["user"])
		}
		if r8 := asMap(t, byID[8]["room"]); r8["building"] != nil {
			t.Errorf("edificio cancellato: %v", r8["building"])
		}
	})

	casi := []struct {
		path string
		role string
		want []int
	}{
		{"/api/bookings?roomId=2", auth.RoleStudente, []int{3, 2, 10, 11}},
		{"/api/bookings?roomId=2abc", auth.RoleStudente, []int{3, 2, 10, 11}},
		{"/api/bookings?roomId=abc", auth.RoleStudente, []int{3, 6, 1, 2, 9, 4, 5, 8, 10, 11}},
		{"/api/bookings?roomId=99999999999999", auth.RoleStudente, []int{}},
		{"/api/bookings?status=cancelled", auth.RoleStudente, []int{3}},
		{"/api/bookings?status=inesistente", auth.RoleStudente, []int{}},
		{"/api/bookings?status=confirmed&status=cancelled", auth.RoleStudente, []int{}},
		{"/api/bookings?from=2026-03-11T00:00:00.000Z&to=2026-03-12T23:59:59.999Z", auth.RoleStudente, []int{1, 2, 9, 4}},
		{"/api/bookings?from=2026-03-14", auth.RoleStudente, []int{8, 10, 11}},
		{"/api/bookings?from=domani", auth.RoleStudente, []int{3, 6, 1, 2, 9, 4, 5, 8, 10, 11}},
		{"/api/bookings?to=2026-03-10T10:00", auth.RoleStudente, []int{3, 6}}, // 10:00 a Roma = 09:00Z
		{"/api/bookings?from=-100000-01-01T00:00:00Z", auth.RoleStudente, []int{3, 6, 1, 2, 9, 4, 5, 8, 10, 11}},
		{"/api/bookings?mine=true", auth.RoleDocente, []int{2, 10}},
		{"/api/bookings?mine=true&mine=true", auth.RoleDocente, []int{3, 6, 1, 2, 9, 4, 5, 8, 10, 11}},
		// userId vale solo per l'admin.
		{"/api/bookings?userId=3", auth.RoleStudente, []int{3, 6, 1, 2, 9, 4, 5, 8, 10, 11}},
		{"/api/bookings?userId=3", auth.RoleAdmin, []int{2, 10}},
		{"/api/bookings?userId=4", auth.RoleAdmin, []int{6}},
		{"/api/bookings?mine=true&userId=3", auth.RoleAdmin, []int{}},
		{"/api/bookings/", auth.RoleStudente, []int{3, 6, 1, 2, 9, 4, 5, 8, 10, 11}},
	}
	for _, c := range casi {
		t.Run(c.path+" come "+c.role, func(t *testing.T) {
			body := env.getJSON(t, c.path, c.role, http.StatusOK)
			if got := ids(list(t, body, "bookings")); !reflect.DeepEqual(got, c.want) {
				t.Errorf("id %v, attesi %v", got, c.want)
			}
		})
	}

	t.Run("paginazione", func(t *testing.T) {
		pag := []struct {
			query                string
			want                 []int
			total, limit, offset string
		}{
			{"limit=3", []int{3, 6, 1}, "10", "3", "0"},
			{"limit=3&offset=3", []int{2, 9, 4}, "10", "3", "3"},
			{"limit=3&offset=9", []int{11}, "10", "3", "9"},
			{"limit=3&offset=50", []int{}, "10", "3", "50"},
			{"limit=0&offset=-5", []int{3, 6, 1, 2, 9, 4, 5, 8, 10, 11}, "10", "100", "0"},
			{"limit=9999&offset=999999", []int{}, "10", "500", "100000"},
			{"limit=2.9&roomId=2", []int{3, 2}, "4", "2", "0"},
		}
		for _, p := range pag {
			res := env.get(t, "/api/bookings?"+p.query, auth.RoleStudente)
			if res.status != http.StatusOK {
				t.Fatalf("%s: stato %d", p.query, res.status)
			}
			body := env.getJSON(t, "/api/bookings?"+p.query, auth.RoleStudente, http.StatusOK)
			if got := ids(list(t, body, "bookings")); !reflect.DeepEqual(got, p.want) {
				t.Errorf("%s: id %v, attesi %v", p.query, got, p.want)
			}
			if a, b, c := res.header.Get("X-Total-Count"), res.header.Get("X-Limit"), res.header.Get("X-Offset"); a != p.total || b != p.limit || c != p.offset {
				t.Errorf("%s: header %s/%s/%s, attesi %s/%s/%s", p.query, a, b, c, p.total, p.limit, p.offset)
			}
		}
	})

	t.Run("senza login 401", func(t *testing.T) {
		if res := env.get(t, "/api/bookings", ""); res.status != http.StatusUnauthorized {
			t.Errorf("stato %d", res.status)
		}
	})
}

func TestIntegrazioneDettaglioPrenotazione(t *testing.T) {
	env := newEnv(t, adesso, seedPrenotazioni)

	t.Run("proprietario: user senza matricola, room con equipment", func(t *testing.T) {
		body := env.getJSON(t, "/api/bookings/1", auth.RoleStudente, http.StatusOK)
		b := asMap(t, body["booking"])
		expectExactKeys(t, "booking", b, bookingKeys, []string{"user", "room"})
		if !reflect.DeepEqual(asMap(t, b["user"]), map[string]any{"id": 2.0, "firstName": "Stud",
			"lastName": "Ente", "email": "studente@test.local", "role": "studente"}) {
			t.Errorf("user = %v", b["user"])
		}
		room := asMap(t, b["room"])
		expectExactKeys(t, "room", room, roomKeys, []string{"building", "equipment"})
		eq := list(t, room, "equipment")
		if got := ids(eq); !reflect.DeepEqual(got, []int{2, 1}) { // per nome; il cancellato manca
			t.Errorf("equipment %v", got)
		}
		expectExactKeys(t, "equipment", eq[0], equipmentKeys)
		expectExactKeys(t, "institute", asMap(t, asMap(t, room["building"])["institute"]), instituteKeys)
	})

	t.Run("aula senza attrezzature: equipment vuoto", func(t *testing.T) {
		b := asMap(t, env.getJSON(t, "/api/bookings/2", auth.RoleDocente, http.StatusOK)["booking"])
		if eq := list(t, asMap(t, b["room"]), "equipment"); len(eq) != 0 {
			t.Errorf("equipment %v", eq)
		}
	})

	t.Run("admin vede tutto, anche con include cancellati", func(t *testing.T) {
		b := asMap(t, env.getJSON(t, "/api/bookings/5", auth.RoleAdmin, http.StatusOK)["booking"])
		if b["room"] != nil {
			t.Errorf("room = %v", b["room"])
		}
		b = asMap(t, env.getJSON(t, "/api/bookings/6", auth.RoleAdmin, http.StatusOK)["booking"])
		if b["user"] != nil {
			t.Errorf("user = %v", b["user"])
		}
		b = asMap(t, env.getJSON(t, "/api/bookings/8", auth.RoleAdmin, http.StatusOK)["booking"])
		if room := asMap(t, b["room"]); room["building"] != nil || len(list(t, room, "equipment")) != 1 {
			t.Errorf("room = %v", room)
		}
	})

	errori := []struct {
		path, role string
		status     int
		code       string
		msg        string
	}{
		{"/api/bookings/1", auth.RoleDocente, 403, "FORBIDDEN", "Non autorizzato"},
		{"/api/bookings/2", auth.RoleStudente, 403, "FORBIDDEN", "Non autorizzato"},
		{"/api/bookings/999", auth.RoleStudente, 404, "NOT_FOUND", "Prenotazione non trovata"},
		{"/api/bookings/7", auth.RoleAdmin, 404, "NOT_FOUND", "Prenotazione non trovata"}, // cancellata
		{"/api/bookings/abc", auth.RoleStudente, 404, "NOT_FOUND", "Prenotazione non trovata"},
		{"/api/bookings/0", auth.RoleStudente, 404, "NOT_FOUND", "Prenotazione non trovata"},
		{"/api/bookings/-1", auth.RoleStudente, 404, "NOT_FOUND", "Prenotazione non trovata"},
		{"/api/bookings/1.5", auth.RoleStudente, 404, "NOT_FOUND", "Prenotazione non trovata"},
		{"/api/bookings/99999999999", auth.RoleAdmin, 404, "NOT_FOUND", "Prenotazione non trovata"},
		{"/api/bookings/pending", auth.RoleAdmin, 404, "NOT_FOUND", "Prenotazione non trovata"},
		{"/api/bookings/1", "", 401, "", "Token mancante"},
	}
	for _, e := range errori {
		t.Run(fmt.Sprintf("%s come %q", e.path, e.role), func(t *testing.T) {
			body := env.getJSON(t, e.path, e.role, e.status)
			if body["error"] != e.msg || (e.code != "" && body["code"] != e.code) {
				t.Errorf("corpo %v", body)
			}
		})
	}

	t.Run("id in forme che Number() accetta", func(t *testing.T) {
		for _, p := range []string{"/api/bookings/0x1", "/api/bookings/1e0", "/api/bookings/1.0", "/api/bookings/%201"} {
			b := asMap(t, env.getJSON(t, p, auth.RoleStudente, http.StatusOK)["booking"])
			if b["id"] != 1.0 {
				t.Errorf("%s: id %v", p, b["id"])
			}
		}
	})
}

func TestIntegrazioneDisponibilita(t *testing.T) {
	env := newEnv(t, adesso, seedPrenotazioni)
	casi := []struct {
		path string
		date string
		want []int
	}{
		{"/api/bookings/availability/1", "2026-03-11", []int{1, 9}},
		{"/api/bookings/availability/1?date=2026-03-11", "2026-03-11", []int{1, 9}},
		{"/api/bookings/availability/1?date=2026-03-12", "2026-03-12", []int{}},  // solo pending
		{"/api/bookings/availability/1?date=2026-03-10", "2026-03-10", []int{6}}, // la 7 è cancellata
		{"/api/bookings/availability/2?date=2026-03-09", "2026-03-09", []int{}},  // annullata
		{"/api/bookings/availability/2?date=2026-03-11T23:30", "2026-03-11", []int{2}},
		{"/api/bookings/availability/2?date=2026-03-11T23:30:00Z", "2026-03-12", []int{}},
		{"/api/bookings/availability/2?date=boh", "2026-03-11", []int{2}},
		{"/api/bookings/availability/2abc?date=2026-03-15", "2026-03-15", []int{10}},
		{"/api/bookings/availability/4?date=2026-03-13", "2026-03-13", []int{5}}, // aula cancellata
	}
	for _, c := range casi {
		t.Run(c.path, func(t *testing.T) {
			body := env.getJSON(t, c.path, auth.RoleStudente, http.StatusOK)
			if body["date"] != c.date {
				t.Errorf("date %v, attesa %s", body["date"], c.date)
			}
			items := list(t, body, "bookings")
			if got := ids(items); !reflect.DeepEqual(got, c.want) {
				t.Errorf("id %v, attesi %v", got, c.want)
			}
			for _, it := range items {
				expectExactKeys(t, "booking", it, bookingKeys, []string{"user"})
			}
		})
	}
	t.Run("include user ridotto, null se cancellato", func(t *testing.T) {
		items := list(t, env.getJSON(t, "/api/bookings/availability/1?date=2026-03-11", auth.RoleDocente, http.StatusOK), "bookings")
		if !reflect.DeepEqual(asMap(t, items[0]["user"]), map[string]any{"id": 2.0, "firstName": "Stud", "lastName": "Ente", "role": "studente"}) {
			t.Errorf("user = %v", items[0]["user"])
		}
		items = list(t, env.getJSON(t, "/api/bookings/availability/1?date=2026-03-10", auth.RoleDocente, http.StatusOK), "bookings")
		if items[0]["user"] != nil {
			t.Errorf("user cancellato = %v", items[0]["user"])
		}
	})
	t.Run("roomId non numerico 400", func(t *testing.T) {
		body := env.getJSON(t, "/api/bookings/availability/abc", auth.RoleStudente, http.StatusBadRequest)
		if !reflect.DeepEqual(body, map[string]any{"error": "roomId non valido"}) {
			t.Errorf("corpo %v", body)
		}
	})
}

func TestIntegrazioneUsageMe(t *testing.T) {
	env := newEnv(t, adesso, seedPrenotazioni)

	t.Run("studente con regola e quote", func(t *testing.T) {
		got := env.getJSON(t, "/api/bookings/usage/me", auth.RoleStudente, http.StatusOK)
		// Settimana 9–15 marzo: prenotazioni 1 (90'), 5 (60', aula cancellata),
		// 8 (60', aula di un edificio cancellato) = 210' = 3,5 h. Escluse:
		// 3 annullata, 4 in attesa, 7 cancellata, 9 dal monte ore, 11 della
		// settimana dopo. Oggi: la 1 = 1,5 h.
		want := map[string]any{
			"unlimited": false,
			"weekly": map[string]any{"max": 10.0, "usedHours": 3.5, "remainingHours": 6.5,
				"periodFrom": "2026-03-09", "periodTo": "2026-03-15"},
			"daily": map[string]any{"max": 4.0, "usedHours": 1.5, "remainingHours": 2.5},
			"global": []any{map[string]any{"id": 1.0, "scopeKind": "global", "scopeValue": nil,
				"maxHoursPerWeek": 8.0, "maxHoursPerDay": 0.0, "usedHoursWeek": 3.5, "usedHoursDay": 0.0,
				"remainingHoursWeek": 4.5, "remainingHoursDay": nil}},
			// Aula 101 è "studio": solo la 1 (l'aula 4 è cancellata).
			"byRoomType": []any{map[string]any{"id": 2.0, "scopeKind": "roomType", "scopeValue": "studio",
				"maxHoursPerWeek": 5.0, "maxHoursPerDay": 1.0, "usedHoursWeek": 1.5, "usedHoursDay": 1.5,
				"remainingHoursWeek": 3.5, "remainingHoursDay": 0.0}},
			"byEquipment": []any{
				map[string]any{"id": 3.0, "scopeKind": "equipmentType", "scopeValue": "pianoforte_a_coda",
					"maxHoursPerWeek": 2.0, "maxHoursPerDay": 0.0, "usedHoursWeek": 1.5, "usedHoursDay": 0.0,
					"remainingHoursWeek": 0.5, "remainingHoursDay": nil},
				// Organo nell'aula 3 (prenotazione 8, sabato): nulla oggi.
				map[string]any{"id": 8.0, "scopeKind": "equipmentType", "scopeValue": "organo",
					"maxHoursPerWeek": 0.0, "maxHoursPerDay": 2.0, "usedHoursWeek": 0.0, "usedHoursDay": 0.0,
					"remainingHoursWeek": nil, "remainingHoursDay": 2.0},
			},
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("usage\n%v\natteso\n%v", got, want)
		}
	})

	t.Run("admin illimitato", func(t *testing.T) {
		got := env.getJSON(t, "/api/bookings/usage/me", auth.RoleAdmin, http.StatusOK)
		weekly := asMap(t, got["weekly"])
		if got["unlimited"] != true || weekly["max"] != 100.0 || weekly["remainingHours"] != nil ||
			asMap(t, got["daily"])["remainingHours"] != nil {
			t.Errorf("usage admin %v", got)
		}
	})

	t.Run("docente senza regola", func(t *testing.T) {
		got := env.getJSON(t, "/api/bookings/usage/me", auth.RoleDocente, http.StatusOK)
		weekly, daily := asMap(t, got["weekly"]), asMap(t, got["daily"])
		// Docente: la 2 (oggi, 2 h) e la 10 (domenica, 2 h).
		if weekly["max"] != nil || weekly["remainingHours"] != nil || weekly["usedHours"] != 4.0 ||
			daily["usedHours"] != 2.0 || daily["max"] != nil {
			t.Errorf("usage docente %v", got)
		}
		g := list(t, got, "global")
		if len(g) != 1 || g[0]["usedHoursDay"] != 2.0 || g[0]["remainingHoursDay"] != 0.0 || g[0]["remainingHoursWeek"] != 0.0 {
			t.Errorf("global %v", g)
		}
	})
}

// Il numero di query non dipende dal numero di prenotazioni.
func TestIntegrazioneNumeroQueryCostante(t *testing.T) {
	env := newEnv(t, adesso, seedPrenotazioni)
	count := func(path, role string) int64 {
		t.Helper()
		before := env.db.n.Load()
		env.getJSON(t, path, role, http.StatusOK)
		return env.db.n.Load() - before
	}
	paths := []struct{ path, role string }{
		{"/api/bookings", auth.RoleStudente},
		{"/api/bookings/availability/2?date=2026-03-11", auth.RoleStudente},
		{"/api/bookings/usage/me", auth.RoleStudente},
	}
	before := make([]int64, len(paths))
	for i, p := range paths {
		before[i] = count(p.path, p.role)
	}
	if before[0] != 7 {
		t.Errorf("lista: %d query, attese 7", before[0])
	}

	// 60 prenotazioni in più, su aule, utenti e giorni diversi (2–9 marzo),
	// più 8 nella Sala concerti l'11 marzo prima del recital delle 14.
	var sb strings.Builder
	sb.WriteString(`SELECT setval('bookings_id_seq', 100); INSERT INTO bookings ("userId", "roomId", "startTime", "endTime", status, origin, "createdAt", "updatedAt") VALUES `)
	add := func(first bool, user, room int, start time.Time) {
		if !first {
			sb.WriteString(",")
		}
		fmt.Fprintf(&sb, "(%d, %d, '%s', '%s', 'confirmed', 'manual', now(), now())",
			user, room, start.Format(time.RFC3339), start.Add(30*time.Minute).Format(time.RFC3339))
	}
	for i := range 60 {
		add(i == 0, 2+i%2, 1+i%3, time.Date(2026, 3, 2+i/8, 6+i%8, 0, 0, 0, time.UTC))
	}
	for i := range 8 {
		add(false, 2+i%2, 2, time.Date(2026, 3, 11, 6+i, 0, 0, 0, time.UTC))
	}
	if _, err := env.pool.Exec(context.Background(), sb.String()); err != nil {
		t.Fatal(err)
	}
	for i, p := range paths {
		if after := count(p.path, p.role); after != before[i] {
			t.Errorf("%s: %d query con poche prenotazioni, %d con molte", p.path, before[i], after)
		}
	}
	if n := count("/api/bookings/1", auth.RoleStudente); n != 6 {
		t.Errorf("dettaglio: %d query, attese 6", n)
	}
}
