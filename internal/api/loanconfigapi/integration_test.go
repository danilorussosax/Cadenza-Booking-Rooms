package loanconfigapi_test

import (
	"net/http"
	"strconv"
	"testing"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit/confronto"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/loanconfigapi"
)

const seed = confronto.SeedUsers + `
INSERT INTO instruments (id, code, name, family, "createdAt", "updatedAt") VALUES (7, 'CH-01', 'Chitarra', 'corde', '2026-01-01', '2026-01-01');
INSERT INTO courses (id, code, name, "createdAt", "updatedAt") VALUES (2, 'VIO', 'Violino', '2026-01-01', '2026-01-01'), (1, 'PIA', 'Pianoforte', '2026-01-01', '2026-01-01');
`

func itoa(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }

func register(mux *http.ServeMux, authn func(http.Handler) http.Handler) {
	loanconfigapi.Register(mux, loanconfigapi.Deps{Authenticate: authn})
}

// TestIntegrazioneQuoteERegole: ciclo completo di quote e regole sulla 2.0
// (il confronto con la 1.x è in loansapi, TestIntegrazioneConfronto1xPrestiti).
func TestIntegrazioneQuoteERegole(t *testing.T) {
	env := confronto.NewGoEnv(t, register, seed)
	const quotas, rules = "/api/admin/instrument-loan-quotas", "/api/admin/instrument-loan-rules"

	if res := env.Do(t, "GET", quotas, "studente", nil); res.Status != http.StatusForbidden {
		t.Errorf("studente: %d", res.Status)
	}
	if res := env.Do(t, "GET", quotas, "pending", nil); res.Status != http.StatusForbidden {
		t.Errorf("admin in attesa: %d", res.Status)
	}
	q := env.JSON(t, "POST", quotas, "admin", map[string]any{"role": "studente", "scopeKind": "instrument", "scopeValue": " 7 ", "maxConcurrent": 1, "maxDaysPerYear": 0}, http.StatusCreated)
	quota := q["quota"].(map[string]any)
	if quota["scopeValue"] != "7" || quota["isActive"] != true {
		t.Errorf("quota creata: %v", quota)
	}
	env.JSON(t, "POST", quotas, "admin", map[string]any{"role": "studente", "scopeKind": "instrument", "scopeValue": "7", "maxConcurrent": 2, "maxDaysPerYear": 0}, http.StatusConflict)
	env.JSON(t, "POST", quotas, "admin", map[string]any{"role": "studente", "scopeKind": "instrument", "scopeValue": "8", "maxConcurrent": 2, "maxDaysPerYear": 0}, http.StatusNotFound)
	bad := env.JSON(t, "POST", quotas, "admin", map[string]any{"role": "docente", "scopeKind": "global", "maxConcurrent": 0, "maxDaysPerYear": 0}, http.StatusBadRequest)
	if bad["error"] != "Almeno uno tra maxConcurrent e maxDaysPerYear deve essere > 0" {
		t.Errorf("errore: %v", bad)
	}
	id := quota["id"].(float64)
	up := env.JSON(t, "PUT", quotas+"/"+itoa(id), "admin", map[string]any{"maxDaysPerYear": 10, "isActive": false}, http.StatusOK)
	if got := up["quota"].(map[string]any); got["maxDaysPerYear"] != float64(10) || got["isActive"] != false {
		t.Errorf("quota modificata: %v", got)
	}
	list := env.JSON(t, "GET", quotas+"?isActive=false", "admin", nil, http.StatusOK)
	if n := len(list["quotas"].([]any)); n != 1 {
		t.Errorf("quote disattivate: %d", n)
	}
	env.JSON(t, "DELETE", quotas+"/"+itoa(id), "admin", nil, http.StatusOK)
	env.JSON(t, "DELETE", quotas+"/"+itoa(id), "admin", nil, http.StatusNotFound)

	r := env.JSON(t, "PUT", rules+"/archi", "admin", map[string]any{"allowedCourseIds": []any{1, 2, 99}, "notes": "  x "}, http.StatusOK)
	rule := r["rule"].(map[string]any)
	if ids := rule["allowedCourseIds"].([]any); len(ids) != 2 || ids[0] != float64(2) || rule["notes"] != "x" {
		t.Errorf("regola: %v", rule)
	}
	all := env.JSON(t, "GET", rules, "admin", nil, http.StatusOK)["rules"].([]any)
	if len(all) != 9 || all[0].(map[string]any)["configured"] != true || all[1].(map[string]any)["configured"] != false {
		t.Errorf("regole: %v", all)
	}
	env.JSON(t, "PUT", rules+"/flauti", "admin", map[string]any{}, http.StatusBadRequest)
	env.JSON(t, "DELETE", rules+"/archi", "admin", nil, http.StatusOK)

	if _, err := env.Pool.Exec(t.Context(), `UPDATE institutes SET "moduleInstrumentLoansEnabled" = false`); err != nil {
		t.Fatal(err)
	}
	off := env.JSON(t, "GET", quotas, "", nil, http.StatusNotFound)
	if off["code"] != "MODULE_DISABLED" {
		t.Errorf("modulo spento: %v", off)
	}
}
