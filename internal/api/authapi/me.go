package authapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// Messaggi della 1.x (routes/auth.js, lib/dbErrors.js, middleware/auth.js).
const (
	msgValidationFailed  = "Validazione fallita"
	msgCourseInvalid     = "Corso non valido"
	msgMatricolaUsed     = "Matricola già registrata"
	msgMatricolaRequired = "La matricola è obbligatoria per gli studenti"
	msgCourseRequired    = "Il corso è obbligatorio"
	msgTokenRevoked      = "Sessione invalidata, effettua nuovamente il login"
	msgLogoutDone        = "Logout effettuato"
	msgFKViolation       = "Operazione bloccata: il record è ancora referenziato da altri dati"
)

// getMe replica GET /api/auth/me: { user } con il corso incluso.
func (h *handler) getMe(w http.ResponseWriter, r *http.Request) error {
	id, err := identity(r)
	if err != nil {
		return err
	}
	q, err := queries(r.Context())
	if err != nil {
		return err
	}
	// Utente sparito fra il middleware e qui: nella 1.x è un 500.
	u, err := q.GetUserByID(r.Context(), int32(id.User.ID))
	if err != nil {
		return err
	}
	out := SafeUserWithCourse{SafeUser: NewSafeUser(u)}
	if u.CourseId != nil {
		c, err := q.AuthCourseByID(r.Context(), *u.CourseId)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
		case err != nil:
			return err
		default:
			cj := NewCourseJSON(c)
			out.Course = &cj
		}
	}
	return writeJSON(w, http.StatusOK, struct {
		User SafeUserWithCourse `json:"user"`
	}{out})
}

// validationError è una voce di details come errs.array() di
// express-validator 7: { type, value, msg, path, location }.
type validationError struct {
	Type     string          `json:"type"`
	Value    json.RawMessage `json:"value,omitempty"`
	Msg      string          `json:"msg"`
	Path     string          `json:"path"`
	Location string          `json:"location"`
}

func invalid(path string, value json.RawMessage) validationError {
	return validationError{Type: "field", Value: value, Msg: "Invalid value", Path: path, Location: "body"}
}

// isIntRE è validator.isInt senza opzioni (zeri iniziali ammessi).
var isIntRE = regexp.MustCompile(`^[-+]?[0-9]+$`)

// booleanStrings sono i valori che validator.isBoolean accetta (strict).
var booleanStrings = map[string]bool{"true": true, "false": true, "1": true, "0": true}

// profilePatch è il corpo di PATCH /me già validato.
type profilePatch struct {
	matricolaSet bool
	matricola    string // dopo trim; "" → NULL
	courseSet    bool
	courseNull   bool
	courseTruthy bool  // `if (courseId)` della 1.x: il controllo del corso
	courseID     int64 // valido se courseSet && !courseNull
	firstName    string
	lastName     string
	bools        map[string]bool // solo i booleani JSON veri, come typeof === 'boolean'
	// wantsDocente: il modulo «Completa il profilo» dichiara il ruolo docente
	// ("role":"docente"). Vale solo per uno studente ancora pending: vedi patchMe.
	wantsDocente bool
}

// notifyFields sono i booleani modificabili, nell'ordine dei validatori.
var notifyFields = []string{"emailNotifications", "notifyOnConfirmation", "notifyOnReminder", "notifyOnCancellation"}

// parseProfilePatch replica i validatori di PATCH /me: ogni campo è
// facoltativo e null vale "assente" per la validazione. Gli errori sono
// raccolti nell'ordine dei validatori della 1.x.
func parseProfilePatch(body map[string]json.RawMessage) (profilePatch, []validationError) {
	var p profilePatch
	var errs []validationError
	p.bools = map[string]bool{}

	// matricola: solo trim. La 1.x converte anche oggetti e array in stringa
	// ("[object Object]"); qui sono un errore di validazione.
	if raw, ok := body["matricola"]; ok {
		switch kindOf(raw) {
		case kindNull:
			p.matricolaSet = true
		case kindObject:
			errs = append(errs, invalid("matricola", raw))
		default:
			s, _ := jsString(raw)
			p.matricolaSet, p.matricola = true, jsTrim(s)
		}
	}

	// courseId: isInt. null azzera il corso.
	if raw, ok := body["courseId"]; ok {
		switch kindOf(raw) {
		case kindNull:
			p.courseSet, p.courseNull = true, true
		case kindObject:
			errs = append(errs, invalid("courseId", raw))
		default:
			s, _ := jsString(raw)
			n, err := strconv.ParseInt(s, 10, 64)
			if !isIntRE.MatchString(s) {
				errs = append(errs, invalid("courseId", raw))
				break
			}
			if err != nil {
				// Intero fuori scala: nessun corso può averlo.
				n = -1
			}
			p.courseSet, p.courseID = true, n
			// Una stringa non vuota è vera in JavaScript anche se vale "0".
			p.courseTruthy = kindOf(raw) == kindString || n != 0
		}
	}

	// firstName, lastName: trim + notEmpty; null non cambia nulla.
	for _, f := range []struct {
		name string
		dst  *string
	}{{"firstName", &p.firstName}, {"lastName", &p.lastName}} {
		raw, ok := body[f.name]
		if !ok || kindOf(raw) == kindNull {
			continue
		}
		s, scalar := jsString(raw)
		if !scalar {
			errs = append(errs, invalid(f.name, raw))
			continue
		}
		s = jsTrim(s)
		if s == "" {
			v, _ := json.Marshal(s)
			errs = append(errs, invalid(f.name, v))
			continue
		}
		*f.dst = s
	}

	// Preferenze: isBoolean; si applicano solo i booleani JSON veri.
	for _, name := range notifyFields {
		raw, ok := body[name]
		if !ok || kindOf(raw) == kindNull {
			continue
		}
		s, scalar := jsString(raw)
		if !scalar || !booleanStrings[s] {
			errs = append(errs, invalid(name, raw))
			continue
		}
		if kindOf(raw) == kindBool {
			p.bools[name] = s == "true"
		}
	}

	// role: letto solo per la richiesta "docente"; ogni altro valore è
	// ignorato come nella 1.x (il ruolo si cambia da /api/users/:id).
	if raw, ok := body["role"]; ok && kindOf(raw) == kindString {
		s, _ := jsString(raw)
		p.wantsDocente = s == string(tenantdb.EnumUsersRoleDocente)
	}
	return p, errs
}

// patchMe replica PATCH /api/auth/me: matricola, corso, nome, cognome e
// preferenze di notifica, poi la transizione di stato di chi completa il
// profilo (studente con matricola e corso → approved; docente con corso
// resta pending in attesa dell'admin). Il ruolo cambia qui in un solo caso:
// uno studente pending (es. creato dal primo accesso con Google o Microsoft)
// che nel completamento del profilo si dichiara docente. Diventa docente e
// resta pending, quindi passa comunque dall'approvazione dell'admin. Il
// passaggio inverso (docente → studente) resta vietato: si approverebbe da solo.
func (h *handler) patchMe(w http.ResponseWriter, r *http.Request) error {
	id, err := identity(r)
	if err != nil {
		return err
	}
	body, err := readBody(w, r)
	if err != nil {
		return err
	}
	p, verrs := parseProfilePatch(body)
	if len(verrs) > 0 {
		return apierror.HTTP(http.StatusBadRequest, msgValidationFailed, apierror.WithDetails(verrs))
	}
	ctx := r.Context()
	q, err := queries(ctx)
	if err != nil {
		return err
	}
	cur, err := q.GetUserByID(ctx, int32(id.User.ID))
	if err != nil {
		return err
	}

	if p.courseSet && !p.courseNull && p.courseTruthy {
		ok, err := activeCourse(r, q, p.courseID)
		if err != nil {
			return err
		}
		if !ok {
			return apierror.New(apierror.CodeCourseInvalid, msgCourseInvalid)
		}
	}
	if p.matricolaSet && p.matricola != "" && (cur.Matricola == nil || *cur.Matricola != p.matricola) {
		taken, err := q.AuthMatricolaTaken(ctx, &p.matricola)
		if err != nil {
			return err
		}
		if taken {
			return apierror.New(apierror.CodeMatricolaAlreadyUsed, msgMatricolaUsed,
				apierror.WithStatus(http.StatusConflict))
		}
	}

	next := tenantdb.AuthUpdateProfileParams{
		Matricola:            cur.Matricola,
		CourseID:             cur.CourseId,
		FirstName:            cur.FirstName,
		LastName:             cur.LastName,
		EmailNotifications:   cur.EmailNotifications,
		NotifyOnConfirmation: cur.NotifyOnConfirmation,
		NotifyOnReminder:     cur.NotifyOnReminder,
		NotifyOnCancellation: cur.NotifyOnCancellation,
		Status:               cur.Status,
		Role:                 cur.Role,
		ID:                   cur.ID,
	}
	if p.wantsDocente && cur.Role == tenantdb.EnumUsersRoleStudente && cur.Status == tenantdb.EnumUsersStatusPending {
		next.Role = tenantdb.EnumUsersRoleDocente
	}
	if p.matricolaSet {
		next.Matricola = nil
		if p.matricola != "" {
			m := p.matricola
			next.Matricola = &m
		}
	}
	if p.courseSet {
		next.CourseID = nil
		if !p.courseNull {
			if p.courseID < -1<<31 || p.courseID > 1<<31-1 {
				return apierror.New(apierror.CodeCourseInvalid, msgCourseInvalid)
			}
			c := int32(p.courseID)
			next.CourseID = &c
		}
	}
	if p.firstName != "" {
		next.FirstName = p.firstName
	}
	if p.lastName != "" {
		next.LastName = p.lastName
	}
	for name, v := range p.bools {
		switch name {
		case "emailNotifications":
			next.EmailNotifications = &v
		case "notifyOnConfirmation":
			next.NotifyOnConfirmation = &v
		case "notifyOnReminder":
			next.NotifyOnReminder = &v
		case "notifyOnCancellation":
			next.NotifyOnCancellation = &v
		}
	}

	// Transizione di stato: solo chi è pending (gli admin restano invariati).
	if cur.Role != tenantdb.EnumUsersRoleAdmin &&
		cur.Status != tenantdb.EnumUsersStatusApproved && cur.Status != tenantdb.EnumUsersStatusRejected {
		hasCourse := next.CourseID != nil && *next.CourseID != 0
		switch next.Role {
		case tenantdb.EnumUsersRoleStudente:
			if next.Matricola == nil || *next.Matricola == "" {
				return apierror.New(apierror.CodeMatricolaRequired, msgMatricolaRequired)
			}
			if !hasCourse {
				return apierror.New(apierror.CodeCourseRequired, msgCourseRequired)
			}
			next.Status = tenantdb.EnumUsersStatusApproved
		case tenantdb.EnumUsersRoleDocente:
			if !hasCourse {
				return apierror.New(apierror.CodeCourseRequired, msgCourseRequired)
			}
		}
	}

	out := cur
	if profileChanged(cur, next) {
		next.Now = h.clock()
		out, err = q.AuthUpdateProfile(ctx, next)
		if err != nil {
			return mapProfileDBError(err)
		}
	}
	return writeJSON(w, http.StatusOK, struct {
		User SafeUser `json:"user"`
	}{NewSafeUser(out)})
}

// activeCourse dice se il corso esiste (non cancellato) ed è attivo.
func activeCourse(r *http.Request, q *tenantdb.Queries, id int64) (bool, error) {
	if id < 1 || id > 1<<31-1 {
		return false, nil
	}
	c, err := q.AuthCourseByID(r.Context(), int32(id))
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return c.IsActive != nil && *c.IsActive, nil
}

// profileChanged dice se c'è qualcosa da salvare: come save() di Sequelize,
// senza modifiche non si scrive (e updatedAt non cambia).
func profileChanged(cur tenantdb.User, next tenantdb.AuthUpdateProfileParams) bool {
	return !eqPtr(cur.Matricola, next.Matricola) ||
		!eqPtr(cur.CourseId, next.CourseID) ||
		cur.FirstName != next.FirstName ||
		cur.LastName != next.LastName ||
		!eqPtr(cur.EmailNotifications, next.EmailNotifications) ||
		!eqPtr(cur.NotifyOnConfirmation, next.NotifyOnConfirmation) ||
		!eqPtr(cur.NotifyOnReminder, next.NotifyOnReminder) ||
		!eqPtr(cur.NotifyOnCancellation, next.NotifyOnCancellation) ||
		cur.Status != next.Status ||
		cur.Role != next.Role
}

func eqPtr[T comparable](a, b *T) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

// mapProfileDBError traduce i vincoli violati come mapSequelizeError della
// 1.x: UNIQUE (matricola presa da un utente cancellato) → 409
// UNIQUE_VIOLATION, FK (corso 0 o inesistente) → 409 FK_VIOLATION.
func mapProfileDBError(err error) error {
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) {
		return err
	}
	switch pgErr.Code {
	case "23505":
		var fields []string
		if strings.Contains(pgErr.ConstraintName, "matricola") {
			fields = []string{"matricola"}
		}
		msg := "Esiste già un record con questi valori"
		if len(fields) > 0 {
			msg = "Esiste già un record con valore duplicato in: " + strings.Join(fields, ", ")
		}
		return apierror.New(apierror.CodeUniqueViolation, msg,
			apierror.WithStatus(http.StatusConflict), apierror.WithFields(fields...), apierror.WithCause(err))
	case "23503":
		return apierror.New(apierror.CodeFKViolation, msgFKViolation,
			apierror.WithStatus(http.StatusConflict), apierror.WithCause(err))
	}
	return err
}

// logout replica POST /api/auth/logout: tokenVersion + 1 revoca tutti i JWT
// dell'utente (questo dispositivo e gli altri) e la sfida 2FA in corso.
// Utente disattivato o sessione già revocata nel frattempo → 401
// TOKEN_REVOKED.
func (h *handler) logout(w http.ResponseWriter, r *http.Request) error {
	id, err := identity(r)
	if err != nil {
		return err
	}
	q, err := queries(r.Context())
	if err != nil {
		return err
	}
	_, err = q.AuthLogout(r.Context(), tenantdb.AuthLogoutParams{
		Now:          h.clock(),
		ID:           int32(id.User.ID),
		TokenVersion: int32(id.User.TokenVersion),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return apierror.New(apierror.CodeTokenRevoked, msgTokenRevoked, apierror.WithStatus(http.StatusUnauthorized))
	}
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, struct {
		Message string `json:"message"`
	}{msgLogoutDone})
}
