package monteore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"

	"github.com/jackc/pgx/v5"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// Operazioni del coordinatore (routes/monteOre/adminProposals.js e
// amendmentDecisions.js della 1.x). Il ruolo admin lo verificano le rotte.

var digitsRe = regexp.MustCompile(`^\d+$`)

// CheckYearNotArchived è il middleware rejectArchivedYear: le modifiche a
// una proposta di un anno archiviato rispondono 409 ACADEMIC_YEAR_ARCHIVED.
// idParam è il parametro :id così com'è nel percorso.
func (s *Service) CheckYearNotArchived(ctx context.Context, db tenantdb.DBTX, idParam string) error {
	if !digitsRe.MatchString(idParam) {
		return nil
	}
	q := tenantdb.New(db)
	var id int64
	if _, err := fmt.Sscan(idParam, &id); err != nil {
		return nil
	}
	pid, ok := int32Of(id)
	if !ok {
		return nil
	}
	p, err := optional(q.MoProposalByID(ctx, pid))
	if err != nil || p == nil {
		return err
	}
	st, err := s.settingsByYear(ctx, q, p.AcademicYear)
	if err != nil {
		return err
	}
	if st != nil && st.Status == YearArchived {
		return newError(409, CodeAcademicYearArchived, "Anno archiviato: ripubblicalo prima di modificarlo")
	}
	return nil
}

// ProposalFilter sono i filtri di GET /api/admin/monte-ore ("" = nessuno).
type ProposalFilter struct {
	Status       string
	AcademicYear string
	UserID       *int64
	Limit        int
	Offset       int
}

// ListProposals è GET /api/admin/monte-ore: proposte (con docente e
// pattern) più recenti prima, e il totale per l'intestazione di
// paginazione. Le proposte dei docenti cancellati non compaiono.
func (s *Service) ListProposals(ctx context.Context, db tenantdb.DBTX, f ProposalFilter) ([]*ProposalView, int64, error) {
	q := tenantdb.New(db)
	var status, year *string
	if f.Status != "" {
		status = &f.Status
	}
	if f.AcademicYear != "" {
		year = &f.AcademicYear
	}
	var uid *int32
	if f.UserID != nil {
		v := int32(max(math.MinInt32, min(math.MaxInt32, *f.UserID)))
		uid = &v
	}
	rows, err := q.MoListProposals(ctx, tenantdb.MoListProposalsParams{
		Status: status, AcademicYear: year, UserID: uid, Off: int32(f.Offset), Lim: int32(f.Limit),
	})
	if err != nil {
		return nil, 0, err
	}
	total, err := q.MoCountProposals(ctx, tenantdb.MoCountProposalsParams{Status: status, AcademicYear: year, UserID: uid})
	if err != nil {
		return nil, 0, err
	}
	views, err := s.proposalViews(ctx, q, rows, viewOpts{user: true})
	return views, total, err
}

// AdminProposal è GET /api/admin/monte-ore/:id: proposta con docente,
// pattern, slot, approvatore e workflow.
func (s *Service) AdminProposal(ctx context.Context, db tenantdb.DBTX, id int64) (*ProposalView, error) {
	q := tenantdb.New(db)
	plan, err := s.loadPlan(ctx, q, id, false)
	if err != nil {
		return nil, err
	}
	view, err := s.proposalView(ctx, q, plan.Proposal, viewOpts{user: true, slots: true, approver: true})
	if err != nil {
		return nil, err
	}
	w, err := describePlan(plan, true, s.thresholdFor(ctx, q, plan))
	if err != nil {
		return nil, err
	}
	view.Workflow = &w
	return view, nil
}

// Amendments è GET /:id/amendments: variazioni della proposta, più recenti
// prima, con lo stato della mail di decisione (emailStatus).
func (s *Service) Amendments(ctx context.Context, db tenantdb.DBTX, proposalID int64) ([]AmendmentView, error) {
	q := tenantdb.New(db)
	out := []AmendmentView{}
	pid, ok := int32Of(proposalID)
	if !ok {
		return out, nil
	}
	rows, err := q.MoAmendmentsOfProposal(ctx, pid)
	if err != nil || len(rows) == 0 {
		return out, err
	}
	keys := make([]string, len(rows))
	var userIDs []int32
	for i, a := range rows {
		keys[i] = fmt.Sprintf("monte-ore:%d:decision", a.ID)
		userIDs = append(userIDs, a.RequesterId)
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
	users, err := q.MoUsersByIDs(ctx, userIDs)
	if err != nil {
		return nil, err
	}
	byID := map[int32]tenantdb.User{}
	for _, u := range users {
		byID[u.ID] = u
	}
	for i, a := range rows {
		v := AmendmentView{AmendmentJSON: NewAmendmentJSON(a)}
		if u, ok := byID[a.RequesterId]; ok {
			v.Requester = &ApproverJSON{ID: u.ID, FirstName: u.FirstName, LastName: u.LastName}
		}
		if a.SlotId != nil {
			sl, err := optional(q.MoSlotByID(ctx, *a.SlotId))
			if err != nil {
				return nil, err
			}
			if sl != nil {
				js := NewSlotJSON(*sl)
				v.Slot = &js
			}
		}
		if st, ok := status[keys[i]]; ok {
			v.EmailStatus = &st
		}
		out = append(out, v)
	}
	return out, nil
}

// AmendmentView è una variazione con requester, slot ed emailStatus.
type AmendmentView struct {
	AmendmentJSON
	Requester   *ApproverJSON
	Slot        *SlotJSON
	EmailStatus *string
}

// MarshalJSON: attributi, requester, slot, emailStatus.
func (v AmendmentView) MarshalJSON() ([]byte, error) {
	o, _ := jsonValue(v.AmendmentJSON).(*Object)
	if o == nil {
		return nil, errors.New("monteore: variazione non serializzabile")
	}
	o.Set("requester", jsonValue(v.Requester))
	o.Set("slot", jsonValue(v.Slot))
	o.Set("emailStatus", jsonValue(v.EmailStatus))
	return o.MarshalJSON()
}

// parseAssignments è `req.body.assignments || []` più il controllo della
// 1.x (array di al massimo 5000 elementi).
func parseAssignments(raw json.RawMessage) ([]any, error) {
	v := rawValue(raw)
	if !truthy(v) {
		return []any{}, nil
	}
	arr, ok := v.([]any)
	if !ok || len(arr) > 5000 {
		return nil, fail("Assegnazioni non valide")
	}
	return arr, nil
}

// Approve è approvePlan (POST /:id/approve e /:id/generate per gli anni con
// calendario): assegna le aule indicate, valida il piano con le aule
// obbligatorie, genera le prenotazioni e porta la proposta in generated.
// Negli anni senza calendario si limita ad approvare.
func (s *Service) Approve(ctx context.Context, db DB, proposalID int64, actor auth.User, assignments json.RawMessage) (ProposalJSON, error) {
	list, err := parseAssignments(assignments)
	if err != nil {
		return ProposalJSON{}, err
	}
	var out ProposalJSON
	err = s.transact(ctx, db, func(tx pgx.Tx) error {
		q := tenantdb.New(tx)
		plan, err := s.loadPlan(ctx, q, proposalID, true)
		if err != nil {
			return err
		}
		p := &plan.Proposal
		if err := notOwnPlan(p.UserId, actor); err != nil {
			return err
		}
		if !IsApprovable(string(p.Status)) {
			return failCode("Proposta non approvabile", CodeInvalidState)
		}
		now := s.now()
		if plan.Settings == nil {
			p.Status = tenantdb.EnumMonteOreProposalsStatusApproved
			p.ApprovedAt, p.ApproverId = &now, actorID(actor)
			if err := s.saveProposal(ctx, q, p); err != nil {
				return err
			}
			out = NewProposalJSON(*p)
			return nil
		}
		for _, a := range list {
			if a == nil {
				return errors.New("monteore: assegnazione nulla")
			}
			slotID, roomID := field(a, "slotId"), field(a, "roomId")
			found := false
			for _, sl := range plan.Slots {
				if strictEqualNumber(slotID, float64(sl.ID)) {
					found = true
					break
				}
			}
			if !found || !isInteger(roomID) {
				return fail("Assegnazione aula non valida")
			}
			rf := roomID.(float64)
			if math.Abs(rf) > math.MaxInt32 {
				return fmt.Errorf("monteore: aula %v fuori dall'intervallo di integer", rf)
			}
			if err := q.MoSetSlotRoom(ctx, tenantdb.MoSetSlotRoomParams{
				RoomID: ptr(int32(rf)), Now: now, ID: int32(slotID.(float64)), ProposalID: p.ID,
			}); err != nil {
				return err
			}
		}
		if len(list) > 0 {
			if plan.Slots, err = q.MoSlots(ctx, p.ID); err != nil {
				return err
			}
		}
		slots := plan.ResolveSlots(plan.Slots)
		rule, total, err := validatePlan(plan, slots, planCheck{requireRooms: true}, s.thresholdFor(ctx, q, plan))
		if err != nil {
			return err
		}
		created, err := s.reconcile(ctx, tx, plan, slots, reconcileOpts{})
		if err != nil {
			return err
		}
		if err := q.MoMarkOriginalActive(ctx, tenantdb.MoMarkOriginalActiveParams{Now: now, ProposalID: p.ID}); err != nil {
			return err
		}
		hours := float64(total) / 60
		p.Status = tenantdb.EnumMonteOreProposalsStatusGenerated
		p.ApprovedAt, p.GeneratedAt, p.ApproverId = &now, &now, actorID(actor)
		p.RejectedAt, p.RejectionReason = nil, nil
		p.RequiresRevalidation, p.RevalidationReason = false, nil
		p.ContractSnapshot = mustRuleJSON(rule)
		p.TotalHoursPlanned, p.TotalHoursRequested = hours, hours
		p.Revision++
		p.GenerationSummary = []byte(StringifyJS(NewObject("created", float64(created), "skipped", 0.0, "errors", 0.0)))
		if err := s.saveProposal(ctx, q, p); err != nil {
			return err
		}
		out = NewProposalJSON(*p)
		return nil
	})
	return out, err
}

// lockProposal è lockProposal: la proposta bloccata o 404.
func lockProposal(ctx context.Context, q *tenantdb.Queries, id int64) (*tenantdb.MonteOreProposal, error) {
	var p *tenantdb.MonteOreProposal
	if pid, ok := int32Of(id); ok {
		var err error
		if p, err = optional(q.MoProposalByIDForUpdate(ctx, pid)); err != nil {
			return nil, err
		}
	}
	if p == nil {
		return nil, newError(404, CodeNotFound, "Proposta non trovata")
	}
	return p, nil
}

// Reject è rejectPlan: submitted → rejected con la motivazione.
func (s *Service) Reject(ctx context.Context, db DB, proposalID int64, actor auth.User, reason json.RawMessage) (ProposalJSON, error) {
	var out ProposalJSON
	err := s.transact(ctx, db, func(tx pgx.Tx) error {
		q := tenantdb.New(tx)
		p, err := lockProposal(ctx, q, proposalID)
		if err != nil {
			return err
		}
		if err := notOwnPlan(p.UserId, actor); err != nil {
			return err
		}
		if p.Status != tenantdb.EnumMonteOreProposalsStatusSubmitted {
			return failCode("Solo submitted può essere rifiutata", CodeInvalidState)
		}
		now := s.now()
		p.Status = tenantdb.EnumMonteOreProposalsStatusRejected
		p.RejectedAt, p.ApproverId = &now, actorID(actor)
		p.RejectionReason = nil
		if v := rawValue(reason); truthy(v) {
			p.RejectionReason = ptr(jsSlice(jsString(v), 1024))
		}
		if err := s.saveProposal(ctx, q, p); err != nil {
			return err
		}
		out = NewProposalJSON(*p)
		return nil
	})
	return out, err
}

// RevertToDraft è revertToDraft: submitted|approved → draft, con la
// richiesta di rivalidazione; generated richiede prima lo sblocco.
func (s *Service) RevertToDraft(ctx context.Context, db DB, proposalID int64, reason json.RawMessage) (ProposalJSON, error) {
	var out ProposalJSON
	err := s.transact(ctx, db, func(tx pgx.Tx) error {
		q := tenantdb.New(tx)
		p, err := lockProposal(ctx, q, proposalID)
		if err != nil {
			return err
		}
		if !IsRevertible(string(p.Status)) {
			if p.Status == tenantdb.EnumMonteOreProposalsStatusGenerated {
				return failCode(`Esegui prima "Annulla generazione" per riportare la proposta in draft`, CodeInvalidState)
			}
			return failCode("Solo submitted o approved possono tornare in draft", CodeInvalidState)
		}
		p.Status = tenantdb.EnumMonteOreProposalsStatusDraft
		p.SubmittedAt, p.ApprovedAt, p.RejectedAt, p.ApproverId = nil, nil, nil, nil
		p.RejectionReason, p.CoordinatorNotes = nil, nil
		p.RequiresRevalidation = true
		msg := "Richiesta modifica dall'amministrazione"
		if v := rawValue(reason); truthy(v) {
			msg = jsSlice(jsTrim(jsString(v)), 500)
		}
		p.RevalidationReason = &msg
		if err := s.saveProposal(ctx, q, p); err != nil {
			return err
		}
		out = NewProposalJSON(*p)
		return nil
	})
	return out, err
}

// UnlockResult è la risposta di POST /:id/unlock. Come nella 1.x (e nel
// frontend, che legge data.cleared.cleared) il conteggio è annidato:
// { proposal, cleared: { cleared: n } }.
type UnlockResult struct {
	Proposal ProposalJSON
	Cleared  int
}

// MarshalJSON scrive la forma della 1.x.
func (r UnlockResult) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		Proposal ProposalJSON `json:"proposal"`
		Cleared  struct {
			Cleared int `json:"cleared"`
		} `json:"cleared"`
	}{Proposal: r.Proposal, Cleared: struct {
		Cleared int `json:"cleared"`
	}{r.Cleared}})
}

// Unlock è unlockPlan: generated → approved, annullando in modo atomico le
// prenotazioni future generate.
func (s *Service) Unlock(ctx context.Context, db DB, proposalID int64) (UnlockResult, error) {
	var out ProposalJSON
	cleared := 0
	err := s.transact(ctx, db, func(tx pgx.Tx) error {
		q := tenantdb.New(tx)
		p, err := lockProposal(ctx, q, proposalID)
		if err != nil {
			return err
		}
		if p.Status != tenantdb.EnumMonteOreProposalsStatusGenerated {
			return failCode("Solo generated può essere unlocked", CodeInvalidState)
		}
		if cleared, err = s.releasePlan(ctx, tx, p.ID, "Rigenerazione monte ore"); err != nil {
			return err
		}
		p.Status = tenantdb.EnumMonteOreProposalsStatusApproved
		p.GeneratedAt, p.GenerationSummary = nil, nil
		if err := s.saveProposal(ctx, q, p); err != nil {
			return err
		}
		out = NewProposalJSON(*p)
		return nil
	})
	return UnlockResult{Proposal: out, Cleared: cleared}, err
}

// PreviewIssue è un problema dell'anteprima.
type PreviewIssue struct {
	Date    *string `json:"date,omitempty"`
	Message string  `json:"message"`
	Code    *string `json:"code,omitempty"`
}

// PreviewResult è la risposta di GET/POST /:id/preview.
type PreviewResult struct {
	TotalHours  float64        `json:"totalHours"`
	ActiveCount int            `json:"activeCount"`
	Issues      []PreviewIssue `json:"issues"`
	Slots       []*Slot        `json:"slots"`
}

func issueOf(date *string, err error) PreviewIssue {
	is := PreviewIssue{Date: date, Message: err.Error()}
	if e, ok := AsError(err); ok {
		is.Message = e.Message
		if e.Code != "" {
			is.Code = ptr(e.Code)
		}
	}
	return is
}

// Preview è preview: il piano con le aule indicate, i problemi della
// validazione e delle prenotazioni, senza scrivere nulla.
func (s *Service) Preview(ctx context.Context, db DB, proposalID int64, assignments json.RawMessage) (PreviewResult, error) {
	list, err := parseAssignments(assignments)
	if err != nil {
		return PreviewResult{}, err
	}
	tx, err := db.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		return PreviewResult{}, err
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	q := tenantdb.New(tx)
	plan, err := s.loadPlan(ctx, q, proposalID, false)
	if err != nil {
		return PreviewResult{}, err
	}
	slots := plan.ResolveSlots(plan.Slots)
	for _, a := range list {
		if a == nil {
			return PreviewResult{}, errors.New("monteore: assegnazione nulla")
		}
		var slot *Slot
		sid := field(a, "slotId")
		for _, sl := range slots {
			if strictEqualNumber(sid, float64(sl.ID)) {
				slot = sl
				break
			}
		}
		room := field(a, "roomId")
		if slot == nil || !isInteger(room) || room.(float64) <= 0 {
			return PreviewResult{}, fail("Assegnazione non valida")
		}
		slot.RoomID = ptr(int64(room.(float64)))
	}
	res := PreviewResult{Issues: []PreviewIssue{}, Slots: slots}
	if _, _, err := validatePlan(plan, slots, planCheck{requireRooms: true}, s.thresholdFor(ctx, q, plan)); err != nil {
		res.Issues = append(res.Issues, issueOf(nil, err))
	}
	for _, sl := range slots {
		if !sl.IsActive || sl.RoomID == nil || *sl.RoomID == 0 {
			continue
		}
		// Ogni controllo in un savepoint: un errore del database non deve
		// interrompere l'anteprima (la 1.x lo riporta fra i problemi).
		sp, err := tx.Begin(ctx)
		if err != nil {
			return PreviewResult{}, err
		}
		if err := s.checkBooking(ctx, sp, plan, sl); err != nil {
			res.Issues = append(res.Issues, issueOf(ptr(sl.Date), err))
		}
		_ = sp.Rollback(ctx)
	}
	m, err := ActiveMinutes(slots)
	if err != nil {
		return PreviewResult{}, err
	}
	res.TotalHours = float64(m) / 60
	for _, sl := range slots {
		if sl.IsActive {
			res.ActiveCount++
		}
	}
	return res, nil
}
