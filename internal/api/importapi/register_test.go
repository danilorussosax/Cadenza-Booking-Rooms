package importapi_test

import (
	"net/http"
	"testing"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/importapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/monteoreadminapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/structureapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/config"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/importer"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/monteore"
)

// TestRegisterAccantoAlleAltreRotte: le rotte convivono sullo stesso mux con
// quelle del Monte Ore admin (GET /api/admin/monte-ore/{id}) e dei corsi
// (GET /api/courses/{id}), come nel core, e le più specifiche vincono.
func TestRegisterAccantoAlleAltreRotte(t *testing.T) {
	pass := func(h http.Handler) http.Handler { return h }
	mo := monteore.New(monteore.Config{})
	mux := http.NewServeMux()
	monteoreadminapi.Register(mux, monteoreadminapi.Deps{Authenticate: pass, MonteOre: mo})
	structureapi.Register(mux, structureapi.Deps{Authenticate: pass})
	importapi.Register(mux, importapi.Deps{Authenticate: pass, MonteOre: mo,
		Exporter: &importer.Exporter{Config: config.ExcelExport{Dir: t.TempDir()}}})
	for _, c := range []struct{ method, path, pattern string }{
		{"GET", "/api/admin/monte-ore/import-template.xlsx", "GET /api/admin/monte-ore/import-template.xlsx"},
		{"POST", "/api/admin/monte-ore/import", "POST /api/admin/monte-ore/import"},
		{"POST", "/api/courses/import", "POST /api/courses/import"},
		{"GET", "/api/admin/integrations/runs/3/compare-previous", "GET /api/admin/integrations/runs/{id}/compare-previous"},
	} {
		req, _ := http.NewRequest(c.method, c.path, nil)
		if _, p := mux.Handler(req); p != c.pattern {
			t.Errorf("%s %s → %q, atteso %q", c.method, c.path, p, c.pattern)
		}
	}
	for name, deps := range map[string]importapi.Deps{
		"senza MonteOre":     {Authenticate: pass, Exporter: &importer.Exporter{}},
		"senza Exporter":     {Authenticate: pass, MonteOre: mo},
		"senza Authenticate": {MonteOre: mo, Exporter: &importer.Exporter{}},
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%s: atteso panic", name)
				}
			}()
			importapi.Register(http.NewServeMux(), deps)
		}()
	}
}
