package oauth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/jwt"
)

// DefaultDirectoryURL è la radice delle Admin SDK Directory API.
const DefaultDirectoryURL = "https://admin.googleapis.com"

// DirectoryScope è l'unico permesso richiesto all'account di servizio.
const DirectoryScope = "https://www.googleapis.com/auth/admin.directory.group.readonly"

// ServiceAccountKey è la parte della chiave JSON di Google Cloud che serve.
type ServiceAccountKey struct {
	Type        string `json:"type"`
	ClientEmail string `json:"client_email"`
	PrivateKey  string `json:"private_key"`
	TokenURI    string `json:"token_uri"`
}

// ParseServiceAccountKey legge e valida la chiave JSON incollata
// dall'amministratore.
func ParseServiceAccountKey(raw string) (ServiceAccountKey, error) {
	var k ServiceAccountKey
	if err := json.Unmarshal([]byte(raw), &k); err != nil {
		return k, errors.New("la chiave non è un JSON valido")
	}
	if k.Type != "service_account" || k.ClientEmail == "" || k.PrivateKey == "" {
		return k, errors.New("non è la chiave di un account di servizio Google")
	}
	if k.TokenURI == "" {
		k.TokenURI = "https://oauth2.googleapis.com/token"
	}
	return k, nil
}

// GoogleGroups legge i gruppi di un utente Google Workspace con le Admin
// SDK Directory API. I test usano un'implementazione finta.
type GoogleGroups interface {
	// GroupNames restituisce nome ed email (trim + minuscole) dei gruppi di
	// cui email è membro. Un errore vale "gruppi sconosciuti".
	GroupNames(ctx context.Context, keyJSON, adminEmail, email string) ([]string, error)
}

// HTTPGoogleGroups è GoogleGroups sulle API REST. Il valore zero usa
// DefaultDirectoryURL e http.DefaultClient.
type HTTPGoogleGroups struct {
	BaseURL string
	Client  *http.Client
}

// GroupNames implementa GoogleGroups: il token dell'account di servizio (con
// l'amministratore come subject se c'è la delega di dominio) e l'elenco
// paginato di groups?userKey=<email>. Il token resta sull'host configurato.
func (g HTTPGoogleGroups) GroupNames(ctx context.Context, keyJSON, adminEmail, email string) ([]string, error) {
	key, err := ParseServiceAccountKey(keyJSON)
	if err != nil {
		return nil, err
	}
	hc := g.Client
	if hc == nil {
		hc = http.DefaultClient
	}
	ctx = context.WithValue(ctx, oauth2.HTTPClient, hc)
	cfg := &jwt.Config{
		Email: key.ClientEmail, PrivateKey: []byte(key.PrivateKey),
		Scopes: []string{DirectoryScope}, TokenURL: key.TokenURI,
		Subject: strings.TrimSpace(adminEmail),
	}
	tok, err := cfg.TokenSource(ctx).Token()
	if err != nil {
		return nil, fmt.Errorf("oauth: token dell'account di servizio: %w", err)
	}
	base := g.BaseURL
	if base == "" {
		base = DefaultDirectoryURL
	}
	base = strings.TrimSuffix(base, "/")
	names := []string{}
	seen := map[string]bool{}
	add := func(s string) {
		s = strings.ToLower(jsTrim(s))
		if s != "" && !seen[s] {
			seen[s] = true
			names = append(names, s)
		}
	}
	pageToken := ""
	for page := 0; page < maxGraphPages; page++ {
		q := url.Values{"userKey": {email}, "maxResults": {"200"}}
		if pageToken != "" {
			q.Set("pageToken", pageToken)
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/admin/directory/v1/groups?"+q.Encode(), nil)
		if err != nil {
			return nil, err
		}
		tok.SetAuthHeader(req)
		req.Header.Set("Accept", "application/json")
		res, err := hc.Do(req)
		if err != nil {
			return nil, err
		}
		body, err := io.ReadAll(io.LimitReader(res.Body, maxGraphBody))
		res.Body.Close()
		if err != nil {
			return nil, err
		}
		if res.StatusCode < 200 || res.StatusCode > 299 {
			return nil, fmt.Errorf("oauth: Directory API: stato %d", res.StatusCode)
		}
		var data struct {
			Groups []struct {
				Name  string `json:"name"`
				Email string `json:"email"`
			} `json:"groups"`
			NextPageToken string `json:"nextPageToken"`
		}
		if err := json.Unmarshal(body, &data); err != nil {
			return nil, err
		}
		for _, gr := range data.Groups {
			add(gr.Name)
			add(gr.Email)
		}
		if pageToken = data.NextPageToken; pageToken == "" {
			return names, nil
		}
	}
	return nil, errors.New("oauth: troppi gruppi Google")
}
