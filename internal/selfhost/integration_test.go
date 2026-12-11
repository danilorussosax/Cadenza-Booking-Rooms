package selfhost

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/backup"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/config"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/platform"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/storage"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/tenancy"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/testpg"
)

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

type env struct {
	t           *testing.T
	server      string
	platformURL string
	secrets     *config.DSNTemplateStore
	selfHost    config.SelfHost
	tenantDB    string
}

func newEnv(t *testing.T) *env {
	t.Helper()
	server := os.Getenv(testpg.EnvURL)
	if server == "" {
		t.Skipf("%s non impostata: test PostgreSQL saltato", testpg.EnvURL)
	}
	u, err := url.Parse(server)
	if err != nil || u.Scheme == "" {
		t.Fatalf("%s deve essere una DSN in forma URL", testpg.EnvURL)
	}
	platformDB := "selfhost_test_" + uuid.NewV4().String()[:8]
	u.Path = "/" + platformDB
	e := &env{t: t, server: server, platformURL: u.String()}
	tmpl, err := config.DeriveDSNTemplate(e.platformURL)
	if err != nil {
		t.Fatal(err)
	}
	if e.secrets, err = config.NewDSNTemplateStore(tmpl); err != nil {
		t.Fatal(err)
	}
	e.selfHost, err = config.LoadSelfHost(func(k string) string {
		return map[string]string{"PUBLIC_URL": "https://prenotazioni.conservatorio.example.it"}[k]
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		admin, err := pgx.Connect(context.Background(), server)
		if err != nil {
			return
		}
		defer func() { _ = admin.Close(context.Background()) }()
		for _, db := range []string{e.tenantDB, platformDB} {
			if db != "" {
				_, _ = admin.Exec(context.Background(), "DROP DATABASE IF EXISTS "+pgx.Identifier{db}.Sanitize()+" WITH (FORCE)")
			}
		}
	})
	return e
}

func (e *env) options() SetupOptions {
	return SetupOptions{
		PlatformURL:   e.platformURL,
		AdminURL:      e.server,
		SelfHost:      e.selfHost,
		Secrets:       e.secrets,
		InstituteName: "Conservatorio di Prova",
		TimeZone:      "Europe/Rome",
		Admin:         AdminAccount{Email: "Direttore@Conservatorio.example.it", Password: "Primoaccesso1"},
		DefaultData:   true,
		BcryptCost:    auth.MinBcryptCost,
		Log:           quiet,
	}
}

func (e *env) pool(dsn string) *pgxpool.Pool {
	e.t.Helper()
	p, err := pgxpool.New(context.Background(), dsn)
	if err != nil {
		e.t.Fatal(err)
	}
	e.t.Cleanup(p.Close)
	return p
}

func count(t *testing.T, p *pgxpool.Pool, table string) int {
	t.Helper()
	var n int
	if err := p.QueryRow(context.Background(), "SELECT count(*) FROM "+pgx.Identifier{table}.Sanitize()).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// TestIntegrazioneSetup: il setup crea registro, istituto, database, dati
// iniziali e amministratore; rieseguito non cambia nulla; un cambio di
// PUBLIC_URL o dei moduli nel registro si riallinea con Reconcile.
func TestIntegrazioneSetup(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()

	bad := e.options()
	bad.Admin.Password = "debole"
	if _, err := Setup(ctx, bad); err == nil || !strings.Contains(err.Error(), "maiuscola") {
		t.Fatalf("password debole: %v", err)
	}
	bad = e.options()
	bad.Admin.Password = ""
	if _, err := Setup(ctx, bad); err == nil || !strings.Contains(err.Error(), "ADMIN_PASSWORD") {
		t.Fatalf("password mancante: %v", err)
	}

	first, err := Setup(ctx, e.options())
	if err != nil {
		t.Fatal(err)
	}
	e.tenantDB = first.DBName
	// L'istituto l'ha già registrato il tentativo senza password (che si ferma
	// prima di creare l'account): il setup riprende da lì.
	if first.InstituteCreated || !first.AdminCreated || first.SchemaVersion < 1 || first.Host != "prenotazioni.conservatorio.example.it" {
		t.Fatalf("primo setup: %+v", first)
	}
	tpool := e.pool(strings.ReplaceAll(mustTemplate(t, e.platformURL), "{db}", first.DBName))
	ppool := e.pool(e.platformURL)
	repo := platform.NewRepository(ppool)

	want := map[string]int{"institutes": 1, "users": 1, "course_levels": 5, "booking_rules": 3,
		"booking_type_catalog": 5, "contract_types": 6}
	for table, n := range want {
		if got := count(t, tpool, table); got != n {
			t.Errorf("%s: %d righe, attese %d", table, got, n)
		}
	}
	var hash, role, status, email string
	if err := tpool.QueryRow(ctx, `SELECT email, "passwordHash", role, status FROM users`).Scan(&email, &hash, &role, &status); err != nil {
		t.Fatal(err)
	}
	if email != "direttore@conservatorio.example.it" || role != "admin" || status != "approved" || !auth.VerifyPassword(hash, "Primoaccesso1") {
		t.Errorf("amministratore: %s %s %s", email, role, status)
	}

	inst, err := repo.Get(ctx, first.InstituteID)
	if err != nil {
		t.Fatal(err)
	}
	if inst.Status != platform.StatusActive || inst.Plan != Plan || inst.CanonicalHost != "prenotazioni.conservatorio.example.it" ||
		!slices.Equal(inst.Modules, tenancy.EntitlementKeys()) || inst.Timezone != "Europe/Rome" {
		t.Errorf("registro: %+v", inst)
	}

	// Secondo setup: stessi dati, account non toccato (anche con un'altra
	// password nell'ambiente).
	again := e.options()
	again.Admin.Password = "Altrapassword9"
	again.InstituteName = "Nome cambiato"
	second, err := Setup(ctx, again)
	if err != nil {
		t.Fatal(err)
	}
	if second.InstituteID != first.InstituteID || second.InstituteCreated || second.AdminCreated || second.AdminReset {
		t.Errorf("secondo setup: %+v", second)
	}
	for table, n := range want {
		if got := count(t, tpool, table); got != n {
			t.Errorf("dopo il secondo setup %s: %d righe, attese %d", table, got, n)
		}
	}
	var name string
	_ = tpool.QueryRow(ctx, `SELECT "passwordHash" FROM users`).Scan(&hash)
	_ = tpool.QueryRow(ctx, `SELECT name FROM institutes`).Scan(&name)
	if !auth.VerifyPassword(hash, "Primoaccesso1") || name != "Conservatorio di Prova" {
		t.Errorf("il secondo setup ha cambiato i dati: nome %q", name)
	}

	// Reimpostazione esplicita della password: sessioni invalidate.
	again.ResetAdminPassword = true
	third, err := Setup(ctx, again)
	if err != nil || !third.AdminReset {
		t.Fatalf("reimpostazione: %+v %v", third, err)
	}
	var tokenVersion int
	_ = tpool.QueryRow(ctx, `SELECT "passwordHash", "tokenVersion" FROM users`).Scan(&hash, &tokenVersion)
	if !auth.VerifyPassword(hash, "Altrapassword9") || tokenVersion != 1 {
		t.Errorf("password non reimpostata (tokenVersion %d)", tokenVersion)
	}

	// PUBLIC_URL cambiata e moduli tolti a mano: Reconcile riallinea.
	if _, err := repo.SetModules(ctx, inst.ID, []string{}, "prova"); err != nil {
		t.Fatal(err)
	}
	moved, err := config.LoadSelfHost(func(k string) string {
		return map[string]string{"PUBLIC_URL": "https://aule.conservatorio.example.it"}[k]
	})
	if err != nil {
		t.Fatal(err)
	}
	res, err := Reconcile(ctx, ReconcileOptions{Repo: repo, Secrets: e.secrets, SelfHost: moved, Log: quiet})
	if err != nil {
		t.Fatal(err)
	}
	if !res.HostChanged || !res.ModulesSynced || res.Institute.CanonicalHost != "aule.conservatorio.example.it" {
		t.Errorf("Reconcile: %+v", res)
	}
	tn, err := platform.NewTenancyRegistry(repo).LookupByHost(ctx, "aule.conservatorio.example.it")
	if err != nil || !tn.Active() || !tn.Entitled(tenancy.EntitlementMonteOre) {
		t.Errorf("registro dopo Reconcile: %v %v", tn, err)
	}
	// Seconda volta: nulla da fare.
	if res, err := Reconcile(ctx, ReconcileOptions{Repo: repo, Secrets: e.secrets, SelfHost: moved, Log: quiet}); err != nil || res.HostChanged || res.ModulesSynced {
		t.Errorf("Reconcile ripetuto: %+v %v", res, err)
	}
	// Uno slug diverso non è configurato.
	other := moved
	other.Slug = "altro"
	if _, err := Reconcile(ctx, ReconcileOptions{Repo: repo, Secrets: e.secrets, SelfHost: other, Log: quiet}); !errors.Is(err, ErrNotSetUp) {
		t.Errorf("slug non configurato: %v", err)
	}
}

func mustTemplate(t *testing.T, platformURL string) string {
	t.Helper()
	tmpl, err := config.DeriveDSNTemplate(platformURL)
	if err != nil {
		t.Fatal(err)
	}
	return tmpl
}

// TestIntegrazioneImport1x: un backup della 1.x (dump senza
// goose_db_version, con uploads/) sostituisce i dati dell'istituto e i file
// caricati finiscono nella cartella dell'istituto con lo stesso nome.
func TestIntegrazioneImport1x(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	res, err := Setup(ctx, e.options())
	if err != nil {
		t.Fatal(err)
	}
	e.tenantDB = res.DBName
	tdsn := strings.ReplaceAll(mustTemplate(t, e.platformURL), "{db}", res.DBName)
	tpool := e.pool(tdsn)
	ppool := e.pool(e.platformURL)
	repo := platform.NewRepository(ppool)

	// Dati «della 1.x»: un edificio e un utente, poi lo schema senza la
	// tabella di Goose, come un database della 1.x.
	if _, err := tpool.Exec(ctx, `
		INSERT INTO buildings ("instituteId", name, "createdAt", "updatedAt") SELECT id, 'Palazzo 1.x', now(), now() FROM institutes;
		INSERT INTO users (email, "firstName", "lastName", role, status, "isActive", "createdAt", "updatedAt")
			VALUES ('docente1x@conservatorio.example.it', 'Doc', 'Uno', 'docente', 'approved', true, now(), now());
		UPDATE institutes SET "logoUrl" = '/storage/logo-1x.png';
		DROP TABLE goose_db_version;`); err != nil {
		t.Fatal(err)
	}
	bcfg, err := config.LoadBackup(func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	bcfg.Dir = t.TempDir()
	bcfg.Timeout = 2 * time.Minute
	uploadsDir := t.TempDir()
	bcfg.UploadsDir = uploadsDir
	// Archivio «della 1.x»: solo il dump, i file si aggiungono sotto.
	bcfg.IncludeUploads = false
	svc := &backup.Service{Config: bcfg, DSN: func(context.Context, uuid.UUID) (string, error) { return tdsn, nil }}
	conn, err := tpool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	made, err := svc.Create(ctx, conn, backup.Tenant{ID: res.InstituteID, Loc: time.UTC}, backup.CreateOptions{Keep: backup.Keep{Daily: 7, Weekly: 4, Monthly: 3}})
	conn.Release()
	if err != nil {
		t.Fatal(err)
	}
	archive := withUploads(t, made.Path, map[string]string{
		"./uploads/logo-1x.png":    "\x89PNG logo",
		"./uploads/user-7-ab.webp": "RIFF foto",
		"./uploads/sotto/x.png":    "annidato",
		"./uploads/.gitkeep":       "",
	})

	// Dopo il backup l'istituto cambia: l'import deve riportarlo indietro e
	// rimettere goose_db_version.
	if _, err := tpool.Exec(ctx, `CREATE TABLE goose_db_version (id integer PRIMARY KEY GENERATED BY DEFAULT AS IDENTITY,
		version_id bigint NOT NULL, is_applied boolean NOT NULL, tstamp timestamp NOT NULL DEFAULT now());
		INSERT INTO goose_db_version (version_id, is_applied) VALUES (0, true), (1, true);
		INSERT INTO buildings ("instituteId", name, "createdAt", "updatedAt") SELECT id, 'Da togliere', now(), now() FROM institutes;`); err != nil {
		t.Fatal(err)
	}

	files, err := storage.NewFS(uploadsDir)
	if err != nil {
		t.Fatal(err)
	}
	// Un file presente prima dell'import sparisce: la cartella
	// dell'istituto diventa quella dell'archivio.
	if err := files.Put(ctx, res.InstituteID.String(), "vecchio.png", []byte("prima")); err != nil {
		t.Fatal(err)
	}
	opts := Import1xOptions{Archive: archive, Repo: repo, Secrets: e.secrets, SelfHost: e.selfHost,
		Restore: config.BackupRestore{Backup: bcfg}, Files: files, Log: quiet}

	dry := opts
	dry.DryRun = true
	if out, err := Import1x(ctx, dry); err != nil || !out.Restore.DryRun || !out.Restore.HasUploads || out.Restore.Uploads.Files != 2 {
		t.Fatalf("verifica: %+v %v", out, err)
	}
	out, err := Import1x(ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	if out.UploadsFrom != "archivio" || out.Uploads != 2 || out.Skipped != 1 || !out.Restore.Reactivated || out.Restore.Snapshot == "" {
		t.Fatalf("import: %+v", out)
	}
	tpool.Reset()
	var names []string
	rows, err := tpool.Query(ctx, `SELECT name FROM buildings ORDER BY name`)
	if err != nil {
		t.Fatal(err)
	}
	names, err = pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(names, []string{"Palazzo 1.x"}) {
		t.Errorf("edifici dopo l'import: %v", names)
	}
	var gooseMax int64
	if err := tpool.QueryRow(ctx, `SELECT max(version_id) FROM goose_db_version`).Scan(&gooseMax); err != nil || gooseMax != out.Restore.SchemaVersion {
		t.Errorf("goose dopo l'import: %d %v", gooseMax, err)
	}
	for name, body := range map[string]string{"logo-1x.png": "\x89PNG logo", "user-7-ab.webp": "RIFF foto"} {
		got, err := os.ReadFile(filepath.Join(uploadsDir, res.InstituteID.String(), name))
		if err != nil || string(got) != body {
			t.Errorf("file %s: %q %v", name, got, err)
		}
	}
	if _, err := os.Stat(filepath.Join(uploadsDir, res.InstituteID.String(), "vecchio.png")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("file precedente all'import ancora presente: %v", err)
	}
	if inst, _ := repo.Get(ctx, res.InstituteID); inst.Status != platform.StatusActive {
		t.Errorf("istituto dopo l'import: %s", inst.Status)
	}

	// Dalla cartella uploads/ della 1.x, al posto di quelli dell'archivio.
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "locandina-1.jpg"), []byte("JPEG"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "sotto"), 0o755); err != nil {
		t.Fatal(err)
	}
	opts.UploadsDir, opts.NoSnapshot = dir, true
	out, err = Import1x(ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	if out.UploadsFrom != "cartella" || out.Uploads != 1 || out.Skipped != 1 {
		t.Errorf("import dalla cartella: %+v", out)
	}
	if got, err := os.ReadFile(filepath.Join(uploadsDir, res.InstituteID.String(), "locandina-1.jpg")); err != nil || string(got) != "JPEG" {
		t.Errorf("locandina: %q %v", got, err)
	}
	opts.UploadsDir = filepath.Join(dir, "manca")
	if _, err := Import1x(ctx, opts); err == nil {
		t.Error("cartella uploads inesistente accettata")
	}
}

// withUploads riscrive l'archivio aggiungendo le voci date.
func withUploads(t *testing.T, src string, extra map[string]string) string {
	t.Helper()
	in, err := os.Open(src)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = in.Close() }()
	gz, err := gzip.NewReader(in)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(zw)
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if _, err := io.Copy(tw, tr); err != nil {
			t.Fatal(err)
		}
	}
	for _, dirName := range []string{"./uploads/", "./uploads/sotto/"} {
		if err := tw.WriteHeader(&tar.Header{Name: dirName, Typeflag: tar.TypeDir, Mode: 0o755}); err != nil {
			t.Fatal(err)
		}
	}
	for name, body := range extra {
		if err := tw.WriteHeader(&tar.Header{Name: name, Typeflag: tar.TypeReg, Mode: 0o644, Size: int64(len(body))}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "backup-1x.tar.gz")
	if err := os.WriteFile(out, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return out
}
