package structureapi

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Date di JavaScript per i filtri di GET /rooms/search (new Date(s) e
// toISOString), con le stesse regole di internal/api/bookingsreadapi.

// reISODate è il formato data-ora di ECMAScript (Date Time String Format) con
// le tolleranze di V8: t/z minuscole, spazio al posto di T, offset senza i
// due punti, frazioni di secondo di qualsiasi lunghezza.
var reISODate = regexp.MustCompile(`^([+-]\d{6}|\d{4})(?:-(\d{2})(?:-(\d{2}))?)?` +
	`(?:[Tt ](\d{2}):(\d{2})(?::(\d{2})(?:\.(\d+))?)?([Zz]|[+-]\d{2}:?\d{2})?)?$`)

// maxJSDateMillis è il limite di Date in JavaScript: ±8.64e15 ms da Epoch.
const maxJSDateMillis = 8_640_000_000_000_000

// parseJSDate è new Date(s) per le stringhe nel formato ISO di ECMAScript:
//
//   - solo data ("2026-01-15", "2026-01", "2026") → mezzanotte UTC;
//   - data e ora senza offset → ora locale: il fuso dell'istituto (loc), che
//     è quello che intende chi scrive l'ora (la 1.x usa quello del processo);
//   - mese 01–12, giorno 01–31 (un giorno oltre la fine del mese scivola nel
//     mese dopo), 24:00 solo come 24:00:00.000.
//
// Le forme "legacy" che V8 accetta ("Jan 1 2026", "2026/01/01") non valgono.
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

// jsISOString è Date.prototype.toISOString: anni fuori da 0000–9999 con il
// segno e sei cifre.
func jsISOString(t time.Time) string {
	t = t.UTC()
	y := t.Year()
	rest := fmt.Sprintf("-%02d-%02dT%02d:%02d:%02d.%03dZ", t.Month(), t.Day(), t.Hour(), t.Minute(), t.Second(), t.Nanosecond()/int(time.Millisecond))
	switch {
	case y < 0:
		return fmt.Sprintf("-%06d", -y) + rest
	case y > 9999:
		return fmt.Sprintf("+%06d", y) + rest
	}
	return fmt.Sprintf("%04d", y) + rest
}

// Limiti di timestamptz in PostgreSQL: un filtro fuori intervallo è portato
// al bordo, che per i confronti equivale (la 1.x risponde 500).
var (
	pgMinTime = time.Date(-4712, time.December, 31, 0, 0, 0, 0, time.UTC)
	pgMaxTime = time.Date(294276, time.December, 30, 0, 0, 0, 0, time.UTC)
)

func clampPG(t time.Time) time.Time {
	switch {
	case t.Before(pgMinTime):
		return pgMinTime
	case t.After(pgMaxTime):
		return pgMaxTime
	}
	return t
}
