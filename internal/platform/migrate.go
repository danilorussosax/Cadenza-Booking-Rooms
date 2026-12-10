package platform

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/lock"

	platformmigrations "github.com/danilorussosax/Cadenza-Booking-Rooms/migrations/platform"
)

// Migrate applica al registro le migrazioni Goose incorporate e restituisce
// la versione raggiunta. Usa un advisory lock di sessione: più processi
// avviati insieme non applicano due volte la stessa migrazione.
// log può essere nil.
func Migrate(ctx context.Context, pool *pgxpool.Pool, log *slog.Logger) (int64, error) {
	db := stdlib.OpenDBFromPool(pool)
	defer func() { _ = db.Close() }()

	locker, err := lock.NewPostgresSessionLocker()
	if err != nil {
		return 0, fmt.Errorf("platform: lock migrazioni: %w", err)
	}
	opts := []goose.ProviderOption{
		goose.WithSessionLocker(locker),
		// Niente registro globale: solo le migrazioni SQL di questo FS.
		goose.WithDisableGlobalRegistry(true),
	}
	if log != nil {
		opts = append(opts, goose.WithSlog(log))
	}
	p, err := goose.NewProvider(goose.DialectPostgres, db, platformmigrations.FS, opts...)
	if err != nil {
		return 0, fmt.Errorf("platform: provider migrazioni: %w", err)
	}
	if _, err := p.Up(ctx); err != nil {
		return 0, fmt.Errorf("platform: migrazioni: %w", err)
	}
	v, err := p.GetDBVersion(ctx)
	if err != nil {
		return 0, fmt.Errorf("platform: versione schema: %w", err)
	}
	return v, nil
}
