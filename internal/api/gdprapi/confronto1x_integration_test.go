package gdprapi_test

import (
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit/confronto"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/gdprapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/booking/lifecycle"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/booking/validate"
)

// seedGDPR: struttura minima, prenotazioni dello studente (passate, future
// attive, future già annullate, in un'aula poi cancellata), una lista
// d'attesa sullo slot che si libera, un prestito, consensi, righe di audit
// dello studente e una proposta Monte Ore del docente.
const seedGDPR = confronto.SeedUsers + `
INSERT INTO buildings (id, "instituteId", name, "createdAt", "updatedAt") VALUES
  (1, 1, 'Sede', '2026-01-01', '2026-01-01'),
  (2, 1, 'Vecchia', '2026-01-01', '2026-01-01');
UPDATE buildings SET "deletedAt" = '2026-01-01' WHERE id = 2;
INSERT INTO rooms (id, "buildingId", name, floor, "createdAt", "updatedAt", "deletedAt") VALUES
  (1, 1, 'Aula 1', 'Terra', '2026-01-01', '2026-01-01', NULL),
  (2, 1, 'Aula 2', 'Primo', '2026-01-01', '2026-01-01', '2026-01-01'),
  (3, 2, 'Aula 3', 'Terra', '2026-01-01', '2026-01-01', NULL);
INSERT INTO bookings (id, "userId", "roomId", "startTime", "endTime", purpose, type, status, "createdAt", "updatedAt") VALUES
  (1, 2, 1, '2025-03-01 10:00+00', '2025-03-01 11:00+00', 'Studio passato', 'studio_individuale', 'confirmed', '2026-01-01', '2026-01-01'),
  (2, 2, 1, '2030-06-01 10:00+00', '2030-06-01 11:00+00', 'Futura', 'studio_individuale', 'confirmed', '2026-01-01', '2026-01-01'),
  (3, 2, 1, '2030-06-02 10:00+00', '2030-06-02 11:00+00', NULL, 'lezione', 'pending_approval', '2026-01-01', '2026-01-01'),
  (4, 2, 1, '2030-06-03 10:00+00', '2030-06-03 11:00+00', NULL, 'studio_individuale', 'cancelled', '2026-01-01', '2026-01-01'),
  (5, 2, 2, '2025-04-01 10:00+00', '2025-04-01 11:00+00', NULL, 'studio_individuale', 'confirmed', '2026-01-01', '2026-01-01'),
  (6, 2, 3, '2025-05-01 10:00+00', '2025-05-01 11:00+00', NULL, NULL, 'confirmed', '2026-01-01', '2026-01-01'),
  (7, 3, 1, '2030-06-05 10:00+00', '2030-06-05 11:00+00', NULL, 'lezione', 'confirmed', '2026-01-01', '2026-01-01'),
  (8, 4, 1, '2030-06-06 10:00+00', '2030-06-06 11:00+00', NULL, 'studio_individuale', 'confirmed', '2026-01-01', '2026-01-01');
SELECT setval('bookings_id_seq', 8);
INSERT INTO booking_waitlist (id, "userId", "roomId", "startTime", "endTime", "position", "createdAt", "updatedAt") VALUES
  (1, 5, 1, '2030-06-01 10:00+00', '2030-06-01 11:00+00', 1, '2026-01-01', '2026-01-01');
SELECT setval('booking_waitlist_id_seq', 1);
INSERT INTO instruments (id, name, family, "createdAt", "updatedAt") VALUES
  (1, 'Violino', 'archi', '2026-01-01', '2026-01-01');
INSERT INTO instrument_loans (id, "instrumentId", "userId", "fromDate", "toDate", status, "createdAt", "updatedAt") VALUES
  (1, 1, 2, '2026-02-01', '2026-02-10', 'returned', '2026-01-01', '2026-01-01');
INSERT INTO user_consents (id, "userId", "consentType", granted, "policyVersion", "createdAt", "updatedAt") VALUES
  (1, 2, 'privacy_policy', true, 'v0', '2025-12-01', '2025-12-01'),
  (2, 2, 'marketing', false, 'v0', '2025-12-02', '2025-12-02');
SELECT setval('user_consents_id_seq', 2);
INSERT INTO audit_log (id, "actorId", action, "targetType", "targetId", path, "statusCode", "createdAt", "updatedAt") VALUES
  (1, 2, 'POST', 'booking', 2, '/api/bookings', 201, '2025-12-01', '2025-12-01');
SELECT setval('audit_log_id_seq', 1);
UPDATE users SET "profilePhotoUrl" = '/storage/user-2.webp', "googleId" = 'g-2', matricola = 'M2', "emailBouncedAt" = '2026-01-01', "emailBouncedReason" = 'rimbalzo' WHERE id = 2;
INSERT INTO monte_ore_proposals (id, "userId", "academicYear", "validFrom", "validTo", "createdAt", "updatedAt") VALUES
  (1, 3, '2026/2027', '2026-11-01', '2027-10-31', '2026-01-01', '2026-01-01');
`

// tabelleGDPR: lo stato confrontato dopo ogni richiesta. L'email anonima
// ha un suffisso casuale (6 byte): si confronta la forma. Nel registro di
// audit niente id, hash e istanti.
var tabelleGDPR = []confronto.Table{
	{Name: "users", Query: `SELECT to_jsonb(t) || jsonb_build_object('email', regexp_replace(t.email, '_[0-9a-f]{12}@', '_<casuale>@')) FROM users t ORDER BY id`},
	{Name: "bookings", Query: `SELECT to_jsonb(t) FROM bookings t ORDER BY id`},
	{Name: "booking_waitlist", Query: `SELECT to_jsonb(t) FROM booking_waitlist t ORDER BY id`},
	{Name: "user_consents", Query: `SELECT to_jsonb(t) FROM user_consents t ORDER BY id`},
	{Name: "monte_ore_proposals", Query: `SELECT to_jsonb(t) FROM monte_ore_proposals t ORDER BY id`},
	{Name: "audit_log", Query: `SELECT to_jsonb(t) - 'id' - 'rowHash' - 'prevHash' - 'createdAt' - 'updatedAt' FROM audit_log t ORDER BY "createdAt", id`},
}

func registerGDPR(t *testing.T) func(mux *http.ServeMux, authn func(http.Handler) http.Handler) {
	return func(mux *http.ServeMux, authn func(http.Handler) http.Handler) {
		life, err := lifecycle.New(lifecycle.Config{Validator: validate.New()})
		if err != nil {
			t.Fatal(err)
		}
		gdprapi.Register(mux, gdprapi.Deps{Authenticate: authn, Lifecycle: life})
	}
}

// TestIntegrazioneConfronto1xGDPR confronta le rotte GDPR con la 1.x vera:
// risposte, stato del database e righe di audit (catena GDPR), per
// anonimo, studente, docente, admin e admin non approvato.
//
//	CADENZA_CONFRONTO_1X=1 CADENZA_TEST_DATABASE_URL=… go test ./internal/api/gdprapi -run Confronto1x
func TestIntegrazioneConfronto1xGDPR(t *testing.T) {
	if os.Getenv(confronto.Env) != "1" {
		t.Skipf("%s non impostata: confronto con la 1.x saltato", confronto.Env)
	}
	goEnv := confronto.NewGoEnv(t, registerGDPR(t), seedGDPR)
	node := confronto.StartNode1x(t, seedGDPR)

	A, S, D, P := "admin", "studente", "docente", "pending"
	volute := map[string]confronto.Voluta{
		"consenso: JSON malformato": {Reason: "messaggio italiano fisso invece di quello del parser di body-parser", GoStatus: 400},
	}
	casi := []confronto.Case{
		// Permessi.
		{"anonimo: consensi", "GET", "/api/users/me/gdpr/consent", "", nil},
		{"anonimo: export", "GET", "/api/users/me/gdpr/export", "", nil},
		{"anonimo: cancellazione", "POST", "/api/users/me/gdpr/delete-request", "", nil},
		{"admin non approvato: export", "GET", "/api/users/me/gdpr/export", P, nil},

		// Consensi.
		{"consensi studente", "GET", "/api/users/me/gdpr/consent", S, nil},
		{"consensi docente (nessuno)", "GET", "/api/users/me/gdpr/consent", D, nil},
		{"consenso: tipo non valido", "POST", "/api/users/me/gdpr/consent", S, map[string]any{"consentType": "cookie", "granted": true, "policyVersion": "v1"}},
		{"consenso: tipo non stringa", "POST", "/api/users/me/gdpr/consent", S, map[string]any{"consentType": []any{"terms"}, "granted": true, "policyVersion": "v1"}},
		{"consenso: granted non booleano", "POST", "/api/users/me/gdpr/consent", S, map[string]any{"consentType": "terms", "granted": "true", "policyVersion": "v1"}},
		{"consenso: versione mancante", "POST", "/api/users/me/gdpr/consent", S, map[string]any{"consentType": "terms", "granted": true}},
		{"consenso: versione di spazi", "POST", "/api/users/me/gdpr/consent", S, map[string]any{"consentType": "terms", "granted": true, "policyVersion": "   "}},
		{"consenso: versione troppo lunga", "POST", "/api/users/me/gdpr/consent", S, map[string]any{"consentType": "terms", "granted": true, "policyVersion": strings.Repeat("v", 41)}},
		{"consenso: corpo vuoto", "POST", "/api/users/me/gdpr/consent", S, nil},
		{"consenso: JSON malformato", "POST", "/api/users/me/gdpr/consent", S, confronto.Raw{ContentType: "application/json", Data: []byte(`{"consentType":`)}},
		{"consenso: termini", "POST", "/api/users/me/gdpr/consent", S, map[string]any{"consentType": "terms", "granted": true, "policyVersion": " 2026-01 "}},
		{"consenso: versione numerica", "POST", "/api/users/me/gdpr/consent", S, map[string]any{"consentType": "privacy_policy", "granted": false, "policyVersion": 3}},
		{"consenso: versione oggetto", "POST", "/api/users/me/gdpr/consent", D, map[string]any{"consentType": "marketing", "granted": true, "policyVersion": map[string]any{"v": 1}}},
		{"consenso: versione lunga 40", "POST", "/api/users/me/gdpr/consent", D, map[string]any{"consentType": "terms", "granted": true, "policyVersion": strings.Repeat("é", 40)}},
		{"consenso: admin non approvato", "POST", "/api/users/me/gdpr/consent", P, map[string]any{"consentType": "terms", "granted": true, "policyVersion": "v1"}},
		{"consensi studente dopo", "GET", "/api/users/me/gdpr/consent", S, nil},
		{"consensi docente dopo", "GET", "/api/users/me/gdpr/consent", D, nil},

		// Export.
		{"export studente", "GET", "/api/users/me/gdpr/export", S, nil},
		{"export docente", "GET", "/api/users/me/gdpr/export", D, nil},
		{"export admin", "GET", "/api/users/me/gdpr/export", A, nil},
		{"export studente di nuovo", "GET", "/api/users/me/gdpr/export", S, nil},

		// Cancellazione.
		{"cancellazione: admin", "POST", "/api/users/me/gdpr/delete-request", A, nil},
		{"cancellazione: studente", "POST", "/api/users/me/gdpr/delete-request", S, nil},
		{"cancellazione: docente", "POST", "/api/users/me/gdpr/delete-request", D, map[string]any{"motivo": "x"}},
		{"cancellazione: admin non approvato", "POST", "/api/users/me/gdpr/delete-request", P, nil},
		{"export admin dopo", "GET", "/api/users/me/gdpr/export", A, nil},
	}
	confronto.Run(t, node, goEnv, tabelleGDPR, nil, casi, volute, nil)
}
