package rulesapi_test

import (
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit/confronto"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/rulesapi"
)

// seedRegole è il punto di partenza dei test: regole di admin e studenti
// (manca quella dei docenti), eccezioni di ogni tipo (anche su un'aula
// cancellata), prenotazioni future e passate in vari stati, uno slot del
// Monte Ore che punta a una prenotazione. Marzo 2027: Europe/Rome = UTC+1.
const seedRegole = confronto.SeedUsers + `
INSERT INTO buildings (id, "instituteId", name, "createdAt", "updatedAt") VALUES (1, 1, 'Edificio A', '2026-01-01', '2026-01-01');
INSERT INTO rooms (id, "buildingId", name, floor, "createdAt", "updatedAt", "deletedAt") VALUES
  (1, 1, 'Aula 101', 'Terra', '2026-01-01', '2026-01-01', NULL),
  (2, 1, 'Sala concerti', 'Primo', '2026-01-01', '2026-01-01', NULL),
  (3, 1, 'Aula cancellata', 'Terra', '2026-01-01', '2026-01-01', '2026-01-01');
SELECT setval('rooms_id_seq', 3);

INSERT INTO booking_rules (id, role, "maxActiveBookings", "maxHoursPerWeek", "maxHoursPerDay", "maxBookingDurationMinutes",
  "minBookingDurationMinutes", "maxAdvanceDays", "minAdvanceHours", "cancellationDeadlineHours",
  "minIntervalBetweenBookingsMinutes", "allowRecurring", "allowNightHours", "allowedStartTime", "allowedEndTime", "createdAt", "updatedAt") VALUES
  (1, 'admin', 50, 100, 24, 600, 15, 365, 0, 0, 0, true, true, '00:00', '23:59', '2026-01-01', '2026-01-01'),
  (2, 'studente', 5, 10, 4, 120, 30, 400, 0, 2, 0, false, false, '08:00', '22:00', '2026-01-01', '2026-01-01');
SELECT setval('booking_rules_id_seq', 2);

INSERT INTO booking_rule_exceptions (id, role, "roomId", name, kind, "daysOfWeek", "dateFrom", "dateTo", "startTime", "endTime", "maxHoursInWindow", "isActive", notes, "createdAt", "updatedAt") VALUES
  (1, 'all', NULL, 'Natale', 'block', NULL, '2027-03-01', '2027-03-05', NULL, NULL, NULL, true, NULL, '2026-01-01', '2026-01-01'),
  (2, 'studente', NULL, 'Pausa', 'time_window', '[1,2]', NULL, NULL, '13:00', '14:00', 1, true, 'pranzo', '2026-01-01', '2026-01-01'),
  (3, 'docente', 1, 'Chiusura aula', 'block', '[5]', NULL, NULL, '12:00', '15:00', NULL, true, NULL, '2026-01-01', '2026-01-01'),
  (4, 'studente', 3, 'Aula cancellata', 'block', NULL, NULL, NULL, NULL, NULL, NULL, true, NULL, '2026-01-01', '2026-01-01'),
  (5, 'all', NULL, 'Sera', 'time_window', NULL, NULL, NULL, '20:00', '23:00', 2.5, false, NULL, '2026-01-01', '2026-01-01');
SELECT setval('booking_rule_exceptions_id_seq', 5);

INSERT INTO bookings (id, "userId", "roomId", "startTime", "endTime", purpose, type, status, "checkedInAt", "createdAt", "updatedAt", "deletedAt") VALUES
  (1, 2, 1, '2027-03-02 09:00Z', '2027-03-02 10:00Z', 'Studio', 'studio_individuale', 'confirmed', NULL, '2026-01-01', '2026-01-01', NULL),
  (2, 3, 2, '2027-03-02 13:00Z', '2027-03-02 14:00Z', NULL, 'lezione', 'confirmed', NULL, '2026-01-01', '2026-01-01', NULL),
  (3, 1, 1, '2027-03-03 09:00Z', '2027-03-03 10:00Z', NULL, 'altro', 'confirmed', NULL, '2026-01-01', '2026-01-01', NULL),
  (4, 2, 2, '2027-03-04 09:00Z', '2027-03-04 10:00Z', NULL, 'prova', 'confirmed', '2027-03-04 09:05Z', '2026-01-01', '2026-01-01', NULL),
  (5, 2, 1, '2027-03-02 12:00Z', '2027-03-02 13:00Z', NULL, 'studio_individuale', 'cancelled', NULL, '2026-01-01', '2026-01-01', NULL),
  (6, 3, 1, '2027-03-10 09:00Z', '2027-03-10 10:00Z', NULL, 'lezione', 'confirmed', NULL, '2026-01-01', '2026-01-01', NULL),
  (7, 2, 1, '2025-03-04 09:00Z', '2025-03-04 10:00Z', NULL, 'studio_individuale', 'confirmed', NULL, '2026-01-01', '2026-01-01', NULL),
  (8, 3, 1, '2027-03-05 12:00Z', '2027-03-05 13:00Z', 'Lezione MO', 'lezione', 'confirmed', NULL, '2026-01-01', '2026-01-01', NULL),
  (9, 2, 1, '2027-03-02 15:00Z', '2027-03-02 16:00Z', NULL, 'studio_individuale', 'confirmed', NULL, '2026-01-01', '2026-01-01', '2026-01-01'),
  (10, 3, 3, '2027-03-02 08:00Z', '2027-03-02 09:00Z', NULL, 'lezione', 'confirmed', NULL, '2026-01-01', '2026-01-01', NULL);
SELECT setval('bookings_id_seq', 10);

INSERT INTO monte_ore_proposals (id, "userId", "academicYear", "validFrom", "validTo", "createdAt", "updatedAt") VALUES
  (1, 3, '2026/2027', '2026-11-01', '2027-10-31', '2026-01-01', '2026-01-01');
INSERT INTO monte_ore_slots (id, "proposalId", date, "dayOfWeek", "startTime", "endTime", "roomId", "bookingType", "bookingId", "isActive", "createdAt", "updatedAt") VALUES
  (1, 1, '2027-03-05', 5, '13:00', '14:00', 1, 'lezione', 8, true, '2026-01-01', '2026-01-01'),
  (2, 1, '2027-03-12', 5, '13:00', '14:00', 1, 'lezione', NULL, true, '2026-01-01', '2026-01-01');
`

// tabelleRegole sono le tabelle confrontate dopo ogni richiesta.
var tabelleRegole = []confronto.Table{
	{Name: "booking_rules", Query: `SELECT to_jsonb(t) FROM booking_rules t ORDER BY id`},
	{Name: "booking_rule_exceptions", Query: `SELECT to_jsonb(t) FROM booking_rule_exceptions t ORDER BY id`},
	{Name: "bookings", Query: `SELECT jsonb_build_object('id', id, 'status', status, 'cancelledAt', "cancelledAt", 'cancelReason', "cancelReason", 'updatedAt', "updatedAt") FROM bookings ORDER BY id`},
	{Name: "monte_ore_slots", Query: `SELECT jsonb_build_object('id', id, 'bookingId', "bookingId", 'isActive', "isActive", 'isLocked', "isLocked", 'lockReason', "lockReason", 'updatedAt', "updatedAt") FROM monte_ore_slots ORDER BY id`},
}

var rome = func() *time.Location {
	loc, err := time.LoadLocation("Europe/Rome")
	if err != nil {
		panic(err)
	}
	return loc
}()

func registerRegole(mux *http.ServeMux, authn func(http.Handler) http.Handler) {
	rulesapi.Register(mux, rulesapi.Deps{Authenticate: authn, Location: rome})
}

// TestIntegrazioneConfronto1xRegole confronta le rotte delle regole e delle
// eccezioni con la 1.x vera, risposte e stato del database, per anonimo,
// studente, docente e admin.
//
//	CADENZA_CONFRONTO_1X=1 CADENZA_TEST_DATABASE_URL=… go test ./internal/api/rulesapi -run Confronto1x
func TestIntegrazioneConfronto1xRegole(t *testing.T) {
	if os.Getenv(confronto.Env) != "1" {
		t.Skipf("%s non impostata: confronto con la 1.x saltato", confronto.Env)
	}
	goEnv := confronto.NewGoEnv(t, registerRegole, seedRegole)
	node := confronto.StartNode1x(t, seedRegole)

	A, S, D := "admin", "studente", "docente"
	future := time.Now().AddDate(0, 0, 3).UTC()
	slot := func(h int) string {
		return time.Date(future.Year(), future.Month(), future.Day(), h, 0, 0, 0, time.UTC).Format(time.RFC3339)
	}
	volute := map[string]confronto.Voluta{
		"admin non approvato":                 {Reason: "decisione 10/12: le API admin richiedono un admin approvato", GoStatus: 403},
		"admin non approvato sulle eccezioni": {Reason: "decisione 10/12: le API admin richiedono un admin approvato", GoStatus: 403},
		"eccezione: nome numerico":            {Reason: "400 invece del TypeError (500) su name.trim", GoStatus: 400},
		"eccezione: data non valida":          {Reason: "400 invece dell'errore del database su 'Invalid date' (500)", GoStatus: 400},
		"eccezione: modifica id non numerico": {Reason: "id non intero: 404 (la 1.x 500 dal cast)", GoStatus: 404},
		"blocco: annulla id non numerico":     {Reason: "id non intero: 404 (la 1.x 500 dal cast)", GoStatus: 404},
		"regola: array":                       {Reason: "400 invece dell'errore del database (500)", GoStatus: 400},
	}
	casi := []confronto.Case{
		// Permessi.
		{"anonimo", "GET", "/api/rules", "", nil},
		{"studente legge le regole", "GET", "/api/rules", S, nil},
		{"studente modifica una regola", "PUT", "/api/rules/studente", S, map[string]any{"maxActiveBookings": 1}},
		{"admin non approvato", "POST", "/api/admin/rules/preview", "pending", map[string]any{"role": "ospite"}},
		{"admin non approvato sulle eccezioni", "POST", "/api/rules/exceptions/preview-overlaps", "pending", map[string]any{}},
		{"docente crea un'eccezione", "POST", "/api/rules/exceptions", D, map[string]any{"name": "X", "role": "all", "kind": "block"}},
		{"studente anteprima", "POST", "/api/admin/rules/preview", S, map[string]any{}},

		// Regole.
		{"regola di un ruolo", "GET", "/api/rules/studente", D, nil},
		{"regola mancante", "GET", "/api/rules/docente", S, nil},
		{"regola ruolo non valido", "GET", "/api/rules/ospite", S, nil},
		{"regola: validazione", "PUT", "/api/rules/studente", A, map[string]any{
			"maxActiveBookings": -1, "maxHoursPerWeek": "abc", "maxHoursPerDay": nil, "minBookingDurationMinutes": 10,
			"allowRecurring": "si", "allowedStartTime": "8:00", "allowedEndTime": true, "maxAdvanceDays": 1.5,
		}},
		{"regola: ruolo non valido", "PUT", "/api/rules/ospite", A, map[string]any{"maxActiveBookings": 3}},
		{"regola: ruolo non valido e corpo non valido", "PUT", "/api/rules/ospite", A, map[string]any{"maxActiveBookings": -3}},
		{"regola: aggiorna", "PUT", "/api/rules/studente", A, map[string]any{
			"maxActiveBookings": "007", "allowRecurring": "1", "allowNightHours": 0, "allowedStartTime": "07:30",
			"maxHoursPerDay": "+3", "ignoto": "x",
		}},
		{"regola: crea", "PUT", "/api/rules/docente", A, map[string]any{"maxHoursPerWeek": 20, "allowRecurring": true}},
		{"regola: aggiorna senza campi", "PUT", "/api/rules/docente", A, map[string]any{}},
		{"regole dopo", "GET", "/api/rules", D, nil},

		// Eccezioni: lettura.
		{"eccezioni senza ruolo: studente", "GET", "/api/rules/exceptions", S, nil},
		{"eccezioni senza ruolo: admin", "GET", "/api/rules/exceptions", A, nil},
		{"eccezioni del ruolo", "GET", "/api/rules/exceptions?role=studente", S, nil},
		{"eccezioni ruolo vuoto", "GET", "/api/rules/exceptions?role=", D, nil},
		{"eccezioni ruolo non valido", "GET", "/api/rules/exceptions?role=ospite", S, nil},
		{"eccezioni ruolo ripetuto", "GET", "/api/rules/exceptions?role=studente&role=docente", A, nil},
		{"eccezioni per aula", "GET", "/api/rules/exceptions?roomId=1", A, nil},
		{"eccezioni per aula cancellata", "GET", "/api/rules/exceptions?role=studente&roomId=3", S, nil},
		{"eccezioni aula zero", "GET", "/api/rules/exceptions?roomId=0", A, nil},
		{"eccezioni aula non numerica", "GET", "/api/rules/exceptions?roomId=abc", A, nil},
		{"eccezioni aula con spazi", "GET", "/api/rules/exceptions?role=docente&roomId=%201%20", D, nil},

		// Eccezioni: scrittura.
		{"eccezione: validazione", "POST", "/api/rules/exceptions", A, map[string]any{
			"name": "  ", "role": "ospite", "kind": "time_window", "maxHoursInWindow": "2",
			"startTime": "25:00", "endTime": "10:00", "dateFrom": "2027-03-05", "dateTo": "2027-03-01",
			"daysOfWeek": []any{1, 7}, "roomId": "1",
		}},
		{"eccezione: campi mancanti", "POST", "/api/rules/exceptions", A, map[string]any{}},
		{"eccezione: nome numerico", "POST", "/api/rules/exceptions", A, map[string]any{"name": 5, "role": "all", "kind": "block"}},
		{"eccezione: data non valida", "POST", "/api/rules/exceptions", A, map[string]any{"name": "X", "role": "all", "kind": "block", "dateFrom": "abc"}},
		{"eccezione: aula cancellata", "POST", "/api/rules/exceptions", A, map[string]any{"name": "X", "role": "all", "kind": "block", "roomId": 3}},
		{"eccezione: aula inesistente", "POST", "/api/rules/exceptions", A, map[string]any{"name": "X", "role": "all", "kind": "block", "roomId": 99}},
		{"eccezione: crea finestra", "POST", "/api/rules/exceptions", A, map[string]any{
			"name": "  Prove  ", "role": "docente", "kind": "time_window", "maxHoursInWindow": 1.5,
			"startTime": "09:00", "endTime": "11:00", "daysOfWeek": []any{3, 1, 1}, "notes": 12, "isActive": "false", "roomId": 2,
		}}, // id 6
		{"eccezione: crea blocco", "POST", "/api/rules/exceptions", A, map[string]any{
			"name": "Ponte", "role": "all", "kind": "block", "maxHoursInWindow": 3, "daysOfWeek": []any{},
			"dateFrom": "2027-03-01T23:30:00Z", "dateTo": "2027-03-03", "roomId": "", "notes": "", "isActive": false,
		}}, // id 7
		{"eccezione: modifica inesistente", "PUT", "/api/rules/exceptions/99", A, map[string]any{}},
		{"eccezione: modifica id non numerico", "PUT", "/api/rules/exceptions/abc", A, map[string]any{"name": "X", "role": "all", "kind": "block"}},
		{"eccezione: modifica non valida", "PUT", "/api/rules/exceptions/2", A, map[string]any{"name": "X"}},
		{"eccezione: modifica senza cambi", "PUT", "/api/rules/exceptions/2", A, map[string]any{
			"name": "Pausa", "role": "studente", "kind": "time_window", "daysOfWeek": []any{2, 1}, "startTime": "13:00",
			"endTime": "14:00", "maxHoursInWindow": 1, "notes": " pranzo ",
		}},
		{"eccezione: modifica", "PUT", "/api/rules/exceptions/2", A, map[string]any{
			"name": "Pausa lunga", "role": "studente", "kind": "time_window", "daysOfWeek": []any{1, 2, 3}, "startTime": "12:30",
			"endTime": "14:30", "maxHoursInWindow": 1, "roomId": 1,
		}},
		{"eccezione: elimina", "DELETE", "/api/rules/exceptions/5", A, nil},
		{"eccezione: elimina di nuovo", "DELETE", "/api/rules/exceptions/5", A, nil},
		{"eccezioni dopo", "GET", "/api/rules/exceptions", A, nil},

		// Prenotazioni in un blocco.
		{"blocco: anteprima non valida", "POST", "/api/rules/exceptions/preview-overlaps", A, map[string]any{"name": "X"}},
		{"blocco: anteprima di una finestra", "POST", "/api/rules/exceptions/preview-overlaps", A, map[string]any{
			"name": "X", "role": "all", "kind": "time_window", "maxHoursInWindow": 1,
		}},
		{"blocco: anteprima per date", "POST", "/api/rules/exceptions/preview-overlaps", A, map[string]any{
			"name": "X", "role": "all", "kind": "block", "dateFrom": "2027-03-01", "dateTo": "2027-03-05",
		}},
		{"blocco: anteprima per aula e fascia", "POST", "/api/rules/exceptions/preview-overlaps", A, map[string]any{
			"name": "X", "role": "docente", "kind": "block", "roomId": 1, "daysOfWeek": []any{5}, "startTime": "12:00", "endTime": "15:00",
		}},
		{"blocco: anteprima studenti di mattina", "POST", "/api/rules/exceptions/preview-overlaps", A, map[string]any{
			"name": "X", "role": "studente", "kind": "block", "startTime": "10:00", "endTime": "10:30",
		}},
		{"blocco: annulla inesistente", "POST", "/api/rules/exceptions/99/cancel-overlapping", A, nil},
		{"blocco: annulla id non numerico", "POST", "/api/rules/exceptions/abc/cancel-overlapping", A, nil},
		{"blocco: annulla una finestra", "POST", "/api/rules/exceptions/2/cancel-overlapping", A, nil},
		{"blocco: annulla per aula", "POST", "/api/rules/exceptions/3/cancel-overlapping", A, map[string]any{"reason": "Lavori in aula"}},
		{"blocco: annulla per date", "POST", "/api/rules/exceptions/1/cancel-overlapping", A, map[string]any{"reason": ""}},
		{"blocco: annulla di nuovo", "POST", "/api/rules/exceptions/1/cancel-overlapping", A, nil},

		// Anteprima della validazione.
		{"anteprima: ruolo non valido", "POST", "/api/admin/rules/preview", A, map[string]any{"role": "ospite"}},
		{"anteprima: senza aula", "POST", "/api/admin/rules/preview", A, map[string]any{"role": "studente"}},
		{"anteprima: aula non intera", "POST", "/api/admin/rules/preview", A, map[string]any{"role": "studente", "roomId": "1.5"}},
		{"anteprima: senza orari", "POST", "/api/admin/rules/preview", A, map[string]any{"role": "studente", "roomId": 1}},
		{"anteprima: aula null", "POST", "/api/admin/rules/preview", A, map[string]any{"role": "studente", "roomId": nil, "startTime": slot(9), "endTime": slot(10)}},
		{"anteprima: date non valide", "POST", "/api/admin/rules/preview", A, map[string]any{"role": "studente", "roomId": 1, "startTime": "abc", "endTime": slot(10)}},
		{"anteprima: valida", "POST", "/api/admin/rules/preview", A, map[string]any{"role": "studente", "roomId": "1", "startTime": slot(9), "endTime": slot(10)}},
		{"anteprima: troppo lunga e notturna", "POST", "/api/admin/rules/preview", A, map[string]any{"role": "studente", "roomId": 2, "startTime": slot(1), "endTime": slot(6)}},
		{"anteprima: ora locale", "POST", "/api/admin/rules/preview", A, map[string]any{"role": "docente", "roomId": 1, "courseId": "x",
			"startTime": future.Format("2006-01-02") + " 10:00", "endTime": future.Format("2006-01-02") + "T11:30"}},
		{"anteprima: aula inesistente", "POST", "/api/admin/rules/preview", A, map[string]any{"role": "admin", "roomId": 99, "startTime": slot(9), "endTime": slot(10)}},
	}
	confronto.Run(t, node, goEnv, tabelleRegole, nil, casi, volute, nil)
}
