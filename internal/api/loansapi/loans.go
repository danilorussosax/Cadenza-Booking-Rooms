package loansapi

import (
	"bytes"
	"context"
	"errors"
	"math"
	"net/http"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/loan"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

const msgLoanNotFound = loan.MsgLoanNotFound

// myLoans è GET /api/loans/mine: i prestiti dell'utente con lo strumento,
// dal più recente.
func (h *handlers) myLoans(w http.ResponseWriter, r *http.Request) error {
	q, err := queries(r)
	if err != nil {
		return err
	}
	u := identity(r)
	if u.ID <= 0 || u.ID > math.MaxInt32 {
		return configkit.WriteJSON(w, http.StatusOK, map[string]any{"loans": []any{}})
	}
	loans, err := q.LoansByUser(r.Context(), int32(u.ID))
	if err != nil {
		return err
	}
	rel, err := loadRelated(r.Context(), q, loans, true, false)
	if err != nil {
		return err
	}
	today := h.loans.Today(r.Context())
	out := make([]loanWithInstrumentJSON, len(loans))
	for i, l := range loans {
		out[i] = loanWithInstrumentJSON{loanJSON: newLoanJSON(l, today), Instrument: rel.instrument(l.InstrumentId)}
	}
	return configkit.WriteJSON(w, http.StatusOK, map[string]any{"loans": out})
}

// Paginazione di lib/pagination.js.
const (
	defaultLimit = 100
	maxLimit     = 500
	maxOffset    = 100_000
)

// jsParseFloat è parseFloat di JavaScript (prefisso numerico più lungo).
func jsParseFloat(s string) (float64, bool) {
	s = strings.TrimLeftFunc(s, configkit.IsJSSpace)
	end := 0
	seenDigit, seenDot, seenExp := false, false, false
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= '0' && c <= '9':
			seenDigit = true
			end = i + 1
		case (c == '+' || c == '-') && (i == 0 || s[i-1] == 'e' || s[i-1] == 'E'):
		case c == '.' && !seenDot && !seenExp:
			seenDot = true
		case (c == 'e' || c == 'E') && seenDigit && !seenExp:
			seenExp = true
		default:
			i = len(s)
		}
	}
	if !seenDigit {
		if strings.HasPrefix(strings.TrimLeft(s, "+-"), "Infinity") {
			if strings.HasPrefix(s, "-") {
				return math.Inf(-1), true
			}
			return math.Inf(1), true
		}
		return 0, false
	}
	f, err := strconv.ParseFloat(s[:end], 64)
	if err != nil {
		var ne *strconv.NumError
		if errors.As(err, &ne) && ne.Err == strconv.ErrRange {
			return f, true
		}
		return 0, false
	}
	return f, true
}

// jsParseInt è parseInt(s, 10) di JavaScript.
func jsParseInt(s string) (int64, bool) {
	s = strings.TrimLeftFunc(s, configkit.IsJSSpace)
	sign := int64(1)
	if strings.HasPrefix(s, "-") {
		sign, s = -1, s[1:]
	} else {
		s = strings.TrimPrefix(s, "+")
	}
	end := 0
	for end < len(s) && s[end] >= '0' && s[end] <= '9' {
		end++
	}
	if end == 0 {
		return 0, false
	}
	n, err := strconv.ParseInt(s[:end], 10, 64)
	if err != nil {
		return 0, false
	}
	return sign * n, true
}

// rawQuery è il valore di req.query come String(x) (un parametro ripetuto
// è un array, che String unisce con ",").
func rawQuery(r *http.Request, key string) (string, bool) {
	v, ok := r.URL.Query()[key]
	if !ok {
		return "", false
	}
	return strings.Join(v, ","), true
}

// parseLimit è parseLimit della 1.x (parseIntParam con min 1): solo un
// valore singolo; 0, non numerico o assente → def; sotto il minimo → def
// (belowDefault) o 1; oltre max → max.
func parseLimit(r *http.Request, key string, def, maxV int, belowDefault bool) int {
	s, ok := queryString(r, key)
	if !ok {
		return def
	}
	f, ok := jsParseFloat(s)
	if !ok || f == 0 || math.IsInf(f, 0) {
		return def
	}
	v := math.Floor(f)
	if v < 1 {
		if belowDefault {
			return def
		}
		v = 1
	}
	if v > float64(maxV) {
		return maxV
	}
	return int(v)
}

// listLoans è GET /api/loans (admin): filtri ?status, ?userId,
// ?instrumentId; paginazione ?limit (100, max 500) e ?offset con gli header
// X-Total-Count, X-Limit, X-Offset.
func (h *handlers) listLoans(w http.ResponseWriter, r *http.Request) error {
	var p tenantdb.LoansAdminListParams
	if s, ok := rawQuery(r, "status"); ok && s != "" {
		p.Status = &s
	}
	if s, ok := rawQuery(r, "userId"); ok && s != "" {
		if n, ok := jsParseInt(s); ok {
			p.UserID = &n
		}
	}
	if s, ok := rawQuery(r, "instrumentId"); ok && s != "" {
		if n, ok := jsParseInt(s); ok {
			p.InstrumentID = &n
		}
	}
	limit := parseLimit(r, "limit", defaultLimit, maxLimit, true)
	offset := 0
	if s, ok := rawQuery(r, "offset"); ok {
		if n, ok := jsParseInt(s); ok && n >= 0 {
			offset = int(min(n, maxOffset))
		}
	}
	p.Lim, p.Off = int32(limit), int32(offset)
	q, err := queries(r)
	if err != nil {
		return err
	}
	count, err := q.LoansAdminCount(r.Context(), tenantdb.LoansAdminCountParams{Status: p.Status, UserID: p.UserID, InstrumentID: p.InstrumentID})
	if err != nil {
		return err
	}
	rows, err := q.LoansAdminList(r.Context(), p)
	if err != nil {
		return err
	}
	out, err := fullLoans(r.Context(), q, rows, h.loans.Today(r.Context()))
	if err != nil {
		return err
	}
	hd := w.Header()
	hd.Set("X-Total-Count", strconv.FormatInt(count, 10))
	hd.Set("X-Limit", strconv.Itoa(limit))
	hd.Set("X-Offset", strconv.Itoa(offset))
	hd.Set("Access-Control-Expose-Headers", "X-Total-Count, X-Limit, X-Offset")
	return configkit.WriteJSON(w, http.StatusOK, map[string]any{"loans": out})
}

// overdueLoans è GET /api/loans/overdue (admin).
func (h *handlers) overdueLoans(w http.ResponseWriter, r *http.Request) error {
	q, err := queries(r)
	if err != nil {
		return err
	}
	today := h.loans.Today(r.Context())
	rows, err := q.LoansOverdue(r.Context(), today)
	if err != nil {
		return err
	}
	out, err := fullLoans(r.Context(), q, rows, today)
	if err != nil {
		return err
	}
	return configkit.WriteJSON(w, http.StatusOK, map[string]any{"loans": out})
}

// expiringLoans è GET /api/loans/expiring?days=N (admin): attivi che
// scadono fra oggi e oggi+N (N da 1 a 30, default 2).
func (h *handlers) expiringLoans(w http.ResponseWriter, r *http.Request) error {
	days := parseLimit(r, "days", 2, 30, false)
	q, err := queries(r)
	if err != nil {
		return err
	}
	today := h.loans.Today(r.Context())
	rows, err := q.LoansExpiring(r.Context(), tenantdb.LoansExpiringParams{Today: today, Until: today.AddDate(0, 0, days)})
	if err != nil {
		return err
	}
	out, err := fullLoans(r.Context(), q, rows, today)
	if err != nil {
		return err
	}
	return configkit.WriteJSON(w, http.StatusOK, map[string]any{"loans": out})
}

// loadFull carica un prestito con loanAdminIncludes (found=false se non
// esiste o è cancellato).
func (h *handlers) loadFull(r *http.Request, q *tenantdb.Queries, id int32) (tenantdb.InstrumentLoan, loanFullJSON, bool, error) {
	l, err := q.LoansByID(r.Context(), id)
	if errors.Is(err, pgx.ErrNoRows) {
		return l, loanFullJSON{}, false, nil
	}
	if err != nil {
		return l, loanFullJSON{}, false, err
	}
	out, err := fullLoans(r.Context(), q, []tenantdb.InstrumentLoan{l}, h.loans.Today(r.Context()))
	if err != nil {
		return l, loanFullJSON{}, false, err
	}
	return l, out[0], true, nil
}

func (h *handlers) respondFull(w http.ResponseWriter, r *http.Request, id int32, status int) error {
	q, err := queries(r)
	if err != nil {
		return err
	}
	_, full, found, err := h.loadFull(r, q, id)
	if err != nil {
		return err
	}
	if !found {
		return notFound(msgLoanNotFound)
	}
	return configkit.WriteJSON(w, status, map[string]any{"loan": full})
}

// requestLoan è POST /api/loans: validatori di express-validator
// (instrumentId intero, date ISO 8601, note stringa o null), poi
// loan.Service.Request.
func (h *handlers) requestLoan(w http.ResponseWriter, r *http.Request) error {
	b, err := configkit.ReadBody(w, r)
	if err != nil {
		return err
	}
	v := configkit.Validation{Location: "body"}
	v.Standard(b, "instrumentId", configkit.Required, configkit.IsInt(nil, nil))
	v.Standard(b, "fromDate", configkit.Required, loan.IsISO8601)
	v.Standard(b, "toDate", configkit.Required, loan.IsISO8601)
	v.Custom(b, "notes", configkit.OptionalNull, configkit.IsString)
	if v.Failed() {
		return apierror.New(apierror.CodeValidationFailed, "Validazione fallita", apierror.WithDetails(v.Errors))
	}
	db, err := conn(r)
	if err != nil {
		return err
	}
	instrumentID, err := strconv.ParseInt(strings.TrimPrefix(configkit.ValidatorString(b["instrumentId"]), "+"), 10, 64)
	if err != nil {
		instrumentID = 0 // fuori da int64: nessuno strumento
	}
	in := loan.RequestInput{
		User: identity(r), InstrumentID: instrumentID,
		From: configkit.ValidatorString(b["fromDate"]), To: configkit.ValidatorString(b["toDate"]),
	}
	if s, ok := configkit.StringOf(b["notes"]); ok {
		in.Notes = &s
	}
	id, err := h.loans.Request(r.Context(), db, in)
	if err != nil {
		return err
	}
	return h.respondFull(w, r, id, http.StatusCreated)
}

// approveLoan è POST /api/loans/{id}/approve (admin).
func (h *handlers) approveLoan(w http.ResponseWriter, r *http.Request) error {
	return h.decide(w, r, h.loans.Approve)
}

// rejectLoan è POST /api/loans/{id}/reject (admin).
func (h *handlers) rejectLoan(w http.ResponseWriter, r *http.Request) error {
	return h.decide(w, r, h.loans.Reject)
}

func (h *handlers) decide(w http.ResponseWriter, r *http.Request, fn func(ctx context.Context, db loan.TxBeginner, id int32, actor auth.User) error) error {
	db, err := conn(r)
	if err != nil {
		return err
	}
	id := configkit.PathInt32(r, "id")
	if err := fn(r.Context(), db, id, identity(r)); err != nil {
		return err
	}
	return h.respondFull(w, r, id, http.StatusOK)
}

// returnLoan è POST /api/loans/{id}/return (proprietario o admin).
func (h *handlers) returnLoan(w http.ResponseWriter, r *http.Request) error {
	db, err := conn(r)
	if err != nil {
		return err
	}
	id := configkit.PathInt32(r, "id")
	l, err := tenantdb.New(db).LoansByID(r.Context(), id)
	if errors.Is(err, pgx.ErrNoRows) {
		return notFound(msgLoanNotFound)
	}
	if err != nil {
		return err
	}
	if !ownerOrAdmin(identity(r), l.UserId) {
		return forbidden()
	}
	if err := h.loans.Return(r.Context(), db, id); err != nil {
		return err
	}
	return h.respondFull(w, r, id, http.StatusOK)
}

// cancelLoan è DELETE /api/loans/{id}: l'admin in qualsiasi stato, il
// proprietario solo la richiesta ancora in attesa.
func (h *handlers) cancelLoan(w http.ResponseWriter, r *http.Request) error {
	db, err := conn(r)
	if err != nil {
		return err
	}
	id := configkit.PathInt32(r, "id")
	l, err := tenantdb.New(db).LoansByID(r.Context(), id)
	if errors.Is(err, pgx.ErrNoRows) {
		return notFound(msgLoanNotFound)
	}
	if err != nil {
		return err
	}
	u := identity(r)
	if !ownerOrAdmin(u, l.UserId) {
		return forbidden()
	}
	if err := h.loans.Cancel(r.Context(), db, id, string(l.Status), u); err != nil {
		return err
	}
	return configkit.WriteJSON(w, http.StatusOK, map[string]string{"message": "Prestito eliminato"})
}

// loanPDF è GET /api/loans/{id}/pdf?kind=delivery|return (proprietario o
// admin): il modulo di consegna o di restituzione.
func (h *handlers) loanPDF(w http.ResponseWriter, r *http.Request) error {
	q, err := queries(r)
	if err != nil {
		return err
	}
	id := configkit.PathInt32(r, "id")
	l, full, found, err := h.loadFull(r, q, id)
	if err != nil {
		return err
	}
	if !found {
		return notFound(msgLoanNotFound)
	}
	if !ownerOrAdmin(identity(r), l.UserId) {
		return forbidden()
	}
	kind := "delivery"
	if s, _ := queryString(r, "kind"); s == "return" {
		kind = "return"
	}
	doc := LoanDocument{
		Kind: kind, LoanID: l.ID, Status: string(l.Status), FromDate: l.FromDate, ToDate: l.ToDate,
		ReturnedAt: l.ReturnedAt, Notes: deref(l.Notes), GeneratedAt: h.loans.Now(),
		Location: h.loans.Location(r.Context()),
	}
	if inst, err := q.LoansInstitute(r.Context()); err == nil {
		doc.Institute = &InstituteInfo{Name: inst.Name, City: deref(inst.City), Copyright: deref(inst.Copyright), LogoURL: deref(inst.LogoUrl)}
		if inst.Timezone != nil && *inst.Timezone != "" {
			if loc, err := loadLocation(*inst.Timezone); err == nil {
				doc.Location = loc
			}
		}
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if i := full.Instrument; i != nil {
		doc.Instrument = InstrumentInfo{Name: i.Name, Code: deref(i.Code), Family: i.Family, Brand: deref(i.Brand),
			Model: deref(i.Model), SerialNumber: deref(i.SerialNumber), Condition: i.Condition}
	}
	if u := full.User; u != nil {
		doc.User = PersonInfo{FirstName: u.FirstName, LastName: u.LastName, Matricola: deref(u.Matricola), Email: u.Email}
	}
	if a := full.Approver; a != nil {
		doc.Approver = &PersonInfo{FirstName: a.FirstName, LastName: a.LastName, Matricola: deref(a.Matricola), Email: a.Email}
	}
	var buf bytes.Buffer
	if err := h.pdf.RenderLoanPDF(&buf, doc); err != nil {
		return err
	}
	hd := w.Header()
	hd.Set("Content-Type", "application/pdf")
	hd.Set("Content-Disposition", `inline; filename="prestito-`+strconv.Itoa(int(l.ID))+`-`+kind+`.pdf"`)
	hd.Set("Content-Length", strconv.Itoa(buf.Len()))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(buf.Bytes())
	return nil
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}
