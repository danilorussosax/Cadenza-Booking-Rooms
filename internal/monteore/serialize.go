package monteore

import (
	"encoding/json"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/jsonx"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// Serializzazione delle risposte, con le stesse chiavi e lo stesso
// annidamento di toJSON() e serializeProposal della 1.x
// (routes/monteOre/shared.js). Le colonne JSON escono come le scrive
// JSON.stringify (normalizeJSON), le date senza ora come "YYYY-MM-DD", gli
// istanti come toISOString().

// jsonCol è una colonna JSON nullable resa come la 1.x.
func jsonCol(b []byte) json.RawMessage {
	if n := normalizeJSON(b); n != nil {
		return n
	}
	return json.RawMessage("null")
}

// ProposalJSON è proposal.toJSON().
type ProposalJSON struct {
	ID                  int32   `json:"id"`
	UserID              int32   `json:"userId"`
	AcademicYear        string  `json:"academicYear"`
	ValidFrom           string  `json:"validFrom"`
	ValidTo             string  `json:"validTo"`
	TotalHoursRequested float64 `json:"totalHoursRequested"`
	// Notes è di norma *string; PUT /me risponde con il valore ricevuto
	// (la 1.x restituisce l'istanza in memoria, es. un numero).
	Notes                    any             `json:"notes"`
	Status                   string          `json:"status"`
	SubmittedAt              *jsonx.Time     `json:"submittedAt"`
	ApprovedAt               *jsonx.Time     `json:"approvedAt"`
	RejectedAt               *jsonx.Time     `json:"rejectedAt"`
	GeneratedAt              *jsonx.Time     `json:"generatedAt"`
	ApproverID               *int32          `json:"approverId"`
	RejectionReason          *string         `json:"rejectionReason"`
	CoordinatorNotes         *string         `json:"coordinatorNotes"`
	GenerationSummary        json.RawMessage `json:"generationSummary"`
	WorkingDaysCount         *int32          `json:"workingDaysCount"`
	MinRequiredHoursSnapshot *float64        `json:"minRequiredHoursSnapshot"`
	TotalHoursPlanned        float64         `json:"totalHoursPlanned"`
	ContractSnapshot         json.RawMessage `json:"contractSnapshot"`
	Revision                 int32           `json:"revision"`
	RequestCount             int32           `json:"requestCount"`
	AmendmentCount           int32           `json:"amendmentCount"`
	RequiresRevalidation     bool            `json:"requiresRevalidation"`
	RevalidationReason       *string         `json:"revalidationReason"`
	Source                   string          `json:"source"`
	ImportedAt               *jsonx.Time     `json:"importedAt"`
	ImportedByID             *int32          `json:"importedById"`
	ImportSourceRef          *string         `json:"importSourceRef"`
	CreatedAt                jsonx.Time      `json:"createdAt"`
	UpdatedAt                jsonx.Time      `json:"updatedAt"`
}

// NewProposalJSON converte una riga di monte_ore_proposals.
func NewProposalJSON(p tenantdb.MonteOreProposal) ProposalJSON {
	return ProposalJSON{
		ID: p.ID, UserID: p.UserId, AcademicYear: p.AcademicYear,
		ValidFrom: day(p.ValidFrom), ValidTo: day(p.ValidTo),
		TotalHoursRequested: p.TotalHoursRequested, Notes: strValue(p.Notes), Status: string(p.Status),
		SubmittedAt: jsonx.TimePtr(p.SubmittedAt), ApprovedAt: jsonx.TimePtr(p.ApprovedAt),
		RejectedAt: jsonx.TimePtr(p.RejectedAt), GeneratedAt: jsonx.TimePtr(p.GeneratedAt),
		ApproverID: p.ApproverId, RejectionReason: p.RejectionReason, CoordinatorNotes: p.CoordinatorNotes,
		GenerationSummary: jsonCol(p.GenerationSummary), WorkingDaysCount: p.WorkingDaysCount,
		MinRequiredHoursSnapshot: p.MinRequiredHoursSnapshot, TotalHoursPlanned: p.TotalHoursPlanned,
		ContractSnapshot: jsonCol(p.ContractSnapshot), Revision: p.Revision, RequestCount: p.RequestCount,
		AmendmentCount: p.AmendmentCount, RequiresRevalidation: p.RequiresRevalidation,
		RevalidationReason: p.RevalidationReason, Source: string(p.Source),
		ImportedAt: jsonx.TimePtr(p.ImportedAt), ImportedByID: p.ImportedById, ImportSourceRef: p.ImportSourceRef,
		CreatedAt: jsonx.NewTime(p.CreatedAt), UpdatedAt: jsonx.NewTime(p.UpdatedAt),
	}
}

// ProposalView è serializeProposal(p) con gli include della lettura:
// "user" e "approver" solo dove la 1.x li include (admin), "slots" solo nel
// dettaglio admin, "workflow" solo dove la rotta lo aggiunge.
type ProposalView struct {
	ProposalJSON
	User      *ProposalUserJSON `json:"-"`
	userSet   bool
	Schedules []ScheduleJSON
	Slots     *[]SlotJSON
	Approver  *ApproverJSON
	// approverSet: la chiave "approver" c'è (null se assente).
	approverSet bool
	Workflow    *Workflow
}

// MarshalJSON scrive le chiavi nell'ordine della 1.x: attributi, include
// (user, schedules, slots, approver) e infine workflow.
func (v ProposalView) MarshalJSON() ([]byte, error) {
	base, err := json.Marshal(v.ProposalJSON)
	if err != nil {
		return nil, err
	}
	o := &Object{vals: map[string]any{}}
	parsed, err := ParseJS(base)
	if err != nil {
		return nil, err
	}
	o = parsed.(*Object)
	if v.userSet {
		o.Set("user", jsonValue(v.User))
	}
	o.Set("schedules", jsonValue(v.Schedules))
	if v.Slots != nil {
		o.Set("slots", jsonValue(*v.Slots))
	}
	if v.approverSet {
		o.Set("approver", jsonValue(v.Approver))
	}
	if v.Workflow != nil {
		o.Set("workflow", jsonValue(v.Workflow))
	}
	return o.MarshalJSON()
}

// jsonValue converte un valore Go nel modello JavaScript (ordine conservato).
func jsonValue(v any) any {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	out, err := ParseJS(raw)
	if err != nil {
		return nil
	}
	return out
}

// ProposalUserJSON è l'include "user" delle proposte nelle rotte admin.
type ProposalUserJSON struct {
	ID                          int32    `json:"id"`
	FirstName                   string   `json:"firstName"`
	LastName                    string   `json:"lastName"`
	Email                       string   `json:"email"`
	Role                        string   `json:"role"`
	Matricola                   *string  `json:"matricola"`
	CourseID                    *int32   `json:"courseId"`
	ContractType                *string  `json:"contractType"`
	MonteOreAnnualHoursOverride *float64 `json:"monteOreAnnualHoursOverride"`
	MonteOreBypassDayConstraint bool     `json:"monteOreBypassDayConstraint"`
	MonteOreOverrideReason      *string  `json:"monteOreOverrideReason"`
}

func newProposalUser(u tenantdb.User) *ProposalUserJSON {
	return &ProposalUserJSON{
		ID: u.ID, FirstName: u.FirstName, LastName: u.LastName, Email: u.Email, Role: string(u.Role),
		Matricola: u.Matricola, CourseID: u.CourseId, ContractType: u.ContractType,
		MonteOreAnnualHoursOverride: u.MonteOreAnnualHoursOverride,
		MonteOreBypassDayConstraint: u.MonteOreBypassDayConstraint,
		MonteOreOverrideReason:      u.MonteOreOverrideReason,
	}
}

// ApproverJSON è l'include "approver".
type ApproverJSON struct {
	ID        int32  `json:"id"`
	FirstName string `json:"firstName"`
	LastName  string `json:"lastName"`
}

// ScheduleJSON è schedule.toJSON(), con l'include "room" (e la sua sede)
// nelle letture.
type ScheduleJSON struct {
	ID                  int32           `json:"id"`
	ProposalID          int32           `json:"proposalId"`
	RoomID              *int32          `json:"roomId"`
	DayOfWeek           int32           `json:"dayOfWeek"`
	StartTime           string          `json:"startTime"`
	EndTime             string          `json:"endTime"`
	BookingType         string          `json:"bookingType"`
	Purpose             *string         `json:"purpose"`
	Notes               *string         `json:"notes"`
	ExcludeDates        json.RawMessage `json:"excludeDates"`
	GeneratedBookingIDs json.RawMessage `json:"generatedBookingIds"`
	CreatedAt           jsonx.Time      `json:"createdAt"`
	UpdatedAt           jsonx.Time      `json:"updatedAt"`
	// Room: nil = chiave assente; puntatore a nil = null.
	Room **RoomJSON `json:"room,omitempty"`
}

// NewScheduleJSON converte una riga di monte_ore_schedules (senza include).
func NewScheduleJSON(s tenantdb.MonteOreSchedule) ScheduleJSON {
	return ScheduleJSON{
		ID: s.ID, ProposalID: s.ProposalId, RoomID: s.RoomId, DayOfWeek: s.DayOfWeek,
		StartTime: s.StartTime, EndTime: s.EndTime, BookingType: string(s.BookingType),
		Purpose: s.Purpose, Notes: s.Notes, ExcludeDates: jsonCol(s.ExcludeDates),
		GeneratedBookingIDs: jsonCol(s.GeneratedBookingIds),
		CreatedAt:           jsonx.NewTime(s.CreatedAt), UpdatedAt: jsonx.NewTime(s.UpdatedAt),
	}
}

// RoomJSON è l'aula di un pattern (Room senza qrToken) con la sua sede.
type RoomJSON struct {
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
	Building         *BuildingJSON           `json:"building"`
}

func newRoomJSON(r tenantdb.Room, b *BuildingJSON) *RoomJSON {
	return &RoomJSON{
		ID: r.ID, BuildingID: r.BuildingId, Name: r.Name, Code: r.Code, Floor: r.Floor,
		Capacity: r.Capacity, Type: r.Type, AllowedRoles: jsonCol(r.AllowedRoles),
		AllowedCourseIDs: jsonCol(r.AllowedCourseIds), IsBookable: r.IsBookable,
		RequireCheckIn: r.RequireCheckIn, RequiresApproval: r.RequiresApproval, Notes: r.Notes,
		PhotoURL: r.PhotoUrl, CreatedAt: jsonx.NewTime(r.CreatedAt), UpdatedAt: jsonx.NewTime(r.UpdatedAt),
		DeletedAt: jsonx.TimePtr(r.DeletedAt), Building: b,
	}
}

// BuildingJSON è la sede dell'aula (include "building", senza istituto).
type BuildingJSON struct {
	ID                              int32       `json:"id"`
	InstituteID                     int32       `json:"instituteId"`
	Name                            string      `json:"name"`
	Code                            *string     `json:"code"`
	Address                         *string     `json:"address"`
	Floors                          any         `json:"floors"`
	Description                     *string     `json:"description"`
	DisplayEnabled                  bool        `json:"displayEnabled"`
	DisplayIntervalSec              int32       `json:"displayIntervalSec"`
	DisplayConcertsDays             int32       `json:"displayConcertsDays"`
	DisplayConcertsEnabled          bool        `json:"displayConcertsEnabled"`
	DisplayConcertsCount            int32       `json:"displayConcertsCount"`
	DisplayConcertsIntervalSec      int32       `json:"displayConcertsIntervalSec"`
	DisplayBookingsEnabled          bool        `json:"displayBookingsEnabled"`
	DisplayAnnouncementsEnabled     bool        `json:"displayAnnouncementsEnabled"`
	DisplayAnnouncementsCount       int32       `json:"displayAnnouncementsCount"`
	DisplayAnnouncementsIntervalSec int32       `json:"displayAnnouncementsIntervalSec"`
	DisplayAnnouncementsPinnedOnly  bool        `json:"displayAnnouncementsPinnedOnly"`
	DisplayViewMode                 string      `json:"displayViewMode"`
	CheckInDefault                  bool        `json:"checkInDefault"`
	CreatedAt                       jsonx.Time  `json:"createdAt"`
	UpdatedAt                       jsonx.Time  `json:"updatedAt"`
	DeletedAt                       *jsonx.Time `json:"deletedAt"`
}

func newBuildingJSON(b tenantdb.Building) *BuildingJSON {
	return &BuildingJSON{
		ID: b.ID, InstituteID: b.InstituteId, Name: b.Name, Code: b.Code, Address: b.Address,
		Floors: jsonCol(b.Floors), Description: b.Description, DisplayEnabled: b.DisplayEnabled,
		DisplayIntervalSec: b.DisplayIntervalSec, DisplayConcertsDays: b.DisplayConcertsDays,
		DisplayConcertsEnabled: b.DisplayConcertsEnabled, DisplayConcertsCount: b.DisplayConcertsCount,
		DisplayConcertsIntervalSec: b.DisplayConcertsIntervalSec, DisplayBookingsEnabled: b.DisplayBookingsEnabled,
		DisplayAnnouncementsEnabled: b.DisplayAnnouncementsEnabled, DisplayAnnouncementsCount: b.DisplayAnnouncementsCount,
		DisplayAnnouncementsIntervalSec: b.DisplayAnnouncementsIntervalSec,
		DisplayAnnouncementsPinnedOnly:  b.DisplayAnnouncementsPinnedOnly,
		DisplayViewMode:                 string(b.DisplayViewMode), CheckInDefault: b.CheckInDefault,
		CreatedAt: jsonx.NewTime(b.CreatedAt), UpdatedAt: jsonx.NewTime(b.UpdatedAt), DeletedAt: jsonx.TimePtr(b.DeletedAt),
	}
}

// SlotJSON è slot.toJSON().
type SlotJSON struct {
	ID             int32      `json:"id"`
	ProposalID     int32      `json:"proposalId"`
	ScheduleID     *int32     `json:"scheduleId"`
	Date           string     `json:"date"`
	DayOfWeek      int32      `json:"dayOfWeek"`
	StartTime      string     `json:"startTime"`
	EndTime        string     `json:"endTime"`
	IsActive       bool       `json:"isActive"`
	IsLocked       bool       `json:"isLocked"`
	LockReason     *string    `json:"lockReason"`
	OriginalActive bool       `json:"originalActive"`
	BookingID      *int32     `json:"bookingId"`
	RoomID         *int32     `json:"roomId"`
	BookingType    *string    `json:"bookingType"`
	Purpose        *string    `json:"purpose"`
	CreatedAt      jsonx.Time `json:"createdAt"`
	UpdatedAt      jsonx.Time `json:"updatedAt"`
}

// NewSlotJSON converte una riga di monte_ore_slots.
func NewSlotJSON(s tenantdb.MonteOreSlot) SlotJSON {
	return SlotJSON{
		ID: s.ID, ProposalID: s.ProposalId, ScheduleID: s.ScheduleId, Date: day(s.Date),
		DayOfWeek: s.DayOfWeek, StartTime: s.StartTime, EndTime: s.EndTime, IsActive: s.IsActive,
		IsLocked: s.IsLocked, LockReason: s.LockReason, OriginalActive: s.OriginalActive,
		BookingID: s.BookingId, RoomID: s.RoomId, BookingType: s.BookingType, Purpose: s.Purpose,
		CreatedAt: jsonx.NewTime(s.CreatedAt), UpdatedAt: jsonx.NewTime(s.UpdatedAt),
	}
}

// AmendmentJSON è amendment.toJSON().
type AmendmentJSON struct {
	ID              int32           `json:"id"`
	ProposalID      int32           `json:"proposalId"`
	RequesterID     int32           `json:"requesterId"`
	SlotID          *int32          `json:"slotId"`
	Kind            string          `json:"kind"`
	BeforeSnapshot  json.RawMessage `json:"beforeSnapshot"`
	AfterSnapshot   json.RawMessage `json:"afterSnapshot"`
	Operations      json.RawMessage `json:"operations"`
	FinalOperations json.RawMessage `json:"finalOperations"`
	BaseRevision    *int32          `json:"baseRevision"`
	DecisionNotes   *string         `json:"decisionNotes"`
	IdempotencyKey  *string         `json:"idempotencyKey"`
	Payload         json.RawMessage `json:"payload"`
	Status          string          `json:"status"`
	RequestNotes    *string         `json:"requestNotes"`
	RejectionReason *string         `json:"rejectionReason"`
	DecidedAt       *jsonx.Time     `json:"decidedAt"`
	DecidedBy       *int32          `json:"decidedBy"`
	CreatedAt       jsonx.Time      `json:"createdAt"`
	UpdatedAt       jsonx.Time      `json:"updatedAt"`
}

// NewAmendmentJSON converte una riga di monte_ore_amendments.
func NewAmendmentJSON(a tenantdb.MonteOreAmendment) AmendmentJSON {
	return AmendmentJSON{
		ID: a.ID, ProposalID: a.ProposalId, RequesterID: a.RequesterId, SlotID: a.SlotId,
		Kind: string(a.Kind), BeforeSnapshot: jsonCol(a.BeforeSnapshot), AfterSnapshot: jsonCol(a.AfterSnapshot),
		Operations: jsonCol(a.Operations), FinalOperations: jsonCol(a.FinalOperations),
		BaseRevision: a.BaseRevision, DecisionNotes: a.DecisionNotes, IdempotencyKey: a.IdempotencyKey,
		Payload: jsonCol(a.Payload), Status: string(a.Status), RequestNotes: a.RequestNotes,
		RejectionReason: a.RejectionReason, DecidedAt: jsonx.TimePtr(a.DecidedAt), DecidedBy: a.DecidedBy,
		CreatedAt: jsonx.NewTime(a.CreatedAt), UpdatedAt: jsonx.NewTime(a.UpdatedAt),
	}
}
