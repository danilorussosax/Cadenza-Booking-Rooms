package usersapi

// Lettura del corpo e conversioni di JavaScript, con la stessa semantica di
// internal/api/bookingsapi/body.go (copiate: lì non sono esportate). Le
// conversioni che servono solo qui sono in jsconv.go.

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
