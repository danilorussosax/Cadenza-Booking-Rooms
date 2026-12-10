package authapi

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/oauth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/settingscrypt"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// Accesso con Google e Microsoft: GET /api/auth/{google,microsoft} avvia il
// login e GET /api/auth/{provider}/callback lo conclude, come le strategie
// passport della 1.x (config/passport.js, services/users/findOrCreate.js).
//
// Multi-istituto. Le credenziali OAuth sono dell'istituto (oauth_settings
// nel suo database, client secret cifrato con settingscrypt): ogni
// conservatorio registra la propria app presso Google o nel proprio tenant
// Microsoft 365 (dove serve anche il consenso per i gruppi). Il redirect URI
// è quindi sull'host dell'istituto:
//
//	https://<slug>.<dominio>/api/auth/<provider>/callback
//
// ricavato da Deps.PublicOrigin (l'host canonico del tenant, non un header
// qualsiasi: il tenant resolver rifiuta gli host sconosciuti). Un
// googleCallbackUrl/microsoftCallbackUrl assoluto in oauth_settings vale
// così com'è; uno relativo (il default della 1.x) si risolve sull'origine
// dell'istituto, come fa passport sull'host della richiesta. L'URI usato
// nell'autorizzazione viaggia nel cookie di flusso e lo scambio del codice
// ripete esattamente quello.
//
// Sicurezza in più rispetto alla 1.x, che con session:false non usa né
// state né nonce: state, nonce e PKCE in un cookie cifrato, HttpOnly,
// SameSite=Lax, limitato a /api/auth/, legato a provider e host e valido 10
// minuti.
//
// Esiti, identici alla 1.x (redirect verso il frontend dell'istituto):
//
//	provider non configurato  → /auth/oauth-unavailable?provider=<p>
//	dominio non ammesso       → /login?error=oauth_domain_not_allowed&domain=<d>
//	altri errori              → /login?error=oauth_failed
//	successo                  → /oauth-callback.html#token=<jwt>&needsProfile=<bool>
//
// Come la 1.x, l'accesso OAuth non chiede il secondo fattore (la 2FA email
// vale per il login con password). Diversamente dalla 1.x, un utente
// disattivato non riceve un token (che non potrebbe comunque usare) ma
// oauth_failed.

const (
	providerGoogle    = oauth.Google
	providerMicrosoft = oauth.Microsoft
	// flowCookie è il cookie del flusso OAuth in corso.
	flowCookie = "cadenza_oauth"
	flowPath   = "/api/auth/"
)

// OAuthEnv sono le credenziali di ripiego delle variabili d'ambiente della
// 1.x (GOOGLE_CLIENT_ID, …): valgono solo per un istituto senza riga in
// oauth_settings, come initOAuthStrategies. Nel multi-istituto di norma
// restano vuote.
type OAuthEnv struct {
	GoogleClientID, GoogleClientSecret, GoogleCallbackURL                           string
	MicrosoftClientID, MicrosoftClientSecret, MicrosoftCallbackURL, MicrosoftTenant string
}

// OAuthDeps configura l'accesso OAuth.
type OAuthDeps struct {
	// Client parla con i provider; nil → oauth.NewClient con gli URL di
	// produzione.
	Client *oauth.Client
	// StateKey è il segreto da cui deriva la chiave del cookie di flusso
	// (di norma JWT_SECRET). Vuoto → chiave casuale del processo: va bene
	// con un solo processo, non con più istanze dietro un bilanciatore.
	StateKey []byte
	// SettingsKey decifra i client secret di oauth_settings
	// (SETTINGS_ENCRYPTION_KEY). Non valida → i secret salvati nel database
	// non si leggono e vale solo Env.
	SettingsKey settingscrypt.Key
	// Env: credenziali di ripiego (vedi OAuthEnv).
	Env OAuthEnv
}

type oauthHandler struct {
	h      *handler
	client *oauth.Client
	sealer *oauth.Sealer
	key    settingscrypt.Key
	env    OAuthEnv
}

func newOAuthHandler(h *handler, d OAuthDeps) (*oauthHandler, error) {
	o := &oauthHandler{h: h, client: d.Client, key: d.SettingsKey, env: d.Env}
	if o.client == nil {
		o.client = oauth.NewClient(oauth.Options{Now: h.now})
	}
	key := d.StateKey
	if len(key) == 0 {
		key = make([]byte, 32)
		if _, err := rand.Read(key); err != nil {
			return nil, err
		}
	}
	s, err := oauth.NewSealer(key)
	if err != nil {
		return nil, err
	}
	o.sealer = s
	return o, nil
}

// errDomainNotAllowed è OAuthDomainNotAllowedError della 1.x.
type errDomainNotAllowed struct{ domain string }

func (e errDomainNotAllowed) Error() string {
	return "Dominio email non autorizzato: " + e.domain
}

// settings legge oauth_settings (nil se la riga non c'è).
func settingsRow(ctx context.Context) (*tenantdb.OauthSetting, *tenantdb.Queries, error) {
	q, err := queries(ctx)
	if err != nil {
		return nil, nil, err
	}
	s, err := q.AuthFlowOAuthSettings(ctx)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, q, nil
	}
	if err != nil {
		return nil, nil, err
	}
	return &s, q, nil
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func isTrue(p *bool) bool { return p != nil && *p }

// app replica initOAuthStrategies per un provider: credenziali dal database
// se il provider è abilitato, altrimenti (o se mancano) dalle variabili
// d'ambiente; senza riga in oauth_settings valgono solo queste ultime.
// ok=false: provider non configurato (strategia non registrata).
func (o *oauthHandler) app(s *tenantdb.OauthSetting, provider string) (oauth.App, string, bool) {
	var enabled bool
	var dbID, dbSecret, dbCallback, envID, envSecret, envCallback string
	switch provider {
	case providerGoogle:
		envID, envSecret, envCallback = o.env.GoogleClientID, o.env.GoogleClientSecret, o.env.GoogleCallbackURL
		if s != nil {
			enabled, dbID, dbSecret, dbCallback = isTrue(s.GoogleEnabled), deref(s.GoogleClientId), deref(s.GoogleClientSecretEncrypted), deref(s.GoogleCallbackUrl)
		}
	default:
		envID, envSecret, envCallback = o.env.MicrosoftClientID, o.env.MicrosoftClientSecret, o.env.MicrosoftCallbackURL
		if s != nil {
			enabled, dbID, dbSecret, dbCallback = isTrue(s.MicrosoftEnabled), deref(s.MicrosoftClientId), deref(s.MicrosoftClientSecretEncrypted), deref(s.MicrosoftCallbackUrl)
		}
	}
	id := envID
	if enabled && dbID != "" {
		id = dbID
	}
	secret := ""
	if enabled && dbSecret != "" && o.key.Valid() {
		secret, _ = o.key.Decrypt(dbSecret)
	}
	if secret == "" {
		secret = envSecret
	}
	active := (s != nil && enabled && id != "" && secret != "") || (s == nil && envID != "" && envSecret != "")
	if !active {
		return oauth.App{}, "", false
	}
	callback := dbCallback
	if callback == "" {
		callback = envCallback
	}
	if callback == "" {
		callback = "/api/auth/" + provider + "/callback"
	}
	app := oauth.App{Provider: provider, ClientID: id, ClientSecret: secret}
	if provider == providerMicrosoft {
		app.Tenant = o.env.MicrosoftTenant
		if s != nil && deref(s.MicrosoftTenant) != "" {
			app.Tenant = *s.MicrosoftTenant
		}
		if app.Tenant == "" {
			app.Tenant = "common"
		}
		app.GroupScope = s != nil && isTrue(s.GroupGateEnabled)
	}
	return app, callback, true
}

// redirectURI risolve il callback configurato sull'origine dell'istituto,
// come passport (url.resolve sull'URL della richiesta).
func (o *oauthHandler) redirectURI(r *http.Request, callback string) (string, error) {
	ref, err := url.Parse(callback)
	if err != nil {
		return "", err
	}
	if ref.IsAbs() {
		return callback, nil
	}
	base, err := url.Parse(o.h.frontendURL(r) + r.URL.Path)
	if err != nil {
		return "", err
	}
	return base.ResolveReference(ref).String(), nil
}

// host è l'host dell'istituto a cui si lega il flusso.
func (o *oauthHandler) host(r *http.Request) string {
	if u, err := url.Parse(o.h.frontendURL(r)); err == nil && u.Host != "" {
		return u.Host
	}
	return r.Host
}

func (o *oauthHandler) redirect(w http.ResponseWriter, r *http.Request, target string) {
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, target, http.StatusFound)
}

func (o *oauthHandler) fail(w http.ResponseWriter, r *http.Request, provider string, err error) {
	slog.Default().WarnContext(r.Context(), "accesso OAuth fallito", "provider", provider, "err", err)
	o.redirect(w, r, o.h.frontendURL(r)+"/login?error=oauth_failed")
}

func (o *oauthHandler) setFlowCookie(w http.ResponseWriter, r *http.Request, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name:     flowCookie,
		Value:    value,
		Path:     flowPath,
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   strings.HasPrefix(o.h.frontendURL(r), "https://"),
		SameSite: http.SameSiteLaxMode,
	})
}

// start è GET /api/auth/{provider}: redirect al provider con state, nonce e
// PKCE; provider non configurato → pagina informativa del frontend.
func (o *oauthHandler) start(provider string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		s, _, err := settingsRow(ctx)
		if err != nil {
			o.fail(w, r, provider, err)
			return
		}
		app, callback, ok := o.app(s, provider)
		if !ok {
			o.redirect(w, r, o.h.frontendURL(r)+"/auth/oauth-unavailable?provider="+provider)
			return
		}
		redirectURI, err := o.redirectURI(r, callback)
		if err != nil {
			o.fail(w, r, provider, err)
			return
		}
		app.RedirectURL = redirectURI
		flow, err := oauth.NewFlow(provider, o.host(r), redirectURI, o.h.now())
		if err != nil {
			o.fail(w, r, provider, err)
			return
		}
		target, err := o.client.AuthURL(ctx, app, flow)
		if err != nil {
			o.fail(w, r, provider, err)
			return
		}
		sealed, err := o.sealer.Seal(flow)
		if err != nil {
			o.fail(w, r, provider, err)
			return
		}
		o.setFlowCookie(w, r, sealed, int(oauth.FlowTTL/time.Second))
		o.redirect(w, r, target)
	}
}

// callback è GET /api/auth/{provider}/callback: controlla il flusso,
// scambia il codice, trova o crea l'utente e avvia la sessione.
func (o *oauthHandler) callback(provider string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		// Il cookie vale per un solo ritorno.
		o.setFlowCookie(w, r, "", -1)
		c, err := r.Cookie(flowCookie)
		if err != nil {
			o.fail(w, r, provider, oauth.ErrBadFlow)
			return
		}
		flow, err := o.sealer.Open(c.Value, provider, o.host(r), o.h.now())
		if err != nil {
			o.fail(w, r, provider, err)
			return
		}
		query := r.URL.Query()
		if query.Get("state") != flow.State {
			o.fail(w, r, provider, errors.New("state diverso"))
			return
		}
		if e := query.Get("error"); e != "" || query.Get("code") == "" {
			o.fail(w, r, provider, fmt.Errorf("il provider non ha dato il codice: %q", e))
			return
		}
		s, _, err := settingsRow(ctx)
		if err != nil {
			o.fail(w, r, provider, err)
			return
		}
		app, _, ok := o.app(s, provider)
		if !ok {
			o.fail(w, r, provider, errors.New("provider non più configurato"))
			return
		}
		app.RedirectURL = flow.RedirectURI
		profile, err := o.client.Exchange(ctx, app, query.Get("code"), flow)
		if err != nil {
			o.fail(w, r, provider, err)
			return
		}
		// Gate gruppi M365: con il gate attivo i gruppi letti da Graph
		// decidono ruolo e istantanea; se Graph fallisce si prosegue senza
		// (comportamento legacy, il gate dominio resta la prima linea).
		var groups []string
		if provider == providerMicrosoft && s != nil && isTrue(s.GroupGateEnabled) {
			if g, err := o.client.Graph().GroupNames(ctx, profile.AccessToken); err == nil {
				groups = g
			} else {
				slog.Default().WarnContext(ctx, "gruppi M365 non letti: accesso senza gate gruppi", "err", err)
			}
		}
		var user tenantdb.User
		err = serializable(ctx, false, func(q *tenantdb.Queries) error {
			var err error
			user, err = o.findOrCreate(ctx, q, s, provider, profile, groups)
			return err
		})
		var denied errDomainNotAllowed
		if errors.As(err, &denied) {
			o.redirect(w, r, o.h.frontendURL(r)+"/login?error=oauth_domain_not_allowed&domain="+url.QueryEscape(denied.domain))
			return
		}
		if err != nil {
			o.fail(w, r, provider, err)
			return
		}
		if user.IsActive == nil || !*user.IsActive {
			o.fail(w, r, provider, errors.New("utente disattivato"))
			return
		}
		q, err := queries(ctx)
		if err != nil {
			o.fail(w, r, provider, err)
			return
		}
		fresh, err := q.AuthStartSession(ctx, tenantdb.AuthStartSessionParams{Now: o.h.clock(), ID: user.ID})
		if err != nil {
			o.fail(w, r, provider, err)
			return
		}
		token, err := o.h.auth.Sign(authUser(fresh))
		if err != nil {
			o.fail(w, r, provider, err)
			return
		}
		// Token nel frammento (#): non arriva al server, non finisce nei log
		// né nel Referer.
		o.redirect(w, r, o.h.frontendURL(r)+"/oauth-callback.html#token="+token+
			"&needsProfile="+strconv.FormatBool(needsProfile(fresh)))
	}
}

// needsProfile replica authSession.needsProfile: profilo da completare se
// l'utente è in attesa, senza corso o studente senza matricola.
func needsProfile(u tenantdb.User) bool {
	return u.Status == tenantdb.EnumUsersStatusPending ||
		u.CourseId == nil || *u.CourseId == 0 ||
		(u.Role == tenantdb.EnumUsersRoleStudente && (u.Matricola == nil || *u.Matricola == ""))
}

// findOrCreate replica findOrCreateOAuthUser: whitelist dei domini prima di
// tutto, ruolo dai gruppi (se letti), poi l'utente con quell'ID del
// provider, altrimenti quello con la stessa email (a cui si collega l'ID),
// altrimenti un utente nuovo: approvato con il ruolo mappato, oppure
// studente in attesa.
func (o *oauthHandler) findOrCreate(ctx context.Context, q *tenantdb.Queries, s *tenantdb.OauthSetting, provider string, p oauth.Profile, groups []string) (tenantdb.User, error) {
	if p.Email == "" {
		return tenantdb.User{}, fmt.Errorf("email non disponibile dal profilo %s", provider)
	}
	if p.ID == "" {
		return tenantdb.User{}, fmt.Errorf("ID utente non disponibile dal profilo %s", provider)
	}
	email := strings.ToLower(p.Email)
	var allowed []string
	if s != nil {
		allowed = oauth.ParseAllowedDomains(deref(s.AllowedEmailDomains))
	}
	if !oauth.IsEmailAllowed(email, allowed) {
		return tenantdb.User{}, errDomainNotAllowed{oauth.RejectedDomain(email)}
	}

	var mapped string
	var snapshot []string
	if groups != nil {
		snapshot = oauth.GroupSnapshot(groups)
		rules, err := roleRules(ctx, q, s)
		if err != nil {
			return tenantdb.User{}, err
		}
		mapped = oauth.ResolveRole(snapshot, rules)
	}

	byID := q.AuthFlowUserByGoogleID
	if provider == providerMicrosoft {
		byID = q.AuthFlowUserByMicrosoftID
	}
	u, err := byID(ctx, &p.ID)
	if err == nil {
		return o.syncUser(ctx, q, u, provider, p.ID, mapped, snapshot)
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return tenantdb.User{}, err
	}
	u, err = q.AuthUserByEmail(ctx, email)
	if err == nil {
		return o.syncUser(ctx, q, u, provider, p.ID, mapped, snapshot)
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return tenantdb.User{}, err
	}

	// Primo accesso. Validazione del modello: l'email deve essere valida.
	if !isEmail(email) {
		return tenantdb.User{}, errors.New(msgSequelizeEmailCheck)
	}
	label := strings.ToUpper(provider[:1]) + provider[1:]
	first, last := p.GivenName, p.FamilyName
	if first == "" {
		first = "Utente"
	}
	if last == "" {
		last = label
	}
	role, status := auth.RoleStudente, auth.StatusPending
	if mapped != "" {
		role, status = mapped, auth.StatusApproved
	}
	params := tenantdb.AuthFlowCreateOAuthUserParams{
		Email: email, FirstName: first, LastName: last,
		Role: tenantdb.EnumUsersRole(role), Status: tenantdb.EnumUsersStatus(status),
		M365Groups: jsonStrings(snapshot), Now: o.h.clock(),
	}
	id := p.ID
	if provider == providerGoogle {
		params.GoogleID = &id
	} else {
		params.MicrosoftID = &id
	}
	return q.AuthFlowCreateOAuthUser(ctx, params)
}

// syncUser replica syncExistingOAuthUser: collega l'ID del provider,
// aggiorna l'istantanea dei gruppi (se letti) e allinea il ruolo a quello
// mappato (in attesa → approvato; mai toccato "rejected"). Senza ruolo
// mappato ruolo e stato restano com'erano.
func (o *oauthHandler) syncUser(ctx context.Context, q *tenantdb.Queries, u tenantdb.User, provider, providerID, mapped string, snapshot []string) (tenantdb.User, error) {
	next := tenantdb.AuthFlowSyncOAuthUserParams{
		GoogleID: u.GoogleId, MicrosoftID: u.MicrosoftId, M365Groups: u.M365Groups,
		Role: u.Role, Status: u.Status, ID: u.ID,
	}
	changed := false
	if snapshot != nil {
		next.M365Groups = jsonStrings(snapshot)
		changed = true
	}
	id := providerID
	if provider == providerGoogle && deref(u.GoogleId) != providerID {
		next.GoogleID, changed = &id, true
	}
	if provider == providerMicrosoft && deref(u.MicrosoftId) != providerID {
		next.MicrosoftID, changed = &id, true
	}
	if mapped != "" && string(u.Role) != mapped {
		slog.Default().InfoContext(ctx, "OAuth M365: ruolo allineato dal gruppo",
			"userId", u.ID, "from", u.Role, "to", mapped)
		next.Role = tenantdb.EnumUsersRole(mapped)
		if u.Status == tenantdb.EnumUsersStatusPending {
			next.Status = tenantdb.EnumUsersStatusApproved
		}
		changed = true
	}
	if !changed {
		return u, nil
	}
	next.Now = o.h.clock()
	return q.AuthFlowSyncOAuthUser(ctx, next)
}

// roleRules è loadCadenzaRules: le regole di group_role_maps oppure, se la
// tabella è vuota, quelle predefinite dai nomi dei gruppi di oauth_settings.
func roleRules(ctx context.Context, q *tenantdb.Queries, s *tenantdb.OauthSetting) ([]oauth.Rule, error) {
	rows, err := q.AuthFlowGroupRoleMaps(ctx)
	if err != nil {
		return nil, err
	}
	if len(rows) > 0 {
		rules := make([]oauth.Rule, len(rows))
		for i, r := range rows {
			rules[i] = oauth.Rule{Group: r.GroupDisplayName, Role: r.Role, Priority: r.Priority}
		}
		return rules, nil
	}
	var g oauth.GroupNames
	if s != nil {
		g = oauth.GroupNames{Direzione: s.GroupDirezione, Amministrazione: s.GroupAmministrazione,
			Docenti: s.GroupDocenti, Studenti: s.GroupStudenti}
	}
	return oauth.DefaultRules(g), nil
}

// jsonStrings serializza un elenco di stringhe come JSON.stringify (niente
// escape di <, >, &); nil → [].
func jsonStrings(list []string) []byte {
	if list == nil {
		list = []string{}
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(list)
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n"))
}
