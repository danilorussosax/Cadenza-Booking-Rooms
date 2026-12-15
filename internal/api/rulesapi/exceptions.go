package rulesapi

import (
	"encoding/json"
	"math"
	"net/http"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/access"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/jsonx"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// Valori ammessi delle eccezioni (VALID_ROLES_FOR_EXCEPTION, VALID_KINDS).
var (
	exceptionRoles = []string{"admin", "docente", "studente", "all"}
	exceptionKinds = []string{"block", "time_window"}
	// timeRE è TIME_REGEX della 1.x: HH:mm 00:00–23:59.
	timeRE = regexp.MustCompile(`^(?:[01][0-9]|2[0-3]):[0-5][0-9]$`)
)

const (
	msgExceptionNotFound = "Eccezione non trovata"
	msgRoomNotFound      = "Aula non trovata"
)

// exceptionJSON è BookingRuleException della 1.x.
type exceptionJSON struct {
	ID               int32            `json:"id"`
	Role             string           `json:"role"`
	RoomID           *int32           `json:"roomId"`
	Name             string           `json:"name"`
	Kind             string           `json:"kind"`
	DaysOfWeek       json.RawMessage  `json:"daysOfWeek"`
	DateFrom         *jsonx.Date      `json:"dateFrom"`
	DateTo           *jsonx.Date      `json:"dateTo"`
	StartTime        *string          `json:"startTime"`
	EndTime          *string          `json:"endTime"`
	MaxHoursInWindow *configkit.Float `json:"maxHoursInWindow"`
	IsActive         *bool            `json:"isActive"`
	Notes            *string          `json:"notes"`
	CreatedAt        jsonx.Time       `json:"createdAt"`
	UpdatedAt        jsonx.Time       `json:"updatedAt"`
}

func newExceptionJSON(e tenantdb.BookingRuleException) exceptionJSON {
	return exceptionJSON{
		ID: e.ID, Role: string(e.Role), RoomID: e.RoomId, Name: e.Name, Kind: string(e.Kind),
		DaysOfWeek: configkit.RawJSON(e.DaysOfWeek),
		DateFrom:   jsonx.DatePtr(e.DateFrom), DateTo: jsonx.DatePtr(e.DateTo),
		StartTime: e.StartTime, EndTime: e.EndTime,
		MaxHoursInWindow: configkit.FloatPtr(e.MaxHoursInWindow),
		IsActive:         e.IsActive, Notes: e.Notes,
		CreatedAt: jsonx.NewTime(e.CreatedAt), UpdatedAt: jsonx.NewTime(e.UpdatedAt),
	}
}

// exceptionRoomJSON è l'aula inclusa nella lista (id, name, buildingId).
type exceptionRoomJSON struct {
	ID         int32  `json:"id"`
	Name       string `json:"name"`
	BuildingID int32  `json:"buildingId"`
}

type exceptionWithRoomJSON struct {
	exceptionJSON
	Room *exceptionRoomJSON `json:"room"`
}

// listExceptions è GET /api/rules/exceptions?role=…&roomId=…: le eccezioni
// del ruolo più quelle 'all'; senza ruolo tutte, solo per gli admin.
// roomId filtra la lista (eccezioni globali più quelle dell'aula).
func (h *handlers) listExceptions(w http.ResponseWriter, r *http.Request) error {
	query := configkit.Query(r)
	var p tenantdb.RulesAdminListExceptionsParams
	if raw := query["role"]; configkit.Truthy(raw) {
		role, ok := configkit.StringOf(raw)
		if !ok || !slices.Contains(exceptionRoles, role) {
			return apierror.HTTP(http.StatusBadRequest, "Ruolo non valido")
		}
		p.Role = &role
	} else if !access.Can(configkit.Identity(r), access.SettingsSystem) {
		return apierror.HTTP(http.StatusForbidden, "Riservato agli admin")
	}
	if raw := query["roomId"]; configkit.Truthy(raw) {
		f, ok := configkit.Number(raw)
		if !ok || !configkit.IsIntegerNumber(f) || f <= 0 {
			return apierror.HTTP(http.StatusBadRequest, "roomId non valido")
		}
		id := int64(math.Min(f, math.MaxInt64))
		p.RoomID = &id
	}
	q, err := configkit.Queries(r)
	if err != nil {
		return err
	}
	rows, err := q.RulesAdminListExceptions(r.Context(), p)
	if err != nil {
		return err
	}
	out := make([]exceptionWithRoomJSON, len(rows))
	for i, row := range rows {
		e := exceptionWithRoomJSON{exceptionJSON: newExceptionJSON(tenantdb.BookingRuleException{
			ID: row.ID, Role: row.Role, RoomId: row.RoomId, Name: row.Name, Kind: row.Kind,
			DaysOfWeek: row.DaysOfWeek, DateFrom: row.DateFrom, DateTo: row.DateTo,
			StartTime: row.StartTime, EndTime: row.EndTime, MaxHoursInWindow: row.MaxHoursInWindow,
			IsActive: row.IsActive, Notes: row.Notes, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
		})}
		if row.RID != nil {
			e.Room = &exceptionRoomJSON{ID: *row.RID, Name: deref(row.RName), BuildingID: derefInt(row.RBuildingID)}
		}
		out[i] = e
	}
	return configkit.WriteJSON(w, http.StatusOK, map[string]any{"exceptions": out})
}

// ---------------------------------------------------------------------------
// Validazione e normalizzazione (validateExceptionPayload, normalizeException)
// ---------------------------------------------------------------------------

// exceptionDef è normalizeException della 1.x: i valori da salvare.
type exceptionDef struct {
	role, name, kind string
	daysOfWeek       []int64 // nil = null
	dateFrom, dateTo *time.Time
	startTime        *string
	endTime          *string
	maxHours         *float64
	isActive         bool
	notes            *string
	roomID           *int64
}

// parseException valida il corpo come validateExceptionPayload e lo
// normalizza come normalizeException; errs non vuoto = 400.
func parseException(b configkit.Body, loc *time.Location) (exceptionDef, []string) {
	var errs []string
	push := func(m string) { errs = append(errs, m) }

	// name: TypeError nella 1.x se è un valore vero ma non una stringa.
	name, nameIsString := configkit.StringOf(b["name"])
	if !configkit.Truthy(b["name"]) || !nameIsString || configkit.JSTrim(name) == "" {
		push("Nome obbligatorio")
	}
	role, roleOK := configkit.StringOf(b["role"])
	if !roleOK || !slices.Contains(exceptionRoles, role) {
		push("Ruolo non valido")
	}
	kind, kindOK := configkit.StringOf(b["kind"])
	if !kindOK || !slices.Contains(exceptionKinds, kind) {
		push("Tipo non valido")
	}
	if kindOK && kind == "time_window" {
		if f, ok := configkit.NumberOf(b["maxHoursInWindow"]); !ok || !(f > 0) {
			push("maxHoursInWindow obbligatorio per kind=time_window")
		}
	}
	timeOK := func(raw json.RawMessage) bool {
		s, ok := configkit.StringOf(raw)
		return ok && timeRE.MatchString(s)
	}
	if configkit.Truthy(b["startTime"]) && !timeOK(b["startTime"]) {
		push("startTime formato HH:mm")
	}
	if configkit.Truthy(b["endTime"]) && !timeOK(b["endTime"]) {
		push("endTime formato HH:mm")
	}
	if configkit.Truthy(b["startTime"]) && configkit.Truthy(b["endTime"]) && configkit.GreaterOrEqual(b["startTime"], b["endTime"]) {
		push("startTime deve essere precedente a endTime")
	}
	if configkit.Truthy(b["dateFrom"]) && configkit.Truthy(b["dateTo"]) && configkit.Greater(b["dateFrom"], b["dateTo"]) {
		push("dateFrom deve essere precedente o uguale a dateTo")
	}
	if raw := b["daysOfWeek"]; configkit.Truthy(raw) {
		items, isArray := configkit.Items(raw)
		ok := isArray
		for _, it := range items {
			d, isInt := configkit.IsInteger(it)
			if !isInt || d < 0 || d > 6 {
				ok = false
			}
		}
		if !ok {
			push("daysOfWeek deve essere un array di interi 0-6")
		}
	}
	var roomID *int64
	if raw := b["roomId"]; !configkit.Nullish(raw) && string(raw) != `""` {
		id, ok := configkit.IsInteger(raw)
		if !ok || id <= 0 {
			push("roomId non valido")
		} else {
			roomID = &id
		}
	}
	// Date: la 1.x le passa a moment ("Invalid date" → errore del database).
	dateFrom, okFrom := optionalDate(b["dateFrom"], loc)
	if !okFrom {
		push("dateFrom non valida")
	}
	dateTo, okTo := optionalDate(b["dateTo"], loc)
	if !okTo {
		push("dateTo non valida")
	}
	if len(errs) > 0 {
		return exceptionDef{}, errs
	}

	def := exceptionDef{
		role: role, name: configkit.JSTrim(name), kind: kind,
		dateFrom: dateFrom, dateTo: dateTo,
		isActive: !isFalse(b["isActive"]),
		roomID:   roomID,
	}
	if items, _ := configkit.Items(b["daysOfWeek"]); len(items) > 0 {
		for _, it := range items {
			d, _ := configkit.IsInteger(it)
			if !slices.Contains(def.daysOfWeek, d) {
				def.daysOfWeek = append(def.daysOfWeek, d)
			}
		}
		slices.Sort(def.daysOfWeek) // interi 0–6: l'ordine di sort() è numerico
	}
	if s, ok := configkit.StringOf(b["startTime"]); ok && s != "" {
		def.startTime = &s
	}
	if s, ok := configkit.StringOf(b["endTime"]); ok && s != "" {
		def.endTime = &s
	}
	if kind == "time_window" {
		f, _ := configkit.NumberOf(b["maxHoursInWindow"])
		def.maxHours = &f
	}
	if configkit.Truthy(b["notes"]) {
		n := configkit.JSTrim(configkit.ToString(b["notes"]))
		def.notes = &n
	}
	return def, nil
}

// localDateTimeRE è LOCAL_DATETIME_RE di lib/institutionTime.js.
var (
	dateOnlyRE       = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}$`)
	localDateTimeRE  = regexp.MustCompile(`^([0-9]{4}-[0-9]{2}-[0-9]{2})[T ]([0-9]{2}):([0-9]{2})(?::([0-9]{2})(?:\.[0-9]{1,3})?)?$`)
	isoWithOffsetRE  = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}(:[0-9]{2}(\.[0-9]+)?)?(Z|[+-][0-9]{2}:[0-9]{2})$`)
	isoOffsetLayouts = []string{"2006-01-02T15:04Z07:00", "2006-01-02T15:04:05Z07:00", time.RFC3339Nano}
)

// optionalDate interpreta dateFrom/dateTo: un valore falso è null
// (`body.dateFrom || null`); una data YYYY-MM-DD resta quella; un istante
// ISO o un numero (millisecondi) diventa la data nel fuso dell'istituto,
// come il DATEONLY di Sequelize nel processo della 1.x. ok=false per ogni
// altro valore.
func optionalDate(raw json.RawMessage, loc *time.Location) (*time.Time, bool) {
	if !configkit.Truthy(raw) {
		return nil, true
	}
	t, ok := dateValue(raw, loc)
	if !ok {
		return nil, false
	}
	d := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
	return &d, true
}

// dateValue è institutionTime.toInstant della 1.x per i valori accettati:
// l'istante (nel fuso dell'istituto) da cui si ricava la data.
func dateValue(raw json.RawMessage, loc *time.Location) (time.Time, bool) {
	if f, ok := configkit.NumberOf(raw); ok {
		if math.IsInf(f, 0) || math.Abs(f) > 8.64e15 {
			return time.Time{}, false
		}
		return time.UnixMilli(int64(f)).In(loc), true
	}
	s, ok := configkit.StringOf(raw)
	if !ok {
		return time.Time{}, false
	}
	return parseDateString(strings.TrimSpace(s), loc)
}

func parseDateString(s string, loc *time.Location) (time.Time, bool) {
	if dateOnlyRE.MatchString(s) {
		t, err := time.ParseInLocation("2006-01-02", s, loc)
		return t, err == nil && t.Format("2006-01-02") == s
	}
	if m := localDateTimeRE.FindStringSubmatch(s); m != nil {
		d, err := time.ParseInLocation("2006-01-02", m[1], loc)
		if err != nil || d.Format("2006-01-02") != m[1] {
			return time.Time{}, false
		}
		hh, _ := strconv.Atoi(m[2])
		mm, _ := strconv.Atoi(m[3])
		ss := 0
		if m[4] != "" {
			ss, _ = strconv.Atoi(m[4])
		}
		if hh > 23 || mm > 59 || ss > 59 {
			return time.Time{}, false
		}
		return time.Date(d.Year(), d.Month(), d.Day(), hh, mm, ss, 0, loc), true
	}
	if isoWithOffsetRE.MatchString(s) {
		for _, layout := range isoOffsetLayouts {
			if t, err := time.Parse(layout, s); err == nil {
				return t.In(loc), true
			}
		}
	}
	return time.Time{}, false
}

// insertParams sono i valori di def per INSERT/UPDATE.
func (d exceptionDef) days() []byte {
	if d.daysOfWeek == nil {
		return nil
	}
	b, _ := json.Marshal(d.daysOfWeek)
	return b
}

// createException è POST /api/rules/exceptions.
func (h *handlers) createException(w http.ResponseWriter, r *http.Request) error {
	b, err := configkit.ReadBody(w, r)
	if err != nil {
		return err
	}
	def, errs := parseException(b, configkit.Location(r, h.loc))
	if len(errs) > 0 {
		return validationMessages(errs)
	}
	var created tenantdb.BookingRuleException
	err = configkit.InTx(r, func(q *tenantdb.Queries, _ pgx.Tx) error {
		if err := assertRoomExists(r, q, def.roomID); err != nil {
			return err
		}
		var err error
		created, err = q.RulesAdminInsertException(r.Context(), tenantdb.RulesAdminInsertExceptionParams{
			Role: def.role, RoomID: def.roomID, Name: def.name, Kind: def.kind, DaysOfWeek: def.days(),
			DateFrom: def.dateFrom, DateTo: def.dateTo, StartTime: def.startTime, EndTime: def.endTime,
			MaxHoursInWindow: def.maxHours, IsActive: def.isActive, Notes: def.notes, Now: h.clock(),
		})
		return configkit.MapDBError(err)
	})
	if err != nil {
		return err
	}
	return configkit.WriteJSON(w, http.StatusCreated, map[string]any{"exception": newExceptionJSON(created)})
}

// updateException è PUT /api/rules/exceptions/{id}: 404 prima della
// validazione, poi exception.update(payload), che non scrive nulla se
// nessun campo cambia.
func (h *handlers) updateException(w http.ResponseWriter, r *http.Request) error {
	b, err := configkit.ReadBody(w, r)
	if err != nil {
		return err
	}
	id := configkit.PathInt32(r, "id")
	var out tenantdb.BookingRuleException
	err = configkit.InTx(r, func(q *tenantdb.Queries, _ pgx.Tx) error {
		cur, err := q.RulesAdminExceptionForUpdate(r.Context(), id)
		if configkit.IsNoRows(err) {
			return apierror.HTTP(http.StatusNotFound, msgExceptionNotFound)
		}
		if err != nil {
			return err
		}
		def, errs := parseException(b, configkit.Location(r, h.loc))
		if len(errs) > 0 {
			return validationMessages(errs)
		}
		if err := assertRoomExists(r, q, def.roomID); err != nil {
			return err
		}
		if !exceptionChanged(cur, def) {
			out = cur
			return nil
		}
		out, err = q.RulesAdminUpdateException(r.Context(), tenantdb.RulesAdminUpdateExceptionParams{
			ID: id, Role: def.role, RoomID: def.roomID, Name: def.name, Kind: def.kind, DaysOfWeek: def.days(),
			DateFrom: def.dateFrom, DateTo: def.dateTo, StartTime: def.startTime, EndTime: def.endTime,
			MaxHoursInWindow: def.maxHours, IsActive: def.isActive, Notes: def.notes, Now: h.clock(),
		})
		return configkit.MapDBError(err)
	})
	if err != nil {
		return err
	}
	return configkit.WriteJSON(w, http.StatusOK, map[string]any{"exception": newExceptionJSON(out)})
}

// exceptionChanged dice se def cambia almeno un campo di cur (changed() di
// Sequelize: uguaglianza profonda dei valori).
func exceptionChanged(cur tenantdb.BookingRuleException, d exceptionDef) bool {
	dateEq := func(a *time.Time, b *time.Time) bool {
		if a == nil || b == nil {
			return a == nil && b == nil
		}
		return a.Format("2006-01-02") == b.Format("2006-01-02")
	}
	var curDays, newDays any
	_ = json.Unmarshal(configkit.RawJSON(cur.DaysOfWeek), &curDays)
	_ = json.Unmarshal(configkit.RawJSON(d.days()), &newDays)
	switch {
	case string(cur.Role) != d.role, cur.Name != d.name, string(cur.Kind) != d.kind:
		return true
	case !reflect.DeepEqual(curDays, newDays):
		return true
	case !dateEq(cur.DateFrom, d.dateFrom), !dateEq(cur.DateTo, d.dateTo):
		return true
	case !ptrEq(cur.StartTime, d.startTime), !ptrEq(cur.EndTime, d.endTime), !ptrEq(cur.Notes, d.notes):
		return true
	case !ptrEq(cur.MaxHoursInWindow, d.maxHours):
		return true
	case cur.IsActive == nil || *cur.IsActive != d.isActive:
		return true
	}
	if (cur.RoomId == nil) != (d.roomID == nil) || (cur.RoomId != nil && int64(*cur.RoomId) != *d.roomID) {
		return true
	}
	return false
}

func ptrEq[T comparable](a, b *T) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

// deleteException è DELETE /api/rules/exceptions/{id} (cancellazione vera:
// il modello non è paranoid).
func (h *handlers) deleteException(w http.ResponseWriter, r *http.Request) error {
	q, err := configkit.Queries(r)
	if err != nil {
		return err
	}
	n, err := q.RulesAdminDeleteException(r.Context(), configkit.PathInt32(r, "id"))
	if err != nil {
		return err
	}
	if n == 0 {
		return apierror.HTTP(http.StatusNotFound, msgExceptionNotFound)
	}
	return configkit.WriteJSON(w, http.StatusOK, map[string]string{"message": "Eccezione eliminata"})
}

// assertRoomExists è assertRoomExists della 1.x: 400 ROOM_NOT_FOUND.
func assertRoomExists(r *http.Request, q *tenantdb.Queries, id *int64) error {
	if id == nil {
		return nil
	}
	ok, err := q.RulesAdminRoomExists(r.Context(), *id)
	if err != nil {
		return err
	}
	if !ok {
		return apierror.New(apierror.CodeRoomNotFound, msgRoomNotFound,
			apierror.WithDetails([]map[string]string{{"message": msgRoomNotFound}}))
	}
	return nil
}

// validationMessages è httpError(400, 'Validazione fallita', { details }) con
// i messaggi di validateExceptionPayload.
func validationMessages(errs []string) error {
	details := make([]map[string]string, len(errs))
	for i, m := range errs {
		details[i] = map[string]string{"message": m}
	}
	return apierror.HTTP(http.StatusBadRequest, "Validazione fallita", apierror.WithDetails(details))
}

// ---------------------------------------------------------------------------
// Prenotazioni in un blocco (exceptionOverlapService.js)
// ---------------------------------------------------------------------------

// blockScope è la parte di un'eccezione che serve a findOverlappingBookings.
type blockScope struct {
	role               string
	kind               string
	roomID             *int64
	dateFrom, dateTo   *time.Time // date (anno, mese, giorno)
	daysOfWeek         json.RawMessage
	startTime, endTime *string
}

// findOverlapping è findOverlappingBookings(def, { onlyFuture: true }):
// prenotazioni confermate e future di utenti del ruolo che cadono nei giorni
// e nella fascia oraria del blocco, nel fuso dell'istituto.
func findOverlapping(r *http.Request, q *tenantdb.Queries, s blockScope, loc *time.Location, now time.Time) ([]tenantdb.RulesAdminOverlapCandidatesRow, error) {
	if s.kind != "block" {
		return nil, nil
	}
	p := tenantdb.RulesAdminOverlapCandidatesParams{Now: now, Role: s.role}
	if s.dateFrom != nil {
		from := time.Date(s.dateFrom.Year(), s.dateFrom.Month(), s.dateFrom.Day(), 0, 0, 0, 0, loc)
		p.FromTime = &from
	}
	if s.dateTo != nil {
		to := time.Date(s.dateTo.Year(), s.dateTo.Month(), s.dateTo.Day(), 23, 59, 59, 999e6, loc)
		p.ToTime = &to
	}
	p.RoomID = s.roomID
	rows, err := q.RulesAdminOverlapCandidates(r.Context(), p)
	if err != nil {
		return nil, err
	}
	var dows []float64
	if items, ok := configkit.Items(s.daysOfWeek); ok {
		for _, it := range items {
			f, ok := configkit.Number(it)
			if !ok {
				f = math.NaN()
			}
			dows = append(dows, f)
		}
	}
	winStart, hasStart := hhmmMinutes(s.startTime)
	winEnd, hasEnd := hhmmMinutes(s.endTime)
	out := rows[:0:0]
	for _, b := range rows {
		start, end := b.StartTime.In(loc), b.EndTime.In(loc)
		if len(dows) > 0 && !slices.Contains(dows, float64(start.Weekday())) {
			continue
		}
		if hasStart && hasEnd {
			sm := float64(start.Hour()*60 + start.Minute())
			em := float64(end.Hour()*60 + end.Minute())
			if !(sm < winEnd && em > winStart) {
				continue
			}
		}
		out = append(out, b)
	}
	return out, nil
}

// hhmmMinutes è parseHHmm della 1.x (s.split(':').map(Number)); assente se
// la stringa è vuota o null.
func hhmmMinutes(s *string) (float64, bool) {
	if s == nil || *s == "" {
		return 0, false
	}
	parts := strings.Split(*s, ":")
	h, ok := configkit.ParseJSNumber(parts[0])
	if !ok {
		h = math.NaN()
	}
	m := math.NaN()
	if len(parts) > 1 {
		if v, ok := configkit.ParseJSNumber(parts[1]); ok {
			m = v
		}
	}
	return h*60 + m, true
}

// overlapJSON è una prenotazione dell'anteprima.
type overlapJSON struct {
	ID           int32            `json:"id"`
	StartTime    jsonx.Time       `json:"startTime"`
	EndTime      jsonx.Time       `json:"endTime"`
	Purpose      *string          `json:"purpose"`
	Type         string           `json:"type"`
	CheckedIn    bool             `json:"checkedIn"`
	FromMonteOre bool             `json:"fromMonteOre"`
	User         overlapUserJSON  `json:"user"`
	Room         *overlapRoomJSON `json:"room"`
}

type overlapUserJSON struct {
	ID        int32  `json:"id"`
	FirstName string `json:"firstName"`
	LastName  string `json:"lastName"`
	Email     string `json:"email"`
	Role      string `json:"role"`
}

type overlapRoomJSON struct {
	ID       int32        `json:"id"`
	Name     string       `json:"name"`
	Building *nameRefJSON `json:"building"`
}

type nameRefJSON struct {
	ID   int32  `json:"id"`
	Name string `json:"name"`
}

// previewOverlaps è POST /api/rules/exceptions/preview-overlaps: stessa
// validazione della creazione, nessuna scrittura.
func (h *handlers) previewOverlaps(w http.ResponseWriter, r *http.Request) error {
	b, err := configkit.ReadBody(w, r)
	if err != nil {
		return err
	}
	loc := configkit.Location(r, h.loc)
	def, errs := parseException(b, loc)
	if len(errs) > 0 {
		return validationMessages(errs)
	}
	q, err := configkit.Queries(r)
	if err != nil {
		return err
	}
	scope := blockScope{
		role: def.role, kind: def.kind, roomID: def.roomID, dateFrom: def.dateFrom, dateTo: def.dateTo,
		daysOfWeek: configkit.RawJSON(def.days()), startTime: def.startTime, endTime: def.endTime,
	}
	rows, err := findOverlapping(r, q, scope, loc, h.clock())
	if err != nil {
		return err
	}
	fromMO := map[int32]bool{}
	if len(rows) > 0 {
		ids := make([]int32, len(rows))
		for i, row := range rows {
			ids[i] = row.ID
		}
		moIDs, err := q.RulesAdminMonteOreBookingIDs(r.Context(), ids)
		if err != nil {
			return err
		}
		for _, id := range moIDs {
			fromMO[id] = true
		}
	}
	out := make([]overlapJSON, len(rows))
	for i, row := range rows {
		o := overlapJSON{
			ID: row.ID, StartTime: jsonx.NewTime(row.StartTime), EndTime: jsonx.NewTime(row.EndTime),
			Purpose: row.Purpose, Type: row.Type, CheckedIn: row.CheckedInAt != nil, FromMonteOre: fromMO[row.ID],
			User: overlapUserJSON{ID: row.UID, FirstName: row.UFirstName, LastName: row.ULastName, Email: row.UEmail, Role: row.URole},
		}
		if row.RID != nil {
			o.Room = &overlapRoomJSON{ID: *row.RID, Name: deref(row.RName)}
			if row.BuID != nil {
				o.Room.Building = &nameRefJSON{ID: *row.BuID, Name: deref(row.BuName)}
			}
		}
		out[i] = o
	}
	return configkit.WriteJSON(w, http.StatusOK, map[string]any{"overlapping": out})
}

// cancelOverlapping è POST /api/rules/exceptions/{id}/cancel-overlapping:
// annulla le prenotazioni future e senza check-in che cadono nel blocco
// salvato e scollega gli slot del Monte Ore che le puntavano.
func (h *handlers) cancelOverlapping(w http.ResponseWriter, r *http.Request) error {
	b, err := configkit.ReadBody(w, r)
	if err != nil {
		return err
	}
	loc := configkit.Location(r, h.loc)
	id := configkit.PathInt32(r, "id")
	type result struct {
		Cancelled           int     `json:"cancelled"`
		IDs                 []int32 `json:"ids"`
		MonteOreSlotsSynced int64   `json:"monteOreSlotsSynced"`
	}
	res := result{IDs: []int32{}}
	err = configkit.InTx(r, func(q *tenantdb.Queries, _ pgx.Tx) error {
		exc, err := q.RulesAdminExceptionForUpdate(r.Context(), id)
		if configkit.IsNoRows(err) {
			return apierror.HTTP(http.StatusNotFound, msgExceptionNotFound)
		}
		if err != nil {
			return err
		}
		if exc.Kind != tenantdb.EnumBookingRuleExceptionsKindBlock {
			return apierror.New(apierror.CodeNotBlockKind, "Operazione disponibile solo per kind=block")
		}
		reason := exc.Name
		if configkit.Truthy(b["reason"]) {
			reason = configkit.SliceUTF16(configkit.ToString(b["reason"]), 200)
		}
		var roomID *int64
		if exc.RoomId != nil {
			v := int64(*exc.RoomId)
			roomID = &v
		}
		now := h.clock()
		rows, err := findOverlapping(r, q, blockScope{
			role: string(exc.Role), kind: string(exc.Kind), roomID: roomID, dateFrom: exc.DateFrom, dateTo: exc.DateTo,
			daysOfWeek: configkit.RawJSON(exc.DaysOfWeek), startTime: exc.StartTime, endTime: exc.EndTime,
		}, loc, now)
		if err != nil {
			return err
		}
		for _, row := range rows {
			if row.CheckedInAt == nil {
				res.IDs = append(res.IDs, row.ID)
			}
		}
		if len(res.IDs) == 0 {
			return nil
		}
		cancelReason := "Cancellata da setup eccezione (block)"
		if reason != "" {
			cancelReason = "Periodo non prenotabile: " + reason
		}
		if err := q.RulesAdminCancelBookings(r.Context(), tenantdb.RulesAdminCancelBookingsParams{
			Now: now, Reason: cancelReason, Ids: res.IDs,
		}); err != nil {
			return err
		}
		res.Cancelled = len(res.IDs)
		res.MonteOreSlotsSynced, err = q.RulesAdminReleaseSlots(r.Context(), tenantdb.RulesAdminReleaseSlotsParams{
			LockReason: configkit.SliceUTF16(cancelReason, 120), Now: now, Ids: res.IDs,
		})
		return err
	})
	if err != nil {
		return err
	}
	return configkit.WriteJSON(w, http.StatusOK, res)
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func derefInt(p *int32) int32 {
	if p == nil {
		return 0
	}
	return *p
}

// isFalse è `x === false`.
func isFalse(raw json.RawMessage) bool {
	v, ok := configkit.BoolOf(raw)
	return ok && !v
}
