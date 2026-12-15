package bookingsextraapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/access"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/booking"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/booking/lifecycle"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/jsonx"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// Limiti di services/recurrenceExpander.js.
const (
	maxOccurrences = 52
	maxRangeDays   = 366
)

// weekdayIndex è WEEKDAY_TO_INDEX (0 = domenica).
var weekdayIndex = map[string]time.Weekday{
	"SU": time.Sunday, "MO": time.Monday, "TU": time.Tuesday, "WE": time.Wednesday,
	"TH": time.Thursday, "FR": time.Friday, "SA": time.Saturday,
}

var weekdayCodes = []string{"SU", "MO", "TU", "WE", "TH", "FR", "SA"}

var bookingTypes = []string{
	booking.TypeStudioIndividuale, booking.TypeLezione, booking.TypeProva, booking.TypeConcerto, booking.TypeAltro,
}

// recurrenceError è RecurrenceError della 1.x: 400 { error, code }.
func recurrenceError(code apierror.Code, msg string) error {
	return apierror.New(code, msg)
}

// rule è la regola validata (validateRule).
type rule struct {
	Frequency    string
	Interval     int
	ByWeekday    []string // nil per daily
	StartDate    civil
	EndDate      civil
	ExcludeDates []string
}

// civil è una data di calendario senza fuso.
type civil struct{ y, m, d int }

func civilOf(t time.Time) civil     { return civil{t.Year(), int(t.Month()), t.Day()} }
func (c civil) t() time.Time        { return time.Date(c.y, time.Month(c.m), c.d, 0, 0, 0, 0, time.UTC) }
func (c civil) add(n int) civil     { return civilOf(c.t().AddDate(0, 0, n)) }
func (c civil) String() string      { return fmt.Sprintf("%04d-%02d-%02d", c.y, c.m, c.d) }
func (c civil) before(o civil) bool { return c.t().Before(o.t()) }
func (c civil) after(o civil) bool  { return c.t().After(o.t()) }

// ---------------------------------------------------------------------------
// POST /api/bookings/recurring
// ---------------------------------------------------------------------------

// createRecurring è POST /api/bookings/recurring: espande la regola in
// occorrenze, le prevalida e crea serie e prenotazioni in una transazione.
func (h *handlers) createRecurring(w http.ResponseWriter, r *http.Request) error {
	b, err := configkit.ReadBody(w, r)
	if err != nil {
		return err
	}
	loc := h.location(r)
	now := h.now()
	rec := normalizeRecurrence(b["recurrence"], b["startTime"], loc, now)

	// Validatori di express-validator, nell'ordine della 1.x.
	isISO := func(s string) bool { _, ok := parseISO(s, time.UTC); return ok }
	isArray := func(raw json.RawMessage) bool { return configkit.KindOf(raw) == configkit.KindArray }
	v := configkit.Validation{Location: "body"}
	v.Standard(b, "roomId", configkit.Required, configkit.IsInt(nil, nil))
	v.Standard(b, "startTime", configkit.Required, isISO)
	v.Standard(b, "endTime", configkit.Required, isISO)
	v.Standard(b, "type", configkit.Optional, configkit.IsIn(bookingTypes...))
	v.Standard(rec, "recurrence.frequency", configkit.Required, configkit.IsIn("daily", "weekly"))
	v.Standard(rec, "recurrence.interval", configkit.Optional, configkit.IsInt(configkit.F(1), configkit.F(12)))
	v.Custom(rec, "recurrence.byWeekday", configkit.OptionalNull, isArray)
	v.Standard(rec, "recurrence.startDate", configkit.Required, isISO)
	v.Standard(rec, "recurrence.endDate", configkit.Required, isISO)
	v.Custom(rec, "recurrence.excludeDates", configkit.Optional, isArray)
	v.Standard(b, "skipConflicts", configkit.Optional, configkit.IsBoolean)
	if !v.Failed() {
		// Differenza voluta: niente array dove serve un valore solo.
		for _, f := range []string{"roomId", "startTime", "endTime", "purpose"} {
			if configkit.KindOf(b[f]) == configkit.KindArray {
				v.Errors = append(v.Errors, configkit.FieldError{Type: "field", Value: b[f], Msg: "Invalid value", Path: f, Location: "body"})
			}
		}
	}
	if v.Failed() {
		return apierror.New(apierror.CodeValidationFailed, "Validazione fallita", apierror.WithDetails(v.Errors))
	}
	var purpose *string
	if k := configkit.KindOf(b["purpose"]); k != configkit.KindAbsent {
		p := configkit.JSTrim(configkit.ValidatorString(b["purpose"]))
		purpose = &p
	}
	var notes *string
	if configkit.Truthy(b["notes"]) {
		switch configkit.KindOf(b["notes"]) {
		case configkit.KindObject, configkit.KindArray:
			return apierror.New(apierror.CodeValidationFailed, "Validazione fallita",
				apierror.WithDetails([]map[string]string{{"field": "notes", "message": "notes cannot be an array or an object"}}))
		}
		s := configkit.ToString(b["notes"])
		notes = &s
	}
	typ, _ := configkit.StringOf(b["type"])
	skipConflicts := configkit.Truthy(b["skipConflicts"])

	rl, err := validateRule(rec, loc, now)
	if err != nil {
		return err
	}
	db, err := tenantConn(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	q := tenantdb.New(db)
	user := configkit.Identity(r)

	allow, err := q.BxRuleAllowRecurring(ctx, tenantdb.EnumBookingRulesRole(user.Role))
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if err == nil && allow != nil && !*allow {
		return apierror.New(apierror.CodeRecurringNotAllowed, "Il tuo ruolo non può creare prenotazioni ricorrenti.",
			apierror.WithStatus(http.StatusForbidden))
	}

	occs, err := expandOccurrences(rl, b["startTime"], b["endTime"], loc, now)
	if err != nil {
		return err
	}
	if len(occs) == 0 {
		return recurrenceError(apierror.CodeRecurrenceEmpty, "La regola di ricorrenza non produce alcuna occorrenza")
	}

	roomID, _ := strconv.ParseInt(configkit.ValidatorString(b["roomId"]), 10, 64)
	if roomID <= 0 || roomID > math.MaxInt32 {
		return apierror.New(apierror.CodeRoomNotFound, "Aula non trovata")
	}
	if _, err := q.LifecycleRoomByID(ctx, int32(roomID)); errors.Is(err, pgx.ErrNoRows) {
		return apierror.New(apierror.CodeRoomNotFound, "Aula non trovata")
	} else if err != nil {
		return err
	}

	checks, err := h.life.CheckOccurrences(ctx, db, user, roomID, typ, occs)
	if err != nil {
		return err
	}
	type conflictJSON struct {
		StartTime jsonx.Time `json:"startTime"`
		EndTime   jsonx.Time `json:"endTime"`
		Error     string     `json:"error"`
		Code      string     `json:"code"`
	}
	conflicts := []conflictJSON{}
	var valid []lifecycle.Occurrence
	for _, c := range checks {
		if c.Valid {
			valid = append(valid, c.Occurrence)
			continue
		}
		msg, code := c.Message, c.Code
		if msg == "" {
			msg = "Conflitto"
		}
		if code == "" {
			code = string(apierror.CodeBookingInvalid)
		}
		conflicts = append(conflicts, conflictJSON{jsonx.NewTime(c.Start), jsonx.NewTime(c.End), msg, code})
	}
	if len(conflicts) > 0 && !skipConflicts {
		return apierror.New(apierror.CodeRecurrenceConflicts, strconv.Itoa(len(conflicts))+" occorrenze in conflitto",
			apierror.WithStatus(http.StatusConflict),
			apierror.WithExtra("conflicts", conflicts), apierror.WithExtra("validCount", len(valid)))
	}
	if len(valid) == 0 {
		return apierror.New(apierror.CodeRecurrenceAllConflict, "Tutte le occorrenze sono in conflitto, nessuna creata",
			apierror.WithStatus(http.StatusConflict), apierror.WithExtra("conflicts", conflicts))
	}

	byWeekday := []byte(nil)
	if rl.ByWeekday != nil {
		byWeekday, _ = json.Marshal(rl.ByWeekday)
	}
	excl, _ := json.Marshal(rl.ExcludeDates)
	res, err := h.life.BookSeries(ctx, db, lifecycle.SeriesInput{
		Actor:   user,
		RoomID:  roomID,
		Type:    typ,
		Purpose: purpose,
		Notes:   notes,
		Rule: lifecycle.SeriesRule{
			Frequency: rl.Frequency, Interval: int32(rl.Interval), ByWeekday: byWeekday,
			StartDate: rl.StartDate.t(), EndDate: rl.EndDate.t(), ExcludeDates: excl,
		},
		Occurrences: valid,
	})
	if err != nil {
		return lifecycleError(err)
	}
	ids := make([]int32, len(res.Created))
	for i, c := range res.Created {
		ids[i] = c.ID
	}
	shown := conflicts
	if !skipConflicts {
		shown = []conflictJSON{}
	}
	return configkit.WriteJSON(w, http.StatusCreated, map[string]any{
		"recurrenceId":   res.Series.ID,
		"createdCount":   len(res.Created),
		"requestedCount": len(occs),
		"skipped":        len(conflicts),
		"conflicts":      shown,
		"bookingIds":     ids,
		"status":         res.Status,
	})
}

// normalizeRecurrence porta recurrence in forma piatta ("recurrence.x")
// per i validatori, applicando lo shim del formato legacy { weeks: N }
// (normalizeRecurrenceInput della 1.x).
func normalizeRecurrence(raw, startTime json.RawMessage, loc *time.Location, now time.Time) configkit.Body {
	var obj map[string]json.RawMessage
	if configkit.KindOf(raw) == configkit.KindObject {
		_ = json.Unmarshal(raw, &obj)
	}
	if obj != nil && !configkit.Truthy(obj["frequency"]) && configkit.Truthy(obj["weeks"]) {
		n, ok := configkit.Number(obj["weeks"])
		if ok && configkit.IsIntegerNumber(n) && n >= 2 && n <= 52 {
			if start, ok := dayjsParse(startTime, loc, now); ok {
				d := civilOf(start.In(loc))
				obj = map[string]json.RawMessage{
					"frequency": configkit.JSON("weekly"),
					"interval":  configkit.JSON(1),
					"byWeekday": json.RawMessage("null"),
					"startDate": configkit.JSON(d.String()),
					"endDate":   configkit.JSON(d.add((int(n) - 1) * 7).String()),
				}
			}
		}
	}
	out := configkit.Body{}
	for k, v := range obj {
		out["recurrence."+k] = v
	}
	return out
}

// validateRule è validateRule di recurrenceExpander.js.
func validateRule(rec configkit.Body, loc *time.Location, now time.Time) (rule, error) {
	freq, _ := configkit.StringOf(rec["recurrence.frequency"])
	if freq != "daily" && freq != "weekly" {
		return rule{}, recurrenceError(apierror.CodeRecurrenceFrequencyInvalid, "Frequency non supportata: "+configkit.ToString(rec["recurrence.frequency"]))
	}
	interval := 1
	if n, ok := configkit.Number(rec["recurrence.interval"]); ok && n != 0 {
		if n < 1 || n > 12 {
			return rule{}, recurrenceError(apierror.CodeRecurrenceIntervalInvalid, "Interval deve essere compreso tra 1 e 12")
		}
		interval = int(n)
	}
	start, okS := dayjsParse(rec["recurrence.startDate"], loc, now)
	end, okE := dayjsParse(rec["recurrence.endDate"], loc, now)
	if !okS || !okE {
		return rule{}, recurrenceError(apierror.CodeRecurrenceDateInvalid, "startDate o endDate non valida")
	}
	// end.isBefore(start, 'day'): fine del giorno di end prima di start.
	if endOfDay(end, loc).Before(start) {
		return rule{}, recurrenceError(apierror.CodeRecurrenceDateRangeInvalid, "endDate deve essere uguale o successiva a startDate")
	}
	if dayjsDiffDays(end, start, loc) > maxRangeDays {
		return rule{}, recurrenceError(apierror.CodeRecurrenceDateRangeTooLong, fmt.Sprintf("Range troppo ampio (max %d giorni)", maxRangeDays))
	}
	rl := rule{Frequency: freq, Interval: interval, StartDate: civilOf(start.In(loc)), EndDate: civilOf(end.In(loc))}
	if freq == "weekly" {
		items, _ := configkit.Items(rec["recurrence.byWeekday"])
		if len(items) > 0 {
			seen := map[string]bool{}
			for _, it := range items {
				code := configkit.ToString(it)
				if _, ok := weekdayIndex[code]; !ok {
					return rule{}, recurrenceError(apierror.CodeRecurrenceWeekdayInvalid, "byWeekday contiene codice non valido: "+code)
				}
				if !seen[code] {
					seen[code] = true
					rl.ByWeekday = append(rl.ByWeekday, code)
				}
			}
		} else {
			rl.ByWeekday = []string{weekdayCodes[start.In(loc).Weekday()]}
		}
	}
	rl.ExcludeDates = []string{}
	if items, ok := configkit.Items(rec["recurrence.excludeDates"]); ok {
		seen := map[string]bool{}
		for _, it := range items {
			d, ok := dayjsParse(it, loc, now)
			if !ok {
				return rule{}, recurrenceError(apierror.CodeRecurrenceExcludeInvalid, "excludeDates contiene data non valida: "+configkit.ToString(it))
			}
			s := civilOf(d.In(loc)).String()
			if !seen[s] {
				seen[s] = true
				rl.ExcludeDates = append(rl.ExcludeDates, s)
			}
		}
	}
	return rl, nil
}

// expandDates è expandDates: le date attive della regola, al più 52.
func expandDates(rl rule) []string {
	excluded := map[string]bool{}
	for _, d := range rl.ExcludeDates {
		excluded[d] = true
	}
	var out []string
	cursor, end := rl.StartDate, rl.EndDate
	switch rl.Frequency {
	case "daily":
		for !cursor.after(end) {
			if iso := cursor.String(); !excluded[iso] {
				out = append(out, iso)
			}
			if len(out) >= maxOccurrences {
				break
			}
			cursor = cursor.add(rl.Interval)
		}
	case "weekly":
		active := map[time.Weekday]bool{}
		for _, c := range rl.ByWeekday {
			active[weekdayIndex[c]] = true
		}
		// startOf('week') di dayjs con la locale globale 'it' (caricata da
		// emailService nella 1.x): la settimana parte dal lunedì. Con una
		// startDate di domenica e interval > 1 cambia quali settimane valgono.
		weekStart := cursor.add(-((int(cursor.t().Weekday()) + 6) % 7)) // lunedì
		for !weekStart.after(end) {
			for d := range 7 {
				day := weekStart.add(d)
				if day.before(cursor) {
					continue
				}
				if day.after(end) {
					break
				}
				if !active[day.t().Weekday()] {
					continue
				}
				if iso := day.String(); !excluded[iso] {
					out = append(out, iso)
				}
				if len(out) >= maxOccurrences {
					return out
				}
			}
			weekStart = weekStart.add(7 * rl.Interval)
		}
	}
	return out
}

// expandOccurrences è expandOccurrences: ogni data con l'ora di inizio e di
// fine del modello (ora locale dell'istituto); se il modello passa la
// mezzanotte la fine è il giorno dopo.
func expandOccurrences(rl rule, startRaw, endRaw json.RawMessage, loc *time.Location, now time.Time) ([]lifecycle.Occurrence, error) {
	dates := expandDates(rl)
	t0, ok0 := dayjsParse(startRaw, loc, now)
	t1, ok1 := dayjsParse(endRaw, loc, now)
	if !ok0 || !ok1 {
		return nil, recurrenceError(apierror.CodeRecurrenceTemplateTimeInvalid, "templateStartTime/templateEndTime non validi")
	}
	if !t1.After(t0) {
		return nil, recurrenceError(apierror.CodeRecurrenceTemplateTimeInvalid, "templateEndTime deve essere posteriore a templateStartTime")
	}
	l0, l1 := t0.In(loc), t1.In(loc)
	crosses := t1.After(endOfDay(t0, loc))
	out := make([]lifecycle.Occurrence, 0, len(dates))
	for _, iso := range dates {
		d, _ := time.Parse("2006-01-02", iso)
		c := civilOf(d)
		endDay := c
		if crosses {
			endDay = c.add(1)
		}
		out = append(out, lifecycle.Occurrence{
			Start: time.Date(c.y, time.Month(c.m), c.d, l0.Hour(), l0.Minute(), 0, 0, loc),
			End:   time.Date(endDay.y, time.Month(endDay.m), endDay.d, l1.Hour(), l1.Minute(), 0, 0, loc),
		})
	}
	return out, nil
}

// ---------------------------------------------------------------------------
// dayjs
// ---------------------------------------------------------------------------

// dayjsRE è REGEX_PARSE di dayjs: le stringhe senza "Z" finale che la
// rispettano sono ore locali.
var dayjsRE = regexp.MustCompile(`^(\d{4})[-/]?(\d{1,2})?[-/]?(\d{0,2})[Tt\s]*(\d{1,2})?:?(\d{1,2})?:?(\d{1,2})?[.:]?(\d+)?$`)

// dayjsParse è dayjs(x) seguito da isValid(): stringhe (ora locale nel fuso
// dell'istituto, o con fuso esplicito), numeri (millisecondi), undefined
// (adesso). null, oggetti e stringhe non interpretabili non sono validi.
// Differenza: le stringhe che dayjs passa a Date.parse sono accettate solo
// in forma ISO 8601.
func dayjsParse(raw json.RawMessage, loc *time.Location, now time.Time) (time.Time, bool) {
	switch configkit.KindOf(raw) {
	case configkit.KindAbsent:
		return now, true
	case configkit.KindNumber:
		f, _ := configkit.NumberOf(raw)
		if math.IsNaN(f) || math.Abs(f) > 8.64e15 {
			return time.Time{}, false
		}
		return time.UnixMilli(int64(f)), true
	case configkit.KindBool:
		b, _ := configkit.BoolOf(raw)
		if b {
			return time.UnixMilli(1), true
		}
		return time.UnixMilli(0), true
	case configkit.KindString:
		s, _ := configkit.StringOf(raw)
		if !strings.HasSuffix(strings.ToLower(s), "z") {
			if m := dayjsRE.FindStringSubmatch(s); m != nil {
				atoi := func(x string) int { n, _ := strconv.Atoi(x); return n }
				month := 0
				if m[2] != "" {
					month = atoi(m[2]) - 1
				}
				day := 1
				if m[3] != "" {
					day = atoi(m[3])
				}
				ms := m[7]
				if len(ms) > 3 {
					ms = ms[:3]
				}
				return time.Date(atoi(m[1]), time.Month(month+1), day, atoi(m[4]), atoi(m[5]), atoi(m[6]),
					atoi(ms)*int(time.Millisecond), loc), true
			}
		}
		return parseISO(s, loc)
	}
	return time.Time{}, false
}

// endOfDay è endOf('day') nel fuso: 23:59:59.999 locali.
func endOfDay(t time.Time, loc *time.Location) time.Time {
	l := t.In(loc)
	return time.Date(l.Year(), l.Month(), l.Day(), 23, 59, 59, int(999*time.Millisecond), loc)
}

// dayjsDiffDays è a.diff(b, 'day'): differenza in giorni con la correzione
// del cambio d'ora, troncata verso lo zero.
func dayjsDiffDays(a, b time.Time, loc *time.Location) int {
	_, offA := a.In(loc).Zone()
	_, offB := b.In(loc).Zone()
	ms := float64(a.Sub(b).Milliseconds()) - float64((offB-offA)*1000)
	return int(ms / 86_400_000)
}

// ---------------------------------------------------------------------------
// GET / DELETE /api/bookings/recurrences/{id}
// ---------------------------------------------------------------------------

// seriesID legge l'id come Number(): non intero → 400 "ID non valido";
// fuori da INTEGER → nessuna serie.
func seriesID(r *http.Request) (int32, error) {
	f, ok := configkit.ParseJSNumber(r.PathValue("id"))
	if !ok || !configkit.IsIntegerNumber(f) {
		return 0, apierror.HTTP(http.StatusBadRequest, "ID non valido")
	}
	if f <= 0 || f > math.MaxInt32 {
		return 0, nil
	}
	return int32(f), nil
}

// loadSeries legge la serie e controlla series:view/cancel (proprietario o
// admin).
func loadSeries(r *http.Request, q *tenantdb.Queries) (*tenantdb.BookingRecurrence, error) {
	id, err := seriesID(r)
	if err != nil {
		return nil, err
	}
	notFound := apierror.HTTP(http.StatusNotFound, "Serie non trovata")
	if id == 0 {
		return nil, notFound
	}
	s, err := q.BxSeriesByID(r.Context(), id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, notFound
	}
	if err != nil {
		return nil, err
	}
	user := configkit.Identity(r)
	if !access.Can(user, access.BookingsManage) && user.ID != int64(s.UserId) {
		return nil, apierror.HTTP(http.StatusForbidden, "Non autorizzato")
	}
	return &s, nil
}

// getSeries è GET /api/bookings/recurrences/{id}: la serie con room e le
// occorrenze (id, orari, stato, cancelledAt).
func (h *handlers) getSeries(w http.ResponseWriter, r *http.Request) error {
	q, err := configkit.Queries(r)
	if err != nil {
		return err
	}
	s, err := loadSeries(r, q)
	if err != nil {
		return err
	}
	ctx := r.Context()
	rooms, buildings, err := loadRooms(ctx, q, []int32{s.RoomId})
	if err != nil {
		return err
	}
	sid := s.ID
	occ, err := q.BxSeriesOccurrences(ctx, &sid)
	if err != nil {
		return err
	}
	out := seriesJSON{
		ID: s.ID, UserID: s.UserId, RoomID: s.RoomId, Frequency: s.Frequency, Interval: s.Interval,
		ByWeekday: rawJSON(s.ByWeekday), StartDate: jsonx.NewDate(s.StartDate), EndDate: jsonx.NewDate(s.EndDate),
		ExcludeDates: rawJSON(s.ExcludeDates), CreatedAt: jsonx.NewTime(s.CreatedAt), UpdatedAt: jsonx.NewTime(s.UpdatedAt),
		Occurrences: make([]occurrenceJSON, len(occ)),
	}
	if rm, ok := rooms[s.RoomId]; ok {
		out.Room = newRoom(&rm, buildingOf(buildings, rm.BuildingId))
	}
	for i, o := range occ {
		out.Occurrences[i] = occurrenceJSON{
			ID: o.ID, StartTime: jsonx.NewTime(o.StartTime), EndTime: jsonx.NewTime(o.EndTime),
			Status: o.Status, CancelledAt: jsonx.TimePtr(o.CancelledAt),
		}
	}
	return configkit.WriteJSON(w, http.StatusOK, out)
}

// deleteSeries è DELETE /api/bookings/recurrences/{id}: annulla le
// occorrenze future ed elimina la serie.
func (h *handlers) deleteSeries(w http.ResponseWriter, r *http.Request) error {
	if _, err := configkit.ReadBody(w, r); err != nil {
		return err
	}
	db, err := tenantConn(r)
	if err != nil {
		return err
	}
	s, err := loadSeries(r, tenantdb.New(db))
	if err != nil {
		return err
	}
	n, err := h.life.CancelSeries(r.Context(), db, s.ID)
	if err != nil {
		return lifecycleError(err)
	}
	return configkit.WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "cancelledCount": n})
}
