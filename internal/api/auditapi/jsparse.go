package auditapi

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// Conversioni dei parametri di query con la semantica di JavaScript, come le
// usa routes/auditLog.js della 1.x.

// isJSSpace è StrWhiteSpaceChar di ECMA-262 (spazi e terminatori di riga).
func isJSSpace(r rune) bool {
	switch r {
	case '\t', '\n', '\v', '\f', '\r', ' ', 0xA0, 0x1680, 0x2028, 0x2029, 0x202F, 0x205F, 0x3000, 0xFEFF:
		return true
	}
	return r >= 0x2000 && r <= 0x200A || unicode.Is(unicode.Zs, r)
}

var (
	reDecimal = regexp.MustCompile(`^[+-]?(?:Infinity|(?:\d+\.?\d*|\.\d+)(?:[eE][+-]?\d+)?)$`)
	reFloat   = regexp.MustCompile(`^[+-]?(?:Infinity|(?:\d+\.?\d*|\.\d+)(?:[eE][+-]?\d+)?)`)
	reRadix   = regexp.MustCompile(`^0([xXoObB])([0-9a-fA-F]+)$`)
)

// jsNumber è Number(s) per una stringa (ToNumber): spazi ai lati ignorati,
// "" → 0, esadecimale/ottale/binario con prefisso, Infinity; NaN altrimenti.
func jsNumber(s string) float64 {
	s = strings.TrimFunc(s, isJSSpace)
	if s == "" {
		return 0
	}
	if m := reRadix.FindStringSubmatch(s); m != nil {
		base := map[byte]int{'x': 16, 'X': 16, 'o': 8, 'O': 8, 'b': 2, 'B': 2}[m[1][0]]
		return parseRadix(m[2], base)
	}
	if !reDecimal.MatchString(s) {
		return math.NaN()
	}
	return parseDecimal(s)
}

// jsParseFloat è Number.parseFloat(s): il prefisso numerico più lungo dopo
// gli spazi iniziali; NaN se non c'è.
func jsParseFloat(s string) float64 {
	s = strings.TrimLeftFunc(s, isJSSpace)
	m := reFloat.FindString(s)
	if m == "" {
		return math.NaN()
	}
	return parseDecimal(m)
}

func parseDecimal(s string) float64 {
	switch strings.TrimLeft(s, "+") {
	case "Infinity":
		return math.Inf(1)
	case "-Infinity":
		return math.Inf(-1)
	}
	// s ha già la forma di un decimale: l'unico errore possibile è
	// ErrRange, con ±Inf o 0 come in JavaScript.
	f, _ := strconv.ParseFloat(s, 64)
	return f
}

func parseRadix(digits string, base int) float64 {
	f := 0.0
	for _, c := range digits {
		d := strings.IndexRune("0123456789abcdef", unicode.ToLower(c))
		if d < 0 || d >= base {
			return math.NaN()
		}
		f = f*float64(base) + float64(d)
	}
	return f
}

// parseIntParam è parseIntParam di lib/pagination.js: assente, non numerico,
// array (più valori) o 0 → def; decimali troncati; sotto min → min; sopra
// max → max. ok=false significa "def".
func parseIntParam(vals []string, minV, maxV float64) (float64, bool) {
	if len(vals) != 1 {
		return 0, false
	}
	n := jsParseFloat(vals[0])
	if math.IsNaN(n) || math.IsInf(n, 0) || n == 0 {
		return 0, false
	}
	v := math.Floor(n)
	if v < minV {
		v = minV
	}
	if v > maxV {
		v = maxV
	}
	return v, true
}

// positiveInt è il filtro di un id: Number(x) intero e > 0. Un valore oltre
// int64 non trova nulla (la 1.x lo confronta con la colonna INTEGER).
func positiveInt(s string) (int64, bool) {
	n := jsNumber(s)
	if math.IsNaN(n) || math.IsInf(n, 0) || n != math.Trunc(n) || n <= 0 {
		return 0, false
	}
	if n >= math.MaxInt64 {
		return -1, true
	}
	return int64(n), true
}

// reISODate è il formato data-ora di ECMAScript (Date Time String Format)
// con le tolleranze di V8: T o spazio, t e z minuscole, frazioni di secondo
// di qualunque lunghezza, fuso ±hh:mm o ±hhmm.
var reISODate = regexp.MustCompile(`^([+-]\d{6}|\d{4})(?:-(\d{2})(?:-(\d{2}))?)?` +
	`(?:[Tt ](\d{2}):(\d{2})(?::(\d{2})(?:\.(\d+))?)?)?` +
	`([Zz]|[+-]\d{2}:?\d{2})?$`)

// parseJSDate è new Date(s) per le forme ISO: solo data → UTC; data e ora
// senza fuso → ora locale di loc (nella 1.x il fuso del processo Node; qui
// quello dell'istituto). Le forme non ISO che V8 accetta con il suo parser
// di ripiego ("Dec 10 2026", "12/10/2026") non sono riconosciute: il filtro
// è ignorato, come per una data non valida.
func parseJSDate(s string, loc *time.Location) (time.Time, bool) {
	m := reISODate.FindStringSubmatch(s)
	if m == nil {
		return time.Time{}, false
	}
	atoi := func(x string, def int) int {
		if x == "" {
			return def
		}
		n, _ := strconv.Atoi(x)
		return n
	}
	year := atoi(m[1], 0)
	if m[1] == "-000000" {
		return time.Time{}, false
	}
	month, day := atoi(m[2], 1), atoi(m[3], 1)
	hour, minute, sec := atoi(m[4], 0), atoi(m[5], 0), atoi(m[6], 0)
	ms := 0
	if f := m[7]; f != "" {
		ms = atoi((f + "00")[:3], 0)
	}
	if month < 1 || month > 12 || day < 1 || day > 31 || minute > 59 || sec > 59 ||
		hour > 24 || (hour == 24 && (minute != 0 || sec != 0 || ms != 0)) {
		return time.Time{}, false
	}
	hasTime := m[4] != ""
	zone := loc
	switch off := m[8]; {
	case off == "" && !hasTime:
		zone = time.UTC
	case off == "":
	case off == "Z" || off == "z":
		zone = time.UTC
	default:
		digits := strings.ReplaceAll(off[1:], ":", "")
		h, mm := atoi(digits[:2], 0), atoi(digits[2:], 0)
		if h > 23 || mm > 59 {
			return time.Time{}, false
		}
		secs := h*3600 + mm*60
		if off[0] == '-' {
			secs = -secs
		}
		zone = time.FixedZone("", secs)
	}
	if zone == nil {
		zone = time.UTC
	}
	// time.Date normalizza i giorni oltre la fine del mese (30 febbraio →
	// 2 marzo) e le 24:00, come V8.
	return time.Date(year, time.Month(month), day, hour, minute, sec, ms*int(time.Millisecond), zone), true
}
