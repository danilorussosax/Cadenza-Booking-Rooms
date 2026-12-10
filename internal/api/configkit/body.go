package configkit

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"math"
	"mime"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
)

// maxBodyBytes è il limit '2mb' di express.json nella 1.x.
const maxBodyBytes = 2 << 20

// Body sono i campi di primo livello del corpo come JSON grezzo (req.body
// della 1.x; campo assente = undefined).
type Body map[string]json.RawMessage

// Has dice se il campo è presente ('k' in body), anche se null.
func (b Body) Has(k string) bool {
	_, ok := b[k]
	return ok
}

// ReadBody legge il corpo come i parser della 1.x (express.json ed
// express.urlencoded): JSON non valido → 400, un JSON che non è un oggetto o
// nessun corpo → nessun campo (req.body = {}), oltre i 2 MB → 413.
func ReadBody(w http.ResponseWriter, r *http.Request) (Body, error) {
	fields := Body{}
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

// Query sono i parametri della query string come li dà il parser "simple"
// di Express 5: un valore → stringa, più valori → array di stringhe.
func Query(r *http.Request) Body {
	out := Body{}
	for k, v := range r.URL.Query() {
		var b []byte
		if len(v) == 1 {
			b, _ = json.Marshal(v[0])
		} else {
			b, _ = json.Marshal(v)
		}
		out[k] = b
	}
	return out
}

// Kind classifica un valore JSON grezzo.
type Kind int

// Tipi dei valori JSON (KindAbsent = undefined in JavaScript).
const (
	KindAbsent Kind = iota
	KindNull
	KindString
	KindNumber
	KindBool
	KindObject
	KindArray
)

// KindOf classifica raw.
func KindOf(raw json.RawMessage) Kind {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 {
		return KindAbsent
	}
	switch raw[0] {
	case 'n':
		return KindNull
	case '"':
		return KindString
	case 't', 'f':
		return KindBool
	case '{':
		return KindObject
	case '[':
		return KindArray
	}
	return KindNumber
}

// Nullish è `x == null` di JavaScript (null o undefined).
func Nullish(raw json.RawMessage) bool {
	k := KindOf(raw)
	return k == KindAbsent || k == KindNull
}

// StringOf restituisce la stringa se raw è una stringa JSON.
func StringOf(raw json.RawMessage) (string, bool) {
	if KindOf(raw) != KindString {
		return "", false
	}
	var s string
	if json.Unmarshal(raw, &s) != nil {
		return "", false
	}
	return s, true
}

// NumberOf restituisce il numero se raw è un numero JSON.
func NumberOf(raw json.RawMessage) (float64, bool) {
	if KindOf(raw) != KindNumber {
		return 0, false
	}
	f, err := strconv.ParseFloat(string(bytes.TrimSpace(raw)), 64)
	if err != nil {
		var numErr *strconv.NumError
		if errors.As(err, &numErr) && numErr.Err == strconv.ErrRange {
			return f, true // ±Infinity o 0, come JSON.parse
		}
		return 0, false
	}
	return f, true
}

// BoolOf restituisce il booleano se raw è true/false.
func BoolOf(raw json.RawMessage) (bool, bool) {
	if KindOf(raw) != KindBool {
		return false, false
	}
	return string(bytes.TrimSpace(raw)) == "true", true
}

// Items restituisce gli elementi di un array JSON.
func Items(raw json.RawMessage) ([]json.RawMessage, bool) {
	if KindOf(raw) != KindArray {
		return nil, false
	}
	var items []json.RawMessage
	if json.Unmarshal(raw, &items) != nil {
		return nil, false
	}
	return items, true
}

// ValidatorString converte un valore come il toString di express-validator:
// null/undefined → "", oggetti → "[object Object]", array → join con ",".
func ValidatorString(raw json.RawMessage) string {
	switch KindOf(raw) {
	case KindAbsent, KindNull:
		return ""
	case KindArray:
		return ToString(raw)
	}
	return ToString(raw)
}

// ToString è String(x) di JavaScript per un valore JSON: null → "null",
// undefined → "undefined", array → join con "," (null e undefined come
// stringa vuota), oggetti → "[object Object]".
func ToString(raw json.RawMessage) string {
	switch KindOf(raw) {
	case KindAbsent:
		return "undefined"
	case KindNull:
		return "null"
	case KindString:
		s, _ := StringOf(raw)
		return s
	case KindBool:
		return string(bytes.TrimSpace(raw))
	case KindNumber:
		f, _ := NumberOf(raw)
		return JSNumberString(f)
	case KindObject:
		return "[object Object]"
	case KindArray:
		items, _ := Items(raw)
		parts := make([]string, len(items))
		for i, it := range items {
			if !Nullish(it) {
				parts[i] = ToString(it)
			}
		}
		return strings.Join(parts, ",")
	}
	return ""
}

// Truthy è la verità di JavaScript.
func Truthy(raw json.RawMessage) bool {
	switch KindOf(raw) {
	case KindAbsent, KindNull:
		return false
	case KindString:
		s, _ := StringOf(raw)
		return s != ""
	case KindBool:
		b, _ := BoolOf(raw)
		return b
	case KindNumber:
		f, _ := NumberOf(raw)
		return f != 0 && !math.IsNaN(f)
	}
	return true
}

// Number è Number(x) di JavaScript per un valore JSON; ok=false per NaN
// (undefined, oggetti, stringhe non numeriche, array con più elementi).
func Number(raw json.RawMessage) (float64, bool) {
	switch KindOf(raw) {
	case KindNull:
		return 0, true
	case KindBool:
		b, _ := BoolOf(raw)
		if b {
			return 1, true
		}
		return 0, true
	case KindNumber:
		return NumberOf(raw)
	case KindString:
		s, _ := StringOf(raw)
		return ParseJSNumber(s)
	case KindArray:
		return ParseJSNumber(ToString(raw))
	}
	return 0, false
}

// ParseJSNumber è Number(s) per una stringa; ok=false per NaN.
func ParseJSNumber(s string) (float64, bool) {
	s = JSTrim(s)
	if s == "" {
		return 0, true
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
			return float64(n), err == nil
		}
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

// IsInteger è Number.isInteger(x): solo i numeri JSON interi (non le
// stringhe).
func IsInteger(raw json.RawMessage) (int64, bool) {
	f, ok := NumberOf(raw)
	if !ok || math.IsInf(f, 0) || f != math.Trunc(f) {
		return 0, false
	}
	return int64(f), true
}

// IsIntegerNumber è Number.isInteger(f).
func IsIntegerNumber(f float64) bool {
	return !math.IsNaN(f) && !math.IsInf(f, 0) && f == math.Trunc(f)
}

// JSTrim replica String.prototype.trim (e il trim di express-validator).
func JSTrim(s string) string {
	return strings.TrimFunc(s, IsJSSpace)
}

// IsJSSpace dice se r è uno spazio per String.prototype.trim e per \s delle
// espressioni regolari di JavaScript.
func IsJSSpace(r rune) bool {
	switch r {
	case 0x09, 0x0a, 0x0b, 0x0c, 0x0d, 0x20, 0xa0, 0x1680, 0x2028, 0x2029,
		0x202f, 0x205f, 0x3000, 0xfeff:
		return true
	}
	return r >= 0x2000 && r <= 0x200a
}

// JSNumberString formatta un numero come Number.prototype.toString.
func JSNumberString(f float64) string {
	switch {
	case math.IsNaN(f):
		return "NaN"
	case math.IsInf(f, 1):
		return "Infinity"
	case math.IsInf(f, -1):
		return "-Infinity"
	case f == 0:
		return "0"
	}
	neg := f < 0
	if neg {
		f = -f
	}
	// Cifre minime e esponente: d.ddddde±x.
	e := strconv.FormatFloat(f, 'e', -1, 64)
	mant, expStr, _ := strings.Cut(e, "e")
	digits := strings.Replace(mant, ".", "", 1)
	exp, _ := strconv.Atoi(expStr)
	k := len(digits)
	n := exp + 1 // posizione del punto decimale
	var s string
	switch {
	case k <= n && n <= 21:
		s = digits + strings.Repeat("0", n-k)
	case 0 < n && n <= 21:
		s = digits[:n] + "." + digits[n:]
	case -6 < n && n <= 0:
		s = "0." + strings.Repeat("0", -n) + digits
	default:
		sign := "+"
		if n-1 < 0 {
			sign = "-"
		}
		ex := n - 1
		if ex < 0 {
			ex = -ex
		}
		if k == 1 {
			s = digits + "e" + sign + strconv.Itoa(ex)
		} else {
			s = digits[:1] + "." + digits[1:] + "e" + sign + strconv.Itoa(ex)
		}
	}
	if neg {
		s = "-" + s
	}
	return s
}

// UTF16Len è la lunghezza di s in unità UTF-16 (String.prototype.length).
func UTF16Len(s string) int {
	n := 0
	for _, r := range s {
		if w := utf16.RuneLen(r); w > 0 {
			n += w
		} else {
			n++
		}
	}
	return n
}

// SliceUTF16 è s.slice(0, n): n unità UTF-16, senza spezzare una coppia
// surrogata a metà (JavaScript la spezzerebbe, PostgreSQL la rifiuterebbe).
func SliceUTF16(s string, n int) string {
	units := 0
	for i, r := range s {
		w := utf16.RuneLen(r)
		if w < 1 {
			w = 1
		}
		if units+w > n {
			return s[:i]
		}
		units += w
	}
	return s
}

// CompareJS confronta due stringhe come JavaScript (unità UTF-16).
func CompareJS(a, b string) int {
	ua, ub := utf16.Encode([]rune(a)), utf16.Encode([]rune(b))
	for i := 0; i < len(ua) && i < len(ub); i++ {
		if ua[i] != ub[i] {
			if ua[i] < ub[i] {
				return -1
			}
			return 1
		}
	}
	switch {
	case len(ua) < len(ub):
		return -1
	case len(ua) > len(ub):
		return 1
	}
	return 0
}

// SortJS ordina come Array.prototype.sort() senza comparatore (confronto
// delle stringhe in unità UTF-16).
func SortJS(ss []string) {
	sort.SliceStable(ss, func(i, j int) bool { return CompareJS(ss[i], ss[j]) < 0 })
}

// toPrimitive è ToPrimitive(x) di JavaScript per un valore JSON: oggetti e
// array diventano la loro stringa, gli altri restano com'erano.
func toPrimitive(raw json.RawMessage) json.RawMessage {
	switch KindOf(raw) {
	case KindObject, KindArray:
		b, _ := json.Marshal(ToString(raw))
		return b
	}
	return raw
}

// GreaterOrEqual è `a >= b` di JavaScript fra due valori JSON (confronto di
// stringhe se entrambi lo sono dopo ToPrimitive, altrimenti numerico).
func GreaterOrEqual(a, b json.RawMessage) bool {
	c, ok := compareJS(a, b)
	return ok && c >= 0
}

// Greater è `a > b` di JavaScript fra due valori JSON.
func Greater(a, b json.RawMessage) bool {
	c, ok := compareJS(a, b)
	return ok && c > 0
}

func compareJS(a, b json.RawMessage) (int, bool) {
	pa, pb := toPrimitive(a), toPrimitive(b)
	if sa, ok := StringOf(pa); ok {
		if sb, ok := StringOf(pb); ok {
			return CompareJS(sa, sb), true
		}
	}
	na, okA := Number(pa)
	nb, okB := Number(pb)
	if !okA || !okB || KindOf(pa) == KindAbsent || KindOf(pb) == KindAbsent {
		return 0, false
	}
	switch {
	case na < nb:
		return -1, true
	case na > nb:
		return 1, true
	}
	return 0, true
}

// JSON serializza v (per costruire valori grezzi nei test e negli handler).
func JSON(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}
