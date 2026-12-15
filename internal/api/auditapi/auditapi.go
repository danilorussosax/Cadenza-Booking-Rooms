// Package auditapi espone in lettura il registro di audit agli admin, con le
// stesse risposte di backend/routes/auditLog.js della 1.x:
//
//	GET /api/admin/audit-log                   elenco paginato con filtri
//	GET /api/admin/audit-log/verify-integrity  verifica della catena di hash
//	GET /api/admin/audit-log/target-types      tipi di entità presenti
//
// Tutte richiedono login e ruolo admin (authenticate + requireRole('admin')).
// Le query girano sul database dell'istituto della richiesta (reqctx).
//
// I corpi sono serializzati con il modello JSON di JavaScript del pacchetto
// audit, quindi payload e response escono come da JSON.stringify di Node.
//
// Differenze rispetto alla 1.x:
//
//   - dateFrom/dateTo: sono riconosciute le forme ISO di new Date() (con le
//     tolleranze di V8: spazio al posto di T, giorni oltre la fine del mese,
//     24:00); una data con ora e senza fuso è nell'ora dell'istituto, mentre
//     la 1.x usa il fuso del processo Node. Le forme di ripiego di V8 ("Dec
//     10 2026", "12/10/2026") sono ignorate come una data non valida.
//   - La verifica pagina per chiave invece che con OFFSET: stesso risultato
//     su una tabella ferma, senza rileggere le pagine precedenti.
package auditapi

import (
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/access"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/audit"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/reqctx"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/tenancy"
)

// Limiti della 1.x (lib/pagination.js).
const (
	defaultPageSize = 50
	maxPageSize     = 200
	// maxVerifyLimit è MAX_VERIFY_LIMIT: tetto di ?limit= della verifica.
	maxVerifyLimit = 1_000_000
)

// validActions sono i valori ammessi del filtro action.
var validActions = []string{"POST", "PUT", "PATCH", "DELETE"}

// Deps sono le dipendenze delle rotte.
type Deps struct {
	// Authenticate verifica il token e mette l'identità nel contesto
	// (httpx.Stack.RequireUser). Obbligatorio.
	Authenticate func(http.Handler) http.Handler
}

// Mux è ciò su cui Register monta le rotte: *http.ServeMux (test) oppure il
// Registrar di httpx.Router.Tenant.
type Mux interface {
	Handle(pattern string, handler http.Handler)
}

// Register monta le rotte su mux. Il database dell'istituto (reqctx) deve
// essere già nel contesto della richiesta. Come in Express (strict routing
// spento) rispondono anche con la barra finale.
func Register(mux Mux, deps Deps) {
	if deps.Authenticate == nil {
		panic("auditapi: Deps.Authenticate obbligatorio")
	}
	admin := func(fn apierror.HandlerFunc) http.Handler {
		return deps.Authenticate(access.Require(access.AuditView)(fn))
	}
	for _, p := range []string{"GET /api/admin/audit-log", "GET /api/admin/audit-log/{$}"} {
		mux.Handle(p, admin(listEntries))
	}
	for _, p := range []string{"GET /api/admin/audit-log/verify-integrity", "GET /api/admin/audit-log/verify-integrity/{$}"} {
		mux.Handle(p, admin(verifyIntegrity))
	}
	for _, p := range []string{"GET /api/admin/audit-log/target-types", "GET /api/admin/audit-log/target-types/{$}"} {
		mux.Handle(p, admin(targetTypes))
	}
}

func queries(r *http.Request) (*tenantdb.Queries, tenantdb.DBTX, error) {
	db, ok := reqctx.TenantDB(r.Context())
	if !ok {
		return nil, nil, apierror.New(apierror.CodeInternal, "", apierror.WithStatus(http.StatusInternalServerError))
	}
	return tenantdb.New(db), db, nil
}

// ---------------------------------------------------------------------------
// GET /api/admin/audit-log
// ---------------------------------------------------------------------------

// listEntries replica GET / di auditLog.js: page (default 1), pageSize
// (default 50, max 200), filtri actorId, action, targetType, targetId,
// dateFrom, dateTo, q (ILIKE sul percorso, senza escape di % e _ come la
// 1.x). Ordine createdAt DESC, id DESC; ogni voce porta "actor" (id, nome,
// cognome, email, ruolo) o null.
func listEntries(w http.ResponseWriter, r *http.Request) error {
	q, _, err := queries(r)
	if err != nil {
		return err
	}
	query := r.URL.Query()
	page := 1.0
	if v, ok := parseIntParam(query["page"], 1, math.Inf(1)); ok {
		page = v
	}
	pageSize := float64(defaultPageSize)
	if v, ok := parseIntParam(query["pageSize"], 1, maxPageSize); ok {
		pageSize = v
	}

	// String(x) di un parametro ripetuto è "a,b": come la 1.x.
	str := func(name string) (string, bool) {
		vs := query[name]
		if len(vs) == 0 {
			return "", false
		}
		s := strings.Join(vs, ",")
		return s, s != "" // if (req.query.x): la stringa vuota è falsa
	}
	var f tenantdb.AuditListEntriesParams
	if s, ok := str("actorId"); ok && len(query["actorId"]) == 1 {
		if id, ok := positiveInt(s); ok {
			f.ActorID = &id
		}
	}
	if s, ok := str("action"); ok {
		if a := strings.ToUpper(s); slices.Contains(validActions, a) {
			f.Action = &a
		}
	}
	if s, ok := str("targetType"); ok {
		t := audit.SliceUTF16(s, 48)
		f.TargetType = &t
	}
	if s, ok := str("targetId"); ok && len(query["targetId"]) == 1 {
		if id, ok := positiveInt(s); ok {
			f.TargetID = &id
		}
	}
	loc := time.UTC
	if t, ok := tenancy.FromContext(r.Context()); ok && t.TimeZone() != nil {
		loc = t.TimeZone()
	}
	if s, ok := str("dateFrom"); ok {
		if d, ok := parseJSDate(s, loc); ok {
			f.DateFrom = pgtype.Timestamptz{Time: d, Valid: true}
		}
	}
	if s, ok := str("dateTo"); ok {
		if d, ok := parseJSDate(s, loc); ok {
			f.DateTo = pgtype.Timestamptz{Time: d, Valid: true}
		}
	}
	if s, ok := str("q"); ok {
		pat := "%" + audit.SliceUTF16(s, 100) + "%"
		f.Q = &pat
	}

	total, err := q.AuditCountEntries(r.Context(), tenantdb.AuditCountEntriesParams{
		ActorID: f.ActorID, Action: f.Action, TargetType: f.TargetType, TargetID: f.TargetID,
		DateFrom: f.DateFrom, DateTo: f.DateTo, Q: f.Q,
	})
	if err != nil {
		return err
	}
	entries := []audit.Value{}
	// Un offset oltre int64 non trova righe: niente query.
	if off := (page - 1) * pageSize; off < math.MaxInt64/2 {
		f.Off, f.Lim = int64(off), int64(pageSize)
		rows, err := q.AuditListEntries(r.Context(), f)
		if err != nil {
			return err
		}
		for _, row := range rows {
			e, err := entryValue(row)
			if err != nil {
				return err
			}
			entries = append(entries, e)
		}
	}
	return writeValue(w, audit.ObjectValue(
		audit.Member{Key: "entries", Val: audit.ArrayValue(entries...)},
		audit.Member{Key: "total", Val: audit.NumberValue(float64(total))},
		audit.Member{Key: "page", Val: audit.NumberValue(page)},
		audit.Member{Key: "pageSize", Val: audit.NumberValue(pageSize)},
		audit.Member{Key: "totalPages", Val: audit.NumberValue(math.Max(1, math.Ceil(float64(total)/pageSize)))},
	))
}

// entryValue è row.toJSON() di Sequelize: le colonne nell'ordine del
// modello AuditLog, poi l'include "actor".
func entryValue(row tenantdb.AuditListEntriesRow) (audit.Value, error) {
	payload, err := jsonColumn(row.Payload)
	if err != nil {
		return audit.Value{}, err
	}
	response, err := jsonColumn(row.Response)
	if err != nil {
		return audit.Value{}, err
	}
	actor := audit.NullValue()
	if row.ActorUserID != nil {
		role := audit.NullValue()
		if row.ActorRole != nil {
			role = audit.StringValue(string(*row.ActorRole))
		}
		actor = audit.ObjectValue(
			audit.Member{Key: "id", Val: audit.NumberValue(float64(*row.ActorUserID))},
			audit.Member{Key: "firstName", Val: optString(row.ActorFirstName)},
			audit.Member{Key: "lastName", Val: optString(row.ActorLastName)},
			audit.Member{Key: "email", Val: optString(row.ActorEmail)},
			audit.Member{Key: "role", Val: role},
		)
	}
	return audit.ObjectValue(
		audit.Member{Key: "id", Val: audit.NumberValue(float64(row.ID))},
		audit.Member{Key: "actorId", Val: optInt(row.ActorId)},
		audit.Member{Key: "action", Val: audit.StringValue(row.Action)},
		audit.Member{Key: "targetType", Val: audit.StringValue(row.TargetType)},
		audit.Member{Key: "targetId", Val: optInt(row.TargetId)},
		audit.Member{Key: "path", Val: audit.StringValue(row.Path)},
		audit.Member{Key: "statusCode", Val: audit.NumberValue(float64(row.StatusCode))},
		audit.Member{Key: "payload", Val: payload},
		audit.Member{Key: "response", Val: response},
		audit.Member{Key: "ip", Val: optString(row.Ip)},
		audit.Member{Key: "userAgent", Val: optString(row.UserAgent)},
		audit.Member{Key: "rowHash", Val: optString(row.RowHash)},
		audit.Member{Key: "prevHash", Val: optString(row.PrevHash)},
		audit.Member{Key: "createdAt", Val: isoTime(row.CreatedAt)},
		audit.Member{Key: "updatedAt", Val: isoTime(row.UpdatedAt)},
		audit.Member{Key: "actor", Val: actor},
	), nil
}

// ---------------------------------------------------------------------------
// GET /api/admin/audit-log/verify-integrity
// ---------------------------------------------------------------------------

// verifyIntegrity replica la verifica della 1.x: ?limit=N (1–1.000.000)
// ferma la scansione dopo N righe; senza, la scansione è completa.
func verifyIntegrity(w http.ResponseWriter, r *http.Request) error {
	_, db, err := queries(r)
	if err != nil {
		return err
	}
	limit := 0
	if v, ok := parseIntParam(r.URL.Query()["limit"], 1, maxVerifyLimit); ok {
		limit = int(v)
	}
	rep, err := audit.Verify(r.Context(), db, limit)
	if err != nil {
		return err
	}
	issues := make([]audit.Value, 0, len(rep.Issues))
	for _, is := range rep.Issues {
		m := []audit.Member{
			{Key: "type", Val: audit.StringValue(is.Type)},
			{Key: "id", Val: audit.NumberValue(float64(is.ID))},
			{Key: "createdAt", Val: isoTime(is.CreatedAt)},
		}
		switch is.Type {
		case audit.IssueHashMismatch:
			m = append(m,
				audit.Member{Key: "expected", Val: audit.StringValue(is.Expected)},
				audit.Member{Key: "got", Val: audit.StringValue(is.Got)})
		case audit.IssueChainGap:
			m = append(m,
				audit.Member{Key: "expectedPrev", Val: optString(is.ExpectedPrev)},
				audit.Member{Key: "gotPrev", Val: optString(is.GotPrev)})
		}
		m = append(m, audit.Member{Key: "message", Val: audit.StringValue(is.Message)})
		issues = append(issues, audit.ObjectValue(m...))
	}
	return writeValue(w, audit.ObjectValue(
		audit.Member{Key: "ok", Val: audit.BoolValue(rep.OK)},
		audit.Member{Key: "scanned", Val: audit.NumberValue(float64(rep.Scanned))},
		audit.Member{Key: "issuesCount", Val: audit.NumberValue(float64(rep.IssuesCount))},
		audit.Member{Key: "tamperingCount", Val: audit.NumberValue(float64(rep.TamperingCount))},
		audit.Member{Key: "issues", Val: audit.ArrayValue(issues...)},
	))
}

// ---------------------------------------------------------------------------
// GET /api/admin/audit-log/target-types
// ---------------------------------------------------------------------------

// targetTypes replica GET /target-types: DISTINCT in ordine, senza vuoti.
func targetTypes(w http.ResponseWriter, r *http.Request) error {
	q, _, err := queries(r)
	if err != nil {
		return err
	}
	types, err := q.AuditTargetTypes(r.Context())
	if err != nil {
		return err
	}
	vals := []audit.Value{}
	for _, t := range types {
		if t != "" {
			vals = append(vals, audit.StringValue(t))
		}
	}
	return writeValue(w, audit.ObjectValue(audit.Member{Key: "targetTypes", Val: audit.ArrayValue(vals...)}))
}

// ---------------------------------------------------------------------------
// Serializzazione
// ---------------------------------------------------------------------------

// writeValue risponde 200 come res.json di Express (JSON.stringify).
func writeValue(w http.ResponseWriter, v audit.Value) error {
	body := audit.Stringify(v)
	h := w.Header()
	h.Set("Content-Type", "application/json; charset=utf-8")
	h.Set("Content-Length", strconv.Itoa(len(body)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(body))
	return nil
}

// jsonColumn legge una colonna JSON come Sequelize (NULL → null).
func jsonColumn(b []byte) (audit.Value, error) {
	if b == nil {
		return audit.NullValue(), nil
	}
	return audit.ParseJSON(b)
}

func optString(p *string) audit.Value {
	if p == nil {
		return audit.NullValue()
	}
	return audit.StringValue(*p)
}

func optInt(p *int32) audit.Value {
	if p == nil {
		return audit.NullValue()
	}
	return audit.NumberValue(float64(*p))
}

// isoTime è Date.prototype.toISOString().
func isoTime(t time.Time) audit.Value {
	return audit.StringValue(t.UTC().Format("2006-01-02T15:04:05.000Z"))
}
