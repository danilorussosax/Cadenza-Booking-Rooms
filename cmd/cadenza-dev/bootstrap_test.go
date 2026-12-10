package main

import (
	"context"
	"io"
	"log/slog"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/config"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/platform"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/tenancy"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/testpg"
)

func TestAcademicYear(t *testing.T) {
	rome, _ := time.LoadLocation("Europe/Rome")
	cases := []struct {
		at    time.Time
		want  string
		start int
	}{
		{time.Date(2026, 12, 10, 12, 0, 0, 0, rome), "2026/2027", 2026},
		{time.Date(2026, 5, 13, 12, 0, 0, 0, rome), "2025/2026", 2025},
		{time.Date(2026, 11, 1, 0, 30, 0, 0, rome), "2026/2027", 2026},
		// 31 ottobre 23:30 UTC è già il 1° novembre a Roma.
		{time.Date(2026, 10, 31, 23, 30, 0, 0, time.UTC), "2026/2027", 2026},
		{time.Date(2026, 10, 31, 12, 0, 0, 0, rome), "2025/2026", 2025},
	}
	for _, c := range cases {
		got, start := academicYear(c.at, rome)
		if got != c.want || start != c.start {
			t.Errorf("academicYear(%s) = %s %d, want %s %d", c.at, got, start, c.want, c.start)
		}
	}
}

func TestRunArgomenti(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	env := func(kv map[string]string) func(string) string { return func(k string) string { return kv[k] } }
	ctx := context.Background()
	if err := run(ctx, nil, env(nil), log); err == nil {
		t.Error("senza comando: atteso errore")
	}
	if err := run(ctx, []string{"boh"}, env(nil), log); err == nil || !strings.Contains(err.Error(), "sconosciuto") {
		t.Errorf("comando sconosciuto: err = %v", err)
	}
	// Configurazione non valida: niente connessioni.
	if err := run(ctx, []string{"bootstrap"}, env(nil), log); err == nil || !strings.Contains(err.Error(), "PLATFORM_DATABASE_URL") {
		t.Errorf("senza configurazione: err = %v", err)
	}
	prod := env(map[string]string{
		"CADENZA_ENV":           "production",
		"JWT_SECRET":            "segreto-forte",
		"TENANT_BASE_DOMAIN":    "cadenza.it",
		"PLATFORM_DATABASE_URL": "postgres://u@127.0.0.1:1/p",
		"TENANT_DSN_TEMPLATE":   "postgres://u@127.0.0.1:1/{db}",
	})
	if err := run(ctx, []string{"bootstrap"}, prod, log); err == nil || !strings.Contains(err.Error(), "production") {
		t.Errorf("in produzione: err = %v", err)
	}
}

// Il bootstrap gira due volte sullo stesso server senza errori, il seed resta
// uguale e i login degli utenti del seed verificano la password.
func TestIntegrazioneBootstrap(t *testing.T) {
	server := os.Getenv(testpg.EnvURL)
	if server == "" {
		t.Skipf("%s non impostata: test PostgreSQL saltato", testpg.EnvURL)
	}
	ctx := context.Background()
	scfg, err := pgx.ParseConfig(server)
	if err != nil {
		t.Fatal(err)
	}
	platformDB := "platform_test_" + uuid.NewV4().String()[:8]
	withDB := func(db string) string {
		u, err := url.Parse(server)
		if err != nil || u.Scheme == "" {
			t.Fatalf("%s deve essere una DSN in forma URL", testpg.EnvURL)
		}
		u.Path = "/SEGNAPOSTO"
		return strings.Replace(u.String(), "SEGNAPOSTO", db, 1)
	}
	platformURL := withDB(platformDB)
	template := withDB("{db}")
	secrets, err := config.NewDSNTemplateStore(template)
	if err != nil {
		t.Fatal(err)
	}
	domain, _ := tenancy.ParseDomain("localhost")

	var tenantDB string
	t.Cleanup(func() {
		admin, err := pgx.ConnectConfig(context.Background(), scfg)
		if err != nil {
			return
		}
		defer func() { _ = admin.Close(context.Background()) }()
		for _, db := range []string{tenantDB, platformDB} {
			if db != "" {
				_, _ = admin.Exec(context.Background(), "DROP DATABASE IF EXISTS "+pgx.Identifier{db}.Sanitize()+" WITH (FORCE)")
			}
		}
	})

	opts := bootstrapOptions{
		PlatformURL: platformURL,
		AdminURL:    server,
		Domain:      domain,
		Slug:        "e2e",
		Secrets:     secrets,
		BcryptCost:  auth.MinBcryptCost,
		Log:         slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	first, err := bootstrap(ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	tenantDB = first.DBName
	if first.Host != "e2e.localhost" || first.SchemaVersion < 1 {
		t.Errorf("risultato = %+v", first)
	}

	tcfg, err := pgxpool.ParseConfig(strings.ReplaceAll(template, "{db}", first.DBName))
	if err != nil {
		t.Fatal(err)
	}
	tpool, err := pgxpool.NewWithConfig(ctx, tcfg)
	if err != nil {
		t.Fatal(err)
	}
	defer tpool.Close()
	before := counts(t, tpool)

	// Simula ciò che i test lasciano dietro di sé: password cambiata, account
	// bloccato, admin con 2FA disattivata.
	if _, err := tpool.Exec(ctx, `UPDATE users SET "passwordHash" = 'x', "lockedUntil" = now() + interval '1 hour',
		"failedLoginAttempts" = 5 WHERE email = 'studente@test.local'`); err != nil {
		t.Fatal(err)
	}
	if _, err := tpool.Exec(ctx, `UPDATE users SET "twoFaEnabled" = false WHERE email = 'admin2fa@test.local'`); err != nil {
		t.Fatal(err)
	}

	second, err := bootstrap(ctx, opts)
	if err != nil {
		t.Fatalf("secondo bootstrap: %v", err)
	}
	if second.InstituteID != first.InstituteID || second.DBName != first.DBName {
		t.Errorf("il secondo bootstrap ha creato un altro istituto: %+v vs %+v", second, first)
	}
	if after := counts(t, tpool); after != before {
		t.Errorf("righe dopo il secondo bootstrap = %+v, prima = %+v", after, before)
	}

	// Registro: istituto attivo, servibile, raggiungibile dall'host.
	ppool, err := pgxpool.NewWithConfig(ctx, mustPoolConfig(t, platformURL))
	if err != nil {
		t.Fatal(err)
	}
	defer ppool.Close()
	tn, err := platform.NewTenancyRegistry(platform.NewRepository(ppool)).LookupByHost(ctx, "e2e.localhost:3100")
	if err != nil || !tn.Active() || tn.Slug() != "e2e" {
		t.Fatalf("registro: %v, %v", tn, err)
	}
	inst, err := platform.NewRepository(ppool).Get(ctx, first.InstituteID)
	if err != nil {
		t.Fatal(err)
	}
	if dsn, err := secrets.TenantDSN(ctx, inst.DBSecretRef, inst.DBName); err != nil || !strings.Contains(dsn, inst.DBName) {
		t.Errorf("segreto DB non risolvibile: %v", err)
	}

	// Login: ogni utente del seed verifica Password1! ed è nello stato atteso.
	q := tenantdb.New(tpool)
	for _, su := range seedUsers {
		u, err := q.GetUserByEmail(ctx, su.Email)
		if err != nil {
			t.Errorf("%s: %v", su.Email, err)
			continue
		}
		if u.PasswordHash == nil || !auth.VerifyPassword(*u.PasswordHash, seedPassword) {
			t.Errorf("%s: la password del seed non verifica", su.Email)
		}
		if u.PasswordHash != nil && auth.VerifyPassword(*u.PasswordHash, "sbagliata") {
			t.Errorf("%s: verifica anche una password sbagliata", su.Email)
		}
		if string(u.Role) != su.Role || string(u.Status) != su.Status || u.IsActive == nil || !*u.IsActive ||
			u.TwoFaEnabled != su.TwoFA || u.LockedUntil != nil || u.FailedLoginAttempts != 0 {
			t.Errorf("%s: stato = role %s status %s 2fa %t locked %v", su.Email, u.Role, u.Status, u.TwoFaEnabled, u.LockedUntil)
		}
	}

	// Id stabili su cui contano i contratti (bookings.spec.ts: Aula 101 = 1).
	var room101, sala int32
	if err := tpool.QueryRow(ctx, `SELECT
		(SELECT id FROM rooms WHERE "qrToken" = $1),
		(SELECT id FROM rooms WHERE name = 'Sala concerti')`, room101QRToken).Scan(&room101, &sala); err != nil {
		t.Fatal(err)
	}
	if room101 != 1 || sala != 2 {
		t.Errorf("id aule = %d, %d; want 1, 2", room101, sala)
	}
	var adminID int32
	if err := tpool.QueryRow(ctx, `SELECT id FROM users WHERE email = 'admin@test.local'`).Scan(&adminID); err != nil || adminID != 1 {
		t.Errorf("id admin = %d, %v; want 1", adminID, err)
	}
}

// seedCounts conta le righe di ogni tabella del seed.
type seedCounts struct {
	Users, Consents, Courses, Institutes, Settings, Buildings, Rooms, Instruments, Rules, Bookings, ContractTypes int
}

func counts(t *testing.T, pool *pgxpool.Pool) seedCounts {
	t.Helper()
	var c seedCounts
	err := pool.QueryRow(context.Background(), `SELECT
		(SELECT count(*) FROM users), (SELECT count(*) FROM user_consents), (SELECT count(*) FROM courses),
		(SELECT count(*) FROM institutes), (SELECT count(*) FROM monte_ore_settings),
		(SELECT count(*) FROM buildings), (SELECT count(*) FROM rooms), (SELECT count(*) FROM instruments),
		(SELECT count(*) FROM booking_rules), (SELECT count(*) FROM bookings), (SELECT count(*) FROM contract_types)`).
		Scan(&c.Users, &c.Consents, &c.Courses, &c.Institutes, &c.Settings, &c.Buildings, &c.Rooms,
			&c.Instruments, &c.Rules, &c.Bookings, &c.ContractTypes)
	if err != nil {
		t.Fatal(err)
	}
	want := seedCounts{Users: 6, Consents: 8, Courses: 1, Institutes: 1, Settings: 2, Buildings: 1, Rooms: 2,
		Instruments: 1, Rules: 3, Bookings: 1, ContractTypes: 1}
	if c != want {
		t.Errorf("righe del seed = %+v, want %+v", c, want)
	}
	return c
}

func mustPoolConfig(t *testing.T, dsn string) *pgxpool.Config {
	t.Helper()
	c, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	return c
}
