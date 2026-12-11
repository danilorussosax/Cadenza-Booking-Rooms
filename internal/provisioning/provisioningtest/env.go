// Package provisioningtest prepara un ambiente PostgreSQL reale per i test
// del provisioning e del control-plane: un registro cadenza_platform
// temporaneo, il pool di manutenzione e l'esecutore degli step. Alla fine
// del test elimina il registro e i database e i ruoli degli istituti creati.
//
// Usa CADENZA_TEST_DATABASE_URL (vedi internal/testpg); senza, salta il test.
// L'utente della DSN deve poter creare database e ruoli.
package provisioningtest

import (
	"context"
	"log/slog"
	"net/url"
	"os"
	"strings"
	"testing"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/platform"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/provisioning"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/testpg"
)

// Env è l'ambiente di un test.
type Env struct {
	// Registry è il pool del registro temporaneo.
	Registry *pgxpool.Pool
	// Repo è il repository sul registro.
	Repo *platform.Repository
	// Admin è il pool di manutenzione (database della DSN di test).
	Admin *pgxpool.Pool
	// Credentials risolve le DSN dei tenant dal modello costruito sulla DSN
	// di test.
	Credentials *provisioning.DSNTemplateCredentials
	// Runner è l'esecutore reale degli step.
	Runner *provisioning.Runner
	// DSN è la DSN di test.
	DSN string
}

// New prepara l'ambiente o salta il test.
func New(t testing.TB) *Env {
	t.Helper()
	dsn := os.Getenv(testpg.EnvURL)
	if dsn == "" {
		t.Skipf("%s non impostata: test PostgreSQL saltato", testpg.EnvURL)
	}
	ctx := context.Background()

	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("provisioningtest: pool di manutenzione: %v", err)
	}
	regName := "platform_prov_test_" + strings.ReplaceAll(uuid.NewV4().String()[:13], "-", "")
	regIdent := pgx.Identifier{regName}.Sanitize()
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+regIdent); err != nil {
		admin.Close()
		t.Fatalf("provisioningtest: registro: %v", err)
	}
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.Database = regName
	reg, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	repo := platform.NewRepository(reg)

	template, err := TemplateFrom(dsn)
	if err != nil {
		t.Fatal(err)
	}
	creds, err := provisioning.NewDSNTemplateCredentials(template)
	if err != nil {
		t.Fatal(err)
	}
	runner := &provisioning.Runner{Admin: admin, Registry: repo, Credentials: creds, Log: slog.New(slog.DiscardHandler)}
	env := &Env{Registry: reg, Repo: repo, Admin: admin, Credentials: creds, Runner: runner, DSN: dsn}

	t.Cleanup(func() {
		bg := context.Background()
		// Database e ruoli di tutti gli istituti del registro temporaneo.
		rows, err := reg.Query(bg, `SELECT id FROM institutes`)
		if err == nil {
			var ids []uuid.UUID
			for rows.Next() {
				var id pgtype.UUID
				if rows.Scan(&id) == nil {
					ids = append(ids, uuid.UUID(id.Bytes))
				}
			}
			rows.Close()
			for _, id := range ids {
				if err := runner.Compensate(bg, platform.Institute{ID: id}); err != nil {
					t.Logf("provisioningtest: pulizia %s: %v", id, err)
				}
			}
		}
		reg.Close()
		_, _ = admin.Exec(bg, "DROP DATABASE IF EXISTS "+regIdent+" WITH (FORCE)")
		admin.Close()
	})
	if _, err := platform.Migrate(ctx, reg, nil); err != nil {
		t.Fatalf("provisioningtest: migrazioni del registro: %v", err)
	}
	return env
}

// TemplateFrom ricava il modello TENANT_DSN_TEMPLATE da una DSN in forma URL,
// sostituendo il nome del database con {db}.
func TemplateFrom(dsn string) (string, error) {
	u, err := url.Parse(dsn)
	if err != nil {
		return "", err
	}
	const marker = "PROVISIONINGTESTDB"
	u.Path = "/" + marker
	return strings.Replace(u.String(), marker, "{db}", 1), nil
}

// DatabaseExists dice se il database esiste nel cluster.
func (e *Env) DatabaseExists(t testing.TB, name string) bool {
	t.Helper()
	var ok bool
	if err := e.Admin.QueryRow(context.Background(),
		`SELECT EXISTS (SELECT 1 FROM pg_database WHERE datname = $1)`, name).Scan(&ok); err != nil {
		t.Fatal(err)
	}
	return ok
}

// RoleExists dice se il ruolo esiste nel cluster.
func (e *Env) RoleExists(t testing.TB, name string) bool {
	t.Helper()
	var ok bool
	if err := e.Admin.QueryRow(context.Background(),
		`SELECT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = $1)`, name).Scan(&ok); err != nil {
		t.Fatal(err)
	}
	return ok
}

// TenantPool apre un pool sul database dell'istituto con le credenziali
// applicative; si chiude a fine test.
func (e *Env) TenantPool(t testing.TB, inst platform.Institute) *pgxpool.Pool {
	t.Helper()
	dsn, err := e.Credentials.TenantDSN(context.Background(), inst.DBSecretRef, inst.DBName)
	if err != nil {
		t.Fatal(err)
	}
	p, err := pgxpool.New(context.Background(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	return p
}
