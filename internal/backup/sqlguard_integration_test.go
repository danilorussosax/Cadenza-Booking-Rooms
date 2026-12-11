package backup

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestIntegrazioneSQLGuardDumpVero: un dump vero di pg_dump (\restrict,
// COPY con barre, tabulazioni e "\." nei dati, funzioni con dollar-quote e
// barre) passa il controllo e si ripristina; lo stesso dump con un
// meta-comando a metà riga è rifiutato prima di psql, che non lo esegue.
func TestIntegrazioneSQLGuardDumpVero(t *testing.T) {
	e := newTestEnv(t)
	if out, err := exec.Command(mustTool(t, "pg_dump"), "--version").Output(); err == nil {
		t.Logf("%s", strings.TrimSpace(string(out)))
	}
	src := e.institute("guardia")
	ps := e.pool(src)
	ctx := context.Background()
	if _, err := ps.Exec(ctx, `
		CREATE TABLE guardia (id integer PRIMARY KEY, note text DEFAULT 'x'::text, "strano\nome" text);
		INSERT INTO guardia VALUES (1, E'barra \\! id\ttab', 'a'), (2, NULL, E'\\.'), (3, E'\\.\n\\! id', '$$');
		CREATE FUNCTION guardia_f() RETURNS text LANGUAGE sql AS $f$SELECT $x$\d+ \! no$x$ || ':nome'$f$;`); err != nil {
		t.Fatal(err)
	}
	svc := e.service(func() time.Time { return time.Date(2026, 12, 11, 1, 0, 0, 0, time.UTC) })
	conn, err := ps.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	res, err := svc.Create(ctx, conn, tenantOf(src), CreateOptions{Keep: Keep{30, 12, 12}})
	conn.Release()
	if err != nil {
		t.Fatal(err)
	}
	ex, err := Extract(res.Path, t.TempDir())
	if err != nil {
		t.Fatalf("dump di pg_dump rifiutato: %v", err)
	}
	dump, err := os.ReadFile(ex.SQLPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(dump), "COPY public.guardia") {
		t.Fatal("il dump non contiene i dati di prova")
	}
	want := dataOf(t, ps)

	r := &Restorer{Service: svc, Registry: e.repo, Secrets: e.secrets,
		Sleep: func(context.Context, time.Duration) error { return nil }}
	marker := filepath.Join(t.TempDir(), "eseguito")
	tampered := strings.Replace(string(dump), "\nCREATE TABLE public.guardia", "\nSELECT 1 \\! touch '"+marker+"'\n;\nCREATE TABLE public.guardia", 1)
	if tampered == string(dump) {
		t.Fatal("punto d'iniezione non trovato")
	}
	bad := makeTar(t, entry{name: "./database.sql", body: tampered}, entry{name: "./manifest.json", body: manifestPG})
	_, err = r.Restore(ctx, RestoreOptions{Institute: src.ID, Archive: bad, AllowUploaded: true, NoSnapshot: true, Schema1x: true})
	if !errors.Is(err, ErrUnsafeSQL) {
		t.Fatalf("dump manomesso: %v, atteso ErrUnsafeSQL", err)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("il meta-comando è stato eseguito")
	}

	// Il dump vero si ripristina, dati compresi.
	if _, err := ps.Exec(ctx, `DELETE FROM guardia`); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Restore(ctx, RestoreOptions{Institute: src.ID, Archive: res.Path, AllowUploaded: true, NoSnapshot: true}); err != nil {
		t.Fatal(err)
	}
	ps.Reset()
	if got := dataOf(t, ps); got != want {
		t.Fatalf("dati diversi dopo il ripristino:\n%s\n---\n%s", got, want)
	}
	var notes []string
	rows, err := ps.Query(ctx, `SELECT coalesce(note, '<null>') || '|' || "strano\nome" FROM guardia ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		notes = append(notes, s)
	}
	if strings.Join(notes, "§") != "barra \\! id\ttab|a§<null>|\\.§\\.\n\\! id|$$" {
		t.Fatalf("righe dopo il ripristino: %q", notes)
	}
}

func mustTool(t *testing.T, name string) string {
	t.Helper()
	p, err := exec.LookPath(name)
	if err != nil {
		t.Skipf("%s non trovato", name)
	}
	return p
}
