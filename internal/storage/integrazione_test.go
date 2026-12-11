package storage_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit/confronto"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/storage"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/storage/qrcard"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/storage/qrcard/qrtest"
)

func jsonBody(t *testing.T, res confronto.Response, want int) map[string]any {
	t.Helper()
	if res.Status != want {
		t.Fatalf("stato %d, atteso %d: %s", res.Status, want, res.Body)
	}
	var out map[string]any
	if err := json.Unmarshal(res.Body, &out); err != nil {
		t.Fatalf("JSON: %v\n%s", err, res.Body)
	}
	return out
}

// wantError controlla stato, messaggio e codice di una risposta d'errore.
func wantError(t *testing.T, what string, res confronto.Response, status int, msg, code string) {
	t.Helper()
	var out map[string]any
	_ = json.Unmarshal(res.Body, &out)
	if res.Status != status || out["error"] != msg || (code != "" && out["code"] != code) {
		t.Errorf("%s: %d %s; atteso %d %q %q", what, res.Status, res.Body, status, msg, code)
	}
}

func dbString(t *testing.T, ist *istituto, query string, args ...any) *string {
	t.Helper()
	var s *string
	if err := ist.pool.QueryRow(context.Background(), query, args...).Scan(&s); err != nil {
		t.Fatal(err)
	}
	return s
}

// nameOf è il nome del file di un URL gestito.
func nameOf(t *testing.T, url any) string {
	t.Helper()
	s, _ := url.(string)
	name, ok := storage.NameFromURL(s)
	if !ok {
		t.Fatalf("URL non gestito: %v", url)
	}
	return name
}

// TestIntegrazioneFotoProfilo: caricamento, servizio, sostituzione,
// cancellazione e isolamento delle foto del profilo (salvate così come sono).
func TestIntegrazioneFotoProfilo(t *testing.T) {
	e := nuovoAmbiente(t, seedImmagini, seedImmagini)
	foto := immaginePNG(t, 64, 64)
	out := jsonBody(t, e.do(t, e.a, "POST", "/api/auth/me/photo", "studente", multipartFile(t, "image/png", "io.png", foto)), 200)
	url := out["profilePhotoUrl"].(string)
	if !regexp.MustCompile(`^/storage/user-2-\d{13}\.png$`).MatchString(url) {
		t.Fatalf("URL %q", url)
	}
	if got := dbString(t, e.a, `SELECT "profilePhotoUrl" FROM users WHERE id = 2`); got == nil || *got != url {
		t.Errorf("DB: %v", got)
	}
	res := e.do(t, e.a, "GET", url, "", nil)
	if res.Status != 200 || !bytes.Equal(res.Body, foto) || res.Header.Get("Cache-Control") != "no-store" || res.Header.Get("Content-Disposition") != "attachment" {
		t.Errorf("GET %s: %d %v", url, res.Status, res.Header)
	}
	if res := e.do(t, e.b, "GET", url, "", nil); res.Status != http.StatusNotFound {
		t.Errorf("l'istituto B vede la foto di A: %d", res.Status)
	}

	out = jsonBody(t, e.do(t, e.a, "POST", "/api/auth/me/photo", "studente", multipartFile(t, "image/jpeg", "io.jpg", immagineJPEG(t, 32, 32))), 200)
	url2 := out["profilePhotoUrl"].(string)
	if !strings.HasSuffix(url2, ".jpg") || e.exists(t, e.a, nameOf(t, url)) || !e.exists(t, e.a, nameOf(t, url2)) {
		t.Errorf("sostituzione: %s → %s", url, url2)
	}

	wantError(t, "formato", e.do(t, e.a, "POST", "/api/auth/me/photo", "studente", multipartFile(t, "image/gif", "a.gif", foto)),
		400, "Formato non supportato (usa PNG, JPG o WEBP)", "")
	wantError(t, "troppo grande", e.do(t, e.a, "POST", "/api/auth/me/photo", "studente", multipartFile(t, "image/png", "a.png", make([]byte, 2<<20+1))),
		413, "File troppo grande (massimo 2 MB)", "")

	jsonBody(t, e.do(t, e.a, "DELETE", "/api/auth/me/photo", "studente", nil), 200)
	if e.exists(t, e.a, nameOf(t, url2)) || dbString(t, e.a, `SELECT "profilePhotoUrl" FROM users WHERE id = 2`) != nil {
		t.Error("foto non rimossa")
	}
}

// TestIntegrazioneFotoStrumenti: elaborazione 1200×675, sostituzione di una
// foto della 1.x (.webp), formati non ammessi, cancellazione.
func TestIntegrazioneFotoStrumenti(t *testing.T) {
	e := nuovoAmbiente(t, seedImmagini, seedImmagini)
	out := jsonBody(t, e.do(t, e.a, "POST", "/api/instruments/2/photo", "admin", multipartFile(t, "image/jpeg", "v.jpg", immagineJPEG(t, 1600, 1600))), 200)
	url := out["photoUrl"].(string)
	if !regexp.MustCompile(`^/storage/instrument-2-\d{13}\.jpg$`).MatchString(url) || out["instrument"].(map[string]any)["photoUrl"] != url {
		t.Fatalf("risposta %v", out)
	}
	if e.exists(t, e.a, "instrument-2-1.webp") || !e.exists(t, e.b, "instrument-2-1.webp") {
		t.Error("la vecchia foto va rimossa solo nell'istituto A")
	}
	res := e.do(t, e.a, "GET", url, "", nil)
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(res.Body))
	if err != nil || cfg.Width != 1200 || cfg.Height != 675 || res.Header.Get("Cache-Control") != "public, max-age=604800" {
		t.Errorf("foto servita: %+v %v %v", cfg, err, res.Header)
	}

	wantError(t, "MIME non ammesso", e.do(t, e.a, "POST", "/api/instruments/1/photo", "admin", multipartFile(t, "text/plain", "a.txt", []byte("x"))),
		400, "Formato non supportato (usa PNG, JPG, WEBP o HEIC)", "FILE_FORMAT_UNSUPPORTED")
	wantError(t, "immagine non valida", e.do(t, e.a, "POST", "/api/instruments/1/photo", "admin", multipartFile(t, "image/png", "a.png", []byte("non è un png"))),
		400, "Immagine non valida o formato non supportato", "FILE_FORMAT_UNSUPPORTED")
	wantError(t, "HEIC", e.do(t, e.a, "POST", "/api/instruments/1/photo", "admin", multipartFile(t, "image/heic", "a.heic", []byte("\x00\x00\x00\x18ftypheic\x00\x00\x00\x00mif1heic"))),
		400, "Immagine non valida o formato non supportato", "FILE_FORMAT_UNSUPPORTED")
	wantError(t, "troppo grande", e.do(t, e.a, "POST", "/api/instruments/1/photo", "admin", multipartFile(t, "image/png", "a.png", make([]byte, 8<<20+1))),
		413, "File troppo grande", "")
	if got := dbString(t, e.a, `SELECT "photoUrl" FROM instruments WHERE id = 1`); got != nil {
		t.Errorf("foto salvata dopo un errore: %v", *got)
	}

	jsonBody(t, e.do(t, e.a, "DELETE", "/api/instruments/2/photo", "admin", nil), 200)
	if e.exists(t, e.a, nameOf(t, url)) || dbString(t, e.a, `SELECT "photoUrl" FROM instruments WHERE id = 2`) != nil {
		t.Error("foto non rimossa")
	}
}

// TestIntegrazioneLocandine: locandina verticale non ingrandita, sostituzione,
// cancellazione, permessi e limite di 12 MB.
func TestIntegrazioneLocandine(t *testing.T) {
	e := nuovoAmbiente(t, seedImmagini, seedImmagini)
	out := jsonBody(t, e.do(t, e.a, "POST", "/api/bookings/7/concert/poster", "docente", multipartFile(t, "image/png", "l.png", immaginePNG(t, 600, 900))), 200)
	url := out["posterUrl"].(string)
	if !regexp.MustCompile(`^/storage/concert-7-\d{13}\.jpg$`).MatchString(url) {
		t.Fatalf("URL %q", url)
	}
	if e.exists(t, e.a, "concert-7-1.webp") {
		t.Error("la vecchia locandina non è stata rimossa")
	}
	res := e.do(t, e.a, "GET", url, "", nil)
	if cfg, err := jpeg.DecodeConfig(bytes.NewReader(res.Body)); err != nil || cfg.Width != 600 || cfg.Height != 900 {
		t.Errorf("locandina: %+v %v", cfg, err)
	}
	wantError(t, "non proprietario", e.do(t, e.a, "POST", "/api/bookings/7/concert/poster", "studente", multipartFile(t, "image/png", "l.png", immaginePNG(t, 10, 10))),
		403, "Non autorizzato", "FORBIDDEN")
	wantError(t, "troppo grande", e.do(t, e.a, "POST", "/api/bookings/7/concert/poster", "docente", multipartFile(t, "image/png", "l.png", make([]byte, 12<<20+1))),
		413, "File troppo grande", "FILE_TOO_LARGE")
	wantError(t, "non valida", e.do(t, e.a, "POST", "/api/bookings/7/concert/poster", "admin", multipartFile(t, "image/webp", "l.webp", []byte("RIFF0000WEBPVP8 "))),
		400, "Immagine non valida o formato non supportato", "FILE_FORMAT_UNSUPPORTED")
	jsonBody(t, e.do(t, e.a, "DELETE", "/api/bookings/7/concert/poster", "docente", nil), 200)
	if e.exists(t, e.a, nameOf(t, url)) {
		t.Error("locandina non rimossa")
	}
}

// TestIntegrazioneFotoAule: foto dell'aula, sostituzione, rimozione con la
// rotta dedicata e con la cancellazione dell'aula, isolamento.
func TestIntegrazioneFotoAule(t *testing.T) {
	e := nuovoAmbiente(t, seedImmagini, seedImmagini)
	out := jsonBody(t, e.do(t, e.a, "POST", "/api/structure/rooms/2/photo", "admin", multipartFile(t, "image/png", "aula.png", immaginePNG(t, 300, 200))), 200)
	url := out["photoUrl"].(string)
	room := out["room"].(map[string]any)
	if !regexp.MustCompile(`^/storage/room-2-\d{13}\.jpg$`).MatchString(url) || room["photoUrl"] != url || room["id"] != float64(2) {
		t.Fatalf("risposta %v", out)
	}
	if _, ok := room["qrToken"]; ok {
		t.Error("qrToken nella risposta")
	}
	if e.exists(t, e.a, "room-2-1.webp") || !e.exists(t, e.b, "room-2-1.webp") {
		t.Error("vecchia foto: rimossa nell'istituto sbagliato")
	}
	res := e.do(t, e.a, "GET", url, "", nil)
	if cfg, err := jpeg.DecodeConfig(bytes.NewReader(res.Body)); err != nil || cfg.Width != 1200 || cfg.Height != 675 {
		t.Errorf("foto ingrandita a 1200×675: %+v %v", cfg, err)
	}
	if res := e.do(t, e.b, "GET", url, "", nil); res.Status != http.StatusNotFound {
		t.Errorf("B vede la foto di A: %d", res.Status)
	}

	wantError(t, "aula inesistente", e.do(t, e.a, "POST", "/api/structure/rooms/999/photo", "admin", multipartFile(t, "image/png", "a.png", immaginePNG(t, 10, 10))),
		404, "Aula non trovata", "NOT_FOUND")
	wantError(t, "aula cancellata", e.do(t, e.a, "POST", "/api/structure/rooms/6/photo", "admin", multipartFile(t, "image/png", "a.png", immaginePNG(t, 10, 10))),
		404, "Aula non trovata", "NOT_FOUND")
	wantError(t, "senza file", e.do(t, e.a, "POST", "/api/structure/rooms/1/photo", "admin", nil), 400, "Nessun file caricato", "VALIDATION_FAILED")
	wantError(t, "formato", e.do(t, e.a, "POST", "/api/structure/rooms/1/photo", "admin", multipartFile(t, "image/gif", "a.gif", []byte("GIF89a"))),
		400, "Formato non supportato (usa PNG, JPG, WEBP o HEIC)", "FILE_FORMAT_UNSUPPORTED")
	wantError(t, "immagine non valida", e.do(t, e.a, "POST", "/api/structure/rooms/1/photo", "admin", multipartFile(t, "image/jpeg", "a.jpg", []byte("xx"))),
		400, "Immagine non valida o formato non supportato", "FILE_FORMAT_UNSUPPORTED")
	wantError(t, "troppo grande", e.do(t, e.a, "POST", "/api/structure/rooms/1/photo", "admin", multipartFile(t, "image/png", "a.png", make([]byte, 8<<20+1))),
		413, "File troppo grande", "FILE_TOO_LARGE")
	if res := e.do(t, e.a, "POST", "/api/structure/rooms/1/photo", "docente", multipartFile(t, "image/png", "a.png", immaginePNG(t, 10, 10))); res.Status != http.StatusForbidden {
		t.Errorf("docente: %d", res.Status)
	}

	// DELETE …/photo (rotta di rooms_write.go) passa dall'archivio.
	jsonBody(t, e.do(t, e.a, "DELETE", "/api/structure/rooms/2/photo", "admin", nil), 200)
	if e.exists(t, e.a, nameOf(t, url)) {
		t.Error("DELETE photo: file rimasto")
	}
	// La cancellazione dell'aula rimuove la foto dopo il commit.
	out = jsonBody(t, e.do(t, e.a, "POST", "/api/structure/rooms/1/photo", "admin", multipartFile(t, "image/jpeg", "a.jpg", immagineJPEG(t, 50, 50))), 200)
	url = out["photoUrl"].(string)
	if res := e.do(t, e.a, "DELETE", "/api/structure/rooms/1", "admin", nil); res.Status != 200 {
		t.Fatalf("cancellazione aula: %d %s", res.Status, res.Body)
	}
	if e.exists(t, e.a, nameOf(t, url)) {
		t.Error("cancellazione aula: foto rimasta")
	}
}

// TestIntegrazioneLogoIstituto: con l'archivio il logo va nello spazio
// dell'istituto e compare nel cartello QR.
func TestIntegrazioneLogoIstituto(t *testing.T) {
	e := nuovoAmbiente(t, seedImmagini, seedImmagini)
	logo := immaginePNG(t, 200, 100)
	out := jsonBody(t, e.do(t, e.a, "POST", "/api/structure/institutes/1/logo", "admin", multipartFile(t, "image/png", "logo.PNG", logo)), 200)
	url := out["logoUrl"].(string)
	if !regexp.MustCompile(`^/storage/institute-1-\d{13}\.png$`).MatchString(url) || !e.exists(t, e.a, nameOf(t, url)) || e.exists(t, e.b, nameOf(t, url)) {
		t.Fatalf("logo %q", url)
	}
	card := decodePNG(t, e.do(t, e.a, "GET", "/api/structure/rooms/1/qr", "admin", nil).Body)
	if !hasColor(card, image.Rect(400, 90, 1000, 310)) {
		t.Error("logo assente nel cartello di A")
	}
	// B ha lo stesso URL nel database ma non il file: cartello senza logo.
	if _, err := e.b.pool.Exec(context.Background(), `UPDATE institutes SET "logoUrl" = $1`, url); err != nil {
		t.Fatal(err)
	}
	card = decodePNG(t, e.do(t, e.b, "GET", "/api/structure/rooms/1/qr", "admin", nil).Body)
	if hasColor(card, image.Rect(400, 90, 1000, 310)) {
		t.Error("il cartello di B mostra il logo di A")
	}
	jsonBody(t, e.do(t, e.a, "DELETE", "/api/structure/institutes/1/logo", "admin", nil), 200)
	if e.exists(t, e.a, nameOf(t, url)) {
		t.Error("logo non rimosso")
	}
}

func decodePNG(t *testing.T, data []byte) image.Image {
	t.Helper()
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("PNG: %v (%d byte: %.200s)", err, len(data), data)
	}
	return img
}

// hasColor dice se in r c'è un pixel colorato (non grigio).
func hasColor(img image.Image, r image.Rectangle) bool {
	for y := r.Min.Y; y < r.Max.Y; y += 2 {
		for x := r.Min.X; x < r.Max.X; x += 2 {
			c := color.RGBAModel.Convert(img.At(x, y)).(color.RGBA)
			if max(c.R, c.G, c.B)-min(c.R, c.G, c.B) > 60 {
				return true
			}
		}
	}
	return false
}

var checkInURL = regexp.MustCompile(`^http://127\.0\.0\.1:\d+/check-in/room/(\d+)\?t=([0-9a-f]+)$`)

// TestIntegrazioneQrAule: cartello di un'aula (token creato se manca o è
// corto), errori, ZIP di tutte le aule con nomi e cartelle della 1.x.
func TestIntegrazioneQrAule(t *testing.T) {
	e := nuovoAmbiente(t, seedImmagini, confronto.SeedUsers)
	res := e.do(t, e.a, "GET", "/api/structure/rooms/1/qr", "admin", nil)
	if res.Status != 200 || res.Header.Get("Content-Type") != "image/png" || res.Header.Get("Cache-Control") != "no-store" ||
		res.Header.Get("Content-Disposition") != `inline; filename="qr-room-1.png"` {
		t.Fatalf("GET qr: %d %v", res.Status, res.Header)
	}
	card := decodePNG(t, res.Body)
	if b := card.Bounds(); b.Dx() != qrcard.CardWidth || b.Dy() != qrcard.CardHeight {
		t.Errorf("dimensioni %v", b)
	}
	text, err := qrtest.Decode(card)
	if err != nil || text != e.a.srv.URL+"/check-in/room/1?t=0123456789abcdef0123456789abcdef" {
		t.Errorf("QR: %q %v", text, err)
	}

	// Token assente (4) o corto (3): uno nuovo, salvato e stampato.
	for _, id := range []string{"3", "4"} {
		res := e.do(t, e.a, "GET", "/api/structure/rooms/"+id+"/qr", "admin", nil)
		text, err := qrtest.Decode(decodePNG(t, res.Body))
		tok := dbString(t, e.a, `SELECT "qrToken" FROM rooms WHERE id = $1`, id)
		m := checkInURL.FindStringSubmatch(text)
		if err != nil || m == nil || m[1] != id || tok == nil || len(*tok) != 32 || m[2] != *tok {
			t.Errorf("aula %s: QR %q (%v), token %v", id, text, err, tok)
		}
	}

	wantError(t, "aula cancellata", e.do(t, e.a, "GET", "/api/structure/rooms/6/qr", "admin", nil), 404, "Aula non trovata", "NOT_FOUND")
	wantError(t, "aula inesistente", e.do(t, e.a, "GET", "/api/structure/rooms/abc/qr", "admin", nil), 404, "Aula non trovata", "NOT_FOUND")
	if res := e.do(t, e.a, "GET", "/api/structure/rooms/1/qr", "studente", nil); res.Status != http.StatusForbidden {
		t.Errorf("studente: %d", res.Status)
	}
	if res := e.do(t, e.a, "GET", "/api/structure/rooms/qr/download-all", "", nil); res.Status != http.StatusUnauthorized {
		t.Errorf("anonimo: %d", res.Status)
	}

	// ZIP.
	if _, err := e.a.pool.Exec(context.Background(), `UPDATE rooms SET "qrToken" = NULL WHERE id = 2`); err != nil {
		t.Fatal(err)
	}
	res = e.do(t, e.a, "GET", "/api/structure/rooms/qr/download-all", "admin", nil)
	if res.Status != 200 || res.Header.Get("Content-Type") != "application/zip" || res.Header.Get("Cache-Control") != "no-store" ||
		!regexp.MustCompile(`^attachment; filename="qr-aule-\d{4}-\d{2}-\d{2}\.zip"$`).MatchString(res.Header.Get("Content-Disposition")) {
		t.Fatalf("ZIP: %d %v", res.Status, res.Header)
	}
	entries := zipEntries(t, res.Body)
	wantNames := []string{
		"Palazzo Est/12 (B12).png", "Palazzo Est/12 (B12) (4).png",
		"Sede centrale/12 (A12).png", "Sede centrale/Sala concerti.png",
		"Sede/Orfana.png",
	}
	var names []string
	for _, en := range entries {
		names = append(names, en.name)
	}
	if strings.Join(names, "|") != strings.Join(wantNames, "|") {
		t.Fatalf("voci dello ZIP:\n%v\natteso\n%v", names, wantNames)
	}
	wantIDs := []string{"3", "4", "1", "2", "5"}
	for i, en := range entries {
		text, err := qrtest.Decode(decodePNG(t, en.data))
		m := checkInURL.FindStringSubmatch(text)
		tok := dbString(t, e.a, `SELECT "qrToken" FROM rooms WHERE id = $1`, wantIDs[i])
		if err != nil || m == nil || m[1] != wantIDs[i] || tok == nil || m[2] != *tok {
			t.Errorf("%s: QR %q %v (token %v)", en.name, text, err, tok)
		}
	}
	// Istituto senza aule.
	wantError(t, "nessuna aula", e.do(t, e.b, "GET", "/api/structure/rooms/qr/download-all", "admin", nil), 404, "Nessuna aula configurata", "NOT_FOUND")
}

type zipEntry struct {
	name string
	data []byte
}

func zipEntries(t *testing.T, data []byte) []zipEntry {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	var out []zipEntry
	for _, f := range zr.File {
		if f.Method != zip.Store {
			t.Errorf("%s: compressione %d, attesa store", f.Name, f.Method)
		}
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		var buf bytes.Buffer
		_, _ = buf.ReadFrom(rc)
		_ = rc.Close()
		out = append(out, zipEntry{f.Name, buf.Bytes()})
	}
	return out
}
