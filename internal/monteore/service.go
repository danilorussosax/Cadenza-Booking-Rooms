package monteore

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"math/rand/v2"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/tenancy"
)

// DB è la connessione al database dell'istituto: query (sqlc) e apertura di
// transazioni. La soddisfano *pgxpool.Conn (la connessione della richiesta),
// *pgxpool.Pool e *pgx.Conn.
type DB interface {
	tenantdb.DBTX
	BeginTx(ctx context.Context, opts pgx.TxOptions) (pgx.Tx, error)
}

// Config configura il Service.
type Config struct {
	// Bookings crea e annulla le prenotazioni generate dal piano. Senza,
	// approvazione, sblocco e decisioni sulle variazioni falliscono.
	Bookings Bookings
	// Notifier accoda le mail delle decisioni; nil → nessuna mail.
	Notifier Notifier
	// Now è l'orologio dell'istituto; nil → time.Now.
	Now Clock
	// Location impone il fuso; nil → quello del tenant nel contesto o
	// Europe/Rome.
	Location *time.Location
	// MaxRetries sono i nuovi tentativi delle transazioni SERIALIZABLE
	// (0 → 10, come withSerializableRetry della 1.x).
	MaxRetries int
	Logger     *slog.Logger
}

// Service è il nucleo del dominio Monte Ore: senza stato fra le chiamate e
// sicuro per l'uso concorrente.
type Service struct {
	bookings   Bookings
	notifier   Notifier
	now        Clock
	loc        *time.Location
	maxRetries int
	log        *slog.Logger
}

// New crea il Service.
func New(cfg Config) *Service {
	s := &Service{bookings: cfg.Bookings, notifier: cfg.Notifier, now: cfg.Now, loc: cfg.Location,
		maxRetries: cfg.MaxRetries, log: cfg.Logger}
	if s.now == nil {
		s.now = time.Now
	}
	if s.maxRetries <= 0 {
		s.maxRetries = 10
	}
	if s.log == nil {
		s.log = slog.Default()
	}
	return s
}

var defaultLoc = func() *time.Location {
	l, err := time.LoadLocation(tenancy.DefaultTimeZone)
	if err != nil {
		panic(err)
	}
	return l
}()

// Time restituisce il tempo dell'istituto della richiesta.
func (s *Service) Time(ctx context.Context) InstTime {
	loc := s.loc
	if loc == nil {
		if t, ok := tenancy.FromContext(ctx); ok && t.TimeZone() != nil {
			loc = t.TimeZone()
		} else {
			loc = defaultLoc
		}
	}
	return InstTime{Loc: loc, Now: s.now}
}

// ---------------------------------------------------------------------------
// Transazioni
// ---------------------------------------------------------------------------

// isRetryable: fallimento di serializzazione o deadlock (40001, 40P01).
func isRetryable(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && (pg.Code == "40001" || pg.Code == "40P01")
}

// ErrContention è la risposta della 1.x quando i tentativi si esauriscono.
var ErrContention = &Error{Status: 409, Code: "TOO_MUCH_CONTENTION",
	Message: "Troppe richieste concorrenti su questa risorsa, riprova fra qualche istante"}

// transact è transact della 1.x: SERIALIZABLE con retry e backoff (5 ms
// raddoppiati fino a 250 ms, più 0–40 ms di jitter). fn deve ricalcolare
// tutto a ogni tentativo.
func (s *Service) transact(ctx context.Context, db DB, fn func(tx pgx.Tx) error) error {
	for attempt := 0; ; attempt++ {
		err := s.runOnce(ctx, db, fn)
		if err == nil || !isRetryable(err) {
			return mapDBError(err)
		}
		if attempt >= s.maxRetries {
			return ErrContention
		}
		d := 5 * time.Millisecond << min(attempt, 20)
		if d > 250*time.Millisecond || d <= 0 {
			d = 250 * time.Millisecond
		}
		d += rand.N(40 * time.Millisecond)
		t := time.NewTimer(d)
		select {
		case <-ctx.Done():
			t.Stop()
			return ctx.Err()
		case <-t.C:
		}
	}
}

func (s *Service) runOnce(ctx context.Context, db DB, fn func(tx pgx.Tx) error) (err error) {
	tx, err := db.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.Serializable})
	if err != nil {
		return err
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback(context.WithoutCancel(ctx))
		}
	}()
	if err := fn(tx); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	committed = true
	return nil
}

// ---------------------------------------------------------------------------
// Caricamento
// ---------------------------------------------------------------------------

func optional[T any](v T, err error) (*T, error) {
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &v, nil
}

func int32Of(id int64) (int32, bool) {
	if id <= 0 || id > math.MaxInt32 {
		return 0, false
	}
	return int32(id), true
}

func (s *Service) settingsByYear(ctx context.Context, q *tenantdb.Queries, year string) (*Settings, error) {
	r, err := optional(q.MoSettingsByYear(ctx, year))
	if err != nil || r == nil {
		return nil, err
	}
	return newSettings(*r), nil
}

// loadPlan è loadPlan della 1.x. Con lock blocca la proposta (FOR UPDATE) e
// rifiuta gli anni non pubblicati.
func (s *Service) loadPlan(ctx context.Context, q *tenantdb.Queries, id int64, lock bool) (*Plan, error) {
	pid, ok := int32Of(id)
	var p *tenantdb.MonteOreProposal
	var err error
	if ok {
		if lock {
			p, err = optional(q.MoProposalByIDForUpdate(ctx, pid))
		} else {
			p, err = optional(q.MoProposalByID(ctx, pid))
		}
		if err != nil {
			return nil, err
		}
	}
	if p == nil {
		return nil, newError(404, CodeNotFound, "Proposta non trovata")
	}
	plan := &Plan{Proposal: *p}
	if plan.Schedules, err = q.MoSchedules(ctx, pid); err != nil {
		return nil, err
	}
	if plan.Slots, err = q.MoSlots(ctx, pid); err != nil {
		return nil, err
	}
	if plan.Settings, err = s.settingsByYear(ctx, q, p.AcademicYear); err != nil {
		return nil, err
	}
	if lock && plan.Settings != nil && plan.Settings.Status != YearPublished {
		return nil, newError(409, CodeAcademicYearNotPublished, "Anno non pubblicato per la compilazione")
	}
	susp, err := q.MoSuspensionsByYear(ctx, p.AcademicYear)
	if err != nil {
		return nil, err
	}
	for _, r := range susp {
		plan.Suspensions = append(plan.Suspensions, newSuspension(r))
	}
	if plan.User, err = optional(q.MoUserByID(ctx, p.UserId)); err != nil {
		return nil, err
	}
	return plan, nil
}

// thresholdFor è la soglia corrente del docente del piano.
func (s *Service) thresholdFor(ctx context.Context, q *tenantdb.Queries, plan *Plan) ThresholdFunc {
	return func() (Rule, error) {
		return resolveThreshold(ctx, q, int64(plan.Proposal.UserId), plan.Proposal.AcademicYear)
	}
}

// saveProposal scrive i campi modificabili della proposta.
func (s *Service) saveProposal(ctx context.Context, q *tenantdb.Queries, p *tenantdb.MonteOreProposal) error {
	saved, err := q.MoSaveProposal(ctx, tenantdb.MoSaveProposalParams{
		ValidFrom: p.ValidFrom, ValidTo: p.ValidTo, TotalHoursRequested: p.TotalHoursRequested,
		Notes: p.Notes, Status: p.Status, SubmittedAt: p.SubmittedAt, ApprovedAt: p.ApprovedAt,
		RejectedAt: p.RejectedAt, GeneratedAt: p.GeneratedAt, ApproverID: p.ApproverId,
		RejectionReason: p.RejectionReason, CoordinatorNotes: p.CoordinatorNotes,
		GenerationSummary: p.GenerationSummary, WorkingDaysCount: p.WorkingDaysCount,
		MinRequiredHoursSnapshot: p.MinRequiredHoursSnapshot, TotalHoursPlanned: p.TotalHoursPlanned,
		ContractSnapshot: p.ContractSnapshot, Revision: p.Revision,
		RequiresRevalidation: p.RequiresRevalidation, RevalidationReason: p.RevalidationReason,
		Now: s.now(), ID: p.ID,
	})
	if err != nil {
		return err
	}
	*p = saved
	return nil
}

// recomputeTotals è recomputeTotals di monteOreSlotService: ore degli slot
// attivi e non bloccati in totalHoursPlanned.
func (s *Service) recomputeTotals(ctx context.Context, q *tenantdb.Queries, proposalID int32) (float64, error) {
	rows, err := q.MoSlots(ctx, proposalID)
	if err != nil {
		return 0, err
	}
	var slots []*Slot
	for _, r := range rows {
		if r.IsActive && !r.IsLocked {
			slots = append(slots, &Slot{IsActive: true, StartTime: r.StartTime, EndTime: r.EndTime})
		}
	}
	m, err := ActiveMinutes(slots)
	if err != nil {
		return 0, err
	}
	total := float64(m) / 60
	return total, q.MoSetProposalTotalPlanned(ctx, tenantdb.MoSetProposalTotalPlannedParams{Total: total, Now: s.now(), ID: proposalID})
}
