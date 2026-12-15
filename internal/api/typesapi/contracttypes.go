package typesapi

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/jackc/pgx/v5"
	"golang.org/x/text/unicode/norm"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/access"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/jsonx"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// contractTypeJSON è ContractType della 1.x.
type contractTypeJSON struct {
	ID                         int32            `json:"id"`
	InstituteID                int32            `json:"instituteId"`
	Code                       string           `json:"code"`
	Label                      string           `json:"label"`
	HoursMode                  string           `json:"hoursMode"`
	RequiresIndividualHours    bool             `json:"requiresIndividualHours"`
	DefaultHours               *configkit.Float `json:"defaultHours"`
	BypassDayConstraintDefault bool             `json:"bypassDayConstraintDefault"`
	IsSystem                   bool             `json:"isSystem"`
	IsActive                   bool             `json:"isActive"`
	SortOrder                  int32            `json:"sortOrder"`
	Notes                      *string          `json:"notes"`
	CreatedAt                  jsonx.Time       `json:"createdAt"`
	UpdatedAt                  jsonx.Time       `json:"updatedAt"`
	DeletedAt                  *jsonx.Time      `json:"deletedAt"`
}

func newContractTypeJSON(c tenantdb.ContractType) contractTypeJSON {
	return contractTypeJSON{
		ID: c.ID, InstituteID: c.InstituteId, Code: c.Code, Label: c.Label, HoursMode: c.HoursMode,
		RequiresIndividualHours: c.RequiresIndividualHours, DefaultHours: configkit.FloatPtr(c.DefaultHours),
		BypassDayConstraintDefault: c.BypassDayConstraintDefault, IsSystem: c.IsSystem, IsActive: c.IsActive,
		SortOrder: c.SortOrder, Notes: c.Notes, CreatedAt: jsonx.NewTime(c.CreatedAt),
		UpdatedAt: jsonx.NewTime(c.UpdatedAt), DeletedAt: jsonx.TimePtr(c.DeletedAt),
	}
}

const msgContractTypeNotFound = "Tipologia non trovata"

func errContractTypeNotFound() error {
	return apierror.New(apierror.CodeNotFound, msgContractTypeNotFound, apierror.WithStatus(http.StatusNotFound))
}

// listContractTypes è GET /api/contract-types: i tipi attivi; con
// ?includeInactive=true anche i disattivati, solo per gli admin.
func (h *handlers) listContractTypes(w http.ResponseWriter, r *http.Request) error {
	inc, _ := configkit.StringOf(configkit.Query(r)["includeInactive"])
	all := inc == "true" && access.Can(configkit.Identity(r), access.SettingsSystem)
	q, err := configkit.Queries(r)
	if err != nil {
		return err
	}
	rows, err := q.TypesAdminContractTypes(r.Context(), all)
	if err != nil {
		return err
	}
	out := make([]contractTypeJSON, len(rows))
	for i, c := range rows {
		out[i] = newContractTypeJSON(c)
	}
	return configkit.WriteJSON(w, http.StatusOK, map[string]any{"contractTypes": out})
}

// contractTypeImpact è GET /api/contract-types/{id}/impact: docenti che
// userebbero la nuova soglia (senza deroga individuale), quelli con deroga e
// le proposte in bozza da ricalcolare.
func (h *handlers) contractTypeImpact(w http.ResponseWriter, r *http.Request) error {
	q, err := configkit.Queries(r)
	if err != nil {
		return err
	}
	ct, err := q.TypesAdminContractTypeByID(r.Context(), configkit.PathInt32(r, "id"))
	if configkit.IsNoRows(err) {
		return errContractTypeNotFound()
	}
	if err != nil {
		return err
	}
	users, err := q.TypesAdminImpactUsers(r.Context(), ct.Code)
	if err != nil {
		return err
	}
	withOverride, err := q.TypesAdminCountOverrideUsers(r.Context(), ct.Code)
	if err != nil {
		return err
	}
	var drafts int64
	if len(users) > 0 {
		ids := make([]int32, len(users))
		for i, u := range users {
			ids[i] = u.ID
		}
		if drafts, err = q.TypesAdminCountDraftProposals(r.Context(), ids); err != nil {
			return err
		}
	}
	type userJSON struct {
		ID        int32  `json:"id"`
		FirstName string `json:"firstName"`
		LastName  string `json:"lastName"`
		Email     string `json:"email"`
	}
	affected := make([]userJSON, len(users))
	for i, u := range users {
		affected[i] = userJSON{ID: u.ID, FirstName: u.FirstName, LastName: u.LastName, Email: u.Email}
	}
	return configkit.WriteJSON(w, http.StatusOK, map[string]any{
		"contractType": map[string]any{
			"id": ct.ID, "code": ct.Code, "label": ct.Label, "defaultHours": configkit.FloatPtr(ct.DefaultHours),
		},
		"usersAffectedCount":     len(users),
		"usersAffected":          affected,
		"usersWithOverrideCount": withOverride,
		"draftProposalsCount":    drafts,
	})
}

// ctFields è pickFields della 1.x: i campi presenti nel corpo, convertiti.
type ctFields struct {
	hasHoursMode bool
	hoursMode    json.RawMessage // valore grezzo (null compreso)

	requiresIndividualHours *bool
	label                   *string

	hasDefaultHours bool
	defaultHours    *float64 // nil = null; NaN possibile come nella 1.x

	bypassDayConstraintDefault *bool
	sortOrder                  *float64
	isActive                   *bool

	hasNotes bool
	notes    *string
}

func pickFields(b configkit.Body) ctFields {
	var f ctFields
	boolOf := func(raw json.RawMessage) *bool {
		v := configkit.Truthy(raw)
		return &v
	}
	if raw, ok := b["hoursMode"]; ok {
		f.hasHoursMode, f.hoursMode = true, raw
	}
	if raw, ok := b["requiresIndividualHours"]; ok {
		f.requiresIndividualHours = boolOf(raw)
	}
	if raw, ok := b["label"]; ok {
		s := configkit.SliceUTF16(configkit.JSTrim(configkit.ToString(raw)), 80)
		f.label = &s
	}
	if raw, ok := b["defaultHours"]; ok {
		f.hasDefaultHours = true
		if configkit.KindOf(raw) != configkit.KindNull && string(raw) != `""` {
			n, ok := configkit.Number(raw)
			if !ok {
				n = math.NaN()
			}
			f.defaultHours = &n
		}
	}
	if raw, ok := b["bypassDayConstraintDefault"]; ok {
		f.bypassDayConstraintDefault = boolOf(raw)
	}
	if raw, ok := b["sortOrder"]; ok {
		n, ok := configkit.Number(raw)
		if !ok || n == 0 {
			n = 0 // Number(x) || 0
		}
		f.sortOrder = &n
	}
	if raw, ok := b["isActive"]; ok {
		f.isActive = boolOf(raw)
	}
	if raw, ok := b["notes"]; ok {
		f.hasNotes = true
		if configkit.Truthy(raw) {
			s := configkit.SliceUTF16(configkit.JSTrim(configkit.ToString(raw)), 500)
			f.notes = &s
		}
	}
	return f
}

var hoursModes = []string{"minimum", "exact", "maximum"}

// hoursValidation applica i validatori del modello ContractType a hoursMode
// e defaultHours (solo ai campi da validare), nell'ordine della 1.x: prima
// i null non ammessi, poi isIn, min e max.
func hoursValidation(hoursMode json.RawMessage, checkMode bool, defaultHours *float64, checkHours bool) error {
	var items []fieldMessage
	if checkMode && configkit.Nullish(hoursMode) {
		items = append(items, fieldMessage{Field: "hoursMode", Message: "ContractType.hoursMode cannot be null"})
	}
	if checkMode && !configkit.Nullish(hoursMode) {
		s, ok := configkit.StringOf(hoursMode)
		if !ok || !slices.Contains(hoursModes, s) {
			items = append(items, fieldMessage{Field: "hoursMode", Message: "Validation isIn on hoursMode failed"})
		}
	}
	if checkHours && defaultHours != nil {
		// min/max di Sequelize: parseFloat(String(v)), NaN passa.
		v := *defaultHours
		if !math.IsNaN(v) && v < 0 {
			items = append(items, fieldMessage{Field: "defaultHours", Message: "Validation min on defaultHours failed"})
		}
		if !math.IsNaN(v) && v > 1500 {
			items = append(items, fieldMessage{Field: "defaultHours", Message: "Validation max on defaultHours failed"})
		}
	}
	if len(items) > 0 {
		return sequelizeValidation(items...)
	}
	return nil
}

var contractCodeRE = regexp.MustCompile(`^[a-z0-9_]{1,40}$`)

// slugifyCode è slugifyCode della 1.x: minuscole, accenti tolti (NFD senza
// i segni combinanti U+0300–U+036F), ogni altro carattere → "_".
func slugifyCode(label string) string {
	s := norm.NFD.String(strings.ToLower(label))
	s = strings.Map(func(r rune) rune {
		if r >= 0x0300 && r <= 0x036f {
			return -1
		}
		return r
	}, s)
	var b strings.Builder
	under := false
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			under = false
			continue
		}
		if !under {
			b.WriteByte('_')
			under = true
		}
	}
	out := strings.Trim(b.String(), "_")
	if len(out) > 40 {
		out = out[:40]
	}
	if out == "" {
		return "tipo"
	}
	return out
}

// jsLower è String.prototype.toLowerCase per i casi che contano qui.
func jsLower(s string) string { return strings.Map(unicode.ToLower, s) }

// createContractType è POST /api/contract-types.
func (h *handlers) createContractType(w http.ResponseWriter, r *http.Request) error {
	b, err := configkit.ReadBody(w, r)
	if err != nil {
		return err
	}
	q, err := configkit.Queries(r)
	if err != nil {
		return err
	}
	instituteID, err := q.TypesAdminFirstInstitute(r.Context())
	if configkit.IsNoRows(err) {
		return apierror.New(apierror.CodeNoInstitute, "Nessun istituto configurato", apierror.WithStatus(http.StatusInternalServerError))
	}
	if err != nil {
		return err
	}
	labelRaw := ""
	if configkit.Truthy(b["label"]) {
		labelRaw = configkit.JSTrim(configkit.ToString(b["label"]))
	}
	if labelRaw == "" {
		return apierror.New(apierror.CodeLabelRequired, "Etichetta obbligatoria")
	}
	if configkit.UTF16Len(labelRaw) > 80 {
		return apierror.New(apierror.CodeLabelTooLong, "Etichetta troppo lunga")
	}
	code := slugifyCode(labelRaw)
	if configkit.Truthy(b["code"]) {
		code = jsLower(configkit.JSTrim(configkit.ToString(b["code"])))
	}
	if !contractCodeRE.MatchString(code) {
		return apierror.New(apierror.CodeCodeInvalid, "Codice non valido (solo a-z, 0-9, _; max 40 char)")
	}
	exists, err := q.TypesAdminContractTypeByCode(r.Context(), tenantdb.TypesAdminContractTypeByCodeParams{InstituteID: instituteID, Code: code})
	if err != nil {
		return err
	}
	if exists {
		return apierror.New(apierror.CodeCodeDuplicate, "Codice già esistente per questo istituto", apierror.WithStatus(http.StatusConflict))
	}

	f := pickFields(b)
	hoursMode := configkit.JSON("minimum")
	if f.hasHoursMode && configkit.Truthy(f.hoursMode) {
		hoursMode = f.hoursMode
	}
	if err := hoursValidation(hoursMode, true, f.defaultHours, true); err != nil {
		return err
	}
	mode, _ := configkit.StringOf(hoursMode)
	label := labelRaw
	if f.label != nil && *f.label != "" {
		label = *f.label
	}
	p := tenantdb.TypesAdminInsertContractTypeParams{
		InstituteID: instituteID, Code: code, Label: label, HoursMode: mode,
		DefaultHours: f.defaultHours, SortOrder: "0", IsActive: true, Notes: f.notes, Now: h.clock(),
	}
	if f.requiresIndividualHours != nil {
		p.RequiresIndividualHours = *f.requiresIndividualHours
	}
	if f.bypassDayConstraintDefault != nil {
		p.BypassDayConstraintDefault = *f.bypassDayConstraintDefault
	}
	if f.sortOrder != nil {
		p.SortOrder = configkit.JSNumberString(*f.sortOrder)
	}
	if f.isActive != nil {
		p.IsActive = *f.isActive
	}
	created, err := q.TypesAdminInsertContractType(r.Context(), p)
	if err != nil {
		return configkit.MapDBError(err)
	}
	return configkit.WriteJSON(w, http.StatusCreated, map[string]any{"contractType": newContractTypeJSON(created)})
}

// fixedRules sono i tipi con modalità e ore imposte dalla 1.x (PUT).
var fixedRules = map[string]struct {
	hoursMode    string
	defaultHours *float64
	individual   bool
}{
	"titolare":       {"exact", ptrF(324), false},
	"tempo_definito": {"maximum", ptrF(162), false},
	"collaborazione": {"exact", nil, true},
}

func ptrF(f float64) *float64 { return &f }

// updateContractType è PUT /api/contract-types/{id}: il codice non cambia;
// un cambio delle ore di default con docenti toccati richiede
// confirmedImpact (409 IMPACT_CONFIRM_REQUIRED con usersAffectedCount).
func (h *handlers) updateContractType(w http.ResponseWriter, r *http.Request) error {
	b, err := configkit.ReadBody(w, r)
	if err != nil {
		return err
	}
	id := configkit.PathInt32(r, "id")
	var out tenantdb.ContractType
	err = configkit.InTx(r, func(q *tenantdb.Queries, _ pgx.Tx) error {
		ct, err := q.TypesAdminContractTypeForUpdate(r.Context(), id)
		if configkit.IsNoRows(err) {
			return errContractTypeNotFound()
		}
		if err != nil {
			return err
		}
		f := pickFields(b)
		if fr, ok := fixedRules[ct.Code]; ok {
			f.hasHoursMode, f.hoursMode = true, configkit.JSON(fr.hoursMode)
			f.hasDefaultHours, f.defaultHours = true, fr.defaultHours
			ind := fr.individual
			f.requiresIndividualHours = &ind
		}

		// Number(newDefault ?? -1) !== Number(oldDefault ?? -1)
		num := func(p *float64) float64 {
			if p == nil {
				return -1
			}
			return *p
		}
		changing := f.hasDefaultHours && num(f.defaultHours) != num(ct.DefaultHours)
		if changing && !configkit.Truthy(b["confirmedImpact"]) {
			n, err := q.TypesAdminCountImpactUsers(r.Context(), ct.Code)
			if err != nil {
				return err
			}
			if n > 0 {
				return apierror.New(apierror.CodeImpactConfirmRequired, "Conferma impatto richiesta",
					apierror.WithStatus(http.StatusConflict), apierror.WithExtra("usersAffectedCount", n))
			}
		}

		next, changed := applyFields(ct, f)
		if len(changed) == 0 {
			out = ct
			return nil
		}
		modeRaw := f.hoursMode
		if err := hoursValidation(modeRaw, changed["hoursMode"], next.DefaultHours, changed["defaultHours"]); err != nil {
			return err
		}
		var defHours *float64
		if next.DefaultHours != nil {
			defHours = next.DefaultHours
		}
		sort := strconv.Itoa(int(next.SortOrder))
		if f.sortOrder != nil {
			sort = configkit.JSNumberString(*f.sortOrder)
		}
		out, err = q.TypesAdminSaveContractType(r.Context(), tenantdb.TypesAdminSaveContractTypeParams{
			ID: ct.ID, Label: next.Label, HoursMode: next.HoursMode, RequiresIndividualHours: next.RequiresIndividualHours,
			DefaultHours: defHours, BypassDayConstraintDefault: next.BypassDayConstraintDefault, IsActive: next.IsActive,
			SortOrder: sort, Notes: next.Notes, Now: h.clock(),
		})
		return configkit.MapDBError(err)
	})
	if err != nil {
		return err
	}
	return configkit.WriteJSON(w, http.StatusOK, map[string]any{"contractType": newContractTypeJSON(out)})
}

// applyFields applica i campi a ct e dice quali cambiano (changed() di
// Sequelize: per i numeri NaN è uguale a NaN, come _.isEqual).
func applyFields(ct tenantdb.ContractType, f ctFields) (tenantdb.ContractType, map[string]bool) {
	changed := map[string]bool{}
	next := ct
	if f.hasHoursMode {
		s, isString := configkit.StringOf(f.hoursMode)
		if !isString || s != ct.HoursMode {
			changed["hoursMode"] = true
		}
		next.HoursMode = s
	}
	if f.requiresIndividualHours != nil && *f.requiresIndividualHours != ct.RequiresIndividualHours {
		changed["requiresIndividualHours"] = true
		next.RequiresIndividualHours = *f.requiresIndividualHours
	}
	if f.label != nil && *f.label != ct.Label {
		changed["label"] = true
		next.Label = *f.label
	}
	if f.hasDefaultHours && !floatPtrEq(f.defaultHours, ct.DefaultHours) {
		changed["defaultHours"] = true
		next.DefaultHours = f.defaultHours
	}
	if f.bypassDayConstraintDefault != nil && *f.bypassDayConstraintDefault != ct.BypassDayConstraintDefault {
		changed["bypassDayConstraintDefault"] = true
		next.BypassDayConstraintDefault = *f.bypassDayConstraintDefault
	}
	if f.sortOrder != nil && *f.sortOrder != float64(ct.SortOrder) {
		changed["sortOrder"] = true
		if configkit.IsIntegerNumber(*f.sortOrder) && math.Abs(*f.sortOrder) < 1<<31 {
			next.SortOrder = int32(*f.sortOrder)
		}
	}
	if f.isActive != nil && *f.isActive != ct.IsActive {
		changed["isActive"] = true
		next.IsActive = *f.isActive
	}
	if f.hasNotes && !ptrEq(f.notes, ct.Notes) {
		changed["notes"] = true
		next.Notes = f.notes
	}
	return next, changed
}

func floatPtrEq(a, b *float64) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b || (math.IsNaN(*a) && math.IsNaN(*b))
}

// deleteContractType è DELETE /api/contract-types/{id}: i tipi di sistema
// si possono solo disattivare; un tipo usato da qualche utente va prima
// riassegnato (409 IN_USE).
func (h *handlers) deleteContractType(w http.ResponseWriter, r *http.Request) error {
	id := configkit.PathInt32(r, "id")
	err := configkit.InTx(r, func(q *tenantdb.Queries, _ pgx.Tx) error {
		ct, err := q.TypesAdminContractTypeForUpdate(r.Context(), id)
		if configkit.IsNoRows(err) {
			return errContractTypeNotFound()
		}
		if err != nil {
			return err
		}
		if ct.IsSystem {
			return apierror.New(apierror.CodeIsSystem, "Tipo di sistema: può essere solo disattivato, non cancellato")
		}
		n, err := q.TypesAdminCountUsersWithContract(r.Context(), ct.Code)
		if err != nil {
			return err
		}
		if n > 0 {
			return apierror.New(apierror.CodeInUse,
				fmt.Sprintf("Tipologia in uso da %d docente/i — riassegnali prima di cancellare", n),
				apierror.WithStatus(http.StatusConflict), apierror.WithExtra("usersAffectedCount", n))
		}
		return q.TypesAdminSoftDeleteContractType(r.Context(), tenantdb.TypesAdminSoftDeleteContractTypeParams{ID: ct.ID, Now: h.clock()})
	})
	if err != nil {
		return err
	}
	return configkit.WriteJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}
