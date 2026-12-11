package provisioning

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"strconv"
	"strings"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/config"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/platform"
	tenantmigrations "github.com/danilorussosax/Cadenza-Booking-Rooms/migrations/tenant"
)

// Credentials decide con quali credenziali i processi applicativi si
// collegano al database di un istituto.
type Credentials interface {
	// Ref restituisce il riferimento al segreto da salvare in
	// institutes.db_secret_ref. Idempotente: stesso istituto, stesso
	// riferimento.
	Ref(ctx context.Context, inst platform.Institute) (string, error)
	// TenantDSN risolve il riferimento nella DSN (config.SecretStore). La
	// DSN contiene credenziali: mai nei log né negli errori.
	TenantDSN(ctx context.Context, ref, dbName string) (string, error)
	// LoginRole è l'utente PostgreSQL delle DSN restituite: riceve
	// l'appartenenza al ruolo del tenant, proprietario del database. Vuoto =
	// nessuna concessione (l'utente ha già i diritti, es. superutente).
	LoginRole() string
}

// DSNTemplateCredentials adatta config.DSNTemplateStore (archivio
// provvisorio, credenziali condivise fra gli istituti) a Credentials.
type DSNTemplateCredentials struct {
	store *config.DSNTemplateStore
	login string
}

// NewDSNTemplateCredentials costruisce le credenziali dal modello
// TENANT_DSN_TEMPLATE. L'utente del modello diventa membro del ruolo di ogni
// tenant.
func NewDSNTemplateCredentials(template string) (*DSNTemplateCredentials, error) {
	store, err := config.NewDSNTemplateStore(template)
	if err != nil {
		return nil, err
	}
	cfg, err := pgx.ParseConfig(strings.ReplaceAll(template, "{db}", "cadenza_00000000000000000000000000000001"))
	if err != nil {
		return nil, errors.New("provisioning: modello di DSN non valido")
	}
	return &DSNTemplateCredentials{store: store, login: cfg.User}, nil
}

// Ref implementa Credentials.
func (c *DSNTemplateCredentials) Ref(_ context.Context, inst platform.Institute) (string, error) {
	return config.DSNTemplateRef(inst.DBName), nil
}

// TenantDSN implementa Credentials.
func (c *DSNTemplateCredentials) TenantDSN(ctx context.Context, ref, dbName string) (string, error) {
	return c.store.TenantDSN(ctx, ref, dbName)
}

// LoginRole implementa Credentials.
func (c *DSNTemplateCredentials) LoginRole() string { return c.login }

// Registry è la parte del registro che gli step aggiornano.
// *platform.Repository la soddisfa.
type Registry interface {
	SetDBSecretRef(ctx context.Context, id uuid.UUID, ref string) error
	SetSchemaVersion(ctx context.Context, id uuid.UUID, version int64) error
}

// Runner esegue gli step del provisioning su PostgreSQL e implementa
// platform.StepRunner. Ogni step controlla lo stato e fa solo ciò che manca.
//
// Admin è un pool sul database di manutenzione dello stesso cluster (di
// solito "postgres") con i diritti CREATEROLE e CREATEDB, e il diritto di
// agire come i ruoli che crea (superutente, oppure createrole_self_grant =
// 'set, inherit'). I nomi DDL vengono solo dall'UUID (platform.DDLNamesFor).
type Runner struct {
	Admin       *pgxpool.Pool
	Registry    Registry
	Credentials Credentials
	// Log; nil = slog.Default().
	Log *slog.Logger
}

var _ platform.StepRunner = (*Runner)(nil)

// SQLSTATE gestiti.
const (
	sqlDuplicateObject   = "42710"
	sqlDuplicateDatabase = "42P04"
)

func pgCode(err error) string {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.Code
	}
	return ""
}

func (r *Runner) log() *slog.Logger {
	if r.Log != nil {
		return r.Log
	}
	return slog.Default()
}

// RunStep implementa platform.StepRunner.
func (r *Runner) RunStep(ctx context.Context, inst platform.Institute, step platform.Step) error {
	names, err := inst.DDLNames()
	if err != nil {
		return err
	}
	if names.Database != inst.DBName {
		return fmt.Errorf("provisioning: db_name %q non corrisponde all'id", inst.DBName)
	}
	switch step {
	case platform.StepCreateRole:
		return r.createRole(ctx, inst, names)
	case platform.StepCreateDatabase:
		return r.createDatabase(ctx, names)
	case platform.StepConfigureDatabase:
		return r.configureDatabase(ctx, names)
	case platform.StepMigrateSchema:
		return r.migrateSchema(ctx, inst)
	case platform.StepVerify:
		return r.verify(ctx, inst, names)
	}
	return fmt.Errorf("provisioning: step %q sconosciuto", step)
}

// createRole crea il ruolo del tenant (NOLOGIN: proprietario del database),
// concede l'appartenenza all'utente delle DSN e registra il riferimento al
// segreto.
func (r *Runner) createRole(ctx context.Context, inst platform.Institute, n platform.DDLNames) error {
	var exists bool
	if err := r.Admin.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = $1)`, n.Role).Scan(&exists); err != nil {
		return fmt.Errorf("controllo ruolo: %w", err)
	}
	if !exists {
		_, err := r.Admin.Exec(ctx, "CREATE ROLE "+n.QuotedRole()+" NOLOGIN")
		if err != nil && pgCode(err) != sqlDuplicateObject {
			return fmt.Errorf("creazione ruolo: %w", err)
		}
		r.log().Info("ruolo del tenant creato", "istituto", inst.ID, "ruolo", n.Role)
	}
	if login := r.Credentials.LoginRole(); login != "" && login != n.Role {
		// Concedere un'appartenenza già presente è solo un avviso.
		if _, err := r.Admin.Exec(ctx, "GRANT "+n.QuotedRole()+" TO "+pgx.Identifier{login}.Sanitize()); err != nil {
			return fmt.Errorf("appartenenza al ruolo: %w", err)
		}
	}
	ref, err := r.Credentials.Ref(ctx, inst)
	if err != nil {
		return err
	}
	if ref != inst.DBSecretRef {
		return r.Registry.SetDBSecretRef(ctx, inst.ID, ref)
	}
	return nil
}

// createDatabase crea il database con proprietario il ruolo del tenant. Un
// database con lo stesso nome ma un altro proprietario non viene adottato.
func (r *Runner) createDatabase(ctx context.Context, n platform.DDLNames) error {
	owner, err := r.databaseOwner(ctx, n.Database)
	if err != nil {
		return err
	}
	if owner == "" {
		_, err := r.Admin.Exec(ctx, "CREATE DATABASE "+n.QuotedDatabase()+
			" OWNER "+n.QuotedRole()+" TEMPLATE template0 ENCODING 'UTF8'")
		if err != nil && pgCode(err) != sqlDuplicateDatabase {
			return fmt.Errorf("creazione database: %w", err)
		}
		if owner, err = r.databaseOwner(ctx, n.Database); err != nil {
			return err
		}
	}
	if owner != n.Role {
		return fmt.Errorf("il database %s esiste con proprietario %q invece di %s", n.Database, owner, n.Role)
	}
	return nil
}

// databaseOwner restituisce il proprietario del database, "" se non esiste.
func (r *Runner) databaseOwner(ctx context.Context, db string) (string, error) {
	var owner string
	err := r.Admin.QueryRow(ctx, `SELECT pg_get_userbyid(datdba) FROM pg_database WHERE datname = $1`, db).Scan(&owner)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("controllo database: %w", err)
	}
	return owner, nil
}

// configureDatabase chiude il database agli altri ruoli e prepara le
// estensioni che le migrazioni usano. REVOKE e GRANT ripetuti non hanno
// effetto.
func (r *Runner) configureDatabase(ctx context.Context, n platform.DDLNames) error {
	stmts := []string{
		"REVOKE ALL ON DATABASE " + n.QuotedDatabase() + " FROM PUBLIC",
		"GRANT CONNECT, TEMPORARY ON DATABASE " + n.QuotedDatabase() + " TO " + n.QuotedRole(),
	}
	for _, s := range stmts {
		if _, err := r.Admin.Exec(ctx, s); err != nil {
			return fmt.Errorf("configurazione database: %w", err)
		}
	}
	conn, err := r.adminConnTo(ctx, n.Database)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close(context.WithoutCancel(ctx)) }()
	for _, s := range []string{
		"REVOKE CREATE ON SCHEMA public FROM PUBLIC",
		"CREATE EXTENSION IF NOT EXISTS btree_gist WITH SCHEMA public",
	} {
		if _, err := conn.Exec(ctx, s); err != nil {
			return fmt.Errorf("configurazione schema: %w", err)
		}
	}
	return nil
}

// adminConnTo apre una connessione di manutenzione sul database del tenant.
func (r *Runner) adminConnTo(ctx context.Context, db string) (*pgx.Conn, error) {
	cfg := r.Admin.Config().ConnConfig.Copy()
	cfg.Database = db
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("connessione di manutenzione a %s: %w", db, err)
	}
	return conn, nil
}

// tenantPool apre un pool piccolo sul database del tenant con le credenziali
// applicative, le stesse che useranno core e worker.
func (r *Runner) tenantPool(ctx context.Context, inst platform.Institute) (*pgxpool.Pool, error) {
	dsn, err := r.Credentials.TenantDSN(ctx, inst.DBSecretRef, inst.DBName)
	if err != nil {
		return nil, err
	}
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		// Il messaggio può contenere la DSN: non propagarlo.
		return nil, errors.New("DSN del tenant non valida")
	}
	cfg.MaxConns = 2
	p, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("pool del tenant: %w", err)
	}
	return p, nil
}

// migrateSchema applica le migrazioni Goose del tenant e registra la versione.
func (r *Runner) migrateSchema(ctx context.Context, inst platform.Institute) error {
	pool, err := r.tenantPool(ctx, inst)
	if err != nil {
		return err
	}
	defer pool.Close()
	v, err := platform.MigrateTenant(ctx, pool, r.log())
	if err != nil {
		return err
	}
	if v != inst.SchemaVersion {
		return r.Registry.SetSchemaVersion(ctx, inst.ID, v)
	}
	return nil
}

// verify controlla, con le credenziali applicative, che il database sia
// quello dell'istituto, alla versione più recente, con il vincolo
// anti-sovrapposizione, e che nessun altro ruolo possa collegarsi.
func (r *Runner) verify(ctx context.Context, inst platform.Institute, n platform.DDLNames) error {
	want, err := LatestTenantVersion()
	if err != nil {
		return err
	}
	if inst.SchemaVersion != want {
		return fmt.Errorf("verifica: schema_version %d nel registro, attesa %d", inst.SchemaVersion, want)
	}
	if inst.DBSecretRef == "" {
		return errors.New("verifica: riferimento al segreto mancante")
	}
	pool, err := r.tenantPool(ctx, inst)
	if err != nil {
		return err
	}
	defer pool.Close()

	var (
		current       string
		applied       int64
		overlap       bool
		publicConnect bool
		owner         string
	)
	err = pool.QueryRow(ctx, `
		SELECT current_database(),
		       (SELECT coalesce(max(version_id), 0) FROM goose_db_version WHERE is_applied),
		       EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'bookings_no_overlap' AND contype = 'x'),
		       has_database_privilege('public', current_database(), 'CONNECT'),
		       (SELECT pg_get_userbyid(datdba) FROM pg_database WHERE datname = current_database())`,
	).Scan(&current, &applied, &overlap, &publicConnect, &owner)
	if err != nil {
		return fmt.Errorf("verifica: %w", err)
	}
	switch {
	case current != n.Database:
		return fmt.Errorf("verifica: la DSN porta a %q invece di %s", current, n.Database)
	case applied != want:
		return fmt.Errorf("verifica: versione applicata %d, attesa %d", applied, want)
	case !overlap:
		return errors.New("verifica: vincolo bookings_no_overlap assente")
	case publicConnect:
		return errors.New("verifica: PUBLIC può ancora collegarsi al database")
	case owner != n.Role:
		return fmt.Errorf("verifica: proprietario %q invece di %s", owner, n.Role)
	}
	return nil
}

// Compensate annulla gli effetti del provisioning: elimina il database
// (chiudendo le connessioni aperte) e il ruolo del tenant. È distruttiva:
// la chiama solo Service.Abandon, per istituti mai stati attivi.
// Idempotente.
func (r *Runner) Compensate(ctx context.Context, inst platform.Institute) error {
	n, err := inst.DDLNames()
	if err != nil {
		return err
	}
	if _, err := r.Admin.Exec(ctx, "DROP DATABASE IF EXISTS "+n.QuotedDatabase()+" WITH (FORCE)"); err != nil {
		return fmt.Errorf("compensazione: eliminazione database: %w", err)
	}
	if _, err := r.Admin.Exec(ctx, "DROP ROLE IF EXISTS "+n.QuotedRole()); err != nil {
		return fmt.Errorf("compensazione: eliminazione ruolo: %w", err)
	}
	r.log().Warn("provisioning compensato: database e ruolo eliminati", "istituto", inst.ID, "database", n.Database)
	return nil
}

// LatestTenantVersion è la versione più alta fra le migrazioni dei tenant
// incorporate nel binario: quella che un istituto attivo deve avere.
func LatestTenantVersion() (int64, error) {
	entries, err := fs.Glob(tenantmigrations.FS, "*.sql")
	if err != nil {
		return 0, err
	}
	var latest int64
	for _, e := range entries {
		prefix, _, ok := strings.Cut(e, "_")
		if !ok {
			continue
		}
		v, err := strconv.ParseInt(prefix, 10, 64)
		if err != nil {
			continue
		}
		latest = max(latest, v)
	}
	if latest == 0 {
		return 0, errors.New("provisioning: nessuna migrazione dei tenant incorporata")
	}
	return latest, nil
}
