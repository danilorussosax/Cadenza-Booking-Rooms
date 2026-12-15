package platform

import (
	"context"
	"os"
	"testing"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Lo schema di base dei tenant (migrations/tenant/00001) deve applicarsi su un
// database vuoto, contenere ciò che la 1.x crea (45 tabelle, il vincolo
// EXCLUDE anti-sovrapposizione) e non rifare nulla al secondo giro.
func TestIntegrazioneSchemaTenant(t *testing.T) {
	dsn := os.Getenv(testDBEnv)
	if dsn == "" {
		t.Skipf("%s non impostata: test PostgreSQL saltato", testDBEnv)
	}
	ctx := t.Context()
	admin, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("connessione: %v", err)
	}
	dbName := "tenant_test_" + uuid.NewV4().String()[:8]
	ident := pgx.Identifier{dbName}.Sanitize()
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+ident); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = admin.Exec(context.Background(), "DROP DATABASE IF EXISTS "+ident+" WITH (FORCE)")
		_ = admin.Close(context.Background())
	})

	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.Database = dbName
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	v1, err := MigrateTenant(ctx, pool, nil)
	if err != nil {
		t.Fatalf("prima applicazione: %v", err)
	}
	if v1 < 1 {
		t.Fatalf("versione = %d, attesa >= 1", v1)
	}
	v2, err := MigrateTenant(ctx, pool, nil)
	if err != nil || v2 != v1 {
		t.Fatalf("seconda applicazione: versione %d (prima %d), err %v", v2, v1, err)
	}

	var tables int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM information_schema.tables
		WHERE table_schema = 'public' AND table_type = 'BASE TABLE' AND table_name <> 'goose_db_version'`).Scan(&tables); err != nil {
		t.Fatal(err)
	}
	// 45 della 1.x + 4 dei ruoli configurabili (00004: access_roles,
	// access_role_perms, access_user_roles; 00005: access_group_roles).
	if tables != 49 {
		t.Errorf("tabelle = %d, attese 49 (45 della 1.x + 4 dei ruoli)", tables)
	}
	var def string
	if err := pool.QueryRow(ctx, `SELECT pg_get_constraintdef(oid) FROM pg_constraint
		WHERE conname = 'bookings_no_overlap'`).Scan(&def); err != nil {
		t.Fatalf("vincolo bookings_no_overlap assente: %v", err)
	}
	t.Logf("bookings_no_overlap: %s", def)
}
