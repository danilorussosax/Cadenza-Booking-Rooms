package loansapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/jsonx"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/loan"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// Families e Conditions sono i valori degli ENUM degli strumenti.
var (
	Families   = []string{"archi", "fiati_legni", "fiati_ottoni", "tastiere", "percussioni", "corde", "voce", "elettronica", "altro"}
	Conditions = []string{"ottimo", "buono", "discreto", "da_riparare", "fuori_uso"}
)

const msgInstrumentNotFound = loan.MsgInstrumentNotFound

// instrumentListJSON è un elemento di GET /api/instruments.
type instrumentListJSON struct {
	instrumentJSON
	CurrentLoanStatus    *string     `json:"currentLoanStatus"`
	CurrentLoanUntil     *jsonx.Date `json:"currentLoanUntil"`
	UserAllowedForFamily bool        `json:"userAllowedForFamily"`
}

// listInstruments è GET /api/instruments: filtri ?family (anche ripetuto),
// ?loanable=true|false, ?q (LIKE su nome, codice, marca, modello). Per ogni
// strumento lo stato del prestito che lo occupa e se l'utente può
// chiederlo (allowedCourseIds vuoto = tutti; gli admin sempre).
func (h *handlers) listInstruments(w http.ResponseWriter, r *http.Request) error {
	query := r.URL.Query()
	var p tenantdb.LoansInstrumentsListParams
	if fam := query["family"]; len(fam) > 1 || (len(fam) == 1 && fam[0] != "") {
		p.Families = fam
	}
	switch s, _ := queryString(r, "loanable"); s {
	case "true":
		v := true
		p.Loanable = &v
	case "false":
		v := false
		p.Loanable = &v
	}
	if s, ok := queryString(r, "q"); ok && s != "" {
		pattern := "%" + configkit.JSTrim(s) + "%"
		p.Q = &pattern
	}
	q, err := queries(r)
	if err != nil {
		return err
	}
	rows, err := q.LoansInstrumentsList(r.Context(), p)
	if err != nil {
		return err
	}
	active := map[int32]tenantdb.LoansOccupyingByInstrumentsRow{}
	if len(rows) > 0 {
		ids := make([]int32, len(rows))
		for i, row := range rows {
			ids[i] = row.ID
		}
		occ, err := q.LoansOccupyingByInstruments(r.Context(), ids)
		if err != nil {
			return err
		}
		for _, o := range occ {
			active[o.InstrumentId] = o // vince l'ultimo, come la Map della 1.x
		}
	}
	user := identity(r)
	out := make([]instrumentListJSON, len(rows))
	for i, row := range rows {
		item := instrumentListJSON{instrumentJSON: newInstrumentJSON(row), UserAllowedForFamily: allowedFor(user.IsAdmin(), user.CourseID, row.AllowedCourseIds)}
		if a, ok := active[row.ID]; ok {
			st := string(a.Status)
			d := jsonx.NewDate(a.ToDate)
			item.CurrentLoanStatus, item.CurrentLoanUntil = &st, &d
		}
		out[i] = item
	}
	return configkit.WriteJSON(w, http.StatusOK, map[string]any{"instruments": out})
}

// allowedFor è isAllowedFor della lista.
func allowedFor(admin bool, courseID *int64, raw []byte) bool {
	if admin {
		return true
	}
	allowed := loan.CourseIDs(raw)
	if len(allowed) == 0 {
		return true
	}
	return courseID != nil && slices.Contains(allowed, float64(*courseID))
}

// instrument è GET /api/instruments/{id}: lo strumento con gli ultimi 20
// prestiti (per data d'inizio) e i loro utenti.
func (h *handlers) instrument(w http.ResponseWriter, r *http.Request) error {
	q, err := queries(r)
	if err != nil {
		return err
	}
	id := configkit.PathInt32(r, "id")
	row, err := q.LoansInstrumentByID(r.Context(), id)
	if errors.Is(err, pgx.ErrNoRows) {
		return notFound(msgInstrumentNotFound)
	}
	if err != nil {
		return err
	}
	loans, err := q.LoansByInstrument(r.Context(), id)
	if err != nil {
		return err
	}
	rel, err := loadRelated(r.Context(), q, loans, false, true)
	if err != nil {
		return err
	}
	today := h.loans.Today(r.Context())
	list := make([]loanWithUserJSON, len(loans))
	for i, l := range loans {
		uid := l.UserId
		list[i] = loanWithUserJSON{loanJSON: newLoanJSON(l, today), User: rel.user(&uid)}
	}
	return configkit.WriteJSON(w, http.StatusOK, map[string]any{"instrument": struct {
		instrumentJSON
		Loans []loanWithUserJSON `json:"loans"`
	}{newInstrumentJSON(row), list}})
}

// ---------------------------------------------------------------------------
// Valori dei campi (Sequelize)
// ---------------------------------------------------------------------------

// fieldError è un errore di validazione di Sequelize ({ field, message }
// in details di VALIDATION_FAILED).
type fieldError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

func sequelizeFailed(errs []fieldError) error {
	return apierror.New(apierror.CodeValidationFailed, "Validazione fallita", apierror.WithDetails(errs))
}

// fields raccoglie i valori di uno strumento dal corpo, con gli errori di
// validazione di Sequelize nell'ordine degli attributi del modello.
type fields struct {
	row  tenantdb.Instrument
	errs []fieldError
}

func (f *fields) fail(field, msg string) { f.errs = append(f.errs, fieldError{field, msg}) }

// text legge una colonna STRING/TEXT: null ammesso se nullable, numeri e
// booleani convertiti in testo, liste e oggetti rifiutati.
func (f *fields) text(field string, raw json.RawMessage, nullable bool) (*string, bool) {
	switch configkit.KindOf(raw) {
	case configkit.KindNull:
		if !nullable {
			f.fail(field, "Instrument."+field+" cannot be null")
			return nil, false
		}
		return nil, true
	case configkit.KindArray, configkit.KindObject:
		f.fail(field, field+" cannot be an array or an object")
		return nil, false
	}
	s := configkit.ToString(raw)
	return &s, true
}

// enum legge una colonna ENUM (NOT NULL): un valore fuori dall'elenco, che
// la 1.x manda a PostgreSQL (500), qui è un errore di validazione.
func (f *fields) enum(field string, raw json.RawMessage, allowed []string) (string, bool) {
	if configkit.KindOf(raw) == configkit.KindNull {
		f.fail(field, "Instrument."+field+" cannot be null")
		return "", false
	}
	s, ok := configkit.StringOf(raw)
	if !ok || !slices.Contains(allowed, s) {
		f.fail(field, "Valore non valido per "+field)
		return "", false
	}
	return s, true
}

// boolean legge isLoanable come BOOLEAN._sanitize più l'input di
// PostgreSQL: true/false, 1/0, "true"/"false", "1"/"0".
func (f *fields) boolean(field string, raw json.RawMessage) (bool, bool) {
	switch configkit.KindOf(raw) {
	case configkit.KindNull:
		f.fail(field, "Instrument."+field+" cannot be null")
		return false, false
	case configkit.KindBool:
		b, _ := configkit.BoolOf(raw)
		return b, true
	}
	switch configkit.ToString(raw) {
	case "true", "1":
		return true, true
	case "false", "0":
		return false, true
	}
	f.fail(field, "Valore non valido per "+field)
	return false, false
}

// limits sono le lunghezze delle colonne varchar.
var limits = map[string]int{"code": 50, "name": 200, "brand": 120, "model": 120, "serialNumber": 120}

func (f *fields) checkLength(field string, s *string) {
	if n, ok := limits[field]; ok && s != nil && len([]rune(*s)) > n {
		f.fail(field, "Valore troppo lungo per "+field)
	}
}

// apply scrive su f.row i campi presenti nel corpo (keys nell'ordine degli
// attributi del modello).
func (f *fields) apply(b configkit.Body, keys []string) {
	for _, k := range keys {
		raw, ok := b[k]
		if !ok {
			continue
		}
		switch k {
		case "code", "brand", "model", "serialNumber", "notes":
			s, ok := f.text(k, raw, true)
			if !ok {
				continue
			}
			f.checkLength(k, s)
			switch k {
			case "code":
				f.row.Code = s
			case "brand":
				f.row.Brand = s
			case "model":
				f.row.Model = s
			case "serialNumber":
				f.row.SerialNumber = s
			case "notes":
				f.row.Notes = s
			}
		case "name":
			if s, ok := f.text(k, raw, false); ok {
				f.checkLength(k, s)
				f.row.Name = *s
			}
		case "family":
			if s, ok := f.enum(k, raw, Families); ok {
				f.row.Family = tenantdb.EnumInstrumentsFamily(s)
			}
		case "condition":
			if s, ok := f.enum(k, raw, Conditions); ok {
				f.row.Condition = tenantdb.EnumInstrumentsCondition(s)
			}
		case "isLoanable":
			if v, ok := f.boolean(k, raw); ok {
				f.row.IsLoanable = v
			}
		case "allowedCourseIds":
			if configkit.KindOf(raw) == configkit.KindNull {
				f.fail(k, "Instrument.allowedCourseIds cannot be null")
				continue
			}
			f.row.AllowedCourseIds = configkit.RawJSON(raw)
		}
	}
}

// modelOrder sono gli attributi scrivibili nell'ordine del modello.
var modelOrder = []string{"code", "name", "family", "brand", "model", "serialNumber", "condition", "isLoanable", "allowedCourseIds", "notes"}

// isUniqueCode dice se err è la violazione dell'unicità del codice.
func isUniqueCode(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "23505"
}

func codeDuplicate() error {
	return apierror.New(apierror.CodeInstrumentCodeDuplicate, "Codice strumento già usato", apierror.WithStatus(http.StatusConflict))
}

// ---------------------------------------------------------------------------
// Scritture
// ---------------------------------------------------------------------------

// createInstrument è POST /api/instruments: validatori di express-validator
// (name non vuoto e trim, family nell'elenco, code trim, isLoanable
// booleano), codice già usato → 409, poi Instrument.create.
func (h *handlers) createInstrument(w http.ResponseWriter, r *http.Request) error {
	b, err := configkit.ReadBody(w, r)
	if err != nil {
		return err
	}
	v := configkit.Validation{Location: "body"}
	v.Standard(b, "name", configkit.Required, configkit.NotEmpty)
	v.Standard(b, "family", configkit.Optional, configkit.IsIn(Families...))
	v.Standard(b, "isLoanable", configkit.Optional, configkit.IsBoolean)
	if v.Failed() {
		return apierror.New(apierror.CodeValidationFailed, "Validazione fallita", apierror.WithDetails(v.Errors))
	}
	// Sanitizer trim(): name sempre, code se non null.
	trimmed := func(k string) {
		raw := b[k]
		if k == "code" && configkit.Nullish(raw) {
			return
		}
		if _, isArr := configkit.Items(raw); isArr {
			return
		}
		b[k] = configkit.JSON(configkit.JSTrim(configkit.ValidatorString(raw)))
	}
	trimmed("name")
	trimmed("code")
	if !configkit.Truthy(b["family"]) {
		b["family"] = configkit.JSON("altro")
	}

	f := fields{row: tenantdb.Instrument{Condition: "buono", IsLoanable: true, AllowedCourseIds: []byte("[]")}}
	f.apply(b, modelOrder)
	if len(f.errs) > 0 {
		return sequelizeFailed(f.errs)
	}
	q, err := queries(r)
	if err != nil {
		return err
	}
	if configkit.Truthy(b["code"]) {
		taken, err := q.LoansInstrumentCodeTaken(r.Context(), f.row.Code)
		if err != nil {
			return err
		}
		if taken {
			return codeDuplicate()
		}
	}
	row, err := q.LoansInstrumentInsert(r.Context(), tenantdb.LoansInstrumentInsertParams{
		Code: f.row.Code, Name: f.row.Name, Family: string(f.row.Family), Brand: f.row.Brand, Model: f.row.Model,
		SerialNumber: f.row.SerialNumber, Condition: string(f.row.Condition), IsLoanable: f.row.IsLoanable,
		AllowedCourseIds: f.row.AllowedCourseIds, Notes: f.row.Notes, Now: h.loans.Now(),
	})
	if isUniqueCode(err) {
		return codeDuplicate()
	}
	if err != nil {
		return err
	}
	return configkit.WriteJSON(w, http.StatusCreated, map[string]any{"instrument": newInstrumentJSON(row)})
}

// updateInstrument è PUT /api/instruments/{id}: i soli campi ammessi
// presenti nel corpo; allowedCourseIds ripulito (interi positivi unici).
// Senza modifiche nessuna scrittura (updatedAt invariato).
func (h *handlers) updateInstrument(w http.ResponseWriter, r *http.Request) error {
	b, err := configkit.ReadBody(w, r)
	if err != nil {
		return err
	}
	db, err := conn(r)
	if err != nil {
		return err
	}
	id := configkit.PathInt32(r, "id")
	var out tenantdb.Instrument
	err = runInTx(r, db, func(q *tenantdb.Queries) error {
		cur, err := q.LoansInstrumentForUpdate(r.Context(), id)
		if errors.Is(err, pgx.ErrNoRows) {
			return notFound(msgInstrumentNotFound)
		}
		if err != nil {
			return err
		}
		if raw, ok := b["allowedCourseIds"]; ok {
			b["allowedCourseIds"] = sanitizeCourseIDs(raw)
		}
		f := fields{row: cur}
		f.apply(b, modelOrder)
		if len(f.errs) > 0 {
			return sequelizeFailed(f.errs)
		}
		if instrumentEqual(cur, f.row) {
			out = cur
			return nil
		}
		out, err = q.LoansInstrumentUpdate(r.Context(), updateParams(f.row, h.loans.Now()))
		if isUniqueCode(err) {
			return codeDuplicate()
		}
		return err
	})
	if err != nil {
		return err
	}
	return configkit.WriteJSON(w, http.StatusOK, map[string]any{"instrument": newInstrumentJSON(out)})
}

// sanitizeCourseIDs: lista di interi positivi unici (Number() di ogni
// elemento), [] se non è una lista.
func sanitizeCourseIDs(raw json.RawMessage) json.RawMessage {
	out := []int64{}
	if items, ok := configkit.Items(raw); ok {
		for _, it := range items {
			f, ok := configkit.Number(it)
			if !ok || !configkit.IsIntegerNumber(f) || f <= 0 || f > 1<<53 {
				continue
			}
			if n := int64(f); !slices.Contains(out, n) {
				out = append(out, n)
			}
		}
	}
	return configkit.JSON(out)
}

func updateParams(row tenantdb.Instrument, now time.Time) tenantdb.LoansInstrumentUpdateParams {
	return tenantdb.LoansInstrumentUpdateParams{
		Code: row.Code, Name: row.Name, Family: string(row.Family), Brand: row.Brand, Model: row.Model,
		SerialNumber: row.SerialNumber, Condition: string(row.Condition), IsLoanable: row.IsLoanable,
		AllowedCourseIds: row.AllowedCourseIds, Notes: row.Notes, PhotoUrl: row.PhotoUrl, Now: now, ID: row.ID,
	}
}

func strEq(a, b *string) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

// instrumentEqual dice se i campi scrivibili coincidono (changed() di
// Sequelize; i JSON confrontati compattati).
func instrumentEqual(a, b tenantdb.Instrument) bool {
	return strEq(a.Code, b.Code) && a.Name == b.Name && a.Family == b.Family && strEq(a.Brand, b.Brand) &&
		strEq(a.Model, b.Model) && strEq(a.SerialNumber, b.SerialNumber) && a.Condition == b.Condition &&
		a.IsLoanable == b.IsLoanable && string(configkit.RawJSON(a.AllowedCourseIds)) == string(configkit.RawJSON(b.AllowedCourseIds)) &&
		strEq(a.Notes, b.Notes) && strEq(a.PhotoUrl, b.PhotoUrl)
}

// deleteInstrument è DELETE /api/instruments/{id}: cancellazione logica
// (i prestiti restano) e rimozione della foto.
func (h *handlers) deleteInstrument(w http.ResponseWriter, r *http.Request) error {
	q, err := queries(r)
	if err != nil {
		return err
	}
	id := configkit.PathInt32(r, "id")
	cur, err := q.LoansInstrumentByID(r.Context(), id)
	if errors.Is(err, pgx.ErrNoRows) {
		return notFound(msgInstrumentNotFound)
	}
	if err != nil {
		return err
	}
	if err := q.LoansInstrumentSoftDelete(r.Context(), tenantdb.LoansInstrumentSoftDeleteParams{Now: h.loans.Now(), ID: id}); err != nil {
		return err
	}
	h.removePhoto(r, cur.PhotoUrl)
	return configkit.WriteJSON(w, http.StatusOK, map[string]string{"message": "Strumento eliminato"})
}

// bulkIDs è `ids.map(Number).filter(Boolean)` della 1.x.
func bulkIDs(b configkit.Body) []float64 {
	items, ok := configkit.Items(b["ids"])
	if !ok {
		return nil
	}
	var out []float64
	for _, it := range items {
		if f, ok := configkit.Number(it); ok && f != 0 {
			out = append(out, f)
		}
	}
	return out
}

// bulkDelete è POST /api/instruments/bulk-delete: cancellazione logica dei
// prestiti e degli strumenti in una transazione, poi le foto.
func (h *handlers) bulkDelete(w http.ResponseWriter, r *http.Request) error {
	b, err := configkit.ReadBody(w, r)
	if err != nil {
		return err
	}
	ids := bulkIDs(b)
	if len(ids) == 0 {
		return apierror.HTTP(http.StatusBadRequest, "Nessun id fornito")
	}
	db, err := conn(r)
	if err != nil {
		return err
	}
	photos, err := tenantdb.New(db).LoansInstrumentsPhotos(r.Context(), ids)
	if err != nil {
		return err
	}
	var deleted, removedLoans int64
	err = runInTx(r, db, func(q *tenantdb.Queries) error {
		now := h.loans.Now()
		var err error
		if removedLoans, err = q.LoansLoansSoftDeleteByInstruments(r.Context(), tenantdb.LoansLoansSoftDeleteByInstrumentsParams{Now: now, Ids: ids}); err != nil {
			return err
		}
		deleted, err = q.LoansInstrumentsSoftDelete(r.Context(), tenantdb.LoansInstrumentsSoftDeleteParams{Now: now, Ids: ids})
		return err
	})
	if err != nil {
		return err
	}
	for _, p := range photos {
		h.removePhoto(r, p.PhotoUrl)
	}
	return configkit.WriteJSON(w, http.StatusOK, map[string]int64{"deleted": deleted, "removedLoans": removedLoans})
}

// bulkToggleLoanable è POST /api/instruments/bulk-toggle-loanable.
func (h *handlers) bulkToggleLoanable(w http.ResponseWriter, r *http.Request) error {
	b, err := configkit.ReadBody(w, r)
	if err != nil {
		return err
	}
	ids := bulkIDs(b)
	if len(ids) == 0 {
		return apierror.HTTP(http.StatusBadRequest, "Nessun id fornito")
	}
	loanable, ok := configkit.BoolOf(b["isLoanable"])
	if !ok {
		return apierror.New(apierror.CodeValidationFailed, "isLoanable richiesto")
	}
	q, err := queries(r)
	if err != nil {
		return err
	}
	n, err := q.LoansInstrumentsSetLoanable(r.Context(), tenantdb.LoansInstrumentsSetLoanableParams{IsLoanable: loanable, Now: h.loans.Now(), Ids: ids})
	if err != nil {
		return err
	}
	return configkit.WriteJSON(w, http.StatusOK, map[string]int64{"changed": n})
}

// runInTx esegue fn in una transazione sulla connessione del tenant.
func runInTx(r *http.Request, db loan.TxBeginner, fn func(q *tenantdb.Queries) error) error {
	ctx := r.Context()
	tx, err := db.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	if err := fn(tenantdb.New(tx)); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
