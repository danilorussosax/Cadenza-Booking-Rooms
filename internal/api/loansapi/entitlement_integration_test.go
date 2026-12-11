package loansapi_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/loansapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/reqctx"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/tenancy"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/testpg"
)

// TestIntegrazioneGuardiaEntitlement: il flag dell'istituto acceso non basta,
// serve anche il modulo acquistato nel registro; senza tenant nel contesto la
// guardia resta chiusa.
func TestIntegrazioneGuardiaEntitlement(t *testing.T) {
	pool := testpg.TenantDB(t) // nessun istituto: flag acceso per default
	solo, err := tenancy.New(tenancy.Spec{ID: "00000000-0000-4000-8000-0000000000ab", Slug: "solo-mo",
		Status: tenancy.StatusActive, Modules: []string{tenancy.EntitlementMonteOre}})
	if err != nil {
		t.Fatal(err)
	}
	h := loansapi.ModuleGuard(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	cases := []struct {
		name string
		ctx  func(*http.Request) *http.Request
		want int
	}{
		{"acquistato", func(r *http.Request) *http.Request { return r.WithContext(testpg.WithEntitledTenant(r.Context())) }, http.StatusNoContent},
		{"non acquistato", func(r *http.Request) *http.Request { return r.WithContext(tenancy.NewContext(r.Context(), solo)) }, http.StatusNotFound},
		{"senza tenant", func(r *http.Request) *http.Request { return r }, http.StatusNotFound},
	}
	for _, c := range cases {
		conn, err := pool.Acquire(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest("GET", "/api/instruments", nil)
		r = c.ctx(r.WithContext(reqctx.WithTenantDB(r.Context(), conn)))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		conn.Release()
		if rec.Code != c.want {
			t.Errorf("%s: stato %d, atteso %d (%s)", c.name, rec.Code, c.want, rec.Body)
		}
		if c.want == http.StatusNotFound && !strings.Contains(rec.Body.String(), `"MODULE_DISABLED"`) {
			t.Errorf("%s: corpo %s", c.name, rec.Body)
		}
	}
}
