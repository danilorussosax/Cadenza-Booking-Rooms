package structureapi_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/structureapi"
)

// Senza database dell'istituto nel contesto (errore di composizione) la
// risposta è il 500 generico, senza dettagli interni.
func TestSenzaDatabaseNelContesto(t *testing.T) {
	mux := http.NewServeMux()
	structureapi.Register(mux, structureapi.Deps{Authenticate: fakeAuthenticate})
	for _, path := range []string{"/api/courses", "/api/public/institute"} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusInternalServerError || !strings.Contains(rec.Body.String(), `"code":"INTERNAL"`) ||
			strings.Contains(rec.Body.String(), "structureapi") {
			t.Errorf("%s: %d %s", path, rec.Code, rec.Body)
		}
	}
}

// Una rotta riservata non risponde senza identità anche se il middleware di
// autenticazione la lascia passare per errore.
func TestRotteRiservateSenzaIdentita(t *testing.T) {
	mux := http.NewServeMux()
	passthrough := func(next http.Handler) http.Handler { return next }
	structureapi.Register(mux, structureapi.Deps{Authenticate: passthrough})
	for _, path := range []string{"/api/structure/rooms", "/api/structure/buildings", "/api/structure/buildings/1"} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusUnauthorized || !strings.Contains(rec.Body.String(), `"error":"Non autenticato"`) {
			t.Errorf("%s: %d %s", path, rec.Code, rec.Body)
		}
	}
}
