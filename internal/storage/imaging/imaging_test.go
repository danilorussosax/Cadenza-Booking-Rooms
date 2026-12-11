package imaging

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"
)

func encodePNG(t *testing.T, img image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func solid(w, h int, c color.Color) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, c)
		}
	}
	return img
}

func decodeJPEG(t *testing.T, data []byte) image.Image {
	t.Helper()
	img, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	return img
}

func TestProcessDimensioni(t *testing.T) {
	cases := []struct {
		name   string
		w, h   int
		p      Profile
		ww, wh int
	}{
		{"aula grande", 1600, 1200, Room, 1200, 675},
		{"aula piccola: ingrandita", 300, 300, Room, 1200, 675},
		{"strumento verticale", 600, 1800, Instrument, 1200, 675},
		{"locandina grande", 1500, 2500, Poster, 960, 1600},
		{"locandina larga", 1500, 500, Poster, 1200, 400},
		{"locandina piccola: non ingrandita", 500, 700, Poster, 500, 700},
	}
	for _, c := range cases {
		out, err := Process(encodePNG(t, solid(c.w, c.h, color.NRGBA{10, 120, 200, 255})), c.p)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		b := decodeJPEG(t, out).Bounds()
		if b.Dx() != c.ww || b.Dy() != c.wh {
			t.Errorf("%s: %dx%d, atteso %dx%d", c.name, b.Dx(), b.Dy(), c.ww, c.wh)
		}
	}
}

func TestProcessTrasparenzaSuBianco(t *testing.T) {
	out, err := Process(encodePNG(t, solid(100, 100, color.NRGBA{0, 0, 0, 0})), Poster)
	if err != nil {
		t.Fatal(err)
	}
	r, g, b, _ := decodeJPEG(t, out).At(50, 50).RGBA()
	if r>>8 < 250 || g>>8 < 250 || b>>8 < 250 {
		t.Errorf("trasparenza non bianca: %d %d %d", r>>8, g>>8, b>>8)
	}
}

// exifJPEG è un JPEG 40×20 (metà sinistra rossa, destra blu) con l'EXIF
// Orientation dato.
func exifJPEG(t *testing.T, orient uint16) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 40, 20))
	for y := range 20 {
		for x := range 40 {
			c := color.RGBA{255, 0, 0, 255}
			if x >= 20 {
				c = color.RGBA{0, 0, 255, 255}
			}
			img.Set(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 95}); err != nil {
		t.Fatal(err)
	}
	// TIFF big endian, IFD0 con un solo tag Orientation (SHORT).
	tiff := []byte("MM\x00\x2a\x00\x00\x00\x08\x00\x01\x01\x12\x00\x03\x00\x00\x00\x01\x00\x00\x00\x00\x00\x00\x00\x00")
	binary.BigEndian.PutUint16(tiff[18:], orient)
	seg := append([]byte("Exif\x00\x00"), tiff...)
	app1 := []byte{0xFF, 0xE1, 0, 0}
	binary.BigEndian.PutUint16(app1[2:], uint16(len(seg)+2))
	src := buf.Bytes()
	out := append([]byte{}, src[:2]...)
	out = append(out, app1...)
	out = append(out, seg...)
	return append(out, src[2:]...)
}

func TestProcessOrientamentoEXIF(t *testing.T) {
	isRed := func(c color.Color) bool { r, _, b, _ := c.RGBA(); return r > b }
	// 6: ruotare di 90° in senso orario → 20×40, la metà sinistra (rossa) in alto.
	img := decodeJPEG(t, mustProcess(t, exifJPEG(t, 6)))
	if b := img.Bounds(); b.Dx() != 20 || b.Dy() != 40 {
		t.Fatalf("orientamento 6: %v", b)
	}
	if !isRed(img.At(10, 5)) || isRed(img.At(10, 35)) {
		t.Error("orientamento 6: rosso non in alto")
	}
	// 8: antiorario → rosso in basso.
	img = decodeJPEG(t, mustProcess(t, exifJPEG(t, 8)))
	if isRed(img.At(10, 5)) || !isRed(img.At(10, 35)) {
		t.Error("orientamento 8: rosso non in basso")
	}
	// 3: 180° → rosso a destra.
	img = decodeJPEG(t, mustProcess(t, exifJPEG(t, 3)))
	if b := img.Bounds(); b.Dx() != 40 || isRed(img.At(5, 10)) || !isRed(img.At(35, 10)) {
		t.Error("orientamento 3: rosso non a destra")
	}
	// 1 e valori non validi: invariato.
	for _, o := range []uint16{1, 0, 9} {
		img = decodeJPEG(t, mustProcess(t, exifJPEG(t, o)))
		if b := img.Bounds(); b.Dx() != 40 || !isRed(img.At(5, 10)) {
			t.Errorf("orientamento %d: modificato", o)
		}
	}
}

func mustProcess(t *testing.T, data []byte) []byte {
	t.Helper()
	out, err := Process(data, Poster)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestProcessFormatiNonValidi(t *testing.T) {
	// HEIC (ftyp heic): nessun decodificatore, come sharp precompilato.
	heic := append([]byte("\x00\x00\x00\x18ftypheic\x00\x00\x00\x00mif1heic"), make([]byte, 64)...)
	cases := map[string][]byte{
		"vuoto": nil, "testo": []byte("ciao"), "heic": heic,
		"jpeg troncato": exifJPEG(t, 1)[:60],
	}
	for name, data := range cases {
		if _, err := Process(data, Room); !errors.Is(err, ErrFormat) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// Oltre MaxPixels: rifiutata dalla sola intestazione.
	big := encodePNG(t, image.NewGray(image.Rect(0, 0, 10000, 5001)))
	if _, err := Process(big, Room); !errors.Is(err, ErrFormat) {
		t.Errorf("immagine enorme: %v", err)
	}
}
