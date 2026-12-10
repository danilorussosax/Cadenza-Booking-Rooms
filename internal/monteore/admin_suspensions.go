package monteore

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/jsonx"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// Sospensioni e sessioni d'esame lato coordinatore
// (routes/monteOre/{suspensions,examSessions}.js e gli helper di shared.js
// della 1.x). Ogni modifica passa dall'aggiornamento del calendario con
// conferma d'impatto.

// CodeDuplicate: sospensione o sessione già presente (stesso nome e date).
const CodeDuplicate = "DUPLICATE"

// SuspensionJSON è suspension.toJSON().
type SuspensionJSON struct {
	ID                     int32      `json:"id"`
	InstituteID            int32      `json:"instituteId"`
	AcademicYear           string     `json:"academicYear"`
	Name                   string     `json:"name"`
	DateFrom               string     `json:"dateFrom"`
	DateTo                 string     `json:"dateTo"`
	Kind                   string     `json:"kind"`
	Category               string     `json:"category"`
	Notes                  *string    `json:"notes"`
	BookingRuleExceptionID *int32     `json:"bookingRuleExceptionId"`
	CreatedAt              jsonx.Time `json:"createdAt"`
	UpdatedAt              jsonx.Time `json:"updatedAt"`
}

// NewSuspensionJSON converte una riga di monte_ore_suspensions.
func NewSuspensionJSON(r tenantdb.MonteOreSuspension) SuspensionJSON {
	return SuspensionJSON{
		ID: r.ID, InstituteID: r.InstituteId, AcademicYear: r.AcademicYear, Name: r.Name,
		DateFrom: day(r.DateFrom), DateTo: day(r.DateTo), Kind: string(r.Kind), Category: string(r.Category),
		Notes: r.Notes, BookingRuleExceptionID: r.BookingRuleExceptionId,
		CreatedAt: jsonx.NewTime(r.CreatedAt), UpdatedAt: jsonx.NewTime(r.UpdatedAt),
	}
}

func suspensionsJSON(rows []tenantdb.MonteOreSuspension) []SuspensionJSON {
	out := make([]SuspensionJSON, len(rows))
	for i, r := range rows {
		out[i] = NewSuspensionJSON(r)
	}
	return out
}

// SuspensionInput è il corpo di creazione o modifica (nil = assente).
type SuspensionInput struct {
	Name     json.RawMessage
	DateFrom json.RawMessage
	DateTo   json.RawMessage
	Kind     json.RawMessage
	Notes    json.RawMessage
	// ConfirmImpact è confirmImpact === true.
	ConfirmImpact bool
	// ApplyToAllBookings (solo sospensioni) è applyToAllBookings === true:
	// blocca anche le prenotazioni ordinarie con un'eccezione alle regole.
	ApplyToAllBookings bool
}

// suspensionPatch è sanitizeSuspension(body): i campi presenti.
type suspensionPatch struct {
	name, dateFrom, dateTo, kind *string
	notesSet                     bool
	notes                        any // body.notes || null
}

func sanitizeSuspension(in SuspensionInput) suspensionPatch {
	var p suspensionPatch
	if v, ok := rawField(in.Name); ok {
		p.name = ptr(jsSlice(jsString(v), 120))
	}
	if v, ok := rawField(in.DateFrom); ok {
		p.dateFrom = ptr(jsSlice(jsString(v), 10))
	}
	if v, ok := rawField(in.DateTo); ok {
		p.dateTo = ptr(jsSlice(jsString(v), 10))
	}
	if v, ok := rawField(in.Kind); ok {
		k := "partial"
		if v == "full_week" || v == "partial" {
			k = v.(string)
		}
		p.kind = &k
	}
	if v, ok := rawField(in.Notes); ok {
		p.notesSet = true
		if truthy(v) {
			p.notes = v
		}
	}
	return p
}

// notesColumn è il valore di notes (TEXT) scritto da Sequelize: testo,
// numeri e booleani come testo; oggetti e array sono un errore di
// validazione del modello.
func notesColumn(v any) (*string, error) {
	if v == nil {
		return nil, nil
	}
	if jsObjectLike(v) {
		return nil, validationError(FieldError{Field: "notes", Message: "notes cannot be an array or an object"})
	}
	return ptr(jsString(v)), nil
}

// dateColumn converte una data del corpo per una colonna date: una data
// non leggibile è l'errore del database della 1.x (500).
func dateColumn(s string) (time.Time, error) {
	t, ok := parseDay(s)
	if !ok {
		return time.Time{}, fmt.Errorf("monteore: data non valida %q", s)
	}
	return t, nil
}

// errSuspensionRequired è la risposta della rotta senza nome o date.
var errSuspensionRequired = fail("name, dateFrom, dateTo sono obbligatori")

// suspensionInstitute è l'istituto delle impostazioni dell'anno, o il primo.
func suspensionInstitute(ctx context.Context, q *tenantdb.Queries, s *Service, year string) (int32, error) {
	st, err := s.settingsByYear(ctx, q, year)
	if err != nil {
		return 0, err
	}
	if st != nil {
		return st.InstituteID, nil
	}
	return firstInstituteID(ctx, q)
}

// DuplicateError è la risposta 409 DUPLICATE con la riga già presente
// (chiave "suspension" o "examSession").
type DuplicateError struct {
	Err      *Error
	Key      string
	Existing SuspensionJSON
}

func (e *DuplicateError) Error() string { return e.Err.Error() }

// Unwrap espone l'errore di dominio (AsError lo ritrova).
func (e *DuplicateError) Unwrap() error { return e.Err }

// Suspensions è GET /suspensions: le sospensioni dell'anno per data.
func (s *Service) Suspensions(ctx context.Context, db tenantdb.DBTX, year string) ([]SuspensionJSON, error) {
	rows, err := tenantdb.New(db).MoAdmSuspensionsOfYear(ctx, year)
	return suspensionsJSON(rows), err
}

// ExamSessions è GET /exam-sessions: le sessioni d'esame dell'anno
// (dell'istituto delle impostazioni, se ci sono) per data.
func (s *Service) ExamSessions(ctx context.Context, db tenantdb.DBTX, year string) ([]SuspensionJSON, error) {
	q := tenantdb.New(db)
	st, err := s.settingsByYear(ctx, q, year)
	if err != nil {
		return nil, err
	}
	var inst *int32
	if st != nil {
		inst = &st.InstituteID
	}
	rows, err := q.MoAdmExamSessions(ctx, tenantdb.MoAdmExamSessionsParams{AcademicYear: year, InstituteID: inst})
	return suspensionsJSON(rows), err
}

// CreateSuspension è POST /suspensions (exam = false) e POST /exam-sessions
// (exam = true).
func (s *Service) CreateSuspension(ctx context.Context, db DB, year string, actor auth.User, in SuspensionInput, exam bool) (SuspensionJSON, error) {
	p := sanitizeSuspension(in)
	if p.name == nil || *p.name == "" || p.dateFrom == nil || *p.dateFrom == "" || p.dateTo == nil || *p.dateTo == "" {
		return SuspensionJSON{}, errSuspensionRequired
	}
	q := tenantdb.New(db)
	inst, err := suspensionInstitute(ctx, q, s, year)
	if err != nil {
		return SuspensionJSON{}, err
	}
	from, err := dateColumn(*p.dateFrom)
	if err != nil {
		return SuspensionJSON{}, err
	}
	to, err := dateColumn(*p.dateTo)
	if err != nil {
		return SuspensionJSON{}, err
	}
	dup, err := optional(q.MoAdmDuplicateSuspension(ctx, tenantdb.MoAdmDuplicateSuspensionParams{
		InstituteID: inst, AcademicYear: year, DateFrom: from, DateTo: to, Name: jsTrim(*p.name),
	}))
	if err != nil {
		return SuspensionJSON{}, err
	}
	if dup != nil {
		e := &DuplicateError{Err: newError(409, CodeDuplicate, "Sospensione già presente con stesso nome e date"),
			Key: "suspension", Existing: NewSuspensionJSON(*dup)}
		if exam {
			e.Err.Message, e.Key = "Sessione esame già presente con stesso nome e date", "examSession"
		}
		return SuspensionJSON{}, e
	}
	kind, category := "partial", "custom"
	if p.kind != nil && !exam {
		kind = *p.kind
	}
	if exam {
		category = "exam_session"
	}
	var out SuspensionJSON
	err = s.updateCalendar(ctx, db, year, actor, in.ConfirmImpact, func(ctx context.Context, _ pgx.Tx, q *tenantdb.Queries) error {
		notes, err := notesColumn(p.notes)
		if err != nil {
			return err
		}
		var exceptionID *int32
		if !exam && in.ApplyToAllBookings {
			id, err := q.MoAdmInsertRuleException(ctx, tenantdb.MoAdmInsertRuleExceptionParams{
				Name: *p.name, DateFrom: &from, DateTo: &to,
				Notes: ptr(fmt.Sprintf("Generata automaticamente dalla sospensione monte ore (%s)", year)),
				Now:   s.now(),
			})
			if err != nil {
				return err
			}
			exceptionID = &id
		}
		row, err := q.MoAdmInsertSuspension(ctx, tenantdb.MoAdmInsertSuspensionParams{
			InstituteID: inst, AcademicYear: year, Name: *p.name, DateFrom: from, DateTo: to,
			Kind: tenantdb.EnumMonteOreSuspensionsKind(kind), Category: tenantdb.EnumMonteOreSuspensionsCategory(category),
			Notes: notes, BookingRuleExceptionID: exceptionID, Now: s.now(),
		})
		if err != nil {
			return err
		}
		out = NewSuspensionJSON(row)
		return nil
	})
	return out, err
}

// Errori 404 delle rotte, senza codice come nella 1.x.
var (
	ErrSuspensionNotFound  = &Error{Status: 404, Message: "Sospensione non trovata"}
	ErrExamSessionNotFound = &Error{Status: 404, Message: "Sessione esame non trovata"}
)

// suspensionOf legge la sospensione (o la sessione d'esame) del percorso.
func suspensionOf(ctx context.Context, q *tenantdb.Queries, id int64, exam bool) (*tenantdb.MonteOreSuspension, error) {
	var row *tenantdb.MonteOreSuspension
	if sid, ok := int32Of(id); ok {
		var err error
		if row, err = optional(q.MoAdmSuspensionByID(ctx, sid)); err != nil {
			return nil, err
		}
	}
	if exam {
		if row == nil || row.Category != tenantdb.EnumMonteOreSuspensionsCategoryExamSession {
			return nil, ErrExamSessionNotFound
		}
		return row, nil
	}
	if row == nil {
		return nil, ErrSuspensionNotFound
	}
	return row, nil
}

// UpdateSuspension è PATCH /suspensions/:id (exam = false: anche kind e,
// per una sospensione legata a un'eccezione delle regole, nome e date
// dell'eccezione) e PATCH /exam-sessions/:id (nome, date, note).
func (s *Service) UpdateSuspension(ctx context.Context, db DB, id int64, actor auth.User, in SuspensionInput, exam bool) (SuspensionJSON, error) {
	q := tenantdb.New(db)
	row, err := suspensionOf(ctx, q, id, exam)
	if err != nil {
		return SuspensionJSON{}, err
	}
	p := sanitizeSuspension(in)
	if exam {
		p.kind = nil
	}
	out := NewSuspensionJSON(*row)
	err = s.updateCalendar(ctx, db, row.AcademicYear, actor, in.ConfirmImpact, func(ctx context.Context, _ pgx.Tx, q *tenantdb.Queries) error {
		next := *row
		var linked tenantdb.MoAdmUpdateRuleExceptionParams
		if p.name != nil {
			next.Name, linked.Name = *p.name, p.name
		}
		if p.dateFrom != nil {
			d, err := dateColumn(*p.dateFrom)
			if err != nil {
				return err
			}
			next.DateFrom, linked.DateFrom = d, &d
		}
		if p.dateTo != nil {
			d, err := dateColumn(*p.dateTo)
			if err != nil {
				return err
			}
			next.DateTo, linked.DateTo = d, &d
		}
		if p.kind != nil {
			next.Kind = tenantdb.EnumMonteOreSuspensionsKind(*p.kind)
		}
		if p.notesSet {
			n, err := notesColumn(p.notes)
			if err != nil {
				return err
			}
			next.Notes = n
		}
		if !exam && row.BookingRuleExceptionId != nil {
			linked.Now, linked.ID = s.now(), *row.BookingRuleExceptionId
			if err := q.MoAdmUpdateRuleException(ctx, linked); err != nil {
				return err
			}
		}
		if next.Name == row.Name && next.DateFrom.Equal(row.DateFrom) && next.DateTo.Equal(row.DateTo) &&
			next.Kind == row.Kind && eqPtr(next.Notes, row.Notes) {
			return nil // Sequelize non scrive un'istanza invariata
		}
		saved, err := q.MoAdmSaveSuspension(ctx, tenantdb.MoAdmSaveSuspensionParams{
			Name: next.Name, DateFrom: next.DateFrom, DateTo: next.DateTo, Kind: next.Kind,
			Category: next.Category, Notes: next.Notes, Now: s.now(), ID: row.ID,
		})
		if err != nil {
			return err
		}
		out = NewSuspensionJSON(saved)
		return nil
	})
	return out, err
}

// DeleteSuspension è DELETE /suspensions/:id e /exam-sessions/:id: elimina
// (con l'eventuale eccezione delle regole collegata) confermando sempre
// l'impatto sul calendario.
func (s *Service) DeleteSuspension(ctx context.Context, db DB, id int64, actor auth.User, exam bool) error {
	row, err := suspensionOf(ctx, tenantdb.New(db), id, exam)
	if err != nil {
		return err
	}
	return s.updateCalendar(ctx, db, row.AcademicYear, actor, true, func(ctx context.Context, _ pgx.Tx, q *tenantdb.Queries) error {
		if !exam && row.BookingRuleExceptionId != nil {
			if err := q.MoAdmDeleteRuleException(ctx, *row.BookingRuleExceptionId); err != nil {
				return err
			}
		}
		return q.MoAdmDeleteSuspension(ctx, row.ID)
	})
}
