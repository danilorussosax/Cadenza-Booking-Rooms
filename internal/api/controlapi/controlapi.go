// Package controlapi espone le API del control-plane (console SaaS): elenco e
// creazione degli istituti con avvio del provisioning, stato del
// provisioning, sospensione e riattivazione, assegnazione dei moduli e
// abbandono di un provisioning mai completato.
//
// È un server HTTP separato dal core, con credenziali proprie: ogni rotta
// tranne GET /api/health richiede «Authorization: Bearer <token>», con il
// token statico degli operatori (CONTROL_PLANE_TOKEN) confrontato a tempo
// costante. Non tocca mai i dati applicativi dei tenant.
//
// Rotte (JSON, errori { error, code }):
//
//	GET  /api/health                             liveness, senza token
//	GET  /api/control/modules                    catalogo dei moduli
//	GET  /api/control/institutes                 ?status=&after=&limit=
//	POST /api/control/institutes                 crea e avvia il provisioning (202)
//	GET  /api/control/institutes/{id}            istituto, esecuzione, checkpoint
//	POST /api/control/institutes/{id}/provision  riprova o riprende (202)
//	POST /api/control/institutes/{id}/suspend    { reason }
//	POST /api/control/institutes/{id}/resume     { reason }
//	PUT  /api/control/institutes/{id}/modules    { modules: [...], reason }
//	POST /api/control/institutes/{id}/abandon    compensazione, solo se mai attivo
package controlapi

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"
	"uuid"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/health"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/platform"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/provisioning"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/tenancy"
)

// MinTokenLen è la lunghezza minima del token degli operatori.
const MinTokenLen = 32

// maxBody è il limite dei corpi JSON.
const maxBody = 64 << 10

// Deps sono le dipendenze del server.
type Deps struct {
	// Service gestisce gli istituti. Obbligatorio.
	Service *provisioning.Service
	// Token è il token statico degli operatori (almeno MinTokenLen byte).
	Token string
	// Domain dà l'host predefinito degli istituti nuovi (<slug>.<dominio>).
	Domain tenancy.Domain
	// Log; nil = slog.Default().
	Log *slog.Logger
}

// New costruisce l'handler del control-plane.
func New(d Deps) (http.Handler, error) {
	if d.Service == nil {
		return nil, errors.New("controlapi: Service obbligatorio")
	}
	if len(d.Token) < MinTokenLen {
		return nil, errors.New("controlapi: token degli operatori troppo corto")
	}
	if d.Domain.IsZero() {
		return nil, errors.New("controlapi: dominio base obbligatorio")
	}
	if d.Log == nil {
		d.Log = slog.Default()
	}
	h := &handlers{svc: d.Service, domain: d.Domain, log: d.Log}

	api := http.NewServeMux()
	api.HandleFunc("GET /api/control/modules", h.modules)
	api.HandleFunc("GET /api/control/institutes", h.list)
	api.HandleFunc("POST /api/control/institutes", h.create)
	api.HandleFunc("GET /api/control/institutes/{id}", h.status)
	api.HandleFunc("POST /api/control/institutes/{id}/provision", h.provision)
	api.HandleFunc("POST /api/control/institutes/{id}/suspend", h.suspend)
	api.HandleFunc("POST /api/control/institutes/{id}/resume", h.resume)
	api.HandleFunc("PUT /api/control/institutes/{id}/modules", h.setModules)
	api.HandleFunc("POST /api/control/institutes/{id}/abandon", h.abandon)
	api.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "Risorsa non trovata")
	})

	root := http.NewServeMux()
	root.Handle("GET /api/health", health.Liveness(nil))
	root.Handle("/", requireToken(d.Token, api))
	return root, nil
}

// requireToken confronta il token Bearer con quello atteso a tempo costante:
// si confrontano gli hash SHA-256, così nemmeno la lunghezza trapela.
func requireToken(token string, next http.Handler) http.Handler {
	want := sha256.Sum256([]byte(token))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		sum := sha256.Sum256([]byte(got))
		if subtle.ConstantTimeCompare(sum[:], want[:]) != 1 || !ok {
			w.Header().Set("WWW-Authenticate", `Bearer realm="control-plane"`)
			writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "Token dell'operatore mancante o non valido")
			return
		}
		next.ServeHTTP(w, r)
	})
}

type handlers struct {
	svc    *provisioning.Service
	domain tenancy.Domain
	log    *slog.Logger
}

// ---------------------------------------------------------------------------
// DTO
// ---------------------------------------------------------------------------

type instituteJSON struct {
	ID            string    `json:"id"`
	Slug          string    `json:"slug"`
	CanonicalHost string    `json:"canonicalHost"`
	Status        string    `json:"status"`
	Serviceable   bool      `json:"serviceable"`
	Timezone      string    `json:"timezone"`
	Modules       []string  `json:"modules"`
	Plan          string    `json:"plan"`
	Shard         string    `json:"shard"`
	DBName        string    `json:"dbName"`
	HasDBSecret   bool      `json:"hasDbSecret"`
	SchemaVersion int64     `json:"schemaVersion"`
	CreatedAt     time.Time `json:"createdAt"`
	UpdatedAt     time.Time `json:"updatedAt"`
}

func toInstitute(i platform.Institute) instituteJSON {
	mods := i.Modules
	if mods == nil {
		mods = []string{}
	}
	return instituteJSON{
		ID: i.ID.String(), Slug: i.Slug, CanonicalHost: i.CanonicalHost,
		Status: string(i.Status), Serviceable: i.Status.Serviceable(), Timezone: i.Timezone,
		Modules: mods, Plan: i.Plan, Shard: i.Shard, DBName: i.DBName,
		HasDBSecret: i.DBSecretRef != "", SchemaVersion: i.SchemaVersion,
		CreatedAt: i.CreatedAt, UpdatedAt: i.UpdatedAt,
	}
}

type runJSON struct {
	State          string     `json:"state"`
	Holder         string     `json:"holder,omitempty"`
	LeaseExpiresAt *time.Time `json:"leaseExpiresAt,omitempty"`
	Runs           int        `json:"runs"`
	FailedStep     string     `json:"failedStep,omitempty"`
	LastError      string     `json:"lastError,omitempty"`
	StartedAt      time.Time  `json:"startedAt"`
	FinishedAt     *time.Time `json:"finishedAt,omitempty"`
}

func timePtr(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

func toRun(r *platform.ProvisioningRun) *runJSON {
	if r == nil {
		return nil
	}
	return &runJSON{
		State: string(r.State), Holder: r.Holder, LeaseExpiresAt: timePtr(r.LeaseExpiresAt),
		Runs: r.Runs, FailedStep: string(r.FailedStep), LastError: r.LastError,
		StartedAt: r.StartedAt, FinishedAt: timePtr(r.FinishedAt),
	}
}

type checkpointJSON struct {
	Step       string     `json:"step"`
	Phase      string     `json:"phase"`
	State      string     `json:"state"`
	Attempt    int        `json:"attempt"`
	LastError  string     `json:"lastError,omitempty"`
	StartedAt  time.Time  `json:"startedAt"`
	FinishedAt *time.Time `json:"finishedAt,omitempty"`
}

type statusJSON struct {
	Institute   instituteJSON    `json:"institute"`
	Run         *runJSON         `json:"provisioning"`
	Checkpoints []checkpointJSON `json:"checkpoints"`
}

func toStatus(rep provisioning.Report) statusJSON {
	out := statusJSON{Institute: toInstitute(rep.Institute), Run: toRun(rep.Run), Checkpoints: []checkpointJSON{}}
	for _, c := range rep.Checkpoints {
		out.Checkpoints = append(out.Checkpoints, checkpointJSON{
			Step: string(c.Step), Phase: string(c.Step.Phase()), State: string(c.State),
			Attempt: c.Attempt, LastError: c.LastError, StartedAt: c.StartedAt, FinishedAt: timePtr(c.FinishedAt),
		})
	}
	return out
}

// ---------------------------------------------------------------------------
// Rotte
// ---------------------------------------------------------------------------

func (h *handlers) modules(w http.ResponseWriter, _ *http.Request) {
	type moduleJSON struct {
		Key          string `json:"key"`
		LegacyKey    string `json:"legacyKey"`
		LegacyColumn string `json:"legacyColumn"`
	}
	out := []moduleJSON{}
	for _, m := range tenancy.ModuleCatalog() {
		out = append(out, moduleJSON{m.Key, m.LegacyKey, m.LegacyColumn})
	}
	writeJSON(w, http.StatusOK, map[string]any{"modules": out, "default": platform.DefaultModules()})
}

func (h *handlers) list(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	opt := platform.ListOptions{Status: platform.Status(q.Get("status")), AfterSlug: q.Get("after")}
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 1000 {
			writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", "limit deve essere un intero fra 1 e 1000")
			return
		}
		opt.Limit = n
	}
	list, err := h.svc.List(r.Context(), opt)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	out := make([]instituteJSON, 0, len(list))
	for _, i := range list {
		out = append(out, toInstitute(i))
	}
	writeJSON(w, http.StatusOK, map[string]any{"institutes": out})
}

type createBody struct {
	Slug     string    `json:"slug"`
	Host     string    `json:"host"`
	Timezone string    `json:"timezone"`
	Plan     string    `json:"plan"`
	Shard    string    `json:"shard"`
	Modules  *[]string `json:"modules"`
	// Provision, se false, registra l'istituto senza avviare il
	// provisioning (default true).
	Provision *bool `json:"provision"`
}

func (h *handlers) create(w http.ResponseWriter, r *http.Request) {
	var b createBody
	if !readJSON(w, r, &b, true) {
		return
	}
	if err := tenancy.ValidateSlug(b.Slug); err != nil {
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", "Slug non valido")
		return
	}
	host := b.Host
	if host == "" {
		host = h.domain.Host(b.Slug)
	}
	n := platform.NewInstitute{Slug: b.Slug, CanonicalHost: host, Timezone: b.Timezone, Plan: b.Plan, Shard: b.Shard}
	if b.Modules != nil {
		n.Modules = *b.Modules
		if n.Modules == nil { // "modules": null
			n.Modules = []string{}
		}
	}
	inst, err := h.svc.Create(r.Context(), n)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	h.log.Info("istituto creato dal control-plane", "istituto", inst.ID, "slug", inst.Slug)
	if b.Provision != nil && !*b.Provision {
		writeJSON(w, http.StatusCreated, statusJSON{Institute: toInstitute(inst), Checkpoints: []checkpointJSON{}})
		return
	}
	h.startAndReport(w, r, inst.ID)
}

// startAndReport avvia il provisioning in background e risponde 202 con lo
// stato; 200 se l'istituto era già attivo.
func (h *handlers) startAndReport(w http.ResponseWriter, r *http.Request, id uuid.UUID) {
	_, started, err := h.svc.StartProvision(r.Context(), id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	rep, err := h.svc.Status(r.Context(), id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	code := http.StatusOK
	if started {
		code = http.StatusAccepted
		w.Header().Set("Location", "/api/control/institutes/"+id.String())
	}
	writeJSON(w, code, toStatus(rep))
}

func (h *handlers) status(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	rep, err := h.svc.Status(r.Context(), id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toStatus(rep))
}

func (h *handlers) provision(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	h.startAndReport(w, r, id)
}

type reasonBody struct {
	Reason string `json:"reason"`
}

// transition è lo schema comune di sospensione, riattivazione e abbandono.
func (h *handlers) transition(w http.ResponseWriter, r *http.Request,
	op func(*provisioning.Service, *http.Request, uuid.UUID, string) (platform.Institute, error)) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var b reasonBody
	if !readJSON(w, r, &b, false) {
		return
	}
	inst, err := op(h.svc, r, id, b.Reason)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"institute": toInstitute(inst)})
}

func (h *handlers) suspend(w http.ResponseWriter, r *http.Request) {
	h.transition(w, r, func(s *provisioning.Service, r *http.Request, id uuid.UUID, reason string) (platform.Institute, error) {
		return s.Suspend(r.Context(), id, reason)
	})
}

func (h *handlers) resume(w http.ResponseWriter, r *http.Request) {
	h.transition(w, r, func(s *provisioning.Service, r *http.Request, id uuid.UUID, reason string) (platform.Institute, error) {
		return s.Resume(r.Context(), id, reason)
	})
}

func (h *handlers) abandon(w http.ResponseWriter, r *http.Request) {
	h.transition(w, r, func(s *provisioning.Service, r *http.Request, id uuid.UUID, reason string) (platform.Institute, error) {
		return s.Abandon(r.Context(), id, reason)
	})
}

type modulesBody struct {
	Modules *[]string `json:"modules"`
	Reason  string    `json:"reason"`
}

func (h *handlers) setModules(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var b modulesBody
	if !readJSON(w, r, &b, true) {
		return
	}
	if b.Modules == nil {
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", "Campo modules obbligatorio (lista, anche vuota)")
		return
	}
	inst, err := h.svc.SetModules(r.Context(), id, *b.Modules, b.Reason)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"institute": toInstitute(inst)})
}

// ---------------------------------------------------------------------------
// Supporto
// ---------------------------------------------------------------------------

func pathID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil || id == uuid.Nil() {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "Istituto non trovato")
		return uuid.UUID{}, false
	}
	return id, true
}

// readJSON legge il corpo in dst. Con required false un corpo vuoto vale {}.
func readJSON(w http.ResponseWriter, r *http.Request, dst any, required bool) bool {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	if err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, "PAYLOAD_TOO_LARGE", "Corpo troppo grande")
		return false
	}
	if len(strings.TrimSpace(string(body))) == 0 {
		if required {
			writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", "Corpo JSON mancante")
			return false
		}
		return true
	}
	dec := json.NewDecoder(strings.NewReader(string(body)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil || dec.More() {
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", "JSON non valido")
		return false
	}
	return true
}

// fail traduce gli errori del dominio in risposte HTTP.
func (h *handlers) fail(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, platform.ErrNotFound):
		writeError(w, http.StatusNotFound, "NOT_FOUND", "Istituto non trovato")
	case errors.Is(err, platform.ErrSlugTaken):
		writeError(w, http.StatusConflict, "SLUG_TAKEN", "Slug già in uso")
	case errors.Is(err, platform.ErrHostTaken):
		writeError(w, http.StatusConflict, "HOST_TAKEN", "Host già in uso")
	case errors.Is(err, platform.ErrProvisioningBusy):
		writeError(w, http.StatusConflict, "PROVISIONING_BUSY", "Provisioning già in corso per questo istituto")
	case errors.Is(err, provisioning.ErrNotCompensable):
		writeError(w, http.StatusConflict, "NOT_COMPENSABLE", "L'istituto è stato attivo: database e ruolo non si eliminano")
	case errors.Is(err, platform.ErrInvalidTransition):
		writeError(w, http.StatusConflict, "INVALID_TRANSITION", "Operazione non ammessa nello stato attuale dell'istituto")
	case errors.Is(err, platform.ErrInvalidInput):
		// Il messaggio di validazione non contiene segreti (slug, host,
		// moduli, fuso): aiuta l'operatore a correggere la richiesta.
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
	default:
		h.log.Error("control-plane: errore interno", "metodo", r.Method, "percorso", r.URL.Path, "err", err)
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Errore interno")
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, struct {
		Error string `json:"error"`
		Code  string `json:"code"`
	}{msg, code})
}
