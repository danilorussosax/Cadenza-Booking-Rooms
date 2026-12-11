package oauthadminapi

import (
	"net/http"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
)

// checkGoogleGroups è POST /api/admin/oauth-settings/google-groups-check:
// con la chiave salvata legge da Google i gruppi dell'email indicata, per
// provare la configurazione senza dover fare un accesso. Non scrive nulla.
func (h *handlers) checkGoogleGroups(w http.ResponseWriter, r *http.Request) error {
	q, err := configkit.Queries(r)
	if err != nil {
		return err
	}
	s, err := h.getOrCreate(r, q)
	if err != nil {
		return err
	}
	body, err := configkit.ReadBody(w, r)
	if err != nil {
		return err
	}
	email, _ := configkit.StringOf(body["email"])
	email = configkit.JSTrim(email)
	if email == "" {
		return apierror.New(apierror.CodeValidationFailed, "Indica l'email da controllare")
	}
	enc := or(s.GoogleGroupsKeyEncrypted, "")
	if enc == "" {
		return apierror.New(apierror.CodeValidationFailed, "Carica prima la chiave dell'account di servizio")
	}
	key, ok := h.key.Decrypt(enc)
	if !ok {
		return apierror.New(apierror.CodeValidationFailed, "La chiave salvata non si decifra: caricala di nuovo")
	}
	groups, err := h.gg.GroupNames(r.Context(), key, or(s.GoogleGroupsAdminEmail, ""), email)
	if err != nil {
		h.log.WarnContext(r.Context(), "prova gruppi Google fallita", "err", err)
		return configkit.WriteJSON(w, http.StatusOK, map[string]any{"ok": false, "groups": []string{}})
	}
	return configkit.WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "groups": groups})
}
