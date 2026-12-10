package loansapi

import (
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// Import ed export CSV dell'inventario (services/instrumentImporter.js).

var exportHeaders = []string{"code", "name", "family", "brand", "model", "serialNumber", "condition", "isLoanable", "notes"}

// csvEscape: tra virgolette se contiene ";", virgolette o a capo.
func csvEscape(s string) string {
	if strings.ContainsAny(s, ";\"\r\n") {
		return `"` + strings.ReplaceAll(s, `"`, `""`) + `"`
	}
	return s
}

// exportInstruments è GET /api/instruments/export: CSV con ";" e BOM UTF-8
// (Excel italiano), una riga per strumento per famiglia e nome.
func (h *handlers) exportInstruments(w http.ResponseWriter, r *http.Request) error {
	q, err := queries(r)
	if err != nil {
		return err
	}
	rows, err := q.LoansInstrumentsExport(r.Context())
	if err != nil {
		return err
	}
	var b strings.Builder
	b.WriteString("\ufeff")
	b.WriteString(strings.Join(exportHeaders, ";"))
	for _, it := range rows {
		loanable := "no"
		if it.IsLoanable {
			loanable = "si"
		}
		vals := []string{deref(it.Code), it.Name, string(it.Family), deref(it.Brand), deref(it.Model),
			deref(it.SerialNumber), string(it.Condition), loanable, deref(it.Notes)}
		for i := range vals {
			vals[i] = csvEscape(vals[i])
		}
		b.WriteString("\n")
		b.WriteString(strings.Join(vals, ";"))
	}
	b.WriteString("\n")
	body := b.String()
	hd := w.Header()
	hd.Set("Content-Type", "text/csv; charset=utf-8")
	hd.Set("Content-Disposition", `attachment; filename="instruments-`+h.loans.Now().Format("2006-01-02")+`.csv"`)
	hd.Set("Content-Length", strconv.Itoa(len(body)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(body))
	return nil
}

// headerMap è HEADER_MAP: intestazioni italiane e inglesi → campi.
var headerMap = map[string]string{
	"code": "code", "codice": "code",
	"name": "name", "nome": "name", "strumento": "name", "instrument": "name",
	"family": "family", "famiglia": "family",
	"brand": "brand", "marca": "brand",
	"model": "model", "modello": "model",
	"serial": "serialNumber", "serialnumber": "serialNumber", "serial number": "serialNumber", "serial_number": "serialNumber",
	"numero di serie": "serialNumber", "numero_serie": "serialNumber", "s/n": "serialNumber", "sn": "serialNumber",
	"condition": "condition", "condizione": "condition", "stato": "condition",
	"loanable": "isLoanable", "is_loanable": "isLoanable", "isloanable": "isLoanable", "prestabile": "isLoanable",
	"notes": "notes", "note": "notes", "note interne": "notes",
}

// parseCSV è parseCSV di structureImporter.js: BOM tolto, separatore
// dedotto dalla prima riga (";" a parità), virgolette con "" come escape,
// righe vuote scartate.
func parseCSV(text string) [][]string {
	text = strings.TrimPrefix(text, "\ufeff")
	if text == "" {
		return nil
	}
	head, _, _ := strings.Cut(text, "\n")
	head = strings.TrimSuffix(head, "\r")
	semi, comma, tab := strings.Count(head, ";"), strings.Count(head, ","), strings.Count(head, "\t")
	delim := byte(',')
	if semi >= comma && semi >= tab {
		delim = ';'
	} else if tab > comma {
		delim = '\t'
	}
	var rows [][]string
	var row []string
	var field strings.Builder
	inQuotes := false
	blank := func(r []string) bool {
		for _, f := range r {
			if configkit.JSTrim(f) != "" {
				return false
			}
		}
		return true
	}
	for i := 0; i < len(text); i++ {
		c := text[i]
		if inQuotes {
			switch {
			case c == '"' && i+1 < len(text) && text[i+1] == '"':
				field.WriteByte('"')
				i++
			case c == '"':
				inQuotes = false
			default:
				field.WriteByte(c)
			}
			continue
		}
		switch c {
		case '"':
			inQuotes = true
		case delim:
			row = append(row, field.String())
			field.Reset()
		case '\n':
			row = append(row, field.String())
			field.Reset()
			if !blank(row) {
				rows = append(rows, row)
			}
			row = nil
		case '\r':
		default:
			field.WriteByte(c)
		}
	}
	if field.Len() > 0 || len(row) > 0 {
		row = append(row, field.String())
		if !blank(row) {
			rows = append(rows, row)
		}
	}
	return rows
}

// importRow è una riga del CSV con i campi canonici.
type importRow struct {
	line   int
	fields map[string]string
}

func rowsToObjects(matrix [][]string) []importRow {
	headers := make([]string, len(matrix[0]))
	for i, h := range matrix[0] {
		h = strings.ToLower(configkit.JSTrim(h))
		if m, ok := headerMap[h]; ok {
			h = m
		}
		headers[i] = h
	}
	out := make([]importRow, 0, len(matrix)-1)
	for idx, cells := range matrix[1:] {
		row := importRow{line: idx + 2, fields: map[string]string{}}
		for i, h := range headers {
			val := ""
			if i < len(cells) {
				val = configkit.JSTrim(cells[i])
			}
			if val != "" {
				row.fields[h] = val
			}
		}
		out = append(out, row)
	}
	return out
}

func parseBool(v string) bool {
	s := strings.ToLower(configkit.JSTrim(v))
	switch s {
	case "no", "false", "0", "n", "off":
		return false
	}
	return true // vuoto, "si", "sì", "yes", … e i valori non riconosciuti: default true
}

func pickEnum(v string, allowed []string, def string) string {
	s := strings.ToLower(configkit.JSTrim(v))
	if v != "" && slices.Contains(allowed, s) {
		return s
	}
	return def
}

func optional(v string) *string {
	if v == "" {
		return nil
	}
	return &v
}

type importError struct {
	Row     int    `json:"row"`
	Message string `json:"message"`
}

type importResult struct {
	RowsTotal int           `json:"rowsTotal"`
	Created   int           `json:"created"`
	Updated   int           `json:"updated"`
	Skipped   int           `json:"skipped"`
	Errors    []importError `json:"errors"`
}

// importInstruments è POST /api/instruments/import ({ csv }): upsert
// idempotente riga per riga (codice, poi nome + marca + modello + numero di
// serie, anche fra gli strumenti cancellati, che tornano attivi). Gli
// errori di una riga non fermano le altre e ogni riga è scritta a sé, come
// nella 1.x.
func (h *handlers) importInstruments(w http.ResponseWriter, r *http.Request) error {
	b, err := configkit.ReadBody(w, r)
	if err != nil {
		return err
	}
	csv, _ := configkit.StringOf(b["csv"])
	failed := func(msg string) error {
		return apierror.New(apierror.CodeValidationFailed, msg)
	}
	if configkit.JSTrim(csv) == "" {
		return failed("CSV vuoto")
	}
	matrix := parseCSV(csv)
	if len(matrix) < 2 {
		return failed("CSV deve contenere almeno una riga oltre all'intestazione")
	}
	q, err := queries(r)
	if err != nil {
		return err
	}
	rows := rowsToObjects(matrix)
	res := importResult{RowsTotal: len(rows), Errors: []importError{}}
	for _, row := range rows {
		created, err := h.importRow(r, q, row)
		switch {
		case err != nil:
			var row2 *rowError
			if !errors.As(err, &row2) {
				return err
			}
			res.Errors = append(res.Errors, importError{Row: row.line, Message: row2.msg})
			res.Skipped++
		case created:
			res.Created++
		default:
			res.Updated++
		}
	}
	return configkit.WriteJSON(w, http.StatusOK, map[string]any{"result": res})
}

// rowError è l'errore di una riga, riportato in result.errors.
type rowError struct{ msg string }

func (e *rowError) Error() string { return e.msg }

// importRow scrive una riga: created=true se ha creato lo strumento.
func (h *handlers) importRow(r *http.Request, q *tenantdb.Queries, row importRow) (bool, error) {
	f := row.fields
	name := f["name"]
	if name == "" {
		return false, &rowError{"Nome strumento mancante"}
	}
	family := pickEnum(f["family"], Families, "altro")
	condition := pickEnum(f["condition"], Conditions, "buono")
	loanable := parseBool(f["isLoanable"])
	code, brand, model, serial, notes := optional(f["code"]), optional(f["brand"]), optional(f["model"]), optional(f["serialNumber"]), optional(f["notes"])

	var existing tenantdb.Instrument
	found := false
	if code != nil {
		cur, err := q.LoansInstrumentByCodeAny(r.Context(), code)
		switch {
		case err == nil:
			existing, found = cur, true
		case !errors.Is(err, pgx.ErrNoRows):
			return false, rowDBError(err)
		}
	}
	if !found {
		cur, err := q.LoansInstrumentByIdentityAny(r.Context(), tenantdb.LoansInstrumentByIdentityAnyParams{
			Name: name, Brand: brand, Model: model, SerialNumber: serial,
		})
		switch {
		case err == nil:
			existing, found = cur, true
		case !errors.Is(err, pgx.ErrNoRows):
			return false, rowDBError(err)
		}
	}
	now := h.loans.Now()
	if found {
		next := existing
		next.Name, next.Family, next.Brand, next.Model = name, tenantdb.EnumInstrumentsFamily(family), brand, model
		next.SerialNumber, next.Condition, next.IsLoanable, next.Notes = serial, tenantdb.EnumInstrumentsCondition(condition), loanable, notes
		if code != nil {
			next.Code = code
		}
		if existing.DeletedAt == nil && instrumentEqual(existing, next) {
			return false, nil
		}
		if _, err := q.LoansInstrumentUpdate(r.Context(), updateParams(next, now)); err != nil {
			return false, rowDBError(err)
		}
		return false, nil
	}
	_, err := q.LoansInstrumentInsert(r.Context(), tenantdb.LoansInstrumentInsertParams{
		Code: code, Name: name, Family: family, Brand: brand, Model: model, SerialNumber: serial,
		Condition: condition, IsLoanable: loanable, AllowedCourseIds: []byte("[]"), Notes: notes, Now: now,
	})
	if err != nil {
		return false, rowDBError(err)
	}
	return true, nil
}

// rowDBError traduce un errore del database nel messaggio della riga come
// la 1.x: unicità → "Vincolo unique violato (campi)", gli altri errori di
// PostgreSQL con il loro messaggio. Gli errori non di PostgreSQL risalgono.
func rowDBError(err error) error {
	var pg *pgconn.PgError
	if !errors.As(err, &pg) {
		return err
	}
	if pg.Code == "23505" {
		fields := "code"
		if mapped := configkit.MapDBError(err); mapped != nil {
			var ae *apierror.Error
			if errors.As(mapped, &ae) && len(ae.Fields) > 0 {
				fields = strings.Join(ae.Fields, ", ")
			}
		}
		return &rowError{"Vincolo unique violato (" + fields + ")"}
	}
	return &rowError{pg.Message}
}
