package backupsapi_test

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit/confronto"
)

func decode(t *testing.T, res confronto.Response) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(res.Body, &m); err != nil {
		t.Fatalf("corpo non JSON (%d): %s", res.Status, res.Body)
	}
	return m
}

func expect(t *testing.T, res confronto.Response, status int, code string) map[string]any {
	t.Helper()
	if res.Status != status {
		t.Fatalf("stato %d, atteso %d: %s", res.Status, status, res.Body)
	}
	m := decode(t, res)
	if code != "" && m["code"] != code {
		t.Fatalf("codice %v, atteso %s: %s", m["code"], code, res.Body)
	}
	return m
}

// tarGz costruisce un archivio con le voci date (nome → contenuto; un
// contenuto che comincia con "->" è un link simbolico).
func tarGz(t *testing.T, entries [][2]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, e := range entries {
		h := &tar.Header{Name: e[0], Mode: 0o600, Typeflag: tar.TypeReg, Size: int64(len(e[1]))}
		if l, ok := strings.CutPrefix(e[1], "->"); ok {
			h.Typeflag, h.Linkname, h.Size = tar.TypeSymlink, l, 0
		}
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if h.Typeflag == tar.TypeReg {
			_, _ = tw.Write([]byte(e[1]))
		}
	}
	_ = tw.Close()
	_ = gz.Close()
	return buf.Bytes()
}

// TestIntegrazioneBackupsIsolamento: dump reale, elenco, download,
// cancellazione e caricamento per istituto; nessun accesso ai file di un
// altro istituto, nessun traversal.
func TestIntegrazioneBackupsIsolamento(t *testing.T) {
	g := newGoBackups(t, t.TempDir())
	a := g.tenant(t, "alfa", confronto.SeedUsers)
	b := g.tenant(t, "beta", confronto.SeedUsers)

	// Permessi: anonimo 401, studente 403, admin non approvato 403.
	expect(t, a.do(t, "GET", "/api/admin/backups", "", nil), 401, "")
	expect(t, a.do(t, "GET", "/api/admin/backups", "studente", nil), 403, "")
	expect(t, a.do(t, "POST", "/api/admin/backups/now", "pending", nil), 403, "ACCOUNT_PENDING")

	created := expect(t, a.do(t, "POST", "/api/admin/backups/now", "admin", nil), 201, "")
	file := created["file"].(string)
	if created["dialect"] != "postgres" || created["path"] != filepath.Join(a.Dir, file) || created["kept"] != 1.0 {
		t.Fatalf("backup: %v", created)
	}
	list := expect(t, a.do(t, "GET", "/api/admin/backups", "admin", nil), 200, "")
	if items := list["backups"].([]any); len(items) != 1 || items[0].(map[string]any)["file"] != file || list["backupDir"] != a.Dir {
		t.Fatalf("elenco di alfa: %v", list)
	}
	// beta non vede, non scarica, non cancella, non «ripristina» il file di alfa.
	if items := expect(t, b.do(t, "GET", "/api/admin/backups", "admin", nil), 200, "")["backups"].([]any); len(items) != 0 {
		t.Fatalf("beta vede i backup di alfa: %v", items)
	}
	expect(t, b.do(t, "GET", "/api/admin/backups/"+file+"/download", "admin", nil), 404, "")
	expect(t, b.do(t, "DELETE", "/api/admin/backups/"+file, "admin", nil), 400, "")
	expect(t, b.do(t, "POST", "/api/admin/backups/"+file+"/restore", "admin", map[string]string{"confirm": "RESTORE"}), 404, "")
	// Traversal verso la cartella di alfa, codificato in più modi.
	for _, p := range []string{
		"/api/admin/backups/..%2F" + a.ID.String() + "%2F" + file + "/download",
		"/api/admin/backups/%2E%2E%2F" + a.ID.String() + "%2F" + file + "/download",
		"/api/admin/backups/..%5C" + file + "/download",
	} {
		if res := b.do(t, "GET", p, "admin", nil); res.Status != 400 && res.Status != 404 {
			t.Fatalf("%s: stato %d %s", p, res.Status, res.Body)
		}
	}
	if res := b.do(t, "DELETE", "/api/admin/backups/..%2F"+a.ID.String()+"%2F"+file, "admin", nil); res.Status != 400 {
		t.Fatalf("DELETE con traversal: %d", res.Status)
	}
	if _, err := os.Stat(filepath.Join(a.Dir, file)); err != nil {
		t.Fatal("il file di alfa è sparito")
	}

	// Download: allegato gzip, uguale al file.
	res := a.do(t, "GET", "/api/admin/backups/"+file+"/download", "admin", nil)
	want, _ := os.ReadFile(filepath.Join(a.Dir, file))
	if res.Status != 200 || res.Header.Get("Content-Type") != "application/gzip" ||
		!strings.Contains(res.Header.Get("Content-Disposition"), `attachment; filename=`+file) || !bytes.Equal(res.Body, want) {
		t.Fatalf("download: %d %v (%d byte)", res.Status, res.Header, len(res.Body))
	}
	expect(t, a.do(t, "GET", "/api/admin/backups/nonvalido/download", "admin", nil), 400, "")

	// Upload a beta del backup di alfa (copia esterna): accettato e marcato.
	up := expect(t, b.do(t, "POST", "/api/admin/backups/upload", "admin", multipartFile(t, "file", "backup-2020-01-01-0000.tar.gz", res.Body)), 201, "")
	if up["file"] != "backup-2020-01-01-0000.tar.gz" || up["sizeBytes"] != float64(len(res.Body)) {
		t.Fatalf("upload: %v", up)
	}
	if _, err := os.Stat(filepath.Join(b.Dir, ".caricato-backup-2020-01-01-0000.tar.gz")); err != nil {
		t.Fatal("upload non marcato")
	}
	expect(t, b.do(t, "POST", "/api/admin/backups/upload", "admin", multipartFile(t, "file", "backup-2020-01-01-0000.tar.gz", res.Body)), 409, "FILE_EXISTS")
	expect(t, b.do(t, "POST", "/api/admin/backups/upload", "admin", multipartFile(t, "file", "dump.tar.gz", res.Body)), 400, "INVALID_FILENAME")
	expect(t, b.do(t, "POST", "/api/admin/backups/upload", "admin", multipartFile(t, "file", "backup.zip", res.Body)), 400, "UPLOAD_FAILED")
	expect(t, b.do(t, "POST", "/api/admin/backups/upload", "admin", multipartFile(t, "file", "../../x/backup-2020-01-02-0000.tar.gz", res.Body)), 201, "")
	if _, err := os.Stat(filepath.Join(b.Dir, "backup-2020-01-02-0000.tar.gz")); err != nil {
		t.Fatal("il nome caricato non è stato ridotto al nome base")
	}
	expect(t, b.do(t, "POST", "/api/admin/backups/upload", "admin", map[string]string{"file": "x"}), 400, "")
	unsafe := tarGz(t, [][2]string{{"./database.sql", "->/etc/passwd"}, {"./manifest.json", `{"dialect":"postgres"}`}})
	expect(t, b.do(t, "POST", "/api/admin/backups/upload", "admin", multipartFile(t, "file", "backup-2020-01-03-0000.tar.gz", unsafe)), 400, "BACKUP_UNSAFE_SYMLINK")
	meta := tarGz(t, [][2]string{{"./database.sql", "\\! rm -rf /\n"}, {"./manifest.json", `{"dialect":"postgres"}`}})
	expect(t, b.do(t, "POST", "/api/admin/backups/upload", "admin", multipartFile(t, "file", "backup-2020-01-03-0000.tar.gz", meta)), 400, "BACKUP_UNSAFE_SQL")
	// Meta-comando a metà riga e riga "COPY … FROM stdin;" dentro una stringa.
	for _, sql := range []string{"SELECT 1 \\! rm -rf /\n;\n", "SELECT '\nCOPY t (a) FROM stdin;\n';\n\\! id\n\\.\n"} {
		mid := tarGz(t, [][2]string{{"./database.sql", sql}, {"./manifest.json", `{"dialect":"postgres"}`}})
		expect(t, b.do(t, "POST", "/api/admin/backups/upload", "admin", multipartFile(t, "file", "backup-2020-01-03-0000.tar.gz", mid)), 400, "BACKUP_UNSAFE_SQL")
	}
	sqlite := tarGz(t, [][2]string{{"./database.sql", "x"}, {"./manifest.json", `{"dialect":"sqlite"}`}})
	expect(t, b.do(t, "POST", "/api/admin/backups/upload", "admin", multipartFile(t, "file", "backup-2020-01-03-0000.tar.gz", sqlite)), 400, "BACKUP_BAD_MANIFEST")
	if _, err := os.Stat(filepath.Join(b.Dir, "backup-2020-01-03-0000.tar.gz")); !os.IsNotExist(err) {
		t.Fatal("archivio rifiutato salvato")
	}
	old := g.svc.Config.UploadMaxBytes
	g.svc.Config.UploadMaxBytes = 1024
	expect(t, b.do(t, "POST", "/api/admin/backups/upload", "admin", multipartFile(t, "file", "backup-2020-01-04-0000.tar.gz", res.Body)), 413, "LIMIT_FILE_SIZE")
	g.svc.Config.UploadMaxBytes = old
	// alfa continua a non vedere i file di beta.
	if items := expect(t, a.do(t, "GET", "/api/admin/backups", "admin", nil), 200, "")["backups"].([]any); len(items) != 1 {
		t.Fatalf("alfa vede %d backup", len(items))
	}

	// Ripristino: mai dal core.
	expect(t, a.do(t, "POST", "/api/admin/backups/"+file+"/restore", "admin", nil), 400, "CONFIRMATION_REQUIRED")
	m := expect(t, a.do(t, "POST", "/api/admin/backups/"+file+"/restore", "admin", map[string]string{"confirm": "RESTORE"}), 409, "RESTORE_OFFLINE_REQUIRED")
	if !strings.Contains(m["error"].(string), "control-plane ripristina") {
		t.Fatalf("istruzioni: %v", m)
	}
	expect(t, a.do(t, "POST", "/api/admin/backups/restart", "admin", nil), 503, "AUTO_RESTART_DISABLED")

	// Impostazioni per istituto.
	expect(t, a.do(t, "PUT", "/api/admin/backups/settings", "admin", map[string]any{"keepDaily": 0}), 400, "INVALID_FIELD")
	expect(t, a.do(t, "PUT", "/api/admin/backups/settings", "admin", map[string]any{}), 400, "NO_UPDATES")
	s := expect(t, a.do(t, "PUT", "/api/admin/backups/settings", "admin", map[string]any{"autoEnabled": false, "keepDaily": "7"}), 200, "")
	sch := s["scheduler"].(map[string]any)
	if sch["enabled"] != false || sch["nextRunAt"] != nil || sch["config"].(map[string]any)["keepDaily"] != 7.0 || sch["config"].(map[string]any)["source"] != "db" {
		t.Fatalf("impostazioni: %v", s)
	}
	if st := expect(t, b.do(t, "GET", "/api/admin/backups/scheduler-status", "admin", nil), 200, ""); st["enabled"] != true ||
		st["config"].(map[string]any)["source"] != "env" || st["nextRunAt"] == nil {
		t.Fatalf("le impostazioni di alfa toccano beta: %v", st)
	}

	// Cancellazione.
	expect(t, a.do(t, "DELETE", "/api/admin/backups/"+file, "admin", nil), 200, "")
	m = expect(t, a.do(t, "DELETE", "/api/admin/backups/"+file, "admin", nil), 400, "")
	if m["error"] != "File non trovato" {
		t.Fatalf("seconda cancellazione: %v", m)
	}
	if res := a.do(t, "GET", "/api/admin/backups/"+file+"/download", "admin", nil); res.Status != http.StatusNotFound {
		t.Fatalf("download dopo la cancellazione: %d", res.Status)
	}
}
