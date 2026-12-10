// Package loanconfigapi espone le quote e le regole del prestito strumenti
// con le stesse risposte della 1.x (backend/routes/{loanQuotas,
// instrumentLoanRules}.js):
//
//	GET    /api/admin/instrument-loan-quotas            lista (?role, ?scopeKind, ?isActive)
//	POST   /api/admin/instrument-loan-quotas            creazione (201 { quota })
//	PUT    /api/admin/instrument-loan-quotas/{id}       modifica dei soli campi forniti
//	DELETE /api/admin/instrument-loan-quotas/{id}       cancellazione (soft; ?force=true definitiva)
//	GET    /api/admin/instrument-loan-rules             le 9 famiglie, configurate o no
//	PUT    /api/admin/instrument-loan-rules/{family}    upsert della regola
//	DELETE /api/admin/instrument-loan-rules/{family}    la famiglia torna permissiva
//
// Catena: guardia del modulo instrumentLoans (loansapi.ModuleGuard, 404
// MODULE_DISABLED anche senza login), authenticate, requireRole('admin')
// con admin approvato (configkit). Le quote si applicano alle richieste in
// internal/loan (CheckQuotas); le regole per famiglia sono solo
// configurazione (la 1.x non le usa nelle richieste: conta
// Instrument.allowedCourseIds).
//
// Differenze volute rispetto alla 1.x:
//
//   - un id non numerico o fuori da INTEGER risponde 404 come un id
//     inesistente (la 1.x risponde 500 per l'errore di cast); lo stesso per
//     uno scopeValue "instrument" fuori da INTEGER alla creazione;
//   - gli id dei corsi fuori da INTEGER sono ignorati come quelli
//     inesistenti (la 1.x risponde 500);
//   - a parità di ruolo, ambito e valore (solo fra righe cancellate) le
//     quote sono ordinate per id.
package loanconfigapi

import (
	"encoding/json"
	"math"
	"net/http"
	"regexp"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/loansapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/jsonx"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// Deps sono le dipendenze delle rotte.
type Deps struct {
	// Authenticate verifica il token e mette l'identità nel contesto
	// (authenticate della 1.x). Obbligatorio.
	Authenticate func(http.Handler) http.Handler
	// Now è l'orologio; nil → time.Now.
	Now func() time.Time
}

// Mux è ciò su cui Register monta le rotte (vedi configkit.Mux).
type Mux = configkit.Mux

// guarded mette la guardia del modulo davanti a ogni rotta.
type guarded struct{ mux Mux }

func (g guarded) Handle(pattern string, h http.Handler) {
	g.mux.Handle(pattern, loansapi.ModuleGuard(h))
}

type handlers struct{ now func() time.Time }

// Register monta le rotte su mux. La connessione al database dell'istituto
// (reqctx) deve essere già nel contesto e saper aprire transazioni. Con
// dipendenze non valide va in panic, come le altre Register.
func Register(mux Mux, deps Deps) {
	rt := configkit.NewRoutes("loanconfigapi", guarded{mux}, deps.Authenticate)
	h := &handlers{now: deps.Now}
	if h.now == nil {
		h.now = time.Now
	}
	const quotas, rules = "/api/admin/instrument-loan-quotas", "/api/admin/instrument-loan-rules"
	rt.Admin("GET "+quotas, h.listQuotas)
	rt.Admin("GET "+quotas+"/{$}", h.listQuotas)
	rt.Admin("POST "+quotas, h.createQuota)
	rt.Admin("POST "+quotas+"/{$}", h.createQuota)
	rt.Admin("PUT "+quotas+"/{id}", h.updateQuota)
	rt.Admin("DELETE "+quotas+"/{id}", h.deleteQuota)
	rt.Admin("GET "+rules, h.listRules)
	rt.Admin("GET "+rules+"/{$}", h.listRules)
	rt.Admin("PUT "+rules+"/{family}", h.putRule)
	rt.Admin("DELETE "+rules+"/{family}", h.deleteRule)
}

func (h *handlers) clock() time.Time { return configkit.JSMillis(h.now()) }

// ---------------------------------------------------------------------------
// Quote
// ---------------------------------------------------------------------------

var (
	quotaRoles      = []string{"admin", "docente", "studente"}
	quotaScopeKinds = []string{"family", "instrument", "global"}
	digitsRE        = regexp.MustCompile(`^\d+$`)
)

const msgQuotaNotFound = "Quota non trovata"

// quotaJSON è InstrumentLoanQuota della 1.x.
type quotaJSON struct {
	ID             int32       `json:"id"`
	Role           string      `json:"role"`
	ScopeKind      string      `json:"scopeKind"`
	ScopeValue     string      `json:"scopeValue"`
	MaxConcurrent  int32       `json:"maxConcurrent"`
	MaxDaysPerYear int32       `json:"maxDaysPerYear"`
	IsActive       bool        `json:"isActive"`
	CreatedAt      jsonx.Time  `json:"createdAt"`
	UpdatedAt      jsonx.Time  `json:"updatedAt"`
	DeletedAt      *jsonx.Time `json:"deletedAt"`
}

func newQuotaJSON(q tenantdb.InstrumentLoanQuota) quotaJSON {
	return quotaJSON{
		ID: q.ID, Role: string(q.Role), ScopeKind: string(q.ScopeKind), ScopeValue: q.ScopeValue,
		MaxConcurrent: q.MaxConcurrent, MaxDaysPerYear: q.MaxDaysPerYear, IsActive: q.IsActive,
		CreatedAt: jsonx.NewTime(q.CreatedAt), UpdatedAt: jsonx.NewTime(q.UpdatedAt), DeletedAt: jsonx.TimePtr(q.DeletedAt),
	}
}

// listQuotas è GET /api/admin/instrument-loan-quotas: i filtri con un
// valore non ammesso sono ignorati.
func (h *handlers) listQuotas(w http.ResponseWriter, r *http.Request) error {
	query := configkit.Query(r)
	var p tenantdb.LoanQuotasAdminListParams
	if s, ok := configkit.StringOf(query["role"]); ok && slices.Contains(quotaRoles, s) {
		p.Role = &s
	}
	if s, ok := configkit.StringOf(query["scopeKind"]); ok && slices.Contains(quotaScopeKinds, s) {
		p.ScopeKind = &s
	}
	switch s, _ := configkit.StringOf(query["isActive"]); s {
	case "true":
		v := true
		p.IsActive = &v
	case "false":
		v := false
		p.IsActive = &v
	}
	q, err := configkit.Queries(r)
	if err != nil {
		return err
	}
	rows, err := q.LoanQuotasAdminList(r.Context(), p)
	if err != nil {
		return err
	}
	out := make([]quotaJSON, len(rows))
	for i, row := range rows {
		out[i] = newQuotaJSON(row)
	}
	return configkit.WriteJSON(w, http.StatusOK, map[string]any{"quotas": out})
}

// quotaValues è il payload normalizzato di validateLoanQuotaPayload.
type quotaValues struct {
	role, scopeKind, scopeValue string
	concurrent, days            float64
	isActive                    bool
}

var nan = math.NaN()

// validateQuota è validateLoanQuotaPayload della 1.x: errori nell'ordine
// della 1.x e valori normalizzati.
func validateQuota(payload configkit.Body) ([]string, quotaValues) {
	var errs []string
	push := func(m string) { errs = append(errs, m) }
	role, roleOK := configkit.StringOf(payload["role"])
	if !roleOK || !slices.Contains(quotaRoles, role) {
		push("Ruolo non valido")
	}
	kind, kindOK := configkit.StringOf(payload["scopeKind"])
	if !kindOK || !slices.Contains(quotaScopeKinds, kind) {
		push("scopeKind non valido")
	}
	value := "*"
	if !(kindOK && kind == "global") {
		raw := payload["scopeValue"]
		if s, ok := configkit.StringOf(raw); ok {
			value = configkit.JSTrim(s)
		} else if configkit.Nullish(raw) {
			value = ""
		} else {
			value = configkit.JSTrim(configkit.ToString(raw))
		}
	}
	switch {
	case kindOK && kind == "family":
		if !slices.Contains(loansapi.Families, value) {
			push("Famiglia strumentale non valida")
		}
	case kindOK && kind == "instrument":
		if !digitsRE.MatchString(value) {
			push(`scopeValue per "instrument" deve essere l'id numerico`)
		}
	}
	num := func(k string) float64 {
		f, ok := configkit.Number(payload[k])
		if !ok {
			return nan
		}
		return f
	}
	concurrent, days := num("maxConcurrent"), num("maxDaysPerYear")
	if !configkit.IsIntegerNumber(concurrent) || concurrent < 0 {
		push("maxConcurrent deve essere intero >= 0")
	}
	if !configkit.IsIntegerNumber(days) || days < 0 {
		push("maxDaysPerYear deve essere intero >= 0")
	}
	if concurrent == 0 && days == 0 {
		push("Almeno uno tra maxConcurrent e maxDaysPerYear deve essere > 0")
	}
	active, isBool := configkit.BoolOf(payload["isActive"])
	return errs, quotaValues{
		role: role, scopeKind: kind, scopeValue: value, concurrent: concurrent, days: days,
		isActive: !(isBool && !active),
	}
}

func quotaFailed(errs []string) error {
	details := make([]map[string]string, len(errs))
	for i, m := range errs {
		details[i] = map[string]string{"message": m}
	}
	return apierror.New(apierror.CodeValidationFailed, errs[0], apierror.WithDetails(details))
}

// createQuota è POST /api/admin/instrument-loan-quotas: validatori di
// express-validator, validateLoanQuotaPayload, esistenza dello strumento
// per l'ambito "instrument", poi InstrumentLoanQuota.create.
func (h *handlers) createQuota(w http.ResponseWriter, r *http.Request) error {
	b, err := configkit.ReadBody(w, r)
	if err != nil {
		return err
	}
	v := configkit.Validation{Location: "body"}
	v.Standard(b, "role", configkit.Required, configkit.IsIn(quotaRoles...))
	v.Standard(b, "scopeKind", configkit.Required, configkit.IsIn(quotaScopeKinds...))
	v.Standard(b, "maxConcurrent", configkit.Optional, configkit.IsInt(configkit.F(0), nil))
	v.Standard(b, "maxDaysPerYear", configkit.Optional, configkit.IsInt(configkit.F(0), nil))
	if v.Failed() {
		return apierror.New(apierror.CodeValidationFailed, "Validazione fallita", apierror.WithDetails(v.Errors))
	}
	errs, vals := validateQuota(b)
	if len(errs) > 0 {
		return quotaFailed(errs)
	}
	q, err := configkit.Queries(r)
	if err != nil {
		return err
	}
	if vals.scopeKind == "instrument" {
		f, _ := configkit.ParseJSNumber(vals.scopeValue)
		found := false
		if f > 0 && f <= math.MaxInt32 {
			_, err := q.LoansInstrumentByID(r.Context(), int32(f))
			switch {
			case err == nil:
				found = true
			case !configkit.IsNoRows(err):
				return err
			}
		}
		if !found {
			return apierror.New(apierror.CodeInstrumentNotFound, "Strumento non trovato", apierror.WithStatus(http.StatusNotFound))
		}
	}
	row, err := q.LoanQuotasAdminInsert(r.Context(), tenantdb.LoanQuotasAdminInsertParams{
		Role: vals.role, ScopeKind: vals.scopeKind, ScopeValue: vals.scopeValue,
		MaxConcurrent: vals.concurrent, MaxDaysPerYear: vals.days, IsActive: vals.isActive, Now: h.clock(),
	})
	if err != nil {
		return configkit.MapDBError(err)
	}
	return configkit.WriteJSON(w, http.StatusCreated, map[string]any{"quota": newQuotaJSON(row)})
}

// updateQuota è PUT /api/admin/instrument-loan-quotas/{id}: i campi assenti
// o null valgono come quelli salvati, poi la stessa validazione della
// creazione; nessuna scrittura se nulla cambia.
func (h *handlers) updateQuota(w http.ResponseWriter, r *http.Request) error {
	b, err := configkit.ReadBody(w, r)
	if err != nil {
		return err
	}
	id := configkit.PathInt32(r, "id")
	var out tenantdb.InstrumentLoanQuota
	err = configkit.InTx(r, func(q *tenantdb.Queries, _ pgx.Tx) error {
		cur, err := q.LoanQuotasAdminForUpdate(r.Context(), id)
		if configkit.IsNoRows(err) {
			return apierror.New(apierror.CodeNotFound, msgQuotaNotFound, apierror.WithStatus(http.StatusNotFound))
		}
		if err != nil {
			return err
		}
		merged := configkit.Body{
			"role":           configkit.JSON(string(cur.Role)),
			"scopeKind":      configkit.JSON(string(cur.ScopeKind)),
			"scopeValue":     configkit.JSON(cur.ScopeValue),
			"maxConcurrent":  configkit.JSON(cur.MaxConcurrent),
			"maxDaysPerYear": configkit.JSON(cur.MaxDaysPerYear),
			"isActive":       configkit.JSON(cur.IsActive),
		}
		for k := range merged {
			if raw := b[k]; !configkit.Nullish(raw) {
				merged[k] = raw
			}
		}
		errs, vals := validateQuota(merged)
		if len(errs) > 0 {
			return quotaFailed(errs)
		}
		if string(cur.Role) == vals.role && string(cur.ScopeKind) == vals.scopeKind && cur.ScopeValue == vals.scopeValue &&
			float64(cur.MaxConcurrent) == vals.concurrent && float64(cur.MaxDaysPerYear) == vals.days && cur.IsActive == vals.isActive {
			out = cur
			return nil
		}
		out, err = q.LoanQuotasAdminUpdate(r.Context(), tenantdb.LoanQuotasAdminUpdateParams{
			Role: vals.role, ScopeKind: vals.scopeKind, ScopeValue: vals.scopeValue,
			MaxConcurrent: vals.concurrent, MaxDaysPerYear: vals.days, IsActive: vals.isActive, Now: h.clock(), ID: id,
		})
		return configkit.MapDBError(err)
	})
	if err != nil {
		return err
	}
	return configkit.WriteJSON(w, http.StatusOK, map[string]any{"quota": newQuotaJSON(out)})
}

// deleteQuota è DELETE /api/admin/instrument-loan-quotas/{id}.
func (h *handlers) deleteQuota(w http.ResponseWriter, r *http.Request) error {
	id := configkit.PathInt32(r, "id")
	force, _ := configkit.StringOf(configkit.Query(r)["force"])
	err := configkit.InTx(r, func(q *tenantdb.Queries, _ pgx.Tx) error {
		if _, err := q.LoanQuotasAdminForUpdate(r.Context(), id); configkit.IsNoRows(err) {
			return apierror.New(apierror.CodeNotFound, msgQuotaNotFound, apierror.WithStatus(http.StatusNotFound))
		} else if err != nil {
			return err
		}
		if force == "true" {
			return configkit.MapDBError(q.LoanQuotasAdminHardDelete(r.Context(), id))
		}
		return q.LoanQuotasAdminSoftDelete(r.Context(), tenantdb.LoanQuotasAdminSoftDeleteParams{Now: h.clock(), ID: id})
	})
	if err != nil {
		return err
	}
	return configkit.WriteJSON(w, http.StatusOK, map[string]string{"message": "Quota eliminata"})
}

// ---------------------------------------------------------------------------
// Regole per famiglia
// ---------------------------------------------------------------------------

// ruleJSON è InstrumentLoanRule della 1.x.
type ruleJSON struct {
	Family           string          `json:"family"`
	AllowedCourseIds json.RawMessage `json:"allowedCourseIds"`
	Notes            *string         `json:"notes"`
	CreatedAt        jsonx.Time      `json:"createdAt"`
	UpdatedAt        jsonx.Time      `json:"updatedAt"`
}

// ruleSummaryJSON è un elemento di GET /api/admin/instrument-loan-rules.
type ruleSummaryJSON struct {
	Family           string          `json:"family"`
	AllowedCourseIds json.RawMessage `json:"allowedCourseIds"`
	Notes            *string         `json:"notes"`
	Configured       bool            `json:"configured"`
}

// falsyJSON dice se il valore JSON è falso per JavaScript (`x || []`).
func falsyJSON(raw json.RawMessage) bool {
	switch string(raw) {
	case "null", "false", "0", `""`, "-0":
		return true
	}
	return false
}

// listRules è GET /api/admin/instrument-loan-rules: sempre le 9 famiglie;
// quelle senza riga sono permissive (configured: false).
func (h *handlers) listRules(w http.ResponseWriter, r *http.Request) error {
	q, err := configkit.Queries(r)
	if err != nil {
		return err
	}
	rows, err := q.LoanRulesAll(r.Context())
	if err != nil {
		return err
	}
	byFamily := map[string]tenantdb.InstrumentLoanRule{}
	for _, row := range rows {
		byFamily[string(row.Family)] = row
	}
	out := make([]ruleSummaryJSON, len(loansapi.Families))
	for i, fam := range loansapi.Families {
		row, ok := byFamily[fam]
		if !ok {
			out[i] = ruleSummaryJSON{Family: fam, AllowedCourseIds: json.RawMessage("[]")}
			continue
		}
		ids := configkit.RawJSON(row.AllowedCourseIds)
		if falsyJSON(ids) {
			ids = json.RawMessage("[]")
		}
		var notes *string
		if row.Notes != nil && *row.Notes != "" {
			notes = row.Notes
		}
		out[i] = ruleSummaryJSON{Family: fam, AllowedCourseIds: ids, Notes: notes, Configured: true}
	}
	return configkit.WriteJSON(w, http.StatusOK, map[string]any{"rules": out})
}

func invalidFamily() error {
	return apierror.New(apierror.CodeValidationFailed, "Famiglia non valida")
}

// putRule è PUT /api/admin/instrument-loan-rules/{family}: upsert con i
// soli corsi esistenti (nell'ordine fisico delle righe dei corsi, come la
// 1.x) e le note ripulite.
func (h *handlers) putRule(w http.ResponseWriter, r *http.Request) error {
	b, err := configkit.ReadBody(w, r)
	if err != nil {
		return err
	}
	v := configkit.Validation{Location: "body"}
	v.Custom(b, "allowedCourseIds", configkit.Optional, func(raw json.RawMessage) bool {
		return configkit.KindOf(raw) == configkit.KindArray
	})
	if v.Failed() {
		return apierror.New(apierror.CodeValidationFailed, "Validazione fallita", apierror.WithDetails(v.Errors))
	}
	family := r.PathValue("family")
	if !slices.Contains(loansapi.Families, family) {
		return invalidFamily()
	}
	var ids []int32
	if items, ok := configkit.Items(b["allowedCourseIds"]); ok {
		for _, it := range items {
			f, ok := configkit.Number(it)
			if ok && configkit.IsIntegerNumber(f) && f > 0 && f <= math.MaxInt32 {
				ids = append(ids, int32(f))
			}
		}
	}
	q, err := configkit.Queries(r)
	if err != nil {
		return err
	}
	valid := []int32{}
	if len(ids) > 0 {
		if valid, err = q.LoanRulesExistingCourses(r.Context(), ids); err != nil {
			return err
		}
		if valid == nil {
			valid = []int32{}
		}
	}
	var notes *string
	if s, ok := configkit.StringOf(b["notes"]); ok {
		if t := configkit.JSTrim(s); t != "" {
			notes = &t
		}
	}
	idsJSON, _ := json.Marshal(valid)
	row, err := q.LoanRulesUpsert(r.Context(), tenantdb.LoanRulesUpsertParams{
		Family: family, AllowedCourseIds: idsJSON, Notes: notes, Now: h.clock(),
	})
	if err != nil {
		return err
	}
	return configkit.WriteJSON(w, http.StatusOK, map[string]any{"rule": ruleJSON{
		Family: string(row.Family), AllowedCourseIds: configkit.RawJSON(row.AllowedCourseIds), Notes: row.Notes,
		CreatedAt: jsonx.NewTime(row.CreatedAt), UpdatedAt: jsonx.NewTime(row.UpdatedAt),
	}})
}

// deleteRule è DELETE /api/admin/instrument-loan-rules/{family}.
func (h *handlers) deleteRule(w http.ResponseWriter, r *http.Request) error {
	family := r.PathValue("family")
	if !slices.Contains(loansapi.Families, family) {
		return invalidFamily()
	}
	q, err := configkit.Queries(r)
	if err != nil {
		return err
	}
	if err := q.LoanRulesDelete(r.Context(), family); err != nil {
		return err
	}
	return configkit.WriteJSON(w, http.StatusOK, map[string]string{"message": "Regola eliminata (la famiglia torna in stato permissivo)"})
}
