// Package simplepdf scrive PDF semplici senza dipendenze: pagine A4, i font
// standard Helvetica (normale, grassetto, obliquo) in WinAnsi, testo,
// linee e forme piene o contornate. È il writer nato per il modulo del
// prestito (internal/api/loansapi, SimplePDF) e riusato dal report di
// analytics (internal/api/analyticsapi), che nella 1.x usano pdfkit.
//
// Le coordinate sono quelle del PDF: origine in basso a sinistra, y verso
// l'alto, in punti. Chi impagina dall'alto (come pdfkit) converte con
// PageH - y.
//
// Nessuna compressione: i flussi delle pagine restano leggibili, e i test
// cercano i testi direttamente nei byte (Escape).
package simplepdf

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"
)

// Dimensioni di una pagina A4 in punti.
const (
	PageW = 595.28
	PageH = 841.89
)

// RGB è un colore con componenti fra 0 e 1.
type RGB [3]float64

// Hex converte "#rrggbb" (o "rrggbb") in RGB; un valore non valido è nero.
func Hex(s string) RGB {
	s = strings.TrimPrefix(s, "#")
	if len(s) != 6 {
		return RGB{}
	}
	var c RGB
	for i := range 3 {
		v, err := strconv.ParseUint(s[2*i:2*i+2], 16, 8)
		if err != nil {
			return RGB{}
		}
		c[i] = float64(v) / 255
	}
	return c
}

// Font è uno dei font standard del documento.
type Font int

// I font disponibili. Obliquo ha le stesse larghezze del normale.
const (
	Regular Font = iota
	Bold
	Oblique
)

func (f Font) resource() string {
	switch f {
	case Bold:
		return "F2"
	case Oblique:
		return "F3"
	}
	return "F1"
}

// Doc è un documento in costruzione. La prima pagina esiste già.
type Doc struct {
	title, author string
	pages         []*bytes.Buffer
	cur           *bytes.Buffer
	oblique       bool
}

// New crea un documento con titolo e autore nelle informazioni del file.
func New(title, author string) *Doc {
	d := &Doc{title: title, author: author}
	d.NewPage()
	return d
}

// NewPage aggiunge una pagina e la rende corrente.
func (d *Doc) NewPage() {
	d.cur = &bytes.Buffer{}
	d.pages = append(d.pages, d.cur)
}

// PageCount è il numero di pagine.
func (d *Doc) PageCount() int { return len(d.pages) }

// Printf aggiunge operatori PDF grezzi alla pagina corrente.
func (d *Doc) Printf(format string, args ...any) {
	fmt.Fprintf(d.cur, format, args...)
}

// PrintfPage aggiunge operatori PDF grezzi alla pagina i (da 0).
func (d *Doc) PrintfPage(i int, format string, args ...any) {
	fmt.Fprintf(d.pages[i], format, args...)
}

// Text scrive s con la linea di base in (x, baseline) sulla pagina
// corrente.
func (d *Doc) Text(x, baseline, size float64, f Font, c RGB, s string) {
	d.TextOnPage(len(d.pages)-1, x, baseline, size, f, c, s)
}

// TextOnPage è Text sulla pagina i (da 0).
func (d *Doc) TextOnPage(i int, x, baseline, size float64, f Font, c RGB, s string) {
	if f == Oblique {
		d.oblique = true
	}
	fmt.Fprintf(d.pages[i], "BT %.3f %.3f %.3f rg /%s %.1f Tf %.2f %.2f Td (%s) Tj ET\n",
		c[0], c[1], c[2], f.resource(), size, x, baseline, Escape(s))
}

// FillRect riempie un rettangolo con l'angolo in basso a sinistra in (x, y).
func (d *Doc) FillRect(x, y, w, h float64, c RGB) {
	d.Printf("%.3f %.3f %.3f rg %.2f %.2f %.2f %.2f re f\n", c[0], c[1], c[2], x, y, w, h)
}

// StrokeLine traccia un segmento.
func (d *Doc) StrokeLine(x1, y1, x2, y2, width float64, c RGB) {
	d.Printf("%.3f %.3f %.3f RG %.2f w %.2f %.2f m %.2f %.2f l S\n", c[0], c[1], c[2], width, x1, y1, x2, y2)
}

// StrokePolyline traccia una spezzata per i punti dati (x, y alternati).
func (d *Doc) StrokePolyline(width float64, c RGB, pts ...float64) {
	if len(pts) < 4 {
		return
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%.3f %.3f %.3f RG %.2f w 1 j 1 J %.2f %.2f m", c[0], c[1], c[2], width, pts[0], pts[1])
	for i := 2; i+1 < len(pts); i += 2 {
		fmt.Fprintf(&b, " %.2f %.2f l", pts[i], pts[i+1])
	}
	b.WriteString(" S 0 j 0 J\n")
	d.cur.WriteString(b.String())
}

// kappa è la distanza dei punti di controllo delle curve di Bézier che
// approssimano un quarto di cerchio.
const kappa = 0.5522847498

// RoundedRect disegna un rettangolo con gli angoli arrotondati (angolo in
// basso a sinistra in (x, y)): riempito con fill, contornato con stroke
// (nil = no) di spessore width.
func (d *Doc) RoundedRect(x, y, w, h, r float64, fill, stroke *RGB, width float64) {
	r = min(r, w/2, h/2)
	k := r * (1 - kappa)
	var b strings.Builder
	if fill != nil {
		fmt.Fprintf(&b, "%.3f %.3f %.3f rg ", fill[0], fill[1], fill[2])
	}
	if stroke != nil {
		fmt.Fprintf(&b, "%.3f %.3f %.3f RG %.2f w ", stroke[0], stroke[1], stroke[2], width)
	}
	x2, y2 := x+w, y+h
	fmt.Fprintf(&b, "%.2f %.2f m %.2f %.2f l ", x+r, y, x2-r, y)
	fmt.Fprintf(&b, "%.2f %.2f %.2f %.2f %.2f %.2f c ", x2-k, y, x2, y+k, x2, y+r)
	fmt.Fprintf(&b, "%.2f %.2f l ", x2, y2-r)
	fmt.Fprintf(&b, "%.2f %.2f %.2f %.2f %.2f %.2f c ", x2, y2-k, x2-k, y2, x2-r, y2)
	fmt.Fprintf(&b, "%.2f %.2f l ", x+r, y2)
	fmt.Fprintf(&b, "%.2f %.2f %.2f %.2f %.2f %.2f c ", x+k, y2, x, y2-k, x, y2-r)
	fmt.Fprintf(&b, "%.2f %.2f l ", x, y+r)
	fmt.Fprintf(&b, "%.2f %.2f %.2f %.2f %.2f %.2f c h ", x, y+k, x+k, y, x+r, y)
	switch {
	case fill != nil && stroke != nil:
		b.WriteString("B\n")
	case fill != nil:
		b.WriteString("f\n")
	case stroke != nil:
		b.WriteString("S\n")
	default:
		b.WriteString("n\n")
	}
	d.cur.WriteString(b.String())
}

// FillCircle riempie un cerchio di centro (cx, cy) e raggio r.
func (d *Doc) FillCircle(cx, cy, r float64, c RGB) {
	k := r * kappa
	d.Printf("%.3f %.3f %.3f rg %.2f %.2f m ", c[0], c[1], c[2], cx+r, cy)
	d.Printf("%.2f %.2f %.2f %.2f %.2f %.2f c ", cx+r, cy+k, cx+k, cy+r, cx, cy+r)
	d.Printf("%.2f %.2f %.2f %.2f %.2f %.2f c ", cx-k, cy+r, cx-r, cy+k, cx-r, cy)
	d.Printf("%.2f %.2f %.2f %.2f %.2f %.2f c ", cx-r, cy-k, cx-k, cy-r, cx, cy-r)
	d.Printf("%.2f %.2f %.2f %.2f %.2f %.2f c f\n", cx+k, cy-r, cx+r, cy-k, cx+r, cy)
}

// Bytes produce il file: catalogo, pagine, font standard, info. Il font
// obliquo è scritto (in coda) solo se usato, così i documenti che non lo
// usano restano identici a quelli del writer originale di loansapi.
func (d *Doc) Bytes() []byte {
	var out bytes.Buffer
	var offsets []int
	obj := func(body string) {
		offsets = append(offsets, out.Len())
		fmt.Fprintf(&out, "%d 0 obj\n%s\nendobj\n", len(offsets), body)
	}
	out.WriteString("%PDF-1.4\n%\xe2\xe3\xcf\xd3\n")
	n := len(d.pages)
	// 1 catalogo, 2 pagine, 3-4 font, 5 info, poi pagina+contenuto, poi
	// l'eventuale font obliquo.
	kids := make([]string, n)
	for i := range n {
		kids[i] = fmt.Sprintf("%d 0 R", 6+2*i)
	}
	fonts := "/F1 3 0 R /F2 4 0 R"
	obliqueObj := 6 + 2*n
	if d.oblique {
		fonts += fmt.Sprintf(" /F3 %d 0 R", obliqueObj)
	}
	obj("<< /Type /Catalog /Pages 2 0 R >>")
	obj(fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(kids, " "), n))
	obj("<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>")
	obj("<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica-Bold /Encoding /WinAnsiEncoding >>")
	obj(fmt.Sprintf("<< /Title (%s) /Author (%s) /Producer (Cadenza) >>", Escape(d.title), Escape(d.author)))
	for i, page := range d.pages {
		obj(fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 %.2f %.2f] /Resources << /Font << %s >> >> /Contents %d 0 R >>",
			PageW, PageH, fonts, 7+2*i))
		obj(fmt.Sprintf("<< /Length %d >>\nstream\n%sendstream", page.Len(), page.String()))
	}
	if d.oblique {
		obj("<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica-Oblique /Encoding /WinAnsiEncoding >>")
	}
	xref := out.Len()
	fmt.Fprintf(&out, "xref\n0 %d\n0000000000 65535 f \n", len(offsets)+1)
	for _, off := range offsets {
		fmt.Fprintf(&out, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&out, "trailer\n<< /Size %d /Root 1 0 R /Info 5 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offsets)+1, xref)
	return out.Bytes()
}

// winAnsi mappa i caratteri fuori da Latin-1 usati nei testi.
var winAnsi = map[rune]byte{'€': 0x80, '…': 0x85, '‘': 0x91, '’': 0x92, '“': 0x93, '”': 0x94, '•': 0x95, '–': 0x96, '—': 0x97}

// Escape codifica s in WinAnsi come stringa letterale PDF (senza le
// parentesi esterne); i caratteri non rappresentabili diventano "?".
func Escape(s string) string {
	var b strings.Builder
	for _, r := range s {
		var c byte
		switch {
		case r < 0x80:
			c = byte(r)
		case r >= 0xa0 && r <= 0xff:
			c = byte(r)
		default:
			var ok bool
			if c, ok = winAnsi[r]; !ok {
				c = '?'
			}
		}
		switch {
		case c == '\\' || c == '(' || c == ')':
			b.WriteByte('\\')
			b.WriteByte(c)
		case c < 0x20 || c >= 0x80:
			fmt.Fprintf(&b, "\\%03o", c)
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

// Larghezze (millesimi di em) dei caratteri ASCII 32–126 di Helvetica e
// Helvetica-Bold (metriche AFM standard). Helvetica-Oblique ha le stesse
// larghezze di Helvetica.
var (
	widthsRegular = []int{278, 278, 355, 556, 556, 889, 667, 191, 333, 333, 389, 584, 278, 333, 278, 278,
		556, 556, 556, 556, 556, 556, 556, 556, 556, 556, 278, 278, 584, 584, 584, 556, 1015,
		667, 667, 722, 722, 667, 611, 778, 722, 278, 500, 667, 556, 833, 722, 778, 667, 778, 722, 667, 611, 722, 667, 944, 667, 667, 611,
		278, 278, 278, 469, 556, 333,
		556, 556, 500, 556, 556, 278, 556, 556, 222, 222, 500, 222, 833, 556, 556, 556, 556, 333, 500, 278, 556, 500, 722, 500, 500, 500,
		334, 260, 334, 584}
	widthsBold = []int{278, 333, 474, 556, 556, 889, 722, 238, 333, 333, 389, 584, 278, 333, 278, 278,
		556, 556, 556, 556, 556, 556, 556, 556, 556, 556, 333, 333, 584, 584, 584, 611, 975,
		722, 722, 722, 722, 667, 611, 778, 722, 278, 556, 722, 611, 833, 722, 778, 667, 778, 722, 667, 611, 722, 667, 944, 667, 667, 611,
		333, 278, 333, 584, 556, 333,
		556, 611, 556, 611, 556, 333, 611, 611, 278, 278, 556, 278, 889, 611, 611, 611, 611, 389, 556, 333, 611, 556, 778, 556, 556, 500,
		389, 280, 389, 584}
)

// baseLetter riduce le vocali accentate alla lettera di base (stessa
// larghezza in Helvetica).
var baseLetter = map[rune]rune{'à': 'a', 'á': 'a', 'è': 'e', 'é': 'e', 'ì': 'i', 'í': 'i', 'ò': 'o', 'ó': 'o', 'ù': 'u', 'ú': 'u',
	'À': 'A', 'È': 'E', 'É': 'E', 'Ì': 'I', 'Ò': 'O', 'Ù': 'U'}

// TextWidth è la larghezza di s in punti; i caratteri fuori da ASCII
// (tranne le vocali accentate) valgono 556 millesimi.
func TextWidth(s string, size float64, f Font) float64 {
	table := widthsRegular
	if f == Bold {
		table = widthsBold
	}
	total := 0
	for _, r := range s {
		if b, ok := baseLetter[r]; ok {
			r = b
		}
		if r >= 32 && r <= 126 {
			total += table[r-32]
		} else {
			total += 556
		}
	}
	return float64(total) * size / 1000
}

// Wrap divide s in righe larghe al massimo width (a capo per parole,
// rispettando gli a capo del testo).
func Wrap(s string, size float64, f Font, width float64) []string {
	var lines []string
	for _, para := range strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n") {
		words := strings.Fields(para)
		if len(words) == 0 {
			lines = append(lines, "")
			continue
		}
		line := words[0]
		for _, w := range words[1:] {
			if TextWidth(line+" "+w, size, f) > width {
				lines = append(lines, line)
				line = w
				continue
			}
			line += " " + w
		}
		lines = append(lines, line)
	}
	return lines
}

// Ellipsis accorcia s finché, con "…" in coda, sta in width (come
// l'opzione ellipsis di pdfkit); s che sta già in width resta com'è.
func Ellipsis(s string, size float64, f Font, width float64) string {
	if TextWidth(s, size, f) <= width {
		return s
	}
	r := []rune(s)
	for len(r) > 0 && TextWidth(string(r)+"…", size, f) > width {
		r = r[:len(r)-1]
	}
	return string(r) + "…"
}
