package oauth

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"reflect"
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
