package quotasapi_test

import (
	"context"
	"testing"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit/confronto"
)

func TestIntegrazioneQuote(t *testing.T) {
	env := confronto.NewGoEnv(t, registerQuote, seedQuote)

	for who, want := range map[string]int{"": 401, "studente": 403, "docente": 403, "pending": 403, "admin": 200} {
		if res := env.Do(t, "GET", "/api/admin/quotas", who, nil); res.Status != want {
			t.Errorf("%q: stato %d, atteso %d", who, res.Status, want)
		}
	}
	list := env.JSON(t, "GET", "/api/admin/quotas", "admin", nil, 200)["quotas"].([]any)
	if len(list) != 4 {
		t.Fatalf("quote: %d, attese 4 (la cancellata esclusa)", len(list))
	}
	// Ordine per ruolo e ambito come gli ENUM: admin, docente, studente;
	// roomType prima di global.
	first, last := list[0].(map[string]any), list[3].(map[string]any)
	if first["role"] != "admin" || last["scopeKind"] != "global" {
		t.Errorf("ordine: %v … %v", first, last)
	}

	q := env.JSON(t, "POST", "/api/admin/quotas", "admin", map[string]any{
		"role": "docente", "scopeKind": "building", "scopeValue": " 12 ", "maxBookings": 2, "daysOfWeek": []any{6, 0, 6},
	}, 201)["quota"].(map[string]any)
	if q["scopeValue"] != "12" || q["maxBookings"] != float64(2) || len(q["daysOfWeek"].([]any)) != 2 {
		t.Errorf("creata: %v", q)
	}
	env.JSON(t, "DELETE", "/api/admin/quotas/6", "admin", nil, 200)
	var deleted bool
	if err := env.Pool.QueryRow(context.Background(), `SELECT "deletedAt" IS NOT NULL FROM booking_quotas WHERE id = 6`).Scan(&deleted); err != nil || !deleted {
		t.Fatalf("soft delete: %v %v", deleted, err)
	}
	env.JSON(t, "DELETE", "/api/admin/quotas/6", "admin", nil, 404)
	env.JSON(t, "DELETE", "/api/admin/quotas/abc", "admin", nil, 404)
}
