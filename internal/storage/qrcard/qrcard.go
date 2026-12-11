// Package qrcard disegna il cartello PNG con il QR di check-in di un'aula,
// come services/roomQrCard.js della 1.x: 1400×2000 pixel a 300 dpi, cornice
// arrotondata, logo dell'istituto in alto, denominazione dell'istituto, QR
// 920×920 (correzione M, margine 4 moduli), sede, aula, codice e avviso sul
// check-in con il triangolo di attenzione.
//
// Il testo usa Inter (SIL Open Font License 1.1, fonts/OFL.txt), lo stesso
// font della 1.x: fonts/ contiene due istanze statiche (wght 400 e 700, opsz
// 32) ricavate dal font variabile backend/assets/fonts/Inter.ttf con
// fontTools, perché golang.org/x/image/font/opentype non applica gli assi
// delle variazioni.
//
// Il risultato non è identico al pixel a quello di sharp/Pango (rasterizzatore
// e misure del testo diversi, nessuna crenatura GPOS), ma ha le stesse
// dimensioni, la stessa disposizione, gli stessi testi e lo stesso contenuto
// del QR. Un logo SVG non si disegna (manca un rasterizzatore SVG in Go
// puro): il cartello esce senza logo, come la 1.x quando il logo non si
// carica.
package qrcard

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"regexp"
	"strconv"

	qrcode "github.com/skip2/go-qrcode"
	xdraw "golang.org/x/image/draw"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/storage/imaging"
)

// Geometria del cartello (CARD_* e QR_* della 1.x).
const (
	CardWidth  = 1400
	CardHeight = 2000
	QRSize     = 920
	QRLeft     = 240
	QRTop      = 500
	qrMargin   = 4
	dpi        = 300
)

// ErrTextTooLong: un testo non entra nel suo riquadro nemmeno al corpo
// minimo (16 px), come "Testo troppo lungo per il cartello QR" della 1.x.
var ErrTextTooLong = errors.New("Testo troppo lungo per il cartello QR")

// Room sono i dati dell'aula stampati sul cartello. I puntatori nil sono
// i campi assenti (edificio o istituto cancellati, codice non assegnato).
type Room struct {
	Name               string
	Code               *string
	Building           *string
	InstituteName      *string
	InstituteLegalName *string
}

// Texts sono i testi del cartello (cardDetails della 1.x).
type Texts struct {
	Institute, Building, Room, Code, Warning string
}

var bareRoomNumber = regexp.MustCompile(`^\d+[A-Za-z]?$`)

// TextsFor è cardDetails della 1.x: denominazione legale o nome
// dell'istituto, "Aula <n>" per i nomi solo numerici, avviso con il
// margine di check-in.
func TextsFor(r Room, graceMinutes int) Texts {
	t := Texts{Institute: "Conservatorio", Building: "Sede", Room: r.Name, Code: "Codice aula: non assegnato"}
	switch {
	case nonEmpty(r.InstituteLegalName):
		t.Institute = *r.InstituteLegalName
	case nonEmpty(r.InstituteName):
		t.Institute = *r.InstituteName
	}
	if nonEmpty(r.Building) {
		t.Building = *r.Building
	}
	if bareRoomNumber.MatchString(r.Name) {
		t.Room = "Aula " + r.Name
	}
	if nonEmpty(r.Code) {
		t.Code = "Codice aula: " + *r.Code
	}
	unit := "minuti"
	if graceMinutes == 1 {
		unit = "minuto"
	}
	t.Warning = "Ricorda di effettuare il check-in entro\n" +
		strconv.Itoa(graceMinutes) + " " + unit + " dall’inizio della prenotazione\n" +
		"per non perdere la prenotazione."
	return t
}

func nonEmpty(s *string) bool { return s != nil && *s != "" }

// Colori della cornice e dei testi.
var (
	ink        = color.RGBA{0x17, 0x2b, 0x43, 0xff} // #172b43
	divider    = color.RGBA{0xcb, 0xd5, 0xe1, 0xff} // #cbd5e1
	noteFill   = color.RGBA{0xff, 0xf8, 0xe8, 0xff} // #fff8e8
	noteStroke = color.RGBA{0xcb, 0xa5, 0x4a, 0xff} // #cba54a
	warnFill   = color.RGBA{0xf4, 0xc2, 0x4d, 0xff} // #f4c24d
	warnStroke = color.RGBA{0x76, 0x56, 0x19, 0xff} // #765619
	noteText   = color.RGBA{0x57, 0x43, 0x1d, 0xff} // #57431d
)

// Render disegna il cartello per l'URL di check-in url con i testi t; logo
// (facoltativo) è il logo dell'istituto già decodificato.
func Render(url string, t Texts, logo image.Image) ([]byte, error) {
	card := image.NewRGBA(image.Rect(0, 0, CardWidth, CardHeight))
	draw.Draw(card, card.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	drawFrame(card)

	qr, err := qrImage(url)
	if err != nil {
		return nil, err
	}
	draw.Draw(card, image.Rect(QRLeft, QRTop, QRLeft+QRSize, QRTop+QRSize), qr, image.Point{}, draw.Src)

	if logo != nil {
		drawLogo(card, logo)
	}

	f, err := loadFonts()
	if err != nil {
		return nil, err
	}
	boxes := []struct {
		text string
		box  textBox
	}{
		{t.Institute, textBox{left: 120, top: 330, width: 1160, height: 140, size: 50, bold: true, color: ink}},
		{t.Building, textBox{left: 120, top: 1480, width: 1160, height: 75, size: 34, color: ink}},
		{t.Room, textBox{left: 120, top: 1570, width: 1160, height: 85, size: 50, bold: true, color: ink}},
		{t.Code, textBox{left: 120, top: 1670, width: 1160, height: 55, size: 32, color: ink}},
		{t.Warning, textBox{left: 260, top: 1785, width: 1020, height: 125, size: 34, color: noteText, alignLeft: true}},
		{"!", textBox{left: 150, top: 1820, width: 50, height: 48, size: 48, bold: true, color: noteText}},
	}
	for _, b := range boxes {
		if err := drawText(card, f, b.text, b.box); err != nil {
			return nil, err
		}
	}

	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestCompression}
	if err := enc.Encode(&buf, card); err != nil {
		return nil, err
	}
	return withDensity(buf.Bytes(), dpi), nil
}

// qrImage è QRCode.toBuffer della libreria qrcode della 1.x: correzione M,
// margine di 4 moduli, larghezza 920 con moduli di dimensione frazionaria
// (stessa regola di campionamento di qrcode/lib/renderer/utils.js).
func qrImage(url string) (*image.Gray, error) {
	q, err := qrcode.New(url, qrcode.Medium)
	if err != nil {
		return nil, fmt.Errorf("qrcard: codifica del QR: %w", err)
	}
	q.DisableBorder = true
	bits := q.Bitmap()
	n := len(bits)
	scale := float64(QRSize) / float64(n+2*qrMargin)
	margin := float64(qrMargin) * scale
	img := image.NewGray(image.Rect(0, 0, QRSize, QRSize))
	for i := range QRSize {
		for j := range QRSize {
			v := uint8(0xff)
			fi, fj := float64(i), float64(j)
			if fi >= margin && fj >= margin && fi < QRSize-margin && fj < QRSize-margin {
				si, sj := int((fi-margin)/scale), int((fj-margin)/scale)
				if si < n && sj < n && bits[si][sj] {
					v = 0
				}
			}
			img.Pix[i*img.Stride+j] = v
		}
	}
	return img, nil
}

// DecodeLogo decodifica il logo dell'istituto (PNG, JPEG, GIF, WEBP).
func DecodeLogo(data []byte) (image.Image, error) {
	return imaging.Decode(data)
}

// drawLogo è il resize 480×220 "inside" (con ingrandimento) della 1.x,
// centrato orizzontalmente e verticalmente nella fascia 90–310.
func drawLogo(card *image.RGBA, logo image.Image) {
	b := logo.Bounds()
	scale := min(480/float64(b.Dx()), 220/float64(b.Dy()))
	w := max(int(float64(b.Dx())*scale+0.5), 1)
	h := max(int(float64(b.Dy())*scale+0.5), 1)
	left := (CardWidth - w + 1) / 2
	top := 90 + (220-h+1)/2
	xdraw.CatmullRom.Scale(card, image.Rect(left, top, left+w, top+h), logo, b, xdraw.Over, nil)
}

// withDensity aggiunge il chunk pHYs (withMetadata({ density }) di sharp)
// subito dopo IHDR: i programmi di stampa leggono la risoluzione da lì.
func withDensity(p []byte, dpi int) []byte {
	const ihdrEnd = 8 + 4 + 4 + 13 + 4 // firma, lunghezza, tipo, dati, CRC
	if len(p) < ihdrEnd {
		return p
	}
	ppm := uint32(float64(dpi)/0.0254 + 0.5)
	chunk := make([]byte, 4+4+9+4)
	binary.BigEndian.PutUint32(chunk[0:], 9)
	copy(chunk[4:], "pHYs")
	binary.BigEndian.PutUint32(chunk[8:], ppm)
	binary.BigEndian.PutUint32(chunk[12:], ppm)
	chunk[16] = 1 // unità: metro
	binary.BigEndian.PutUint32(chunk[17:], crc32.ChecksumIEEE(chunk[4:17]))
	out := make([]byte, 0, len(p)+len(chunk))
	out = append(out, p[:ihdrEnd]...)
	out = append(out, chunk...)
	return append(out, p[ihdrEnd:]...)
}
