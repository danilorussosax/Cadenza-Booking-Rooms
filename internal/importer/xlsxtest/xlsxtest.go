// Package xlsxtest descrive il contenuto di un file XLSX in forma testuale,
// cella per cella, per confrontare i file della 2.0 con quelli della 1.x
// (ExcelJS) senza guardare i byte: fogli, larghezze delle colonne, celle
// unite, valori, tipi, stili (carattere, riempimento, bordi, allineamento),
// note, riquadri bloccati e convalide. Si usa solo nei test.
package xlsxtest

import (
	"bytes"
	"fmt"
	"maps"
	"sort"
	"strings"

	"github.com/xuri/excelize/v2"
)

// Area esplorata per le celle con il solo stile.
const (
	scanRows = 120
	scanCols = 30
)

// Options esclude parti della descrizione.
type Options struct {
	// SkipCells sono celle ("Foglio!A1") il cui valore cambia a ogni
	// generazione (es. data dell'export).
	SkipCells map[string]bool
	// NoStyles omette gli stili.
	NoStyles bool
}

// Describe restituisce una riga per ogni elemento del file.
func Describe(data []byte, opt Options) ([]string, error) {
	f, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []string
	add := func(format string, args ...any) { out = append(out, fmt.Sprintf(format, args...)) }
	for _, sheet := range f.GetSheetList() {
		add("foglio %q", sheet)
		// La dimensione dichiarata non è affidabile (excelize non la
		// aggiorna): si esplora un'area fissa più le righe con valori.
		rows, err := f.GetRows(sheet)
		if err != nil {
			return nil, err
		}
		maxCol, maxRow := scanCols, max(scanRows, len(rows))
		for _, r := range rows {
			maxCol = max(maxCol, len(r))
		}
		for c := 1; c <= maxCol; c++ {
			name, _ := excelize.ColumnNumberToName(c)
			w, err := f.GetColWidth(sheet, name)
			if err != nil {
				return nil, err
			}
			add("%s colonna %s larghezza %g", sheet, name, w)
		}
		merges, err := f.GetMergeCells(sheet)
		if err != nil {
			return nil, err
		}
		var mr []string
		for _, m := range merges {
			mr = append(mr, m.GetStartAxis()+":"+m.GetEndAxis())
		}
		sort.Strings(mr)
		for _, m := range mr {
			add("%s unione %s", sheet, m)
		}
		panes, err := f.GetPanes(sheet)
		if err == nil && panes.Freeze {
			add("%s blocco x=%d y=%d", sheet, panes.XSplit, panes.YSplit)
		}
		dvs, _ := f.GetDataValidations(sheet)
		for _, dv := range dvs {
			add("%s convalida %s %s %s %q %q", sheet, dv.Sqref, dv.Type, dv.Operator, dv.Formula1, dv.Formula2)
		}
		for r := 1; r <= maxRow; r++ {
			for c := 1; c <= maxCol; c++ {
				ref, _ := excelize.CoordinatesToCellName(c, r)
				key := sheet + "!" + ref
				if opt.SkipCells[key] {
					continue
				}
				v, err := f.GetCellValue(sheet, ref, excelize.Options{RawCellValue: true})
				if err != nil {
					return nil, err
				}
				style := ""
				if !opt.NoStyles {
					if style, err = describeStyle(f, sheet, ref); err != nil {
						return nil, err
					}
				}
				if v == "" && style == "" {
					continue
				}
				add("%s %q%s", key, v, style)
			}
		}
		comments, err := f.GetComments(sheet)
		if err != nil {
			return nil, err
		}
		var cm []string
		for _, c := range comments {
			text := c.Text
			for _, p := range c.Paragraph {
				text += p.Text
			}
			cm = append(cm, fmt.Sprintf("%s!%s nota %q", sheet, c.Cell, strings.TrimPrefix(text, c.Author+":")))
		}
		sort.Strings(cm)
		out = append(out, cm...)
	}
	return out, nil
}

func describeStyle(f *excelize.File, sheet, ref string) (string, error) {
	idx, err := f.GetCellStyle(sheet, ref)
	if err != nil || idx == 0 {
		return "", err
	}
	st, err := f.GetStyle(idx)
	if err != nil {
		return "", err
	}
	var parts []string
	if fo := st.Font; fo != nil {
		size := fo.Size
		if size == 0 {
			size = 11
		}
		if fo.Bold || size != 11 || color(fo.Color) != "" {
			parts = append(parts, fmt.Sprintf("font(b=%t sz=%g c=%s)", fo.Bold, size, color(fo.Color)))
		}
	}
	if st.Fill.Pattern != 0 && len(st.Fill.Color) > 0 {
		parts = append(parts, "fill("+color(st.Fill.Color[0])+")")
	}
	var borders []string
	for _, b := range st.Border {
		if b.Style != 0 {
			borders = append(borders, fmt.Sprintf("%s:%d:%s", b.Type, b.Style, color(b.Color)))
		}
	}
	sort.Strings(borders)
	if len(borders) > 0 {
		parts = append(parts, "border("+strings.Join(borders, ",")+")")
	}
	if a := st.Alignment; a != nil && (a.Horizontal != "" || a.Vertical != "" || a.WrapText || a.ShrinkToFit || a.Indent != 0) {
		parts = append(parts, fmt.Sprintf("align(h=%s v=%s wrap=%t shrink=%t indent=%d)", a.Horizontal, a.Vertical, a.WrapText, a.ShrinkToFit, a.Indent))
	}
	if len(parts) == 0 {
		return "", nil
	}
	return " " + strings.Join(parts, " "), nil
}

// color normalizza un colore ARGB/RGB in RRGGBB maiuscolo.
func color(c string) string {
	c = strings.ToUpper(strings.TrimPrefix(c, "#"))
	if len(c) == 8 {
		c = c[2:]
	}
	return c
}

// Diff confronta due descrizioni: righe solo nella prima (-) o nella
// seconda (+).
func Diff(a, b []string) []string {
	ca, cb := map[string]int{}, map[string]int{}
	for _, l := range a {
		ca[l]++
	}
	for _, l := range b {
		cb[l]++
	}
	var out []string
	inB := maps.Clone(cb)
	for _, l := range a {
		if inB[l] > 0 {
			inB[l]--
			continue
		}
		out = append(out, "- "+l)
	}
	for _, l := range b {
		if ca[l] > 0 {
			ca[l]--
			continue
		}
		out = append(out, "+ "+l)
	}
	return out
}
