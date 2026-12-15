// Package accessapi gestisce i ruoli configurabili e la loro assegnazione
// agli utenti (ADR-001, docs/v2/ADR-001-permessi.md). Rotte nuove della 2.0:
// non esistono nella 1.x.
//
//	GET    /api/admin/access/permissions   catalogo dei permessi        roles.assign
//	GET    /api/admin/access/roles         ruoli con permessi e membri  roles.assign
//	POST   /api/admin/access/roles         crea un ruolo                roles.manage
//	PUT    /api/admin/access/roles/{id}    modifica un ruolo            roles.manage
//	DELETE /api/admin/access/roles/{id}    elimina un ruolo             roles.manage
//	GET    /api/users/{id}/access-roles    ruoli assegnati a un utente  roles.assign
//	PUT    /api/users/{id}/access-roles    imposta i ruoli di un utente roles.assign
//	GET    /api/admin/access/group-roles   ruoli dati dai gruppi SSO    roles.manage
//	PUT    /api/admin/access/group-roles   sostituisce le mappature     roles.manage
//
// roles.manage ce l'ha solo l'amministratore (ruolo base admin). Chi ha
// roles.assign assegna solo ruoli che non gli darebbero più di quanto ha
// (access.CanGrant) e agisce solo su utenti del suo livello
// (access.MayManage); nessuno cambia i propri ruoli. Le scritture finiscono
// nel registro di audit come ogni altra scrittura autenticata.
package accessapi

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/access"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/accessstore"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// Mux è ciò su cui Register monta le rotte.
type Mux = configkit.Mux

// Deps sono le dipendenze delle rotte.
type Deps struct {
	// Authenticate verifica il token e mette l'identità nel contesto
	// (httpx.Stack.RequireUser). Obbligatorio.
	Authenticate func(http.Handler) http.Handler
}

const (
	maxNameLen = 120
	maxDescLen = 1000
	maxKeyLen  = 60

	msgLevel = "Non puoi gestire un utente con permessi superiori ai tuoi"
)

// Register monta le rotte su mux. Il database dell'istituto (reqctx) deve
// essere già nel contesto della richiesta.
func Register(mux Mux, deps Deps) {
	if deps.Authenticate == nil {
		panic("accessapi: Deps.Authenticate obbligatorio")
	}
	h := &handlers{}
	route := func(pattern string, perm access.Perm, fn apierror.HandlerFunc) {
		mux.Handle(pattern, deps.Authenticate(access.Require(perm)(requireIdentity(fn))))
	}
	route("GET /api/admin/access/permissions", access.RolesAssign, h.permissions)
	route("GET /api/admin/access/roles", access.RolesAssign, h.listRoles)
	route("POST /api/admin/access/roles", access.RolesManage, h.createRole)
	route("PUT /api/admin/access/roles/{id}", access.RolesManage, h.updateRole)
	route("DELETE /api/admin/access/roles/{id}", access.RolesManage, h.deleteRole)
	route("GET /api/users/{id}/access-roles", access.RolesAssign, h.userRoles)
	route("PUT /api/users/{id}/access-roles", access.RolesAssign, h.setUserRoles)
	route("GET /api/admin/access/group-roles", access.RolesManage, h.listGroupRoles)
	route("PUT /api/admin/access/group-roles", access.RolesManage, h.setGroupRoles)
}

type handlers struct{}

func requireIdentity(next apierror.HandlerFunc) apierror.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		if _, ok := auth.IdentityFromContext(r.Context()); !ok {
			return apierror.HTTP(http.StatusUnauthorized, "Non autenticato")
		}
		return next(w, r)
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) error {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	return json.NewEncoder(w).Encode(v)
}

func badRequest(msg string) error { return apierror.New(apierror.CodeValidationFailed, msg) }

func notFound(msg string) error {
	return apierror.New(apierror.CodeNotFound, msg, apierror.WithStatus(http.StatusNotFound))
}

// ---------------------------------------------------------------------------
// Catalogo e ruoli
// ---------------------------------------------------------------------------

type permJSON struct {
	Perm      string `json:"perm"`
	Grantable bool   `json:"grantable"`
}

// permissions è GET /api/admin/access/permissions.
func (h *handlers) permissions(w http.ResponseWriter, _ *http.Request) error {
	out := []permJSON{}
	for _, p := range access.Catalog() {
		out = append(out, permJSON{string(p), access.Grantable(p)})
	}
	return writeJSON(w, http.StatusOK, struct {
		Permissions []permJSON `json:"permissions"`
	}{out})
}

type roleJSON struct {
	ID          int32    `json:"id"`
	Key         string   `json:"key"`
	Name        string   `json:"name"`
	Description *string  `json:"description"`
	IsSystem    bool     `json:"isSystem"`
	Perms       []string `json:"perms"`
	Members     int64    `json:"members"`
}

// listRoles è GET /api/admin/access/roles.
func (h *handlers) listRoles(w http.ResponseWriter, r *http.Request) error {
	q, err := configkit.Queries(r)
	if err != nil {
		return err
	}
	rows, err := q.AccessListRoles(r.Context())
	if err != nil {
		return err
	}
	perms, err := q.AccessListRolePerms(r.Context())
	if err != nil {
		return err
	}
	byRole := map[int32][]string{}
	for _, p := range perms {
		byRole[p.RoleID] = append(byRole[p.RoleID], p.Perm)
	}
	out := make([]roleJSON, 0, len(rows))
	for _, row := range rows {
		ps := byRole[row.ID]
		if ps == nil {
			ps = []string{}
		}
		out = append(out, roleJSON{row.ID, row.Key, row.Name, row.Description, row.IsSystem, ps, row.Members})
	}
	return writeJSON(w, http.StatusOK, struct {
		Roles []roleJSON `json:"roles"`
	}{out})
}

// roleInput sono i campi di POST e PUT dei ruoli, già validati.
type roleInput struct {
	name        string
	description *string
	perms       []string
	hasName     bool
	hasDesc     bool
	hasPerms    bool
	key         string
}

func parseRoleInput(b configkit.Body) (roleInput, error) {
	var in roleInput
	if b.Has("name") {
		s, ok := configkit.StringOf(b["name"])
		s = strings.TrimSpace(s)
		if !ok || s == "" || utf8.RuneCountInString(s) > maxNameLen {
			return in, badRequest("Il nome del ruolo è obbligatorio (massimo 120 caratteri)")
		}
		in.name, in.hasName = s, true
	}
	if b.Has("description") {
		in.hasDesc = true
		if !configkit.Nullish(b["description"]) {
			s, ok := configkit.StringOf(b["description"])
			s = strings.TrimSpace(s)
			if !ok || utf8.RuneCountInString(s) > maxDescLen {
				return in, badRequest("La descrizione deve essere un testo (massimo 1000 caratteri)")
			}
			if s != "" {
				in.description = &s
			}
		}
	}
	if b.Has("perms") {
		items, ok := configkit.Items(b["perms"])
		if !ok {
			return in, badRequest("perms deve essere un elenco di permessi")
		}
		seen := map[string]bool{}
		for _, raw := range items {
			p, ok := configkit.StringOf(raw)
			if !ok || !access.Grantable(access.Perm(p)) {
				return in, badRequest("Permesso non concedibile: " + string(raw))
			}
			if !seen[p] {
				seen[p] = true
				in.perms = append(in.perms, p)
			}
		}
		slices.Sort(in.perms)
		in.hasPerms = true
	}
	return in, nil
}

var slugRE = regexp.MustCompile(`[^a-z0-9]+`)

// slug ricava la chiave del ruolo dal nome: minuscole, senza accenti, solo
// a-z0-9 e trattini.
func slug(name string) string {
	d := norm.NFD.String(strings.ToLower(name))
	var sb strings.Builder
	for _, r := range d {
		if r < 0x80 {
			sb.WriteRune(r)
		}
	}
	s := strings.Trim(slugRE.ReplaceAllString(sb.String(), "-"), "-")
	if s == "" {
		s = "ruolo"
	}
	if len(s) > maxKeyLen-5 {
		s = strings.Trim(s[:maxKeyLen-5], "-")
	}
	return s
}

// createRole è POST /api/admin/access/roles { name, description?, perms? }.
func (h *handlers) createRole(w http.ResponseWriter, r *http.Request) error {
	b, err := configkit.ReadBody(w, r)
	if err != nil {
		return err
	}
	in, err := parseRoleInput(b)
	if err != nil {
		return err
	}
	if !in.hasName {
		return badRequest("Il nome del ruolo è obbligatorio (massimo 120 caratteri)")
	}
	var id int32
	err = configkit.InTx(r, func(q *tenantdb.Queries, _ pgxTx) error {
		base := slug(in.name)
		key := base
		for i := 2; ; i++ {
			taken, err := q.AccessRoleKeyExists(r.Context(), key)
			if err != nil {
				return err
			}
			if !taken {
				break
			}
			key = base + "-" + itoa(i)
		}
		id, err = q.AccessInsertRole(r.Context(), tenantdb.AccessInsertRoleParams{Key: key, Name: in.name, Description: in.description})
		if err != nil {
			return err
		}
		return setRolePerms(r, q, id, in.perms)
	})
	if err != nil {
		return err
	}
	return h.respondRole(w, r, http.StatusCreated, id)
}

// updateRole è PUT /api/admin/access/roles/{id}: i campi assenti restano
// quelli attuali. La chiave non cambia; i ruoli di sistema si possono
// modificare ma non eliminare.
func (h *handlers) updateRole(w http.ResponseWriter, r *http.Request) error {
	b, err := configkit.ReadBody(w, r)
	if err != nil {
		return err
	}
	in, err := parseRoleInput(b)
	if err != nil {
		return err
	}
	id := configkit.PathInt32(r, "id")
	err = configkit.InTx(r, func(q *tenantdb.Queries, _ pgxTx) error {
		cur, err := q.AccessGetRole(r.Context(), id)
		if configkit.IsNoRows(err) {
			return notFound("Ruolo non trovato")
		}
		if err != nil {
			return err
		}
		name, desc := cur.Name, cur.Description
		if in.hasName {
			name = in.name
		}
		if in.hasDesc {
			desc = in.description
		}
		if err := q.AccessUpdateRole(r.Context(), tenantdb.AccessUpdateRoleParams{ID: id, Name: name, Description: desc}); err != nil {
			return err
		}
		if in.hasPerms {
			return setRolePerms(r, q, id, in.perms)
		}
		return nil
	})
	if err != nil {
		return err
	}
	return h.respondRole(w, r, http.StatusOK, id)
}

// deleteRole è DELETE /api/admin/access/roles/{id}: toglie anche le
// assegnazioni (ON DELETE CASCADE). I ruoli di sistema no.
func (h *handlers) deleteRole(w http.ResponseWriter, r *http.Request) error {
	q, err := configkit.Queries(r)
	if err != nil {
		return err
	}
	id := configkit.PathInt32(r, "id")
	cur, err := q.AccessGetRole(r.Context(), id)
	if configkit.IsNoRows(err) {
		return notFound("Ruolo non trovato")
	}
	if err != nil {
		return err
	}
	if cur.IsSystem {
		return apierror.HTTP(http.StatusConflict, "I ruoli di sistema non si eliminano: se ne possono modificare i permessi")
	}
	if err := q.AccessDeleteRole(r.Context(), id); err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, struct {
		Message string `json:"message"`
	}{"Ruolo eliminato"})
}

func setRolePerms(r *http.Request, q *tenantdb.Queries, id int32, perms []string) error {
	if err := q.AccessDeleteRolePerms(r.Context(), id); err != nil {
		return err
	}
	for _, p := range perms {
		if err := q.AccessInsertRolePerm(r.Context(), tenantdb.AccessInsertRolePermParams{RoleId: id, Perm: p}); err != nil {
			return err
		}
	}
	return nil
}

func (h *handlers) respondRole(w http.ResponseWriter, r *http.Request, status int, id int32) error {
	q, err := configkit.Queries(r)
	if err != nil {
		return err
	}
	cur, err := q.AccessGetRole(r.Context(), id)
	if err != nil {
		return err
	}
	perms, err := q.AccessRolePerms(r.Context(), id)
	if err != nil {
		return err
	}
	if perms == nil {
		perms = []string{}
	}
	return writeJSON(w, status, struct {
		Role roleJSON `json:"role"`
	}{roleJSON{cur.ID, cur.Key, cur.Name, cur.Description, cur.IsSystem, perms, 0}})
}

// ---------------------------------------------------------------------------
// Ruoli di un utente
// ---------------------------------------------------------------------------

type userRoleJSON struct {
	ID   int32  `json:"id"`
	Key  string `json:"key"`
	Name string `json:"name"`
	// Source: "manual" (assegnato da un amministratore) o "sso" (dal gruppo).
	Source string `json:"source"`
}

// userRoles è GET /api/users/{id}/access-roles.
func (h *handlers) userRoles(w http.ResponseWriter, r *http.Request) error {
	q, err := configkit.Queries(r)
	if err != nil {
		return err
	}
	uid := configkit.PathInt32(r, "id")
	if _, err := q.GetUserByID(r.Context(), uid); configkit.IsNoRows(err) {
		return notFound("Utente non trovato")
	} else if err != nil {
		return err
	}
	out, err := userRolesJSON(r.Context(), q, uid)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, struct {
		Roles []userRoleJSON `json:"roles"`
	}{out})
}

// setUserRoles è PUT /api/users/{id}/access-roles { roleIds }: sostituisce i
// ruoli dell'utente con quelli indicati, nel rispetto delle regole 1 e 4
// dell'ADR-001.
func (h *handlers) setUserRoles(w http.ResponseWriter, r *http.Request) error {
	b, err := configkit.ReadBody(w, r)
	if err != nil {
		return err
	}
	items, ok := configkit.Items(b["roleIds"])
	if !ok {
		return badRequest("roleIds deve essere un elenco di numeri")
	}
	want := map[int32]bool{}
	for _, raw := range items {
		n, ok := configkit.IsInteger(raw)
		if !ok || n <= 0 || n > 1<<31-1 {
			return badRequest("roleIds deve contenere solo numeri interi positivi")
		}
		want[int32(n)] = true
	}
	caller := configkit.Identity(r)
	uid := configkit.PathInt32(r, "id")
	var roles []userRoleJSON
	err = configkit.InTx(r, func(q *tenantdb.Queries, _ pgxTx) error {
		ctx := r.Context()
		target, err := q.UsersAdminByIDForUpdate(ctx, uid)
		if configkit.IsNoRows(err) {
			return notFound("Utente non trovato")
		}
		if err != nil {
			return err
		}
		if int64(target.ID) == caller.ID {
			return apierror.New(apierror.CodeCannotSelfRoleChange, "Non puoi cambiare i tuoi stessi ruoli. Chiedi a un altro amministratore.")
		}
		if target.Role == tenantdb.EnumUsersRoleAdmin {
			return badRequest("Un amministratore ha già tutti i permessi: non servono ruoli aggiuntivi")
		}
		curPerms, err := q.AccessPermsForUser(ctx, uid)
		if err != nil {
			return err
		}
		if !access.MayManage(caller, string(target.Role), curPerms) {
			return apierror.HTTP(http.StatusForbidden, msgLevel)
		}
		curIDs, err := q.AccessUserRoleIDs(ctx, uid)
		if err != nil {
			return err
		}
		have := map[int32]bool{}
		for _, id := range curIDs {
			have[id] = true
		}
		// Ruoli che cambiano (aggiunti o tolti): ciascuno va concesso o
		// revocato nei limiti di chi agisce.
		changed := map[int32]bool{}
		for id := range want {
			if !have[id] {
				changed[id] = true
			}
		}
		for id := range have {
			if !want[id] {
				changed[id] = true
			}
		}
		for id := range changed {
			role, err := q.AccessGetRole(ctx, id)
			if configkit.IsNoRows(err) {
				return badRequest("Ruolo inesistente")
			}
			if err != nil {
				return err
			}
			perms, err := q.AccessRolePerms(ctx, role.ID)
			if err != nil {
				return err
			}
			if !access.CanGrant(caller, perms) {
				return apierror.HTTP(http.StatusForbidden,
					"Non puoi assegnare o togliere il ruolo «"+role.Name+"»: darebbe più permessi di quelli che hai")
			}
		}
		by := int32(caller.ID)
		for id := range changed {
			if want[id] {
				err = q.AccessInsertUserRole(ctx, tenantdb.AccessInsertUserRoleParams{UserId: uid, RoleId: id, AssignedBy: &by})
			} else {
				err = q.AccessDeleteUserRole(ctx, tenantdb.AccessDeleteUserRoleParams{UserId: uid, RoleId: id})
			}
			if err != nil {
				return err
			}
		}
		roles, err = userRolesJSON(ctx, q, uid)
		return err
	})
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, struct {
		Roles []userRoleJSON `json:"roles"`
	}{roles})
}

// userRolesJSON elenca i ruoli di un utente con l'origine dell'assegnazione.
func userRolesJSON(ctx context.Context, q *tenantdb.Queries, uid int32) ([]userRoleJSON, error) {
	rows, err := q.AccessUserRolesWithSource(ctx, uid)
	if err != nil {
		return nil, err
	}
	out := []userRoleJSON{}
	for _, row := range rows {
		role, err := q.AccessGetRole(ctx, row.RoleID)
		if err != nil {
			return nil, err
		}
		out = append(out, userRoleJSON{role.ID, role.Key, role.Name, row.Source})
	}
	return out, nil
}

// ---------------------------------------------------------------------------
// Ruoli dati dai gruppi SSO (fase 3)
// ---------------------------------------------------------------------------

type groupRoleJSON struct {
	Group   string  `json:"group"`
	RoleIDs []int32 `json:"roleIds"`
}

// listGroupRoles è GET /api/admin/access/group-roles: per ogni gruppo SSO i
// ruoli configurabili che dà, oltre al ruolo base della mappa gruppo → ruolo.
func (h *handlers) listGroupRoles(w http.ResponseWriter, r *http.Request) error {
	q, err := configkit.Queries(r)
	if err != nil {
		return err
	}
	rows, err := q.AccessListGroupRoles(r.Context())
	if err != nil {
		return err
	}
	out := []groupRoleJSON{}
	for _, row := range rows {
		if n := len(out); n > 0 && out[n-1].Group == row.GroupName {
			out[n-1].RoleIDs = append(out[n-1].RoleIDs, row.RoleID)
			continue
		}
		out = append(out, groupRoleJSON{row.GroupName, []int32{row.RoleID}})
	}
	return writeJSON(w, http.StatusOK, struct {
		Mappings []groupRoleJSON `json:"mappings"`
	}{out})
}

// setGroupRoles è PUT /api/admin/access/group-roles { mappings }: sostituisce
// tutte le mappature. I nomi si confrontano senza maiuscole e spazi ai lati,
// come nella mappa gruppo → ruolo base; i ruoli devono esistere. Le
// assegnazioni si riallineano all'accesso successivo di ciascun utente.
func (h *handlers) setGroupRoles(w http.ResponseWriter, r *http.Request) error {
	b, err := configkit.ReadBody(w, r)
	if err != nil {
		return err
	}
	items, ok := configkit.Items(b["mappings"])
	if !ok {
		return badRequest("mappings deve essere un elenco")
	}
	want := map[string]map[int32]bool{}
	var order []string
	for _, raw := range items {
		var m struct {
			Group   string  `json:"group"`
			RoleIDs []int64 `json:"roleIds"`
		}
		if err := json.Unmarshal(raw, &m); err != nil {
			return badRequest("Ogni mappatura ha un gruppo e un elenco di roleIds")
		}
		g := accessstore.NormalizeGroup(m.Group)
		if g == "" || utf8.RuneCountInString(g) > 255 {
			return badRequest("Il nome del gruppo è obbligatorio (massimo 255 caratteri)")
		}
		if want[g] == nil {
			want[g] = map[int32]bool{}
			order = append(order, g)
		}
		for _, id := range m.RoleIDs {
			if id <= 0 || id > 1<<31-1 {
				return badRequest("roleIds deve contenere solo numeri interi positivi")
			}
			want[g][int32(id)] = true
		}
	}
	err = configkit.InTx(r, func(q *tenantdb.Queries, _ pgxTx) error {
		ctx := r.Context()
		if err := q.AccessDeleteAllGroupRoles(ctx); err != nil {
			return err
		}
		for _, g := range order {
			for id := range want[g] {
				if _, err := q.AccessGetRole(ctx, id); configkit.IsNoRows(err) {
					return badRequest("Ruolo inesistente")
				} else if err != nil {
					return err
				}
				if err := q.AccessInsertGroupRole(ctx, tenantdb.AccessInsertGroupRoleParams{GroupName: g, RoleId: id}); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	return h.listGroupRoles(w, r)
}
