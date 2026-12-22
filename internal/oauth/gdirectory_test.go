package oauth

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func fakeKey(t *testing.T, tokenURI string) string {
	t.Helper()
	pk, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	der, _ := x509.MarshalPKCS8PrivateKey(pk)
	pemKey := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})
	b, _ := json.Marshal(ServiceAccountKey{Type: "service_account", ClientEmail: "sa@x.iam.gserviceaccount.com",
		PrivateKey: string(pemKey), TokenURI: tokenURI})
	return string(b)
}

func TestParseServiceAccountKey(t *testing.T) {
	if _, err := ParseServiceAccountKey("no"); err == nil {
		t.Error("JSON non valido accettato")
	}
	if _, err := ParseServiceAccountKey(`{"type":"authorized_user"}`); err == nil {
		t.Error("chiave non di servizio accettata")
	}
}

func TestGoogleGroupsPaginaEUnisceNomeEdEmail(t *testing.T) {
	var subject string
	var seen []string
	mux := http.NewServeMux()
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		subject = r.PostForm.Get("assertion")
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "tok", "token_type": "Bearer", "expires_in": 3600})
	})
	mux.HandleFunc("/admin/directory/v1/groups", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			http.Error(w, "no", 401)
			return
		}
		q := r.URL.Query()
		seen = append(seen, q.Get("userKey")+"|"+q.Get("pageToken"))
		if q.Get("pageToken") == "" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"groups":        []map[string]string{{"name": " Docenti ", "email": "docenti@x.it"}},
				"nextPageToken": "p2"})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"groups": []map[string]string{{"name": "DOCENTI", "email": "dir@x.it"}}})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	g := HTTPGoogleGroups{BaseURL: srv.URL}
	got, err := g.GroupNames(context.Background(), fakeKey(t, srv.URL+"/token"), "admin@x.it", "u@x.it")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"docenti", "docenti@x.it", "dir@x.it"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("gruppi = %v, voglio %v", got, want)
	}
	if !reflect.DeepEqual(seen, []string{"u@x.it|", "u@x.it|p2"}) {
		t.Errorf("richieste = %v", seen)
	}
	if subject == "" {
		t.Error("nessuna asserzione JWT inviata")
	}
}

func TestGoogleGroupsErroreDelProvider(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "tok", "token_type": "Bearer", "expires_in": 3600})
	})
	mux.HandleFunc("/admin/directory/v1/groups", func(w http.ResponseWriter, r *http.Request) { http.Error(w, "x", 403) })
	srv := httptest.NewServer(mux)
	defer srv.Close()
	if _, err := (HTTPGoogleGroups{BaseURL: srv.URL}).GroupNames(context.Background(), fakeKey(t, srv.URL+"/token"), "", "u@x.it"); err == nil {
		t.Error("un 403 deve dare errore (gruppi sconosciuti)")
	}
}

func TestOrgUnitPathChiedeIlSoloCampoConIlPermessoUtenti(t *testing.T) {
	var scope, path, fields string
	mux := http.NewServeMux()
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		scope = jwtClaim(t, r.PostForm.Get("assertion"), "scope")
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "tok", "token_type": "Bearer", "expires_in": 3600})
	})
	mux.HandleFunc("/admin/directory/v1/users/", func(w http.ResponseWriter, r *http.Request) {
		path, fields = r.URL.EscapedPath(), r.URL.Query().Get("fields")
		_ = json.NewEncoder(w).Encode(map[string]any{"orgUnitPath": "/Docenti/Fiati"})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	got, err := (HTTPGoogleGroups{BaseURL: srv.URL}).OrgUnitPath(context.Background(), fakeKey(t, srv.URL+"/token"), "", "u@x.it")
	if err != nil {
		t.Fatal(err)
	}
	if got != "/Docenti/Fiati" {
		t.Errorf("UO = %q", got)
	}
	if scope != DirectoryUserScope {
		t.Errorf("scope = %q", scope)
	}
	if path != "/admin/directory/v1/users/u@x.it" || fields != "orgUnitPath" {
		t.Errorf("richiesta = %s fields=%s", path, fields)
	}
}

func TestOrgUnitPathErrori(t *testing.T) {
	for name, h := range map[string]http.HandlerFunc{
		"403":      func(w http.ResponseWriter, r *http.Request) { http.Error(w, "x", 403) },
		"senza UO": func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(`{}`)) },
		"non JSON": func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(`<html>`)) },
	} {
		mux := http.NewServeMux()
		mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
			_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "tok", "token_type": "Bearer", "expires_in": 3600})
		})
		mux.HandleFunc("/admin/directory/v1/users/", h)
		srv := httptest.NewServer(mux)
		if _, err := (HTTPGoogleGroups{BaseURL: srv.URL}).OrgUnitPath(context.Background(), fakeKey(t, srv.URL+"/token"), "", "u@x.it"); err == nil {
			t.Errorf("%s: nessun errore", name)
		}
		srv.Close()
	}
}

func TestOrgUnitEntriesEreditaLeUOSuperiori(t *testing.T) {
	cases := map[string][]string{
		"/Docenti/Fiati": {"/docenti/fiati", "/docenti", "/"},
		" /Studenti/ ":   {"/studenti", "/"},
		"/":              {"/"},
		"Docenti":        nil,
		"":               nil,
	}
	for in, want := range cases {
		if got := OrgUnitEntries(in); !reflect.DeepEqual(got, want) {
			t.Errorf("OrgUnitEntries(%q) = %v, voglio %v", in, got, want)
		}
	}
}

func TestResolveRoleConUO(t *testing.T) {
	rules := []Rule{{Group: "/", Role: RoleStudente}, {Group: "/Docenti/", Role: RoleDocente}, {Group: "Direzione", Role: RoleAdmin}}
	if got := ResolveRole(OrgUnitEntries("/Docenti/Fiati"), rules); got != RoleDocente {
		t.Errorf("docente in sotto-UO → %q", got)
	}
	if got := ResolveRole(OrgUnitEntries("/Studenti"), rules); got != RoleStudente {
		t.Errorf("UO senza regola propria eredita la radice → %q", got)
	}
	if got := ResolveRole(append([]string{"direzione"}, OrgUnitEntries("/Docenti")...), rules); got != RoleAdmin {
		t.Errorf("gruppo più alto dell'UO → %q", got)
	}
	if !IsOrgUnitRule(" /Docenti") || IsOrgUnitRule("docenti@x.it") {
		t.Error("IsOrgUnitRule")
	}
}

// fakeDirectory è GoogleGroups in memoria.
type fakeDirectory struct {
	groups       []string
	groupsErr    error
	ou           string
	ouErr        error
	groupsCalled bool
	ouCalled     bool
}

func (f *fakeDirectory) GroupNames(context.Context, string, string, string) ([]string, error) {
	f.groupsCalled = true
	return f.groups, f.groupsErr
}

func (f *fakeDirectory) OrgUnitPath(context.Context, string, string, string) (string, error) {
	f.ouCalled = true
	return f.ou, f.ouErr
}

func TestDirectoryEntries(t *testing.T) {
	ctx := context.Background()
	boom := errors.New("403")

	// Nessuna regola sulle UO: solo i gruppi, come prima, anche con needGroups=false.
	f := &fakeDirectory{groups: []string{"docenti"}, ou: "/Docenti"}
	got, err := DirectoryEntries(ctx, f, "k", "", "u@x.it", false, false)
	if err != nil || !reflect.DeepEqual(got, []string{"docenti"}) || f.ouCalled {
		t.Errorf("solo gruppi: %v %v ouCalled=%v", got, err, f.ouCalled)
	}

	// Solo regole sulle UO: non servono i gruppi (né il loro permesso).
	f = &fakeDirectory{groupsErr: boom, ou: "/Docenti/Fiati"}
	got, err = DirectoryEntries(ctx, f, "k", "", "u@x.it", false, true)
	if err != nil || !reflect.DeepEqual(got, []string{"/docenti/fiati", "/docenti", "/"}) || f.groupsCalled {
		t.Errorf("solo UO: %v %v groupsCalled=%v", got, err, f.groupsCalled)
	}

	// Entrambi.
	f = &fakeDirectory{groups: []string{"direzione"}, ou: "/Docenti"}
	got, err = DirectoryEntries(ctx, f, "k", "", "u@x.it", true, true)
	if err != nil || !reflect.DeepEqual(got, []string{"direzione", "/docenti", "/"}) {
		t.Errorf("entrambi: %v %v", got, err)
	}

	// Una lettura che serve fallisce: risultato sconosciuto, nessun ruolo toccato.
	for _, f := range []*fakeDirectory{
		{groups: []string{"direzione"}, ouErr: boom},
		{groupsErr: boom, ou: "/Docenti"},
	} {
		if got, err := DirectoryEntries(ctx, f, "k", "", "u@x.it", true, true); err == nil || got != nil {
			t.Errorf("lettura parziale: %v %v", got, err)
		}
	}
}

// jwtClaim legge un claim dal payload di un JWT (senza verificarlo).
func jwtClaim(t *testing.T, token, name string) string {
	t.Helper()
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		t.Fatalf("asserzione non JWT: %q", token)
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	_ = json.Unmarshal(raw, &m)
	s, _ := m[name].(string)
	return s
}
