package platform

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Test di integrazione con PostgreSQL reale. Girano solo se è impostata
// CADENZA_TEST_DATABASE_URL (es. postgres://postgres@127.0.0.1:5432/cadenza_test).
// Ogni esecuzione lavora in uno schema temporaneo, eliminato alla fine: il
// database indicato può essere condiviso, basta il permesso CREATE.
const testDBEnv = "CADENZA_TEST_DATABASE_URL"

func testPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv(testDBEnv)
	if dsn == "" {
		t.Skipf("%s non impostata: test PostgreSQL saltato", testDBEnv)
	}
	ctx := t.Context()
	admin, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("connessione: %v", err)
	}
	schema := "platform_test_" + uuid.NewV4().String()[:8]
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

	v, err := Migrate(ctx, pool, nil)
	if err != nil {
		t.Fatalf("migrazioni: %v", err)
	}
	if v < 1 {
		t.Fatalf("versione schema %d", v)
	}
	// Idempotente: una seconda esecuzione non fa nulla.
	if v2, err := Migrate(ctx, pool, nil); err != nil || v2 != v {
		t.Fatalf("seconda Migrate: %d, %v", v2, err)
	}
	return pool
}

func TestIntegrazioneRegistro(t *testing.T) {
	pool := testPool(t)
	repo := NewRepository(pool)
	ctx := t.Context()

	inst, err := repo.Create(ctx, NewInstitute{
		Slug: "monopoli", CanonicalHost: "Monopoli.Cadenza.it",
		Modules: []string{"prestiti", "monte_ore", "prestiti"},
	})
	if err != nil {
		t.Fatal(err)
	}
	names, _ := inst.DDLNames()
	if inst.Status != StatusPending || inst.CanonicalHost != "monopoli.cadenza.it" ||
		inst.DBName != names.Database || inst.Timezone != DefaultTimezone ||
		!slices.Equal(inst.Modules, []string{"monte_ore", "prestiti"}) || inst.DBSecretRef != "" {
		t.Fatalf("istituto creato %+v", inst)
	}

	// Lookup per host: porta, maiuscole e punto finale non contano.
	for _, h := range []string{"monopoli.cadenza.it", "MONOPOLI.cadenza.it:443", "monopoli.cadenza.it."} {
		got, err := repo.LookupByHost(ctx, h)
		if err != nil || got.ID != inst.ID {
			t.Fatalf("LookupByHost(%q) = %v, %v", h, got.ID, err)
		}
	}
	for _, h := range []string{"bari.cadenza.it", "localhost", "", "127.0.0.1"} {
		if _, err := repo.LookupByHost(ctx, h); !errors.Is(err, ErrNotFound) {
			t.Fatalf("LookupByHost(%q) = %v, atteso ErrNotFound", h, err)
		}
	}
	got, err := repo.Get(ctx, inst.ID)
	if err != nil || got.Slug != "monopoli" {
		t.Fatalf("Get = %+v, %v", got, err)
	}
	if _, err := repo.Get(ctx, uuid.NewV4()); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get inesistente: %v", err)
	}

	// Unicità di slug e host.
	if _, err := repo.Create(ctx, NewInstitute{Slug: "monopoli", CanonicalHost: "altro.cadenza.it"}); !errors.Is(err, ErrSlugTaken) {
		t.Fatalf("slug duplicato: %v", err)
	}
	if _, err := repo.Create(ctx, NewInstitute{Slug: "altro", CanonicalHost: "monopoli.cadenza.it"}); !errors.Is(err, ErrHostTaken) {
		t.Fatalf("host duplicato: %v", err)
	}
	if _, err := repo.Create(ctx, NewInstitute{Slug: "Bad Slug", CanonicalHost: "x.cadenza.it"}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("slug non valido: %v", err)
	}

	// List con filtro e cursore.
	bari, err := repo.Create(ctx, NewInstitute{Slug: "bari", CanonicalHost: "bari.cadenza.it", Plan: "pro"})
	if err != nil {
		t.Fatal(err)
	}
	all, err := repo.List(ctx, ListOptions{})
	if err != nil || len(all) != 2 || all[0].Slug != "bari" || all[1].Slug != "monopoli" {
		t.Fatalf("List = %v, %v", all, err)
	}
	page, err := repo.List(ctx, ListOptions{AfterSlug: "bari", Limit: 1})
	if err != nil || len(page) != 1 || page[0].Slug != "monopoli" {
		t.Fatalf("List paginata = %v, %v", page, err)
	}
	if active, err := repo.List(ctx, ListOptions{Status: StatusActive}); err != nil || len(active) != 0 {
		t.Fatalf("List attivi = %v, %v", active, err)
	}

	// Transizioni: vietate e prerequisiti di active.
	if _, err := repo.Transition(ctx, bari.ID, StatusActive, "salto"); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("pending → active: %v", err)
	}
	for _, s := range []Status{StatusProvisioning, StatusMigrating, StatusVerifying} {
		if _, err := repo.Transition(ctx, bari.ID, s, "test"); err != nil {
			t.Fatalf("→ %s: %v", s, err)
		}
	}
	if _, err := repo.Transition(ctx, bari.ID, StatusActive, "senza segreto"); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("active senza segreto né schema: %v", err)
	}
	if err := repo.SetDBSecretRef(ctx, bari.ID, "password segreta"); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("secret ref con spazi accettato: %v", err)
	}
	if err := repo.SetDBSecretRef(ctx, bari.ID, "secret://tenants/"+bari.ID.String()); err != nil {
		t.Fatal(err)
	}
	if err := repo.SetSchemaVersion(ctx, bari.ID, 3); err != nil {
		t.Fatal(err)
	}
	act, err := repo.Transition(ctx, bari.ID, StatusActive, "verificato")
	if err != nil || act.Status != StatusActive || act.SchemaVersion != 3 {
		t.Fatalf("→ active: %+v, %v", act, err)
	}
	if _, err := repo.Transition(ctx, uuid.NewV4(), StatusArchived, ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("transizione su inesistente: %v", err)
	}
	var events int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM institute_status_events WHERE institute_id = $1`,
		pgUUID(bari.ID)).Scan(&events); err != nil || events != 4 {
		t.Fatalf("eventi registrati %d, %v", events, err)
	}

	// Le cancellazioni sono vietate dal trigger.
	_, err = pool.Exec(ctx, `DELETE FROM institutes WHERE id = $1`, pgUUID(bari.ID))
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "23001" {
		t.Fatalf("DELETE non rifiutato: %v", err)
	}

	// I vincoli SQL respingono anche le scritture fatte a mano.
	for _, q := range []string{
		`UPDATE institutes SET slug = 'X-Bad' WHERE id = $1`,
		`UPDATE institutes SET status = 'deleted' WHERE id = $1`,
		`UPDATE institutes SET canonical_host = 'localhost' WHERE id = $1`,
		`UPDATE institutes SET db_name = 'cadenza_platform' WHERE id = $1`,
		`UPDATE institutes SET modules = ARRAY['Bad Module'] WHERE id = $1`,
	} {
		if _, err := pool.Exec(ctx, q, pgUUID(bari.ID)); err == nil {
			t.Errorf("vincolo mancante: %s", q)
		}
	}
}

func TestIntegrazioneTransizioniConcorrenti(t *testing.T) {
	pool := testPool(t)
	repo := NewRepository(pool)
	ctx := t.Context()
	inst, err := repo.Create(ctx, NewInstitute{Slug: "conc", CanonicalHost: "conc.cadenza.it"})
	if err != nil {
		t.Fatal(err)
	}
	// Dieci processi provano pending → provisioning: uno solo deve riuscire.
	var wg sync.WaitGroup
	var mu sync.Mutex
	ok := 0
	for range 10 {
		wg.Go(func() {
			if _, err := repo.Transition(ctx, inst.ID, StatusProvisioning, "gara"); err == nil {
				mu.Lock()
				ok++
				mu.Unlock()
			} else if !errors.Is(err, ErrInvalidTransition) {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if ok != 1 {
		t.Fatalf("transizioni riuscite %d, attesa 1", ok)
	}
}

func TestIntegrazioneCheckpoint(t *testing.T) {
	pool := testPool(t)
	repo := NewRepository(pool)
	ctx := t.Context()
	inst, err := repo.Create(ctx, NewInstitute{Slug: "ckpt", CanonicalHost: "ckpt.cadenza.it"})
	if err != nil {
		t.Fatal(err)
	}
	c, err := repo.StartStep(ctx, inst.ID, StepCreateRole)
	if err != nil || c.State != StepRunning || c.Attempt != 1 {
		t.Fatalf("StartStep = %+v, %v", c, err)
	}
	// Messaggio lungo, con NUL e rune multibyte a cavallo del taglio.
	long := string(make([]byte, maxErrorLen-1)) + "è" + "\x00 coda"
	if err := repo.FinishStep(ctx, inst.ID, StepCreateRole, errors.New(long)); err != nil {
		t.Fatal(err)
	}
	if err := repo.FinishStep(ctx, inst.ID, StepCreateRole, nil); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("FinishStep su step non in corso: %v", err)
	}
	c, err = repo.StartStep(ctx, inst.ID, StepCreateRole)
	if err != nil || c.Attempt != 2 || c.LastError != "" {
		t.Fatalf("secondo tentativo = %+v, %v", c, err)
	}
	if err := repo.FinishStep(ctx, inst.ID, StepCreateRole, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.StartStep(ctx, inst.ID, StepCreateRole); !errors.Is(err, ErrStepCompleted) {
		t.Fatalf("riavvio di step riuscito: %v", err)
	}
	if _, err := repo.StartStep(ctx, uuid.NewV4(), StepCreateRole); !errors.Is(err, ErrNotFound) {
		t.Fatalf("checkpoint di istituto inesistente: %v", err)
	}
	cps, err := repo.Checkpoints(ctx, inst.ID)
	if err != nil || len(cps) != 1 || cps[0].State != StepSucceeded || cps[0].FinishedAt.IsZero() {
		t.Fatalf("Checkpoints = %+v, %v", cps, err)
	}
}

// dbRunner simula gli effetti degli step sul registro reale.
type dbRunner struct {
	repo   *Repository
	failAt Step
}

func (r *dbRunner) RunStep(ctx context.Context, inst Institute, step Step) error {
	if step == r.failAt {
		r.failAt = ""
		return fmt.Errorf("guasto simulato in %s", step)
	}
	switch step {
	case StepCreateRole:
		return r.repo.SetDBSecretRef(ctx, inst.ID, "secret://tenants/"+inst.ID.String())
	case StepMigrateSchema:
		return r.repo.SetSchemaVersion(ctx, inst.ID, 1)
	}
	return nil
}

func TestIntegrazioneProvisioning(t *testing.T) {
	pool := testPool(t)
	repo := NewRepository(pool)
	ctx := t.Context()
	inst, err := repo.Create(ctx, NewInstitute{Slug: "prov", CanonicalHost: "prov.cadenza.it"})
	if err != nil {
		t.Fatal(err)
	}
	p := &Provisioner{Store: repo, Runner: &dbRunner{repo: repo, failAt: StepVerify}}
	inst, err = p.Run(ctx, inst.ID)
	if err == nil || inst.Status != StatusVerifying {
		t.Fatalf("primo Run: %s, %v", inst.Status, err)
	}
	inst, err = p.Run(ctx, inst.ID)
	if err != nil || inst.Status != StatusActive {
		t.Fatalf("ripresa: %s, %v", inst.Status, err)
	}
	cps, _ := repo.Checkpoints(ctx, inst.ID)
	if len(cps) != len(Steps) {
		t.Fatalf("checkpoint %d", len(cps))
	}
	for _, c := range cps {
		want := 1
		if c.Step == StepVerify {
			want = 2
		}
		if c.State != StepSucceeded || c.Attempt != want {
			t.Errorf("checkpoint %+v", c)
		}
	}
}

// Il gestore dei pool con pgxpool reale: il "tenant" punta al database di test.
func TestIntegrazionePoolManagerPgx(t *testing.T) {
	dsn := os.Getenv(testDBEnv)
	if dsn == "" {
		t.Skipf("%s non impostata: test PostgreSQL saltato", testDBEnv)
	}
	opener := NewPgxOpener(func(context.Context, uuid.UUID) (string, error) { return dsn, nil },
		PgxPoolSettings{MaxConns: 2})
	m, err := NewPoolManager(opener, PoolConfig{MaxConns: 2, MaxConnsPerTenant: 2, AcquireTimeout: 2 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	id := uuid.NewV4()
	l, err := m.Acquire(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	var one int
	if err := l.Conn().QueryRow(t.Context(), "SELECT 1").Scan(&one); err != nil || one != 1 {
		t.Fatalf("query: %d, %v", one, err)
	}
	l.Release()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if err := m.Close(ctx); err != nil {
		t.Fatal(err)
	}

}
