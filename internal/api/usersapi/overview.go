package usersapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/accessstore"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/oauth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// Panoramica gruppi M365 ↔ ruoli: routes/usersOverview.js e
// lib/group-role-map.js della 1.x.

// roleRule è una regola gruppo → ruolo; fra più gruppi vince il ruolo più alto.
type roleRule struct {
	group    string
	role     string
	priority int32
}

// loadRules è loadCadenzaRules: le regole di group_role_maps, oppure, se la
// tabella è vuota, quelle predefinite dai nomi dei gruppi di oauth_settings.
func loadRules(ctx context.Context, q *tenantdb.Queries) ([]roleRule, error) {
	rows, err := q.UsersAdminGroupRoleMaps(ctx)
	if err != nil {
		return nil, err
	}
	if len(rows) > 0 {
		rules := make([]roleRule, len(rows))
		for i, r := range rows {
			rules[i] = roleRule{group: r.GroupDisplayName, role: r.Role, priority: r.Priority}
		}
		return rules, nil
	}
	s, err := q.UsersAdminOAuthGroups(ctx)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	or := func(p *string, def string) string {
		if p == nil || *p == "" {
			return def
		}
		return *p
	}
	all := []roleRule{
		{or(s.GroupDirezione, "Direzione"), "admin", 1},
		{or(s.GroupAmministrazione, "Amministrazione"), "admin", 2},
		{or(s.GroupDocenti, "Docenti"), "docente", 4},
		{or(s.GroupStudenti, "Studenti"), "studente", 5},
	}
	var rules []roleRule
	for _, r := range all {
		if jsTrim(r.group) != "" {
			rules = append(rules, r)
		}
	}
	return rules, nil
}

// groupNames legge la colonna m365Groups: un array JSON (altro → vuoto).
// raw è l'array compatto, come lo riscrive JSON.stringify.
func groupNames(col []byte) (raw json.RawMessage, keys []string) {
	var items []json.RawMessage
	if err := json.Unmarshal(col, &items); err != nil || items == nil {
		return json.RawMessage("[]"), nil
	}
	var buf bytes.Buffer
	if json.Compact(&buf, col) != nil {
		return json.RawMessage("[]"), nil
	}
	keys = make([]string, len(items))
	for i, it := range items {
		keys[i] = strings.ToLower(jsTrim(jsToString(it)))
	}
	return buf.Bytes(), keys
}

// matches dice se la regola riguarda uno dei gruppi (già normalizzati).
// resolveCadenzaRole scarta le regole con il nome del gruppo vuoto dopo il
// trim; la panoramica solo quelle con il nome vuoto (strict=false), quindi
// un nome di soli spazi combacia con un gruppo vuoto.
func (r roleRule) matches(groups []string, strict bool) bool {
	// Come all'accesso: un'unità organizzativa vale anche con la "/" finale.
	g := oauth.RuleKey(r.group)
	if r.group == "" || (strict && g == "") {
		return false
	}
	for _, x := range groups {
		if x == g {
			return true
		}
	}
	return false
}

// resolveRole è oauth.ResolveRole sulle regole della panoramica: vince il
// ruolo più alto fra quelli dei gruppi dell'utente; "" se nessuno.
func resolveRole(groups []string, rules []roleRule) string {
	if len(groups) == 0 {
		return ""
	}
	best := ""
	for _, r := range rules {
		if r.matches(groups, true) && oauth.RoleRank(r.role) > oauth.RoleRank(best) {
			best = r.role
		}
	}
	return best
}

// overviewRow è una riga di GET /api/admin/users-overview.
type overviewRow struct {
	Email       string          `json:"email"`
	Nome        string          `json:"nome"`
	IsActive    *bool           `json:"isActive"`
	Status      string          `json:"status"`
	M365Groups  json.RawMessage `json:"m365Groups"`
	Role        string          `json:"role"`
	RoleRisolto *string         `json:"roleRisolto"`
	Stato       string          `json:"stato"`
}

// overview è GET /api/admin/users-overview: per ogni utente i gruppi M365
// dell'ultimo login, il ruolo in Cadenza, quello risolto dalle regole
// correnti e lo stato di allineamento (non_mappato, disallineato,
// allineato).
func (h *handlers) overview(w http.ResponseWriter, r *http.Request) error {
	q, err := queries(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	rules, err := loadRules(ctx, q)
	if err != nil {
		return err
	}
	users, err := q.UsersAdminOverview(ctx)
	if err != nil {
		return err
	}
	rows := make([]overviewRow, 0, len(users))
	for _, u := range users {
		raw, groups := groupNames(u.M365Groups)
		matched := false
		for _, rule := range rules {
			if rule.matches(groups, false) {
				matched = true
				break
			}
		}
		row := overviewRow{
			Email:      u.Email,
			Nome:       jsTrim(u.FirstName + " " + u.LastName),
			IsActive:   u.IsActive,
			Status:     u.Status,
			M365Groups: raw,
			Role:       u.Role,
		}
		resolved := resolveRole(groups, rules)
		if resolved != "" {
			row.RoleRisolto = &resolved
		}
		switch {
		case !matched:
			row.Stato = "non_mappato"
		case resolved != "" && resolved != u.Role:
			row.Stato = "disallineato"
		default:
			row.Stato = "allineato"
		}
		rows = append(rows, row)
	}
	return writeJSON(w, http.StatusOK, map[string]any{"users": rows})
}

// realign è POST /api/admin/users-overview/realign { email }: porta subito
// l'utente al ruolo risolto dai suoi gruppi (e da "pending" ad "approved"),
// senza aspettare il prossimo login.
func (h *handlers) realign(w http.ResponseWriter, r *http.Request) error {
	b, err := readBody(w, r)
	if err != nil {
		return err
	}
	// String(req.body?.email || '').trim().toLowerCase()
	email := ""
	if jsTruthy(b["email"]) {
		email = strings.ToLower(jsTrim(jsToString(b["email"])))
	}
	if email == "" {
		return apierror.HTTP(http.StatusBadRequest, "Email mancante")
	}
	// Riallinea il ruolo base dai gruppi SSO, anche a admin: solo un
	// amministratore (regola 1 dell'ADR-001).
	if !identity(r).IsAdmin() {
		return errLevel()
	}
	ctx := r.Context()
	var out struct {
		Email  string `json:"email"`
		Role   string `json:"role"`
		Status string `json:"status"`
	}
	err = inTx(r, func(q *tenantdb.Queries) error {
		target, err := q.GetUserByEmail(ctx, email)
		if errors.Is(err, pgx.ErrNoRows) {
			return apierror.HTTP(http.StatusNotFound, msgUserNotFound)
		}
		if err != nil {
			return err
		}
		rules, err := loadRules(ctx, q)
		if err != nil {
			return err
		}
		_, groups := groupNames(target.M365Groups)
		resolved := resolveRole(groups, rules)
		if resolved == "" {
			return apierror.HTTP(http.StatusBadRequest, "Nessun ruolo risolto dai gruppi: niente da riallineare")
		}
		next := target
		next.Role = tenantdb.EnumUsersRole(resolved)
		if next.Status == tenantdb.EnumUsersStatusPending {
			next.Status = tenantdb.EnumUsersStatusApproved
		}
		saved, err := h.saveIfChanged(ctx, q, target, next)
		if err != nil {
			return err
		}
		// Anche i ruoli configurabili che i gruppi danno (ADR-001).
		if saved.Role != tenantdb.EnumUsersRoleAdmin {
			if err := accessstore.SyncGroupRoles(ctx, q, saved.ID, groups); err != nil {
				return err
			}
		}
		out.Email, out.Role, out.Status = email, resolved, string(saved.Status)
		return nil
	})
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, out)
}
