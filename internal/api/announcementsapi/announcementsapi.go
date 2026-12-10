// Package announcementsapi è la Bacheca avvisi della 2.0, con le stesse
// risposte della 1.x (backend/routes/announcements.js,
// announcementsAdmin.js, services/announcementEmail.js e audienceMatcher.js):
//
//	GET    /api/announcements                   feed dell'utente (approvato)
//	GET    /api/admin/announcements             lista, solo admin (?isActive=)
//	POST   /api/admin/announcements             crea (+ mail con sendEmail)
//	PUT    /api/admin/announcements/{id}        modifica
//	DELETE /api/admin/announcements/{id}        cancella (logica; ?force=true fisica)
//	POST   /api/admin/announcements/{id}/resend rimanda la mail a tutti
//
// La rotta del kiosk (GET /api/public/announcements) sta in publicapi, che
// usa Audience di questo pacchetto.
//
// Mail: come la 1.x, una riga di mail_outbox per destinatario (kind
// announcement_published, priorità 9, chiave announcement:<id>:user:<uid>),
// solo con la posta attiva, e emailSentAt rende l'invio idempotente (vedi
// Broadcaster).
//
// Differenze volute rispetto alla 1.x:
//
//   - la mail di un avviso nuovo (sendEmail) è accodata prima della
//     risposta invece che dopo (fire-and-forget): stessa coda, ma nessuna
//     mail persa se il processo si ferma subito dopo la risposta;
//   - titolo o corpo non stringa nella PUT, o array nella POST, e date non
//     valide rispondono 400 VALIDATION_FAILED (la 1.x risponde 500 per
//     l'eccezione di .trim() o l'errore di PostgreSQL sulla data);
//   - un id di percorso non numerico, o un id dell'audience fuori
//     dall'intervallo di INTEGER, valgono come inesistenti (la 1.x risponde
//     500 per l'errore di cast);
//   - le date senza fuso del corpo sono nel fuso dell'istituto invece che in
//     quello del processo Node, e le forme non ISO non sono accettate.
package announcementsapi

import (
	"encoding/json"
	"log/slog"
	"math"
	"net/http"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/jsonx"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// Deps sono le dipendenze delle rotte.
type Deps struct {
	// Authenticate verifica il token e mette l'identità nel contesto.
	// Obbligatorio.
	Authenticate func(http.Handler) http.Handler
	// BaseURL è FRONTEND_URL della 1.x, per {{baseUrl}} nelle mail.
	BaseURL string
	// EnvSMTP: SMTP configurato dall'ambiente (SMTP_HOST della 1.x), la
	// posta vale attiva anche con mail_settings spento. Di norma false.
	EnvSMTP bool
	// Location forza il fuso dell'istituto; nil → quello del tenant della
	// richiesta, altrimenti Europe/Rome.
	Location *time.Location
	// Now è l'orologio; nil → time.Now.
	Now func() time.Time
	// Logger; nil → slog.Default().
	Logger *slog.Logger
}

// Mux è ciò su cui Register monta le rotte.
type Mux = configkit.Mux

type handlers struct {
	deps Deps
	now  func() time.Time
	log  *slog.Logger
}

// Register monta le rotte su mux. Il database dell'istituto (reqctx) deve
// essere già nel contesto della richiesta.
func Register(mux Mux, deps Deps) {
	rt := configkit.NewRoutes("announcementsapi", mux, deps.Authenticate)
	h := &handlers{deps: deps, now: deps.Now, log: deps.Logger}
	if h.now == nil {
		h.now = time.Now
	}
	if h.log == nil {
		h.log = slog.Default()
	}
	// authenticate + requireApproved della 1.x.
	mux.Handle("GET /api/announcements", deps.Authenticate(auth.RequireApproved(requireIdentity(h.feed))))
	mux.Handle("GET /api/announcements/{$}", deps.Authenticate(auth.RequireApproved(requireIdentity(h.feed))))

	rt.Admin("GET /api/admin/announcements", h.list)
	rt.Admin("GET /api/admin/announcements/{$}", h.list)
	rt.Admin("POST /api/admin/announcements", h.create)
	rt.Admin("POST /api/admin/announcements/{$}", h.create)
	rt.Admin("PUT /api/admin/announcements/{id}", h.update)
	rt.Admin("DELETE /api/admin/announcements/{id}", h.remove)
	rt.Admin("POST /api/admin/announcements/{id}/resend", h.resend)
}

func requireIdentity(next apierror.HandlerFunc) apierror.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		if _, ok := auth.IdentityFromContext(r.Context()); !ok {
			return apierror.HTTP(http.StatusUnauthorized, "Non autenticato")
		}
		return next(w, r)
	}
}

func (h *handlers) broadcaster(r *http.Request) *Broadcaster {
	return &Broadcaster{
		BaseURL:  h.deps.BaseURL,
		EnvSMTP:  h.deps.EnvSMTP,
		Location: configkit.Location(r, h.deps.Location),
		Now:      h.now,
		Logger:   h.log,
	}
}

// ---------------------------------------------------------------------------
// JSON
// ---------------------------------------------------------------------------

// announcementJSON è un Announcement come lo serializza Sequelize.
type announcementJSON struct {
	ID          int32           `json:"id"`
	Title       string          `json:"title"`
	Body        string          `json:"body"`
	PublishedAt jsonx.Time      `json:"publishedAt"`
	ExpiresAt   *jsonx.Time     `json:"expiresAt"`
	Audience    json.RawMessage `json:"audience"`
	IsPinned    bool            `json:"isPinned"`
	IsActive    bool            `json:"isActive"`
	EmailSentAt *jsonx.Time     `json:"emailSentAt"`
	CreatedBy   *int32          `json:"createdBy"`
	CreatedAt   jsonx.Time      `json:"createdAt"`
	UpdatedAt   jsonx.Time      `json:"updatedAt"`
	DeletedAt   *jsonx.Time     `json:"deletedAt"`
}

func newAnnouncement(a tenantdb.Announcement) announcementJSON {
	return announcementJSON{
		ID: a.ID, Title: a.Title, Body: a.Body,
		PublishedAt: jsonx.NewTime(a.PublishedAt), ExpiresAt: jsonx.TimePtr(a.ExpiresAt),
		Audience: configkit.RawJSON(a.Audience), IsPinned: a.IsPinned, IsActive: a.IsActive,
		EmailSentAt: jsonx.TimePtr(a.EmailSentAt), CreatedBy: a.CreatedBy,
		CreatedAt: jsonx.NewTime(a.CreatedAt), UpdatedAt: jsonx.NewTime(a.UpdatedAt),
		DeletedAt: jsonx.TimePtr(a.DeletedAt),
	}
}

type authorJSON struct {
	ID        int32  `json:"id"`
	FirstName string `json:"firstName"`
	LastName  string `json:"lastName"`
	Email     string `json:"email"`
}

type listItemJSON struct {
	announcementJSON
	Author *authorJSON `json:"author"`
}

// feedItemJSON è la voce del feed personale.
type feedItemJSON struct {
	ID          int32           `json:"id"`
	Title       string          `json:"title"`
	Body        string          `json:"body"`
	PublishedAt jsonx.Time      `json:"publishedAt"`
	ExpiresAt   *jsonx.Time     `json:"expiresAt"`
	Audience    json.RawMessage `json:"audience"`
	IsPinned    bool            `json:"isPinned"`
}

// ---------------------------------------------------------------------------
// GET /api/announcements
// ---------------------------------------------------------------------------

// feed è il feed dell'utente: avvisi attivi e pubblicati, fissati in alto;
// ?limit= (50, max 100). Come la 1.x legge il doppio del limite e poi filtra
// l'audience (un avviso 'building' non entra mai nel feed).
func (h *handlers) feed(w http.ResponseWriter, r *http.Request) error {
	q, err := configkit.Queries(r)
	if err != nil {
		return err
	}
	limit := parseLimit(configkit.Query(r)["limit"], 50, 100)
	rows, err := q.AnnActiveFeed(r.Context(), tenantdb.AnnActiveFeedParams{
		Now: configkit.JSMillis(h.now()), Lim: int32(limit * 2),
	})
	if err != nil {
		return err
	}
	user := configkit.Identity(r)
	out := []feedItemJSON{}
	for _, a := range rows {
		if len(out) == limit {
			break
		}
		if !ParseAudience(a.Audience).MatchesUser(user) {
			continue
		}
		out = append(out, feedItemJSON{
			ID: a.ID, Title: a.Title, Body: a.Body,
			PublishedAt: jsonx.NewTime(a.PublishedAt), ExpiresAt: jsonx.TimePtr(a.ExpiresAt),
			Audience: configkit.RawJSON(a.Audience), IsPinned: a.IsPinned,
		})
	}
	return configkit.WriteJSON(w, http.StatusOK, map[string]any{"announcements": out})
}

// parseLimit è parseLimit di lib/pagination.js con min 1: assente, non
// numerico, array o 0 → def; decimali troncati verso il basso; sotto 1 → 1;
// sopra max → max.
func parseLimit(raw json.RawMessage, def, max int) int {
	var f float64
	switch configkit.KindOf(raw) {
	case configkit.KindString:
		s, _ := configkit.StringOf(raw)
		f = ParseFloat(s)
	case configkit.KindNumber:
		f, _ = configkit.NumberOf(raw)
	default:
		return def
	}
	if math.IsNaN(f) || math.IsInf(f, 0) || f == 0 {
		return def
	}
	v := int64(f)
	if float64(v) > f {
		v--
	}
	if v < 1 {
		v = 1
	}
	if v > int64(max) {
		return max
	}
	return int(v)
}

// ---------------------------------------------------------------------------
// Admin
// ---------------------------------------------------------------------------

// list è GET /api/admin/announcements: ?isActive=true|false filtra.
func (h *handlers) list(w http.ResponseWriter, r *http.Request) error {
	q, err := configkit.Queries(r)
	if err != nil {
		return err
	}
	var filter *bool
	switch r.URL.Query()["isActive"] {
	case nil:
	default:
		vals := r.URL.Query()["isActive"]
		if len(vals) == 1 && (vals[0] == "true" || vals[0] == "false") {
			v := vals[0] == "true"
			filter = &v
		}
	}
	rows, err := q.AnnList(r.Context(), filter)
	if err != nil {
		return err
	}
	out := make([]listItemJSON, 0, len(rows))
	for _, a := range rows {
		item := listItemJSON{announcementJSON: newAnnouncement(tenantdb.Announcement{
			ID: a.ID, Title: a.Title, Body: a.Body, PublishedAt: a.PublishedAt, ExpiresAt: a.ExpiresAt,
			Audience: a.Audience, IsPinned: a.IsPinned, IsActive: a.IsActive, EmailSentAt: a.EmailSentAt,
			CreatedBy: a.CreatedBy, CreatedAt: a.CreatedAt, UpdatedAt: a.UpdatedAt, DeletedAt: a.DeletedAt,
		})}
		if a.AuthorID != nil {
			item.Author = &authorJSON{ID: *a.AuthorID, FirstName: deref(a.AuthorFirstName), LastName: deref(a.AuthorLastName), Email: deref(a.AuthorEmail)}
		}
		out = append(out, item)
	}
	return configkit.WriteJSON(w, http.StatusOK, map[string]any{"announcements": out})
}

// payload è buildPayload della 1.x.
type payload struct {
	title, body string
	publishedAt time.Time
	expiresAt   *time.Time
	audience    Audience
	isPinned    bool
	isActive    bool
	createdBy   *int32
}

var errBadDate = apierror.New(apierror.CodeValidationFailed, "Data non valida",
	apierror.WithDetails([]map[string]string{{"message": "Data non valida"}}))

// textOf è `(x || ”).trim()`: i valori falsi valgono ""; una stringa è
// ripulita; altri valori non sono testo (ok=false).
func textOf(raw json.RawMessage) (string, bool) {
	if !configkit.Truthy(raw) {
		return "", true
	}
	s, ok := configkit.StringOf(raw)
	if !ok {
		return "", false
	}
	return configkit.JSTrim(s), true
}

// dateOf è `x ? new Date(x) : fallback`.
func dateOf(raw json.RawMessage, loc *time.Location) (time.Time, bool, bool) {
	if !configkit.Truthy(raw) {
		return time.Time{}, false, true
	}
	t, ok := JSDate(raw, loc)
	return configkit.JSMillis(t), true, ok
}

func validationMessages(msgs []string) error {
	details := make([]map[string]string, len(msgs))
	for i, m := range msgs {
		details[i] = map[string]string{"message": m}
	}
	return apierror.New(apierror.CodeValidationFailed, msgs[0], apierror.WithDetails(details))
}

// validate è validateUpsertPayload.
func (p payload) validate() error {
	var errs []string
	if p.title == "" {
		errs = append(errs, "Titolo obbligatorio")
	}
	if p.title != "" && configkit.UTF16Len(p.title) > 200 {
		errs = append(errs, "Titolo troppo lungo (max 200)")
	}
	if p.body == "" {
		errs = append(errs, "Corpo obbligatorio")
	}
	if p.expiresAt != nil && p.expiresAt.Before(p.publishedAt) {
		errs = append(errs, "La data di scadenza deve essere successiva alla pubblicazione")
	}
	if len(errs) > 0 {
		return validationMessages(errs)
	}
	return nil
}

// validateTarget è validateAudienceTarget: il corso o l'edificio devono
// esistere.
func validateTarget(r *http.Request, q *tenantdb.Queries, a Audience) error {
	var exists bool
	var msg string
	switch a.Kind {
	case KindCourse:
		msg = "Corso non trovato"
		if id, ok := a.int32ID(); ok {
			var err error
			if exists, err = q.AnnCourseExists(r.Context(), id); err != nil {
				return err
			}
		}
	case KindBuilding:
		msg = "Edificio non trovato"
		if id, ok := a.int32ID(); ok {
			var err error
			if exists, err = q.AnnBuildingExists(r.Context(), id); err != nil {
				return err
			}
		}
	default:
		return nil
	}
	if !exists {
		return apierror.New(apierror.CodeInvalidAudienceTarget, msg)
	}
	return nil
}

// create è POST /api/admin/announcements.
func (h *handlers) create(w http.ResponseWriter, r *http.Request) error {
	b, err := configkit.ReadBody(w, r)
	if err != nil {
		return err
	}
	// body('title').notEmpty().trim().isLength({ max: 200 }),
	// body('body').notEmpty().trim()
	v := configkit.Validation{Location: "body"}
	sanitized := map[string]json.RawMessage{}
	for _, f := range []string{"title", "body"} {
		v.Standard(b, f, configkit.Required, configkit.NotEmpty)
		if items, ok := configkit.Items(b[f]); ok {
			trimmed := make([]string, len(items))
			for i, it := range items {
				trimmed[i] = configkit.JSTrim(configkit.ValidatorString(it))
			}
			sanitized[f] = configkit.JSON(trimmed)
		} else {
			sanitized[f] = configkit.JSON(configkit.JSTrim(configkit.ValidatorString(b[f])))
		}
		if f == "title" {
			v.Standard(configkit.Body{"title": sanitized[f]}, f, configkit.Required, configkit.IsLength(200))
		}
	}
	if v.Failed() {
		return apierror.New(apierror.CodeValidationFailed, "Validazione fallita", apierror.WithDetails(v.Errors))
	}
	loc := configkit.Location(r, h.deps.Location)
	now := configkit.JSMillis(h.now())
	p := payload{isPinned: isTrue(b["isPinned"]), isActive: !isFalse(b["isActive"])}
	var okT, okB bool
	if p.title, okT = textOf(sanitized["title"]); !okT {
		return validationMessages([]string{"Titolo non valido"})
	}
	if p.body, okB = textOf(sanitized["body"]); !okB {
		return validationMessages([]string{"Corpo non valido"})
	}
	if t, set, ok := dateOf(b["publishedAt"], loc); !ok {
		return errBadDate
	} else if set {
		p.publishedAt = t
	} else {
		p.publishedAt = now
	}
	if t, set, ok := dateOf(b["expiresAt"], loc); !ok {
		return errBadDate
	} else if set {
		p.expiresAt = &t
	}
	p.audience = NormalizeAudience(b["audience"])
	me := int32(configkit.Identity(r).ID)
	p.createdBy = &me
	if err := p.validate(); err != nil {
		return err
	}
	q, err := configkit.Queries(r)
	if err != nil {
		return err
	}
	if err := validateTarget(r, q, p.audience); err != nil {
		return err
	}
	ann, err := q.AnnInsert(r.Context(), tenantdb.AnnInsertParams{
		Title: p.title, Body: p.body, PublishedAt: p.publishedAt, ExpiresAt: p.expiresAt,
		Audience: p.audience.JSON(), IsPinned: p.isPinned, IsActive: p.isActive,
		CreatedBy: p.createdBy, Now: now,
	})
	if err != nil {
		return configkit.MapDBError(err)
	}
	// Mail solo se richiesta e l'avviso è già pubblicato e attivo.
	if configkit.Truthy(b["sendEmail"]) && !ann.PublishedAt.After(configkit.JSMillis(h.now())) && ann.IsActive {
		db, _ := configkit.DB(r)
		if _, err := h.broadcaster(r).Broadcast(r.Context(), db, ann.ID); err != nil {
			h.log.ErrorContext(r.Context(), "avvisi: invio delle mail fallito", "announcement", ann.ID, "err", err)
		}
	}
	return configkit.WriteJSON(w, http.StatusCreated, map[string]any{"announcement": newAnnouncement(ann)})
}

func isTrue(raw json.RawMessage) bool {
	b, ok := configkit.BoolOf(raw)
	return ok && b
}

func isFalse(raw json.RawMessage) bool {
	b, ok := configkit.BoolOf(raw)
	return ok && !b
}

// orExisting è `x ?? fallback`.
func orExisting(raw json.RawMessage, fallback json.RawMessage) json.RawMessage {
	if configkit.Nullish(raw) {
		return fallback
	}
	return raw
}

var errNotFound = apierror.New(apierror.CodeNotFound, "Avviso non trovato", apierror.WithStatus(http.StatusNotFound))

func loadAnnouncement(r *http.Request, q *tenantdb.Queries) (tenantdb.Announcement, error) {
	id := configkit.PathInt32(r, "id")
	if id == 0 {
		return tenantdb.Announcement{}, errNotFound
	}
	a, err := q.AnnGet(r.Context(), id)
	if configkit.IsNoRows(err) {
		return tenantdb.Announcement{}, errNotFound
	}
	return a, err
}

// update è PUT /api/admin/announcements/{id}: ogni campo assente o null
// resta com'è; l'avviso si salva solo se qualcosa cambia (ann.update di
// Sequelize non tocca updatedAt altrimenti).
func (h *handlers) update(w http.ResponseWriter, r *http.Request) error {
	b, err := configkit.ReadBody(w, r)
	if err != nil {
		return err
	}
	q, err := configkit.Queries(r)
	if err != nil {
		return err
	}
	ann, err := loadAnnouncement(r, q)
	if err != nil {
		return err
	}
	loc := configkit.Location(r, h.deps.Location)
	now := configkit.JSMillis(h.now())
	p := payload{createdBy: ann.CreatedBy}
	var ok bool
	if p.title, ok = textOf(orExisting(b["title"], configkit.JSON(ann.Title))); !ok {
		return validationMessages([]string{"Titolo non valido"})
	}
	if p.body, ok = textOf(orExisting(b["body"], configkit.JSON(ann.Body))); !ok {
		return validationMessages([]string{"Corpo non valido"})
	}
	if configkit.Nullish(b["publishedAt"]) {
		p.publishedAt = configkit.JSMillis(ann.PublishedAt)
	} else if t, set, ok := dateOf(b["publishedAt"], loc); !ok {
		return errBadDate
	} else if set {
		p.publishedAt = t
	} else {
		p.publishedAt = now
	}
	if configkit.Nullish(b["expiresAt"]) {
		p.expiresAt = ann.ExpiresAt
	} else if t, set, ok := dateOf(b["expiresAt"], loc); !ok {
		return errBadDate
	} else if set {
		p.expiresAt = &t
	}
	p.audience = NormalizeAudience(orExisting(b["audience"], json.RawMessage(ann.Audience)))
	p.isPinned = isTrue(orExisting(b["isPinned"], configkit.JSON(ann.IsPinned)))
	p.isActive = !isFalse(orExisting(b["isActive"], configkit.JSON(ann.IsActive)))
	if err := p.validate(); err != nil {
		return err
	}
	if err := validateTarget(r, q, p.audience); err != nil {
		return err
	}
	if p.changes(ann) {
		ann, err = q.AnnUpdate(r.Context(), tenantdb.AnnUpdateParams{
			ID: ann.ID, Title: p.title, Body: p.body, PublishedAt: p.publishedAt, ExpiresAt: p.expiresAt,
			Audience: p.audience.JSON(), IsPinned: p.isPinned, IsActive: p.isActive,
			CreatedBy: p.createdBy, Now: now,
		})
		if configkit.IsNoRows(err) {
			return errNotFound
		}
		if err != nil {
			return configkit.MapDBError(err)
		}
	}
	return configkit.WriteJSON(w, http.StatusOK, map[string]any{"announcement": newAnnouncement(ann)})
}

// changes dice se il payload cambia l'avviso (i campi "changed" di
// Sequelize: date confrontate al millisecondo, audience per contenuto).
func (p payload) changes(a tenantdb.Announcement) bool {
	sameTime := func(x, y *time.Time) bool {
		if x == nil || y == nil {
			return x == nil && y == nil
		}
		return x.UnixMilli() == y.UnixMilli()
	}
	pub := a.PublishedAt
	var oldAud, newAud any
	_ = json.Unmarshal(a.Audience, &oldAud)
	_ = json.Unmarshal(p.audience.JSON(), &newAud)
	return p.title != a.Title || p.body != a.Body || !sameTime(&p.publishedAt, &pub) ||
		!sameTime(p.expiresAt, a.ExpiresAt) || !jsonEqual(oldAud, newAud) ||
		p.isPinned != a.IsPinned || p.isActive != a.IsActive
}

func jsonEqual(a, b any) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}

// remove è DELETE /api/admin/announcements/{id}: cancellazione logica,
// fisica con ?force=true.
func (h *handlers) remove(w http.ResponseWriter, r *http.Request) error {
	q, err := configkit.Queries(r)
	if err != nil {
		return err
	}
	ann, err := loadAnnouncement(r, q)
	if err != nil {
		return err
	}
	if force := r.URL.Query()["force"]; len(force) == 1 && force[0] == "true" {
		_, err = q.AnnHardDelete(r.Context(), ann.ID)
	} else {
		now := configkit.JSMillis(h.now())
		_, err = q.AnnSoftDelete(r.Context(), tenantdb.AnnSoftDeleteParams{ID: ann.ID, Now: &now})
	}
	if err != nil {
		return configkit.MapDBError(err)
	}
	return configkit.WriteJSON(w, http.StatusOK, map[string]any{"message": "Avviso eliminato"})
}

// resend è POST /api/admin/announcements/{id}/resend: azzera emailSentAt e
// rifà l'invio; risponde con il risultato del broadcast.
func (h *handlers) resend(w http.ResponseWriter, r *http.Request) error {
	q, err := configkit.Queries(r)
	if err != nil {
		return err
	}
	ann, err := loadAnnouncement(r, q)
	if err != nil {
		return err
	}
	if ann.EmailSentAt != nil {
		now := configkit.JSMillis(h.now())
		if err := q.AnnSetEmailSentAt(r.Context(), tenantdb.AnnSetEmailSentAtParams{ID: ann.ID, Now: now}); err != nil {
			return err
		}
	}
	db, err := configkit.DB(r)
	if err != nil {
		return err
	}
	res, err := h.broadcaster(r).Broadcast(r.Context(), db, ann.ID)
	if err != nil {
		return err
	}
	return configkit.WriteJSON(w, http.StatusOK, struct {
		Message string `json:"message"`
		BroadcastResult
	}{"Broadcast eseguito", res})
}

// ParseFloat è Number.parseFloat di JavaScript: il prefisso numerico più
// lungo dopo gli spazi iniziali; NaN se non ce n'è.
func ParseFloat(s string) float64 {
	i := 0
	rs := []rune(s)
	for i < len(rs) && configkit.IsJSSpace(rs[i]) {
		i++
	}
	t := string(rs[i:])
	for _, inf := range []string{"Infinity", "+Infinity", "-Infinity"} {
		if len(t) >= len(inf) && t[:len(inf)] == inf {
			if inf[0] == '-' {
				return math.Inf(-1)
			}
			return math.Inf(1)
		}
	}
	best := -1
	for j := 1; j <= len(t); j++ {
		if numPrefix(t[:j]) {
			best = j
		}
	}
	if best < 0 {
		return math.NaN()
	}
	f, _ := configkit.ParseJSNumber(t[:best])
	return f
}

func numPrefix(s string) bool {
	// segno facoltativo, cifre con un punto, esponente facoltativo con cifre.
	i := 0
	if i < len(s) && (s[i] == '+' || s[i] == '-') {
		i++
	}
	digits := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
		digits++
	}
	if i < len(s) && s[i] == '.' {
		i++
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
			digits++
		}
	}
	if digits == 0 {
		return false
	}
	if i < len(s) && (s[i] == 'e' || s[i] == 'E') {
		j := i + 1
		if j < len(s) && (s[j] == '+' || s[j] == '-') {
			j++
		}
		k := j
		for k < len(s) && s[k] >= '0' && s[k] <= '9' {
			k++
		}
		if k == j {
			return false
		}
		i = k
	}
	return i == len(s)
}
