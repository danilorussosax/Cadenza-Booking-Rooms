package monteore

import (
	"bytes"
	"encoding/json"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/jsonx"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// Stati della proposta (monteOrePlanRules.STATUS).
const (
	StatusDraft     = "draft"
	StatusSubmitted = "submitted"
	StatusApproved  = "approved"
	StatusGenerated = "generated"
	StatusRejected  = "rejected"
)

// IsTeacherEditable: il docente modifica direttamente pattern e griglia.
func IsTeacherEditable(status string) bool {
	return status == StatusDraft || status == StatusRejected
}

// IsAmendable: il piano è operativo e cambia solo con variazioni.
func IsAmendable(status string) bool {
	return status == StatusApproved || status == StatusGenerated
}

// IsApprovable: l'admin può approvare e generare.
func IsApprovable(status string) bool {
	return status == StatusSubmitted || status == StatusApproved
}

// IsRevertible: l'admin può riportare in bozza (generated richiede lo sblocco).
func IsRevertible(status string) bool {
	return status == StatusSubmitted || status == StatusApproved
}

// IsImportReplaceable: un import lo sovrascrive senza force.
func IsImportReplaceable(status string) bool {
	return status == StatusDraft || status == StatusSubmitted || status == StatusRejected
}

// DefaultMinHours è la soglia storica (CCNL) senza impostazioni.
const DefaultMinHours = 324

// Settings è una riga di monte_ore_settings con le date come stringhe.
type Settings struct {
	ID                    int32
	InstituteID           int32
	AcademicYear          string
	Status                string
	AcademicYearStart     string
	AcademicYearEnd       string
	LessonsStartDate      string
	LessonsEndDate        string
	SubmissionWindowStart string
	SubmissionWindowEnd   string
	MinRequiredHours      float64
	MaxAmendmentsPerYear  int32
	IsActiveForTeachers   bool
	MaxHoursPerDay        *float64
	DailyBreakAfterHours  *float64
	DailyBreakMinutes     *int32
	CreatedAt, UpdatedAt  time.Time
}

func newSettings(r tenantdb.MonteOreSetting) *Settings {
	return &Settings{
		ID: r.ID, InstituteID: r.InstituteId, AcademicYear: r.AcademicYear, Status: r.Status,
		AcademicYearStart: day(r.AcademicYearStart), AcademicYearEnd: day(r.AcademicYearEnd),
		LessonsStartDate: day(r.LessonsStartDate), LessonsEndDate: day(r.LessonsEndDate),
		SubmissionWindowStart: day(r.SubmissionWindowStart), SubmissionWindowEnd: day(r.SubmissionWindowEnd),
		MinRequiredHours: r.MinRequiredHours, MaxAmendmentsPerYear: r.MaxAmendmentsPerYear,
		IsActiveForTeachers: r.IsActiveForTeachers, MaxHoursPerDay: r.MaxHoursPerDay,
		DailyBreakAfterHours: r.DailyBreakAfterHours, DailyBreakMinutes: r.DailyBreakMinutes,
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
}

// MarshalJSON è settings.toJSON() della 1.x.
func (s *Settings) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		ID                    int32      `json:"id"`
		InstituteID           int32      `json:"instituteId"`
		AcademicYear          string     `json:"academicYear"`
		Status                string     `json:"status"`
		AcademicYearStart     string     `json:"academicYearStart"`
		AcademicYearEnd       string     `json:"academicYearEnd"`
		LessonsStartDate      string     `json:"lessonsStartDate"`
		LessonsEndDate        string     `json:"lessonsEndDate"`
		SubmissionWindowStart string     `json:"submissionWindowStart"`
		SubmissionWindowEnd   string     `json:"submissionWindowEnd"`
		MinRequiredHours      float64    `json:"minRequiredHours"`
		MaxAmendmentsPerYear  int32      `json:"maxAmendmentsPerYear"`
		IsActiveForTeachers   bool       `json:"isActiveForTeachers"`
		MaxHoursPerDay        *float64   `json:"maxHoursPerDay"`
		DailyBreakAfterHours  *float64   `json:"dailyBreakAfterHours"`
		DailyBreakMinutes     *int32     `json:"dailyBreakMinutes"`
		CreatedAt             jsonx.Time `json:"createdAt"`
		UpdatedAt             jsonx.Time `json:"updatedAt"`
	}{s.ID, s.InstituteID, s.AcademicYear, s.Status, s.AcademicYearStart, s.AcademicYearEnd,
		s.LessonsStartDate, s.LessonsEndDate, s.SubmissionWindowStart, s.SubmissionWindowEnd,
		s.MinRequiredHours, s.MaxAmendmentsPerYear, s.IsActiveForTeachers, s.MaxHoursPerDay,
		s.DailyBreakAfterHours, s.DailyBreakMinutes, jsonx.NewTime(s.CreatedAt), jsonx.NewTime(s.UpdatedAt)})
}

// Suspension è un periodo di sospensione delle lezioni.
type Suspension struct {
	ID           int32
	InstituteID  int32
	AcademicYear string
	Name         string
	DateFrom     string
	DateTo       string
	Kind         string
	Category     string
}

func newSuspension(r tenantdb.MonteOreSuspension) Suspension {
	return Suspension{
		ID: r.ID, InstituteID: r.InstituteId, AcademicYear: r.AcademicYear, Name: r.Name,
		DateFrom: day(r.DateFrom), DateTo: day(r.DateTo), Kind: string(r.Kind), Category: string(r.Category),
	}
}

// day formatta una colonna date come la stringa DATEONLY di Sequelize.
func day(t time.Time) string { return t.Format(dateLayout) }

// Slot è un'occorrenza del piano "risolta" (resolveSlots della 1.x): aula,
// tipo e attività dello slot o, in mancanza, del pattern. Gli slot nuovi
// (variazione add_new_day non ancora salvata) hanno ID negativo.
type Slot struct {
	ID             int64
	ProposalID     int32
	ScheduleID     *int32
	Date           string
	DayOfWeek      int
	StartTime      string
	EndTime        string
	IsActive       bool
	IsLocked       bool
	LockReason     *string
	OriginalActive bool
	BookingID      *int32
	// RoomID è l'aula effettiva (nil = da assegnare).
	RoomID *int64
	// BookingType e Purpose sono valori JSON (di norma stringa o null):
	// una variazione add_new_day li copia dal corpo della richiesta.
	BookingType any
	Purpose     any
	CreatedAt   time.Time
	UpdatedAt   time.Time
	// stored: la riga esiste in monte_ore_slots (toJSON completo).
	stored bool
}

func (s *Slot) clone() *Slot { c := *s; return &c }

// bookingTypeString è il tipo da usare per la prenotazione ("" = null).
func (s *Slot) bookingTypeString() string {
	if s.BookingType == nil {
		return ""
	}
	return jsString(s.BookingType)
}

// MarshalJSON scrive lo slot come la 1.x lo mette negli snapshot delle
// variazioni: toJSON della riga con aula/tipo/attività risolti, oppure
// l'oggetto costruito da add_new_day.
func (s *Slot) MarshalJSON() ([]byte, error) {
	var o *Object
	room := any(nil)
	if s.RoomID != nil {
		room = float64(*s.RoomID)
	}
	if s.stored {
		o = NewObject(
			"id", float64(s.ID), "proposalId", float64(s.ProposalID), "scheduleId", int32Value(s.ScheduleID),
			"date", s.Date, "dayOfWeek", float64(s.DayOfWeek), "startTime", s.StartTime, "endTime", s.EndTime,
			"isActive", s.IsActive, "isLocked", s.IsLocked, "lockReason", strValue(s.LockReason),
			"originalActive", s.OriginalActive, "bookingId", int32Value(s.BookingID),
			"roomId", room, "bookingType", s.BookingType, "purpose", s.Purpose,
			"createdAt", jsonx.NewTime(s.CreatedAt), "updatedAt", jsonx.NewTime(s.UpdatedAt),
		)
	} else {
		o = NewObject(
			"id", float64(s.ID), "scheduleId", int32Value(s.ScheduleID), "isActive", s.IsActive,
			"isLocked", s.IsLocked, "originalActive", s.OriginalActive, "bookingId", int32Value(s.BookingID),
			"date", s.Date, "startTime", s.StartTime, "endTime", s.EndTime, "roomId", room,
			"bookingType", s.BookingType, "purpose", s.Purpose, "dayOfWeek", float64(s.DayOfWeek),
		)
	}
	return o.MarshalJSON()
}

func int32Value(p *int32) any {
	if p == nil {
		return nil
	}
	return float64(*p)
}

func strValue(p *string) any {
	if p == nil {
		return nil
	}
	return *p
}

// Plan è un piano caricato (loadPlan della 1.x).
type Plan struct {
	Proposal    tenantdb.MonteOreProposal
	Schedules   []tenantdb.MonteOreSchedule // ordine fisico, come findAll senza ORDER BY
	Slots       []tenantdb.MonteOreSlot     // idem
	Settings    *Settings                   // nil = anno senza calendario (piani storici)
	Suspensions []Suspension
	User        *tenantdb.User // nil se il docente è stato cancellato
}

// ValidFrom e ValidTo sono le date di validità del piano.
func (p *Plan) ValidFrom() string { return day(p.Proposal.ValidFrom) }

// ValidTo è la fine della validità del piano.
func (p *Plan) ValidTo() string { return day(p.Proposal.ValidTo) }

func (p *Plan) schedule(id *int32) *tenantdb.MonteOreSchedule {
	if id == nil {
		return nil
	}
	for i := range p.Schedules {
		if p.Schedules[i].ID == *id {
			return &p.Schedules[i]
		}
	}
	return nil
}

// ResolveSlots è resolveSlots/expandRooms della 1.x: copie degli slot con
// aula, tipo e attività effettivi (lo slot vince sul pattern).
func (p *Plan) ResolveSlots(rows []tenantdb.MonteOreSlot) []*Slot {
	out := make([]*Slot, len(rows))
	for i, r := range rows {
		s := &Slot{
			ID: int64(r.ID), ProposalID: r.ProposalId, ScheduleID: r.ScheduleId, Date: day(r.Date),
			DayOfWeek: int(r.DayOfWeek), StartTime: r.StartTime, EndTime: r.EndTime,
			IsActive: r.IsActive, IsLocked: r.IsLocked, LockReason: r.LockReason,
			OriginalActive: r.OriginalActive, BookingID: r.BookingId,
			CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt, stored: true,
		}
		sched := p.schedule(r.ScheduleId)
		switch {
		case r.RoomId != nil:
			s.RoomID = ptr(int64(*r.RoomId))
		case sched != nil && sched.RoomId != nil:
			s.RoomID = ptr(int64(*sched.RoomId))
		}
		switch {
		case r.BookingType != nil:
			s.BookingType = *r.BookingType
		case sched != nil:
			s.BookingType = string(sched.BookingType)
		default:
			s.BookingType = "lezione"
		}
		switch {
		case r.Purpose != nil:
			s.Purpose = *r.Purpose
		case sched != nil && sched.Purpose != nil:
			s.Purpose = *sched.Purpose
		}
		out[i] = s
	}
	return out
}

// rawJSON restituisce il contenuto di una colonna JSON (null se vuota).
func rawJSON(b []byte) json.RawMessage {
	if len(bytes.TrimSpace(b)) == 0 {
		return json.RawMessage("null")
	}
	return json.RawMessage(b)
}
