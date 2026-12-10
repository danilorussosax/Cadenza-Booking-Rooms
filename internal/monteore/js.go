package monteore

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"math/big"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf16"
)

// Questo file riproduce le semantiche JavaScript da cui dipendono esiti e
// messaggi della 1.x quando lavora su valori arrivati dal corpo della
// richiesta o da colonne JSON (operazioni delle variazioni, assegnazioni,
// motivazioni, snapshot del contratto): verità, String(), Number(),
// Number.isInteger, uguaglianza stretta, JSON.parse/JSON.stringify con
// l'ordine delle chiavi degli oggetti JavaScript, slice e trim sulle unità
// UTF-16, toFixed e Math.round.

// Object è un oggetto JavaScript nato da JSON.parse: conserva l'ordine delle
// chiavi come lo enumera JavaScript (prima le chiavi che sono indici di
// array, in ordine crescente, poi le altre nell'ordine di inserimento).
type Object struct {
	keys []string
	vals map[string]any
}

// NewObject crea un oggetto con le coppie chiave/valore indicate, in ordine.
func NewObject(kv ...any) *Object {
	o := &Object{vals: map[string]any{}}
	for i := 0; i+1 < len(kv); i += 2 {
		o.Set(kv[i].(string), kv[i+1])
	}
	return o
}

// Get restituisce il valore della chiave (nil, false se assente).
func (o *Object) Get(k string) (any, bool) {
	if o == nil {
		return nil, false
	}
	v, ok := o.vals[k]
	return v, ok
}

// Set assegna una chiave mantenendo la posizione se esiste già.
func (o *Object) Set(k string, v any) {
	if _, ok := o.vals[k]; !ok {
		o.keys = append(o.keys, k)
		o.sortIndexKeys()
	}
	o.vals[k] = v
}

// Keys restituisce le chiavi nell'ordine di enumerazione di JavaScript.
func (o *Object) Keys() []string { return append([]string(nil), o.keys...) }

// Clone copia l'oggetto in superficie ({...o}).
func (o *Object) Clone() *Object {
	c := &Object{keys: append([]string(nil), o.keys...), vals: make(map[string]any, len(o.vals))}
	for k, v := range o.vals {
		c.vals[k] = v
	}
	return c
}

// arrayIndex dice se k è un indice di array canonico (0 … 2^32-2).
func arrayIndex(k string) (uint64, bool) {
	if k == "" || (len(k) > 1 && k[0] == '0') {
		return 0, false
	}
	n, err := strconv.ParseUint(k, 10, 64)
	if err != nil || n >= math.MaxUint32 {
		return 0, false
	}
	return n, true
}

func (o *Object) sortIndexKeys() {
	sort.SliceStable(o.keys, func(i, j int) bool {
		a, ai := arrayIndex(o.keys[i])
		b, bi := arrayIndex(o.keys[j])
		switch {
		case ai && bi:
			return a < b
		case ai:
			return true
		}
		return false
	})
}

// MarshalJSON scrive l'oggetto come JSON.stringify.
func (o *Object) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	writeJS(&b, o)
	return b.Bytes(), nil
}

// ParseJS è JSON.parse: oggetti come *Object, array come []any, numeri come
// float64, poi string, bool e nil (null).
func ParseJS(raw []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	v, err := parseJSValue(dec)
	if err != nil {
		return nil, err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("monteore: JSON con dati in eccesso")
	}
	return v, nil
}

func parseJSValue(dec *json.Decoder) (any, error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	switch t := tok.(type) {
	case json.Delim:
		switch t {
		case '{':
			o := &Object{vals: map[string]any{}}
			for dec.More() {
				kt, err := dec.Token()
				if err != nil {
					return nil, err
				}
				k, _ := kt.(string)
				v, err := parseJSValue(dec)
				if err != nil {
					return nil, err
				}
				o.Set(k, v)
			}
			if _, err := dec.Token(); err != nil {
				return nil, err
			}
			return o, nil
		case '[':
			arr := []any{}
			for dec.More() {
				v, err := parseJSValue(dec)
				if err != nil {
					return nil, err
				}
				arr = append(arr, v)
			}
			if _, err := dec.Token(); err != nil {
				return nil, err
			}
			return arr, nil
		}
		return nil, fmt.Errorf("monteore: delimitatore inatteso %v", t)
	case json.Number:
		f, _ := strconv.ParseFloat(string(t), 64) // fuori intervallo: ±Inf come JavaScript
		return f, nil
	default:
		return t, nil // string, bool, nil
	}
}

// StringifyJS è JSON.stringify(v). I valori non rappresentabili (NaN,
// ±Infinity) diventano null come in JavaScript.
func StringifyJS(v any) string {
	var b bytes.Buffer
	writeJS(&b, v)
	return b.String()
}

// normalizeJSON è JSON.stringify(JSON.parse(raw)): la forma con cui
// Sequelize salva una colonna JSON. nil se raw è vuoto o non valido.
func normalizeJSON(raw []byte) []byte {
	if len(raw) == 0 {
		return nil
	}
	v, err := ParseJS(raw)
	if err != nil {
		return nil
	}
	return []byte(StringifyJS(v))
}

func writeJS(b *bytes.Buffer, v any) {
	switch t := v.(type) {
	case nil:
		b.WriteString("null")
	case bool:
		b.WriteString(strconv.FormatBool(t))
	case float64:
		if math.IsNaN(t) || math.IsInf(t, 0) {
			b.WriteString("null")
		} else {
			b.WriteString(jsNumString(t))
		}
	case int:
		b.WriteString(strconv.Itoa(t))
	case int32:
		b.WriteString(strconv.FormatInt(int64(t), 10))
	case int64:
		b.WriteString(strconv.FormatInt(t, 10))
	case string:
		writeJSString(b, t)
	case []any:
		b.WriteByte('[')
		for i, e := range t {
			if i > 0 {
				b.WriteByte(',')
			}
			writeJS(b, e)
		}
		b.WriteByte(']')
	case *Object:
		if t == nil {
			b.WriteString("null")
			return
		}
		b.WriteByte('{')
		for i, k := range t.keys {
			if i > 0 {
				b.WriteByte(',')
			}
			writeJSString(b, k)
			b.WriteByte(':')
			writeJS(b, t.vals[k])
		}
		b.WriteByte('}')
	case json.RawMessage:
		if n := normalizeJSON(t); n != nil {
			b.Write(n)
		} else {
			b.WriteString("null")
		}
	default:
		// Tipi Go (struct con tag json): passano da encoding/json e poi dalla
		// normalizzazione, così l'uscita è comunque quella di JSON.stringify.
		raw, err := json.Marshal(t)
		if err != nil {
			b.WriteString("null")
			return
		}
		b.Write(normalizeJSON(raw))
	}
}

func writeJSString(b *bytes.Buffer, s string) {
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\b':
			b.WriteString(`\b`)
		case '\f':
			b.WriteString(`\f`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			if r < 0x20 {
				fmt.Fprintf(b, `\u%04x`, r)
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('"')
}

// truthy è la verità di JavaScript.
func truthy(v any) bool {
	switch t := v.(type) {
	case nil:
		return false
	case bool:
		return t
	case float64:
		return t != 0 && !math.IsNaN(t)
	case string:
		return t != ""
	}
	return true
}

// jsString è String(v).
func jsString(v any) string {
	switch t := v.(type) {
	case nil:
		return "null"
	case bool:
		return strconv.FormatBool(t)
	case float64:
		return jsNumString(t)
	case string:
		return t
	case []any:
		parts := make([]string, len(t))
		for i, e := range t {
			if e != nil {
				parts[i] = jsString(e)
			}
		}
		return strings.Join(parts, ",")
	case *Object:
		return "[object Object]"
	}
	return fmt.Sprint(v)
}

// jsToNumber è Number(v).
func jsToNumber(v any) float64 {
	switch t := v.(type) {
	case nil:
		return 0
	case bool:
		if t {
			return 1
		}
		return 0
	case float64:
		return t
	case string:
		return jsNumber(t)
	case []any:
		return jsNumber(jsString(t))
	}
	return math.NaN()
}

// isInteger è Number.isInteger(v).
func isInteger(v any) bool {
	f, ok := v.(float64)
	return ok && !math.IsInf(f, 0) && !math.IsNaN(f) && f == math.Trunc(f)
}

// strictEqualNumber è v === n per un numero n.
func strictEqualNumber(v any, n float64) bool {
	f, ok := v.(float64)
	return ok && f == n
}

// field è obj?.[k] su un valore qualunque: undefined (nil) se v non è un
// oggetto o la chiave manca.
func field(v any, k string) any {
	o, ok := v.(*Object)
	if !ok {
		return nil
	}
	x, _ := o.Get(k)
	return x
}

// jsSlice è s.slice(0, n) sulle unità UTF-16 di JavaScript. Una coppia di
// surrogati spezzata diventa U+FFFD, come la scrive node-postgres.
func jsSlice(s string, n int) string {
	units := utf16.Encode([]rune(s))
	if len(units) <= n {
		return s
	}
	return string(utf16.Decode(units[:n]))
}

// jsLen è s.length (unità UTF-16).
func jsLen(s string) int { return len(utf16.Encode([]rune(s))) }

// jsTrim è String.prototype.trim.
func jsTrim(s string) string { return strings.Trim(s, jsWhitespace) }

// jsTrimmedNonEmpty è !!String(v || ”).trim().
func jsTrimmedNonEmpty(v any) bool {
	if !truthy(v) {
		return false
	}
	return jsTrim(jsString(v)) != ""
}

var (
	jsDecimalRe = regexp.MustCompile(`^[+-]?(?:\d+\.?\d*|\.\d+)(?:[eE][+-]?\d+)?$`)
	jsHexRe     = regexp.MustCompile(`^0[xX][0-9a-fA-F]+$`)
	jsOctRe     = regexp.MustCompile(`^0[oO][0-7]+$`)
	jsBinRe     = regexp.MustCompile(`^0[bB][01]+$`)
)

// jsWhitespace sono WhiteSpace e LineTerminator di ECMAScript.
var jsWhitespace = string([]rune{
	0x09, 0x0a, 0x0b, 0x0c, 0x0d, 0x20, 0xa0, 0x1680,
	0x2000, 0x2001, 0x2002, 0x2003, 0x2004, 0x2005, 0x2006, 0x2007, 0x2008, 0x2009, 0x200a,
	0x2028, 0x2029, 0x202f, 0x205f, 0x3000, 0xfeff,
})

// jsNumber è Number(s) per una stringa.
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

// jsRound è Math.round: all'intero più vicino, a metà verso +∞.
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

// jsToFixed è (x).toFixed(d): il valore esatto del double arrotondato a d
// decimali, a metà verso l'alto in modulo.
func jsToFixed(x float64, d int) string {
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
	f := new(big.Float).SetPrec(4096).SetFloat64(x)
	f.Mul(f, new(big.Float).SetPrec(4096).SetInt(new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(d)), nil)))
	f.Add(f, big.NewFloat(0.5))
	n, _ := f.Int(nil)
	digits := n.String()
	if d == 0 {
		return sign + digits
	}
	for len(digits) <= d {
		digits = "0" + digits
	}
	return sign + digits[:len(digits)-d] + "." + digits[len(digits)-d:]
}

// jsNumString è String(x) per un numero.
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
	s := strconv.FormatFloat(x, 'e', -1, 64)
	mant, exp, _ := strings.Cut(s, "e")
	sign := exp[0]
	exp = strings.TrimLeft(exp[1:], "0")
	if exp == "" {
		exp = "0"
	}
	return mant + "e" + string(sign) + exp
}
