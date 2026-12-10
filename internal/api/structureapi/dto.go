package structureapi

import (
	"bytes"
	"encoding/json"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/jsonx"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// I tipi qui sotto sono la forma JSON dei modelli Sequelize della 1.x: stessi
// nomi di campo, stessi null, stesso ordine delle chiavi (attributi del
// modello nell'ordine di definizione, poi gli include). Le colonne JSON
// passano così come sono (json.RawMessage, compattato dall'encoder): NULL
// diventa null.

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

// publicInstituteInfoJSON è GET /api/structure/institutes/public: le colonne
// scelte dalla 1.x (attributes), nel suo ordine.
type publicInstituteInfoJSON struct {
	ID                           int32           `json:"id"`
	Name                         string          `json:"name"`
	Code                         *string         `json:"code"`
	LogoURL                      *string         `json:"logoUrl"`
	AppIconURL                   *string         `json:"appIconUrl"`
	Address                      *string         `json:"address"`
	City                         *string         `json:"city"`
	Country                      *string         `json:"country"`
	Copyright                    *string         `json:"copyright"`
	LegalName                    *string         `json:"legalName"`
	VatNumber                    *string         `json:"vatNumber"`
	FiscalCode                   *string         `json:"fiscalCode"`
	PecEmail                     *string         `json:"pecEmail"`
	ContactEmail                 *string         `json:"contactEmail"`
	DpoName                      *string         `json:"dpoName"`
	DpoEmail                     *string         `json:"dpoEmail"`
	JurisdictionCity             *string         `json:"jurisdictionCity"`
	SubProcessors                json.RawMessage `json:"subProcessors"`
	ModuleMonteOreEnabled        bool            `json:"moduleMonteOreEnabled"`
	ModuleInstrumentLoansEnabled bool            `json:"moduleInstrumentLoansEnabled"`
}

func newPublicInstituteInfo(i tenantdb.GetPublicInstituteInfoRow) *publicInstituteInfoJSON {
	return &publicInstituteInfoJSON{
		ID:                           i.ID,
		Name:                         i.Name,
		Code:                         i.Code,
		LogoURL:                      i.LogoUrl,
		AppIconURL:                   i.AppIconUrl,
		Address:                      i.Address,
		City:                         i.City,
		Country:                      i.Country,
		Copyright:                    i.Copyright,
		LegalName:                    i.LegalName,
		VatNumber:                    i.VatNumber,
		FiscalCode:                   i.FiscalCode,
		PecEmail:                     i.PecEmail,
		ContactEmail:                 i.ContactEmail,
		DpoName:                      i.DpoName,
		DpoEmail:                     i.DpoEmail,
		JurisdictionCity:             i.JurisdictionCity,
		SubProcessors:                rawJSON(i.SubProcessors),
		ModuleMonteOreEnabled:        i.ModuleMonteOreEnabled,
		ModuleInstrumentLoansEnabled: i.ModuleInstrumentLoansEnabled,
	}
}

// publicInstituteSummaryJSON è GET /api/public/institute: solo i dati minimi.
type publicInstituteSummaryJSON struct {
	ID        int32   `json:"id"`
	Name      string  `json:"name"`
	Code      *string `json:"code"`
	City      *string `json:"city"`
	LogoURL   *string `json:"logoUrl"`
	Copyright *string `json:"copyright"`
}

func newPublicInstituteSummary(i tenantdb.GetPublicInstituteSummaryRow) *publicInstituteSummaryJSON {
	return &publicInstituteSummaryJSON{
		ID:        i.ID,
		Name:      i.Name,
		Code:      i.Code,
		City:      i.City,
		LogoURL:   i.LogoUrl,
		Copyright: i.Copyright,
	}
}

// buildingJSON è un Building con i suoi include: "institute" c'è sempre
// (null se l'istituto è cancellato), "rooms" solo dove la 1.x lo include.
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
	// Rooms nil = chiave assente; puntatore a slice vuota = [].
	Rooms *[]roomJSON `json:"rooms,omitempty"`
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

// roomJSON è una Room con i suoi include facoltativi ("building",
// "equipment"), presenti solo dove la 1.x li include.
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
	// QrToken è il segreto del QR di check-in: solo per gli admin (vedi
	// visibility). Per gli altri la chiave manca del tutto.
	QrToken   secretString     `json:"qrToken,omitzero"`
	CreatedAt jsonx.Time       `json:"createdAt"`
	UpdatedAt jsonx.Time       `json:"updatedAt"`
	DeletedAt *jsonx.Time      `json:"deletedAt"`
	Building  *buildingJSON    `json:"building,omitempty"`
	Equipment *[]equipmentJSON `json:"equipment,omitempty"`
}

func newRoom(r tenantdb.Room, v visibility) roomJSON {
	out := roomJSON{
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
	if v.qrToken {
		out.QrToken = secretString{value: r.QrToken, visible: true}
	}
	return out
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

// courseJSON è un Course. "levels" viene per primo come nella 1.x, dove è un
// attributo con getter personalizzato.
type courseJSON struct {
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

func newCourse(c tenantdb.Course) courseJSON {
	return courseJSON{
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

// defaultCourseLevels è il ripiego del getter di Course.levels nella 1.x.
var defaultCourseLevels = json.RawMessage(`["triennio","biennio"]`)

// courseLevels replica il getter di Course.levels (models/Course.js): la
// colonna è TEXT con un JSON dentro; vuota o non valida → ["triennio","biennio"].
func courseLevels(raw *string) json.RawMessage {
	if raw == nil || *raw == "" {
		return defaultCourseLevels
	}
	b := []byte(*raw)
	if !json.Valid(b) {
		return defaultCourseLevels
	}
	return json.RawMessage(b)
}

// courseLevelJSON è un CourseLevel (non paranoid: niente deletedAt).
type courseLevelJSON struct {
	ID        int32      `json:"id"`
	Code      string     `json:"code"`
	Name      string     `json:"name"`
	SortOrder *int32     `json:"sortOrder"`
	CreatedAt jsonx.Time `json:"createdAt"`
	UpdatedAt jsonx.Time `json:"updatedAt"`
}

func newCourseLevel(l tenantdb.CourseLevel) courseLevelJSON {
	return courseLevelJSON{
		ID:        l.ID,
		Code:      l.Code,
		Name:      l.Name,
		SortOrder: l.SortOrder,
		CreatedAt: jsonx.NewTime(l.CreatedAt),
		UpdatedAt: jsonx.NewTime(l.UpdatedAt),
	}
}

// rawJSON passa una colonna json così com'è; NULL (nil) diventa null.
func rawJSON(b []byte) json.RawMessage {
	if b == nil {
		return nil
	}
	return json.RawMessage(b)
}

// secretString è una stringa nullable che si può nascondere: con visible
// false la chiave manca dal JSON (omitzero), altrimenti vale la stringa o null.
type secretString struct {
	value   *string
	visible bool
}

// IsZero implementa l'interfaccia usata da omitzero.
func (s secretString) IsZero() bool { return !s.visible }

// MarshalJSON implementa json.Marshaler senza escape HTML, come JSON.stringify.
func (s secretString) MarshalJSON() ([]byte, error) {
	if s.value == nil {
		return []byte("null"), nil
	}
	return marshalJSON(*s.value)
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
