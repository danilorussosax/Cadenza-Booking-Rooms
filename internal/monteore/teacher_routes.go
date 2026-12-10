package monteore

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"sort"

	"github.com/jackc/pgx/v5"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// Operazioni delle rotte del docente la cui logica nella 1.x sta nella rotta
// e non nei servizi (routes/monteOre/academicYears.js, teacherAmendments.js
// e la selezione di teacherCalendar.js): elenco degli anni accademici,
// richieste di variazione con i controlli della rotta, selezione di un
// periodo della griglia, variazioni del docente con il budget. Le rotte HTTP
// sono in internal/api/monteoreapi.

// ---------------------------------------------------------------------------
// Anno della richiesta
// ---------------------------------------------------------------------------

// YearParam è readYearParam: il primo valore che è una stringa non vuota
// dopo trim(), già ripulito; "" se nessuno. I valori vanno passati
// nell'ordine della 1.x (body.academicYear, body.year, query.academicYear,
// query.year); nil = assente o non stringa.
func YearParam(values ...any) string {
	for _, v := range values {
		if s, ok := v.(string); ok {
			if t := jsTrim(s); t != "" {
				return t
			}
		}
	}
	return ""
}

// ---------------------------------------------------------------------------
// GET /academic-years
// ---------------------------------------------------------------------------

// AcademicYears è GET /api/monte-ore/academic-years. Per chi non è admin c'è
// solo l'anno bersaglio del docente, con la possibilità di inviare (finestra
// o deroga); per l'admin tutti gli anni con impostazioni più il corrente e
// il prossimo se mancano (canCreateNew). La risposta è { items, default }.
func (s *Service) AcademicYears(ctx context.Context, db tenantdb.DBTX, userID int64, admin bool) (*Object, error) {
	q := tenantdb.New(db)
	it := s.Time(ctx)
	now := it.now()
	current, next := it.CurrentAcademicYear(now), it.NextAcademicYear(now)
	activeRow, err := optional(q.MoActiveSettings(ctx))
	if err != nil {
		return nil, err
	}
	var active *Settings
	if activeRow != nil {
		active = newSettings(*activeRow)
	}
	reference := it.ReferenceAcademicYear(active, now)
	label := func(y string) string {
		return fmt.Sprintf("AA %s (%s)", y, PhaseLabelIT[AcademicYearPhase(y, reference)])
	}

	if !admin {
		nextSettings, err := s.settingsByYear(ctx, q, next)
		if err != nil {
			return nil, err
		}
		target := it.ResolveTargetAcademicYear(now, nextSettings, active)
		yc, err := s.YearContext(ctx, db, target, userID)
		if err != nil {
			return nil, err
		}
		var reason any
		if yc.Reason != "" {
			reason = yc.Reason
		}
		item := NewObject(
			"academicYear", target,
			"label", label(target),
			"phase", AcademicYearPhase(target, reference),
			"isCurrent", target == current,
			"isNext", target == next,
			"submissionOpen", yc.CanSubmit,
			"submissionClosedReason", reason,
			"viaIndividualGrant", yc.ViaIndividualGrant,
			"hasSettings", yc.Settings != nil,
		)
		// status: targetSettings?.status → chiave assente senza impostazioni.
		if yc.Settings != nil {
			item.Set("status", yc.Settings.Status)
		}
		item.Set("adminActivated", active != nil && active.AcademicYear == target)
		return NewObject("items", []any{item}, "default", target), nil
	}

	rows, err := q.MoAllSettingsDesc(ctx)
	if err != nil {
		return nil, err
	}
	items := []*Object{}
	present := map[string]bool{}
	for _, r := range rows {
		st := newSettings(r)
		present[st.AcademicYear] = true
		items = append(items, NewObject(
			"academicYear", st.AcademicYear,
			"label", label(st.AcademicYear),
			"phase", AcademicYearPhase(st.AcademicYear, reference),
			"isCurrent", st.AcademicYear == current,
			"isNext", st.AcademicYear == next,
			"submissionOpen", it.IsSubmissionWindowOpen(st, now),
			"hasSettings", true,
			"adminActivated", st.IsActiveForTeachers,
			"settingsId", float64(st.ID),
			"status", st.Status,
		))
	}
	for _, y := range []string{current, next} {
		if present[y] {
			continue
		}
		present[y] = true
		items = append(items, NewObject(
			"academicYear", y,
			"label", label(y),
			"phase", AcademicYearPhase(y, reference),
			"isCurrent", y == current,
			"isNext", y == next,
			"submissionOpen", false,
			"hasSettings", false,
			"canCreateNew", true,
		))
	}
	// items.sort((a, b) => (a.academicYear < b.academicYear ? 1 : -1)):
	// decrescente, stabile.
	sort.SliceStable(items, func(i, j int) bool {
		a, _ := items[i].Get("academicYear")
		b, _ := items[j].Get("academicYear")
		return a.(string) > b.(string)
	})
	list := make([]any, len(items))
	for i, o := range items {
		list[i] = o
	}
	return NewObject("items", list, "default", reference), nil
}

// ---------------------------------------------------------------------------
// Proposta del docente
// ---------------------------------------------------------------------------

// ErrProposalNotFound è la risposta delle rotte di variazione senza proposta
// per l'anno: 404 { error: "Proposta non trovata" } senza codice.
var ErrProposalNotFound = &Error{Status: 404, Message: "Proposta non trovata"}

// ownProposal è MonteOreProposal.findOne({ where: { userId, academicYear } }).
func (s *Service) ownProposal(ctx context.Context, q *tenantdb.Queries, userID int64, year string) (*tenantdb.MonteOreProposal, error) {
	uid, ok := int32Of(userID)
	if !ok {
		return nil, nil
	}
	return optional(q.MoProposalByUserYear(ctx, tenantdb.MoProposalByUserYearParams{UserID: uid, AcademicYear: year}))
}

// RequestKeyOf è `req.body.requestKey || randomUUID()` (generate) o il solo
// req.body.requestKey (POST /me/amendments): un valore che requestAmendment
// rifiuterebbe ("Identificatore richiesta obbligatorio") diventa una chiave
// non valida, così l'errore esce nello stesso punto.
func RequestKeyOf(raw json.RawMessage, generate bool) string {
	v := rawValue(raw)
	if !truthy(v) {
		if generate {
			return ""
		}
		return "!"
	}
	if s, ok := v.(string); ok {
		return s
	}
	return "!"
}

// AmendmentResult è l'esito di una richiesta di variazione del docente: la
// variazione e se la richiesta l'ha appena creata (false: ripete una
// richiesta già registrata con la stessa chiave e restituisce quella).
type AmendmentResult struct {
	Amendment AmendmentJSON
	Created   bool
}

// createdAmendmentKeys è l'ordine delle chiavi di una variazione appena
// creata nella 1.x: MonteOreAmendment.create mette prima la chiave primaria,
// poi i campi passati, poi i timestamp di save() e infine le colonne lette
// dal RETURNING.
var createdAmendmentKeys = []string{"id", "proposalId", "requesterId", "slotId", "kind", "payload", "operations",
	"status", "requestNotes", "baseRevision", "idempotencyKey", "beforeSnapshot", "updatedAt", "createdAt"}

// MarshalJSON scrive amendment.toJSON() della 1.x: l'ordine delle chiavi di
// un'istanza appena creata o, per una richiesta ripetuta, quello delle
// colonne (findOne).
func (r AmendmentResult) MarshalJSON() ([]byte, error) {
	o, ok := jsonValue(r.Amendment).(*Object)
	if !ok {
		return nil, fmt.Errorf("monteore: variazione %d non serializzabile", r.Amendment.ID)
	}
	if r.Created {
		o = Reorder(o, createdAmendmentKeys)
	}
	return o.MarshalJSON()
}

// Reorder restituisce una copia di o con prima le chiavi di first (se
// presenti), poi le altre nell'ordine originale.
func Reorder(o *Object, first []string) *Object {
	out := NewObject()
	for _, k := range first {
		if v, ok := o.Get(k); ok {
			out.Set(k, v)
		}
	}
	for _, k := range o.Keys() {
		if _, done := out.Get(k); !done {
			v, _ := o.Get(k)
			out.Set(k, v)
		}
	}
	return out
}

// keyRegistered dice se la chiave di idempotenza della richiesta è già
// registrata per la proposta, cioè se requestAmendment restituirà la
// variazione esistente invece di crearne una.
func (s *Service) keyRegistered(ctx context.Context, q *tenantdb.Queries, proposalID int32, requestKey string) (bool, error) {
	if requestKey == "" || !requestKeyRe.MatchString(requestKey) {
		return false, nil
	}
	key := fmt.Sprintf("%d:%s", proposalID, requestKey)
	a, err := optional(q.MoAmendmentByKey(ctx, &key))
	return a != nil, err
}

// amend è requestAmendment con l'esito marcato come creato o ripetuto.
func (s *Service) amend(ctx context.Context, db DB, proposalID int32, userID int64, ops, notes any, requestKey string) (AmendmentResult, error) {
	existed, err := s.keyRegistered(ctx, tenantdb.New(db), proposalID, requestKey)
	if err != nil {
		return AmendmentResult{}, err
	}
	a, err := s.requestAmendment(ctx, db, int64(proposalID), userID, ops, notes, requestKey)
	if err != nil {
		return AmendmentResult{}, err
	}
	return AmendmentResult{Amendment: a, Created: !existed}, nil
}

// AmendmentInput sono i campi comuni delle richieste di variazione del
// docente: note e chiave di idempotenza (JSON grezzo, nil = assente).
type AmendmentInput struct {
	Notes      json.RawMessage
	RequestKey json.RawMessage
}

// RequestOwnAmendment è POST /me/amendments: variazione libera
// ({ operations, notes, requestKey }) sulla proposta dell'anno. A differenza
// delle altre rotte la chiave di idempotenza è obbligatoria.
func (s *Service) RequestOwnAmendment(ctx context.Context, db DB, userID int64, year string, operations json.RawMessage, in AmendmentInput) (AmendmentResult, error) {
	p, err := s.ownProposal(ctx, tenantdb.New(db), userID, year)
	if err != nil {
		return AmendmentResult{}, err
	}
	if p == nil {
		return AmendmentResult{}, ErrProposalNotFound
	}
	// Come RequestAmendment: operations assenti o non valide = undefined.
	ops, err := ParseJS(operations)
	if operations == nil || err != nil {
		ops = nil
	}
	return s.amend(ctx, db, p.ID, userID, ops, rawValue(in.Notes), RequestKeyOf(in.RequestKey, false))
}

// NewDayInput è il corpo di POST /me/amendments/add-new-day.
type NewDayInput struct {
	AmendmentInput
	Date, StartTime, EndTime, RoomID, BookingType, Purpose json.RawMessage
}

// routeTimeRe è il controllo di forma delle rotte (/^\d{2}:\d{2}$/), più
// largo di quello delle regole del piano.
var routeTimeRe = regexp.MustCompile(`^\d{2}:\d{2}$`)

// badRequest è res.status(400).json({ error }) della rotta, senza codice.
func badRequest(msg string) *Error { return &Error{Status: 400, Message: msg} }

// AddNewDay è POST /me/amendments/add-new-day: richiesta di un giorno fuori
// dal pattern del piano approvato, sempre in attesa del revisore.
func (s *Service) AddNewDay(ctx context.Context, db DB, userID int64, year string, in NewDayInput) (AmendmentResult, error) {
	p, err := s.ownProposal(ctx, tenantdb.New(db), userID, year)
	if err != nil {
		return AmendmentResult{}, err
	}
	if p == nil {
		return AmendmentResult{}, ErrProposalNotFound
	}
	if !IsAmendable(string(p.Status)) {
		return AmendmentResult{}, failCode("La proposta non è approvata", CodeInvalidState)
	}
	date, start, end := rawValue(in.Date), rawValue(in.StartTime), rawValue(in.EndTime)
	if !truthy(date) || !truthy(start) || !truthy(end) {
		return AmendmentResult{}, badRequest("Campi obbligatori: date, startTime, endTime")
	}
	isoDate := jsSlice(jsString(date), 10)
	if !isoDateRe.MatchString(isoDate) {
		return AmendmentResult{}, badRequest("Formato data non valido (YYYY-MM-DD)")
	}
	sT, eT := jsSlice(jsString(start), 5), jsSlice(jsString(end), 5)
	if !routeTimeRe.MatchString(sT) || !routeTimeRe.MatchString(eT) {
		return AmendmentResult{}, badRequest("Formato orario non valido (HH:MM)")
	}
	if sT >= eT {
		return AmendmentResult{}, badRequest("startTime deve essere prima di endTime")
	}
	// roomId opzionale: undefined, null e "" → null, altrimenti Number(roomId).
	var roomID any
	if in.RoomID != nil {
		if v := rawValue(in.RoomID); v != nil && v != "" {
			roomID = jsToNumber(v)
		}
	}
	bookingType := rawValue(in.BookingType)
	if !truthy(bookingType) {
		bookingType = "lezione"
	}
	purpose := rawValue(in.Purpose)
	if !truthy(purpose) {
		purpose = nil
	}
	ops := []any{NewObject("kind", KindAddNewDay, "payload", NewObject(
		"date", isoDate, "startTime", sT, "endTime", eT, "roomId", roomID,
		"bookingType", bookingType, "purpose", purpose,
	))}
	return s.amend(ctx, db, p.ID, userID, ops, rawValue(in.Notes), RequestKeyOf(in.RequestKey, true))
}

// ownApprovedSlot è loadOwnApprovedSlot: lo slot del docente in un piano
// approvato, non bloccato.
func (s *Service) ownApprovedSlot(ctx context.Context, q *tenantdb.Queries, slotID, userID int64) (*tenantdb.MonteOreSlot, *tenantdb.MonteOreProposal, error) {
	var slot *tenantdb.MonteOreSlot
	if id, ok := int32Of(slotID); ok {
		var err error
		if slot, err = optional(q.MoSlotByID(ctx, id)); err != nil {
			return nil, nil, err
		}
	}
	if slot == nil {
		return nil, nil, &Error{Status: 404, Message: "Slot non trovato"}
	}
	p, err := optional(q.MoProposalByID(ctx, slot.ProposalId))
	if err != nil {
		return nil, nil, err
	}
	if p == nil || int64(p.UserId) != userID {
		return nil, nil, &Error{Status: 403, Message: "Non autorizzato"}
	}
	if !IsAmendable(string(p.Status)) {
		return nil, nil, failCode("Spostamenti consentiti solo dopo approvazione", CodeInvalidState)
	}
	if slot.IsLocked {
		return nil, nil, failCode("Cella bloccata (festività/sospensione)", CodeSlotLocked)
	}
	return slot, p, nil
}

// slotAmendment è createAndApplyAmendment: una sola operazione sullo slot.
func (s *Service) slotAmendment(ctx context.Context, db DB, p *tenantdb.MonteOreProposal, slot *tenantdb.MonteOreSlot, kind string, payload *Object, in AmendmentInput) (AmendmentResult, error) {
	ops := []any{NewObject("kind", kind, "slotId", float64(slot.ID), "payload", payload)}
	return s.amend(ctx, db, p.ID, int64(p.UserId), ops, rawValue(in.Notes), RequestKeyOf(in.RequestKey, true))
}

// ChangeTimeInput è il corpo di POST /me/slots/:id/change-time.
type ChangeTimeInput struct {
	AmendmentInput
	StartTime, EndTime json.RawMessage
}

// ChangeTime è POST /me/slots/:id/change-time: nuovo orario di una sola
// occorrenza del piano approvato.
func (s *Service) ChangeTime(ctx context.Context, db DB, userID, slotID int64, in ChangeTimeInput) (AmendmentResult, error) {
	slot, p, err := s.ownApprovedSlot(ctx, tenantdb.New(db), slotID, userID)
	if err != nil {
		return AmendmentResult{}, err
	}
	// req.body?.startTime ? String(...).slice(0, 5) : null
	var sT, eT *string
	if v := rawValue(in.StartTime); truthy(v) {
		sT = ptr(jsSlice(jsString(v), 5))
	}
	if v := rawValue(in.EndTime); truthy(v) {
		eT = ptr(jsSlice(jsString(v), 5))
	}
	if (sT == nil || *sT == "") && (eT == nil || *eT == "") {
		return AmendmentResult{}, badRequest("Indicare almeno startTime o endTime")
	}
	finalStart, finalEnd := slot.StartTime, slot.EndTime
	if sT != nil {
		finalStart = *sT
	}
	if eT != nil {
		finalEnd = *eT
	}
	if !routeTimeRe.MatchString(finalStart) || !routeTimeRe.MatchString(finalEnd) {
		return AmendmentResult{}, badRequest("Formato orario non valido (HH:MM)")
	}
	if finalStart >= finalEnd {
		return AmendmentResult{}, badRequest("startTime deve essere prima di endTime")
	}
	return s.slotAmendment(ctx, db, p, slot, KindChangeTime, NewObject("startTime", finalStart, "endTime", finalEnd), in.AmendmentInput)
}

// ChangeRoomInput è il corpo di POST /me/slots/:id/change-room.
type ChangeRoomInput struct {
	AmendmentInput
	RoomID json.RawMessage
}

// ChangeRoom è POST /me/slots/:id/change-room: aula diversa per una sola
// occorrenza.
func (s *Service) ChangeRoom(ctx context.Context, db DB, userID, slotID int64, in ChangeRoomInput) (AmendmentResult, error) {
	q := tenantdb.New(db)
	slot, p, err := s.ownApprovedSlot(ctx, q, slotID, userID)
	if err != nil {
		return AmendmentResult{}, err
	}
	n := jsToNumber(rawValue(in.RoomID))
	if !isInteger(n) || n <= 0 {
		return AmendmentResult{}, badRequest("roomId obbligatorio (intero positivo)")
	}
	// Un id oltre INTEGER non trova nessuna aula (la 1.x risponde 500 per
	// l'errore del database).
	var found bool
	if n <= math.MaxInt32 {
		rooms, err := q.MoRoomsByIDs(ctx, []int32{int32(n)})
		if err != nil {
			return AmendmentResult{}, err
		}
		found = len(rooms) > 0
	}
	if !found {
		return AmendmentResult{}, failCode("Aula non trovata", "ROOM_NOT_FOUND")
	}
	return s.slotAmendment(ctx, db, p, slot, KindChangeRoom, NewObject("roomId", n), in.AmendmentInput)
}

// MoveToInput è il corpo di POST /me/slots/:id/move-to.
type MoveToInput struct {
	AmendmentInput
	TargetSlotID json.RawMessage
}

// MoveTo è POST /me/slots/:id/move-to: sposta una lezione attiva su una
// cella libera della stessa proposta (una sola variazione di budget).
func (s *Service) MoveTo(ctx context.Context, db DB, userID, slotID int64, in MoveToInput) (AmendmentResult, error) {
	q := tenantdb.New(db)
	source, p, err := s.ownApprovedSlot(ctx, q, slotID, userID)
	if err != nil {
		return AmendmentResult{}, err
	}
	if !source.IsActive {
		return AmendmentResult{}, failCode("Lo slot sorgente non è attivo", "SOURCE_NOT_ACTIVE")
	}
	n := jsToNumber(rawValue(in.TargetSlotID))
	if !isInteger(n) || n <= 0 {
		return AmendmentResult{}, badRequest("targetSlotId obbligatorio")
	}
	if n == float64(source.ID) {
		return AmendmentResult{}, badRequest("Source e target coincidono")
	}
	// Un id oltre INTEGER non trova nessuno slot (la 1.x: errore 500 del
	// database).
	var target *tenantdb.MonteOreSlot
	if n <= math.MaxInt32 {
		if target, err = optional(q.MoSlotByID(ctx, int32(n))); err != nil {
			return AmendmentResult{}, err
		}
	}
	if target == nil || target.ProposalId != p.ID {
		return AmendmentResult{}, failCode("Target non valido", "TARGET_NOT_FOUND")
	}
	if target.IsLocked {
		return AmendmentResult{}, failCode("Cella target bloccata (festività)", "TARGET_LOCKED")
	}
	if target.IsActive {
		return AmendmentResult{}, failCode("Cella target già attiva", "TARGET_ALREADY_ACTIVE")
	}
	payload := NewObject("targetSlotId", float64(target.ID), "sourceDate", day(source.Date), "targetDate", day(target.Date))
	return s.slotAmendment(ctx, db, p, source, KindMoveTo, payload, in.AmendmentInput)
}

// ToggleOutcome è l'esito di POST /me/slots/:id/toggle: la cella aggiornata
// (bozza, 200) o la variazione richiesta (piano approvato, 201).
type ToggleOutcome struct {
	Slot      *SlotJSON
	Amendment *AmendmentResult
}

// Toggle è ToggleSlot con la variazione marcata come creata o ripetuta.
func (s *Service) Toggle(ctx context.Context, db DB, userID, slotID int64, notes json.RawMessage, requestKey string) (ToggleOutcome, error) {
	existed := false
	if id, ok := int32Of(slotID); ok {
		q := tenantdb.New(db)
		slot, err := optional(q.MoSlotByID(ctx, id))
		if err != nil {
			return ToggleOutcome{}, err
		}
		if slot != nil {
			if existed, err = s.keyRegistered(ctx, q, slot.ProposalId, requestKey); err != nil {
				return ToggleOutcome{}, err
			}
		}
	}
	res, err := s.ToggleSlot(ctx, db, userID, slotID, notes, requestKey)
	if err != nil {
		return ToggleOutcome{}, err
	}
	out := ToggleOutcome{Slot: res.Slot}
	if res.Amendment != nil {
		out.Amendment = &AmendmentResult{Amendment: *res.Amendment, Created: !existed}
	}
	return out, nil
}

// ---------------------------------------------------------------------------
// POST /me/slots/select
// ---------------------------------------------------------------------------

// SlotSelection è il corpo di POST /me/slots/select.
type SlotSelection struct {
	DateFrom, DateTo, DayOfWeek, IsActive json.RawMessage
}

// SelectSlots è POST /me/slots/select: attiva o disattiva tutte le celle non
// bloccate di un periodo (eventualmente di un solo giorno della settimana)
// della bozza, poi ricalcola le ore.
func (s *Service) SelectSlots(ctx context.Context, db DB, userID int64, year string, in SlotSelection) error {
	p, err := s.findOwnEditableProposal(ctx, tenantdb.New(db), userID, year, false)
	if err != nil {
		return err
	}
	// /^\d{4}-\d{2}-\d{2}$/.test(x || ''): il test converte con String().
	dateText := func(raw json.RawMessage) string {
		v := rawValue(raw)
		if !truthy(v) {
			return ""
		}
		return jsString(v)
	}
	from, to := dateText(in.DateFrom), dateText(in.DateTo)
	isActive, isBool := rawValue(in.IsActive).(bool)
	if !isoDateRe.MatchString(from) || !isoDateRe.MatchString(to) || from > to || !isBool {
		return badRequest("Periodo o selezione non validi")
	}
	return s.transact(ctx, db, func(tx pgx.Tx) error {
		q := tenantdb.New(tx)
		if _, err := s.findOwnEditableProposal(ctx, q, userID, p.AcademicYear, true); err != nil {
			return err
		}
		var day *int32
		if v := rawValue(in.DayOfWeek); v != nil {
			if !isInteger(v) || v.(float64) < 1 || v.(float64) > 6 {
				return fail("Giorno non valido")
			}
			day = ptr(int32(v.(float64)))
		}
		if err := q.MoSelectSlots(ctx, tenantdb.MoSelectSlotsParams{
			IsActive: isActive, Now: s.now(), ProposalID: p.ID, DateFrom: from, DateTo: to, DayOfWeek: day,
		}); err != nil {
			return err
		}
		_, err := s.recomputeTotals(ctx, q, p.ID)
		return err
	})
}

// ---------------------------------------------------------------------------
// GET /me/amendments
// ---------------------------------------------------------------------------

// MyAmendments è GET /me/amendments: le variazioni della proposta dell'anno,
// più recenti prima, con lo stato della mail di decisione, e il budget
// annuale ({ used, maximum, remaining }). Senza proposta: { amendments: [] }.
func (s *Service) MyAmendments(ctx context.Context, db tenantdb.DBTX, userID int64, year string) (*Object, error) {
	q := tenantdb.New(db)
	p, err := s.ownProposal(ctx, q, userID, year)
	if err != nil {
		return nil, err
	}
	if p == nil {
		return NewObject("amendments", []any{}), nil
	}
	rows, err := q.MoAmendmentsOfProposal(ctx, p.ID)
	if err != nil {
		return nil, err
	}
	list := []any{}
	if len(rows) > 0 {
		keys := make([]string, len(rows))
		for i, a := range rows {
			keys[i] = fmt.Sprintf("monte-ore:%d:decision", a.ID)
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
		for i, a := range rows {
			o, ok := jsonValue(NewAmendmentJSON(a)).(*Object)
			if !ok {
				return nil, fmt.Errorf("monteore: variazione %d non serializzabile", a.ID)
			}
			var st any
			if v, ok := status[keys[i]]; ok && v != "" {
				st = v
			}
			o.Set("emailStatus", st)
			list = append(list, o)
		}
	}
	settings, err := s.settingsByYear(ctx, q, year)
	if err != nil {
		return nil, err
	}
	maximum := int32(3)
	if settings != nil {
		maximum = settings.MaxAmendmentsPerYear
	}
	used := p.RequestCount
	return NewObject("amendments", list, "budget", NewObject(
		"used", float64(used), "maximum", float64(maximum), "remaining", float64(max(0, maximum-used)),
	)), nil
}
