package platform

import (
	"context"
	"fmt"
	"io/fs"
	"log/slog"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/lock"

	platformmigrations "github.com/danilorussosax/Cadenza-Booking-Rooms/migrations/platform"
	tenantmigrations "github.com/danilorussosax/Cadenza-Booking-Rooms/migrations/tenant"
)

// Migrate applica al registro le migrazioni Goose incorporate e restituisce
// la versione raggiunta. Usa un advisory lock di sessione: più processi
// avviati insieme non applicano due volte la stessa migrazione.
// log può essere nil.
func Migrate(ctx context.Context, pool *pgxpool.Pool, log *slog.Logger) (int64, error) {
	return migrateFS(ctx, pool, platformmigrations.FS, log, "platform")
}

// MigrateTenant applica al database di un istituto (cadenza_<id>) le
// migrazioni dei tenant e restituisce la versione raggiunta, da salvare in
// institutes.schema_version. Stesse garanzie di Migrate. È il passo
// StepMigrateSchema del provisioning e degli aggiornamenti di versione.
func MigrateTenant(ctx context.Context, pool *pgxpool.Pool, log *slog.Logger) (int64, error) {
	return migrateFS(ctx, pool, tenantmigrations.FS, log, "tenant")
}

func migrateFS(ctx context.Context, pool *pgxpool.Pool, fsys fs.FS, log *slog.Logger, label string) (int64, error) {
	db := stdlib.OpenDBFromPool(pool)
	defer func() { _ = db.Close() }()

	locker, err := lock.NewPostgresSessionLocker()
	if err != nil {
		return 0, fmt.Errorf("%s: lock migrazioni: %w", label, err)
	}
	opts := []goose.ProviderOption{
		goose.WithSessionLocker(locker),
		// Niente registro globale: solo le migrazioni SQL di questo FS.
		goose.WithDisableGlobalRegistry(true),
	}
	if log != nil {
		opts = append(opts, goose.WithSlog(log.With("migrazioni", label)))
	}
	p, err := goose.NewProvider(goose.DialectPostgres, db, fsys, opts...)
	if err != nil {
		return 0, fmt.Errorf("%s: provider migrazioni: %w", label, err)
	}
	if _, err := p.Up(ctx); err != nil {
		return 0, fmt.Errorf("%s: migrazioni: %w", label, err)
	}
	v, err := p.GetDBVersion(ctx)
	if err != nil {
		return 0, fmt.Errorf("%s: versione schema: %w", label, err)
	}
	return v, nil
}
