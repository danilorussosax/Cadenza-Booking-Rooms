package authapi

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"sync"
	"testing"
	"time"

	jose "github.com/go-jose/go-jose/v4"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/oauth"
)

// fakeIdP è un provider OIDC finto in httptest: fa da Google (issuer = URL
// del server) e da Microsoft (authority = URL del server, discovery
// /<tenant>/v2.0 con issuer {tenantid}). /authorize simula il consenso
// dell'utente e rimanda subito al redirect_uri con un codice; /token
// controlla client, redirect_uri e PKCE e firma l'id_token RS256.
type fakeIdP struct {
	t   *testing.T
	srv *httptest.Server
	key *rsa.PrivateKey

	mu sync.Mutex
	// next è l'utente del prossimo consenso.
	next idpUser
	// codes sono i codici emessi da /authorize.
	codes map[string]idpGrant
	// tid è il tenant Microsoft dell'utente.
	tid string
	// badNonce, se vero, firma l'id_token con un nonce diverso.
	badNonce bool
	// secrets attesi per client_id.
	secrets map[string]string
	// lastAuthorize è la query dell'ultima /authorize.
	lastAuthorize url.Values
}

type idpUser struct {
	sub, email, given, family string
	// verified è il claim email_verified (nil: assente).
	verified any
}

type idpGrant struct {
	user        idpUser
	clientID    string
	redirectURI string
	nonce       string
	challenge   string
	issuer      string
}

func newFakeIdP(t *testing.T) *fakeIdP {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	p := &fakeIdP{t: t, key: key, codes: map[string]idpGrant{}, secrets: map[string]string{},
		tid: "11111111-2222-3333-4444-555555555555"}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		p.discovery(w, p.srv.URL, "g")
	})
	mux.HandleFunc("GET /{tenant}/v2.0/.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		issuer := p.srv.URL + "/{tenantid}/v2.0"
		if tn := r.PathValue("tenant"); tn != "common" && tn != "organizations" {
			issuer = p.srv.URL + "/" + tn + "/v2.0"
		}
		p.discovery(w, issuer, "m")
	})
	mux.HandleFunc("GET /keys", func(w http.ResponseWriter, r *http.Request) {
		set := jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &key.PublicKey, KeyID: "k1", Algorithm: "RS256", Use: "sig"}}}
		_ = json.NewEncoder(w).Encode(set)
	})
	mux.HandleFunc("GET /authorize/{kind}", p.authorize)
	mux.HandleFunc("POST /token", p.token)
	p.srv = httptest.NewServer(mux)
	t.Cleanup(p.srv.Close)
	return p
}

func (p *fakeIdP) discovery(w http.ResponseWriter, issuer, kind string) {
	_ = json.NewEncoder(w).Encode(map[string]any{
		"issuer":                                issuer,
		"authorization_endpoint":                p.srv.URL + "/authorize/" + kind,
		"token_endpoint":                        p.srv.URL + "/token",
		"jwks_uri":                              p.srv.URL + "/keys",
		"id_token_signing_alg_values_supported": []string{"RS256"},
	})
}

func (p *fakeIdP) authorize(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	p.mu.Lock()
	defer p.mu.Unlock()
	p.lastAuthorize = q
	if q.Get("response_type") != "code" || q.Get("code_challenge_method") != "S256" || q.Get("nonce") == "" || q.Get("state") == "" {
		http.Error(w, "richiesta di autorizzazione incompleta", http.StatusBadRequest)
		return
	}
	code := "codice-" + strconv.Itoa(len(p.codes)+1)
	issuer := p.srv.URL
	if r.PathValue("kind") == "m" {
		issuer = p.srv.URL + "/" + p.tid + "/v2.0"
	}
	p.codes[code] = idpGrant{user: p.next, clientID: q.Get("client_id"), redirectURI: q.Get("redirect_uri"),
		nonce: q.Get("nonce"), challenge: q.Get("code_challenge"), issuer: issuer}
	target := q.Get("redirect_uri") + "?code=" + url.QueryEscape(code) + "&state=" + url.QueryEscape(q.Get("state"))
	http.Redirect(w, r, target, http.StatusFound)
}

func (p *fakeIdP) token(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "form", http.StatusBadRequest)
		return
	}
	p.mu.Lock()
	g, ok := p.codes[r.PostForm.Get("code")]
	delete(p.codes, r.PostForm.Get("code"))
	badNonce := p.badNonce
	p.mu.Unlock()
	clientID, secret, basic := r.BasicAuth()
	if !basic {
		clientID, secret = r.PostForm.Get("client_id"), r.PostForm.Get("client_secret")
	}
	sum := sha256.Sum256([]byte(r.PostForm.Get("code_verifier")))
	switch {
	case !ok:
		writeOAuthError(w, "invalid_grant")
		return
	case clientID != g.clientID || p.secrets[clientID] == "" || secret != p.secrets[clientID]:
		writeOAuthError(w, "invalid_client")
		return
	case r.PostForm.Get("redirect_uri") != g.redirectURI:
		writeOAuthError(w, "invalid_grant")
		return
	case base64.RawURLEncoding.EncodeToString(sum[:]) != g.challenge:
		writeOAuthError(w, "invalid_grant")
		return
	}
	nonce := g.nonce
	if badNonce {
		nonce = "altro-nonce"
	}
	now := time.Now()
	claims := map[string]any{
		"iss": g.issuer, "aud": g.clientID, "sub": g.user.sub, "iat": now.Unix(), "exp": now.Add(time.Hour).Unix(),
		"nonce": nonce, "email": g.user.email, "given_name": g.user.given, "family_name": g.user.family,
	}
	if g.issuer != p.srv.URL {
		claims["tid"] = p.tid
	}
	if g.user.verified != nil {
		claims["email_verified"] = g.user.verified
	}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: p.key},
		(&jose.SignerOptions{}).WithHeader("kid", "k1").WithType("JWT"))
	if err != nil {
		p.t.Error(err)
		return
	}
	payload, _ := json.Marshal(claims)
	jws, err := signer.Sign(payload)
	if err != nil {
		p.t.Error(err)
		return
	}
	idToken, _ := jws.CompactSerialize()
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"access_token": "at-" + g.user.sub, "token_type": "Bearer", "expires_in": 3600, "id_token": idToken,
	})
}

func writeOAuthError(w http.ResponseWriter, code string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusBadRequest)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": code})
}

// fakeGraph è oauth.Graph con profili e gruppi per access token.
type fakeGraph struct {
	mu     sync.Mutex
	users  map[string]oauth.GraphUser
	groups map[string][]string
	fail   bool
}

func (g *fakeGraph) Me(_ context.Context, token string) (oauth.GraphUser, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	u, ok := g.users[token]
	if !ok {
		return oauth.GraphUser{}, errors.New("token sconosciuto")
	}
	return u, nil
}

func (g *fakeGraph) GroupNames(_ context.Context, token string) ([]string, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.fail {
		return nil, errors.New("Graph non raggiungibile")
	}
	return g.groups[token], nil
}
