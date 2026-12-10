package typesapi_test

import (
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit/confronto"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/typesapi"
)

// seedTipi: catalogo dei tipi di prenotazione (due attivi), tipi di
// contratto di sistema e personalizzati (uno cancellato), docenti con e
// senza deroga, una proposta in bozza.
const seedTipi = confronto.SeedUsers + `
INSERT INTO booking_type_catalog (id, code, label, color, icon, "sortOrder", "isActive", "isSystem", "defaultDurationMinutes", description, "createdAt", "updatedAt", "deletedAt") VALUES
  (1, 'studio_individuale', 'Studio individuale', '#3b82f6', 'BookOpen', 1, true, true, 60, NULL, '2026-01-01', '2026-01-01', NULL),
  (2, 'lezione', 'Lezione', '#10b981', 'GraduationCap', 0, true, true, 60, 'Lezione', '2026-01-01', '2026-01-01', NULL),
  (3, 'prova', 'Prova', '#f59e0b', 'Music', 2, false, true, NULL, NULL, '2026-01-01', '2026-01-01', NULL),
  (4, 'concerto', 'Concerto', '#ef4444', 'Mic', 2, false, true, 120, NULL, '2026-01-01', '2026-01-01', NULL),
  (5, 'masterclass', 'Masterclass', '#000000', 'Star', 5, true, false, NULL, NULL, '2026-01-01', '2026-01-01', '2026-01-01');
SELECT setval('booking_type_catalog_id_seq', 5);

INSERT INTO contract_types (id, "instituteId", code, label, "hoursMode", "requiresIndividualHours", "defaultHours", "bypassDayConstraintDefault", "isSystem", "isActive", "sortOrder", notes, "createdAt", "updatedAt", "deletedAt") VALUES
  (1, 1, 'titolare', 'Titolare', 'exact', false, 324, false, true, true, 1, NULL, '2026-01-01', '2026-01-01', NULL),
  (2, 1, 'supplente', 'Supplente', 'minimum', false, 200, false, true, true, 2, NULL, '2026-01-01', '2026-01-01', NULL),
  (3, 1, 'borsa', 'Borsa', 'maximum', false, NULL, true, false, false, 3, 'interna', '2026-01-01', '2026-01-01', NULL),
  (4, 1, 'vecchio', 'Vecchio', 'minimum', false, NULL, false, false, true, 4, NULL, '2026-01-01', '2026-01-01', '2026-01-01');
SELECT setval('contract_types_id_seq', 4);
UPDATE users SET "contractType" = 'borsa' WHERE id = 2;

INSERT INTO monte_ore_proposals (id, "userId", "academicYear", "validFrom", "validTo", "createdAt", "updatedAt") VALUES
  (1, 3, '2026/2027', '2026-11-01', '2027-10-31', '2026-01-01', '2026-01-01');
`

var tabelleTipi = []confronto.Table{
	{Name: "booking_type_catalog", Query: `SELECT to_jsonb(t) FROM booking_type_catalog t ORDER BY id`},
	{Name: "contract_types", Query: `SELECT to_jsonb(t) FROM contract_types t ORDER BY id`},
}

func registerTipi(mux *http.ServeMux, authn func(http.Handler) http.Handler) {
	typesapi.Register(mux, typesapi.Deps{Authenticate: authn})
}

// TestIntegrazioneConfronto1xTipi confronta tipi di prenotazione e tipi di
// contratto con la 1.x vera, risposte e stato del database, per anonimo,
// studente, docente e admin.
//
//	CADENZA_CONFRONTO_1X=1 CADENZA_TEST_DATABASE_URL=… go test ./internal/api/typesapi -run Confronto1x
func TestIntegrazioneConfronto1xTipi(t *testing.T) {
	if os.Getenv(confronto.Env) != "1" {
		t.Skipf("%s non impostata: confronto con la 1.x saltato", confronto.Env)
	}
	goEnv := confronto.NewGoEnv(t, registerTipi, seedTipi)
	node := confronto.StartNode1x(t, seedTipi)

	A, S, D := "admin", "studente", "docente"
	volute := map[string]confronto.Voluta{
		"admin non approvato":            {Reason: "decisione 10/12: le API admin richiedono un admin approvato", GoStatus: 403},
		"admin non approvato: contratti": {Reason: "decisione 10/12: le API admin richiedono un admin approvato", GoStatus: 403},
		"contratto: id non numerico":     {Reason: "id non intero: 404 (la 1.x 500 dal cast)", GoStatus: 404},
	}
	casi := []confronto.Case{
		// Tipi di prenotazione.
		{"anonimo", "GET", "/api/booking-types", "", nil},
		{"tipi attivi", "GET", "/api/booking-types", S, nil},
		{"studente sui tipi admin", "GET", "/api/admin/booking-types", S, nil},
		{"admin non approvato", "GET", "/api/admin/booking-types", "pending", nil},
		{"tipi admin", "GET", "/api/admin/booking-types", A, nil},
		{"tipo: codice non valido", "PUT", "/api/admin/booking-types/x!", A, map[string]any{}},
		{"tipo: inesistente", "PUT", "/api/admin/booking-types/arpa", A, map[string]any{}},
		{"tipo: cancellato", "PUT", "/api/admin/booking-types/masterclass", A, map[string]any{"label": "X"}},
		{"tipo: label numerica", "PUT", "/api/admin/booking-types/Lezione", A, map[string]any{"label": 5}},
		{"tipo: ordine negativo", "PUT", "/api/admin/booking-types/lezione", A, map[string]any{"sortOrder": -1}},
		{"tipo: ordine troppo alto", "PUT", "/api/admin/booking-types/lezione", A, map[string]any{"sortOrder": 10000}},
		{"tipo: ordine non intero", "PUT", "/api/admin/booking-types/lezione", A, map[string]any{"sortOrder": "1.5"}},
		{"tipo: booleano non valido", "PUT", "/api/admin/booking-types/lezione", A, map[string]any{"isActive": "si"}},
		{"tipo: durata fuori intervallo", "PUT", "/api/admin/booking-types/lezione", A, map[string]any{"defaultDurationMinutes": 2}},
		{"tipo: colore non valido", "PUT", "/api/admin/booking-types/lezione", A, map[string]any{"color": "rosso"}},
		{"tipo: senza cambi", "PUT", "/api/admin/booking-types/lezione", A, map[string]any{"label": "Lezione", "sortOrder": "0", "ignoto": 1}},
		{"tipo: modifica", "PUT", "/api/admin/booking-types/LEZIONE", A, map[string]any{
			"label": strings.Repeat("L", 120), "color": "#ABCDEF12", "icon": "Book", "sortOrder": "4", "isActive": "false",
			"defaultDurationMinutes": nil, "description": nil, "isSystem": false, "code": "altro",
		}},
		{"tipo: label null ignorata", "PUT", "/api/admin/booking-types/prova", A, map[string]any{"label": nil, "isActive": true, "description": "Prove d'orchestra"}},
		{"tipo: disattiva il penultimo", "PUT", "/api/admin/booking-types/prova", A, map[string]any{"isActive": false}},
		{"tipo: disattiva l'ultimo", "PUT", "/api/admin/booking-types/studio_individuale", A, map[string]any{"isActive": false}},
		{"tipi dopo", "GET", "/api/booking-types", D, nil},

		// Tipi di contratto.
		{"contratti: anonimo", "GET", "/api/contract-types", "", nil},
		{"contratti attivi", "GET", "/api/contract-types", D, nil},
		{"contratti con disattivati: docente", "GET", "/api/contract-types?includeInactive=true", D, nil},
		{"contratti con disattivati: admin", "GET", "/api/contract-types?includeInactive=true", A, nil},
		{"contratti: studente crea", "POST", "/api/contract-types", S, map[string]any{"label": "X"}},
		{"admin non approvato: contratti", "GET", "/api/contract-types/2/impact", "pending", nil},
		{"contratto: senza etichetta", "POST", "/api/contract-types", A, map[string]any{"label": "   "}},
		{"contratto: etichetta lunga", "POST", "/api/contract-types", A, map[string]any{"label": strings.Repeat("x", 81)}},
		{"contratto: codice non valido", "POST", "/api/contract-types", A, map[string]any{"label": "X", "code": "a b"}},
		{"contratto: codice duplicato", "POST", "/api/contract-types", A, map[string]any{"label": "Supplente bis", "code": " SUPPLENTE "}},
		{"contratto: codice di un cancellato", "POST", "/api/contract-types", A, map[string]any{"label": "Vecchio"}},
		{"contratto: modalità non valida", "POST", "/api/contract-types", A, map[string]any{"label": "Y", "hoursMode": "tanto", "defaultHours": -5}},
		{"contratto: ore oltre il massimo", "POST", "/api/contract-types", A, map[string]any{"label": "Y", "defaultHours": "2000"}},
		{"contratto: crea da etichetta", "POST", "/api/contract-types", A, map[string]any{
			"label": "  Contratto Annuale à tempo!  ", "hoursMode": "exact", "defaultHours": "120.5",
			"requiresIndividualHours": "no", "bypassDayConstraintDefault": 1, "sortOrder": "7", "isActive": 0, "notes": 42,
		}}, // id 6 (la UNIQUE_VIOLATION ha consumato il 5)
		{"contratto: crea con ore NaN", "POST", "/api/contract-types", A, map[string]any{
			"label": "Ore strane", "code": "ore_strane", "defaultHours": "abc", "sortOrder": "x", "hoursMode": "",
		}}, // id 7
		{"contratto: crea minimo", "POST", "/api/contract-types", A, map[string]any{"label": "Èlite"}}, // id 8
		{"contratti dopo", "GET", "/api/contract-types?includeInactive=true", A, nil},

		{"impatto", "GET", "/api/contract-types/2/impact", A, nil},
		{"impatto senza docenti", "GET", "/api/contract-types/3/impact", A, nil},
		{"impatto inesistente", "GET", "/api/contract-types/99/impact", A, nil},
		{"impatto cancellato", "GET", "/api/contract-types/4/impact", A, nil},
		{"contratto: id non numerico", "PUT", "/api/contract-types/abc", A, map[string]any{}},
		{"contratto: modifica inesistente", "PUT", "/api/contract-types/99", A, map[string]any{}},
		{"contratto: ore senza conferma", "PUT", "/api/contract-types/2", A, map[string]any{"defaultHours": 180}},
		{"contratto: ore uguali", "PUT", "/api/contract-types/2", A, map[string]any{"defaultHours": "200", "label": "Supplente"}},
		{"contratto: ore confermate", "PUT", "/api/contract-types/2", A, map[string]any{"defaultHours": 180, "confirmedImpact": true, "code": "altro"}},
		{"contratto: modalità null", "PUT", "/api/contract-types/3", A, map[string]any{"hoursMode": nil}},
		{"contratto: ore negative", "PUT", "/api/contract-types/3", A, map[string]any{"defaultHours": -1}},
		{"contratto: titolare", "PUT", "/api/contract-types/1", A, map[string]any{"label": "Titolare di cattedra", "hoursMode": "minimum", "defaultHours": 10}},
		{"contratto: modifica", "PUT", "/api/contract-types/3", A, map[string]any{
			"label": 12345, "notes": "", "sortOrder": 0, "isActive": "yes", "bypassDayConstraintDefault": false, "defaultHours": "",
		}},
		{"contratto: senza cambi", "PUT", "/api/contract-types/6", A, map[string]any{"hoursMode": "exact", "sortOrder": 7}},
		{"contratto: elimina di sistema", "DELETE", "/api/contract-types/1", A, nil},
		{"contratto: elimina in uso", "DELETE", "/api/contract-types/3", A, nil},
		{"contratto: elimina", "DELETE", "/api/contract-types/8", A, nil},
		{"contratto: elimina di nuovo", "DELETE", "/api/contract-types/8", A, nil},
	}
	confronto.Run(t, node, goEnv, tabelleTipi, nil, casi, volute, nil)
}
