package audit

// JSON con la semantica di JavaScript.
//
// La catena di hash della 1.x (models/AuditLog.js) dipende da come Node
// rappresenta e riserializza i valori JSON: numeri come double con il
// formato di Number.prototype.toString, stringhe come sequenze UTF-16 (anche
// con surrogati isolati, che JSON.parse accetta), chiavi ordinate per unità
// UTF-16 in stableStringify, proprietà con indice numerico prima delle altre
// in JSON.stringify. encoding/json non replica niente di tutto questo
// (escape di <, >, &, U+2028; numeri in un altro formato; surrogati isolati
// sostituiti da U+FFFD), quindi qui c'è un modello minimo dei valori JSON di
// JavaScript con parser e serializzatori propri.
//
// Le stringhe sono string Go in WTF-8: UTF-8 valido più, per i surrogati
// isolati, la loro codifica a 3 byte (ED A0 80 – ED BF BF). Così una stringa
// letta dal database della 1.x con "\ud83d" si riserializza identica.

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// Kind è il tipo di un valore JSON.
type Kind uint8

// Tipi dei valori JSON.
const (
	Null Kind = iota
	Bool
	Number
	String
	Array
	Object
)

// Value è un valore JSON con la semantica di JavaScript. Lo zero è null.
type Value struct {
	Kind Kind
	Bool bool
	Num  float64
	Str  string   // WTF-8
	Arr  []Value  // Array
	Obj  []Member // Object: chiavi uniche, in ordine di inserimento
}

// Member è una proprietà di un oggetto.
type Member struct {
	Key string // WTF-8
	Val Value
}

// Costruttori.
func jsNull() Value             { return Value{} }
func jsString(s string) Value   { return Value{Kind: String, Str: s} }
func jsNumber(f float64) Value  { return Value{Kind: Number, Num: f} }
func jsObject(m []Member) Value { return Value{Kind: Object, Obj: m} }

// Get restituisce la proprietà key di un oggetto.
func (v Value) Get(key string) (Value, bool) {
	if v.Kind != Object {
		return Value{}, false
	}
	for _, m := range v.Obj {
		if m.Key == key {
			return m.Val, true
		}
	}
	return Value{}, false
}

// set imposta la proprietà key: una chiave già presente mantiene la sua
// posizione e prende il nuovo valore, come l'assegnazione in JavaScript
// (e JSON.parse con le chiavi duplicate).
func (v *Value) set(key string, val Value) {
	for i := range v.Obj {
		if v.Obj[i].Key == key {
			v.Obj[i].Val = val
			return
		}
	}
	v.Obj = append(v.Obj, Member{Key: key, Val: val})
}

// truthy replica la conversione a booleano di JavaScript.
func (v Value) truthy() bool {
	switch v.Kind {
	case Null:
		return false
	case Bool:
		return v.Bool
	case Number:
		return v.Num != 0 && !math.IsNaN(v.Num)
	case String:
		return v.Str != ""
	}
	return true // oggetti e array, anche vuoti
}

// ---------------------------------------------------------------------------
// Parser (JSON.parse)
// ---------------------------------------------------------------------------

// errSyntax è un JSON non valido per JSON.parse.
var errSyntax = errors.New("audit: JSON non valido")

// ParseJSON legge un documento JSON come JSON.parse: stesso insieme di
// documenti accettati, numeri come double, chiavi duplicate con l'ultimo
// valore nella posizione della prima. I byte non UTF-8 diventano U+FFFD (come
// la decodifica UTF-8 del body parser della 1.x); un BOM iniziale è ignorato.
func ParseJSON(data []byte) (Value, error) {
	p := parser{s: data}
	if len(p.s) >= 3 && p.s[0] == 0xEF && p.s[1] == 0xBB && p.s[2] == 0xBF {
		p.i = 3
	}
	p.ws()
	v, err := p.value(0)
	if err != nil {
		return Value{}, err
	}
	p.ws()
	if p.i != len(p.s) {
		return Value{}, errSyntax
	}
	return v, nil
}

// maxDepth limita l'annidamento: oltre, il documento è rifiutato invece di
// consumare stack (V8 ha un limite simile).
const maxDepth = 512

type parser struct {
	s []byte
	i int
}

func (p *parser) ws() {
	for p.i < len(p.s) {
		switch p.s[p.i] {
		case ' ', '\t', '\n', '\r':
			p.i++
		default:
			return
		}
	}
}

func (p *parser) value(depth int) (Value, error) {
	if depth > maxDepth || p.i >= len(p.s) {
		return Value{}, errSyntax
	}
	switch c := p.s[p.i]; {
	case c == '{':
		return p.object(depth)
	case c == '[':
		return p.array(depth)
	case c == '"':
		s, err := p.str()
		return jsString(s), err
	case c == '-' || (c >= '0' && c <= '9'):
		return p.number()
	case p.lit("true"):
		return Value{Kind: Bool, Bool: true}, nil
	case p.lit("false"):
		return Value{Kind: Bool}, nil
	case p.lit("null"):
		return jsNull(), nil
	}
	return Value{}, errSyntax
}

func (p *parser) lit(word string) bool {
	if strings.HasPrefix(string(p.s[p.i:min(len(p.s), p.i+len(word))]), word) {
		p.i += len(word)
		return true
	}
	return false
}

func (p *parser) object(depth int) (Value, error) {
	p.i++ // {
	v := jsObject(nil)
	p.ws()
	if p.i < len(p.s) && p.s[p.i] == '}' {
		p.i++
		return v, nil
	}
	for {
		p.ws()
		if p.i >= len(p.s) || p.s[p.i] != '"' {
			return Value{}, errSyntax
		}
		k, err := p.str()
		if err != nil {
			return Value{}, err
		}
		p.ws()
		if p.i >= len(p.s) || p.s[p.i] != ':' {
			return Value{}, errSyntax
		}
		p.i++
		p.ws()
		val, err := p.value(depth + 1)
		if err != nil {
			return Value{}, err
		}
		v.set(k, val)
		p.ws()
		if p.i >= len(p.s) {
			return Value{}, errSyntax
		}
		switch p.s[p.i] {
		case ',':
			p.i++
		case '}':
			p.i++
			return v, nil
		default:
			return Value{}, errSyntax
		}
	}
}

func (p *parser) array(depth int) (Value, error) {
	p.i++ // [
	v := Value{Kind: Array, Arr: []Value{}}
	p.ws()
	if p.i < len(p.s) && p.s[p.i] == ']' {
		p.i++
		return v, nil
	}
	for {
		p.ws()
		val, err := p.value(depth + 1)
		if err != nil {
			return Value{}, err
		}
		v.Arr = append(v.Arr, val)
		p.ws()
		if p.i >= len(p.s) {
			return Value{}, errSyntax
		}
		switch p.s[p.i] {
		case ',':
			p.i++
		case ']':
			p.i++
			return v, nil
		default:
			return Value{}, errSyntax
		}
	}
}

func (p *parser) number() (Value, error) {
	start := p.i
	if p.s[p.i] == '-' {
		p.i++
	}
	digits := func() int {
		n := 0
		for p.i < len(p.s) && p.s[p.i] >= '0' && p.s[p.i] <= '9' {
			p.i++
			n++
		}
		return n
	}
	switch {
	case p.i < len(p.s) && p.s[p.i] == '0':
		p.i++
	case digits() == 0:
		return Value{}, errSyntax
	}
	if p.i < len(p.s) && p.s[p.i] == '.' {
		p.i++
		if digits() == 0 {
			return Value{}, errSyntax
		}
	}
	if p.i < len(p.s) && (p.s[p.i] == 'e' || p.s[p.i] == 'E') {
		p.i++
		if p.i < len(p.s) && (p.s[p.i] == '+' || p.s[p.i] == '-') {
			p.i++
		}
		if digits() == 0 {
			return Value{}, errSyntax
		}
	}
	// ParseFloat arrotonda correttamente come V8; oltre il massimo dà ±Inf
	// (in JavaScript Infinity) con ErrRange, che qui non è un errore.
	f, err := strconv.ParseFloat(string(p.s[start:p.i]), 64)
	if err != nil && !errors.Is(err, strconv.ErrRange) {
		return Value{}, errSyntax
	}
	return jsNumber(f), nil
}

// str legge una stringa JSON e la restituisce in WTF-8.
func (p *parser) str() (string, error) {
	p.i++ // "
	var b strings.Builder
	for {
		if p.i >= len(p.s) {
			return "", errSyntax
		}
		c := p.s[p.i]
		switch {
		case c == '"':
			p.i++
			return b.String(), nil
		case c < 0x20:
			return "", errSyntax
		case c == '\\':
			if err := p.escape(&b); err != nil {
				return "", err
			}
		case c < utf8.RuneSelf:
			b.WriteByte(c)
			p.i++
		default:
			r, size := utf8.DecodeRune(p.s[p.i:])
			b.WriteRune(r) // RuneError per i byte non validi: U+FFFD
			p.i += size
		}
	}
}

func (p *parser) escape(b *strings.Builder) error {
	p.i++ // backslash
	if p.i >= len(p.s) {
		return errSyntax
	}
	c := p.s[p.i]
	p.i++
	switch c {
	case '"', '\\', '/':
		b.WriteByte(c)
	case 'b':
		b.WriteByte('\b')
	case 'f':
		b.WriteByte('\f')
	case 'n':
		b.WriteByte('\n')
	case 'r':
		b.WriteByte('\r')
	case 't':
		b.WriteByte('\t')
	case 'u':
		u, ok := p.hex4()
		if !ok {
			return errSyntax
		}
		// Una coppia di surrogati scritta come due escape forma un solo
		// carattere; un surrogato isolato resta tale (WTF-8).
		if utf16.IsSurrogate(rune(u)) && u < 0xDC00 && p.i+1 < len(p.s) && p.s[p.i] == '\\' && p.s[p.i+1] == 'u' {
			save := p.i
			p.i += 2
			if lo, ok := p.hex4(); ok && lo >= 0xDC00 && lo <= 0xDFFF {
				b.WriteRune(utf16.DecodeRune(rune(u), rune(lo)))
				return nil
			}
			p.i = save
		}
		writeUnit(b, u)
	default:
		return errSyntax
	}
	return nil
}

func (p *parser) hex4() (uint16, bool) {
	if p.i+4 > len(p.s) {
		return 0, false
	}
	n, err := strconv.ParseUint(string(p.s[p.i:p.i+4]), 16, 16)
	if err != nil {
		return 0, false
	}
	p.i += 4
	return uint16(n), true
}

// ---------------------------------------------------------------------------
// Stringhe UTF-16 in WTF-8
// ---------------------------------------------------------------------------

// writeUnit scrive una singola unità UTF-16: i surrogati con la codifica
// WTF-8 a 3 byte, il resto in UTF-8.
func writeUnit(b *strings.Builder, u uint16) {
	if utf16.IsSurrogate(rune(u)) {
		b.WriteByte(0xE0 | byte(u>>12))
		b.WriteByte(0x80 | byte(u>>6)&0x3F)
		b.WriteByte(0x80 | byte(u)&0x3F)
		return
	}
	b.WriteRune(rune(u))
}

// nextUnit decodifica il prossimo carattere di s (WTF-8): il punto di codice
// o il surrogato isolato e la sua lunghezza in byte.
func nextUnit(s string) (r rune, size int) {
	if len(s) >= 3 && s[0] == 0xED && s[1] >= 0xA0 && s[1] <= 0xBF && s[2] >= 0x80 && s[2] <= 0xBF {
		return rune(0xD000) | rune(s[1]&0x3F)<<6 | rune(s[2]&0x3F), 3
	}
	return utf8.DecodeRuneInString(s)
}

// toUnits converte s in unità UTF-16.
func toUnits(s string) []uint16 {
	out := make([]uint16, 0, len(s))
	for len(s) > 0 {
		r, size := nextUnit(s)
		s = s[size:]
		if r >= 0x10000 {
			hi, lo := utf16.EncodeRune(r)
			out = append(out, uint16(hi), uint16(lo))
			continue
		}
		out = append(out, uint16(r))
	}
	return out
}

// fromUnits ricompone una stringa WTF-8 da unità UTF-16.
func fromUnits(u []uint16) string {
	var b strings.Builder
	for i := 0; i < len(u); i++ {
		c := u[i]
		if c >= 0xD800 && c < 0xDC00 && i+1 < len(u) && u[i+1] >= 0xDC00 && u[i+1] <= 0xDFFF {
			b.WriteRune(utf16.DecodeRune(rune(c), rune(u[i+1])))
			i++
			continue
		}
		writeUnit(&b, c)
	}
	return b.String()
}

// UTF16Len è la length di una stringa JavaScript.
func UTF16Len(s string) int {
	n := 0
	for len(s) > 0 {
		r, size := nextUnit(s)
		s = s[size:]
		if r >= 0x10000 {
			n += 2
		} else {
			n++
		}
	}
	return n
}

// SliceUTF16 è s.slice(0, n) di JavaScript: può spezzare una coppia di
// surrogati e lasciarne uno isolato, come fa la 1.x.
func SliceUTF16(s string, n int) string {
	if UTF16Len(s) <= n {
		return s
	}
	return fromUnits(toUnits(s)[:n])
}

// compareUTF16 confronta come l'ordinamento predefinito di Array.prototype.sort
// sulle stringhe: per unità UTF-16, non per punto di codice.
func compareUTF16(a, b string) int {
	ua, ub := toUnits(a), toUnits(b)
	for i := 0; i < len(ua) && i < len(ub); i++ {
		if ua[i] != ub[i] {
			if ua[i] < ub[i] {
				return -1
			}
			return 1
		}
	}
	return len(ua) - len(ub)
}

// ---------------------------------------------------------------------------
// Serializzazione (JSON.stringify e stableStringify della 1.x)
// ---------------------------------------------------------------------------

// Stringify è JSON.stringify(v): compatto, proprietà nell'ordine di
// JavaScript (prima le chiavi indice di array in ordine numerico, poi le
// altre in ordine di inserimento).
func Stringify(v Value) string {
	var b strings.Builder
	writeJSON(&b, v, false)
	return b.String()
}

// StableStringify è stableStringify di models/AuditLog.js: come
// JSON.stringify ma con le chiavi di ogni oggetto in ordine (UTF-16).
func StableStringify(v Value) string {
	var b strings.Builder
	writeJSON(&b, v, true)
	return b.String()
}

func writeJSON(b *strings.Builder, v Value, stable bool) {
	switch v.Kind {
	case Null:
		b.WriteString("null")
	case Bool:
		b.WriteString(strconv.FormatBool(v.Bool))
	case Number:
		if math.IsNaN(v.Num) || math.IsInf(v.Num, 0) {
			b.WriteString("null")
		} else {
			b.WriteString(NumberToString(v.Num))
		}
	case String:
		quote(b, v.Str)
	case Array:
		b.WriteByte('[')
		for i, x := range v.Arr {
			if i > 0 {
				b.WriteByte(',')
			}
			writeJSON(b, x, stable)
		}
		b.WriteByte(']')
	case Object:
		members := orderedMembers(v.Obj, stable)
		b.WriteByte('{')
		for i, m := range members {
			if i > 0 {
				b.WriteByte(',')
			}
			quote(b, m.Key)
			b.WriteByte(':')
			writeJSON(b, m.Val, stable)
		}
		b.WriteByte('}')
	}
}

// orderedMembers restituisce le proprietà nell'ordine di Object.keys
// (stable=false) o ordinate per chiave (stable=true).
func orderedMembers(ms []Member, stable bool) []Member {
	out := make([]Member, len(ms))
	copy(out, ms)
	if stable {
		sort.SliceStable(out, func(i, j int) bool { return compareUTF16(out[i].Key, out[j].Key) < 0 })
		return out
	}
	sort.SliceStable(out, func(i, j int) bool {
		ai, aok := arrayIndex(out[i].Key)
		bi, bok := arrayIndex(out[j].Key)
		switch {
		case aok && bok:
			return ai < bi
		case aok != bok:
			return aok
		}
		return false
	})
	return out
}

// arrayIndex dice se k è un indice di array (forma canonica di un intero
// 0 ≤ n < 2³²−1): in JavaScript queste proprietà precedono le altre.
func arrayIndex(k string) (uint32, bool) {
	if k == "" || len(k) > 10 || (len(k) > 1 && k[0] == '0') {
		return 0, false
	}
	n, err := strconv.ParseUint(k, 10, 32)
	if err != nil || n == math.MaxUint32 {
		return 0, false
	}
	return uint32(n), true
}

const hexDigits = "0123456789abcdef"

// quote scrive s come stringa JSON con gli escape di JSON.stringify
// (well-formed JSON.stringify di ES2019): solo ", \, i caratteri di
// controllo e i surrogati isolati; tutto il resto letterale.
func quote(b *strings.Builder, s string) {
	b.WriteByte('"')
	for len(s) > 0 {
		r, size := nextUnit(s)
		raw := s[:size]
		s = s[size:]
		switch {
		case r == '"':
			b.WriteString(`\"`)
		case r == '\\':
			b.WriteString(`\\`)
		case r == '\b':
			b.WriteString(`\b`)
		case r == '\f':
			b.WriteString(`\f`)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\r':
			b.WriteString(`\r`)
		case r == '\t':
			b.WriteString(`\t`)
		case r < 0x20 || (r >= 0xD800 && r <= 0xDFFF):
			b.WriteString(`\u`)
			b.WriteByte(hexDigits[r>>12&0xF])
			b.WriteByte(hexDigits[r>>8&0xF])
			b.WriteByte(hexDigits[r>>4&0xF])
			b.WriteByte(hexDigits[r&0xF])
		case r == utf8.RuneError && size == 1:
			b.WriteString("�") // byte non valido (non capita con ParseJSON)
		default:
			b.WriteString(raw)
		}
	}
	b.WriteByte('"')
}

// NumberToString è Number.prototype.toString() in base 10 (ECMA-262
// Number::toString): cifre minime che identificano il double, notazione
// esponenziale sotto 1e-6 e da 1e21 in su.
func NumberToString(f float64) string {
	switch {
	case math.IsNaN(f):
		return "NaN"
	case math.IsInf(f, 1):
		return "Infinity"
	case math.IsInf(f, -1):
		return "-Infinity"
	case f == 0:
		return "0" // anche -0
	}
	sign := ""
	if f < 0 {
		sign, f = "-", -f
	}
	e := strconv.FormatFloat(f, 'e', -1, 64) // d.ddde±XX, cifre minime
	mant, expStr, _ := strings.Cut(e, "e")
	digits := strings.Replace(mant, ".", "", 1)
	exp, err := strconv.Atoi(expStr)
	if err != nil {
		panic(fmt.Sprintf("audit: formato inatteso %q", e))
	}
	k, n := len(digits), exp+1
	var out string
	switch {
	case k <= n && n <= 21:
		out = digits + strings.Repeat("0", n-k)
	case 0 < n && n <= 21:
		out = digits[:n] + "." + digits[n:]
	case -6 < n && n <= 0:
		out = "0." + strings.Repeat("0", -n) + digits
	default:
		es := "+"
		if n-1 < 0 {
			es = "-"
		}
		ae := n - 1
		if ae < 0 {
			ae = -ae
		}
		if k == 1 {
			out = digits + "e" + es + strconv.Itoa(ae)
		} else {
			out = digits[:1] + "." + digits[1:] + "e" + es + strconv.Itoa(ae)
		}
	}
	return sign + out
}

// Costruttori esportati, per comporre risposte serializzate come in Node.

// NullValue è null.
func NullValue() Value { return jsNull() }

// StringValue è una stringa (UTF-8 o WTF-8).
func StringValue(s string) Value { return jsString(s) }

// NumberValue è un numero.
func NumberValue(f float64) Value { return jsNumber(f) }

// BoolValue è un booleano.
func BoolValue(b bool) Value { return Value{Kind: Bool, Bool: b} }

// ArrayValue è un array.
func ArrayValue(vals ...Value) Value {
	if vals == nil {
		vals = []Value{}
	}
	return Value{Kind: Array, Arr: vals}
}

// ObjectValue è un oggetto con le proprietà nell'ordine dato (una chiave
// ripetuta prende l'ultimo valore).
func ObjectValue(members ...Member) Value {
	v := jsObject(nil)
	for _, m := range members {
		v.set(m.Key, m.Val)
	}
	return v
}
