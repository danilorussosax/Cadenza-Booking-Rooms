package oauthadminapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strings"

	"github.com/jackc/pgx/v5"
	"golang.org/x/text/collate"
	"golang.org/x/text/language"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/jsonx"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/oauth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// validRoles sono VALID_ROLES della 1.x ("ruoli" nella risposta).
var validRoles = []string{"admin", "docente", "studente"}

// maxRules è il numero massimo di regole di un PUT.
const maxRules = 100

const msgSaveFailed = "Errore nel salvataggio del mapping"

// Group è un gruppo del tenant Microsoft 365.
type Group struct {
	ID          string `json:"id"`
	DisplayName string `json:"displayName"`
}

// TenantGroups elenca i gruppi del tenant Microsoft con le credenziali
// dell'app (getAppOnlyToken + listTenantGroups della 1.x). Un errore vale
// "elenco non disponibile": la UI ricade sul testo libero.
type TenantGroups interface {
	List(ctx context.Context, tenant, clientID, clientSecret string) ([]Group, error)
}

// HTTPTenantGroups è TenantGroups sulle API di Microsoft: token
// client_credentials e GET /v1.0/groups paginato, ordinato per nome come
// localeCompare(…, 'it'). Il valore zero usa gli URL di produzione e
// http.DefaultClient.
type HTTPTenantGroups struct {
	// LoginURL è la radice di Microsoft Entra (default
	// https://login.microsoftonline.com).
	LoginURL string
	// GraphURL è la radice di Microsoft Graph (default oauth.DefaultGraphURL).
	GraphURL string
	Client   *http.Client
}

// maxGroupPages è il limite di pagine di listTenantGroups.
const maxGroupPages = 50

// maxBody limita le risposte lette da Microsoft.
const maxBody = 8 << 20

func (g HTTPTenantGroups) client() *http.Client {
	if g.Client == nil {
		return http.DefaultClient
	}
	return g.Client
}

// List implementa TenantGroups.
func (g HTTPTenantGroups) List(ctx context.Context, tenant, clientID, clientSecret string) ([]Group, error) {
	login := strings.TrimSuffix(g.LoginURL, "/")
	if login == "" {
		login = "https://login.microsoftonline.com"
	}
	graph := strings.TrimSuffix(g.GraphURL, "/")
	if graph == "" {
		graph = oauth.DefaultGraphURL
	}
	form := url.Values{
		"client_id":     {clientID},
		"client_secret": {clientSecret},
		"scope":         {"https://graph.microsoft.com/.default"},
		"grant_type":    {"client_credentials"},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		login+"/"+url.PathEscape(tenant)+"/oauth2/v2.0/token", strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	var tok struct {
		AccessToken string `json:"access_token"`
	}
	if err := g.do(req, &tok); err != nil {
		return nil, err
	}
	if tok.AccessToken == "" {
		return nil, errors.New("oauthadminapi: token app-only assente")
	}

	base, err := url.Parse(graph)
	if err != nil {
		return nil, err
	}
	groups := []Group{}
	next := graph + "/v1.0/groups?$select=id,displayName&$top=999"
	for page := 0; next != "" && page < maxGroupPages; page++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, next, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+tok.AccessToken)
		var data struct {
			Value []struct {
				ID          any `json:"id"`
				DisplayName any `json:"displayName"`
			} `json:"value"`
			NextLink string `json:"@odata.nextLink"`
		}
		if err := g.do(req, &data); err != nil {
			return nil, err
		}
		for _, v := range data.Value {
			id, _ := v.ID.(string)
			name, _ := v.DisplayName.(string)
			if id != "" && name != "" {
				groups = append(groups, Group{id, name})
			}
		}
		next = data.NextLink
		if next != "" {
			u, err := url.Parse(next)
			if err != nil || u.Scheme != base.Scheme || u.Host != base.Host {
				return nil, fmt.Errorf("oauthadminapi: nextLink di Graph fuori da %s", base.Host)
			}
		}
	}
	SortGroups(groups)
	return groups, nil
}

func (g HTTPTenantGroups) do(req *http.Request, out any) error {
	res, err := g.client().Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, maxBody))
	if err != nil {
		return err
	}
	if res.StatusCode < 200 || res.StatusCode > 299 {
		return fmt.Errorf("oauthadminapi: %s: stato %d", req.URL.Path, res.StatusCode)
	}
	return json.Unmarshal(body, out)
}

// SortGroups ordina per displayName come localeCompare(…, 'it').
func SortGroups(groups []Group) {
	c := collate.New(language.Italian)
	// collate.Collator non è sicuro per l'uso concorrente: uno per chiamata.
	keys := make([][]byte, len(groups))
	var buf collate.Buffer
	for i, g := range groups {
		keys[i] = append([]byte(nil), c.KeyFromString(&buf, g.DisplayName)...)
		buf.Reset()
	}
	idx := make([]int, len(groups))
	for i := range idx {
		idx[i] = i
	}
	sortStable(idx, func(a, b int) bool { return string(keys[a]) < string(keys[b]) })
	sorted := make([]Group, len(groups))
	for i, j := range idx {
		sorted[i] = groups[j]
	}
	copy(groups, sorted)
}

func sortStable(idx []int, less func(a, b int) bool) {
	// Insertion sort stabile: gli elenchi sono piccoli (gruppi di un istituto).
	for i := 1; i < len(idx); i++ {
		for j := i; j > 0 && less(idx[j], idx[j-1]); j-- {
			idx[j], idx[j-1] = idx[j-1], idx[j]
		}
	}
}

// ruleJSON è una regola nella risposta del GET.
type ruleJSON struct {
	GroupID          *string `json:"groupId"`
	GroupDisplayName string  `json:"groupDisplayName"`
	Role             string  `json:"role"`
	Priority         int32   `json:"priority"`
}

// rowJSON è una riga di group_role_maps (GroupRoleMap.toJSON).
type rowJSON struct {
	ID               int32      `json:"id"`
	GroupID          *string    `json:"groupId"`
	GroupDisplayName string     `json:"groupDisplayName"`
	Role             string     `json:"role"`
	Priority         int32      `json:"priority"`
	CreatedAt        jsonx.Time `json:"createdAt"`
	UpdatedAt        jsonx.Time `json:"updatedAt"`
}

// getGroupRoleMap è GET /api/admin/group-role-map: regole attuali (o
// quelle predefinite dai nomi dei gruppi se la tabella è vuota, come le usa
// il login) e gruppi del tenant per la tendina (null se non disponibili).
func (h *handlers) getGroupRoleMap(w http.ResponseWriter, r *http.Request) error {
	q, err := configkit.Queries(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	var settings *tenantdb.OauthSetting
	s, err := q.OAuthAdminSettings(ctx)
	switch {
	case err == nil:
		settings = &s
	case !configkit.IsNoRows(err):
		return err
	}
	rows, err := q.OAuthAdminGroupRoleMaps(ctx)
	if err != nil {
		return err
	}
	rules := []ruleJSON{}
	if len(rows) > 0 {
		for _, row := range rows {
			rules = append(rules, ruleJSON{row.GroupId, row.GroupDisplayName, string(row.Role), row.Priority})
		}
	} else {
		var g oauth.GroupNames
		if settings != nil {
			g = oauth.GroupNames{Direzione: settings.GroupDirezione, Amministrazione: settings.GroupAmministrazione,
				Docenti: settings.GroupDocenti, Studenti: settings.GroupStudenti}
		}
		for _, rule := range oauth.DefaultRules(g) {
			rules = append(rules, ruleJSON{nil, rule.Group, rule.Role, rule.Priority})
		}
	}

	var tenantGroups []Group
	if settings != nil {
		tenant, clientID := or(settings.MicrosoftTenant, ""), or(settings.MicrosoftClientId, "")
		secret, _ := h.key.Decrypt(or(settings.MicrosoftClientSecretEncrypted, ""))
		if tenant != "" && clientID != "" && secret != "" {
			list, err := h.groups.List(ctx, tenant, clientID, secret)
			if err != nil {
				h.log.WarnContext(ctx, "oauthadminapi: gruppi del tenant non disponibili", "err", err)
			} else {
				tenantGroups = list
				if tenantGroups == nil {
					tenantGroups = []Group{}
				}
			}
		}
	}
	return configkit.WriteJSON(w, http.StatusOK, struct {
		Rules        []ruleJSON `json:"rules"`
		TenantGroups []Group    `json:"tenantGroups"`
		Ruoli        []string   `json:"ruoli"`
	}{rules, tenantGroups, validRoles})
}

// cleanRule è una regola validata da salvare.
type cleanRule struct {
	groupID  *string
	name     string
	role     string
	priority int32
}

// putGroupRoleMap è PUT /api/admin/group-role-map: sostituisce tutte le
// regole (replace-all) in una transazione.
func (h *handlers) putGroupRoleMap(w http.ResponseWriter, r *http.Request) error {
	body, err := configkit.ReadBody(w, r)
	if err != nil {
		return err
	}
	input, ok := configkit.Items(body["rules"])
	if !ok {
		return apierror.HTTP(http.StatusBadRequest, `Campo "rules" mancante o non valido`)
	}
	if len(input) > maxRules {
		return apierror.HTTP(http.StatusBadRequest, "Troppe regole (max 100)")
	}
	seen := map[string]bool{}
	cleaned := make([]cleanRule, 0, len(input))
	outOfRange := false
	for _, it := range input {
		var fields map[string]json.RawMessage
		if configkit.KindOf(it) == configkit.KindObject {
			_ = json.Unmarshal(it, &fields)
		}
		// String(r?.groupDisplayName || '').trim()
		name := ""
		if raw := fields["groupDisplayName"]; configkit.Truthy(raw) {
			name = configkit.JSTrim(configkit.ToString(raw))
		}
		if name == "" {
			return apierror.HTTP(http.StatusBadRequest, "Ogni regola richiede un gruppo")
		}
		role, isStr := configkit.StringOf(fields["role"])
		if !isStr || !contains(validRoles, role) {
			return apierror.HTTP(http.StatusBadRequest, "Ruolo non valido: "+configkit.ToString(fields["role"]))
		}
		priority, ok := jsParseInt(fields["priority"])
		if !ok || priority < 1 {
			return apierror.HTTP(http.StatusBadRequest, "Priority deve essere un intero ≥ 1")
		}
		key := strings.ToLower(name)
		if seen[key] {
			return apierror.HTTP(http.StatusBadRequest, `Gruppo duplicato: "`+name+`"`)
		}
		seen[key] = true
		var groupID *string
		if raw := fields["groupId"]; configkit.Truthy(raw) {
			s := configkit.ToString(raw)
			groupID = &s
		}
		// Un intero oltre INTEGER fa fallire l'INSERT nella 1.x (500).
		if priority > math.MaxInt32 {
			outOfRange = true
		}
		cleaned = append(cleaned, cleanRule{groupID, name, role, int32(min(priority, math.MaxInt32))})
	}

	if outOfRange {
		return apierror.HTTP(http.StatusInternalServerError, msgSaveFailed)
	}
	now := configkit.JSMillis(h.now())
	err = configkit.InTx(r, func(q *tenantdb.Queries, _ pgx.Tx) error {
		if err := q.OAuthAdminDeleteGroupRoleMaps(r.Context()); err != nil {
			return err
		}
		for _, c := range cleaned {
			if err := q.OAuthAdminInsertGroupRoleMap(r.Context(), tenantdb.OAuthAdminInsertGroupRoleMapParams{
				GroupID: c.groupID, GroupDisplayName: c.name, Role: tenantdb.EnumGroupRoleMapsRole(c.role),
				Priority: c.priority, Now: now,
			}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return apierror.HTTP(http.StatusInternalServerError, msgSaveFailed, apierror.WithCause(err))
	}
	q, err := configkit.Queries(r)
	if err != nil {
		return err
	}
	rows, err := q.OAuthAdminGroupRoleMaps(r.Context())
	if err != nil {
		return apierror.HTTP(http.StatusInternalServerError, msgSaveFailed, apierror.WithCause(err))
	}
	out := make([]rowJSON, 0, len(rows))
	for _, row := range rows {
		out = append(out, rowJSON{row.ID, row.GroupId, row.GroupDisplayName, string(row.Role), row.Priority,
			jsonx.NewTime(row.CreatedAt), jsonx.NewTime(row.UpdatedAt)})
	}
	return configkit.WriteJSON(w, http.StatusOK, map[string]any{"rules": out})
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// jsParseInt è Number.parseInt(String(x), 10) seguito da
// Number.isInteger: spazi iniziali, segno, le cifre iniziali; NaN → false.
func jsParseInt(raw json.RawMessage) (float64, bool) {
	s := strings.TrimLeftFunc(configkit.ToString(raw), configkit.IsJSSpace)
	neg := false
	if s != "" && (s[0] == '+' || s[0] == '-') {
		neg = s[0] == '-'
		s = s[1:]
	}
	n, digits := 0.0, 0
	for digits < len(s) && s[digits] >= '0' && s[digits] <= '9' {
		n = n*10 + float64(s[digits]-'0')
		digits++
	}
	if digits == 0 || math.IsInf(n, 0) {
		return 0, false
	}
	if neg {
		n = -n
	}
	return n, true
}
