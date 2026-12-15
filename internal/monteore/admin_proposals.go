package monteore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"

	"github.com/jackc/pgx/v5"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/access"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// Operazioni del coordinatore su una proposta non coperte da admin.go
// (routes/monteOre/{adminProposals,amendmentInbox}.js e
// generateForProposal di monteOreBookingGenerator.js della 1.x): pattern
// modificati dall'admin, generazione degli anni senza calendario, inbox
// delle variazioni.

// CodeNotApproved: generazione di una proposta non approvata (anni senza
// calendario).
const CodeNotApproved = "MONTE_ORE_NOT_APPROVED"

// Azioni di AdminSchedule.
const (
	ScheduleCreate = "create"
	ScheduleUpdate = "update"
	ScheduleDelete = "delete"
)

// AdminSchedule è editAdminSchedule della 1.x (POST, PATCH e DELETE di
// /:id/schedules[/:sid]): modifica il pattern della proposta, rigenera la
// griglia se l'anno ha un calendario e incrementa la revisione, tutto nella
// stessa transazione. Per la cancellazione il risultato è vuoto.
func (s *Service) AdminSchedule(ctx context.Context, db DB, proposalID int64, action string, scheduleID int64, in ScheduleInput, confirmRemoval bool) (ScheduleJSON, error) {
	var out ScheduleJSON
	err := s.transact(ctx, db, func(tx pgx.Tx) error {
		q := tenantdb.New(tx)
		plan, err := s.loadPlan(ctx, q, proposalID, true)
		if err != nil {
			return err
		}
		p := plan.Proposal
		if p.Status == tenantdb.EnumMonteOreProposalsStatusGenerated {
			return failCode(`Esegui prima "Annulla generazione" oppure usa la rivalidazione`, CodeInvalidState)
		}
		if action == ScheduleCreate {
			sc, err := s.insertSchedule(ctx, q, p.ID, in)
			if err != nil {
				return err
			}
			out = NewScheduleJSON(sc)
		} else {
			var sc *tenantdb.MonteOreSchedule
			if id, ok := int32Of(scheduleID); ok {
				sc = plan.schedule(&id)
			}
			if sc == nil {
				return newError(404, CodeNotFound, "Riga non trovata")
			}
			if action == ScheduleDelete {
				active := false
				for _, sl := range plan.Slots {
					if sl.ScheduleId != nil && *sl.ScheduleId == sc.ID && sl.IsActive {
						active = true
						break
					}
				}
				if active && !confirmRemoval {
					return newError(409, CodeActiveSchedule, "La fascia contiene date selezionate. Riporta il piano in bozza e deselezionale prima di eliminarla.")
				}
				if err := q.MoDeleteSchedule(ctx, sc.ID); err != nil {
					return err
				}
			} else {
				next := *sc
				if _, err := applySchedule(&next, in); err != nil {
					return err
				}
				if scheduleChanged(*sc, next) {
					if next, err = s.saveSchedule(ctx, q, next); err != nil {
						return err
					}
				}
				out = NewScheduleJSON(next)
			}
		}
		if plan.Settings != nil {
			res, err := s.regenerateSlots(ctx, q, p.ID, confirmRemoval)
			if err != nil {
				return err
			}
			if res.RequiresConfirmation {
				return newError(409, CodeActiveSchedule, fmt.Sprintf(
					"La modifica rimuoverebbe %d date selezionate. Riporta il piano in bozza per rivedere la selezione.", len(res.RemovedActive)))
			}
		}
		return q.MoAdmSetProposalRevision(ctx, tenantdb.MoAdmSetProposalRevisionParams{
			Revision: p.Revision + 1, Now: s.now(), ID: p.ID,
		})
	})
	return out, err
}

// scheduleChanged dice se schedule.update(values) scriverebbe la riga.
func scheduleChanged(a, b tenantdb.MonteOreSchedule) bool {
	return !eqPtr(a.RoomId, b.RoomId) || a.DayOfWeek != b.DayOfWeek || a.StartTime != b.StartTime ||
		a.EndTime != b.EndTime || a.BookingType != b.BookingType || !eqPtr(a.Purpose, b.Purpose) ||
		!eqPtr(a.Notes, b.Notes) || StringifyJS(rawValue(a.ExcludeDates)) != StringifyJS(rawValue(b.ExcludeDates))
}

// ---------------------------------------------------------------------------
// POST /:id/generate
// ---------------------------------------------------------------------------

// SkippedSlot è uno slot saltato dalla generazione per un conflitto.
type SkippedSlot struct {
	Date       string `json:"date"`
	ScheduleID *int32 `json:"scheduleId"`
	SlotID     int64  `json:"slotId"`
	Reason     string `json:"reason"`
}

// FailedSlot è uno slot la cui prenotazione non si è potuta creare.
type FailedSlot struct {
	Date    string `json:"date"`
	SlotID  int64  `json:"slotId"`
	Message string `json:"message"`
}

// GenerateSummary è il risultato della generazione.
type GenerateSummary struct {
	Created    int           `json:"created"`
	Skipped    []SkippedSlot `json:"skipped"`
	Errors     []FailedSlot  `json:"errors"`
	BookingIDs []int64       `json:"bookingIds,omitempty"`
	// legacy: percorso senza calendario (bookingIds sempre presente).
	legacy bool
}

// MarshalJSON: { created, skipped, errors } e, per gli anni senza
// calendario, bookingIds.
func (g GenerateSummary) MarshalJSON() ([]byte, error) {
	skipped, errs := g.Skipped, g.Errors
	if skipped == nil {
		skipped = []SkippedSlot{}
	}
	if errs == nil {
		errs = []FailedSlot{}
	}
	if !g.legacy {
		return json.Marshal(struct {
			Created int           `json:"created"`
			Skipped []SkippedSlot `json:"skipped"`
			Errors  []FailedSlot  `json:"errors"`
		}{g.Created, skipped, errs})
	}
	ids := g.BookingIDs
	if ids == nil {
		ids = []int64{}
	}
	return json.Marshal(struct {
		Created    int           `json:"created"`
		Skipped    []SkippedSlot `json:"skipped"`
		Errors     []FailedSlot  `json:"errors"`
		BookingIDs []int64       `json:"bookingIds"`
	}{g.Created, skipped, errs, ids})
}

// GenerateResult è la risposta di POST /:id/generate.
type GenerateResult struct {
	Result   GenerateSummary `json:"result"`
	Proposal ProposalJSON    `json:"proposal"`
}

// Generate è POST /:id/generate: negli anni con calendario è
// l'approvazione (che genera le prenotazioni), negli anni senza calendario
// espande i pattern e crea le prenotazioni saltando i conflitti
// (generateForProposal). includePast genera anche le date trascorse.
func (s *Service) Generate(ctx context.Context, db DB, proposalID int64, actor auth.User, includePast bool) (GenerateResult, error) {
	q := tenantdb.New(db)
	var existing *tenantdb.MonteOreProposal
	pid, ok := int32Of(proposalID)
	if ok {
		var err error
		if existing, err = optional(q.MoProposalByID(ctx, pid)); err != nil {
			return GenerateResult{}, err
		}
	}
	var settings *Settings
	if existing != nil {
		var err error
		if settings, err = s.settingsByYear(ctx, q, existing.AcademicYear); err != nil {
			return GenerateResult{}, err
		}
	}
	var out GenerateResult
	if settings != nil {
		p, err := s.Approve(ctx, db, proposalID, actor, nil)
		if err != nil {
			return GenerateResult{}, err
		}
		var sum struct {
			Created float64 `json:"created"`
		}
		_ = json.Unmarshal(p.GenerationSummary, &sum)
		out.Result = GenerateSummary{Created: int(sum.Created)}
	} else {
		res, err := s.generateForProposal(ctx, db, existing, actor, includePast)
		if err != nil {
			return GenerateResult{}, err
		}
		out.Result = res
	}
	fresh, err := q.MoProposalByID(ctx, pid)
	if err != nil {
		return GenerateResult{}, err
	}
	out.Proposal = NewProposalJSON(fresh)
	return out, nil
}

// generateForProposal è generateForProposal del generatore (anni senza
// calendario).
func (s *Service) generateForProposal(ctx context.Context, db DB, p *tenantdb.MonteOreProposal, actor auth.User, includePast bool) (GenerateSummary, error) {
	if p == nil {
		// fail(msg, undefined, 404): il codice ricade sul default.
		return GenerateSummary{}, newError(404, CodeValidationFailed, "Proposta non trovata")
	}
	q := tenantdb.New(db)
	if p.Status != tenantdb.EnumMonteOreProposalsStatusApproved && p.Status != tenantdb.EnumMonteOreProposalsStatusGenerated {
		return GenerateSummary{}, failCode("La proposta deve essere approved (o generated) per generare prenotazioni", CodeNotApproved)
	}
	schedules, err := q.MoSchedules(ctx, p.ID)
	if err != nil {
		return GenerateSummary{}, err
	}
	if len(schedules) == 0 {
		return GenerateSummary{}, fail("Nessuna riga schedule da generare")
	}
	for _, sc := range schedules {
		if sc.RoomId == nil || *sc.RoomId == 0 {
			return GenerateSummary{}, failCode("Tutte le righe devono avere un'aula assegnata prima di generare le prenotazioni", CodeMissingRoom)
		}
	}
	user, err := optional(q.MoUserByID(ctx, p.UserId))
	if err != nil {
		return GenerateSummary{}, err
	}
	var out GenerateSummary
	err = s.transact(ctx, db, func(tx pgx.Tx) error {
		plan := &Plan{Proposal: *p, Schedules: schedules, User: user}
		res, err := s.generateFromPatterns(ctx, tx, plan, actor, includePast)
		if err != nil {
			return err
		}
		now := s.now()
		prop := plan.Proposal
		prop.Status = tenantdb.EnumMonteOreProposalsStatusGenerated
		prop.GeneratedAt = &now
		if id := actorID(actor); id != nil {
			prop.ApproverId = id
		}
		skipped := make([]any, len(res.Skipped))
		for i, sk := range res.Skipped {
			skipped[i] = NewObject("date", sk.Date, "scheduleId", int32Value(sk.ScheduleID), "slotId", float64(sk.SlotID), "reason", sk.Reason)
		}
		failed := make([]any, len(res.Errors))
		for i, f := range res.Errors {
			failed[i] = NewObject("date", f.Date, "slotId", float64(f.SlotID), "message", f.Message)
		}
		prop.GenerationSummary = []byte(StringifyJS(NewObject(
			"created", float64(res.Created), "skipped", float64(len(res.Skipped)), "errors", float64(len(res.Errors)),
			"details", NewObject("skipped", skipped, "errors", failed),
		)))
		if err := s.saveProposal(ctx, tenantdb.New(tx), &prop); err != nil {
			return err
		}
		out = res
		return nil
	})
	return out, err
}

// generateFromPatterns è generateFromPatterns: rilascia una generazione
// precedente, espande i pattern in slot se la proposta non ne ha e crea le
// prenotazioni degli slot attivi saltando i conflitti (onConflict 'skip',
// cancelExisting false, senza controllo di sovrapposizione del docente).
func (s *Service) generateFromPatterns(ctx context.Context, tx pgx.Tx, plan *Plan, actor auth.User, includePast bool) (GenerateSummary, error) {
	q := tenantdb.New(tx)
	p := plan.Proposal
	if p.Status == tenantdb.EnumMonteOreProposalsStatusGenerated {
		if _, err := s.releasePlan(ctx, tx, p.ID, "Rigenerazione monte ore"); err != nil {
			return GenerateSummary{}, err
		}
	}
	rows, err := q.MoAdmActiveUnlockedSlots(ctx, p.ID)
	if err != nil {
		return GenerateSummary{}, err
	}
	if len(rows) == 0 {
		n, err := q.MoAdmCountSlots(ctx, p.ID)
		if err != nil {
			return GenerateSummary{}, err
		}
		if n == 0 {
			for _, sc := range plan.Schedules {
				dates, err := iterateOccurrences(day(p.ValidFrom), day(p.ValidTo), int(sc.DayOfWeek), sc.ExcludeDates)
				if err != nil {
					return GenerateSummary{}, err
				}
				for _, d := range dates {
					date, _ := parseDay(d)
					row, err := q.MoInsertSlot(ctx, tenantdb.MoInsertSlotParams{
						ProposalID: p.ID, ScheduleID: ptr(sc.ID), Date: date, DayOfWeek: sc.DayOfWeek,
						StartTime: sc.StartTime, EndTime: sc.EndTime, IsActive: true, IsLocked: false,
						OriginalActive: true, Now: s.now(),
					})
					if err != nil {
						return GenerateSummary{}, err
					}
					rows = append(rows, row)
				}
			}
		}
	}
	admin := actor.Role == auth.RoleAdmin || access.Can(actor, access.MonteOreApprove)
	check := checkOpts{
		bypass:         Bypass{Quotas: admin, Advance: admin, Duration: admin, PastDates: includePast},
		noTeacherCheck: true,
	}
	out := GenerateSummary{legacy: true, Skipped: []SkippedSlot{}, Errors: []FailedSlot{}, BookingIDs: []int64{}}
	for _, sl := range plan.ResolveSlots(rows) {
		if !sl.IsActive {
			if err := s.saveSlot(ctx, q, sl, nil); err != nil {
				return GenerateSummary{}, err
			}
			continue
		}
		if sl.BookingID != nil {
			kept, err := optional(q.MoBookingByID(ctx, *sl.BookingID))
			if err != nil {
				return GenerateSummary{}, err
			}
			if kept != nil && kept.Status != nil && *kept.Status == tenantdb.EnumBookingsStatusConfirmed {
				continue
			}
		}
		// Ogni slot in un savepoint: un errore (anche del database) finisce
		// fra gli errors senza interrompere la generazione.
		sp, err := tx.Begin(ctx)
		if err != nil {
			return GenerateSummary{}, err
		}
		id, skipped, err := s.generateSlot(ctx, sp, plan, sl, check)
		if err != nil {
			_ = sp.Rollback(ctx)
			if !errors.Is(err, context.Canceled) && ctx.Err() == nil {
				msg := err.Error()
				if e, ok := AsError(err); ok {
					msg = e.Message
				}
				out.Errors = append(out.Errors, FailedSlot{Date: sl.Date, SlotID: sl.ID, Message: msg})
				continue
			}
			return GenerateSummary{}, err
		}
		if err := sp.Commit(ctx); err != nil {
			return GenerateSummary{}, err
		}
		if skipped != nil {
			out.Skipped = append(out.Skipped, *skipped)
			continue
		}
		out.Created++
		out.BookingIDs = append(out.BookingIDs, id)
	}
	return out, nil
}

// generateSlot valida e crea la prenotazione di uno slot (reconcile con
// onConflict 'skip').
func (s *Service) generateSlot(ctx context.Context, tx pgx.Tx, plan *Plan, sl *Slot, check checkOpts) (int64, *SkippedSlot, error) {
	v, err := s.checkSlot(ctx, tx, plan, sl, check)
	if err != nil {
		return 0, nil, err
	}
	if !v.valid {
		return 0, &SkippedSlot{Date: sl.Date, ScheduleID: sl.ScheduleID, SlotID: sl.ID, Reason: v.reason}, nil
	}
	owner, err := ownerOf(plan.User)
	if err != nil {
		return 0, nil, err
	}
	req := BookingRequest{Owner: owner, Start: v.start, End: v.end, Type: sl.bookingTypeString(), Bypass: check.bypass}
	if sl.RoomID != nil {
		req.RoomID = *sl.RoomID
	}
	if sl.Purpose != nil {
		req.Purpose = textParam(sl.Purpose)
	}
	if sc := plan.schedule(sl.ScheduleID); sc != nil && sc.Notes != nil && *sc.Notes != "" {
		req.Notes = sc.Notes
	}
	if sl.BookingID != nil {
		req.IgnoreBookingID = ptr(int64(*sl.BookingID))
	}
	if s.bookings == nil {
		return 0, nil, ErrNoBookings
	}
	id, err := s.bookings.Create(ctx, tx, req)
	if err != nil {
		return 0, nil, err
	}
	bid, ok := int32Of(id)
	if !ok {
		return 0, nil, fmt.Errorf("monteore: prenotazione %d fuori intervallo", id)
	}
	if err := s.saveSlot(ctx, tenantdb.New(tx), sl, &bid); err != nil {
		return 0, nil, err
	}
	return id, nil, nil
}

// iterateOccurrences è iterateOccurrences: le date fra from e to (incluse)
// nel giorno della settimana indicato, escluse quelle di excludeDates.
func iterateOccurrences(from, to string, dow int, excludeRaw []byte) ([]string, error) {
	exclude := map[string]bool{}
	if v := rawValue(excludeRaw); v != nil {
		arr, ok := v.([]any)
		if !ok {
			// (excludeDates || []).map su un oggetto: TypeError nella 1.x.
			return nil, fmt.Errorf("monteore: excludeDates non è un array")
		}
		for _, d := range arr {
			exclude[jsSlice(jsString(d), 10)] = true
		}
	}
	cur, ok1 := parseDay(from)
	end, ok2 := parseDay(to)
	if !ok1 || !ok2 {
		return nil, fmt.Errorf("monteore: validità della proposta non valida")
	}
	for int(cur.Weekday()) != dow && cur.Before(end) {
		cur = cur.AddDate(0, 0, 1)
	}
	var out []string
	for !cur.After(end) {
		iso := cur.Format(dateLayout)
		if !exclude[iso] {
			out = append(out, iso)
		}
		cur = cur.AddDate(0, 0, 7)
	}
	return out, nil
}

// ---------------------------------------------------------------------------
// Inbox delle variazioni
// ---------------------------------------------------------------------------

// InboxFilter sono i filtri di GET /amendments (nil = nessuno).
type InboxFilter struct {
	Status     *string
	ProposalID *int32
}

// InboxUserJSON è l'include "requester" dell'inbox.
type InboxUserJSON struct {
	ID        int32  `json:"id"`
	FirstName string `json:"firstName"`
	LastName  string `json:"lastName"`
	Email     string `json:"email"`
}

// InboxProposalJSON è l'include "proposal" dell'inbox.
type InboxProposalJSON struct {
	ID           int32  `json:"id"`
	AcademicYear string `json:"academicYear"`
	UserID       int32  `json:"userId"`
	Status       string `json:"status"`
}

// InboxItem è una variazione dell'inbox con requester, proposta, slot e
// stato della mail di decisione.
type InboxItem struct {
	AmendmentJSON
	Requester   *InboxUserJSON
	Proposal    *InboxProposalJSON
	Slot        *SlotJSON
	EmailStatus *string
}

// MarshalJSON: attributi, requester, proposal, slot, emailStatus.
func (v InboxItem) MarshalJSON() ([]byte, error) {
	o, _ := jsonValue(v.AmendmentJSON).(*Object)
	if o == nil {
		return nil, errors.New("monteore: variazione non serializzabile")
	}
	o.Set("requester", jsonValue(v.Requester))
	o.Set("proposal", jsonValue(v.Proposal))
	o.Set("slot", jsonValue(v.Slot))
	o.Set("emailStatus", jsonValue(v.EmailStatus))
	return o.MarshalJSON()
}

// AmendmentInbox è GET /amendments: tutte le variazioni (filtrate per stato
// e proposta), più recenti prima.
func (s *Service) AmendmentInbox(ctx context.Context, db tenantdb.DBTX, f InboxFilter) ([]InboxItem, error) {
	q := tenantdb.New(db)
	rows, err := q.MoAdmAmendmentsInbox(ctx, tenantdb.MoAdmAmendmentsInboxParams{Status: f.Status, ProposalID: f.ProposalID})
	out := []InboxItem{}
	if err != nil || len(rows) == 0 {
		return out, err
	}
	keys := make([]string, len(rows))
	var userIDs, proposalIDs, slotIDs []int32
	for i, a := range rows {
		keys[i] = fmt.Sprintf("monte-ore:%d:decision", a.ID)
		userIDs = append(userIDs, a.RequesterId)
		proposalIDs = append(proposalIDs, a.ProposalId)
		if a.SlotId != nil {
			slotIDs = append(slotIDs, *a.SlotId)
		}
	}
	mails, err := q.MoMailStatusByKeys(ctx, keys)
	if err != nil {
		return nil, err
	}
	status := map[string]string{}
	for _, m := range mails {
		if m.IdempotencyKey != nil {
			status[*m.IdempotencyKey] = string(m.Status)
		}
	}
	users, err := q.MoAdmUsersByIDs(ctx, userIDs)
	if err != nil {
		return nil, err
	}
	byUser := map[int32]tenantdb.User{}
	for _, u := range users {
		byUser[u.ID] = u
	}
	props, err := q.MoAdmProposalsByIDs(ctx, proposalIDs)
	if err != nil {
		return nil, err
	}
	byProp := map[int32]tenantdb.MonteOreProposal{}
	for _, p := range props {
		byProp[p.ID] = p
	}
	slots, err := q.MoAdmSlotsByIDs(ctx, slotIDs)
	if err != nil {
		return nil, err
	}
	bySlot := map[int32]tenantdb.MonteOreSlot{}
	for _, sl := range slots {
		bySlot[sl.ID] = sl
	}
	for i, a := range rows {
		item := InboxItem{AmendmentJSON: NewAmendmentJSON(a)}
		if u, ok := byUser[a.RequesterId]; ok {
			item.Requester = &InboxUserJSON{ID: u.ID, FirstName: u.FirstName, LastName: u.LastName, Email: u.Email}
		}
		if p, ok := byProp[a.ProposalId]; ok {
			item.Proposal = &InboxProposalJSON{ID: p.ID, AcademicYear: p.AcademicYear, UserID: p.UserId, Status: string(p.Status)}
		}
		if a.SlotId != nil {
			if sl, ok := bySlot[*a.SlotId]; ok {
				js := NewSlotJSON(sl)
				item.Slot = &js
			}
		}
		if st, ok := status[keys[i]]; ok {
			item.EmailStatus = &st
		}
		out = append(out, item)
	}
	return out, nil
}

// PendingAmendments è GET /amendments/pending/count.
func (s *Service) PendingAmendments(ctx context.Context, db tenantdb.DBTX) (int64, error) {
	return tenantdb.New(db).MoAdmPendingAmendmentsCount(ctx)
}

// ParseProposalIDFilter è Number(req.query.proposalId) per il filtro
// dell'inbox: un valore non intero non è un id (la 1.x risponde 500
// all'errore di cast del database).
func ParseProposalIDFilter(v string) (*int32, error) {
	n := jsNumber(v)
	if math.IsNaN(n) || n != math.Trunc(n) || math.Abs(n) > math.MaxInt32 {
		return nil, fmt.Errorf("monteore: proposalId non valido %q", v)
	}
	return ptr(int32(n)), nil
}
