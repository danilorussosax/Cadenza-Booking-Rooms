package rulesapi

import (
	"encoding/json"
	"math"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/booking"
)

// preview è POST /api/admin/rules/preview (routes/rulesPreview.js): valida
// una prenotazione "tipica" senza crearla, con un utente finto (id -1) del
// ruolo indicato. Le quote individuali non contano (l'utente non ha
// prenotazioni): la simulazione mostra le regole strutturali.
//
// Risposta: { valid, errors: string[], codes: (string|null)[] }.
func (h *handlers) preview(w http.ResponseWriter, r *http.Request) error {
	b, err := configkit.ReadBody(w, r)
	if err != nil {
		return err
	}
	role, ok := configkit.StringOf(b["role"])
	if !ok || !isRuleRole(role) {
		return apierror.New(apierror.CodeValidationFailed, "Ruolo non valido")
	}
	roomID, ok := configkit.Number(b["roomId"])
	if configkit.KindOf(b["roomId"]) == configkit.KindAbsent || !ok || !configkit.IsIntegerNumber(roomID) {
		return apierror.New(apierror.CodeValidationFailed, "roomId obbligatorio")
	}
	if !configkit.Truthy(b["startTime"]) || !configkit.Truthy(b["endTime"]) {
		return apierror.New(apierror.CodeValidationFailed, "startTime e endTime obbligatori")
	}
	user := auth.User{ID: -1, Role: role}
	if raw := b["courseId"]; configkit.Truthy(raw) {
		// Un corso NaN o non intero non è mai fra quelli ammessi, come
		// l'assenza del corso: stesso esito nel validatore.
		if f, ok := configkit.Number(raw); ok && configkit.IsIntegerNumber(f) && math.Abs(f) < 1<<53 {
			c := int64(f)
			user.CourseID = &c
		}
	}
	loc := configkit.Location(r, h.loc)
	start, _ := dayjsParse(b["startTime"], loc)
	end, _ := dayjsParse(b["endTime"], loc)
	if math.Abs(roomID) > 1<<53 {
		roomID = 0 // nessuna aula ha quell'id
	}
	db, err := configkit.DB(r)
	if err != nil {
		return err
	}
	res, err := h.validator.Validate(r.Context(), db, booking.Request{
		User: user, RoomID: int64(roomID), Start: start, End: end,
	})
	if err != nil {
		return err
	}
	codes := make([]any, len(res.Issues))
	for i, is := range res.Issues {
		if is.Code != "" {
			codes[i] = is.Code
		}
	}
	return configkit.WriteJSON(w, http.StatusOK, map[string]any{
		"valid":  res.Valid(),
		"errors": res.Messages(),
		"codes":  codes,
	})
}

// dayjsParseRE è REGEX_PARSE di dayjs: data e ora locali senza fuso.
var dayjsParseRE = regexp.MustCompile(`^(\d{4})[-/]?(\d{1,2})?[-/]?(\d{0,2})[Tt\s]*(\d{1,2})?:?(\d{1,2})?:?(\d{1,2})?[.:]?(\d+)?$`)

// dayjsParse è dayjs(x).isValid() con l'istante: numeri come millisecondi,
// stringhe senza "Z" finale con REGEX_PARSE nel fuso loc (il fuso del
// processo della 1.x), le altre come Date ISO 8601 con fuso. ok=false per
// una data non valida (il validatore risponde "Date non valide"). Le forme
// che solo il parser di Date di V8 accetta ("Dec 10 2026", …) non sono
// supportate.
func dayjsParse(raw json.RawMessage, loc *time.Location) (time.Time, bool) {
	if f, ok := configkit.NumberOf(raw); ok {
		if math.IsInf(f, 0) || math.Abs(f) > 8.64e15 {
			return time.Time{}, false
		}
		return time.UnixMilli(int64(f)), true
	}
	if v, ok := configkit.BoolOf(raw); ok && v {
		return time.UnixMilli(1), true
	}
	s, ok := configkit.StringOf(raw)
	if !ok {
		return time.Time{}, false
	}
	if !strings.HasSuffix(strings.ToLower(s), "z") {
		if m := dayjsParseRE.FindStringSubmatch(s); m != nil {
			n := func(i, def int) int {
				if m[i] == "" {
					return def
				}
				v, _ := strconv.Atoi(m[i])
				return v
			}
			ms := 0
			if m[7] != "" {
				d := m[7]
				if len(d) > 3 {
					d = d[:3]
				}
				ms, _ = strconv.Atoi(d)
			}
			month := 0
			if m[2] != "" {
				month = n(2, 1) - 1
			}
			return time.Date(n(1, 0), time.Month(month+1), n(3, 1), n(4, 0), n(5, 0), n(6, 0), ms*1e6, loc), true
		}
	}
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04Z07:00", "2006-01-02T15:04:05.999999999Z0700", "2006-01-02T15:04:05Z0700"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}
