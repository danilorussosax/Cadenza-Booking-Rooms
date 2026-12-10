package quotasapi_test

import (
	"net/http"
	"os"
	"testing"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit/confronto"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/quotasapi"
)

// seedQuote: quote di vari ambiti, una disattivata e una cancellata (resta
// nel vincolo UNIQUE).
const seedQuote = confronto.SeedUsers + `
INSERT INTO booking_quotas (id, role, "scopeKind", "scopeValue", "maxHoursPerWeek", "maxHoursPerDay", "maxHoursPerMonth", "maxBookings", "daysOfWeek", "timeFrom", "timeTo", "isActive", "createdAt", "updatedAt", "deletedAt") VALUES
  (1, 'studente', 'global', '*', 10, 0, 0, 0, '[]', NULL, NULL, true, '2026-01-01', '2026-01-01', NULL),
  (2, 'studente', 'roomType', 'aula_concerti', 2, 1, 0, 0, '[1,2]', '08:00', '12:00', true, '2026-01-01', '2026-01-01', NULL),
  (3, 'docente', 'room', '5', 0, 0, 20, 3, '[]', NULL, NULL, false, '2026-01-01', '2026-01-01', NULL),
  (4, 'admin', 'building', '1', 4, 0, 0, 0, '[]', NULL, NULL, true, '2026-01-01', '2026-01-01', NULL),
  (5, 'studente', 'equipmentType', 'pianoforte', 3, 0, 0, 0, '[]', NULL, NULL, true, '2026-01-01', '2026-01-01', '2026-01-01');
SELECT setval('booking_quotas_id_seq', 5);
`

var tabelleQuote = []confronto.Table{
	{Name: "booking_quotas", Query: `SELECT to_jsonb(t) FROM booking_quotas t ORDER BY id`},
}

func registerQuote(mux *http.ServeMux, authn func(http.Handler) http.Handler) {
	quotasapi.Register(mux, quotasapi.Deps{Authenticate: authn})
}

// TestIntegrazioneConfronto1xQuote confronta /api/admin/quotas con la 1.x
// vera, risposte e stato del database, per anonimo, studente, docente e
// admin.
//
//	CADENZA_CONFRONTO_1X=1 CADENZA_TEST_DATABASE_URL=… go test ./internal/api/quotasapi -run Confronto1x
func TestIntegrazioneConfronto1xQuote(t *testing.T) {
	if os.Getenv(confronto.Env) != "1" {
		t.Skipf("%s non impostata: confronto con la 1.x saltato", confronto.Env)
	}
	goEnv := confronto.NewGoEnv(t, registerQuote, seedQuote)
	node := confronto.StartNode1x(t, seedQuote)

	A, S, D := "admin", "studente", "docente"
	volute := map[string]confronto.Voluta{
		"admin non approvato":        {Reason: "decisione 10/12: le API admin richiedono un admin approvato", GoStatus: 403},
		"modifica id non numerico":   {Reason: "id non intero: 404 (la 1.x 500 dal cast)", GoStatus: 404},
		"crea: timeFrom non stringa": {Reason: "400 invece del TypeError (500) su timeFrom.trim", GoStatus: 400},
	}
	casi := []confronto.Case{
		{"anonimo", "GET", "/api/admin/quotas", "", nil},
		{"studente", "GET", "/api/admin/quotas", S, nil},
		{"docente", "POST", "/api/admin/quotas", D, map[string]any{"role": "studente", "scopeKind": "global", "maxHoursPerWeek": 1}},
		{"admin non approvato", "GET", "/api/admin/quotas", "pending", nil},

		{"lista", "GET", "/api/admin/quotas", A, nil},
		{"lista filtrata", "GET", "/api/admin/quotas?role=studente&scopeKind=roomType&isActive=true", A, nil},
		{"lista disattivate", "GET", "/api/admin/quotas?isActive=false", A, nil},
		{"lista filtri non validi", "GET", "/api/admin/quotas?role=ospite&scopeKind=x&isActive=si", A, nil},
		{"lista ruolo ripetuto", "GET", "/api/admin/quotas?role=studente&role=docente", A, nil},

		{"crea: validatori", "POST", "/api/admin/quotas", A, map[string]any{"role": "ospite", "maxHoursPerWeek": -1, "maxHoursPerDay": "x"}},
		{"crea: validazione", "POST", "/api/admin/quotas", A, map[string]any{
			"role": "studente", "scopeKind": "room", "scopeValue": " aula ", "maxHoursPerMonth": 1.5, "maxBookings": "abc",
			"timeFrom": "8:00", "timeTo": "",
		}},
		{"crea: nessun limite", "POST", "/api/admin/quotas", A, map[string]any{"role": "docente", "scopeKind": "roomType", "scopeValue": "studio"}},
		{"crea: senza valore", "POST", "/api/admin/quotas", A, map[string]any{"role": "docente", "scopeKind": "building", "maxHoursPerWeek": 2}},
		{"crea: fascia rovesciata", "POST", "/api/admin/quotas", A, map[string]any{
			"role": "docente", "scopeKind": "global", "maxHoursPerDay": 2, "timeFrom": "12:00", "timeTo": "09:00",
		}},
		{"crea: timeFrom non stringa", "POST", "/api/admin/quotas", A, map[string]any{"role": "docente", "scopeKind": "global", "maxHoursPerDay": 2, "timeFrom": 900}},
		{"crea", "POST", "/api/admin/quotas", A, map[string]any{
			"role": "docente", "scopeKind": "room", "scopeValue": 7, "maxHoursPerWeek": "4", "maxHoursPerDay": 0,
			"maxBookings": true, "daysOfWeek": []any{5, "1", 9, 1, "x", 1.5}, "timeFrom": " 09:00 ", "timeTo": "13:00",
			"isActive": "false", "ignoto": 1,
		}}, // id 6
		{"crea globale", "POST", "/api/admin/quotas", A, map[string]any{
			"role": "docente", "scopeKind": "global", "scopeValue": "ignorato", "maxHoursPerMonth": 30, "daysOfWeek": "1,2",
		}}, // id 7
		{"crea duplicata", "POST", "/api/admin/quotas", A, map[string]any{"role": "studente", "scopeKind": "global", "maxHoursPerWeek": 1}},
		{"crea duplicata di una cancellata", "POST", "/api/admin/quotas", A, map[string]any{
			"role": "studente", "scopeKind": "equipmentType", "scopeValue": "pianoforte", "maxHoursPerWeek": 1,
		}},

		{"modifica inesistente", "PUT", "/api/admin/quotas/99", A, map[string]any{}},
		{"modifica cancellata", "PUT", "/api/admin/quotas/5", A, map[string]any{}},
		{"modifica id non numerico", "PUT", "/api/admin/quotas/abc", A, map[string]any{}},
		{"modifica senza cambi", "PUT", "/api/admin/quotas/2", A, map[string]any{"maxHoursPerWeek": 2, "timeFrom": nil, "daysOfWeek": []any{2, 1}}},
		{"modifica non valida", "PUT", "/api/admin/quotas/2", A, map[string]any{"maxHoursPerWeek": 0, "maxHoursPerDay": 0}},
		{"modifica", "PUT", "/api/admin/quotas/2", A, map[string]any{
			"scopeValue": " aula_prove ", "maxHoursPerDay": "3", "timeFrom": "", "timeTo": "", "isActive": false, "daysOfWeek": "x",
		}},
		{"modifica in duplicato", "PUT", "/api/admin/quotas/4", A, map[string]any{"role": "studente", "scopeKind": "global"}},
		{"modifica ruolo non valido", "PUT", "/api/admin/quotas/4", A, map[string]any{"role": "ospite"}},

		{"elimina", "DELETE", "/api/admin/quotas/3", A, nil},
		{"elimina di nuovo", "DELETE", "/api/admin/quotas/3", A, nil},
		{"elimina definitivamente", "DELETE", "/api/admin/quotas/4?force=true", A, nil},
		{"elimina cancellata", "DELETE", "/api/admin/quotas/5?force=true", A, nil},
		{"lista dopo", "GET", "/api/admin/quotas", A, nil},
	}
	confronto.Run(t, node, goEnv, tabelleQuote, nil, casi, volute, nil)
}
