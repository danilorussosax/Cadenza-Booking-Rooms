package importer

import (
	"bytes"
	"fmt"
	"strings"
	"time"

	"github.com/xuri/excelize/v2"
)

// Modello Excel del Monte Ore (GET /api/admin/monte-ore/import-template.xlsx):
// buildTemplateWorkbook di services/monteOreTemplateService.js della 1.x.
//
// Fogli: Istruzioni, Anagrafica, Orario (settimane × Lun–Sab, giorni sospesi
// in rosso, settimane intere sospese unite, giorni fuori dalle lezioni in
// grigio), Sospensioni, Tipi attività.

// TemplateSettings sono le impostazioni dell'anno usate dal modello.
type TemplateSettings struct {
	LessonsStartDate string   // "YYYY-MM-DD" o "" se non impostata
	LessonsEndDate   string   // "YYYY-MM-DD" o ""
	MinRequiredHours *float64 // nil → 324
}

// TemplateSuspension è una riga di monte_ore_suspensions.
type TemplateSuspension struct {
	DateFrom, DateTo string // "YYYY-MM-DD"
	Kind             string
	Category         *string
	Name             string
	Notes            *string
}

// Colori e testi del modello (gli stessi della 1.x).
const (
	colorYellow    = "#FFF2CC"
	colorGreyLight = "#E7E6E6"
	colorHeader    = "#D9E1F2"
	colorBlock     = "#C0392B"
	colorBorder    = "#999999"
	colorWhite     = "#FFFFFF"

	sheetIstruzioni  = "Istruzioni"
	sheetAnagrafica  = "Anagrafica"
	sheetOrario      = "Orario"
	sheetSospensioni = "Sospensioni"
	sheetTipi        = "Tipi attività"

	// defaultTemplateMinHours è settings?.minRequiredHours ?? 324.
	defaultTemplateMinHours = 324
	// maxTemplateWeeks: dopo la riga 71 la 1.x si ferma (idx > 70).
	maxTemplateWeeks = 70
)

var dayHeaders = []string{"Lun", "Mar", "Mer", "Gio", "Ven", "Sab"}

// itMonths sono i mesi brevi di dayjs con la lingua "it" (format 'MMM').
var itMonths = []string{"gen", "feb", "mar", "apr", "mag", "giu", "lug", "ago", "set", "ott", "nov", "dic"}

// TemplateFileName è il nome del file scaricato:
// monteore-template-<AA con "-" al posto della prima "/">.xlsx.
func TemplateFileName(academicYear string) string {
	y := academicYear
	if y == "" {
		y = "AA"
	}
	return "monteore-template-" + strings.Replace(y, "/", "-", 1) + ".xlsx"
}

// templateStyles sono gli stili del modello, creati una volta per file.
type templateStyles struct {
	title, bold, header, bordered, yellow, grey, block int
}

func newTemplateStyles(f *excelize.File) (templateStyles, error) {
	border := []excelize.Border{
		{Type: "left", Color: colorBorder, Style: 1}, {Type: "right", Color: colorBorder, Style: 1},
		{Type: "top", Color: colorBorder, Style: 1}, {Type: "bottom", Color: colorBorder, Style: 1},
	}
	fill := func(c string) excelize.Fill { return excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{c}} }
	defs := []*excelize.Style{
		{Font: &excelize.Font{Bold: true, Size: 14}},
		{Font: &excelize.Font{Bold: true}},
		{Font: &excelize.Font{Bold: true}, Fill: fill(colorHeader), Border: border},
		{Border: border},
		{Fill: fill(colorYellow), Border: border},
		{Fill: fill(colorGreyLight), Border: border},
		{Font: &excelize.Font{Bold: true, Color: colorWhite}, Fill: fill(colorBlock), Border: border,
			Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center"}},
	}
	ids := make([]int, len(defs))
	for i, d := range defs {
		id, err := f.NewStyle(d)
		if err != nil {
			return templateStyles{}, err
		}
		ids[i] = id
	}
	return templateStyles{ids[0], ids[1], ids[2], ids[3], ids[4], ids[5], ids[6]}, nil
}

// BuildMonteOreTemplate genera il modello per l'anno academicYear. settings
// nil (anno senza impostazioni) dà un foglio Orario con la sola intestazione;
// suspensions sono già ordinate per dateFrom.
func BuildMonteOreTemplate(academicYear string, settings *TemplateSettings, suspensions []TemplateSuspension) ([]byte, error) {
	f := excelize.NewFile()
	defer f.Close()
	if err := f.SetDocProps(docProps()); err != nil {
		return nil, err
	}
	st, err := newTemplateStyles(f)
	if err != nil {
		return nil, err
	}
	b := &sheetWriter{f: f}

	// 1) Istruzioni.
	if err := f.SetSheetName("Sheet1", sheetIstruzioni); err != nil {
		return nil, err
	}
	b.sheet = sheetIstruzioni
	b.width(1, 1, 110)
	yearLabel := academicYear
	if yearLabel == "" {
		yearLabel = "N/D"
	}
	lines := []string{
		"Template Monte Ore — AA " + yearLabel,
		"",
		"Compilazione:",
		`  • Anagrafica → scheda "Anagrafica" — compilare i campi a sfondo giallo.`,
		`  • Orario → scheda "Orario" — inserire l'attività nelle celle (giorno × settimana).`,
		`  • La soglia minima è indicata in Anagrafica (cella "Soglia ore").`,
		"",
		`Legenda colori (foglio "Orario"):`,
		"  ■ ROSSO   → giorno o settimana sospesa (festività, vacanze, sessione d'esame, ponti)",
		"  ■ grigio  → fuori dal periodo di lezioni dell'AA",
		"  Le celle rosse NON sono modificabili.",
		"",
		`Categorie sospensione (foglio "Sospensioni"):`,
		"  • holiday      → festività deterministiche (Natale, Pasqua, 25 apr, 1 mag, 2 giu, ecc.)",
		"  • exam_session → sessioni d'esame configurate dall'admin",
		"  • custom       → ponti/chiusure straordinarie",
		"",
		"Per dubbi: contattare la Direzione.",
	}
	for i, t := range lines {
		b.value(1, i+1, t)
		switch {
		case i == 0:
			b.style(1, i+1, st.title)
		case strings.HasSuffix(t, ":"):
			b.style(1, i+1, st.bold)
		}
	}

	// 2) Anagrafica.
	b.newSheet(sheetAnagrafica)
	b.width(1, 1, 28)
	b.width(2, 2, 50)
	var minHours any = defaultTemplateMinHours
	if settings != nil && settings.MinRequiredHours != nil {
		minHours = *settings.MinRequiredHours
	}
	ana := []struct {
		label string
		value any
	}{
		{"Anno Accademico", academicYear}, {"Scuola", ""}, {"Materia", ""}, {"Nome docente", ""},
		{"Email", ""}, {"Tipo contratto", ""}, {"Soglia ore", minHours}, {"Note", ""},
	}
	for i, r := range ana {
		row := i + 1
		b.value(1, row, r.label)
		b.style(1, row, st.header)
		b.value(2, row, r.value)
		// Celle da compilare in giallo; AA e soglia restano bianche.
		if r.label == "Anno Accademico" || r.label == "Soglia ore" {
			b.style(2, row, st.bordered)
		} else {
			b.style(2, row, st.yellow)
		}
	}

	// 3) Orario.
	b.newSheet(sheetOrario)
	b.width(1, 1, 5)
	b.width(2, 2, 22)
	b.width(3, 8, 18)
	b.headerRow(append([]string{"#", "Periodo"}, dayHeaders...), st.header)
	if settings != nil && settings.LessonsStartDate != "" && settings.LessonsEndDate != "" {
		if err := writeWeeks(b, st, settings, suspensions); err != nil {
			return nil, err
		}
	}

	// 4) Sospensioni.
	b.newSheet(sheetSospensioni)
	for i, w := range []float64{14, 14, 12, 14, 32, 50} {
		b.width(i+1, i+1, w)
	}
	b.headerRow([]string{"Da", "A", "Tipo", "Categoria", "Nome", "Note"}, st.header)
	for i, s := range suspensions {
		row := i + 2
		category := "custom"
		if s.Category != nil && *s.Category != "" {
			category = *s.Category
		}
		notes := ""
		if s.Notes != nil {
			notes = *s.Notes
		}
		for c, v := range []string{first10(s.DateFrom), first10(s.DateTo), s.Kind, category, s.Name, notes} {
			b.value(c+1, row, v)
			b.style(c+1, row, st.bordered)
		}
	}

	// 5) Tipi attività: dieci righe gialle da compilare.
	b.newSheet(sheetTipi)
	for i, w := range []float64{12, 12, 16, 18, 36} {
		b.width(i+1, i+1, w)
	}
	b.headerRow([]string{"Settimana", "Giorno", "Orario", "Tipo", "Etichetta"}, st.header)
	for r := 2; r <= 11; r++ {
		for c := 1; c <= 5; c++ {
			b.style(c, r, st.yellow)
		}
	}

	if b.err != nil {
		return nil, b.err
	}
	f.SetActiveSheet(0)
	var buf bytes.Buffer
	if _, err := f.WriteTo(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// writeWeeks scrive le righe delle settimane del foglio Orario: dal lunedì
// della settimana di inizio lezioni a quella che contiene la fine.
func writeWeeks(b *sheetWriter, st templateStyles, s *TemplateSettings, suspensions []TemplateSuspension) error {
	start, err := time.Parse(time.DateOnly, first10(s.LessonsStartDate))
	if err != nil {
		return nil // dayjs("…") non valida: nessuna settimana
	}
	end, err := time.Parse(time.DateOnly, first10(s.LessonsEndDate))
	if err != nil {
		return nil
	}
	cursor := start.AddDate(0, 0, -((int(start.Weekday()) + 6) % 7)) // startOf('isoWeek')
	for idx, row := 1, 2; !cursor.After(end); idx, row = idx+1, row+1 {
		weekEnd := cursor.AddDate(0, 0, 5)
		b.value(1, row, idx)
		b.value(2, row, fmt.Sprintf("%s – %s", ddMMM(cursor), ddMMM(weekEnd)+" "+weekEnd.Format("2006")))
		if susp := fullWeekSuspension(cursor, suspensions); susp != nil {
			label := "SOSPENSIONE: " + susp.Name
			if susp.Category != nil && *susp.Category == "exam_session" {
				label = "SESSIONE D'ESAME: " + susp.Name
			}
			b.merge(3, row, 8, row)
			b.value(3, row, label)
			b.styleRange(3, row, 8, row, st.block)
		} else {
			for i := range 6 {
				d := cursor.AddDate(0, 0, i)
				col := 3 + i
				switch susp := suspensionFor(d, suspensions); {
				case susp != nil:
					prefix := "Festa"
					if susp.Category != nil && *susp.Category == "exam_session" {
						prefix = "Esame"
					}
					b.value(col, row, prefix)
					b.style(col, row, st.block)
					b.note(col, row, susp.Name)
				case d.Before(start) || d.After(end):
					b.style(col, row, st.grey)
					if d.Before(start) {
						b.note(col, row, "Prima dell'inizio lezioni")
					} else {
						b.note(col, row, "Dopo la fine lezioni")
					}
				default:
					b.style(col, row, st.bordered)
				}
			}
		}
		b.style(1, row, st.bordered)
		b.style(2, row, st.bordered)
		cursor = cursor.AddDate(0, 0, 7)
		if idx > maxTemplateWeeks {
			break
		}
	}
	return nil
}

// docProps sono le proprietà del documento: autore "Cadenza" e data di
// creazione (wb.creator e wb.created di ExcelJS).
func docProps() *excelize.DocProperties {
	now := time.Now().UTC().Format(time.RFC3339)
	return &excelize.DocProperties{Creator: "Cadenza", LastModifiedBy: "Cadenza", Created: now, Modified: now}
}

// ddMMM è format('DD MMM') di dayjs in italiano.
func ddMMM(t time.Time) string {
	return fmt.Sprintf("%02d %s", t.Day(), itMonths[t.Month()-1])
}

// suspensionFor è findSuspensionForDay: la prima sospensione che copre il
// giorno (date confrontate per giorno, qualsiasi tipo e categoria).
func suspensionFor(d time.Time, suspensions []TemplateSuspension) *TemplateSuspension {
	day := d.Format(time.DateOnly)
	for i := range suspensions {
		s := &suspensions[i]
		if first10(s.DateFrom) <= day && day <= first10(s.DateTo) {
			return s
		}
	}
	return nil
}

// fullWeekSuspension è findFullWeekSuspension: se tutti i sei giorni
// Lun–Sab sono sospesi (anche da sospensioni diverse), quella del lunedì.
func fullWeekSuspension(monday time.Time, suspensions []TemplateSuspension) *TemplateSuspension {
	for i := range 6 {
		if suspensionFor(monday.AddDate(0, 0, i), suspensions) == nil {
			return nil
		}
	}
	return suspensionFor(monday, suspensions)
}

// first10 è String(x).slice(0, 10) per le date.
func first10(s string) string {
	if len(s) > 10 {
		return s[:10]
	}
	return s
}

// ---------------------------------------------------------------------------
// Scrittura delle celle
// ---------------------------------------------------------------------------

// sheetWriter accumula il primo errore di excelize.
type sheetWriter struct {
	f     *excelize.File
	sheet string
	err   error
}

func cellName(col, row int) string {
	n, _ := excelize.CoordinatesToCellName(col, row)
	return n
}

func colName(col int) string {
	n, _ := excelize.ColumnNumberToName(col)
	return n
}

func (b *sheetWriter) newSheet(name string) {
	if b.err == nil {
		_, b.err = b.f.NewSheet(name)
	}
	b.sheet = name
}

func (b *sheetWriter) width(from, to int, w float64) {
	if b.err == nil {
		b.err = b.f.SetColWidth(b.sheet, colName(from), colName(to), w)
	}
}

func (b *sheetWriter) value(col, row int, v any) {
	if b.err == nil {
		b.err = b.f.SetCellValue(b.sheet, cellName(col, row), v)
	}
}

func (b *sheetWriter) style(col, row, id int) {
	b.styleRange(col, row, col, row, id)
}

func (b *sheetWriter) styleRange(c1, r1, c2, r2, id int) {
	if b.err == nil {
		b.err = b.f.SetCellStyle(b.sheet, cellName(c1, r1), cellName(c2, r2), id)
	}
}

// rowStyle è row.font/row.alignment di ExcelJS: lo stile dell'intera riga
// (anche le celle vuote); va prima degli stili delle singole celle.
func (b *sheetWriter) rowStyle(row, id int) {
	if b.err == nil {
		b.err = b.f.SetRowStyle(b.sheet, row, row, id)
	}
}

func (b *sheetWriter) merge(c1, r1, c2, r2 int) {
	if b.err == nil {
		b.err = b.f.MergeCell(b.sheet, cellName(c1, r1), cellName(c2, r2))
	}
}

// note è cell.note di ExcelJS: un commento con il solo testo.
func (b *sheetWriter) note(col, row int, text string) {
	if b.err == nil {
		b.err = b.f.AddComment(b.sheet, excelize.Comment{
			Cell: cellName(col, row), Author: "Author",
			Paragraph: []excelize.RichTextRun{{Text: text}},
		})
	}
}

// headerRow è sheet.columns con header: la riga 1, in grassetto, sfondo
// d'intestazione e bordo.
func (b *sheetWriter) headerRow(headers []string, style int) {
	for i, h := range headers {
		b.value(i+1, 1, h)
		b.style(i+1, 1, style)
	}
}
