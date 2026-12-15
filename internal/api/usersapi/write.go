package usersapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/authapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// passwordOK è PASSWORD_REGEX della 1.x, /^(?=.*[A-Z])(?=.*\d).{10,}$/:
// almeno 10 unità UTF-16, una maiuscola e una cifra ASCII, nessun
// terminatore di riga (il "." senza flag s non li prende).
func passwordOK(s string) bool {
	if strings.ContainsAny(s, "\n\r\u2028\u2029") || utf16Len(s) < 10 {
		return false
	}
	upper := strings.ContainsFunc(s, func(r rune) bool { return r >= 'A' && r <= 'Z' })
	digit := strings.ContainsFunc(s, func(r rune) bool { return r >= '0' && r <= '9' })
	return upper && digit
}

// hashPassword cifra la password con bcrypt. Come bcryptjs contano solo i
// primi 72 byte. A differenza della 1.x, una password che comincia con "$2"
// viene cifrata comunque (l'hook di Sequelize la prendeva per un hash già
// fatto e la salvava in chiaro).
func hashPassword(plain string, cost int) (string, error) {
	b := []byte(plain)
	if len(b) > 72 {
		b = b[:72]
	}
	return auth.HashPassword(string(b), cost)
}

// ---------------------------------------------------------------------------
// POST /api/users
// ---------------------------------------------------------------------------

// createFieldString legge un campo testo di POST /api/users: assente o null
// → ok=false; una stringa → il valore; altro → errore (la 1.x va in
// TypeError su .trim() e risponde 500).
func createFieldString(b body, field string) (string, bool, error) {
	raw := b[field]
	switch kindOf(raw) {
	case kindAbsent, kindNull:
		return "", false, nil
	case kindString:
		s, _ := stringOf(raw)
		return s, true, nil
	}
	return "", false, apierror.New(apierror.CodeValidationFailed, fmt.Sprintf("Campo %q deve essere stringa", field),
		apierror.WithExtra("field", field))
}

// create è POST /api/users: l'admin crea un utente già approvato. Nessuna
// mail: il link di primo accesso è una rotta a parte.
func (h *handlers) create(w http.ResponseWriter, r *http.Request) error {
	b, err := readBody(w, r)
	if err != nil {
		return err
	}
	const msgRequired = "Nome, cognome ed email sono obbligatori"
	var names [3]string
	for i, f := range []string{"firstName", "lastName", "email"} {
		s, ok, err := createFieldString(b, f)
		if err != nil {
			return err
		}
		if !ok || jsTrim(s) == "" {
			return apierror.New(apierror.CodeValidationFailed, msgRequired)
		}
		names[i] = s
	}
	firstName, lastName, rawEmail := names[0], names[1], names[2]
	password, isString := stringOf(b["password"])
	if !isString || !passwordOK(password) {
		return apierror.New(apierror.CodePasswordPolicy, msgPasswordRule)
	}
	email := jsTrim(strings.ToLower(rawEmail))

	q, err := queries(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	if _, err := q.GetUserByEmail(ctx, email); err == nil {
		return apierror.New(apierror.CodeEmailAlreadyRegistered, "Esiste già un account con questa email",
			apierror.WithStatus(http.StatusConflict))
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	var matricola *string
	if m, ok, err := createFieldString(b, "matricola"); err != nil {
		return err
	} else if ok {
		if t := jsTrim(m); t != "" {
			matricola = &t
			taken, err := q.UsersAdminMatricolaTaken(ctx, matricola)
			if err != nil {
				return err
			}
			if taken {
				return apierror.New(apierror.CodeMatricolaAlreadyUsed, "Matricola già assegnata a un altro utente",
					apierror.WithStatus(http.StatusConflict))
			}
		}
	}

	// parseInt(courseId, 10) || null
	var courseID *int32
	if k := kindOf(b["courseId"]); k != kindAbsent {
		if n, ok := jsParseInt(jsToString(b["courseId"])); ok && n != 0 {
			if n > math.MaxInt32 || n < math.MinInt32 {
				return fmt.Errorf("usersapi: courseId %v fuori dall'intervallo di INTEGER", n)
			}
			c := int32(n)
			courseID = &c
		}
	}
	isActive := string(b["isActive"]) != "false"
	role := "studente"
	if jsTruthy(b["role"]) {
		role = jsString(b["role"])
	}
	roleIsDocente := kindOf(b["role"]) == kindString && role == "docente"
	if err := mayAssignRole(identity(r), role); err != nil {
		return err
	}

	hash, err := hashPassword(password, h.bcryptCost)
	if err != nil {
		return err
	}

	given := []string{"firstName", "lastName", "email", "passwordHash", "role", "matricola", "courseId", "isActive", "status"}
	var created tenantdb.User
	err = inTx(r, func(q *tenantdb.Queries) error {
		var c contract
		if roleIsDocente {
			in, err := contractInputFromBody(b)
			if err != nil {
				return err
			}
			if c, err = contractFields(ctx, q, in, nil); err != nil {
				return err
			}
			given = append([]string{"contractType", "monteOreAnnualHoursOverride", "monteOreBypassDayConstraint", "monteOreOverrideReason"}, given...)
		}
		// Validatore del modello (isEmail), dopo il contratto come in Sequelize.
		if !isEmail(email) {
			return apierror.New(apierror.CodeValidationFailed, "Validazione fallita",
				apierror.WithDetails([]map[string]string{{"field": "email", "message": "Validation isEmail on email failed"}}))
		}
		var err error
		created, err = q.UsersAdminInsert(ctx, tenantdb.UsersAdminInsertParams{
			Email:               email,
			PasswordHash:        &hash,
			FirstName:           jsTrim(firstName),
			LastName:            jsTrim(lastName),
			Role:                tenantdb.EnumUsersRole(role),
			Status:              tenantdb.EnumUsersStatusApproved,
			Matricola:           matricola,
			CourseID:            courseID,
			IsActive:            &isActive,
			ContractType:        c.ContractType,
			HoursOverride:       c.HoursOverride,
			BypassDayConstraint: c.BypassDay,
			OverrideReason:      c.OverrideReason,
			Now:                 h.clock(),
		})
		return mapDBError(err)
	})
	if err != nil {
		return err
	}
	user, err := createdUserJSON(created, given)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusCreated, map[string]json.RawMessage{"user": user})
}

// ---------------------------------------------------------------------------
// Salvataggio di un utente (user.save / user.update della 1.x)
// ---------------------------------------------------------------------------

// saveIfChanged scrive next se differisce da cur in almeno un campo
// modificabile; altrimenti, come Sequelize, non scrive nulla (nemmeno
// updatedAt) e restituisce cur.
func (h *handlers) saveIfChanged(ctx context.Context, q *tenantdb.Queries, cur, next tenantdb.User) (tenantdb.User, error) {
	if !userChanged(cur, next) {
		return cur, nil
	}
	saved, err := q.UsersAdminSave(ctx, tenantdb.UsersAdminSaveParams{
		FirstName:              next.FirstName,
		LastName:               next.LastName,
		Matricola:              next.Matricola,
		CourseID:               next.CourseId,
		IsActive:               next.IsActive,
		Role:                   next.Role,
		Status:                 next.Status,
		PasswordHash:           next.PasswordHash,
		TokenVersion:           next.TokenVersion,
		EmailBouncedAt:         next.EmailBouncedAt,
		EmailBouncedReason:     next.EmailBouncedReason,
		ContractType:           next.ContractType,
		HoursOverride:          next.MonteOreAnnualHoursOverride,
		BypassDayConstraint:    next.MonteOreBypassDayConstraint,
		OverrideReason:         next.MonteOreOverrideReason,
		OverrideSetAt:          next.MonteOreOverrideSetAt,
		OverrideSetBy:          next.MonteOreOverrideSetBy,
		SubmissionAllowedUntil: next.MonteOreSubmissionAllowedUntil,
		Now:                    h.clock(),
		ID:                     cur.ID,
	})
	return saved, mapDBError(err)
}

func userChanged(a, b tenantdb.User) bool {
	return a.FirstName != b.FirstName || a.LastName != b.LastName ||
		!eqPtr(a.Matricola, b.Matricola) || !eqPtr(a.CourseId, b.CourseId) ||
		!eqPtr(a.IsActive, b.IsActive) || a.Role != b.Role || a.Status != b.Status ||
		!eqPtr(a.PasswordHash, b.PasswordHash) || a.TokenVersion != b.TokenVersion ||
		!eqTime(a.EmailBouncedAt, b.EmailBouncedAt) || !eqPtr(a.EmailBouncedReason, b.EmailBouncedReason) ||
		!eqPtr(a.ContractType, b.ContractType) ||
		!eqPtr(a.MonteOreAnnualHoursOverride, b.MonteOreAnnualHoursOverride) ||
		a.MonteOreBypassDayConstraint != b.MonteOreBypassDayConstraint ||
		!eqPtr(a.MonteOreOverrideReason, b.MonteOreOverrideReason) ||
		!eqTime(a.MonteOreOverrideSetAt, b.MonteOreOverrideSetAt) ||
		!eqPtr(a.MonteOreOverrideSetBy, b.MonteOreOverrideSetBy) ||
		!eqTime(a.MonteOreSubmissionAllowedUntil, b.MonteOreSubmissionAllowedUntil)
}

func eqTime(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return a.Equal(*b)
}

func writeUser(w http.ResponseWriter, u tenantdb.User) error {
	return writeJSON(w, http.StatusOK, map[string]any{"user": authapi.NewSafeUser(u)})
}

// ---------------------------------------------------------------------------
// POST /api/users/{id}/approve, /reject, /reset-bounce
// ---------------------------------------------------------------------------

// setStatus è POST /api/users/{id}/approve (approved) e /reject (rejected).
func (h *handlers) setStatus(status tenantdb.EnumUsersStatus) apierror.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		return h.modify(w, r, func(u *tenantdb.User) { u.Status = status })
	}
}

// resetBounce è POST /api/users/{id}/reset-bounce: l'utente torna a
// ricevere email.
func (h *handlers) resetBounce(w http.ResponseWriter, r *http.Request) error {
	return h.modify(w, r, func(u *tenantdb.User) {
		u.EmailBouncedAt = nil
		u.EmailBouncedReason = nil
	})
}

// modify carica l'utente, applica fn e salva: { user } senza corso.
func (h *handlers) modify(w http.ResponseWriter, r *http.Request, fn func(*tenantdb.User)) error {
	if _, err := readBody(w, r); err != nil {
		return err
	}
	var saved tenantdb.User
	err := inTx(r, func(q *tenantdb.Queries) error {
		cur, err := loadUser(r.Context(), q, pathID(r))
		if err != nil {
			return err
		}
		if err := mayManage(r.Context(), q, identity(r), cur); err != nil {
			return err
		}
		next := cur
		fn(&next)
		saved, err = h.saveIfChanged(r.Context(), q, cur, next)
		return err
	})
	if err != nil {
		return err
	}
	return writeUser(w, saved)
}

// ---------------------------------------------------------------------------
// PUT /api/users/{id}
// ---------------------------------------------------------------------------

var (
	validRoles    = []string{"admin", "docente", "studente"}
	validStatuses = []string{"pending", "approved", "rejected"}
)

// userUpdates sono i campi di PUT /api/users/{id} dopo pickAllowed: nil =
// campo assente (o null su un campo non nullable).
type userUpdates struct {
	firstName, lastName *string
	matricola           **string
	courseID            **int32
	isActive            *bool
	role, status        *string
}

// validationError è il ValidationError di lib/sanitize.js:
// { error, code, field }.
func validationError(msg string, code apierror.Code, field string) error {
	return apierror.New(code, msg, apierror.WithExtra("field", field))
}

// pickUserUpdates replica pickAllowed(req.body, {...}) di PUT /:id: i campi
// in quest'ordine, il primo non valido risponde 400.
func pickUserUpdates(b body) (userUpdates, error) {
	var u userUpdates
	str := func(field string, maxLen int, nullable bool) (*string, bool, error) {
		raw := b[field]
		switch kindOf(raw) {
		case kindAbsent:
			return nil, false, nil
		case kindNull:
			return nil, nullable, nil
		case kindString:
			s, _ := stringOf(raw)
			s = sliceUTF16(s, maxLen)
			return &s, true, nil
		}
		return nil, false, validationError(fmt.Sprintf("Campo %q deve essere stringa", field), apierror.CodeInvalidType, field)
	}
	var err error
	if u.firstName, _, err = str("firstName", 100, false); err != nil {
		return u, err
	}
	if u.lastName, _, err = str("lastName", 100, false); err != nil {
		return u, err
	}
	if m, set, err := str("matricola", 50, true); err != nil {
		return u, err
	} else if set {
		u.matricola = &m
	}

	switch raw := b["courseId"]; kindOf(raw) {
	case kindAbsent:
	case kindNull:
		var none *int32
		u.courseID = &none
	default:
		n, ok := jsNumberOf(raw)
		if !ok || math.IsInf(n, 0) || n != math.Trunc(n) {
			return u, validationError(`Campo "courseId" deve essere intero`, apierror.CodeInvalidType, "courseId")
		}
		if n < 0 {
			return u, validationError(`Campo "courseId" minimo 0`, apierror.CodeOutOfRange, "courseId")
		}
		if n > math.MaxInt32 {
			return u, fmt.Errorf("usersapi: courseId %v fuori dall'intervallo di INTEGER", n)
		}
		c := int32(n)
		p := &c
		u.courseID = &p
	}

	switch raw := b["isActive"]; kindOf(raw) {
	case kindAbsent, kindNull:
	default:
		var v bool
		switch s := jsString(raw); {
		case kindOf(raw) == kindBool:
			v = s == "true"
		case kindOf(raw) == kindString && (s == "true" || s == "false"):
			v = s == "true"
		default:
			return u, validationError(`Campo "isActive" deve essere boolean`, apierror.CodeInvalidType, "isActive")
		}
		u.isActive = &v
	}

	enum := func(field string, values []string) (*string, error) {
		raw := b[field]
		switch kindOf(raw) {
		case kindAbsent, kindNull:
			return nil, nil
		case kindString:
			if s, _ := stringOf(raw); slices.Contains(values, s) {
				return &s, nil
			}
		}
		return nil, validationError(fmt.Sprintf("Valore \"%s\" non valido per \"%s\". Ammessi: %s", jsToString(raw), field, strings.Join(values, ", ")),
			apierror.CodeInvalidEnum, field)
	}
	if u.role, err = enum("role", validRoles); err != nil {
		return u, err
	}
	if u.status, err = enum("status", validStatuses); err != nil {
		return u, err
	}
	return u, nil
}

const msgLastAdmin = "Operazione bloccata: questo è l'ultimo amministratore attivo. Promuovi prima un altro utente ad admin."

// checkAdminLockout replica checkAdminLockout della 1.x: togliere l'ultimo
// admin attivo e approvato (cambio di ruolo, disattivazione, rifiuto,
// cancellazione) risponde 409 LAST_ADMIN_LOCKOUT. La riga di target deve
// essere già bloccata; il conteggio avviene dopo il lock advisory che mette
// in fila queste operazioni (UsersAdminLockAdminChanges).
func checkAdminLockout(ctx context.Context, q *tenantdb.Queries, target tenantdb.User, role *string, isActive *bool, status *string) error {
	strips := (role != nil && *role != "admin") ||
		(isActive != nil && !*isActive) ||
		(status != nil && *status == "rejected")
	if target.Role != tenantdb.EnumUsersRoleAdmin || !strips {
		return nil
	}
	if err := q.UsersAdminLockAdminChanges(ctx); err != nil {
		return err
	}
	n, err := q.UsersAdminCountOtherActiveAdmins(ctx, target.ID)
	if err != nil {
		return err
	}
	if n == 0 {
		return apierror.New(apierror.CodeLastAdminLockout, msgLastAdmin, apierror.WithStatus(http.StatusConflict))
	}
	return nil
}

// update è PUT /api/users/{id}: anagrafica, corso, ruolo, stato,
// attivazione, reset della password (newPassword, che revoca tutte le
// sessioni con tokenVersion + 1) e, per i docenti, il contratto.
func (h *handlers) update(w http.ResponseWriter, r *http.Request) error {
	b, err := readBody(w, r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	caller := identity(r)
	var saved tenantdb.User
	err = inTx(r, func(q *tenantdb.Queries) error {
		cur, err := loadUser(ctx, q, pathID(r))
		if err != nil {
			return err
		}
		up, err := pickUserUpdates(b)
		if err != nil {
			return err
		}
		if err := mayManage(ctx, q, caller, cur); err != nil {
			return err
		}
		if up.role != nil {
			if err := mayAssignRole(caller, *up.role); err != nil {
				return err
			}
		}
		if isSelf(caller, cur) {
			switch {
			case up.role != nil && *up.role != string(cur.Role):
				return apierror.New(apierror.CodeCannotSelfRoleChange, "Non puoi cambiare il tuo stesso ruolo. Chiedi a un altro amministratore.")
			case up.isActive != nil && !*up.isActive:
				return apierror.New(apierror.CodeCannotSelfDeactivate, "Non puoi disattivare il tuo stesso account.")
			case up.status != nil && *up.status == "rejected":
				return apierror.New(apierror.CodeCannotSelfReject, "Non puoi rifiutare il tuo stesso account.")
			}
		}
		if err := checkAdminLockout(ctx, q, cur, up.role, up.isActive, up.status); err != nil {
			return err
		}

		next := cur
		if raw := b["newPassword"]; kindOf(raw) == kindString {
			pw, _ := stringOf(raw)
			if !passwordOK(pw) {
				return apierror.New(apierror.CodePasswordPolicy, msgPasswordRule)
			}
			hash, err := hashPassword(pw, h.bcryptCost)
			if err != nil {
				return err
			}
			next.PasswordHash = &hash
			next.TokenVersion = cur.TokenVersion + 1
		}
		if up.firstName != nil {
			next.FirstName = *up.firstName
		}
		if up.lastName != nil {
			next.LastName = *up.lastName
		}
		if up.matricola != nil {
			next.Matricola = *up.matricola
		}
		if up.courseID != nil {
			next.CourseId = *up.courseID
		}
		if up.isActive != nil {
			next.IsActive = up.isActive
		}
		if up.role != nil {
			next.Role = tenantdb.EnumUsersRole(*up.role)
		}
		if up.status != nil {
			next.Status = tenantdb.EnumUsersStatus(*up.status)
		}
		if next.Role == tenantdb.EnumUsersRoleDocente {
			in, err := contractInputFromBody(b)
			if err != nil {
				return err
			}
			c, err := contractFields(ctx, q, in, &cur)
			if err != nil {
				return err
			}
			if err := flagChangedPlans(ctx, q, cur, c, h.clock()); err != nil {
				return err
			}
			next.ContractType = c.ContractType
			next.MonteOreAnnualHoursOverride = c.HoursOverride
			next.MonteOreBypassDayConstraint = c.BypassDay
			next.MonteOreOverrideReason = c.OverrideReason
		}
		saved, err = h.saveIfChanged(ctx, q, cur, next)
		return err
	})
	if err != nil {
		return err
	}
	return writeUser(w, saved)
}

// ---------------------------------------------------------------------------
// PUT /api/users/{id}/monte-ore-override
// ---------------------------------------------------------------------------

// isContractCode è /^[a-z0-9_]{1,40}$/.
func isContractCode(s string) bool {
	n := 0
	for _, c := range s {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '_') {
			return false
		}
		n++
	}
	return n >= 1 && n <= 40
}

// isDateOnly è /^\d{4}-\d{2}-\d{2}$/.
func isDateOnly(s string) bool {
	if len(s) != 10 || s[4] != '-' || s[7] != '-' {
		return false
	}
	for i, c := range []byte(s) {
		if i != 4 && i != 7 && (c < '0' || c > '9') {
			return false
		}
	}
	return true
}

// monteOreOverride è PUT /api/users/{id}/monte-ore-override: tipo di
// contratto, ore annue individuali, esenzione dal vincolo dei giorni (con
// motivazione obbligatoria) e deroga alla finestra di invio. Solo docenti.
func (h *handlers) monteOreOverride(w http.ResponseWriter, r *http.Request) error {
	b, err := readBody(w, r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	caller := identity(r)
	var saved tenantdb.User
	err = inTx(r, func(q *tenantdb.Queries) error {
		cur, err := loadUser(ctx, q, pathID(r))
		if err != nil {
			return err
		}
		if err := mayManage(ctx, q, caller, cur); err != nil {
			return err
		}
		if cur.Role != tenantdb.EnumUsersRoleDocente {
			return apierror.New(apierror.CodeWrongRole, "Override Monte Ore valido solo per ruolo docente")
		}

		// contractType: assente → quello attuale; '' o null → null; altro → String(x).
		contractType := cur.ContractType
		if raw, ok := b["contractType"]; ok {
			if k := kindOf(raw); k == kindNull || (k == kindString && jsString(raw) == "") {
				contractType = nil
			} else {
				s := jsToString(raw)
				contractType = &s
			}
		}
		if contractType != nil && !slices.Contains(legacyContractCodes, *contractType) {
			if !isContractCode(*contractType) {
				return apierror.New(apierror.CodeInvalidContractType, "contractType non valido (formato atteso: a-z, 0-9, _; max 40 char)")
			}
			found, err := q.UsersAdminContractTypeExists(ctx, *contractType)
			if err != nil {
				return err
			}
			if !found {
				codes, err := q.UsersAdminActiveContractCodes(ctx)
				if err != nil {
					return err
				}
				valid := strings.Join(codes, ", ")
				if valid == "" {
					valid = strings.Join(legacyContractCodes, ", ")
				}
				return apierror.New(apierror.CodeInvalidContractType,
					fmt.Sprintf("contractType \"%s\" non trovato. Ammessi: %s", *contractType, valid))
			}
		}

		var hours *float64
		if raw := b["monteOreAnnualHoursOverride"]; kindOf(raw) != kindAbsent && kindOf(raw) != kindNull &&
			!(kindOf(raw) == kindString && jsString(raw) == "") {
			n, ok := jsNumberOf(raw)
			if !ok || math.IsInf(n, 0) || math.IsNaN(n) || n < 0 || n > 1500 {
				return apierror.New(apierror.CodeOverrideOutOfRange, "Override ore deve essere un numero tra 0 e 1500")
			}
			hours = &n
		}
		bypass := string(b["monteOreBypassDayConstraint"]) == "true" ||
			(kindOf(b["monteOreBypassDayConstraint"]) == kindString && jsString(b["monteOreBypassDayConstraint"]) == "true")
		var reason *string
		if raw := b["monteOreOverrideReason"]; jsTruthy(raw) {
			s := sliceUTF16(jsTrim(jsToString(raw)), 500)
			reason = &s
		}
		setting := hours != nil || bypass
		if setting && (reason == nil || *reason == "") {
			return apierror.New(apierror.CodeOverrideReasonRequired, "Motivazione obbligatoria quando si imposta una deroga")
		}

		next := cur
		if raw, ok := b["monteOreSubmissionAllowedUntil"]; ok {
			if k := kindOf(raw); k == kindNull || (k == kindString && jsString(raw) == "") {
				next.MonteOreSubmissionAllowedUntil = nil
			} else {
				s := sliceUTF16(jsToString(raw), 10)
				if !isDateOnly(s) {
					return apierror.New(apierror.CodeInvalidDate, "monteOreSubmissionAllowedUntil deve essere YYYY-MM-DD")
				}
				d, err := time.Parse("2006-01-02", s)
				if err != nil {
					// Data inesistente (2026-02-30): PostgreSQL la rifiuta, 500 come la 1.x.
					return fmt.Errorf("usersapi: data non valida %q: %w", s, err)
				}
				next.MonteOreSubmissionAllowedUntil = &d
			}
		}
		next.ContractType = contractType
		next.MonteOreAnnualHoursOverride = hours
		next.MonteOreBypassDayConstraint = bypass
		next.MonteOreOverrideReason, next.MonteOreOverrideSetAt, next.MonteOreOverrideSetBy = nil, nil, nil
		if setting {
			now := h.clock()
			by := int32(caller.ID)
			next.MonteOreOverrideReason, next.MonteOreOverrideSetAt, next.MonteOreOverrideSetBy = reason, &now, &by
		}

		// Validazione del contratto risultante (il risultato non si usa: la
		// 1.x chiama contractFields solo per i suoi controlli).
		in := contractInput{contractType: &contractValue{v: contractType}, hours: &hoursValue{v: hours}}
		if _, err := contractFields(ctx, q, in, &cur); err != nil {
			return err
		}
		if err := flagChangedPlans(ctx, q, cur, contract{
			ContractType: contractType, HoursOverride: hours, BypassDay: bypass,
		}, h.clock()); err != nil {
			return err
		}
		saved, err = h.saveIfChanged(ctx, q, cur, next)
		return err
	})
	if err != nil {
		return err
	}
	return writeUser(w, saved)
}

// ---------------------------------------------------------------------------
// Cancellazione (services/removal.js, prenotazioni 'purge')
// ---------------------------------------------------------------------------

type removed struct {
	deleted, bookings, proposals int64
	photos                       []string
}

// removeUsers è removeUsersInTx della 1.x: prenotazioni cancellate
// logicamente (nessuna mail), proposte Monte Ore eliminate (schedules, slot
// e variazioni seguono per CASCADE), utenti cancellati logicamente. Le foto
// profilo da togliere dal disco si raccolgono qui e si rimuovono dopo il
// commit.
func removeUsers(ctx context.Context, q *tenantdb.Queries, ids []int32, now time.Time) (removed, error) {
	var res removed
	photos, err := q.UsersAdminProfilePhotos(ctx, ids)
	if err != nil {
		return res, err
	}
	for _, p := range photos {
		if p != nil && *p != "" {
			res.photos = append(res.photos, *p)
		}
	}
	if res.bookings, err = q.UsersAdminPurgeBookings(ctx, tenantdb.UsersAdminPurgeBookingsParams{Now: &now, Ids: ids}); err != nil {
		return res, err
	}
	if res.proposals, err = q.UsersAdminDeleteProposals(ctx, ids); err != nil {
		return res, err
	}
	if res.deleted, err = q.UsersAdminSoftDelete(ctx, tenantdb.UsersAdminSoftDeleteParams{Now: &now, Ids: ids}); err != nil {
		return res, err
	}
	return res, nil
}

// isFKError dice se err è la violazione di una chiave esterna.
func isFKError(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23503"
}

// cleanupPhotos toglie dal disco le foto profilo dopo il commit; gli errori
// finiscono nel log, come cleanupFiles della 1.x.
func (h *handlers) cleanupPhotos(ctx context.Context, photos []string) {
	if h.removePhoto == nil {
		return
	}
	for _, url := range photos {
		if err := h.removePhoto(ctx, url); err != nil {
			h.log.WarnContext(ctx, "usersapi: rimozione della foto profilo non riuscita", "err", err)
		}
	}
}

// remove è DELETE /api/users/{id}: l'utente e le sue prenotazioni.
func (h *handlers) remove(w http.ResponseWriter, r *http.Request) error {
	if _, err := readBody(w, r); err != nil {
		return err
	}
	ctx := r.Context()
	caller := identity(r)
	var res removed
	err := inTx(r, func(q *tenantdb.Queries) error {
		cur, err := loadUser(ctx, q, pathID(r))
		if err != nil {
			return err
		}
		if err := mayManage(ctx, q, caller, cur); err != nil {
			return err
		}
		if isSelf(caller, cur) {
			return apierror.New(apierror.CodeCannotDeleteSelf, "Non puoi eliminare te stesso")
		}
		off := false
		if err := checkAdminLockout(ctx, q, cur, nil, &off, nil); err != nil {
			return err
		}
		res, err = removeUsers(ctx, q, []int32{cur.ID}, h.clock())
		return err
	})
	if isFKError(err) {
		return apierror.New(apierror.CodeFKConstraint, "Impossibile eliminare: l'utente è ancora referenziato da altri dati.",
			apierror.WithStatus(http.StatusConflict), apierror.WithCause(err))
	}
	if err != nil {
		return err
	}
	h.cleanupPhotos(context.WithoutCancel(ctx), res.photos)
	return writeJSON(w, http.StatusOK, struct {
		Message                  string `json:"message"`
		RemovedBookings          int64  `json:"removedBookings"`
		RemovedMonteOreProposals int64  `json:"removedMonteOreProposals"`
	}{"Utente eliminato", res.bookings, res.proposals})
}

// ---------------------------------------------------------------------------
// Operazioni in blocco
// ---------------------------------------------------------------------------

// bulkIDs replica `Array.isArray(ids) ? ids.map(Number).filter(Boolean) :
// []`: all contiene i numeri rimasti (anche decimali o fuori intervallo, che
// contano in "skipped" ma non trovano nessun utente), db quelli che possono
// essere un id di users.
func bulkIDs(raw json.RawMessage) (all []float64, db []int32) {
	db = []int32{} // mai nil: per le query un array NULL vuol dire "nessun filtro"
	if kindOf(raw) != kindArray {
		return nil, db
	}
	var items []json.RawMessage
	_ = json.Unmarshal(raw, &items)
	for _, it := range items {
		n, ok := jsNumberOf(it)
		if !ok || n == 0 || math.IsNaN(n) {
			continue
		}
		all = append(all, n)
		if n == math.Trunc(n) && n >= math.MinInt32 && n <= math.MaxInt32 {
			db = append(db, int32(n))
		}
	}
	return all, db
}

const msgNoIDs = "Nessun id fornito"

// bulkApprove è POST /api/users/bulk-approve { ids, action }: approva o
// rifiuta gli utenti ancora in attesa; { changed, skipped }.
func (h *handlers) bulkApprove(w http.ResponseWriter, r *http.Request) error {
	b, err := readBody(w, r)
	if err != nil {
		return err
	}
	all, ids := bulkIDs(b["ids"])
	if len(all) == 0 {
		return apierror.HTTP(http.StatusBadRequest, msgNoIDs)
	}
	action, _ := stringOf(b["action"])
	if action != "approve" && action != "reject" {
		return apierror.New(apierror.CodeValidationFailed, "Azione non valida")
	}
	status := tenantdb.EnumUsersStatusApproved
	if action == "reject" {
		status = tenantdb.EnumUsersStatusRejected
	}
	q, err := queries(r)
	if err != nil {
		return err
	}
	if err := mayManageIDs(r.Context(), q, identity(r), ids); err != nil {
		return err
	}
	changed, err := q.UsersAdminBulkSetStatus(r.Context(), tenantdb.UsersAdminBulkSetStatusParams{
		Status: status, Now: h.clock(), Ids: ids,
	})
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, struct {
		Changed int64 `json:"changed"`
		Skipped int64 `json:"skipped"`
	}{changed, int64(len(all)) - changed})
}

// bulkDelete è POST /api/users/bulk-delete { ids }: { deleted,
// removedBookings, removedMonteOreProposals }.
func (h *handlers) bulkDelete(w http.ResponseWriter, r *http.Request) error {
	b, err := readBody(w, r)
	if err != nil {
		return err
	}
	all, ids := bulkIDs(b["ids"])
	if len(all) == 0 {
		return apierror.HTTP(http.StatusBadRequest, msgNoIDs)
	}
	ctx := r.Context()
	caller := identity(r)
	if slices.Contains(all, float64(caller.ID)) {
		return apierror.New(apierror.CodeCannotDeleteSelf, "Non puoi includere te stesso nella selezione")
	}
	var res removed
	err = inTx(r, func(q *tenantdb.Queries) error {
		if err := q.UsersAdminLockUsers(ctx, ids); err != nil {
			return err
		}
		if err := mayManageIDs(ctx, q, caller, ids); err != nil {
			return err
		}
		if err := q.UsersAdminLockAdminChanges(ctx); err != nil {
			return err
		}
		inSelection, err := q.UsersAdminCountActiveAdmins(ctx, ids)
		if err != nil {
			return err
		}
		if inSelection > 0 {
			total, err := q.UsersAdminCountActiveAdmins(ctx, nil)
			if err != nil {
				return err
			}
			if total-inSelection < 1 {
				return apierror.New(apierror.CodeLastAdminLockout,
					"Operazione bloccata: la selezione lascerebbe l'istituto senza amministratori. "+
						"Promuovi prima un altro utente ad admin o rimuovi gli admin dalla selezione.",
					apierror.WithStatus(http.StatusConflict))
			}
		}
		res, err = removeUsers(ctx, q, ids, h.clock())
		return err
	})
	if isFKError(err) {
		return apierror.HTTP(http.StatusConflict, "Eliminazione bloccata da vincoli di integrità.", apierror.WithCause(err))
	}
	if err != nil {
		return err
	}
	h.cleanupPhotos(context.WithoutCancel(ctx), res.photos)
	return writeJSON(w, http.StatusOK, struct {
		Deleted                  int64 `json:"deleted"`
		RemovedBookings          int64 `json:"removedBookings"`
		RemovedMonteOreProposals int64 `json:"removedMonteOreProposals"`
	}{res.deleted, res.bookings, res.proposals})
}
