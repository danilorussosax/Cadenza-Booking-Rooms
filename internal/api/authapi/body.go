package authapi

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

// readBody legge il corpo come i parser della 1.x (express.json ed
// express.urlencoded): restituisce i campi di primo livello come JSON grezzo.
//
//   - application/json: deve essere JSON valido (altrimenti 400); un valore
//     che non è un oggetto non ha campi;
//   - application/x-www-form-urlencoded: ogni campo diventa una stringa JSON;
//   - nessun corpo o altro Content-Type: nessun campo (req.body undefined).
//
// Oltre i 2 MB la risposta è 413, come il body parser.
func readBody(w http.ResponseWriter, r *http.Request) (map[string]json.RawMessage, error) {
	fields := map[string]json.RawMessage{}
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
		if len(bytes.TrimSpace(data)) == 0 {
			return fields, nil
		}
		if !json.Valid(data) {
			return nil, apierror.HTTP(http.StatusBadRequest, "Corpo della richiesta non valido: JSON malformato")
		}
		trimmed := bytes.TrimSpace(data)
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
		return fields, nil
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
	kindObject // oggetto o array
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
	case '{', '[':
		return kindObject
	}
	return kindNumber
}

// stringOf restituisce la stringa JSON (ok=false se non è una stringa).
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

// jsString converte un valore scalare come String(v) di JavaScript, cioè
// come il toString di express-validator prima di validare o sanificare.
// ok=false per oggetti e array.
func jsString(raw json.RawMessage) (string, bool) {
	switch kindOf(raw) {
	case kindString:
		return stringOf(raw)
	case kindBool:
		return string(bytes.TrimSpace(raw)), true
	case kindNumber:
		f, err := strconv.ParseFloat(string(bytes.TrimSpace(raw)), 64)
		if err != nil {
			return "", false
		}
		return jsNumberString(f), true
	case kindNull, kindAbsent:
		return "", true
	}
	return "", false
}

// jsNumberString formatta un numero come Number.prototype.toString per i
// casi comuni: interi senza decimali, notazione esponenziale da 1e21.
func jsNumberString(f float64) string {
	if f == 0 {
		return "0" // anche -0, come String(-0)
	}
	if f == math.Trunc(f) && math.Abs(f) < 1e21 {
		return strconv.FormatFloat(f, 'f', -1, 64)
	}
	s := strconv.FormatFloat(f, 'g', -1, 64)
	// Go scrive 1e+21 come JavaScript, ma 1e-07 dove JavaScript scrive 1e-7.
	s = strings.Replace(s, "e-0", "e-", 1)
	s = strings.Replace(s, "e+0", "e+", 1)
	return s
}

// jsTrim replica String.prototype.trim (e il trim di express-validator, che
// usa la classe \s di JavaScript): toglie gli spazi Unicode di JavaScript,
// compreso U+FEFF e senza U+0085, che invece unicode.IsSpace considera.
func jsTrim(s string) string {
	return strings.TrimFunc(s, isJSSpace)
}

func isJSSpace(r rune) bool {
	switch r {
	case 0x09, 0x0a, 0x0b, 0x0c, 0x0d, 0x20, 0xa0, 0x1680, 0x2028, 0x2029,
		0x202f, 0x205f, 0x3000, 0xfeff:
		return true
	}
	return r >= 0x2000 && r <= 0x200a
}
