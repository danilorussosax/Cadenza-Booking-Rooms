package bookingsextraapi

// Forme JSON della 1.x (toJSON di Sequelize con gli include). Le strutture di
// Booking, Room e Building sono quelle di bookingsapi: gli attributi dei
// modelli, senza checkInToken (rimosso dal modello) né qrToken delle aule (il
// segreto del QR non esce mai, come nella 1.x dopo 19e883b).

import (
	"encoding/json"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/booking/lifecycle"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/jsonx"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// bookingJSON è una Booking come la serializza Sequelize.
type bookingJSON struct {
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

func newBooking(b tenantdb.Booking) bookingJSON {
	return bookingJSON{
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

// roomJSON è una Room senza qrToken, con l'edificio (null se manca).
type roomJSON struct {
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
	Building         *buildingJSON           `json:"building"`
}

type buildingJSON struct {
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

func newRoom(r *tenantdb.Room, b *tenantdb.Building) *roomJSON {
	if r == nil {
		return nil
	}
	out := &roomJSON{
		ID:               r.ID,
		BuildingID:       r.BuildingId,
		Name:             r.Name,
		Code:             r.Code,
		Floor:            r.Floor,
		Capacity:         r.Capacity,
		Type:             r.Type,
		AllowedRoles:     rawJSON(r.AllowedRoles),
		AllowedCourseIDs: rawJSON(r.AllowedCourseIds),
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
		out.Building = &buildingJSON{
			ID:                              b.ID,
			InstituteID:                     b.InstituteId,
			Name:                            b.Name,
			Code:                            b.Code,
			Address:                         b.Address,
			Floors:                          rawJSON(b.Floors),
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
	return out
}

// bookingWithRoomJSON è una Booking con l'include room (+ building).
type bookingWithRoomJSON struct {
	bookingJSON
	Room *roomJSON `json:"room"`
}

// pendingUserJSON sono gli attributi dell'include user di GET /pending.
type pendingUserJSON struct {
	ID        int32                  `json:"id"`
	FirstName string                 `json:"firstName"`
	LastName  string                 `json:"lastName"`
	Email     string                 `json:"email"`
	Role      tenantdb.EnumUsersRole `json:"role"`
	Matricola *string                `json:"matricola"`
}

// pendingBookingJSON è una Booking di GET /pending: user e room.
type pendingBookingJSON struct {
	bookingJSON
	User *pendingUserJSON `json:"user"`
	Room *roomJSON        `json:"room"`
}

// fullBookingJSON è la Booking di fetchBookingFull: user (attributi scelti)
// e room con building.
type fullBookingJSON struct {
	bookingJSON
	User *fullUserJSON `json:"user"`
	Room *roomJSON     `json:"room"`
}

type fullUserJSON struct {
	ID                   int32                  `json:"id"`
	FirstName            string                 `json:"firstName"`
	LastName             string                 `json:"lastName"`
	Role                 tenantdb.EnumUsersRole `json:"role"`
	Email                string                 `json:"email"`
	EmailNotifications   *bool                  `json:"emailNotifications"`
	NotifyOnConfirmation *bool                  `json:"notifyOnConfirmation"`
	NotifyOnCancellation *bool                  `json:"notifyOnCancellation"`
}

func newFullBooking(f *lifecycle.Full) *fullBookingJSON {
	if f == nil {
		return nil
	}
	out := &fullBookingJSON{bookingJSON: newBooking(f.Booking), Room: newRoom(f.Room, f.Building)}
	if u := f.User; u != nil {
		out.User = &fullUserJSON{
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
	return out
}

// concertJSON è una ConcertInfo.
type concertJSON struct {
	ID          int32       `json:"id"`
	BookingID   int32       `json:"bookingId"`
	Title       string      `json:"title"`
	Performers  *string     `json:"performers"`
	Program     *string     `json:"program"`
	PosterURL   *string     `json:"posterUrl"`
	EventType   *string     `json:"eventType"`
	Description *string     `json:"description"`
	Language    *string     `json:"language"`
	CreatedAt   jsonx.Time  `json:"createdAt"`
	UpdatedAt   jsonx.Time  `json:"updatedAt"`
	DeletedAt   *jsonx.Time `json:"deletedAt"`
}

func newConcert(c tenantdb.ConcertInfo) concertJSON {
	return concertJSON{
		ID:          c.ID,
		BookingID:   c.BookingId,
		Title:       c.Title,
		Performers:  c.Performers,
		Program:     c.Program,
		PosterURL:   c.PosterUrl,
		EventType:   c.EventType,
		Description: c.Description,
		Language:    c.Language,
		CreatedAt:   jsonx.NewTime(c.CreatedAt),
		UpdatedAt:   jsonx.NewTime(c.UpdatedAt),
		DeletedAt:   jsonx.TimePtr(c.DeletedAt),
	}
}

// seriesJSON è una BookingRecurrence con room (+ building) e le occorrenze.
type seriesJSON struct {
	ID           int32                                    `json:"id"`
	UserID       int32                                    `json:"userId"`
	RoomID       int32                                    `json:"roomId"`
	Frequency    tenantdb.EnumBookingRecurrencesFrequency `json:"frequency"`
	Interval     int32                                    `json:"interval"`
	ByWeekday    json.RawMessage                          `json:"byWeekday"`
	StartDate    jsonx.Date                               `json:"startDate"`
	EndDate      jsonx.Date                               `json:"endDate"`
	ExcludeDates json.RawMessage                          `json:"excludeDates"`
	CreatedAt    jsonx.Time                               `json:"createdAt"`
	UpdatedAt    jsonx.Time                               `json:"updatedAt"`
	Room         *roomJSON                                `json:"room"`
	Occurrences  []occurrenceJSON                         `json:"occurrences"`
}

type occurrenceJSON struct {
	ID          int32                        `json:"id"`
	StartTime   jsonx.Time                   `json:"startTime"`
	EndTime     jsonx.Time                   `json:"endTime"`
	Status      *tenantdb.EnumBookingsStatus `json:"status"`
	CancelledAt *jsonx.Time                  `json:"cancelledAt"`
}

// rawJSON passa le colonne JSON come Sequelize: compatte, null se NULL.
func rawJSON(b []byte) json.RawMessage { return configkit.RawJSON(b) }
