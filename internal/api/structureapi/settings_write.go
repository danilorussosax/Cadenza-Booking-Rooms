package structureapi

import (
	"encoding/json"
	"net/http"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/tenancy"
)

// Impostazioni sul primo istituto (il "singleton" della 1.x):
// routes/structure/moduleSettings.js e checkInSettings.js.

// moduleSettingsJSON è la risposta di PUT /module-settings: un booleano per
// colonna del registry dei moduli (services/moduleFlags.js), nel suo ordine.
type moduleSettingsJSON struct {
	ModuleMonteOreEnabled        bool `json:"moduleMonteOreEnabled"`
	ModuleInstrumentLoansEnabled bool `json:"moduleInstrumentLoansEnabled"`
}

// errInstituteNotConfigured è il 404 delle impostazioni senza istituto.
var errInstituteNotConfigured = apierror.HTTP(http.StatusNotFound, msgInstituteNotConfigure)

// updateModuleSettings è PUT /api/structure/module-settings: accetta solo i
// booleani sotto le colonne del registry e ignora il resto. Attivare un
// modulo che l'istituto non ha acquistato (entitlement del registro) è un
// 403 MODULE_NOT_ENTITLED; spegnerlo è sempre ammesso. La risposta riporta i
// valori effettivi, come GET /module-settings.
func (wr *writer) updateModuleSettings(w http.ResponseWriter, r *http.Request) error {
	b, err := readBody(w, r)
	if err != nil {
		return err
	}
	tenant, _ := tenancy.FromContext(r.Context())
	var out moduleSettingsJSON
	err = inTx(r.Context(), func(q *tenantdb.Queries) error {
		old, err := q.LockFirstInstitute(r.Context())
		if err != nil {
			return notFound(err, errInstituteNotConfigured)
		}
		row := old
		valid := false
		for _, m := range []struct {
			column string
			key    string
			dst    *bool
		}{
			{"moduleMonteOreEnabled", tenancy.ModuleMonteOre, &row.ModuleMonteOreEnabled},
			{"moduleInstrumentLoansEnabled", tenancy.ModuleInstrumentLoans, &row.ModuleInstrumentLoansEnabled},
		} {
			if v, ok := boolOf(b[m.column]); ok {
				if v && !tenant.Entitled(m.key) {
					return apierror.New(apierror.CodeModuleNotEntitled,
						"Modulo non incluso nel piano dell'istituto",
						apierror.WithStatus(http.StatusForbidden), apierror.WithExtra("module", m.key))
				}
				*m.dst = v
				valid = true
			}
		}
		if !valid {
			return apierror.New(apierror.CodeValidation, "Nessun flag valido nel body")
		}
		saved := old
		if !instituteChanged(old, row) {
			saved = old
		} else if saved, err = q.UpdateInstitute(r.Context(), updateInstituteParams(row)); err != nil {
			return err
		}
		out = effectiveModuleSettings(r, saved.ModuleMonteOreEnabled, saved.ModuleInstrumentLoansEnabled)
		return nil
	})
	if err != nil {
		return err
	}
	return writeJSON(w, out)
}

// cidrError è un CIDR rifiutato: { index, value, error }.
type cidrError struct {
	Index int             `json:"index"`
	Value json.RawMessage `json:"value"`
	Error string          `json:"error"`
}

// msgEmptyCidrs è l'avviso per il controllo di rete attivo senza CIDR.
const msgEmptyCidrs = "Lista CIDR vuota: nessun client potrà effettuare check-in finché non aggiungi almeno un CIDR."

// updateCheckInSettings è PUT /api/structure/checkin-settings: toggle della
// restrizione di rete e lista CIDR (IPv4/IPv6), validata e normalizzata.
func (wr *writer) updateCheckInSettings(w http.ResponseWriter, r *http.Request) error {
	b, err := readBody(w, r)
	if err != nil {
		return err
	}
	type response struct {
		CheckInRequireInstituteNetwork bool     `json:"checkInRequireInstituteNetwork"`
		InstituteNetworkCidrs          []string `json:"instituteNetworkCidrs"`
		Warnings                       []string `json:"warnings"`
	}
	var out response
	err = inTx(r.Context(), func(q *tenantdb.Queries) error {
		old, err := q.LockFirstInstitute(r.Context())
		if err != nil {
			return notFound(err, errInstituteNotConfigured)
		}
		enabled, ok := boolOf(b["checkInRequireInstituteNetwork"])
		if !ok {
			return apierror.New(apierror.CodeValidation, "checkInRequireInstituteNetwork deve essere booleano")
		}
		items, ok := arrayOf(b["instituteNetworkCidrs"])
		if !ok {
			return apierror.New(apierror.CodeValidation, "instituteNetworkCidrs deve essere un array")
		}
		normalized := []string{}
		var errs []cidrError
		for i, it := range items {
			s, isString := stringOf(it)
			n, msg := validateCidr(s, isString)
			if msg != "" {
				errs = append(errs, cidrError{Index: i, Value: rawOrNull(it), Error: msg})
				continue
			}
			normalized = append(normalized, n)
		}
		if len(errs) > 0 {
			return apierror.New(apierror.CodeInvalidCIDR, "CIDR non validi", apierror.WithExtra("errors", errs))
		}
		cidrs, err := json.Marshal(normalized)
		if err != nil {
			return err
		}
		row := old
		row.CheckInRequireInstituteNetwork = enabled
		row.InstituteNetworkCidrs = cidrs
		if instituteChanged(old, row) {
			if _, err := q.UpdateInstitute(r.Context(), updateInstituteParams(row)); err != nil {
				return err
			}
		}
		out = response{CheckInRequireInstituteNetwork: enabled, InstituteNetworkCidrs: normalized, Warnings: []string{}}
		if enabled && len(normalized) == 0 {
			out.Warnings = append(out.Warnings, msgEmptyCidrs)
		}
		return nil
	})
	if err != nil {
		return err
	}
	return writeJSON(w, out)
}
