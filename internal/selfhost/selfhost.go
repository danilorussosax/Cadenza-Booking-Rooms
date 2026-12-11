// Package selfhost è la modalità a istituto singolo (CADENZA_MODE=selfhost):
// il conservatorio installa Cadenza sul proprio server con Docker Compose.
// Stesso codice della modalità saas; qui stanno solo i passi propri
// dell'installazione:
//
//   - Setup (comando «cadenza setup»): crea registro e database
//     dell'istituto sullo stesso PostgreSQL, applica le migrazioni, registra
//     l'istituto con l'host di PUBLIC_URL e tutti i moduli, carica i dati
//     iniziali e crea il primo amministratore. Idempotente.
//   - Reconcile (avvio del core): riallinea il registro alla configurazione
//     (host di PUBLIC_URL, tutti i moduli) e applica le migrazioni mancanti
//     al database dell'istituto, così un aggiornamento dell'immagine basta a
//     portare lo schema alla versione nuova. Le migrazioni usano un advisory
//     lock (platform.Migrate, platform.MigrateTenant): due processi avviati
//     insieme non le applicano due volte.
//   - Import1x (comando «cadenza import-1x»): carica un backup della 1.x nel
//     database dell'istituto con il ripristino esistente (backup.Restorer,
//     dump controllato dallo sqlguard) e copia i file caricati nella
//     cartella dell'istituto.
//
// La risoluzione dell'istituto dall'host (tenancy.SingleHostDomain) e
// l'entitlement completo (tenancy.FullEntitlement) stanno in tenancy; la
// configurazione in config (LoadMode, LoadSelfHost).
package selfhost

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/config"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/platform"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/tenancy"
)

// ErrNotSetUp indica che l'istituto non è ancora registrato: va eseguito
// «cadenza setup».
var ErrNotSetUp = errors.New("selfhost: istituto non configurato, eseguire «cadenza setup»")

// Find cerca l'istituto con lo slug dato; ErrNotSetUp se non c'è.
func Find(ctx context.Context, repo *platform.Repository, slug string) (platform.Institute, error) {
	after := ""
	for {
		page, err := repo.List(ctx, platform.ListOptions{AfterSlug: after, Limit: 1000})
		if err != nil {
			return platform.Institute{}, err
		}
		for _, inst := range page {
			if inst.Slug == slug {
				return inst, nil
			}
		}
		if len(page) < 1000 {
			return platform.Institute{}, ErrNotSetUp
		}
		after = page[len(page)-1].Slug
	}
}

// ReconcileOptions configura Reconcile.
type ReconcileOptions struct {
	Repo     *platform.Repository
	Secrets  config.SecretStore
	SelfHost config.SelfHost
	Log      *slog.Logger
}

// ReconcileResult descrive cosa è stato riallineato.
type ReconcileResult struct {
	Institute     platform.Institute
	HostChanged   bool
	ModulesSynced bool
	SchemaVersion int64
}

// Reconcile riallinea il registro alla configurazione e migra il database
// dell'istituto. Lo chiama il core all'avvio in modalità selfhost (e il
// setup alla fine): un cambio di PUBLIC_URL o un'immagine nuova si
// applicano con un semplice riavvio. ErrNotSetUp se manca l'istituto.
func Reconcile(ctx context.Context, o ReconcileOptions) (ReconcileResult, error) {
	var res ReconcileResult
	log := o.Log
	if log == nil {
		log = slog.Default()
	}
	sh := o.SelfHost
	if sh.Host == "" || sh.Slug == "" {
		return res, errors.New("selfhost: configurazione mancante (PUBLIC_URL)")
	}
	inst, err := Find(ctx, o.Repo, sh.Slug)
	if err != nil {
		return res, err
	}
	if inst.Status == platform.StatusArchived {
		return res, fmt.Errorf("selfhost: l'istituto %q è archiviato", inst.Slug)
	}
	if inst.CanonicalHost != sh.Host {
		if err := o.Repo.SetCanonicalHost(ctx, inst.ID, sh.Host); err != nil {
			return res, fmt.Errorf("selfhost: host dell'istituto: %w", err)
		}
		log.Info("host dell'istituto aggiornato da PUBLIC_URL", "da", inst.CanonicalHost, "a", sh.Host)
		inst.CanonicalHost = sh.Host
		res.HostChanged = true
	}
	if all := tenancy.EntitlementKeys(); !slices.Equal(inst.Modules, all) {
		updated, err := o.Repo.SetModules(ctx, inst.ID, all, "selfhost: tutti i moduli")
		if err != nil {
			return res, fmt.Errorf("selfhost: moduli: %w", err)
		}
		inst = updated
		res.ModulesSynced = true
	}
	res.SchemaVersion = inst.SchemaVersion
	// Solo un istituto attivo: uno sospeso è in manutenzione (ripristino in
	// corso), e il ripristino applica le migrazioni da sé.
	if inst.DBSecretRef != "" && inst.Status == platform.StatusActive {
		v, err := MigrateInstitute(ctx, o.Repo, o.Secrets, inst, log)
		if err != nil {
			return res, err
		}
		res.SchemaVersion = v
		inst.SchemaVersion = v
	}
	res.Institute = inst
	return res, nil
}

// MigrateInstitute applica le migrazioni mancanti al database dell'istituto
// e registra la versione raggiunta nel registro.
func MigrateInstitute(ctx context.Context, repo *platform.Repository, secrets config.SecretStore, inst platform.Institute, log *slog.Logger) (int64, error) {
	dsn, err := secrets.TenantDSN(ctx, inst.DBSecretRef, inst.DBName)
	if err != nil {
		return 0, err
	}
	pcfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return 0, errors.New("selfhost: DSN dell'istituto non valida")
	}
	pcfg.MaxConns = 2
	pool, err := pgxpool.NewWithConfig(ctx, pcfg)
	if err != nil {
		return 0, fmt.Errorf("selfhost: pool dell'istituto: %w", err)
	}
	defer pool.Close()
	v, err := platform.MigrateTenant(ctx, pool, log)
	if err != nil {
		return 0, err
	}
	if v != inst.SchemaVersion {
		if err := repo.SetSchemaVersion(ctx, inst.ID, v); err != nil {
			return 0, fmt.Errorf("selfhost: versione schema: %w", err)
		}
		log.Info("database dell'istituto migrato", "da", inst.SchemaVersion, "a", v)
	}
	return v, nil
}

// AdminConn apre la connessione di manutenzione per CREATE DATABASE:
// adminURL se indicata, altrimenti la DSN del registro sul database postgres.
func AdminConn(ctx context.Context, adminURL string, platformCfg *pgx.ConnConfig) (*pgx.Conn, error) {
	var cfg *pgx.ConnConfig
	if adminURL != "" {
		c, err := pgx.ParseConfig(adminURL)
		if err != nil {
			return nil, errors.New("DSN di manutenzione non valida")
		}
		cfg = c
	} else {
		cfg = platformCfg.Copy()
		cfg.Database = "postgres"
	}
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("connessione di manutenzione: %w", err)
	}
	return conn, nil
}

// sqlDuplicateDatabase è il SQLSTATE di CREATE DATABASE su un nome esistente.
const sqlDuplicateDatabase = "42P04"

// EnsureDatabase crea il database se manca. Il nome arriva dal registro o
// dalla DSN, ed è comunque quotato.
func EnsureDatabase(ctx context.Context, admin *pgx.Conn, name string, log *slog.Logger) error {
	if name == "" {
		return errors.New("nome del database mancante")
	}
	var exists bool
	if err := admin.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_database WHERE datname = $1)`, name).Scan(&exists); err != nil {
		return fmt.Errorf("controllo database %s: %w", name, err)
	}
	if exists {
		return nil
	}
	_, err := admin.Exec(ctx, "CREATE DATABASE "+pgx.Identifier{name}.Sanitize())
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == sqlDuplicateDatabase {
		return nil // creato in parallelo da un altro processo
	}
	if err != nil {
		return fmt.Errorf("creazione database %s: %w", name, err)
	}
	if log != nil {
		log.Info("database creato", "database", name)
	}
	return nil
}

// Activate porta l'istituto in stato attivo seguendo le transizioni ammesse
// (pending → provisioning → migrating → verifying → active; suspended →
// active).
func Activate(ctx context.Context, repo *platform.Repository, id uuid.UUID, from platform.Status, reason string) error {
	next := map[platform.Status]platform.Status{
		platform.StatusPending:      platform.StatusProvisioning,
		platform.StatusProvisioning: platform.StatusMigrating,
		platform.StatusMigrating:    platform.StatusVerifying,
		platform.StatusVerifying:    platform.StatusActive,
		platform.StatusSuspended:    platform.StatusActive,
	}
	for s := from; s != platform.StatusActive; {
		to, ok := next[s]
		if !ok {
			return fmt.Errorf("nessuna transizione da %s verso active", s)
		}
		inst, err := repo.Transition(ctx, id, to, reason)
		if err != nil {
			return fmt.Errorf("transizione %s → %s: %w", s, to, err)
		}
		s = inst.Status
	}
	return nil
}
