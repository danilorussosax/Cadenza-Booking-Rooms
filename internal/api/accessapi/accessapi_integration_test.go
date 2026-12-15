package accessapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/accessapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/authstore"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/reqctx"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/testpg"
)

const jwtSecret = "accessapi-test-segreto-lungo-almeno-32-caratteri"

// Utenti: 1 admin, 2 studente, 3 docente, 20 segreteria, 21 delegato,
// 22 secondo delegato, 5 secondo admin.
var utenti = map[string]auth.User{
	"admin":      {ID: 1, Email: "admin@test.local", Role: auth.RoleAdmin},
	"studente":   {ID: 2, Email: "studente@test.local", Role: auth.RoleStudente},
	"docente":    {ID: 3, Email: "docente@test.local", Role: auth.RoleDocente},
	"admin2":     {ID: 5, Email: "admin2@test.local", Role: auth.RoleAdmin},
	"segreteria": {ID: 20, Email: "segreteria@test.local", Role: auth.RoleDocente},
	"delegato":   {ID: 21, Email: "delegato@test.local", Role: auth.RoleDocente},
	"delegato2":  {ID: 22, Email: "delegato2@test.local", Role: auth.RoleDocente},
}

type env struct {
	srv  *httptest.Server
	pool *pgxpool.Pool
	auth *auth.Service
}

func newEnv(t *testing.T) *env {
	t.Helper()
	pool := testpg.TenantDB(t)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `INSERT INTO users (id, email, "firstName", "lastName", role, status, "isActive", "createdAt", "updatedAt") VALUES
		(1, 'admin@test.local', 'A', 'A', 'admin', 'approved', true, now(), now()),
		(2, 'studente@test.local', 'S', 'S', 'studente', 'approved', true, now(), now()),
		(3, 'docente@test.local', 'D', 'D', 'docente', 'approved', true, now(), now()),
		(5, 'admin2@test.local', 'B', 'B', 'admin', 'approved', true, now(), now()),
		(20, 'segreteria@test.local', 'Sara', 'Seg', 'docente', 'approved', true, now(), now()),
		(21, 'delegato@test.local', 'Dino', 'Del', 'docente', 'approved', true, now(), now()),
		(22, 'delegato2@test.local', 'Dora', 'Del', 'docente', 'approved', true, now(), now())`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO access_user_roles ("userId", "roleId")
		SELECT 20, id FROM access_roles WHERE key = 'segreteria'
		UNION ALL SELECT 21, id FROM access_roles WHERE key = 'delegato'
		UNION ALL SELECT 22, id FROM access_roles WHERE key = 'delegato'`); err != nil {
		t.Fatal(err)
	}
	svc, err := auth.New(auth.Config{Secret: []byte(jwtSecret), TwoFAGraceDays: auth.DefaultTwoFAGraceDays})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	accessapi.Register(mux, accessapi.Deps{Authenticate: svc.Authenticate(authstore.Store{})})
	handler := apierror.JSONFallback(mux)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := pool.Acquire(r.Context())
		if err != nil {
			apierror.Write(w, err)
			return
		}
		defer conn.Release()
		handler.ServeHTTP(w, r.WithContext(reqctx.WithTenantDB(r.Context(), conn)))
	}))
	t.Cleanup(srv.Close)
	return &env{srv, pool, svc}
}

type resp struct {
	status int
	body   []byte
}

func (r resp) json(t *testing.T) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(r.body, &m); err != nil {
		t.Fatalf("JSON non valido: %v\n%s", err, r.body)
	}
	return m
}

func (e *env) do(t *testing.T, method, path, who string, body any) resp {
	t.Helper()
	var rd *bytes.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	} else {
		rd = bytes.NewReader(nil)
	}
	req, _ := http.NewRequest(method, e.srv.URL+path, rd)
	req.Header.Set("Content-Type", "application/json")
	if who != "" {
		tok, err := e.auth.Sign(utenti[who])
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	res, err := e.srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var buf bytes.Buffer
	_, _ = buf.ReadFrom(res.Body)
	return resp{res.StatusCode, buf.Bytes()}
}

func (e *env) perms(t *testing.T, userID int) []string {
	t.Helper()
	rows, err := e.pool.Query(context.Background(),
		`SELECT DISTINCT rp.perm FROM access_user_roles ur JOIN access_role_perms rp ON rp."roleId" = ur."roleId"
		 WHERE ur."userId" = $1 ORDER BY 1`, userID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			t.Fatal(err)
		}
		out = append(out, p)
	}
	return out
}

func (e *env) roleID(t *testing.T, key string) int {
	t.Helper()
	var id int
	if err := e.pool.QueryRow(context.Background(), `SELECT id FROM access_roles WHERE key = $1`, key).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestPermessiDelleRotte(t *testing.T) {
	e := newEnv(t)
	casi := []struct {
		nome, who, method, path string
		body                    any
		want                    int
	}{
		{"anonimo", "", "GET", "/api/admin/access/roles", nil, 401},
		{"studente elenca", "studente", "GET", "/api/admin/access/roles", nil, 403},
		{"segreteria elenca (niente roles.assign)", "segreteria", "GET", "/api/admin/access/roles", nil, 403},
		{"delegato elenca", "delegato", "GET", "/api/admin/access/roles", nil, 200},
		{"delegato elenca i permessi", "delegato", "GET", "/api/admin/access/permissions", nil, 200},
		{"admin elenca", "admin", "GET", "/api/admin/access/roles", nil, 200},
		{"delegato crea un ruolo", "delegato", "POST", "/api/admin/access/roles", map[string]any{"name": "X"}, 403},
		{"delegato elimina un ruolo", "delegato", "DELETE", "/api/admin/access/roles/1", nil, 403},
		{"segreteria modifica un ruolo", "segreteria", "PUT", "/api/admin/access/roles/1", map[string]any{"name": "X"}, 403},
	}
	for _, c := range casi {
		t.Run(c.nome, func(t *testing.T) {
			if r := e.do(t, c.method, c.path, c.who, c.body); r.status != c.want {
				t.Fatalf("stato %d, voglio %d: %s", r.status, c.want, r.body)
			}
		})
	}
}

func TestElencoRuoliEPermessi(t *testing.T) {
	e := newEnv(t)
	r := e.do(t, "GET", "/api/admin/access/roles", "admin", nil)
	roles := r.json(t)["roles"].([]any)
	byKey := map[string]map[string]any{}
	for _, x := range roles {
		m := x.(map[string]any)
		byKey[m["key"].(string)] = m
	}
	seg, del := byKey["segreteria"], byKey["delegato"]
	if seg == nil || del == nil || seg["isSystem"] != true {
		t.Fatalf("ruoli di sistema mancanti: %v", byKey)
	}
	if seg["members"].(float64) != 1 || del["members"].(float64) != 2 {
		t.Errorf("membri: segreteria %v, delegato %v; voglio 1 e 2", seg["members"], del["members"])
	}
	if len(seg["perms"].([]any)) != 3 {
		t.Errorf("permessi della segreteria: %v", seg["perms"])
	}
	perms := e.do(t, "GET", "/api/admin/access/permissions", "admin", nil).json(t)["permissions"].([]any)
	grantable := map[string]bool{}
	for _, x := range perms {
		m := x.(map[string]any)
		grantable[m["perm"].(string)] = m["grantable"].(bool)
	}
	if grantable["roles.manage"] || !grantable["bookings.manage"] || len(grantable) < 10 {
		t.Errorf("catalogo: %v", grantable)
	}
}

func TestCreaModificaEliminaRuolo(t *testing.T) {
	e := newEnv(t)
	r := e.do(t, "POST", "/api/admin/access/roles", "admin", map[string]any{
		"name": "Biblioteca è chiusa", "description": "Solo prestiti", "perms": []string{"loans.manage", "loans.manage"}})
	if r.status != 201 {
		t.Fatalf("crea: %d %s", r.status, r.body)
	}
	role := r.json(t)["role"].(map[string]any)
	if role["key"] != "biblioteca-e-chiusa" || len(role["perms"].([]any)) != 1 {
		t.Errorf("ruolo creato: %v", role)
	}
	id := int(role["id"].(float64))
	// Stesso nome: chiave diversa.
	r2 := e.do(t, "POST", "/api/admin/access/roles", "admin", map[string]any{"name": "Biblioteca è chiusa"})
	if r2.status != 201 || r2.json(t)["role"].(map[string]any)["key"] != "biblioteca-e-chiusa-2" {
		t.Errorf("secondo ruolo: %d %s", r2.status, r2.body)
	}
	// Validazione.
	for nome, body := range map[string]any{
		"senza nome":               map[string]any{"perms": []string{}},
		"nome vuoto":               map[string]any{"name": "  "},
		"roles.manage":             map[string]any{"name": "Z", "perms": []string{"roles.manage"}},
		"permesso sconosciuto":     map[string]any{"name": "Z", "perms": []string{"x.y"}},
		"perms non è un elenco":    map[string]any{"name": "Z", "perms": "loans.manage"},
		"descrizione non testuale": map[string]any{"name": "Z", "description": 5},
	} {
		if s := e.do(t, "POST", "/api/admin/access/roles", "admin", body).status; s != 400 {
			t.Errorf("%s: stato %d, voglio 400", nome, s)
		}
	}
	// Modifica: i campi assenti restano.
	u := e.do(t, "PUT", "/api/admin/access/roles/"+itoa(id), "admin", map[string]any{"perms": []string{"bookings.manage", "loans.manage"}})
	if u.status != 200 {
		t.Fatalf("modifica: %d %s", u.status, u.body)
	}
	got := u.json(t)["role"].(map[string]any)
	if got["name"] != "Biblioteca è chiusa" || got["description"] != "Solo prestiti" || len(got["perms"].([]any)) != 2 {
		t.Errorf("dopo la modifica: %v", got)
	}
	if s := e.do(t, "PUT", "/api/admin/access/roles/9999", "admin", map[string]any{"name": "Z"}).status; s != 404 {
		t.Errorf("ruolo inesistente: %d", s)
	}
	// Eliminazione: toglie anche le assegnazioni; i ruoli di sistema no.
	if s := e.do(t, "PUT", "/api/users/3/access-roles", "admin", map[string]any{"roleIds": []int{id}}).status; s != 200 {
		t.Fatalf("assegnazione: %d", s)
	}
	if s := e.do(t, "DELETE", "/api/admin/access/roles/"+itoa(id), "admin", nil).status; s != 200 {
		t.Fatalf("elimina: %d", s)
	}
	if len(e.perms(t, 3)) != 0 {
		t.Errorf("dopo l'eliminazione l'utente ha ancora %v", e.perms(t, 3))
	}
	if s := e.do(t, "DELETE", "/api/admin/access/roles/"+itoa(e.roleID(t, "segreteria")), "admin", nil).status; s != 409 {
		t.Errorf("eliminare un ruolo di sistema: %d, voglio 409", s)
	}
}

func TestModificaDiUnRuoloDiSistemaVaSubito(t *testing.T) {
	e := newEnv(t)
	id := e.roleID(t, "segreteria")
	if s := e.do(t, "PUT", "/api/admin/access/roles/"+itoa(id), "admin", map[string]any{"perms": []string{"bookings.manage"}}).status; s != 200 {
		t.Fatalf("stato %d", s)
	}
	if got := e.perms(t, 20); !slices.Equal(got, []string{"bookings.manage"}) {
		t.Errorf("la segreteria ha %v, voglio solo bookings.manage", got)
	}
}

func TestAssegnazioneEntroIlLivello(t *testing.T) {
	e := newEnv(t)
	seg, del := e.roleID(t, "segreteria"), e.roleID(t, "delegato")
	casi := []struct {
		nome, who string
		target    int
		ids       []int
		want      int
	}{
		{"delegato dà la segreteria a un docente", "delegato", 3, []int{seg}, 200},
		{"delegato dà un altro delegato", "delegato", 2, []int{del}, 403},
		{"delegato toglie un delegato a un pari", "delegato", 22, []int{}, 403},
		{"delegato cambia i propri ruoli", "delegato", 21, []int{}, 400},
		{"delegato assegna a un admin", "delegato", 1, []int{seg}, 400},
		{"segreteria assegna (niente roles.assign)", "segreteria", 2, []int{seg}, 403},
		{"ruolo inesistente", "admin", 2, []int{9999}, 400},
		{"utente inesistente", "admin", 9999, []int{seg}, 404},
		{"admin dà un delegato", "admin", 2, []int{del}, 200},
		{"admin toglie un delegato a un delegato", "admin", 22, []int{}, 200},
		{"admin assegna a un admin", "admin", 5, []int{seg}, 400},
		{"admin cambia i propri ruoli", "admin", 1, []int{seg}, 400},
	}
	for _, c := range casi {
		t.Run(c.nome, func(t *testing.T) {
			r := e.do(t, "PUT", "/api/users/"+itoa(c.target)+"/access-roles", c.who, map[string]any{"roleIds": c.ids})
			if r.status != c.want {
				t.Fatalf("stato %d, voglio %d: %s", r.status, c.want, r.body)
			}
		})
	}
	// Effetti: il docente 3 ha la segreteria, lo studente 2 ha il delegato.
	if got := e.perms(t, 3); !slices.Contains(got, "users.manage") || slices.Contains(got, "monteore.approve") {
		t.Errorf("docente 3: %v", got)
	}
	if got := e.perms(t, 2); !slices.Contains(got, "monteore.approve") {
		t.Errorf("studente 2: %v", got)
	}
	if got := e.perms(t, 22); len(got) != 0 {
		t.Errorf("delegato 22 dopo la revoca dell'admin: %v", got)
	}
}

func TestLeggeIRuoliDiUnUtente(t *testing.T) {
	e := newEnv(t)
	r := e.do(t, "GET", "/api/users/20/access-roles", "delegato", nil)
	if r.status != 200 {
		t.Fatalf("stato %d: %s", r.status, r.body)
	}
	roles := r.json(t)["roles"].([]any)
	if len(roles) != 1 || roles[0].(map[string]any)["key"] != "segreteria" {
		t.Errorf("ruoli: %v", roles)
	}
	if s := e.do(t, "GET", "/api/users/9999/access-roles", "admin", nil).status; s != 404 {
		t.Errorf("utente inesistente: %d", s)
	}
}

// TestAssegnareNonRendeAdmin: i ruoli aggiuntivi non toccano il ruolo base.
func TestAssegnareNonRendeAdmin(t *testing.T) {
	e := newEnv(t)
	e.do(t, "PUT", "/api/users/3/access-roles", "admin", map[string]any{"roleIds": []int{e.roleID(t, "delegato")}})
	var role string
	if err := e.pool.QueryRow(context.Background(), `SELECT role::text FROM users WHERE id = 3`).Scan(&role); err != nil || role != "docente" {
		t.Fatalf("ruolo base %q, err %v", role, err)
	}
}

func itoa(i int) string {
	b, _ := json.Marshal(i)
	return string(b)
}

func TestRuoliDaiGruppiSSO(t *testing.T) {
	e := newEnv(t)
	seg, del := e.roleID(t, "segreteria"), e.roleID(t, "delegato")
	for nome, c := range map[string]struct {
		who  string
		want int
	}{"anonimo": {"", 401}, "delegato": {"delegato", 403}, "segreteria": {"segreteria", 403}, "admin": {"admin", 200}} {
		if s := e.do(t, "GET", "/api/admin/access/group-roles", c.who, nil).status; s != c.want {
			t.Errorf("GET come %s: %d, voglio %d", nome, s, c.want)
		}
		if c.who != "" && c.who != "admin" {
			if s := e.do(t, "PUT", "/api/admin/access/group-roles", c.who, map[string]any{"mappings": []any{}}).status; s != 403 {
				t.Errorf("PUT come %s: %d, voglio 403", nome, s)
			}
		}
	}

	r := e.do(t, "PUT", "/api/admin/access/group-roles", "admin", map[string]any{"mappings": []map[string]any{
		{"group": "  Segreteria Amministrativa ", "roleIds": []int{seg}},
		{"group": "Direzione", "roleIds": []int{seg, del, del}},
		{"group": "direzione", "roleIds": []int{del}},
	}})
	if r.status != 200 {
		t.Fatalf("salva: %d %s", r.status, r.body)
	}
	got := map[string][]any{}
	for _, m := range r.json(t)["mappings"].([]any) {
		mm := m.(map[string]any)
		got[mm["group"].(string)] = mm["roleIds"].([]any)
	}
	if len(got) != 2 || len(got["segreteria amministrativa"]) != 1 || len(got["direzione"]) != 2 {
		t.Errorf("mappature (nomi normalizzati, ruoli senza doppioni): %v", got)
	}

	for nome, body := range map[string]any{
		"gruppo vuoto":         map[string]any{"mappings": []map[string]any{{"group": "  ", "roleIds": []int{seg}}}},
		"ruolo inesistente":    map[string]any{"mappings": []map[string]any{{"group": "x", "roleIds": []int{9999}}}},
		"id non valido":        map[string]any{"mappings": []map[string]any{{"group": "x", "roleIds": []int{-1}}}},
		"mappings assente":     map[string]any{},
		"mappatura malformata": map[string]any{"mappings": []any{"x"}},
	} {
		if s := e.do(t, "PUT", "/api/admin/access/group-roles", "admin", body).status; s != 400 {
			t.Errorf("%s: stato %d, voglio 400", nome, s)
		}
	}
	// Dopo un rifiuto le mappature restano quelle di prima (transazione).
	r = e.do(t, "GET", "/api/admin/access/group-roles", "admin", nil)
	if n := len(r.json(t)["mappings"].([]any)); n != 2 {
		t.Errorf("dopo i rifiuti: %d mappature, voglio 2", n)
	}

	// Eliminare un ruolo toglie anche le sue mappature.
	cust := e.do(t, "POST", "/api/admin/access/roles", "admin", map[string]any{"name": "Cassa"}).json(t)["role"].(map[string]any)
	id := int(cust["id"].(float64))
	e.do(t, "PUT", "/api/admin/access/group-roles", "admin", map[string]any{"mappings": []map[string]any{{"group": "cassa", "roleIds": []int{id}}}})
	e.do(t, "DELETE", "/api/admin/access/roles/"+itoa(id), "admin", nil)
	if n := len(e.do(t, "GET", "/api/admin/access/group-roles", "admin", nil).json(t)["mappings"].([]any)); n != 0 {
		t.Errorf("dopo l'eliminazione del ruolo: %d mappature, voglio 0", n)
	}
}

// TestOrigineDelleAssegnazioni: l'elenco dei ruoli di un utente dice se
// vengono dall'amministratore o dal gruppo. Salvare senza cambiare la scelta
// non riscrive l'assegnazione; toglierla e darla a mano la rende manuale.
func TestOrigineDelleAssegnazioni(t *testing.T) {
	e := newEnv(t)
	seg := e.roleID(t, "segreteria")
	if _, err := e.pool.Exec(context.Background(), `INSERT INTO access_user_roles ("userId", "roleId", source) VALUES (2, $1, 'sso')`, seg); err != nil {
		t.Fatal(err)
	}
	source := func() any {
		roles := e.do(t, "GET", "/api/users/2/access-roles", "admin", nil).json(t)["roles"].([]any)
		if len(roles) != 1 {
			t.Fatalf("ruoli: %v", roles)
		}
		return roles[0].(map[string]any)["source"]
	}
	if got := source(); got != "sso" {
		t.Fatalf("all'inizio: %v", got)
	}
	if s := e.do(t, "PUT", "/api/users/2/access-roles", "admin", map[string]any{"roleIds": []int{seg}}).status; s != 200 {
		t.Fatalf("salvataggio senza modifiche: %d", s)
	}
	if got := source(); got != "sso" {
		t.Errorf("senza modifiche resta %v", got)
	}
	e.do(t, "PUT", "/api/users/2/access-roles", "admin", map[string]any{"roleIds": []int{}})
	e.do(t, "PUT", "/api/users/2/access-roles", "admin", map[string]any{"roleIds": []int{seg}})
	if got := source(); got != "manual" {
		t.Errorf("tolto e riassegnato a mano: %v", got)
	}
}
