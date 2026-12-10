package bookingsreadapi

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// Conversioni dei parametri di query e di percorso con la stessa semantica
// delle funzioni JavaScript usate dalla 1.x (Number, parseInt, parseFloat,
// new Date, dayjs). Le differenze sono documentate funzione per funzione.

// jsTrimLeft toglie lo spazio bianco iniziale come StrWhiteSpace di
// ECMAScript (spazi Unicode, a capo, BOM).
func jsTrimLeft(s string) string {
	return strings.TrimLeftFunc(s, isJSSpace)
}

func jsTrim(s string) string {
	return strings.TrimFunc(s, isJSSpace)
}

func isJSSpace(r rune) bool {
	return r == '\uFEFF' || unicode.IsSpace(r) || unicode.Is(unicode.Zs, r)
}

var (
	reJSDecimal   = regexp.MustCompile(`^[+-]?(?:Infinity|(?:\d+\.?\d*|\.\d+)(?:[eE][+-]?\d+)?)$`)
	reJSDecPrefix = regexp.MustCompile(`^[+-]?(?:Infinity|(?:\d+\.?\d*|\.\d+)(?:[eE][+-]?\d+)?)`)
	reJSIntPrefix = regexp.MustCompile(`^[+-]?\d+`)
)

// jsNumberOf è Number(s) per una stringa: spazi ai lati ignorati, "" → 0,
// prefissi 0x/0o/0b, esponenti, Infinity; qualsiasi altra cosa → NaN.
func jsNumberOf(s string) float64 {
	t := jsTrim(s)
	if t == "" {
		return 0
	}
	if len(t) > 2 && t[0] == '0' {
		base := 0
		switch t[1] {
		case 'x', 'X':
			base = 16
		case 'o', 'O':
			base = 8
		case 'b', 'B':
			base = 2
		}
		if base != 0 {
			return parseRadix(t[2:], base)
		}
	}
	if !reJSDecimal.MatchString(t) {
		return math.NaN()
	}
	return parseJSFloat(t)
}

// parseRadix legge le cifre di un intero in base 2, 8 o 16 come Number():
// una cifra non valida rende NaN; il valore può superare 2^53 (perde
// precisione come in JavaScript).
func parseRadix(digits string, base int) float64 {
	v := 0.0
	for _, c := range digits {
		d := -1
		switch {
		case c >= '0' && c <= '9':
			d = int(c - '0')
		case c >= 'a' && c <= 'f':
			d = int(c-'a') + 10
		case c >= 'A' && c <= 'F':
			d = int(c-'A') + 10
		}
		if d < 0 || d >= base {
			return math.NaN()
		}
		v = v*float64(base) + float64(d)
	}
	return v
}

// parseJSFloat converte un letterale decimale già validato; i valori oltre
// il massimo di float64 diventano ±Infinity come in JavaScript.
func parseJSFloat(t string) float64 {
	switch strings.TrimLeft(t, "+") {
	case "Infinity":
		return math.Inf(1)
	case "-Infinity":
		return math.Inf(-1)
	}
	f, err := strconv.ParseFloat(t, 64)
	if err != nil && !isRangeErr(err) {
		return math.NaN()
	}
	return f // ErrRange: ParseFloat restituisce già ±Inf o ±0
}

func isRangeErr(err error) bool {
	ne, ok := err.(*strconv.NumError)
	return ok && ne.Err == strconv.ErrRange
}

// jsParseFloat è parseFloat(s): il più lungo prefisso decimale dopo lo
// spazio iniziale; nessun prefisso → NaN.
func jsParseFloat(s string) float64 {
	m := reJSDecPrefix.FindString(jsTrimLeft(s))
	if m == "" {
		return math.NaN()
	}
	return parseJSFloat(m)
}

// jsParseInt è parseInt(s, 10) ridotto a ciò che serve qui: ok è falso per
// NaN; un valore oltre l'intervallo di int64 è saturato (per i filtri per id
// non cambia nulla: un id così grande non esiste in ogni caso).
func jsParseInt(s string) (int64, bool) {
	m := reJSIntPrefix.FindString(jsTrimLeft(s))
	if m == "" {
		return 0, false
	}
	n, err := strconv.ParseInt(m, 10, 64)
	if err != nil {
		if m[0] == '-' {
			return math.MinInt64, true
		}
		return math.MaxInt64, true
	}
	return n, true
}

// Paginazione: backend/lib/pagination.js.
const (
	defaultLimit = 100
	maxLimit     = 500
	maxOffset    = 100_000
)

// parsePagination è parsePagination della 1.x su un elenco di valori
// della query string (più valori = array in Express).
//
//   - limit: solo una stringa; parseFloat, 0/NaN/non finito → 100, decimali
//     troncati, < 1 → 100, > 500 → 500;
//   - offset: parseInt (un array diventa "a,b"), NaN o negativo → 0,
//     > 100000 → 100000.
func parsePagination(limits, offsets []string) (limit, offset int) {
	limit = defaultLimit
	if len(limits) == 1 {
		n := jsParseFloat(limits[0])
		if !math.IsNaN(n) && !math.IsInf(n, 0) && n != 0 {
			v := math.Floor(n)
			switch {
			case v < 1:
				// belowMin: 'default'
			case v > maxLimit:
				limit = maxLimit
			default:
				limit = int(v)
			}
		}
	}
	if o, ok := jsParseInt(strings.Join(offsets, ",")); ok && o > 0 {
		offset = int(min(o, maxOffset))
	}
	return limit, offset
}

// ---------------------------------------------------------------------------
// Date
// ---------------------------------------------------------------------------

// reISODate è il formato data-ora di ECMAScript (Date Time String Format) con
// le tolleranze di V8: t/z minuscole, spazio al posto di T, offset senza i
// due punti, frazioni di secondo di qualsiasi lunghezza.
var reISODate = regexp.MustCompile(`^([+-]\d{6}|\d{4})(?:-(\d{2})(?:-(\d{2}))?)?` +
	`(?:[Tt ](\d{2}):(\d{2})(?::(\d{2})(?:\.(\d+))?)?([Zz]|[+-]\d{2}:?\d{2})?)?$`)

// maxJSDate è il limite di Date in JavaScript: ±8.64e15 ms da Epoch.
const maxJSDateMillis = 8_640_000_000_000_000

// parseJSDate è new Date(s) per le stringhe nel formato ISO di ECMAScript,
// come le manda il frontend (toISOString). Regole di V8:
//
//   - solo data ("2026-01-15", "2026-01", "2026") → mezzanotte UTC;
//   - data e ora senza offset → ora locale. La 1.x usa il fuso del processo
//     Node; qui il fuso dell'istituto (loc), che è quello che intende chi
//     scrive l'ora;
//   - mese 01–12, giorno 01–31 (un giorno oltre la fine del mese scivola nel
//     mese dopo: "2026-02-30" è il 2 marzo), 24:00 solo come 24:00:00.000.
//
// Le forme non ISO che il parser "legacy" di V8 accetta ("Jan 1 2026",
// "2026/01/01", spazi ai lati) sono considerate non valide: il filtro non si
// applica, come per una data non valida nella 1.x.
func parseJSDate(s string, loc *time.Location) (time.Time, bool) {
	m := reISODate.FindStringSubmatch(s)
	if m == nil {
		return time.Time{}, false
	}
	if m[1] == "-000000" {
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
			frac := (m[7] + "00")[:3]
			msec, _ = strconv.Atoi(frac)
		}
		if minute > 59 || sec > 59 || hour > 24 || (hour == 24 && (minute != 0 || sec != 0 || msec != 0)) {
			return time.Time{}, false
		}
	}
	zone := time.UTC
	switch tz := m[8]; {
	case !hasTime:
		// solo data: UTC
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

// Limiti di timestamptz in PostgreSQL (4713 a.C. – 294276 d.C.): un filtro
// fuori intervallo è portato al bordo, che per i confronti equivale (la 1.x
// su PostgreSQL risponde 500 per l'errore di intervallo).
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

// ---------------------------------------------------------------------------
// Tempo istituzionale (backend/lib/institutionTime.js)
// ---------------------------------------------------------------------------

func startOfDay(t time.Time, loc *time.Location) time.Time {
	y, m, d := t.In(loc).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, loc)
}

// endOfDay è endOf('day') di dayjs: 23:59:59.999 locali.
func endOfDay(t time.Time, loc *time.Location) time.Time {
	y, m, d := t.In(loc).Date()
	return time.Date(y, m, d, 23, 59, 59, 999*int(time.Millisecond), loc)
}

// isoWeekOffset è il numero di giorni dal lunedì della settimana ISO.
func isoWeekOffset(t time.Time, loc *time.Location) int {
	return (int(t.In(loc).Weekday()) + 6) % 7
}

func startOfISOWeek(t time.Time, loc *time.Location) time.Time {
	y, m, d := t.In(loc).Date()
	return time.Date(y, m, d-isoWeekOffset(t, loc), 0, 0, 0, 0, loc)
}

func endOfISOWeek(t time.Time, loc *time.Location) time.Time {
	y, m, d := t.In(loc).Date()
	return time.Date(y, m, d-isoWeekOffset(t, loc)+6, 23, 59, 59, 999*int(time.Millisecond), loc)
}

// todayISO è todayIso: la data istituzionale "YYYY-MM-DD" di un istante.
func todayISO(t time.Time, loc *time.Location) string {
	return t.In(loc).Format("2006-01-02")
}

var (
	reDateOnly      = regexp.MustCompile(`^(\d{4})-(\d{2})-(\d{2})$`)
	reLocalDateTime = regexp.MustCompile(`^(\d{4})-(\d{2})-(\d{2})[T ](\d{2}):(\d{2})(?::(\d{2})(?:\.\d{1,3})?)?$`)
)

// toInstant è institutionTime.toInstant per una stringa non vuota:
//
//   - "YYYY-MM-DD" (spazi ai lati ammessi) → mezzanotte istituzionale;
//   - "YYYY-MM-DD[T ]HH:mm[:ss[.SSS]]" → quell'ora istituzionale (i
//     millisecondi sono ignorati come nella 1.x);
//   - altrimenti new Date(s) (parseJSDate).
//
// Valori fuori intervallo scivolano come in dayjs (Date.UTC): mese 13 è
// gennaio dell'anno dopo, giorno 00 l'ultimo del mese prima, ora 25 l'1 del
// giorno dopo; time.Date normalizza allo stesso modo.
func toInstant(s string, loc *time.Location) (time.Time, bool) {
	t := jsTrim(s)
	if m := reDateOnly.FindStringSubmatch(t); m != nil {
		return time.Date(atoi(m[1]), time.Month(atoi(m[2])), atoi(m[3]), 0, 0, 0, 0, loc), true
	}
	if m := reLocalDateTime.FindStringSubmatch(t); m != nil {
		return time.Date(atoi(m[1]), time.Month(atoi(m[2])), atoi(m[3]), atoi(m[4]), atoi(m[5]), atoi(m[6]), 0, loc), true
	}
	return parseJSDate(s, loc)
}

func atoi(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}

// jsRound è Math.round: arrotonda all'intero più vicino, le metà verso +∞.
func jsRound(x float64) float64 {
	if math.IsNaN(x) || math.IsInf(x, 0) {
		return x
	}
	r := math.Floor(x)
	if x-r >= 0.5 {
		r++
	}
	return r
}
