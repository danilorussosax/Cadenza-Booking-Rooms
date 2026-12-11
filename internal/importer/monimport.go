package importer

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/monteore"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// Import Excel del Monte Ore: il corpo di POST /api/admin/monte-ore/import
// (routes/monteOre/imports.js della 1.x) dopo la lettura del file caricato.

// StatusError è una risposta d'errore della rotta nella forma ridotta
// { error, code } (res.status(...).json({ error, code }) della 1.x).
type StatusError struct {
	Status  int
	Code    string // "" = chiave assente
	Message string
}

func (e *StatusError) Error() string { return e.Code + ": " + e.Message }

func statusErr(status int, code, msg string) *StatusError {
	return &StatusError{Status: status, Code: code, Message: msg}
}

// MonteOreImportRequest è il file caricato con i parametri della richiesta.
type MonteOreImportRequest struct {
	Data      []byte
	FileName  string // req.file.originalname
	Overwrite bool   // overwrite !== 'false'
	Force     bool   // force === 'true'
	ActorID   int32
}

// MonteOreImportUser è il docente della risposta.
type MonteOreImportUser struct {
	ID       int32  `json:"id"`
	Email    string `json:"email"`
	FullName string `json:"fullName"`
}

// MonteOreImportSummary è il riepilogo della risposta.
type MonteOreImportSummary struct {
	SchedulesCreated  int             `json:"schedulesCreated"`
	TotalHoursPattern configkit.Float `json:"totalHoursPattern"`
	Warnings          []string        `json:"warnings"`
}

// MonteOreImportResponse è la risposta 201.
type MonteOreImportResponse struct {
	Proposal proposalWithSchedules `json:"proposal"`
	User     MonteOreImportUser    `json:"user"`
	Summary  MonteOreImportSummary `json:"summary"`
}

// proposalWithSchedules è serializeProposal: gli attributi della proposta
// seguiti da "schedules".
type proposalWithSchedules monteore.ImportResult

func (p proposalWithSchedules) MarshalJSON() ([]byte, error) {
	base, err := marshalJS(p.Proposal)
	if err != nil {
		return nil, err
	}
	sc, err := marshalJS(p.Schedules)
	if err != nil {
		return nil, err
	}
	var b bytes.Buffer
	b.Write(bytes.TrimSuffix(base, []byte("}")))
	b.WriteString(`,"schedules":`)
	b.Write(sc)
	b.WriteByte('}')
	return b.Bytes(), nil
}

var (
	importEmailRE = regexp.MustCompile(`^[^@` + jsSpaceClass + `]+@[^@` + jsSpaceClass + `]+\.[^@` + jsSpaceClass + `]+$`)
	importYearRE  = regexp.MustCompile(`^[0-9]{4}/[0-9]{4}$`)
)

// jsSpaceClass è il contenuto di jsSpace, per le classi negate.
const jsSpaceClass = `\t\n\v\f\r \x{00a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}\x{feff}`

// ImportMonteOre legge il file e importa il piano del docente come
// proposta inviata. Gli errori della rotta sono *StatusError; quelli del
// nucleo sono *monteore.Error (la rotta li rende come la 1.x).
func ImportMonteOre(ctx context.Context, db monteore.DB, mo *monteore.Service, req MonteOreImportRequest) (MonteOreImportResponse, error) {
	parsed, err := ParseMonteOreExcel(req.Data)
	var pe *ParseError
	if errors.As(err, &pe) {
		return MonteOreImportResponse{}, statusErr(400, "PARSE_FAILED", "File Excel non valido: "+pe.Msg)
	}
	if err != nil {
		return MonteOreImportResponse{}, err
	}
	ana := parsed.Anagrafica

	email := strings.ToLower(configkit.JSTrim(ana.Email))
	if email == "" || !importEmailRE.MatchString(email) {
		return MonteOreImportResponse{}, statusErr(400, "INVALID_EMAIL", "Email docente mancante o non valida nel foglio Anagrafica")
	}
	year := configkit.JSTrim(ana.AcademicYear)
	if !importYearRE.MatchString(year) {
		return MonteOreImportResponse{}, statusErr(400, "INVALID_YEAR", `Anno Accademico mancante o formato non valido (atteso "YYYY/YYYY")`)
	}
	ya, _ := strconv.Atoi(year[:4])
	yb, _ := strconv.Atoi(year[5:])
	if yb != ya+1 {
		return MonteOreImportResponse{}, statusErr(400, "INVALID_YEAR", "Anno Accademico non coerente: il secondo anno deve essere il primo + 1")
	}

	q := tenantdb.New(db)
	// Anche gli utenti cancellati: subentro a fine anno.
	teacher, err := q.ImpMoUserByEmailAny(ctx, email)
	if errors.Is(err, pgx.ErrNoRows) {
		return MonteOreImportResponse{}, statusErr(404, "TEACHER_NOT_FOUND", fmt.Sprintf("Docente con email %s non trovato", email))
	}
	if err != nil {
		return MonteOreImportResponse{}, err
	}
	settings, err := q.MoSettingsByYear(ctx, year)
	if errors.Is(err, pgx.ErrNoRows) {
		return MonteOreImportResponse{}, statusErr(400, "YEAR_NOT_CONFIGURED", fmt.Sprintf("AA %s non configurato per l'istituto del docente", year))
	}
	if err != nil {
		return MonteOreImportResponse{}, err
	}
	if settings.Status == "archived" {
		return MonteOreImportResponse{}, statusErr(409, "ACADEMIC_YEAR_ARCHIVED", "Anno archiviato: ripubblicalo prima di modificarlo")
	}

	// Ore del pattern: somma delle fasce (non moltiplicata per le settimane).
	total := 0.0
	schedules := make([]monteore.ImportSchedule, len(parsed.Schedules))
	for i, s := range parsed.Schedules {
		sh, sm := hm(s.StartTime)
		eh, em := hm(s.EndTime)
		total += float64(eh) + float64(em)/60 - (float64(sh) + float64(sm)/60)
		schedules[i] = monteore.ImportSchedule{DayOfWeek: s.DayOfWeek, StartTime: s.StartTime, EndTime: s.EndTime,
			BookingType: s.BookingType, Notes: s.Notes}
	}
	sourceRef := req.FileName
	if sourceRef == "" {
		sourceRef = "import.xlsx"
	}
	res, err := mo.ImportPlanAsSubmitted(ctx, db, monteore.ImportInput{
		TeacherID: teacher.ID, TeacherEmail: teacher.Email, TeacherRole: string(teacher.Role), AcademicYear: year, ActorID: req.ActorID, Schedules: schedules,
		Purpose: ana.Materia, CoordinatorNotes: ana.Note, SourceRef: sourceRef,
		TotalHoursPattern: total, Overwrite: req.Overwrite, Force: req.Force,
	})
	if err != nil {
		return MonteOreImportResponse{}, err
	}
	rounded, _ := strconv.ParseFloat(monteore.JSToFixed(total, 2), 64)
	if res.Schedules == nil {
		res.Schedules = []monteore.ScheduleJSON{}
	}
	return MonteOreImportResponse{
		Proposal: proposalWithSchedules(res),
		User: MonteOreImportUser{ID: teacher.ID, Email: teacher.Email,
			FullName: configkit.JSTrim(teacher.FirstName + " " + teacher.LastName)},
		Summary: MonteOreImportSummary{SchedulesCreated: len(parsed.Schedules),
			TotalHoursPattern: configkit.Float(rounded), Warnings: parsed.Warnings},
	}, nil
}

// marshalJS è json.Marshal senza l'escape HTML (come JSON.stringify).
func marshalJS(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
}

// hm sono ore e minuti di "HH:MM".
func hm(s string) (int, int) {
	h, m, _ := strings.Cut(s, ":")
	hh, _ := strconv.Atoi(h)
	mm, _ := strconv.Atoi(m)
	return hh, mm
}
