package importer

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// Import CSV dei corsi: POST /api/courses/import di routes/courses.js della
// 1.x. Il corpo è { csv: "..." } con le colonne SAD (o codice/code) e
// Denominazione (o nome/name), separatore ";", "," o tabulazione. Upsert per
// codice anche sui corsi cancellati, che tornano attivi; una riga alla volta,
// senza transazione, con gli errori per riga.

// CourseRow è una riga del CSV.
type CourseRow struct {
	LineNumber    int
	SAD           string
	Denominazione string
}

// ParsedCourses è parseCoursesCsv.
type ParsedCourses struct {
	Headers []string
	Rows    []CourseRow
	Error   string // colonne richieste mancanti
}

var (
	csvLineSplitRE = regexp.MustCompile(`\r?\n`)
	csvQuotesRE    = regexp.MustCompile(`^"|"$`)
)

// ParseCoursesCSV è parseCoursesCsv: niente quoting RFC 4180, solo le
// virgolette ai bordi dei campi tolte.
func ParseCoursesCSV(csv string) ParsedCourses {
	csv = strings.TrimPrefix(csv, "\uFEFF")
	var lines []string
	for _, l := range csvLineSplitRE.Split(csv, -1) {
		if configkit.JSTrim(l) != "" {
			lines = append(lines, l)
		}
	}
	if len(lines) == 0 {
		return ParsedCourses{Headers: []string{}, Rows: []CourseRow{}}
	}
	header := lines[0]
	// Il separatore con più colonne; a parità vince il primo fra ; , \t
	// (sort stabile della 1.x).
	delim, best := ";", -1
	for _, d := range []string{";", ",", "\t"} {
		if n := len(strings.Split(header, d)); n > best {
			delim, best = d, n
		}
	}
	var headers []string
	for _, h := range strings.Split(header, delim) {
		headers = append(headers, strings.ToLower(strings.TrimPrefix(configkit.JSTrim(h), "\uFEFF")))
	}
	sadIdx, nameIdx := -1, -1
	for i, h := range headers {
		if sadIdx < 0 && (h == "sad" || h == "codice" || h == "code") {
			sadIdx = i
		}
		if nameIdx < 0 && (h == "denominazione" || h == "nome" || h == "name") {
			nameIdx = i
		}
	}
	if sadIdx == -1 || nameIdx == -1 {
		return ParsedCourses{Headers: headers, Rows: []CourseRow{}, Error: "Colonne richieste: SAD, Denominazione"}
	}
	rows := make([]CourseRow, 0, len(lines)-1)
	for i, l := range lines[1:] {
		cols := strings.Split(l, delim)
		for j, c := range cols {
			cols[j] = csvQuotesRE.ReplaceAllString(configkit.JSTrim(c), "")
		}
		at := func(i int) string {
			if i < len(cols) {
				return configkit.JSTrim(cols[i])
			}
			return ""
		}
		rows = append(rows, CourseRow{LineNumber: i + 2, SAD: at(sadIdx), Denominazione: at(nameIdx)})
	}
	return ParsedCourses{Headers: headers, Rows: rows}
}

// CourseImportError è un errore di riga.
type CourseImportError struct {
	Row     int    `json:"row"`
	Message string `json:"message"`
}

// CourseImportResult è { result } della risposta.
type CourseImportResult struct {
	RowsTotal int                 `json:"rowsTotal"`
	Created   int                 `json:"created"`
	Updated   int                 `json:"updated"`
	Unchanged int                 `json:"unchanged"`
	Restored  int                 `json:"restored"`
	Errors    []CourseImportError `json:"errors"`
}

// ImportCourses applica le righe una alla volta (ognuna nella propria
// istruzione, come la 1.x senza transazione): un errore resta sulla sua
// riga. db è la connessione dell'istituto.
func ImportCourses(ctx context.Context, db tenantdb.DBTX, rows []CourseRow) (CourseImportResult, error) {
	res := CourseImportResult{RowsTotal: len(rows), Errors: []CourseImportError{}}
	q := tenantdb.New(db)
	for _, row := range rows {
		if row.SAD == "" || row.Denominazione == "" {
			res.Errors = append(res.Errors, CourseImportError{row.LineNumber, "SAD o Denominazione mancante"})
			continue
		}
		// Il modello limita code a 20 e name a 250 caratteri: si tronca.
		code := configkit.SliceUTF16(row.SAD, 20)
		name := configkit.SliceUTF16(row.Denominazione, 250)
		outcome, err := importCourse(ctx, q, code, name)
		if err != nil {
			msg, ok := courseErrorMessage(err)
			if !ok {
				return CourseImportResult{}, err
			}
			res.Errors = append(res.Errors, CourseImportError{row.LineNumber, msg})
			continue
		}
		switch outcome {
		case "created":
			res.Created++
		case "updated":
			res.Updated++
		case "restored":
			res.Restored++
		default:
			res.Unchanged++
		}
	}
	return res, nil
}

func importCourse(ctx context.Context, q *tenantdb.Queries, code, name string) (string, error) {
	now := nowMillis()
	existing, err := q.ImpCourseByCodeAny(ctx, code)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		if _, err := q.ImpInsertCourse(ctx, tenantdb.ImpInsertCourseParams{Code: code, Name: name, Now: now}); err != nil {
			return "", err
		}
		return "created", nil
	case err != nil:
		return "", err
	case existing.DeletedAt != nil:
		return "restored", q.ImpRestoreCourse(ctx, tenantdb.ImpRestoreCourseParams{Name: name, Now: now, ID: existing.ID})
	case existing.Name != name || existing.IsActive == nil || !*existing.IsActive:
		return "updated", q.ImpUpdateCourse(ctx, tenantdb.ImpUpdateCourseParams{Name: name, Now: now, ID: existing.ID})
	}
	return "unchanged", nil
}

// courseErrorMessage è formatSeqError: il messaggio di riga per un errore
// del database (ok=false per gli errori che non sono del database).
func courseErrorMessage(err error) (string, bool) {
	var pg *pgconn.PgError
	if !errors.As(err, &pg) {
		return "", false
	}
	if pg.Code == "23505" {
		fields := "?"
		if m := uniqueKeyRE.FindStringSubmatch(strings.ReplaceAll(pg.Detail, `"`, "")); m != nil {
			fields = m[1]
		}
		return "Vincolo unique violato (" + fields + "). Probabile duplicato di un record soft-deleted.", true
	}
	return pg.Message, true
}

var uniqueKeyRE = regexp.MustCompile(`Key \((.*?)\)=`)

// nowMillis è new Date(): l'istante con la precisione delle Date di
// JavaScript, come lo scrive la 1.x.
func nowMillis() time.Time { return time.Now().UTC().Truncate(time.Millisecond) }
