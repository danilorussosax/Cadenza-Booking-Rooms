package usersapi

import (
	"context"
	"errors"
	"math"
	"net/http"
	"slices"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/jsmath"

	"github.com/jackc/pgx/v5"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// Contratto del docente: services/teacherContractService.js della 1.x.

// knownContractCodes sono i codici accettati anche senza una riga in
// contract_types (contractFields).
var knownContractCodes = []string{"titolare", "tempo_definito", "collaborazione", "contratto_orario", "supplente", "altro"}

// legacyContractCodes sono i 4 codici storici che l'override Monte Ore
// accetta sempre.
var legacyContractCodes = []string{"titolare", "contratto_orario", "supplente", "altro"}

// contract sono i campi del contratto calcolati da contractFields.
type contract struct {
	ContractType   *string
	HoursOverride  *float64
	BypassDay      bool
	OverrideReason *string
}

// contractInput sono i campi del corpo che contractFields legge, già
// interpretati; un campo nil è undefined (si tiene il valore dell'utente).
type contractInput struct {
	contractType   *contractValue
	hours          *hoursValue
	bypass         *bool
	overrideReason *contractValue
}

// contractValue è un valore stringa del corpo dopo `x || null`: nil = null.
type contractValue struct{ v *string }

// hoursValue è monteOreAnnualHoursOverride dopo la conversione della 1.x:
// null/” → nil, altrimenti Number(x) (nan=true se NaN).
type hoursValue struct {
	v   *float64
	nan bool
}

// contractInputFromBody legge i campi del contratto dal corpo come
// contractFields(req.body, …).
func contractInputFromBody(b body) (contractInput, error) {
	var in contractInput
	if raw, ok := b["contractType"]; ok {
		cv, err := orNull(b, "contractType", raw)
		if err != nil {
			return in, err
		}
		in.contractType = &cv
	}
	if raw, ok := b["monteOreAnnualHoursOverride"]; ok {
		hv := hoursValue{}
		if k := kindOf(raw); k != kindNull && !(k == kindString && jsString(raw) == "") {
			if n, ok := jsNumberOf(raw); ok && !math.IsNaN(n) {
				hv.v = &n
			} else {
				hv.nan = true
			}
		}
		in.hours = &hv
	}
	if raw, ok := b["monteOreBypassDayConstraint"]; ok {
		t := jsTruthy(raw)
		in.bypass = &t
	}
	if raw, ok := b["monteOreOverrideReason"]; ok {
		cv, err := orNull(b, "monteOreOverrideReason", raw)
		if err != nil {
			return in, err
		}
		in.overrideReason = &cv
	}
	return in, nil
}

// orNull è `x || null` per una colonna STRING: valori falsi → null, oggetti
// e array → errore di validazione di Sequelize, il resto come testo.
func orNull(b body, field string, raw []byte) (contractValue, error) {
	if !jsTruthy(raw) {
		return contractValue{}, nil
	}
	s, err := sequelizeString(b, field)
	if err != nil {
		return contractValue{}, err
	}
	return contractValue{v: s}, nil
}

// sequelizeString è il valore di una colonna STRING come la scrive
// Sequelize: stringhe così come sono, numeri e booleani come testo; oggetti e
// array sono un errore di validazione (400 VALIDATION_FAILED).
func sequelizeString(b body, field string) (*string, error) {
	raw := b[field]
	switch kindOf(raw) {
	case kindAbsent, kindNull:
		return nil, nil
	case kindObject, kindArray:
		return nil, apierror.New(apierror.CodeValidationFailed, "Validazione fallita",
			apierror.WithDetails([]map[string]string{{"field": field, "message": field + " cannot be an array or an object"}}))
	}
	s := jsString(raw)
	return &s, nil
}

// fail è fail() di services/monteOrePlanRules.js: { error, code, params? }.
func fail(msg string, code apierror.Code, params map[string]any) error {
	opts := []apierror.Option{apierror.WithStatus(http.StatusBadRequest)}
	if params != nil {
		opts = append(opts, apierror.WithParams(params))
	}
	return apierror.New(code, msg, opts...)
}

// contractFields replica contractFields della 1.x: valida tipo di contratto
// e ore e restituisce i campi da scrivere. user è il docente (nil alla
// creazione).
func contractFields(ctx context.Context, q *tenantdb.Queries, in contractInput, user *tenantdb.User) (contract, error) {
	var out contract
	var code *string
	switch {
	case in.contractType != nil:
		code = in.contractType.v
	case user != nil:
		code = user.ContractType
	}
	var hours *float64
	hoursNaN := false
	switch {
	case in.hours != nil:
		hours, hoursNaN = in.hours.v, in.hours.nan
	case user != nil:
		hours = user.MonteOreAnnualHoursOverride
	}

	requiresHours := false
	if code != nil && *code != "" {
		ct, err := q.UsersAdminContractType(ctx, *code)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			if !slices.Contains(knownContractCodes, *code) {
				return out, fail("Contratto non trovato", apierror.CodeInvalidContractType, nil)
			}
		case err != nil:
			return out, err
		default:
			requiresHours = ct.RequiresIndividualHours
		}
	}
	codeIs := func(s string) bool { return code != nil && *code == s }
	// !(hours > 0): falso anche per null e NaN.
	if (codeIs("collaborazione") || requiresHours) && !(hours != nil && !hoursNaN && *hours > 0) {
		return out, fail("Definisci le ore annuali della collaborazione", apierror.CodeContractHoursRequired, nil)
	}
	if hoursNaN {
		return out, fail("Ore contrattuali non valide", apierror.CodeInvalidHours, nil)
	}
	if hours != nil {
		h := *hours
		if math.IsInf(h, 0) || h <= 0 || h > 1500 || math.Abs(h*60-jsRound(h*60)) > 0.00001 {
			return out, fail("Ore contrattuali non valide", apierror.CodeInvalidHours, nil)
		}
		if codeIs("tempo_definito") && h > 162 {
			return out, fail("Tempo definito: massimo 162 ore", apierror.CodeHoursAboveLimit, map[string]any{"hours": 162})
		}
		if codeIs("titolare") && h != 324 {
			return out, fail("Cattedra intera: 324 ore", apierror.CodeHoursNotMatchingContract, map[string]any{"hours": 324})
		}
	}

	out.ContractType = code
	out.HoursOverride = hours
	switch {
	case in.bypass != nil:
		out.BypassDay = *in.bypass
	case user != nil:
		out.BypassDay = user.MonteOreBypassDayConstraint
	}
	switch {
	case in.overrideReason != nil:
		out.OverrideReason = in.overrideReason.v
	case user != nil:
		out.OverrideReason = user.MonteOreOverrideReason
	}
	return out, nil
}

// jsRound è Math.round: arrotonda verso +∞ a metà.
func jsRound(x float64) float64 { return jsmath.Round(x) }

// flagChangedPlans replica flagChangedPlans della 1.x: se tipo di contratto,
// ore o esenzione dal vincolo dei giorni cambiano, le proposte Monte Ore
// inviate, approvate o generate del docente vanno rivalidate.
func flagChangedPlans(ctx context.Context, q *tenantdb.Queries, user tenantdb.User, c contract, now time.Time) error {
	if eqPtr(user.ContractType, c.ContractType) &&
		eqPtr(user.MonteOreAnnualHoursOverride, c.HoursOverride) &&
		user.MonteOreBypassDayConstraint == c.BypassDay {
		return nil
	}
	return q.UsersAdminFlagProposals(ctx, tenantdb.UsersAdminFlagProposalsParams{Now: now, UserID: user.ID})
}

func eqPtr[T comparable](a, b *T) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}
