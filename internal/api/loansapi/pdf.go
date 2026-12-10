package loansapi

import (
	"bytes"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/loan"
)

// PDFRenderer compone il modulo di consegna o di restituzione di un
// prestito (services/instrumentLoanPdf.js della 1.x, che usa pdfkit).
type PDFRenderer interface {
	RenderLoanPDF(w io.Writer, doc LoanDocument) error
}

// LoanDocument sono i dati del modulo.
type LoanDocument struct {
	Kind        string // "delivery" o "return"
	LoanID      int32
	Status      string // stato salvato (non quello calcolato)
	FromDate    time.Time
	ToDate      time.Time
	ReturnedAt  *time.Time
	Notes       string
	Instrument  InstrumentInfo
	User        PersonInfo
	Approver    *PersonInfo
	Institute   *InstituteInfo
	GeneratedAt time.Time
	Location    *time.Location // fuso dell'istituto per gli istanti
}

// InstrumentInfo è lo strumento del modulo (vuoto se cancellato).
type InstrumentInfo struct {
	Name, Code, Family, Brand, Model, SerialNumber, Condition string
}

// PersonInfo è il consegnatario o l'approvatore.
type PersonInfo struct {
	FirstName, LastName, Matricola, Email string
}

// InstituteInfo è l'intestazione del modulo.
type InstituteInfo struct {
	Name, City, Copyright, LogoURL string
}

var (
	familyLabels = map[string]string{
		"archi": "Archi", "fiati_legni": "Fiati - legni", "fiati_ottoni": "Fiati - ottoni", "tastiere": "Tastiere",
		"percussioni": "Percussioni", "corde": "Corde", "voce": "Voce", "elettronica": "Elettronica", "altro": "Altro",
	}
	conditionLabels = map[string]string{
		"ottimo": "Ottimo", "buono": "Buono", "discreto": "Discreto", "da_riparare": "Da riparare", "fuori_uso": "Fuori uso",
	}
	statusLabels = map[string]string{
		"requested": "Richiesto", "active": "Attivo", "returned": "Restituito", "overdue": "Scaduto", "rejected": "Rifiutato",
	}
)

const (
	declarationDelivery = "Il sottoscritto dichiara di ricevere in prestito lo strumento sopra descritto, " +
		"impegnandosi a custodirlo con cura, a non cederlo a terzi e a restituirlo nei tempi indicati " +
		"nello stato di conservazione in cui è stato consegnato. Eventuali danni dovranno essere " +
		"tempestivamente segnalati al responsabile dell'inventario."
	declarationReturn = "Il sottoscritto dichiara di restituire lo strumento sopra descritto. " +
		"Il responsabile dell'inventario, controfirmando, conferma la presa in carico e la verifica " +
		"dello stato di conservazione."
)

func loadLocation(name string) (*time.Location, error) { return time.LoadLocation(name) }

func orDash(s string) string {
	if s == "" {
		return "—"
	}
	return s
}

func label(m map[string]string, k string) string {
	if v, ok := m[k]; ok {
		return v
	}
	return orDash(k)
}

// SimplePDF è il PDFRenderer predefinito, senza dipendenze: una o più
// pagine A4 con i font standard Helvetica, le stesse sezioni, gli stessi
// testi e le stesse firme del modulo della 1.x. Rispetto a pdfkit manca il
// logo dell'istituto (servirebbe lo storage dei file) e l'impaginazione è
// più semplice (nessuna spaziatura fra le lettere, a capo per parole).
type SimplePDF struct{}

// RenderLoanPDF implementa PDFRenderer.
func (SimplePDF) RenderLoanPDF(w io.Writer, d LoanDocument) error {
	loc := d.Location
	if loc == nil {
		loc = time.UTC
	}
	isReturn := d.Kind == "return"
	instName := "Cadenza"
	if d.Institute != nil && d.Institute.Name != "" {
		instName = d.Institute.Name
	}
	p := newPDF(fmt.Sprintf("Prestito strumento #%d", d.LoanID), instName)

	// Intestazione.
	p.text(p.left+60, 13, true, colorBlue, instName)
	if d.Institute != nil && d.Institute.City != "" {
		p.text(p.left+60, 10, false, colorMuted, d.Institute.City)
	}
	p.y = p.top - 60
	title := "Modulo di consegna in prestito"
	if isReturn {
		title = "Modulo di restituzione strumento"
	}
	p.paragraph(18, true, colorDark, title, false)
	p.paragraph(9, false, colorMuted, fmt.Sprintf("Documento generato il %s · Prestito #%d",
		d.GeneratedAt.In(loc).Format("02/01/2006 · 15:04"), d.LoanID), false)
	p.y -= 8

	// Strumento.
	i := d.Instrument
	p.section("Strumento")
	p.keyValue("Nome", orDash(i.Name))
	if i.Code != "" {
		p.keyValue("Codice", i.Code)
	}
	p.keyValue("Famiglia", label(familyLabels, i.Family))
	if i.Brand != "" || i.Model != "" {
		var parts []string
		for _, s := range []string{i.Brand, i.Model} {
			if s != "" {
				parts = append(parts, s)
			}
		}
		p.keyValue("Marca / modello", strings.Join(parts, " · "))
	}
	if i.SerialNumber != "" {
		p.keyValue("N. di serie", i.SerialNumber)
	}
	p.keyValue("Condizione", label(conditionLabels, i.Condition))

	// Consegnatario.
	if isReturn {
		p.section("Restituente")
	} else {
		p.section("Consegnatario")
	}
	p.keyValue("Nome", orDash(strings.TrimSpace(d.User.FirstName+" "+d.User.LastName)))
	if d.User.Matricola != "" {
		p.keyValue("Matricola", d.User.Matricola)
	}
	if d.User.Email != "" {
		p.keyValue("Email", d.User.Email)
	}

	// Periodo.
	p.section("Periodo prestito")
	p.keyValue("Dal", loan.DateLong(d.FromDate))
	p.keyValue("Al", loan.DateLong(d.ToDate))
	p.keyValue("Durata prevista", fmt.Sprintf("%d giorni", max(0, int(loan.DateOf(d.ToDate).Sub(loan.DateOf(d.FromDate)).Hours()/24)+1)))
	p.keyValue("Stato", label(statusLabels, d.Status))
	if d.ReturnedAt != nil {
		p.keyValue("Restituito il", d.ReturnedAt.In(loc).Format("02/01/2006 · 15:04"))
	}
	if d.Approver != nil {
		if name := strings.TrimSpace(d.Approver.FirstName + " " + d.Approver.LastName); name != "" {
			p.keyValue("Approvato da", name)
		}
	}

	// Note.
	if strings.TrimSpace(d.Notes) != "" {
		p.section("Note")
		p.paragraph(10, false, colorDark, d.Notes, false)
	}

	// Dichiarazione e firme.
	p.section("Dichiarazione")
	if isReturn {
		p.paragraph(9, false, colorText, declarationReturn, true)
	} else {
		p.paragraph(9, false, colorText, declarationDelivery, true)
	}
	p.signatures(isReturn)

	// Piè di pagina.
	footer := fmt.Sprintf("© %d %s", d.GeneratedAt.In(loc).Year(), instName)
	if d.Institute != nil && d.Institute.Copyright != "" {
		footer = d.Institute.Copyright
	}
	p.footer(footer)

	_, err := w.Write(p.bytes())
	return err
}

// ---------------------------------------------------------------------------
// Scrittura PDF minima
// ---------------------------------------------------------------------------

type rgb [3]float64

var (
	colorBlue  = rgb{0x37 / 255.0, 0x62 / 255.0, 0xaa / 255.0}
	colorMuted = rgb{0x6b / 255.0, 0x7a / 255.0, 0x90 / 255.0}
	colorDark  = rgb{0x0f / 255.0, 0x17 / 255.0, 0x2a / 255.0}
	colorText  = rgb{0x37 / 255.0, 0x41 / 255.0, 0x51 / 255.0}
	colorLine  = rgb{0xe2 / 255.0, 0xe8 / 255.0, 0xf0 / 255.0}
	colorBox   = rgb{0xcb / 255.0, 0xd5 / 255.0, 0xe1 / 255.0}
	colorFoot  = rgb{0x9a / 255.0, 0xa5 / 255.0, 0xb4 / 255.0}
)

const (
	pageW, pageH = 595.28, 841.89
	margin       = 56.0
)

type pdfDoc struct {
	title, author       string
	pages               []*bytes.Buffer
	cur                 *bytes.Buffer
	left, right, top, y float64
	bottom              float64
}

func newPDF(title, author string) *pdfDoc {
	p := &pdfDoc{title: title, author: author, left: margin, right: pageW - margin, top: pageH - margin, bottom: margin}
	p.newPage()
	return p
}

func (p *pdfDoc) newPage() {
	p.cur = &bytes.Buffer{}
	p.pages = append(p.pages, p.cur)
	p.y = p.top
}

// ensure va a pagina nuova se mancano h punti.
func (p *pdfDoc) ensure(h float64) {
	if p.y-h < p.bottom+20 {
		p.newPage()
	}
}

// text scrive una riga alla posizione corrente (y è la linea di base meno
// la dimensione) e scende.
func (p *pdfDoc) text(x, size float64, bold bool, c rgb, s string) {
	p.ensure(size * 1.2)
	p.textAt(x, p.y-size, size, bold, c, s)
	p.y -= size * 1.25
}

func (p *pdfDoc) textAt(x, baseline, size float64, bold bool, c rgb, s string) {
	font := "F1"
	if bold {
		font = "F2"
	}
	fmt.Fprintf(p.cur, "BT %.3f %.3f %.3f rg /%s %.1f Tf %.2f %.2f Td (%s) Tj ET\n",
		c[0], c[1], c[2], font, size, x, baseline, pdfString(s))
}

// paragraph scrive testo a capo per parole su tutta la larghezza.
func (p *pdfDoc) paragraph(size float64, bold bool, c rgb, s string, _ bool) {
	for _, line := range wrapText(s, size, bold, p.right-p.left) {
		p.text(p.left, size, bold, c, line)
	}
}

func (p *pdfDoc) section(title string) {
	p.y -= 8
	p.ensure(40)
	p.text(p.left, 11, true, colorBlue, strings.ToUpper(title))
	fmt.Fprintf(p.cur, "%.3f %.3f %.3f RG 0.5 w %.2f %.2f m %.2f %.2f l S\n",
		colorLine[0], colorLine[1], colorLine[2], p.left, p.y, p.right, p.y)
	p.y -= 6
}

func (p *pdfDoc) keyValue(label, value string) {
	const labelW = 130.0
	lines := wrapText(value, 11, false, p.right-p.left-labelW)
	p.ensure(float64(len(lines)) * 14)
	p.textAt(p.left, p.y-9, 9, false, colorMuted, strings.ToUpper(label))
	for _, l := range lines {
		p.textAt(p.left+labelW, p.y-11, 11, false, colorDark, l)
		p.y -= 14
	}
	p.y -= 3
}

func (p *pdfDoc) signatures(isReturn bool) {
	p.y -= 24
	p.ensure(130)
	left, right := "Consegnatario", "Responsabile (consegna)"
	if isReturn {
		left, right = "Restituente", "Responsabile (riconsegna)"
	}
	const gap, boxH = 24.0, 90.0
	boxW := (p.right - p.left - gap) / 2
	top := p.y
	for i, lbl := range []string{left, right} {
		x := p.left + float64(i)*(boxW+gap)
		fmt.Fprintf(p.cur, "%.3f %.3f %.3f RG 0.7 w %.2f %.2f %.2f %.2f re S\n",
			colorBox[0], colorBox[1], colorBox[2], x, top-boxH, boxW, boxH)
		p.textAt(x+8, top-14, 8, false, colorMuted, strings.ToUpper("Firma "+lbl))
		p.textAt(x, top-boxH-15, 9, false, colorDark, "Data ___________________________")
	}
	p.y = top - boxH - 24
}

func (p *pdfDoc) footer(s string) {
	for _, page := range p.pages {
		w := textWidth(s, 8, false)
		x := p.left + (p.right-p.left-w)/2
		fmt.Fprintf(page, "BT %.3f %.3f %.3f rg /F1 8.0 Tf %.2f %.2f Td (%s) Tj ET\n",
			colorFoot[0], colorFoot[1], colorFoot[2], x, 30.0, pdfString(s))
	}
}

// bytes produce il file: catalogo, pagine, font standard, info.
func (p *pdfDoc) bytes() []byte {
	var out bytes.Buffer
	var offsets []int
	obj := func(body string) {
		offsets = append(offsets, out.Len())
		fmt.Fprintf(&out, "%d 0 obj\n%s\nendobj\n", len(offsets), body)
	}
	out.WriteString("%PDF-1.4\n%\xe2\xe3\xcf\xd3\n")
	n := len(p.pages)
	// 1 catalogo, 2 pagine, 3-4 font, 5 info, poi pagina+contenuto.
	kids := make([]string, n)
	for i := range n {
		kids[i] = fmt.Sprintf("%d 0 R", 6+2*i)
	}
	obj("<< /Type /Catalog /Pages 2 0 R >>")
	obj(fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(kids, " "), n))
	obj("<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>")
	obj("<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica-Bold /Encoding /WinAnsiEncoding >>")
	obj(fmt.Sprintf("<< /Title (%s) /Author (%s) /Producer (Cadenza) >>", pdfString(p.title), pdfString(p.author)))
	for i, page := range p.pages {
		obj(fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 %.2f %.2f] /Resources << /Font << /F1 3 0 R /F2 4 0 R >> >> /Contents %d 0 R >>",
			pageW, pageH, 7+2*i))
		obj(fmt.Sprintf("<< /Length %d >>\nstream\n%sendstream", page.Len(), page.String()))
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

// pdfString codifica s in WinAnsi come stringa letterale PDF.
func pdfString(s string) string {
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
// Helvetica-Bold (metriche AFM standard).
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

func textWidth(s string, size float64, bold bool) float64 {
	table := widthsRegular
	if bold {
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

// wrapText divide s in righe larghe al massimo width (a capo per parole,
// rispettando gli a capo del testo).
func wrapText(s string, size float64, bold bool, width float64) []string {
	var lines []string
	for _, para := range strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n") {
		words := strings.Fields(para)
		if len(words) == 0 {
			lines = append(lines, "")
			continue
		}
		line := words[0]
		for _, w := range words[1:] {
			if textWidth(line+" "+w, size, bold) > width {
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
