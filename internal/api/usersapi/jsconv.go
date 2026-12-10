package usersapi

import (
	"encoding/json"
	"errors"
	"math"
	"strconv"
	"strings"
	"unicode/utf16"
)

// Conversioni di JavaScript che servono solo a questo pacchetto (String(x),
// Number.parseInt, Number.parseFloat, lunghezze in unità UTF-16).

// jsToString è String(x) di JavaScript per un valore JSON: come jsString,
// ma null vale "null" e un array è la join con "," dei suoi elementi (null
// come stringa vuota).
func jsToString(raw json.RawMessage) string {
	switch kindOf(raw) {
	case kindNull:
		return "null"
	case kindAbsent:
		return "undefined"
	case kindArray:
		var items []json.RawMessage
		_ = json.Unmarshal(raw, &items)
		parts := make([]string, len(items))
		for i, it := range items {
			if kindOf(it) != kindNull {
				parts[i] = jsToString(it)
			}
		}
		return strings.Join(parts, ",")
	}
	return jsString(raw)
}

// isJSSpace dice se r è uno spazio per String.prototype.trim.
func isJSSpace(r rune) bool { return jsTrim(string(r)) == "" }

// jsParseInt è Number.parseInt(s, 10): spazi iniziali, segno facoltativo e
// cifre decimali, il resto ignorato. ok=false per NaN.
func jsParseInt(s string) (float64, bool) {
	s = strings.TrimLeftFunc(s, isJSSpace)
	neg := false
	if s != "" && (s[0] == '+' || s[0] == '-') {
		neg = s[0] == '-'
		s = s[1:]
	}
	end := 0
	for end < len(s) && s[end] >= '0' && s[end] <= '9' {
		end++
	}
	if end == 0 {
		return 0, false
	}
	f, _ := strconv.ParseFloat(s[:end], 64)
	if neg {
		f = -f
	}
	return f, true
}

// jsParseFloat è Number.parseFloat(s): il prefisso più lungo che sia un
// numero decimale (o Infinity), dopo gli spazi iniziali. ok=false per NaN.
func jsParseFloat(s string) (float64, bool) {
	s = strings.TrimLeftFunc(s, isJSSpace)
	i := 0
	if i < len(s) && (s[i] == '+' || s[i] == '-') {
		i++
	}
	if strings.HasPrefix(s[i:], "Infinity") {
		if s[0] == '-' {
			return math.Inf(-1), true
		}
		return math.Inf(1), true
	}
	digits := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
		digits++
	}
	if i < len(s) && s[i] == '.' {
		i++
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
			digits++
		}
	}
	if digits == 0 {
		return 0, false
	}
	end := i
	if i < len(s) && (s[i] == 'e' || s[i] == 'E') {
		j := i + 1
		if j < len(s) && (s[j] == '+' || s[j] == '-') {
			j++
		}
		k := j
		for k < len(s) && s[k] >= '0' && s[k] <= '9' {
			k++
		}
		if k > j {
			end = k
		}
	}
	f, err := strconv.ParseFloat(s[:end], 64)
	var numErr *strconv.NumError
	if err != nil && !(errors.As(err, &numErr) && numErr.Err == strconv.ErrRange) {
		return 0, false
	}
	return f, true
}

// utf16Len è la lunghezza di s in unità UTF-16 (String.prototype.length).
func utf16Len(s string) int {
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

// sliceUTF16 è s.slice(0, n): n unità UTF-16, senza spezzare una coppia
// surrogata a metà (JavaScript la spezzerebbe, PostgreSQL la rifiuterebbe).
func sliceUTF16(s string, n int) string {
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

// jsNumberOf è Number(x) con NaN come ok=false; per la stringa vuota e null
// vale 0, come in JavaScript.
func jsNumberOf(raw json.RawMessage) (float64, bool) {
	if kindOf(raw) == kindObject {
		return 0, false
	}
	return jsNumber(raw)
}
