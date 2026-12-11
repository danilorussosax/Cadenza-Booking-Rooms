package platform

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// Errori del lock di provisioning.
var (
	// ErrProvisioningBusy: un altro processo sta già eseguendo il
	// provisioning dell'istituto (lease valido nel registro).
	ErrProvisioningBusy = errors.New("platform: provisioning già in corso per l'istituto")
	// ErrLeaseLost: il lease è scaduto ed è stato preso da altri, oppure è
	// già stato rilasciato.
	ErrLeaseLost = errors.New("platform: lease di provisioning perso")
)

// RunState è lo stato dell'ultima esecuzione del provisioning di un istituto.
type RunState string

// Stati di provisioning_runs.
const (
	RunRunning   RunState = "running"   // in corso, holder tiene il lease
	RunFailed    RunState = "failed"    // fermo su FailedStep con LastError, si può riprovare
	RunSucceeded RunState = "succeeded" // istituto attivo
	RunAborted   RunState = "aborted"   // abbandonato, istituto archiviato
)

// ProvisioningRun è la riga di provisioning_runs: lock (lease) ed esito
// dell'ultima esecuzione.
type ProvisioningRun struct {
	State          RunState
	Holder         string    // vuoto se non in corso
	LeaseExpiresAt time.Time // zero se non in corso
	Runs           int       // esecuzioni avviate
	FailedStep     Step      // vuoto se non fallita su uno step
	LastError      string
	StartedAt      time.Time
	FinishedAt     time.Time // zero se in corso
	UpdatedAt      time.Time
}

const runColumns = `state, coalesce(holder, ''), lease_expires_at, runs,
	coalesce(failed_step, ''), coalesce(last_error, ''), started_at, finished_at, updated_at`

func scanRun(row pgx.Row) (ProvisioningRun, error) {
	var (
		r               ProvisioningRun
		state, step     string
		expires, finish pgtype.Timestamptz
	)
	if err := row.Scan(&state, &r.Holder, &expires, &r.Runs, &step, &r.LastError,
		&r.StartedAt, &finish, &r.UpdatedAt); err != nil {
		return ProvisioningRun{}, err
	}
	r.State, r.FailedStep = RunState(state), Step(step)
	if expires.Valid {
		r.LeaseExpiresAt = expires.Time
	}
	if finish.Valid {
		r.FinishedAt = finish.Time
	}
	return r, nil
}

// leaseSeconds converte la durata del lease per make_interval.
func leaseSeconds(ttl time.Duration) (float64, error) {
	if ttl < time.Second {
		return 0, fmt.Errorf("%w: durata del lease %s < 1s", ErrInvalidInput, ttl)
	}
	return ttl.Seconds(), nil
}

// AcquireProvisioning prende il lock di provisioning dell'istituto per holder
// fino a now()+ttl. Riesce se non c'è un'esecuzione in corso o se il lease
// della precedente è scaduto (processo morto). Altrimenti ErrProvisioningBusy.
// L'orologio è quello del database, uguale per tutti i processi.
func (r *Repository) AcquireProvisioning(ctx context.Context, id uuid.UUID, holder string, ttl time.Duration) (ProvisioningRun, error) {
	secs, err := leaseSeconds(ttl)
	if err != nil {
		return ProvisioningRun{}, err
	}
	run, err := scanRun(r.db.QueryRow(ctx, `
		INSERT INTO provisioning_runs (institute_id, state, holder, lease_expires_at)
		VALUES ($1, 'running', $2, now() + make_interval(secs => $3))
		ON CONFLICT (institute_id) DO UPDATE
		SET state = 'running',
		    holder = EXCLUDED.holder,
		    lease_expires_at = EXCLUDED.lease_expires_at,
		    runs = provisioning_runs.runs + 1,
		    failed_step = NULL,
		    last_error = NULL,
		    started_at = now(),
		    finished_at = NULL,
		    updated_at = now()
		WHERE provisioning_runs.state <> 'running'
		   OR provisioning_runs.lease_expires_at < now()
		RETURNING `+runColumns, pgUUID(id), holder, secs))
	if errors.Is(err, pgx.ErrNoRows) {
		return ProvisioningRun{}, ErrProvisioningBusy
	}
	if err != nil {
		return ProvisioningRun{}, mapPgError(err)
	}
	return run, nil
}

// RenewProvisioning prolunga il lease di holder. ErrLeaseLost se il lease non
// è più suo.
func (r *Repository) RenewProvisioning(ctx context.Context, id uuid.UUID, holder string, ttl time.Duration) error {
	secs, err := leaseSeconds(ttl)
	if err != nil {
		return err
	}
	tag, err := r.db.Exec(ctx, `
		UPDATE provisioning_runs
		SET lease_expires_at = now() + make_interval(secs => $3), updated_at = now()
		WHERE institute_id = $1 AND holder = $2 AND state = 'running'`, pgUUID(id), holder, secs)
	if err != nil {
		return mapPgError(err)
	}
	if tag.RowsAffected() == 0 {
		return ErrLeaseLost
	}
	return nil
}

// ReleaseProvisioning chiude l'esecuzione di holder con l'esito indicato
// (RunFailed richiede cause; failedStep può essere vuoto se l'errore non è
// di uno step). ErrLeaseLost se il lease non è più suo.
func (r *Repository) ReleaseProvisioning(ctx context.Context, id uuid.UUID, holder string, state RunState, failedStep Step, cause error) error {
	switch state {
	case RunFailed:
		if cause == nil {
			return fmt.Errorf("%w: esito failed senza causa", ErrInvalidInput)
		}
	case RunSucceeded, RunAborted:
		cause, failedStep = nil, ""
	default:
		return fmt.Errorf("%w: esito %q", ErrInvalidInput, state)
	}
	var step *string
	if failedStep != "" {
		s := string(failedStep)
		step = &s
	}
	tag, err := r.db.Exec(ctx, `
		UPDATE provisioning_runs
		SET state = $3, holder = NULL, lease_expires_at = NULL, failed_step = $4,
		    last_error = $5, finished_at = now(), updated_at = now()
		WHERE institute_id = $1 AND holder = $2 AND state = 'running'`,
		pgUUID(id), holder, string(state), step, errorText(cause))
	if err != nil {
		return mapPgError(err)
	}
	if tag.RowsAffected() == 0 {
		return ErrLeaseLost
	}
	return nil
}

// ProvisioningRun restituisce l'ultima esecuzione; ok è false se l'istituto
// non ne ha mai avute.
func (r *Repository) ProvisioningRun(ctx context.Context, id uuid.UUID) (run ProvisioningRun, ok bool, err error) {
	run, err = scanRun(r.db.QueryRow(ctx,
		`SELECT `+runColumns+` FROM provisioning_runs WHERE institute_id = $1`, pgUUID(id)))
	if errors.Is(err, pgx.ErrNoRows) {
		return ProvisioningRun{}, false, nil
	}
	if err != nil {
		return ProvisioningRun{}, false, fmt.Errorf("platform: esecuzione provisioning: %w", err)
	}
	return run, true, nil
}

// EverActive dice se l'istituto è mai stato attivo (storico delle
// transizioni). Un istituto mai attivo non ha dati applicativi: è la
// condizione per le compensazioni che eliminano database e ruolo.
func (r *Repository) EverActive(ctx context.Context, id uuid.UUID) (bool, error) {
	var ever bool
	err := r.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM institute_status_events
		WHERE institute_id = $1 AND to_status = 'active')`, pgUUID(id)).Scan(&ever)
	if err != nil {
		return false, fmt.Errorf("platform: storico stati: %w", err)
	}
	return ever, nil
}

// SetModules sostituisce i moduli acquistati (entitlement) con mods, già
// validati con ValidateCatalogModules o NormalizeModules, e registra la
// modifica nello storico nella stessa transazione. Un istituto archiviato
// non si modifica (ErrInvalidTransition).
func (r *Repository) SetModules(ctx context.Context, id uuid.UUID, mods []string, reason string) (Institute, error) {
	mods, err := NormalizeModules(mods)
	if err != nil {
		return Institute{}, err
	}
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return Institute{}, fmt.Errorf("platform: moduli: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var (
		status string
		before []string
	)
	err = tx.QueryRow(ctx, `SELECT status, modules FROM institutes WHERE id = $1 FOR UPDATE`, pgUUID(id)).Scan(&status, &before)
	if errors.Is(err, pgx.ErrNoRows) {
		return Institute{}, ErrNotFound
	}
	if err != nil {
		return Institute{}, fmt.Errorf("platform: moduli: %w", err)
	}
	if Status(status) == StatusArchived {
		return Institute{}, fmt.Errorf("%w: moduli di un istituto archiviato", ErrInvalidTransition)
	}
	if before == nil {
		before = []string{}
	}
	if slices.Equal(before, mods) {
		return r.getTx(ctx, tx, id)
	}
	inst, err := scanInstitute(tx.QueryRow(ctx, `
		UPDATE institutes SET modules = $2, updated_at = now()
		WHERE id = $1
		RETURNING `+instituteColumns, pgUUID(id), mods))
	if err != nil {
		return Institute{}, mapPgError(err)
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO institute_module_events (institute_id, modules_before, modules_after, reason)
		VALUES ($1, $2, $3, $4)`, pgUUID(id), before, mods, reason); err != nil {
		return Institute{}, fmt.Errorf("platform: storico moduli: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return Institute{}, fmt.Errorf("platform: moduli: %w", mapPgError(err))
	}
	return inst, nil
}

func (r *Repository) getTx(ctx context.Context, tx pgx.Tx, id uuid.UUID) (Institute, error) {
	inst, err := scanInstitute(tx.QueryRow(ctx,
		`SELECT `+instituteColumns+` FROM institutes WHERE id = $1`, pgUUID(id)))
	if err != nil {
		return Institute{}, err
	}
	return inst, tx.Commit(ctx)
}
