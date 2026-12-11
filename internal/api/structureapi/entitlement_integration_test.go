package structureapi_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/tenancy"
)

// TestIntegrazioneEntitlementModuli: con un istituto che ha acquistato solo
// il Monte Ore, i prestiti risultano spenti ovunque (impostazioni, registry,
// istituto pubblico) anche se il flag dell'admin è acceso, e l'admin non può
// accenderli; spegnerli resta ammesso.
func TestIntegrazioneEntitlementModuli(t *testing.T) {
	tn, err := tenancy.New(tenancy.Spec{
		ID: "00000000-0000-4000-8000-0000000000aa", Slug: "solo-mo", Status: tenancy.StatusActive,
		Modules: []string{tenancy.EntitlementMonteOre},
	})
	if err != nil {
		t.Fatal(err)
	}
	env := newWriteEnvTenant(t, &tn, seedScritture)
	do := func(method, path string, body any) (int, map[string]any) {
		t.Helper()
		res := doRequest(t, env.srv.Client(), env.srv.URL, method, path, auth.RoleAdmin, body)
		var out map[string]any
		if err := json.Unmarshal(res.body, &out); err != nil {
			t.Fatalf("%s %s: %v (%s)", method, path, err, res.body)
		}
		return res.status, out
	}

	if _, err := env.pool.Exec(t.Context(), `UPDATE institutes SET "moduleMonteOreEnabled" = true, "moduleInstrumentLoansEnabled" = true`); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"moduleMonteOreEnabled": true, "moduleInstrumentLoansEnabled": false}
	if st, got := do("GET", "/api/structure/module-settings", nil); st != http.StatusOK ||
		got["moduleMonteOreEnabled"] != true || got["moduleInstrumentLoansEnabled"] != false {
		t.Errorf("GET module-settings = %d %v, atteso %v", st, got, want)
	}

	st, reg := do("GET", "/api/structure/module-settings/registry", nil)
	if st != http.StatusOK {
		t.Fatalf("registry: %d", st)
	}
	available := map[string]any{}
	for _, m := range reg["modules"].([]any) {
		mm := m.(map[string]any)
		available[mm["key"].(string)] = mm["available"]
	}
	if available["monteOre"] != true || available["instrumentLoans"] != false {
		t.Errorf("registry: available = %v", available)
	}

	st, got := do("PUT", "/api/structure/module-settings", map[string]any{"moduleInstrumentLoansEnabled": true})
	if st != http.StatusForbidden || got["code"] != "MODULE_NOT_ENTITLED" || got["module"] != "instrumentLoans" {
		t.Errorf("PUT accensione non acquistato = %d %v", st, got)
	}
	st, got = do("PUT", "/api/structure/module-settings", map[string]any{"moduleInstrumentLoansEnabled": false, "moduleMonteOreEnabled": false})
	if st != http.StatusOK || got["moduleMonteOreEnabled"] != false || got["moduleInstrumentLoansEnabled"] != false {
		t.Errorf("PUT spegnimento = %d %v", st, got)
	}
	var flag bool
	if err := env.pool.QueryRow(t.Context(), `SELECT "moduleInstrumentLoansEnabled" FROM institutes ORDER BY id LIMIT 1`).Scan(&flag); err != nil || flag {
		t.Errorf("flag dei prestiti dopo lo spegnimento = %v (%v)", flag, err)
	}

	if _, err := env.pool.Exec(t.Context(), `UPDATE institutes SET "moduleMonteOreEnabled" = true, "moduleInstrumentLoansEnabled" = true`); err != nil {
		t.Fatal(err)
	}
	st, pub := do("GET", "/api/structure/institutes/public", nil)
	inst, _ := pub["institute"].(map[string]any)
	if st != http.StatusOK || inst == nil || inst["moduleMonteOreEnabled"] != true || inst["moduleInstrumentLoansEnabled"] != false {
		t.Errorf("institutes/public = %d %v", st, pub)
	}
}
