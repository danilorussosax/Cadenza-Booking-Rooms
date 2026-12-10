package monteore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// Anni accademici e impostazioni dell'anno lato coordinatore
// (routes/monteOre/{settings,adminAcademicYears}.js,
// services/academicYearBootstrap.js e academicYearConfig.js della 1.x).

// Codici d'errore propri degli anni accademici.
const (
	CodeAcademicYearNotEnded = "ACADEMIC_YEAR_NOT_ENDED"
	CodeInvalidSettings      = "INVALID_SETTINGS"
)

// ErrNoInstitute è resolveDefaultInstituteId senza istituti: 400 senza
// codice.
var ErrNoInstitute = &Error{Status: 400, Message: "Nessun istituto configurato"}

// firstInstituteID è resolveDefaultInstituteId della 1.x: il primo istituto
// per id.
func firstInstituteID(ctx context.Context, q *tenantdb.Queries) (int32, error) {
	id, err := q.MoAdmFirstInstituteID(ctx)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, ErrNoInstitute
	}
	return id, err
}

// validateYearJS è validateYear su un valore qualunque del corpo.
func validateYearJS(v any) (int, error) {
	s, ok := v.(string)
	if !ok {
		return 0, fail("Formato non valido (atteso YYYY/YYYY)")
	}
	return ValidateYear(s)
}

// SettingsList è GET /settings/list: le impostazioni di tutti gli anni (o
// di quello indicato), per anno decrescente.
func (s *Service) SettingsList(ctx context.Context, db tenantdb.DBTX, year *string) ([]*Settings, error) {
	rows, err := tenantdb.New(db).MoAdmSettingsList(ctx, year)
	if err != nil {
		return nil, err
	}
	out := make([]*Settings, len(rows))
	for i, r := range rows {
		out[i] = newSettings(r)
	}
	return out, nil
}

// YearSettings è GET /settings: le impostazioni dell'anno per il primo
// istituto (nil se l'anno non è configurato).
func (s *Service) YearSettings(ctx context.Context, db tenantdb.DBTX, year string) (*Settings, error) {
	if _, err := ValidateYear(year); err != nil {
		return nil, err
	}
	q := tenantdb.New(db)
	inst, err := firstInstituteID(ctx, q)
	if err != nil {
		return nil, err
	}
	r, err := optional(q.MoAdmSettingsOf(ctx, tenantdb.MoAdmSettingsOfParams{AcademicYear: year, InstituteID: inst}))
	if err != nil || r == nil {
		return nil, err
	}
	return newSettings(*r), nil
}

// ---------------------------------------------------------------------------
// Impostazioni come oggetto JavaScript
// ---------------------------------------------------------------------------

// settingsDateFields sono le date delle impostazioni, nell'ordine del modello.
var settingsDateFields = []string{
	"academicYearStart", "academicYearEnd", "lessonsStartDate", "lessonsEndDate",
	"submissionWindowStart", "submissionWindowEnd",
}

// settingsObject è settings.toJSON() come oggetto JavaScript (per le fusioni
// { ...target.toJSON(), ...values }).
func settingsObject(st *Settings) *Object {
	var maxDay, breakAfter, breakMin any
	if st.MaxHoursPerDay != nil {
		maxDay = *st.MaxHoursPerDay
	}
	if st.DailyBreakAfterHours != nil {
		breakAfter = *st.DailyBreakAfterHours
	}
	if st.DailyBreakMinutes != nil {
		breakMin = float64(*st.DailyBreakMinutes)
	}
	return NewObject(
		"instituteId", float64(st.InstituteID), "academicYear", st.AcademicYear, "status", st.Status,
		"academicYearStart", st.AcademicYearStart, "academicYearEnd", st.AcademicYearEnd,
		"lessonsStartDate", st.LessonsStartDate, "lessonsEndDate", st.LessonsEndDate,
		"submissionWindowStart", st.SubmissionWindowStart, "submissionWindowEnd", st.SubmissionWindowEnd,
		"minRequiredHours", st.MinRequiredHours, "maxAmendmentsPerYear", float64(st.MaxAmendmentsPerYear),
		"isActiveForTeachers", st.IsActiveForTeachers, "maxHoursPerDay", maxDay,
		"dailyBreakAfterHours", breakAfter, "dailyBreakMinutes", breakMin,
	)
}

// validateSettingsJS è validateSettings di academicYearConfig.js su un
// oggetto qualunque.
func validateSettingsJS(o *Object) error {
	y, _ := o.Get("academicYear")
	start, err := validateYearJS(y)
	if err != nil {
		return err
	}
	str := func(k string) string {
		v, _ := o.Get(k)
		s, _ := v.(string)
		return s
	}
	for _, f := range settingsDateFields {
		if v, _ := o.Get(f); !validISODate(v) {
			return fail("Data non valida: " + f)
		}
	}
	if str("academicYearStart") != fmt.Sprintf("%d-11-01", start) || str("academicYearEnd") != fmt.Sprintf("%d-10-31", start+1) {
		return fail("Il calendario deve andare dal 1 novembre al 31 ottobre dell'anno accademico")
	}
	if str("lessonsStartDate") < str("academicYearStart") || str("lessonsEndDate") > str("academicYearEnd") ||
		str("lessonsStartDate") > str("lessonsEndDate") {
		return fail("Il periodo delle lezioni deve essere ordinato e compreso nell'anno accademico")
	}
	if str("submissionWindowStart") > str("submissionWindowEnd") {
		return fail("La chiusura della compilazione deve seguire la sua apertura")
	}
	if v, _ := o.Get("minRequiredHours"); !finite(v) || v.(float64) < 0 {
		return fail("La soglia ore deve essere un numero non negativo")
	}
	return nil
}

// settingsValidators sono i validatori del modello MonteOreSettings per
// campo, nell'ordine degli attributi.
var settingsValidators = []struct {
	field string
	check func(v any) []FieldError
}{
	{"status", func(v any) []FieldError {
		switch jsString(v) {
		case YearDraft, YearPublished, YearArchived:
			return nil
		}
		return []FieldError{{Field: "status", Message: "Validation isIn on status failed"}}
	}},
	{"maxAmendmentsPerYear", func(v any) []FieldError {
		var out []FieldError
		if !seqMin(v, 0) {
			out = append(out, FieldError{Field: "maxAmendmentsPerYear", Message: "Validation min on maxAmendmentsPerYear failed"})
		}
		if !seqIsInt(v) {
			out = append(out, FieldError{Field: "maxAmendmentsPerYear", Message: "Validation isInt on maxAmendmentsPerYear failed"})
		}
		return out
	}},
	{"maxHoursPerDay", rangeValidator("maxHoursPerDay", 1, 24)},
	{"dailyBreakAfterHours", rangeValidator("dailyBreakAfterHours", 1, 24)},
	{"dailyBreakMinutes", rangeValidator("dailyBreakMinutes", 1, 480)},
}

func rangeValidator(field string, lo, hi float64) func(v any) []FieldError {
	return func(v any) []FieldError {
		var out []FieldError
		if !seqMin(v, lo) {
			out = append(out, FieldError{Field: field, Message: "Validation min on " + field + " failed"})
		}
		if !seqMax(v, hi) {
			out = append(out, FieldError{Field: field, Message: "Validation max on " + field + " failed"})
		}
		return out
	}
}

// notNullSettings sono gli attributi NOT NULL del modello, in ordine.
var notNullSettings = []string{
	"instituteId", "academicYear", "status", "academicYearStart", "academicYearEnd",
	"lessonsStartDate", "lessonsEndDate", "submissionWindowStart", "submissionWindowEnd",
	"minRequiredHours", "maxAmendmentsPerYear", "isActiveForTeachers",
}

const breakCoherenceMessage = "I campi 'dailyBreakAfterHours' e 'dailyBreakMinutes' devono essere entrambi vuoti o entrambi valorizzati"

// validateSettingsModel è la validazione di Sequelize del modello
// MonteOreSettings: violazioni NOT NULL e di tipo, poi il validatore del
// modello (breakConfigCoherence), poi i validatori dei campi in only (nil =
// tutti), nell'ordine in cui la 1.x li accumula.
func validateSettingsModel(o *Object, only map[string]bool) error {
	var errs []FieldError
	checked := func(f string) bool { return only == nil || only[f] }
	for _, f := range notNullSettings {
		if !checked(f) {
			continue
		}
		if v, ok := o.Get(f); !ok || v == nil {
			errs = append(errs, FieldError{Field: f, Message: "MonteOreSettings." + f + " cannot be null"})
		}
		if f == "academicYear" || f == "status" {
			if v, _ := o.Get(f); jsObjectLike(v) {
				errs = append(errs, FieldError{Field: f, Message: f + " cannot be an array or an object"})
			}
		}
	}
	a, _ := o.Get("dailyBreakAfterHours")
	b, _ := o.Get("dailyBreakMinutes")
	if (a == nil) != (b == nil) {
		errs = append(errs, FieldError{Field: "breakConfigCoherence", Message: breakCoherenceMessage})
	}
	for _, sv := range settingsValidators {
		if !checked(sv.field) {
			continue
		}
		if v, _ := o.Get(sv.field); v != nil {
			errs = append(errs, sv.check(v)...)
		}
	}
	if len(errs) > 0 {
		return validationError(errs...)
	}
	return nil
}

// settingsParams converte le impostazioni (già validate) nelle colonne.
type settingsValues struct {
	dates                [6]time.Time
	minHours             float64
	maxAmendments        int32
	maxDay, breakAfter   *float64
	breakMinutes         *int32
	academicYear, status string
	instituteID          int32
}

func settingsColumns(o *Object) (settingsValues, error) {
	var out settingsValues
	for i, f := range settingsDateFields {
		v, _ := o.Get(f)
		s, _ := v.(string)
		t, ok := parseDay(s)
		if !ok {
			return out, fmt.Errorf("monteore: data %s non valida %v", f, v)
		}
		out.dates[i] = t
	}
	num := func(k string) (float64, bool, error) {
		v, _ := o.Get(k)
		if v == nil {
			return 0, false, nil
		}
		f, ok := numberColumn(v)
		if !ok {
			return 0, false, fmt.Errorf("monteore: %s non numerico %v", k, v)
		}
		return f, true, nil
	}
	var err error
	var ok bool
	if out.minHours, _, err = num("minRequiredHours"); err != nil {
		return out, err
	}
	f, ok, err := num("maxAmendmentsPerYear")
	if err != nil {
		return out, err
	}
	if !ok || math.Abs(f) > math.MaxInt32 {
		return out, fmt.Errorf("monteore: maxAmendmentsPerYear non valido")
	}
	out.maxAmendments = int32(f)
	if f, ok, err = num("maxHoursPerDay"); err != nil {
		return out, err
	} else if ok {
		out.maxDay = ptr(f)
	}
	if f, ok, err = num("dailyBreakAfterHours"); err != nil {
		return out, err
	} else if ok {
		out.breakAfter = ptr(f)
	}
	if f, ok, err = num("dailyBreakMinutes"); err != nil {
		return out, err
	} else if ok {
		// PostgreSQL arrotonda un numerico scritto in una colonna integer.
		r := math.Round(f)
		if math.Abs(r) > math.MaxInt32 {
			return out, fmt.Errorf("monteore: dailyBreakMinutes fuori intervallo")
		}
		out.breakMinutes = ptr(int32(r))
	}
	y, _ := o.Get("academicYear")
	out.academicYear, _ = y.(string)
	st, _ := o.Get("status")
	out.status, _ = st.(string)
	inst, _ := o.Get("instituteId")
	if fi, ok := inst.(float64); ok {
		out.instituteID = int32(fi)
	}
	return out, nil
}

// ---------------------------------------------------------------------------
// PUT /settings
// ---------------------------------------------------------------------------

// sanitizeSettings è sanitizeSettings di routes/monteOre/settings.js: i
// campi presenti nel corpo, normalizzati.
func sanitizeSettings(body map[string]json.RawMessage) *Object {
	out := NewObject()
	for _, f := range settingsDateFields {
		if v, ok := rawField(body[f]); ok {
			if truthy(v) {
				out.Set(f, jsSlice(jsString(v), 10))
			} else {
				out.Set(f, nil)
			}
		}
	}
	if v, ok := rawField(body["minRequiredHours"]); ok {
		out.Set("minRequiredHours", jsToNumber(v))
	}
	if v, ok := rawField(body["maxAmendmentsPerYear"]); ok {
		out.Set("maxAmendmentsPerYear", jsToNumber(v))
	}
	nullable := func(k string, integer bool) {
		v, ok := rawField(body[k])
		if !ok {
			return
		}
		if v == nil || v == "" {
			out.Set(k, nil)
			return
		}
		n := jsToNumber(v)
		if integer {
			n = jsParseInt(v)
		}
		if math.IsNaN(n) || math.IsInf(n, 0) {
			out.Set(k, nil)
			return
		}
		out.Set(k, n)
	}
	nullable("maxHoursPerDay", false)
	nullable("dailyBreakAfterHours", false)
	nullable("dailyBreakMinutes", true)
	return out
}

// SettingsResult è l'esito di PUT /settings: Settings è la riga scritta;
// Created dice se l'anno è stato creato (l'ordine delle chiavi di un
// oggetto appena creato da Sequelize segue i default del modello).
type SettingsResult struct {
	Settings *Settings
	Created  bool
}

// PutSettings è PUT /settings: crea l'anno (bootstrap con le impostazioni
// del corpo) o ne aggiorna le impostazioni, dentro l'aggiornamento del
// calendario con conferma d'impatto. Gli errori dei validatori del modello
// hanno Details (la rotta li rende INVALID_SETTINGS).
func (s *Service) PutSettings(ctx context.Context, db DB, year string, actor auth.User, body map[string]json.RawMessage, confirm bool) (SettingsResult, error) {
	if _, err := ValidateYear(year); err != nil {
		return SettingsResult{}, err
	}
	inst, err := firstInstituteID(ctx, tenantdb.New(db))
	if err != nil {
		return SettingsResult{}, err
	}
	var out SettingsResult
	err = s.updateCalendar(ctx, db, year, actor, confirm, func(ctx context.Context, tx pgx.Tx, q *tenantdb.Queries) error {
		target, err := optional(q.MoAdmSettingsOf(ctx, tenantdb.MoAdmSettingsOfParams{AcademicYear: year, InstituteID: inst}))
		if err != nil {
			return err
		}
		values := sanitizeSettings(body)
		if target == nil {
			opts := YearInput{}.options()
			opts.academicYear, opts.instituteID = year, &inst
			opts.settings, opts.settingsSet = values, true
			res, err := s.bootstrap(ctx, q, opts, false, false)
			if err != nil {
				return err
			}
			out = SettingsResult{Settings: res.Settings, Created: res.created}
			return nil
		}
		st := newSettings(*target)
		if st.Status == YearArchived {
			return newError(409, CodeAcademicYearArchived, "Anno archiviato: ripubblicalo prima di modificarlo")
		}
		merged := settingsObject(st)
		for _, k := range values.Keys() {
			v, _ := values.Get(k)
			merged.Set(k, v)
		}
		if err := validateSettingsJS(merged); err != nil {
			return err
		}
		saved, err := s.saveSettings(ctx, q, st, merged)
		if err != nil {
			return err
		}
		out = SettingsResult{Settings: saved}
		return nil
	})
	return out, err
}

// saveSettings è target.update(values): valida i campi cambiati e scrive la
// riga solo se qualcosa cambia (Sequelize non scrive un'istanza invariata).
func (s *Service) saveSettings(ctx context.Context, q *tenantdb.Queries, st *Settings, merged *Object) (*Settings, error) {
	current := settingsObject(st)
	changed := map[string]bool{}
	for _, k := range merged.Keys() {
		a, _ := merged.Get(k)
		b, _ := current.Get(k)
		if StringifyJS(a) != StringifyJS(b) || (isNaNValue(a) != isNaNValue(b)) {
			changed[k] = true
		}
	}
	if err := validateSettingsModel(merged, changed); err != nil {
		return nil, err
	}
	if len(changed) == 0 {
		return st, nil
	}
	v, err := settingsColumns(merged)
	if err != nil {
		return nil, err
	}
	active, _ := merged.Get("isActiveForTeachers")
	isActive, _ := active.(bool)
	row, err := q.MoAdmSaveSettings(ctx, tenantdb.MoAdmSaveSettingsParams{
		AcademicYearStart: v.dates[0], AcademicYearEnd: v.dates[1], LessonsStartDate: v.dates[2],
		LessonsEndDate: v.dates[3], SubmissionWindowStart: v.dates[4], SubmissionWindowEnd: v.dates[5],
		MinRequiredHours: v.minHours, MaxAmendmentsPerYear: v.maxAmendments, MaxHoursPerDay: v.maxDay,
		DailyBreakAfterHours: v.breakAfter, DailyBreakMinutes: v.breakMinutes, Status: v.status,
		IsActiveForTeachers: isActive, Now: s.now(), ID: st.ID,
	})
	if err != nil {
		return nil, err
	}
	return newSettings(row), nil
}

func isNaNValue(v any) bool {
	f, ok := v.(float64)
	return ok && math.IsNaN(f)
}

// ---------------------------------------------------------------------------
// Anteprima e creazione dell'anno (academicYearBootstrap.js)
// ---------------------------------------------------------------------------

// YearInput è il corpo di POST /academic-years e /academic-years/preview
// (academicYearInput della 1.x): nil = campo assente.
type YearInput struct {
	AcademicYear     json.RawMessage
	Mode             json.RawMessage
	PreviousYear     json.RawMessage
	CopyRules        json.RawMessage
	CopyCalendar     json.RawMessage
	CopyCustom       json.RawMessage
	CopyExamSessions json.RawMessage
	Settings         json.RawMessage
	Publish          json.RawMessage
}

// yearInput sono le opzioni di previewAcademicYear/bootstrapAcademicYear con
// i default della 1.x già applicati ai campi assenti.
type yearInput struct {
	academicYear                                  any
	instituteID                                   *int32
	mode, previousYear                            any
	copyRules, copyCalendar, copyCustom, copyExam any
	settings                                      any
	settingsSet                                   bool
	publish                                       any
}

func (in YearInput) options() yearInput {
	get := func(raw json.RawMessage, def any) any {
		if v, ok := rawField(raw); ok {
			return v
		}
		return def
	}
	o := yearInput{
		academicYear: get(in.AcademicYear, nil),
		mode:         get(in.Mode, "default"),
		previousYear: get(in.PreviousYear, nil),
		copyRules:    get(in.CopyRules, true),
		copyCalendar: get(in.CopyCalendar, true),
		copyCustom:   get(in.CopyCustom, true),
		copyExam:     get(in.CopyExamSessions, true),
		publish:      get(in.Publish, nil),
	}
	if v, ok := rawField(in.Settings); ok {
		o.settings, o.settingsSet = v, true
	}
	return o
}

// SuspensionDraft è una sospensione dell'anteprima.
type SuspensionDraft struct {
	Name     string  `json:"name"`
	DateFrom string  `json:"dateFrom"`
	DateTo   string  `json:"dateTo"`
	Kind     string  `json:"kind"`
	Category string  `json:"category"`
	Notes    *string `json:"notes"`
}

// YearPreview è la risposta di POST /academic-years/preview.
type YearPreview struct {
	Settings      *Object           `json:"settings"`
	Suspensions   []SuspensionDraft `json:"suspensions"`
	Warnings      []string          `json:"warnings"`
	AvailableDays [7]int            `json:"availableDays"`
}

// defaultHolidaysFor è defaultHolidaysFor: le festività deterministiche
// dell'anno "Y/Y+1".
func defaultHolidaysFor(start int) []SuspensionDraft {
	y, y1 := start, start+1
	iso := func(year, month, day int) string {
		return time.Date(year, time.Month(month), day, 0, 0, 0, 0, time.UTC).Format(dateLayout)
	}
	e := ComputeEaster(y1)
	easter := time.Date(e.Year, time.Month(e.Month), e.Day, 0, 0, 0, 0, time.UTC)
	h := func(name, from, to, kind string) SuspensionDraft {
		return SuspensionDraft{Name: name, DateFrom: from, DateTo: to, Kind: kind, Category: "holiday"}
	}
	return []SuspensionDraft{
		h("Immacolata", iso(y, 12, 8), iso(y, 12, 8), "partial"),
		h("Vacanze di Natale", iso(y, 12, 24), iso(y1, 1, 6), "full_week"),
		h("Vacanze di Pasqua", easter.AddDate(0, 0, -2).Format(dateLayout), easter.AddDate(0, 0, 2).Format(dateLayout), "full_week"),
		h("Festa della Liberazione", iso(y1, 4, 25), iso(y1, 4, 25), "partial"),
		h("Festa dei Lavoratori", iso(y1, 5, 1), iso(y1, 5, 1), "partial"),
		h("Festa della Repubblica", iso(y1, 6, 2), iso(y1, 6, 2), "partial"),
	}
}

// copyWarning è l'avviso dell'anteprima copiata dall'anno precedente.
const copyWarning = "Le date copiate mantengono giorno e mese, non il giorno della settimana. Il 29 febbraio diventa 28 febbraio negli anni non bisestili. Verifica ponti e sessioni."

// defaultSettingsObject è { instituteId, academicYear,
// ...defaultSettingsFor(year), status: 'draft' }.
func defaultSettingsObject(instituteID int32, year string) (*Object, error) {
	d, err := DefaultSettingsFor(year)
	if err != nil {
		return nil, err
	}
	return NewObject(
		"instituteId", float64(instituteID), "academicYear", year,
		"academicYearStart", d.AcademicYearStart, "academicYearEnd", d.AcademicYearEnd,
		"lessonsStartDate", d.LessonsStartDate, "lessonsEndDate", d.LessonsEndDate,
		"submissionWindowStart", d.SubmissionWindowStart, "submissionWindowEnd", d.SubmissionWindowEnd,
		"minRequiredHours", d.MinRequiredHours, "maxAmendmentsPerYear", float64(d.MaxAmendmentsPerYear),
		"maxHoursPerDay", nil, "dailyBreakAfterHours", nil, "dailyBreakMinutes", nil,
		"status", YearDraft,
	), nil
}

// overrideFields sono le chiavi di defaultSettingsFor (impostazioni che il
// corpo può sovrascrivere).
var overrideFields = []string{
	"academicYearStart", "academicYearEnd", "lessonsStartDate", "lessonsEndDate",
	"submissionWindowStart", "submissionWindowEnd", "minRequiredHours", "maxAmendmentsPerYear",
	"maxHoursPerDay", "dailyBreakAfterHours", "dailyBreakMinutes",
}

// PreviewAcademicYear è POST /academic-years/preview: impostazioni,
// sospensioni, avvisi e giorni disponibili dell'anno, senza scrivere.
func (s *Service) PreviewAcademicYear(ctx context.Context, db tenantdb.DBTX, in YearInput) (YearPreview, error) {
	return s.preview(ctx, tenantdb.New(db), in.options())
}

// preview è previewAcademicYear.
func (s *Service) preview(ctx context.Context, q *tenantdb.Queries, in yearInput) (YearPreview, error) {
	target, err := validateYearJS(in.academicYear)
	if err != nil {
		return YearPreview{}, err
	}
	year := in.academicYear.(string)
	overrides, isObj := in.settings.(*Object)
	if !in.settingsSet {
		overrides, isObj = NewObject(), true
	}
	if !isObj {
		return YearPreview{}, fail("Impostazioni non valide")
	}
	for _, opt := range []any{in.copyRules, in.copyCalendar, in.copyCustom, in.copyExam} {
		if _, ok := opt.(bool); !ok {
			return YearPreview{}, fail("Le opzioni di copia devono essere booleane")
		}
	}
	mode, _ := in.mode.(string)
	if mode != "default" && mode != "from_previous" {
		return YearPreview{}, fail("Origine dati non valida")
	}
	inst := int32(0)
	if in.instituteID != nil && *in.instituteID != 0 {
		inst = *in.instituteID
	} else if inst, err = firstInstituteID(ctx, q); err != nil {
		return YearPreview{}, err
	}
	settings, err := defaultSettingsObject(inst, year)
	if err != nil {
		return YearPreview{}, err
	}
	suspensions := defaultHolidaysFor(target)
	res := YearPreview{Warnings: []string{}}
	if mode == "from_previous" {
		source, err := validateYearJS(in.previousYear)
		if err != nil {
			return YearPreview{}, err
		}
		if source >= target {
			return YearPreview{}, fail("Scegli un anno sorgente precedente all'anno da creare")
		}
		prev := in.previousYear.(string)
		src, err := optional(q.MoAdmSettingsOf(ctx, tenantdb.MoAdmSettingsOfParams{AcademicYear: prev, InstituteID: inst}))
		if err != nil {
			return YearPreview{}, err
		}
		if src == nil {
			return YearPreview{}, fail("Anno sorgente non trovato")
		}
		delta := target - source
		shift := func(t time.Time) string {
			out, _ := shiftYears(day(t), delta)
			return out
		}
		if in.copyRules.(bool) {
			sv := settingsObject(newSettings(*src))
			for _, f := range []string{"minRequiredHours", "maxAmendmentsPerYear", "maxHoursPerDay", "dailyBreakAfterHours", "dailyBreakMinutes"} {
				v, _ := sv.Get(f)
				settings.Set(f, v)
			}
		}
		if in.copyCalendar.(bool) {
			settings.Set("lessonsStartDate", shift(src.LessonsStartDate))
			settings.Set("lessonsEndDate", shift(src.LessonsEndDate))
			settings.Set("submissionWindowStart", shift(src.SubmissionWindowStart))
			settings.Set("submissionWindowEnd", shift(src.SubmissionWindowEnd))
		}
		cats := map[string]bool{"custom": in.copyCustom.(bool), "exam_session": in.copyExam.(bool)}
		if cats["custom"] || cats["exam_session"] {
			rows, err := q.MoAdmSuspensionsOfInstitute(ctx, tenantdb.MoAdmSuspensionsOfInstituteParams{InstituteID: inst, AcademicYear: prev})
			if err != nil {
				return YearPreview{}, err
			}
			for _, r := range rows {
				if !cats[string(r.Category)] {
					continue
				}
				suspensions = append(suspensions, SuspensionDraft{
					Name: r.Name, DateFrom: shift(r.DateFrom), DateTo: shift(r.DateTo),
					Kind: string(r.Kind), Category: string(r.Category), Notes: r.Notes,
				})
			}
		}
		res.Warnings = append(res.Warnings, copyWarning)
	}
	for _, f := range overrideFields {
		if v, ok := overrides.Get(f); ok {
			settings.Set(f, v)
		}
	}
	if err := validateSettingsJS(settings); err != nil {
		return YearPreview{}, err
	}
	withActive := settings.Clone()
	withActive.Set("isActiveForTeachers", false)
	if err := validateSettingsModel(withActive, nil); err != nil {
		return YearPreview{}, err
	}
	str := func(k string) string {
		v, _ := settings.Get(k)
		return v.(string)
	}
	for _, r := range suspensions {
		if r.DateFrom < str("academicYearStart") || r.DateTo > str("academicYearEnd") || r.DateFrom > r.DateTo {
			return YearPreview{}, fail("Sospensione fuori anno: " + r.Name)
		}
	}
	var overlaps []string
	for i := range suspensions {
		for j := i + 1; j < len(suspensions); j++ {
			if suspensions[i].DateFrom <= suspensions[j].DateTo && suspensions[j].DateFrom <= suspensions[i].DateTo {
				overlaps = append(overlaps, suspensions[i].Name+" / "+suspensions[j].Name)
			}
		}
	}
	if len(overlaps) > 0 {
		res.Warnings = append(res.Warnings, "Sospensioni sovrapposte: "+strings.Join(overlaps, ", "))
	}
	from, _ := parseDay(str("lessonsStartDate"))
	end := str("lessonsEndDate")
	for d := from; d.Format(dateLayout) <= end; d = d.AddDate(0, 0, 1) {
		date := d.Format(dateLayout)
		covered := false
		for _, su := range suspensions {
			if date >= su.DateFrom && date <= su.DateTo {
				covered = true
				break
			}
		}
		if !covered {
			res.AvailableDays[d.Weekday()]++
		}
	}
	res.Settings, res.Suspensions = settings, suspensions
	return res, nil
}

// BootstrapResult è la risposta di POST /academic-years.
type BootstrapResult struct {
	Settings           *Settings `json:"settings"`
	SuspensionsCreated int       `json:"suspensionsCreated"`
	SuspensionsSkipped int       `json:"suspensionsSkipped"`
	created            bool
}

// Created dice se le impostazioni sono state create ora.
func (r BootstrapResult) Created() bool { return r.created }

// CreateAcademicYear è POST /academic-years: crea (o, con overwrite,
// riallinea) impostazioni e festività dell'anno dentro l'aggiornamento del
// calendario con conferma d'impatto.
func (s *Service) CreateAcademicYear(ctx context.Context, db DB, actor auth.User, in YearInput, overwrite, confirm bool) (BootstrapResult, error) {
	opts := in.options()
	if _, err := validateYearJS(opts.academicYear); err != nil {
		return BootstrapResult{}, err
	}
	year := opts.academicYear.(string)
	var out BootstrapResult
	err := s.updateCalendar(ctx, db, year, actor, confirm, func(ctx context.Context, _ pgx.Tx, q *tenantdb.Queries) error {
		var err error
		out, err = s.bootstrap(ctx, q, opts, overwrite, true)
		return err
	})
	return out, err
}

// bootstrap è bootstrapAcademicYear nella transazione del chiamante.
// publishOpt dice se l'opzione publish arriva dal corpo (solo
// POST /academic-years).
func (s *Service) bootstrap(ctx context.Context, q *tenantdb.Queries, in yearInput, overwrite, publishOpt bool) (BootstrapResult, error) {
	if _, err := validateYearJS(in.academicYear); err != nil {
		return BootstrapResult{}, err
	}
	year := in.academicYear.(string)
	var inst int32
	if in.instituteID != nil && *in.instituteID != 0 {
		inst = *in.instituteID
	} else {
		var err error
		if inst, err = firstInstituteID(ctx, q); err != nil {
			return BootstrapResult{}, err
		}
	}
	// Serializza creazioni concorrenti dello stesso istituto.
	if _, err := q.MoAdmLockInstitute(ctx, inst); err != nil {
		return BootstrapResult{}, err
	}
	existing, err := optional(q.MoAdmSettingsOf(ctx, tenantdb.MoAdmSettingsOfParams{AcademicYear: year, InstituteID: inst}))
	if err != nil {
		return BootstrapResult{}, err
	}
	if existing != nil && !overwrite {
		n, err := q.MoAdmCountSuspensions(ctx, tenantdb.MoAdmCountSuspensionsParams{InstituteID: inst, AcademicYear: year})
		if err != nil {
			return BootstrapResult{}, err
		}
		return BootstrapResult{Settings: newSettings(*existing), SuspensionsSkipped: int(n)}, nil
	}
	if existing != nil && existing.Status == YearArchived {
		return BootstrapResult{}, fail("Anno archiviato: ripubblicalo prima di modificarlo")
	}
	in.instituteID = &inst
	plan, err := s.preview(ctx, q, in)
	if err != nil {
		return BootstrapResult{}, err
	}
	out := BootstrapResult{}
	if existing != nil {
		st := newSettings(*existing)
		merged := settingsObject(st)
		for _, k := range plan.Settings.Keys() {
			if k == "status" {
				continue
			}
			v, _ := plan.Settings.Get(k)
			merged.Set(k, v)
		}
		if out.Settings, err = s.saveSettings(ctx, q, st, merged); err != nil {
			return BootstrapResult{}, err
		}
	} else {
		status := YearDraft
		if publishOpt && in.publish == true {
			status = YearPublished
		}
		v, err := settingsColumns(plan.Settings)
		if err != nil {
			return BootstrapResult{}, err
		}
		row, err := q.MoAdmInsertSettings(ctx, tenantdb.MoAdmInsertSettingsParams{
			InstituteID: inst, AcademicYear: year, Status: status,
			AcademicYearStart: v.dates[0], AcademicYearEnd: v.dates[1], LessonsStartDate: v.dates[2],
			LessonsEndDate: v.dates[3], SubmissionWindowStart: v.dates[4], SubmissionWindowEnd: v.dates[5],
			MinRequiredHours: v.minHours, MaxAmendmentsPerYear: v.maxAmendments, MaxHoursPerDay: v.maxDay,
			DailyBreakAfterHours: v.breakAfter, DailyBreakMinutes: v.breakMinutes, Now: s.now(),
		})
		if err != nil {
			return BootstrapResult{}, err
		}
		out.Settings, out.created = newSettings(row), true
	}
	rows, err := q.MoAdmSuspensionsOfInstitute(ctx, tenantdb.MoAdmSuspensionsOfInstituteParams{InstituteID: inst, AcademicYear: year})
	if err != nil {
		return BootstrapResult{}, err
	}
	norm := func(n string) string { return strings.ToLower(jsTrim(n)) }
	for _, sd := range plan.Suspensions {
		idx := -1
		for i, r := range rows {
			if string(r.Category) == sd.Category && norm(r.Name) == norm(sd.Name) &&
				(sd.Category == "holiday" || (day(r.DateFrom) == sd.DateFrom && day(r.DateTo) == sd.DateTo)) {
				idx = i
				break
			}
		}
		from, _ := parseDay(sd.DateFrom)
		to, _ := parseDay(sd.DateTo)
		if idx >= 0 {
			r := rows[idx]
			if r.Name != sd.Name || day(r.DateFrom) != sd.DateFrom || day(r.DateTo) != sd.DateTo ||
				string(r.Kind) != sd.Kind || string(r.Category) != sd.Category || !eqPtr(r.Notes, sd.Notes) {
				saved, err := q.MoAdmSaveSuspension(ctx, tenantdb.MoAdmSaveSuspensionParams{
					Name: sd.Name, DateFrom: from, DateTo: to, Kind: tenantdb.EnumMonteOreSuspensionsKind(sd.Kind),
					Category: tenantdb.EnumMonteOreSuspensionsCategory(sd.Category), Notes: sd.Notes,
					Now: s.now(), ID: r.ID,
				})
				if err != nil {
					return BootstrapResult{}, err
				}
				rows[idx] = saved
			}
			out.SuspensionsSkipped++
			continue
		}
		created, err := q.MoAdmInsertSuspension(ctx, tenantdb.MoAdmInsertSuspensionParams{
			InstituteID: inst, AcademicYear: year, Name: sd.Name, DateFrom: from, DateTo: to,
			Kind: tenantdb.EnumMonteOreSuspensionsKind(sd.Kind), Category: tenantdb.EnumMonteOreSuspensionsCategory(sd.Category),
			Notes: sd.Notes, Now: s.now(),
		})
		if err != nil {
			return BootstrapResult{}, err
		}
		rows = append(rows, created)
		out.SuspensionsCreated++
	}
	return out, nil
}

// ---------------------------------------------------------------------------
// Stato dell'anno e attivazione per i docenti
// ---------------------------------------------------------------------------

// SetYearStatus è POST /academic-years/:academicYear/status: pubblica
// (impostazioni complete) o archivia (solo anni passati) l'anno del primo
// istituto.
func (s *Service) SetYearStatus(ctx context.Context, db DB, year string, status any) (*Settings, error) {
	if _, err := ValidateYear(year); err != nil {
		return nil, err
	}
	st, _ := status.(string)
	if st != YearPublished && st != YearArchived {
		return nil, fail("Stato non valido")
	}
	inst, err := firstInstituteID(ctx, tenantdb.New(db))
	if err != nil {
		return nil, err
	}
	var out *Settings
	err = s.transact(ctx, db, func(tx pgx.Tx) error {
		q := tenantdb.New(tx)
		if _, err := q.MoAdmLockInstitute(ctx, inst); err != nil {
			return err
		}
		row, err := optional(q.MoAdmSettingsOfForUpdate(ctx, tenantdb.MoAdmSettingsOfForUpdateParams{AcademicYear: year, InstituteID: inst}))
		if err != nil {
			return err
		}
		if row == nil {
			return newError(404, CodeNotFound, "Anno non trovato")
		}
		target := newSettings(*row)
		if st == YearPublished {
			if err := validateSettingsJS(settingsObject(target)); err != nil {
				return err
			}
		} else {
			active, err := optional(q.MoActiveSettings(ctx))
			if err != nil {
				return err
			}
			var act *Settings
			if active != nil && active.InstituteId == inst {
				act = newSettings(*active)
			}
			it := s.Time(ctx)
			if AcademicYearPhase(year, it.ReferenceAcademicYear(act, it.now())) != "past" {
				return newError(409, CodeAcademicYearNotEnded, "Puoi archiviare solo gli anni accademici passati")
			}
		}
		next := settingsObject(target)
		next.Set("status", st)
		if st == YearArchived {
			next.Set("isActiveForTeachers", false)
		}
		out, err = s.saveSettings(ctx, q, target, next)
		return err
	})
	return out, err
}

// ActivateResult è la risposta di POST /academic-years/:y/activate-for-teachers.
type ActivateResult struct {
	Activated   *Settings `json:"activated"`
	Deactivated int64     `json:"deactivated"`
}

// Errori di activate-for-teachers scritti dalla rotta senza codice.
var (
	ErrInvalidYearParam = &Error{Status: 400, Message: "academicYear non valido"}
	ErrSettingsNotFound = &Error{Status: 404, Message: "Settings non trovati per questo AA"}
)

// ActivateForTeachers è POST /academic-years/:academicYear/activate-for-teachers:
// con active l'anno (pubblicato) diventa l'unico attivo per i docenti
// dell'istituto, senza toglie l'attivazione.
//
// Differenza voluta: riattivare l'anno già attivo lo lascia attivo. Nella
// 1.x l'update di massa lo disattiva e il save dell'istanza, ricaricata
// prima con il valore true, non scrive nulla: l'anno resta disattivato.
func (s *Service) ActivateForTeachers(ctx context.Context, db DB, year string, active bool) (ActivateResult, error) {
	if !yearRe.MatchString(year) {
		return ActivateResult{}, ErrInvalidYearParam
	}
	q := tenantdb.New(db)
	inst, err := firstInstituteID(ctx, q)
	if err != nil {
		return ActivateResult{}, err
	}
	row, err := optional(q.MoAdmSettingsOf(ctx, tenantdb.MoAdmSettingsOfParams{AcademicYear: year, InstituteID: inst}))
	if err != nil {
		return ActivateResult{}, err
	}
	if row == nil {
		return ActivateResult{}, ErrSettingsNotFound
	}
	notPublished := newError(409, CodeAcademicYearNotPublished, "Pubblica prima questo anno accademico")
	if active && row.Status != YearPublished {
		return ActivateResult{}, notPublished
	}
	var deactivated int64
	err = s.transact(ctx, db, func(tx pgx.Tx) error {
		tq := tenantdb.New(tx)
		if _, err := tq.MoAdmLockInstitute(ctx, inst); err != nil {
			return err
		}
		target, err := tq.MoAdmSettingsByID(ctx, row.ID)
		if err != nil {
			return err
		}
		if active && target.Status != YearPublished {
			return notPublished
		}
		var only *int32
		if !active {
			only = &target.ID
		}
		if deactivated, err = tq.MoAdmDeactivateForTeachers(ctx, tenantdb.MoAdmDeactivateForTeachersParams{
			Now: s.now(), InstituteID: target.InstituteId, OnlyID: only,
		}); err != nil {
			return err
		}
		if active {
			st := newSettings(target)
			next := settingsObject(st)
			next.Set("isActiveForTeachers", true)
			// Il confronto è con la riga già disattivata dall'update di massa.
			st.IsActiveForTeachers = false
			_, err = s.saveSettings(ctx, tq, st, next)
			return err
		}
		return nil
	})
	if err != nil {
		return ActivateResult{}, err
	}
	out := ActivateResult{Deactivated: deactivated}
	if active {
		fresh, err := q.MoAdmSettingsByID(ctx, row.ID)
		if err != nil {
			return ActivateResult{}, err
		}
		out.Activated = newSettings(fresh)
	}
	return out, nil
}
