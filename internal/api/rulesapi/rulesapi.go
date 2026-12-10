// Package rulesapi espone regole di prenotazione ed eccezioni con le stesse
// risposte della 1.x (backend/routes/rules.js, backend/routes/rulesPreview.js
// e backend/services/exceptionOverlapService.js):
//
//	GET    /api/rules                                     regole per ruolo (autenticato)
//	GET    /api/rules/{role}                              regola di un ruolo (autenticato)
//	PUT    /api/rules/{role}                              upsert della regola (admin)
//	GET    /api/rules/exceptions                          eccezioni (autenticato; senza ?role solo admin)
//	POST   /api/rules/exceptions                          crea un'eccezione (admin)
//	PUT    /api/rules/exceptions/{id}                     modifica (admin)
//	DELETE /api/rules/exceptions/{id}                     elimina (admin)
//	POST   /api/rules/exceptions/preview-overlaps         prenotazioni che cadrebbero in un blocco (admin)
//	POST   /api/rules/exceptions/{id}/cancel-overlapping  annulla quelle prenotazioni (admin)
//	POST   /api/admin/rules/preview                       anteprima della validazione (admin)
//
// "admin" è un admin approvato (configkit). Stessi stati HTTP, codici,
// messaggi e campi JSON della 1.x; le query sono in
// queries/tenant/rules_admin.sql.
//
// Differenze volute rispetto alla 1.x:
//
//   - un id non numerico o fuori dall'intervallo di INTEGER risponde 404
//     come un id inesistente (la 1.x risponde 500 per l'errore di cast);
//   - i valori che nella 1.x fanno fallire il codice o il database con un
//     500 rispondono 400 "Validazione fallita": nome dell'eccezione non
//     stringa (TypeError su trim), startTime/endTime non stringa, date
//     dell'eccezione non interpretabili ("Invalid date" di moment), campi
//     numerici della regola mandati come array;
//   - PUT /api/rules/{role} ignora id, createdAt e updatedAt del corpo (la
//     1.x li passa all'upsert: con un id cambia la chiave del conflitto);
//   - l'annullo delle prenotazioni in un blocco e lo sblocco degli slot del
//     Monte Ore sono in una transazione (nella 1.x sono scritture separate);
//   - a parità di ordinamento (nome dell'eccezione, inizio della
//     prenotazione) l'ordine è per id; la 1.x lo lascia al piano di
//     esecuzione.
package rulesapi

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"regexp"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/booking"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/booking/validate"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/jsonx"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// Deps sono le dipendenze delle rotte.
type Deps struct {
	// Authenticate verifica il token e mette l'identità nel contesto
	// (authenticate della 1.x). Obbligatorio.
	Authenticate func(http.Handler) http.Handler
	// Validator valida le prenotazioni dell'anteprima (validateBooking della
	// 1.x); nil → validate.New() con lo stesso orologio di Now.
	Validator booking.Validator
	// Location è il fuso dell'istituto (INSTITUTION_TZ): finestre orarie
	// delle eccezioni, date senza fuso; nil → quello del tenant della
	// richiesta, o Europe/Rome.
	Location *time.Location
	// Now è l'orologio; nil → time.Now.
	Now func() time.Time
	// Logger; nil → slog.Default().
	Logger *slog.Logger
}

// Mux è ciò su cui Register monta le rotte (vedi configkit.Mux).
type Mux = configkit.Mux

type handlers struct {
	validator booking.Validator
	loc       *time.Location
	now       func() time.Time
	log       *slog.Logger
}

// Register monta le rotte su mux. La connessione al database dell'istituto
// (reqctx) deve essere già nel contesto e saper aprire transazioni. Con
// dipendenze non valide va in panic, come le altre Register.
func Register(mux Mux, deps Deps) {
	rt := configkit.NewRoutes("rulesapi", mux, deps.Authenticate)
	h := &handlers{validator: deps.Validator, loc: deps.Location, now: deps.Now, log: deps.Logger}
	if h.now == nil {
		h.now = time.Now
	}
	if h.log == nil {
		h.log = slog.Default()
	}
	if h.validator == nil {
		h.validator = validate.New(validate.WithClock(h.now))
	}

	rt.Authed("GET /api/rules", h.list)
	rt.Authed("GET /api/rules/exceptions", h.listExceptions)
	rt.Admin("POST /api/rules/exceptions", h.createException)
	rt.Admin("POST /api/rules/exceptions/preview-overlaps", h.previewOverlaps)
	rt.Admin("POST /api/rules/exceptions/{id}/cancel-overlapping", h.cancelOverlapping)
	rt.Admin("PUT /api/rules/exceptions/{id}", h.updateException)
	rt.Admin("DELETE /api/rules/exceptions/{id}", h.deleteException)
	rt.Authed("GET /api/rules/{role}", h.getRule)
	rt.Admin("PUT /api/rules/{role}", h.upsertRule)
	rt.Admin("POST /api/admin/rules/preview", h.preview)
}

// clock è l'ora attuale al millisecondo (Date di JavaScript).
func (h *handlers) clock() time.Time { return configkit.JSMillis(h.now()) }

// ---------------------------------------------------------------------------
// Regole per ruolo
// ---------------------------------------------------------------------------

// ruleJSON è BookingRule della 1.x (attributi nell'ordine del modello).
type ruleJSON struct {
	ID                                int32      `json:"id"`
	Role                              string     `json:"role"`
	MaxActiveBookings                 *int32     `json:"maxActiveBookings"`
	MaxHoursPerWeek                   *int32     `json:"maxHoursPerWeek"`
	MaxHoursPerDay                    *int32     `json:"maxHoursPerDay"`
	MaxBookingDurationMinutes         *int32     `json:"maxBookingDurationMinutes"`
	MinBookingDurationMinutes         *int32     `json:"minBookingDurationMinutes"`
	MaxAdvanceDays                    *int32     `json:"maxAdvanceDays"`
	MinAdvanceHours                   *int32     `json:"minAdvanceHours"`
	CancellationDeadlineHours         *int32     `json:"cancellationDeadlineHours"`
	MinIntervalBetweenBookingsMinutes *int32     `json:"minIntervalBetweenBookingsMinutes"`
	AllowRecurring                    *bool      `json:"allowRecurring"`
	AllowNightHours                   *bool      `json:"allowNightHours"`
	AllowedStartTime                  *string    `json:"allowedStartTime"`
	AllowedEndTime                    *string    `json:"allowedEndTime"`
	CreatedAt                         jsonx.Time `json:"createdAt"`
	UpdatedAt                         jsonx.Time `json:"updatedAt"`
}

func newRuleJSON(r tenantdb.BookingRule) ruleJSON {
	return ruleJSON{
		ID: r.ID, Role: string(r.Role),
		MaxActiveBookings: r.MaxActiveBookings, MaxHoursPerWeek: r.MaxHoursPerWeek, MaxHoursPerDay: r.MaxHoursPerDay,
		MaxBookingDurationMinutes: r.MaxBookingDurationMinutes, MinBookingDurationMinutes: r.MinBookingDurationMinutes,
		MaxAdvanceDays: r.MaxAdvanceDays, MinAdvanceHours: r.MinAdvanceHours,
		CancellationDeadlineHours:         r.CancellationDeadlineHours,
		MinIntervalBetweenBookingsMinutes: r.MinIntervalBetweenBookingsMinutes,
		AllowRecurring:                    r.AllowRecurring, AllowNightHours: r.AllowNightHours,
		AllowedStartTime: r.AllowedStartTime, AllowedEndTime: r.AllowedEndTime,
		CreatedAt: jsonx.NewTime(r.CreatedAt), UpdatedAt: jsonx.NewTime(r.UpdatedAt),
	}
}

// ruleRoles sono i ruoli con una regola.
var ruleRoles = []string{"admin", "docente", "studente"}

func isRuleRole(s string) bool {
	for _, r := range ruleRoles {
		if r == s {
			return true
		}
	}
	return false
}

// list è GET /api/rules.
func (h *handlers) list(w http.ResponseWriter, r *http.Request) error {
	q, err := configkit.Queries(r)
	if err != nil {
		return err
	}
	rows, err := q.RulesAdminList(r.Context())
	if err != nil {
		return err
	}
	out := make([]ruleJSON, len(rows))
	for i, row := range rows {
		out[i] = newRuleJSON(row)
	}
	return configkit.WriteJSON(w, http.StatusOK, map[string]any{"rules": out})
}

// getRule è GET /api/rules/{role}.
func (h *handlers) getRule(w http.ResponseWriter, r *http.Request) error {
	role := r.PathValue("role")
	if !isRuleRole(role) {
		return apierror.HTTP(http.StatusBadRequest, "Ruolo non valido")
	}
	q, err := configkit.Queries(r)
	if err != nil {
		return err
	}
	rule, err := q.RulesAdminByRole(r.Context(), role)
	if configkit.IsNoRows(err) {
		return apierror.HTTP(http.StatusNotFound, "Regola non trovata")
	}
	if err != nil {
		return err
	}
	return configkit.WriteJSON(w, http.StatusOK, map[string]any{"rule": newRuleJSON(rule)})
}

// ruleIntField è un campo intero della regola con il min del validatore.
type ruleIntField struct {
	name string
	min  float64
	def  int64 // default del modello
}

var ruleIntFields = []ruleIntField{
	{"maxActiveBookings", 0, 5},
	{"maxHoursPerWeek", 0, 10},
	{"maxHoursPerDay", 0, 4},
	{"maxBookingDurationMinutes", 15, 120},
	{"minBookingDurationMinutes", 15, 30},
	{"maxAdvanceDays", 0, 14},
	{"minAdvanceHours", 0, 0},
	{"cancellationDeadlineHours", 0, 2},
	{"minIntervalBetweenBookingsMinutes", 0, 0},
}

// hhmmLoose è /^\d{2}:\d{2}$/ (\d di JavaScript: solo cifre ASCII).
var hhmmLoose = regexp.MustCompile(`^[0-9]{2}:[0-9]{2}$`)

// upsertRule è PUT /api/rules/{role}: validatori di express-validator, poi
// il ruolo, poi BookingRule.upsert({ ...req.body, role }).
func (h *handlers) upsertRule(w http.ResponseWriter, r *http.Request) error {
	b, err := configkit.ReadBody(w, r)
	if err != nil {
		return err
	}
	v := configkit.Validation{Location: "body"}
	for _, f := range ruleIntFields {
		v.Standard(b, f.name, configkit.Optional, configkit.IsInt(configkit.F(f.min), nil))
	}
	v.Standard(b, "allowRecurring", configkit.Optional, configkit.IsBoolean)
	v.Standard(b, "allowNightHours", configkit.Optional, configkit.IsBoolean)
	v.Standard(b, "allowedStartTime", configkit.Optional, configkit.Matches(hhmmLoose))
	v.Standard(b, "allowedEndTime", configkit.Optional, configkit.Matches(hhmmLoose))
	if v.Failed() {
		return validationFailed(v.Errors)
	}
	role := r.PathValue("role")
	if !isRuleRole(role) {
		return apierror.New(apierror.CodeValidationFailed, "Ruolo non valido")
	}

	// Gli array passano i validatori elemento per elemento ma non sono
	// valori ammessi dalle colonne (nella 1.x: errore del database, 500).
	var arrays []string
	for _, k := range []string{
		"maxActiveBookings", "maxHoursPerWeek", "maxHoursPerDay", "maxBookingDurationMinutes",
		"minBookingDurationMinutes", "maxAdvanceDays", "minAdvanceHours", "cancellationDeadlineHours",
		"minIntervalBetweenBookingsMinutes", "allowRecurring", "allowNightHours", "allowedStartTime", "allowedEndTime",
	} {
		if configkit.KindOf(b[k]) == configkit.KindArray {
			arrays = append(arrays, k)
		}
	}
	if len(arrays) > 0 {
		details := make([]map[string]string, len(arrays))
		for i, k := range arrays {
			details[i] = map[string]string{"field": k, "message": "Valore non valido"}
		}
		return apierror.New(apierror.CodeValidationFailed, "Validazione fallita", apierror.WithDetails(details))
	}

	p := tenantdb.RulesAdminUpsertParams{Role: role, Now: h.clock()}
	ints := []struct {
		val *int64
		set *bool
	}{
		{&p.MaxActiveBookings, &p.SetMaxActiveBookings},
		{&p.MaxHoursPerWeek, &p.SetMaxHoursPerWeek},
		{&p.MaxHoursPerDay, &p.SetMaxHoursPerDay},
		{&p.MaxBookingDurationMinutes, &p.SetMaxBookingDurationMinutes},
		{&p.MinBookingDurationMinutes, &p.SetMinBookingDurationMinutes},
		{&p.MaxAdvanceDays, &p.SetMaxAdvanceDays},
		{&p.MinAdvanceHours, &p.SetMinAdvanceHours},
		{&p.CancellationDeadlineHours, &p.SetCancellationDeadlineHours},
		{&p.MinIntervalBetweenBookingsMinutes, &p.SetMinIntervalBetweenBookingsMinutes},
	}
	for i, f := range ruleIntFields {
		*ints[i].val = f.def
		if raw, ok := b[f.name]; ok {
			*ints[i].val = intValue(raw)
			*ints[i].set = true
		}
	}
	p.AllowedStartTime, p.AllowedEndTime = "08:00", "22:00"
	if raw, ok := b["allowRecurring"]; ok {
		p.AllowRecurring, p.SetAllowRecurring = boolValue(raw), true
	}
	if raw, ok := b["allowNightHours"]; ok {
		p.AllowNightHours, p.SetAllowNightHours = boolValue(raw), true
	}
	if raw, ok := b["allowedStartTime"]; ok {
		p.AllowedStartTime, p.SetAllowedStartTime = configkit.ToString(raw), true
	}
	if raw, ok := b["allowedEndTime"]; ok {
		p.AllowedEndTime, p.SetAllowedEndTime = configkit.ToString(raw), true
	}

	q, err := configkit.Queries(r)
	if err != nil {
		return err
	}
	rule, err := q.RulesAdminUpsert(r.Context(), p)
	if err != nil {
		return configkit.MapDBError(err)
	}
	return configkit.WriteJSON(w, http.StatusOK, map[string]any{"rule": newRuleJSON(rule)})
}

// intValue è il valore che PostgreSQL ricava da un intero già validato
// (numero JSON o stringa come "007", "+5"). Fuori da int64 satura: la
// colonna INTEGER lo rifiuta comunque (500, come la 1.x).
func intValue(raw json.RawMessage) int64 {
	f, _ := configkit.Number(raw)
	switch {
	case f >= 9.2e18:
		return 1<<63 - 1
	case f <= -9.2e18:
		return -1 << 63
	}
	return int64(f)
}

// boolValue è il booleano di un valore già validato da isBoolean: true,
// "true", 1, "1" (BOOLEAN di Sequelize e il cast di PostgreSQL).
func boolValue(raw json.RawMessage) bool {
	switch configkit.ValidatorString(raw) {
	case "true", "1":
		return true
	}
	return false
}

// validationFailed è l'errore dei validatori di express-validator delle
// rotte con domainError('VALIDATION_FAILED', 'Validazione fallita').
func validationFailed(errs []configkit.FieldError) error {
	return apierror.New(apierror.CodeValidationFailed, "Validazione fallita", apierror.WithDetails(errs))
}
