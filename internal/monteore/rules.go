package monteore

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// Regole pure del piano (monteOrePlanRules.js, monteOreDailyValidator.js e
// la parte senza I/O di monteOreWorkflowService.js): nessun accesso al
// database, così si provano da sole e servono sia al Service sia alle rotte.

var hhmmRe = regexp.MustCompile(`^([01]\d|2[0-3]):[0-5]\d$`)

// minuteOf è minuteOf della 1.x: "HH:MM" valido → minuti dalla mezzanotte.
func minuteOf(v any) (int, error) {
	s, ok := v.(string)
	if !ok || !hhmmRe.MatchString(s) {
		return 0, fail("Orario non valido")
	}
	return (int(s[0]-'0')*10+int(s[1]-'0'))*60 + int(s[3]-'0')*10 + int(s[4]-'0'), nil
}

// ActiveMinutes è activeMinutes: minuti degli slot attivi e non bloccati.
func ActiveMinutes(slots []*Slot) (int, error) {
	total := 0
	for _, s := range slots {
		if !s.IsActive || s.IsLocked {
			continue
		}
		e, err := minuteOf(s.EndTime)
		if err != nil {
			return 0, err
		}
		b, err := minuteOf(s.StartTime)
		if err != nil {
			return 0, err
		}
		total += e - b
	}
	return total, nil
}

// ---------------------------------------------------------------------------
// Soglia del contratto
// ---------------------------------------------------------------------------

// Modalità della soglia.
const (
	ModeMinimum = "minimum"
	ModeExact   = "exact"
	ModeMaximum = "maximum"
)

// modeOther è una modalità non stringa ma vera in uno snapshot anomalo: non
// attiva nessun controllo, come nella 1.x.
const modeOther = "\x00"

// Rule è la soglia applicabile a un docente (resolveAnnualThreshold) o la
// sua copia salvata nel piano (contractSnapshot).
type Rule struct {
	// Mode è minimum, exact, maximum o "" (assente).
	Mode                string
	MinHours            float64
	BypassDayConstraint bool
	ContractType        *string
	ContractTypeLabel   *string
	Reason              *string
	Source              string

	// minHoursValue è il valore JSON di minHours (per i messaggi e i params);
	// raw è lo snapshot letto dal database, riscritto tale e quale.
	minHoursValue any
	raw           any
}

func (r Rule) minHoursJS() any {
	if r.raw != nil {
		return r.minHoursValue
	}
	return r.MinHours
}

// minHoursText è `${rule.minHours}`.
func (r Rule) minHoursText() string {
	v := r.minHoursJS()
	if v == undefinedValue {
		return "undefined"
	}
	return jsString(v)
}

// undefinedValue segna una chiave assente nello snapshot.
var undefinedValue = &struct{ x int }{}

// MarshalJSON scrive la regola come JSON.stringify(rule).
func (r Rule) MarshalJSON() ([]byte, error) {
	if r.raw != nil {
		return []byte(StringifyJS(r.raw)), nil
	}
	o := NewObject(
		"mode", r.Mode, "minHours", r.MinHours, "bypassDayConstraint", r.BypassDayConstraint,
		"contractType", strValue(r.ContractType), "contractTypeLabel", strValue(r.ContractTypeLabel),
		"reason", strValue(r.Reason), "source", r.Source,
	)
	return o.MarshalJSON()
}

// ruleFromSnapshot legge contractSnapshot con le semantiche JavaScript.
// false se la colonna è null (o non è un valore vero).
func ruleFromSnapshot(raw []byte) (Rule, bool) {
	if len(raw) == 0 {
		return Rule{}, false
	}
	v, err := ParseJS(raw)
	if err != nil || !truthy(v) {
		return Rule{}, false
	}
	r := Rule{raw: v}
	o, _ := v.(*Object)
	if m, ok := o.Get("mode"); ok {
		if s, isStr := m.(string); isStr {
			r.Mode = s
		} else if truthy(m) {
			r.Mode = modeOther
		}
	}
	if mh, ok := o.Get("minHours"); ok {
		r.minHoursValue = mh
		r.MinHours = jsToNumber(mh)
	} else {
		r.minHoursValue = undefinedValue
		r.MinHours = math.NaN()
	}
	b, _ := o.Get("bypassDayConstraint")
	r.BypassDayConstraint = truthy(b)
	if s, ok := field(v, "source").(string); ok {
		r.Source = s
	}
	return r, true
}

// checkHours è checkHours della 1.x.
func checkHours(totalMinutes int, rule Rule) error {
	required := jsRound(rule.MinHours * 60)
	total := float64(totalMinutes)
	hours := rule.minHoursJS()
	if hours == undefinedValue {
		hours = nil
	}
	if totalMinutes <= 0 && rule.Mode == ModeMaximum {
		return failCode("Seleziona almeno una data di didattica", CodeEmptyPlan)
	}
	if rule.Mode == ModeMaximum && total > required {
		e := failCode(fmt.Sprintf("Il contratto consente al massimo %s ore annuali", rule.minHoursText()), CodeHoursAboveLimit)
		e.Params = NewObject("hours", hours)
		return e
	}
	if rule.Mode == ModeExact && total != required {
		current := jsToFixed(total/60, 2)
		e := failCode(fmt.Sprintf("Il piano deve contenere esattamente %s ore annuali (attuali: %s)", rule.minHoursText(), current), CodeHoursNotMatchingContract)
		e.Params = NewObject("hours", hours, "current", jsNumber(current))
		return e
	}
	if (rule.Mode == "" || rule.Mode == ModeMinimum) && total < required {
		suffix := ""
		if rule.Source == SourceUserOverride {
			suffix = ": soglia personalizzata"
		}
		e := failCode(fmt.Sprintf("Il piano deve contenere almeno %s ore annuali%s", rule.minHoursText(), suffix), CodeHoursBelowThreshold)
		e.Params = NewObject("hours", hours)
		return e
	}
	return nil
}

// ---------------------------------------------------------------------------
// Vincoli giornalieri Z2/Z3 (monteOreDailyValidator.js)
// ---------------------------------------------------------------------------

// DailyLimits sono le soglie dei vincoli giornalieri (nil = vincolo spento).
type DailyLimits struct {
	MaxHoursPerDay       *float64
	DailyBreakAfterHours *float64
	DailyBreakMinutes    *float64
}

func limitsOf(s *Settings) DailyLimits {
	if s == nil {
		return DailyLimits{}
	}
	l := DailyLimits{MaxHoursPerDay: s.MaxHoursPerDay, DailyBreakAfterHours: s.DailyBreakAfterHours}
	if s.DailyBreakMinutes != nil {
		l.DailyBreakMinutes = ptr(float64(*s.DailyBreakMinutes))
	}
	return l
}

// DailyItem è una fascia (pattern o slot) di un giorno della settimana.
type DailyItem struct {
	DayOfWeek int
	StartTime string
	EndTime   string
}

// Violation è una violazione dei vincoli giornalieri.
type Violation struct {
	Code             string
	DayOfWeek        int
	TotalHours       float64 // DAILY_HOURS_EXCEEDED
	Limit            float64 // DAILY_HOURS_EXCEEDED
	ConsecutiveHours float64 // BREAK_REQUIRED
	Threshold        float64 // BREAK_REQUIRED
	BreakNeeded      float64 // BREAK_REQUIRED
}

// MarshalJSON scrive la violazione con le chiavi della 1.x.
func (v Violation) MarshalJSON() ([]byte, error) {
	if v.Code == CodeDailyHoursExceeded {
		return NewObject("code", v.Code, "dayOfWeek", float64(v.DayOfWeek), "totalHours", v.TotalHours, "limit", v.Limit).MarshalJSON()
	}
	return NewObject("code", v.Code, "dayOfWeek", float64(v.DayOfWeek), "consecutiveHours", v.ConsecutiveHours,
		"threshold", v.Threshold, "breakNeeded", v.BreakNeeded).MarshalJSON()
}

// tolerantMinutes è minutesOf del validatore giornaliero: "HH:MM[:SS]",
// tollerante (parti non numeriche → 0).
func tolerantMinutes(s string) float64 {
	parts := strings.Split(s, ":")
	num := func(i int) float64 {
		if i >= len(parts) {
			return 0
		}
		n := jsNumber(parts[i])
		if math.IsNaN(n) {
			return 0
		}
		return n
	}
	return num(0)*60 + num(1)
}

func round1(n float64) float64 { return jsRound(n*10) / 10 }

// ValidateDailyConstraints è validateDailyConstraints: Z2 (ore massime nello
// stesso giorno della settimana) e Z3 (pausa dopo un blocco consecutivo).
func ValidateDailyConstraints(items []DailyItem, l DailyLimits) []Violation {
	var out []Violation
	if len(items) == 0 {
		return out
	}
	z2 := l.MaxHoursPerDay != nil
	z3 := l.DailyBreakAfterHours != nil && l.DailyBreakMinutes != nil
	if !z2 && !z3 {
		return out
	}
	var order []int
	byDay := map[int][]DailyItem{}
	for _, it := range items {
		if _, ok := byDay[it.DayOfWeek]; !ok {
			order = append(order, it.DayOfWeek)
		}
		byDay[it.DayOfWeek] = append(byDay[it.DayOfWeek], it)
	}
	for _, dow := range order {
		list := byDay[dow]
		if z2 {
			total := 0.0
			for _, it := range list {
				total += math.Max(0, (tolerantMinutes(it.EndTime)-tolerantMinutes(it.StartTime))/60)
			}
			if total > *l.MaxHoursPerDay+1e-6 {
				out = append(out, Violation{Code: CodeDailyHoursExceeded, DayOfWeek: dow, TotalHours: round1(total), Limit: *l.MaxHoursPerDay})
			}
		}
		if z3 {
			after, brk := *l.DailyBreakAfterHours, *l.DailyBreakMinutes
			sorted := append([]DailyItem(nil), list...)
			sort.SliceStable(sorted, func(i, j int) bool {
				return tolerantMinutes(sorted[i].StartTime) < tolerantMinutes(sorted[j].StartTime)
			})
			flush := func(start, end float64) {
				h := (end - start) / 60
				if h > after+1e-6 {
					out = append(out, Violation{Code: CodeBreakRequired, DayOfWeek: dow, ConsecutiveHours: round1(h), Threshold: after, BreakNeeded: brk})
				}
			}
			bs, be := tolerantMinutes(sorted[0].StartTime), tolerantMinutes(sorted[0].EndTime)
			for _, it := range sorted[1:] {
				st := tolerantMinutes(it.StartTime)
				if st-be >= brk {
					flush(bs, be)
					bs, be = st, tolerantMinutes(it.EndTime)
				} else {
					be = math.Max(be, tolerantMinutes(it.EndTime))
				}
			}
			flush(bs, be)
		}
	}
	return out
}

var dayLabels = [...]string{"Domenica", "Lunedì", "Martedì", "Mercoledì", "Giovedì", "Venerdì", "Sabato"}

// FormatDailyViolation è formatDailyViolationMessage.
func FormatDailyViolation(v Violation, total int) string {
	name := fmt.Sprintf("Giorno %d", v.DayOfWeek)
	if v.DayOfWeek >= 0 && v.DayOfWeek < len(dayLabels) {
		name = dayLabels[v.DayOfWeek]
	}
	suffix := ""
	if total > 1 {
		suffix = fmt.Sprintf(" (e altre %d violazioni)", total-1)
	}
	switch v.Code {
	case CodeDailyHoursExceeded:
		return fmt.Sprintf("%s: %sh totali superano il massimo di %sh giornaliere%s", name, jsNumString(v.TotalHours), jsNumString(v.Limit), suffix)
	case CodeBreakRequired:
		return fmt.Sprintf("%s: %sh consecutive richiedono una pausa di almeno %s minuti dopo %sh%s", name,
			jsNumString(v.ConsecutiveHours), jsNumString(v.BreakNeeded), jsNumString(v.Threshold), suffix)
	}
	return "Violazione vincolo giornaliero" + suffix
}

// ---------------------------------------------------------------------------
// Validazione del piano
// ---------------------------------------------------------------------------

// validateCalendarRaw è validateCalendar della 1.x su valori ancora da
// tipizzare (data e orari arrivano anche dal corpo della richiesta).
func validateCalendarRaw(date, start, end any, locked bool, plan *Plan) error {
	if !validISODate(date) {
		return fail("Data non valida")
	}
	e, err := minuteOf(end)
	if err != nil {
		return err
	}
	b, err := minuteOf(start)
	if err != nil {
		return err
	}
	if e <= b {
		return fail("La fine deve essere successiva all’inizio")
	}
	d := date.(string)
	if d < plan.ValidFrom() || d > plan.ValidTo() {
		return failCode("Data fuori dalla validità del piano", CodeDateOutsidePlan)
	}
	if weekdayOf(d) == 0 {
		return fail("La domenica non è un giorno di didattica")
	}
	if s := plan.Settings; s != nil && (d < s.LessonsStartDate || d > s.LessonsEndDate) {
		return failCode("Data fuori dal calendario didattico", CodeDateOutsideCalendar)
	}
	if locked || suspensionCovering(d, plan.Suspensions) != nil {
		return failCode("Didattica sospesa il "+d, CodeSlotLocked)
	}
	return nil
}

func validateCalendar(s *Slot, plan *Plan) error {
	return validateCalendarRaw(s.Date, s.StartTime, s.EndTime, s.IsLocked, plan)
}

// planCheck sono le opzioni di validatePlan.
type planCheck struct {
	// noSnapshot: rileggi sempre la soglia (snapshot = false nella 1.x).
	noSnapshot   bool
	requireRooms bool
}

// ThresholdFunc risolve la soglia corrente del docente del piano.
type ThresholdFunc func() (Rule, error)

// validatePlan è validatePlan della 1.x. Restituisce la soglia applicata e i
// minuti attivi.
func validatePlan(plan *Plan, slots []*Slot, opt planCheck, threshold ThresholdFunc) (Rule, int, error) {
	var rule Rule
	snap, ok := Rule{}, false
	if !opt.noSnapshot && !plan.Proposal.RequiresRevalidation {
		snap, ok = ruleFromSnapshot(plan.Proposal.ContractSnapshot)
	}
	if ok {
		rule = snap
	} else {
		r, err := threshold()
		if err != nil {
			return Rule{}, 0, err
		}
		rule = r
	}
	total, err := ActiveMinutes(slots)
	if err != nil {
		return Rule{}, 0, err
	}
	if plan.Settings != nil {
		if !rule.BypassDayConstraint {
			days := map[int32]bool{}
			for _, s := range plan.Schedules {
				days[s.DayOfWeek] = true
			}
			if len(days) < 2 || len(days) > 4 {
				return Rule{}, 0, failCode("Il piano richiede da 2 a 4 giorni settimanali", CodeWorkingDaysOutOfRange)
			}
		}
		if err := checkHours(total, rule); err != nil {
			return Rule{}, 0, err
		}
	}
	var active []*Slot
	for _, s := range slots {
		if s.IsActive {
			active = append(active, s)
		}
	}
	for _, s := range active {
		if err := validateCalendar(s, plan); err != nil {
			return Rule{}, 0, err
		}
		if opt.requireRooms && (s.RoomID == nil || *s.RoomID == 0) {
			return Rule{}, 0, failCode("Assegna l’aula definitiva per il "+s.Date, CodeMissingRoom)
		}
	}
	var dates []string
	byDate := map[string][]*Slot{}
	for _, s := range active {
		entries := byDate[s.Date]
		for _, o := range entries {
			if o.StartTime < s.EndTime && o.EndTime > s.StartTime {
				return Rule{}, 0, failCode("Fasce sovrapposte il "+s.Date, CodeBookingConflict)
			}
		}
		if _, seen := byDate[s.Date]; !seen {
			dates = append(dates, s.Date)
		}
		byDate[s.Date] = append(entries, s)
	}
	limits := limitsOf(plan.Settings)
	for _, d := range dates {
		items := make([]DailyItem, len(byDate[d]))
		for i, s := range byDate[d] {
			items[i] = DailyItem{DayOfWeek: s.DayOfWeek, StartTime: s.StartTime, EndTime: s.EndTime}
		}
		if v := ValidateDailyConstraints(items, limits); len(v) > 0 {
			return Rule{}, 0, failCode("Il piano non rispetta i vincoli giornalieri", v[0].Code)
		}
	}
	return rule, total, nil
}

// assertSubmittable è assertSubmittable: pattern presente, vincoli
// giornalieri, griglia allineata al pattern e piano valido. Per i piani
// senza calendario restituisce validated = false.
func assertSubmittable(plan *Plan, threshold ThresholdFunc) (rule Rule, total int, validated bool, err error) {
	if len(plan.Schedules) == 0 {
		return Rule{}, 0, false, failCode("Imposta il pattern settimanale prima di inviare", CodeEmptyPattern)
	}
	if plan.Settings == nil {
		return Rule{}, 0, false, nil
	}
	items := make([]DailyItem, len(plan.Schedules))
	for i, s := range plan.Schedules {
		items[i] = DailyItem{DayOfWeek: int(s.DayOfWeek), StartTime: s.StartTime, EndTime: s.EndTime}
	}
	if v := ValidateDailyConstraints(items, limitsOf(plan.Settings)); len(v) > 0 {
		e := failCode(FormatDailyViolation(v[0], len(v)), v[0].Code)
		e.Violations = v
		return Rule{}, 0, false, e
	}
	for _, sl := range plan.Slots {
		if !sl.IsActive {
			continue
		}
		sc := plan.schedule(sl.ScheduleId)
		if sc == nil || sc.DayOfWeek != sl.DayOfWeek || sc.StartTime != sl.StartTime || sc.EndTime != sl.EndTime {
			return Rule{}, 0, false, failCode("Rigenera la griglia dopo aver modificato il pattern", CodeStaleGrid)
		}
	}
	rule, total, err = validatePlan(plan, plan.ResolveSlots(plan.Slots), planCheck{noSnapshot: true}, threshold)
	return rule, total, err == nil, err
}

// ---------------------------------------------------------------------------
// Workflow calcolato dal server (describePlan)
// ---------------------------------------------------------------------------

// Blocker è un motivo per cui il piano non si può inviare.
type Blocker struct {
	Code       string
	Message    string
	Violations []Violation
}

// MarshalJSON: { code, message, violations? }.
func (b Blocker) MarshalJSON() ([]byte, error) {
	type out struct {
		Code       string      `json:"code"`
		Message    string      `json:"message"`
		Violations []Violation `json:"violations,omitempty"`
	}
	return json.Marshal(out{b.Code, b.Message, b.Violations})
}

// TeacherActions sono le azioni del docente.
type TeacherActions struct {
	EditPattern      bool `json:"editPattern"`
	SelectDates      bool `json:"selectDates"`
	Submit           bool `json:"submit"`
	RequestAmendment bool `json:"requestAmendment"`
	ViewAmendments   bool `json:"viewAmendments"`
}

// AdminActions sono le azioni del coordinatore.
type AdminActions struct {
	Approve          bool `json:"approve"`
	Reject           bool `json:"reject"`
	RevertToDraft    bool `json:"revertToDraft"`
	Unlock           bool `json:"unlock"`
	EditSchedules    bool `json:"editSchedules"`
	ReviewAmendments bool `json:"reviewAmendments"`
	Revalidate       bool `json:"revalidate"`
}

// Workflow è la risposta "pronto? cosa blocca? cosa si può fare?".
type Workflow struct {
	Status   string    `json:"status"`
	Ready    bool      `json:"ready"`
	Blockers []Blocker `json:"blockers"`
	Actions  struct {
		Teacher TeacherActions `json:"teacher"`
		Admin   AdminActions   `json:"admin"`
	} `json:"actions"`
}

// describePlan è describePlan: gli errori senza codice (utente inesistente,
// guasti) non sono blocker e si propagano.
func describePlan(plan *Plan, windowOpen bool, threshold ThresholdFunc) (Workflow, error) {
	status := string(plan.Proposal.Status)
	editable := IsTeacherEditable(status)
	blockers := []Blocker{}
	if editable {
		if !windowOpen {
			blockers = append(blockers, Blocker{Code: CodeOutsideSubmissionWindow, Message: "Sei fuori dalla finestra di inserimento del monte ore"})
		}
		if _, _, _, err := assertSubmittable(plan, threshold); err != nil {
			e, ok := AsError(err)
			if !ok || e.Code == "" {
				return Workflow{}, err
			}
			blockers = append(blockers, Blocker{Code: e.Code, Message: e.Message, Violations: e.Violations})
		}
	}
	w := Workflow{Status: status, Ready: editable && len(blockers) == 0, Blockers: blockers}
	reval := plan.Proposal.RequiresRevalidation
	w.Actions.Teacher = TeacherActions{
		EditPattern: editable, SelectDates: editable, Submit: editable && len(blockers) == 0,
		RequestAmendment: IsAmendable(status) && !reval, ViewAmendments: IsAmendable(status),
	}
	w.Actions.Admin = AdminActions{
		Approve: IsApprovable(status), Reject: status == StatusSubmitted, RevertToDraft: IsRevertible(status),
		Unlock: status == StatusGenerated, EditSchedules: status != StatusGenerated,
		ReviewAmendments: IsAmendable(status), Revalidate: status == StatusGenerated && reval,
	}
	return w, nil
}

// ---------------------------------------------------------------------------
// Variazioni (applyOperations)
// ---------------------------------------------------------------------------

// Tipi di variazione.
const (
	KindToggleOff  = "toggle_off"
	KindToggleOn   = "toggle_on"
	KindChangeTime = "change_time"
	KindAddNewDay  = "add_new_day"
	KindChangeRoom = "change_room"
	KindMoveTo     = "move_to"
)

// idSet è un Set di id di slot (SameValueZero sui numeri).
type idSet map[int64]bool

// hasValue è set.has(v) per un valore JSON qualunque.
func (s idSet) hasValue(v any) bool {
	f, ok := v.(float64)
	if !ok || f != math.Trunc(f) || math.Abs(f) > 1<<53 {
		return false
	}
	return s[int64(f)]
}

// applyOperations è applyOperations: applica le variazioni a copie degli
// slot e restituisce gli slot risultanti e gli id toccati.
func applyOperations(plan *Plan, original []*Slot, operations any, checkPast bool, it InstTime) ([]*Slot, idSet, error) {
	ops, isArr := operations.([]any)
	if !isArr || len(ops) == 0 || len(ops) > 100 {
		return nil, nil, fail("Inserisci da 1 a 100 modifiche")
	}
	slots := make([]*Slot, len(original))
	for i, s := range original {
		slots[i] = s.clone()
	}
	changed := idSet{}
	now := it.now()
	past := func(s *Slot) bool {
		return !it.AtLocal(s.Date, s.StartTime).After(now)
	}
	find := func(v any) *Slot {
		f, ok := v.(float64)
		if !ok {
			return nil
		}
		for _, s := range slots {
			if float64(s.ID) == f {
				return s
			}
		}
		return nil
	}
	for index, raw := range ops {
		op, isObj := raw.(*Object)
		kind, kindOK := field(raw, "kind").(string)
		payload, hasPayload := op.Get("payload")
		_, payloadObj := payload.(*Object)
		if !isObj || !kindOK || (hasPayload && payload != nil && !payloadObj) {
			return nil, nil, fail("Operazione non valida")
		}
		if kind == KindAddNewDay {
			date, start, end := field(payload, "date"), field(payload, "startTime"), field(payload, "endTime")
			if err := validateCalendarRaw(date, start, end, false, plan); err != nil {
				return nil, nil, err
			}
			s := &Slot{
				ID: -int64(index + 1), IsActive: true, Date: date.(string),
				StartTime: start.(string), EndTime: end.(string), DayOfWeek: weekdayOf(date.(string)),
				BookingType: "lezione",
			}
			if checkPast && past(s) {
				return nil, nil, failCode("Non puoi modificare date già trascorse", CodePastSlot)
			}
			if rm := field(payload, "roomId"); truthy(rm) {
				if !isInteger(rm) {
					return nil, nil, fail("Aula non valida")
				}
				s.RoomID = ptr(int64(rm.(float64)))
			}
			if bt := field(payload, "bookingType"); truthy(bt) {
				s.BookingType = bt
			}
			if p := field(payload, "purpose"); truthy(p) {
				s.Purpose = p
			}
			slots = append(slots, s)
			changed[s.ID] = true
			continue
		}
		slotID, _ := op.Get("slotId")
		if !isInteger(slotID) || slotID.(float64) <= 0 {
			return nil, nil, fail("Occorrenza non valida")
		}
		slot := find(slotID)
		if slot == nil {
			return nil, nil, failCode("Occorrenza non appartenente alla proposta", CodeNotFound)
		}
		if err := validateCalendar(slot, plan); err != nil {
			return nil, nil, err
		}
		if checkPast && past(slot) {
			return nil, nil, failCode("Non puoi modificare date già trascorse", CodePastSlot)
		}
		switch kind {
		case KindToggleOff:
			slot.IsActive = false
		case KindToggleOn:
			slot.IsActive = true
		case KindChangeTime:
			start, end := any(slot.StartTime), any(slot.EndTime)
			if v := field(payload, "startTime"); v != nil {
				start = v
			}
			if v := field(payload, "endTime"); v != nil {
				end = v
			}
			// La 1.x assegna e poi rivalida: un valore non valido fa fallire
			// tutto, quindi basta validare prima di assegnare.
			if err := validateCalendarRaw(slot.Date, start, end, slot.IsLocked, plan); err != nil {
				return nil, nil, err
			}
			slot.StartTime, slot.EndTime = start.(string), end.(string)
		case KindChangeRoom:
			rm := field(payload, "roomId")
			if !isInteger(rm) || rm.(float64) <= 0 {
				return nil, nil, fail("Aula non valida")
			}
			slot.RoomID = ptr(int64(rm.(float64)))
		case KindMoveTo:
			target := find(field(payload, "targetSlotId"))
			if !slot.IsActive || target == nil || target.IsActive {
				return nil, nil, fail("Scegli una destinazione libera")
			}
			if err := validateCalendar(target, plan); err != nil {
				return nil, nil, err
			}
			if checkPast && past(target) {
				return nil, nil, failCode("Destinazione già trascorsa", CodePastSlot)
			}
			slot.IsActive = false
			target.IsActive = true
			changed[target.ID] = true
		default:
			return nil, nil, fail("Tipo di variazione non valido")
		}
		if err := validateCalendar(slot, plan); err != nil {
			return nil, nil, err
		}
		changed[slot.ID] = true
	}
	return slots, changed, nil
}

// amendmentOperations è amendmentOperations: l'array operations o, per le
// richieste storiche, l'unica operazione salvata sulla riga.
func amendmentOperations(a tenantdb.MonteOreAmendment) (any, error) {
	if v, err := ParseJS(a.Operations); err == nil && truthy(v) {
		return v, nil
	}
	payload, err := ParseJS(a.Payload)
	if err != nil {
		payload = nil
	}
	return []any{NewObject("kind", string(a.Kind), "slotId", int32Value(a.SlotId), "payload", payload)}, nil
}

// jsLessString è a < b con a stringa e b valore JSON qualunque.
func jsLessString(a string, b any) bool {
	switch t := b.(type) {
	case string:
		return a < t
	case nil:
		return jsNumber(a) < 0
	case float64:
		return jsNumber(a) < t
	case bool:
		return jsNumber(a) < jsToNumber(t)
	}
	return false
}

// jsGreaterString è a > b.
func jsGreaterString(a string, b any) bool {
	switch t := b.(type) {
	case string:
		return a > t
	case nil:
		return jsNumber(a) > 0
	case float64:
		return jsNumber(a) > t
	case bool:
		return jsNumber(a) > jsToNumber(t)
	}
	return false
}

// pastBooking è la condizione "prenotazione svolta o trascorsa" del
// generatore: check-in fatto o inizio nel passato.
func pastBooking(checkedIn *time.Time, start, now time.Time) bool {
	return checkedIn != nil || start.Before(now)
}
