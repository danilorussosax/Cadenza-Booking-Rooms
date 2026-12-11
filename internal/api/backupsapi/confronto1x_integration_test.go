package backupsapi_test

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit/confronto"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/backup"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/config"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/platform"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/testpg"
)

// cmpCase è una richiesta mandata alla 1.x e alla 2.0. Nel percorso
// "{file}" diventa l'ultimo backup creato da ciascuna versione; body può
// essere una funzione, valutata al momento.
type cmpCase struct {
	name, method, path, who string
	body                    any
	// voluta, se non vuota, è una differenza voluta: si confrontano stato
	// (goStatus se diverso da zero) e codice, non il messaggio.
	voluta   string
	goStatus int
}

var backupNameRE = regexp.MustCompile(`^backup-\d{4}-\d{2}-\d{2}-\d{4}\.tar\.gz$`)

// normalize toglie ciò che dipende dalla macchina: cartelle e percorsi,
// dimensioni dei file (dump diversi), nomi dei backup creati adesso, istanti.
func normalize(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			switch {
			case k == "backupDir" || k == "path":
				out[k] = "<percorso>"
			case k == "sizeBytes":
				if n, ok := val.(float64); ok && n > 0 {
					out[k] = "<byte>"
				} else {
					out[k] = val
				}
			default:
				out[k] = normalize(val)
			}
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, val := range x {
			out[i] = normalize(val)
		}
		return out
	case string:
		if backupNameRE.MatchString(x) && !strings.HasPrefix(x, "backup-2020-") {
			return "<backup>"
		}
	}
	return confronto.Normalize(v)
}

// TestIntegrazioneConfronto1xBackup confronta le risposte JSON delle rotte
// dei backup con la 1.x (routes/backups.js con lo scheduler acceso), sullo
// stesso seed: elenco, impostazioni, stato dello scheduler, backup, download,
// upload, cancellazione ed errori. In fondo ripristina con il comando della
// 2.0 l'archivio prodotto dalla 1.x su un database nuovo e confronta i dati.
// Si salta senza CADENZA_CONFRONTO_1X=1.
func TestIntegrazioneConfronto1xBackup(t *testing.T) {
	if os.Getenv(confronto.Env) != "1" {
		t.Skipf("%s non impostata: confronto con la 1.x saltato", confronto.Env)
	}
	node := startNode1x(t, confronto.SeedUsers)
	g := newGoBackups(t, t.TempDir())
	gt := g.tenant(t, "confronto", confronto.SeedUsers)
	// Un file caricato nella cartella dell'istituto della 2.0: il backup lo
	// contiene sotto uploads/, come la 1.x.
	goUploads := filepath.Join(g.svc.Config.UploadsDir, gt.ID.String())
	if err := os.MkdirAll(goUploads, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(goUploads, "institute-1-1765000000000.png"), []byte("\x89PNG logo 2.0"), 0o644); err != nil {
		t.Fatal(err)
	}

	last := map[string]string{} // ultimo backup creato: "1x" e "go"
	archive1x := func() []byte {
		data, err := os.ReadFile(filepath.Join(node.Dir, last["1x"]))
		if err != nil {
			t.Fatalf("archivio della 1.x: %v", err)
		}
		return data
	}
	upload := func(name string) func() any {
		return func() any { return multipartFile(t, "file", name, archive1x()) }
	}
	const (
		vMsgRestore = "istruzioni della 2.0: ripristino dal control-plane"
		vMsgRestart = "riavvio mai consentito a un istituto"
		vMsgUpload  = "il messaggio non rimanda più al pulsante «Ripristina»"
	)
	cases := []cmpCase{
		{name: "elenco vuoto", method: "GET", path: "/api/admin/backups", who: "admin"},
		{name: "stato scheduler", method: "GET", path: "/api/admin/backups/scheduler-status", who: "admin"},
		{name: "elenco anonimo", method: "GET", path: "/api/admin/backups"},
		{name: "elenco studente", method: "GET", path: "/api/admin/backups", who: "studente"},
		{name: "elenco admin in attesa", method: "GET", path: "/api/admin/backups", who: "pending",
			voluta: "admin non approvato rifiutato (decisione del 10/12, difetto 13)", goStatus: 403},
		{name: "settings vuote", method: "PUT", path: "/api/admin/backups/settings", who: "admin", body: map[string]any{}},
		{name: "settings non oggetto", method: "PUT", path: "/api/admin/backups/settings", who: "admin", body: []int{1}},
		{name: "settings booleano non valido", method: "PUT", path: "/api/admin/backups/settings", who: "admin", body: map[string]any{"autoEnabled": "si"}},
		{name: "settings ora fuori limite", method: "PUT", path: "/api/admin/backups/settings", who: "admin", body: map[string]any{"scheduledHour": 24}},
		{name: "settings non intero", method: "PUT", path: "/api/admin/backups/settings", who: "admin", body: map[string]any{"keepWeekly": 1.5}},
		{name: "settings primo errore", method: "PUT", path: "/api/admin/backups/settings", who: "admin", body: map[string]any{"keepMonthly": 0, "autoEnabled": 1}},
		{name: "settings minuto null", method: "PUT", path: "/api/admin/backups/settings", who: "admin", body: map[string]any{"scheduledMinute": nil}},
		{name: "settings stringhe numeriche", method: "PUT", path: "/api/admin/backups/settings", who: "admin", body: map[string]any{"keepDaily": "7", "autoRestartEnabled": true, "extra": 1}},
		{name: "settings invariate", method: "PUT", path: "/api/admin/backups/settings", who: "admin", body: map[string]any{"keepDaily": 7}},
		{name: "settings spegni", method: "PUT", path: "/api/admin/backups/settings", who: "admin", body: map[string]any{"autoEnabled": false}},
		{name: "stato spento", method: "GET", path: "/api/admin/backups/scheduler-status", who: "admin"},
		{name: "settings riaccendi", method: "PUT", path: "/api/admin/backups/settings", who: "admin", body: map[string]any{"autoEnabled": true, "scheduledHour": 3, "keepWeekly": 4}},
		{name: "backup adesso", method: "POST", path: "/api/admin/backups/now", who: "admin"},
		{name: "elenco con un backup", method: "GET", path: "/api/admin/backups", who: "admin"},
		{name: "download nome non valido", method: "GET", path: "/api/admin/backups/x.tar.gz/download", who: "admin"},
		{name: "download assente", method: "GET", path: "/api/admin/backups/backup-2019-01-01-0000.tar.gz/download", who: "admin"},
		{name: "download", method: "GET", path: "/api/admin/backups/{file}/download", who: "admin"},
		{name: "restore nome non valido", method: "POST", path: "/api/admin/backups/abc/restore", who: "admin", body: map[string]any{"confirm": "RESTORE"}},
		{name: "restore senza conferma", method: "POST", path: "/api/admin/backups/{file}/restore", who: "admin", body: map[string]any{"confirm": "restore"}},
		{name: "restore assente", method: "POST", path: "/api/admin/backups/backup-2019-01-01-0000.tar.gz/restore", who: "admin", body: map[string]any{"confirm": "RESTORE"}},
		{name: "restore", method: "POST", path: "/api/admin/backups/{file}/restore", who: "admin", body: map[string]any{"confirm": "RESTORE"}, voluta: vMsgRestore},
		{name: "restart", method: "POST", path: "/api/admin/backups/restart", who: "admin", voluta: vMsgRestart},
		{name: "upload senza file", method: "POST", path: "/api/admin/backups/upload", who: "admin", body: map[string]any{"file": "x"}},
		{name: "upload nome non valido", method: "POST", path: "/api/admin/backups/upload", who: "admin", body: upload("dump.tar.gz")},
		{name: "upload archivio della 1.x", method: "POST", path: "/api/admin/backups/upload", who: "admin", body: upload("backup-2020-01-01-0000.tar.gz"), voluta: vMsgUpload},
		{name: "upload duplicato", method: "POST", path: "/api/admin/backups/upload", who: "admin", body: upload("backup-2020-01-01-0000.tar.gz")},
		{name: "upload estensione", method: "POST", path: "/api/admin/backups/upload", who: "admin", body: upload("backup.zip"),
			voluta: "errore del fileFilter di multer: 400 UPLOAD_FAILED invece del 500 del gestore centrale", goStatus: 400},
		{name: "elenco con il caricato", method: "GET", path: "/api/admin/backups", who: "admin"},
		{name: "delete nome non valido", method: "DELETE", path: "/api/admin/backups/nonvalido", who: "admin"},
		{name: "delete assente", method: "DELETE", path: "/api/admin/backups/backup-2019-01-01-0000.tar.gz", who: "admin"},
		{name: "delete caricato", method: "DELETE", path: "/api/admin/backups/backup-2020-01-01-0000.tar.gz", who: "admin"},
		{name: "stato finale", method: "GET", path: "/api/admin/backups/scheduler-status", who: "admin"},
	}
	tables := []confronto.Table{{Name: "backup_settings", Query: `SELECT to_jsonb(b) FROM backup_settings b ORDER BY id`}}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			body := c.body
			if f, ok := body.(func() any); ok {
				body = f()
			}
			want := node.do(t, c.method, strings.ReplaceAll(c.path, "{file}", last["1x"]), c.who, body)
			got := gt.do(t, c.method, strings.ReplaceAll(c.path, "{file}", last["go"]), c.who, body)
			if os.Getenv("CADENZA_CONFRONTO_DUMP") != "" {
				t.Logf("1.x %d %s\n2.0 %d %.400s", want.Status, want.Body, got.Status, got.Body)
			}
			if c.method == "POST" && strings.HasSuffix(c.path, "/now") {
				var a, b struct{ File string }
				_ = json.Unmarshal(want.Body, &a)
				_ = json.Unmarshal(got.Body, &b)
				last["1x"], last["go"] = a.File, b.File
			}
			wantStatus := want.Status
			if c.goStatus != 0 {
				wantStatus = c.goStatus
			}
			if got.Status != wantStatus {
				t.Fatalf("stato: 1.x %d, 2.0 %d (atteso %d)\n1.x %s\n2.0 %.400s", want.Status, got.Status, wantStatus, want.Body, got.Body)
			}
			if c.voluta != "" {
				t.Logf("differenza voluta: %s (1.x %d %.300s)", c.voluta, want.Status, want.Body)
			}
			ctW, ctG := mediaType(want.Header.Get("Content-Type")), mediaType(got.Header.Get("Content-Type"))
			if c.goStatus == 0 && ctW != ctG {
				t.Errorf("Content-Type: 1.x %q, 2.0 %q", ctW, ctG)
			}
			if ctW != "application/json" || ctG != "application/json" {
				// Download: allegato con lo stesso nome dello stesso tipo.
				if !strings.Contains(want.Header.Get("Content-Disposition"), "attachment") ||
					!strings.Contains(got.Header.Get("Content-Disposition"), "attachment; filename="+last["go"]) {
					t.Errorf("Content-Disposition: 1.x %q, 2.0 %q", want.Header.Get("Content-Disposition"), got.Header.Get("Content-Disposition"))
				}
				return
			}
			var wv, gv any
			if err := json.Unmarshal(want.Body, &wv); err != nil {
				t.Fatalf("1.x non JSON: %s", want.Body)
			}
			if err := json.Unmarshal(got.Body, &gv); err != nil {
				t.Fatalf("2.0 non JSON: %s", got.Body)
			}
			wv, gv = normalize(wv), normalize(gv)
			if c.voluta != "" {
				// Si confronta il codice (se lo stato è lo stesso), non il messaggio.
				wm, _ := wv.(map[string]any)
				gm, _ := gv.(map[string]any)
				if c.goStatus == 0 && wm["code"] != gm["code"] {
					t.Errorf("codice: 1.x %v, 2.0 %v", wm["code"], gm["code"])
				}
				return
			}
			if diffs := confronto.Diff("", wv, gv); len(diffs) > 0 {
				t.Errorf("%d differenze nel corpo (1.x → 2.0):\n%s\n1.x %s\n2.0 %s", len(diffs), strings.Join(diffs, "\n"), want.Body, got.Body)
			}
			wantDB, gotDB := confronto.Snapshot(t, node.Pool, tables), confronto.Snapshot(t, gt.Pool, tables)
			if diffs := confronto.Diff("db", wantDB, gotDB); len(diffs) > 0 {
				t.Errorf("%d differenze nel database:\n%s", len(diffs), strings.Join(diffs, "\n"))
			}
		})
	}

	t.Run("archivio della 2.0 leggibile dalla 1.x", func(t *testing.T) {
		check1xReadable(t, filepath.Join(gt.Dir, last["go"]), []string{"./uploads/institute-1-1765000000000.png"})
	})
	t.Run("ripristino dell'archivio della 1.x", func(t *testing.T) {
		restore1xArchive(t, g.svc, filepath.Join(node.Dir, last["1x"]), node.Pool)
	})
}

func mediaType(ct string) string {
	mt, _, _ := strings.Cut(ct, ";")
	return strings.TrimSpace(mt)
}

// fakeRegistry è un registro con un solo istituto.
type fakeRegistry struct {
	inst   platform.Institute
	events []platform.Status
}

func (f *fakeRegistry) Get(context.Context, uuid.UUID) (platform.Institute, error) {
	return f.inst, nil
}

func (f *fakeRegistry) Transition(_ context.Context, _ uuid.UUID, to platform.Status, _ string) (platform.Institute, error) {
	if err := platform.ValidateTransition(f.inst.Status, to); err != nil {
		return platform.Institute{}, err
	}
	f.inst.Status = to
	f.events = append(f.events, to)
	return f.inst, nil
}

func (f *fakeRegistry) SetSchemaVersion(_ context.Context, _ uuid.UUID, v int64) error {
	f.inst.SchemaVersion = v
	return nil
}

// restore1xArchive ripristina con backup.Restorer un archivio prodotto dalla
// 1.x su un database nuovo (cadenza_<hex>) e confronta tutte le tabelle con
// il database della 1.x.
func restore1xArchive(t *testing.T, svc *backup.Service, archive string, src *pgxpool.Pool) {
	ctx := context.Background()
	// La 1.x copia nel backup la propria backend/uploads (ignora
	// UPLOADS_DIR), vuota nel checkout: i file caricati si aggiungono alla
	// copia dell'archivio, come li scriverebbe tar -C staging . della 1.x.
	uploads1x := map[string]string{"institute-1-1700000000000.png": "\x89PNG logo 1.x", "room-2-1700000000001.webp": "RIFF aula"}
	archive = withUploads1x(t, archive, uploads1x)
	baseURL := os.Getenv(testpg.EnvURL)
	admin, err := pgx.Connect(ctx, baseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = admin.Close(context.Background()) }()
	id := uuid.NewV4()
	names, err := platform.DDLNamesFor(id)
	if err != nil {
		t.Fatal(err)
	}
	ident := pgx.Identifier{names.Database}.Sanitize()
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+ident); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		c, err := pgx.Connect(context.Background(), baseURL)
		if err == nil {
			_, _ = c.Exec(context.Background(), "DROP DATABASE IF EXISTS "+ident+" WITH (FORCE)")
			_ = c.Close(context.Background())
		}
	})
	u, _ := url.Parse(baseURL)
	u.Path = "/{db}"
	secrets, err := config.NewDSNTemplateStore(strings.Replace(u.String(), "%7Bdb%7D", "{db}", 1))
	if err != nil {
		t.Fatal(err)
	}
	reg := &fakeRegistry{inst: platform.Institute{ID: id, Status: platform.StatusActive, Timezone: "Europe/Rome",
		DBName: names.Database, DBSecretRef: config.DSNTemplateRef(names.Database)}}
	r := &backup.Restorer{Service: svc, Registry: reg, Secrets: secrets,
		Sleep: func(context.Context, time.Duration) error { return nil }}
	res, err := r.Restore(ctx, backup.RestoreOptions{Institute: id, Archive: archive, AllowUploaded: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.Manifest.Dialect != "postgres" || res.Manifest.AppVersion == "" || !res.Reactivated ||
		strings.Join(statusNames(reg.events), ",") != "suspended,active" {
		t.Fatalf("ripristino: %+v, transizioni %v", res, reg.events)
	}
	dsn, _ := secrets.TenantDSN(ctx, reg.inst.DBSecretRef, reg.inst.DBName)
	dst, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer dst.Close()
	if a, b := allData(t, src), allData(t, dst); a != b {
		t.Fatalf("dati diversi dopo il ripristino dell'archivio della 1.x:\n%.2000s\n---\n%.2000s", a, b)
	}
	// I file caricati della 1.x (cartella piatta) sono nella cartella
	// dell'istituto, identici.
	want := map[string]string{}
	for name, body := range uploads1x {
		want[name] = sha256Hex([]byte(body))
	}
	got := fileHashes(t, filepath.Join(svc.Config.UploadsDir, id.String()))
	if !maps.Equal(want, got) || !res.UploadsRestored || res.Uploads.Files != len(want) {
		t.Fatalf("file caricati dopo il ripristino della 1.x: %v, attesi %v (%+v)", got, want, res)
	}
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// withUploads1x copia l'archivio aggiungendo i file sotto ./uploads/ (dopo
// le voci esistenti, compresa la cartella ./uploads/ della 1.x).
func withUploads1x(t *testing.T, src string, files map[string]string) string {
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
	dst := filepath.Join(t.TempDir(), filepath.Base(src))
	out, err := os.Create(dst)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = out.Close() }()
	zw := gzip.NewWriter(out)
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
	for name, body := range files {
		if err := tw.WriteHeader(&tar.Header{Name: "./uploads/" + name, Typeflag: tar.TypeReg, Mode: 0o644, Size: int64(len(body))}); err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(tw, body); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return dst
}

// fileHashes è nome → sha256 dei file regolari di dir.
func fileHashes(t *testing.T, dir string) map[string]string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, e := range entries {
		if !e.Type().IsRegular() {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(data)
		out[e.Name()] = hex.EncodeToString(sum[:])
	}
	return out
}

// check1xReadable controlla l'archivio della 2.0 con validateTarball della
// 1.x (services/backupRestore.js, tar di sistema) ed elenca le voci come le
// vede tar: manifest, dump e file caricati sotto uploads/.
func check1xReadable(t *testing.T, archive string, wantUploads []string) {
	t.Helper()
	root := moduleRoot(t)
	script := `require(process.argv[1]).validateTarball(process.argv[2]).then(() => console.log('ok'), (e) => { console.error(e.code || e.message); process.exit(1); })`
	cmd := exec.Command("node", "-e", script, filepath.Join(root, "backend", "services", "backupRestore.js"), archive)
	cmd.Env = append(os.Environ(), "NODE_ENV=test", "UPLOADS_DIR="+t.TempDir())
	if out, err := cmd.CombinedOutput(); err != nil || !strings.Contains(string(out), "ok") {
		t.Fatalf("validateTarball della 1.x: %v\n%s", err, out)
	}
	out, err := exec.Command("tar", "-tzf", archive).Output()
	if err != nil {
		t.Fatal(err)
	}
	list := strings.Fields(string(out))
	for _, want := range append([]string{"./manifest.json", "./database.sql", "./uploads/"}, wantUploads...) {
		if !slices.Contains(list, want) {
			t.Errorf("voce %s assente dall'archivio della 2.0: %v", want, list)
		}
	}
}

func statusNames(s []platform.Status) []string {
	out := make([]string, len(s))
	for i, v := range s {
		out[i] = string(v)
	}
	return out
}

// allData è il contenuto di tutte le tabelle di public, in UTC.
func allData(t *testing.T, p *pgxpool.Pool) string {
	t.Helper()
	ctx := context.Background()
	c, err := p.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Release()
	if _, err := c.Exec(ctx, `SET TIME ZONE 'UTC'`); err != nil {
		t.Fatal(err)
	}
	rows, err := c.Query(ctx, `SELECT table_name FROM information_schema.tables
		WHERE table_schema = 'public' AND table_type = 'BASE TABLE' ORDER BY table_name`)
	if err != nil {
		t.Fatal(err)
	}
	tables, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for _, tb := range tables {
		var s *string
		q := `SELECT json_agg(x ORDER BY x::text)::text FROM ` + pgx.Identifier{tb}.Sanitize() + ` x`
		if err := c.QueryRow(ctx, q).Scan(&s); err != nil {
			t.Fatalf("%s: %v", tb, err)
		}
		v := "[]"
		if s != nil {
			v = *s
		}
		if tb == "goose_db_version" {
			v = regexp.MustCompile(`"tstamp":"[^"]*"`).ReplaceAllString(v, `"tstamp":"<t>"`)
		}
		b.WriteString(tb + "=" + v + "\n")
	}
	return b.String()
}
