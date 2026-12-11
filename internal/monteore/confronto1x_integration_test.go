package monteore_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/booking/validate"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/monteore"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/monteore/bookingadapter"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/testpg"
)

// EnvConfronto1x attiva il confronto con la 1.x: gli stessi passi girano sui
// servizi Monte Ore veri della 1.x (testdata/confronto1x.js, con node e
// backend/node_modules) e sul Service Go, ciascuno sul proprio database con
// lo stesso seed; si confrontano gli esiti passo per passo e, alla fine,
// proposte, pattern, slot, variazioni e prenotazioni.
//
//	CADENZA_CONFRONTO_1X=1 CADENZA_TEST_DATABASE_URL=… go test ./internal/monteore -run Confronto1x
const EnvConfronto1x = "CADENZA_CONFRONTO_1X"

// step è un passo nel formato dello script Node.
type step struct {
	Now            time.Time         `json:"now"`
	Op             string            `json:"op"`
	Fn             string            `json:"fn,omitempty"`
	Args           []json.RawMessage `json:"args,omitempty"`
	UserID         int64             `json:"userId,omitempty"`
	Year           string            `json:"year,omitempty"`
	Explicit       string            `json:"explicit,omitempty"`
	Body           json.RawMessage   `json:"body,omitempty"`
	ScheduleID     int64             `json:"scheduleId,omitempty"`
	SlotID         int64             `json:"slotId,omitempty"`
	ConfirmRemoval bool              `json:"confirmRemoval,omitempty"`
	ID             int64             `json:"id,omitempty"`
	AID            int64             `json:"aid,omitempty"`
	ActorID        int64             `json:"actorId,omitempty"`
	ProposalID     int64             `json:"proposalId,omitempty"`
	Operations     json.RawMessage   `json:"operations,omitempty"`
	Assignments    json.RawMessage   `json:"assignments,omitempty"`
	Reason         json.RawMessage   `json:"reason,omitempty"`
	Notes          json.RawMessage   `json:"notes,omitempty"`
	RequestKey     string            `json:"requestKey,omitempty"`
	WindowOpen     *bool             `json:"windowOpen,omitempty"`
	label          string
}

func (s step) String() string {
	b, _ := json.Marshal(s)
	return s.label + " " + string(b)
}

// outcome è l'esito di un passo: { ok } o { error }.
type outcome struct {
	OK    json.RawMessage `json:"ok"`
	Error *errOut         `json:"error"`
}

type errOut struct {
	Status     int             `json:"status"`
	Code       *string         `json:"code"`
	Message    string          `json:"message"`
	Params     json.RawMessage `json:"params"`
	Violations json.RawMessage `json:"violations"`
	Details    json.RawMessage `json:"details"`
	Internal   bool            `json:"internal"`
}

// ---------------------------------------------------------------------------
// Ambiente
// ---------------------------------------------------------------------------

func requireConfronto1x(t *testing.T) (root, nodeBin string) {
	t.Helper()
	if os.Getenv(EnvConfronto1x) == "" {
		t.Skipf("%s non impostata: confronto con la 1.x saltato", EnvConfronto1x)
	}
	if os.Getenv(testpg.EnvURL) == "" {
		t.Skipf("%s non impostata: test PostgreSQL saltato", testpg.EnvURL)
	}
	nodeBin, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node non trovato: confronto con la 1.x saltato")
	}
	root, err = filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "backend", "node_modules")); err != nil {
		t.Skip("backend/node_modules assente (npm ci in backend/): confronto con la 1.x saltato")
	}
	return root, nodeBin
}

// run1x esegue i passi con il codice della 1.x sul database del pool.
func run1x(t *testing.T, root, nodeBin string, pool *pgxpool.Pool, instTZ, procTZ string, steps []step) []outcome {
	t.Helper()
	in, err := json.Marshal(map[string]any{"steps": steps})
	if err != nil {
		t.Fatal(err)
	}
	cc := pool.Config().ConnConfig
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	resFile := filepath.Join(t.TempDir(), "risultati.json")
	cmd := exec.CommandContext(ctx, nodeBin, filepath.Join("testdata", "confronto1x.js"), root, resFile)
	cmd.Env = append(os.Environ(),
		"NODE_ENV=test", "DB_DIALECT=postgres", "DB_LOGGING=false",
		"DB_HOST="+cc.Host, "DB_PORT="+strconv.Itoa(int(cc.Port)),
		"DB_NAME="+cc.Database, "DB_USER="+cc.User, "DB_PASSWORD="+cc.Password,
		"INSTITUTION_TZ="+instTZ, "TZ="+procTZ,
	)
	cmd.Stdin = bytes.NewReader(in)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("node: %v\n%s", err, stderr.String())
	}
	res, err := os.ReadFile(resFile)
	if err != nil {
		t.Fatalf("risultati di node: %v\n%s", err, stderr.String())
	}
	var out []outcome
	if err := json.Unmarshal(res, &out); err != nil {
		t.Fatalf("risultati di node: %v\n%.2000s", err, res)
	}
	if len(out) != len(steps) {
		t.Fatalf("node: %d esiti per %d passi", len(out), len(steps))
	}
	return out
}

// goEnv è il lato Go: Service con orologio pilotato dai passi.
type goEnv struct {
	svc  *monteore.Service
	pool *pgxpool.Pool
	loc  *time.Location
	now  time.Time
}

func newGoEnv(t *testing.T, pool *pgxpool.Pool, instTZ string) *goEnv {
	t.Helper()
	loc, err := time.LoadLocation(instTZ)
	if err != nil {
		t.Fatal(err)
	}
	e := &goEnv{pool: pool, loc: loc}
	clock := func() time.Time { return e.now }
	v := validate.New(validate.WithClock(clock), validate.WithLocation(loc))
	adapter, err := bookingadapter.New(bookingadapter.Config{Validator: v, Now: clock})
	if err != nil {
		t.Fatal(err)
	}
	e.svc = monteore.New(monteore.Config{Bookings: adapter, Now: clock, Location: loc})
	return e
}

func (e *goEnv) run(steps []step) []outcome {
	out := make([]outcome, len(steps))
	for i, st := range steps {
		e.now = st.Now
		v, err := e.exec(st)
		if err != nil {
			out[i] = outcome{Error: toErrOut(err)}
			continue
		}
		b, mErr := json.Marshal(v)
		if mErr != nil {
			out[i] = outcome{Error: &errOut{Status: 500, Message: mErr.Error(), Internal: true}}
			continue
		}
		out[i] = outcome{OK: b}
	}
	return out
}

func toErrOut(err error) *errOut {
	if e, ok := monteore.AsError(err); ok {
		o := &errOut{Status: e.Status, Message: e.Message}
		if e.Code != "" {
			o.Code = &e.Code
		}
		if e.Params != nil {
			o.Params, _ = json.Marshal(e.Params)
		}
		if e.Violations != nil {
			o.Violations, _ = json.Marshal(e.Violations)
		}
		if e.Details != nil {
			o.Details, _ = json.Marshal(e.Details)
		}
		return o
	}
	return &errOut{Status: 500, Message: err.Error(), Internal: true}
}

// field legge un campo del corpo (nil se assente).
func field(body json.RawMessage, k string) json.RawMessage {
	if body == nil {
		return nil
	}
	var m map[string]json.RawMessage
	if json.Unmarshal(body, &m) != nil {
		return nil
	}
	return m[k]
}

func (e *goEnv) exec(st step) (any, error) {
	ctx := context.Background()
	s, db := e.svc, e.pool
	actor := func() auth.User { return auth.User{ID: st.ActorID, Role: auth.RoleAdmin, Status: auth.StatusApproved} }
	wrap := func(k string, v any, err error) (any, error) {
		if err != nil {
			return nil, err
		}
		return map[string]any{k: v}, nil
	}
	switch st.Op {
	case "pure":
		return e.pure(st)
	case "teacherYear":
		return s.TeacherYear(ctx, db, st.Explicit)
	case "threshold":
		return s.Threshold(ctx, db, st.UserID, st.Year)
	case "me":
		v, err := s.CurrentProposal(ctx, db, st.UserID, st.Year)
		return wrap("proposal", v, err)
	case "putMe":
		v, err := s.UpdateProposal(ctx, db, st.UserID, st.Year, monteore.ProposalUpdate{
			Notes: field(st.Body, "notes"), ValidFrom: field(st.Body, "validFrom"), ValidTo: field(st.Body, "validTo")})
		return wrap("proposal", v, err)
	case "createSchedule":
		v, err := s.CreateSchedule(ctx, db, st.UserID, st.Year, scheduleInput(st.Body))
		return wrap("schedule", v, err)
	case "updateSchedule":
		v, err := s.UpdateSchedule(ctx, db, st.UserID, st.Year, st.ScheduleID, scheduleInput(st.Body))
		return wrap("schedule", v, err)
	case "deleteSchedule":
		err := s.DeleteSchedule(ctx, db, st.UserID, st.Year, st.ScheduleID, st.ConfirmRemoval)
		return wrap("message", "Riga eliminata", err)
	case "regenerate":
		v, err := s.RegenerateSlots(ctx, db, st.UserID, st.Year, st.ConfirmRemoval)
		return wrap("result", v, err)
	case "toggle":
		r, err := s.ToggleSlot(ctx, db, st.UserID, st.SlotID, st.Notes, st.RequestKey)
		if err != nil {
			return nil, err
		}
		if r.Slot != nil {
			return map[string]any{"slot": r.Slot}, nil
		}
		return map[string]any{"amendment": r.Amendment}, nil
	case "mySlots":
		v, err := s.MySlots(ctx, db, st.UserID, st.Year)
		return wrap("slots", v, err)
	case "calendar":
		return s.Calendar(ctx, db, st.Year)
	case "submit":
		v, err := s.Submit(ctx, db, st.UserID, st.Year)
		return wrap("proposal", v, err)
	case "requestAmendment":
		v, err := s.RequestAmendment(ctx, db, st.ProposalID, st.UserID, monteore.AmendmentRequest{
			Operations: st.Operations, Notes: st.Notes, RequestKey: st.RequestKey})
		return wrap("amendment", v, err)
	case "describe":
		return s.DescribeForTest(ctx, db, st.ID, st.WindowOpen == nil || *st.WindowOpen)
	case "adminGet":
		v, err := s.AdminProposal(ctx, db, st.ID)
		return wrap("proposal", v, err)
	case "checkArchived":
		if err := s.CheckYearNotArchived(ctx, db, strconv.FormatInt(st.ID, 10)); err != nil {
			return nil, err
		}
		return true, nil
	case "approve":
		v, err := s.Approve(ctx, db, st.ID, actor(), st.Assignments)
		return wrap("proposal", v, err)
	case "reject":
		v, err := s.Reject(ctx, db, st.ID, actor(), st.Reason)
		return wrap("proposal", v, err)
	case "revert":
		v, err := s.RevertToDraft(ctx, db, st.ID, st.Reason)
		return wrap("proposal", v, err)
	case "unlock":
		v, err := s.Unlock(ctx, db, st.ID)
		if err != nil {
			return nil, err
		}
		return v, nil
	case "preview":
		return s.Preview(ctx, db, st.ID, st.Assignments)
	case "revalidate":
		v, err := s.Revalidate(ctx, db, st.ID, actor(), monteore.Decision{Operations: st.Operations, Reason: st.Reason})
		return wrap("amendment", v, err)
	case "approveAmendment":
		v, err := s.ApproveAmendment(ctx, db, st.ID, st.AID, actor(), monteore.Decision{
			Operations: field(st.Body, "operations"), Reason: field(st.Body, "reason"), RoomID: field(st.Body, "roomId")})
		return wrap("amendment", v, err)
	case "contractFields":
		var user *tenantdb.User
		if st.UserID != 0 {
			u, err := tenantdb.New(db).MoUserByID(ctx, int32(st.UserID))
			if err != nil {
				return nil, err
			}
			user = &u
		}
		return monteore.ValidateContract(ctx, db, contractInput(st.Body), user)
	case "flagChanged":
		return e.flagChanged(ctx, st)
	case "rejectAmendment":
		v, err := s.RejectAmendment(ctx, db, st.ID, st.AID, actor(), st.Reason)
		return wrap("amendment", v, err)
	}
	return nil, fmt.Errorf("passo sconosciuto %q", st.Op)
}

func contractInput(body json.RawMessage) monteore.ContractInput {
	return monteore.ContractInput{
		ContractType: field(body, "contractType"), MonteOreAnnualHoursOverride: field(body, "monteOreAnnualHoursOverride"),
		MonteOreBypassDayConstraint: field(body, "monteOreBypassDayConstraint"), MonteOreOverrideReason: field(body, "monteOreOverrideReason"),
	}
}

// flagChanged è la modifica del contratto di un utente lato Go: lo stesso
// giro della 1.x in una transazione (validazione, piani da rivalidare,
// salvataggio dei campi sull'utente).
func (e *goEnv) flagChanged(ctx context.Context, st step) (any, error) {
	tx, err := e.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := tenantdb.New(tx)
	u, err := q.MoUserByID(ctx, int32(st.UserID))
	if err != nil {
		return nil, err
	}
	f, err := monteore.ValidateContract(ctx, tx, contractInput(st.Body), &u)
	if err != nil {
		return nil, err
	}
	if err := e.svc.FlagChangedPlans(ctx, tx, u, f); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `UPDATE users SET "contractType" = $1, "monteOreAnnualHoursOverride" = $2,
		"monteOreBypassDayConstraint" = $3, "monteOreOverrideReason" = $4, "updatedAt" = now() WHERE id = $5`,
		f.ContractType, f.MonteOreAnnualHoursOverride, f.MonteOreBypassDayConstraint, f.MonteOreOverrideReason, st.UserID); err != nil {
		return nil, err
	}
	return f, tx.Commit(ctx)
}

func scheduleInput(body json.RawMessage) monteore.ScheduleInput {
	return monteore.ScheduleInput{
		RoomID: field(body, "roomId"), DayOfWeek: field(body, "dayOfWeek"), StartTime: field(body, "startTime"),
		EndTime: field(body, "endTime"), BookingType: field(body, "bookingType"), Purpose: field(body, "purpose"),
		Notes: field(body, "notes"), ExcludeDates: field(body, "excludeDates"),
	}
}

// pure esegue le funzioni senza database.
func (e *goEnv) pure(st step) (any, error) {
	it := monteore.InstTime{Loc: e.loc, Now: func() time.Time { return e.now }}
	arg := func(i int) json.RawMessage { return st.Args[i] }
	at := func(i int) time.Time {
		var t time.Time
		_ = json.Unmarshal(arg(i), &t)
		return t
	}
	str := func(i int) string {
		var s string
		_ = json.Unmarshal(arg(i), &s)
		return s
	}
	settings := func(i int) *monteore.Settings {
		if string(arg(i)) == "null" {
			return nil
		}
		var s struct {
			AcademicYear          string `json:"academicYear"`
			Status                string `json:"status"`
			IsActiveForTeachers   bool   `json:"isActiveForTeachers"`
			LessonsStartDate      string `json:"lessonsStartDate"`
			LessonsEndDate        string `json:"lessonsEndDate"`
			SubmissionWindowStart string `json:"submissionWindowStart"`
			SubmissionWindowEnd   string `json:"submissionWindowEnd"`
		}
		_ = json.Unmarshal(arg(i), &s)
		return &monteore.Settings{AcademicYear: s.AcademicYear, Status: s.Status, IsActiveForTeachers: s.IsActiveForTeachers,
			LessonsStartDate: s.LessonsStartDate, LessonsEndDate: s.LessonsEndDate,
			SubmissionWindowStart: s.SubmissionWindowStart, SubmissionWindowEnd: s.SubmissionWindowEnd}
	}
	switch st.Fn {
	case "currentAcademicYear":
		return it.CurrentAcademicYear(at(0)), nil
	case "nextAcademicYear":
		return it.NextAcademicYear(at(0)), nil
	case "academicYearPhase":
		return monteore.AcademicYearPhase(str(0), str(1)), nil
	case "computeWeeks":
		var susp []monteore.Suspension
		var raw []struct{ Name, DateFrom, DateTo string }
		_ = json.Unmarshal(arg(1), &raw)
		for _, r := range raw {
			susp = append(susp, monteore.Suspension{Name: r.Name, DateFrom: r.DateFrom, DateTo: r.DateTo})
		}
		return monteore.ComputeWeeks(settings(0), susp)
	case "isSubmissionWindowOpen":
		return it.IsSubmissionWindowOpen(settings(0), at(1)), nil
	case "resolveTarget":
		return it.ResolveTargetAcademicYear(at(0), settings(1), settings(2)), nil
	case "computeEaster":
		var y int
		_ = json.Unmarshal(arg(0), &y)
		return monteore.ComputeEaster(y), nil
	case "defaultSettingsFor":
		return monteore.DefaultSettingsFor(str(0))
	case "validateSettings":
		var in monteore.SettingsInput
		var raw map[string]any
		_ = json.Unmarshal(arg(0), &raw)
		g := func(k string) string { s, _ := raw[k].(string); return s }
		in = monteore.SettingsInput{AcademicYear: g("academicYear"), AcademicYearStart: g("academicYearStart"),
			AcademicYearEnd: g("academicYearEnd"), LessonsStartDate: g("lessonsStartDate"), LessonsEndDate: g("lessonsEndDate"),
			SubmissionWindowStart: g("submissionWindowStart"), SubmissionWindowEnd: g("submissionWindowEnd")}
		in.MinRequiredHours, _ = raw["minRequiredHours"].(float64)
		if err := monteore.ValidateSettings(in); err != nil {
			return nil, err
		}
		return true, nil
	case "buildContext":
		var u struct {
			Until *string `json:"monteOreSubmissionAllowedUntil"`
		}
		_ = json.Unmarshal(arg(2), &u)
		grant := ""
		if u.Until != nil {
			grant = *u.Until
		}
		c := it.BuildYearContext(str(0), settings(1), grant, at(3))
		var status, reason any
		if c.Status != "" {
			status = c.Status
		}
		if c.Reason != "" {
			reason = c.Reason
		}
		return monteore.NewObject("academicYear", c.AcademicYear, "status", status, "legacy", c.Legacy,
			"canSubmit", c.CanSubmit, "reason", reason, "viaIndividualGrant", c.ViaIndividualGrant), nil
	case "validateDaily":
		var items []struct {
			DayOfWeek int    `json:"dayOfWeek"`
			StartTime string `json:"startTime"`
			EndTime   string `json:"endTime"`
		}
		_ = json.Unmarshal(arg(0), &items)
		var lim struct {
			MaxHoursPerDay       *float64 `json:"maxHoursPerDay"`
			DailyBreakAfterHours *float64 `json:"dailyBreakAfterHours"`
			DailyBreakMinutes    *float64 `json:"dailyBreakMinutes"`
		}
		_ = json.Unmarshal(arg(1), &lim)
		di := make([]monteore.DailyItem, len(items))
		for i, x := range items {
			di[i] = monteore.DailyItem{DayOfWeek: x.DayOfWeek, StartTime: x.StartTime, EndTime: x.EndTime}
		}
		v := monteore.ValidateDailyConstraints(di, monteore.DailyLimits(lim))
		if v == nil {
			v = []monteore.Violation{}
		}
		return monteore.NewObject("ok", len(v) == 0, "violations", v), nil
	case "checkHours":
		var total int
		_ = json.Unmarshal(arg(0), &total)
		if err := monteore.CheckHoursForTest(total, arg(1)); err != nil {
			return nil, err
		}
		return true, nil
	case "atLocal":
		return it.AtLocal(str(0), str(1)).UTC().Format("2006-01-02T15:04:05.000Z"), nil
	case "applyAndValidate":
		var rr bool
		_ = json.Unmarshal(arg(2), &rr)
		return monteore.ApplyAndValidateForTest(arg(0), arg(1), rr, it)
	}
	return nil, fmt.Errorf("funzione sconosciuta %q", st.Fn)
}

// ---------------------------------------------------------------------------
// Confronto
// ---------------------------------------------------------------------------

// timestampKeys sono gli istanti scritti con l'orologio di sistema nella
// 1.x (new Date()): si confronta solo se sono valorizzati.
var timestampKeys = map[string]bool{
	"createdAt": true, "updatedAt": true, "submittedAt": true, "approvedAt": true, "rejectedAt": true,
	"generatedAt": true, "decidedAt": true, "importedAt": true, "cancelledAt": true,
}

// canonical rilegge un JSON conservando l'ordine delle chiavi e maschera gli
// istanti di sistema.
func canonical(raw json.RawMessage) string {
	if raw == nil {
		return "null"
	}
	v, err := monteore.ParseJS(raw)
	if err != nil {
		return "!" + string(raw)
	}
	return monteore.StringifyJS(mask(v))
}

func mask(v any) any {
	switch t := v.(type) {
	case *monteore.Object:
		out := monteore.NewObject()
		for _, k := range t.Keys() {
			x, _ := t.Get(k)
			if timestampKeys[k] && x != nil {
				x = "<ts>"
			}
			out.Set(k, mask(x))
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, x := range t {
			out[i] = mask(x)
		}
		return out
	}
	return v
}

// unordered è canonical senza l'ordine delle chiavi: per le risposte HTTP
// conta il contenuto (l'ordine delle chiavi degli oggetti appena creati da
// Sequelize dipende dai default del modello e non è un contratto).
func unordered(raw json.RawMessage) string {
	if raw == nil {
		return "null"
	}
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return "!" + string(raw)
	}
	b, _ := json.Marshal(maskPlain(v))
	return string(b)
}

func maskPlain(v any) any {
	switch t := v.(type) {
	case map[string]any:
		for k, x := range t {
			if timestampKeys[k] && x != nil {
				t[k] = "<ts>"
			} else {
				t[k] = maskPlain(x)
			}
		}
		// L'include "slots" del dettaglio admin esce nella 1.x nell'ordine del
		// join con i pattern ordinato da PostgreSQL (dipende dal piano, a
		// volte invertito); l'anteprima (activeCount) li legge senza ORDER BY,
		// nell'ordine fisico delle righe, che dopo gli UPDATE cambia (visto su
		// PostgreSQL 18). Il frontend cerca gli slot per id o li raggruppa per
		// data: si confrontano come insieme.
		_, isAdmin := t["approver"]
		_, isPreview := t["activeCount"]
		if isAdmin || isPreview {
			if list, ok := t["slots"].([]any); ok {
				sort.SliceStable(list, func(i, j int) bool {
					a, _ := list[i].(map[string]any)
					b, _ := list[j].(map[string]any)
					x, _ := a["id"].(float64)
					y, _ := b["id"].(float64)
					return x < y
				})
			}
		}
		// I pattern della 1.x sono ordinati da PostgreSQL per giorno e ora
		// d'inizio con un ordinamento non stabile: a parità (due fasce che
		// iniziano insieme nello stesso giorno, piano comunque non valido)
		// l'ordine dipende dal piano di esecuzione. Si confronta a meno di
		// quell'ordine.
		if list, ok := t["schedules"].([]any); ok {
			key := func(x any) (float64, string, float64) {
				m, _ := x.(map[string]any)
				d, _ := m["dayOfWeek"].(float64)
				s, _ := m["startTime"].(string)
				id, _ := m["id"].(float64)
				return d, s, id
			}
			sort.SliceStable(list, func(i, j int) bool {
				di, si, ii := key(list[i])
				dj, sj, ij := key(list[j])
				if di != dj {
					return di < dj
				}
				if si != sj {
					return si < sj
				}
				return ii < ij
			})
		}
	case []any:
		for i, x := range t {
			t[i] = maskPlain(x)
		}
	}
	return v
}

func describeOutcome(o outcome) string {
	if o.Error != nil {
		b, _ := json.Marshal(o.Error)
		return "ERR " + string(b)
	}
	return unordered(o.OK)
}

func sameOutcome(a, b outcome) bool {
	if (a.Error == nil) != (b.Error == nil) {
		return false
	}
	if a.Error != nil {
		x, y := a.Error, b.Error
		if x.Internal && y.Internal {
			return true // guasti (500): conta solo che lo siano entrambi
		}
		return x.Status == y.Status && eqStr(x.Code, y.Code) && x.Message == y.Message &&
			canonical(x.Params) == canonical(y.Params) && canonical(x.Violations) == canonical(y.Violations) &&
			canonical(x.Details) == canonical(y.Details)
	}
	return unordered(a.OK) == unordered(b.OK)
}

func eqStr(a, b *string) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// compare confronta gli esiti e restituisce il numero di differenze.
func compare(t *testing.T, what string, steps []step, node, gov []outcome) int {
	t.Helper()
	diffs := 0
	for i := range steps {
		if !sameOutcome(node[i], gov[i]) {
			diffs++
			if diffs <= 15 {
				a, b := describeOutcome(node[i]), describeOutcome(gov[i])
				p := 0
				for p < len(a) && p < len(b) && a[p] == b[p] {
					p++
				}
				from := max(0, p-300)
				t.Errorf("%s passo %d %s\n  1.x: …%.900s\n  Go:  …%.900s", what, i, steps[i], a[from:], b[min(from, len(b)):])
				if dir := os.Getenv("CADENZA_CONFRONTO_DIR"); dir != "" {
					name := filepath.Join(dir, fmt.Sprintf("%s-%d", strings.NewReplacer("/", "_", " ", "_").Replace(what), i))
					_ = os.WriteFile(name+".1x.json", []byte(a), 0o644)
					_ = os.WriteFile(name+".go.json", []byte(b), 0o644)
				}
			}
		}
	}
	return diffs
}

// dump legge le tabelle del Monte Ore e le prenotazioni, con le colonne JSON
// così come sono scritte (row_to_json non le riordina).
func dump(t *testing.T, pool *pgxpool.Pool) map[string][]string {
	t.Helper()
	ctx := context.Background()
	out := map[string][]string{}
	queries := map[string]string{
		"proposals":  `SELECT row_to_json(t)::text FROM monte_ore_proposals t ORDER BY id`,
		"schedules":  `SELECT row_to_json(t)::text FROM monte_ore_schedules t ORDER BY id`,
		"slots":      `SELECT row_to_json(t)::text FROM monte_ore_slots t ORDER BY id`,
		"amendments": `SELECT row_to_json(t)::text FROM monte_ore_amendments t ORDER BY id`,
		"bookings": `SELECT row_to_json(t)::text FROM (SELECT id, "userId", "roomId", "startTime", "endTime", purpose,
			type, notes, status, origin, "cancelReason", "deletedAt" FROM bookings ORDER BY id) t`,
		"users": `SELECT row_to_json(t)::text FROM (SELECT id, "contractType", "monteOreAnnualHoursOverride",
			"monteOreBypassDayConstraint", "monteOreOverrideReason" FROM users ORDER BY id) t`,
	}
	for name, q := range queries {
		rows, err := pool.Query(ctx, q)
		if err != nil {
			t.Fatalf("dump %s: %v", name, err)
		}
		for rows.Next() {
			var s string
			if err := rows.Scan(&s); err != nil {
				t.Fatal(err)
			}
			out[name] = append(out[name], canonical(json.RawMessage(s)))
		}
		rows.Close()
	}
	return out
}

func compareDumps(t *testing.T, what string, a, b map[string][]string) int {
	t.Helper()
	diffs := 0
	names := make([]string, 0, len(a))
	for k := range a {
		names = append(names, k)
	}
	sort.Strings(names)
	for _, name := range names {
		x, y := a[name], b[name]
		if len(x) != len(y) {
			diffs++
			t.Errorf("%s: %s con %d righe nella 1.x e %d in Go", what, name, len(x), len(y))
			continue
		}
		for i := range x {
			if x[i] != y[i] {
				diffs++
				if diffs <= 10 {
					t.Errorf("%s: %s riga %d\n  1.x: %.1500s\n  Go:  %.1500s", what, name, i, x[i], y[i])
				}
			}
		}
	}
	return diffs
}

// runBoth esegue i passi sui due lati (database separati con lo stesso
// seed) e confronta esiti e stato finale.
func runBoth(t *testing.T, what, instTZ, procTZ string, seed func(*testing.T, *pgxpool.Pool), steps []step) (cases, diffs int) {
	t.Helper()
	root, nodeBin := requireConfronto1x(t)
	poolNode, poolGo := testpg.TenantDB(t), testpg.TenantDB(t)
	seed(t, poolNode)
	seed(t, poolGo)
	node := run1x(t, root, nodeBin, poolNode, instTZ, procTZ, steps)
	gov := newGoEnv(t, poolGo, instTZ).run(steps)
	diffs = compare(t, what, steps, node, gov)
	if os.Getenv("CADENZA_CONFRONTO_STATS") != "" { // esiti per operazione e codice d'errore
		stats := map[string][2]int{}
		for i, st := range steps {
			k := st.Op
			if st.Fn != "" {
				k += "/" + st.Fn
			}
			c := stats[k]
			if node[i].Error == nil {
				c[0]++
			} else {
				c[1]++
				code := "-"
				if node[i].Error.Code != nil {
					code = *node[i].Error.Code
				}
				ek := k + " ERR " + code + " " + node[i].Error.Message
				if len(ek) > 90 {
					ek = ek[:90]
				}
				e := stats[ek]
				e[1]++
				stats[ek] = e
			}
			stats[k] = c
		}
		keys := make([]string, 0, len(stats))
		for k := range stats {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			t.Logf("%s %s: %d riusciti, %d errori", what, k, stats[k][0], stats[k][1])
		}
	}
	diffs += compareDumps(t, what, dump(t, poolNode), dump(t, poolGo))
	return len(steps), diffs
}
