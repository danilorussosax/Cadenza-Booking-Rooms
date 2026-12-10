package monteore

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// Aggiornamento del calendario didattico con conferma d'impatto
// (services/monteOreCalendarUpdateService.js della 1.x): impostazioni,
// sospensioni, sessioni d'esame e creazione degli anni passano tutte da qui.

// CodeCalendarImpactConfirmation: la modifica del calendario tocca lezioni
// già selezionate e va confermata (confirmImpact: true).
const CodeCalendarImpactConfirmation = "CALENDAR_IMPACT_CONFIRMATION"

// MailMonteOreCalendar è il tipo della mail al docente le cui lezioni sono
// sospese da un aggiornamento del calendario.
const MailMonteOreCalendar = "monte_ore_calendar"

const (
	calendarLockReason        = "Calendario aggiornato dal revisore"
	calendarRevalidation      = "Calendario didattico aggiornato: rivedere le date sospese."
	calendarCancelReason      = "Sospensione didattica amministrativa"
	calendarDecisionNotes     = "Sospensione didattica amministrativa; non consuma richieste docente."
	calendarMailPriority      = 4
	calendarIdempotencyFormat = "monte-ore:%d:calendar"
)

// CalendarMail è la mail al docente le cui lezioni sono state sospese
// dall'aggiornamento del calendario: oggetto e corpo fissi della 1.x, con le
// variabili sotto.
type CalendarMail struct {
	To             string
	IdempotencyKey string // "monte-ore:<amendment>:calendar"
	Priority       int    // 4
	AmendmentID    int32
	AcademicYear   string
	// FirstName ({{name}}) e Dates ({{dates}}: "data inizio–fine, …").
	FirstName string
	Dates     string
}

// CalendarNotifier accoda la mail dell'aggiornamento del calendario nella
// transazione del dominio. Il Notifier configurato la riceve se implementa
// anche questa interfaccia (internal/mail lo fa); altrimenti nessuna mail.
type CalendarNotifier interface {
	CalendarUpdate(ctx context.Context, db tenantdb.DBTX, m CalendarMail) error
}

// calendarMutation è la modifica del calendario, eseguita nella transazione
// dell'aggiornamento dopo il blocco delle proposte dell'anno.
type calendarMutation func(ctx context.Context, tx pgx.Tx, q *tenantdb.Queries) error

// updateCalendar è updateCalendar della 1.x: in una transazione SERIALIZABLE
// rifiuta gli anni archiviati, blocca le proposte dell'anno, applica la
// modifica e ricalcola per ogni piano le date bloccate. Senza conferma, se
// la modifica tocca lezioni selezionate, risponde 409
// CALENDAR_IMPACT_CONFIRMATION e annulla tutto; con la conferma sospende
// quelle lezioni (annulla le prenotazioni future), chiede la rivalidazione,
// registra una variazione approvata e avvisa il docente.
func (s *Service) updateCalendar(ctx context.Context, db DB, year string, actor auth.User, confirmed bool, mutate calendarMutation) error {
	return s.transact(ctx, db, func(tx pgx.Tx) error {
		q := tenantdb.New(tx)
		st, err := s.settingsByYear(ctx, q, year)
		if err != nil {
			return err
		}
		if st != nil && st.Status == YearArchived {
			return newError(409, CodeAcademicYearArchived, "Anno archiviato: ripubblicalo prima di modificarlo")
		}
		proposals, err := q.MoAdmProposalsOfYearForUpdate(ctx, year)
		if err != nil {
			return err
		}
		if err := mutate(ctx, tx, q); err != nil {
			return err
		}
		type impact struct {
			proposal tenantdb.MonteOreProposal
			affected []tenantdb.MonteOreSlot
		}
		var impacted []impact
		now := s.now()
		for _, p := range proposals {
			plan, err := s.loadPlan(ctx, q, int64(p.ID), false)
			if err != nil {
				return err
			}
			from, to := day(p.ValidFrom), day(p.ValidTo)
			blocked := func(date string) bool {
				if date < from || date > to {
					return true
				}
				if plan.Settings != nil && (date < plan.Settings.LessonsStartDate || date > plan.Settings.LessonsEndDate) {
					return true
				}
				for _, su := range plan.Suspensions {
					if date >= su.DateFrom && date <= su.DateTo {
						return true
					}
				}
				return false
			}
			var affected []tenantdb.MonteOreSlot
			for _, sl := range plan.Slots {
				if sl.IsActive && blocked(day(sl.Date)) {
					affected = append(affected, sl)
				}
			}
			// Riaprire delle date le sblocca soltanto: le lezioni annullate
			// restano non selezionate.
			for _, sl := range plan.Slots {
				if sl.IsActive {
					continue
				}
				locked := blocked(day(sl.Date))
				if locked == sl.IsLocked {
					continue
				}
				var reason *string
				if locked {
					reason = ptr(calendarLockReason)
				}
				if err := q.MoAdmSetSlotLock(ctx, tenantdb.MoAdmSetSlotLockParams{
					IsLocked: locked, LockReason: reason, Now: now, ID: sl.ID,
				}); err != nil {
					return err
				}
			}
			if len(affected) > 0 {
				impacted = append(impacted, impact{proposal: p, affected: affected})
			}
		}
		if len(impacted) > 0 && !confirmed {
			lessons := 0
			parts := make([]string, len(impacted))
			for i, im := range impacted {
				lessons += len(im.affected)
				dates := make([]string, len(im.affected))
				for j, sl := range im.affected {
					dates[j] = day(sl.Date)
				}
				parts[i] = fmt.Sprintf("docente #%d: %s", im.proposal.UserId, strings.Join(dates, ", "))
			}
			return newError(409, CodeCalendarImpactConfirmation, fmt.Sprintf(
				"La modifica coinvolge %d piani e %d lezioni: %s. Conferma per sospendere le lezioni interessate e richiedere la rivalidazione.",
				len(impacted), lessons, strings.Join(parts, "; ")))
		}
		for _, im := range impacted {
			if err := s.suspendLessons(ctx, tx, q, year, actor, im.proposal, im.affected); err != nil {
				return err
			}
		}
		return nil
	})
}

// suspendLessons applica la conferma d'impatto a un piano: cancelForSlots,
// slot sospesi e bloccati, totali, rivalidazione, variazione approvata e
// mail al docente.
func (s *Service) suspendLessons(ctx context.Context, tx pgx.Tx, q *tenantdb.Queries, year string, actor auth.User, p tenantdb.MonteOreProposal, affected []tenantdb.MonteOreSlot) error {
	now := s.now()
	before, err := rowSnapshot(affected)
	if err != nil {
		return err
	}
	// cancelForSlots: le lezioni già svolte o trascorse bloccano tutto.
	for i, sl := range affected {
		if sl.BookingId == nil {
			continue
		}
		b, err := optional(q.MoBookingByID(ctx, *sl.BookingId))
		if err != nil {
			return err
		}
		if b != nil && pastBooking(b.CheckedInAt, b.StartTime, now) {
			return failCode(fmt.Sprintf("La modifica coinvolge una lezione già trascorsa (%s); limita il blocco alle date future", day(sl.Date)), CodePastSlot)
		}
		if b != nil && b.Status != nil && *b.Status == tenantdb.EnumBookingsStatusConfirmed {
			if s.bookings == nil {
				return ErrNoBookings
			}
			if err := s.bookings.Cancel(ctx, tx, int64(b.ID), calendarCancelReason); err != nil {
				return err
			}
		}
		if affected[i], err = q.MoAdmClearSlotBooking(ctx, tenantdb.MoAdmClearSlotBookingParams{Now: now, ID: sl.ID}); err != nil {
			return err
		}
	}
	for i, sl := range affected {
		if affected[i], err = q.MoAdmSuspendSlot(ctx, tenantdb.MoAdmSuspendSlotParams{
			LockReason: ptr(calendarLockReason), Now: now, ID: sl.ID,
		}); err != nil {
			return err
		}
	}
	total, err := s.recomputeTotals(ctx, q, p.ID)
	if err != nil {
		return err
	}
	if err := q.MoAdmFlagCalendarRevalidation(ctx, tenantdb.MoAdmFlagCalendarRevalidationParams{
		Reason: ptr(calendarRevalidation), Revision: p.Revision + 1, Total: total, Now: now, ID: p.ID,
	}); err != nil {
		return err
	}
	after, err := rowSnapshot(affected)
	if err != nil {
		return err
	}
	ops := make([]any, len(affected))
	for i, sl := range affected {
		ops[i] = NewObject("kind", KindToggleOff, "slotId", float64(sl.ID), "payload", NewObject())
	}
	opsJSON := []byte(StringifyJS(ops))
	actorRef := actorID(actor)
	if actorRef == nil {
		return fmt.Errorf("monteore: revisore %d non valido", actor.ID)
	}
	a, err := q.MoInsertAmendment(ctx, tenantdb.MoInsertAmendmentParams{
		ProposalID: p.ID, RequesterID: *actorRef, SlotID: ptr(affected[0].ID),
		Kind: tenantdb.EnumMonteOreAmendmentsKindToggleOff, BeforeSnapshot: before, AfterSnapshot: after,
		Operations: opsJSON, FinalOperations: opsJSON, DecisionNotes: ptr(calendarDecisionNotes),
		Payload: []byte("{}"), Status: tenantdb.EnumMonteOreAmendmentsStatusApproved,
		DecidedAt: &now, DecidedBy: actorRef, Now: now,
	})
	if err != nil {
		return err
	}
	user, err := optional(q.MoUserByID(ctx, p.UserId))
	if err != nil {
		return err
	}
	if user == nil {
		// User.findByPk null nella 1.x: TypeError su user.email, risposta 500.
		return fmt.Errorf("monteore: docente %d della proposta %d inesistente", p.UserId, p.ID)
	}
	cn, ok := s.notifier.(CalendarNotifier)
	if !ok {
		return nil
	}
	dates := make([]string, len(affected))
	for i, sl := range affected {
		dates[i] = fmt.Sprintf("%s %s–%s", day(sl.Date), sl.StartTime, sl.EndTime)
	}
	return cn.CalendarUpdate(ctx, tx, CalendarMail{
		To: user.Email, IdempotencyKey: fmt.Sprintf(calendarIdempotencyFormat, a.ID),
		Priority: calendarMailPriority, AmendmentID: a.ID, AcademicYear: year,
		FirstName: user.FirstName, Dates: strings.Join(dates, ", "),
	})
}

// rowSnapshot è affected.map((slot) => slot.toJSON()) scritto in una colonna
// JSON.
func rowSnapshot(rows []tenantdb.MonteOreSlot) ([]byte, error) {
	out := make([]SlotJSON, len(rows))
	for i, r := range rows {
		out[i] = NewSlotJSON(r)
	}
	b, err := json.Marshal(out)
	if err != nil {
		return nil, err
	}
	return normalizeJSON(b), nil
}
