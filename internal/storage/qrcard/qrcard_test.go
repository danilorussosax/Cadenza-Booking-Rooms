package qrcard_test

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"strings"
	"testing"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/storage/qrcard"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/storage/qrcard/qrtest"
)

func ptr(s string) *string { return &s }

func TestTextsFor(t *testing.T) {
	cases := []struct {
		name  string
		room  qrcard.Room
		grace int
		want  qrcard.Texts
	}{
		{"completo", qrcard.Room{Name: "12", Code: ptr("A12"), Building: ptr("Sede centrale"), InstituteName: ptr("Conservatorio"), InstituteLegalName: ptr("Conservatorio Statale di Musica")}, 15,
			qrcard.Texts{Institute: "Conservatorio Statale di Musica", Building: "Sede centrale", Room: "Aula 12", Code: "Codice aula: A12"}},
		{"senza denominazione legale", qrcard.Room{Name: "12b", InstituteName: ptr("Conservatorio X"), InstituteLegalName: ptr("")}, 1,
			qrcard.Texts{Institute: "Conservatorio X", Building: "Sede", Room: "Aula 12b", Code: "Codice aula: non assegnato"}},
		{"senza istituto né edificio", qrcard.Room{Name: "Sala concerti", Code: ptr("")}, 5,
			qrcard.Texts{Institute: "Conservatorio", Building: "Sede", Room: "Sala concerti", Code: "Codice aula: non assegnato"}},
	}
	for _, c := range cases {
		got := qrcard.TextsFor(c.room, c.grace)
		warn := got.Warning
		got.Warning = ""
		if got != c.want {
			t.Errorf("%s: %+v, atteso %+v", c.name, got, c.want)
		}
		unit := " minuti "
		if c.grace == 1 {
			unit = " minuto "
		}
		if !strings.Contains(warn, unit+"dall’inizio della prenotazione\n") || strings.Count(warn, "\n") != 2 {
			t.Errorf("%s: avviso %q", c.name, warn)
		}
	}
}

func TestRender(t *testing.T) {
	url := "https://monopoli.cadenza.test/check-in/room/7?t=0123456789abcdef0123456789abcdef"
	texts := qrcard.TextsFor(qrcard.Room{Name: "7", Code: ptr("B7"), Building: ptr("Palazzo"), InstituteLegalName: ptr("Conservatorio Statale di Musica «Nino Rota» di Monopoli")}, 15)
	logo := image.NewRGBA(image.Rect(0, 0, 100, 100))
	for i := range logo.Pix {
		logo.Pix[i] = 0xff
	}
	data, err := qrcard.Render(url, texts, logo)
	if err != nil {
		t.Fatal(err)
	}
	if os.Getenv("QRCARD_DUMP") != "" {
		_ = os.WriteFile(os.Getenv("QRCARD_DUMP"), data, 0o644)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() != qrcard.CardWidth || b.Dy() != qrcard.CardHeight {
		t.Fatalf("dimensioni %v", b)
	}
	if !bytes.Contains(data[:80], []byte("pHYs\x00\x00\x2e\x23\x00\x00\x2e\x23\x01")) {
		t.Error("manca la densità di 300 dpi (pHYs 11811 px/m)")
	}
	got, err := qrtest.Decode(img)
	if err != nil {
		t.Fatal(err)
	}
	if got != url {
		t.Errorf("QR: %q, atteso %q", got, url)
	}
	// Il QR occupa il suo riquadro: angoli del margine bianchi, primo
	// modulo del riquadro di posizione nero.
	if c := color.GrayModel.Convert(img.At(qrcard.QRLeft+5, qrcard.QRTop+5)).(color.Gray); c.Y != 0xff {
		t.Errorf("margine del QR non bianco: %v", c)
	}
	if c := color.GrayModel.Convert(img.At(qrcard.QRLeft+qrcard.QRSize/2-200, qrcard.QRTop+qrcard.QRSize/2-200)).(color.Gray); c.Y == 0x80 {
		t.Errorf("pixel inatteso %v", c)
	}
	// Testo scuro nella fascia del nome dell'aula, nulla fuori dalla cornice.
	if !hasInk(img, image.Rect(120, 1570, 1280, 1655)) {
		t.Error("nome dell'aula non disegnato")
	}
	if !hasInk(img, image.Rect(120, 330, 1280, 470)) {
		t.Error("denominazione dell'istituto non disegnata")
	}
	if hasInk(img, image.Rect(0, 0, 20, 20)) {
		t.Error("angolo esterno non bianco")
	}
}

func TestRenderTestoTroppoLungo(t *testing.T) {
	texts := qrcard.TextsFor(qrcard.Room{Name: strings.Repeat("Aula lunghissima ", 60)}, 15)
	if _, err := qrcard.Render("https://x.test/check-in/room/1?t=a", texts, nil); !errors.Is(err, qrcard.ErrTextTooLong) {
		t.Fatalf("errore %v, atteso ErrTextTooLong", err)
	}
	// Un nome lungo ma ragionevole si rimpicciolisce e va a capo.
	texts = qrcard.TextsFor(qrcard.Room{Name: strings.Repeat("Auditorium ", 8)}, 15)
	if _, err := qrcard.Render("https://x.test/check-in/room/1?t=a", texts, nil); err != nil {
		t.Fatal(err)
	}
}

// hasInk dice se in r c'è almeno un pixel scuro.
func hasInk(img image.Image, r image.Rectangle) bool {
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			if c := color.GrayModel.Convert(img.At(x, y)).(color.Gray); c.Y < 0x80 {
				return true
			}
		}
	}
	return false
}
