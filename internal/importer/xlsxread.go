package importer

import (
	"archive/zip"
	"bytes"
	"errors"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/xuri/excelize/v2"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit"
)

// Lettura di un file XLSX con le semantiche di ExcelJS (wb.xlsx.load e
// cell.value) da cui dipendono i testi e i messaggi della 1.x.

// Messaggi di JSZip (usato da ExcelJS) per un file che non è uno ZIP.
const (
	msgNotZip     = "Can't find end of central directory : is this a zip file ? If it is, see https://stuk.github.io/jszip/documentation/howto/read_zip.html"
	msgCorruptZip = "Corrupted zip: can't find end of central directory"
)

// xlsxLimits limitano la decompressione (difesa contro gli XLSX "bomba"):
// un modello vero è di poche decine di KB.
const (
	xlsxUnzipLimit    = 64 << 20
	xlsxUnzipXMLLimit = 32 << 20
)

// errNoWorkbook: ZIP valido senza cartella di lavoro (ExcelJS lo carica
// senza fogli).
var errNoWorkbook = errors.New("nessuna cartella di lavoro")

// openXLSX apre il file come wb.xlsx.load: gli errori hanno i messaggi di
// JSZip quando il file non è uno ZIP.
func openXLSX(data []byte) (*excelize.File, error) {
	if _, err := zip.NewReader(bytes.NewReader(data), int64(len(data))); err != nil {
		if !bytes.Contains(data, []byte("PK\x05\x06")) {
			if bytes.HasPrefix(data, []byte("PK\x03\x04")) {
				return nil, errors.New(msgCorruptZip)
			}
			return nil, errors.New(msgNotZip)
		}
		return nil, errors.New(msgCorruptZip)
	}
	f, err := excelize.OpenReader(bytes.NewReader(data), excelize.Options{
		UnzipSizeLimit: xlsxUnzipLimit, UnzipXMLSizeLimit: xlsxUnzipXMLLimit,
	})
	if err != nil {
		return nil, errNoWorkbook
	}
	return f, nil
}

// sheetNamed è wb.getWorksheet(name): confronto esatto del nome (excelize
// confronta senza maiuscole).
func sheetNamed(f *excelize.File, name string) (string, bool) {
	for _, s := range f.GetSheetList() {
		if s == name {
			return s, true
		}
	}
	return "", false
}

// cellReader legge le celle di un foglio come getCellText della 1.x.
type cellReader struct {
	f     *excelize.File
	sheet string
	// date1904: il sistema di date del file (ExcelJS lo rispetta).
	date1904 bool
}

func newCellReader(f *excelize.File, sheet string) *cellReader {
	r := &cellReader{f: f, sheet: sheet}
	if props, err := f.GetWorkbookProps(); err == nil && props.Date1904 != nil {
		r.date1904 = *props.Date1904
	}
	return r
}

// text è getCellText(row.getCell(col)): il valore della cella come testo,
// senza spazi ai bordi (le celle unite hanno il valore della prima).
func (r *cellReader) text(col, row int) string {
	ref := cellName(col, row)
	raw, err := r.f.GetCellValue(r.sheet, ref, excelize.Options{RawCellValue: true})
	if err != nil {
		return ""
	}
	typ, _ := r.f.GetCellType(r.sheet, ref)
	switch typ {
	case excelize.CellTypeSharedString, excelize.CellTypeInlineString, excelize.CellTypeFormula:
		return configkit.JSTrim(raw)
	case excelize.CellTypeBool:
		if raw == "1" || strings.EqualFold(raw, "TRUE") {
			return "true"
		}
		return "false"
	case excelize.CellTypeError:
		return "[object Object]" // { error: '#N/A' } stampato da String()
	case excelize.CellTypeDate:
		return configkit.JSTrim(raw)
	}
	if raw == "" {
		if formula, _ := r.f.GetCellFormula(r.sheet, ref); formula != "" {
			return "[object Object]" // { formula } senza risultato
		}
		return ""
	}
	n, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
	if err != nil {
		return configkit.JSTrim(raw)
	}
	if r.isDateStyled(ref) {
		return excelSerialISO(n, r.date1904)
	}
	return configkit.JSNumberString(n)
}

// isDateStyled è utils.isDateFmt di ExcelJS sul formato numerico della cella:
// un numero con formato di data diventa una Date.
func (r *cellReader) isDateStyled(ref string) bool {
	idx, err := r.f.GetCellStyle(r.sheet, ref)
	if err != nil || idx == 0 {
		return false
	}
	st, err := r.f.GetStyle(idx)
	if err != nil || st == nil {
		return false
	}
	if st.CustomNumFmt != nil {
		return isDateFormat(*st.CustomNumFmt)
	}
	return builtinDateFormats[st.NumFmt]
}

// builtinDateFormats sono i formati predefiniti di Excel che per ExcelJS
// sono date (defaultnumformats.js con isDateFmt vero).
var builtinDateFormats = map[int]bool{
	14: true, 15: true, 16: true, 17: true, 18: true, 19: true, 20: true, 21: true, 22: true,
	27: true, 28: true, 29: true, 30: true, 31: true, 32: true, 33: true, 34: true, 35: true, 36: true,
	45: true, 46: true, 47: true, 50: true, 51: true, 52: true, 53: true, 54: true, 55: true, 56: true,
	57: true, 58: true,
}

var (
	fmtBracketRE = regexp.MustCompile(`\[[^\]]*]`)
	fmtQuoteRE   = regexp.MustCompile(`"[^"]*"`)
	fmtDateRE    = regexp.MustCompile(`[ymdhMsb]+`)
)

// isDateFormat è isDateFmt di ExcelJS.
func isDateFormat(f string) bool {
	if f == "" {
		return false
	}
	f = fmtBracketRE.ReplaceAllString(f, "")
	f = fmtQuoteRE.ReplaceAllString(f, "")
	return fmtDateRE.MatchString(f)
}

// excelSerialISO è excelToDate(v, date1904).toISOString().
func excelSerialISO(v float64, date1904 bool) string {
	offset := 25569.0
	if date1904 {
		offset = 24107.0
	}
	ms := math.Round((v - offset) * 24 * 3600 * 1000)
	return time.UnixMilli(int64(ms)).UTC().Format("2006-01-02T15:04:05.000Z")
}
