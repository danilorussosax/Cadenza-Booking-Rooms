package monteore

import (
	"context"
	"encoding/json"
	"math"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// Contratto del docente (teacherContractService.js): validazione dei campi
// contrattuali nella modifica di un utente e richiesta di rivalidazione dei
// piani quando il contratto cambia.

// builtinContracts sono i codici di contratto ammessi anche senza una riga
// in contract_types.
var builtinContracts = map[string]bool{
	ContractTitolare: true, ContractTempoDefinito: true, ContractCollaborazione: true,
	"contratto_orario": true, "supplente": true, "altro": true,
}

// ContractInput sono i campi contrattuali del corpo (nil = assenti).
type ContractInput struct {
	ContractType                json.RawMessage
	MonteOreAnnualHoursOverride json.RawMessage
	MonteOreBypassDayConstraint json.RawMessage
	MonteOreOverrideReason      json.RawMessage
}

// ContractFields sono i valori da salvare sull'utente.
type ContractFields struct {
	ContractType                *string
	MonteOreAnnualHoursOverride *float64
	MonteOreBypassDayConstraint bool
	MonteOreOverrideReason      *string
}

// MarshalJSON: le chiavi della 1.x.
func (f ContractFields) MarshalJSON() ([]byte, error) {
	var hours any
	if f.MonteOreAnnualHoursOverride != nil {
		hours = *f.MonteOreAnnualHoursOverride
	}
	return NewObject("contractType", strValue(f.ContractType), "monteOreAnnualHoursOverride", hours,
		"monteOreBypassDayConstraint", f.MonteOreBypassDayConstraint,
		"monteOreOverrideReason", strValue(f.MonteOreOverrideReason)).MarshalJSON()
}

// ValidateContract è contractFields: unisce il corpo ai valori attuali
// dell'utente (user nil = utente nuovo) e applica le regole del contratto.
func ValidateContract(ctx context.Context, db tenantdb.DBTX, in ContractInput, user *tenantdb.User) (ContractFields, error) {
	q := tenantdb.New(db)
	var out ContractFields
	// Codice del contratto.
	if in.ContractType == nil {
		if user != nil {
			out.ContractType = user.ContractType
		}
	} else if v := rawValue(in.ContractType); truthy(v) {
		out.ContractType = ptr(jsString(v))
	}
	// Ore.
	if in.MonteOreAnnualHoursOverride == nil {
		if user != nil {
			out.MonteOreAnnualHoursOverride = user.MonteOreAnnualHoursOverride
		}
	} else if v := rawValue(in.MonteOreAnnualHoursOverride); v != nil && v != "" {
		out.MonteOreAnnualHoursOverride = ptr(jsToNumber(v))
	}
	var ct *tenantdb.ContractType
	if out.ContractType != nil {
		var err error
		if ct, err = optional(q.MoContractTypeByCode(ctx, *out.ContractType)); err != nil {
			return ContractFields{}, err
		}
		if ct == nil && !builtinContracts[*out.ContractType] {
			return ContractFields{}, failCode("Contratto non trovato", "INVALID_CONTRACT_TYPE")
		}
	}
	code := ""
	if out.ContractType != nil {
		code = *out.ContractType
	}
	hours := out.MonteOreAnnualHoursOverride
	if (code == ContractCollaborazione || (ct != nil && ct.RequiresIndividualHours)) && !(hours != nil && *hours > 0) {
		return ContractFields{}, failCode("Definisci le ore annuali della collaborazione", CodeContractHoursRequired)
	}
	if hours != nil {
		h := *hours
		if math.IsNaN(h) || math.IsInf(h, 0) || h <= 0 || h > 1500 || math.Abs(h*60-jsRound(h*60)) > 0.00001 {
			return ContractFields{}, failCode("Ore contrattuali non valide", "INVALID_HOURS")
		}
		if code == ContractTempoDefinito && h > 162 {
			e := failCode("Tempo definito: massimo 162 ore", CodeHoursAboveLimit)
			e.Params = NewObject("hours", 162.0)
			return ContractFields{}, e
		}
		if code == ContractTitolare && h != 324 {
			e := failCode("Cattedra intera: 324 ore", CodeHoursNotMatchingContract)
			e.Params = NewObject("hours", 324.0)
			return ContractFields{}, e
		}
	}
	if in.MonteOreBypassDayConstraint == nil {
		out.MonteOreBypassDayConstraint = user != nil && user.MonteOreBypassDayConstraint
	} else {
		out.MonteOreBypassDayConstraint = truthy(rawValue(in.MonteOreBypassDayConstraint))
	}
	if in.MonteOreOverrideReason == nil {
		if user != nil {
			out.MonteOreOverrideReason = user.MonteOreOverrideReason
		}
	} else if v := rawValue(in.MonteOreOverrideReason); truthy(v) {
		out.MonteOreOverrideReason = ptr(jsString(v))
	}
	return out, nil
}

// FlagChangedPlans è flagChangedPlans: se contratto, ore o deroga sui giorni
// cambiano, i piani inviati, approvati o generati del docente richiedono la
// rivalidazione del coordinatore. Va chiamata nella transazione che salva
// l'utente.
func (s *Service) FlagChangedPlans(ctx context.Context, db tenantdb.DBTX, user tenantdb.User, f ContractFields) error {
	if eqPtr(user.ContractType, f.ContractType) && eqPtr(user.MonteOreAnnualHoursOverride, f.MonteOreAnnualHoursOverride) &&
		user.MonteOreBypassDayConstraint == f.MonteOreBypassDayConstraint {
		return nil
	}
	return mapDBError(tenantdb.New(db).MoFlagRevalidation(ctx, tenantdb.MoFlagRevalidationParams{
		Reason: ptr("Il contratto del docente è cambiato: il revisore deve rivalidare il piano."),
		Now:    s.now(), UserID: user.ID,
	}))
}
