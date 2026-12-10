package validate

import (
	"encoding/json"
	"math"
	"math/big"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Questo file riproduce le poche semantiche di JavaScript da cui dipendono i
// messaggi e gli esiti della 1.x: Number(stringa), Number.prototype.toFixed,
// la conversione di un numero in stringa, Math.round, i null nei confronti
// numerici, Array.isArray/includes sui campi JSON e l'aritmetica delle date
// di dayjs (precisione al millisecondo, differenze troncate verso lo zero).

// jsMillis tronca un istante al millisecondo, la precisione di Date.
func jsMillis(t time.Time) time.Time { return t.Truncate(time.Millisecond) }

// minutesDiff è dayjs(a).diff(dayjs(b), 'minute'): millisecondi di
// differenza divisi per 60000 e troncati verso lo zero.
func minutesDiff(a, b time.Time) int64 {
	return (jsMillis(a).UnixMilli() - jsMillis(b).UnixMilli()) / 60000
}

// hoursDiffFloat è dayjs(a).diff(dayjs(b), 'hour', true).
func hoursDiffFloat(a, b time.Time) float64 {
	return float64(jsMillis(a).UnixMilli()-jsMillis(b).UnixMilli()) / 3_600_000
}

// jsIntNum e jsIntStr trattano un intero nullable della 1.x: nei confronti null vale 0, nei
// template literal diventa "null".
func jsIntNum(p *int32) float64 {
	if p == nil {
		return 0
	}
	return float64(*p)
}

func jsIntStr(p *int32) string {
	if p == nil {
		return "null"
	}
	return strconv.FormatInt(int64(*p), 10)
}

// jsTruthyStr è la verità JS di una stringa nullable (null e "" sono falsi).
func jsTruthyStr(p *string) bool { return p != nil && *p != "" }

var (
	jsDecimalRe = regexp.MustCompile(`^[+-]?(?:\d+\.?\d*|\.\d+)(?:[eE][+-]?\d+)?$`)
	jsHexRe     = regexp.MustCompile(`^0[xX][0-9a-fA-F]+$`)
	jsOctRe     = regexp.MustCompile(`^0[oO][0-7]+$`)
	jsBinRe     = regexp.MustCompile(`^0[bB][01]+$`)
)

// jsWhitespace sono i caratteri che Number() elimina ai bordi (WhiteSpace e
// LineTerminator di ECMAScript), indicati per codice.
var jsWhitespace = string([]rune{
	0x09, 0x0a, 0x0b, 0x0c, 0x0d, 0x20, 0xa0, 0x1680,
	0x2000, 0x2001, 0x2002, 0x2003, 0x2004, 0x2005, 0x2006, 0x2007, 0x2008, 0x2009, 0x200a,
	0x2028, 0x2029, 0x202f, 0x205f, 0x3000, 0xfeff,
})

// jsNumber è Number(s) di JavaScript per una stringa.
func jsNumber(s string) float64 {
	s = strings.Trim(s, jsWhitespace)
	switch {
	case s == "":
		return 0
	case s == "Infinity" || s == "+Infinity":
		return math.Inf(1)
	case s == "-Infinity":
		return math.Inf(-1)
	case jsDecimalRe.MatchString(s):
		// Fuori intervallo ParseFloat dà ±Inf o 0 con un errore: sono anche i
		// valori di JavaScript.
		f, _ := strconv.ParseFloat(s, 64)
		return f
	case jsHexRe.MatchString(s), jsOctRe.MatchString(s), jsBinRe.MatchString(s):
		base := map[byte]int{'x': 16, 'X': 16, 'o': 8, 'O': 8, 'b': 2, 'B': 2}[s[1]]
		n, ok := new(big.Int).SetString(s[2:], base)
		if !ok {
			return math.NaN()
		}
		f, _ := new(big.Float).SetInt(n).Float64()
		return f
	}
	return math.NaN()
}

// parseHHmm è parseHHmm della 1.x: String(s).split(':').map(Number), poi
// h*60+m. Un formato inatteso dà NaN, che rende falso ogni confronto.
func parseHHmm(s string) float64 {
	parts := strings.Split(s, ":")
	h := jsNumber(parts[0])
	m := math.NaN() // undefined → NaN
	if len(parts) > 1 {
		m = jsNumber(parts[1])
	}
	return h*60 + m
}

// jsRound è Math.round: arrotonda all'intero più vicino, a metà verso +∞.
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

// jsToFixed1 è (x).toFixed(1): il valore esatto del double arrotondato a un
// decimale, a metà verso l'alto (diverso dall'arrotondamento pari di
// strconv: 0.25 → "0.3").
func jsToFixed1(x float64) string {
	switch {
	case math.IsNaN(x):
		return "NaN"
	case math.Abs(x) >= 1e21:
		return jsNumString(x)
	}
	sign := ""
	if x < 0 {
		sign = "-"
		x = -x
	}
	// n = floor(x*10 + 0.5), calcolato esattamente.
	f := new(big.Float).SetPrec(2048).SetFloat64(x)
	f.Mul(f, big.NewFloat(10))
	f.Add(f, big.NewFloat(0.5))
	n, _ := f.Int(nil) // tronca: x ≥ 0
	digits := n.String()
	if len(digits) < 2 {
		digits = "0" + digits
	}
	return sign + digits[:len(digits)-1] + "." + digits[len(digits)-1:]
}

// jsNumString è String(x) di JavaScript (template literal di un numero).
func jsNumString(x float64) string {
	switch {
	case math.IsNaN(x):
		return "NaN"
	case math.IsInf(x, 1):
		return "Infinity"
	case math.IsInf(x, -1):
		return "-Infinity"
	case x == 0:
		return "0"
	}
	ax := math.Abs(x)
	if ax >= 1e-6 && ax < 1e21 {
		return strconv.FormatFloat(x, 'f', -1, 64)
	}
	// Notazione esponenziale di JavaScript: 1e+21, 1.5e-7.
	s := strconv.FormatFloat(x, 'e', -1, 64) // es. 1.5e-07
	mant, exp, _ := strings.Cut(s, "e")
	sign := exp[0]
	exp = strings.TrimLeft(exp[1:], "0")
	if exp == "" {
		exp = "0"
	}
	return mant + "e" + string(sign) + exp
}

// jsFloatStr è `${x}` per un double nullable.
func jsFloatStr(p *float64) string {
	if p == nil {
		return "null"
	}
	return jsNumString(*p)
}

// jsonArray decodifica un campo JSON e restituisce gli elementi se è un array
// (Array.isArray); nil, false altrimenti (NULL, oggetto, stringa, JSON non
// valido).
func jsonArray(raw []byte) ([]any, bool) {
	if len(raw) == 0 {
		return nil, false
	}
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil, false
	}
	arr, ok := v.([]any)
	return arr, ok
}

// includesString è arr.includes(s) con uguaglianza stretta.
func includesString(arr []any, s string) bool {
	for _, e := range arr {
		if es, ok := e.(string); ok && es == s {
			return true
		}
	}
	return false
}

// includesNumber è arr.includes(n) con uguaglianza stretta: "3" non è 3.
func includesNumber(arr []any, n float64) bool {
	for _, e := range arr {
		if en, ok := e.(float64); ok && en == n {
			return true
		}
	}
	return false
}

// wallTime risolve un'ora locale (anno … millisecondi) nel fuso loc come fa
// JavaScript (Date locale): un'ora ripetuta al ritorno dell'ora solare è la
// prima delle due, un'ora saltata all'inizio dell'ora legale usa lo scarto
// precedente al salto (02:30 → 03:30). time.Date sceglie invece la seconda
// delle ore ripetute.
func wallTime(y int, mo time.Month, d, h, mi, s, ms int, loc *time.Location) time.Time {
	w := time.Date(y, mo, d, h, mi, s, ms*int(time.Millisecond), time.UTC)
	offsets := map[int]bool{}
	for _, probe := range []time.Duration{-36 * time.Hour, 0, 36 * time.Hour} {
		_, off := w.Add(probe).In(loc).Zone()
		offsets[off] = true
	}
	var best time.Time
	found := false
	maxOff := math.MinInt
	for off := range offsets {
		if off > maxOff {
			maxOff = off
		}
		c := w.Add(-time.Duration(off) * time.Second)
		if sameWall(c.In(loc), w) && (!found || c.Before(best)) {
			best, found = c, true
		}
	}
	if found {
		return best
	}
	// Ora saltata: lo scarto in vigore prima del salto è quello del candidato
	// più vicino al passato.
	_, before := w.Add(-time.Duration(maxOff) * time.Second).In(loc).Zone()
	return w.Add(-time.Duration(before) * time.Second)
}

func sameWall(a, w time.Time) bool {
	return a.Year() == w.Year() && a.Month() == w.Month() && a.Day() == w.Day() &&
		a.Hour() == w.Hour() && a.Minute() == w.Minute() && a.Second() == w.Second() &&
		a.Nanosecond() == w.Nanosecond()
}

// addDaysJS è dayjs(t).add(days, 'day') con il processo nel fuso loc: stessa
// ora locale, giorno di calendario spostato.
func addDaysJS(t time.Time, days int, loc *time.Location) time.Time {
	l := t.In(loc)
	return wallTime(l.Year(), l.Month(), l.Day()+days, l.Hour(), l.Minute(), l.Second(),
		l.Nanosecond()/int(time.Millisecond), loc)
}
