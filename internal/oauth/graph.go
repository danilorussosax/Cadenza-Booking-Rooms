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
)

// DefaultGraphURL è la radice di Microsoft Graph.
const DefaultGraphURL = "https://graph.microsoft.com"

// GraphUser è il profilo di GET /v1.0/me, i campi che legge passport-microsoft.
type GraphUser struct {
	ID                string `json:"id"`
	Mail              string `json:"mail"`
	UserPrincipalName string `json:"userPrincipalName"`
	GivenName         string `json:"givenName"`
	Surname           string `json:"surname"`
}

// Graph legge da Microsoft Graph, con il token delegato dell'utente, il suo
// profilo e i suoi gruppi. I test usano un'implementazione finta.
type Graph interface {
	Me(ctx context.Context, accessToken string) (GraphUser, error)
	// GroupNames restituisce i displayName dei gruppi di cui l'utente è
	// membro (getUserGroupNames della 1.x: trim + minuscole, solo
	// #microsoft.graph.group). Un errore vale "gruppi sconosciuti".
	GroupNames(ctx context.Context, accessToken string) ([]string, error)
}

// HTTPGraph è Graph sulle API REST. Il valore zero usa DefaultGraphURL e
// http.DefaultClient.
type HTTPGraph struct {
	BaseURL string
	Client  *http.Client
}

func (g HTTPGraph) base() string {
	if g.BaseURL == "" {
		return DefaultGraphURL
	}
	return strings.TrimSuffix(g.BaseURL, "/")
}

func (g HTTPGraph) client() *http.Client {
	if g.Client == nil {
		return http.DefaultClient
	}
	return g.Client
}

// maxGraphBody limita le risposte lette da Graph.
const maxGraphBody = 8 << 20

func (g HTTPGraph) get(ctx context.Context, rawURL, token string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	res, err := g.client().Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, maxGraphBody))
	if err != nil {
		return err
	}
	if res.StatusCode < 200 || res.StatusCode > 299 {
		return fmt.Errorf("oauth: Graph %s: stato %d", req.URL.Path, res.StatusCode)
	}
	return json.Unmarshal(body, out)
}

// Me implementa Graph.
func (g HTTPGraph) Me(ctx context.Context, token string) (GraphUser, error) {
	var raw struct {
		ID                json.RawMessage `json:"id"`
		Mail              json.RawMessage `json:"mail"`
		UserPrincipalName json.RawMessage `json:"userPrincipalName"`
		GivenName         json.RawMessage `json:"givenName"`
		Surname           json.RawMessage `json:"surname"`
	}
	if err := g.get(ctx, g.base()+"/v1.0/me/", token, &raw); err != nil {
		return GraphUser{}, err
	}
	str := func(b json.RawMessage) string {
		var s string
		_ = json.Unmarshal(b, &s)
		return s
	}
	return GraphUser{ID: str(raw.ID), Mail: str(raw.Mail), UserPrincipalName: str(raw.UserPrincipalName),
		GivenName: str(raw.GivenName), Surname: str(raw.Surname)}, nil
}

// maxGraphPages è il limite di pagine di getUserGroupNames.
const maxGraphPages = 20

// GroupNames implementa Graph. A differenza della 1.x, @odata.nextLink è
// seguito solo se resta sull'host di Graph: il token non va mai altrove.
func (g HTTPGraph) GroupNames(ctx context.Context, token string) ([]string, error) {
	if token == "" {
		return nil, errors.New("oauth: token di accesso mancante")
	}
	base, err := url.Parse(g.base())
	if err != nil {
		return nil, err
	}
	next := g.base() + "/v1.0/me/memberOf?$select=id,displayName&$top=999"
	names := []string{}
	for page := 0; next != "" && page < maxGraphPages; page++ {
		var data struct {
			Value []struct {
				Type        string `json:"@odata.type"`
				DisplayName any    `json:"displayName"`
			} `json:"value"`
			NextLink string `json:"@odata.nextLink"`
		}
		if err := g.get(ctx, next, token, &data); err != nil {
			return nil, err
		}
		for _, v := range data.Value {
			name, ok := v.DisplayName.(string)
			if v.Type == "#microsoft.graph.group" && ok && name != "" {
				names = append(names, strings.ToLower(jsTrim(name)))
			}
		}
		next = data.NextLink
		if next != "" {
			u, err := url.Parse(next)
			if err != nil || u.Scheme != base.Scheme || u.Host != base.Host {
				return nil, fmt.Errorf("oauth: nextLink di Graph fuori da %s", base.Host)
			}
		}
	}
	return names, nil
}
