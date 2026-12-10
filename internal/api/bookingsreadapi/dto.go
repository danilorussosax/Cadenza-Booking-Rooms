package bookingsreadapi

import (
	"bytes"
	"encoding/json"
	"math"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/jsonx"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// I tipi qui sotto sono la forma JSON dei modelli Sequelize della 1.x: stessi
// nomi di campo, stessi null, stesso ordine delle chiavi (attributi del
// modello nell'ordine di definizione, poi gli include nell'ordine della
// query). Le colonne JSON passano così come sono (json.RawMessage): NULL
// diventa null. Un include che non trova la riga (cancellata o assente) è
// null, mai una chiave mancante.
//
// Aule, edifici, istituti e attrezzature hanno gli stessi campi di
// structureapi; i tipi sono ripetuti qui perché gli include delle
// prenotazioni hanno un annidamento diverso (building sempre presente,
// anche null, e nessuna lista "rooms").

// bookingRow è una riga di bookings con le colonne del modello Booking (le
// query della lettura restituiscono tutte questa forma).
type bookingRow = tenantdb.ListBookingsRow

// bookingJSON sono gli attributi di un Booking.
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

func newBooking(b bookingRow) bookingJSON {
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

// listBookingJSON è un elemento di GET /api/bookings: user (con matricola),
// room → building → institute e concertInfo (solo il titolo).
type listBookingJSON struct {
	bookingJSON
	User        *listUserJSON     `json:"user"`
	Room        *roomJSON         `json:"room"`
	ConcertInfo *concertTitleJSON `json:"concertInfo"`
}

// detailBookingJSON è GET /api/bookings/{id}: user (senza matricola) e room
// → building → institute più room → equipment. Niente concertInfo.
type detailBookingJSON struct {
	bookingJSON
	User *detailUserJSON `json:"user"`
	Room *roomJSON       `json:"room"`
}

// availabilityBookingJSON è un elemento di GET
// /api/bookings/availability/{roomId}: solo l'include user.
type availabilityBookingJSON struct {
	bookingJSON
	User *availabilityUserJSON `json:"user"`
}

// listUserJSON: attributes ['id','firstName','lastName','email','role','matricola'].
type listUserJSON struct {
	ID        int32                  `json:"id"`
	FirstName string                 `json:"firstName"`
	LastName  string                 `json:"lastName"`
	Email     string                 `json:"email"`
	Role      tenantdb.EnumUsersRole `json:"role"`
	Matricola *string                `json:"matricola"`
}

// detailUserJSON: attributes ['id','firstName','lastName','email','role'].
type detailUserJSON struct {
	ID        int32                  `json:"id"`
	FirstName string                 `json:"firstName"`
	LastName  string                 `json:"lastName"`
	Email     string                 `json:"email"`
	Role      tenantdb.EnumUsersRole `json:"role"`
}

// availabilityUserJSON: attributes ['id','firstName','lastName','role'].
type availabilityUserJSON struct {
	ID        int32                  `json:"id"`
	FirstName string                 `json:"firstName"`
	LastName  string                 `json:"lastName"`
	Role      tenantdb.EnumUsersRole `json:"role"`
}

type userRow = tenantdb.ListUsersForBookingsRow

func newListUser(u userRow) *listUserJSON {
	return &listUserJSON{ID: u.ID, FirstName: u.FirstName, LastName: u.LastName, Email: u.Email, Role: u.Role, Matricola: u.Matricola}
}

func newDetailUser(u userRow) *detailUserJSON {
	return &detailUserJSON{ID: u.ID, FirstName: u.FirstName, LastName: u.LastName, Email: u.Email, Role: u.Role}
}

func newAvailabilityUser(u userRow) *availabilityUserJSON {
	return &availabilityUserJSON{ID: u.ID, FirstName: u.FirstName, LastName: u.LastName, Role: u.Role}
}

// concertTitleJSON: include concertInfo con attributes ['title'].
type concertTitleJSON struct {
	Title string `json:"title"`
}

// roomJSON è una Room negli include delle prenotazioni: building c'è sempre
// (null se l'edificio è cancellato), equipment solo nel dettaglio. qrToken
// non esce mai (correzione 19e883b della 1.x).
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
	// Equipment nil = chiave assente; puntatore a slice vuota = [].
	Equipment *[]equipmentJSON `json:"equipment,omitempty"`
}

func newRoom(r tenantdb.Room, b *buildingJSON) *roomJSON {
	return &roomJSON{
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
		Building:         b,
	}
}

// buildingJSON è un Building con l'include institute (null se cancellato).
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
	Institute                       *instituteJSON                        `json:"institute"`
}

func newBuilding(b tenantdb.Building, inst *instituteJSON) *buildingJSON {
	return &buildingJSON{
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
		Institute:                       inst,
	}
}

// instituteJSON è un Institute completo, come negli include della 1.x.
type instituteJSON struct {
	ID                             int32           `json:"id"`
	Name                           string          `json:"name"`
	Code                           *string         `json:"code"`
	Address                        *string         `json:"address"`
	City                           *string         `json:"city"`
	Country                        *string         `json:"country"`
	Timezone                       *string         `json:"timezone"`
	Description                    *string         `json:"description"`
	LogoURL                        *string         `json:"logoUrl"`
	AppIconURL                     *string         `json:"appIconUrl"`
	Copyright                      *string         `json:"copyright"`
	LegalName                      *string         `json:"legalName"`
	VatNumber                      *string         `json:"vatNumber"`
	FiscalCode                     *string         `json:"fiscalCode"`
	PecEmail                       *string         `json:"pecEmail"`
	ContactEmail                   *string         `json:"contactEmail"`
	DpoName                        *string         `json:"dpoName"`
	DpoEmail                       *string         `json:"dpoEmail"`
	JurisdictionCity               *string         `json:"jurisdictionCity"`
	SubProcessors                  json.RawMessage `json:"subProcessors"`
	CheckInRequireInstituteNetwork bool            `json:"checkInRequireInstituteNetwork"`
	InstituteNetworkCidrs          json.RawMessage `json:"instituteNetworkCidrs"`
	ModuleMonteOreEnabled          bool            `json:"moduleMonteOreEnabled"`
	ModuleInstrumentLoansEnabled   bool            `json:"moduleInstrumentLoansEnabled"`
	InitialSetupLinkTtlDays        int32           `json:"initialSetupLinkTtlDays"`
	CreatedAt                      jsonx.Time      `json:"createdAt"`
	UpdatedAt                      jsonx.Time      `json:"updatedAt"`
	DeletedAt                      *jsonx.Time     `json:"deletedAt"`
}

func newInstitute(i tenantdb.Institute) *instituteJSON {
	return &instituteJSON{
		ID:                             i.ID,
		Name:                           i.Name,
		Code:                           i.Code,
		Address:                        i.Address,
		City:                           i.City,
		Country:                        i.Country,
		Timezone:                       i.Timezone,
		Description:                    i.Description,
		LogoURL:                        i.LogoUrl,
		AppIconURL:                     i.AppIconUrl,
		Copyright:                      i.Copyright,
		LegalName:                      i.LegalName,
		VatNumber:                      i.VatNumber,
		FiscalCode:                     i.FiscalCode,
		PecEmail:                       i.PecEmail,
		ContactEmail:                   i.ContactEmail,
		DpoName:                        i.DpoName,
		DpoEmail:                       i.DpoEmail,
		JurisdictionCity:               i.JurisdictionCity,
		SubProcessors:                  rawJSON(i.SubProcessors),
		CheckInRequireInstituteNetwork: i.CheckInRequireInstituteNetwork,
		InstituteNetworkCidrs:          rawJSON(i.InstituteNetworkCidrs),
		ModuleMonteOreEnabled:          i.ModuleMonteOreEnabled,
		ModuleInstrumentLoansEnabled:   i.ModuleInstrumentLoansEnabled,
		InitialSetupLinkTtlDays:        i.InitialSetupLinkTtlDays,
		CreatedAt:                      jsonx.NewTime(i.CreatedAt),
		UpdatedAt:                      jsonx.NewTime(i.UpdatedAt),
		DeletedAt:                      jsonx.TimePtr(i.DeletedAt),
	}
}

// equipmentJSON è un'Equipment (include "equipment" di una Room).
type equipmentJSON struct {
	ID           int32                       `json:"id"`
	RoomID       int32                       `json:"roomId"`
	Name         string                      `json:"name"`
	Type         *tenantdb.EnumEquipmentType `json:"type"`
	Brand        *string                     `json:"brand"`
	Model        *string                     `json:"model"`
	Quantity     *int32                      `json:"quantity"`
	SerialNumber *string                     `json:"serialNumber"`
	Notes        *string                     `json:"notes"`
	IsWorking    *bool                       `json:"isWorking"`
	CreatedAt    jsonx.Time                  `json:"createdAt"`
	UpdatedAt    jsonx.Time                  `json:"updatedAt"`
	DeletedAt    *jsonx.Time                 `json:"deletedAt"`
}

func newEquipment(e tenantdb.Equipment) equipmentJSON {
	return equipmentJSON{
		ID:           e.ID,
		RoomID:       e.RoomId,
		Name:         e.Name,
		Type:         e.Type,
		Brand:        e.Brand,
		Model:        e.Model,
		Quantity:     e.Quantity,
		SerialNumber: e.SerialNumber,
		Notes:        e.Notes,
		IsWorking:    e.IsWorking,
		CreatedAt:    jsonx.NewTime(e.CreatedAt),
		UpdatedAt:    jsonx.NewTime(e.UpdatedAt),
		DeletedAt:    jsonx.TimePtr(e.DeletedAt),
	}
}

// checkInConfigJSON è checkInConfig di GET /api/bookings.
type checkInConfigJSON struct {
	EarlyMinutes int `json:"earlyMinutes"`
	GraceMinutes int `json:"graceMinutes"`
}

// ---------------------------------------------------------------------------
// usage/me
// ---------------------------------------------------------------------------

type usageJSON struct {
	Unlimited   bool             `json:"unlimited"`
	Weekly      weeklyUsageJSON  `json:"weekly"`
	Daily       dailyUsageJSON   `json:"daily"`
	Global      []quotaUsageJSON `json:"global"`
	ByRoomType  []quotaUsageJSON `json:"byRoomType"`
	ByEquipment []quotaUsageJSON `json:"byEquipment"`
}

type weeklyUsageJSON struct {
	Max            *int32    `json:"max"`
	UsedHours      jsNumber  `json:"usedHours"`
	RemainingHours *jsNumber `json:"remainingHours"`
	PeriodFrom     string    `json:"periodFrom"`
	PeriodTo       string    `json:"periodTo"`
}

type dailyUsageJSON struct {
	Max            *int32    `json:"max"`
	UsedHours      jsNumber  `json:"usedHours"`
	RemainingHours *jsNumber `json:"remainingHours"`
}

type quotaUsageJSON struct {
	ID                 int32                               `json:"id"`
	ScopeKind          tenantdb.EnumBookingQuotasScopeKind `json:"scopeKind"`
	ScopeValue         *string                             `json:"scopeValue"`
	MaxHoursPerWeek    int32                               `json:"maxHoursPerWeek"`
	MaxHoursPerDay     int32                               `json:"maxHoursPerDay"`
	UsedHoursWeek      jsNumber                            `json:"usedHoursWeek"`
	UsedHoursDay       jsNumber                            `json:"usedHoursDay"`
	RemainingHoursWeek *jsNumber                           `json:"remainingHoursWeek"`
	RemainingHoursDay  *jsNumber                           `json:"remainingHoursDay"`
}

// jsNumber è un numero serializzato come JSON.stringify: -0 diventa 0.
type jsNumber float64

// MarshalJSON implementa json.Marshaler.
func (n jsNumber) MarshalJSON() ([]byte, error) {
	f := float64(n)
	if f == 0 {
		f = 0 // anche -0
	}
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return []byte("null"), nil // JSON.stringify(NaN) === 'null'
	}
	return json.Marshal(f)
}

func numPtr(f float64) *jsNumber {
	n := jsNumber(f)
	return &n
}

// rawJSON passa una colonna json così com'è; NULL (nil) diventa null.
func rawJSON(b []byte) json.RawMessage {
	if b == nil {
		return nil
	}
	return json.RawMessage(b)
}

// marshalJSON serializza v come JSON.stringify: niente escape di <, >, & e
// nessun a capo finale.
func marshalJSON(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
}
