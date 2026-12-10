package monteoreadminapi

import (
	"encoding/json"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/monteore"
)

// Proposte e variazioni (adminProposals.js, amendmentDecisions.js e
// amendmentInbox.js della 1.x).

// Paginazione di lib/pagination.js.
const (
	defaultLimit = 100
	maxLimit     = 500
	maxOffset    = 100_000
)

// parsePagination è parsePagination della 1.x su req.query: limit con
// parseFloat (assente, array, NaN o 0 → 100; floor; sotto 1 → 100; sopra
// 500 → 500), offset con parseInt (NaN o negativo → 0; sopra 100000 →
// 100000).
func parsePagination(q url.Values) (limit, offset int) {
	limit = defaultLimit
	if v := q["limit"]; len(v) == 1 {
		if n := parseFloatJS(v[0]); n != 0 && !math.IsNaN(n) {
			f := math.Floor(n)
			switch {
			case f < 1:
				limit = defaultLimit
			case f > maxLimit:
				limit = maxLimit
			default:
				limit = int(f)
			}
		}
	}
	if v := q["offset"]; len(v) > 0 {
		if n := parseIntJS(strings.Join(v, ",")); !math.IsNaN(n) && n >= 0 {
			offset = int(math.Min(n, maxOffset))
		}
	}
	return limit, offset
}

// parseFloatJS è parseFloat di JavaScript (prefisso numerico).
func parseFloatJS(s string) float64 {
	s = strings.TrimLeftFunc(s, isJSSpace)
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
		if strings.HasPrefix(strings.TrimLeft(s, "+"), "Infinity") {
			return math.Inf(1)
		}
		if strings.HasPrefix(s, "-Infinity") {
			return math.Inf(-1)
		}
		return math.NaN()
	}
	f, err := strconv.ParseFloat(s[:end], 64)
	if err != nil {
		return math.NaN()
	}
	return f
}

// parseIntJS è parseInt(s, 10).
func parseIntJS(s string) float64 {
	s = strings.TrimLeftFunc(s, isJSSpace)
	i := 0
	if i < len(s) && (s[i] == '+' || s[i] == '-') {
		i++
	}
	j := i
	for j < len(s) && s[j] >= '0' && s[j] <= '9' {
		j++
	}
	if j == i {
		return math.NaN()
	}
	f, _ := strconv.ParseFloat(s[:j], 64)
	return f
}

// isJSSpace è la classe \s di JavaScript (WhiteSpace e LineTerminator).
func isJSSpace(r rune) bool {
	switch r {
	case '\t', '\n', '\v', '\f', '\r', ' ', 0xa0, 0x1680, 0x2028, 0x2029, 0x202f, 0x205f, 0x3000, 0xfeff:
		return true
	}
	return r >= 0x2000 && r <= 0x200a
}

// listProposals è GET /: { proposals } con gli header di paginazione.
func (h *handlers) listProposals(w http.ResponseWriter, r *http.Request) error {
	db, err := tenantDB(r)
	if err != nil {
		return err
	}
	q := r.URL.Query()
	f := monteore.ProposalFilter{}
	if s, ok := queryString(q, "status"); ok {
		f.Status = s
	}
	if s, ok := queryString(q, "academicYear"); ok {
		f.AcademicYear = s
	}
	if s, ok := queryString(q, "userId"); ok && s != "" {
		n := jsNumber(s)
		if math.IsNaN(n) || n != math.Trunc(n) {
			return writeJSON(w, http.StatusOK, proposalsResponse{Proposals: []*monteore.ProposalView{}})
		}
		id := int64(n)
		f.UserID = &id
	}
	f.Limit, f.Offset = parsePagination(q)
	views, total, err := h.mo.ListProposals(r.Context(), db, f)
	if err != nil {
		return writeError(w, err)
	}
	if views == nil {
		views = []*monteore.ProposalView{}
	}
	hd := w.Header()
	hd.Set("X-Total-Count", strconv.FormatInt(total, 10))
	hd.Set("X-Limit", strconv.Itoa(f.Limit))
	hd.Set("X-Offset", strconv.Itoa(f.Offset))
	hd.Set("Access-Control-Expose-Headers", "X-Total-Count, X-Limit, X-Offset")
	return writeJSON(w, http.StatusOK, proposalsResponse{Proposals: views})
}

type proposalsResponse struct {
	Proposals []*monteore.ProposalView `json:"proposals"`
}

// jsNumber è Number(s) per i parametri di query.
func jsNumber(s string) float64 {
	t := strings.TrimSpace(s)
	if t == "" {
		return 0
	}
	f, err := strconv.ParseFloat(t, 64)
	if err != nil || strings.ContainsAny(t, "xXpP_") {
		return math.NaN()
	}
	return f
}

// proposal è GET /:id.
func (h *handlers) proposal(w http.ResponseWriter, r *http.Request) error {
	db, err := tenantDB(r)
	if err != nil {
		return err
	}
	view, err := h.mo.AdminProposal(r.Context(), db, pathNumber(r, "id"))
	return respond(w, http.StatusOK, struct {
		Proposal *monteore.ProposalView `json:"proposal"`
	}{view}, err)
}

// scheduleInput sono i campi del pattern nel corpo (sanitizeSchedule).
func scheduleInput(b body) monteore.ScheduleInput {
	return monteore.ScheduleInput{
		RoomID: b["roomId"], DayOfWeek: b["dayOfWeek"], StartTime: b["startTime"], EndTime: b["endTime"],
		BookingType: b["bookingType"], Purpose: b["purpose"], Notes: b["notes"], ExcludeDates: b["excludeDates"],
	}
}

// schedule è POST /:id/schedules (201 { schedule }), PATCH
// /:id/schedules/:sid ({ schedule }) e DELETE ({ message }).
func (h *handlers) schedule(action string) apierror.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		b, err := readBody(w, r)
		if err != nil {
			return err
		}
		db, err := txDB(r)
		if err != nil {
			return err
		}
		sid := int64(-1)
		if action != monteore.ScheduleCreate {
			sid = pathNumber(r, "sid")
		}
		sc, err := h.mo.AdminSchedule(r.Context(), db, pathNumber(r, "id"), action, sid, scheduleInput(b), b.isTrue("confirmRemoval"))
		if err != nil {
			return writeError(w, err)
		}
		switch action {
		case monteore.ScheduleCreate:
			return writeJSON(w, http.StatusCreated, scheduleResponse{sc})
		case monteore.ScheduleDelete:
			return writeJSON(w, http.StatusOK, messageResponse{"Riga eliminata"})
		}
		return writeJSON(w, http.StatusOK, scheduleResponse{sc})
	}
}

type scheduleResponse struct {
	Schedule monteore.ScheduleJSON `json:"schedule"`
}

type messageResponse struct {
	Message string `json:"message"`
}

type proposalResponse struct {
	Proposal monteore.ProposalJSON `json:"proposal"`
}

// preview è GET /:id/preview e POST /:id/preview ({ assignments }).
func (h *handlers) preview(withBody bool) apierror.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		var assignments json.RawMessage
		if withBody {
			b, err := readBody(w, r)
			if err != nil {
				return err
			}
			assignments = b["assignments"]
		}
		db, err := txDB(r)
		if err != nil {
			return err
		}
		res, err := h.mo.Preview(r.Context(), db, pathNumber(r, "id"), assignments)
		return respond(w, http.StatusOK, res, err)
	}
}

// approve è POST /:id/approve.
func (h *handlers) approve(w http.ResponseWriter, r *http.Request) error {
	b, err := readBody(w, r)
	if err != nil {
		return err
	}
	db, err := txDB(r)
	if err != nil {
		return err
	}
	p, err := h.mo.Approve(r.Context(), db, pathNumber(r, "id"), identity(r), b["assignments"])
	return respond(w, http.StatusOK, proposalResponse{p}, err)
}

// reject è POST /:id/reject.
func (h *handlers) reject(w http.ResponseWriter, r *http.Request) error {
	b, err := readBody(w, r)
	if err != nil {
		return err
	}
	db, err := txDB(r)
	if err != nil {
		return err
	}
	p, err := h.mo.Reject(r.Context(), db, pathNumber(r, "id"), identity(r), b["reason"])
	return respond(w, http.StatusOK, proposalResponse{p}, err)
}

// generate è POST /:id/generate (201 { result, proposal }).
func (h *handlers) generate(w http.ResponseWriter, r *http.Request) error {
	b, err := readBody(w, r)
	if err != nil {
		return err
	}
	db, err := txDB(r)
	if err != nil {
		return err
	}
	res, err := h.mo.Generate(r.Context(), db, pathNumber(r, "id"), identity(r), b.isTrue("includePast"))
	if err != nil {
		return writeStatusError(w, err)
	}
	return writeJSON(w, http.StatusCreated, res)
}

// unlock è POST /:id/unlock: { proposal, cleared: { cleared } }.
func (h *handlers) unlock(w http.ResponseWriter, r *http.Request) error {
	db, err := txDB(r)
	if err != nil {
		return err
	}
	res, err := h.mo.Unlock(r.Context(), db, pathNumber(r, "id"))
	if err != nil {
		return writeStatusError(w, err)
	}
	return writeJSON(w, http.StatusOK, res)
}

// revertToDraft è POST /:id/revert-to-draft.
func (h *handlers) revertToDraft(w http.ResponseWriter, r *http.Request) error {
	b, err := readBody(w, r)
	if err != nil {
		return err
	}
	db, err := txDB(r)
	if err != nil {
		return err
	}
	p, err := h.mo.RevertToDraft(r.Context(), db, pathNumber(r, "id"), b["reason"])
	return respond(w, http.StatusOK, proposalResponse{p}, err)
}

// amendments è GET /:id/amendments.
func (h *handlers) amendments(w http.ResponseWriter, r *http.Request) error {
	db, err := tenantDB(r)
	if err != nil {
		return err
	}
	list, err := h.mo.Amendments(r.Context(), db, pathNumber(r, "id"))
	return respond(w, http.StatusOK, struct {
		Amendments []monteore.AmendmentView `json:"amendments"`
	}{list}, err)
}

type amendmentResponse struct {
	Amendment monteore.AmendmentJSON `json:"amendment"`
}

// revalidate è POST /:id/revalidate.
func (h *handlers) revalidate(w http.ResponseWriter, r *http.Request) error {
	b, err := readBody(w, r)
	if err != nil {
		return err
	}
	db, err := txDB(r)
	if err != nil {
		return err
	}
	a, err := h.mo.Revalidate(r.Context(), db, pathNumber(r, "id"), identity(r),
		monteore.Decision{Operations: b["operations"], Reason: b["reason"]})
	return respond(w, http.StatusOK, amendmentResponse{a}, err)
}

// approveAmendment è POST /:id/amendments/:aid/approve.
func (h *handlers) approveAmendment(w http.ResponseWriter, r *http.Request) error {
	b, err := readBody(w, r)
	if err != nil {
		return err
	}
	db, err := txDB(r)
	if err != nil {
		return err
	}
	a, err := h.mo.ApproveAmendment(r.Context(), db, pathNumber(r, "id"), pathNumber(r, "aid"), identity(r),
		monteore.Decision{Operations: b["operations"], Reason: b["reason"], RoomID: b["roomId"]})
	return respond(w, http.StatusOK, amendmentResponse{a}, err)
}

// rejectAmendment è POST /:id/amendments/:aid/reject.
func (h *handlers) rejectAmendment(w http.ResponseWriter, r *http.Request) error {
	b, err := readBody(w, r)
	if err != nil {
		return err
	}
	db, err := txDB(r)
	if err != nil {
		return err
	}
	a, err := h.mo.RejectAmendment(r.Context(), db, pathNumber(r, "id"), pathNumber(r, "aid"), identity(r), b["reason"])
	return respond(w, http.StatusOK, amendmentResponse{a}, err)
}

// inbox è GET /amendments: { amendments } di tutte le proposte.
func (h *handlers) inbox(w http.ResponseWriter, r *http.Request) error {
	db, err := tenantDB(r)
	if err != nil {
		return err
	}
	q := r.URL.Query()
	f := monteore.InboxFilter{}
	if s, ok := queryString(q, "status"); ok && s != "" {
		f.Status = &s
	}
	if s, ok := queryString(q, "proposalId"); ok && s != "" {
		if f.ProposalID, err = monteore.ParseProposalIDFilter(s); err != nil {
			return err
		}
	}
	list, err := h.mo.AmendmentInbox(r.Context(), db, f)
	return respond(w, http.StatusOK, struct {
		Amendments []monteore.InboxItem `json:"amendments"`
	}{list}, err)
}

// pendingCount è GET /amendments/pending/count.
func (h *handlers) pendingCount(w http.ResponseWriter, r *http.Request) error {
	db, err := tenantDB(r)
	if err != nil {
		return err
	}
	n, err := h.mo.PendingAmendments(r.Context(), db)
	return respond(w, http.StatusOK, struct {
		Count int64 `json:"count"`
	}{n}, err)
}
