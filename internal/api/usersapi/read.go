package usersapi

import (
	"bytes"
	"errors"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/authapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// Paginazione di lib/pagination.js.
const (
	defaultLimit = 100
	maxLimit     = 500
	maxOffset    = 100_000
)

// parsePagination è parsePagination della 1.x su req.query (parser
// "simple" di Express 5: un parametro ripetuto è un array).
//
//   - limit: parseFloat; assente, array, NaN o 0 → 100; floor; sotto 1 →
//     100; sopra 500 → 500;
//   - offset: parseInt (un array vale la join con ","); NaN o negativo → 0;
//     sopra 100000 → 100000.
func parsePagination(q url.Values) (limit, offset int) {
	limit = defaultLimit
	if v := q["limit"]; len(v) == 1 {
		if n, ok := jsParseFloat(v[0]); ok && n != 0 && !math.IsNaN(n) {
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
		if n, ok := jsParseInt(strings.Join(v, ",")); ok && n >= 0 {
			offset = int(math.Min(n, maxOffset))
		}
	}
	return limit, offset
}

// filterValues è il valore di un filtro di req.query: nil se assente o
// stringa vuota (falsy in JavaScript), altrimenti i valori (più di uno se
// il parametro è ripetuto, come un array per Sequelize: IN).
func filterValues(q url.Values, key string) []string {
	v := q[key]
	if len(v) == 0 || (len(v) == 1 && v[0] == "") {
		return nil
	}
	return v
}

// list è GET /api/users: { users } con gli header di paginazione
// X-Total-Count, X-Limit, X-Offset.
func (h *handlers) list(w http.ResponseWriter, r *http.Request) error {
	q, err := queries(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	query := r.URL.Query()
	var isActive *bool
	if v := filterValues(query, "active"); v != nil {
		// req.query.active === 'true': un array non lo è mai.
		b := len(v) == 1 && v[0] == "true"
		isActive = &b
	}
	roles := filterValues(query, "role")
	statuses := filterValues(query, "status")
	limit, offset := parsePagination(query)

	rows, err := q.UsersAdminList(ctx, tenantdb.UsersAdminListParams{
		Roles: roles, IsActive: isActive, Statuses: statuses,
		Lim: int32(limit), Off: int32(offset),
	})
	if err != nil {
		return err
	}
	total, err := q.UsersAdminCount(ctx, tenantdb.UsersAdminCountParams{
		Roles: roles, IsActive: isActive, Statuses: statuses,
	})
	if err != nil {
		return err
	}
	courses, err := loadCourses(r, q, rows)
	if err != nil {
		return err
	}
	users := make([]authapi.SafeUserWithCourse, 0, len(rows))
	for _, u := range rows {
		users = append(users, newUserWithCourse(u, courses))
	}
	hd := w.Header()
	hd.Set("X-Total-Count", strconv.Itoa(int(total)))
	hd.Set("X-Limit", strconv.Itoa(limit))
	hd.Set("X-Offset", strconv.Itoa(offset))
	hd.Set("Access-Control-Expose-Headers", "X-Total-Count, X-Limit, X-Offset")
	return writeJSON(w, http.StatusOK, map[string]any{"users": users})
}

// loadCourses carica in una query i corsi degli utenti (include "course").
func loadCourses(r *http.Request, q *tenantdb.Queries, users []tenantdb.User) (map[int32]tenantdb.Course, error) {
	ids := make([]int32, 0, len(users))
	for _, u := range users {
		if u.CourseId != nil {
			ids = append(ids, *u.CourseId)
		}
	}
	out := make(map[int32]tenantdb.Course, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := q.UsersAdminCoursesByIDs(r.Context(), ids)
	if err != nil {
		return nil, err
	}
	for _, c := range rows {
		out[c.ID] = c
	}
	return out, nil
}

// detail è GET /api/users/{id}: { user } con il corso.
func (h *handlers) detail(w http.ResponseWriter, r *http.Request) error {
	q, err := queries(r)
	if err != nil {
		return err
	}
	u, err := q.GetUserByID(r.Context(), pathID(r))
	if errors.Is(err, pgx.ErrNoRows) {
		return errUserNotFound()
	}
	if err != nil {
		return err
	}
	courses, err := loadCourses(r, q, []tenantdb.User{u})
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, map[string]any{"user": newUserWithCourse(u, courses)})
}

// pendingCount è GET /api/users/pending/count: { count } dei docenti in
// attesa di approvazione (il badge dell'interfaccia).
func (h *handlers) pendingCount(w http.ResponseWriter, r *http.Request) error {
	q, err := queries(r)
	if err != nil {
		return err
	}
	n, err := q.UsersAdminPendingCount(r.Context())
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, map[string]any{"count": n})
}

// exportCSV è GET /api/users/export.csv: BOM UTF-8, separatore ";", ogni
// campo fra virgolette (csv-stringify con quoted_string), "\n" dopo ogni
// riga. Nessun segreto: solo anagrafica, ruolo, corso e stato.
func (h *handlers) exportCSV(w http.ResponseWriter, r *http.Request) error {
	q, err := queries(r)
	if err != nil {
		return err
	}
	rows, err := q.UsersAdminExport(r.Context())
	if err != nil {
		return err
	}
	var buf bytes.Buffer
	buf.WriteString("\ufeff")
	writeRow := func(fields ...string) {
		for i, f := range fields {
			if i > 0 {
				buf.WriteByte(';')
			}
			buf.WriteByte('"')
			buf.WriteString(strings.ReplaceAll(f, `"`, `""`))
			buf.WriteByte('"')
		}
		buf.WriteByte('\n')
	}
	writeRow("Email", "Cognome", "Nome", "Ruolo", "Matricola", "CodiceCorso", "Stato", "Attivo")
	for _, u := range rows {
		status := string(u.Status)
		if status == "" {
			status = "approved"
		}
		active := "no"
		if u.IsActive != nil && *u.IsActive {
			active = "si"
		}
		writeRow(u.Email, u.LastName, u.FirstName, string(u.Role), deref(u.Matricola), deref(u.CourseCode), status, active)
	}
	hd := w.Header()
	hd.Set("Content-Type", "text/csv; charset=utf-8")
	hd.Set("Content-Disposition", `attachment; filename="utenti-`+h.now().UTC().Format("2006-01-02")+`.csv"`)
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
