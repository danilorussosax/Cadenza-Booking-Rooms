package typesapi

import (
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/jsonx"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// bookingTypePublicJSON sono gli attributi di GET /api/booking-types.
type bookingTypePublicJSON struct {
	Code                   string  `json:"code"`
	Label                  string  `json:"label"`
	Color                  string  `json:"color"`
	Icon                   string  `json:"icon"`
	SortOrder              int32   `json:"sortOrder"`
	DefaultDurationMinutes *int32  `json:"defaultDurationMinutes"`
	Description            *string `json:"description"`
}

// bookingTypeJSON è BookingTypeCatalog della 1.x.
type bookingTypeJSON struct {
	ID                     int32       `json:"id"`
	Code                   string      `json:"code"`
	Label                  string      `json:"label"`
	Color                  string      `json:"color"`
	Icon                   string      `json:"icon"`
	SortOrder              int32       `json:"sortOrder"`
	IsActive               bool        `json:"isActive"`
	IsSystem               bool        `json:"isSystem"`
	DefaultDurationMinutes *int32      `json:"defaultDurationMinutes"`
	Description            *string     `json:"description"`
	CreatedAt              jsonx.Time  `json:"createdAt"`
	UpdatedAt              jsonx.Time  `json:"updatedAt"`
	DeletedAt              *jsonx.Time `json:"deletedAt"`
}

func newBookingTypeJSON(t tenantdb.BookingTypeCatalog) bookingTypeJSON {
	return bookingTypeJSON{
		ID: t.ID, Code: t.Code, Label: t.Label, Color: t.Color, Icon: t.Icon, SortOrder: t.SortOrder,
		IsActive: t.IsActive, IsSystem: t.IsSystem, DefaultDurationMinutes: t.DefaultDurationMinutes,
		Description: t.Description, CreatedAt: jsonx.NewTime(t.CreatedAt), UpdatedAt: jsonx.NewTime(t.UpdatedAt),
		DeletedAt: jsonx.TimePtr(t.DeletedAt),
	}
}

// listActiveBookingTypes è GET /api/booking-types (qualsiasi utente
// autenticato, anche in attesa di approvazione).
func (h *handlers) listActiveBookingTypes(w http.ResponseWriter, r *http.Request) error {
	q, err := configkit.Queries(r)
	if err != nil {
		return err
	}
	rows, err := q.TypesAdminActiveBookingTypes(r.Context())
	if err != nil {
		return err
	}
	out := make([]bookingTypePublicJSON, len(rows))
	for i, t := range rows {
		out[i] = bookingTypePublicJSON{
			Code: t.Code, Label: t.Label, Color: t.Color, Icon: t.Icon, SortOrder: t.SortOrder,
			DefaultDurationMinutes: t.DefaultDurationMinutes, Description: t.Description,
		}
	}
	return configkit.WriteJSON(w, http.StatusOK, map[string]any{"types": out})
}

// listBookingTypes è GET /api/admin/booking-types.
func (h *handlers) listBookingTypes(w http.ResponseWriter, r *http.Request) error {
	q, err := configkit.Queries(r)
	if err != nil {
		return err
	}
	rows, err := q.TypesAdminBookingTypes(r.Context())
	if err != nil {
		return err
	}
	out := make([]bookingTypeJSON, len(rows))
	for i, t := range rows {
		out[i] = newBookingTypeJSON(t)
	}
	return configkit.WriteJSON(w, http.StatusOK, map[string]any{"types": out})
}

var (
	bookingTypeCodeRE = regexp.MustCompile(`^[a-z][a-z0-9_]{1,39}$`)
	colorRE           = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
)

// fieldSpec è una voce di EDITABLE_FIELDS (pickAllowed di lib/sanitize.js).
type fieldSpec struct {
	name      string
	kind      string // "string", "integer", "boolean"
	maxLength int
	min, max  float64
	nullable  bool
}

var bookingTypeFields = []fieldSpec{
	{name: "label", kind: "string", maxLength: 100},
	{name: "color", kind: "string", maxLength: 7},
	{name: "icon", kind: "string", maxLength: 40},
	{name: "sortOrder", kind: "integer", min: 0, max: 9999},
	{name: "isActive", kind: "boolean"},
	{name: "defaultDurationMinutes", kind: "integer", min: 5, max: 1440, nullable: true},
	{name: "description", kind: "string", maxLength: 500, nullable: true},
}

// picked è il risultato di pickAllowed: campo → valore (nil = null).
type picked map[string]any

// pickAllowed replica pickAllowed con uno spec di coercizione: campi
// assenti saltati, null ammesso solo se nullable (altrimenti saltato), tipo
// non valido → 400 INVALID_TYPE, fuori intervallo → 400 OUT_OF_RANGE, con il
// campo in "field".
func pickAllowed(b configkit.Body, specs []fieldSpec) (picked, error) {
	out := picked{}
	for _, s := range specs {
		raw, ok := b[s.name]
		if !ok {
			continue
		}
		if configkit.KindOf(raw) == configkit.KindNull {
			if s.nullable {
				out[s.name] = nil
			}
			continue
		}
		switch s.kind {
		case "string":
			v, ok := configkit.StringOf(raw)
			if !ok {
				return nil, sanitizeError(fmt.Sprintf(`Campo "%s" deve essere stringa`, s.name), apierror.CodeInvalidType, s.name)
			}
			out[s.name] = configkit.SliceUTF16(v, s.maxLength)
		case "integer":
			n, ok := configkit.Number(raw)
			if configkit.KindOf(raw) == configkit.KindObject || !ok || !configkit.IsIntegerNumber(n) {
				return nil, sanitizeError(fmt.Sprintf(`Campo "%s" deve essere intero`, s.name), apierror.CodeInvalidType, s.name)
			}
			if n < s.min {
				return nil, sanitizeError(fmt.Sprintf(`Campo "%s" minimo %s`, s.name, configkit.JSNumberString(s.min)), apierror.CodeOutOfRange, s.name)
			}
			if n > s.max {
				return nil, sanitizeError(fmt.Sprintf(`Campo "%s" massimo %s`, s.name, configkit.JSNumberString(s.max)), apierror.CodeOutOfRange, s.name)
			}
			out[s.name] = int64(n)
		case "boolean":
			if v, ok := configkit.BoolOf(raw); ok {
				out[s.name] = v
				continue
			}
			switch str, _ := configkit.StringOf(raw); {
			case configkit.KindOf(raw) == configkit.KindString && str == "true":
				out[s.name] = true
			case configkit.KindOf(raw) == configkit.KindString && str == "false":
				out[s.name] = false
			default:
				return nil, sanitizeError(fmt.Sprintf(`Campo "%s" deve essere boolean`, s.name), apierror.CodeInvalidType, s.name)
			}
		}
	}
	return out, nil
}

// sanitizeError è il ValidationError di lib/sanitize.js: { error, code, field }.
func sanitizeError(msg string, code apierror.Code, field string) error {
	return apierror.New(code, msg, apierror.WithExtra("field", field))
}

// updateBookingType è PUT /api/admin/booking-types/{code}: lookup per codice,
// campi editabili filtrati da pickAllowed, protezione dell'ultimo tipo
// attivo, poi target.update con i validatori del modello.
func (h *handlers) updateBookingType(w http.ResponseWriter, r *http.Request) error {
	b, err := configkit.ReadBody(w, r)
	if err != nil {
		return err
	}
	code := strings.ToLower(r.PathValue("code"))
	if !bookingTypeCodeRE.MatchString(code) {
		return apierror.New(apierror.CodeInvalidCode, "code non valido")
	}
	var out tenantdb.BookingTypeCatalog
	err = configkit.InTx(r, func(q *tenantdb.Queries, _ pgx.Tx) error {
		cur, err := q.TypesAdminBookingTypeForUpdate(r.Context(), code)
		if configkit.IsNoRows(err) {
			return apierror.New(apierror.CodeTypeNotFound, "Tipo prenotazione non trovato", apierror.WithStatus(http.StatusNotFound))
		}
		if err != nil {
			return err
		}
		updates, err := pickAllowed(b, bookingTypeFields)
		if err != nil {
			return err
		}
		if v, ok := updates["isActive"].(bool); cur.IsSystem && ok && !v {
			n, err := q.TypesAdminCountActiveBookingTypes(r.Context())
			if err != nil {
				return err
			}
			if n <= 1 {
				return apierror.New(apierror.CodeLastActiveType,
					"Impossibile disattivare l'ultimo tipo prenotazione attivo. Attivane un altro prima.",
					apierror.WithStatus(http.StatusConflict))
			}
		}
		next := cur
		changed := map[string]bool{}
		for k, v := range updates {
			switch k {
			case "label":
				changed[k] = next.Label != v.(string)
				next.Label = v.(string)
			case "color":
				changed[k] = next.Color != v.(string)
				next.Color = v.(string)
			case "icon":
				changed[k] = next.Icon != v.(string)
				next.Icon = v.(string)
			case "sortOrder":
				changed[k] = int64(next.SortOrder) != v.(int64)
				next.SortOrder = int32(v.(int64))
			case "isActive":
				changed[k] = next.IsActive != v.(bool)
				next.IsActive = v.(bool)
			case "defaultDurationMinutes":
				var p *int32
				if v != nil {
					n := int32(v.(int64))
					p = &n
				}
				changed[k] = !ptrEq(next.DefaultDurationMinutes, p)
				next.DefaultDurationMinutes = p
			case "description":
				var p *string
				if v != nil {
					s := v.(string)
					p = &s
				}
				changed[k] = !ptrEq(next.Description, p)
				next.Description = p
			}
		}
		dirty := false
		for _, c := range changed {
			dirty = dirty || c
		}
		if !dirty {
			out = cur
			return nil
		}
		// Validatori del modello sui soli campi cambiati.
		if changed["color"] && !colorRE.MatchString(next.Color) {
			return sequelizeValidation(fieldMessage{Field: "color", Message: "color deve essere formato #RRGGBB"})
		}
		var dur *int64
		if next.DefaultDurationMinutes != nil {
			d := int64(*next.DefaultDurationMinutes)
			dur = &d
		}
		out, err = q.TypesAdminSaveBookingType(r.Context(), tenantdb.TypesAdminSaveBookingTypeParams{
			ID: cur.ID, Label: next.Label, Color: next.Color, Icon: next.Icon, SortOrder: int64(next.SortOrder),
			IsActive: next.IsActive, DefaultDurationMinutes: dur, Description: next.Description, Now: h.clock(),
		})
		return configkit.MapDBError(err)
	})
	if err != nil {
		return err
	}
	return configkit.WriteJSON(w, http.StatusOK, map[string]any{"type": newBookingTypeJSON(out)})
}

// sequelizeValidation è la risposta di mapSequelizeError a un
// SequelizeValidationError.
func sequelizeValidation(items ...fieldMessage) error {
	return apierror.New(apierror.CodeValidationFailed, "Validazione fallita", apierror.WithDetails(items))
}

func ptrEq[T comparable](a, b *T) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}
