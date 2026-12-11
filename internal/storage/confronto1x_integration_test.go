package storage_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	_ "image/jpeg"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	_ "golang.org/x/image/webp"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit/confronto"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/storage/qrcard/qrtest"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/testpg"
)

// TestIntegrazioneConfronto1xImmagini confronta foto, locandine e cartelli
// QR con la 1.x vera (backend/app.js su PostgreSQL con lo stesso seed, file
// in una cartella del test, /storage servita da express.static):
//
//   - stato HTTP e corpo JSON delle rotte di caricamento e cancellazione;
//
//   - campi del database (photoUrl, profilePhotoUrl, posterUrl, qrToken) per
//     forma: prefisso, id e millisecondi; l'estensione delle immagini
//     elaborate (.webp nella 1.x, .jpg nella 2.0) si confronta come <img>;
//
//   - file serviti da /storage: stato, Cache-Control, Content-Disposition,
//     dimensioni dell'immagine (byte identici per le foto del profilo);
//
//   - cartelli QR: stato, header, dimensioni del PNG e URL letto dal QR di
//     entrambe le versioni (host del server e token nuovi normalizzati);
//     nello ZIP gli stessi nomi, nello stesso ordine.
//
//     CADENZA_CONFRONTO_1X=1 CADENZA_TEST_DATABASE_URL=… go test ./internal/storage -run Confronto1x
func TestIntegrazioneConfronto1xImmagini(t *testing.T) {
	if os.Getenv(confronto.Env) != "1" {
		t.Skipf("%s non impostata: confronto con la 1.x saltato", confronto.Env)
	}
	e := nuovoAmbiente(t, seedImmagini, confronto.SeedUsers)
	node := startNode1x(t, seedImmagini)
	goV := &versione{name: "2.0", base: e.a.srv.URL, client: e.a.srv.Client(), pool: e.a.pool, tokens: e.tokens}
	nodeV := &versione{name: "1.x", base: node.base, client: node.client, pool: node.pool, tokens: e.tokens}

	png := immaginePNG(t, 64, 48)
	jpg := immagineJPEG(t, 1600, 1600)
	poster := immaginePNG(t, 600, 2000)
	heic := []byte("\x00\x00\x00\x18ftypheic\x00\x00\x00\x00mif1heic")
	file := func(ct, name string, data []byte) func() confronto.Raw {
		return func() confronto.Raw { return multipartFile(t, ct, name, data) }
	}
	type caso struct {
		name, method, path, who string
		body                    func() confronto.Raw
		// voluta: differenza voluta, si controlla solo lo stato della 2.0.
		voluta   string
		goStatus int
		// serve: dopo la richiesta si scarica e si confronta il file il cui
		// URL è nel campo indicato della risposta.
		serve string
	}
	casi := []caso{
		// Foto del profilo (salvate senza elaborazione).
		{name: "profilo: carica", method: "POST", path: "/api/auth/me/photo", who: "studente", body: file("image/png", "io.png", png), serve: "profilePhotoUrl"},
		{name: "profilo: sostituisce", method: "POST", path: "/api/auth/me/photo", who: "studente", body: file("image/jpeg", "io.jpg", immagineJPEG(t, 40, 40)), serve: "profilePhotoUrl"},
		{name: "profilo: senza file", method: "POST", path: "/api/auth/me/photo", who: "docente"},
		{name: "profilo: formato", method: "POST", path: "/api/auth/me/photo", who: "docente", body: file("image/gif", "a.gif", []byte("GIF89a")),
			voluta: "errore di multer: 500 nella 1.x, 400 nella 2.0", goStatus: 400},
		{name: "profilo: troppo grande", method: "POST", path: "/api/auth/me/photo", who: "docente", body: file("image/png", "a.png", make([]byte, 2<<20+1)),
			voluta: "errore di multer: 500 nella 1.x, 413 nella 2.0", goStatus: 413},
		{name: "profilo: cancella", method: "DELETE", path: "/api/auth/me/photo", who: "studente"},
		{name: "profilo: cancella senza foto", method: "DELETE", path: "/api/auth/me/photo", who: "docente"},

		// Strumenti (1200×675).
		{name: "strumento: carica", method: "POST", path: "/api/instruments/1/photo", who: "admin", body: file("image/jpeg", "v.jpg", jpg), serve: "photoUrl"},
		{name: "strumento: sostituisce la foto della 1.x", method: "POST", path: "/api/instruments/2/photo", who: "admin", body: file("image/png", "v.png", png), serve: "photoUrl"},
		{name: "strumento: inesistente", method: "POST", path: "/api/instruments/999/photo", who: "admin", body: file("image/png", "v.png", png)},
		{name: "strumento: senza file", method: "POST", path: "/api/instruments/1/photo", who: "admin"},
		{name: "strumento: immagine non valida", method: "POST", path: "/api/instruments/1/photo", who: "admin", body: file("image/png", "v.png", []byte("non è un png"))},
		{name: "strumento: HEIC", method: "POST", path: "/api/instruments/1/photo", who: "admin", body: file("image/heic", "v.heic", heic)},
		{name: "strumento: formato", method: "POST", path: "/api/instruments/1/photo", who: "admin", body: file("text/plain", "v.txt", []byte("x")),
			voluta: "errore di multer: 500 nella 1.x, 400 FILE_FORMAT_UNSUPPORTED nella 2.0", goStatus: 400},
		{name: "strumento: troppo grande", method: "POST", path: "/api/instruments/1/photo", who: "admin", body: file("image/png", "v.png", make([]byte, 8<<20+1)),
			voluta: "errore di multer: 500 nella 1.x, 413 nella 2.0", goStatus: 413},
		{name: "strumento: studente", method: "POST", path: "/api/instruments/1/photo", who: "studente", body: file("image/png", "v.png", png)},
		{name: "strumento: cancella", method: "DELETE", path: "/api/instruments/2/photo", who: "admin"},

		// Aule (1200×675, ingrandite).
		{name: "aula: carica", method: "POST", path: "/api/structure/rooms/1/photo", who: "admin", body: file("image/png", "a.png", png), serve: "photoUrl"},
		{name: "aula: sostituisce la foto della 1.x", method: "POST", path: "/api/structure/rooms/2/photo", who: "admin", body: file("image/jpeg", "a.jpg", jpg), serve: "photoUrl"},
		{name: "aula: inesistente", method: "POST", path: "/api/structure/rooms/999/photo", who: "admin", body: file("image/png", "a.png", png)},
		{name: "aula: cancellata", method: "POST", path: "/api/structure/rooms/6/photo", who: "admin", body: file("image/png", "a.png", png)},
		{name: "aula: senza file", method: "POST", path: "/api/structure/rooms/1/photo", who: "admin"},
		{name: "aula: immagine non valida", method: "POST", path: "/api/structure/rooms/1/photo", who: "admin", body: file("image/jpeg", "a.jpg", []byte("xx"))},
		{name: "aula: formato", method: "POST", path: "/api/structure/rooms/1/photo", who: "admin", body: file("image/gif", "a.gif", []byte("GIF89a")),
			voluta: "errore di multer: 500 nella 1.x, 400 FILE_FORMAT_UNSUPPORTED nella 2.0", goStatus: 400},
		{name: "aula: docente", method: "POST", path: "/api/structure/rooms/1/photo", who: "docente", body: file("image/png", "a.png", png)},
		{name: "aula: cancella foto", method: "DELETE", path: "/api/structure/rooms/2/photo", who: "admin"},

		// Locandine (al massimo 1200×1600, non ingrandite).
		{name: "locandina: carica", method: "POST", path: "/api/bookings/7/concert/poster", who: "docente", body: file("image/png", "l.png", poster), serve: "posterUrl"},
		{name: "locandina: non proprietario", method: "POST", path: "/api/bookings/7/concert/poster", who: "studente", body: file("image/png", "l.png", png)},
		{name: "locandina: non concerto", method: "POST", path: "/api/bookings/8/concert/poster", who: "studente", body: file("image/png", "l.png", png)},
		{name: "locandina: immagine non valida", method: "POST", path: "/api/bookings/7/concert/poster", who: "admin", body: file("image/png", "l.png", []byte("x"))},
		{name: "locandina: troppo grande", method: "POST", path: "/api/bookings/7/concert/poster", who: "admin", body: file("image/png", "l.png", make([]byte, 12<<20+1)),
			voluta: "errore di multer: 500 nella 1.x, 413 FILE_TOO_LARGE nella 2.0", goStatus: 413},
		{name: "locandina: cancella", method: "DELETE", path: "/api/bookings/7/concert/poster", who: "docente"},
	}

	for _, c := range casi {
		t.Run(c.name, func(t *testing.T) {
			var body any
			if c.body != nil {
				body = c.body()
			}
			want := nodeV.do(t, c.method, c.path, c.who, body)
			got := goV.do(t, c.method, c.path, c.who, body)
			if os.Getenv("CADENZA_CONFRONTO_DUMP") != "" {
				t.Logf("1.x %d %.400s\n2.0 %d %.400s", want.Status, want.Body, got.Status, got.Body)
			}
			if c.voluta != "" {
				t.Logf("differenza voluta: %s (1.x %d %.120s)", c.voluta, want.Status, want.Body)
				if got.Status != c.goStatus {
					t.Errorf("stato 2.0 %d, atteso %d: %s", got.Status, c.goStatus, got.Body)
				}
			} else {
				if want.Status != got.Status {
					t.Fatalf("stato: 1.x %d, 2.0 %d\n1.x %s\n2.0 %s", want.Status, got.Status, want.Body, got.Body)
				}
				w, g := normURLs(confronto.NormalizeBody(t, "1.x", want.Body)), normURLs(confronto.NormalizeBody(t, "2.0", got.Body))
				if diffs := confronto.Diff("", w, g); len(diffs) > 0 {
					t.Errorf("corpo (1.x → 2.0):\n%s\n1.x %s\n2.0 %s", strings.Join(diffs, "\n"), want.Body, got.Body)
				}
			}
			if diffs := confronto.Diff("db", nodeV.snapshot(t), goV.snapshot(t)); len(diffs) > 0 {
				t.Errorf("database (1.x → 2.0):\n%s", strings.Join(diffs, "\n"))
			}
			if c.serve != "" && want.Status == 200 {
				confrontaFile(t, nodeV, goV, field(t, want.Body, c.serve), field(t, got.Body, c.serve))
			}
		})
	}

	t.Run("file assente", func(t *testing.T) {
		want := nodeV.do(t, "GET", "/storage/room-1-0.webp", "", nil)
		got := goV.do(t, "GET", "/storage/room-1-0.jpg", "", nil)
		// 1.x: fallback della SPA (index.html, qui assente: 404 dall'errore
		// di sendFile); 2.0: 404 JSON.
		t.Logf("differenza voluta: 1.x %d %.80s", want.Status, want.Body)
		if got.Status != http.StatusNotFound {
			t.Errorf("2.0: %d", got.Status)
		}
	})

	// Cartelli QR.
	for _, c := range []struct{ name, path, who string }{
		{"qr: aula con token", "/api/structure/rooms/1/qr", "admin"},
		{"qr: aula con token corto", "/api/structure/rooms/3/qr", "admin"},
		{"qr: aula senza token", "/api/structure/rooms/4/qr", "admin"},
		{"qr: edificio cancellato", "/api/structure/rooms/5/qr", "admin"},
		{"qr: aula cancellata", "/api/structure/rooms/6/qr", "admin"},
		{"qr: aula inesistente", "/api/structure/rooms/999/qr", "admin"},
		{"qr: studente", "/api/structure/rooms/1/qr", "studente"},
		{"qr: anonimo", "/api/structure/rooms/1/qr", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			want := nodeV.do(t, "GET", c.path, c.who, nil)
			got := goV.do(t, "GET", c.path, c.who, nil)
			if want.Status != got.Status {
				t.Fatalf("stato: 1.x %d, 2.0 %d\n1.x %.300s\n2.0 %.300s", want.Status, got.Status, want.Body, got.Body)
			}
			if want.Status != 200 {
				w, g := confronto.NormalizeBody(t, "1.x", want.Body), confronto.NormalizeBody(t, "2.0", got.Body)
				if diffs := confronto.Diff("", w, g); len(diffs) > 0 {
					t.Errorf("corpo: %s", strings.Join(diffs, "\n"))
				}
				return
			}
			sameHeaders(t, want, got, "Content-Type", "Content-Disposition", "Cache-Control")
			confrontaCartelli(t, c.name, nodeV, goV, want.Body, got.Body)
			if diffs := confronto.Diff("db", nodeV.snapshot(t), goV.snapshot(t)); len(diffs) > 0 {
				t.Errorf("database (1.x → 2.0):\n%s", strings.Join(diffs, "\n"))
			}
		})
	}

	t.Run("qr: zip di tutte le aule", func(t *testing.T) {
		for _, v := range []*versione{nodeV, goV} {
			if _, err := v.pool.Exec(context.Background(), `UPDATE rooms SET "qrToken" = NULL WHERE id = 2`); err != nil {
				t.Fatal(err)
			}
		}
		want := nodeV.do(t, "GET", "/api/structure/rooms/qr/download-all", "admin", nil)
		got := goV.do(t, "GET", "/api/structure/rooms/qr/download-all", "admin", nil)
		if want.Status != 200 || got.Status != 200 {
			t.Fatalf("stato: 1.x %d, 2.0 %d\n%.300s\n%.300s", want.Status, got.Status, want.Body, got.Body)
		}
		sameHeaders(t, want, got, "Content-Type", "Content-Disposition", "Cache-Control")
		we, ge := zipEntries(t, want.Body), zipEntries(t, got.Body)
		if len(we) != len(ge) {
			t.Fatalf("voci: 1.x %d, 2.0 %d", len(we), len(ge))
		}
		for i := range we {
			if we[i].name != ge[i].name {
				t.Errorf("voce %d: 1.x %q, 2.0 %q", i, we[i].name, ge[i].name)
				continue
			}
			confrontaCartelli(t, we[i].name, nodeV, goV, we[i].data, ge[i].data)
		}
		if diffs := confronto.Diff("db", nodeV.snapshot(t), goV.snapshot(t)); len(diffs) > 0 {
			t.Errorf("database (1.x → 2.0):\n%s", strings.Join(diffs, "\n"))
		}
	})
}

// versione è una delle due versioni a confronto.
type versione struct {
	name, base string
	client     *http.Client
	pool       *pgxpool.Pool
	tokens     map[string]string
}

func (v *versione) do(t *testing.T, method, path, who string, body any) confronto.Response {
	t.Helper()
	return confronto.DoRequest(t, v.client, v.base, method, path, v.tokens[who], body)
}

// snapshotSQL sono i campi con i file, normalizzati: millisecondi del nome
// (<ms>), estensione delle immagini elaborate (<img>), token QR nuovi.
const snapshotSQL = `
WITH n AS (SELECT
  '-[0-9]{13}\.' AS ms, '^(/storage/(room|instrument|concert)-.*)\.(webp|jpg)$' AS img)
SELECT jsonb_build_object('tabella', 'rooms', 'id', id,
  'photoUrl', regexp_replace(regexp_replace("photoUrl", n.ms, '-<ms>.'), n.img, '\1.<img>'),
  'qrToken', CASE WHEN "qrToken" ~ '^[0-9a-f]{32}$' AND "qrToken" !~ '^(0123|fedc)' THEN '<nuovo>' ELSE "qrToken" END)
  FROM rooms, n
UNION ALL
SELECT jsonb_build_object('tabella', 'instruments', 'id', id,
  'photoUrl', regexp_replace(regexp_replace("photoUrl", n.ms, '-<ms>.'), n.img, '\1.<img>')) FROM instruments, n
UNION ALL
SELECT jsonb_build_object('tabella', 'users', 'id', id,
  'profilePhotoUrl', regexp_replace("profilePhotoUrl", n.ms, '-<ms>.')) FROM users, n
UNION ALL
SELECT jsonb_build_object('tabella', 'concert_info', 'id', id,
  'posterUrl', regexp_replace(regexp_replace("posterUrl", n.ms, '-<ms>.'), n.img, '\1.<img>')) FROM concert_info, n
ORDER BY 1`

func (v *versione) snapshot(t *testing.T) map[string]any {
	t.Helper()
	return confronto.Snapshot(t, v.pool, []confronto.Table{{Name: "file", Query: snapshotSQL}})
}

var (
	msRe  = regexp.MustCompile(`-\d{13}\.`)
	imgRe = regexp.MustCompile(`^(/storage/(room|instrument|concert)-.*)\.(webp|jpg)$`)
)

// normURLs normalizza gli URL dei file in un corpo JSON decodificato.
func normURLs(v any) any {
	switch x := v.(type) {
	case map[string]any:
		for k, val := range x {
			x[k] = normURLs(val)
		}
	case []any:
		for i, val := range x {
			x[i] = normURLs(val)
		}
	case string:
		if strings.HasPrefix(x, "/storage/") {
			return imgRe.ReplaceAllString(msRe.ReplaceAllString(x, "-<ms>."), "$1.<img>")
		}
	}
	return v
}

func field(t *testing.T, body []byte, name string) string {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(body, &m); err != nil {
		t.Fatal(err)
	}
	s, _ := m[name].(string)
	return s
}

func sameHeaders(t *testing.T, want, got confronto.Response, names ...string) {
	t.Helper()
	for _, h := range names {
		w, g := want.Header.Get(h), got.Header.Get(h)
		w = regexp.MustCompile(`qr-aule-\d{4}-\d{2}-\d{2}`).ReplaceAllString(w, "qr-aule-<data>")
		g = regexp.MustCompile(`qr-aule-\d{4}-\d{2}-\d{2}`).ReplaceAllString(g, "qr-aule-<data>")
		if w != g {
			t.Errorf("%s: 1.x %q, 2.0 %q", h, w, g)
		}
	}
}

// confrontaFile scarica il file servito da /storage nelle due versioni.
func confrontaFile(t *testing.T, nodeV, goV *versione, wantURL, gotURL string) {
	t.Helper()
	want := nodeV.do(t, "GET", wantURL, "", nil)
	got := goV.do(t, "GET", gotURL, "", nil)
	if want.Status != 200 || got.Status != 200 {
		t.Fatalf("GET file: 1.x %d, 2.0 %d", want.Status, got.Status)
	}
	sameHeaders(t, want, got, "Cache-Control", "Content-Disposition", "Accept-Ranges")
	if os.Getenv("CADENZA_CONFRONTO_DUMP") != "" {
		t.Logf("file 1.x %s %v\nfile 2.0 %s %v", wantURL, want.Header, gotURL, got.Header)
	}
	if strings.HasPrefix(wantURL, "/storage/user-") {
		sameHeaders(t, want, got, "Content-Type")
		if !bytes.Equal(want.Body, got.Body) {
			t.Error("foto del profilo: contenuti diversi")
		}
		return
	}
	if want.Header.Get("Content-Type") != "image/webp" || got.Header.Get("Content-Type") != "image/jpeg" {
		t.Errorf("Content-Type: 1.x %q, 2.0 %q", want.Header.Get("Content-Type"), got.Header.Get("Content-Type"))
	}
	wc, _, err1 := image.DecodeConfig(bytes.NewReader(want.Body))
	gc, _, err2 := image.DecodeConfig(bytes.NewReader(got.Body))
	if err1 != nil || err2 != nil || wc.Width != gc.Width || wc.Height != gc.Height {
		t.Errorf("dimensioni: 1.x %dx%d (%v), 2.0 %dx%d (%v)", wc.Width, wc.Height, err1, gc.Width, gc.Height, err2)
	}
	for _, h := range []string{"ETag", "Last-Modified"} {
		if (want.Header.Get(h) == "") != (got.Header.Get(h) == "") {
			t.Errorf("%s: 1.x %q, 2.0 %q", h, want.Header.Get(h), got.Header.Get(h))
		}
	}
}

// confrontaCartelli confronta due cartelli PNG: dimensioni e URL del QR
// (host del server sostituito, token confrontato con quello del database
// della stessa versione).
func confrontaCartelli(t *testing.T, name string, nodeV, goV *versione, want, got []byte) {
	t.Helper()
	wImg, gImg := decodePNG(t, want), decodePNG(t, got)
	if wImg.Bounds() != gImg.Bounds() {
		t.Errorf("%s: dimensioni 1.x %v, 2.0 %v", name, wImg.Bounds(), gImg.Bounds())
	}
	wURL, err := qrtest.Decode(wImg)
	if err != nil {
		t.Fatalf("%s: QR della 1.x illeggibile: %v", name, err)
	}
	gURL, err := qrtest.Decode(gImg)
	if err != nil {
		t.Fatalf("%s: QR della 2.0 illeggibile: %v", name, err)
	}
	w, g := normQR(t, nodeV, wURL), normQR(t, goV, gURL)
	if os.Getenv("CADENZA_CONFRONTO_DUMP") != "" {
		t.Logf("%s: QR 1.x %q → %q, 2.0 %q → %q", name, wURL, w, gURL, g)
	}
	if w != g {
		t.Errorf("%s: QR 1.x %q, 2.0 %q (letti %q e %q)", name, w, g, wURL, gURL)
	}
}

var qrURLRe = regexp.MustCompile(`^(.*)/check-in/room/(\d+)\?t=(.*)$`)

// normQR sostituisce la base con <base> e un token nuovo con <nuovo>, dopo
// aver verificato che sia quello salvato nel database.
func normQR(t *testing.T, v *versione, u string) string {
	t.Helper()
	m := qrURLRe.FindStringSubmatch(u)
	if m == nil || m[1] != v.base {
		t.Errorf("%s: URL del QR inatteso %q", v.name, u)
		return u
	}
	var tok *string
	if err := v.pool.QueryRow(context.Background(), `SELECT "qrToken" FROM rooms WHERE id = $1`, m[2]).Scan(&tok); err != nil {
		t.Fatal(err)
	}
	if tok == nil || *tok != m[3] {
		t.Errorf("%s: token del QR %q, nel database %v", v.name, m[3], tok)
	}
	token := m[3]
	if !strings.HasPrefix(token, "0123") && !strings.HasPrefix(token, "fedc") && regexp.MustCompile(`^[0-9a-f]{32}$`).MatchString(token) {
		token = "<nuovo>"
	}
	return "<base>/check-in/room/" + m[2] + "?t=" + token
}

// node1x è la 1.x avviata con testdata/server1x.js.
type node1x struct {
	base   string
	client *http.Client
	pool   *pgxpool.Pool
}

// startNode1x crea il database della 1.x con il seed, mette i file del seed
// nella sua cartella dei caricamenti e avvia testdata/server1x.js.
func startNode1x(t *testing.T, seed string) *node1x {
	t.Helper()
	nodeBin, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node non trovato: confronto con la 1.x saltato")
	}
	_, self, _, _ := runtime.Caller(0)
	dir := filepath.Dir(self)
	root := filepath.Join(dir, "..", "..")
	if _, err := os.Stat(filepath.Join(root, "backend", "node_modules")); err != nil {
		t.Skip("backend/node_modules assente: confronto con la 1.x saltato")
	}
	pool := testpg.TenantDB(t)
	if _, err := pool.Exec(context.Background(), seed); err != nil {
		t.Fatalf("seed 1.x: %v", err)
	}
	uploads := t.TempDir()
	for _, name := range fileSeed {
		if err := os.WriteFile(filepath.Join(uploads, name), []byte("vecchio file "+name), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	_ = l.Close()
	cc := pool.Config().ConnConfig
	ctx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(ctx, nodeBin, filepath.Join(dir, "testdata", "server1x.js"), root)
	cmd.Env = append(os.Environ(),
		"NODE_ENV=test", "PORT="+strconv.Itoa(port), "UPLOADS_DIR="+uploads,
		"DB_DIALECT=postgres", "DB_LOGGING=false", "DB_SYNC_MODE=none",
		"DB_HOST="+cc.Host, "DB_PORT="+strconv.Itoa(int(cc.Port)),
		"DB_NAME="+cc.Database, "DB_USER="+cc.User, "DB_PASSWORD="+cc.Password,
		"JWT_SECRET="+confronto.JWTSecret, "SETTINGS_ENCRYPTION_KEY="+confronto.SettingsSecret,
		"SESSION_SECRET=confronto", "BCRYPT_COST=4", "DISABLE_RATE_LIMIT=true",
		"TZ=Europe/Rome", "SMTP_HOST=", "FRONTEND_URL=",
	)
	logFile, err := os.Create(filepath.Join(t.TempDir(), "node1x.log"))
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stdout, cmd.Stderr = logFile, logFile
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = 5 * time.Second
	if err := cmd.Start(); err != nil {
		cancel()
		t.Fatalf("avvio node: %v", err)
	}
	t.Cleanup(func() {
		cancel()
		_ = cmd.Wait()
		_ = logFile.Close()
		if t.Failed() {
			if out, err := os.ReadFile(logFile.Name()); err == nil {
				s := string(out)
				if len(s) > 4000 {
					s = "…" + s[len(s)-4000:]
				}
				t.Logf("log della 1.x:\n%s", s)
			}
		}
	})
	n := &node1x{base: fmt.Sprintf("http://127.0.0.1:%d", port), client: &http.Client{Timeout: 60 * time.Second}, pool: pool}
	deadline := time.Now().Add(90 * time.Second)
	for {
		res, err := n.client.Get(n.base + "/api/health")
		if err == nil {
			_ = res.Body.Close()
			if res.StatusCode == http.StatusOK {
				return n
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("la 1.x non risponde su %s: %v", n.base, err)
		}
		time.Sleep(300 * time.Millisecond)
	}
}
