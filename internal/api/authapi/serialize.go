package authapi

import (
	"encoding/json"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/jsonx"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// SafeUser è l'utente come User.toSafeJSON della 1.x: tutte le colonne di
// users nell'ordine del modello Sequelize (lo stesso della SELECT), meno i
// segreti passwordHash, twoFaSecretEncrypted, twoFaChallenge,
// twoFaRecoveryCodes e botBindingChallenge, che qui non hanno un campo e
// quindi non possono finire in una risposta.
type SafeUser struct {
	ID                             int32           `json:"id"`
	Email                          string          `json:"email"`
	FirstName                      string          `json:"firstName"`
	LastName                       string          `json:"lastName"`
	Role                           string          `json:"role"`
	Status                         string          `json:"status"`
	Matricola                      *string         `json:"matricola"`
	CourseID                       *int32          `json:"courseId"`
	GoogleID                       *string         `json:"googleId"`
	MicrosoftID                    *string         `json:"microsoftId"`
	M365Groups                     json.RawMessage `json:"m365Groups"`
	IsActive                       *bool           `json:"isActive"`
	EmailNotifications             *bool           `json:"emailNotifications"`
	NotifyOnConfirmation           *bool           `json:"notifyOnConfirmation"`
	NotifyOnReminder               *bool           `json:"notifyOnReminder"`
	NotifyOnCancellation           *bool           `json:"notifyOnCancellation"`
	NotifyOnAnnouncements          *bool           `json:"notifyOnAnnouncements"`
	EmailBouncedAt                 *jsonx.Time     `json:"emailBouncedAt"`
	EmailBouncedReason             *string         `json:"emailBouncedReason"`
	ProfilePhotoURL                *string         `json:"profilePhotoUrl"`
	IcalTokenHash                  *string         `json:"icalTokenHash"`
	LastLogin                      *jsonx.Time     `json:"lastLogin"`
	FailedLoginAttempts            int32           `json:"failedLoginAttempts"`
	LockedUntil                    *jsonx.Time     `json:"lockedUntil"`
	TokenVersion                   int32           `json:"tokenVersion"`
	TwoFaEnabled                   bool            `json:"twoFaEnabled"`
	TwoFaActivatedAt               *jsonx.Time     `json:"twoFaActivatedAt"`
	ExternalSource                 *string         `json:"externalSource"`
	ExternalID                     *string         `json:"externalId"`
	ExternalStatusNote             *string         `json:"externalStatusNote"`
	LastExternalSyncAt             *jsonx.Time     `json:"lastExternalSyncAt"`
	ContractType                   *string         `json:"contractType"`
	MonteOreAnnualHoursOverride    *float64        `json:"monteOreAnnualHoursOverride"`
	MonteOreBypassDayConstraint    bool            `json:"monteOreBypassDayConstraint"`
	MonteOreOverrideReason         *string         `json:"monteOreOverrideReason"`
	MonteOreOverrideSetAt          *jsonx.Time     `json:"monteOreOverrideSetAt"`
	MonteOreOverrideSetBy          *int32          `json:"monteOreOverrideSetBy"`
	MonteOreSubmissionAllowedUntil *jsonx.Date     `json:"monteOreSubmissionAllowedUntil"`
	CreatedAt                      jsonx.Time      `json:"createdAt"`
	UpdatedAt                      jsonx.Time      `json:"updatedAt"`
	DeletedAt                      *jsonx.Time     `json:"deletedAt"`
}

// NewSafeUser serializza una riga di users come toSafeJSON.
func NewSafeUser(u tenantdb.User) SafeUser {
	groups := json.RawMessage(u.M365Groups)
	if len(groups) == 0 || !json.Valid(groups) {
		// La colonna è NOT NULL DEFAULT '[]': il ripiego è il default.
		groups = json.RawMessage("[]")
	}
	return SafeUser{
		ID:                             u.ID,
		Email:                          u.Email,
		FirstName:                      u.FirstName,
		LastName:                       u.LastName,
		Role:                           string(u.Role),
		Status:                         string(u.Status),
		Matricola:                      u.Matricola,
		CourseID:                       u.CourseId,
		GoogleID:                       u.GoogleId,
		MicrosoftID:                    u.MicrosoftId,
		M365Groups:                     groups,
		IsActive:                       u.IsActive,
		EmailNotifications:             u.EmailNotifications,
		NotifyOnConfirmation:           u.NotifyOnConfirmation,
		NotifyOnReminder:               u.NotifyOnReminder,
		NotifyOnCancellation:           u.NotifyOnCancellation,
		NotifyOnAnnouncements:          u.NotifyOnAnnouncements,
		EmailBouncedAt:                 jsonx.TimePtr(u.EmailBouncedAt),
		EmailBouncedReason:             u.EmailBouncedReason,
		ProfilePhotoURL:                u.ProfilePhotoUrl,
		IcalTokenHash:                  u.IcalTokenHash,
		LastLogin:                      jsonx.TimePtr(u.LastLogin),
		FailedLoginAttempts:            u.FailedLoginAttempts,
		LockedUntil:                    jsonx.TimePtr(u.LockedUntil),
		TokenVersion:                   u.TokenVersion,
		TwoFaEnabled:                   u.TwoFaEnabled,
		TwoFaActivatedAt:               jsonx.TimePtr(u.TwoFaActivatedAt),
		ExternalSource:                 u.ExternalSource,
		ExternalID:                     u.ExternalId,
		ExternalStatusNote:             u.ExternalStatusNote,
		LastExternalSyncAt:             jsonx.TimePtr(u.LastExternalSyncAt),
		ContractType:                   u.ContractType,
		MonteOreAnnualHoursOverride:    u.MonteOreAnnualHoursOverride,
		MonteOreBypassDayConstraint:    u.MonteOreBypassDayConstraint,
		MonteOreOverrideReason:         u.MonteOreOverrideReason,
		MonteOreOverrideSetAt:          jsonx.TimePtr(u.MonteOreOverrideSetAt),
		MonteOreOverrideSetBy:          u.MonteOreOverrideSetBy,
		MonteOreSubmissionAllowedUntil: jsonx.DatePtr(u.MonteOreSubmissionAllowedUntil),
		CreatedAt:                      jsonx.NewTime(u.CreatedAt),
		UpdatedAt:                      jsonx.NewTime(u.UpdatedAt),
		DeletedAt:                      jsonx.TimePtr(u.DeletedAt),
	}
}

// SafeUserWithCourse è la risposta di GET /me: l'utente seguito da "course"
// (null se l'utente non ha corso o il corso è cancellato), come l'include
// { model: Course, as: 'course' } della 1.x.
type SafeUserWithCourse struct {
	SafeUser
	Course *CourseJSON `json:"course"`
}

// CourseJSON è il corso come Course.toJSON della 1.x. "levels" viene per
// primo perché Sequelize mette davanti i campi con getter personalizzato.
type CourseJSON struct {
	Levels      json.RawMessage `json:"levels"`
	ID          int32           `json:"id"`
	Code        string          `json:"code"`
	Name        string          `json:"name"`
	Department  *string         `json:"department"`
	Description *string         `json:"description"`
	IsActive    *bool           `json:"isActive"`
	CreatedAt   jsonx.Time      `json:"createdAt"`
	UpdatedAt   jsonx.Time      `json:"updatedAt"`
	DeletedAt   *jsonx.Time     `json:"deletedAt"`
}

// defaultLevels è il ripiego del getter di Course.levels.
var defaultLevels = json.RawMessage(`["triennio","biennio"]`)

// NewCourseJSON serializza una riga di courses come Course.toJSON.
func NewCourseJSON(c tenantdb.Course) CourseJSON {
	return CourseJSON{
		Levels:      courseLevels(c.Levels),
		ID:          c.ID,
		Code:        c.Code,
		Name:        c.Name,
		Department:  c.Department,
		Description: c.Description,
		IsActive:    c.IsActive,
		CreatedAt:   jsonx.NewTime(c.CreatedAt),
		UpdatedAt:   jsonx.NewTime(c.UpdatedAt),
		DeletedAt:   jsonx.TimePtr(c.DeletedAt),
	}
}

// courseLevels replica il getter di Course.levels: testo vuoto o JSON non
// valido → ["triennio","biennio"], altrimenti il valore JSON salvato.
func courseLevels(raw *string) json.RawMessage {
	if raw == nil || *raw == "" || !json.Valid([]byte(*raw)) {
		return defaultLevels
	}
	return json.RawMessage(*raw)
}
