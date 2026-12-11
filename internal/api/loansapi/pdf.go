package loansapi

import (
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/loan"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/simplepdf"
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
// Impaginazione del modulo sopra internal/simplepdf
// ---------------------------------------------------------------------------

type rgb = simplepdf.RGB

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
	pageW, pageH = simplepdf.PageW, simplepdf.PageH
	margin       = 56.0
)

// pdfDoc è il documento con la posizione corrente (y scende dall'alto).
type pdfDoc struct {
	*simplepdf.Doc
	left, right, top, y float64
	bottom              float64
}

func newPDF(title, author string) *pdfDoc {
	return &pdfDoc{Doc: simplepdf.New(title, author), left: margin, right: pageW - margin, top: pageH - margin, y: pageH - margin, bottom: margin}
}

func (p *pdfDoc) newPage() {
	p.NewPage()
	p.y = p.top
}

func font(bold bool) simplepdf.Font {
	if bold {
		return simplepdf.Bold
	}
	return simplepdf.Regular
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
	p.Text(x, baseline, size, font(bold), c, s)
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
	p.Printf("%.3f %.3f %.3f RG 0.5 w %.2f %.2f m %.2f %.2f l S\n",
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
		p.Printf("%.3f %.3f %.3f RG 0.7 w %.2f %.2f %.2f %.2f re S\n",
			colorBox[0], colorBox[1], colorBox[2], x, top-boxH, boxW, boxH)
		p.textAt(x+8, top-14, 8, false, colorMuted, strings.ToUpper("Firma "+lbl))
		p.textAt(x, top-boxH-15, 9, false, colorDark, "Data ___________________________")
	}
	p.y = top - boxH - 24
}

func (p *pdfDoc) footer(s string) {
	w := textWidth(s, 8, false)
	x := p.left + (p.right-p.left-w)/2
	for i := range p.PageCount() {
		p.TextOnPage(i, x, 30.0, 8, simplepdf.Regular, colorFoot, s)
	}
}

// bytes produce il file.
func (p *pdfDoc) bytes() []byte { return p.Bytes() }

// pdfString codifica s in WinAnsi come stringa letterale PDF.
func pdfString(s string) string { return simplepdf.Escape(s) }

func textWidth(s string, size float64, bold bool) float64 {
	return simplepdf.TextWidth(s, size, font(bold))
}

// wrapText divide s in righe larghe al massimo width (a capo per parole,
// rispettando gli a capo del testo).
func wrapText(s string, size float64, bold bool, width float64) []string {
	return simplepdf.Wrap(s, size, font(bold), width)
}
