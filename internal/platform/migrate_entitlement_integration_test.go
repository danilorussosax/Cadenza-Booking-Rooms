package platform

import (
	"context"
	"os"
	"slices"
	"testing"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	platformmigrations "github.com/danilorussosax/Cadenza-Booking-Rooms/migrations/platform"
)

// La 00002 è compatibile con i registri esistenti: gli istituti già
// registrati (anche senza moduli o con moduli parziali) ricevono tutto il
// catalogo, perché prima nessuna guardia leggeva institutes.modules.
func TestIntegrazioneMigrazioneEntitlement(t *testing.T) {
	dsn := os.Getenv(testDBEnv)
	if dsn == "" {
		t.Skipf("%s non impostata: test PostgreSQL saltato", testDBEnv)
	}
	ctx := t.Context()
	admin, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	schema := "platform_mig_test_" + uuid.NewV4().String()[:8]
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+pgx.Identifier{schema}.Sanitize()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = admin.Exec(context.Background(), "DROP SCHEMA "+pgx.Identifier{schema}.Sanitize()+" CASCADE")
		_ = admin.Close(context.Background())
	})
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)

	db := stdlib.OpenDBFromPool(pool)
	t.Cleanup(func() { _ = db.Close() })
	p, err := goose.NewProvider(goose.DialectPostgres, db, platformmigrations.FS, goose.WithDisableGlobalRegistry(true))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 1); err != nil {
		t.Fatal(err)
	}
	repo := NewRepository(pool)
	vuoto, err := repo.Create(ctx, NewInstitute{Slug: "vuoto", CanonicalHost: "vuoto.cadenza.it", Modules: []string{}})
	if err != nil {
		t.Fatal(err)
	}
	parziale, err := repo.Create(ctx, NewInstitute{Slug: "parziale", CanonicalHost: "parziale.cadenza.it",
		Modules: []string{"prestiti", "extra_modulo"}})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(vuoto.Modules, []string{}) {
		t.Fatalf("prima della migrazione: %v", vuoto.Modules)
	}

	if _, err := Migrate(ctx, pool, nil); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[uuid.UUID][]string{
		vuoto.ID:    {"monte_ore", "prestiti"},
		parziale.ID: {"extra_modulo", "monte_ore", "prestiti"},
	} {
		got, err := repo.Get(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(got.Modules, want) {
			t.Errorf("moduli dopo la migrazione %v, attesi %v", got.Modules, want)
		}
	}
	// Default della colonna per gli inserimenti a mano.
	var def []string
	if err := pool.QueryRow(ctx, `INSERT INTO institutes (id, slug, canonical_host, db_name)
		VALUES ('11111111-1111-4111-8111-111111111111', 'manuale', 'manuale.cadenza.it',
		        'cadenza_11111111111141118111111111111111')
		RETURNING modules`).Scan(&def); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(def, []string{"monte_ore", "prestiti"}) {
		t.Fatalf("default della colonna %v", def)
	}
	// Il Down della 00002 torna alla 00001 senza errori.
	if _, err := p.DownTo(ctx, 1); err != nil {
		t.Fatalf("down: %v", err)
	}
}
