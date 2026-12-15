// Package monteoreadminapi espone le rotte del Monte Ore lato coordinatore
// (/api/admin/monte-ore/*) con le stesse risposte della 1.x
// (backend/routes/monteOre/{adminProposals,amendmentDecisions,
// amendmentInbox,adminAcademicYears,examSessions,settings,suspensions}.js)
// sopra il nucleo internal/monteore:
//
//	GET    /api/admin/monte-ore                          proposte (filtri e paginazione)
//	GET    /api/admin/monte-ore/{id}                     dettaglio con workflow
//	POST   /api/admin/monte-ore/{id}/schedules           pattern aggiunto dall'admin
//	PATCH  /api/admin/monte-ore/{id}/schedules/{sid}     pattern modificato
//	DELETE /api/admin/monte-ore/{id}/schedules/{sid}     pattern eliminato
//	GET    /api/admin/monte-ore/{id}/preview             anteprima della generazione
//	POST   /api/admin/monte-ore/{id}/preview             anteprima con le aule indicate
//	POST   /api/admin/monte-ore/{id}/approve             approvazione e generazione
//	POST   /api/admin/monte-ore/{id}/reject              rifiuto
//	POST   /api/admin/monte-ore/{id}/generate            generazione (anche anni senza calendario)
//	POST   /api/admin/monte-ore/{id}/unlock              annulla la generazione
//	POST   /api/admin/monte-ore/{id}/revert-to-draft     riporta in bozza
//	GET    /api/admin/monte-ore/{id}/amendments          variazioni della proposta
//	POST   /api/admin/monte-ore/{id}/revalidate          rettifica amministrativa
//	POST   /api/admin/monte-ore/{id}/amendments/{aid}/approve
//	POST   /api/admin/monte-ore/{id}/amendments/{aid}/reject
//	GET    /api/admin/monte-ore/amendments               inbox delle variazioni
//	GET    /api/admin/monte-ore/amendments/pending/count variazioni in attesa
//	GET    /api/admin/monte-ore/settings/list            impostazioni di tutti gli anni
//	GET    /api/admin/monte-ore/settings                 impostazioni dell'anno
//	PUT    /api/admin/monte-ore/settings                 crea o aggiorna l'anno
//	GET|POST /api/admin/monte-ore/suspensions, PATCH|DELETE …/suspensions/{id}
//	GET|POST /api/admin/monte-ore/exam-sessions, PATCH|DELETE …/exam-sessions/{id}
//	POST   /api/admin/monte-ore/academic-years/preview
//	POST   /api/admin/monte-ore/academic-years
//	POST   /api/admin/monte-ore/academic-years/{academicYear}/status
//	POST   /api/admin/monte-ore/academic-years/{academicYear}/activate-for-teachers
//
// Restano fuori l'import Excel (POST /import) e il suo modello
// (GET /import-template.xlsx), che spettano al processor.
//
// Catena di ogni rotta, come app.js e i router della 1.x: guardia del modulo
// (404 MODULE_DISABLED prima ancora dell'autenticazione), autenticazione,
// requireRole('admin'), admin approvato e, sulle modifiche a una proposta,
// rejectArchivedYear (409 ACADEMIC_YEAR_ARCHIVED). Stati, codici, messaggi e
// campi JSON sono quelli della 1.x, compresa la forma ridotta { error, code }
// delle rotte che rispondono da sé agli errori con stato.
//
// Differenze volute rispetto alla 1.x:
//
//   - serve un admin approvato (decisione del 10/12, difetto 13 del piano):
//     un admin in attesa o rifiutato riceve 403 ACCOUNT_PENDING o
//     ACCOUNT_REJECTED come requireApproved;
//   - un id non numerico o fuori dall'intervallo di INTEGER risponde come
//     un id inesistente (404, o lista vuota per le variazioni); la 1.x
//     risponde 500 per l'errore di cast di PostgreSQL. Lo stesso per i
//     filtri ?status con un valore fuori dall'ENUM, che qui non trovano
//     nulla;
//   - senza corpo (o con un corpo che non è un oggetto JSON) i campi valgono
//     assenti: la 1.x su req.body undefined risponde 500 dove legge
//     req.body.x senza "?.";
//   - le date del corpo si leggono solo come "YYYY-MM-DD" (PostgreSQL ne
//     accetta altre forme, la 1.x le scrive così come arrivano);
//   - activate-for-teachers su un anno già attivo lo lascia attivo (la 1.x
//     lo disattiva: vedi monteore.ActivateForTeachers);
//   - la guardia del modulo legge il flag a ogni richiesta (la 1.x lo tiene
//     in cache per 30 s per processo).
package monteoreadminapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/access"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/monteore"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/reqctx"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/tenancy"
)

// Deps sono le dipendenze delle rotte.
type Deps struct {
	// Authenticate verifica il token e mette l'identità nel contesto
	// (authenticate della 1.x). Obbligatorio.
	Authenticate func(http.Handler) http.Handler
	// MonteOre è il nucleo, configurato con Bookings (approvazione,
	// generazione, sblocco, decisioni, calendario) e Notifier (mail
	// monte_ore_*, di norma *mail.Mailer). Obbligatorio.
	MonteOre *monteore.Service
	// Logger; nil → slog.Default().
	Logger *slog.Logger
}

// Mux è ciò su cui Register monta le rotte: *http.ServeMux (test) oppure il
// Registrar di httpx.Router.Tenant, che le avvolge con tenant e DB.
type Mux interface {
	Handle(pattern string, handler http.Handler)
}

type handlers struct {
	mo  *monteore.Service
	log *slog.Logger
}

const base = "/api/admin/monte-ore"

// Register monta le rotte su mux. La connessione al database dell'istituto
// (reqctx) deve essere già nel contesto e saper aprire transazioni
// (*pgxpool.Conn nella composizione del core). Con dipendenze mancanti va in
// panic, come le altre Register.
func Register(mux Mux, deps Deps) {
	if deps.Authenticate == nil {
		panic("monteoreadminapi: Deps.Authenticate obbligatorio")
	}
	if deps.MonteOre == nil {
		panic("monteoreadminapi: Deps.MonteOre obbligatorio")
	}
	h := &handlers{mo: deps.MonteOre, log: deps.Logger}
	if h.log == nil {
		h.log = slog.Default()
	}
	route := func(pattern string, archived bool, fn apierror.HandlerFunc) {
		method, path, _ := strings.Cut(pattern, " ")
		var next http.Handler = fn
		if archived {
			next = h.rejectArchivedYear(fn)
		}
		chain := moduleGuard(deps.Authenticate(access.Require(access.MonteOreApprove)(requireApprovedAdmin(next))))
		mux.Handle(method+" "+base+path, chain)
	}

	// Rotte concrete: in ServeMux vincono comunque sulle rotte con {id}.
	route("POST /academic-years/preview", false, h.previewYear)
	route("POST /academic-years", false, h.createYear)
	route("POST /academic-years/{academicYear}/status", false, h.yearStatus)
	route("POST /academic-years/{academicYear}/activate-for-teachers", false, h.activateYear)

	route("GET /exam-sessions", false, h.listExamSessions)
	route("POST /exam-sessions", false, h.createSuspension(true))
	route("PATCH /exam-sessions/{id}", false, h.updateSuspension(true))
	route("DELETE /exam-sessions/{id}", false, h.deleteSuspension(true))

	route("GET /settings/list", false, h.settingsList)
	route("GET /settings", false, h.getSettings)
	route("PUT /settings", false, h.putSettings)

	route("GET /suspensions", false, h.listSuspensions)
	route("POST /suspensions", false, h.createSuspension(false))
	route("PATCH /suspensions/{id}", false, h.updateSuspension(false))
	route("DELETE /suspensions/{id}", false, h.deleteSuspension(false))

	route("GET /amendments", false, h.inbox)
	route("GET /amendments/pending/count", false, h.pendingCount)

	route("GET ", false, h.listProposals)
	route("GET /{$}", false, h.listProposals)
	route("GET /{id}", false, h.proposal)
	route("PATCH /{id}/schedules/{sid}", true, h.schedule(monteore.ScheduleUpdate))
	route("POST /{id}/schedules", true, h.schedule(monteore.ScheduleCreate))
	route("DELETE /{id}/schedules/{sid}", true, h.schedule(monteore.ScheduleDelete))
	route("GET /{id}/preview", false, h.preview(false))
	route("POST /{id}/preview", true, h.preview(true))
	route("POST /{id}/approve", true, h.approve)
	route("POST /{id}/reject", true, h.reject)
	route("POST /{id}/generate", true, h.generate)
	route("POST /{id}/unlock", true, h.unlock)
	route("POST /{id}/revert-to-draft", true, h.revertToDraft)

	route("GET /{id}/amendments", false, h.amendments)
	route("POST /{id}/revalidate", true, h.revalidate)
	route("POST /{id}/amendments/{aid}/approve", true, h.approveAmendment)
	route("POST /{id}/amendments/{aid}/reject", true, h.rejectAmendment)
}

// ---------------------------------------------------------------------------
// Catena: modulo, admin approvato, anno archiviato
// ---------------------------------------------------------------------------

// moduleGuard è requireModuleEnabled('monteOre'): con il modulo spento
// tutte le rotte rispondono 404 MODULE_DISABLED, anche senza login.
func moduleGuard(next http.Handler) http.Handler {
	return apierror.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		db, err := tenantDB(r)
		if err != nil {
			return err
		}
		enabled, err := tenantdb.New(db).MoAdmModuleEnabled(r.Context())
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			enabled = true // nessun istituto: moduli attivi per default
		case err != nil:
			return err
		}
		// Entitlement: il modulo deve essere anche acquistato dall'istituto.
		if !tenancy.ModuleEnabledInContext(r.Context(), tenancy.ModuleMonteOre, enabled) {
			return writeJSON(w, http.StatusNotFound, struct {
				Error  string `json:"error"`
				Code   string `json:"code"`
				Module string `json:"module"`
			}{"Modulo non attivo per questa installazione", "MODULE_DISABLED", "monteOre"})
		}
		next.ServeHTTP(w, r)
		return nil
	})
}

// requireApprovedAdmin: dopo la decisione del 10/12 le rotte admin
// richiedono un admin approvato (requireRole della 1.x non guarda lo stato).
func requireApprovedAdmin(next http.Handler) http.Handler {
	return apierror.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		id, ok := auth.IdentityFromContext(r.Context())
		if !ok {
			return apierror.HTTP(http.StatusUnauthorized, "Non autenticato")
		}
		switch id.User.Status {
		case auth.StatusApproved:
			next.ServeHTTP(w, r)
			return nil
		case auth.StatusRejected:
			return apierror.New(auth.CodeAccountRejected, "Il tuo account è stato rifiutato dall'amministratore",
				apierror.WithStatus(http.StatusForbidden))
		}
		return apierror.New(auth.CodeAccountPending, "Account in attesa di approvazione",
			apierror.WithStatus(http.StatusForbidden))
	})
}

// rejectArchivedYear è il middleware omonimo di routes/monteOre/shared.js.
func (h *handlers) rejectArchivedYear(next apierror.HandlerFunc) apierror.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		db, err := tenantDB(r)
		if err != nil {
			return err
		}
		if err := h.mo.CheckYearNotArchived(r.Context(), db, r.PathValue("id")); err != nil {
			return writeError(w, err)
		}
		return next(w, r)
	}
}

// ---------------------------------------------------------------------------
// Richiesta
// ---------------------------------------------------------------------------

var errNoTenantDB = errors.New("monteoreadminapi: nessun database dell'istituto nel contesto")

func tenantDB(r *http.Request) (tenantdb.DBTX, error) {
	db, ok := reqctx.TenantDB(r.Context())
	if !ok {
		return nil, errNoTenantDB
	}
	return db, nil
}

// txDB è la connessione del tenant come monteore.DB (apre transazioni).
func txDB(r *http.Request) (monteore.DB, error) {
	db, err := tenantDB(r)
	if err != nil {
		return nil, err
	}
	d, ok := db.(monteore.DB)
	if !ok {
		return nil, fmt.Errorf("monteoreadminapi: la connessione del tenant (%T) non apre transazioni", db)
	}
	return d, nil
}

func identity(r *http.Request) auth.User {
	id, _ := auth.IdentityFromContext(r.Context())
	return id.User
}

// maxBodyBytes è il limit di express.json nella 1.x.
const maxBodyBytes = 2 << 20

// body sono i campi di primo livello del corpo (req.body; assente =
// undefined).
type body map[string]json.RawMessage

// readBody legge il corpo come express.json ed express.urlencoded: JSON non
// valido → 400, un JSON che non è un oggetto o nessun corpo → nessun campo.
func readBody(w http.ResponseWriter, r *http.Request) (body, error) {
	fields := body{}
	if r.Body == nil {
		return fields, nil
	}
	mediaType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	switch mediaType {
	case "application/json":
		data, err := io.ReadAll(r.Body)
		if err != nil {
			return nil, err
		}
		trimmed := bytes.TrimSpace(data)
		if len(trimmed) == 0 {
			return fields, nil
		}
		if !json.Valid(trimmed) {
			return nil, apierror.HTTP(http.StatusBadRequest, "Corpo della richiesta non valido: JSON malformato")
		}
		if trimmed[0] != '{' {
			return fields, nil
		}
		if err := json.Unmarshal(trimmed, &fields); err != nil {
			return nil, apierror.HTTP(http.StatusBadRequest, "Corpo della richiesta non valido: JSON malformato")
		}
	case "application/x-www-form-urlencoded":
		if err := r.ParseForm(); err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				return nil, err
			}
			return nil, apierror.HTTP(http.StatusBadRequest, "Corpo della richiesta non valido")
		}
		for k, v := range r.PostForm {
			if len(v) > 0 {
				b, _ := json.Marshal(v[0])
				fields[k] = b
			}
		}
	}
	return fields, nil
}

// isTrue è body.k === true.
func (b body) isTrue(k string) bool { return bytes.Equal(bytes.TrimSpace(b[k]), []byte("true")) }

// isFalse è body.k === false.
func (b body) isFalse(k string) bool { return bytes.Equal(bytes.TrimSpace(b[k]), []byte("false")) }

// str è il campo se è una stringa.
func (b body) str(k string) (string, bool) {
	var s string
	if raw, ok := b[k]; ok && json.Unmarshal(raw, &s) == nil && len(bytes.TrimSpace(raw)) > 0 && raw[0] == '"' {
		return s, true
	}
	return "", false
}

// queryString è req.query.k quando è una stringa (un parametro ripetuto è
// un array nella 1.x).
func queryString(q url.Values, k string) (string, bool) {
	v := q[k]
	if len(v) != 1 {
		return "", false
	}
	return v[0], true
}

// readYearParam è readYearParam di academicYearContext.js: body.academicYear,
// body.year, query.academicYear, query.year (la prima stringa non vuota).
func readYearParam(r *http.Request, b body) string {
	for _, k := range []string{"academicYear", "year"} {
		if s, ok := b.str(k); ok && strings.TrimSpace(s) != "" {
			return s
		}
	}
	q := r.URL.Query()
	for _, k := range []string{"academicYear", "year"} {
		if s, ok := queryString(q, k); ok && strings.TrimSpace(s) != "" {
			return s
		}
	}
	return ""
}

var digitsRe = regexp.MustCompile(`^\s*[+-]?\d+\s*$`)

// pathNumber è Number(req.params[k]) per un id: -1 se non è un intero
// valido (nessuna riga: 404 come un id inesistente).
func pathNumber(r *http.Request, k string) int64 {
	s := r.PathValue(k)
	if !digitsRe.MatchString(s) {
		return -1
	}
	n, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
	if err != nil || n <= 0 || n > math.MaxInt32 {
		return -1
	}
	return n
}

// ---------------------------------------------------------------------------
// Risposte
// ---------------------------------------------------------------------------

// writeJSON scrive v come res.json di Express: nessun escape HTML, niente a
// capo finale.
func writeJSON(w http.ResponseWriter, status int, v any) error {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return err
	}
	data := bytes.TrimSuffix(buf.Bytes(), []byte("\n"))
	h := w.Header()
	h.Set("Content-Type", "application/json; charset=utf-8")
	h.Set("Content-Length", strconv.Itoa(len(data)))
	w.WriteHeader(status)
	_, _ = w.Write(data)
	return nil
}

// sequelizeLike dice se l'errore di dominio corrisponde a un errore di
// Sequelize della 1.x (validazione del modello o vincolo del database), che
// non ha "status" e passa sempre dal gestore centrale.
func sequelizeLike(e *monteore.Error) bool {
	if len(e.Details) > 0 {
		return true
	}
	switch e.Code {
	case "UNIQUE_VIOLATION", "EXCLUSION_VIOLATION", "FK_VIOLATION", "CHECK_VIOLATION":
		return true
	}
	return false
}

// writeError scrive l'errore come il gestore centrale di app.js: { error,
// code, details, fields, params } con i soli campi valorizzati (e le
// chiavi proprie di DUPLICATE). Gli errori non di dominio restano a
// apierror (500 generico).
func writeError(w http.ResponseWriter, err error) error {
	var dup *monteore.DuplicateError
	if errors.As(err, &dup) {
		o := monteore.NewObject("error", dup.Err.Message, "code", dup.Err.Code)
		o.Set(dup.Key, mustJS(dup.Existing))
		return writeJSON(w, dup.Err.Status, o)
	}
	e, ok := monteore.AsError(err)
	if !ok {
		return err
	}
	o := monteore.NewObject("error", e.Message)
	if e.Code != "" {
		o.Set("code", e.Code)
	}
	if len(e.Details) > 0 {
		o.Set("details", mustJS(e.Details))
	}
	if len(e.Fields) > 0 {
		o.Set("fields", mustJS(e.Fields))
	}
	if e.Params != nil {
		o.Set("params", e.Params)
	}
	if len(e.Violations) > 0 {
		o.Set("violations", mustJS(e.Violations))
	}
	return writeJSON(w, e.Status, o)
}

// writeStatusError è il catch delle rotte che rispondono da sé
// (if (err.status) res.status(err.status).json({ error, code })): solo
// messaggio e codice; gli errori di Sequelize e gli altri vanno al gestore
// centrale.
func writeStatusError(w http.ResponseWriter, err error) error {
	var dup *monteore.DuplicateError
	if errors.As(err, &dup) {
		return writeError(w, err)
	}
	e, ok := monteore.AsError(err)
	if !ok || sequelizeLike(e) {
		return writeError(w, err)
	}
	o := monteore.NewObject("error", e.Message)
	if e.Code != "" {
		o.Set("code", e.Code)
	}
	return writeJSON(w, e.Status, o)
}

// mustJS converte un valore Go nel modello JSON ordinato di monteore.
func mustJS(v any) any {
	b, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	out, err := monteore.ParseJS(b)
	if err != nil {
		return nil
	}
	return out
}

// respond scrive v o l'errore con il gestore centrale.
func respond(w http.ResponseWriter, status int, v any, err error) error {
	if err != nil {
		return writeError(w, err)
	}
	return writeJSON(w, status, v)
}
