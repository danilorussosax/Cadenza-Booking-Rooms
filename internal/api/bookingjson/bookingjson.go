// Package bookingjson serializza prenotazioni, aule ed edifici come i
// modelli Sequelize della 1.x (toJSON), per le rotte che rimandano una
// prenotazione appena creata (loadFull) o un'aula con il suo edificio. È la
// stessa forma di internal/api/bookingsapi (dto.go), resa riusabile dalle
// rotte della lista d'attesa e dei template.
//
// Room non ha mai qrToken: il segreto del QR di check-in non esce (correzione
// 19e883b della 1.x, defaultScope di Room).
package bookingjson

import (
	"encoding/json"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/booking/lifecycle"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/jsonx"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// Booking è una Booking con gli attributi del modello della 1.x
// (checkInToken non c'è: il modello l'ha rimosso).
type Booking struct {
	ID              int32                        `json:"id"`
	UserID          int32                        `json:"userId"`
	RoomID          int32                        `json:"roomId"`
	StartTime       jsonx.Time                   `json:"startTime"`
	EndTime         jsonx.Time                   `json:"endTime"`
	Purpose         *string                      `json:"purpose"`
	Type            *tenantdb.EnumBookingsType   `json:"type"`
	Status          *tenantdb.EnumBookingsStatus `json:"status"`
	Notes           *string                      `json:"notes"`
	CancelledAt     *jsonx.Time                  `json:"cancelledAt"`
	CancelReason    *string                      `json:"cancelReason"`
	ReminderSentAt  *jsonx.Time                  `json:"reminderSentAt"`
	CheckedInAt     *jsonx.Time                  `json:"checkedInAt"`
	AutoCancelledAt *jsonx.Time                  `json:"autoCancelledAt"`
	RecurrenceID    *int32                       `json:"recurrenceId"`
	Origin          string                       `json:"origin"`
	CreatedAt       jsonx.Time                   `json:"createdAt"`
	UpdatedAt       jsonx.Time                   `json:"updatedAt"`
	DeletedAt       *jsonx.Time                  `json:"deletedAt"`
}

// NewBooking converte una riga di bookings.
func NewBooking(b tenantdb.Booking) Booking {
	return Booking{
		ID:              b.ID,
		UserID:          b.UserId,
		RoomID:          b.RoomId,
		StartTime:       jsonx.NewTime(b.StartTime),
		EndTime:         jsonx.NewTime(b.EndTime),
		Purpose:         b.Purpose,
		Type:            b.Type,
		Status:          b.Status,
		Notes:           b.Notes,
		CancelledAt:     jsonx.TimePtr(b.CancelledAt),
		CancelReason:    b.CancelReason,
		ReminderSentAt:  jsonx.TimePtr(b.ReminderSentAt),
		CheckedInAt:     jsonx.TimePtr(b.CheckedInAt),
		AutoCancelledAt: jsonx.TimePtr(b.AutoCancelledAt),
		RecurrenceID:    b.RecurrenceId,
		Origin:          b.Origin,
		CreatedAt:       jsonx.NewTime(b.CreatedAt),
		UpdatedAt:       jsonx.NewTime(b.UpdatedAt),
		DeletedAt:       jsonx.TimePtr(b.DeletedAt),
	}
}

// FullBooking è la Booking di loadFull: "user" (attributi scelti) e "room"
// con "building"; un include senza riga è null.
type FullBooking struct {
	Booking
	User *BookingUser `json:"user"`
	Room *Room        `json:"room"`
}

// BookingUser sono gli attributi dell'utente caricati da loadFull.
type BookingUser struct {
	ID                   int32                  `json:"id"`
	FirstName            string                 `json:"firstName"`
	LastName             string                 `json:"lastName"`
	Role                 tenantdb.EnumUsersRole `json:"role"`
	Email                string                 `json:"email"`
	EmailNotifications   *bool                  `json:"emailNotifications"`
	NotifyOnConfirmation *bool                  `json:"notifyOnConfirmation"`
	NotifyOnCancellation *bool                  `json:"notifyOnCancellation"`
}

// Room è una Room (defaultScope: senza qrToken) con l'include "building".
type Room struct {
	ID               int32                   `json:"id"`
	BuildingID       int32                   `json:"buildingId"`
	Name             string                  `json:"name"`
	Code             *string                 `json:"code"`
	Floor            string                  `json:"floor"`
	Capacity         *int32                  `json:"capacity"`
	Type             *tenantdb.EnumRoomsType `json:"type"`
	AllowedRoles     json.RawMessage         `json:"allowedRoles"`
	AllowedCourseIDs json.RawMessage         `json:"allowedCourseIds"`
	IsBookable       *bool                   `json:"isBookable"`
	RequireCheckIn   *bool                   `json:"requireCheckIn"`
	RequiresApproval bool                    `json:"requiresApproval"`
	Notes            *string                 `json:"notes"`
	PhotoURL         *string                 `json:"photoUrl"`
	CreatedAt        jsonx.Time              `json:"createdAt"`
	UpdatedAt        jsonx.Time              `json:"updatedAt"`
	DeletedAt        *jsonx.Time             `json:"deletedAt"`
	Building         *Building               `json:"building"`
}

// Building è un Building con tutti gli attributi del modello.
type Building struct {
	ID                              int32                                 `json:"id"`
	InstituteID                     int32                                 `json:"instituteId"`
	Name                            string                                `json:"name"`
	Code                            *string                               `json:"code"`
	Address                         *string                               `json:"address"`
	Floors                          json.RawMessage                       `json:"floors"`
	Description                     *string                               `json:"description"`
	DisplayEnabled                  bool                                  `json:"displayEnabled"`
	DisplayIntervalSec              int32                                 `json:"displayIntervalSec"`
	DisplayConcertsDays             int32                                 `json:"displayConcertsDays"`
	DisplayConcertsEnabled          bool                                  `json:"displayConcertsEnabled"`
	DisplayConcertsCount            int32                                 `json:"displayConcertsCount"`
	DisplayConcertsIntervalSec      int32                                 `json:"displayConcertsIntervalSec"`
	DisplayBookingsEnabled          bool                                  `json:"displayBookingsEnabled"`
	DisplayAnnouncementsEnabled     bool                                  `json:"displayAnnouncementsEnabled"`
	DisplayAnnouncementsCount       int32                                 `json:"displayAnnouncementsCount"`
	DisplayAnnouncementsIntervalSec int32                                 `json:"displayAnnouncementsIntervalSec"`
	DisplayAnnouncementsPinnedOnly  bool                                  `json:"displayAnnouncementsPinnedOnly"`
	DisplayViewMode                 tenantdb.EnumBuildingsDisplayViewMode `json:"displayViewMode"`
	CheckInDefault                  bool                                  `json:"checkInDefault"`
	CreatedAt                       jsonx.Time                            `json:"createdAt"`
	UpdatedAt                       jsonx.Time                            `json:"updatedAt"`
	DeletedAt                       *jsonx.Time                           `json:"deletedAt"`
}

// NewRoom converte un'aula con il suo edificio (b nil → "building": null).
func NewRoom(r tenantdb.Room, b *tenantdb.Building) *Room {
	out := &Room{
		ID:               r.ID,
		BuildingID:       r.BuildingId,
		Name:             r.Name,
		Code:             r.Code,
		Floor:            r.Floor,
		Capacity:         r.Capacity,
		Type:             r.Type,
		AllowedRoles:     raw(r.AllowedRoles),
		AllowedCourseIDs: raw(r.AllowedCourseIds),
		IsBookable:       r.IsBookable,
		RequireCheckIn:   r.RequireCheckIn,
		RequiresApproval: r.RequiresApproval,
		Notes:            r.Notes,
		PhotoURL:         r.PhotoUrl,
		CreatedAt:        jsonx.NewTime(r.CreatedAt),
		UpdatedAt:        jsonx.NewTime(r.UpdatedAt),
		DeletedAt:        jsonx.TimePtr(r.DeletedAt),
	}
	if b != nil {
		out.Building = NewBuilding(*b)
	}
	return out
}

// NewBuilding converte un edificio.
func NewBuilding(b tenantdb.Building) *Building {
	return &Building{
		ID:                              b.ID,
		InstituteID:                     b.InstituteId,
		Name:                            b.Name,
		Code:                            b.Code,
		Address:                         b.Address,
		Floors:                          raw(b.Floors),
		Description:                     b.Description,
		DisplayEnabled:                  b.DisplayEnabled,
		DisplayIntervalSec:              b.DisplayIntervalSec,
		DisplayConcertsDays:             b.DisplayConcertsDays,
		DisplayConcertsEnabled:          b.DisplayConcertsEnabled,
		DisplayConcertsCount:            b.DisplayConcertsCount,
		DisplayConcertsIntervalSec:      b.DisplayConcertsIntervalSec,
		DisplayBookingsEnabled:          b.DisplayBookingsEnabled,
		DisplayAnnouncementsEnabled:     b.DisplayAnnouncementsEnabled,
		DisplayAnnouncementsCount:       b.DisplayAnnouncementsCount,
		DisplayAnnouncementsIntervalSec: b.DisplayAnnouncementsIntervalSec,
		DisplayAnnouncementsPinnedOnly:  b.DisplayAnnouncementsPinnedOnly,
		DisplayViewMode:                 b.DisplayViewMode,
		CheckInDefault:                  b.CheckInDefault,
		CreatedAt:                       jsonx.NewTime(b.CreatedAt),
		UpdatedAt:                       jsonx.NewTime(b.UpdatedAt),
		DeletedAt:                       jsonx.TimePtr(b.DeletedAt),
	}
}

// NewFull converte il risultato di lifecycle.LoadFull.
func NewFull(f *lifecycle.Full) FullBooking {
	out := FullBooking{Booking: NewBooking(f.Booking)}
	if u := f.User; u != nil {
		out.User = &BookingUser{
			ID:                   u.ID,
			FirstName:            u.FirstName,
			LastName:             u.LastName,
			Role:                 u.Role,
			Email:                u.Email,
			EmailNotifications:   u.EmailNotifications,
			NotifyOnConfirmation: u.NotifyOnConfirmation,
			NotifyOnCancellation: u.NotifyOnCancellation,
		}
	}
	if f.Room != nil {
		out.Room = NewRoom(*f.Room, f.Building)
	}
	return out
}

// raw passa le colonne JSON così come sono (null se NULL).
func raw(b []byte) json.RawMessage {
	if b == nil {
		return json.RawMessage("null")
	}
	return json.RawMessage(b)
}
