package importer

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/xuri/excelize/v2"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit"
)

// Lettura del file Excel del Monte Ore compilato dal docente: parseExcel di
// services/monteOreImportService.js della 1.x. Servono i fogli "Anagrafica"
// (etichetta in A, valore in B) e "Orario" (settimane × Lun–Sab con fasce
// "HH:MM-HH:MM (aula)" separate da ";").

// Anagrafica sono i campi del foglio omonimo, normalizzati come la 1.x.
type Anagrafica struct {
	AcademicYear  string
	Scuola        *string
	Materia       *string
	NomeDocente   *string
	Email         string // in minuscolo
	TipoContratto *string
	MinHours      *float64
	Note          *string
}

// ParsedSchedule è una fascia aggregata sulle settimane: un pattern per
// (giorno, inizio, fine), con il numero di settimane in Occurrences.
type ParsedSchedule struct {
	DayOfWeek   int
	StartTime   string
	EndTime     string
	BookingType string
	RoomHint    *string
	Notes       *string
	Occurrences int
}

// ParsedMonteOre è il risultato di ParseMonteOreExcel.
type ParsedMonteOre struct {
	Anagrafica Anagrafica
	Schedules  []ParsedSchedule
	Warnings   []string
}

// ParseError è un file che la 1.x non riesce a leggere (400 PARSE_FAILED).
type ParseError struct{ Msg string }

func (e *ParseError) Error() string { return e.Msg }

var anagraficaFields = []struct{ label, key string }{
	{"anno accademico", "academicYear"}, {"scuola", "scuola"}, {"materia", "materia"},
	{"nome docente", "nomeDocente"}, {"email", "email"}, {"tipo contratto", "tipoContratto"},
	{"soglia ore", "minHours"}, {"note", "note"},
}

// jsSpace è \s delle espressioni regolari di JavaScript.
const jsSpace = `[\t\n\v\f\r \x{00a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}\x{feff}]`

// timeRangeRE è TIME_RANGE_RE: "HH:MM-HH:MM" con l'aula facoltativa fra
// parentesi.
var timeRangeRE = regexp.MustCompile(`^([0-9]{1,2}):([0-9]{2})` + jsSpace + `*-` + jsSpace + `*([0-9]{1,2}):([0-9]{2})(?:` + jsSpace + `*\(([^)]+)\))?$`)

// lockMarkers sono i testi delle celle bloccate (sospensione, festa, esame).
var lockMarkers = []string{"festa", "esame", "sospensione", "sessione d'esame", "sessione d esame"}

func isLockedCellText(text string) bool {
	if text == "" {
		return false
	}
	t := strings.ToLower(text)
	for _, m := range lockMarkers {
		if strings.Contains(t, m) {
			return true
		}
	}
	return false
}

func pad2(n int) string { return fmt.Sprintf("%02d", n) }

// ParseMonteOreExcel legge il file. Un *ParseError è un file illeggibile
// (vuoto, non XLSX, senza foglio Anagrafica); senza foglio Orario il
// risultato ha zero fasce e un avviso.
func ParseMonteOreExcel(data []byte) (ParsedMonteOre, error) {
	if len(data) == 0 {
		return ParsedMonteOre{}, &ParseError{"File vuoto o non leggibile"}
	}
	f, err := openXLSX(data)
	if err == errNoWorkbook {
		return ParsedMonteOre{}, &ParseError{`Foglio "Anagrafica" mancante`}
	}
	if err != nil {
		return ParsedMonteOre{}, &ParseError{err.Error()}
	}
	defer f.Close()

	anaSheet, ok := sheetNamed(f, sheetAnagrafica)
	if !ok {
		return ParsedMonteOre{}, &ParseError{`Foglio "Anagrafica" mancante`}
	}
	cr := newCellReader(f, anaSheet)
	byKey := map[string]string{}
	for r := 1; r <= 30; r++ {
		label := cr.text(1, r)
		if label == "" {
			continue
		}
		label = configkit.JSTrim(strings.ToLower(label))
		for _, fd := range anagraficaFields {
			if fd.label == label {
				byKey[fd.key] = cr.text(2, r)
				break
			}
		}
	}
	nullable := func(k string) *string {
		if v := byKey[k]; v != "" {
			return &v
		}
		return nil
	}
	out := ParsedMonteOre{Anagrafica: Anagrafica{
		AcademicYear: byKey["academicYear"], Scuola: nullable("scuola"), Materia: nullable("materia"),
		NomeDocente: nullable("nomeDocente"), Email: strings.ToLower(byKey["email"]),
		TipoContratto: nullable("tipoContratto"), Note: nullable("note"),
	}, Warnings: []string{}, Schedules: []ParsedSchedule{}}
	if v := byKey["minHours"]; v != "" {
		if n, ok := configkit.ParseJSNumber(v); ok && n != 0 {
			out.Anagrafica.MinHours = &n
		}
	}

	oraSheet, ok := sheetNamed(f, sheetOrario)
	if !ok {
		out.Warnings = append(out.Warnings, `Foglio "Orario" mancante: nessuna fascia oraria importata`)
		return out, nil
	}
	cr = newCellReader(f, oraSheet)
	lastRow, err := actualRowCount(f, oraSheet)
	if err != nil {
		return ParsedMonteOre{}, &ParseError{err.Error()}
	}
	var raw []ParsedSchedule
	for r := 2; r <= lastRow; r++ {
		periodo := cr.text(2, r)
		if periodo == "" {
			continue
		}
		for i := range 6 {
			col := 3 + i
			text := cr.text(col, r)
			if text == "" || isLockedCellText(text) {
				continue
			}
			for _, seg := range strings.Split(text, ";") {
				seg = configkit.JSTrim(seg)
				if seg == "" {
					continue
				}
				m := timeRangeRE.FindStringSubmatch(seg)
				if m == nil {
					out.Warnings = append(out.Warnings, fmt.Sprintf(`Cella %s (settimana "%s"): segmento non riconosciuto "%s"`, cellName(col, r), periodo, seg))
					continue
				}
				sh, _ := strconv.Atoi(m[1])
				sm, _ := strconv.Atoi(m[2])
				eh, _ := strconv.Atoi(m[3])
				em, _ := strconv.Atoi(m[4])
				if sh > 23 || eh > 23 || sm > 59 || em > 59 {
					out.Warnings = append(out.Warnings, fmt.Sprintf(`Cella %s: orario fuori range "%s"`, cellName(col, r), seg))
					continue
				}
				start, end := pad2(sh)+":"+pad2(sm), pad2(eh)+":"+pad2(em)
				if end <= start {
					out.Warnings = append(out.Warnings, fmt.Sprintf("Cella %s: fine (%s) non posteriore all'inizio (%s)", cellName(col, r), end, start))
					continue
				}
				var hint *string
				if h := configkit.JSTrim(m[5]); h != "" {
					hint = &h
				}
				raw = append(raw, ParsedSchedule{DayOfWeek: i + 1, StartTime: start, EndTime: end, RoomHint: hint})
			}
		}
	}
	out.Schedules = aggregateSchedules(raw)
	return out, nil
}

// aggregateSchedules è aggregateSchedules: una fascia per (giorno, inizio,
// fine), il primo suggerimento d'aula trovato, ordinate per giorno e inizio.
func aggregateSchedules(cells []ParsedSchedule) []ParsedSchedule {
	out := []ParsedSchedule{}
	index := map[string]int{}
	for _, c := range cells {
		key := fmt.Sprintf("%d|%s|%s", c.DayOfWeek, c.StartTime, c.EndTime)
		i, ok := index[key]
		if !ok {
			agg := ParsedSchedule{DayOfWeek: c.DayOfWeek, StartTime: c.StartTime, EndTime: c.EndTime,
				BookingType: "lezione", RoomHint: c.RoomHint}
			if c.RoomHint != nil {
				agg.Notes = ptr("Aula consigliata: " + *c.RoomHint)
			}
			out = append(out, agg)
			i = len(out) - 1
			index[key] = i
		} else if out[i].RoomHint == nil && c.RoomHint != nil {
			out[i].RoomHint = c.RoomHint
			out[i].Notes = ptr("Aula consigliata: " + *c.RoomHint)
		}
		out[i].Occurrences++
	}
	// Array.prototype.sort è stabile: a parità resta l'ordine d'inserimento.
	slices.SortStableFunc(out, func(a, b ParsedSchedule) int {
		if a.DayOfWeek != b.DayOfWeek {
			return a.DayOfWeek - b.DayOfWeek
		}
		return cmp.Compare(a.StartTime, b.StartTime)
	})
	return out
}

// actualRowCount è worksheet.actualRowCount di ExcelJS (le righe con almeno
// un valore, non l'ultima riga), con il ripiego su rowCount e su 60 della
// 1.x quando il foglio è vuoto. Le celle unite contano come valori.
func actualRowCount(f *excelize.File, sheet string) (int, error) {
	rows, err := f.GetRows(sheet, excelize.Options{RawCellValue: true})
	if err != nil {
		return 0, err
	}
	withValues := map[int]bool{}
	for i, row := range rows {
		for _, v := range row {
			if v != "" {
				withValues[i+1] = true
				break
			}
		}
	}
	merges, err := f.GetMergeCells(sheet)
	if err != nil {
		return 0, err
	}
	for _, m := range merges {
		_, r1, err1 := excelize.CellNameToCoordinates(m.GetStartAxis())
		_, r2, err2 := excelize.CellNameToCoordinates(m.GetEndAxis())
		if err1 != nil || err2 != nil {
			continue
		}
		for r := r1; r <= r2; r++ {
			withValues[r] = true
		}
	}
	if n := len(withValues); n > 0 {
		return n, nil
	}
	if n := len(rows); n > 0 {
		return n, nil
	}
	return 60, nil
}

func ptr[T any](v T) *T { return &v }
