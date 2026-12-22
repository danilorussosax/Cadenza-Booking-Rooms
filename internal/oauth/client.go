package oauth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
)

// Provider supportati e relativi URL predefiniti.
const (
	Google    = "google"
	Microsoft = "microsoft"

	DefaultGoogleIssuer       = "https://accounts.google.com"
	DefaultMicrosoftAuthority = "https://login.microsoftonline.com"
)

// App sono le credenziali OAuth dell'istituto per un provider, come le
// risolve initOAuthStrategies della 1.x (oauth_settings o variabili
// d'ambiente).
type App struct {
	Provider     string
	ClientID     string
	ClientSecret string
	// RedirectURL è il callback assoluto registrato presso il provider.
	RedirectURL string
	// Tenant è il tenant Microsoft (common, organizations, consumers, un
	// GUID o un dominio); ignorato per Google.
	Tenant string
	// GroupScope aggiunge GroupMember.Read.All (gate gruppi M365 attivo).
	GroupScope bool
}

// Profile è l'utente restituito dal provider, con i campi che usa il
// find-or-create della 1.x.
type Profile struct {
	// ID è l'identificativo stabile: il "sub" di Google (profile.id di
	// passport-google-oauth20), l'id di Graph per Microsoft (profile.id di
	// passport-microsoft, l'object id dell'utente).
	ID    string
	Email string
	// EmailVerified è email_verified dell'id_token Google (nil se il claim
	// manca); sempre nil per Microsoft. Solo un false dichiarato rende
	// l'email inaffidabile (profile.emails[0].verified !== false della 1.x).
	EmailVerified *bool
	GivenName     string
	FamilyName    string
	// AccessToken serve alle chiamate a Graph (gruppi).
	AccessToken string
}

// Options configura il Client. I valori zero sono quelli di produzione.
type Options struct {
	GoogleIssuer       string
	MicrosoftAuthority string
	// HTTPClient per discovery, scambio del codice e chiavi; nil →
	// http.DefaultClient con timeout di 15 s.
	HTTPClient *http.Client
	// Graph legge profilo e gruppi Microsoft; nil → HTTPGraph.
	Graph Graph
	// GoogleGroups legge i gruppi Google Workspace; nil → HTTPGoogleGroups.
	GoogleGroups GoogleGroups
	// Now è l'orologio della verifica dell'id_token; nil → time.Now.
	Now func() time.Time
}

// Client esegue il protocollo con i provider. Condivide fra gli istituti i
// documenti di discovery e le chiavi pubbliche (cache per URL); le
// credenziali arrivano a ogni chiamata (App), perché sono di ciascun istituto.
type Client struct {
	googleIssuer string
	msAuthority  string
	http         *http.Client
	graph        Graph
	gGroups      GoogleGroups
	now          func() time.Time

	mu        sync.Mutex
	providers map[string]*cachedProvider
}

type cachedProvider struct {
	p       *oidc.Provider
	issuer  string // per Microsoft può contenere {tenantid}
	fetched time.Time
}

// discoveryTTL è la durata della cache dei documenti di discovery.
const discoveryTTL = time.Hour

// NewClient crea il client.
func NewClient(o Options) *Client {
	c := &Client{
		googleIssuer: strings.TrimSuffix(o.GoogleIssuer, "/"),
		msAuthority:  strings.TrimSuffix(o.MicrosoftAuthority, "/"),
		http:         o.HTTPClient,
		graph:        o.Graph,
		gGroups:      o.GoogleGroups,
		now:          o.Now,
		providers:    map[string]*cachedProvider{},
	}
	if c.googleIssuer == "" {
		c.googleIssuer = DefaultGoogleIssuer
	}
	if c.msAuthority == "" {
		c.msAuthority = DefaultMicrosoftAuthority
	}
	if c.http == nil {
		c.http = &http.Client{Timeout: 15 * time.Second}
	}
	if c.graph == nil {
		c.graph = HTTPGraph{Client: c.http}
	}
	if c.gGroups == nil {
		c.gGroups = HTTPGoogleGroups{Client: c.http}
	}
	if c.now == nil {
		c.now = time.Now
	}
	return c
}

// Graph restituisce il lettore di Microsoft Graph.
func (c *Client) Graph() Graph { return c.graph }

// GoogleGroups restituisce il lettore dei gruppi Google Workspace.
func (c *Client) GoogleGroups() GoogleGroups { return c.gGroups }

func (c *Client) ctx(ctx context.Context) context.Context {
	ctx = context.WithValue(ctx, oauth2.HTTPClient, c.http)
	return oidc.ClientContext(ctx, c.http)
}

// tenantRE: un tenant Microsoft è un GUID, un dominio o un alias.
var tenantRE = regexp.MustCompile(`^[A-Za-z0-9.-]{1,253}$`)

func (c *Client) discoveryURL(app App) (string, error) {
	switch app.Provider {
	case Google:
		return c.googleIssuer, nil
	case Microsoft:
		t := app.Tenant
		if t == "" {
			t = "common"
		}
		if !tenantRE.MatchString(t) {
			return "", fmt.Errorf("oauth: tenant Microsoft %q non valido", t)
		}
		return c.msAuthority + "/" + t + "/v2.0", nil
	}
	return "", fmt.Errorf("oauth: provider %q sconosciuto", app.Provider)
}

// provider restituisce il provider OIDC (discovery in cache). Google è
// verificato con l'issuer esatto; per Microsoft il documento di discovery
// di common/organizations/consumers ha un issuer con il segnaposto
// {tenantid}, che si controlla poi sull'id_token (checkMicrosoftIssuer).
func (c *Client) provider(ctx context.Context, app App) (*cachedProvider, error) {
	u, err := c.discoveryURL(app)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	cp, ok := c.providers[u]
	c.mu.Unlock()
	if ok && c.now().Sub(cp.fetched) < discoveryTTL {
		return cp, nil
	}
	var p *oidc.Provider
	var issuer string
	if app.Provider == Google {
		// Il contesto resta nel key set remoto: niente cancellazione della richiesta.
		p, err = oidc.NewProvider(c.ctx(context.WithoutCancel(ctx)), u)
		issuer = u
	} else {
		var cfg oidc.ProviderConfig
		cfg, issuer, err = c.discover(ctx, u)
		if err == nil {
			p = cfg.NewProvider(c.ctx(context.WithoutCancel(ctx)))
		}
	}
	if err != nil {
		return nil, err
	}
	cp = &cachedProvider{p: p, issuer: issuer, fetched: c.now()}
	c.mu.Lock()
	c.providers[u] = cp
	c.mu.Unlock()
	return cp, nil
}

// discover legge il documento di discovery senza confrontare l'issuer.
func (c *Client) discover(ctx context.Context, base string) (oidc.ProviderConfig, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/.well-known/openid-configuration", nil)
	if err != nil {
		return oidc.ProviderConfig{}, "", err
	}
	res, err := c.http.Do(req)
	if err != nil {
		return oidc.ProviderConfig{}, "", err
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return oidc.ProviderConfig{}, "", err
	}
	if res.StatusCode != http.StatusOK {
		return oidc.ProviderConfig{}, "", fmt.Errorf("oauth: discovery %s: stato %d", base, res.StatusCode)
	}
	var doc struct {
		Issuer   string   `json:"issuer"`
		AuthURL  string   `json:"authorization_endpoint"`
		TokenURL string   `json:"token_endpoint"`
		JWKSURL  string   `json:"jwks_uri"`
		UserInfo string   `json:"userinfo_endpoint"`
		Algs     []string `json:"id_token_signing_alg_values_supported"`
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		return oidc.ProviderConfig{}, "", fmt.Errorf("oauth: discovery %s: %w", base, err)
	}
	if doc.Issuer == "" || doc.AuthURL == "" || doc.TokenURL == "" || doc.JWKSURL == "" {
		return oidc.ProviderConfig{}, "", fmt.Errorf("oauth: discovery %s incompleta", base)
	}
	return oidc.ProviderConfig{
		IssuerURL: doc.Issuer, AuthURL: doc.AuthURL, TokenURL: doc.TokenURL,
		JWKSURL: doc.JWKSURL, UserInfoURL: doc.UserInfo, Algorithms: doc.Algs,
	}, doc.Issuer, nil
}

func (c *Client) config(cp *cachedProvider, app App) *oauth2.Config {
	scopes := []string{oidc.ScopeOpenID, "profile", "email"}
	if app.Provider == Microsoft {
		scopes = append(scopes, "User.Read")
		if app.GroupScope {
			scopes = append(scopes, "GroupMember.Read.All")
		}
	}
	return &oauth2.Config{
		ClientID:     app.ClientID,
		ClientSecret: app.ClientSecret,
		Endpoint:     cp.p.Endpoint(),
		RedirectURL:  app.RedirectURL,
		Scopes:       scopes,
	}
}

// AuthURL restituisce l'URL di autorizzazione del provider per il flusso:
// state, nonce e challenge PKCE S256. Con loginHint il provider usa
// quell'account senza farlo scegliere, se ha già una sessione aperta.
func (c *Client) AuthURL(ctx context.Context, app App, f Flow, loginHint string) (string, error) {
	cp, err := c.provider(ctx, app)
	if err != nil {
		return "", err
	}
	opts := []oauth2.AuthCodeOption{oidc.Nonce(f.Nonce), oauth2.S256ChallengeOption(f.Verifier)}
	if loginHint != "" {
		opts = append(opts, oauth2.SetAuthURLParam("login_hint", loginHint))
	}
	return c.config(cp, app).AuthCodeURL(f.State, opts...), nil
}

// ErrIDToken: id_token assente, non valido o di un altro login.
var ErrIDToken = errors.New("oauth: id_token non valido")

// Exchange scambia il codice (con il verifier PKCE), verifica l'id_token
// (firma, audience, scadenza, issuer, nonce) e restituisce il profilo:
// dai claim per Google, da Graph /me per Microsoft (la stessa fonte di
// passport-microsoft, quindi lo stesso microsoftId della 1.x).
func (c *Client) Exchange(ctx context.Context, app App, code string, f Flow) (Profile, error) {
	cp, err := c.provider(ctx, app)
	if err != nil {
		return Profile{}, err
	}
	tok, err := c.config(cp, app).Exchange(c.ctx(ctx), code, oauth2.VerifierOption(f.Verifier))
	if err != nil {
		return Profile{}, fmt.Errorf("oauth: scambio del codice: %w", err)
	}
	rawID, _ := tok.Extra("id_token").(string)
	if rawID == "" {
		return Profile{}, ErrIDToken
	}
	verifier := cp.p.Verifier(&oidc.Config{
		ClientID:        app.ClientID,
		SkipIssuerCheck: app.Provider == Microsoft,
		Now:             c.now,
	})
	idt, err := verifier.Verify(c.ctx(ctx), rawID)
	if err != nil {
		return Profile{}, fmt.Errorf("%w: %w", ErrIDToken, err)
	}
	if idt.Nonce != f.Nonce {
		return Profile{}, fmt.Errorf("%w: nonce diverso", ErrIDToken)
	}
	var claims struct {
		Sub   string `json:"sub"`
		Email string `json:"email"`
		// email_verified: booleano, ma Google in passato l'ha mandato
		// anche come stringa.
		EmailVerified any    `json:"email_verified"`
		GivenName     string `json:"given_name"`
		FamilyName    string `json:"family_name"`
		TenantID      string `json:"tid"`
	}
	if err := idt.Claims(&claims); err != nil {
		return Profile{}, fmt.Errorf("%w: %w", ErrIDToken, err)
	}
	if app.Provider == Google {
		return Profile{ID: claims.Sub, Email: claims.Email, EmailVerified: claimBool(claims.EmailVerified),
			GivenName: claims.GivenName, FamilyName: claims.FamilyName, AccessToken: tok.AccessToken}, nil
	}
	if err := checkMicrosoftIssuer(cp.issuer, idt.Issuer, claims.TenantID, app.Tenant); err != nil {
		return Profile{}, err
	}
	me, err := c.graph.Me(ctx, tok.AccessToken)
	if err != nil {
		return Profile{}, fmt.Errorf("oauth: profilo Graph: %w", err)
	}
	// profile.emails[0] (mail non vuota) || _json.mail || userPrincipalName.
	email := me.Mail
	if email == "" {
		email = me.UserPrincipalName
	}
	return Profile{ID: me.ID, Email: email, GivenName: me.GivenName, FamilyName: me.Surname,
		AccessToken: tok.AccessToken}, nil
}

// guidRE riconosce un tenant indicato come GUID.
var guidRE = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// checkMicrosoftIssuer controlla l'issuer dell'id_token Microsoft: deve
// essere quello della discovery con {tenantid} sostituito dal tid del token;
// se l'istituto ha configurato un tenant GUID, il tid deve coincidere.
func checkMicrosoftIssuer(template, iss, tid, tenant string) error {
	if tid == "" || !guidRE.MatchString(tid) {
		return fmt.Errorf("%w: tid mancante", ErrIDToken)
	}
	if want := strings.ReplaceAll(template, "{tenantid}", tid); iss != want {
		return fmt.Errorf("%w: issuer %q, atteso %q", ErrIDToken, iss, want)
	}
	if guidRE.MatchString(tenant) && !strings.EqualFold(tenant, tid) {
		return fmt.Errorf("%w: tenant %s, atteso %s", ErrIDToken, tid, tenant)
	}
	return nil
}

// claimBool legge un claim booleano che può arrivare anche come stringa
// ("true"/"false"); nil se manca o non è riconoscibile.
func claimBool(v any) *bool {
	var b bool
	switch t := v.(type) {
	case bool:
		b = t
	case string:
		switch strings.ToLower(strings.TrimSpace(t)) {
		case "true":
			b = true
		case "false":
			b = false
		default:
			return nil
		}
	default:
		return nil
	}
	return &b
}
