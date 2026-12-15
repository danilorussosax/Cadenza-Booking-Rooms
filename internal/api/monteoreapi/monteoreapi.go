// Package monteoreapi espone le rotte del Monte Ore lato docente con le
// stesse risposte della 1.x (backend/routes/monteOre/teacherProposals.js,
// teacherCalendar.js, teacherAmendments.js, academicYears.js):
//
//	GET    /api/monte-ore/academic-years             anni accademici (autenticato)
//	GET    /api/monte-ore/me/threshold               soglia e vincoli giornalieri
//	GET    /api/monte-ore/me                         proposta dell'anno (creata in bozza) con workflow
//	PUT    /api/monte-ore/me                         note e periodo della bozza
//	POST   /api/monte-ore/me/schedules               nuovo pattern settimanale (201)
//	PATCH  /api/monte-ore/me/schedules/{id}          modifica del pattern
//	DELETE /api/monte-ore/me/schedules/{id}          eliminazione del pattern
//	POST   /api/monte-ore/me/submit                  invio al coordinatore
//	GET    /api/monte-ore/me/calendar                impostazioni e settimane dell'anno
//	POST   /api/monte-ore/me/regenerate-slots        griglia dal pattern
//	GET    /api/monte-ore/me/slots                   celle della griglia
//	POST   /api/monte-ore/me/slots/{id}/toggle       cella (bozza) o variazione (piano approvato)
//	POST   /api/monte-ore/me/amendments/add-new-day  richiesta di un giorno fuori pattern (201)
//	POST   /api/monte-ore/me/slots/{id}/change-time  variazione d'orario di un'occorrenza (201)
//	POST   /api/monte-ore/me/slots/{id}/change-room  variazione d'aula di un'occorrenza (201)
//	POST   /api/monte-ore/me/slots/{id}/move-to      spostamento su un'altra cella (201)
//	POST   /api/monte-ore/me/amendments              variazione libera (201)
//	POST   /api/monte-ore/me/slots/select            selezione di un periodo della bozza
//	GET    /api/monte-ore/me/amendments              variazioni del docente e budget
//
// La logica è nel nucleo internal/monteore (Service); qui ci sono guardia del
// modulo, autenticazione, lettura del corpo e la resa degli errori come le
// rotte della 1.x: alcune rispondono { error, code } da sé, le altre passano
// dal gestore centrale ({ error, code, details, fields, params }), l'invio
// aggiunge violations.
//
// Catena di ogni rotta, come in app.js: requireModuleEnabled('monteOre') →
// authenticate → (rotte /me*) requireApproved e requireTeacher.
//
// Guardia del modulo: si legge institutes."moduleMonteOreEnabled" del primo
// istituto del database del tenant, come moduleGuard.js. È il flag che l'admin
// cambia da PUT /api/structure/module-settings (structureapi lo scrive nello
// stesso database) e che /api/public/institute mostra al frontend. I moduli
// del registro (tenancy.Tenant.HasModule) sono l'entitlement commerciale
// della fase 5 e oggi non possono valere per il Monte Ore: il registro ammette
// solo chiavi minuscole ([a-z][a-z0-9_]*), quindi "monteOre" non è
// memorizzabile e HasModule("monteOre") sarebbe sempre falso.
//
// Differenze volute rispetto alla 1.x:
//
//   - un admin non approvato (pending o rejected) non è admin (decisione del
//     10/12): sulle rotte /me* riceve 403 ACCOUNT_PENDING o ACCOUNT_REJECTED
//     come gli altri utenti non approvati, e GET /academic-years gli mostra la
//     vista del docente. La 1.x lo lascia passare come admin;
//   - la guardia del modulo legge il flag a ogni richiesta: la 1.x lo tiene in
//     una cache di 30 secondi per processo;
//   - un id di pattern o di slot non numerico o fuori da INTEGER risponde
//     come un id inesistente (404 "Riga non trovata" / "Slot non trovato";
//     roomId e targetSlotId oltre INTEGER: "Aula non trovata", "Target non
//     valido"); la 1.x risponde 500 per l'errore di cast del database;
//   - una richiesta senza corpo vale come corpo vuoto: la 1.x (Express 5,
//     req.body undefined) risponde 500 dove legge req.body.x;
//   - POST /me/slots/select con date che non sono stringhe (per esempio
//     ["2027-01-01"], che la 1.x accetta perché il test della regex converte
//     con String) usa il testo convertito;
//   - PUT /me accetta solo date "YYYY-MM-DD" valide (vedi internal/monteore).
package monteoreapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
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
	// Service è il nucleo del Monte Ore, condiviso con le rotte admin.
	// Obbligatorio. Le rotte del docente non generano prenotazioni: non
	// usano Bookings né Notifier.
	Service *monteore.Service
}

// Mux è ciò su cui Register monta le rotte: *http.ServeMux (test) oppure il
// Registrar di httpx.Router.Tenant, che le avvolge con tenant e DB.
type Mux interface {
	Handle(pattern string, handler http.Handler)
}

type handlers struct {
	svc *monteore.Service
}

// Register monta le rotte su mux. La connessione al database dell'istituto
// (reqctx) deve essere già nel contesto e saper aprire transazioni
// (*pgxpool.Conn nella composizione del core). Con dipendenze mancanti va in
// panic, come le altre Register.
func Register(mux Mux, deps Deps) {
	if deps.Authenticate == nil {
		panic("monteoreapi: Deps.Authenticate obbligatorio")
	}
	if deps.Service == nil {
		panic("monteoreapi: Deps.Service obbligatorio")
	}
	h := &handlers{svc: deps.Service}

	// authenticated: requireModuleEnabled('monteOre') + authenticate.
	authenticated := func(pattern string, fn apierror.HandlerFunc) {
		mux.Handle(pattern, moduleGuard(deps.Authenticate(requireIdentity(fn))))
	}
	// teacher: in più requireApproved e requireTeacher.
	teacher := func(pattern string, fn apierror.HandlerFunc) {
		mux.Handle(pattern, moduleGuard(deps.Authenticate(requireApproved(
			access.Require(access.MonteOrePropose)(fn)))))
	}

	teacher("GET /api/monte-ore/me/threshold", h.threshold)
	teacher("GET /api/monte-ore/me", h.me)
	teacher("PUT /api/monte-ore/me", h.updateMe)
	teacher("POST /api/monte-ore/me/schedules", h.createSchedule)
	teacher("PATCH /api/monte-ore/me/schedules/{id}", h.updateSchedule)
	teacher("DELETE /api/monte-ore/me/schedules/{id}", h.deleteSchedule)
	teacher("POST /api/monte-ore/me/submit", h.submit)
	teacher("GET /api/monte-ore/me/calendar", h.calendar)
	teacher("POST /api/monte-ore/me/regenerate-slots", h.regenerateSlots)
	teacher("GET /api/monte-ore/me/slots", h.slots)
	teacher("POST /api/monte-ore/me/slots/{id}/toggle", h.toggleSlot)
	teacher("POST /api/monte-ore/me/amendments/add-new-day", h.addNewDay)
	teacher("POST /api/monte-ore/me/slots/{id}/change-time", h.changeTime)
	teacher("POST /api/monte-ore/me/slots/{id}/change-room", h.changeRoom)
	teacher("POST /api/monte-ore/me/slots/{id}/move-to", h.moveTo)
	teacher("POST /api/monte-ore/me/amendments", h.requestAmendment)
	teacher("POST /api/monte-ore/me/slots/select", h.selectSlots)
	teacher("GET /api/monte-ore/me/amendments", h.amendments)
	authenticated("GET /api/monte-ore/academic-years", h.academicYears)
}

// ---------------------------------------------------------------------------
// Middleware
// ---------------------------------------------------------------------------

// Messaggi e codici della 1.x (middleware/moduleGuard.js e auth.js).
const (
	msgModuleDisabled   = "Modulo non attivo per questa installazione"
	codeModuleDisabled  = "MODULE_DISABLED"
	msgNotAuthenticated = "Non autenticato"
	msgAccountRejected  = "Il tuo account è stato rifiutato dall'amministratore"
	msgAccountPending   = "Account in attesa di approvazione"
)

// moduleGuard è requireModuleEnabled('monteOre'): 404 MODULE_DISABLED con
// { error, code, module } se il modulo è spento per l'istituto. Va prima
// dell'autenticazione, come in app.js.
func moduleGuard(next http.Handler) http.Handler {
	return apierror.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		enabled, err := moduleEnabled(r)
		if err != nil {
			return err
		}
		// Entitlement: il modulo deve essere anche acquistato dall'istituto
		// (registro); il flag dell'admin da solo non basta.
		if !tenancy.ModuleEnabledInContext(r.Context(), tenancy.ModuleMonteOre, enabled) {
			return apierror.New(codeModuleDisabled, msgModuleDisabled,
				apierror.WithStatus(http.StatusNotFound), apierror.WithExtra("module", "monteOre"))
		}
		next.ServeHTTP(w, r)
		return nil
	})
}

func moduleEnabled(r *http.Request) (bool, error) {
	db, err := tenantDB(r)
	if err != nil {
		return false, err
	}
	on, err := tenantdb.New(db).MoModuleEnabled(r.Context())
	if isNoRows(err) {
		// Nessun istituto (installazione nuova): moduli attivi.
		return true, nil
	}
	return on, err
}

// requireApproved è requireApproved della 1.x senza il passaggio libero
// degli admin: un admin non approvato non è admin (vedi il commento del
// pacchetto).
func requireApproved(next http.Handler) http.Handler {
	return apierror.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		id, ok := auth.IdentityFromContext(r.Context())
		if !ok {
			return apierror.HTTP(http.StatusUnauthorized, msgNotAuthenticated)
		}
		switch id.User.Status {
		case auth.StatusApproved:
			next.ServeHTTP(w, r)
			return nil
		case auth.StatusRejected:
			return apierror.New(auth.CodeAccountRejected, msgAccountRejected, apierror.WithStatus(http.StatusForbidden))
		}
		return apierror.New(auth.CodeAccountPending, msgAccountPending, apierror.WithStatus(http.StatusForbidden))
	})
}

// requireIdentity è una seconda difesa dietro Authenticate.
func requireIdentity(next apierror.HandlerFunc) apierror.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		if _, ok := auth.IdentityFromContext(r.Context()); !ok {
			return apierror.HTTP(http.StatusUnauthorized, msgNotAuthenticated)
		}
		return next(w, r)
	}
}

func identity(r *http.Request) auth.User {
	id, _ := auth.IdentityFromContext(r.Context())
	return id.User
}

// isAdmin: chi può decidere il Monte Ore (admin approvato o ruolo con
// monteore.approve): vede tutti gli anni accademici.
func isAdmin(u auth.User) bool {
	return access.Can(u, access.MonteOreApprove)
}

// ---------------------------------------------------------------------------
// Database
// ---------------------------------------------------------------------------

var errNoTenantDB = errors.New("monteoreapi: nessun database dell'istituto nel contesto")

func tenantDB(r *http.Request) (tenantdb.DBTX, error) {
	db, ok := reqctx.TenantDB(r.Context())
	if !ok {
		return nil, errNoTenantDB
	}
	return db, nil
}

// txDB è la connessione del tenant che apre transazioni (*pgxpool.Conn).
func txDB(r *http.Request) (monteore.DB, error) {
	db, err := tenantDB(r)
	if err != nil {
		return nil, err
	}
	d, ok := db.(monteore.DB)
	if !ok {
		return nil, fmt.Errorf("monteoreapi: la connessione del tenant (%T) non apre transazioni", db)
	}
	return d, nil
}

// pathID legge {id} come PostgreSQL legge un INTEGER da testo (spazi ai
// lati, segno facoltativo, cifre). Un valore che PostgreSQL non accetta vale
// 0, che non trova nulla (la 1.x risponde 500 per l'errore di cast).
func pathID(r *http.Request) int64 {
	s := strings.TrimSpace(r.PathValue("id"))
	id, err := strconv.ParseInt(s, 10, 32)
	if err != nil || id <= 0 {
		return 0
	}
	return id
}

// ---------------------------------------------------------------------------
// Corpo e anno della richiesta
// ---------------------------------------------------------------------------

// maxBodyBytes è il limit '2mb' di express.json nella 1.x.
const maxBodyBytes = 2 << 20

const msgMalformedJSON = "Corpo della richiesta non valido: JSON malformato"

// body sono i campi di primo livello del corpo, come JSON grezzo (req.body
// della 1.x; campo assente = nil).
type body map[string]json.RawMessage

// readBody legge il corpo come express.json (strict): JSON non valido o non
// oggetto/array → 400, un array o nessun corpo → nessun campo, oltre i 2 MB
// → 413. Gli altri tipi di contenuto non hanno campi.
func readBody(w http.ResponseWriter, r *http.Request) (body, error) {
	fields := body{}
	if r.Body == nil {
		return fields, nil
	}
	mediaType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if mediaType != "application/json" {
		return fields, nil
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	data, err := io.ReadAll(r.Body)
	if err != nil {
		return nil, err
	}
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return fields, nil
	}
	if !json.Valid(trimmed) || (trimmed[0] != '{' && trimmed[0] != '[') {
		return nil, apierror.HTTP(http.StatusBadRequest, msgMalformedJSON)
	}
	if trimmed[0] == '[' {
		return fields, nil
	}
	if err := json.Unmarshal(trimmed, &fields); err != nil {
		return nil, apierror.HTTP(http.StatusBadRequest, msgMalformedJSON)
	}
	return fields, nil
}

// str è il valore del campo se è una stringa JSON, altrimenti nil.
func (b body) str(name string) any {
	raw := bytes.TrimSpace(b[name])
	if len(raw) == 0 || raw[0] != '"' {
		return nil
	}
	var s string
	if json.Unmarshal(raw, &s) != nil {
		return nil
	}
	return s
}

// queryStr è req.query[name] se è una stringa (un solo valore), altrimenti
// nil: con il parser "simple" di Express 5 un parametro ripetuto è un array.
func queryStr(r *http.Request, name string) any {
	v := r.URL.Query()[name]
	if len(v) != 1 {
		return nil
	}
	return v[0]
}

// teacherYear è resolveTeacherYear(req): anno esplicito (body.academicYear,
// body.year, query.academicYear, query.year) o anno bersaglio del docente.
func (h *handlers) teacherYear(r *http.Request, b body) (string, error) {
	db, err := tenantDB(r)
	if err != nil {
		return "", err
	}
	explicit := monteore.YearParam(b.str("academicYear"), b.str("year"),
		queryStr(r, "academicYear"), queryStr(r, "year"))
	return h.svc.TeacherYear(r.Context(), db, explicit)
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
	hd := w.Header()
	hd.Set("Content-Type", "application/json; charset=utf-8")
	hd.Set("Content-Length", strconv.Itoa(len(data)))
	w.WriteHeader(status)
	_, _ = w.Write(data)
	return nil
}

// errMode è il modo in cui la rotta della 1.x rende gli errori del dominio.
type errMode int

const (
	// central: next(err), gestore centrale di app.js:
	// { error, code, details, fields, params }.
	central errMode = iota
	// direct: la rotta risponde da sé res.status(err.status).json({ error,
	// code }) a ogni errore con status: niente params. Gli errori dei
	// vincoli del database (details, fields) non hanno status nella 1.x e
	// passano comunque dal gestore centrale.
	direct
	// submit: come central, ma un errore con violations risponde
	// { error, code, violations }.
	submit
)

// domainErr converte un *monteore.Error nella risposta della 1.x; gli altri
// errori restano invariati (500 generico).
func domainErr(err error, mode errMode) error {
	e, ok := monteore.AsError(err)
	if !ok {
		return err
	}
	if mode == submit && e.Violations != nil {
		return apierror.New(apierror.Code(e.Code), e.Message, apierror.WithStatus(e.Status),
			apierror.WithExtra("violations", e.Violations))
	}
	out := &apierror.Error{Status: e.Status, Code: apierror.Code(e.Code), Message: e.Message, Cause: err}
	if len(e.Details) > 0 {
		out.Details = e.Details
	}
	if len(e.Fields) > 0 {
		out.Fields = e.Fields
	}
	if mode != direct && e.Params != nil {
		out.Params = map[string]any{}
		for _, k := range e.Params.Keys() {
			out.Params[k], _ = e.Params.Get(k)
		}
	}
	return out
}

func isNoRows(err error) bool { return errors.Is(err, pgx.ErrNoRows) }
