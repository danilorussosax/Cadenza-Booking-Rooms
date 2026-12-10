package rulesapi_test

import (
	"context"
	"testing"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit/confronto"
)

func TestIntegrazioneRegole(t *testing.T) {
	env := confronto.NewGoEnv(t, registerRegole, seedRegole)

	// Permessi: admin non approvato escluso dalle API admin, ammesso alle
	// letture per gli utenti autenticati.
	if res := env.JSON(t, "PUT", "/api/rules/studente", "pending", map[string]any{"maxActiveBookings": 1}, 403); res["code"] != "ACCOUNT_PENDING" {
		t.Errorf("admin non approvato: %v", res)
	}
	env.JSON(t, "GET", "/api/rules", "pending", nil, 200)

	// Gli array nei campi della regola sono rifiutati, id e date ignorati.
	res := env.JSON(t, "PUT", "/api/rules/studente", "admin", map[string]any{"maxActiveBookings": []any{3}}, 400)
	if res["code"] != "VALIDATION_FAILED" {
		t.Errorf("array: %v", res)
	}
	rule := env.JSON(t, "PUT", "/api/rules/studente", "admin", map[string]any{
		"id": 1, "createdAt": "2020-01-01T00:00:00Z", "maxActiveBookings": 9,
	}, 200)["rule"].(map[string]any)
	if rule["id"] != float64(2) || rule["role"] != "studente" || rule["maxActiveBookings"] != float64(9) || rule["createdAt"] != "2026-01-01T00:00:00.000Z" {
		t.Errorf("upsert con id: %v", rule)
	}

	// Annullo del blocco: prenotazioni annullate e slot sbloccati nella
	// stessa transazione.
	out := env.JSON(t, "POST", "/api/rules/exceptions/3/cancel-overlapping", "admin", map[string]any{"reason": "Lavori"}, 200)
	if out["cancelled"] != float64(1) || out["monteOreSlotsSynced"] != float64(1) {
		t.Fatalf("annullo: %v", out)
	}
	var status, reason, lock string
	if err := env.Pool.QueryRow(context.Background(),
		`SELECT b.status::text, b."cancelReason", s."lockReason" FROM bookings b, monte_ore_slots s WHERE b.id = 8 AND s.id = 1`,
	).Scan(&status, &reason, &lock); err != nil {
		t.Fatal(err)
	}
	if status != "cancelled" || reason != "Periodo non prenotabile: Lavori" || lock != reason {
		t.Errorf("dopo l'annullo: %s %q %q", status, reason, lock)
	}

	// Date non interpretabili: 400 invece dell'errore del database.
	res = env.JSON(t, "POST", "/api/rules/exceptions", "admin", map[string]any{
		"name": "X", "role": "all", "kind": "block", "dateTo": "31/12/2027",
	}, 400)
	if res["error"] != "Validazione fallita" {
		t.Errorf("data non valida: %v", res)
	}
}
