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

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/accessstore"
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
// State, nonce e PKCE stanno in un cookie cifrato, HttpOnly, SameSite=Lax,
// limitato a /api/auth/, legato a provider e host e valido 10 minuti (la
// 1.x, dalla correzione 9b5728a, usa un cookie HttpOnly monouso per lo
// state; nonce e PKCE sono in più).
//
// Collegamento sicuro degli account (nOAuth, 9b5728a): con un'authority
// Microsoft multi-tenant (common, organizations, consumers) o con un'email
// Google dichiarata non verificata, l'email del profilo non collega né crea
// account: entra solo chi è già collegato a quell'ID del provider.
//
// Esiti, identici alla 1.x (redirect verso il frontend dell'istituto):
//
//	provider non configurato  → /auth/oauth-unavailable?provider=<p>
//	dominio non ammesso       → /login?error=oauth_domain_not_allowed&domain=<d>
//	email non affidabile      → /login?error=oauth_email_untrusted
//	altri errori              → /login?error=oauth_failed
//	2FA attiva                → /oauth-callback.html#twoFa=1&tempToken=<jwt>&sentTo=<email>&expiresInMinutes=<n>
//	codice 2FA non inviato    → /login?error=twofa_send_failed
//	successo                  → /oauth-callback.html#token=<jwt>&needsProfile=<bool>
//
// Chi ha attivato la 2FA la completa anche dopo Google/Microsoft, come dopo
// la password: codice via email e tempToken pre-2FA per POST
// /api/auth/2fa/verify. Diversamente dalla 1.x, un utente disattivato non
// riceve un token (che non potrebbe comunque usare) ma oauth_failed.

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

// errEmailUntrusted è OAuthEmailUntrustedError della 1.x: l'email del
// profilo non identifica l'utente e l'account non è già collegato.
type errEmailUntrusted struct{ provider string }

func (e errEmailUntrusted) Error() string {
	return "Email del profilo " + e.provider + " non affidabile per collegare l'account"
}

// formEncode è URLSearchParams.toString(): coppie nell'ordine dato, spazi
// come "+", lasciati in chiaro solo alfanumerici e *-._.
func formEncode(pairs ...[2]string) string {
	var b strings.Builder
	esc := func(s string) {
		for i := 0; i < len(s); i++ {
			c := s[i]
			switch {
			case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9',
				c == '*', c == '-', c == '.', c == '_':
				b.WriteByte(c)
			case c == ' ':
				b.WriteByte('+')
			default:
				fmt.Fprintf(&b, "%%%02X", c)
			}
		}
	}
	for i, p := range pairs {
		if i > 0 {
			b.WriteByte('&')
		}
		esc(p[0])
		b.WriteByte('=')
		esc(p[1])
	}
	return b.String()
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

// googleGroupsKey è la chiave JSON dell'account di servizio decifrata, o ""
// se non è configurata o non si decifra.
func (o *oauthHandler) googleGroupsKey(s *tenantdb.OauthSetting) string {
	enc := deref(s.GoogleGroupsKeyEncrypted)
	if enc == "" || !o.key.Valid() {
		return ""
	}
	key, ok := o.key.Decrypt(enc)
	if !ok {
		return ""
	}
	return key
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

// providers è GET /api/auth/providers (nuova nella 2.0, pubblica): quali
// accessi esterni sono attivi e configurati per l'istituto, così il login
// mostra solo i pulsanti che funzionano. Stessa regola di start: un provider
// è attivo quando app lo darebbe per configurato.
func (o *oauthHandler) providers(w http.ResponseWriter, r *http.Request) {
	var google, microsoft bool
	if s, _, err := settingsRow(r.Context()); err != nil {
		// Impostazioni illeggibili: nessun pulsante, resta l'accesso con email.
		slog.Default().WarnContext(r.Context(), "provider OAuth non leggibili", "err", err)
	} else {
		_, _, google = o.app(s, providerGoogle)
		_, _, microsoft = o.app(s, providerMicrosoft)
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(struct {
		Google    bool `json:"google"`
		Microsoft bool `json:"microsoft"`
		Portal    bool `json:"portal"`
	}{google, microsoft, o.h.cfg.PortalURL != ""})
}

// portalAccountCookie contiene il codice dell'account Google scelto sul
// portale dei servizi.
const portalAccountCookie = "portale_account"

// portalAccount restituisce l'account già scelto sul portale, solo per gli
// accessi che partono da lì (?portale=1): dal pulsante del login si deve
// poter scegliere un altro account. È un suggerimento per Google: l'identità
// resta quella dell'id_token.
func portalAccount(r *http.Request, provider string) string {
	if provider != providerGoogle || r.URL.Query().Get("portale") != "1" {
		return ""
	}
	c, err := r.Cookie(portalAccountCookie)
	if err != nil || len(c.Value) > 30 || strings.Trim(c.Value, "0123456789") != "" {
		return ""
	}
	return c.Value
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
		target, err := o.client.AuthURL(ctx, app, flow, portalAccount(r, provider))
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
		if s != nil && isTrue(s.GroupGateEnabled) {
			switch provider {
			case providerMicrosoft:
				if g, err := o.client.Graph().GroupNames(ctx, profile.AccessToken); err == nil {
					groups = g
				} else {
					slog.Default().WarnContext(ctx, "gruppi M365 non letti: accesso senza gate gruppi", "err", err)
				}
			case providerGoogle:
				// Solo con la chiave dell'account di servizio: senza,
				// l'accesso con Google resta com'era (nessun ruolo dai gruppi).
				// Con regole sulle unità organizzative ("/Docenti") legge
				// anche l'UO dell'utente; se una lettura che serve fallisce,
				// nessun ruolo cambia.
				if key := o.googleGroupsKey(s); key != "" {
					needGroups, needOU, err := directoryNeeds(ctx, s)
					if err == nil {
						var g []string
						g, err = oauth.DirectoryEntries(ctx, o.client.GoogleGroups(), key,
							deref(s.GoogleGroupsAdminEmail), profile.Email, needGroups, needOU)
						groups = g
					}
					if err != nil {
						slog.Default().WarnContext(ctx, "gruppi o UO Google non letti: accesso senza gate gruppi", "err", err)
					}
				}
			}
		}
		trusted := oauth.EmailTrusted(app, profile)
		var user tenantdb.User
		err = serializable(ctx, false, func(q *tenantdb.Queries) error {
			var err error
			user, err = o.findOrCreate(ctx, q, s, provider, profile, groups, trusted)
			return err
		})
		var denied errDomainNotAllowed
		if errors.As(err, &denied) {
			o.redirect(w, r, o.h.frontendURL(r)+"/login?"+formEncode(
				[2]string{"error", "oauth_domain_not_allowed"}, [2]string{"domain", denied.domain}))
			return
		}
		var untrusted errEmailUntrusted
		if errors.As(err, &untrusted) {
			slog.Default().WarnContext(ctx, "accesso OAuth rifiutato: email non affidabile", "provider", provider)
			o.redirect(w, r, o.h.frontendURL(r)+"/login?error=oauth_email_untrusted")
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
		if user.TwoFaEnabled {
			o.startTwoFA(w, r, q, provider, user)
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

// startTwoFA chiude il login OAuth di chi ha attivato la 2FA (finishOAuthLogin
// della 1.x): codice via email e tempToken pre-2FA nel frammento; se il
// codice non parte, nessun tempToken e /login?error=twofa_send_failed.
func (o *oauthHandler) startTwoFA(w http.ResponseWriter, r *http.Request, q *tenantdb.Queries, provider string, user tenantdb.User) {
	res, err := o.h.issueAndSend(r.Context(), q, user, "login")
	if errors.Is(err, errSendFailed) {
		o.redirect(w, r, o.h.frontendURL(r)+"/login?error=twofa_send_failed")
		return
	}
	if err != nil {
		o.fail(w, r, provider, err)
		return
	}
	temp, err := o.h.auth.SignPre2FA(int64(user.ID), int64(user.TokenVersion))
	if err != nil {
		o.fail(w, r, provider, err)
		return
	}
	o.redirect(w, r, o.h.frontendURL(r)+"/oauth-callback.html#"+formEncode(
		[2]string{"twoFa", "1"}, [2]string{"tempToken", temp}, [2]string{"sentTo", res.SentTo},
		[2]string{"expiresInMinutes", strconv.Itoa(res.ExpiresInMinutes)}))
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
// provider, altrimenti (solo con un'email affidabile, emailTrusted) quello
// con la stessa email (a cui si collega l'ID), altrimenti un utente nuovo:
// approvato con il ruolo mappato, oppure studente in attesa.
func (o *oauthHandler) findOrCreate(ctx context.Context, q *tenantdb.Queries, s *tenantdb.OauthSetting, provider string, p oauth.Profile, groups []string, emailTrusted bool) (tenantdb.User, error) {
	u, err := o.findOrCreateUser(ctx, q, s, provider, p, groups, emailTrusted)
	if err != nil {
		return u, err
	}
	// Oltre al ruolo base, i gruppi danno i ruoli configurabili (ADR-001): un
	// amministratore ha già tutti i permessi, quindi non li riceve.
	if groups != nil && u.Role != tenantdb.EnumUsersRoleAdmin {
		if err := accessstore.SyncGroupRoles(ctx, q, u.ID, oauth.GroupSnapshot(groups)); err != nil {
			return tenantdb.User{}, err
		}
	}
	return u, nil
}

// findOrCreateUser è findOrCreateOAuthUser della 1.x: trova o crea l'utente e
// ne allinea il ruolo base ai gruppi.
func (o *oauthHandler) findOrCreateUser(ctx context.Context, q *tenantdb.Queries, s *tenantdb.OauthSetting, provider string, p oauth.Profile, groups []string, emailTrusted bool) (tenantdb.User, error) {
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
	// Email non affidabile: entrano solo gli account già collegati.
	if !emailTrusted {
		return tenantdb.User{}, errEmailUntrusted{provider}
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
// mappato (in attesa → approvato, anche quando il ruolo è già quello
// mappato; mai toccato "rejected"). Senza ruolo
// mappato ruolo e stato restano com'erano. Anti-lockout (1d995a2 della
// 1.x): se togliere il ruolo admin lascerebbe l'istituto senza admin attivi
// e approvati, il ruolo resta admin e il login prosegue; stesso lock
// advisory di usersapi, nella stessa transazione del salvataggio.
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
		keepAdmin := false
		if u.Role == tenantdb.EnumUsersRoleAdmin {
			// Righe → advisory, lo stesso ordine di usersapi: niente stalli.
			if err := q.UsersAdminLockUsers(ctx, []int32{u.ID}); err != nil {
				return tenantdb.User{}, err
			}
			if err := q.UsersAdminLockAdminChanges(ctx); err != nil {
				return tenantdb.User{}, err
			}
			others, err := q.UsersAdminCountOtherActiveAdmins(ctx, u.ID)
			if err != nil {
				return tenantdb.User{}, err
			}
			keepAdmin = others == 0
		}
		if keepAdmin {
			slog.Default().WarnContext(ctx, "OAuth M365: ruolo admin mantenuto, è l'ultimo amministratore attivo",
				"userId", u.ID, "from", u.Role, "to", mapped)
		} else {
			slog.Default().InfoContext(ctx, "OAuth M365: ruolo allineato dal gruppo",
				"userId", u.ID, "from", u.Role, "to", mapped)
			next.Role = tenantdb.EnumUsersRole(mapped)
			if u.Status == tenantdb.EnumUsersStatusPending {
				next.Status = tenantdb.EnumUsersStatusApproved
			}
			changed = true
		}
	}
	// Ruolo mappato uguale a quello che ha già (es. docente in attesa che
	// sta nell'UO o nel gruppo dei docenti): la regola lo riconosce, quindi
	// in attesa → approvato anche se il ruolo non cambia.
	if mapped != "" && string(u.Role) == mapped && u.Status == tenantdb.EnumUsersStatusPending {
		slog.Default().InfoContext(ctx, "OAuth: utente in attesa approvato dal gruppo", "userId", u.ID, "role", mapped)
		next.Status = tenantdb.EnumUsersStatusApproved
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

// directoryNeeds è accessstore.DirectoryNeeds con le query del tenant della
// richiesta.
func directoryNeeds(ctx context.Context, s *tenantdb.OauthSetting) (needGroups, needOU bool, err error) {
	q, err := queries(ctx)
	if err != nil {
		return false, false, err
	}
	return accessstore.DirectoryNeeds(ctx, q, s)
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
