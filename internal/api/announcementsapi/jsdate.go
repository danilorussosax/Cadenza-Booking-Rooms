package announcementsapi

import (
	"encoding/json"
	"math"
	"regexp"
	"strconv"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit"
)

// esISO è il formato data-ora di ECMAScript (Date Time String Format) che
// new Date(stringa) accetta in ogni motore: anno (anche esteso), mese e
// giorno facoltativi, ora facoltativa con secondi e frazioni, fuso Z o
// ±HH:mm. V8 accetta anche lo spazio al posto della T.
var esISO = regexp.MustCompile(`^([+-]\d{6}|\d{4})(?:-(\d{2})(?:-(\d{2}))?)?(?:[T ](\d{2}):(\d{2})(?::(\d{2})(?:\.(\d+))?)?(Z|[+-]\d{2}:\d{2})?)?$`)

// JSDate è new Date(x) di JavaScript per un valore JSON: un numero è un
// istante in millisecondi, una stringa nel formato ISO di ECMAScript
// (solo data → UTC; data e ora senza fuso → loc, il fuso del processo
// Node nella 1.x), un array passa dalla sua stringa. ok=false per Invalid
// Date.
//
// Come V8, il giorno arriva fino a 31 in ogni mese e scorre al mese dopo
// (30 febbraio → 2 marzo).
//
// Differenza voluta: le forme «legacy» che V8 riconosce oltre all'ISO
// ("March 7, 2026", "2026/03/07"), dipendenti dal motore, sono non valide.
func JSDate(raw json.RawMessage, loc *time.Location) (time.Time, bool) {
	switch configkit.KindOf(raw) {
	case configkit.KindNumber, configkit.KindBool, configkit.KindNull:
		f, ok := configkit.Number(raw)
		return fromMillis(f, ok)
	case configkit.KindString:
		s, _ := configkit.StringOf(raw)
		return ParseJSDateString(s, loc)
	case configkit.KindArray:
		return ParseJSDateString(configkit.ToString(raw), loc)
	}
	return time.Time{}, false
}

func fromMillis(f float64, ok bool) (time.Time, bool) {
	if !ok || math.IsNaN(f) || math.Abs(f) > 8.64e15 {
		return time.Time{}, false
	}
	return time.UnixMilli(int64(math.Trunc(f))).UTC(), true
}

// ParseJSDateString è new Date(s) per le stringhe nel formato ISO di
// ECMAScript (vedi JSDate).
func ParseJSDateString(s string, loc *time.Location) (time.Time, bool) {
	m := esISO.FindStringSubmatch(s)
	if m == nil {
		return time.Time{}, false
	}
	year, _ := strconv.Atoi(m[1])
	if m[1] == "-000000" {
		return time.Time{}, false
	}
	num := func(s string, def int) int {
		if s == "" {
			return def
		}
		n, _ := strconv.Atoi(s)
		return n
	}
	month, day := num(m[2], 1), num(m[3], 1)
	hour, minute, sec := num(m[4], 0), num(m[5], 0), num(m[6], 0)
	ms := 0
	if frac := m[7]; frac != "" {
		frac = (frac + "00")[:3]
		ms, _ = strconv.Atoi(frac)
	}
	if month < 1 || month > 12 || day < 1 || day > 31 ||
		hour > 24 || minute > 59 || sec > 59 || (hour == 24 && (minute != 0 || sec != 0 || ms != 0)) {
		return time.Time{}, false
	}
	var zone *time.Location
	switch {
	case m[8] == "Z":
		zone = time.UTC
	case m[8] != "":
		h, _ := strconv.Atoi(m[8][1:3])
		mm, _ := strconv.Atoi(m[8][4:6])
		if h > 23 || mm > 59 {
			return time.Time{}, false
		}
		off := h*3600 + mm*60
		if m[8][0] == '-' {
			off = -off
		}
		zone = time.FixedZone("", off)
	case m[4] == "":
		// Solo data: UTC per la specifica.
		zone = time.UTC
	default:
		zone = loc
	}
	t := time.Date(year, time.Month(month), day, hour, minute, sec, ms*int(time.Millisecond), zone)
	if f := float64(t.UnixMilli()); math.Abs(f) > 8.64e15 {
		return time.Time{}, false
	}
	return t.UTC(), true
}
