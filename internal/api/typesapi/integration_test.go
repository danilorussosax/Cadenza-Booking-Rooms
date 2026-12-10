package typesapi_test

import (
	"testing"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit/confronto"
)

func TestIntegrazioneTipi(t *testing.T) {
	env := confronto.NewGoEnv(t, registerTipi, seedTipi)

	// Lettura per ogni utente autenticato, anche in attesa.
	types := env.JSON(t, "GET", "/api/booking-types", "pending", nil, 200)["types"].([]any)
	if len(types) != 2 || types[0].(map[string]any)["code"] != "lezione" {
		t.Errorf("tipi attivi: %v", types)
	}
	if res := env.JSON(t, "PUT", "/api/admin/booking-types/lezione", "pending", map[string]any{"label": "X"}, 403); res["code"] != "ACCOUNT_PENDING" {
		t.Errorf("admin non approvato: %v", res)
	}

	// Contratto con ore NaN: salvato come nella 1.x, null nelle risposte.
	ct := env.JSON(t, "POST", "/api/contract-types", "admin", map[string]any{"label": "Già Ñandù", "defaultHours": "boh"}, 201)["contractType"].(map[string]any)
	if ct["code"] != "gia_nandu" || ct["defaultHours"] != nil {
		t.Errorf("creato: %v", ct)
	}
	list := env.JSON(t, "GET", "/api/contract-types?includeInactive=true", "admin", nil, 200)["contractTypes"].([]any)
	if len(list) != 4 {
		t.Errorf("tipi di contratto: %d", len(list))
	}

	// Cambio di ore con docenti toccati: conferma richiesta.
	res := env.JSON(t, "PUT", "/api/contract-types/2", "admin", map[string]any{"defaultHours": 1}, 409)
	if res["code"] != "IMPACT_CONFIRM_REQUIRED" || res["usersAffectedCount"] != float64(1) {
		t.Errorf("impatto: %v", res)
	}
	env.JSON(t, "PUT", "/api/contract-types/x", "admin", map[string]any{}, 404)
}
