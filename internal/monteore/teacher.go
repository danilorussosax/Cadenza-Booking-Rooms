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

// Operazioni del docente (routes/monteOre/teacherProposals.js e
// teacherCalendar.js della 1.x). L'autenticazione e i ruoli (docente o
// admin) restano alle rotte; qui userID è l'utente autenticato.

// ---------------------------------------------------------------------------
// Anno di riferimento
// ---------------------------------------------------------------------------

// TeacherYear è resolveTeacherYear: l'anno esplicito della richiesta
// (body.academicYear, body.year, query.academicYear, query.year: lo sceglie
// la rotta) o, se vuoto, l'anno bersaglio del docente: attivato dall'admin,
// altrimenti il prossimo se la sua finestra è aperta, altrimenti il
// corrente.
func (s *Service) TeacherYear(ctx context.Context, db tenantdb.DBTX, explicit string) (string, error) {
	if y := jsTrim(explicit); y != "" {
		return y, nil
	}
	q := tenantdb.New(db)
	it := s.Time(ctx)
	now := it.now()
	active, err := optional(q.MoActiveSettings(ctx))
	if err != nil {
		return "", err
	}
	next, err := s.settingsByYear(ctx, q, it.NextAcademicYear(now))
	if err != nil {
		return "", err
	}
	var act *Settings
	if active != nil {
		act = newSettings(*active)
	}
	return it.ResolveTargetAcademicYear(now, next, act), nil
}

// AdminYear è resolveAdminYear: l'anno esplicito o quello del calendario.
func (s *Service) AdminYear(ctx context.Context, explicit string) string {
	if y := jsTrim(explicit); y != "" {
		return y
	}
	it := s.Time(ctx)
	return it.CurrentAcademicYear(it.now())
}

// YearContext è getAcademicYearContext: stato dell'anno e possibilità di
// inviare ora per l'utente (finestra globale o deroga individuale).
func (s *Service) YearContext(ctx context.Context, db tenantdb.DBTX, year string, userID int64) (YearContext, error) {
	q := tenantdb.New(db)
	settings, err := s.settingsByYear(ctx, q, year)
	if err != nil {
		return YearContext{}, err
	}
	grant := ""
	if id, ok := int32Of(userID); ok {
		u, err := optional(q.MoUserByID(ctx, id))
		if err != nil {
			return YearContext{}, err
		}
		if u != nil && u.MonteOreSubmissionAllowedUntil != nil {
			grant = day(*u.MonteOreSubmissionAllowedUntil)
		}
	}
	it := s.Time(ctx)
	return it.BuildYearContext(year, settings, grant, it.now()), nil
}

// ---------------------------------------------------------------------------
// Soglia (GET /me/threshold)
// ---------------------------------------------------------------------------

// ThresholdView è la risposta di GET /me/threshold.
type ThresholdView struct {
	AcademicYear     string
	Rule             Rule
	DailyConstraints struct {
		MaxHoursPerDay       *float64 `json:"maxHoursPerDay"`
		DailyBreakAfterHours *float64 `json:"dailyBreakAfterHours"`
		DailyBreakMinutes    *int32   `json:"dailyBreakMinutes"`
	}
}

// MarshalJSON: { academicYear, ...rule, dailyConstraints }.
func (v ThresholdView) MarshalJSON() ([]byte, error) {
	o := NewObject("academicYear", v.AcademicYear)
	if r, ok := jsonValue(v.Rule).(*Object); ok {
		for _, k := range r.Keys() {
			x, _ := r.Get(k)
			o.Set(k, x)
		}
	}
	o.Set("dailyConstraints", jsonValue(v.DailyConstraints))
	return o.MarshalJSON()
}

// Threshold è GET /me/threshold: soglia del docente e vincoli giornalieri
// dell'anno.
func (s *Service) Threshold(ctx context.Context, db tenantdb.DBTX, userID int64, year string) (ThresholdView, error) {
	q := tenantdb.New(db)
	r, err := resolveThreshold(ctx, q, userID, year)
	if err != nil {
		return ThresholdView{}, err
	}
	v := ThresholdView{AcademicYear: year, Rule: r}
	st, err := s.settingsByYear(ctx, q, year)
	if err != nil {
		return ThresholdView{}, err
	}
	if st != nil {
		v.DailyConstraints.MaxHoursPerDay = st.MaxHoursPerDay
		v.DailyConstraints.DailyBreakAfterHours = st.DailyBreakAfterHours
		v.DailyConstraints.DailyBreakMinutes = st.DailyBreakMinutes
	}
	return v, nil
}

// ---------------------------------------------------------------------------
// Proposta corrente (GET /me)
// ---------------------------------------------------------------------------

// CurrentProposal è GET /me: la proposta del docente per l'anno, creata in
// bozza se manca, con i pattern (aula e sede) e il workflow calcolato.
func (s *Service) CurrentProposal(ctx context.Context, db DB, userID int64, year string) (*ProposalView, error) {
	v, err := s.currentProposal(ctx, db, userID, year)
	return v, mapDBError(err)
}

func (s *Service) currentProposal(ctx context.Context, db DB, userID int64, year string) (*ProposalView, error) {
	q := tenantdb.New(db)
	settings, err := s.settingsByYear(ctx, q, year)
	if err != nil {
		return nil, err
	}
	if settings != nil && settings.Status != YearPublished {
		return nil, newError(409, CodeAcademicYearNotPublished, "Anno non pubblicato per la compilazione")
	}
	var from, to string
	if settings != nil {
		from, to = settings.LessonsStartDate, settings.LessonsEndDate
	} else {
		d, err := DefaultSettingsFor(year)
		if err != nil {
			return nil, err
		}
		from, to = d.LessonsStartDate, d.LessonsEndDate
	}
	uid, ok := int32Of(userID)
	if !ok {
		return nil, fmt.Errorf("monteore: utente %d non valido", userID)
	}
	key := tenantdb.MoProposalByUserYearParams{UserID: uid, AcademicYear: year}
	p, err := optional(q.MoProposalByUserYear(ctx, key))
	if err != nil {
		return nil, err
	}
	if p == nil {
		vf, _ := parseDay(from)
		vt, _ := parseDay(to)
		p, err = optional(q.MoInsertDraftProposal(ctx, tenantdb.MoInsertDraftProposalParams{
			UserID: uid, AcademicYear: year, ValidFrom: vf, ValidTo: vt, Now: s.now(),
		}))
		if err != nil {
			return nil, err
		}
		if p == nil { // creata nel frattempo da un'altra richiesta
			if p, err = optional(q.MoProposalByUserYear(ctx, key)); err != nil || p == nil {
				return nil, fmt.Errorf("monteore: proposta concorrente non trovata: %w", err)
			}
		}
	}
	view, err := s.proposalView(ctx, q, *p, viewOpts{})
	if err != nil {
		return nil, err
	}
	plan, err := s.loadPlan(ctx, q, int64(p.ID), false)
	if err != nil {
		return nil, err
	}
	yc, err := s.YearContext(ctx, db, year, userID)
	if err != nil {
		return nil, err
	}
	w, err := describePlan(plan, yc.CanSubmit, s.thresholdFor(ctx, q, plan))
	if err != nil {
		return nil, err
	}
	view.Workflow = &w
	return view, nil
}

type viewOpts struct {
	user, slots, approver bool
}

// proposalView costruisce serializeProposal con gli include richiesti.
func (s *Service) proposalView(ctx context.Context, q *tenantdb.Queries, p tenantdb.MonteOreProposal, o viewOpts) (*ProposalView, error) {
	views, err := s.proposalViews(ctx, q, []tenantdb.MonteOreProposal{p}, o)
	if err != nil {
		return nil, err
	}
	return views[0], nil
}

func (s *Service) proposalViews(ctx context.Context, q *tenantdb.Queries, ps []tenantdb.MonteOreProposal, o viewOpts) ([]*ProposalView, error) {
	ids := make([]int32, len(ps))
	userIDs := []int32{}
	for i, p := range ps {
		ids[i] = p.ID
		userIDs = append(userIDs, p.UserId)
		if p.ApproverId != nil {
			userIDs = append(userIDs, *p.ApproverId)
		}
	}
	var schedules []tenantdb.MonteOreSchedule
	if len(ps) == 1 {
		// Dettaglio (GET /me, GET /:id): la 1.x ordina per giorno e ora
		// d'inizio le righe che legge con l'indice ("proposalId",
		// "dayOfWeek"); a parità resta l'ordine dell'indice. Stessa query
		// della 1.x e ordinamento stabile qui.
		rows, err := q.MoSchedules(ctx, ps[0].ID)
		if err != nil {
			return nil, err
		}
		sort.SliceStable(rows, func(i, j int) bool {
			if rows[i].DayOfWeek != rows[j].DayOfWeek {
				return rows[i].DayOfWeek < rows[j].DayOfWeek
			}
			return rows[i].StartTime < rows[j].StartTime
		})
		schedules = rows
	} else {
		// Lista: la 1.x non ordina i pattern dell'include; qui per giorno,
		// ora d'inizio e posizione fisica.
		var err error
		if schedules, err = q.MoSchedulesSorted(ctx, ids); err != nil {
			return nil, err
		}
	}
	var roomIDs []int32
	for _, sc := range schedules {
		if sc.RoomId != nil {
			roomIDs = append(roomIDs, *sc.RoomId)
		}
	}
	rooms := map[int32]tenantdb.Room{}
	buildings := map[int32]*BuildingJSON{}
	if len(roomIDs) > 0 {
		rs, err := q.MoRoomsByIDs(ctx, roomIDs)
		if err != nil {
			return nil, err
		}
		var bids []int32
		for _, r := range rs {
			rooms[r.ID] = r
			bids = append(bids, r.BuildingId)
		}
		bs, err := q.MoBuildingsByIDs(ctx, bids)
		if err != nil {
			return nil, err
		}
		for _, b := range bs {
			buildings[b.ID] = newBuildingJSON(b)
		}
	}
	users := map[int32]tenantdb.User{}
	if o.user || o.approver {
		us, err := q.MoUsersByIDs(ctx, userIDs)
		if err != nil {
			return nil, err
		}
		for _, u := range us {
			users[u.ID] = u
		}
	}
	byProposal := map[int32][]ScheduleJSON{}
	for _, sc := range schedules {
		js := NewScheduleJSON(sc)
		var room *RoomJSON
		if sc.RoomId != nil {
			if r, ok := rooms[*sc.RoomId]; ok {
				room = newRoomJSON(r, buildings[r.BuildingId])
			}
		}
		js.Room = &room
		byProposal[sc.ProposalId] = append(byProposal[sc.ProposalId], js)
	}
	out := make([]*ProposalView, len(ps))
	for i, p := range ps {
		v := &ProposalView{ProposalJSON: NewProposalJSON(p), Schedules: byProposal[p.ID]}
		if v.Schedules == nil {
			v.Schedules = []ScheduleJSON{}
		}
		if o.user {
			v.userSet = true
			if u, ok := users[p.UserId]; ok {
				v.User = newProposalUser(u)
			}
		}
		if o.approver {
			v.approverSet = true
			if p.ApproverId != nil {
				if u, ok := users[*p.ApproverId]; ok {
					v.Approver = &ApproverJSON{ID: u.ID, FirstName: u.FirstName, LastName: u.LastName}
				}
			}
		}
		if o.slots {
			rows, err := q.MoSlots(ctx, p.ID)
			if err != nil {
				return nil, err
			}
			slots := make([]SlotJSON, len(rows))
			for j, r := range rows {
				slots[j] = NewSlotJSON(r)
			}
			v.Slots = &slots
		}
		out[i] = v
	}
	return out, nil
}

// ---------------------------------------------------------------------------
// Proposta modificabile dal docente
// ---------------------------------------------------------------------------

// findOwnEditableProposal è findOwnEditableProposal: anno pubblicato,
// proposta esistente (bloccata se in transazione) e in bozza o respinta.
func (s *Service) findOwnEditableProposal(ctx context.Context, q *tenantdb.Queries, userID int64, year string, lock bool) (*tenantdb.MonteOreProposal, error) {
	settings, err := s.settingsByYear(ctx, q, year)
	if err != nil {
		return nil, err
	}
	if settings != nil && settings.Status != YearPublished {
		return nil, newError(409, CodeAcademicYearNotPublished, "Anno non pubblicato per la compilazione")
	}
	var p *tenantdb.MonteOreProposal
	if uid, ok := int32Of(userID); ok {
		key := tenantdb.MoProposalByUserYearParams{UserID: uid, AcademicYear: year}
		if lock {
			p, err = optional(q.MoProposalByUserYearForUpdate(ctx, tenantdb.MoProposalByUserYearForUpdateParams(key)))
		} else {
			p, err = optional(q.MoProposalByUserYear(ctx, key))
		}
		if err != nil {
			return nil, err
		}
	}
	if p == nil {
		return nil, newError(404, CodeNotFound, "Nessuna proposta per l'anno corrente")
	}
	if !IsTeacherEditable(string(p.Status)) {
		return nil, failCode("Proposta non modificabile (stato: "+string(p.Status)+")", CodeInvalidState)
	}
	return p, nil
}

// reopenIfRejected: rejected → draft quando il docente rimette mano al piano.
func (s *Service) reopenIfRejected(ctx context.Context, q *tenantdb.Queries, p *tenantdb.MonteOreProposal) error {
	if p.Status != tenantdb.EnumMonteOreProposalsStatusRejected {
		return nil
	}
	p.Status = tenantdb.EnumMonteOreProposalsStatusDraft
	p.RejectedAt, p.RejectionReason = nil, nil
	return s.saveProposal(ctx, q, p)
}

// ProposalUpdate è il corpo di PUT /me: nil = campo assente.
type ProposalUpdate struct {
	Notes     json.RawMessage
	ValidFrom json.RawMessage
	ValidTo   json.RawMessage
}

// UpdateProposal è PUT /me: note e periodo di validità della bozza.
// Differenza voluta: le date devono essere "YYYY-MM-DD" valide (la 1.x
// accetta anche le forme che dayjs e PostgreSQL tollerano, come
// "2027-1-5", e risponde 500 a "2027-02-30").
func (s *Service) UpdateProposal(ctx context.Context, db DB, userID int64, year string, in ProposalUpdate) (ProposalJSON, error) {
	var out ProposalJSON
	err := s.transact(ctx, db, func(tx pgx.Tx) error {
		q := tenantdb.New(tx)
		p, err := s.findOwnEditableProposal(ctx, q, userID, year, true)
		if err != nil {
			return err
		}
		var notesValue any
		if in.Notes != nil {
			v, err := ParseJS(in.Notes)
			notesValue = v
			if err != nil {
				return fail("Note non valide")
			}
			switch t := v.(type) {
			case nil:
				p.Notes = nil
			case string, float64, bool:
				s := jsString(t)
				p.Notes = &s
			default:
				return fail("Note non valide")
			}
		}
		from, to := day(p.ValidFrom), day(p.ValidTo)
		if v := rawValue(in.ValidFrom); truthy(v) {
			from = jsString(v)
		}
		if v := rawValue(in.ValidTo); truthy(v) {
			to = jsString(v)
		}
		ft, okF := parseDay(from)
		tt, okT := parseDay(to)
		if from > to || !okF || !okT || !isoDateRe.MatchString(from) || !isoDateRe.MatchString(to) {
			return fail("Periodo non valido")
		}
		p.ValidFrom, p.ValidTo = ft, tt
		if err := s.saveProposal(ctx, q, p); err != nil {
			return err
		}
		if err := s.reopenIfRejected(ctx, q, p); err != nil {
			return err
		}
		out = NewProposalJSON(*p)
		if in.Notes != nil {
			out.Notes = notesValue
		}
		return nil
	})
	return out, err
}

// rawValue decodifica un campo del corpo (nil se assente o non valido).
func rawValue(raw json.RawMessage) any {
	if raw == nil {
		return nil
	}
	v, err := ParseJS(raw)
	if err != nil {
		return nil
	}
	return v
}

// ---------------------------------------------------------------------------
// Pattern settimanale (schedules)
// ---------------------------------------------------------------------------

// ScheduleInput è il corpo di creazione o modifica di un pattern: nil =
// campo assente. Le conversioni sono quelle di sanitizeSchedule.
type ScheduleInput struct {
	RoomID       json.RawMessage
	DayOfWeek    json.RawMessage
	StartTime    json.RawMessage
	EndTime      json.RawMessage
	BookingType  json.RawMessage
	Purpose      json.RawMessage
	Notes        json.RawMessage
	ExcludeDates json.RawMessage
}

var scheduleTypes = map[string]bool{"studio_individuale": true, "lezione": true, "prova": true, "concerto": true, "altro": true}

// applySchedule applica sanitizeSchedule(body) alla riga e restituisce
// quali campi il corpo contiene.
func applySchedule(row *tenantdb.MonteOreSchedule, in ScheduleInput) (hasDay bool, err error) {
	if in.RoomID != nil {
		v := rawValue(in.RoomID)
		if v == nil {
			row.RoomId = nil
		} else {
			n := jsToNumber(v)
			if n != math.Trunc(n) || math.IsNaN(n) || math.Abs(n) > math.MaxInt32 {
				return false, fmt.Errorf("monteore: aula non intera %v", v)
			}
			row.RoomId = ptr(int32(n))
		}
	}
	if in.DayOfWeek != nil {
		hasDay = true
		n := jsToNumber(rawValue(in.DayOfWeek))
		if math.IsNaN(n) {
			// I validatori min/max di Sequelize lasciano passare NaN, che
			// PostgreSQL rifiuta: errore 500 nella 1.x.
			return false, fmt.Errorf("monteore: giorno della settimana non numerico")
		}
		var details []FieldError
		if n < 0 {
			details = append(details, FieldError{Field: "dayOfWeek", Message: "Validation min on dayOfWeek failed"})
		}
		if n > 6 {
			details = append(details, FieldError{Field: "dayOfWeek", Message: "Validation max on dayOfWeek failed"})
		}
		if len(details) > 0 {
			return false, validationError(details...)
		}
		if n != math.Trunc(n) {
			return false, fmt.Errorf("monteore: giorno non intero %v", n)
		}
		row.DayOfWeek = int32(n)
	}
	if in.StartTime != nil {
		row.StartTime = jsSlice(jsString(rawValue(in.StartTime)), 5)
	}
	if in.EndTime != nil {
		row.EndTime = jsSlice(jsString(rawValue(in.EndTime)), 5)
	}
	if in.BookingType != nil {
		bt := jsString(rawValue(in.BookingType))
		if bt != "" && !scheduleTypes[bt] {
			return false, fmt.Errorf("monteore: tipo di prenotazione non valido %q", bt)
		}
		row.BookingType = tenantdb.EnumMonteOreSchedulesBookingType(bt)
	}
	if in.Purpose != nil {
		if v := rawValue(in.Purpose); truthy(v) {
			p := jsSlice(jsString(v), 255)
			row.Purpose = &p
		} else {
			row.Purpose = nil
		}
	}
	if in.Notes != nil {
		v := rawValue(in.Notes)
		if !truthy(v) {
			row.Notes = nil
		} else {
			n := jsString(v)
			row.Notes = &n
		}
	}
	if in.ExcludeDates != nil {
		out := []any{}
		if arr, ok := rawValue(in.ExcludeDates).([]any); ok {
			for _, d := range arr {
				out = append(out, jsSlice(jsString(d), 10))
			}
		}
		row.ExcludeDates = []byte(StringifyJS(out))
	}
	return hasDay, nil
}

// CreateSchedule è POST /me/schedules: nuovo pattern nella bozza.
func (s *Service) CreateSchedule(ctx context.Context, db DB, userID int64, year string, in ScheduleInput) (ScheduleJSON, error) {
	var out ScheduleJSON
	err := s.transact(ctx, db, func(tx pgx.Tx) error {
		q := tenantdb.New(tx)
		p, err := s.findOwnEditableProposal(ctx, q, userID, year, true)
		if err != nil {
			return err
		}
		sc, err := s.insertSchedule(ctx, q, p.ID, in)
		if err != nil {
			return err
		}
		if err := s.reopenIfRejected(ctx, q, p); err != nil {
			return err
		}
		out = NewScheduleJSON(sc)
		return nil
	})
	return out, err
}

func (s *Service) insertSchedule(ctx context.Context, q *tenantdb.Queries, proposalID int32, in ScheduleInput) (tenantdb.MonteOreSchedule, error) {
	row := tenantdb.MonteOreSchedule{ExcludeDates: []byte("[]")}
	hasDay, err := applySchedule(&row, in)
	if err != nil {
		return row, err
	}
	if row.BookingType == "" {
		row.BookingType = tenantdb.EnumMonteOreSchedulesBookingTypeLezione
	}
	if !hasDay || row.StartTime == "" || row.EndTime == "" {
		return row, fail("dayOfWeek, startTime, endTime sono obbligatori")
	}
	return q.MoInsertSchedule(ctx, tenantdb.MoInsertScheduleParams{
		ProposalID: proposalID, RoomID: row.RoomId, DayOfWeek: row.DayOfWeek, StartTime: row.StartTime,
		EndTime: row.EndTime, BookingType: row.BookingType, Purpose: row.Purpose, Notes: row.Notes,
		ExcludeDates: row.ExcludeDates, Now: s.now(),
	})
}

// UpdateSchedule è PATCH /me/schedules/:id.
func (s *Service) UpdateSchedule(ctx context.Context, db DB, userID int64, year string, scheduleID int64, in ScheduleInput) (ScheduleJSON, error) {
	var out ScheduleJSON
	err := s.transact(ctx, db, func(tx pgx.Tx) error {
		q := tenantdb.New(tx)
		p, err := s.findOwnEditableProposal(ctx, q, userID, year, true)
		if err != nil {
			return err
		}
		sc, err := s.scheduleOf(ctx, q, p.ID, scheduleID)
		if err != nil {
			return err
		}
		if _, err := applySchedule(sc, in); err != nil {
			return err
		}
		saved, err := s.saveSchedule(ctx, q, *sc)
		if err != nil {
			return err
		}
		out = NewScheduleJSON(saved)
		return nil
	})
	return out, err
}

func (s *Service) scheduleOf(ctx context.Context, q *tenantdb.Queries, proposalID int32, scheduleID int64) (*tenantdb.MonteOreSchedule, error) {
	var sc *tenantdb.MonteOreSchedule
	if id, ok := int32Of(scheduleID); ok {
		var err error
		if sc, err = optional(q.MoScheduleOfProposal(ctx, tenantdb.MoScheduleOfProposalParams{ID: id, ProposalID: proposalID})); err != nil {
			return nil, err
		}
	}
	if sc == nil {
		return nil, newError(404, CodeNotFound, "Riga non trovata")
	}
	return sc, nil
}

func (s *Service) saveSchedule(ctx context.Context, q *tenantdb.Queries, sc tenantdb.MonteOreSchedule) (tenantdb.MonteOreSchedule, error) {
	return q.MoSaveSchedule(ctx, tenantdb.MoSaveScheduleParams{
		RoomID: sc.RoomId, DayOfWeek: sc.DayOfWeek, StartTime: sc.StartTime, EndTime: sc.EndTime,
		BookingType: sc.BookingType, Purpose: sc.Purpose, Notes: sc.Notes, ExcludeDates: sc.ExcludeDates,
		GeneratedBookingIds: sc.GeneratedBookingIds, Now: s.now(), ID: sc.ID,
	})
}

// DeleteSchedule è DELETE /me/schedules/:id: senza conferma rifiuta un
// pattern con date selezionate (ACTIVE_SCHEDULE).
func (s *Service) DeleteSchedule(ctx context.Context, db DB, userID int64, year string, scheduleID int64, confirmRemoval bool) error {
	return s.transact(ctx, db, func(tx pgx.Tx) error {
		q := tenantdb.New(tx)
		p, err := s.findOwnEditableProposal(ctx, q, userID, year, true)
		if err != nil {
			return err
		}
		sc, err := s.scheduleOf(ctx, q, p.ID, scheduleID)
		if err != nil {
			return err
		}
		active, err := q.MoCountActiveSlotsOfSchedule(ctx, &sc.ID)
		if err != nil {
			return err
		}
		if active > 0 && !confirmRemoval {
			return failCode(fmt.Sprintf("La fascia contiene %d date selezionate. Deselezionale prima di eliminare la fascia.", active), CodeActiveSchedule)
		}
		if err := q.MoDeleteSchedule(ctx, sc.ID); err != nil {
			return err
		}
		_, err = s.recomputeTotals(ctx, q, p.ID)
		return err
	})
}

// ---------------------------------------------------------------------------
// Griglia (slot)
// ---------------------------------------------------------------------------

// RegenerateResult è l'esito di regenerateSlotsFromPattern.
type RegenerateResult struct {
	Created              int
	Locked               int
	Total                int
	RequiresConfirmation bool
	RemovedActive        []RemovedSlot
}

// RemovedSlot è una data selezionata che la rigenerazione eliminerebbe.
type RemovedSlot struct {
	Date      string `json:"date"`
	StartTime string `json:"startTime"`
	EndTime   string `json:"endTime"`
}

// MarshalJSON: { created, locked, total } o, se serve conferma,
// { created: 0, locked: 0, total, requiresConfirmation, removedActive }.
func (r RegenerateResult) MarshalJSON() ([]byte, error) {
	if r.RequiresConfirmation {
		return json.Marshal(struct {
			Created              int           `json:"created"`
			Locked               int           `json:"locked"`
			Total                int           `json:"total"`
			RequiresConfirmation bool          `json:"requiresConfirmation"`
			RemovedActive        []RemovedSlot `json:"removedActive"`
		}{0, 0, r.Total, true, r.RemovedActive})
	}
	return json.Marshal(struct {
		Created int `json:"created"`
		Locked  int `json:"locked"`
		Total   int `json:"total"`
	}{r.Created, r.Locked, r.Total})
}

// ErrSettingsMissing è l'eccezione (500 nella 1.x) della rigenerazione di
// un anno senza impostazioni.
type ErrSettingsMissing struct{ AcademicYear string }

func (e ErrSettingsMissing) Error() string {
	return "Settings monte ore mancanti per AA " + e.AcademicYear
}

// regenerateSlots è regenerateSlotsFromPattern: espande i pattern nelle
// settimane del calendario, conserva id e selezioni delle occorrenze ancora
// valide (le nuove sono inattive) e chiede conferma prima di eliminare date
// selezionate.
func (s *Service) regenerateSlots(ctx context.Context, q *tenantdb.Queries, proposalID int32, confirmRemoval bool) (RegenerateResult, error) {
	p, err := optional(q.MoProposalByID(ctx, proposalID))
	if err != nil {
		return RegenerateResult{}, err
	}
	if p == nil {
		return RegenerateResult{}, fmt.Errorf("Proposta non trovata")
	}
	schedules, err := q.MoSchedules(ctx, proposalID)
	if err != nil {
		return RegenerateResult{}, err
	}
	settings, err := s.settingsByYear(ctx, q, p.AcademicYear)
	if err != nil {
		return RegenerateResult{}, err
	}
	if settings == nil {
		return RegenerateResult{}, ErrSettingsMissing{p.AcademicYear}
	}
	rows, err := q.MoSuspensionsByYearInstitute(ctx, tenantdb.MoSuspensionsByYearInstituteParams{
		AcademicYear: p.AcademicYear, InstituteID: settings.InstituteID,
	})
	if err != nil {
		return RegenerateResult{}, err
	}
	var susp []Suspension
	for _, r := range rows {
		susp = append(susp, newSuspension(r))
	}
	weeks, err := ComputeWeeks(settings, susp)
	if err != nil {
		return RegenerateResult{}, err
	}
	previous, err := q.MoSlots(ctx, proposalID)
	if err != nil {
		return RegenerateResult{}, err
	}
	slotKey := func(sched *int32, date string) string {
		if sched == nil {
			return "null:" + date
		}
		return fmt.Sprintf("%d:%s", *sched, date)
	}
	existing := map[string]*tenantdb.MonteOreSlot{}
	for i := range previous {
		existing[slotKey(previous[i].ScheduleId, day(previous[i].Date))] = &previous[i]
	}
	type payload struct {
		old    *tenantdb.MonteOreSlot
		values tenantdb.MonteOreSlot
	}
	desired := map[string]bool{}
	var payloads []payload
	res := RegenerateResult{}
	validFrom, validTo := day(p.ValidFrom), day(p.ValidTo)
	for _, sc := range schedules {
		for _, w := range weeks {
			var d *WeekDay
			for i := range w.Days {
				if w.Days[i].DayOfWeek == int(sc.DayOfWeek) {
					d = &w.Days[i]
					break
				}
			}
			if d == nil || d.Date < validFrom || d.Date > validTo {
				continue
			}
			k := slotKey(&sc.ID, d.Date)
			desired[k] = true
			old := existing[k]
			date, _ := parseDay(d.Date)
			v := tenantdb.MonteOreSlot{
				ProposalId: proposalID, ScheduleId: ptr(sc.ID), Date: date, DayOfWeek: int32(d.DayOfWeek),
				StartTime: sc.StartTime, EndTime: sc.EndTime, IsLocked: d.IsLocked, LockReason: d.LockReason,
				IsActive: !d.IsLocked && old != nil && old.IsActive, OriginalActive: old != nil && old.OriginalActive,
			}
			payloads = append(payloads, payload{old, v})
			if d.IsLocked {
				res.Locked++
			} else {
				res.Created++
			}
		}
	}
	var removed []int32
	var lost []RemovedSlot
	for _, sl := range previous {
		if !desired[slotKey(sl.ScheduleId, day(sl.Date))] {
			removed = append(removed, sl.ID)
			if sl.IsActive {
				lost = append(lost, RemovedSlot{Date: day(sl.Date), StartTime: sl.StartTime, EndTime: sl.EndTime})
			}
		}
	}
	if len(lost) > 0 && !confirmRemoval {
		return RegenerateResult{Total: len(previous), RequiresConfirmation: true, RemovedActive: lost}, nil
	}
	for _, pl := range payloads {
		v := pl.values
		if pl.old != nil {
			o := pl.old
			if eqPtr(o.ScheduleId, v.ScheduleId) && o.Date.Equal(v.Date) && o.DayOfWeek == v.DayOfWeek &&
				o.StartTime == v.StartTime && o.EndTime == v.EndTime && o.IsLocked == v.IsLocked &&
				eqPtr(o.LockReason, v.LockReason) && o.IsActive == v.IsActive && o.OriginalActive == v.OriginalActive {
				continue // Sequelize non scrive un'istanza senza modifiche
			}
			if err := q.MoSaveSlot(ctx, tenantdb.MoSaveSlotParams{
				ScheduleID: v.ScheduleId, Date: v.Date, DayOfWeek: v.DayOfWeek, StartTime: v.StartTime,
				EndTime: v.EndTime, IsActive: v.IsActive, IsLocked: v.IsLocked, LockReason: v.LockReason,
				OriginalActive: v.OriginalActive, BookingID: o.BookingId, RoomID: o.RoomId,
				BookingType: o.BookingType, Purpose: o.Purpose, Now: s.now(), ID: o.ID,
			}); err != nil {
				return RegenerateResult{}, err
			}
			continue
		}
		if _, err := q.MoInsertSlot(ctx, tenantdb.MoInsertSlotParams{
			ProposalID: proposalID, ScheduleID: v.ScheduleId, Date: v.Date, DayOfWeek: v.DayOfWeek,
			StartTime: v.StartTime, EndTime: v.EndTime, IsActive: v.IsActive, IsLocked: v.IsLocked,
			LockReason: v.LockReason, OriginalActive: v.OriginalActive, Now: s.now(),
		}); err != nil {
			return RegenerateResult{}, err
		}
	}
	if len(removed) > 0 {
		if err := q.MoDeleteSlots(ctx, removed); err != nil {
			return RegenerateResult{}, err
		}
	}
	if _, err := s.recomputeTotals(ctx, q, proposalID); err != nil {
		return RegenerateResult{}, err
	}
	res.Total = res.Created + res.Locked
	return res, nil
}

func eqPtr[T comparable](a, b *T) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// RegenerateSlots è POST /me/regenerate-slots.
func (s *Service) RegenerateSlots(ctx context.Context, db DB, userID int64, year string, confirmRemoval bool) (RegenerateResult, error) {
	q := tenantdb.New(db)
	p, err := s.findOwnEditableProposal(ctx, q, userID, year, false)
	if err != nil {
		return RegenerateResult{}, err
	}
	var out RegenerateResult
	err = s.transact(ctx, db, func(tx pgx.Tx) error {
		tq := tenantdb.New(tx)
		if _, err := s.findOwnEditableProposal(ctx, tq, userID, p.AcademicYear, true); err != nil {
			return err
		}
		out, err = s.regenerateSlots(ctx, tq, p.ID, confirmRemoval)
		return err
	})
	return out, err
}

// MySlots è GET /me/slots: gli slot della proposta dell'anno, per data e ora.
func (s *Service) MySlots(ctx context.Context, db tenantdb.DBTX, userID int64, year string) ([]SlotJSON, error) {
	q := tenantdb.New(db)
	out := []SlotJSON{}
	uid, ok := int32Of(userID)
	if !ok {
		return out, nil
	}
	p, err := optional(q.MoProposalByUserYear(ctx, tenantdb.MoProposalByUserYearParams{UserID: uid, AcademicYear: year}))
	if err != nil || p == nil {
		return out, err
	}
	rows, err := q.MoSlotsSorted(ctx, p.ID)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		out = append(out, NewSlotJSON(r))
	}
	return out, nil
}

// CalendarView è la risposta di GET /me/calendar.
type CalendarView struct {
	Settings *Settings `json:"settings"`
	Weeks    []Week    `json:"weeks"`
}

// Calendar è GET /me/calendar: impostazioni e settimane dell'anno.
// 404 SETTINGS_NOT_FOUND senza impostazioni.
func (s *Service) Calendar(ctx context.Context, db tenantdb.DBTX, year string) (CalendarView, error) {
	q := tenantdb.New(db)
	st, err := s.settingsByYear(ctx, q, year)
	if err != nil {
		return CalendarView{}, err
	}
	if st == nil {
		return CalendarView{}, newError(404, CodeSettingsNotFound, "Configurazione monte ore non disponibile per questo AA")
	}
	rows, err := q.MoSuspensionsByYearInstitute(ctx, tenantdb.MoSuspensionsByYearInstituteParams{AcademicYear: year, InstituteID: st.InstituteID})
	if err != nil {
		return CalendarView{}, err
	}
	var susp []Suspension
	for _, r := range rows {
		susp = append(susp, newSuspension(r))
	}
	weeks, err := ComputeWeeks(st, susp)
	if err != nil {
		return CalendarView{}, newError(400, CodeSettingsIncomplete, err.Error())
	}
	return CalendarView{Settings: st, Weeks: weeks}, nil
}

// ToggleResult è l'esito di POST /me/slots/:id/toggle: lo slot aggiornato
// (bozza, 200) o la variazione richiesta (piano approvato, 201).
type ToggleResult struct {
	Slot      *SlotJSON
	Amendment *AmendmentJSON
}

// ToggleSlot è POST /me/slots/:id/toggle.
func (s *Service) ToggleSlot(ctx context.Context, db DB, userID, slotID int64, notes json.RawMessage, requestKey string) (ToggleResult, error) {
	q := tenantdb.New(db)
	var slot *tenantdb.MonteOreSlot
	if id, ok := int32Of(slotID); ok {
		var err error
		if slot, err = optional(q.MoSlotByID(ctx, id)); err != nil {
			return ToggleResult{}, err
		}
	}
	if slot == nil {
		return ToggleResult{}, &Error{Status: 404, Message: "Slot non trovato"}
	}
	p, err := optional(q.MoProposalByID(ctx, slot.ProposalId))
	if err != nil {
		return ToggleResult{}, err
	}
	if p == nil || int64(p.UserId) != userID {
		return ToggleResult{}, &Error{Status: 403, Message: "Non autorizzato"}
	}
	status := string(p.Status)
	switch {
	case status == StatusSubmitted:
		return ToggleResult{}, failCode("La proposta è in attesa di approvazione e non può essere modificata", CodeInvalidState)
	case IsTeacherEditable(status):
		var out SlotJSON
		err := s.transact(ctx, db, func(tx pgx.Tx) error {
			tq := tenantdb.New(tx)
			if _, err := s.findOwnEditableProposal(ctx, tq, userID, p.AcademicYear, true); err != nil {
				return err
			}
			cur, err := optional(tq.MoSlotByID(ctx, slot.ID))
			if err != nil {
				return err
			}
			if cur == nil {
				return fmt.Errorf("Slot non trovato")
			}
			if cur.IsLocked {
				return failCode("Questa cella è bloccata (festività/sospensione)", CodeSlotLocked)
			}
			cur.IsActive = !cur.IsActive
			sl := &Slot{ID: int64(cur.ID), ScheduleID: cur.ScheduleId, Date: day(cur.Date), DayOfWeek: int(cur.DayOfWeek),
				StartTime: cur.StartTime, EndTime: cur.EndTime, IsActive: cur.IsActive, IsLocked: cur.IsLocked,
				LockReason: cur.LockReason, OriginalActive: cur.OriginalActive}
			if cur.RoomId != nil {
				sl.RoomID = ptr(int64(*cur.RoomId))
			}
			if cur.BookingType != nil {
				sl.BookingType = *cur.BookingType
			}
			if cur.Purpose != nil {
				sl.Purpose = *cur.Purpose
			}
			if err := s.saveSlot(ctx, tq, sl, cur.BookingId); err != nil {
				return err
			}
			if _, err := s.recomputeTotals(ctx, tq, cur.ProposalId); err != nil {
				return err
			}
			fresh, err := tq.MoSlotByID(ctx, cur.ID)
			if err != nil {
				return err
			}
			out = NewSlotJSON(fresh)
			return nil
		})
		if err != nil {
			return ToggleResult{}, err
		}
		return ToggleResult{Slot: &out}, nil
	case IsAmendable(status):
		kind := KindToggleOn
		if slot.IsActive {
			kind = KindToggleOff
		}
		ops := []any{NewObject("kind", kind, "slotId", float64(slot.ID), "payload", NewObject())}
		a, err := s.requestAmendment(ctx, db, int64(p.ID), userID, ops, rawValue(notes), requestKey)
		if err != nil {
			return ToggleResult{}, err
		}
		return ToggleResult{Amendment: &a}, nil
	}
	return ToggleResult{}, fail("Stato non gestito")
}

// ---------------------------------------------------------------------------
// Invio (POST /me/submit)
// ---------------------------------------------------------------------------

// Submit è POST /me/submit: finestra di compilazione (o deroga), poi
// draft|rejected → submitted con la validazione completa del piano. Un
// errore sui vincoli giornalieri porta Violations.
func (s *Service) Submit(ctx context.Context, db DB, userID int64, year string) (ProposalJSON, error) {
	yc, err := s.YearContext(ctx, db, year, userID)
	if err != nil {
		return ProposalJSON{}, err
	}
	if !yc.CanSubmit {
		return ProposalJSON{}, failCode("Sei fuori dalla finestra di inserimento del monte ore", CodeOutsideSubmissionWindow)
	}
	var out ProposalJSON
	err = s.transact(ctx, db, func(tx pgx.Tx) error {
		q := tenantdb.New(tx)
		p, err := s.findOwnEditableProposal(ctx, q, userID, year, true)
		if err != nil {
			return err
		}
		plan, err := s.loadPlan(ctx, q, int64(p.ID), false)
		if err != nil {
			return err
		}
		rule, total, validated, err := assertSubmittable(plan, s.thresholdFor(ctx, q, plan))
		if err != nil {
			return err
		}
		p.Status = tenantdb.EnumMonteOreProposalsStatusSubmitted
		p.SubmittedAt = ptr(s.now())
		if validated {
			submissionFields(p, plan, rule, total)
		}
		if err := s.saveProposal(ctx, q, p); err != nil {
			return err
		}
		out = NewProposalJSON(*p)
		return nil
	})
	return out, err
}

// submissionFields sono i campi di snapshot scritti all'invio.
func submissionFields(p *tenantdb.MonteOreProposal, plan *Plan, rule Rule, total int) {
	days := map[int32]bool{}
	for _, sc := range plan.Schedules {
		days[sc.DayOfWeek] = true
	}
	if rule.BypassDayConstraint {
		p.WorkingDaysCount = nil
	} else {
		p.WorkingDaysCount = ptr(int32(len(days)))
	}
	hours := float64(total) / 60
	p.TotalHoursRequested, p.TotalHoursPlanned = hours, hours
	p.MinRequiredHoursSnapshot = ptr(rule.MinHours)
	p.ContractSnapshot = mustRuleJSON(rule)
	p.RequiresRevalidation, p.RevalidationReason = false, nil
}

func mustRuleJSON(r Rule) []byte {
	b, _ := r.MarshalJSON()
	return b
}

// requestKeyRe è il formato dell'identificatore di idempotenza.
var requestKeyRe = regexp.MustCompile(`^[a-zA-Z0-9_-]{8,64}$`)
