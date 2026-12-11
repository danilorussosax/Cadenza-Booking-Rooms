// Package imaging elabora le immagini caricate come la pipeline sharp della
// 1.x (services/storage.js: rotate → resize → webp), in Go puro, senza cgo.
//
// Differenze dalla 1.x:
//
//   - Uscita in JPEG invece che WEBP: in Go puro non c'è un codificatore
//     WEBP stabile. Stesse dimensioni massime, stessa qualità nominale; le
//     trasparenze diventano bianco. Il frontend usa solo l'URL salvato
//     (/storage/<prefisso>-<id>-<ms>.jpg invece di .webp), mai l'estensione.
//   - Ritaglio "cover" centrato: sharp usa position 'attention' (sceglie la
//     zona più saliente). Il formato 16:9 e le dimensioni sono le stesse.
//   - Formati letti: PNG, JPEG, GIF, WEBP. HEIC/HEIF non si decodificano,
//     come con i binari precompilati di sharp (libheif senza HEVC): in
//     entrambe le versioni la risposta è FILE_FORMAT_UNSUPPORTED.
//   - Immagini oltre MaxPixels (50 megapixel) sono rifiutate come formato non
//     valido prima di decodificarle (sharp ammette fino a 268 megapixel):
//     difende la memoria del processo da immagini "bomba" molto compresse.
//   - L'orientamento EXIF si applica ai JPEG (sharp.rotate() lo applica a
//     tutti i formati che lo portano).
package imaging

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	_ "image/gif" // registra il decodificatore GIF
	"image/jpeg"
	_ "image/png" // registra il decodificatore PNG

	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp" // registra il decodificatore WEBP
)

// ErrFormat: i byte non sono un'immagine leggibile (formato non supportato,
// file corrotto, dimensioni eccessive). È l'equivalente di
// isImageFormatError della 1.x: le rotte rispondono FILE_FORMAT_UNSUPPORTED.
var ErrFormat = errors.New("imaging: immagine non valida o formato non supportato")

// MaxPixels è il limite di pixel dell'immagine in ingresso.
const MaxPixels = 50_000_000

// Fit è il modo di adattare l'immagine al riquadro.
type Fit int

const (
	// Cover riempie il riquadro e ritaglia l'eccedenza (centrata).
	Cover Fit = iota
	// Inside sta dentro il riquadro mantenendo le proporzioni.
	Inside
)

// Profile è un profilo di elaborazione (PROFILES della 1.x).
type Profile struct {
	// Prefix è il prefisso del nome del file (room, instrument, concert).
	Prefix string
	// MaxBytes è il limite del file caricato, prima dell'elaborazione.
	MaxBytes int64
	// Width e Height sono il riquadro di destinazione.
	Width, Height int
	Fit           Fit
	// Enlarge ingrandisce le immagini più piccole del riquadro
	// (withoutEnlargement: false di sharp).
	Enlarge bool
	// Quality è la qualità JPEG (quella WEBP della 1.x).
	Quality int
}

// Profili della 1.x. Le differenze fra profili sono un dato consolidato
// (foto 16:9 ritagliate, locandina verticale non ingrandita): non vanno
// uniformate.
var (
	Room       = Profile{Prefix: "room", MaxBytes: 8 << 20, Width: 1200, Height: 675, Fit: Cover, Enlarge: true, Quality: 82}
	Instrument = Profile{Prefix: "instrument", MaxBytes: 8 << 20, Width: 1200, Height: 675, Fit: Cover, Enlarge: true, Quality: 82}
	Poster     = Profile{Prefix: "concert", MaxBytes: 12 << 20, Width: 1200, Height: 1600, Fit: Inside, Enlarge: false, Quality: 85}
)

// Ext è l'estensione dei file prodotti da Process.
const Ext = ".jpg"

// Process decodifica data, lo raddrizza secondo l'EXIF, lo adatta al
// riquadro del profilo e lo codifica in JPEG.
func Process(data []byte, p Profile) ([]byte, error) {
	img, err := Decode(data)
	if err != nil {
		return nil, err
	}
	orient := 1
	if len(data) > 2 && data[0] == 0xFF && data[1] == 0xD8 {
		orient = jpegOrientation(data)
	}
	out := resize(img, orient, p)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, out, &jpeg.Options{Quality: p.Quality}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// Decode decodifica un'immagine controllando prima le dimensioni.
func Decode(data []byte) (image.Image, error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrFormat, err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height) > MaxPixels {
		return nil, fmt.Errorf("%w: %d×%d pixel", ErrFormat, cfg.Width, cfg.Height)
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrFormat, err)
	}
	return img, nil
}

// swapsAxes dice se l'orientamento EXIF scambia larghezza e altezza.
func swapsAxes(orient int) bool { return orient >= 5 && orient <= 8 }

// resize adatta img al profilo. Il ritaglio "cover" è centrato, quindi
// simmetrico: si calcola nello spazio della foto raddrizzata, si applica ai
// pixel memorizzati (assi scambiati se serve) e si raddrizza solo
// l'immagine piccola finale.
func resize(img image.Image, orient int, p Profile) *image.RGBA {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if swapsAxes(orient) {
		w, h = h, w
	}
	src := b // regione sorgente (pixel memorizzati)
	var tw, th int
	switch p.Fit {
	case Cover:
		tw, th = p.Width, p.Height
		// Regione della foto raddrizzata con le proporzioni del riquadro.
		cw, ch := w, w*th/tw
		if ch > h {
			cw, ch = h*tw/th, h
		}
		cw, ch = max(cw, 1), max(ch, 1)
		if swapsAxes(orient) {
			cw, ch = ch, cw
		}
		x0 := b.Min.X + (b.Dx()-cw)/2
		y0 := b.Min.Y + (b.Dy()-ch)/2
		src = image.Rect(x0, y0, x0+cw, y0+ch)
	case Inside:
		scale := min(float64(p.Width)/float64(w), float64(p.Height)/float64(h))
		if !p.Enlarge && scale >= 1 {
			scale = 1
		}
		tw = max(int(float64(w)*scale+0.5), 1)
		th = max(int(float64(h)*scale+0.5), 1)
	}
	sw, sh := tw, th
	if swapsAxes(orient) {
		sw, sh = th, tw
	}
	scaled := image.NewRGBA(image.Rect(0, 0, sw, sh))
	draw.Draw(scaled, scaled.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	if src.Dx() == sw && src.Dy() == sh {
		draw.Draw(scaled, scaled.Bounds(), img, src.Min, draw.Over)
	} else {
		xdraw.CatmullRom.Scale(scaled, scaled.Bounds(), img, src, xdraw.Over, nil)
	}
	return orientRGBA(scaled, orient)
}

// orientRGBA applica l'orientamento EXIF (1–8) all'immagine.
func orientRGBA(src *image.RGBA, orient int) *image.RGBA {
	if orient < 2 || orient > 8 {
		return src
	}
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	dw, dh := w, h
	if swapsAxes(orient) {
		dw, dh = h, w
	}
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	for dy := range dh {
		for dx := range dw {
			var sx, sy int
			switch orient {
			case 2: // specchio orizzontale
				sx, sy = w-1-dx, dy
			case 3: // 180°
				sx, sy = w-1-dx, h-1-dy
			case 4: // specchio verticale
				sx, sy = dx, h-1-dy
			case 5: // trasposta
				sx, sy = dy, dx
			case 6: // 90° in senso orario
				sx, sy = dy, h-1-dx
			case 7: // trasversa
				sx, sy = w-1-dy, h-1-dx
			case 8: // 90° in senso antiorario
				sx, sy = w-1-dy, dx
			}
			si := src.PixOffset(sx, sy)
			di := dst.PixOffset(dx, dy)
			copy(dst.Pix[di:di+4], src.Pix[si:si+4])
		}
	}
	return dst
}
