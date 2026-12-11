// Package testpg crea database PostgreSQL temporanei per i test d'integrazione.
//
// I test girano solo se è impostata CADENZA_TEST_DATABASE_URL (in CI c'è un
// servizio Postgres 18 (la versione di produzione); in locale un cluster qualsiasi su cui l'utente può
// fare CREATE DATABASE), altrimenti vengono saltati.
package testpg

import (
	"context"
	"os"
	"testing"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/platform"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/tenancy"
)

// EnvURL è la variabile con il DSN del server Postgres dei test.
const EnvURL = "CADENZA_TEST_DATABASE_URL"

// TenantDB crea un database vuoto, gli applica le migrazioni dei tenant (lo
// schema della 1.x) e restituisce un pool collegato. Il database viene
// eliminato a fine test. Salta il test se EnvURL non è impostata.
func TenantDB(t testing.TB) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv(EnvURL)
	if dsn == "" {
		t.Skipf("%s non impostata: test PostgreSQL saltato", EnvURL)
	}
	ctx := context.Background()
	admin, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("testpg: connessione: %v", err)
	}
	name := "tenant_test_" + uuid.NewV4().String()[:8]
	ident := pgx.Identifier{name}.Sanitize()
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+ident); err != nil {
		_ = admin.Close(ctx)
		t.Fatalf("testpg: create database: %v", err)
	}
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.Database = name
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		pool.Close()
		_, _ = admin.Exec(context.Background(), "DROP DATABASE IF EXISTS "+ident+" WITH (FORCE)")
		_ = admin.Close(context.Background())
	})
	if _, err := platform.MigrateTenant(ctx, pool, nil); err != nil {
		t.Fatalf("testpg: migrazioni tenant: %v", err)
	}
	return pool
}

// EntitledTenantID è l'id dell'istituto messo da WithEntitledTenant (le
// cartelle per istituto dei test stanno sotto questo nome).
const EntitledTenantID = "00000000-0000-4000-8000-0000000000e2"

// entitledTenant è l'istituto di prova dei test delle rotte: attivo e con
// tutto il catalogo dei moduli acquistato, come quello di cadenza-dev
// bootstrap.
var entitledTenant = func() tenancy.Tenant {
	t, err := tenancy.New(tenancy.Spec{
		ID:      EntitledTenantID,
		Slug:    "test",
		Status:  tenancy.StatusActive,
		Modules: tenancy.EntitlementKeys(),
	})
	if err != nil {
		panic("testpg: tenant di prova: " + err.Error())
	}
	return t
}()

// WithEntitledTenant mette nel contesto un istituto con tutti i moduli
// acquistati, se non ce n'è già uno: le guardie dei moduli
// (tenancy.ModuleEnabledInContext) senza tenant restano chiuse.
func WithEntitledTenant(ctx context.Context) context.Context {
	if _, ok := tenancy.FromContext(ctx); ok {
		return ctx
	}
	return tenancy.NewContext(ctx, entitledTenant)
}
