package oauthadminapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit/confronto"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/oauthadminapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// gruppiFinti registra le credenziali con cui è chiamato.
type gruppiFinti struct{ got []string }

func (g *gruppiFinti) List(_ context.Context, tenant, clientID, secret string) ([]oauthadminapi.Group, error) {
	g.got = []string{tenant, clientID, secret}
	return []oauthadminapi.Group{{ID: "1", DisplayName: "Zeta"}, {ID: "2", DisplayName: "Àrchi"}}, nil
}

// TestIntegrazioneOAuthAdmin verifica che quanto scrivono le rotte sia ciò
// che legge il login OAuth (query AuthFlow* di authapi): secret decifrabili
// con la stessa chiave, regole nell'ordine di priority; e che l'elenco dei
// gruppi del tenant usi le credenziali salvate.
func TestIntegrazioneOAuthAdmin(t *testing.T) {
	key := settingsKey(t)
	groups := &gruppiFinti{}
	env := confronto.NewGoEnv(t, func(mux *http.ServeMux, authn func(http.Handler) http.Handler) {
		oauthadminapi.Register(mux, oauthadminapi.Deps{Authenticate: authn, SettingsKey: key, TenantGroups: groups})
	}, confronto.SeedUsers)

	out := env.JSON(t, "PUT", "/api/admin/oauth-settings", "admin", map[string]any{
		"microsoftEnabled": true, "microsoftClientId": "cid", "microsoftClientSecret": "segreto",
		"microsoftTenant": "contoso", "groupGateEnabled": true, "groupDocenti": "Professori",
	}, 200)
	if body, _ := json.Marshal(out); strings.Contains(string(body), "segreto") {
		t.Fatalf("il secret esce in chiaro: %s", body)
	}
	q := tenantdb.New(env.Pool)
	ctx := context.Background()
	s, err := q.AuthFlowOAuthSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if plain, ok := key.Decrypt(*s.MicrosoftClientSecretEncrypted); !ok || plain != "segreto" {
		t.Errorf("secret letto dal login: %q %v", plain, ok)
	}
	if *s.MicrosoftTenant != "contoso" || !*s.GroupGateEnabled || *s.GroupDocenti != "Professori" {
		t.Errorf("impostazioni lette dal login: %+v", s)
	}

	// Regole predefinite dai nomi dei gruppi e gruppi del tenant ordinati.
	got := env.JSON(t, "GET", "/api/admin/group-role-map", "admin", nil, 200)
	if !reflect.DeepEqual(groups.got, []string{"contoso", "cid", "segreto"}) {
		t.Errorf("credenziali per i gruppi: %v", groups.got)
	}
	tg, _ := json.Marshal(got["tenantGroups"])
	// Il finto restituisce l'ordine che riceve: l'ordinamento è di HTTPTenantGroups.
	if string(tg) != `[{"displayName":"Zeta","id":"1"},{"displayName":"Àrchi","id":"2"}]` {
		t.Errorf("tenantGroups %s", tg)
	}
	rules, _ := json.Marshal(got["rules"])
	if !strings.Contains(string(rules), `{"groupDisplayName":"Professori","groupId":null,"priority":4,"role":"docente"}`) {
		t.Errorf("regole predefinite %s", rules)
	}

	env.JSON(t, "PUT", "/api/admin/group-role-map", "admin", map[string]any{"rules": []any{
		map[string]any{"groupDisplayName": "B", "role": "docente", "priority": 5},
		map[string]any{"groupDisplayName": "A", "role": "admin", "priority": 2},
	}}, 200)
	rows, err := q.AuthFlowGroupRoleMaps(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[0].GroupDisplayName != "A" || rows[0].Role != "admin" || rows[1].Priority != 5 {
		t.Errorf("regole lette dal login: %+v", rows)
	}
}

// TestHTTPTenantGroups: token client_credentials, pagine seguite solo
// sull'host di Graph, ordine alfabetico italiano.
func TestHTTPTenantGroups(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/contoso/oauth2/v2.0/token":
			_ = r.ParseForm()
			if r.PostForm.Get("grant_type") != "client_credentials" || r.PostForm.Get("client_secret") != "s" {
				http.Error(w, "no", http.StatusUnauthorized)
				return
			}
			_, _ = w.Write([]byte(`{"access_token":"tok"}`))
		case r.Header.Get("Authorization") != "Bearer tok":
			http.Error(w, "no", http.StatusUnauthorized)
		case r.URL.Path == "/v1.0/groups" && r.URL.Query().Get("page") == "":
			_, _ = w.Write([]byte(`{"value":[{"id":"1","displayName":"zeta"},{"id":"2","displayName":"Èlite"},{"id":"","displayName":"x"}],"@odata.nextLink":"` + srv.URL + `/v1.0/groups?page=2"}`))
		default:
			_, _ = w.Write([]byte(`{"value":[{"id":"3","displayName":"Alfa"},{"id":"4","displayName":null}]}`))
		}
	}))
	defer srv.Close()
	g := oauthadminapi.HTTPTenantGroups{LoginURL: srv.URL, GraphURL: srv.URL}
	list, err := g.List(context.Background(), "contoso", "c", "s")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, x := range list {
		names = append(names, x.DisplayName)
	}
	if !reflect.DeepEqual(names, []string{"Alfa", "Èlite", "zeta"}) {
		t.Errorf("gruppi %v", names)
	}
	if _, err := g.List(context.Background(), "contoso", "c", "sbagliato"); err == nil {
		t.Error("token rifiutato: atteso errore")
	}
	other := oauthadminapi.HTTPTenantGroups{LoginURL: srv.URL, GraphURL: "http://127.0.0.1:1"}
	if _, err := other.List(context.Background(), "contoso", "c", "s"); err == nil {
		t.Error("Graph irraggiungibile: atteso errore")
	}
}
