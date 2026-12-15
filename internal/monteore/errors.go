package monteore

import (
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
)

// Codici d'errore del Monte Ore (gli stessi della 1.x).
const (
	CodeValidationFailed         = "VALIDATION_FAILED"
	CodeNotFound                 = "NOT_FOUND"
	CodeForbidden                = "FORBIDDEN"
	CodeInvalidState             = "INVALID_STATE"
	CodeAcademicYearNotPublished = "ACADEMIC_YEAR_NOT_PUBLISHED"
	CodeAcademicYearArchived     = "ACADEMIC_YEAR_ARCHIVED"
	CodeOutsideSubmissionWindow  = "OUTSIDE_SUBMISSION_WINDOW"
	CodeEmptyPattern             = "EMPTY_PATTERN"
	CodeEmptyPlan                = "EMPTY_PLAN"
	CodeStaleGrid                = "STALE_GRID"
	CodeWorkingDaysOutOfRange    = "WORKING_DAYS_OUT_OF_RANGE"
	CodeImportUserNotTeacher     = "IMPORT_USER_NOT_TEACHER"
	CodeImportPlanGenerated      = "IMPORT_PLAN_GENERATED"
	CodeHoursAboveLimit          = "HOURS_ABOVE_LIMIT"
	CodeHoursNotMatchingContract = "HOURS_NOT_MATCHING_CONTRACT"
	CodeHoursBelowThreshold      = "HOURS_BELOW_THRESHOLD"
	CodeContractHoursRequired    = "CONTRACT_HOURS_REQUIRED"
	CodeDateOutsidePlan          = "DATE_OUTSIDE_PLAN"
	CodeDateOutsideCalendar      = "DATE_OUTSIDE_CALENDAR"
	CodeSlotLocked               = "SLOT_LOCKED"
	CodeMissingRoom              = "MONTE_ORE_MISSING_ROOM"
	CodeBookingConflict          = "BOOKING_CONFLICT"
	CodeDailyHoursExceeded       = "DAILY_HOURS_EXCEEDED"
	CodeBreakRequired            = "BREAK_REQUIRED"
	CodePastSlot                 = "PAST_SLOT"
	CodeRequestKeyReused         = "REQUEST_KEY_REUSED"
	CodeRevalidationRequired     = "REVALIDATION_REQUIRED"
	CodeAmendmentPending         = "AMENDMENT_PENDING"
	CodeAmendmentLimitReached    = "AMENDMENT_LIMIT_REACHED"
	CodeStaleAmendment           = "STALE_AMENDMENT"
	CodeActiveSchedule           = "ACTIVE_SCHEDULE"
	CodeSettingsNotFound         = "SETTINGS_NOT_FOUND"
	CodeSettingsIncomplete       = "SETTINGS_INCOMPLETE"
)

// Error è l'errore di dominio della 1.x (fail di monteOrePlanRules.js):
// stato HTTP, codice stabile e messaggio italiano. Le rotte lo rendono come
// l'handler centrale della 1.x: { error, code, details, params } e, per
// l'invio del piano, { error, code, violations }.
type Error struct {
	Status  int
	Code    string // "" = nessun codice (code assente nella 1.x)
	Message string
	// Params sono i parametri del messaggio (campo params della risposta).
	Params *Object
	// Violations sono le violazioni dei vincoli giornalieri (solo invio).
	Violations []Violation
	// Details sono gli errori di validazione dei modelli Sequelize
	// ({field, message}), con Message "Validazione fallita".
	Details []FieldError
	// Fields sono le colonne di un vincolo di unicità violato.
	Fields []string
}

// FieldError è un elemento di details.
type FieldError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

func (e *Error) Error() string {
	if e.Code == "" {
		return e.Message
	}
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

func newError(status int, code, msg string) *Error {
	return &Error{Status: status, Code: code, Message: msg}
}

// fail è fail(message, code = VALIDATION_FAILED, status = 400).
func fail(msg string) *Error { return newError(400, CodeValidationFailed, msg) }

// failCode è fail(message, code) con stato 400.
func failCode(msg, code string) *Error { return newError(400, code, msg) }

// validationError è un SequelizeValidationError reso da mapSequelizeError.
func validationError(details ...FieldError) *Error {
	return &Error{Status: 400, Code: CodeValidationFailed, Message: "Validazione fallita", Details: details}
}

// AsError estrae un *Error da err.
func AsError(err error) (*Error, bool) {
	var e *Error
	ok := errors.As(err, &e)
	return e, ok
}

// ErrSettingsIncomplete è l'eccezione di computeWeeks per impostazioni senza
// date delle lezioni (la rotta del calendario la rende 400 SETTINGS_INCOMPLETE).
var ErrSettingsIncomplete = errors.New("Settings monte ore mancanti o non configurate (lessonsStartDate/lessonsEndDate)")

var pgKeyRe = regexp.MustCompile(`Key \((.*?)\)=\((.*?)\)`)

// mapDBError è mapSequelizeError della 1.x: le violazioni dei vincoli del
// database diventano errori con codice stabile (UNIQUE_VIOLATION,
// EXCLUSION_VIOLATION, FK_VIOLATION, CHECK_VIOLATION); gli altri errori
// restano invariati (500).
func mapDBError(err error) error {
	var pg *pgconn.PgError
	if err == nil || !errors.As(err, &pg) {
		return err
	}
	switch pg.Code {
	case "23505":
		var fields []string
		if m := pgKeyRe.FindStringSubmatch(pg.Detail); m != nil {
			for _, f := range strings.Split(m[1], ", ") {
				fields = append(fields, strings.Trim(f, `"`))
			}
		}
		msg := "Esiste già un record con questi valori"
		if len(fields) > 0 {
			msg = "Esiste già un record con valore duplicato in: " + strings.Join(fields, ", ")
		}
		return &Error{Status: 409, Code: "UNIQUE_VIOLATION", Message: msg, Fields: fields}
	case "23P01":
		return newError(409, "EXCLUSION_VIOLATION", "Operazione in conflitto con un record esistente (sovrapposizione non permessa)")
	case "23503":
		return newError(409, "FK_VIOLATION", "Operazione bloccata: il record è ancora referenziato da altri dati")
	case "23514":
		return newError(400, "CHECK_VIOLATION", "Dati non validi per i vincoli applicati")
	}
	return err
}

const msgSelfApproval = "Non puoi decidere il tuo stesso piano: serve un altro responsabile del Monte Ore"

// notOwnPlan è la regola 2 dell'ADR-001: nessuno approva, rifiuta o rettifica
// il proprio piano, nemmeno se ha il permesso (il Direttore può anche
// insegnare). userID è il docente titolare del piano.
func notOwnPlan(userID int32, actor auth.User) error {
	if int64(userID) == actor.ID {
		return newError(403, CodeForbidden, msgSelfApproval)
	}
	return nil
}
