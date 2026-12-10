// Package quotasapi espone le quote di prenotazione per ambito con le stesse
// risposte della 1.x (backend/routes/quotas.js):
//
//	GET    /api/admin/quotas        lista con filtri ?role, ?scopeKind, ?isActive
//	POST   /api/admin/quotas        creazione (201 { quota })
//	PUT    /api/admin/quotas/{id}   modifica dei soli campi forniti
//	DELETE /api/admin/quotas/{id}   cancellazione (soft; ?force=true definitiva)
//
// Tutte richiedono un admin approvato (configkit). Stessi stati HTTP, codici,
// messaggi e campi JSON della 1.x; le query sono in
// queries/tenant/quotas_admin.sql. Un duplicato (ruolo, ambito, valore),
// anche di una quota cancellata, risponde 409 UNIQUE_VIOLATION come il
// mapper centrale della 1.x.
//
// Differenze volute rispetto alla 1.x:
//
//   - un id non numerico o fuori dall'intervallo di INTEGER risponde 404
//     come un id inesistente (la 1.x risponde 500 per l'errore di cast);
//   - timeFrom/timeTo che non sono stringhe rispondono 400 "timeFrom
//     formato HH:mm" (la 1.x va in TypeError su trim, 500);
//   - a parità di ruolo, ambito e valore l'ordine è per id.
package quotasapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit"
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

type handlers struct {
	now func() time.Time
}

// Register monta le rotte su mux. La connessione al database dell'istituto
// (reqctx) deve essere già nel contesto e saper aprire transazioni. Con
// dipendenze non valide va in panic, come le altre Register.
func Register(mux Mux, deps Deps) {
	rt := configkit.NewRoutes("quotasapi", mux, deps.Authenticate)
	h := &handlers{now: deps.Now}
	if h.now == nil {
		h.now = time.Now
	}
	rt.Admin("GET /api/admin/quotas", h.list)
	rt.Admin("POST /api/admin/quotas", h.create)
	rt.Admin("PUT /api/admin/quotas/{id}", h.update)
	rt.Admin("DELETE /api/admin/quotas/{id}", h.remove)
}

func (h *handlers) clock() time.Time { return configkit.JSMillis(h.now()) }

var (
	quotaRoles      = []string{"admin", "docente", "studente"}
	quotaScopeKinds = []string{"roomType", "equipmentType", "room", "building", "global"}
	// timeRE è TIME_REGEX della 1.x.
	timeRE   = regexp.MustCompile(`^(?:[01][0-9]|2[0-3]):[0-5][0-9]$`)
	digitsRE = regexp.MustCompile(`^[0-9]+$`)
)

const msgQuotaNotFound = "Quota non trovata"

// quotaJSON è BookingQuota della 1.x.
type quotaJSON struct {
	ID               int32           `json:"id"`
	Role             string          `json:"role"`
	ScopeKind        string          `json:"scopeKind"`
	ScopeValue       string          `json:"scopeValue"`
	MaxHoursPerWeek  int32           `json:"maxHoursPerWeek"`
	MaxHoursPerDay   int32           `json:"maxHoursPerDay"`
	MaxHoursPerMonth int32           `json:"maxHoursPerMonth"`
	MaxBookings      int32           `json:"maxBookings"`
	DaysOfWeek       json.RawMessage `json:"daysOfWeek"`
	TimeFrom         *string         `json:"timeFrom"`
	TimeTo           *string         `json:"timeTo"`
	IsActive         bool            `json:"isActive"`
	CreatedAt        jsonx.Time      `json:"createdAt"`
	UpdatedAt        jsonx.Time      `json:"updatedAt"`
	DeletedAt        *jsonx.Time     `json:"deletedAt"`
}

func newQuotaJSON(q tenantdb.BookingQuota) quotaJSON {
	return quotaJSON{
		ID: q.ID, Role: string(q.Role), ScopeKind: string(q.ScopeKind), ScopeValue: q.ScopeValue,
		MaxHoursPerWeek: q.MaxHoursPerWeek, MaxHoursPerDay: q.MaxHoursPerDay,
		MaxHoursPerMonth: q.MaxHoursPerMonth, MaxBookings: q.MaxBookings,
		DaysOfWeek: configkit.RawJSON(q.DaysOfWeek), TimeFrom: q.TimeFrom, TimeTo: q.TimeTo,
		IsActive: q.IsActive, CreatedAt: jsonx.NewTime(q.CreatedAt), UpdatedAt: jsonx.NewTime(q.UpdatedAt),
		DeletedAt: jsonx.TimePtr(q.DeletedAt),
	}
}

// list è GET /api/admin/quotas: i filtri con un valore non ammesso sono
// ignorati, come nella 1.x.
func (h *handlers) list(w http.ResponseWriter, r *http.Request) error {
	query := configkit.Query(r)
	var p tenantdb.QuotasAdminListParams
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
	rows, err := q.QuotasAdminList(r.Context(), p)
	if err != nil {
		return err
	}
	out := make([]quotaJSON, len(rows))
	for i, row := range rows {
		out[i] = newQuotaJSON(row)
	}
	return configkit.WriteJSON(w, http.StatusOK, map[string]any{"quotas": out})
}

// quotaValues è il payload normalizzato di validateQuotaPayload.
type quotaValues struct {
	role, scopeKind, scopeValue string
	week, day, month, bookings  float64
	daysOfWeek                  []float64
	timeFrom, timeTo            *string
	isActive                    bool
}

// validateQuota è validateQuotaPayload della 1.x: errori nell'ordine della
// 1.x e valori normalizzati. payload è il corpo (POST) o il corpo fuso con
// la quota esistente (PUT).
func validateQuota(payload configkit.Body) ([]string, quotaValues) {
	var errs []string
	push := func(m string) { errs = append(errs, m) }

	role, roleOK := configkit.StringOf(payload["role"])
	if !roleOK || !slices.Contains(quotaRoles, role) {
		push("Ruolo non valido")
	}
	scopeKind, kindOK := configkit.StringOf(payload["scopeKind"])
	if !kindOK || !slices.Contains(quotaScopeKinds, scopeKind) {
		push("scopeKind non valido")
	}
	isGlobal := kindOK && scopeKind == "global"
	scopeValue := "*"
	if !isGlobal {
		raw := payload["scopeValue"]
		if s, ok := configkit.StringOf(raw); ok {
			scopeValue = configkit.JSTrim(s)
		} else if configkit.Nullish(raw) {
			scopeValue = ""
		} else {
			scopeValue = configkit.JSTrim(configkit.ToString(raw))
		}
		if scopeValue == "" {
			push("scopeValue obbligatorio per scopeKind non globale")
		}
	}
	if kindOK && (scopeKind == "room" || scopeKind == "building") && scopeValue != "" && !digitsRE.MatchString(scopeValue) {
		push(fmt.Sprintf(`scopeValue per "%s" deve essere l'id numerico`, scopeKind))
	}

	num := func(k string) float64 {
		raw := payload[k]
		if configkit.Nullish(raw) {
			return 0 // payload.x ?? 0
		}
		f, ok := configkit.Number(raw)
		if !ok {
			return nan
		}
		return f
	}
	wk, dy, mo, cnt := num("maxHoursPerWeek"), num("maxHoursPerDay"), num("maxHoursPerMonth"), num("maxBookings")
	for _, c := range []struct {
		v    float64
		name string
	}{{wk, "maxHoursPerWeek"}, {dy, "maxHoursPerDay"}, {mo, "maxHoursPerMonth"}, {cnt, "maxBookings"}} {
		if !configkit.IsIntegerNumber(c.v) || c.v < 0 {
			push(c.name + " deve essere intero >= 0")
		}
	}
	if wk == 0 && dy == 0 && mo == 0 && cnt == 0 {
		push("Almeno uno tra max hours/week, hours/day, hours/month, bookings deve essere > 0")
	}

	days := []float64{}
	if items, ok := configkit.Items(payload["daysOfWeek"]); ok {
		for _, it := range items {
			d, ok := configkit.Number(it)
			if !ok || !configkit.IsIntegerNumber(d) || d < 0 || d > 6 || slices.Contains(days, d) {
				continue
			}
			days = append(days, d)
		}
		slices.Sort(days) // interi 0–6: l'ordine di sort() è numerico
	}

	timeFrom, okFrom := optionalTime(payload["timeFrom"])
	timeTo, okTo := optionalTime(payload["timeTo"])
	if !okFrom || (timeFrom != nil && !timeRE.MatchString(*timeFrom)) {
		push("timeFrom formato HH:mm")
	}
	if !okTo || (timeTo != nil && !timeRE.MatchString(*timeTo)) {
		push("timeTo formato HH:mm")
	}
	if (timeFrom != nil && timeTo == nil) || (timeTo != nil && timeFrom == nil) {
		push("timeFrom e timeTo vanno entrambi valorizzati o entrambi vuoti")
	}
	if timeFrom != nil && timeTo != nil && configkit.CompareJS(*timeFrom, *timeTo) >= 0 {
		push("timeFrom deve essere precedente a timeTo")
	}

	return errs, quotaValues{
		role: role, scopeKind: scopeKind, scopeValue: scopeValue,
		week: wk, day: dy, month: mo, bookings: cnt,
		daysOfWeek: days, timeFrom: timeFrom, timeTo: timeTo,
		isActive: !isFalse(payload["isActive"]),
	}
}

var nan = func() float64 { var z float64; return z / z }()

// optionalTime è `payload.timeFrom?.trim() || null`. ok=false se il valore
// non è una stringa né null/undefined (TypeError nella 1.x).
func optionalTime(raw json.RawMessage) (*string, bool) {
	if configkit.Nullish(raw) {
		return nil, true
	}
	s, ok := configkit.StringOf(raw)
	if !ok {
		return nil, false
	}
	s = configkit.JSTrim(s)
	if s == "" {
		return nil, true
	}
	return &s, true
}

// isFalse è `x === false`.
func isFalse(raw json.RawMessage) bool {
	v, ok := configkit.BoolOf(raw)
	return ok && !v
}

// quotaFailed è domainError('VALIDATION_FAILED', errors[0], { details }).
func quotaFailed(errs []string) error {
	details := make([]map[string]string, len(errs))
	for i, m := range errs {
		details[i] = map[string]string{"message": m}
	}
	return apierror.New(apierror.CodeValidationFailed, errs[0], apierror.WithDetails(details))
}

func (v quotaValues) days() []byte {
	b, _ := json.Marshal(v.daysOfWeek)
	return b
}

// create è POST /api/admin/quotas: validatori di express-validator, poi
// validateQuotaPayload, poi BookingQuota.create.
func (h *handlers) create(w http.ResponseWriter, r *http.Request) error {
	b, err := configkit.ReadBody(w, r)
	if err != nil {
		return err
	}
	v := configkit.Validation{Location: "body"}
	v.Standard(b, "role", configkit.Required, configkit.IsIn(quotaRoles...))
	v.Standard(b, "scopeKind", configkit.Required, configkit.IsIn(quotaScopeKinds...))
	v.Standard(b, "maxHoursPerWeek", configkit.Optional, configkit.IsInt(configkit.F(0), nil))
	v.Standard(b, "maxHoursPerDay", configkit.Optional, configkit.IsInt(configkit.F(0), nil))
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
	row, err := q.QuotasAdminInsert(r.Context(), tenantdb.QuotasAdminInsertParams{
		Role: vals.role, ScopeKind: vals.scopeKind, ScopeValue: vals.scopeValue,
		MaxHoursPerWeek: vals.week, MaxHoursPerDay: vals.day, MaxHoursPerMonth: vals.month, MaxBookings: vals.bookings,
		DaysOfWeek: vals.days(), TimeFrom: vals.timeFrom, TimeTo: vals.timeTo, IsActive: vals.isActive, Now: h.clock(),
	})
	if err != nil {
		return configkit.MapDBError(err)
	}
	return configkit.WriteJSON(w, http.StatusCreated, map[string]any{"quota": newQuotaJSON(row)})
}

// update è PUT /api/admin/quotas/{id}: i campi assenti o null valgono come
// quelli salvati (req.body.x ?? quota.x), poi la stessa validazione della
// creazione; quota.update non scrive nulla se nessun campo cambia.
func (h *handlers) update(w http.ResponseWriter, r *http.Request) error {
	b, err := configkit.ReadBody(w, r)
	if err != nil {
		return err
	}
	id := configkit.PathInt32(r, "id")
	var out tenantdb.BookingQuota
	err = configkit.InTx(r, func(q *tenantdb.Queries, _ pgx.Tx) error {
		cur, err := q.QuotasAdminForUpdate(r.Context(), id)
		if configkit.IsNoRows(err) {
			return apierror.New(apierror.CodeNotFound, msgQuotaNotFound, apierror.WithStatus(http.StatusNotFound))
		}
		if err != nil {
			return err
		}
		merged := configkit.Body{
			"role":             configkit.JSON(string(cur.Role)),
			"scopeKind":        configkit.JSON(string(cur.ScopeKind)),
			"scopeValue":       configkit.JSON(cur.ScopeValue),
			"maxHoursPerWeek":  configkit.JSON(cur.MaxHoursPerWeek),
			"maxHoursPerDay":   configkit.JSON(cur.MaxHoursPerDay),
			"maxHoursPerMonth": configkit.JSON(cur.MaxHoursPerMonth),
			"maxBookings":      configkit.JSON(cur.MaxBookings),
			"daysOfWeek":       configkit.RawJSON(cur.DaysOfWeek),
			"timeFrom":         configkit.JSON(cur.TimeFrom),
			"timeTo":           configkit.JSON(cur.TimeTo),
			"isActive":         configkit.JSON(cur.IsActive),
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
		if !quotaChanged(cur, vals) {
			out = cur
			return nil
		}
		out, err = q.QuotasAdminUpdate(r.Context(), tenantdb.QuotasAdminUpdateParams{
			ID: id, Role: vals.role, ScopeKind: vals.scopeKind, ScopeValue: vals.scopeValue,
			MaxHoursPerWeek: vals.week, MaxHoursPerDay: vals.day, MaxHoursPerMonth: vals.month, MaxBookings: vals.bookings,
			DaysOfWeek: vals.days(), TimeFrom: vals.timeFrom, TimeTo: vals.timeTo, IsActive: vals.isActive, Now: h.clock(),
		})
		return configkit.MapDBError(err)
	})
	if err != nil {
		return err
	}
	return configkit.WriteJSON(w, http.StatusOK, map[string]any{"quota": newQuotaJSON(out)})
}

// quotaChanged dice se i valori cambiano almeno un campo (changed() di
// Sequelize).
func quotaChanged(cur tenantdb.BookingQuota, v quotaValues) bool {
	var curDays []float64
	if json.Unmarshal(configkit.RawJSON(cur.DaysOfWeek), &curDays) != nil || !slices.Equal(curDays, v.daysOfWeek) ||
		(curDays == nil) != (v.daysOfWeek == nil) {
		return true
	}
	strEq := func(a, b *string) bool {
		if a == nil || b == nil {
			return a == nil && b == nil
		}
		return *a == *b
	}
	return string(cur.Role) != v.role || string(cur.ScopeKind) != v.scopeKind || cur.ScopeValue != v.scopeValue ||
		float64(cur.MaxHoursPerWeek) != v.week || float64(cur.MaxHoursPerDay) != v.day ||
		float64(cur.MaxHoursPerMonth) != v.month || float64(cur.MaxBookings) != v.bookings ||
		!strEq(cur.TimeFrom, v.timeFrom) || !strEq(cur.TimeTo, v.timeTo) || cur.IsActive != v.isActive
}

// remove è DELETE /api/admin/quotas/{id}: soft delete, definitiva con
// ?force=true.
func (h *handlers) remove(w http.ResponseWriter, r *http.Request) error {
	id := configkit.PathInt32(r, "id")
	force, _ := configkit.StringOf(configkit.Query(r)["force"])
	err := configkit.InTx(r, func(q *tenantdb.Queries, _ pgx.Tx) error {
		if _, err := q.QuotasAdminForUpdate(r.Context(), id); configkit.IsNoRows(err) {
			return apierror.New(apierror.CodeNotFound, msgQuotaNotFound, apierror.WithStatus(http.StatusNotFound))
		} else if err != nil {
			return err
		}
		if force == "true" {
			return configkit.MapDBError(q.QuotasAdminHardDelete(r.Context(), id))
		}
		return q.QuotasAdminSoftDelete(r.Context(), tenantdb.QuotasAdminSoftDeleteParams{ID: id, Now: h.clock()})
	})
	if err != nil {
		return err
	}
	return configkit.WriteJSON(w, http.StatusOK, map[string]string{"message": "Quota eliminata"})
}
