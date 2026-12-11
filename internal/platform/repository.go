package platform

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

// ErrStepCompleted: si è tentato di riavviare uno step già riuscito.
var ErrStepCompleted = errors.New("platform: step di provisioning già completato")

// DB è il sottoinsieme di pgx usato dal repository: lo soddisfano
// *pgxpool.Pool, *pgx.Conn e pgx.Tx (le transazioni annidate diventano
// savepoint).
type DB interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	Begin(ctx context.Context) (pgx.Tx, error)
}

// Repository legge e scrive il registro cadenza_platform.
type Repository struct {
	db DB
}

// NewRepository crea un repository sul pool del registro.
func NewRepository(db DB) *Repository { return &Repository{db: db} }

// Codici SQLSTATE gestiti.
const (
	sqlUniqueViolation     = "23505"
	sqlForeignKeyViolation = "23503"
	sqlCheckViolation      = "23514"
)

const instituteColumns = `id, slug, canonical_host, status, timezone, modules, plan,
	db_name, coalesce(db_secret_ref, ''), shard, schema_version, created_at, updated_at`

func pgUUID(id uuid.UUID) pgtype.UUID { return pgtype.UUID{Bytes: id, Valid: true} }

func scanInstitute(row pgx.Row) (Institute, error) {
	var (
		inst   Institute
		id     pgtype.UUID
		status string
	)
	err := row.Scan(&id, &inst.Slug, &inst.CanonicalHost, &status, &inst.Timezone,
		&inst.Modules, &inst.Plan, &inst.DBName, &inst.DBSecretRef, &inst.Shard,
		&inst.SchemaVersion, &inst.CreatedAt, &inst.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Institute{}, ErrNotFound
	}
	if err != nil {
		return Institute{}, fmt.Errorf("platform: lettura istituto: %w", err)
	}
	inst.ID = uuid.UUID(id.Bytes)
	inst.Status = Status(status)
	if inst.Modules == nil {
		inst.Modules = []string{}
	}
	return inst, nil
}

// mapPgError traduce le violazioni di vincolo negli errori sentinella.
func mapPgError(err error) error {
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) {
		return err
	}
	switch pgErr.Code {
	case sqlUniqueViolation:
		switch pgErr.ConstraintName {
		case "institutes_slug_key":
			return fmt.Errorf("%w: %w", ErrSlugTaken, err)
		case "institutes_canonical_host_key":
			return fmt.Errorf("%w: %w", ErrHostTaken, err)
		}
	case sqlForeignKeyViolation:
		return fmt.Errorf("%w: %w", ErrNotFound, err)
	case sqlCheckViolation:
		if pgErr.ConstraintName == "institutes_serviceable_check" {
			return fmt.Errorf("%w: mancano segreto DB o schema: %w", ErrInvalidTransition, err)
		}
		return fmt.Errorf("%w: %w", ErrInvalidInput, err)
	}
	return err
}

// Create registra un nuovo istituto in stato pending. L'id è un UUID v4
// generato qui; il nome del database ne deriva (vedi DDLNamesFor).
func (r *Repository) Create(ctx context.Context, n NewInstitute) (Institute, error) {
	n, err := n.normalize()
	if err != nil {
		return Institute{}, err
	}
	id := uuid.NewV4()
	names, err := DDLNamesFor(id)
	if err != nil {
		return Institute{}, err
	}
	row := r.db.QueryRow(ctx, `
		INSERT INTO institutes (id, slug, canonical_host, status, timezone, modules, plan, db_name, shard)
		VALUES ($1, $2, $3, 'pending', $4, $5, $6, $7, $8)
		RETURNING `+instituteColumns,
		pgUUID(id), n.Slug, n.CanonicalHost, n.Timezone, n.Modules, n.Plan, names.Database, n.Shard)
	inst, err := scanInstitute(row)
	if err != nil {
		return Institute{}, mapPgError(err)
	}
	return inst, nil
}

// Get legge un istituto per id.
func (r *Repository) Get(ctx context.Context, id uuid.UUID) (Institute, error) {
	return scanInstitute(r.db.QueryRow(ctx,
		`SELECT `+instituteColumns+` FROM institutes WHERE id = $1`, pgUUID(id)))
}

// LookupByHost risolve un host di richiesta (anche con porta o maiuscole)
// nell'istituto con quell'host canonico, qualunque sia il suo stato: decidere
// cosa servire a un tenant sospeso o in provisioning spetta al chiamante.
// Un host non valido equivale a uno sconosciuto (ErrNotFound).
func (r *Repository) LookupByHost(ctx context.Context, host string) (Institute, error) {
	h, err := NormalizeHost(host)
	if err != nil {
		return Institute{}, fmt.Errorf("%w: %w", ErrNotFound, err)
	}
	return scanInstitute(r.db.QueryRow(ctx,
		`SELECT `+instituteColumns+` FROM institutes WHERE canonical_host = $1`, h))
}

// ListOptions filtra e pagina List.
type ListOptions struct {
	// Status, se non vuoto, restituisce solo gli istituti in quello stato.
	Status Status
	// AfterSlug è il cursore: restituisce gli slug successivi a questo.
	AfterSlug string
	// Limit massimo di righe (default 100, massimo 1000).
	Limit int
}

// List restituisce gli istituti ordinati per slug.
func (r *Repository) List(ctx context.Context, opt ListOptions) ([]Institute, error) {
	if opt.Status != "" && !opt.Status.Valid() {
		return nil, fmt.Errorf("%w: stato %q", ErrInvalidInput, opt.Status)
	}
	limit := opt.Limit
	if limit <= 0 {
		limit = 100
	}
	limit = min(limit, 1000)
	rows, err := r.db.Query(ctx, `
		SELECT `+instituteColumns+` FROM institutes
		WHERE ($1 = '' OR status = $1) AND slug > $2
		ORDER BY slug
		LIMIT $3`, string(opt.Status), opt.AfterSlug, limit)
	if err != nil {
		return nil, fmt.Errorf("platform: elenco istituti: %w", err)
	}
	defer rows.Close()
	var out []Institute
	for rows.Next() {
		inst, err := scanInstitute(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, inst)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("platform: elenco istituti: %w", err)
	}
	return out, nil
}

// Transition porta l'istituto nello stato to, se la macchina a stati lo
// ammette, e registra l'evento nello storico nella stessa transazione.
// La riga è bloccata (FOR UPDATE): due transizioni concorrenti si serializzano.
func (r *Repository) Transition(ctx context.Context, id uuid.UUID, to Status, reason string) (Institute, error) {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return Institute{}, fmt.Errorf("platform: transizione: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var from string
	err = tx.QueryRow(ctx, `SELECT status FROM institutes WHERE id = $1 FOR UPDATE`, pgUUID(id)).Scan(&from)
	if errors.Is(err, pgx.ErrNoRows) {
		return Institute{}, ErrNotFound
	}
	if err != nil {
		return Institute{}, fmt.Errorf("platform: transizione: %w", err)
	}
	if err := ValidateTransition(Status(from), to); err != nil {
		return Institute{}, err
	}
	inst, err := scanInstitute(tx.QueryRow(ctx, `
		UPDATE institutes SET status = $2, updated_at = now()
		WHERE id = $1
		RETURNING `+instituteColumns, pgUUID(id), string(to)))
	if err != nil {
		return Institute{}, mapPgError(err)
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO institute_status_events (institute_id, from_status, to_status, reason)
		VALUES ($1, $2, $3, $4)`, pgUUID(id), from, string(to), reason); err != nil {
		return Institute{}, fmt.Errorf("platform: storico transizione: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return Institute{}, fmt.Errorf("platform: transizione: %w", mapPgError(err))
	}
	return inst, nil
}

// SetDBSecretRef registra il riferimento al segreto delle credenziali DB del
// tenant. Il valore è un riferimento (es. percorso nel secret store), mai la
// password.
func (r *Repository) SetDBSecretRef(ctx context.Context, id uuid.UUID, ref string) error {
	tag, err := r.db.Exec(ctx,
		`UPDATE institutes SET db_secret_ref = $2, updated_at = now() WHERE id = $1`, pgUUID(id), ref)
	if err != nil {
		return mapPgError(err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// SetCanonicalHost cambia l'host canonico dell'istituto (modalità
// self-hosted: PUBLIC_URL cambiata). L'host passa da NormalizeHost; un host
// già di un altro istituto è ErrHostTaken.
func (r *Repository) SetCanonicalHost(ctx context.Context, id uuid.UUID, host string) error {
	h, err := NormalizeHost(host)
	if err != nil {
		return err
	}
	tag, err := r.db.Exec(ctx,
		`UPDATE institutes SET canonical_host = $2, updated_at = now() WHERE id = $1`, pgUUID(id), h)
	if err != nil {
		return mapPgError(err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// SetSchemaVersion registra la versione Goose applicata al database del tenant.
func (r *Repository) SetSchemaVersion(ctx context.Context, id uuid.UUID, version int64) error {
	tag, err := r.db.Exec(ctx,
		`UPDATE institutes SET schema_version = $2, updated_at = now() WHERE id = $1`, pgUUID(id), version)
	if err != nil {
		return mapPgError(err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// Checkpoints restituisce i checkpoint di provisioning dell'istituto.
func (r *Repository) Checkpoints(ctx context.Context, id uuid.UUID) ([]Checkpoint, error) {
	rows, err := r.db.Query(ctx, `
		SELECT step, state, attempt, coalesce(last_error, ''), started_at, finished_at
		FROM provisioning_checkpoints WHERE institute_id = $1`, pgUUID(id))
	if err != nil {
		return nil, fmt.Errorf("platform: checkpoint: %w", err)
	}
	defer rows.Close()
	var out []Checkpoint
	for rows.Next() {
		c, err := scanCheckpoint(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("platform: checkpoint: %w", err)
	}
	return out, nil
}

func scanCheckpoint(row pgx.Row) (Checkpoint, error) {
	var (
		c           Checkpoint
		step, state string
		finished    pgtype.Timestamptz
	)
	if err := row.Scan(&step, &state, &c.Attempt, &c.LastError, &c.StartedAt, &finished); err != nil {
		return Checkpoint{}, err
	}
	c.Step, c.State = Step(step), StepState(state)
	if finished.Valid {
		c.FinishedAt = finished.Time
	}
	return c, nil
}

// StartStep segna lo step come in corso e incrementa il tentativo. Uno step
// già riuscito non si riavvia (ErrStepCompleted): è il cuore dell'idempotenza.
func (r *Repository) StartStep(ctx context.Context, id uuid.UUID, step Step) (Checkpoint, error) {
	if !step.Valid() {
		return Checkpoint{}, fmt.Errorf("%w: step %q", ErrInvalidInput, step)
	}
	c, err := scanCheckpoint(r.db.QueryRow(ctx, `
		INSERT INTO provisioning_checkpoints (institute_id, step, state, attempt)
		VALUES ($1, $2, 'running', 1)
		ON CONFLICT (institute_id, step) DO UPDATE
		SET state = 'running',
		    attempt = provisioning_checkpoints.attempt + 1,
		    last_error = NULL,
		    started_at = now(),
		    finished_at = NULL,
		    updated_at = now()
		WHERE provisioning_checkpoints.state <> 'succeeded'
		RETURNING step, state, attempt, coalesce(last_error, ''), started_at, finished_at`,
		pgUUID(id), string(step)))
	if errors.Is(err, pgx.ErrNoRows) {
		return Checkpoint{}, fmt.Errorf("%w: %s", ErrStepCompleted, step)
	}
	if err != nil {
		return Checkpoint{}, mapPgError(err)
	}
	return c, nil
}

// maxErrorLen limita il testo d'errore salvato nel checkpoint.
const maxErrorLen = 2000

// errorText prepara il testo di un errore da salvare nel registro: troncato,
// senza NUL e in UTF-8 valido. nil per un errore nil.
func errorText(err error) *string {
	if err == nil {
		return nil
	}
	s := err.Error()
	if s == "" {
		s = "errore senza messaggio"
	}
	if len(s) > maxErrorLen {
		s = s[:maxErrorLen]
	}
	// PostgreSQL rifiuta NUL e UTF-8 non valido (anche da un taglio a metà rune).
	s = strings.ToValidUTF8(strings.ReplaceAll(s, "\x00", ""), "")
	return &s
}

// FinishStep chiude uno step in corso: riuscito se stepErr è nil, altrimenti
// fallito con il messaggio d'errore (troncato).
func (r *Repository) FinishStep(ctx context.Context, id uuid.UUID, step Step, stepErr error) error {
	state, msg := StepSucceeded, (*string)(nil)
	if stepErr != nil {
		state = StepFailed
		msg = errorText(stepErr)
	}
	tag, err := r.db.Exec(ctx, `
		UPDATE provisioning_checkpoints
		SET state = $3, last_error = $4, finished_at = now(), updated_at = now()
		WHERE institute_id = $1 AND step = $2 AND state = 'running'`,
		pgUUID(id), string(step), string(state), msg)
	if err != nil {
		return mapPgError(err)
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("%w: step %s non in corso", ErrInvalidTransition, step)
	}
	return nil
}
