package bookingtemplatesapi

import (
	"encoding/json"
	"math"
	"strings"
	"unicode/utf8"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/booking"
)

var bookingTypes = []string{
	booking.TypeStudioIndividuale, booking.TypeLezione, booking.TypeProva, booking.TypeConcerto, booking.TypeAltro,
}

// validateBody replica baseBodyValidators della 1.x, nell'ordine:
//
//	name            isString().trim().isLength({ min: 1, max: 100 })
//	roomId          isInt({ min: 1 })
//	dayOfWeek       isInt({ min: 0, max: 6 })
//	startMinutes    isInt({ min: 0, max: 1439 })
//	durationMinutes isInt({ min: 1, max: 1440 })
//	type            optional().isIn(TYPE_VALUES)
//	purpose         optional({ nullable: true }).isString().isLength({ max: 255 })
//	isFavorite      optional().isBoolean().toBoolean()
//
// Come express-validator, una catena non si ferma al primo errore: il nome
// assente dà due errori (isString senza value, isLength con value "", il
// valore dopo trim). ok=false se il corpo è valido per express-validator ma
// non utilizzabile (array: vedi il commento del pacchetto); in quel caso
// v riceve un errore per il campo.
func validateBody(v *configkit.Validation, b configkit.Body) (fields, bool) {
	var f fields

	// name: isString sul valore grezzo, poi trim (toString per i non
	// stringhe, elemento per elemento sugli array) e isLength sul valore
	// ripulito.
	v.Custom(b, "name", configkit.Required, configkit.IsString)
	trimmed := trimSanitize(b["name"])
	v.Standard(configkit.Body{"name": trimmed}, "name", configkit.Required, isLength(1, 100))
	f.name, _ = configkit.StringOf(trimmed)

	ints := []struct {
		path     string
		min, max *float64
		dst      *int32
	}{
		{"roomId", configkit.F(1), nil, &f.roomID},
		{"dayOfWeek", configkit.F(0), configkit.F(6), &f.dayOfWeek},
		{"startMinutes", configkit.F(0), configkit.F(1439), &f.startMin},
		{"durationMinutes", configkit.F(1), configkit.F(1440), &f.durationMin},
	}
	for _, it := range ints {
		v.Standard(b, it.path, configkit.Required, configkit.IsInt(it.min, it.max))
	}
	v.Standard(b, "type", configkit.Optional, configkit.IsIn(bookingTypes...))
	v.Custom(b, "purpose", configkit.OptionalNull, configkit.IsString)
	v.Standard(b, "purpose", configkit.OptionalNull, isLength(0, 255))
	v.Standard(b, "isFavorite", configkit.Optional, configkit.IsBoolean)
	if v.Failed() {
		return f, true
	}

	ok := true
	reject := func(path string) {
		ok = false
		v.Errors = append(v.Errors, configkit.FieldError{Type: "field", Value: b[path], Msg: "Invalid value", Path: path, Location: "body"})
	}
	for _, it := range ints {
		n, isNum := configkit.Number(b[it.path])
		if configkit.KindOf(b[it.path]) == configkit.KindArray || !isNum || n > math.MaxInt32 {
			reject(it.path)
			continue
		}
		*it.dst = int32(n)
	}
	switch configkit.KindOf(b["type"]) {
	case configkit.KindAbsent:
	case configkit.KindArray:
		reject("type")
	default:
		f.typ = configkit.ToString(b["type"])
	}
	if s, isStr := configkit.StringOf(b["purpose"]); isStr {
		f.purpose = &s
	}
	// toBoolean(): vero salvo "0", "false" e "" (un array resta un array,
	// quindi `=== true` è falso).
	if raw := b["isFavorite"]; configkit.KindOf(raw) != configkit.KindArray && configkit.KindOf(raw) != configkit.KindAbsent {
		switch configkit.ValidatorString(raw) {
		case "0", "false", "":
		default:
			f.wantsFavorite = true
		}
	}
	return f, ok
}

// trimSanitize è il sanitizer trim() di express-validator: il valore passa
// dal suo toString (null e undefined → ""), sugli array elemento per elemento.
func trimSanitize(raw json.RawMessage) json.RawMessage {
	if items, ok := configkit.Items(raw); ok {
		out := make([]string, len(items))
		for i, it := range items {
			out[i] = configkit.JSTrim(configkit.ValidatorString(it))
		}
		return configkit.JSON(out)
	}
	return configkit.JSON(configkit.JSTrim(configkit.ValidatorString(raw)))
}

// isLength è validator.isLength({ min, max }): le coppie surrogate e i
// selettori di variante contano come un carattere solo.
func isLength(min, max int) func(string) bool {
	return func(s string) bool {
		n := utf8.RuneCountInString(s) - strings.Count(s, "️") - strings.Count(s, "︎")
		return n >= min && n <= max
	}
}
