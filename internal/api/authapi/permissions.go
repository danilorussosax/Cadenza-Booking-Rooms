package authapi

import (
	"net/http"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/access"
)

// getPermissions è GET /api/auth/permissions (solo 2.0, ADR-001): i permessi
// dell'utente corrente e se gli serve il 2FA. L'interfaccia abilita voci e
// pulsanti da qui e non rifà le regole dei ruoli. Non cambia /api/auth/me, che
// resta identico alla 1.x.
func (h *handler) getPermissions(w http.ResponseWriter, r *http.Request) error {
	id, err := identity(r)
	if err != nil {
		return err
	}
	granted := access.Granted(id.User)
	perms := make([]string, len(granted))
	for i, p := range granted {
		perms[i] = string(p)
	}
	return writeJSON(w, http.StatusOK, struct {
		Permissions   []string `json:"permissions"`
		TwoFARequired bool     `json:"twoFaRequired"`
	}{perms, access.RequiresTwoFA(id.User)})
}
