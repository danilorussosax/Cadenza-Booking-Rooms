package authapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// Messaggi della registrazione (routes/auth.js, lib/dbErrors.js).
const (
	msgEmailRegistered = "Email già registrata"
	msgUniqueViolated  = "Vincolo di unicità violato"
)

// registration è il corpo di POST /register già validato e sanificato.
type registration struct {
	email        string
	emailOK      bool // false: normalizeEmail ha dato false
	password     string
	firstName    string
	lastName     string
	matricola    string // "" → NULL
	courseRaw    json.RawMessage
	courseTruthy bool
	role         string
}

// field è la voce di details degli errori di validazione del modello
// Sequelize (mapSequelizeError): { field, message }.
type fieldError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

// parseRegistration replica i validatori di POST /register, nell'ordine:
//
//	email     isEmail, poi normalizeEmail
//	password  isLength ≥ 10 ("Password di almeno 10 caratteri"), PASSWORD_REGEX
//	firstName notEmpty, trim, isLength ≤ 100 (idem lastName)
//	matricola facoltativo anche null: trim, isLength ≤ 50
//	courseId  facoltativo anche null: isInt
//	role      facoltativo: docente | studente
//
// I valori negli errori sono quelli visti dal singolo validatore (prima o
// dopo il trim), assenti se il campo manca, come errs.array().
func parseRegistration(body map[string]json.RawMessage) (registration, []validationError) {
	var reg registration
	var errs []validationError
	fail := func(path string, value json.RawMessage, msg string) {
		errs = append(errs, validationError{Type: "field", Value: value, Msg: msg, Path: path, Location: "body"})
	}
	str := func(s string) json.RawMessage {
		b, _ := json.Marshal(s)
		return b
	}

	// email
	raw := body["email"]
	if s, ok := fieldString(raw); !ok || !isEmail(s) {
		fail("email", raw, msgInvalidValue)
	} else {
		reg.email, reg.emailOK = normalizeEmail(s)
	}

	// password: la 1.x passa al modello il valore com'è; un valore che non è
	// una stringa non supera mai PASSWORD_REGEX.
	raw = body["password"]
	if s, ok := fieldString(raw); !ok {
		fail("password", raw, msgRegisterPwdLength)
		fail("password", raw, msgRegisterPwdPattern)
	} else {
		if validatorLength(s) < passwordMinLen {
			fail("password", raw, msgRegisterPwdLength)
		}
		if !passwordPattern(s) {
			fail("password", raw, msgRegisterPwdPattern)
		}
		reg.password = s
	}

	// firstName, lastName
	for _, f := range []struct {
		name string
		dst  *string
	}{{"firstName", &reg.firstName}, {"lastName", &reg.lastName}} {
		raw := body[f.name]
		s, ok := fieldString(raw)
		if !ok {
			fail(f.name, raw, msgInvalidValue)
			continue
		}
		if s == "" {
			fail(f.name, raw, msgInvalidValue)
		}
		s = jsTrim(s)
		if validatorLength(s) > 100 {
			fail(f.name, str(s), msgInvalidValue)
		}
		*f.dst = s
	}

	// matricola: null e assente saltano anche il trim.
	if raw, present := body["matricola"]; present && kindOf(raw) != kindNull {
		s, ok := fieldString(raw)
		if !ok {
			fail("matricola", raw, msgInvalidValue)
		} else {
			s = jsTrim(s)
			if validatorLength(s) > 50 {
				fail("matricola", str(s), msgInvalidValue)
			}
			reg.matricola = s
		}
	}

	// courseId: resta com'è (numero o stringa), solo validato.
	if raw, present := body["courseId"]; present && kindOf(raw) != kindNull {
		s, ok := fieldString(raw)
		if !ok || !isIntRE.MatchString(s) {
			fail("courseId", raw, msgInvalidValue)
		} else {
			reg.courseRaw = raw
			reg.courseTruthy = jsTruthy(raw)
		}
	}

	// role: optional() salta solo l'assente; null vale "" e non passa.
	if raw, present := body["role"]; present {
		s, ok := fieldString(raw)
		if !ok || (s != auth.RoleDocente && s != auth.RoleStudente) {
			fail("role", raw, msgInvalidValue)
		} else {
			reg.role = s
		}
	}
	return reg, errs
}

// register replica POST /api/auth/register: valida, controlla il corso,
// crea l'utente e risponde 201 { token, user }. Stato iniziale: lo studente
// con matricola e corso è subito approvato, gli altri restano in attesa (il
// docente attende l'admin). L'unicità di email e matricola la verifica il
// database, senza finestre fra controllo e inserimento.
func (h *handler) register(w http.ResponseWriter, r *http.Request) error {
	body, err := readBody(w, r)
	if err != nil {
		return err
	}
	reg, verrs := parseRegistration(body)
	if len(verrs) > 0 {
		return apierror.New(apierror.CodeValidationFailed, msgValidationFailed, apierror.WithDetails(verrs))
	}
	ctx := r.Context()
	q, err := queries(ctx)
	if err != nil {
		return err
	}

	var courseID *int32
	if reg.courseTruthy {
		s, _ := fieldString(reg.courseRaw)
		n, perr := strconv.ParseInt(strings.TrimPrefix(s, "+"), 10, 64)
		ok := false
		if perr == nil {
			ok, err = activeCourse(r, q, n)
			if err != nil {
				return err
			}
		}
		if !ok {
			return apierror.New(apierror.CodeCourseInvalid, msgCourseInvalid)
		}
		c := int32(n)
		courseID = &c
	}

	role := reg.role
	if role == "" {
		role = auth.RoleStudente
	}
	status := auth.StatusPending
	if role == auth.RoleStudente && reg.matricola != "" && courseID != nil {
		status = auth.StatusApproved
	}

	// Validazione del modello User (isEmail sull'email normalizzata).
	if !reg.emailOK || !isEmail(reg.email) {
		return apierror.New(apierror.CodeValidationFailed, msgValidationFailed,
			apierror.WithDetails([]fieldError{{Field: "email", Message: msgSequelizeEmailCheck}}))
	}

	hash, err := h.hashPassword(reg.password)
	if err != nil {
		return err
	}
	var matricola *string
	if reg.matricola != "" {
		m := reg.matricola
		matricola = &m
	}
	u, err := q.AuthFlowCreateUser(ctx, tenantdb.AuthFlowCreateUserParams{
		Email:        reg.email,
		PasswordHash: hash,
		FirstName:    reg.firstName,
		LastName:     reg.lastName,
		Matricola:    matricola,
		CourseID:     courseID,
		Role:         tenantdb.EnumUsersRole(role),
		Status:       tenantdb.EnumUsersStatus(status),
		Now:          h.clock(),
	})
	if err != nil {
		return mapRegisterError(err)
	}
	token, err := h.auth.Sign(authUser(u))
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusCreated, struct {
		Token string         `json:"token"`
		User  registeredUser `json:"user"`
	}{token, newRegisteredUser(u)})
}

// registeredUser è l'utente appena creato come lo serializza la 1.x dopo
// User.create: le chiavi seguono l'ordine in cui Sequelize valorizza
// dataValues (prima i default del modello, poi id e i campi passati, poi i
// timestamp e infine le colonne lette dal RETURNING), non quello del
// modello come nelle altre risposte. Nessun segreto, come SafeUser.
type registeredUser struct {
	M365Groups                     json.RawMessage `json:"m365Groups"`
	IsActive                       *bool           `json:"isActive"`
	EmailNotifications             *bool           `json:"emailNotifications"`
	NotifyOnConfirmation           *bool           `json:"notifyOnConfirmation"`
	NotifyOnReminder               *bool           `json:"notifyOnReminder"`
	NotifyOnCancellation           *bool           `json:"notifyOnCancellation"`
	NotifyOnAnnouncements          *bool           `json:"notifyOnAnnouncements"`
	FailedLoginAttempts            int32           `json:"failedLoginAttempts"`
	TokenVersion                   int32           `json:"tokenVersion"`
	TwoFaEnabled                   bool            `json:"twoFaEnabled"`
	MonteOreBypassDayConstraint    bool            `json:"monteOreBypassDayConstraint"`
	ID                             int32           `json:"id"`
	Email                          string          `json:"email"`
	FirstName                      string          `json:"firstName"`
	LastName                       string          `json:"lastName"`
	Matricola                      *string         `json:"matricola"`
	CourseID                       *int32          `json:"courseId"`
	Role                           string          `json:"role"`
	Status                         string          `json:"status"`
	UpdatedAt                      any             `json:"updatedAt"`
	CreatedAt                      any             `json:"createdAt"`
	GoogleID                       *string         `json:"googleId"`
	MicrosoftID                    *string         `json:"microsoftId"`
	EmailBouncedAt                 any             `json:"emailBouncedAt"`
	EmailBouncedReason             *string         `json:"emailBouncedReason"`
	ProfilePhotoURL                *string         `json:"profilePhotoUrl"`
	IcalTokenHash                  *string         `json:"icalTokenHash"`
	LastLogin                      any             `json:"lastLogin"`
	LockedUntil                    any             `json:"lockedUntil"`
	TwoFaActivatedAt               any             `json:"twoFaActivatedAt"`
	ExternalSource                 *string         `json:"externalSource"`
	ExternalID                     *string         `json:"externalId"`
	ExternalStatusNote             *string         `json:"externalStatusNote"`
	LastExternalSyncAt             any             `json:"lastExternalSyncAt"`
	ContractType                   *string         `json:"contractType"`
	MonteOreAnnualHoursOverride    *float64        `json:"monteOreAnnualHoursOverride"`
	MonteOreOverrideReason         *string         `json:"monteOreOverrideReason"`
	MonteOreOverrideSetAt          any             `json:"monteOreOverrideSetAt"`
	MonteOreOverrideSetBy          *int32          `json:"monteOreOverrideSetBy"`
	MonteOreSubmissionAllowedUntil any             `json:"monteOreSubmissionAllowedUntil"`
	DeletedAt                      any             `json:"deletedAt"`
}

func newRegisteredUser(u tenantdb.User) registeredUser {
	s := NewSafeUser(u)
	return registeredUser{
		M365Groups: s.M365Groups, IsActive: s.IsActive, EmailNotifications: s.EmailNotifications,
		NotifyOnConfirmation: s.NotifyOnConfirmation, NotifyOnReminder: s.NotifyOnReminder,
		NotifyOnCancellation: s.NotifyOnCancellation, NotifyOnAnnouncements: s.NotifyOnAnnouncements,
		FailedLoginAttempts: s.FailedLoginAttempts, TokenVersion: s.TokenVersion, TwoFaEnabled: s.TwoFaEnabled,
		MonteOreBypassDayConstraint: s.MonteOreBypassDayConstraint,
		ID:                          s.ID, Email: s.Email, FirstName: s.FirstName, LastName: s.LastName,
		Matricola: s.Matricola, CourseID: s.CourseID, Role: s.Role, Status: s.Status,
		UpdatedAt: s.UpdatedAt, CreatedAt: s.CreatedAt,
		GoogleID: s.GoogleID, MicrosoftID: s.MicrosoftID, EmailBouncedAt: s.EmailBouncedAt,
		EmailBouncedReason: s.EmailBouncedReason, ProfilePhotoURL: s.ProfilePhotoURL, IcalTokenHash: s.IcalTokenHash,
		LastLogin: s.LastLogin, LockedUntil: s.LockedUntil, TwoFaActivatedAt: s.TwoFaActivatedAt,
		ExternalSource: s.ExternalSource, ExternalID: s.ExternalID, ExternalStatusNote: s.ExternalStatusNote,
		LastExternalSyncAt: s.LastExternalSyncAt, ContractType: s.ContractType,
		MonteOreAnnualHoursOverride: s.MonteOreAnnualHoursOverride, MonteOreOverrideReason: s.MonteOreOverrideReason,
		MonteOreOverrideSetAt: s.MonteOreOverrideSetAt, MonteOreOverrideSetBy: s.MonteOreOverrideSetBy,
		MonteOreSubmissionAllowedUntil: s.MonteOreSubmissionAllowedUntil, DeletedAt: s.DeletedAt,
	}
}

// mapRegisterError traduce la violazione di unicità come la 1.x: email →
// 409 EMAIL_ALREADY_REGISTERED, matricola → 409 MATRICOLA_ALREADY_USED,
// altro → 409 UNIQUE_CONSTRAINT con i campi.
func mapRegisterError(err error) error {
	var pg *pgconn.PgError
	if !errors.As(err, &pg) || pg.Code != "23505" {
		return err
	}
	switch {
	case strings.Contains(pg.ConstraintName, "email"):
		return apierror.New(apierror.CodeEmailAlreadyRegistered, msgEmailRegistered,
			apierror.WithStatus(http.StatusConflict), apierror.WithCause(err))
	case strings.Contains(pg.ConstraintName, "matricola"):
		return apierror.New(apierror.CodeMatricolaAlreadyUsed, msgMatricolaUsed,
			apierror.WithStatus(http.StatusConflict), apierror.WithCause(err))
	}
	return apierror.New(apierror.CodeUniqueConstraint, msgUniqueViolated,
		apierror.WithStatus(http.StatusConflict), apierror.WithFields(), apierror.WithCause(err))
}
