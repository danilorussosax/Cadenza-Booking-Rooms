package backup

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/platform"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/storage"
)

// hashDir è nome → sha256 dei file regolari di dir (nil se dir non c'è).
func hashDir(t *testing.T, dir string) map[string]string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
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

// tarEntries legge le voci regolari di un archivio (nome → contenuto).
func tarEntries(t *testing.T, p string) map[string]string {
	t.Helper()
	f, err := os.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(gz)
	out := map[string]string{}
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return out
		}
		if err != nil {
			t.Fatal(err)
		}
		if h.Typeflag != tar.TypeReg {
			continue
		}
		data, err := io.ReadAll(tr)
		if err != nil {
			t.Fatal(err)
		}
		out[h.Name] = string(data)
	}
}

func randomBytes(t *testing.T, n int) []byte {
	t.Helper()
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	return b
}

// noStaging controlla che nella cartella dei file caricati restino solo le
// cartelle degli istituti (niente .ripristino-* o .precedente-*).
func noStaging(t *testing.T, base string) {
	t.Helper()
	entries, err := os.ReadDir(base)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") {
			t.Errorf("cartella temporanea rimasta: %s", e.Name())
		}
	}
}

// TestIntegrazioneBackupFileCaricati: i file caricati dell'istituto entrano
// nel backup sotto uploads/ (con conteggio e dimensione nel manifest),
// tornano identici con il ripristino su un altro istituto, che sostituisce
// la sua cartella (i file precedenti restano nello snapshot), e gli altri
// istituti non si toccano.
func TestIntegrazioneBackupFileCaricati(t *testing.T) {
	e := newTestEnv(t)
	ctx := context.Background()
	fsStore, err := storage.NewFS(e.cfg.UploadsDir)
	if err != nil {
		t.Fatal(err)
	}
	src, dst, other := e.institute("file-sorgente"), e.institute("file-destinazione"), e.institute("file-altro")
	ps := e.pool(src)
	seed(t, ps, "")
	seed(t, e.pool(dst), "")
	put := func(inst platform.Institute, name string, data []byte) {
		t.Helper()
		if err := fsStore.Put(ctx, inst.ID.String(), name, data); err != nil {
			t.Fatal(err)
		}
	}
	put(src, "institute-1-1765000000000.png", randomBytes(t, 70_000))
	put(src, "room-3-1765000000001.webp", randomBytes(t, 1234))
	put(src, "vuoto.txt", nil)
	put(dst, "vecchio.png", []byte("file della destinazione prima del ripristino"))
	put(other, "altro.png", []byte("di un altro istituto"))
	srcDir := filepath.Join(e.cfg.UploadsDir, src.ID.String())
	// Da non copiare: un temporaneo di Put, una sottocartella, un link verso
	// il file di un altro istituto.
	if err := os.WriteFile(filepath.Join(srcDir, ".tmp-0011"), []byte("a metà"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(srcDir, "sotto"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(e.cfg.UploadsDir, other.ID.String(), "altro.png"), filepath.Join(srcDir, "link.png")); err != nil {
		t.Fatal(err)
	}
	wantSrc := hashDir(t, srcDir)
	delete(wantSrc, ".tmp-0011")
	wantOther := hashDir(t, filepath.Join(e.cfg.UploadsDir, other.ID.String()))

	clock := time.Date(2026, 12, 10, 1, 30, 0, 0, time.UTC)
	svc := e.service(func() time.Time { return clock })
	conn, err := ps.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	res, err := svc.Create(ctx, conn, tenantOf(src), CreateOptions{Keep: Keep{30, 12, 12}})
	if err != nil {
		conn.Release()
		t.Fatal(err)
	}
	rep, err := svc.Verify(ctx, conn, tenantOf(src), res.File)
	conn.Release()
	if err != nil || !rep.OK || !slices.ContainsFunc(rep.Checks, func(c Check) bool { return c.Name == "uploads_consistent" && c.OK }) {
		t.Fatalf("verifica: %+v %v", rep, err)
	}

	// Archivio: uploads/<nome> come la 1.x, manifest con i conteggi.
	ents := tarEntries(t, res.Path)
	var names []string
	for n := range ents {
		names = append(names, n)
	}
	slices.Sort(names)
	wantNames := []string{"./database.sql", "./manifest.json", "./uploads/institute-1-1765000000000.png", "./uploads/room-3-1765000000001.webp", "./uploads/vuoto.txt"}
	if !slices.Equal(names, wantNames) {
		t.Fatalf("voci dell'archivio: %v", names)
	}
	var m Manifest
	if err := json.Unmarshal([]byte(ents["./manifest.json"]), &m); err != nil {
		t.Fatal(err)
	}
	if m.Uploads == nil || m.Uploads.Files != 3 || m.Uploads.Bytes != 70_000+1234 ||
		!slices.Equal(m.Contents, []string{"db", "uploads", "manifest"}) {
		t.Fatalf("manifest: %+v (uploads %+v)", m, m.Uploads)
	}

	// Ripristino su un altro istituto: stessi file, stessi hash.
	r := &Restorer{Service: svc, Registry: e.repo, Secrets: e.secrets, Sleep: func(context.Context, time.Duration) error { return nil }}
	out, err := r.Restore(ctx, RestoreOptions{Institute: dst.ID, Archive: res.Path, AllowUploaded: true})
	if err != nil {
		t.Fatal(err)
	}
	if !out.HasUploads || !out.UploadsRestored || out.Uploads != *m.Uploads || out.UploadsIgnored != 0 || out.UploadsLeftover != "" {
		t.Fatalf("ripristino: %+v", out)
	}
	dstDir := filepath.Join(e.cfg.UploadsDir, dst.ID.String())
	got := hashDir(t, dstDir)
	delete(wantSrc, "link.png") // non è un file regolare: non copiato
	if len(got) != len(wantSrc) {
		t.Fatalf("file dopo il ripristino: %v, attesi %v", got, wantSrc)
	}
	for n, h := range wantSrc {
		if got[n] != h {
			t.Errorf("file %s: hash %s, atteso %s", n, got[n], h)
		}
	}
	if info, err := os.Stat(dstDir); err != nil || info.Mode().Perm() != 0o755 {
		t.Errorf("cartella ripristinata: %v %v", info, err)
	}
	// I file precedenti della destinazione sono nello snapshot.
	snap := tarEntries(t, out.Snapshot)
	if snap["./uploads/vecchio.png"] != "file della destinazione prima del ripristino" {
		t.Errorf("snapshot senza i file precedenti: %v", snap)
	}
	// Isolamento: l'altro istituto e la sorgente non cambiano.
	if g := hashDir(t, filepath.Join(e.cfg.UploadsDir, other.ID.String())); len(g) != 1 || g["altro.png"] != wantOther["altro.png"] {
		t.Errorf("file dell'altro istituto cambiati: %v", g)
	}
	if _, err := os.Lstat(filepath.Join(srcDir, "link.png")); err != nil {
		t.Errorf("sorgente modificata: %v", err)
	}
	noStaging(t, e.cfg.UploadsDir)

	// BACKUP_INCLUDE_UPLOADS=false: solo il database; il ripristino di quel
	// backup lascia i file come sono.
	put(dst, "dopo.png", []byte("caricato dopo il ripristino"))
	before := hashDir(t, dstDir)
	svc.Config.IncludeUploads = false
	clock = clock.Add(time.Hour)
	conn, err = ps.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	dbOnly, err := svc.Create(ctx, conn, tenantOf(src), CreateOptions{Keep: Keep{30, 12, 12}})
	conn.Release()
	if err != nil {
		t.Fatal(err)
	}
	svc.Config.IncludeUploads = true
	ex, err := Extract(dbOnly.Path, t.TempDir())
	if err != nil || ex.HasUploads || ex.Manifest.Uploads != nil || slices.Contains(ex.Manifest.Contents, "uploads") {
		t.Fatalf("backup senza file: %+v %v", ex, err)
	}
	out, err = r.Restore(ctx, RestoreOptions{Institute: dst.ID, Archive: dbOnly.Path, AllowUploaded: true, NoSnapshot: true})
	if err != nil || out.HasUploads || out.UploadsRestored {
		t.Fatalf("ripristino senza file: %+v %v", out, err)
	}
	if g := hashDir(t, dstDir); len(g) != len(before) || g["dopo.png"] != before["dopo.png"] {
		t.Errorf("file toccati da un backup che non li contiene: %v", g)
	}
	noStaging(t, e.cfg.UploadsDir)
}

// TestIntegrazioneBackupFileCaricatiRifiutati: un archivio con un link, un
// traversal o un conteggio diverso dal manifest in uploads/ non si
// ripristina, e né il database né i file dell'istituto cambiano.
func TestIntegrazioneBackupFileCaricatiRifiutati(t *testing.T) {
	e := newTestEnv(t)
	ctx := context.Background()
	inst := e.institute("file-rifiutati")
	p := e.pool(inst)
	seed(t, p, "")
	fsStore, err := storage.NewFS(e.cfg.UploadsDir)
	if err != nil {
		t.Fatal(err)
	}
	if err := fsStore.Put(ctx, inst.ID.String(), "attuale.png", []byte("attuale")); err != nil {
		t.Fatal(err)
	}
	svc := e.service(nil)
	svc.Config.IncludeUploads = false
	conn, err := p.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	res, err := svc.Create(ctx, conn, tenantOf(inst), CreateOptions{Keep: Keep{30, 12, 12}})
	conn.Release()
	if err != nil {
		t.Fatal(err)
	}
	base := tarEntries(t, res.Path)
	dump := entry{name: "./database.sql", body: base["./database.sql"]}
	want := dataOf(t, p)
	dir := filepath.Join(e.cfg.UploadsDir, inst.ID.String())
	wantFiles := hashDir(t, dir)
	manifest2 := `{"version":1,"createdAt":"2026-12-10T01:30:00.000Z","dialect":"postgres","contents":["db","uploads","manifest"],"generator":"cadenza-2","uploads":{"files":2,"bytes":2}}`

	r := &Restorer{Service: svc, Registry: e.repo, Secrets: e.secrets, Sleep: func(context.Context, time.Duration) error { return nil }}
	cases := map[string]struct {
		archive string
		want    error
	}{
		"symlink": {makeTar(t, dump, entry{name: "./manifest.json", body: manifestPG},
			entry{name: "./uploads/", typ: tar.TypeDir}, entry{name: "./uploads/x.png", typ: tar.TypeSymlink, link: "/etc/passwd"}), ErrUnsafeSymlink},
		"hardlink": {makeTar(t, dump, entry{name: "./manifest.json", body: manifestPG},
			entry{name: "./uploads/x.png", typ: tar.TypeLink, link: "database.sql"}), ErrUnsafeHardlink},
		"traversal": {makeTar(t, dump, entry{name: "./manifest.json", body: manifestPG},
			entry{name: "./uploads/../../../fuori.png", body: "x"}), ErrUnsafePath},
		"assoluto": {makeTar(t, dump, entry{name: "./manifest.json", body: manifestPG},
			entry{name: "/uploads/x.png", body: "x"}), ErrUnsafePath},
		"duplicato": {makeTar(t, dump, entry{name: "./manifest.json", body: manifestPG},
			entry{name: "./uploads/x.png", body: "a"}, entry{name: "uploads/x.png", body: "b"}), ErrBadManifest},
		"manifest diverso": {makeTar(t, dump, entry{name: "./manifest.json", body: manifest2},
			entry{name: "./uploads/x.png", body: "a"}), ErrBadManifest},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := r.Restore(ctx, RestoreOptions{Institute: inst.ID, Archive: c.archive, AllowUploaded: true, NoSnapshot: true})
			if !errors.Is(err, c.want) {
				t.Fatalf("errore %v, atteso %v", err, c.want)
			}
			if rep := VerifyArchive(c.archive, VerifyOptions{MinSQLBytes: 1, LiveTables: -1}); rep.OK {
				t.Fatalf("verifica d'integrità superata: %+v", rep)
			}
			if got, _ := e.repo.Get(ctx, inst.ID); got.Status != platform.StatusActive {
				t.Fatalf("istituto in stato %s dopo un archivio rifiutato", got.Status)
			}
			p.Reset()
			if dataOf(t, p) != want {
				t.Fatal("database cambiato da un archivio rifiutato")
			}
			if g := hashDir(t, dir); len(g) != len(wantFiles) || g["attuale.png"] != wantFiles["attuale.png"] {
				t.Fatalf("file cambiati da un archivio rifiutato: %v", g)
			}
			if _, err := os.Stat(filepath.Join(e.cfg.UploadsDir, "..", "fuori.png")); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("file scritto fuori dalla cartella")
			}
			noStaging(t, e.cfg.UploadsDir)
		})
	}

	// Il manifest diverso dall'archivio fa fallire anche la verifica, con un
	// motivo preciso.
	rep := VerifyArchive(cases["manifest diverso"].archive, VerifyOptions{MinSQLBytes: 1, LiveTables: -1})
	if rep.Reason != "uploads_mismatch" {
		t.Fatalf("verifica del manifest diverso: %+v", rep)
	}
	missing := makeTar(t, dump, entry{name: "./manifest.json", body: manifest2})
	if rep := VerifyArchive(missing, VerifyOptions{MinSQLBytes: 1, LiveTables: -1}); rep.Reason != "uploads_missing" {
		t.Fatalf("verifica senza uploads/: %+v", rep)
	}
}

// TestIntegrazioneBackup1xConFileCaricati: un archivio nel formato della 1.x
// (manifest senza conteggi, uploads/ con una sottocartella e un .gitkeep) si
// ripristina con i file della cartella piatta; il resto si scarta.
func TestIntegrazioneBackup1xConFileCaricati(t *testing.T) {
	e := newTestEnv(t)
	ctx := context.Background()
	inst := e.institute("file-1x")
	p := e.pool(inst)
	seed(t, p, "")
	svc := e.service(nil)
	conn, err := p.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	res, err := svc.Create(ctx, conn, tenantOf(inst), CreateOptions{Keep: Keep{30, 12, 12}})
	conn.Release()
	if err != nil {
		t.Fatal(err)
	}
	dump := entry{name: "./database.sql", body: tarEntries(t, res.Path)["./database.sql"]}
	logo := string(randomBytes(t, 5000))
	archive := makeTar(t, entry{name: "./", typ: tar.TypeDir}, dump,
		entry{name: "./uploads/", typ: tar.TypeDir},
		entry{name: "./uploads/.gitkeep"},
		entry{name: "./uploads/institute-1-1700000000000.png", body: logo},
		entry{name: "./uploads/user-7-1700000000001.webp", body: "RIFF foto"},
		entry{name: "./uploads/vecchie/", typ: tar.TypeDir},
		entry{name: "./uploads/vecchie/x.png", body: "annidato"},
		entry{name: "./uploads/nome con spazi.png", body: "nome non ammesso"},
		entry{name: "./manifest.json", body: manifestPG})
	if rep := VerifyArchive(archive, VerifyOptions{MinSQLBytes: 1, LiveTables: -1}); !rep.OK {
		t.Fatalf("verifica dell'archivio 1.x: %+v", rep)
	}
	r := &Restorer{Service: svc, Registry: e.repo, Secrets: e.secrets, Sleep: func(context.Context, time.Duration) error { return nil }}
	out, err := r.Restore(ctx, RestoreOptions{Institute: inst.ID, Archive: archive, AllowUploaded: true})
	if err != nil {
		t.Fatal(err)
	}
	if !out.UploadsRestored || out.Uploads.Files != 2 || out.Uploads.Bytes != int64(len(logo)+len("RIFF foto")) || out.UploadsIgnored != 2 {
		t.Fatalf("ripristino 1.x: %+v", out)
	}
	got := hashDir(t, filepath.Join(e.cfg.UploadsDir, inst.ID.String()))
	sum := func(s string) string { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:]) }
	if len(got) != 2 || got["institute-1-1700000000000.png"] != sum(logo) || got["user-7-1700000000001.webp"] != sum("RIFF foto") {
		t.Fatalf("file ripristinati: %v", got)
	}
	if !strings.Contains(out.UploadsSummary(), "2 voci non ripristinabili") {
		t.Errorf("riepilogo: %s", out.UploadsSummary())
	}
	noStaging(t, e.cfg.UploadsDir)
}
