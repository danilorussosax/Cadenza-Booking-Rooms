package structureapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"math"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
)

// Lettura del corpo e semantica dei valori JavaScript della 1.x: le rotte di
// scrittura lavorano sul req.body di Express (JSON grezzo), passato dai
// validatori di express-validator, da pickAllowed (lib/sanitize.js) e dai
// setter/validatori di Sequelize. Qui ci sono le conversioni di JavaScript
// che servono a riprodurli (Number(x), String(x), verità, trim).

// maxBodyBytes è il limit '2mb' di express.json nella 1.x.
const maxBodyBytes = 2 << 20

// msgMalformedJSON: corpo JSON non valido (la 1.x risponde 400 con il
// messaggio del parser di body-parser).
const msgMalformedJSON = "Corpo della richiesta non valido: JSON malformato"

// body sono i campi di primo livello del corpo, come JSON grezzo (req.body
// della 1.x; campo assente = undefined). L'ordine delle chiavi non serve.
type body map[string]json.RawMessage

// readBody legge il corpo come i parser della 1.x (express.json ed
// express.urlencoded): JSON non valido o non oggetto/array → 400, un array o
// nessun corpo → nessun campo (req.body = {} per pickAllowed), oltre i 2 MB →
// 413.
func readBody(w http.ResponseWriter, r *http.Request) (body, error) {
	fields := body{}
	if r.Body == nil {
		return fields, nil
	}
	mediaType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	switch mediaType {
	case "application/json":
		data, err := io.ReadAll(r.Body)
		if err != nil {
			return nil, err
		}
		trimmed := bytes.TrimSpace(data)
		if len(trimmed) == 0 {
			return fields, nil
		}
		// express.json è strict: solo oggetti e array.
		if !json.Valid(trimmed) || (trimmed[0] != '{' && trimmed[0] != '[') {
			return nil, apierror.HTTP(http.StatusBadRequest, msgMalformedJSON)
		}
		if trimmed[0] == '[' {
			return fields, nil
		}
		if err := json.Unmarshal(trimmed, &fields); err != nil {
			return nil, apierror.HTTP(http.StatusBadRequest, msgMalformedJSON)
		}
		return fields, nil
	case "application/x-www-form-urlencoded":
		if err := r.ParseForm(); err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				return nil, err
			}
			return nil, apierror.HTTP(http.StatusBadRequest, "Corpo della richiesta non valido")
		}
		for k, v := range r.PostForm {
			if len(v) == 0 {
				continue
			}
			b, _ := json.Marshal(v[0])
			fields[k] = b
		}
	}
	return fields, nil
}

// has dice se il campo c'è (hasOwnProperty), anche se vale null.
func (b body) has(name string) bool {
	return kindOf(b[name]) != kindAbsent
}

// ---------------------------------------------------------------------------
// Valori JavaScript
// ---------------------------------------------------------------------------

// jsonKind classifica un valore JSON grezzo.
type jsonKind int

const (
	kindAbsent jsonKind = iota // campo assente (undefined in JS)
	kindNull
	kindString
	kindNumber
	kindBool
	kindObject
	kindArray
)

func kindOf(raw json.RawMessage) jsonKind {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 {
		return kindAbsent
	}
	switch raw[0] {
	case 'n':
		return kindNull
	case '"':
		return kindString
	case 't', 'f':
		return kindBool
	case '{':
		return kindObject
	case '[':
		return kindArray
	}
	return kindNumber
}

func stringOf(raw json.RawMessage) (string, bool) {
	if kindOf(raw) != kindString {
		return "", false
	}
	var s string
	if json.Unmarshal(raw, &s) != nil {
		return "", false
	}
	return s, true
}

func numberOf(raw json.RawMessage) (float64, bool) {
	if kindOf(raw) != kindNumber {
		return 0, false
	}
	f, err := strconv.ParseFloat(string(bytes.TrimSpace(raw)), 64)
	if err != nil {
		var numErr *strconv.NumError
		// Fuori dall'intervallo dei double: JSON.parse dà ±Infinity.
		if errors.As(err, &numErr) && numErr.Err == strconv.ErrRange {
			return f, true
		}
		return 0, false
	}
	return f, true
}

func boolOf(raw json.RawMessage) (bool, bool) {
	if kindOf(raw) != kindBool {
		return false, false
	}
	return string(bytes.TrimSpace(raw)) == "true", true
}

func arrayOf(raw json.RawMessage) ([]json.RawMessage, bool) {
	if kindOf(raw) != kindArray {
		return nil, false
	}
	var items []json.RawMessage
	if json.Unmarshal(raw, &items) != nil {
		return nil, false
	}
	return items, true
}

// jsToString è String(x) di JavaScript per un valore JSON: null → "null",
// array → elementi separati da virgola (null e undefined vuoti), oggetti →
// "[object Object]".
func jsToString(raw json.RawMessage) string {
	switch kindOf(raw) {
	case kindAbsent:
		return "undefined"
	case kindNull:
		return "null"
	case kindString:
		s, _ := stringOf(raw)
		return s
	case kindBool:
		return string(bytes.TrimSpace(raw))
	case kindNumber:
		f, _ := numberOf(raw)
		return jsNumberString(f)
	case kindArray:
		items, _ := arrayOf(raw)
		parts := make([]string, len(items))
		for i, it := range items {
			if k := kindOf(it); k != kindNull && k != kindAbsent {
				parts[i] = jsToString(it)
			}
		}
		return strings.Join(parts, ",")
	}
	return "[object Object]"
}

// validatorString è il toString di express-validator (utils.toString):
// null/undefined → "", il resto come String(x).
func validatorString(raw json.RawMessage) string {
	switch kindOf(raw) {
	case kindAbsent, kindNull:
		return ""
	}
	return jsToString(raw)
}

// jsNumberString formatta un numero come Number.prototype.toString.
func jsNumberString(f float64) string {
	switch {
	case f == 0:
		return "0"
	case math.IsNaN(f):
		return "NaN"
	case math.IsInf(f, 1):
		return "Infinity"
	case math.IsInf(f, -1):
		return "-Infinity"
	}
	abs := math.Abs(f)
	if abs >= 1e21 || abs < 1e-6 {
		s := strconv.FormatFloat(f, 'e', -1, 64) // 1.5e-07
		mant, exp, _ := strings.Cut(s, "e")
		sign := exp[0]
		digits := strings.TrimLeft(exp[1:], "0")
		return mant + "e" + string(sign) + digits
	}
	return strconv.FormatFloat(f, 'f', -1, 64)
}

// jsTruthy è la verità di JavaScript (`x || fallback`, `x ? a : b`).
func jsTruthy(raw json.RawMessage) bool {
	switch kindOf(raw) {
	case kindAbsent, kindNull:
		return false
	case kindString:
		s, _ := stringOf(raw)
		return s != ""
	case kindBool:
		b, _ := boolOf(raw)
		return b
	case kindNumber:
		f, _ := numberOf(raw)
		return f != 0 && !math.IsNaN(f)
	}
	return true
}

// jsNumber è Number(x) di JavaScript; NaN se non è un numero.
func jsNumber(raw json.RawMessage) float64 {
	switch kindOf(raw) {
	case kindNull:
		return 0
	case kindBool:
		if b, _ := boolOf(raw); b {
			return 1
		}
		return 0
	case kindNumber:
		f, _ := numberOf(raw)
		return f
	case kindString:
		s, _ := stringOf(raw)
		return parseJSNumber(s)
	case kindArray:
		// Number([x]) = Number(String([x])).
		return parseJSNumber(jsToString(raw))
	}
	return math.NaN()
}

// parseJSNumber è Number(stringa) di JavaScript: spazi ai lati, "" → 0,
// esadecimali, binari e ottali con prefisso, Infinity.
func parseJSNumber(s string) float64 {
	s = jsTrim(s)
	if s == "" {
		return 0
	}
	if len(s) > 2 && s[0] == '0' {
		base := 0
		switch s[1] {
		case 'x', 'X':
			base = 16
		case 'o', 'O':
			base = 8
		case 'b', 'B':
			base = 2
		}
		if base != 0 {
			n, err := strconv.ParseUint(s[2:], base, 64)
			if err != nil {
				return math.NaN()
			}
			return float64(n)
		}
	}
	switch s {
	case "Infinity", "+Infinity":
		return math.Inf(1)
	case "-Infinity":
		return math.Inf(-1)
	}
	for _, c := range s {
		if (c < '0' || c > '9') && !strings.ContainsRune(".eE+-", c) {
			return math.NaN()
		}
	}
	f, err := strconv.ParseFloat(s, 64)
	var numErr *strconv.NumError
	if err != nil && !(errors.As(err, &numErr) && numErr.Err == strconv.ErrRange) {
		return math.NaN()
	}
	return f
}

// jsTrim replica String.prototype.trim (e il trim di express-validator).
func jsTrim(s string) string {
	return strings.TrimFunc(s, func(r rune) bool {
		switch r {
		case 0x09, 0x0a, 0x0b, 0x0c, 0x0d, 0x20, 0xa0, 0x1680, 0x2028, 0x2029,
			0x202f, 0x205f, 0x3000, 0xfeff:
			return true
		}
		return r >= 0x2000 && r <= 0x200a
	})
}

// jsSlice è s.slice(0, n) di JavaScript: n unità UTF-16. Un surrogato
// spezzato diventa U+FFFD, come lo scrive il driver pg.
func jsSlice(s string, n int) string {
	u := utf16.Encode([]rune(s))
	if len(u) <= n {
		return s
	}
	return string(utf16.Decode(u[:n]))
}

// rawString codifica una stringa Go come valore JSON grezzo.
func rawString(s string) json.RawMessage {
	b, _ := json.Marshal(s)
	return b
}

// ---------------------------------------------------------------------------
// express-validator 7
// ---------------------------------------------------------------------------

// fieldError è un errore di express-validator 7 (errs.array()):
// { type: 'field', value?, msg, path, location }. value manca se il campo è
// assente (undefined).
type fieldError struct {
	Type     string          `json:"type"`
	Value    json.RawMessage `json:"value,omitempty"`
	Msg      string          `json:"msg"`
	Path     string          `json:"path"`
	Location string          `json:"location"`
}

func newFieldError(path string, value json.RawMessage) fieldError {
	if kindOf(value) == kindAbsent {
		value = nil
	}
	return fieldError{Type: "field", Value: value, Msg: "Invalid value", Path: path, Location: "body"}
}

// validation raccoglie gli errori delle catene di una rotta, nell'ordine in
// cui la 1.x le dichiara.
type validation struct {
	b    body
	errs []fieldError
}

// standard applica un validatore standard (validator.js): sugli array ogni
// elemento è validato a sé (un array vuoto passa), il resto passa dal
// toString di express-validator. optional salta solo undefined.
func (v *validation) standard(path string, optional bool, valid func(string) bool) {
	raw := v.b[path]
	if optional && kindOf(raw) == kindAbsent {
		return
	}
	if items, ok := arrayOf(raw); ok {
		for _, it := range items {
			if !valid(validatorString(it)) {
				v.errs = append(v.errs, newFieldError(path, it))
			}
		}
		return
	}
	if !valid(validatorString(raw)) {
		v.errs = append(v.errs, newFieldError(path, raw))
	}
}

// isInt è body(path).isInt(): validator.isInt senza opzioni, che ammette gli
// zeri iniziali (/^[-+]?[0-9]+$/).
func (v *validation) isInt(path string) {
	v.standard(path, false, func(s string) bool {
		t := strings.TrimLeft(s, "+-")
		if len(s)-len(t) > 1 || t == "" {
			return false
		}
		for _, c := range t {
			if c < '0' || c > '9' {
				return false
			}
		}
		return true
	})
}

// notEmptyTrim è body(path).notEmpty().trim(): notEmpty vale per la stringa
// non vuota (anche solo spazi); poi trim riscrive req.body[path] (stringa,
// array di stringhe, "" se il campo mancava).
func (v *validation) notEmptyTrim(path string) {
	v.standard(path, false, func(s string) bool { return s != "" })
	raw := v.b[path]
	if items, ok := arrayOf(raw); ok {
		out := make([]string, len(items))
		for i, it := range items {
			out[i] = jsTrim(validatorString(it))
		}
		b, _ := json.Marshal(out)
		v.b[path] = b
		return
	}
	v.b[path] = rawString(jsTrim(validatorString(raw)))
}

// optionalIsArray è body(path).optional().isArray(): validatore custom, l'errore
// riporta l'intero valore.
func (v *validation) optionalIsArray(path string) {
	raw := v.b[path]
	switch kindOf(raw) {
	case kindAbsent, kindArray:
		return
	}
	v.errs = append(v.errs, newFieldError(path, raw))
}

// err è l'errore della rotta (httpError 400 'Validazione fallita' con
// details), nil se tutto è valido.
func (v *validation) err() error {
	if len(v.errs) == 0 {
		return nil
	}
	return apierror.HTTP(http.StatusBadRequest, "Validazione fallita", apierror.WithDetails(v.errs))
}

// ---------------------------------------------------------------------------
// Id nei corpi
// ---------------------------------------------------------------------------

// errNoIDs è l'errore dei bulk-delete senza id utilizzabili.
var errNoIDs = apierror.HTTP(http.StatusBadRequest, "Nessun id fornito")

// bulkIDs legge req.body.ids come i bulk-delete della 1.x:
// ids.map(Number).filter(Boolean). Nessun id → errNoIDs. Gli id rimasti che
// non sono interi di PostgreSQL non trovano righe, come nella 1.x (WHERE id
// IN (1.5) è vuoto): restano fuori dalla lista, che può così essere vuota.
func bulkIDs(b body) ([]int32, error) {
	items, ok := arrayOf(b["ids"])
	if !ok {
		return nil, errNoIDs
	}
	found := false
	ids := make([]int32, 0, len(items))
	for _, it := range items {
		f := jsNumber(it)
		if f == 0 || math.IsNaN(f) {
			continue
		}
		found = true
		if f == math.Trunc(f) && f >= math.MinInt32 && f <= math.MaxInt32 {
			ids = append(ids, int32(f))
		}
	}
	if !found {
		return nil, errNoIDs
	}
	return ids, nil
}
