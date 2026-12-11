package main

import (
	"bytes"
	"context"
	"log/slog"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/backup"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/config"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/platform"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/testpg"
)

func TestRipristinaArgomenti(t *testing.T) {
	var out bytes.Buffer
	for _, args := range [][]string{{}, {"-istituto", "x"}, {"-istituto", "x", "-file", "a", "-archivio", "b"}} {
		if err := runRipristina(context.Background(), args, func(string) string { return "" }, &out, slog.Default()); err == nil {
			t.Errorf("%v: accettato", args)
		}
	}
	err := runRipristina(context.Background(), []string{"-istituto", "x", "-file", "a"}, func(string) string { return "" }, &out, slog.Default())
	if err == nil || !strings.Contains(err.Error(), "PLATFORM_DATABASE_URL") {
		t.Fatalf("configurazione mancante: %v", err)
	}
}

// TestIntegrazioneRipristinaComando: registro in uno schema temporaneo
// (search_path nella DSN), istituto attivo con il suo database, backup,
// modifica dei dati, ripristino con il comando: dati di nuovo uguali,
// istituto di nuovo attivo, storico delle transizioni nel registro.
func TestIntegrazioneRipristinaComando(t *testing.T) {
	base := os.Getenv(testpg.EnvURL)
	if base == "" {
		t.Skipf("%s non impostata: test PostgreSQL saltato", testpg.EnvURL)
	}
	ctx := context.Background()
	admin, err := pgx.Connect(ctx, base)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = admin.Close(context.Background()) })
	schema := "ripristina_test_" + uuid.NewV4().String()[:8]
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = admin.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE") })
	u, _ := url.Parse(base)
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	platformURL := u.String()
	ppool, err := pgxpool.New(ctx, platformURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(ppool.Close)
	if _, err := platform.Migrate(ctx, ppool, nil); err != nil {
		t.Fatal(err)
	}
	repo := platform.NewRepository(ppool)

	tu, _ := url.Parse(base)
	tu.Path = "/{db}"
	tmpl := strings.Replace(tu.String(), "%7Bdb%7D", "{db}", 1)
	secrets, err := config.NewDSNTemplateStore(tmpl)
	if err != nil {
		t.Fatal(err)
	}
	inst, err := repo.Create(ctx, platform.NewInstitute{Slug: "monopoli", CanonicalHost: "monopoli.test.local"})
	if err != nil {
		t.Fatal(err)
	}
	ident := pgx.Identifier{inst.DBName}.Sanitize()
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+ident); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = admin.Exec(context.Background(), "DROP DATABASE IF EXISTS "+ident+" WITH (FORCE)") })
	dsn, err := secrets.TenantDSN(ctx, config.DSNTemplateRef(inst.DBName), inst.DBName)
	if err != nil {
		t.Fatal(err)
	}
	tpool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(tpool.Close)
	v, err := platform.MigrateTenant(ctx, tpool, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.SetDBSecretRef(ctx, inst.ID, config.DSNTemplateRef(inst.DBName)); err != nil {
		t.Fatal(err)
	}
	if err := repo.SetSchemaVersion(ctx, inst.ID, v); err != nil {
		t.Fatal(err)
	}
	for _, s := range []platform.Status{platform.StatusProvisioning, platform.StatusMigrating, platform.StatusVerifying, platform.StatusActive} {
		if _, err := repo.Transition(ctx, inst.ID, s, "test"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := tpool.Exec(ctx, `INSERT INTO institutes (id, name, code, "createdAt", "updatedAt") VALUES (1, 'Conservatorio', 'MONO', '2026-01-01', '2026-01-01')`); err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()
	env := map[string]string{
		"PLATFORM_DATABASE_URL": platformURL, "TENANT_DSN_TEMPLATE": tmpl, "BACKUP_DIR": dir, "UPLOADS_DIR": t.TempDir(), "RESTORE_DRAIN": "0",
	}
	getenv := func(k string) string { return env[k] }
	bcfg, err := config.LoadBackup(getenv)
	if err != nil {
		t.Fatal(err)
	}
	svc := &backup.Service{Config: bcfg, DSN: func(context.Context, uuid.UUID) (string, error) { return dsn, nil }}
	conn, err := tpool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	loc, _ := time.LoadLocation("Europe/Rome")
	res, err := svc.Create(ctx, conn, backup.Tenant{ID: inst.ID, Loc: loc}, backup.CreateOptions{Keep: backup.Keep{Daily: 30, Weekly: 12, Monthly: 12}})
	conn.Release()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tpool.Exec(ctx, `UPDATE institutes SET name = 'Modificato'`); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	if err := runRipristina(ctx, []string{"-istituto", "monopoli", "-file", res.File, "-verifica"}, getenv, &out, slog.Default()); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "archivio valido") {
		t.Fatalf("verifica: %s", out.String())
	}
	out.Reset()
	if err := runRipristina(ctx, []string{"-istituto", inst.ID.String(), "-file", res.File}, getenv, &out, slog.Default()); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "ripristino completato") || !strings.Contains(out.String(), "snapshot precedente") {
		t.Fatalf("uscita: %s", out.String())
	}
	tpool.Reset() // le connessioni del pool sono state chiuse dal ripristino
	var name string
	if err := tpool.QueryRow(ctx, `SELECT name FROM institutes WHERE id = 1`).Scan(&name); err != nil || name != "Conservatorio" {
		t.Fatalf("dati dopo il ripristino: %q %v", name, err)
	}
	got, err := repo.Get(ctx, inst.ID)
	if err != nil || got.Status != platform.StatusActive {
		t.Fatalf("istituto dopo il ripristino: %+v %v", got, err)
	}
	var events []string
	rows, err := ppool.Query(ctx, `SELECT to_status || ':' || reason FROM institute_status_events WHERE institute_id = $1 ORDER BY id`, inst.ID)
	if err != nil {
		t.Fatal(err)
	}
	events, err = pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(events, "|")
	if !strings.Contains(joined, "suspended:manutenzione: ripristino di "+res.File) || !strings.HasSuffix(joined, "active:ripristino completato: "+res.File) {
		t.Fatalf("storico delle transizioni: %v", events)
	}
	if err := runRipristina(ctx, []string{"-istituto", "inesistente", "-file", res.File}, getenv, &out, slog.Default()); err == nil {
		t.Fatal("istituto inesistente accettato")
	}
}
