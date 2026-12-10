package announcementsapi

import (
	"bytes"
	"encoding/json"
	"math"
	"slices"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
)

// Tipi di audience di services/audienceMatcher.js della 1.x.
const (
	KindAll      = "all"
	KindRole     = "role"
	KindCourse   = "course"
	KindBuilding = "building"
)

var (
	validKinds = []string{KindAll, KindRole, KindCourse, KindBuilding}
	validRoles = []string{auth.RoleAdmin, auth.RoleDocente, auth.RoleStudente}
)

// Audience è normalizeAudience della 1.x: { kind: 'all' } oppure
// { kind, value } con value ruolo (role) o id numerico positivo (course,
// building). Ogni forma non valida diventa { kind: 'all' }.
type Audience struct {
	Kind string
	// Role vale per KindRole.
	Role string
	// ID vale per KindCourse e KindBuilding (Number(value) intero > 0).
	ID float64
}

// NormalizeAudience normalizza un valore JSON grezzo (corpo della richiesta o
// colonna audience) come normalizeAudience della 1.x.
func NormalizeAudience(raw json.RawMessage) Audience {
	all := Audience{Kind: KindAll}
	var obj map[string]json.RawMessage
	if configkit.KindOf(raw) != configkit.KindObject || json.Unmarshal(raw, &obj) != nil {
		// null, stringhe, numeri, booleani; gli array (oggetti in JS) non
		// hanno kind, quindi sono 'all' anche loro.
		return all
	}
	kind, ok := configkit.StringOf(obj["kind"])
	if !ok || !slices.Contains(validKinds, kind) || kind == KindAll {
		return all
	}
	value := obj["value"]
	if kind == KindRole {
		role, ok := configkit.StringOf(value)
		if !ok || !slices.Contains(validRoles, role) {
			return all
		}
		return Audience{Kind: KindRole, Role: role}
	}
	num, ok := configkit.Number(value)
	if configkit.KindOf(value) == configkit.KindAbsent || !ok || !configkit.IsIntegerNumber(num) || num <= 0 {
		return all
	}
	return Audience{Kind: kind, ID: num}
}

// ParseAudience normalizza la colonna audience (json) di un avviso.
func ParseAudience(col []byte) Audience {
	return NormalizeAudience(json.RawMessage(bytes.TrimSpace(col)))
}

// JSON è l'audience come la salva la 1.x (JSON.stringify dell'oggetto
// normalizzato): {"kind":"all"} oppure {"kind":…,"value":…}.
func (a Audience) JSON() []byte {
	switch a.Kind {
	case KindRole:
		v, _ := json.Marshal(a.Role)
		return []byte(`{"kind":"role","value":` + string(v) + `}`)
	case KindCourse, KindBuilding:
		return []byte(`{"kind":"` + a.Kind + `","value":` + configkit.JSNumberString(a.ID) + `}`)
	}
	return []byte(`{"kind":"all"}`)
}

// MatchesUser è audienceMatchesUser: l'audience 'building' non vale mai per
// il feed personale.
func (a Audience) MatchesUser(u auth.User) bool {
	switch a.Kind {
	case KindAll:
		return true
	case KindRole:
		return u.Role == a.Role
	case KindCourse:
		// Number(user.courseId) === Number(a.value): null vale 0.
		var c float64
		if u.CourseID != nil {
			c = float64(*u.CourseID)
		}
		return c == a.ID
	}
	return false
}

// MatchesKiosk è audienceMatchesKiosk: 'all' sempre, 'building' se il kiosk
// non indica un edificio (buildingID nil) o è lo stesso; NaN non coincide
// con nessun edificio.
func (a Audience) MatchesKiosk(buildingID *float64) bool {
	switch a.Kind {
	case KindAll:
		return true
	case KindBuilding:
		if buildingID == nil {
			return true
		}
		return !math.IsNaN(*buildingID) && *buildingID == a.ID
	}
	return false
}

// int32ID dice se l'id dell'audience sta in un INTEGER di PostgreSQL.
func (a Audience) int32ID() (int32, bool) {
	if a.ID < 1 || a.ID > math.MaxInt32 {
		return 0, false
	}
	return int32(a.ID), true
}
