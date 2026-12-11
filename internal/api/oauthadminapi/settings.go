package oauthadminapi

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/oauth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// secretPlaceholder è SECRET_PLACEHOLDER: il frontend lo manda per lasciare
// invariato un client secret (che non riceve mai in chiaro).
const secretPlaceholder = "__unchanged__"

// dynamicFields sono i campi che la 1.x applica senza riavvio (letti a ogni
// login): cambiare solo questi non chiede il riavvio.
var dynamicFields = map[string]bool{
	"allowedEmailDomains":      true,
	"groupStudenti":            true,
	"groupDocenti":             true,
	"groupAmministrazione":     true,
	"groupDirezione":           true,
	"googleGroupsKeyEncrypted": true,
	"googleGroupsAdminEmail":   true,
}

// safeSettings è toSafe della 1.x: tutti i campi, secret mascherati.
type safeSettings struct {
	GoogleEnabled            bool     `json:"googleEnabled"`
	GoogleClientID           string   `json:"googleClientId"`
	GoogleClientSecretSet    bool     `json:"googleClientSecretSet"`
	GoogleCallbackURL        string   `json:"googleCallbackUrl"`
	MicrosoftEnabled         bool     `json:"microsoftEnabled"`
	MicrosoftClientID        string   `json:"microsoftClientId"`
	MicrosoftClientSecretSet bool     `json:"microsoftClientSecretSet"`
	MicrosoftCallbackURL     string   `json:"microsoftCallbackUrl"`
	MicrosoftTenant          string   `json:"microsoftTenant"`
	AllowedEmailDomains      string   `json:"allowedEmailDomains"`
	AllowedEmailDomainsList  []string `json:"allowedEmailDomainsList"`
	GroupGateEnabled         bool     `json:"groupGateEnabled"`
	GroupStudenti            string   `json:"groupStudenti"`
	GroupDocenti             string   `json:"groupDocenti"`
	GroupAmministrazione     string   `json:"groupAmministrazione"`
	GroupDirezione           string   `json:"groupDirezione"`
	// Gruppi Google Workspace: la chiave non esce mai, solo se c'è e
	// l'email dell'account di servizio (per ricordare quale è).
	GoogleGroupsKeySet       bool   `json:"googleGroupsKeySet"`
	GoogleGroupsServiceEmail string `json:"googleGroupsServiceEmail"`
	GoogleGroupsAdminEmail   string `json:"googleGroupsAdminEmail"`
}

func or(p *string, def string) string {
	if p == nil || *p == "" {
		return def
	}
	return *p
}

func isTrue(p *bool) bool { return p != nil && *p }

// serviceEmail è l'email dell'account di servizio dentro la chiave cifrata.
func (h *handlers) serviceEmail(s tenantdb.OauthSetting) string {
	enc := or(s.GoogleGroupsKeyEncrypted, "")
	if enc == "" {
		return ""
	}
	raw, ok := h.key.Decrypt(enc)
	if !ok {
		return ""
	}
	k, err := oauth.ParseServiceAccountKey(raw)
	if err != nil {
		return ""
	}
	return k.ClientEmail
}

func (h *handlers) toSafe(s tenantdb.OauthSetting) safeSettings {
	out := toSafe(s)
	out.GoogleGroupsServiceEmail = h.serviceEmail(s)
	return out
}

func toSafe(s tenantdb.OauthSetting) safeSettings {
	domains := oauth.ParseAllowedDomains(or(s.AllowedEmailDomains, ""))
	if domains == nil {
		domains = []string{}
	}
	return safeSettings{
		GoogleEnabled:            isTrue(s.GoogleEnabled),
		GoogleClientID:           or(s.GoogleClientId, ""),
		GoogleClientSecretSet:    or(s.GoogleClientSecretEncrypted, "") != "",
		GoogleCallbackURL:        or(s.GoogleCallbackUrl, ""),
		MicrosoftEnabled:         isTrue(s.MicrosoftEnabled),
		MicrosoftClientID:        or(s.MicrosoftClientId, ""),
		MicrosoftClientSecretSet: or(s.MicrosoftClientSecretEncrypted, "") != "",
		MicrosoftCallbackURL:     or(s.MicrosoftCallbackUrl, ""),
		MicrosoftTenant:          or(s.MicrosoftTenant, "common"),
		AllowedEmailDomains:      or(s.AllowedEmailDomains, ""),
		AllowedEmailDomainsList:  domains,
		GroupGateEnabled:         isTrue(s.GroupGateEnabled),
		GroupStudenti:            or(s.GroupStudenti, "Studenti"),
		GroupDocenti:             or(s.GroupDocenti, "Docenti"),
		GroupAmministrazione:     or(s.GroupAmministrazione, "Amministrazione"),
		GroupDirezione:           or(s.GroupDirezione, "Direzione"),
		GoogleGroupsKeySet:       or(s.GoogleGroupsKeyEncrypted, "") != "",
		GoogleGroupsAdminEmail:   or(s.GoogleGroupsAdminEmail, ""),
	}
}

// getOrCreate è getOrCreate della 1.x: la riga id=1, creata con i default
// se manca (anche da una GET, come la 1.x).
func (h *handlers) getOrCreate(r *http.Request, q *tenantdb.Queries) (tenantdb.OauthSetting, error) {
	ctx := r.Context()
	s, err := q.OAuthAdminSettings(ctx)
	if err == nil || !configkit.IsNoRows(err) {
		return s, err
	}
	if err := q.OAuthAdminCreateSettings(ctx, configkit.JSMillis(h.now())); err != nil {
		return s, err
	}
	return q.OAuthAdminSettings(ctx)
}

// getSettings è GET /api/admin/oauth-settings.
func (h *handlers) getSettings(w http.ResponseWriter, r *http.Request) error {
	q, err := configkit.Queries(r)
	if err != nil {
		return err
	}
	s, err := h.getOrCreate(r, q)
	if err != nil {
		return err
	}
	return configkit.WriteJSON(w, http.StatusOK, map[string]any{"settings": h.toSafe(s)})
}

// update è un campo da scrivere: chiave della 1.x (per restartRequired) e
// applicazione alla riga.
type update struct {
	key   string
	apply func(p *tenantdb.OAuthAdminUpdateSettingsParams)
}

// putSettings è PUT /api/admin/oauth-settings. Per i secret: il segnaposto
// lascia l'attuale, la stringa vuota lo cancella, ogni altra stringa lo
// sostituisce (cifrata). I campi di tipo sbagliato sono ignorati.
func (h *handlers) putSettings(w http.ResponseWriter, r *http.Request) error {
	q, err := configkit.Queries(r)
	if err != nil {
		return err
	}
	if _, err := h.getOrCreate(r, q); err != nil {
		return err
	}
	body, err := configkit.ReadBody(w, r)
	if err != nil {
		return err
	}

	var ups []update
	str := func(k string) (string, bool) { return configkit.StringOf(body[k]) }
	boolean := func(k string) (bool, bool) { return configkit.BoolOf(body[k]) }
	strPtr := func(s string) *string { return &s }
	trimOrNil := func(s string) *string {
		if t := configkit.JSTrim(s); t != "" {
			return &t
		}
		return nil
	}

	// Callback: prima di tutto, un valore non valido non salva nulla.
	for _, k := range []string{"googleCallbackUrl", "microsoftCallbackUrl"} {
		if v, ok := str(k); ok {
			cb, err := validateCallbackURL(v)
			if err != nil {
				return err
			}
			field := k
			ups = append(ups, update{field, func(p *tenantdb.OAuthAdminUpdateSettingsParams) {
				if field == "googleCallbackUrl" {
					p.GoogleCallbackUrl = cb
				} else {
					p.MicrosoftCallbackUrl = cb
				}
			}})
		}
	}
	secret := func(v string) (*string, error) {
		if v == "" {
			return nil, nil
		}
		enc, err := h.key.Encrypt(v)
		if err != nil {
			return nil, err
		}
		return &enc, nil
	}

	if v, ok := boolean("googleEnabled"); ok {
		ups = append(ups, update{"googleEnabled", func(p *tenantdb.OAuthAdminUpdateSettingsParams) { p.GoogleEnabled = &v }})
	}
	if v, ok := str("googleClientId"); ok {
		ups = append(ups, update{"googleClientId", func(p *tenantdb.OAuthAdminUpdateSettingsParams) { p.GoogleClientID = trimOrNil(v) }})
	}
	if v, ok := str("googleClientSecret"); ok && v != secretPlaceholder {
		enc, err := secret(v)
		if err != nil {
			return err
		}
		ups = append(ups, update{"googleClientSecretEncrypted", func(p *tenantdb.OAuthAdminUpdateSettingsParams) { p.GoogleClientSecretEncrypted = enc }})
	}
	if v, ok := boolean("microsoftEnabled"); ok {
		ups = append(ups, update{"microsoftEnabled", func(p *tenantdb.OAuthAdminUpdateSettingsParams) { p.MicrosoftEnabled = &v }})
	}
	if v, ok := str("microsoftClientId"); ok {
		ups = append(ups, update{"microsoftClientId", func(p *tenantdb.OAuthAdminUpdateSettingsParams) { p.MicrosoftClientID = trimOrNil(v) }})
	}
	if v, ok := str("microsoftTenant"); ok {
		t := trimOrNil(v)
		if t == nil {
			t = strPtr("common")
		}
		ups = append(ups, update{"microsoftTenant", func(p *tenantdb.OAuthAdminUpdateSettingsParams) { p.MicrosoftTenant = t }})
	}
	if v, ok := str("microsoftClientSecret"); ok && v != secretPlaceholder {
		enc, err := secret(v)
		if err != nil {
			return err
		}
		ups = append(ups, update{"microsoftClientSecretEncrypted", func(p *tenantdb.OAuthAdminUpdateSettingsParams) { p.MicrosoftClientSecretEncrypted = enc }})
	}
	if v, ok := str("googleGroupsKey"); ok && v != secretPlaceholder {
		t := configkit.JSTrim(v)
		if t != "" {
			if _, err := oauth.ParseServiceAccountKey(t); err != nil {
				return apierror.New(apierror.CodeValidationFailed, "Chiave dell'account di servizio non valida: "+err.Error())
			}
		}
		enc, err := secret(t)
		if err != nil {
			return err
		}
		ups = append(ups, update{"googleGroupsKeyEncrypted", func(p *tenantdb.OAuthAdminUpdateSettingsParams) { p.GoogleGroupsKeyEncrypted = enc }})
	}
	if v, ok := str("googleGroupsAdminEmail"); ok {
		ups = append(ups, update{"googleGroupsAdminEmail", func(p *tenantdb.OAuthAdminUpdateSettingsParams) { p.GoogleGroupsAdminEmail = trimOrNil(v) }})
	}
	if raw, ok := body["allowedEmailDomains"]; ok {
		d := normalizeAllowedDomains(raw)
		ups = append(ups, update{"allowedEmailDomains", func(p *tenantdb.OAuthAdminUpdateSettingsParams) { p.AllowedEmailDomains = d }})
	}
	if v, ok := boolean("groupGateEnabled"); ok {
		ups = append(ups, update{"groupGateEnabled", func(p *tenantdb.OAuthAdminUpdateSettingsParams) { p.GroupGateEnabled = &v }})
	}
	for _, k := range []string{"groupStudenti", "groupDocenti", "groupAmministrazione", "groupDirezione"} {
		if v, ok := str(k); ok {
			t, field := trimOrNil(v), k
			ups = append(ups, update{field, func(p *tenantdb.OAuthAdminUpdateSettingsParams) {
				switch field {
				case "groupStudenti":
					p.GroupStudenti = t
				case "groupDocenti":
					p.GroupDocenti = t
				case "groupAmministrazione":
					p.GroupAmministrazione = t
				default:
					p.GroupDirezione = t
				}
			}})
		}
	}

	var saved tenantdb.OauthSetting
	err = configkit.InTx(r, func(q *tenantdb.Queries, _ pgx.Tx) error {
		cur, err := q.OAuthAdminLockSettings(r.Context())
		if err != nil {
			return err
		}
		p := paramsFrom(cur)
		for _, u := range ups {
			u.apply(&p)
		}
		// Come settings.update di Sequelize: nessun campo cambiato, nessuna
		// scrittura (updatedAt resta com'è).
		if equalParams(p, paramsFrom(cur)) {
			saved = cur
			return nil
		}
		p.Now = configkit.JSMillis(h.now())
		saved, err = q.OAuthAdminUpdateSettings(r.Context(), p)
		return err
	})
	if err != nil {
		return configkit.MapDBError(err)
	}
	restart := false
	for _, u := range ups {
		if !dynamicFields[u.key] {
			restart = true
		}
	}
	return configkit.WriteJSON(w, http.StatusOK, struct {
		Settings        safeSettings `json:"settings"`
		RestartRequired bool         `json:"restartRequired"`
	}{h.toSafe(saved), restart})
}

func paramsFrom(s tenantdb.OauthSetting) tenantdb.OAuthAdminUpdateSettingsParams {
	return tenantdb.OAuthAdminUpdateSettingsParams{
		GoogleEnabled:                  s.GoogleEnabled,
		GoogleClientID:                 s.GoogleClientId,
		GoogleClientSecretEncrypted:    s.GoogleClientSecretEncrypted,
		GoogleCallbackUrl:              s.GoogleCallbackUrl,
		MicrosoftEnabled:               s.MicrosoftEnabled,
		MicrosoftClientID:              s.MicrosoftClientId,
		MicrosoftClientSecretEncrypted: s.MicrosoftClientSecretEncrypted,
		MicrosoftCallbackUrl:           s.MicrosoftCallbackUrl,
		MicrosoftTenant:                s.MicrosoftTenant,
		AllowedEmailDomains:            s.AllowedEmailDomains,
		GroupGateEnabled:               s.GroupGateEnabled,
		GroupStudenti:                  s.GroupStudenti,
		GroupDocenti:                   s.GroupDocenti,
		GroupAmministrazione:           s.GroupAmministrazione,
		GroupDirezione:                 s.GroupDirezione,
		GoogleGroupsKeyEncrypted:       s.GoogleGroupsKeyEncrypted,
		GoogleGroupsAdminEmail:         s.GoogleGroupsAdminEmail,
	}
}

// equalParams confronta i valori (non i puntatori) dei campi.
func equalParams(a, b tenantdb.OAuthAdminUpdateSettingsParams) bool {
	sa, _ := json.Marshal(a)
	sb, _ := json.Marshal(b)
	return string(sa) == string(sb)
}

// normalizeAllowedDomains è normalizeAllowedDomainsInput della 1.x, con
// l'array unito da virgole (Array.join): lista canonica separata da
// virgole, oppure null se vuota o se il valore non è una stringa.
func normalizeAllowedDomains(raw json.RawMessage) *string {
	var s string
	switch configkit.KindOf(raw) {
	case configkit.KindString:
		s, _ = configkit.StringOf(raw)
	case configkit.KindArray:
		s = configkit.ToString(raw)
	default:
		return nil
	}
	list := oauth.ParseAllowedDomains(s)
	if len(list) == 0 {
		return nil
	}
	out := strings.Join(list, ",")
	return &out
}

// validateCallbackURL è validateCallbackUrl della 1.x: vuoto → null, un
// percorso relativo ("/…") o un URL assoluto http/https così com'è (dopo il
// trim); il resto è rifiutato, perché un callback arbitrario dirotterebbe il
// codice di autorizzazione verso un altro host.
func validateCallbackURL(raw string) (*string, error) {
	t := configkit.JSTrim(raw)
	if t == "" {
		return nil, nil
	}
	if strings.HasPrefix(t, "/") {
		return &t, nil
	}
	scheme, ok := parseWHATWG(t)
	if !ok {
		return nil, apierror.New(apierror.CodeValidationFailed, "Callback URL non valido")
	}
	if scheme != "http" && scheme != "https" {
		return nil, apierror.New(apierror.CodeValidationFailed, "Callback URL deve usare http o https")
	}
	return &t, nil
}
