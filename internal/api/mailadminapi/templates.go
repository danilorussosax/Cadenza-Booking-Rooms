package mailadminapi

import (
	_ "embed"
	"encoding/json"
	"net/http"
	"regexp"
	"sort"

	"github.com/jackc/pgx/v5"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/jsonx"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/mail"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// defaults1x è generato da testdata/gen_defaults.js a partire da
// services/mailTemplateDefaults.js della 1.x (TestDefaultsComeLa1x lo
// verifica).
//
//go:embed defaults_1x.json
var defaults1xJSON []byte

type templateDefault struct {
	Subject  string `json:"subject"`
	BodyHTML string `json:"bodyHtml"`
}

var defaults1x = func() (d struct {
	Kinds    []string                   `json:"kinds"`
	Labels   map[string]string          `json:"labels"`
	Defaults map[string]templateDefault `json:"defaults"`
},
) {
	if err := json.Unmarshal(defaults1xJSON, &d); err != nil {
		panic("mailadminapi: defaults_1x.json: " + err.Error())
	}
	return d
}()

func label(kind string) string {
	if l, ok := defaults1x.Labels[kind]; ok && l != "" {
		return l
	}
	return kind
}

const msgUnknownKind = "Tipo template sconosciuto"

func knownKind(kind string) (templateDefault, error) {
	d, ok := defaults1x.Defaults[kind]
	if !ok {
		return d, apierror.HTTP(http.StatusNotFound, msgUnknownKind)
	}
	return d, nil
}

// loadOrSeed è loadOrSeed della 1.x: il modello salvato, creato dal
// predefinito se manca.
func (h *handlers) loadOrSeed(r *http.Request, q *tenantdb.Queries, kind string, forUpdate bool) (tenantdb.MailTemplate, error) {
	d := defaults1x.Defaults[kind]
	if err := q.MailAdminSeedTemplate(r.Context(), tenantdb.MailAdminSeedTemplateParams{
		Kind: kind, Subject: d.Subject, BodyHtml: d.BodyHTML, Now: h.clock(),
	}); err != nil {
		return tenantdb.MailTemplate{}, err
	}
	if forUpdate {
		return q.MailAdminTemplateForUpdate(r.Context(), kind)
	}
	return q.MailAdminTemplateByKind(r.Context(), kind)
}

// templateJSON è l'istanza MailTemplate della 1.x.
type templateJSON struct {
	ID        int32      `json:"id"`
	Kind      string     `json:"kind"`
	Subject   string     `json:"subject"`
	BodyHTML  string     `json:"bodyHtml"`
	IsEnabled *bool      `json:"isEnabled"`
	CreatedAt jsonx.Time `json:"createdAt"`
	UpdatedAt jsonx.Time `json:"updatedAt"`
}

func newTemplateJSON(t tenantdb.MailTemplate) templateJSON {
	return templateJSON{
		ID: t.ID, Kind: t.Kind, Subject: t.Subject, BodyHTML: t.BodyHtml, IsEnabled: t.IsEnabled,
		CreatedAt: jsonx.NewTime(t.CreatedAt), UpdatedAt: jsonx.NewTime(t.UpdatedAt),
	}
}

// templatesList è GET /api/admin/mail-templates: tutti i kind, creando i
// mancanti, con le variabili disponibili.
func (h *handlers) templatesList(w http.ResponseWriter, r *http.Request) error {
	type item struct {
		Kind      string     `json:"kind"`
		Label     string     `json:"label"`
		Subject   string     `json:"subject"`
		BodyHTML  string     `json:"bodyHtml"`
		IsEnabled *bool      `json:"isEnabled"`
		IsDefault bool       `json:"isDefault"`
		UpdatedAt jsonx.Time `json:"updatedAt"`
	}
	var items []item
	err := configkit.InTx(r, func(q *tenantdb.Queries, _ pgx.Tx) error {
		for _, kind := range defaults1x.Kinds {
			t, err := h.loadOrSeed(r, q, kind, false)
			if err != nil {
				return err
			}
			d := defaults1x.Defaults[kind]
			items = append(items, item{
				Kind: t.Kind, Label: label(kind), Subject: t.Subject, BodyHTML: t.BodyHtml, IsEnabled: t.IsEnabled,
				IsDefault: t.Subject == d.Subject && t.BodyHtml == d.BodyHTML, UpdatedAt: jsonx.NewTime(t.UpdatedAt),
			})
		}
		return nil
	})
	if err != nil {
		return err
	}
	return configkit.WriteJSON(w, http.StatusOK, map[string]any{
		"templates":          items,
		"availableVariables": sampleContext(h.now()).variables(),
	})
}

// variableRE è la regex di extractVariables (templateRenderer.js).
var variableRE = regexp.MustCompile(`\{\{[\t\n\v\f\r \x{a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}\x{feff}]*(?:#if[\t\n\v\f\r \x{a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}\x{feff}]+|!)?([\w.]+)[\t\n\v\f\r \x{a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}\x{feff}]*\}\}`)

// extractVariables è extractVariables della 1.x: variabili usate, senza
// doppioni, in ordine.
func extractVariables(tpl string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, m := range variableRE.FindAllStringSubmatch(tpl, -1) {
		if !seen[m[1]] {
			seen[m[1]] = true
			out = append(out, m[1])
		}
	}
	sort.Strings(out) // [\w.] è ASCII: l'ordine dei byte è quello di sort()
	return out
}

// templateGet è GET /api/admin/mail-templates/{kind}.
func (h *handlers) templateGet(w http.ResponseWriter, r *http.Request) error {
	kind := r.PathValue("kind")
	d, err := knownKind(kind)
	if err != nil {
		return err
	}
	var t tenantdb.MailTemplate
	err = configkit.InTx(r, func(q *tenantdb.Queries, _ pgx.Tx) error {
		t, err = h.loadOrSeed(r, q, kind, false)
		return err
	})
	if err != nil {
		return err
	}
	return configkit.WriteJSON(w, http.StatusOK, map[string]any{"template": map[string]any{
		"kind": t.Kind, "label": label(kind), "subject": t.Subject, "bodyHtml": t.BodyHtml,
		"isEnabled": t.IsEnabled, "defaults": d, "usedVariables": extractVariables(t.BodyHtml + " " + t.Subject),
	}})
}

// templateText applica la catena isString().trim().notEmpty() di
// express-validator a un campo facoltativo: gli errori e il valore dopo
// il trim (il sanitizer modifica req.body).
func templateText(b configkit.Body, k string, v *configkit.Validation) (string, bool) {
	raw, ok := b[k]
	if !ok {
		return "", false
	}
	add := func(val []byte) {
		v.Errors = append(v.Errors, configkit.FieldError{Type: "field", Value: val, Msg: "Invalid value", Path: k, Location: v.Location})
	}
	if !configkit.IsString(raw) {
		add(raw)
	}
	if items, isArray := configkit.Items(raw); isArray {
		for _, it := range items {
			if configkit.JSTrim(configkit.ValidatorString(it)) == "" {
				add(configkit.JSON(""))
			}
		}
		return "", true
	}
	s := configkit.JSTrim(configkit.ValidatorString(raw))
	if s == "" {
		add(configkit.JSON(""))
	}
	return s, true
}

// templatePut è PUT /api/admin/mail-templates/{kind}.
func (h *handlers) templatePut(w http.ResponseWriter, r *http.Request) error {
	b, err := configkit.ReadBody(w, r)
	if err != nil {
		return err
	}
	v := configkit.Validation{Location: "body"}
	subject, hasSubject := templateText(b, "subject", &v)
	body, hasBody := templateText(b, "bodyHtml", &v)
	v.Standard(b, "isEnabled", configkit.Optional, configkit.IsBoolean)
	if v.Failed() {
		return apierror.HTTP(http.StatusBadRequest, "Validazione fallita", apierror.WithDetails(v.Errors))
	}
	kind := r.PathValue("kind")
	if _, err := knownKind(kind); err != nil {
		return err
	}
	var out tenantdb.MailTemplate
	err = configkit.InTx(r, func(q *tenantdb.Queries, _ pgx.Tx) error {
		t, err := h.loadOrSeed(r, q, kind, true)
		if err != nil {
			return err
		}
		next := t
		if hasSubject {
			next.Subject = subject
		}
		if hasBody {
			next.BodyHtml = body
		}
		if raw, ok := b["isEnabled"]; ok {
			e := configkit.Truthy(raw)
			next.IsEnabled = &e
		}
		out, err = h.saveTemplate(r, q, t, next)
		return err
	})
	if err != nil {
		return err
	}
	return configkit.WriteJSON(w, http.StatusOK, map[string]any{"template": newTemplateJSON(out)})
}

// saveTemplate è t.save(): scrive solo se qualcosa cambia.
func (h *handlers) saveTemplate(r *http.Request, q *tenantdb.Queries, cur, next tenantdb.MailTemplate) (tenantdb.MailTemplate, error) {
	sameEnabled := (cur.IsEnabled == nil) == (next.IsEnabled == nil) &&
		(cur.IsEnabled == nil || *cur.IsEnabled == *next.IsEnabled)
	if cur.Subject == next.Subject && cur.BodyHtml == next.BodyHtml && sameEnabled {
		return cur, nil
	}
	return q.MailAdminSaveTemplate(r.Context(), tenantdb.MailAdminSaveTemplateParams{
		ID: cur.ID, Subject: next.Subject, BodyHtml: next.BodyHtml, IsEnabled: next.IsEnabled, Now: h.clock(),
	})
}

// templateReset è POST /api/admin/mail-templates/{kind}/reset.
func (h *handlers) templateReset(w http.ResponseWriter, r *http.Request) error {
	kind := r.PathValue("kind")
	d, err := knownKind(kind)
	if err != nil {
		return err
	}
	var out tenantdb.MailTemplate
	err = configkit.InTx(r, func(q *tenantdb.Queries, _ pgx.Tx) error {
		t, err := h.loadOrSeed(r, q, kind, true)
		if err != nil {
			return err
		}
		enabled := true
		next := t
		next.Subject, next.BodyHtml, next.IsEnabled = d.Subject, d.BodyHTML, &enabled
		out, err = h.saveTemplate(r, q, t, next)
		return err
	})
	if err != nil {
		return err
	}
	return configkit.WriteJSON(w, http.StatusOK, map[string]any{"template": newTemplateJSON(out)})
}

// templateSource è `req.body?.x ?? saved` passato a render(): un valore falso
// rende "", gli altri passano da String().
func templateSource(raw json.RawMessage, saved string) string {
	if configkit.Nullish(raw) {
		return saved
	}
	if !configkit.Truthy(raw) {
		return ""
	}
	return configkit.ToString(raw)
}

// rendered carica il modello (creandolo se manca) e lo rende con i dati
// d'esempio; subject e bodyHtml del corpo sostituiscono quelli salvati.
func (h *handlers) rendered(r *http.Request, b configkit.Body, kind string) (subject, html string, sample fields, err error) {
	var t tenantdb.MailTemplate
	err = configkit.InTx(r, func(q *tenantdb.Queries, _ pgx.Tx) error {
		t, err = h.loadOrSeed(r, q, kind, false)
		return err
	})
	if err != nil {
		return "", "", nil, err
	}
	sample = sampleContext(h.now().In(configkit.Location(r, h.loc)))
	ctx := sample.context()
	subject = mail.RenderText(templateSource(b["subject"], t.Subject), ctx)
	html = mail.RenderHTML(templateSource(b["bodyHtml"], t.BodyHtml), ctx)
	return subject, html, sample, nil
}

// templatePreview è POST /api/admin/mail-templates/{kind}/preview.
func (h *handlers) templatePreview(w http.ResponseWriter, r *http.Request) error {
	b, err := configkit.ReadBody(w, r)
	if err != nil {
		return err
	}
	kind := r.PathValue("kind")
	if _, err := knownKind(kind); err != nil {
		return err
	}
	subject, html, sample, err := h.rendered(r, b, kind)
	if err != nil {
		return err
	}
	return configkit.WriteJSON(w, http.StatusOK, map[string]any{
		"subject": subject, "bodyHtml": html, "sampleContext": sample,
	})
}

// templateSendTest è POST /api/admin/mail-templates/{kind}/send-test: il
// modello reso con i dati d'esempio, "[TEST] " davanti all'oggetto.
func (h *handlers) templateSendTest(w http.ResponseWriter, r *http.Request) error {
	b, err := configkit.ReadBody(w, r)
	if err != nil {
		return err
	}
	v := configkit.Validation{Location: "body"}
	v.Standard(b, "to", configkit.Required, configkit.IsEmail)
	if v.Failed() {
		return apierror.HTTP(http.StatusBadRequest, "Indirizzo destinatario non valido")
	}
	kind := r.PathValue("kind")
	if _, err := knownKind(kind); err != nil {
		return err
	}
	subject, html, _, err := h.rendered(r, b, kind)
	if err != nil {
		return err
	}
	res, err := h.sendTest(r, b["to"], "[TEST] "+subject, html)
	if err != nil {
		return err
	}
	if res.OK {
		res.Kind = kind
	}
	return configkit.WriteJSON(w, http.StatusOK, res)
}
