package monteore

import (
	"context"
	"encoding/json"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// Accessi per i test esterni (package monteore_test), che importano anche
// bookingadapter e quindi non possono stare nel pacchetto.

// DescribeForTest è describePlan su un piano caricato dal database.
func (s *Service) DescribeForTest(ctx context.Context, db tenantdb.DBTX, id int64, windowOpen bool) (Workflow, error) {
	q := tenantdb.New(db)
	plan, err := s.loadPlan(ctx, q, id, false)
	if err != nil {
		return Workflow{}, err
	}
	return describePlan(plan, windowOpen, s.thresholdFor(ctx, q, plan))
}

// CheckHoursForTest è checkHours con la regola letta come snapshot.
func CheckHoursForTest(total int, rule json.RawMessage) error {
	r, ok := ruleFromSnapshot(rule)
	if !ok {
		r = Rule{MinHours: 0}
	}
	return checkHours(total, r)
}

// PlanForTest è un piano costruito a mano (applyOperations + validatePlan).
type PlanForTest struct {
	Proposal struct {
		ValidFrom            string          `json:"validFrom"`
		ValidTo              string          `json:"validTo"`
		ContractSnapshot     json.RawMessage `json:"contractSnapshot"`
		RequiresRevalidation bool            `json:"requiresRevalidation"`
	} `json:"proposal"`
	Settings *struct {
		LessonsStartDate     string   `json:"lessonsStartDate"`
		LessonsEndDate       string   `json:"lessonsEndDate"`
		MaxHoursPerDay       *float64 `json:"maxHoursPerDay"`
		DailyBreakAfterHours *float64 `json:"dailyBreakAfterHours"`
		DailyBreakMinutes    *int32   `json:"dailyBreakMinutes"`
	} `json:"settings"`
	Suspensions []struct {
		Name     string `json:"name"`
		DateFrom string `json:"dateFrom"`
		DateTo   string `json:"dateTo"`
	} `json:"suspensions"`
	Schedules []struct {
		ID          int32   `json:"id"`
		RoomID      *int32  `json:"roomId"`
		DayOfWeek   int32   `json:"dayOfWeek"`
		StartTime   string  `json:"startTime"`
		EndTime     string  `json:"endTime"`
		BookingType string  `json:"bookingType"`
		Purpose     *string `json:"purpose"`
	} `json:"schedules"`
	Slots []SlotJSON `json:"slots"`
}

// ApplyAndValidateForTest è applyOperations seguito da validatePlan.
func ApplyAndValidateForTest(raw json.RawMessage, ops json.RawMessage, requireRooms bool, it InstTime) (any, error) {
	var in PlanForTest
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, err
	}
	plan := &Plan{}
	plan.Proposal.ValidFrom, _ = time.Parse(dateLayout, in.Proposal.ValidFrom)
	plan.Proposal.ValidTo, _ = time.Parse(dateLayout, in.Proposal.ValidTo)
	plan.Proposal.ContractSnapshot = in.Proposal.ContractSnapshot
	plan.Proposal.RequiresRevalidation = in.Proposal.RequiresRevalidation
	if st := in.Settings; st != nil {
		plan.Settings = &Settings{LessonsStartDate: st.LessonsStartDate, LessonsEndDate: st.LessonsEndDate,
			MaxHoursPerDay: st.MaxHoursPerDay, DailyBreakAfterHours: st.DailyBreakAfterHours,
			DailyBreakMinutes: st.DailyBreakMinutes, Status: YearPublished}
	}
	for _, s := range in.Suspensions {
		plan.Suspensions = append(plan.Suspensions, Suspension{Name: s.Name, DateFrom: s.DateFrom, DateTo: s.DateTo})
	}
	for _, s := range in.Schedules {
		plan.Schedules = append(plan.Schedules, tenantdb.MonteOreSchedule{ID: s.ID, RoomId: s.RoomID,
			DayOfWeek: s.DayOfWeek, StartTime: s.StartTime, EndTime: s.EndTime,
			BookingType: tenantdb.EnumMonteOreSchedulesBookingType(s.BookingType), Purpose: s.Purpose})
	}
	for _, s := range in.Slots {
		d, _ := time.Parse(dateLayout, s.Date)
		plan.Slots = append(plan.Slots, tenantdb.MonteOreSlot{ID: s.ID, ProposalId: s.ProposalID,
			ScheduleId: s.ScheduleID, Date: d, DayOfWeek: s.DayOfWeek, StartTime: s.StartTime, EndTime: s.EndTime,
			IsActive: s.IsActive, IsLocked: s.IsLocked, LockReason: s.LockReason, OriginalActive: s.OriginalActive,
			BookingId: s.BookingID, RoomId: s.RoomID, BookingType: s.BookingType, Purpose: s.Purpose,
			CreatedAt: time.Time(s.CreatedAt), UpdatedAt: time.Time(s.UpdatedAt)})
	}
	opsV, err := ParseJS(ops)
	if err != nil {
		return nil, err
	}
	slots, changed, err := applyOperations(plan, plan.ResolveSlots(plan.Slots), opsV, true, it)
	if err != nil {
		return nil, err
	}
	_, total, err := validatePlan(plan, slots, planCheck{requireRooms: requireRooms}, func() (Rule, error) {
		return Rule{}, &Error{Status: 404, Message: "Utente non trovato"}
	})
	if err != nil {
		return nil, err
	}
	ids := []int64{}
	for id := range changed {
		ids = append(ids, id)
	}
	for i := range ids {
		for j := i + 1; j < len(ids); j++ {
			if ids[j] < ids[i] {
				ids[i], ids[j] = ids[j], ids[i]
			}
		}
	}
	return NewObject("slots", jsonValue(slots), "changed", jsonValue(ids), "totalMinutes", float64(total)), nil
}
