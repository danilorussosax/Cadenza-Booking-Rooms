package monteore

import (
	"encoding/json"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Semantiche JavaScript e Sequelize usate dalle operazioni del
// coordinatore (impostazioni dell'anno e sospensioni).

var (
	jsParseFloatRe = regexp.MustCompile(`^[+-]?(?:Infinity|\d+\.?\d*(?:[eE][+-]?\d+)?|\.\d+(?:[eE][+-]?\d+)?)`)
	jsParseIntRe   = regexp.MustCompile(`^[+-]?\d+`)
	// validatorIntRe è isInt di validator.js senza opzioni.
	validatorIntRe = regexp.MustCompile(`^[-+]?(?:0|[1-9][0-9]*)$`)
)

// jsParseFloat è parseFloat(s): il prefisso numerico più lungo, NaN se non
// ce n'è.
func jsParseFloat(s string) float64 {
	m := jsParseFloatRe.FindString(strings.TrimLeft(s, jsWhitespace))
	switch m {
	case "":
		return math.NaN()
	case "Infinity", "+Infinity":
		return math.Inf(1)
	case "-Infinity":
		return math.Inf(-1)
	}
	f, err := strconv.ParseFloat(m, 64)
	if err != nil {
		// Solo per overflow: ParseFloat restituisce ±Inf come JavaScript.
		return f
	}
	return f
}

// jsParseInt è parseInt(String(v), 10).
func jsParseInt(v any) float64 {
	m := jsParseIntRe.FindString(strings.TrimLeft(jsString(v), jsWhitespace))
	if m == "" {
		return math.NaN()
	}
	f, _ := strconv.ParseFloat(m, 64)
	return f
}

// finite è Number.isFinite(v): solo i numeri finiti.
func finite(v any) bool {
	f, ok := v.(float64)
	return ok && !math.IsNaN(f) && !math.IsInf(f, 0)
}

// seqMin e seqMax sono i validatori min/max che Sequelize aggiunge a
// validator.js: passano anche quando il valore non è un numero.
func seqMin(v any, limit float64) bool {
	n := jsParseFloat(jsString(v))
	return math.IsNaN(n) || n >= limit
}

func seqMax(v any, limit float64) bool {
	n := jsParseFloat(jsString(v))
	return math.IsNaN(n) || n <= limit
}

// seqIsInt è isInt di validator.js su String(v).
func seqIsInt(v any) bool { return validatorIntRe.MatchString(jsString(v)) }

// jsObjectLike è _.isObject(v) && !Array: oggetti e array del corpo JSON.
func jsObjectLike(v any) bool {
	switch v.(type) {
	case *Object, []any:
		return true
	}
	return false
}

// rawField legge un campo del corpo come valore JavaScript; ok=false se
// assente (undefined).
func rawField(raw json.RawMessage) (any, bool) {
	if raw == nil {
		return nil, false
	}
	v, err := ParseJS(raw)
	if err != nil {
		return nil, false
	}
	return v, true
}

// isLeap dice se l'anno è bisestile.
func isLeap(y int) bool { return y%4 == 0 && (y%100 != 0 || y%400 == 0) }

// shiftYears è dayjs(date).add(n, 'year').format('YYYY-MM-DD'): il 29
// febbraio diventa 28 negli anni non bisestili.
func shiftYears(date string, n int) (string, bool) {
	t, ok := parseDay(date)
	if !ok {
		return "", false
	}
	y, m, d := t.Year()+n, t.Month(), t.Day()
	if m == time.February && d == 29 && !isLeap(y) {
		d = 28
	}
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC).Format(dateLayout), true
}

// numberColumn converte un valore JavaScript già validato nel numero che
// PostgreSQL scriverebbe in una colonna numerica: numeri e testi numerici;
// il resto è l'errore del database della 1.x (500).
func numberColumn(v any) (float64, bool) {
	switch t := v.(type) {
	case float64:
		return t, !math.IsNaN(t) && !math.IsInf(t, 0)
	case string:
		f := jsNumber(t)
		return f, strings.TrimSpace(t) != "" && !math.IsNaN(f) && !math.IsInf(f, 0)
	}
	return 0, false
}
