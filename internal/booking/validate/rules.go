package validate

import (
	"fmt"
	"math"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/booking"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// Regole pure, porting di services/bookingRules.js: nessun accesso al
// database né orologio implicito. Giorno e ora locali sono quelli
// dell'istituto (il fuso loc), come lib/institutionTime.js.

// StudioMinDurationMinutes è il minimo aggiuntivo dello studio individuale
// (STUDIO_MIN_DURATION_MINUTES della 1.x).
const StudioMinDurationMinutes = 60

func issue(msg string) booking.Issue { return booking.Issue{Message: msg} }

// instTime è il tempo dell'istituto: i confini di giorno, settimana ISO e mese
// e l'ora locale nel fuso dell'istituto.
type instTime struct{ loc *time.Location }

func (it instTime) local(t time.Time) time.Time { return t.In(it.loc) }

// minutesOfDay: minuti dalla mezzanotte locale (0-1439).
func (it instTime) minutesOfDay(t time.Time) float64 {
	l := it.local(t)
	return float64(l.Hour()*60 + l.Minute())
}

// dayOfWeek: 0 = domenica … 6 = sabato.
func (it instTime) dayOfWeek(t time.Time) int { return int(it.local(t).Weekday()) }

// isoDate: 'YYYY-MM-DD' locale.
func (it instTime) isoDate(t time.Time) string { return it.local(t).Format("2006-01-02") }

func (it instTime) startOfDay(t time.Time) time.Time {
	l := it.local(t)
	return wallTime(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, it.loc)
}

func (it instTime) endOfDay(t time.Time) time.Time {
	l := it.local(t)
	return wallTime(l.Year(), l.Month(), l.Day(), 23, 59, 59, 999, it.loc)
}

// isoWeekday: 1 = lunedì … 7 = domenica.
func isoWeekday(l time.Time) int {
	if wd := int(l.Weekday()); wd != 0 {
		return wd
	}
	return 7
}

func (it instTime) startOfIsoWeek(t time.Time) time.Time {
	l := it.local(t)
	return wallTime(l.Year(), l.Month(), l.Day()-(isoWeekday(l)-1), 0, 0, 0, 0, it.loc)
}

func (it instTime) endOfIsoWeek(t time.Time) time.Time {
	l := it.local(t)
	return wallTime(l.Year(), l.Month(), l.Day()+(7-isoWeekday(l)), 23, 59, 59, 999, it.loc)
}

func (it instTime) startOfMonth(t time.Time) time.Time {
	l := it.local(t)
	return wallTime(l.Year(), l.Month(), 1, 0, 0, 0, 0, it.loc)
}

func (it instTime) endOfMonth(t time.Time) time.Time {
	l := it.local(t)
	return wallTime(l.Year(), l.Month()+1, 0, 23, 59, 59, 999, it.loc)
}

// calendarDaysBetween: giorni di calendario locali fra le date di a e b
// (a - b), insensibile all'ora legale e all'ora del giorno.
func (it instTime) calendarDaysBetween(a, b time.Time) int {
	la, lb := it.local(a), it.local(b)
	da := time.Date(la.Year(), la.Month(), la.Day(), 0, 0, 0, 0, time.UTC)
	db := time.Date(lb.Year(), lb.Month(), lb.Day(), 0, 0, 0, 0, time.UTC)
	return int(da.Sub(db).Hours() / 24)
}

// endAfterStartIssues: la fine deve seguire l'inizio.
func endAfterStartIssues(start, end time.Time) []booking.Issue {
	if jsMillis(end).After(jsMillis(start)) {
		return nil
	}
	return []booking.Issue{issue("L'orario di fine deve essere successivo a quello di inizio")}
}

// notInPastIssues: niente prenotazioni nel passato, salvo bypass.
func notInPastIssues(start, now time.Time, bypassPastDates bool) []booking.Issue {
	if bypassPastDates || !jsMillis(start).Before(jsMillis(now)) {
		return nil
	}
	return []booking.Issue{issue("Non puoi prenotare nel passato")}
}

// durationIssues: durata minima e massima del ruolo e minimo dello studio
// individuale.
func durationIssues(durationMin int64, rule *tenantdb.BookingRule, typ string, bypassDuration bool) []booking.Issue {
	if bypassDuration {
		return nil
	}
	var out []booking.Issue
	d := float64(durationMin)
	if d < jsIntNum(rule.MinBookingDurationMinutes) {
		out = append(out, issue("Durata minima prenotazione: "+jsIntStr(rule.MinBookingDurationMinutes)+" minuti"))
	}
	if d > jsIntNum(rule.MaxBookingDurationMinutes) {
		out = append(out, issue("Durata massima prenotazione: "+jsIntStr(rule.MaxBookingDurationMinutes)+" minuti"))
	}
	if typ == booking.TypeStudioIndividuale && durationMin < StudioMinDurationMinutes {
		out = append(out, issue(fmt.Sprintf("Durata minima per lo studio individuale: %d minuti", StudioMinDurationMinutes)))
	}
	return out
}

// advanceIssues: anticipo massimo in giorni di calendario e minimo in ore.
func advanceIssues(it instTime, start, now time.Time, rule *tenantdb.BookingRule, bypassAdvance bool) []booking.Issue {
	if bypassAdvance {
		return nil
	}
	var out []booking.Issue
	if float64(it.calendarDaysBetween(start, now)) > jsIntNum(rule.MaxAdvanceDays) {
		out = append(out, issue("Puoi prenotare al massimo con "+jsIntStr(rule.MaxAdvanceDays)+" giorni di anticipo"))
	}
	if hoursDiffFloat(start, now) < jsIntNum(rule.MinAdvanceHours) {
		out = append(out, issue("Devi prenotare almeno "+jsIntStr(rule.MinAdvanceHours)+" ore prima dell'inizio"))
	}
	return out
}

// allowedWindowIssues: fascia oraria consentita del ruolo (ore locali); una
// fine a mezzanotte è sempre accettata.
func allowedWindowIssues(it instTime, start, end time.Time, rule *tenantdb.BookingRule) []booking.Issue {
	if !jsTruthyStr(rule.AllowedStartTime) || !jsTruthyStr(rule.AllowedEndTime) {
		return nil
	}
	startMins := it.minutesOfDay(start)
	endMins := it.minutesOfDay(end)
	allowedStart := parseHHmm(*rule.AllowedStartTime)
	allowedEnd := parseHHmm(*rule.AllowedEndTime)
	if startMins < allowedStart || (endMins > allowedEnd && endMins != 0) {
		return []booking.Issue{issue("Le prenotazioni sono consentite solo dalle " +
			*rule.AllowedStartTime + " alle " + *rule.AllowedEndTime)}
	}
	return nil
}

// exceptionAppliesToDate: l'eccezione vale nel giorno locale di at?
func exceptionAppliesToDate(it instTime, exc *tenantdb.BookingRuleException, at time.Time) bool {
	if days, ok := jsonArray(exc.DaysOfWeek); ok && len(days) > 0 &&
		!includesNumber(days, float64(it.dayOfWeek(at))) {
		return false
	}
	day := it.isoDate(at)
	if exc.DateFrom != nil && day < exc.DateFrom.Format("2006-01-02") {
		return false
	}
	if exc.DateTo != nil && day > exc.DateTo.Format("2006-01-02") {
		return false
	}
	return true
}

// overlapsWindow: [start,end] tocca la finestra HH:mm locale? Una finestra
// incompleta copre tutto il giorno.
func overlapsWindow(it instTime, start, end time.Time, winStart, winEnd *string) bool {
	if !jsTruthyStr(winStart) || !jsTruthyStr(winEnd) {
		return true
	}
	s := it.minutesOfDay(start)
	e := it.minutesOfDay(end)
	return s < parseHHmm(*winEnd) && e > parseHHmm(*winStart)
}

// minutesInsideWindow: minuti di [start,end] dentro la finestra HH:mm locale.
// Math.max/Math.min propagano NaN come in JavaScript.
func minutesInsideWindow(it instTime, start, end time.Time, winStart, winEnd *string) float64 {
	sM := it.minutesOfDay(start)
	eM := it.minutesOfDay(end)
	ws, we := 0.0, 24.0*60
	if jsTruthyStr(winStart) {
		ws = parseHHmm(*winStart)
	}
	if jsTruthyStr(winEnd) {
		we = parseHHmm(*winEnd)
	}
	return jsMax(0, jsMin(eM, we)-jsMax(sM, ws))
}

func jsMax(a, b float64) float64 {
	if math.IsNaN(a) || math.IsNaN(b) {
		return math.NaN()
	}
	return math.Max(a, b)
}

func jsMin(a, b float64) float64 {
	if math.IsNaN(a) || math.IsNaN(b) {
		return math.NaN()
	}
	return math.Min(a, b)
}
