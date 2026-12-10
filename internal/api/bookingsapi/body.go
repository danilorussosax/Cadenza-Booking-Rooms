package bookingsapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"math"
	"mime"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
)

// maxBodyBytes è il limit '2mb' di express.json nella 1.x.
const maxBodyBytes = 2 << 20

// body sono i campi di primo livello del corpo, come JSON grezzo
// (req.body della 1.x; campo assente = undefined).
type body map[string]json.RawMessage

// readBody legge il corpo come i parser della 1.x (express.json ed
// express.urlencoded): JSON non valido → 400, un JSON che non è un oggetto o
// nessun corpo → nessun campo (req.body = {}), oltre i 2 MB → 413.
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
		if !json.Valid(trimmed) {
			return nil, apierror.HTTP(http.StatusBadRequest, "Corpo della richiesta non valido: JSON malformato")
		}
		if trimmed[0] != '{' {
			return fields, nil
		}
		if err := json.Unmarshal(trimmed, &fields); err != nil {
			return nil, apierror.HTTP(http.StatusBadRequest, "Corpo della richiesta non valido: JSON malformato")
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
	return f, err == nil
}

// jsString converte un valore come il toString di express-validator:
// null/undefined → "", oggetti → "[object Object]". Gli array non passano di
// qui (vedi validateField).
func jsString(raw json.RawMessage) string {
	switch kindOf(raw) {
	case kindString:
		s, _ := stringOf(raw)
		return s
	case kindBool:
		return string(bytes.TrimSpace(raw))
	case kindNumber:
		f, _ := numberOf(raw)
		return jsNumberString(f)
	case kindObject:
		return "[object Object]"
	}
	return ""
}

// jsNumberString formatta un numero come Number.prototype.toString per i
// casi comuni.
func jsNumberString(f float64) string {
	if f == 0 {
		return "0"
	}
	if f == math.Trunc(f) && math.Abs(f) < 1e21 {
		return strconv.FormatFloat(f, 'f', -1, 64)
	}
	s := strconv.FormatFloat(f, 'g', -1, 64)
	s = strings.Replace(s, "e-0", "e-", 1)
	s = strings.Replace(s, "e+0", "e+", 1)
	return s
}

// jsTruthy è la verità di JavaScript (`x || fallback`).
func jsTruthy(raw json.RawMessage) bool {
	switch kindOf(raw) {
	case kindAbsent, kindNull:
		return false
	case kindString:
		s, _ := stringOf(raw)
		return s != ""
	case kindBool:
		return string(bytes.TrimSpace(raw)) == "true"
	case kindNumber:
		f, _ := numberOf(raw)
		return f != 0 && !math.IsNaN(f)
	}
	return true
}

// jsNumber è Number(x) di JavaScript per i valori di un corpo JSON; ok=false
// per NaN.
func jsNumber(raw json.RawMessage) (float64, bool) {
	switch kindOf(raw) {
	case kindNull:
		return 0, true
	case kindBool:
		if string(bytes.TrimSpace(raw)) == "true" {
			return 1, true
		}
		return 0, true
	case kindNumber:
		return numberOf(raw)
	case kindString:
		s, _ := stringOf(raw)
		return parseJSNumber(s)
	case kindArray:
		var items []json.RawMessage
		if json.Unmarshal(raw, &items) != nil || len(items) > 1 {
			return 0, false
		}
		if len(items) == 0 {
			return 0, true
		}
		// Number([x]) = Number(String(x)).
		if k := kindOf(items[0]); k == kindObject || k == kindArray {
			return 0, false
		}
		return parseJSNumber(jsString(items[0]))
	}
	return 0, false
}

func parseJSNumber(s string) (float64, bool) {
	s = jsTrim(s)
	if s == "" {
		return 0, true
	}
	if len(s) > 2 && s[0] == '0' && (s[1] == 'x' || s[1] == 'X') {
		n, err := strconv.ParseUint(s[2:], 16, 64)
		return float64(n), err == nil
	}
	switch s {
	case "Infinity", "+Infinity":
		return math.Inf(1), true
	case "-Infinity":
		return math.Inf(-1), true
	}
	for _, c := range s {
		if (c < '0' || c > '9') && !strings.ContainsRune(".eE+-", c) {
			return 0, false
		}
	}
	f, err := strconv.ParseFloat(s, 64)
	var numErr *strconv.NumError
	if err != nil && !(errors.As(err, &numErr) && numErr.Err == strconv.ErrRange) {
		return 0, false
	}
	return f, true
}

// jsInteger è Number.isInteger(Number(x)): l'intero se lo è.
func jsInteger(raw json.RawMessage) (int64, bool) {
	f, ok := jsNumber(raw)
	if !ok || math.IsInf(f, 0) || f != math.Trunc(f) || math.Abs(f) > 1<<53 {
		return 0, false
	}
	return int64(f), true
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

// ---------------------------------------------------------------------------
// express-validator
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

// optionality di express-validator.
type optionality int

const (
	required     optionality = iota
	optional                 // .optional(): salta solo undefined
	optionalNull             // .optional({ nullable: true }): salta undefined e null
)

// validateField applica un validatore standard di express-validator: sui
// valori array ogni elemento è validato a sé (un array vuoto passa), ogni
// altro valore passa da toString.
func validateField(b body, path string, opt optionality, valid func(string) bool) []fieldError {
	raw := b[path]
	switch k := kindOf(raw); {
	case k == kindAbsent && opt != required:
		return nil
	case k == kindNull && opt == optionalNull:
		return nil
	case k == kindArray:
		var items []json.RawMessage
		_ = json.Unmarshal(raw, &items)
		var errs []fieldError
		for _, it := range items {
			ik := kindOf(it)
			s := jsString(it)
			if ik == kindArray {
				s = "" // toString di un array annidato: non può essere valido qui
			}
			if !valid(s) {
				errs = append(errs, newFieldError(path, it))
			}
		}
		return errs
	}
	if !valid(jsString(raw)) {
		return []fieldError{newFieldError(path, raw)}
	}
	return nil
}

// isInt è validator.isInt senza opzioni.
func isInt(s string) bool {
	if s == "" {
		return false
	}
	t := s
	if t[0] == '+' || t[0] == '-' {
		t = t[1:]
	}
	if t == "" {
		return false
	}
	if t == "0" {
		return true
	}
	if t[0] < '1' || t[0] > '9' {
		return false
	}
	for _, c := range t[1:] {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

func isIn(values ...string) func(string) bool {
	return func(s string) bool { return slices.Contains(values, s) }
}

// ---------------------------------------------------------------------------
// Istanti ISO 8601
// ---------------------------------------------------------------------------

// parseISO interpreta una data ISO 8601 di calendario, estesa (2026-12-10,
// 2026-12-10T08:30:00.000Z) o compatta (20261210T083000Z), con ora
// facoltativa (ore, minuti, secondi, frazioni; separatore T o spazio) e fuso
// facoltativo (Z, ±hh, ±hh:mm, ±hhmm). Senza fuso l'ora è locale a loc, come
// dayjs e Sequelize della 1.x che usano il fuso del processo.
//
// ok=false se la stringa non ha questa forma: è il controllo isISO8601 della
// 1.x, tranne le date per settimana (2026-W50) e ordinali (2026-344), che la
// 1.x accetta e qui non sono supportate (nessun client le usa). Le date fuori
// calendario (31 febbraio) slittano al giorno valido successivo, come dayjs.
func parseISO(s string, loc *time.Location) (time.Time, bool) {
	p := isoParser{s: s}
	t, ok := p.parse(loc)
	return t, ok && p.i == len(p.s)
}

type isoParser struct {
	s string
	i int
}

func (p *isoParser) digits(n int) (int, bool) {
	if p.i+n > len(p.s) {
		return 0, false
	}
	v := 0
	for _, c := range p.s[p.i : p.i+n] {
		if c < '0' || c > '9' {
			return 0, false
		}
		v = v*10 + int(c-'0')
	}
	p.i += n
	return v, true
}

func (p *isoParser) peek() byte {
	if p.i < len(p.s) {
		return p.s[p.i]
	}
	return 0
}

func (p *isoParser) accept(c byte) bool {
	if p.peek() == c {
		p.i++
		return true
	}
	return false
}

func (p *isoParser) parse(loc *time.Location) (time.Time, bool) {
	sign := 1
	if p.accept('-') {
		sign = -1
	} else {
		p.accept('+')
	}
	year, ok := p.digits(4)
	if !ok {
		return time.Time{}, false
	}
	year *= sign
	month, day := 1, 1
	if p.i < len(p.s) && p.peek() != 'T' && p.peek() != ' ' {
		ext := p.accept('-')
		if month, ok = p.digits(2); !ok || month < 1 || month > 12 {
			return time.Time{}, false
		}
		// Forma compatta: YYYYMM da solo non è ISO (si confonde con hhmmss).
		if p.i < len(p.s) && p.peek() != 'T' && p.peek() != ' ' {
			if ext && !p.accept('-') {
				return time.Time{}, false
			}
			if day, ok = p.digits(2); !ok || day < 1 || day > 31 {
				return time.Time{}, false
			}
		} else if !ext {
			return time.Time{}, false
		}
	}
	if p.i == len(p.s) {
		return time.Date(year, time.Month(month), day, 0, 0, 0, 0, loc), true
	}
	if !p.accept('T') && !p.accept(' ') {
		return time.Time{}, false
	}
	hour, ok := p.digits(2)
	if !ok || hour > 24 {
		return time.Time{}, false
	}
	minute, sec, nsec := 0, 0, 0
	colon := false
	if c := p.peek(); c == ':' || (c >= '0' && c <= '9') {
		colon = p.accept(':')
		if minute, ok = p.digits(2); !ok || minute > 59 {
			return time.Time{}, false
		}
		if c := p.peek(); (colon && c == ':') || (!colon && c >= '0' && c <= '9') {
			if colon {
				p.i++
			}
			if sec, ok = p.digits(2); !ok || sec > 59 {
				return time.Time{}, false
			}
		}
	}
	if hour == 24 && (minute != 0 || sec != 0) {
		return time.Time{}, false
	}
	if c := p.peek(); c == '.' || c == ',' {
		p.i++
		start := p.i
		for p.i < len(p.s) && p.s[p.i] >= '0' && p.s[p.i] <= '9' {
			p.i++
		}
		frac := p.s[start:p.i]
		if frac == "" {
			return time.Time{}, false
		}
		for len(frac) < 9 {
			frac += "0"
		}
		nsec, _ = strconv.Atoi(frac[:9])
	}
	zone := loc
	switch c := p.peek(); {
	case c == 'Z' || c == 'z':
		p.i++
		zone = time.UTC
	case c == '+' || c == '-':
		p.i++
		zh, ok := p.digits(2)
		if !ok || zh > 23 {
			return time.Time{}, false
		}
		zm := 0
		if p.i < len(p.s) {
			p.accept(':')
			if zm, ok = p.digits(2); !ok || zm > 59 {
				return time.Time{}, false
			}
		}
		off := zh*3600 + zm*60
		if c == '-' {
			off = -off
		}
		zone = time.FixedZone("", off)
	}
	return time.Date(year, time.Month(month), day, hour, minute, sec, nsec, zone), true
}
