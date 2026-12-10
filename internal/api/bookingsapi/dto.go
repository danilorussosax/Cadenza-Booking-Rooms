package bookingsapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/booking"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/booking/lifecycle"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/jsonx"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// bookingJSON è una Booking come la serializza Sequelize: gli attributi del
// modello della 1.x (checkInToken non c'è: la colonna esiste ma il modello
// l'ha rimossa).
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

// fullBookingJSON è la Booking di loadFull: con "user" (attributi scelti) e
// "room" con "building". Un include senza riga è null.
type fullBookingJSON struct {
	bookingJSON
	User *bookingUserJSON `json:"user"`
	Room *roomJSON        `json:"room"`
}

type bookingUserJSON struct {
	ID                   int32                  `json:"id"`
	FirstName            string                 `json:"firstName"`
	LastName             string                 `json:"lastName"`
	Role                 tenantdb.EnumUsersRole `json:"role"`
	Email                string                 `json:"email"`
	EmailNotifications   *bool                  `json:"emailNotifications"`
	NotifyOnConfirmation *bool                  `json:"notifyOnConfirmation"`
	NotifyOnCancellation *bool                  `json:"notifyOnCancellation"`
}

// roomJSON è una Room senza qrToken: il segreto del QR di check-in non esce
// mai (come la 1.x dopo 19e883b).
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

func newFullBooking(f *lifecycle.Full) fullBookingJSON {
	out := fullBookingJSON{bookingJSON: newBooking(f.Booking)}
	if u := f.User; u != nil {
		out.User = &bookingUserJSON{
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
	if r := f.Room; r != nil {
		out.Room = &roomJSON{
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
		if b := f.Building; b != nil {
			out.Room.Building = &buildingJSON{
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
	}
	return out
}

// suggestionJSON è un'alternativa di findAlternatives della 1.x.
type suggestionJSON struct {
	RoomID    int64      `json:"roomId"`
	StartTime jsonx.Time `json:"startTime"`
	EndTime   jsonx.Time `json:"endTime"`
	Reason    string     `json:"reason"`
}

func newSuggestions(in []booking.Suggestion) []suggestionJSON {
	out := make([]suggestionJSON, 0, len(in))
	for _, s := range in {
		out = append(out, suggestionJSON{
			RoomID: s.RoomID, StartTime: jsonx.NewTime(s.Start), EndTime: jsonx.NewTime(s.End), Reason: s.Reason,
		})
	}
	return out
}

// conflictJSON è conflictsWith: ownerLabel solo per docenti e admin.
type conflictJSON struct {
	BookingID  int64   `json:"bookingId"`
	OwnerLabel *string `json:"ownerLabel"`
}

// rawJSON passa le colonne JSON così come sono (null se NULL).
func rawJSON(b []byte) json.RawMessage {
	if b == nil {
		return nil
	}
	return json.RawMessage(b)
}

// writeJSON scrive v come res.status(status).json(v) di Express: niente
// escape di <, >, & e nessun a capo finale.
func writeJSON(w http.ResponseWriter, status int, v any) error {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return err
	}
	data := bytes.TrimSuffix(buf.Bytes(), []byte("\n"))
	h := w.Header()
	h.Set("Content-Type", "application/json; charset=utf-8")
	h.Set("Content-Length", strconv.Itoa(len(data)))
	w.WriteHeader(status)
	_, _ = w.Write(data)
	return nil
}
