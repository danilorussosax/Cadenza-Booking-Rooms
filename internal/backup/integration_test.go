package backup

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/config"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/platform"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/testpg"
)

// Test d'integrazione su PostgreSQL (CADENZA_TEST_DATABASE_URL): dump veri
// con pg_dump, ripristino con psql. Ogni test crea database con nomi univoci
// e li elimina alla fine.

// testEnv è un registro (in uno schema temporaneo) con istituti dai
// database cadenza_<hex> veri.
type testEnv struct {
	t       *testing.T
	baseURL string
	admin   *pgx.Conn
	repo    *platform.Repository
	secrets *config.DSNTemplateStore
	cfg     config.Backup
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	dsn := os.Getenv(testpg.EnvURL)
	if dsn == "" {
		t.Skipf("%s non impostata: test PostgreSQL saltato", testpg.EnvURL)
	}
	ctx := context.Background()
	admin, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	schema := "backup_test_" + uuid.NewV4().String()[:8]
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+pgx.Identifier{schema}.Sanitize()); err != nil {
		t.Fatal(err)
	}
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		pool.Close()
		_, _ = admin.Exec(context.Background(), "DROP SCHEMA "+pgx.Identifier{schema}.Sanitize()+" CASCADE")
		_ = admin.Close(context.Background())
	})
	if _, err := platform.Migrate(ctx, pool, nil); err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/{db}"
	tmpl := strings.Replace(u.String(), "%7Bdb%7D", "{db}", 1)
	secrets, err := config.NewDSNTemplateStore(tmpl)
	if err != nil {
		t.Fatal(err)
	}
	bcfg, err := config.LoadBackup(func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	bcfg.Dir = t.TempDir()
	bcfg.UploadsDir = t.TempDir()
	bcfg.Timeout = 2 * time.Minute
	return &testEnv{t: t, baseURL: dsn, admin: admin, repo: platform.NewRepository(pool), secrets: secrets, cfg: bcfg}
}

// institute registra un istituto attivo con il suo database migrato.
func (e *testEnv) institute(slug string) platform.Institute {
	t := e.t
	t.Helper()
	ctx := context.Background()
	inst, err := e.repo.Create(ctx, platform.NewInstitute{Slug: slug, CanonicalHost: slug + ".test.local"})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.repo.SetDBSecretRef(ctx, inst.ID, config.DSNTemplateRef(inst.DBName)); err != nil {
		t.Fatal(err)
	}
	e.createDB(inst.DBName)
	pool := e.pool(inst)
	v, err := platform.MigrateTenant(ctx, pool, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.repo.SetSchemaVersion(ctx, inst.ID, v); err != nil {
		t.Fatal(err)
	}
	for _, s := range []platform.Status{platform.StatusProvisioning, platform.StatusMigrating, platform.StatusVerifying, platform.StatusActive} {
		if inst, err = e.repo.Transition(ctx, inst.ID, s, "test"); err != nil {
			t.Fatal(err)
		}
	}
	inst, err = e.repo.Get(ctx, inst.ID)
	if err != nil {
		t.Fatal(err)
	}
	return inst
}

func (e *testEnv) createDB(name string) {
	e.t.Helper()
	ident := pgx.Identifier{name}.Sanitize()
	if _, err := e.admin.Exec(context.Background(), "CREATE DATABASE "+ident); err != nil {
		e.t.Fatal(err)
	}
	e.t.Cleanup(func() {
		_, _ = e.admin.Exec(context.Background(), "DROP DATABASE IF EXISTS "+ident+" WITH (FORCE)")
	})
}

// pool apre un pool sul database dell'istituto (chiuso a fine test).
func (e *testEnv) pool(inst platform.Institute) *pgxpool.Pool {
	e.t.Helper()
	dsn, err := e.secrets.TenantDSN(context.Background(), config.DSNTemplateRef(inst.DBName), inst.DBName)
	if err != nil {
		e.t.Fatal(err)
	}
	p, err := pgxpool.New(context.Background(), dsn)
	if err != nil {
		e.t.Fatal(err)
	}
	e.t.Cleanup(p.Close)
	return p
}

func (e *testEnv) service(now func() time.Time) *Service {
	return &Service{Config: e.cfg, Now: now, DSN: func(ctx context.Context, id uuid.UUID) (string, error) {
		inst, err := e.repo.Get(ctx, id)
		if err != nil {
			return "", err
		}
		return e.secrets.TenantDSN(ctx, inst.DBSecretRef, inst.DBName)
	}}
}

// seed carica qualche riga riconoscibile nel database dell'istituto.
const seedSQL = `
SET TIME ZONE 'UTC';
INSERT INTO institutes (id, name, code, "createdAt", "updatedAt") VALUES (1, $$Conservatorio 'Nino Rota'$$, 'MONO', '2026-01-01', '2026-01-01');
INSERT INTO users (id, email, "firstName", "lastName", role, status, "isActive", "createdAt", "updatedAt") VALUES
  (1, 'admin@test.local', 'Ada', E'Tab\tulata\\N', 'admin', 'approved', true, '2026-01-01', '2026-01-01'),
  (2, 'doc@test.local', 'Doc', E'Riga\nnuova', 'docente', 'approved', true, '2026-01-01', '2026-01-01');
SELECT setval('users_id_seq', 2);
INSERT INTO buildings (id, "instituteId", name, "createdAt", "updatedAt") VALUES (1, 1, 'Sede', '2026-01-01', '2026-01-01');
INSERT INTO rooms (id, name, floor, "buildingId", "createdAt", "updatedAt") VALUES (1, 'Aula 101', 'Piano Terra', 1, '2026-01-01', '2026-01-01');
INSERT INTO bookings ("userId", "roomId", "startTime", "endTime", status, "createdAt", "updatedAt")
  VALUES (1, 1, '2026-12-10 09:00Z', '2026-12-10 10:00Z', 'confirmed', '2026-01-01', '2026-01-01');
`

func seed(t *testing.T, p *pgxpool.Pool, extra string) {
	t.Helper()
	if _, err := p.Exec(context.Background(), seedSQL+extra); err != nil {
		t.Fatalf("seed: %v", err)
	}
}

// dataOf legge le tabelle principali come JSON, per confrontare due database.
func dataOf(t *testing.T, p *pgxpool.Pool) string {
	t.Helper()
	c, err := p.Acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Release()
	if _, err := c.Exec(context.Background(), `SET TIME ZONE 'UTC'`); err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, tb := range []string{"institutes", "users", "buildings", "rooms", "bookings", "backup_settings"} {
		var s *string
		if err := c.QueryRow(context.Background(),
			`SELECT json_agg(t ORDER BY t.id)::text FROM `+tb+` t`).Scan(&s); err != nil {
			t.Fatalf("%s: %v", tb, err)
		}
		v := "null"
		if s != nil {
			v = *s
		}
		out = append(out, tb+"="+v)
	}
	var seq int64
	if err := c.QueryRow(context.Background(), `SELECT last_value FROM users_id_seq`).Scan(&seq); err != nil {
		t.Fatal(err)
	}
	out = append(out, "users_id_seq="+jsonOf(seq))
	return strings.Join(out, "\n")
}

func jsonOf(v any) string { b, _ := json.Marshal(v); return string(b) }

func tenantOf(inst platform.Institute) Tenant {
	loc, _ := time.LoadLocation(inst.Timezone)
	return Tenant{ID: inst.ID, Loc: loc}
}

func TestIntegrazioneDumpElencoVerificaRetention(t *testing.T) {
	e := newTestEnv(t)
	inst := e.institute("monopoli")
	p := e.pool(inst)
	seed(t, p, "")
	clock := time.Date(2026, 12, 10, 1, 30, 0, 0, time.UTC) // 02:30 a Roma
	svc := e.service(func() time.Time { return clock })
	tn := tenantOf(inst)
	ctx := context.Background()
	conn, err := p.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()

	res, err := svc.Create(ctx, conn, tn, CreateOptions{Keep: Keep{30, 12, 12}})
	if err != nil {
		t.Fatal(err)
	}
	if res.File != "backup-2026-12-10-0230.tar.gz" || res.Dialect != "postgres" || res.Kept != 1 ||
		len(res.Deleted) != 0 || res.Path != filepath.Join(e.cfg.Dir, inst.ID.String(), res.File) {
		t.Fatalf("risultato %+v", res)
	}
	items, err := List(svc.Dir(tn), tn.Loc)
	if err != nil || len(items) != 1 || items[0].CreatedAt != "2026-12-10T01:30:00.000Z" || items[0].SizeBytes != res.SizeBytes {
		t.Fatalf("elenco %+v %v", items, err)
	}
	rep, err := svc.Verify(ctx, conn, tn, res.File)
	if err != nil || !rep.OK {
		t.Fatalf("verifica %+v %v", rep, err)
	}
	// L'archivio è leggibile come quelli della 1.x: manifest e dump.
	ex, err := Extract(res.Path, t.TempDir())
	if err != nil || ex.Manifest.TenantID != inst.ID.String() || !ex.SQL.Tables["goose_db_version"] {
		t.Fatalf("archivio %+v %v", ex.Manifest, err)
	}

	// Lock: un secondo backup mentre il primo è in corso rinuncia (worker).
	other, err := p.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	unlock, err := svc.lock(ctx, other, false)
	if err != nil {
		t.Fatal(err)
	}
	if st, err := svc.Status(ctx, conn, tn); err != nil || !st.InProgress {
		t.Fatalf("in corso: %+v %v", st, err)
	}
	if _, err := svc.Create(ctx, conn, tn, CreateOptions{Keep: Keep{30, 12, 12}}); !errors.Is(err, ErrLocked) {
		t.Fatalf("backup concorrente: %v", err)
	}
	unlock()
	other.Release()

	// Retention: backup di giorni precedenti, poi una rotazione a 2 giorni.
	for _, d := range []int{9, 8, 7} {
		clock = time.Date(2026, 12, d, 1, 30, 0, 0, time.UTC)
		if _, err := svc.Create(ctx, conn, tn, CreateOptions{Keep: Keep{30, 12, 12}}); err != nil {
			t.Fatal(err)
		}
	}
	clock = time.Date(2026, 12, 10, 1, 30, 0, 0, time.UTC)
	res, err = svc.Create(ctx, conn, tn, CreateOptions{Keep: Keep{Daily: 2, Weekly: 1, Monthly: 1}})
	if err != nil {
		t.Fatal(err)
	}
	if res.Kept != 2 || strings.Join(res.Deleted, ",") != "backup-2026-12-08-0230.tar.gz,backup-2026-12-07-0230.tar.gz" {
		t.Fatalf("rotazione %+v", res)
	}
	if st, err := svc.Status(ctx, conn, tn); err != nil || st.InProgress || st.Config.Source != "env" || *st.NextRunAt != "2026-12-11T01:30:00.000Z" {
		t.Fatalf("stato %+v %v", st, err)
	}
}

func TestIntegrazioneScheduler(t *testing.T) {
	e := newTestEnv(t)
	a, b := e.institute("alfa"), e.institute("beta")
	pa, pb := e.pool(a), e.pool(b)
	seed(t, pa, "")
	seed(t, pb, `INSERT INTO backup_settings (id, "autoEnabled", "scheduledHour", "scheduledMinute", "createdAt", "updatedAt") VALUES (1, false, 2, 30, now(), now());`)
	clock := time.Date(2026, 12, 10, 1, 31, 0, 0, time.UTC) // 02:31 a Roma
	svc := e.service(func() time.Time { return clock })
	pools := map[uuid.UUID]*pgxpool.Pool{a.ID: pa, b.ID: pb}
	s := &Scheduler{
		Service: svc, Concurrency: 2, CatchUp: time.Hour,
		Tenants: func(context.Context) ([]Tenant, error) { return []Tenant{tenantOf(a), tenantOf(b)}, nil },
		Acquire: func(ctx context.Context, id uuid.UUID) (tenantdb.DBTX, func(), error) {
			c, err := pools[id].Acquire(ctx)
			if err != nil {
				return nil, nil, err
			}
			return c, c.Release, nil
		},
	}
	ctx := context.Background()
	if n, err := s.RunOnce(ctx); err != nil || n != 1 {
		t.Fatalf("primo giro: %d %v", n, err)
	}
	st, err := ReadState(svc.Dir(tenantOf(a)))
	if err != nil || st.LastRun == nil || st.LastRun.Status != "ok" || st.LastRun.Verify == nil || !st.LastRun.Verify.OK {
		t.Fatalf("stato di alfa %+v %v", st.LastRun, err)
	}
	if items, _ := List(svc.Dir(tenantOf(b)), tenantOf(b).Loc); len(items) != 0 {
		t.Fatalf("beta (backup automatico spento) ha backup: %+v", items)
	}
	// Stesso orario: già servito.
	clock = clock.Add(10 * time.Minute)
	if n, _ := s.RunOnce(ctx); n != 0 {
		t.Fatalf("secondo giro: %d backup", n)
	}
	// Oltre la finestra di recupero il giorno dopo non si recupera.
	clock = time.Date(2026, 12, 11, 4, 0, 0, 0, time.UTC)
	if n, _ := s.RunOnce(ctx); n != 0 {
		t.Fatalf("fuori finestra: %d backup", n)
	}
	// Lo stato si legge dal core.
	conn, err := pa.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	status, err := svc.Status(ctx, conn, tenantOf(a))
	if err != nil || status.LastRun == nil || status.LastRun.File != "backup-2026-12-10-0231.tar.gz" {
		t.Fatalf("stato dal core %+v %v", status, err)
	}
}

func TestIntegrazioneRestoreOffline(t *testing.T) {
	e := newTestEnv(t)
	src := e.institute("sorgente")
	ps := e.pool(src)
	seed(t, ps, `INSERT INTO backup_settings (id, "autoEnabled", "keepDaily", "createdAt", "updatedAt") VALUES (1, true, 7, '2026-01-01', '2026-01-01');`)
	clock := time.Date(2026, 12, 10, 1, 30, 0, 0, time.UTC)
	svc := e.service(func() time.Time { return clock })
	ctx := context.Background()
	conn, err := ps.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	res, err := svc.Create(ctx, conn, tenantOf(src), CreateOptions{Keep: Keep{30, 12, 12}})
	conn.Release()
	if err != nil {
		t.Fatal(err)
	}
	want := dataOf(t, ps)

	// Database nuovo: un altro istituto, con dati diversi che il ripristino
	// deve sostituire (e una tabella in più che deve sparire).
	dst := e.institute("destinazione")
	pd := e.pool(dst)
	if _, err := pd.Exec(ctx, `CREATE TABLE intrusa (x int); INSERT INTO institutes (id, name, code, "createdAt", "updatedAt") VALUES (5, 'Altro', 'ALT', now(), now()); INSERT INTO buildings (id, "instituteId", name, "createdAt", "updatedAt") VALUES (9, 5, 'Altra', now(), now())`); err != nil {
		t.Fatal(err)
	}
	// Il backup è nella cartella della sorgente: lo si passa come archivio
	// esterno, che richiede il consenso esplicito.
	var slept time.Duration
	r := &Restorer{Service: svc, Registry: e.repo, Secrets: e.secrets, Drain: 35 * time.Second,
		Sleep: func(_ context.Context, d time.Duration) error { slept += d; return nil }}
	if _, err := r.Restore(ctx, RestoreOptions{Institute: dst.ID, Archive: res.Path}); err == nil {
		t.Fatal("archivio esterno senza consenso accettato")
	}
	if _, err := r.Restore(ctx, RestoreOptions{Institute: dst.ID, File: "../" + src.ID.String() + "/" + res.File}); err == nil {
		t.Fatal("traversal verso la cartella di un altro istituto accettato")
	}
	if _, err := r.Restore(ctx, RestoreOptions{Institute: dst.ID, File: res.File}); err == nil {
		t.Fatal("file di un altro istituto trovato nella cartella della destinazione")
	}
	out, err := r.Restore(ctx, RestoreOptions{Institute: dst.ID, Archive: res.Path, AllowUploaded: true})
	if err != nil {
		t.Fatal(err)
	}
	if slept != 35*time.Second || out.Snapshot == "" || !out.Reactivated || out.SchemaVersion < 1 || out.Terminated < 1 {
		t.Fatalf("risultato %+v (attesa %s)", out, slept)
	}
	// pd aveva connessioni aperte, chiuse dal ripristino: pgxpool scarta da
	// solo quelle inattive da più di un secondo; qui si azzera subito.
	pd.Reset()
	if got := dataOf(t, pd); got != want {
		t.Fatalf("dati diversi dopo il ripristino:\n%s\n---\n%s", got, want)
	}
	var intrusa *string
	if err := pd.QueryRow(ctx, `SELECT to_regclass('public.intrusa')::text`).Scan(&intrusa); err != nil || intrusa != nil {
		t.Fatalf("tabella estranea rimasta: %v %v", intrusa, err)
	}
	got, err := e.repo.Get(ctx, dst.ID)
	if err != nil || got.Status != platform.StatusActive || got.SchemaVersion != out.SchemaVersion {
		t.Fatalf("registro dopo il ripristino: %+v %v", got, err)
	}
	// Lo snapshot contiene i dati di prima (l'edificio 9).
	snapEx, err := Extract(out.Snapshot, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(snapEx.SQLPath); !strings.Contains(string(data), "Altra") {
		t.Fatal("lo snapshot non contiene i dati precedenti")
	}

	// Backup della 1.x: stesso dump senza goose_db_version.
	if _, err := ps.Exec(ctx, `DROP TABLE goose_db_version`); err != nil {
		t.Fatal(err)
	}
	clock = clock.Add(time.Hour)
	conn, err = ps.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	res1x, err := svc.Create(ctx, conn, tenantOf(src), CreateOptions{Keep: Keep{30, 12, 12}})
	conn.Release()
	if err != nil {
		t.Fatal(err)
	}
	opt := RestoreOptions{Institute: dst.ID, Archive: res1x.Path, AllowUploaded: true, NoSnapshot: true}
	if _, err := r.Restore(ctx, opt); err == nil || !strings.Contains(err.Error(), "schema-1x") {
		t.Fatalf("dump 1.x senza -schema-1x: %v", err)
	}
	if got, _ := e.repo.Get(ctx, dst.ID); got.Status != platform.StatusActive {
		t.Fatal("istituto sospeso da un ripristino rifiutato in partenza")
	}
	opt.Schema1x = true
	out, err = r.Restore(ctx, opt)
	if err != nil {
		t.Fatal(err)
	}
	pd.Reset()
	if got := dataOf(t, pd); got != want {
		t.Fatalf("dati diversi dopo il ripristino 1.x:\n%s\n---\n%s", got, want)
	}
	var gooseMax int64
	if err := pd.QueryRow(ctx, `SELECT max(version_id) FROM goose_db_version`).Scan(&gooseMax); err != nil || gooseMax != out.SchemaVersion {
		t.Fatalf("goose dopo il ripristino 1.x: %d %v (attesa %d)", gooseMax, err, out.SchemaVersion)
	}

	// Un dump che fallisce a metà non cambia nulla e lascia l'istituto sospeso.
	broken := makeTar(t, entry{name: "./database.sql", body: "CREATE TABLE goose_db_version (id int);\nDROP TABLE users;\nSELECT 1/0;\n"},
		entry{name: "./manifest.json", body: manifestPG})
	_, err = r.Restore(ctx, RestoreOptions{Institute: dst.ID, Archive: broken, AllowUploaded: true, NoSnapshot: true})
	if err == nil {
		t.Fatal("dump rotto accettato")
	}
	pd.Reset()
	if got := dataOf(t, pd); got != want {
		t.Fatal("un ripristino fallito ha cambiato i dati")
	}
	if got, _ := e.repo.Get(ctx, dst.ID); got.Status != platform.StatusSuspended {
		t.Fatalf("dopo un ripristino fallito lo stato è %s, atteso suspended", got.Status)
	}
	// Su un istituto già sospeso il ripristino non lo riattiva. (Il backup
	// delle 02:30 è stato tolto dalla rotazione: uno al giorno.)
	if _, err := os.Stat(res.Path); !os.IsNotExist(err) {
		t.Fatalf("rotazione: %v", err)
	}
	out, err = r.Restore(ctx, RestoreOptions{Institute: dst.ID, Archive: res1x.Path, AllowUploaded: true, Schema1x: true, NoSnapshot: true, DryRun: true})
	if err != nil || !out.DryRun {
		t.Fatalf("prova a secco: %+v %v", out, err)
	}
	out, err = r.Restore(ctx, RestoreOptions{Institute: dst.ID, Archive: res1x.Path, AllowUploaded: true, Schema1x: true, NoSnapshot: true})
	if err != nil || out.Reactivated {
		t.Fatalf("ripristino su istituto sospeso: %+v %v", out, err)
	}
}

func TestIntegrazioneUploadMarcato(t *testing.T) {
	e := newTestEnv(t)
	inst := e.institute("carica")
	seed(t, e.pool(inst), "")
	svc := e.service(nil)
	tn := tenantOf(inst)
	ctx := context.Background()
	conn, err := e.pool(inst).Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	res, err := svc.Create(ctx, conn, tn, CreateOptions{Keep: Keep{30, 12, 12}})
	conn.Release()
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(res.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	name := "backup-2020-01-01-0000.tar.gz"
	if _, err := svc.SaveUpload(tn, name, f); err != nil {
		t.Fatal(err)
	}
	if !Uploaded(svc.Dir(tn), name) || Uploaded(svc.Dir(tn), res.File) {
		t.Fatal("marcatura dei caricati sbagliata")
	}
	r := &Restorer{Service: svc, Registry: e.repo, Secrets: e.secrets, Sleep: func(context.Context, time.Duration) error { return nil }}
	if _, err := r.Restore(ctx, RestoreOptions{Institute: inst.ID, File: name, DryRun: true}); err == nil || !strings.Contains(err.Error(), "caricato") {
		t.Fatalf("file caricato accettato senza consenso: %v", err)
	}
	if _, err := r.Restore(ctx, RestoreOptions{Institute: inst.ID, File: name, DryRun: true, AllowUploaded: true}); err != nil {
		t.Fatal(err)
	}
	if err := Delete(svc.Dir(tn), name); err != nil || Uploaded(svc.Dir(tn), name) {
		t.Fatalf("Delete del caricato: %v", err)
	}
}
