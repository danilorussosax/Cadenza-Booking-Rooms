package bookingsreadapi_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/bookingsreadapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
)

var rotte = []string{
	"/api/bookings",
	"/api/bookings/1",
	"/api/bookings/usage/me",
	"/api/bookings/availability/1",
}

// Senza database dell'istituto nel contesto (errore di composizione) la
// risposta è il 500 generico, senza dettagli interni.
func TestSenzaDatabaseNelContesto(t *testing.T) {
	mux := http.NewServeMux()
	bookingsreadapi.Register(mux, bookingsreadapi.Deps{Authenticate: fakeAuthenticate})
	for _, path := range rotte {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("Authorization", "Bearer "+auth.RoleStudente)
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusInternalServerError || !strings.Contains(rec.Body.String(), `"code":"INTERNAL"`) ||
			strings.Contains(rec.Body.String(), "bookingsreadapi") {
			t.Errorf("%s: %d %s", path, rec.Code, rec.Body)
		}
	}
}

// Le rotte non rispondono senza identità anche se il middleware di
// autenticazione le lascia passare per errore.
func TestRotteSenzaIdentita(t *testing.T) {
	mux := http.NewServeMux()
	passthrough := func(next http.Handler) http.Handler { return next }
	bookingsreadapi.Register(mux, bookingsreadapi.Deps{Authenticate: passthrough})
	for _, path := range rotte {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusUnauthorized || !strings.Contains(rec.Body.String(), `"error":"Non autenticato"`) {
			t.Errorf("%s: %d %s", path, rec.Code, rec.Body)
		}
	}
}

// Solo lettura: nessun metodo di scrittura è registrato.
func TestSoloLettura(t *testing.T) {
	mux := http.NewServeMux()
	bookingsreadapi.Register(mux, bookingsreadapi.Deps{Authenticate: fakeAuthenticate})
	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodPatch} {
		for _, path := range rotte {
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, httptest.NewRequest(method, path, nil))
			if rec.Code != http.StatusMethodNotAllowed {
				t.Errorf("%s %s: %d", method, path, rec.Code)
			}
		}
	}
}

func TestRegisterSenzaAuthenticate(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("Register senza Authenticate non va in panic")
		}
	}()
	bookingsreadapi.Register(http.NewServeMux(), bookingsreadapi.Deps{})
}
