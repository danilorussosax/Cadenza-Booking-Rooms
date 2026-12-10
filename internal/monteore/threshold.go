package monteore

import (
	"context"
	"math"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// Fonti della soglia (resolveAnnualThreshold).
const (
	SourceUserOverride        = "user_override"
	SourceContractTypeDefault = "contract_type_default"
	SourceInstituteSettings   = "institute_settings"
	SourceDefault             = "default"
)

// Contratti con regole fisse.
const (
	ContractTitolare       = "titolare"
	ContractTempoDefinito  = "tempo_definito"
	ContractCollaborazione = "collaborazione"
)

// ResolveThreshold è resolveAnnualThreshold di monteOreThresholdService.js:
// la soglia annua del docente in cascata (deroga dell'utente, default del
// tipo di contratto, impostazioni dell'anno, 324 ore), la modalità
// (minimum/exact/maximum) e il bypass del vincolo sui giorni.
func ResolveThreshold(ctx context.Context, db tenantdb.DBTX, userID int64, academicYear string) (Rule, error) {
	return resolveThreshold(ctx, tenantdb.New(db), userID, academicYear)
}

func resolveThreshold(ctx context.Context, q *tenantdb.Queries, userID int64, academicYear string) (Rule, error) {
	var user *tenantdb.User
	if id, ok := int32Of(userID); ok {
		var err error
		if user, err = optional(q.MoUserByID(ctx, id)); err != nil {
			return Rule{}, err
		}
	}
	if user == nil {
		return Rule{}, &Error{Status: 404, Message: "Utente non trovato"}
	}
	code := ""
	if user.ContractType != nil {
		code = *user.ContractType
	}
	var ct *tenantdb.ContractType
	if code != "" {
		var err error
		if ct, err = optional(q.MoContractTypeByCode(ctx, code)); err != nil {
			return Rule{}, err
		}
	}
	var settings *Settings
	needSettings := user.MonteOreAnnualHoursOverride == nil && (ct == nil || ct.DefaultHours == nil)
	if needSettings {
		r, err := optional(q.MoSettingsByYear(ctx, academicYear))
		if err != nil {
			return Rule{}, err
		}
		if r != nil {
			settings = newSettings(*r)
		}
	}
	return thresholdOf(user, ct, settings)
}

// thresholdOf è la parte pura di resolveAnnualThreshold.
func thresholdOf(user *tenantdb.User, ct *tenantdb.ContractType, settings *Settings) (Rule, error) {
	code := ""
	if user.ContractType != nil {
		code = *user.ContractType
	}
	r := Rule{BypassDayConstraint: user.MonteOreBypassDayConstraint || (ct != nil && ct.BypassDayConstraintDefault)}
	switch {
	case code == ContractTitolare || code == ContractCollaborazione:
		r.Mode = ModeExact
	case code == ContractTempoDefinito:
		r.Mode = ModeMaximum
	case ct != nil && ct.HoursMode != "":
		r.Mode = ct.HoursMode
	default:
		r.Mode = ModeMinimum
	}
	override := user.MonteOreAnnualHoursOverride
	if (code == ContractCollaborazione || (ct != nil && ct.RequiresIndividualHours)) && !(override != nil && *override > 0) {
		return Rule{}, failCode("Definisci le ore annuali del contratto di collaborazione nell’utenza docente", CodeContractHoursRequired)
	}
	if code != "" {
		r.ContractType = &code
	}
	if ct != nil {
		// `contractTypeRow?.label || null`, tranne nel ramo del default del
		// contratto, dove la 1.x usa la label così com'è.
		r.ContractTypeLabel = emptyToNil(&ct.Label)
	}
	r.Reason = emptyToNil(user.MonteOreOverrideReason)
	switch {
	case override != nil:
		switch code {
		case ContractTitolare:
			r.MinHours = 324
		case ContractTempoDefinito:
			r.MinHours = jsMin(162, *override)
		default:
			r.MinHours = *override
		}
		r.Source = SourceUserOverride
	case ct != nil && ct.DefaultHours != nil:
		switch code {
		case ContractTitolare:
			r.MinHours = 324
		case ContractTempoDefinito:
			r.MinHours = 162
		default:
			r.MinHours = *ct.DefaultHours
		}
		r.Source = SourceContractTypeDefault
		r.ContractTypeLabel = &ct.Label
	default:
		switch {
		case code == ContractTempoDefinito:
			r.MinHours = 162
		case code == ContractTitolare:
			r.MinHours = 324
		case settings != nil:
			r.MinHours = settings.MinRequiredHours
		default:
			r.MinHours = DefaultMinHours
		}
		r.Source = SourceDefault
		if settings != nil {
			r.Source = SourceInstituteSettings
		}
	}
	return r, nil
}

// jsMin è Math.min con NaN contagioso.
func jsMin(a, b float64) float64 {
	if math.IsNaN(a) || math.IsNaN(b) {
		return math.NaN()
	}
	return math.Min(a, b)
}

// emptyToNil è `x || null` per una stringa nullable.
func emptyToNil(p *string) *string {
	if p == nil || *p == "" {
		return nil
	}
	return p
}
