package monteore

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Calendario del Monte Ore: anno accademico (1 novembre – 31 ottobre), tempo
// dell'istituto, settimane didattiche e finestra di compilazione. Porta
// lib/institutionTime.js (la parte usata dal Monte Ore),
// services/monteOreCalendarService.js, academicYearConfig.js e
// academicYearContext.js della 1.x.
//
// Le date senza ora (DATEONLY) sono stringhe "YYYY-MM-DD" come in
// Sequelize: la 1.x le confronta come stringhe e qui si fa lo stesso.

// dateLayout è il formato delle date senza ora.
const dateLayout = "2006-01-02"

// Clock dà l'istante corrente (institutionTime.now della 1.x).
type Clock func() time.Time

// InstTime è il tempo dell'istituto: fuso e orologio.
type InstTime struct {
	Loc *time.Location
	Now Clock
}

func (it InstTime) now() time.Time {
	if it.Now == nil {
		return time.Now()
	}
	return it.Now()
}

func (it InstTime) loc() *time.Location {
	if it.Loc == nil {
		return defaultLoc
	}
	return it.Loc
}

// TodayISO è institutionTime.todayIso(at): la data dell'istituto di un istante.
func (it InstTime) TodayISO(at time.Time) string { return at.In(it.loc()).Format(dateLayout) }

// AcademicYearOf è institutionTime.academicYearOf(at): da novembre l'anno
// accademico è anno/anno+1, prima anno-1/anno, nel fuso dell'istituto.
func (it InstTime) AcademicYearOf(at time.Time) string {
	l := at.In(it.loc())
	y := l.Year()
	if l.Month() >= time.November {
		return fmt.Sprintf("%d/%d", y, y+1)
	}
	return fmt.Sprintf("%d/%d", y-1, y)
}

// AtLocal è institutionTime.atLocal(date, hhmm): ora locale dell'istituto →
// istante, con l'algoritmo di dayjs.tz (fixOffset). Un'ora saltata
// all'inizio dell'ora legale slitta in avanti (02:30 → 03:30); per un'ora
// ripetuta al ritorno dell'ora solare dayjs sceglie in base allo scarto in
// vigore *adesso*: la 1.x usa l'orologio di sistema, qui l'orologio
// dell'istituto (differenza voluta: niente dipendenza dall'ora reale).
func (it InstTime) AtLocal(date, hhmm string) time.Time {
	local, err := time.Parse("2006-01-02 15:04", date[:min(10, len(date))]+" "+hhmm)
	if err != nil {
		return time.Time{}
	}
	loc := it.loc()
	offset := func(t time.Time) time.Duration {
		_, off := t.In(loc).Zone()
		return time.Duration(off) * time.Second
	}
	o0 := offset(it.now())
	guess := local.Add(-o0)
	o2 := offset(guess)
	if o0 == o2 {
		return guess
	}
	guess = guess.Add(-(o2 - o0))
	o3 := offset(guess)
	if o2 == o3 {
		return guess
	}
	return local.Add(-min(o2, o3))
}

// CurrentAcademicYear è calendarService.currentAcademicYear.
func (it InstTime) CurrentAcademicYear(at time.Time) string { return it.AcademicYearOf(at) }

// NextAcademicYear è calendarService.nextAcademicYear: l'anno che inizia al
// prossimo 1° novembre.
func (it InstTime) NextAcademicYear(at time.Time) string {
	a, _ := strconv.Atoi(strings.SplitN(it.CurrentAcademicYear(at), "/", 2)[0])
	return fmt.Sprintf("%d/%d", a+1, a+2)
}

// AcademicYearPhase è calendarService.academicYearPhase: "past", "current",
// "next" o "future" rispetto all'anno di riferimento.
func AcademicYearPhase(academicYear, referenceYear string) string {
	diff := jsNumber(jsPrefix(academicYear, 4)) - jsNumber(jsPrefix(referenceYear, 4))
	switch {
	case diff < 0:
		return "past"
	case diff == 0:
		return "current"
	case diff == 1:
		return "next"
	}
	return "future"
}

// PhaseLabelIT sono le etichette italiane delle fasi.
var PhaseLabelIT = map[string]string{"past": "passato", "current": "in corso", "next": "prossimo", "future": "futuro"}

func jsPrefix(s string, n int) string { return jsSlice(s, n) }

// ReferenceAcademicYear è calendarService.referenceAcademicYear: l'anno
// attivato dall'admin, altrimenti quello del calendario.
func (it InstTime) ReferenceAcademicYear(active *Settings, at time.Time) string {
	if active != nil {
		return active.AcademicYear
	}
	return it.CurrentAcademicYear(at)
}

// IsSubmissionWindowOpen è calendarService.isSubmissionWindowOpen.
func (it InstTime) IsSubmissionWindowOpen(s *Settings, at time.Time) bool {
	if s == nil || (s.Status != "" && s.Status != YearPublished) {
		return false
	}
	if s.SubmissionWindowStart == "" || s.SubmissionWindowEnd == "" {
		return false
	}
	today := it.TodayISO(at)
	return today >= jsPrefix(s.SubmissionWindowStart, 10) && today <= jsPrefix(s.SubmissionWindowEnd, 10)
}

// ResolveTargetAcademicYear è calendarService.resolveTargetAcademicYearForTeacher:
// l'anno attivato dall'admin, altrimenti il prossimo se la sua finestra è
// aperta, altrimenti quello corrente.
func (it InstTime) ResolveTargetAcademicYear(at time.Time, next, active *Settings) string {
	if active != nil && active.IsActiveForTeachers && (active.Status == "" || active.Status == YearPublished) {
		return active.AcademicYear
	}
	if next != nil && it.IsSubmissionWindowOpen(next, at) {
		return it.NextAcademicYear(at)
	}
	return it.CurrentAcademicYear(at)
}

// Easter è la data della Pasqua (computus di Gauss), calendarService.computeEaster.
type Easter struct {
	Year  int `json:"year"`
	Month int `json:"month"`
	Day   int `json:"day"`
}

// ComputeEaster restituisce la Pasqua dell'anno.
func ComputeEaster(year int) Easter {
	fdiv := func(a, b int) int { return int(math.Floor(float64(a) / float64(b))) }
	mod := func(a, b int) int { return a % b } // % di JavaScript: segno del dividendo
	y := year
	a := mod(y, 19)
	b := fdiv(y, 100)
	c := mod(y, 100)
	d := fdiv(b, 4)
	e := mod(b, 4)
	f := fdiv(b+8, 25)
	g := fdiv(b-f+1, 3)
	h := mod(19*a+b-d-g+15, 30)
	i := fdiv(c, 4)
	k := mod(c, 4)
	l := mod(32+2*e+2*i-h-k, 7)
	m := fdiv(a+11*h+22*l, 451)
	month := fdiv(h+l-7*m+114, 31)
	day := mod(h+l-7*m+114, 31) + 1
	return Easter{Year: y, Month: month, Day: day}
}

// ---------------------------------------------------------------------------
// Date senza ora
// ---------------------------------------------------------------------------

var isoDateRe = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

// parseDay legge una data "YYYY-MM-DD" valida.
func parseDay(s string) (time.Time, bool) {
	t, err := time.Parse(dateLayout, s)
	return t, err == nil
}

// validISODate è il controllo della 1.x su una data in ingresso:
// /^\d{4}-\d{2}-\d{2}$/ più dayjs(v).isValid() e dayjs(v).format() === v.
// dayjs legge gli anni 0000–0099 come 1900–1999, quindi non sono validi.
func validISODate(v any) bool {
	s, ok := v.(string)
	if !ok {
		// String(v) potrebbe passare la regex (un array di un elemento), ma
		// il confronto stretto con format() fallisce comunque.
		return false
	}
	if !isoDateRe.MatchString(s) {
		return false
	}
	t, ok := parseDay(s)
	return ok && t.Year() >= 100
}

// weekdayOf è dayjs(date).day() per una data valida (0 = domenica).
func weekdayOf(date string) int {
	t, ok := parseDay(date)
	if !ok {
		return -1
	}
	return int(t.Weekday())
}

func addDays(date string, n int) string {
	t, _ := parseDay(date)
	return t.AddDate(0, 0, n).Format(dateLayout)
}

// FirstMondayFrom è academicYearConfig.firstMondayFrom.
func FirstMondayFrom(date string) string {
	t, _ := parseDay(date)
	for t.Weekday() != time.Monday {
		t = t.AddDate(0, 0, 1)
	}
	return t.Format(dateLayout)
}

// ---------------------------------------------------------------------------
// Configurazione dell'anno (academicYearConfig.js)
// ---------------------------------------------------------------------------

var yearRe = regexp.MustCompile(`^\d{4}/\d{4}$`)

// ValidateYear è academicYearConfig.validateYear: restituisce il primo anno.
func ValidateYear(year string) (int, error) {
	if !yearRe.MatchString(year) {
		return 0, newError(400, CodeValidationFailed, "Formato non valido (atteso YYYY/YYYY)")
	}
	start, _ := strconv.Atoi(year[:4])
	end, _ := strconv.Atoi(year[5:])
	if start < 1900 || end > 9999 || end != start+1 {
		return 0, newError(400, CodeValidationFailed, "Anno non coerente: il secondo anno deve essere il primo + 1 (dal 1900)")
	}
	return start, nil
}

// YearDefaults sono le impostazioni predefinite di un anno accademico
// (academicYearConfig.defaultSettingsFor).
type YearDefaults struct {
	AcademicYearStart     string   `json:"academicYearStart"`
	AcademicYearEnd       string   `json:"academicYearEnd"`
	LessonsStartDate      string   `json:"lessonsStartDate"`
	LessonsEndDate        string   `json:"lessonsEndDate"`
	SubmissionWindowStart string   `json:"submissionWindowStart"`
	SubmissionWindowEnd   string   `json:"submissionWindowEnd"`
	MinRequiredHours      float64  `json:"minRequiredHours"`
	MaxAmendmentsPerYear  int      `json:"maxAmendmentsPerYear"`
	MaxHoursPerDay        *float64 `json:"maxHoursPerDay"`
	DailyBreakAfterHours  *float64 `json:"dailyBreakAfterHours"`
	DailyBreakMinutes     *int     `json:"dailyBreakMinutes"`
}

// DefaultSettingsFor è academicYearConfig.defaultSettingsFor.
func DefaultSettingsFor(year string) (YearDefaults, error) {
	start, err := ValidateYear(year)
	if err != nil {
		return YearDefaults{}, err
	}
	first := fmt.Sprintf("%04d-11-01", start)
	last := fmt.Sprintf("%04d-10-31", start+1)
	return YearDefaults{
		AcademicYearStart:     first,
		AcademicYearEnd:       last,
		LessonsStartDate:      FirstMondayFrom(first),
		LessonsEndDate:        last,
		SubmissionWindowStart: fmt.Sprintf("%04d-09-01", start),
		SubmissionWindowEnd:   fmt.Sprintf("%04d-10-31", start),
		MinRequiredHours:      DefaultMinHours,
		MaxAmendmentsPerYear:  3,
	}, nil
}

// SettingsInput sono i campi delle impostazioni di un anno da validare
// (academicYearConfig.validateSettings).
type SettingsInput struct {
	AcademicYear          string
	AcademicYearStart     string
	AcademicYearEnd       string
	LessonsStartDate      string
	LessonsEndDate        string
	SubmissionWindowStart string
	SubmissionWindowEnd   string
	MinRequiredHours      float64
}

// ValidateSettings è academicYearConfig.validateSettings.
func ValidateSettings(s SettingsInput) error {
	start, err := ValidateYear(s.AcademicYear)
	if err != nil {
		return err
	}
	fields := []struct{ name, value string }{
		{"academicYearStart", s.AcademicYearStart},
		{"academicYearEnd", s.AcademicYearEnd},
		{"lessonsStartDate", s.LessonsStartDate},
		{"lessonsEndDate", s.LessonsEndDate},
		{"submissionWindowStart", s.SubmissionWindowStart},
		{"submissionWindowEnd", s.SubmissionWindowEnd},
	}
	for _, f := range fields {
		if !validISODate(f.value) {
			return newError(400, CodeValidationFailed, "Data non valida: "+f.name)
		}
	}
	if s.AcademicYearStart != fmt.Sprintf("%04d-11-01", start) || s.AcademicYearEnd != fmt.Sprintf("%04d-10-31", start+1) {
		return newError(400, CodeValidationFailed, "Il calendario deve andare dal 1 novembre al 31 ottobre dell'anno accademico")
	}
	if s.LessonsStartDate < s.AcademicYearStart || s.LessonsEndDate > s.AcademicYearEnd || s.LessonsStartDate > s.LessonsEndDate {
		return newError(400, CodeValidationFailed, "Il periodo delle lezioni deve essere ordinato e compreso nell'anno accademico")
	}
	if s.SubmissionWindowStart > s.SubmissionWindowEnd {
		return newError(400, CodeValidationFailed, "La chiusura della compilazione deve seguire la sua apertura")
	}
	if math.IsNaN(s.MinRequiredHours) || math.IsInf(s.MinRequiredHours, 0) || s.MinRequiredHours < 0 {
		return newError(400, CodeValidationFailed, "La soglia ore deve essere un numero non negativo")
	}
	return nil
}

// ---------------------------------------------------------------------------
// Settimane didattiche (computeWeeks)
// ---------------------------------------------------------------------------

// Week è una settimana della griglia (lunedì–sabato).
type Week struct {
	WeekStart string    `json:"weekStart"`
	WeekEnd   string    `json:"weekEnd"`
	WeekIndex int       `json:"weekIndex"`
	WeekLabel string    `json:"weekLabel"`
	Days      []WeekDay `json:"days"`
}

// WeekDay è un giorno della griglia.
type WeekDay struct {
	Date       string  `json:"date"`
	DayOfWeek  int     `json:"dayOfWeek"`
	IsLocked   bool    `json:"isLocked"`
	LockReason *string `json:"lockReason"`
}

// monthsShortIT sono i mesi abbreviati della locale italiana di dayjs, che
// la 1.x imposta come globale (emailService.js) prima di ogni richiesta.
var monthsShortIT = [...]string{"gen", "feb", "mar", "apr", "mag", "giu", "lug", "ago", "set", "ott", "nov", "dic"}

func labelDDMMM(date string) string {
	t, _ := parseDay(date)
	return fmt.Sprintf("%02d %s", t.Day(), monthsShortIT[t.Month()-1])
}

// suspensionCovering restituisce la prima sospensione che contiene la data.
func suspensionCovering(date string, susp []Suspension) *Suspension {
	for i := range susp {
		if date >= susp[i].DateFrom && date <= susp[i].DateTo {
			return &susp[i]
		}
	}
	return nil
}

// ComputeWeeks è calendarService.computeWeeks: le settimane da lunedì a
// sabato fra inizio e fine lezioni. Una settimana coperta per intero
// (lunedì–sabato) dall'unione delle sospensioni scompare (il suo indice
// resta consumato); i giorni fuori dal periodo o sospesi sono bloccati con
// il motivo.
func ComputeWeeks(s *Settings, suspensions []Suspension) ([]Week, error) {
	if s == nil || s.LessonsStartDate == "" || s.LessonsEndDate == "" {
		return nil, ErrSettingsIncomplete
	}
	start, okS := parseDay(s.LessonsStartDate)
	end, okE := parseDay(s.LessonsEndDate)
	if !okS || !okE {
		return nil, ErrSettingsIncomplete
	}
	// Lunedì della settimana ISO che contiene l'inizio.
	offset := (int(start.Weekday()) + 6) % 7
	weekStart := start.AddDate(0, 0, -offset)
	weeks := []Week{}
	index := 0
	for !weekStart.After(end) {
		index++
		ws := weekStart.Format(dateLayout)
		weekEnd := weekStart.AddDate(0, 0, 5)
		we := weekEnd.Format(dateLayout)
		full := len(suspensions) > 0
		for d := 0; d < 6 && full; d++ {
			if suspensionCovering(weekStart.AddDate(0, 0, d).Format(dateLayout), suspensions) == nil {
				full = false
			}
		}
		if full {
			weekStart = weekStart.AddDate(0, 0, 7)
			continue
		}
		days := make([]WeekDay, 0, 6)
		for dow := 1; dow <= 6; dow++ {
			d := weekStart.AddDate(0, 0, dow-1)
			iso := d.Format(dateLayout)
			day := WeekDay{Date: iso, DayOfWeek: int(d.Weekday())}
			switch {
			case d.Before(start):
				day.IsLocked, day.LockReason = true, ptr("Prima dell'inizio lezioni")
			case d.After(end):
				day.IsLocked, day.LockReason = true, ptr("Dopo la fine lezioni")
			default:
				if sp := suspensionCovering(iso, suspensions); sp != nil {
					day.IsLocked, day.LockReason = true, ptr(sp.Name)
				}
			}
			days = append(days, day)
		}
		weeks = append(weeks, Week{
			WeekStart: ws, WeekEnd: we, WeekIndex: index,
			WeekLabel: labelDDMMM(ws) + " – " + labelDDMMM(we),
			Days:      days,
		})
		weekStart = weekStart.AddDate(0, 0, 7)
	}
	return weeks, nil
}

func ptr[T any](v T) *T { return &v }

// ---------------------------------------------------------------------------
// Contesto dell'anno (academicYearContext.buildContext)
// ---------------------------------------------------------------------------

// Stati logici di un anno accademico.
const (
	YearDraft     = "draft"
	YearPublished = "published"
	YearArchived  = "archived"
)

// YearContext è il contesto dell'anno per un utente: stato e possibilità di
// inviare ora (finestra globale o deroga individuale).
type YearContext struct {
	AcademicYear string
	Settings     *Settings
	// Status è "draft", "published", "archived" o "" senza impostazioni.
	Status string
	// Legacy: anno senza impostazioni (piani storici), invio sempre aperto.
	Legacy    bool
	CanSubmit bool
	// Reason è "", ACADEMIC_YEAR_NOT_PUBLISHED o OUTSIDE_SUBMISSION_WINDOW.
	Reason             string
	ViaIndividualGrant bool
}

// BuildYearContext è academicYearContext.buildContext. grantUntil è
// User.monteOreSubmissionAllowedUntil ("" = nessuna deroga).
func (it InstTime) BuildYearContext(academicYear string, s *Settings, grantUntil string, at time.Time) YearContext {
	ctx := YearContext{AcademicYear: academicYear, Settings: s, Legacy: s == nil}
	if s == nil {
		ctx.CanSubmit = true
		return ctx
	}
	ctx.Status = s.Status
	if ctx.Status == "" {
		ctx.Status = YearPublished
	}
	if s.Status != "" && s.Status != YearPublished {
		ctx.Reason = CodeAcademicYearNotPublished
		return ctx
	}
	today := it.TodayISO(at)
	start, end := jsPrefix(s.SubmissionWindowStart, 10), jsPrefix(s.SubmissionWindowEnd, 10)
	if start != "" && end != "" && today >= start && today <= end {
		ctx.CanSubmit = true
		return ctx
	}
	if grantUntil != "" && today <= jsPrefix(grantUntil, 10) {
		ctx.CanSubmit, ctx.ViaIndividualGrant = true, true
		return ctx
	}
	ctx.Reason = CodeOutsideSubmissionWindow
	return ctx
}
