package usersapi

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"path"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Lettura dei file di import: services/integrations/isidata/csvImporter.js e
// fieldMapping.js della 1.x.

const (
	importMaxRecords = 5000
	importMaxBytes   = 10 * 1024 * 1024
	importMaxRawRows = importMaxRecords * 4
	importMaxCols    = 1024
)

// importWarning è { row?, msg } dei warning del parser.
type importWarning struct {
	Row *int   `json:"row,omitempty"`
	Msg string `json:"msg"`
}

// importError è un errore del parser con il codice della 1.x
// (FILE_TOO_LARGE, PARSE_FAILED).
type importError struct {
	code, msg string
}

func (e *importError) Error() string { return e.msg }

// parsedFile sono le righe del file come oggetti { header: valore } (in
// caso di intestazioni ripetute vince l'ultima colonna, come in JavaScript).
type parsedFile struct {
	headers  []string
	rows     []map[string]string
	warnings []importWarning
}

// parseImportFile è parse() di csvImporter: formato dal nome, dal tipo o dai
// primi byte, poi CSV (UTF-8 o Latin-1, separatore ";" o ",") o XLSX.
func parseImportFile(data []byte, filename, mimeType string) (parsedFile, error) {
	if len(data) == 0 {
		return parsedFile{warnings: []importWarning{{Msg: "file vuoto"}}}, nil
	}
	if len(data) > importMaxBytes {
		return parsedFile{}, &importError{"FILE_TOO_LARGE", fmt.Sprintf("File troppo grande (%d byte, max %d)", len(data), importMaxBytes)}
	}
	if detectFormat(data, filename, mimeType) == "xlsx" {
		matrix, warns, err := readXLSX(data)
		if err != nil {
			return parsedFile{}, &importError{"PARSE_FAILED", "Impossibile leggere il file XLSX: " + err.Error()}
		}
		if matrix == nil && warns == nil {
			return parsedFile{warnings: []importWarning{{Msg: "workbook senza fogli"}}}, nil
		}
		p := rowsToRecords(matrix)
		p.warnings = append(warns, p.warnings...)
		return p, nil
	}
	return rowsToRecords(parseCSVText(decodeImportText(data))), nil
}

// detectFormat replica detectFormat della 1.x.
func detectFormat(data []byte, filename, mimeType string) string {
	lower := strings.ToLower(filename)
	mt := strings.ToLower(mimeType)
	switch {
	case strings.HasSuffix(lower, ".xlsx") || strings.HasSuffix(lower, ".xls") ||
		strings.Contains(mt, "spreadsheet") || strings.Contains(mt, "excel"):
		return "xlsx"
	case strings.HasSuffix(lower, ".csv") || strings.HasSuffix(lower, ".tsv") || strings.HasSuffix(lower, ".txt") ||
		strings.Contains(mt, "csv") || strings.Contains(mt, "text/plain"):
		return "csv"
	case len(data) >= 2 && data[0] == 0x50 && data[1] == 0x4b:
		return "xlsx"
	}
	return "csv"
}

// decodeImportText replica decodeBuffer: BOM UTF-8 tolto; UTF-8, ma se nei
// primi 4096 caratteri compare U+FFFD (anche per byte non validi) si
// rilegge come Latin-1.
func decodeImportText(data []byte) string {
	if bytes.HasPrefix(data, []byte{0xef, 0xbb, 0xbf}) {
		return strings.ToValidUTF8(string(data[3:]), "\uFFFD")
	}
	var b strings.Builder
	units := 0
	latin1 := false
	for i := 0; i < len(data); {
		r, size := utf8.DecodeRune(data[i:])
		if units < 4096 && r == utf8.RuneError {
			latin1 = true
			break
		}
		b.WriteRune(r)
		units += utf16Len(string(r))
		i += size
	}
	if !latin1 {
		return b.String()
	}
	runes := make([]rune, len(data))
	for i, c := range data {
		runes[i] = rune(c)
	}
	return string(runes)
}

// parseCSVText replica parseCsvText: RFC 4180 tollerante, separatore ";" se
// nella prima riga i ";" sono più delle ",", altrimenti ",".
func parseCSVText(text string) [][]string {
	src := strings.ReplaceAll(text, "\r\n", "\n")
	first := src
	if i := strings.IndexByte(src, '\n'); i >= 0 {
		first = src[:i]
	}
	delim := ','
	if strings.Count(first, ";") > strings.Count(first, ",") {
		delim = ';'
	}
	var rows [][]string
	var cur []string
	var field strings.Builder
	inQuotes := false
	rs := []rune(src)
	for i := 0; i < len(rs); i++ {
		c := rs[i]
		if inQuotes {
			if c == '"' {
				if i+1 < len(rs) && rs[i+1] == '"' {
					field.WriteRune('"')
					i++
				} else {
					inQuotes = false
				}
			} else {
				field.WriteRune(c)
			}
			continue
		}
		switch {
		case c == '"':
			if field.Len() == 0 {
				inQuotes = true
			} else {
				field.WriteRune(c)
			}
		case c == delim:
			cur = append(cur, field.String())
			field.Reset()
		case c == '\n':
			cur = append(cur, field.String())
			rows = append(rows, cur)
			cur = nil
			field.Reset()
		default:
			field.WriteRune(c)
		}
	}
	if field.Len() > 0 || len(cur) > 0 {
		cur = append(cur, field.String())
		rows = append(rows, cur)
	}
	return rows
}

// rowsToRecords replica rowsToRecords: la prima riga è l'intestazione
// (vuote e riservate scartate), le righe tutte vuote sono saltate, al più
// 5000 record.
func rowsToRecords(rows [][]string) parsedFile {
	var p parsedFile
	if len(rows) == 0 {
		return p
	}
	colKeys := make([]string, len(rows[0]))
	for j, h := range rows[0] {
		h = jsTrim(h)
		if h == "" {
			continue
		}
		if l := strings.ToLower(h); h == "__proto__" || h == "prototype" || h == "constructor" ||
			l == "__proto__" || l == "prototype" || l == "constructor" {
			one := 1
			p.warnings = append(p.warnings, importWarning{Row: &one, Msg: fmt.Sprintf("Header \"%s\" ignorato (riservato)", h)})
			continue
		}
		p.headers = append(p.headers, h)
		colKeys[j] = h
	}
	for i := 1; i < len(rows); i++ {
		r := rows[i]
		empty := true
		for _, v := range r {
			if jsTrim(v) != "" {
				empty = false
				break
			}
		}
		if empty {
			continue
		}
		obj := map[string]string{}
		for j, key := range colKeys {
			if key == "" {
				continue
			}
			v := ""
			if j < len(r) {
				v = r[j]
			}
			obj[key] = v
		}
		p.rows = append(p.rows, obj)
		if len(p.rows) >= importMaxRecords {
			row := i + 1
			p.warnings = append(p.warnings, importWarning{Row: &row,
				Msg: fmt.Sprintf("Limite di %d record raggiunto: le righe successive saranno ignorate", importMaxRecords)})
			break
		}
	}
	return p
}

// ---------------------------------------------------------------------------
// XLSX
// ---------------------------------------------------------------------------

// readXLSX legge il primo foglio di un file XLSX come matrice di testi
// (cell.text di ExcelJS per stringhe, numeri, booleani ed errori), una riga
// per ogni riga con valori, larga quanto la colonna più a destra. matrix e
// warnings nil insieme: nessun foglio.
func readXLSX(data []byte) ([][]string, []importWarning, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, nil, err
	}
	files := map[string]*zip.File{}
	for _, f := range zr.File {
		files[f.Name] = f
	}
	var wb struct {
		Sheets []struct {
			RID string `xml:"http://schemas.openxmlformats.org/officeDocument/2006/relationships id,attr"`
		} `xml:"sheets>sheet"`
	}
	if err := readXML(files, "xl/workbook.xml", &wb); err != nil {
		return nil, nil, err
	}
	if len(wb.Sheets) == 0 {
		return nil, nil, nil
	}
	var rels struct {
		Rels []struct {
			ID     string `xml:"Id,attr"`
			Target string `xml:"Target,attr"`
		} `xml:"Relationship"`
	}
	if err := readXML(files, "xl/_rels/workbook.xml.rels", &rels); err != nil {
		return nil, nil, err
	}
	sheetPath := ""
	for _, r := range rels.Rels {
		if r.ID == wb.Sheets[0].RID {
			if strings.HasPrefix(r.Target, "/") {
				sheetPath = strings.TrimPrefix(r.Target, "/")
			} else {
				sheetPath = path.Join("xl", r.Target)
			}
		}
	}
	if sheetPath == "" {
		return nil, nil, errors.New("foglio non trovato")
	}

	var shared []string
	if _, ok := files["xl/sharedStrings.xml"]; ok {
		var sst struct {
			Items []struct {
				T string `xml:"t"`
				R []struct {
					T string `xml:"t"`
				} `xml:"r"`
			} `xml:"si"`
		}
		if err := readXML(files, "xl/sharedStrings.xml", &sst); err != nil {
			return nil, nil, err
		}
		for _, si := range sst.Items {
			s := si.T
			for _, r := range si.R {
				s += r.T
			}
			shared = append(shared, s)
		}
	}

	var sheet struct {
		Rows []struct {
			Cells []struct {
				Ref    string `xml:"r,attr"`
				Type   string `xml:"t,attr"`
				Value  string `xml:"v"`
				Inline struct {
					T string `xml:"t"`
					R []struct {
						T string `xml:"t"`
					} `xml:"r"`
				} `xml:"is"`
			} `xml:"c"`
		} `xml:"sheetData>row"`
	}
	if err := readXML(files, sheetPath, &sheet); err != nil {
		return nil, nil, err
	}

	type cellRow map[int]string
	var raw []cellRow
	cols := 0
	for _, row := range sheet.Rows {
		cells := cellRow{}
		hasValue := false
		next := 1
		for _, c := range row.Cells {
			col := next
			if c.Ref != "" {
				if n := columnIndex(c.Ref); n > 0 {
					col = n
				}
			}
			next = col + 1
			cols = max(cols, col)
			text, ok := cellText(c.Type, c.Value, c.Inline.T, c.Inline.R, shared)
			if ok {
				cells[col] = text
				hasValue = true
			}
		}
		if hasValue {
			raw = append(raw, cells)
		}
	}
	cols = min(cols, importMaxCols)
	var warnings []importWarning
	if len(raw) > importMaxRawRows {
		raw = raw[:importMaxRawRows]
		warnings = append(warnings, importWarning{Msg: fmt.Sprintf("File con più di %d righe: lettura troncata per protezione DoS", importMaxRawRows)})
	}
	matrix := make([][]string, len(raw))
	for i, cells := range raw {
		arr := make([]string, cols)
		for c := 1; c <= cols; c++ {
			arr[c-1] = cells[c]
		}
		matrix[i] = arr
	}
	if warnings == nil {
		warnings = []importWarning{}
	}
	return matrix, warnings, nil
}

// cellText è cell.text di ExcelJS per i tipi gestiti; ok=false per una cella
// senza valore.
func cellText(typ, v, inline string, inlineRuns []struct {
	T string `xml:"t"`
}, shared []string) (string, bool) {
	switch typ {
	case "s":
		i, err := strconv.Atoi(strings.TrimSpace(v))
		if err != nil || i < 0 || i >= len(shared) {
			return "", false
		}
		return shared[i], true
	case "inlineStr":
		s := inline
		for _, r := range inlineRuns {
			s += r.T
		}
		return s, true
	case "b":
		if v == "" {
			return "", false
		}
		return strconv.FormatBool(strings.TrimSpace(v) == "1"), true
	case "str", "e":
		return v, v != ""
	}
	if v == "" {
		return "", false
	}
	f, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
	if err != nil {
		return v, true
	}
	return jsNumberString(f), true
}

// columnIndex è la colonna (da 1) di un riferimento "AB12".
func columnIndex(ref string) int {
	n := 0
	for _, c := range ref {
		switch {
		case c >= 'A' && c <= 'Z':
			n = n*26 + int(c-'A'+1)
		case c >= 'a' && c <= 'z':
			n = n*26 + int(c-'a'+1)
		default:
			return n
		}
	}
	return n
}

// maxXMLPart limita la dimensione decompressa di una parte del file (difesa
// contro gli XLSX "bomba").
const maxXMLPart = 64 << 20

func readXML(files map[string]*zip.File, name string, v any) error {
	f, ok := files[name]
	if !ok {
		return fmt.Errorf("parte %s mancante", name)
	}
	rc, err := f.Open()
	if err != nil {
		return err
	}
	defer rc.Close()
	data, err := io.ReadAll(io.LimitReader(rc, maxXMLPart+1))
	if err != nil {
		return err
	}
	if len(data) > maxXMLPart {
		return fmt.Errorf("parte %s troppo grande", name)
	}
	return xml.Unmarshal(data, v)
}

// ---------------------------------------------------------------------------
// Intestazioni e valori (fieldMapping.js)
// ---------------------------------------------------------------------------

// importAliases sono gli alias (normalizzati) dei campi che l'import admin
// legge, nell'ordine di DEFAULT_ALIASES: il primo che combacia vince.
var importAliases = []struct {
	target  string
	aliases []string
}{
	{"email", []string{"email", "emailistituzionale", "emailaccademica", "mail", "posta", "emailpersonale", "mailistituzionale", "postaelettronica"}},
	{"firstName", []string{"nome", "firstname", "givenname", "nomeproprio"}},
	{"lastName", []string{"cognome", "lastname", "surname", "familyname"}},
	{"role", []string{"ruolo", "tipo", "tipoutente", "figura", "qualifica"}},
	{"matricola", []string{"matricola", "numerodimatricola", "numeromatricola"}},
	{"courseCode", []string{"codicecorso", "corsocodice", "codcorso", "codiceindirizzo", "sad", "codicecds", "cds", "codcds", "corsodistudio"}},
	{"userStatus", []string{"statoutente", "stato", "userstatus", "approvazione"}},
	{"isActive", []string{"attivo", "isactive", "active", "enabled", "abilitato"}},
}

// buildHeaderMap è buildHeaderMap per i campi dell'import admin.
func buildHeaderMap(headers []string) map[string]string {
	norm := make([]string, len(headers))
	for i, h := range headers {
		norm[i] = normalizeHeader(h)
	}
	out := map[string]string{}
	for _, t := range importAliases {
	alias:
		for _, a := range t.aliases {
			for i, n := range norm {
				if n == a {
					out[t.target] = headers[i]
					break alias
				}
			}
		}
	}
	return out
}

// normalizeHeader è normalizeHeader della 1.x: minuscole, accenti tolti
// (scomposizione NFD delle lettere latine accentate), solo [a-z0-9].
func normalizeHeader(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		r = baseLetter(r)
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// baseLetter è la lettera base delle lettere latine minuscole che NFD
// scompone in lettera + accento; le altre restano come sono.
func baseLetter(r rune) rune {
	if r < 0xe0 || r > 0x17f {
		return r
	}
	for _, g := range accentGroups {
		if strings.ContainsRune(g[1:], r) {
			return rune(g[0])
		}
	}
	return r
}

var accentGroups = []string{
	"aàáâãäåāăą", "cçćĉċč", "dď", "eèéêëēĕėęě", "gĝğġģ", "hĥ", "iìíîïĩīĭį", "jĵ", "kķ",
	"lĺļľ", "nñńņň", "oòóôõöōŏő", "rŕŗř", "sśŝşš", "tţť", "uùúûüũūŭůűų", "wŵ", "yýÿŷ", "zźżž",
}

// coerceRoleAdmin replica coerceRoleAdmin (vuoto → studente).
func coerceRoleAdmin(raw *string) string {
	if raw == nil {
		return "studente"
	}
	s := strings.ToLower(jsTrim(*raw))
	switch {
	case s == "admin" || strings.HasPrefix(s, "amm"):
		return "admin"
	case strings.HasPrefix(s, "doc") || strings.HasPrefix(s, "prof"):
		return "docente"
	}
	return "studente"
}

// coerceUserStatus replica coerceUserStatus (default approved).
func coerceUserStatus(raw *string) string {
	if raw == nil {
		return "approved"
	}
	switch strings.ToLower(jsTrim(*raw)) {
	case "pending", "pending_approval", "da approvare", "inattesa":
		return "pending"
	case "rejected", "rifiutato", "respinto", "denied":
		return "rejected"
	}
	return "approved"
}

// coerceIsActive replica coerceIsActive (default true).
func coerceIsActive(raw *string) bool {
	if raw == nil || *raw == "" {
		return true
	}
	switch strings.ToLower(jsTrim(*raw)) {
	case "no", "false", "0", "n", "off", "disattivato", "disabilitato":
		return false
	}
	return true
}
