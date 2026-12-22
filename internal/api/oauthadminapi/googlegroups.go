package oauthadminapi

import (
	"net/http"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/accessstore"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
)

// checkGoogleGroups è POST /api/admin/oauth-settings/google-groups-check:
// con la chiave salvata legge da Google i gruppi e l'unità organizzativa
// dell'email indicata, per provare la configurazione senza dover fare un
// accesso. Non scrive nulla.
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
	admin := or(s.GoogleGroupsAdminEmail, "")
	// Come all'accesso: i gruppi si leggono solo se una regola ne nomina uno,
	// così chi lavora solo con le UO non concede (né prova) la lettura dei gruppi.
	needGroups, _, err := accessstore.DirectoryNeeds(r.Context(), q, &s)
	if err != nil {
		return err
	}
	out := map[string]any{"ok": true, "groups": []string{}, "groupsChecked": needGroups, "orgUnitOk": true, "orgUnit": ""}
	if needGroups {
		if groups, err := h.gg.GroupNames(r.Context(), key, admin, email); err != nil {
			h.log.WarnContext(r.Context(), "prova gruppi Google fallita", "err", err)
			out["ok"] = false
		} else {
			out["groups"] = groups
		}
	}
	// L'UO richiede un permesso in più (lettura degli utenti): la prova la
	// riporta a parte, così si vede quale dei due manca.
	if ou, err := h.gg.OrgUnitPath(r.Context(), key, admin, email); err != nil {
		h.log.WarnContext(r.Context(), "prova UO Google fallita", "err", err)
		out["orgUnitOk"] = false
	} else {
		out["orgUnit"] = ou
	}
	return configkit.WriteJSON(w, http.StatusOK, out)
}
