package analyticsapi

import (
	"fmt"
	"math"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// dateRange è il periodo delle statistiche: inizio del primo giorno e fine
// (23:59:59.999) dell'ultimo, nel fuso dell'istituto.
type dateRange struct {
	From, To time.Time
}

// parseRange è parseRange di routes/analytics.js:
//
//   - dateTo assente o vuoto → adesso; dateFrom assente o vuoto → dateTo
//     meno 30 giorni;
//   - le date sono interpretate da institutionTime.toInstant ("YYYY-MM-DD" =
//     mezzanotte dell'istituto, data e ora senza offset = ora
//     dell'istituto, ISO con offset = istante);
//   - dateFrom più vecchio di dateTo − 366 giorni è portato a quel limite;
//   - data non valida, parametro ripetuto (un array in Express) o dateFrom
//     non prima di dateTo + 1 giorno → ok falso (400 VALIDATION_FAILED).
//
// La 1.x sottrae i giorni nel fuso del processo Node; qui nel fuso
// dell'istituto (coincidono quando il processo gira nel fuso
// dell'istituto, come in produzione).
func parseRange(q url.Values, loc *time.Location, now time.Time) (dateRange, bool) {
	to := now
	if vals, ok := q["dateTo"]; ok {
		switch {
		case len(vals) != 1:
			return dateRange{}, false
		case vals[0] != "":
			t, valid := toInstant(vals[0], loc)
			if !valid {
				return dateRange{}, false
			}
			to = t
		}
	}
	to = to.In(loc)
	from := to.AddDate(0, 0, -30)
	if vals, ok := q["dateFrom"]; ok {
		switch {
		case len(vals) != 1:
			return dateRange{}, false
		case vals[0] != "":
			t, valid := toInstant(vals[0], loc)
			if !valid {
				return dateRange{}, false
			}
			from = t.In(loc)
		}
	}
	if minFrom := to.AddDate(0, 0, -366); from.Before(minFrom) {
		from = minFrom
	}
	if !from.Before(to.AddDate(0, 0, 1)) {
		return dateRange{}, false
	}
	return dateRange{From: startOfDay(from, loc), To: endOfDay(to, loc)}, true
}

func startOfDay(t time.Time, loc *time.Location) time.Time {
	y, m, d := t.In(loc).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, loc)
}

// endOfDay è endOf('day') di dayjs: 23:59:59.999 locali.
func endOfDay(t time.Time, loc *time.Location) time.Time {
	y, m, d := t.In(loc).Date()
	return time.Date(y, m, d, 23, 59, 59, 999*int(time.Millisecond), loc)
}

// startOfISOWeek è startOf('isoWeek'): il lunedì alle 00:00 locali.
func startOfISOWeek(t time.Time, loc *time.Location) time.Time {
	lt := t.In(loc)
	y, m, d := lt.Date()
	return time.Date(y, m, d-(int(lt.Weekday())+6)%7, 0, 0, 0, 0, loc)
}

var (
	reDateOnly      = regexp.MustCompile(`^(\d{4})-(\d{2})-(\d{2})$`)
	reLocalDateTime = regexp.MustCompile(`^(\d{4})-(\d{2})-(\d{2})[T ](\d{2}):(\d{2})(?::(\d{2})(?:\.\d{1,3})?)?$`)
)

// toInstant è institutionTime.toInstant per una stringa non vuota:
// "YYYY-MM-DD" → mezzanotte dell'istituto; "YYYY-MM-DD[T ]HH:mm[:ss[.SSS]]"
// → quell'ora dell'istituto (millisecondi ignorati come nella 1.x);
// altrimenti new Date(s) (parseJSDate). Valori fuori intervallo scivolano
// come in dayjs: mese 13 è gennaio dell'anno dopo.
func toInstant(s string, loc *time.Location) (time.Time, bool) {
	t := strings.TrimFunc(s, isJSSpace)
	if m := reDateOnly.FindStringSubmatch(t); m != nil {
		return time.Date(atoi(m[1]), time.Month(atoi(m[2])), atoi(m[3]), 0, 0, 0, 0, loc), true
	}
	if m := reLocalDateTime.FindStringSubmatch(t); m != nil {
		return time.Date(atoi(m[1]), time.Month(atoi(m[2])), atoi(m[3]), atoi(m[4]), atoi(m[5]), atoi(m[6]), 0, loc), true
	}
	return parseJSDate(s, loc)
}

func isJSSpace(r rune) bool {
	return r == '\ufeff' || unicode.IsSpace(r) || unicode.Is(unicode.Zs, r)
}

func atoi(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}

// reISODate è il formato data-ora di ECMAScript con le tolleranze di V8
// (come in bookingsreadapi).
var reISODate = regexp.MustCompile(`^([+-]\d{6}|\d{4})(?:-(\d{2})(?:-(\d{2}))?)?` +
	`(?:[Tt ](\d{2}):(\d{2})(?::(\d{2})(?:\.(\d+))?)?([Zz]|[+-]\d{2}:?\d{2})?)?$`)

// maxJSDateMillis è il limite di Date in JavaScript: ±8.64e15 ms da Epoch.
const maxJSDateMillis = 8_640_000_000_000_000

// parseJSDate è new Date(s) per le stringhe ISO di ECMAScript: solo data →
// mezzanotte UTC; data e ora senza offset → ora locale (qui il fuso
// dell'istituto, nella 1.x quello del processo). Le forme non ISO che il
// parser "legacy" di V8 accetta sono considerate non valide.
func parseJSDate(s string, loc *time.Location) (time.Time, bool) {
	m := reISODate.FindStringSubmatch(s)
	if m == nil || m[1] == "-000000" {
		return time.Time{}, false
	}
	year, _ := strconv.Atoi(m[1])
	month, day := 1, 1
	if m[2] != "" {
		month, _ = strconv.Atoi(m[2])
	}
	if m[3] != "" {
		day, _ = strconv.Atoi(m[3])
	}
	if month < 1 || month > 12 || day < 1 || day > 31 {
		return time.Time{}, false
	}
	hasTime := m[4] != ""
	var hour, minute, sec, msec int
	if hasTime {
		hour, _ = strconv.Atoi(m[4])
		minute, _ = strconv.Atoi(m[5])
		if m[6] != "" {
			sec, _ = strconv.Atoi(m[6])
		}
		if m[7] != "" {
			msec, _ = strconv.Atoi((m[7] + "00")[:3])
		}
		if minute > 59 || sec > 59 || hour > 24 || (hour == 24 && (minute != 0 || sec != 0 || msec != 0)) {
			return time.Time{}, false
		}
	}
	zone := time.UTC
	switch tz := m[8]; {
	case !hasTime:
	case tz == "":
		zone = loc
	case tz == "Z" || tz == "z":
	default:
		digits := strings.ReplaceAll(tz[1:], ":", "")
		oh, _ := strconv.Atoi(digits[:2])
		om, _ := strconv.Atoi(digits[2:])
		if oh > 23 || om > 59 {
			return time.Time{}, false
		}
		off := oh*3600 + om*60
		if tz[0] == '-' {
			off = -off
		}
		zone = time.FixedZone("", off)
	}
	t := time.Date(year, time.Month(month), day, hour, minute, sec, msec*int(time.Millisecond), zone)
	if ms := t.UnixMilli(); ms > maxJSDateMillis || ms < -maxJSDateMillis {
		return time.Time{}, false
	}
	return t, true
}

// isoString è Date.prototype.toISOString: millisecondi, "Z", anno a sei
// cifre con segno fuori da 0–9999.
func isoString(t time.Time) string {
	t = t.UTC()
	rest := t.Format("-01-02T15:04:05.000Z")
	if y := t.Year(); y < 0 || y > 9999 {
		sign := "+"
		if y < 0 {
			sign, y = "-", -y
		}
		return fmt.Sprintf("%s%06d%s", sign, y, rest)
	}
	return fmt.Sprintf("%04d%s", t.Year(), rest)
}

// jsRound è Math.round: all'intero più vicino, le metà verso +∞.
//
// La conversione esplicita float64(x) arrotonda l'argomento prima della
// sottrazione: senza, dopo l'inlining il compilatore può fondere il
// prodotto del chiamante (es. (m/60)*10) con x - floor(x) in una FMA
// (arm64), che non arrotonda il prodotto: 20.5 diventa 20.4999… e
// Math.round(20.5) = 21 diventerebbe 20.
func jsRound(x float64) float64 {
	x = float64(x)
	if math.IsNaN(x) || math.IsInf(x, 0) {
		return x
	}
	r := math.Floor(x)
	if x-r >= 0.5 {
		r++
	}
	return r
}

// minutesToHours è minutesToHours della 1.x: ore con un decimale.
func minutesToHours(minutes float64) float64 {
	return jsRound((minutes/60)*10) / 10
}

// noShowRatePct è ghosted / totalCreated in percentuale con un decimale
// (0 senza prenotazioni).
func noShowRatePct(ghosted, total int32) float64 {
	if total <= 0 {
		return 0
	}
	return jsRound((float64(ghosted)/float64(total))*1000) / 10
}

// monthsShortIT sono i mesi abbreviati del locale "it" di dayjs.
var monthsShortIT = [...]string{"gen", "feb", "mar", "apr", "mag", "giu", "lug", "ago", "set", "ott", "nov", "dic"}

// formatDDMMM è format('DD MMM') (con l'anno se withYear) in italiano.
func formatDDMMM(t time.Time, withYear bool) string {
	s := fmt.Sprintf("%02d %s", t.Day(), monthsShortIT[t.Month()-1])
	if withYear {
		s += fmt.Sprintf(" %04d", t.Year())
	}
	return s
}
