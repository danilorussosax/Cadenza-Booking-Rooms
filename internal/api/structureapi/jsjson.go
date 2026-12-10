package structureapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strconv"
	"unicode/utf8"
)

// jsonStringify riscrive un valore JSON grezzo come JSON.stringify(JSON.parse(x))
// di JavaScript, cioè come Sequelize lo salva in una colonna JSON: niente
// spazi, chiavi nell'ordine di prima comparsa (una chiave ripetuta tiene la
// posizione della prima e il valore dell'ultima), numeri come
// Number.prototype.toString, stringhe con gli escape minimi.
func jsonStringify(raw json.RawMessage) ([]byte, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	v, err := decodeOrdered(dec)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	writeJS(&buf, v)
	return buf.Bytes(), nil
}

// orderedObject è un oggetto JSON con l'ordine delle chiavi.
type orderedObject struct {
	keys   []string
	values map[string]any
}

func decodeOrdered(dec *json.Decoder) (any, error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	switch t := tok.(type) {
	case json.Delim:
		switch t {
		case '{':
			obj := &orderedObject{values: map[string]any{}}
			for dec.More() {
				kt, err := dec.Token()
				if err != nil {
					return nil, err
				}
				k, ok := kt.(string)
				if !ok {
					return nil, errors.New("chiave non stringa")
				}
				v, err := decodeOrdered(dec)
				if err != nil {
					return nil, err
				}
				if _, seen := obj.values[k]; !seen {
					obj.keys = append(obj.keys, k)
				}
				obj.values[k] = v
			}
			if _, err := dec.Token(); err != nil {
				return nil, err
			}
			return obj, nil
		case '[':
			arr := []any{}
			for dec.More() {
				v, err := decodeOrdered(dec)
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
		return nil, fmt.Errorf("delimitatore inatteso %v", t)
	}
	return tok, nil
}

func writeJS(buf *bytes.Buffer, v any) {
	switch x := v.(type) {
	case nil:
		buf.WriteString("null")
	case bool:
		buf.WriteString(strconv.FormatBool(x))
	case json.Number:
		f, err := strconv.ParseFloat(string(x), 64)
		if err != nil {
			var numErr *strconv.NumError
			if !errors.As(err, &numErr) || numErr.Err != strconv.ErrRange {
				buf.WriteString("null")
				return
			}
		}
		s := jsNumberString(f)
		if s == "Infinity" || s == "-Infinity" || s == "NaN" {
			s = "null" // JSON.stringify(Infinity)
		}
		buf.WriteString(s)
	case string:
		writeJSString(buf, x)
	case []any:
		buf.WriteByte('[')
		for i, it := range x {
			if i > 0 {
				buf.WriteByte(',')
			}
			writeJS(buf, it)
		}
		buf.WriteByte(']')
	case *orderedObject:
		buf.WriteByte('{')
		for i, k := range x.keys {
			if i > 0 {
				buf.WriteByte(',')
			}
			writeJSString(buf, k)
			buf.WriteByte(':')
			writeJS(buf, x.values[k])
		}
		buf.WriteByte('}')
	}
}

// writeJSString scrive una stringa come JSON.stringify: escape di ", \ e dei
// caratteri di controllo (\b \f \n \r \t, gli altri \u00xx), tutto il resto
// così com'è (anche U+2028/U+2029 e i caratteri non ASCII).
func writeJSString(buf *bytes.Buffer, s string) {
	const hex = "0123456789abcdef"
	buf.WriteByte('"')
	for i := 0; i < len(s); {
		c := s[i]
		if c >= utf8.RuneSelf {
			r, size := utf8.DecodeRuneInString(s[i:])
			buf.WriteRune(r) // una sequenza non valida diventa U+FFFD
			i += size
			continue
		}
		switch c {
		case '"':
			buf.WriteString(`\"`)
		case '\\':
			buf.WriteString(`\\`)
		case '\b':
			buf.WriteString(`\b`)
		case '\f':
			buf.WriteString(`\f`)
		case '\n':
			buf.WriteString(`\n`)
		case '\r':
			buf.WriteString(`\r`)
		case '\t':
			buf.WriteString(`\t`)
		default:
			if c < 0x20 {
				buf.WriteString(`\u00`)
				buf.WriteByte(hex[c>>4])
				buf.WriteByte(hex[c&0xf])
			} else {
				buf.WriteByte(c)
			}
		}
		i++
	}
	buf.WriteByte('"')
}

// jsonEqual è _.isEqual di lodash fra due valori JSON (il controllo "changed"
// di Sequelize): oggetti uguali a meno dell'ordine delle chiavi, numeri come
// double. Un JSON non valido è diverso da tutto.
func jsonEqual(a, b []byte) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	var va, vb any
	if json.Unmarshal(a, &va) != nil || json.Unmarshal(b, &vb) != nil {
		return false
	}
	return reflect.DeepEqual(va, vb)
}
