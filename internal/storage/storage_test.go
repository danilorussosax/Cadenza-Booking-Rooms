package storage_test

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/storage"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/storage/imaging"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/tenancy"
)

const (
	tenantA = "00000000-0000-4000-8000-00000000000a"
	tenantB = "00000000-0000-4000-8000-00000000000b"
)

func ctxFor(t *testing.T, id string) context.Context {
	t.Helper()
	tn, err := tenancy.New(tenancy.Spec{ID: id, Slug: "ist" + id[len(id)-1:], Status: tenancy.StatusActive, Modules: tenancy.EntitlementKeys()})
	if err != nil {
		t.Fatal(err)
	}
	return tenancy.NewContext(context.Background(), tn)
}

func newFS(t *testing.T) *storage.FS {
	t.Helper()
	fs, err := storage.NewFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return fs
}

func readAll(t *testing.T, obj *storage.Object) []byte {
	t.Helper()
	defer obj.Body.Close()
	data, err := io.ReadAll(obj.Body)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestValidName(t *testing.T) {
	ok := []string{"room-1-1700000000000.jpg", "user-12-1.webp", "institute-3-5.svg", "a", "A.b_c-d"}
	ko := []string{"", ".hidden", "../x", "a/b", `a\b`, "a b", "-x", "_x", "x\x00", strings.Repeat("a", 201), "è.png"}
	for _, n := range ok {
		if !storage.ValidName(n) {
			t.Errorf("%q dovrebbe essere valido", n)
		}
	}
	for _, n := range ko {
		if storage.ValidName(n) {
			t.Errorf("%q non dovrebbe essere valido", n)
		}
	}
	for url, want := range map[string]string{
		"/storage/room-1.jpg": "room-1.jpg", "/storage/": "", "/storage/a/b.png": "", "/storage/../x": "",
		"https://x.test/storage/a.png": "", "data:image/png;base64,AA==": "", "": "",
	} {
		got, ok := storage.NameFromURL(url)
		if got != want || ok != (want != "") {
			t.Errorf("NameFromURL(%q) = %q, %v", url, got, ok)
		}
	}
}

func TestFS(t *testing.T) {
	ctx := context.Background()
	fs := newFS(t)
	if err := fs.Put(ctx, tenantA, "a.png", []byte("uno")); err != nil {
		t.Fatal(err)
	}
	if err := fs.Put(ctx, tenantA, "a.png", []byte("due")); err != nil {
		t.Fatal(err)
	}
	obj, err := fs.Open(ctx, tenantA, "a.png")
	if err != nil {
		t.Fatal(err)
	}
	if got := readAll(t, obj); string(got) != "due" || obj.Size != 3 {
		t.Errorf("contenuto %q, dimensione %d", got, obj.Size)
	}
	if _, err := os.Stat(filepath.Join(fs.Dir(), tenantA, "a.png")); err != nil {
		t.Errorf("file non nella cartella dell'istituto: %v", err)
	}
	entries, _ := os.ReadDir(filepath.Join(fs.Dir(), tenantA))
	if len(entries) != 1 {
		t.Errorf("file temporanei rimasti: %v", entries)
	}
	// Isolamento: lo stesso nome in un altro istituto non esiste.
	if _, err := fs.Open(ctx, tenantB, "a.png"); !errors.Is(err, storage.ErrNotFound) {
		t.Errorf("altro istituto: %v", err)
	}
	if err := fs.Delete(ctx, tenantB, "a.png"); !errors.Is(err, storage.ErrNotFound) {
		t.Errorf("cancellazione da un altro istituto: %v", err)
	}
	// Nomi e istituti non validi.
	for _, name := range []string{"../a.png", "x/a.png", ".tmp-1", ""} {
		if err := fs.Put(ctx, tenantA, name, nil); !errors.Is(err, storage.ErrInvalidName) {
			t.Errorf("Put(%q): %v", name, err)
		}
		if _, err := fs.Open(ctx, tenantA, name); !errors.Is(err, storage.ErrInvalidName) {
			t.Errorf("Open(%q): %v", name, err)
		}
	}
	for _, tenant := range []string{"..", "", "00000000-0000-4000-8000-00000000000A", "../" + tenantA[3:]} {
		if err := fs.Put(ctx, tenant, "a.png", nil); !errors.Is(err, storage.ErrInvalidName) {
			t.Errorf("istituto %q: %v", tenant, err)
		}
	}
	if err := fs.Delete(ctx, tenantA, "a.png"); err != nil {
		t.Fatal(err)
	}
	if err := fs.Delete(ctx, tenantA, "a.png"); !errors.Is(err, storage.ErrNotFound) {
		t.Errorf("seconda cancellazione: %v", err)
	}
}

// TestFSSymlink: un symlink dentro la cartella di un istituto verso un file
// esterno (o verso un altro istituto) non si apre e non si cancella il
// bersaglio; una cartella dell'istituto sostituita da un symlink neppure.
func TestFSSymlink(t *testing.T) {
	ctx := context.Background()
	fs := newFS(t)
	outside := filepath.Join(t.TempDir(), "segreto.txt")
	if err := os.WriteFile(outside, []byte("segreto"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := fs.Put(ctx, tenantB, "b.png", []byte("di B")); err != nil {
		t.Fatal(err)
	}
	if err := fs.Put(ctx, tenantA, "a.png", []byte("di A")); err != nil {
		t.Fatal(err)
	}
	dirA := filepath.Join(fs.Dir(), tenantA)
	if err := os.Symlink(outside, filepath.Join(dirA, "fuori.png")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(fs.Dir(), tenantB, "b.png"), filepath.Join(dirA, "di-b.png")); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"fuori.png", "di-b.png"} {
		if obj, err := fs.Open(ctx, tenantA, name); err == nil {
			t.Errorf("%s aperto: %q", name, readAll(t, obj))
		}
	}
	// Una cartella di istituto che punta a un'altra.
	tenantC := "00000000-0000-4000-8000-00000000000c"
	if err := os.Symlink(filepath.Join(fs.Dir(), tenantB), filepath.Join(fs.Dir(), tenantC)); err != nil {
		t.Fatal(err)
	}
	if obj, err := fs.Open(ctx, tenantC, "b.png"); err == nil {
		t.Errorf("cartella symlink aperta: %q", readAll(t, obj))
	}
	if data, _ := os.ReadFile(outside); string(data) != "segreto" {
		t.Error("file esterno modificato")
	}
}

func pngBytes(t *testing.T, w, h int, c color.Color) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestFiles(t *testing.T) {
	fs := newFS(t)
	clock := time.UnixMilli(1_700_000_000_000)
	files := storage.NewFiles(fs, storage.Options{Now: func() time.Time { return clock }})
	ctxA, ctxB := ctxFor(t, tenantA), ctxFor(t, tenantB)

	if _, err := files.Save(context.Background(), "a.png", nil); !errors.Is(err, storage.ErrNoTenant) {
		t.Errorf("senza istituto: %v", err)
	}
	url, err := files.Save(ctxA, "user-1-5.png", []byte("foto"))
	if err != nil || url != "/storage/user-1-5.png" {
		t.Fatalf("Save: %q %v", url, err)
	}
	if _, err := files.Save(ctxA, "../x.png", nil); !errors.Is(err, storage.ErrInvalidName) {
		t.Errorf("nome non valido: %v", err)
	}

	img := pngBytes(t, 400, 300, color.NRGBA{200, 10, 10, 255})
	room, err := files.ReplaceImage(ctxA, "", img, imaging.Room, 7)
	if err != nil || room != "/storage/room-7-1700000000000.jpg" {
		t.Fatalf("ReplaceImage: %q %v", room, err)
	}
	clock = clock.Add(time.Second)
	room2, err := files.ReplaceImage(ctxA, room, img, imaging.Room, 7)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := files.Open(ctxA, room); !errors.Is(err, storage.ErrNotFound) {
		t.Errorf("la vecchia foto non è stata rimossa: %v", err)
	}
	obj, err := files.Open(ctxA, room2)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(readAll(t, obj)))
	if err != nil || cfg.Width != 1200 || cfg.Height != 675 {
		t.Errorf("foto elaborata: %+v %v", cfg, err)
	}
	// L'istituto B non vede, non sostituisce e non cancella i file di A,
	// nemmeno con l'URL esatto.
	if _, err := files.Open(ctxB, room2); !errors.Is(err, storage.ErrNotFound) {
		t.Errorf("B apre il file di A: %v", err)
	}
	if err := files.Remove(ctxB, room2); err != nil {
		t.Errorf("Remove da B: %v", err)
	}
	if _, err := files.Open(ctxA, room2); err != nil {
		t.Errorf("il file di A è sparito: %v", err)
	}
	if _, err := files.ReplaceImage(ctxB, room2, img, imaging.Room, 7); err != nil {
		t.Fatal(err)
	}
	if _, err := files.Open(ctxA, room2); err != nil {
		t.Errorf("la sostituzione in B ha cancellato il file di A: %v", err)
	}
	// Immagini non valide.
	for name, data := range map[string][]byte{"vuoto": nil, "testo": []byte("non sono un'immagine"), "png troncato": img[:40]} {
		if _, err := files.SaveImage(ctxA, data, imaging.Room, 7); !errors.Is(err, storage.ErrImageFormat) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// URL non gestiti: Remove non fallisce.
	for _, u := range []string{"", "https://x.test/a.png", "/storage/../x", "/altro/a.png"} {
		if err := files.Remove(ctxA, u); err != nil {
			t.Errorf("Remove(%q): %v", u, err)
		}
	}
}

func TestHandler(t *testing.T) {
	fs := newFS(t)
	files := storage.NewFiles(fs, storage.Options{})
	ctxA := ctxFor(t, tenantA)
	if _, err := files.Save(ctxA, "room-1-2.jpg", []byte("jpeg-finto")); err != nil {
		t.Fatal(err)
	}
	if _, err := files.Save(ctxA, "user-1-2.png", []byte("foto")); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle(storage.ServePattern, files.Handler())
	tenantOf := map[string]string{"a.test": tenantA, "b.test": tenantB}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mux.ServeHTTP(w, r.WithContext(ctxFor(t, tenantOf[r.Host])))
	}))
	defer srv.Close()
	get := func(host, path string, hdr ...string) *http.Response {
		t.Helper()
		req, _ := http.NewRequest(http.MethodGet, srv.URL+path, nil)
		req.Host = host
		for i := 0; i+1 < len(hdr); i += 2 {
			req.Header.Set(hdr[i], hdr[i+1])
		}
		res, err := srv.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = res.Body.Close() })
		return res
	}

	res := get("a.test", "/storage/room-1-2.jpg")
	body, _ := io.ReadAll(res.Body)
	if res.StatusCode != 200 || string(body) != "jpeg-finto" {
		t.Fatalf("GET: %d %q", res.StatusCode, body)
	}
	want := map[string]string{
		"Content-Type": "image/jpeg", "Cache-Control": "public, max-age=604800",
		"Content-Disposition": "attachment", "Accept-Ranges": "bytes",
	}
	for k, v := range want {
		if got := res.Header.Get(k); got != v {
			t.Errorf("%s: %q, atteso %q", k, got, v)
		}
	}
	etag := res.Header.Get("ETag")
	if !strings.HasPrefix(etag, `W/"a-`) || res.Header.Get("Last-Modified") == "" {
		t.Errorf("ETag %q, Last-Modified %q", etag, res.Header.Get("Last-Modified"))
	}
	if res := get("a.test", "/storage/room-1-2.jpg", "If-None-Match", etag); res.StatusCode != http.StatusNotModified {
		t.Errorf("If-None-Match: %d", res.StatusCode)
	}
	if res := get("a.test", "/storage/room-1-2.jpg", "Range", "bytes=0-3"); res.StatusCode != http.StatusPartialContent {
		t.Errorf("Range: %d", res.StatusCode)
	}
	if res := get("a.test", "/storage/user-1-2.png"); res.Header.Get("Cache-Control") != "no-store" || res.Header.Get("Content-Type") != "image/png" {
		t.Errorf("foto del profilo: %v", res.Header)
	}
	// Un altro istituto, un file assente, nomi non validi: 404 JSON.
	for _, c := range []struct{ host, path string }{
		{"b.test", "/storage/room-1-2.jpg"}, {"a.test", "/storage/nessuno.jpg"},
		{"a.test", "/storage/.tmp-1"}, {"a.test", "/storage/%2e%2e%2fx"},
	} {
		res := get(c.host, c.path)
		if res.StatusCode != http.StatusNotFound {
			t.Errorf("%s%s: %d", c.host, c.path, res.StatusCode)
		}
	}
}
