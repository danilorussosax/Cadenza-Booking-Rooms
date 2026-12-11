package monteore

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// Tipi delle mail di decisione sulle variazioni (template della 1.x).
const (
	MailMonteOreApproved = "monte_ore_approved"
	MailMonteOreModified = "monte_ore_modified"
	MailMonteOreRejected = "monte_ore_rejected"
)

// DecisionMail è la mail al docente sulla decisione di una variazione
// (enqueueDecision della 1.x): i campi sono le variabili del template.
type DecisionMail struct {
	Kind           string // MailMonteOre*
	To             string
	IdempotencyKey string // "monte-ore:<id>:decision"
	Priority       int    // 4
	AmendmentID    int32
	// Variabili del template.
	FirstName    string
	AcademicYear string
	Outcome      string // "approvata", "modificata e approvata", "rifiutata"
	Reason       string
	Before       string
	After        string
	Hours        string
	Remaining    int
}

// Notifier accoda le mail del Monte Ore nella transazione del dominio
// (outbox): se l'operazione fallisce non parte nulla. Un errore fa fallire
// l'operazione, come renderAndQueue con transazione nella 1.x.
type Notifier interface {
	AmendmentDecision(ctx context.Context, db tenantdb.DBTX, m DecisionMail) error
}

// enqueueDecision è enqueueDecision del workflow.
func (s *Service) enqueueDecision(ctx context.Context, tx pgx.Tx, plan *Plan, a tenantdb.MonteOreAmendment, before, after []*Slot) error {
	if s.notifier == nil {
		return nil
	}
	modified := false
	if len(a.FinalOperations) > 0 {
		if v, err := ParseJS(a.FinalOperations); err == nil && truthy(v) {
			ops, _ := ParseJS(a.Operations)
			modified = StringifyJS(v) != StringifyJS(ops)
		}
	}
	rejected := a.Status == tenantdb.EnumMonteOreAmendmentsStatusRejected
	outcome, kind := "approvata", MailMonteOreApproved
	switch {
	case rejected:
		outcome, kind = "rifiutata", MailMonteOreRejected
	case modified:
		outcome, kind = "modificata e approvata", MailMonteOreModified
	}
	names, err := roomNames(ctx, tenantdb.New(tx))
	if err != nil {
		return err
	}
	describe := func(slots []*Slot) string {
		// Per data e ora: l'ordine delle righe nel database non è definito e la
		// mail non deve dipenderne.
		slots = append([]*Slot(nil), slots...)
		sort.SliceStable(slots, func(i, j int) bool {
			a, b := slots[i], slots[j]
			if a.Date != b.Date {
				return a.Date < b.Date
			}
			if a.StartTime != b.StartTime {
				return a.StartTime < b.StartTime
			}
			return a.ID < b.ID
		})
		var lines []string
		for _, sl := range slots {
			if !sl.IsActive {
				continue
			}
			name := "aula da assegnare"
			if sl.RoomID != nil && names[*sl.RoomID] != "" {
				name = names[*sl.RoomID]
			}
			lines = append(lines, fmt.Sprintf("%s %s–%s, %s", sl.Date, sl.StartTime, sl.EndTime, name))
		}
		return strings.Join(lines, "\n")
	}
	reason := "—"
	switch {
	case a.DecisionNotes != nil && *a.DecisionNotes != "":
		reason = *a.DecisionNotes
	case a.RejectionReason != nil && *a.RejectionReason != "":
		reason = *a.RejectionReason
	}
	maximum := int32(3)
	if plan.Settings != nil {
		maximum = plan.Settings.MaxAmendmentsPerYear
	}
	m := DecisionMail{
		Kind: kind, IdempotencyKey: fmt.Sprintf("monte-ore:%d:decision", a.ID), Priority: 4, AmendmentID: a.ID,
		AcademicYear: plan.Proposal.AcademicYear, Outcome: outcome, Reason: reason,
		Before: describe(before), After: describe(after),
		Hours:     jsToFixed(plan.Proposal.TotalHoursPlanned, 2),
		Remaining: int(max(0, maximum-plan.Proposal.RequestCount)),
	}
	if plan.User != nil {
		m.FirstName, m.To = plan.User.FirstName, plan.User.Email
	}
	return s.notifier.AmendmentDecision(ctx, tx, m)
}

// roomNames sono i nomi delle aule non cancellate (Room.findAll).
func roomNames(ctx context.Context, q *tenantdb.Queries) (map[int64]string, error) {
	rows, err := q.MoRoomNames(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[int64]string, len(rows))
	for _, r := range rows {
		out[int64(r.ID)] = r.Name
	}
	return out, nil
}
