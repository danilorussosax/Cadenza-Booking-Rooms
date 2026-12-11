package importer

import (
	"fmt"
	"strings"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/jsmath"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// Diff fra gli utenti del file e quelli locali, con i controlli di sicurezza
// prima dell'applicazione: services/integrations/diffEngine.js della 1.x
// (strategia "matricola": matricola, poi legame al provider, poi email).

// syncedFields sono i campi confrontati (SYNCED_FIELDS).
var syncedFields = []string{"email", "firstName", "lastName", "role", "matricola", "isActive", "contractType"}

// Soglie dei controlli di sicurezza (SAFETY_THRESHOLDS).
const (
	deactivateRatioCritical = 0.2
	deactivateRatioWarning  = 0.1
	deactivateCountCritical = 50
	deactivateCountWarning  = 20
	createCountWarning      = 100
)

// UpdateItem è un utente locale da aggiornare.
type UpdateItem struct {
	Local         tenantdb.User
	External      *ExternalUser
	FieldsChanged []string
	LinkChanged   bool
}

// SoftWarning è un avviso non bloccante del diff: UNKNOWN_COURSE_CODE
// (codice corso sconosciuto: CourseCode, Count) o IMPORT_ADMIN_SKIPPED
// (riga che corrisponde a un admin, lasciato invariato: UserID, Email,
// Matricola).
type SoftWarning struct {
	Code       string
	CourseCode string
	Count      int
	UserID     int32
	Email      *string
	Matricola  *string
	Msg        string
}

// MarshalJSON rende i campi del tipo di avviso, nell'ordine della 1.x.
func (w SoftWarning) MarshalJSON() ([]byte, error) {
	if w.Code == codeImportAdminSkipped {
		return marshalJS(struct {
			Code      string  `json:"code"`
			UserID    int32   `json:"userId"`
			Email     *string `json:"email"`
			Matricola *string `json:"matricola"`
			Msg       string  `json:"msg"`
		}{w.Code, w.UserID, w.Email, w.Matricola, w.Msg})
	}
	return marshalJS(struct {
		Code       string `json:"code"`
		CourseCode string `json:"courseCode"`
		Count      int    `json:"count"`
		Msg        string `json:"msg"`
	}{w.Code, w.CourseCode, w.Count, w.Msg})
}

// codeImportAdminSkipped: un admin non viene mai modificato dall'import
// (correzione 12c8be0 della 1.x).
const codeImportAdminSkipped = "IMPORT_ADMIN_SKIPPED"

// adminSkipped è l'avviso per la riga che corrisponde all'admin local.
func adminSkipped(local tenantdb.User, snap snapshot) SoftWarning {
	email := local.Email
	mat := "—"
	if snap.matricola != nil {
		mat = *snap.matricola
	}
	last, first := "", ""
	if snap.lastName != nil {
		last = *snap.lastName
	}
	if snap.firstName != nil {
		first = *snap.firstName
	}
	return SoftWarning{Code: codeImportAdminSkipped, UserID: local.ID, Email: &email, Matricola: snap.matricola,
		Msg: fmt.Sprintf("L'utente %s è un amministratore: la riga con matricola %s (%s %s) non viene importata e l'utente resta invariato.",
			local.Email, mat, last, first)}
}

// Diff è il risultato di computeDiff.
type Diff struct {
	ToCreate []*ExternalUser
	ToUpdate []UpdateItem
	ToOrphan []tenantdb.User
	Warnings []SoftWarning
}

// SafetyWarning è un avviso di sicurezza (critical blocca l'applicazione).
type SafetyWarning struct {
	Level   string `json:"level"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

// SafetyChecks è computeSafetyChecks.
type SafetyChecks struct {
	TotalActiveUsers int64           `json:"totalActiveUsers"`
	DeactivateCount  int             `json:"deactivateCount"`
	CreateCount      int             `json:"createCount"`
	DeactivateRatio  configkit.Float `json:"deactivateRatio"`
	Warnings         []SafetyWarning `json:"warnings"`
}

func normEmail(s *string) *string {
	if s == nil || *s == "" {
		return nil
	}
	v := strings.ToLower(configkit.JSTrim(*s))
	return &v
}

func normString(s *string) *string {
	if s == nil {
		return nil
	}
	v := configkit.JSTrim(*s)
	return &v
}

// normMatricola toglie gli zeri iniziali (caso classico di Excel).
func normMatricola(s *string) *string {
	if s == nil {
		return nil
	}
	v := strings.TrimLeft(configkit.JSTrim(*s), "0")
	return &v
}

func eqStrPtr(a, b *string) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

// snapshot sono i campi confrontati di un utente (localToSnapshot ed
// externalToSnapshot).
type snapshot struct {
	email, firstName, lastName, matricola *string
	role                                  string
	isActive                              bool
	contractType                          *string
}

func externalSnapshot(e *ExternalUser) snapshot {
	return snapshot{
		email: normEmail(e.Email), firstName: normString(&e.FirstName), lastName: normString(&e.LastName),
		role: e.Role, matricola: normString(e.Matricola), isActive: e.Status == "active", contractType: e.ContractType,
	}
}

func localSnapshot(u tenantdb.User) snapshot {
	return snapshot{
		email: normEmail(&u.Email), firstName: normString(&u.FirstName), lastName: normString(&u.LastName),
		role: string(u.Role), matricola: normString(u.Matricola), isActive: u.IsActive != nil && *u.IsActive,
		contractType: u.ContractType,
	}
}

// diffFields è diffFields: i campi divergenti; contractType solo se il file
// lo porta.
func diffFields(local, ext snapshot) []string {
	changed := []string{}
	for _, f := range syncedFields {
		var same bool
		switch f {
		case "email":
			same = eqStrPtr(normEmail(local.email), normEmail(ext.email))
		case "firstName":
			same = eqStrPtr(local.firstName, ext.firstName)
		case "lastName":
			same = eqStrPtr(local.lastName, ext.lastName)
		case "role":
			same = local.role == ext.role
		case "matricola":
			same = eqStrPtr(normMatricola(local.matricola), normMatricola(ext.matricola))
		case "isActive":
			same = local.isActive == ext.isActive
		case "contractType":
			same = ext.contractType == nil || eqStrPtr(local.contractType, ext.contractType)
		}
		if !same {
			changed = append(changed, f)
		}
	}
	return changed
}

// computeDiff è computeDiff con matchBy = "matricola". Con courseCodes
// (codice → id dei corsi attivi) risolve CourseID degli utenti esterni e
// raccoglie i codici sconosciuti.
func computeDiff(externals []*ExternalUser, locals []tenantdb.User, source string, courseCodes map[string]int32) Diff {
	byExternal := map[string]int{}
	byMatricola := map[string]int{}
	byEmail := map[string]int{}
	for i, u := range locals {
		if u.ExternalSource != nil && *u.ExternalSource != "" && u.ExternalId != nil && *u.ExternalId != "" {
			byExternal[*u.ExternalSource+"::"+*u.ExternalId] = i
		}
		if m := normMatricola(u.Matricola); m != nil && *m != "" {
			byMatricola[*m] = i
		}
		if e := normEmail(&u.Email); e != nil && *e != "" {
			byEmail[*e] = i
		}
	}
	var unknownOrder []string
	unknown := map[string]int{}
	matched := map[int32]bool{}
	d := Diff{ToCreate: []*ExternalUser{}, ToUpdate: []UpdateItem{}, ToOrphan: []tenantdb.User{}, Warnings: []SoftWarning{}}
	for _, ext := range externals {
		snap := externalSnapshot(ext)
		if courseCodes != nil && ext.CourseCode != nil && *ext.CourseCode != "" {
			code := configkit.JSTrim(*ext.CourseCode)
			if id, ok := courseCodes[code]; ok && id != 0 {
				ext.CourseID = &id
			} else {
				if _, seen := unknown[code]; !seen {
					unknownOrder = append(unknownOrder, code)
				}
				unknown[code]++
			}
		}
		idx := -1
		if m := normMatricola(snap.matricola); snap.matricola != nil && *snap.matricola != "" {
			if i, ok := byMatricola[*m]; ok {
				idx = i
			}
		}
		if idx < 0 && ext.ExternalID != "" {
			if i, ok := byExternal[source+"::"+ext.ExternalID]; ok {
				idx = i
			}
		}
		if idx < 0 && snap.email != nil {
			if i, ok := byEmail[*snap.email]; ok {
				idx = i
			}
		}
		if idx < 0 {
			d.ToCreate = append(d.ToCreate, ext)
			continue
		}
		local := locals[idx]
		matched[local.ID] = true
		// Un admin non si modifica mai (né ruolo, né stato, né legame al
		// provider): la riga è ignorata e segnalata negli avvisi.
		if local.Role == tenantdb.EnumUsersRoleAdmin {
			d.Warnings = append(d.Warnings, adminSkipped(local, snap))
			continue
		}
		fields := diffFields(localSnapshot(local), snap)
		linkChanged := local.ExternalSource == nil || *local.ExternalSource != source ||
			local.ExternalId == nil || *local.ExternalId != ext.ExternalID
		if len(fields) > 0 || linkChanged {
			d.ToUpdate = append(d.ToUpdate, UpdateItem{Local: local, External: ext, FieldsChanged: fields, LinkChanged: linkChanged})
		}
	}
	for _, u := range locals {
		if u.ExternalSource != nil && *u.ExternalSource == source && u.Role != tenantdb.EnumUsersRoleAdmin && !matched[u.ID] {
			d.ToOrphan = append(d.ToOrphan, u)
		}
	}
	for _, code := range unknownOrder {
		n := unknown[code]
		suffix := "i"
		if n == 1 {
			suffix = "e"
		}
		d.Warnings = append(d.Warnings, SoftWarning{Code: "UNKNOWN_COURSE_CODE", CourseCode: code, Count: n,
			Msg: fmt.Sprintf(`%d utent%s con courseCode "%s" non riconosciuto: courseId non impostato. Verifica il catalogo corsi.`, n, suffix, code)})
	}
	return d
}

// computeSafetyChecks è computeSafetyChecks: disattivazioni di massa
// (critical o warning) e creazioni di massa (warning).
func computeSafetyChecks(d Diff, totalActive int64) SafetyChecks {
	total := max(totalActive, 0)
	deact, create := len(d.ToOrphan), len(d.ToCreate)
	ratio := 0.0
	if total > 0 {
		ratio = float64(deact) / float64(total)
	}
	out := SafetyChecks{TotalActiveUsers: total, DeactivateCount: deact, CreateCount: create,
		DeactivateRatio: configkit.Float(ratio), Warnings: []SafetyWarning{}}
	pct := int64(jsmath.Round(ratio * 100)) // Math.round
	switch {
	case ratio > deactivateRatioCritical || deact >= deactivateCountCritical:
		extra := ""
		if total > 0 {
			extra = fmt.Sprintf(" (%d%% del totale, %d/%d)", pct, deact, total)
		}
		out.Warnings = append(out.Warnings, SafetyWarning{"critical", "MASS_DEACTIVATION",
			fmt.Sprintf("Saranno disattivati %d utenti%s. Verifica che il file di import sia completo prima di proseguire.", deact, extra)})
	case ratio > deactivateRatioWarning || deact >= deactivateCountWarning:
		extra := ""
		if total > 0 {
			extra = fmt.Sprintf(" (%d%% del totale)", pct)
		}
		out.Warnings = append(out.Warnings, SafetyWarning{"warning", "MASS_DEACTIVATION",
			fmt.Sprintf("Saranno disattivati %d utenti%s. Controlla che corrispondano agli utenti effettivamente non più presenti.", deact, extra)})
	}
	if create >= createCountWarning {
		out.Warnings = append(out.Warnings, SafetyWarning{"warning", "MASS_CREATION",
			fmt.Sprintf("Saranno creati %d nuovi utenti. Controlla che non siano duplicati di utenti esistenti con matricola/email leggermente diversa.", create)})
	}
	return out
}
