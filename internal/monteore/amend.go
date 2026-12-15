package monteore

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"uuid"

	"github.com/jackc/pgx/v5"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/access"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// Variazioni del piano approvato (requestAmendment e decideAmendment di
// monteOreWorkflowService.js).

// AmendmentRequest è il corpo di una richiesta di variazione del docente.
type AmendmentRequest struct {
	// Operations è l'array di operazioni ({kind, slotId, payload}).
	Operations json.RawMessage
	// Notes sono le note del docente (nil = assenti).
	Notes json.RawMessage
	// RequestKey è l'identificatore di idempotenza; "" → ne genera uno la
	// rotta della 1.x (randomUUID): qui lo genera il Service.
	RequestKey string
}

// RequestAmendment è requestAmendment: il docente chiede una variazione del
// piano approvato, idempotente sulla chiave della richiesta.
func (s *Service) RequestAmendment(ctx context.Context, db DB, proposalID, userID int64, in AmendmentRequest) (AmendmentJSON, error) {
	ops, err := ParseJS(in.Operations)
	if in.Operations == nil || err != nil {
		ops = nil
	}
	return s.requestAmendment(ctx, db, proposalID, userID, ops, rawValue(in.Notes), in.RequestKey)
}

func (s *Service) requestAmendment(ctx context.Context, db DB, proposalID, userID int64, operations, notes any, requestKey string) (AmendmentJSON, error) {
	if requestKey == "" {
		requestKey = uuid.NewV4().String()
	}
	if !requestKeyRe.MatchString(requestKey) {
		return AmendmentJSON{}, fail("Identificatore richiesta obbligatorio")
	}
	var out AmendmentJSON
	err := s.transact(ctx, db, func(tx pgx.Tx) error {
		q := tenantdb.New(tx)
		plan, err := s.loadPlan(ctx, q, proposalID, true)
		if err != nil {
			return err
		}
		if int64(plan.Proposal.UserId) != userID {
			return newError(403, CodeForbidden, "Non autorizzato")
		}
		key := fmt.Sprintf("%d:%s", proposalID, requestKey)
		prev, err := optional(q.MoAmendmentByKey(ctx, &key))
		if err != nil {
			return err
		}
		if prev != nil {
			stored, err := ParseJS(prev.Operations)
			if len(prev.Operations) == 0 || err != nil {
				stored = nil
			}
			if StringifyJS(stored) != StringifyJS(operations) {
				return newError(409, CodeRequestKeyReused, "Identificatore già usato per una richiesta diversa")
			}
			out = NewAmendmentJSON(*prev)
			return nil
		}
		status := string(plan.Proposal.Status)
		if !IsAmendable(status) {
			return failCode("La proposta non è approvata", CodeInvalidState)
		}
		if plan.Proposal.RequiresRevalidation {
			return failCode("Il piano deve essere rivalidato dal revisore", CodeRevalidationRequired)
		}
		it := s.Time(ctx)
		slots, changed, err := applyOperations(plan, plan.ResolveSlots(plan.Slots), operations, true, it)
		if err != nil {
			return err
		}
		if _, _, err := validatePlan(plan, slots, planCheck{}, s.thresholdFor(ctx, q, plan)); err != nil {
			return err
		}
		pending, err := q.MoPendingAmendments(ctx, plan.Proposal.ID)
		if err != nil {
			return err
		}
		for _, a := range pending {
			oldOps, err := amendmentOperations(a)
			if err != nil {
				return err
			}
			list, ok := oldOps.([]any)
			if !ok {
				return fmt.Errorf("monteore: operazioni della variazione %d non sono un array", a.ID)
			}
			for _, op := range list {
				if field(op, "kind") != KindAddNewDay {
					continue
				}
				p := field(op, "payload")
				for _, sl := range slots {
					if changed[sl.ID] && sl.IsActive && field(p, "date") == any(sl.Date) &&
						jsLessString(sl.StartTime, field(p, "endTime")) && jsGreaterString(sl.EndTime, field(p, "startTime")) {
						return failCode("Una richiesta per questa data è già in attesa", CodeAmendmentPending)
					}
				}
			}
			for _, op := range list {
				if changed.hasValue(field(op, "slotId")) || changed.hasValue(field(field(op, "payload"), "targetSlotId")) {
					return failCode("Una variazione per questa data è già in attesa", CodeAmendmentPending)
				}
			}
		}
		maximum := int32(3)
		if plan.Settings != nil {
			maximum = plan.Settings.MaxAmendmentsPerYear
		}
		n, err := q.MoIncrementRequestCount(ctx, tenantdb.MoIncrementRequestCountParams{Now: s.now(), ID: plan.Proposal.ID, Maximum: maximum})
		if err != nil {
			return err
		}
		if n == 0 {
			e := failCode(fmt.Sprintf("Limite di %d richieste annuali raggiunto", maximum), CodeAmendmentLimitReached)
			e.Params = NewObject("maximum", float64(maximum))
			return e
		}
		var before []*Slot
		for _, sl := range plan.ResolveSlots(plan.Slots) {
			if changed[sl.ID] {
				before = append(before, sl)
			}
		}
		var reqNotes *string
		if truthy(notes) {
			reqNotes = ptr(jsSlice(jsString(notes), 2000))
		}
		a, err := s.insertAmendment(ctx, q, newAmendment{
			proposalID: plan.Proposal.ID, requesterID: userID, operations: operations,
			requestNotes: reqNotes, baseRevision: plan.Proposal.Revision, idempotencyKey: &key,
			beforeSnapshot: slotsJSON(before),
		})
		if err != nil {
			return err
		}
		out = NewAmendmentJSON(a)
		return nil
	})
	return out, err
}

// slotsJSON scrive gli slot come la 1.x li mette negli snapshot.
func slotsJSON(slots []*Slot) []byte {
	if slots == nil {
		slots = []*Slot{}
	}
	b, _ := json.Marshal(slots)
	return normalizeJSON(b)
}

type newAmendment struct {
	proposalID     int32
	requesterID    int64
	operations     any
	requestNotes   *string
	baseRevision   int32
	idempotencyKey *string
	beforeSnapshot []byte
}

var amendmentKinds = map[string]bool{KindToggleOff: true, KindToggleOn: true, KindChangeTime: true,
	KindAddNewDay: true, KindChangeRoom: true, KindMoveTo: true}

// insertAmendment è MonteOreAmendment.create con la prima operazione sulla
// riga (kind, slotId, payload) e i validatori del modello (notNull di kind,
// payloadShape).
func (s *Service) insertAmendment(ctx context.Context, q *tenantdb.Queries, n newAmendment) (tenantdb.MonteOreAmendment, error) {
	var first any
	if arr, ok := n.operations.([]any); ok && len(arr) > 0 {
		first = arr[0]
	} else if !ok {
		return tenantdb.MonteOreAmendment{}, fmt.Errorf("monteore: operazioni non in un array")
	}
	if first == nil {
		return tenantdb.MonteOreAmendment{}, fmt.Errorf("monteore: prima operazione nulla")
	}
	kindV := field(first, "kind")
	if kindV == nil {
		return tenantdb.MonteOreAmendment{}, validationError(FieldError{Field: "kind", Message: "MonteOreAmendment.kind cannot be null"})
	}
	kind, ok := kindV.(string)
	if !ok || !amendmentKinds[kind] {
		return tenantdb.MonteOreAmendment{}, fmt.Errorf("monteore: tipo di variazione non valido %v", kindV)
	}
	payload := field(first, "payload")
	if !truthy(payload) {
		payload = NewObject()
	}
	if msg := payloadShape(kind, payload); msg != "" {
		return tenantdb.MonteOreAmendment{}, validationError(FieldError{Field: "payloadShape", Message: msg})
	}
	var slotID *int32
	if sid := field(first, "slotId"); truthy(sid) {
		// node-postgres passa il valore come testo e PostgreSQL lo converte
		// in integer: "12" vale, 1.5 o "abc" sono un errore (500).
		f := math.NaN()
		switch v := sid.(type) {
		case float64:
			f = v
		case string:
			if n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 32); err == nil {
				f = float64(n)
			}
		}
		if math.IsNaN(f) || f != math.Trunc(f) || math.Abs(f) > math.MaxInt32 {
			return tenantdb.MonteOreAmendment{}, fmt.Errorf("monteore: slotId non valido %v", sid)
		}
		slotID = ptr(int32(f))
	}
	rid, ok := int32Of(n.requesterID)
	if !ok {
		return tenantdb.MonteOreAmendment{}, fmt.Errorf("monteore: richiedente %d non valido", n.requesterID)
	}
	return q.MoInsertAmendment(ctx, tenantdb.MoInsertAmendmentParams{
		ProposalID: n.proposalID, RequesterID: rid, SlotID: slotID,
		Kind: tenantdb.EnumMonteOreAmendmentsKind(kind), BeforeSnapshot: n.beforeSnapshot,
		Operations: []byte(StringifyJS(n.operations)), BaseRevision: ptr(n.baseRevision),
		IdempotencyKey: n.idempotencyKey, Payload: []byte(StringifyJS(payload)),
		Status: tenantdb.EnumMonteOreAmendmentsStatusPending, RequestNotes: n.requestNotes, Now: s.now(),
	})
}

// payloadShape è il validatore del modello MonteOreAmendment.
func payloadShape(kind string, p any) string {
	switch kind {
	case KindAddNewDay:
		if !truthy(field(p, "date")) || !truthy(field(p, "startTime")) || !truthy(field(p, "endTime")) {
			return "Payload 'add_new_day' richiede {date, startTime, endTime}"
		}
	case KindChangeTime:
		if !truthy(field(p, "startTime")) && !truthy(field(p, "endTime")) {
			return "Payload 'change_time' richiede startTime o endTime"
		}
	case KindChangeRoom:
		if v := field(p, "roomId"); !isInteger(v) || v.(float64) <= 0 {
			return "Payload 'change_room' richiede {roomId} intero positivo"
		}
	case KindMoveTo:
		if v := field(p, "targetSlotId"); !isInteger(v) || v.(float64) <= 0 {
			return "Payload 'move_to' richiede {targetSlotId} intero positivo"
		}
	}
	return ""
}

// Decision è il corpo di una decisione sulle variazioni.
type Decision struct {
	// Operations sostituisce le operazioni richieste (nil = quelle del
	// docente).
	Operations json.RawMessage
	// Reason è la motivazione (nil = assente).
	Reason json.RawMessage
	// RoomID (solo approvazione, senza Operations) assegna l'aula a tutte le
	// operazioni richieste.
	RoomID json.RawMessage
}

// ApproveAmendment è POST /:id/amendments/:aid/approve.
func (s *Service) ApproveAmendment(ctx context.Context, db DB, proposalID, amendmentID int64, actor auth.User, d Decision) (AmendmentJSON, error) {
	ops := rawValue(d.Operations)
	reason := rawValue(d.Reason)
	room := rawValue(d.RoomID)
	if !truthy(ops) && truthy(room) {
		q := tenantdb.New(db)
		var a *tenantdb.MonteOreAmendment
		pid, ok1 := int32Of(proposalID)
		aid, ok2 := int32Of(amendmentID)
		if ok1 && ok2 {
			var err error
			// findOne senza lock, come la rotta della 1.x.
			if a, err = optional(amendmentOf(ctx, q, aid, pid)); err != nil {
				return AmendmentJSON{}, err
			}
		}
		if a != nil {
			requested, err := amendmentOperations(*a)
			if err != nil {
				return AmendmentJSON{}, err
			}
			list, ok := requested.([]any)
			if !ok {
				return AmendmentJSON{}, fmt.Errorf("monteore: operazioni della variazione %d non sono un array", a.ID)
			}
			mapped := make([]any, len(list))
			for i, op := range list {
				c := &Object{vals: map[string]any{}}
				if o, ok := op.(*Object); ok {
					c = o.Clone()
				}
				pl := &Object{vals: map[string]any{}}
				if po, ok := field(op, "payload").(*Object); ok {
					pl = po.Clone()
				}
				pl.Set("roomId", jsToNumber(room))
				c.Set("payload", pl)
				mapped[i] = c
			}
			ops = mapped
		}
	}
	if !truthy(reason) && truthy(room) {
		reason = "Aula assegnata dal revisore"
	}
	return s.decideAmendment(ctx, db, proposalID, &amendmentID, actor, decideOpts{operations: ops, reason: reason})
}

// amendmentOf legge una variazione della proposta senza bloccarla.
func amendmentOf(ctx context.Context, q *tenantdb.Queries, id, proposalID int32) (tenantdb.MonteOreAmendment, error) {
	return q.MoAmendmentOfProposal(ctx, tenantdb.MoAmendmentOfProposalParams{ID: id, ProposalID: proposalID})
}

// RejectAmendment è POST /:id/amendments/:aid/reject.
func (s *Service) RejectAmendment(ctx context.Context, db DB, proposalID, amendmentID int64, actor auth.User, reason json.RawMessage) (AmendmentJSON, error) {
	return s.decideAmendment(ctx, db, proposalID, &amendmentID, actor, decideOpts{reject: true, reason: rawValue(reason)})
}

// Revalidate è POST /:id/revalidate: rettifica amministrativa (solo admin)
// che crea e approva subito una variazione, non consuma il limite del
// docente e rinnova la soglia salvata nel piano.
func (s *Service) Revalidate(ctx context.Context, db DB, proposalID int64, actor auth.User, d Decision) (AmendmentJSON, error) {
	return s.decideAmendment(ctx, db, proposalID, nil, actor, decideOpts{
		administrative: true, operations: rawValue(d.Operations), reason: rawValue(d.Reason),
	})
}

type decideOpts struct {
	reject         bool
	administrative bool
	operations     any // nil = undefined
	reason         any
}

// jsLength è v?.length per array e stringhe (0 altrimenti).
func jsLength(v any) int {
	switch t := v.(type) {
	case []any:
		return len(t)
	case string:
		return jsLen(t)
	}
	return 0
}

// decideAmendment è decideAmendment della 1.x.
func (s *Service) decideAmendment(ctx context.Context, db DB, proposalID int64, amendmentID *int64, actor auth.User, o decideOpts) (AmendmentJSON, error) {
	var out AmendmentJSON
	err := s.transact(ctx, db, func(tx pgx.Tx) error {
		q := tenantdb.New(tx)
		plan, err := s.loadPlan(ctx, q, proposalID, true)
		if err != nil {
			return err
		}
		p := &plan.Proposal
		if o.administrative && !access.Can(actor, access.MonteOreApprove) {
			return newError(403, CodeForbidden, "Non autorizzato")
		}
		if err := notOwnPlan(p.UserId, actor); err != nil {
			return err
		}
		if o.administrative && (jsLength(o.operations) == 0 || !jsTrimmedNonEmpty(o.reason)) {
			return fail("Inserisci modifiche e motivazione della rivalidazione")
		}
		var a *tenantdb.MonteOreAmendment
		if o.administrative {
			row, err := s.insertAmendment(ctx, q, newAmendment{
				proposalID: p.ID, requesterID: actor.ID, operations: o.operations,
				requestNotes: ptr("Rettifica amministrativa; non consuma il limite docente"),
				baseRevision: p.Revision,
			})
			if err != nil {
				return err
			}
			a = &row
		} else if amendmentID != nil {
			if aid, ok := int32Of(*amendmentID); ok {
				if a, err = optional(q.MoAmendmentForUpdate(ctx, tenantdb.MoAmendmentForUpdateParams{ID: aid, ProposalID: p.ID})); err != nil {
					return err
				}
			}
		}
		if a == nil {
			return newError(404, CodeNotFound, "Variazione non trovata")
		}
		if a.Status != tenantdb.EnumMonteOreAmendmentsStatusPending {
			return failCode("Variazione già decisa", CodeInvalidState)
		}
		before := plan.ResolveSlots(plan.Slots)
		now := s.now()
		if o.reject {
			if !jsTrimmedNonEmpty(o.reason) {
				return fail("Inserisci il motivo del rifiuto")
			}
			r := jsSlice(jsString(o.reason), 2000)
			saved, err := q.MoSaveAmendment(ctx, tenantdb.MoSaveAmendmentParams{
				Status: tenantdb.EnumMonteOreAmendmentsStatusRejected, BeforeSnapshot: a.BeforeSnapshot,
				AfterSnapshot: a.AfterSnapshot, FinalOperations: a.FinalOperations, DecisionNotes: &r,
				RejectionReason: &r, DecidedAt: &now, DecidedBy: actorID(actor), Now: now, ID: a.ID,
			})
			if err != nil {
				return err
			}
			if err := s.enqueueDecision(ctx, tx, plan, saved, before, before); err != nil {
				return err
			}
			out = NewAmendmentJSON(saved)
			return nil
		}
		if !IsAmendable(string(p.Status)) {
			return failCode("Piano non operativo", CodeInvalidState)
		}
		if !o.administrative && p.RequiresRevalidation {
			return failCode("Rivalida il piano prima di approvare variazioni", CodeRevalidationRequired)
		}
		if a.BaseRevision != nil && *a.BaseRevision != p.Revision {
			return newError(409, CodeStaleAmendment, "Il piano è cambiato: rifiuta e richiedi una nuova variazione")
		}
		requested, err := amendmentOperations(*a)
		if err != nil {
			return err
		}
		final := o.operations
		if !truthy(final) {
			final = requested
		}
		if StringifyJS(final) != StringifyJS(requested) && !jsTrimmedNonEmpty(o.reason) {
			return fail("Motiva la modifica del revisore")
		}
		it := s.Time(ctx)
		slots, changed, err := applyOperations(plan, before, final, true, it)
		if err != nil {
			return err
		}
		rule, total, err := validatePlan(plan, slots, planCheck{requireRooms: true, noSnapshot: o.administrative}, s.thresholdFor(ctx, q, plan))
		if err != nil {
			return err
		}
		for _, sl := range slots {
			if sl.ID >= 0 {
				continue
			}
			created, err := s.insertNewSlot(ctx, q, p.ID, sl)
			if err != nil {
				return err
			}
			delete(changed, sl.ID)
			sl.ID = int64(created.ID)
			changed[sl.ID] = true
		}
		if p.Status == tenantdb.EnumMonteOreProposalsStatusGenerated {
			if _, err := s.reconcile(ctx, tx, plan, slots, reconcileOpts{changed: changed}); err != nil {
				return err
			}
		} else {
			for _, sl := range slots {
				if !changed[sl.ID] {
					continue
				}
				if sl.IsActive {
					if err := s.checkBooking(ctx, tx, plan, sl); err != nil {
						return err
					}
				}
				if err := s.saveSlot(ctx, q, sl, sl.BookingID); err != nil {
					return err
				}
			}
		}
		hours := float64(total) / 60
		p.TotalHoursPlanned, p.TotalHoursRequested = hours, hours
		p.Revision++
		if o.administrative {
			p.RequiresRevalidation, p.RevalidationReason = false, nil
			p.ContractSnapshot = mustRuleJSON(rule)
		}
		if err := s.saveProposal(ctx, q, p); err != nil {
			return err
		}
		var beforeChanged, afterChanged []*Slot
		for _, sl := range before {
			if changed[sl.ID] {
				beforeChanged = append(beforeChanged, sl)
			}
		}
		for _, sl := range slots {
			if changed[sl.ID] {
				afterChanged = append(afterChanged, sl)
			}
		}
		beforeSnap := a.BeforeSnapshot
		if v, err := ParseJS(beforeSnap); len(beforeSnap) == 0 || err != nil || !truthy(v) {
			beforeSnap = slotsJSON(beforeChanged)
		}
		var notes *string
		if truthy(o.reason) {
			notes = ptr(jsSlice(jsString(o.reason), 2000))
		}
		saved, err := q.MoSaveAmendment(ctx, tenantdb.MoSaveAmendmentParams{
			Status: tenantdb.EnumMonteOreAmendmentsStatusApproved, BeforeSnapshot: beforeSnap,
			AfterSnapshot: slotsJSON(afterChanged), FinalOperations: []byte(StringifyJS(final)),
			DecisionNotes: notes, RejectionReason: a.RejectionReason, DecidedAt: &now, DecidedBy: actorID(actor),
			Now: now, ID: a.ID,
		})
		if err != nil {
			return err
		}
		if err := s.enqueueDecision(ctx, tx, plan, saved, beforeChanged, afterChanged); err != nil {
			return err
		}
		out = NewAmendmentJSON(saved)
		return nil
	})
	return out, err
}

func actorID(u auth.User) *int32 {
	id, ok := int32Of(u.ID)
	if !ok {
		return nil
	}
	return &id
}

// insertNewSlot è MonteOreSlot.create di uno slot nato da add_new_day.
func (s *Service) insertNewSlot(ctx context.Context, q *tenantdb.Queries, proposalID int32, sl *Slot) (tenantdb.MonteOreSlot, error) {
	date, ok := parseDay(sl.Date)
	if !ok {
		return tenantdb.MonteOreSlot{}, fmt.Errorf("monteore: data non valida %q", sl.Date)
	}
	room, err := roomParam(sl.RoomID)
	if err != nil {
		return tenantdb.MonteOreSlot{}, err
	}
	if sl.ScheduleID == nil && (room == nil || sl.BookingType == nil) {
		return tenantdb.MonteOreSlot{}, validationError(FieldError{Field: "consistentBookingSource",
			Message: "MonteOreSlot fuori-pattern: roomId e bookingType obbligatori"})
	}
	return q.MoInsertSlot(ctx, tenantdb.MoInsertSlotParams{
		ProposalID: proposalID, ScheduleID: sl.ScheduleID, Date: date, DayOfWeek: int32(sl.DayOfWeek),
		StartTime: sl.StartTime, EndTime: sl.EndTime, IsActive: sl.IsActive, IsLocked: sl.IsLocked,
		LockReason: sl.LockReason, OriginalActive: sl.OriginalActive, BookingID: sl.BookingID,
		RoomID: room, BookingType: textParam(sl.BookingType), Purpose: textParam(sl.Purpose), Now: s.now(),
	})
}
