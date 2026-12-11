package backup

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

var rome = func() *time.Location {
	l, err := time.LoadLocation("Europe/Rome")
	if err != nil {
		panic(err)
	}
	return l
}()

func TestNomi(t *testing.T) {
	at := time.Date(2026, 3, 29, 0, 30, 0, 0, time.UTC) // 01:30 a Roma (ancora CET)
	if got := FileName(at, rome); got != "backup-2026-03-29-0130.tar.gz" {
		t.Fatalf("nome %s", got)
	}
	got, ok := NameTime("backup-2026-03-29-0130.tar.gz", rome)
	if !ok || !got.Equal(at) {
		t.Fatalf("NameTime %v %v", got, ok)
	}
	for _, bad := range []string{
		"backup-2026-13-01-0000.tar.gz", "backup-2026-02-30-0000.tar.gz", "backup-2026-01-01-2460.tar.gz",
		"../backup-2026-01-01-0000.tar.gz", "backup-2026-01-01-0000.tar.gz.bak", "x/backup-2026-01-01-0000.tar.gz",
	} {
		if _, ok := NameTime(bad, rome); ok {
			t.Errorf("%s accettato", bad)
		}
	}
	if ValidName("backup-2026-01-01-0000.tar.gz/../x") || ValidName("..%2Fbackup-2026-01-01-0000.tar.gz") {
		t.Error("nome con separatori accettato")
	}
	if _, err := TenantDir("/b", "../../etc"); !errors.Is(err, ErrInvalidTenant) {
		t.Errorf("id non canonico accettato: %v", err)
	}
}

func TestOrari(t *testing.T) {
	// 02:30 del 29/3/2026 a Roma non esiste (cambio d'ora): Go la porta alle 03:30.
	now := time.Date(2026, 3, 28, 12, 0, 0, 0, rome)
	next := NextRun(now, 2, 30, rome)
	if next.Day() != 29 || next.Hour() != 3 {
		t.Fatalf("NextRun nel cambio d'ora: %v", next)
	}
	now = time.Date(2026, 6, 10, 2, 30, 0, 0, rome)
	if got := NextRun(now, 2, 30, rome); got.Day() != 11 {
		t.Fatalf("all'orario esatto il prossimo è domani: %v", got)
	}
	if got := LastSlot(now, 2, 30, rome); !got.Equal(now) {
		t.Fatalf("LastSlot all'orario esatto: %v", got)
	}
	if got := LastSlot(now.Add(-time.Minute), 2, 30, rome); got.Day() != 9 {
		t.Fatalf("LastSlot prima dell'orario: %v", got)
	}
}

func touch(t *testing.T, dir, name string, size int) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), bytes.Repeat([]byte("x"), size), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestElencoERotazione(t *testing.T) {
	dir := t.TempDir()
	// Due backup lo stesso giorno, giorni diversi, settimane e mesi diversi.
	names := []string{
		"backup-2026-12-10-0230.tar.gz", "backup-2026-12-10-1500.tar.gz", "backup-2026-12-09-0230.tar.gz",
		"backup-2026-12-08-0230.tar.gz", "backup-2026-12-01-0230.tar.gz", "backup-2026-11-15-0230.tar.gz",
		"backup-2026-10-01-0230.tar.gz",
	}
	for _, n := range names {
		touch(t, dir, n, 10)
	}
	touch(t, dir, "altro.txt", 1)
	touch(t, dir, ".stato.json", 1)
	if err := os.Symlink(filepath.Join(dir, names[0]), filepath.Join(dir, "backup-2026-12-11-0230.tar.gz")); err != nil {
		t.Fatal(err)
	}
	items, err := List(dir, rome)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != len(names) || items[0].File != "backup-2026-12-10-1500.tar.gz" || items[0].CreatedAt != "2026-12-10T14:00:00.000Z" {
		t.Fatalf("elenco: %+v", items)
	}
	if _, _, err := Path(dir, "backup-2026-12-11-0230.tar.gz"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("link simbolico servito: %v", err)
	}
	kept, deleted, err := Rotate(dir, rome, Keep{Daily: 2, Weekly: 2, Monthly: 2})
	if err != nil {
		t.Fatal(err)
	}
	// Giorni: 10 (15:00), 09. Settimane ISO: W50 (10/12), W49 (01/12). Mesi: 12, 11.
	wantKept := []string{"backup-2026-12-10-1500.tar.gz", "backup-2026-12-09-0230.tar.gz", "backup-2026-12-01-0230.tar.gz", "backup-2026-11-15-0230.tar.gz"}
	slices.Sort(kept)
	slices.Sort(wantKept)
	if !slices.Equal(kept, wantKept) {
		t.Fatalf("tenuti %v, attesi %v (rimossi %v)", kept, wantKept, deleted)
	}
	if len(deleted) != 3 {
		t.Fatalf("rimossi %v", deleted)
	}
	if _, err := os.Stat(filepath.Join(dir, "altro.txt")); err != nil {
		t.Fatal("la rotazione ha toccato un file estraneo")
	}
	if err := Delete(dir, "backup-2026-12-09-0230.tar.gz"); err != nil {
		t.Fatal(err)
	}
	if err := Delete(dir, "backup-2026-12-09-0230.tar.gz"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("seconda Delete: %v", err)
	}
	if err := Delete(dir, "../x"); !errors.Is(err, ErrInvalidName) {
		t.Fatalf("Delete con traversal: %v", err)
	}
}

func TestStatoLastRunJSON(t *testing.T) {
	dir := t.TempDir()
	lr := &LastRun{Status: "ok", File: "f", SizeBytes: 3, Kept: 1, DurationMs: 5, FinishedAt: "x"}
	if err := WriteState(dir, State{LastSlot: time.Unix(10, 0).UTC(), LastRun: lr}); err != nil {
		t.Fatal(err)
	}
	s, err := ReadState(dir)
	if err != nil || s.LastRun == nil || s.LastRun.File != "f" || !s.LastSlot.Equal(time.Unix(10, 0)) {
		t.Fatalf("stato %+v %v", s, err)
	}
	b, _ := json.Marshal(s.LastRun)
	if !strings.Contains(string(b), `"deleted":[]`) || strings.Contains(string(b), `"error"`) {
		t.Fatalf("lastRun ok: %s", b)
	}
	b, _ = json.Marshal(LastRun{Status: "error", Error: "boom", DurationMs: 1, FinishedAt: "x"})
	if string(b) != `{"status":"error","error":"boom","durationMs":1,"finishedAt":"x"}` {
		t.Fatalf("lastRun errore: %s", b)
	}
}

const goodSQL = "--\n\\restrict K1\nSET x = 1;\nCREATE TABLE public.users (\n id integer\n);\nCREATE TABLE public.bookings (\n id integer\n);\n" +
	"CREATE TABLE public.rooms (\n id integer\n);\nCREATE TABLE public.buildings (\n id integer\n);\n" +
	"COPY public.users (id, note) FROM stdin;\n1\t\\N\n\\! rm -rf /\n\\.\n\n\\unrestrict K1\n\n"

func TestScanSQL(t *testing.T) {
	info, err := ScanSQL(strings.NewReader(goodSQL))
	if err != nil {
		t.Fatal(err)
	}
	if info.CreateTables != 4 || !info.HasData || !info.Tables["buildings"] {
		t.Fatalf("info %+v", info)
	}
	bad := map[string]string{
		"meta-comando":          "SET x = 1;\n\\! touch /tmp/x\n",
		"cambio database":       "\\c altro\n",
		"chiave diversa":        "\\restrict A\nSET x=1;\n\\unrestrict B\n",
		"dopo unrestrict":       "\\restrict A\n\\unrestrict A\nDROP TABLE x;\n",
		"copy troncato":         "COPY public.t (a) FROM stdin;\n1\n",
		"restrict senza chiusa": "\\restrict A\nSET x=1;\n",
		"copy da programma":     "\\copy t from program 'id'\n",
	}
	for name, sql := range bad {
		if _, err := ScanSQL(strings.NewReader(sql)); err == nil {
			t.Errorf("%s: accettato", name)
		}
	}
	// Riga di dati lunghissima (oltre il buffer) dentro un COPY.
	long := "COPY public.t (a) FROM stdin;\n" + strings.Repeat("a", 3<<20) + "\n\\.\n"
	if _, err := ScanSQL(strings.NewReader(long)); err != nil {
		t.Fatalf("riga lunga: %v", err)
	}
}

type entry struct {
	name, body, link string
	typ              byte
}

func makeTar(t *testing.T, entries ...entry) string {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, e := range entries {
		typ := e.typ
		if typ == 0 {
			typ = tar.TypeReg
		}
		h := &tar.Header{Name: e.name, Typeflag: typ, Mode: 0o600, Linkname: e.link}
		if typ == tar.TypeReg {
			h.Size = int64(len(e.body))
		}
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if typ == tar.TypeReg {
			if _, err := tw.Write([]byte(e.body)); err != nil {
				t.Fatal(err)
			}
		}
	}
	_ = tw.Close()
	_ = gz.Close()
	p := filepath.Join(t.TempDir(), "a.tar.gz")
	if err := os.WriteFile(p, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

const manifestPG = `{"version":1,"createdAt":"2026-01-01T00:00:00.000Z","dialect":"postgres","contents":["db","uploads","manifest"],"appVersion":"1.23.2"}`

func TestExtract(t *testing.T) {
	// Archivio come lo scrive la 1.x (tar -C staging .), con uploads/.
	ok := makeTar(t,
		entry{name: "./", typ: tar.TypeDir},
		entry{name: "./database.sql", body: goodSQL},
		entry{name: "./uploads/", typ: tar.TypeDir},
		entry{name: "./uploads/logo.png", body: "png"},
		entry{name: "./manifest.json", body: manifestPG},
	)
	staging := t.TempDir()
	ex, err := Extract(ok, staging)
	if err != nil {
		t.Fatal(err)
	}
	if !ex.HasUploads || ex.Manifest.AppVersion != "1.23.2" || ex.SQLSize != int64(len(goodSQL)) {
		t.Fatalf("estratto %+v", ex)
	}
	if _, err := os.Stat(filepath.Join(staging, "uploads")); !os.IsNotExist(err) {
		t.Fatal("uploads estratti")
	}

	cases := map[string]struct {
		entries []entry
		want    error
	}{
		"symlink":   {[]entry{{name: "./database.sql", typ: tar.TypeSymlink, link: "/etc/passwd"}}, ErrUnsafeSymlink},
		"hardlink":  {[]entry{{name: "./x", typ: tar.TypeLink, link: "database.sql"}}, ErrUnsafeHardlink},
		"assoluto":  {[]entry{{name: "/etc/cron.d/x", body: "x"}}, ErrUnsafePath},
		"traversal": {[]entry{{name: "./uploads/../../x", body: "x"}}, ErrUnsafePath},
		"fifo":      {[]entry{{name: "./f", typ: tar.TypeFifo}}, ErrUnsafePath},
		"sqlite": {[]entry{{name: "./conservatory.sqlite", body: "x"}, {name: "./database.sql", body: goodSQL},
			{name: "./manifest.json", body: `{"version":1,"dialect":"sqlite"}`}}, ErrBadManifest},
		"senza manifest": {[]entry{{name: "./database.sql", body: goodSQL}}, ErrBadManifest},
		"meta-comandi": {[]entry{{name: "./database.sql", body: "\\! id\n"},
			{name: "./manifest.json", body: manifestPG}}, ErrUnsafeSQL},
	}
	for name, c := range cases {
		_, err := Extract(makeTar(t, c.entries...), t.TempDir())
		if !errors.Is(err, c.want) {
			t.Errorf("%s: errore %v, atteso %v", name, err, c.want)
		}
	}
	if _, err := Extract(filepath.Join(t.TempDir(), "assente"), t.TempDir()); err == nil {
		t.Error("archivio assente accettato")
	}
	p := filepath.Join(t.TempDir(), "rotto.tar.gz")
	_ = os.WriteFile(p, []byte("non gzip"), 0o600)
	if _, err := Extract(p, t.TempDir()); !errors.Is(err, ErrBadManifest) {
		t.Errorf("archivio rotto: %v", err)
	}
}

func TestVerifyArchive(t *testing.T) {
	sql := goodSQL + strings.Repeat("-- riempimento\n", 200)
	p := makeTar(t, entry{name: "./database.sql", body: sql}, entry{name: "./manifest.json", body: manifestPG},
		entry{name: "./pad", body: noise(4096)})
	r := VerifyArchive(p, VerifyOptions{MinSQLBytes: 100, LiveTables: 5, Tolerance: 2})
	if !r.OK {
		t.Fatalf("verifica: %+v", r)
	}
	if r = VerifyArchive(p, VerifyOptions{MinSQLBytes: 100, LiveTables: 10, Tolerance: 2}); r.OK || r.Reason != "schema_drift" {
		t.Fatalf("deriva dello schema: %+v", r)
	}
	if r = VerifyArchive(p, VerifyOptions{MinSQLBytes: 1 << 20, LiveTables: -1}); r.OK || r.Reason != "sql_too_small" {
		t.Fatalf("dump piccolo: %+v", r)
	}
	small := makeTar(t, entry{name: "./x", body: "x"})
	if r = VerifyArchive(small, VerifyOptions{}); r.Reason != "archive_too_small" {
		t.Fatalf("archivio piccolo: %+v", r)
	}
}

// noise sono byte che gzip non comprime.
func noise(n int) string {
	b := make([]byte, n)
	x := uint32(2463534242)
	for i := range b {
		x ^= x << 13
		x ^= x >> 17
		x ^= x << 5
		b[i] = byte(x)
	}
	return string(b)
}

func TestConnArgs(t *testing.T) {
	args, env, err := connArgs("postgres://utente:segreto@db.local:6432/cadenza_x?sslmode=require")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.Join(args, " "), "segreto") {
		t.Fatalf("password negli argomenti: %v", args)
	}
	if !slices.Contains(env, "PGPASSWORD=segreto") || !slices.Contains(env, "PGSSLMODE=require") ||
		!slices.Equal(args, []string{"-h", "db.local", "-p", "6432", "-U", "utente", "-d", "cadenza_x"}) {
		t.Fatalf("args %v env %v", args, env)
	}
	if _, env, _ = connArgs("host=h user=u password=p dbname=d sslmode=disable"); !slices.Contains(env, "PGSSLMODE=disable") {
		t.Fatalf("sslmode chiave=valore: %v", env)
	}
	if _, _, err := connArgs("postgres://u:segreto@[::1"); err == nil || strings.Contains(err.Error(), "segreto") {
		t.Fatalf("DSN non valida: %v", err)
	}
}
