package structureapi

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"slices"
	"strings"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
)

// pickAllowed della 1.x (lib/sanitize.js): whitelist dei campi assegnabili
// dagli admin, con coercizione e validazione del tipo. I campi fuori
// whitelist si scartano in silenzio; il primo campo non valido (nell'ordine
// della whitelist) interrompe con 400 e il suo codice; null su un campo non
// nullable si scarta.

type fieldType int

const (
	ftString fieldType = iota
	ftInteger
	ftBoolean
	ftEnum
	ftJSON
)

// fieldSpec è la regola di un campo della whitelist.
type fieldSpec struct {
	name      string
	typ       fieldType
	nullable  bool
	maxLength int // 0 = nessun limite (solo stringhe)
	min, max  *float64
	values    []string // enum
}

func bound(v float64) *float64 { return &v }

// picked è il valore coerciato di un campo: null, stringa, intero (anche
// fuori dagli INTEGER di PostgreSQL), booleano o JSON già serializzato come
// JSON.stringify.
type picked struct {
	null bool
	str  string
	num  float64
	b    bool
	json []byte
}

// pickedFields è il risultato di pickAllowed; un campo assente nella mappa
// non va toccato.
type pickedFields map[string]picked

// sanitizeError è la ValidationError di lib/sanitize.js: 400 con codice e
// campo ("field" al primo livello del corpo).
func sanitizeError(code apierror.Code, field, msg string) error {
	return apierror.New(code, msg, apierror.WithExtra("field", field))
}

// pickAllowed applica specs a b. Un corpo non oggetto (array) non dà campi.
func pickAllowed(b body, specs []fieldSpec) (pickedFields, error) {
	out := pickedFields{}
	for _, s := range specs {
		raw, ok := b[s.name]
		if !ok {
			continue
		}
		v, keep, err := coerceField(s, raw)
		if err != nil {
			return nil, err
		}
		if keep {
			out[s.name] = v
		}
	}
	return out, nil
}

func coerceField(s fieldSpec, raw json.RawMessage) (picked, bool, error) {
	switch kindOf(raw) {
	case kindAbsent:
		return picked{}, false, nil
	case kindNull:
		if s.nullable {
			return picked{null: true}, true, nil
		}
		return picked{}, false, nil
	}
	name := s.name
	switch s.typ {
	case ftString:
		str, ok := stringOf(raw)
		if !ok {
			return picked{}, false, sanitizeError(apierror.CodeInvalidType, name, fmt.Sprintf("Campo \"%s\" deve essere stringa", name))
		}
		if s.maxLength > 0 {
			str = jsSlice(str, s.maxLength)
		}
		return picked{str: str}, true, nil
	case ftInteger:
		n := jsNumber(raw)
		if math.IsNaN(n) || math.IsInf(n, 0) || n != math.Trunc(n) {
			return picked{}, false, sanitizeError(apierror.CodeInvalidType, name, fmt.Sprintf("Campo \"%s\" deve essere intero", name))
		}
		if s.min != nil && n < *s.min {
			return picked{}, false, sanitizeError(apierror.CodeOutOfRange, name, fmt.Sprintf("Campo \"%s\" minimo %s", name, jsNumberString(*s.min)))
		}
		if s.max != nil && n > *s.max {
			return picked{}, false, sanitizeError(apierror.CodeOutOfRange, name, fmt.Sprintf("Campo \"%s\" massimo %s", name, jsNumberString(*s.max)))
		}
		return picked{num: n}, true, nil
	case ftBoolean:
		if v, ok := boolOf(raw); ok {
			return picked{b: v}, true, nil
		}
		switch str, _ := stringOf(raw); str {
		case "true":
			return picked{b: true}, true, nil
		case "false":
			return picked{b: false}, true, nil
		}
		return picked{}, false, sanitizeError(apierror.CodeInvalidType, name, fmt.Sprintf("Campo \"%s\" deve essere boolean", name))
	case ftEnum:
		if str, ok := stringOf(raw); ok && slices.Contains(s.values, str) {
			return picked{str: str}, true, nil
		}
		return picked{}, false, sanitizeError(apierror.CodeInvalidEnum, name,
			fmt.Sprintf("Valore \"%s\" non valido per \"%s\". Ammessi: %s", jsToString(raw), name, strings.Join(s.values, ", ")))
	case ftJSON:
		js, err := jsonStringify(raw)
		if err != nil {
			return picked{}, false, apierror.HTTP(http.StatusBadRequest, msgMalformedJSON)
		}
		return picked{json: js}, true, nil
	}
	return picked{}, false, fmt.Errorf("structureapi: tipo di campo %d non gestito", s.typ)
}

// Setter dei campi scelti sulle colonne di una riga. Ognuno tocca la colonna
// solo se il campo c'è.

func (p pickedFields) setString(name string, dst *string) {
	if v, ok := p[name]; ok && !v.null {
		*dst = v.str
	}
}

// setStringNull imposta una colonna nullable (null → nil).
func (p pickedFields) setStringNull(name string, dst **string) {
	if v, ok := p[name]; ok {
		if v.null {
			*dst = nil
			return
		}
		s := v.str
		*dst = &s
	}
}

func (p pickedFields) setBool(name string, dst *bool) {
	if v, ok := p[name]; ok && !v.null {
		*dst = v.b
	}
}

func (p pickedFields) setBoolNull(name string, dst **bool) {
	if v, ok := p[name]; ok {
		if v.null {
			*dst = nil
			return
		}
		b := v.b
		*dst = &b
	}
}

// setInt32 imposta una colonna INTEGER NOT NULL. Un valore fuori
// dall'intervallo è l'errore 22003 di PostgreSQL nella 1.x (500).
func (p pickedFields) setInt32(name string, dst *int32) error {
	v, ok := p[name]
	if !ok || v.null {
		return nil
	}
	n, err := int32Of(name, v.num)
	if err != nil {
		return err
	}
	*dst = n
	return nil
}

func (p pickedFields) setInt32Null(name string, dst **int32) error {
	v, ok := p[name]
	if !ok {
		return nil
	}
	if v.null {
		*dst = nil
		return nil
	}
	n, err := int32Of(name, v.num)
	if err != nil {
		return err
	}
	*dst = &n
	return nil
}

func (p pickedFields) setJSON(name string, dst *[]byte) {
	if v, ok := p[name]; ok && !v.null {
		*dst = v.json
	}
}

// int32Of converte un intero JavaScript in INTEGER: fuori intervallo è un
// errore del database nella 1.x (500), qui un errore interno.
func int32Of(name string, f float64) (int32, error) {
	if f < math.MinInt32 || f > math.MaxInt32 {
		return 0, fmt.Errorf("structureapi: %s = %s fuori dall'intervallo di INTEGER", name, jsNumberString(f))
	}
	return int32(f), nil
}
