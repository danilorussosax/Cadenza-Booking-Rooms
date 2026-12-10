package configkit

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

// FieldError è un errore di express-validator 7 (errs.array()):
// { type: 'field', value?, msg, path, location }. value manca se il campo è
// assente (undefined).
type FieldError struct {
	Type     string          `json:"type"`
	Value    json.RawMessage `json:"value,omitempty"`
	Msg      string          `json:"msg"`
	Path     string          `json:"path"`
	Location string          `json:"location"`
}

// Optionality è .optional() di express-validator.
type Optionality int

// Valori di Optionality.
const (
	Required     Optionality = iota // nessun .optional()
	Optional                        // .optional(): salta solo undefined
	OptionalNull                    // .optional({ nullable: true }): salta undefined e null
)

// Validation raccoglie gli errori di una catena di validatori in una
// posizione (body, query, params), nell'ordine in cui la 1.x li dichiara.
type Validation struct {
	Location string
	Errors   []FieldError
}

func (v *Validation) add(path string, value json.RawMessage) {
	if KindOf(value) == KindAbsent {
		value = nil
	}
	v.Errors = append(v.Errors, FieldError{Type: "field", Value: value, Msg: "Invalid value", Path: path, Location: v.Location})
}

// Failed dice se ci sono errori (!validationResult(req).isEmpty()).
func (v *Validation) Failed() bool { return len(v.Errors) > 0 }

// skip applica .optional().
func skip(raw json.RawMessage, opt Optionality) bool {
	switch KindOf(raw) {
	case KindAbsent:
		return opt != Required
	case KindNull:
		return opt == OptionalNull
	}
	return false
}

// Standard applica un validatore standard (validator.js): sui valori array
// ogni elemento è validato a sé (un array vuoto passa), ogni altro valore
// passa dal toString di express-validator.
func (v *Validation) Standard(b Body, path string, opt Optionality, valid func(string) bool) {
	raw := b[path]
	if skip(raw, opt) {
		return
	}
	if items, ok := Items(raw); ok {
		for _, it := range items {
			if !valid(ValidatorString(it)) {
				v.add(path, it)
			}
		}
		return
	}
	if !valid(ValidatorString(raw)) {
		v.add(path, raw)
	}
}

// Custom applica un validatore custom (isString, …) al valore intero.
func (v *Validation) Custom(b Body, path string, opt Optionality, valid func(json.RawMessage) bool) {
	raw := b[path]
	if skip(raw, opt) {
		return
	}
	if !valid(raw) {
		v.add(path, raw)
	}
}

// IsString è isString() di express-validator.
func IsString(raw json.RawMessage) bool { return KindOf(raw) == KindString }

// intLeadingZeroes è la regex di validator.isInt senza
// allow_leading_zeroes: false (il default ammette gli zeri iniziali).
var intLeadingZeroes = regexp.MustCompile(`^[-+]?[0-9]+$`)

// IsInt è validator.isInt con min e max facoltativi (nil = nessun limite):
// il confronto `str >= min` di JavaScript converte la stringa in numero.
func IsInt(min, max *float64) func(string) bool {
	return func(s string) bool {
		if !intLeadingZeroes.MatchString(s) {
			return false
		}
		n, _ := ParseJSNumber(s)
		if min != nil && !(n >= *min) {
			return false
		}
		if max != nil && !(n <= *max) {
			return false
		}
		return true
	}
}

// F è un puntatore a un float, per i limiti di IsInt.
func F(f float64) *float64 { return &f }

// IsBoolean è validator.isBoolean (non loose): true, false, 1, 0.
func IsBoolean(s string) bool {
	switch s {
	case "true", "false", "1", "0":
		return true
	}
	return false
}

// IsIn è validator.isIn con una lista di stringhe.
func IsIn(values ...string) func(string) bool {
	return func(s string) bool { return slices.Contains(values, s) }
}

// Matches è .matches(re).
func Matches(re *regexp.Regexp) func(string) bool {
	return re.MatchString
}

// IsLength è validator.isLength({ max }): la lunghezza conta le coppie
// surrogate e i selettori di variante come un carattere solo.
func IsLength(max int) func(string) bool {
	return func(s string) bool {
		n := utf8.RuneCountInString(s) - strings.Count(s, "️") - strings.Count(s, "︎")
		return n <= max
	}
}

// uuidAll è la regex 'all' di validator.isUUID.
var uuidAll = regexp.MustCompile(`(?i)^(?:[0-9a-f]{8}-[0-9a-f]{4}-[1-8][0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}|00000000-0000-0000-0000-000000000000|ffffffff-ffff-ffff-ffff-ffffffffffff)$`)

// IsUUID è validator.isUUID senza versione.
func IsUUID(s string) bool { return uuidAll.MatchString(s) }

// NotEmpty è notEmpty() di express-validator (!isEmpty).
func NotEmpty(s string) bool { return s != "" }
