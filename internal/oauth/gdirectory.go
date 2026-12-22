package oauth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/jwt"
)

// DefaultDirectoryURL è la radice delle Admin SDK Directory API.
const DefaultDirectoryURL = "https://admin.googleapis.com"

// DirectoryScope è il permesso per leggere i gruppi di un utente.
const DirectoryScope = "https://www.googleapis.com/auth/admin.directory.group.readonly"

// DirectoryUserScope è il permesso per leggere l'unità organizzativa di un
// utente. Si chiede con un token a parte, solo se ci sono regole sulle UO:
// chi usa soltanto i gruppi non deve concedere niente di più.
const DirectoryUserScope = "https://www.googleapis.com/auth/admin.directory.user.readonly"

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

// GoogleGroups legge gruppi e unità organizzativa di un utente Google
// Workspace con le Admin SDK Directory API. I test usano un'implementazione
// finta.
type GoogleGroups interface {
	// GroupNames restituisce nome ed email (trim + minuscole) dei gruppi di
	// cui email è membro. Un errore vale "gruppi sconosciuti".
	GroupNames(ctx context.Context, keyJSON, adminEmail, email string) ([]string, error)
	// OrgUnitPath restituisce il percorso dell'unità organizzativa
	// dell'utente (es. "/Docenti/Fiati"). Un errore vale "UO sconosciuta".
	OrgUnitPath(ctx context.Context, keyJSON, adminEmail, email string) (string, error)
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
	hc, tok, err := g.token(ctx, keyJSON, adminEmail, DirectoryScope)
	if err != nil {
		return nil, err
	}
	base := g.base()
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

// OrgUnitPath implementa GoogleGroups: users/<email> con il solo campo
// orgUnitPath, con un token che ha il permesso di lettura degli utenti.
func (g HTTPGoogleGroups) OrgUnitPath(ctx context.Context, keyJSON, adminEmail, email string) (string, error) {
	hc, tok, err := g.token(ctx, keyJSON, adminEmail, DirectoryUserScope)
	if err != nil {
		return "", err
	}
	q := url.Values{"projection": {"basic"}, "fields": {"orgUnitPath"}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		g.base()+"/admin/directory/v1/users/"+url.PathEscape(email)+"?"+q.Encode(), nil)
	if err != nil {
		return "", err
	}
	tok.SetAuthHeader(req)
	req.Header.Set("Accept", "application/json")
	res, err := hc.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, maxGraphBody))
	if err != nil {
		return "", err
	}
	if res.StatusCode < 200 || res.StatusCode > 299 {
		return "", fmt.Errorf("oauth: Directory API (utente): stato %d", res.StatusCode)
	}
	var data struct {
		OrgUnitPath string `json:"orgUnitPath"`
	}
	if err := json.Unmarshal(body, &data); err != nil {
		return "", err
	}
	if !strings.HasPrefix(jsTrim(data.OrgUnitPath), "/") {
		return "", errors.New("oauth: Directory API: unità organizzativa assente")
	}
	return jsTrim(data.OrgUnitPath), nil
}

// token è il token dell'account di servizio per un permesso, con
// l'amministratore come subject se c'è la delega di dominio. Il token resta
// sull'host configurato.
func (g HTTPGoogleGroups) token(ctx context.Context, keyJSON, adminEmail, scope string) (*http.Client, *oauth2.Token, error) {
	key, err := ParseServiceAccountKey(keyJSON)
	if err != nil {
		return nil, nil, err
	}
	hc := g.Client
	if hc == nil {
		hc = http.DefaultClient
	}
	ctx = context.WithValue(ctx, oauth2.HTTPClient, hc)
	cfg := &jwt.Config{
		Email: key.ClientEmail, PrivateKey: []byte(key.PrivateKey),
		Scopes: []string{scope}, TokenURL: key.TokenURI,
		Subject: strings.TrimSpace(adminEmail),
	}
	tok, err := cfg.TokenSource(ctx).Token()
	if err != nil {
		return nil, nil, fmt.Errorf("oauth: token dell'account di servizio: %w", err)
	}
	return hc, tok, nil
}

func (g HTTPGoogleGroups) base() string {
	if g.BaseURL == "" {
		return DefaultDirectoryURL
	}
	return strings.TrimSuffix(g.BaseURL, "/")
}

// IsOrgUnitRule dice se il nome di una regola è un'unità organizzativa
// Google ("/Docenti"): i nomi e le email dei gruppi non iniziano mai con "/".
func IsOrgUnitRule(name string) bool { return strings.HasPrefix(jsTrim(name), "/") }

// OrgUnitEntries trasforma il percorso dell'UO dell'utente nelle voci che si
// confrontano con le regole, insieme ai nomi dei gruppi: l'UO e tutte quelle
// che la contengono, in minuscolo, fino alla radice. Chi sta in
// "/Docenti/Fiati" eredita così le regole di "/docenti/fiati", "/docenti" e
// "/". Un percorso che non inizia con "/" non dà nessuna voce.
func OrgUnitEntries(path string) []string {
	p := strings.ToLower(jsTrim(path))
	if !strings.HasPrefix(p, "/") {
		return nil
	}
	p = strings.TrimRight(p, "/")
	var out []string
	for p != "" {
		out = append(out, p)
		i := strings.LastIndex(p, "/")
		p = p[:i]
	}
	return append(out, "/")
}

// DirectoryEntries legge da Google le voci con cui si risolve il ruolo
// all'accesso: i gruppi (se needGroups) e le UO (se needOrgUnit). Basta che
// una lettura richiesta fallisca perché il risultato sia "sconosciuto"
// (nil, err): con metà dei dati si toglierebbero ruoli che l'altra metà
// conferma. Senza nessuna regola sulle UO legge solo i gruppi, come prima.
func DirectoryEntries(ctx context.Context, gg GoogleGroups, keyJSON, adminEmail, email string, needGroups, needOrgUnit bool) ([]string, error) {
	if !needOrgUnit {
		needGroups = true
	}
	entries := []string{}
	if needGroups {
		g, err := gg.GroupNames(ctx, keyJSON, adminEmail, email)
		if err != nil {
			return nil, fmt.Errorf("gruppi: %w", err)
		}
		entries = append(entries, g...)
	}
	if needOrgUnit {
		path, err := gg.OrgUnitPath(ctx, keyJSON, adminEmail, email)
		if err != nil {
			return nil, fmt.Errorf("unità organizzativa: %w", err)
		}
		for _, e := range OrgUnitEntries(path) {
			if !slices.Contains(entries, e) {
				entries = append(entries, e)
			}
		}
	}
	return entries, nil
}
