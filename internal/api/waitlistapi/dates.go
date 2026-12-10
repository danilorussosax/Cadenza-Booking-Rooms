package waitlistapi

import (
	"encoding/json"
	"math"
	"regexp"
	"strconv"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit"
)

// isoRE è il formato data-ora di ECMAScript (Date.parse) con le varianti
// accettate da V8: "T" o spazio fra data e ora, secondi e frazione
// facoltativi, fuso Z o ±HH:mm (anche ±HHmm).
var isoRE = regexp.MustCompile(`^([+-]\d{6}|\d{4})(?:-(\d{2})(?:-(\d{2}))?)?(?:[T ](\d{2}):(\d{2})(?::(\d{2})(?:\.(\d{1,9}))?)?(Z|[+-]\d{2}:?\d{2})?)?$`)

// jsDate è new Date(x) per i valori del corpo: un numero è un istante in
// millisecondi, una stringa una data ISO 8601. Una data senza ora è
// mezzanotte UTC; un'ora senza fuso è nel fuso loc. ok=false per Invalid
// Date (e per le forme non ISO, vedi il commento del pacchetto).
func jsDate(raw json.RawMessage, loc *time.Location) (time.Time, bool) {
	switch configkit.KindOf(raw) {
	case configkit.KindNumber:
		f, _ := configkit.NumberOf(raw)
		if math.IsNaN(f) || math.Abs(f) > 8.64e15 {
			return time.Time{}, false
		}
		return time.UnixMilli(int64(f)), true
	case configkit.KindString:
		s, _ := configkit.StringOf(raw)
		return parseISO(s, loc)
	}
	return time.Time{}, false
}

func parseISO(s string, loc *time.Location) (time.Time, bool) {
	m := isoRE.FindStringSubmatch(s)
	if m == nil {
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
	if month < 1 || month > 12 || day < 1 || day > daysIn(year, month) {
		return time.Time{}, false
	}
	if m[4] == "" {
		return time.Date(year, time.Month(month), day, 0, 0, 0, 0, time.UTC), true
	}
	hour, _ := strconv.Atoi(m[4])
	minute, _ := strconv.Atoi(m[5])
	sec := 0
	if m[6] != "" {
		sec, _ = strconv.Atoi(m[6])
	}
	nsec := 0
	if m[7] != "" {
		frac := (m[7] + "000")[:3] // Date ha la precisione del millisecondo
		ms, _ := strconv.Atoi(frac)
		nsec = ms * int(time.Millisecond)
	}
	if hour > 24 || minute > 59 || sec > 59 || (hour == 24 && (minute != 0 || sec != 0 || nsec != 0)) {
		return time.Time{}, false
	}
	zone := loc
	switch tz := m[8]; {
	case tz == "Z":
		zone = time.UTC
	case tz != "":
		sign := 1
		if tz[0] == '-' {
			sign = -1
		}
		digits := tz[1:]
		if len(digits) == 5 {
			digits = digits[:2] + digits[3:]
		}
		h, _ := strconv.Atoi(digits[:2])
		mi, _ := strconv.Atoi(digits[2:])
		if h > 23 || mi > 59 {
			return time.Time{}, false
		}
		zone = time.FixedZone("", sign*(h*3600+mi*60))
	}
	return time.Date(year, time.Month(month), day, hour, minute, sec, nsec, zone), true
}

func daysIn(year, month int) int {
	return time.Date(year, time.Month(month)+1, 0, 0, 0, 0, 0, time.UTC).Day()
}
