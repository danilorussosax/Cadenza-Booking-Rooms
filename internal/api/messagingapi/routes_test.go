package messagingapi_test

import (
	"net/http"
	"testing"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit/confronto"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/messagingapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/usersapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/booking/lifecycle"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/booking/validate"
)

// Le rotte /api/users/me/bot-bindings convivono con quelle di usersapi
// (/api/users/{id}, …) sullo stesso mux, come nel core: nessun conflitto
// di pattern (ServeMux andrebbe in panic).
func TestRotteSenzaConflitti(t *testing.T) {
	life, err := lifecycle.New(lifecycle.Config{Validator: validate.New()})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	usersapi.Register(mux, usersapi.Deps{Authenticate: confronto.FakeAuthenticate})
	messagingapi.Register(mux, messagingapi.Deps{
		Authenticate: confronto.FakeAuthenticate,
		SettingsKey:  settingsKey(t),
		Bookings:     life,
	})
	for _, c := range []struct{ method, path, pattern string }{
		{"GET", "/api/users/me/bot-bindings", "GET /api/users/me/bot-bindings"},
		{"DELETE", "/api/users/me/bot-bindings/3", "DELETE /api/users/me/bot-bindings/{id}"},
		{"GET", "/api/users/7", "GET /api/users/{id}"},
		{"POST", "/api/messaging/telegram/webhook", "POST /api/messaging/telegram/webhook"},
	} {
		req, _ := http.NewRequest(c.method, c.path, nil)
		if _, p := mux.Handler(req); p != c.pattern {
			t.Errorf("%s %s → %q, atteso %q", c.method, c.path, p, c.pattern)
		}
	}
}
