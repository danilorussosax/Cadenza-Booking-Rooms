// Package authapi espone le rotte di autenticazione della 1.x
// (backend/routes/auth.js) sul database dell'istituto della richiesta:
//
//	POST   /api/auth/login                          login con email e password (anche ramo 2FA)
//	GET    /api/auth/me                             profilo dell'utente corrente, con il corso
//	GET    /api/auth/permissions                    permessi dell'utente (solo 2.0, ADR-001)
//	PATCH  /api/auth/me                             completamento/aggiornamento del profilo
//	POST   /api/auth/logout                         revoca di tutte le sessioni (tokenVersion + 1)
//	POST   /api/auth/register                       registrazione locale
//	POST   /api/auth/2fa/{setup,resend,verify}      attivazione e secondo passo del login
//	POST   /api/auth/2fa/{recovery,disable}         nuovi codici di recupero, disattivazione
//	GET    /api/auth/2fa/status                     stato della 2FA per il profilo
//	POST   /api/auth/change-password                cambio password (revoca le sessioni)
//	POST   /api/auth/forgot-password                link di reset via mail (risposta sempre 200)
//	GET    /api/auth/reset-password/{token}/validate validità del link di reset
//	POST   /api/auth/reset-password                 nuova password dal link
//	GET    /api/auth/ical-token, POST idem          token personale del calendario iCal
//	POST   /api/auth/me/photo, DELETE idem          foto del profilo (se Deps.Photos è impostato)
//	GET    /api/auth/{google,microsoft}[/callback]  accesso OAuth (vedi oauth.go)
//
// Stati HTTP, codici d'errore e campi JSON sono quelli della 1.x, così il
// frontend React non vede differenze. La connessione al database arriva nel
// contesto (reqctx.Queries), messa dal middleware di composizione del core;
// le rotte che richiedono il login leggono l'identità con
// auth.IdentityFromContext (vedi Deps.RequireAuth). I limiti di frequenza
// per rotta (login, registrazione, 2FA, reset) sono montati fuori da qui
// (httpx.Security.Routes), con gli stessi pattern.
package authapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/reqctx"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// Default della 1.x (backend/lib/config.js).
const (
	DefaultLockoutMaxFailed = 10               // LOCKOUT_MAX_FAILED
	DefaultLockoutDuration  = 30 * time.Minute // LOCKOUT_DURATION_MIN
	DefaultTwoFATTLMinutes  = 10               // TWO_FA_TTL_MIN
	DefaultTwoFAIssuer      = "Cadenza"        // TWO_FA_ISSUER
	DefaultTwoFAMaxAttempts = 5                // TWO_FA_MAX_ATTEMPTS
)

// Config sono le chiavi di configurazione della 1.x che toccano queste rotte.
// Il valore zero di ogni campo vale il default della 1.x.
type Config struct {
	// LockoutMaxFailed è LOCKOUT_MAX_FAILED: tentativi falliti consecutivi
	// prima del blocco dell'account (1–1000).
	LockoutMaxFailed int
	// LockoutDuration è LOCKOUT_DURATION_MIN: durata del blocco (1 min–7 gg).
	LockoutDuration time.Duration
	// TwoFATTLMinutes è TWO_FA_TTL_MIN: validità del codice 2FA in minuti
	// (1–1440), restituita anche come expiresInMinutes.
	TwoFATTLMinutes int
	// TwoFAIssuer è TWO_FA_ISSUER: nome mostrato nella mail del codice.
	TwoFAIssuer string
	// TwoFAMaxAttempts è TWO_FA_MAX_ATTEMPTS: codici errati prima che la
	// sfida 2FA sia scartata (1–100).
	TwoFAMaxAttempts int
	// BcryptCost è BCRYPT_COST: costo delle password salvate (4–15).
	BcryptCost int
	// PortalURL è l'origine del portale dei servizi (PORTAL_URL); vuota se
	// l'istituto non ne ha uno.
	PortalURL string
}

func (c Config) withDefaults() (Config, error) {
	if c.LockoutMaxFailed == 0 {
		c.LockoutMaxFailed = DefaultLockoutMaxFailed
	}
	if c.LockoutDuration == 0 {
		c.LockoutDuration = DefaultLockoutDuration
	}
	if c.TwoFATTLMinutes == 0 {
		c.TwoFATTLMinutes = DefaultTwoFATTLMinutes
	}
	if c.TwoFAIssuer == "" {
		c.TwoFAIssuer = DefaultTwoFAIssuer
	}
	if c.TwoFAMaxAttempts == 0 {
		c.TwoFAMaxAttempts = DefaultTwoFAMaxAttempts
	}
	if c.BcryptCost == 0 {
		c.BcryptCost = auth.DefaultBcryptCost
	}
	switch {
	case c.LockoutMaxFailed < 1 || c.LockoutMaxFailed > 1000:
		return c, fmt.Errorf("authapi: LockoutMaxFailed=%d fuori da [1, 1000]", c.LockoutMaxFailed)
	case c.LockoutDuration < time.Minute || c.LockoutDuration > 7*24*time.Hour:
		return c, fmt.Errorf("authapi: LockoutDuration=%s fuori da [1m, 168h]", c.LockoutDuration)
	case c.TwoFATTLMinutes < 1 || c.TwoFATTLMinutes > 1440:
		return c, fmt.Errorf("authapi: TwoFATTLMinutes=%d fuori da [1, 1440]", c.TwoFATTLMinutes)
	case c.TwoFAMaxAttempts < 1 || c.TwoFAMaxAttempts > 100:
		return c, fmt.Errorf("authapi: TwoFAMaxAttempts=%d fuori da [1, 100]", c.TwoFAMaxAttempts)
	case c.BcryptCost < auth.MinBcryptCost || c.BcryptCost > auth.MaxBcryptCost:
		return c, fmt.Errorf("authapi: BcryptCost=%d fuori da [%d, %d]", c.BcryptCost, auth.MinBcryptCost, auth.MaxBcryptCost)
	}
	return c, nil
}

// Deps sono le dipendenze delle rotte.
type Deps struct {
	// Auth firma i token di sessione e quelli temporanei pre-2FA. Obbligatorio.
	Auth *auth.Service
	// Now è l'orologio per lastLogin, blocchi e scadenze; nil → time.Now.
	// L'orologio dei JWT è quello di Auth.
	Now func() time.Time
	// RequireAuth, se impostato, avvolge le rotte che richiedono il login
	// (GET/PATCH /me, POST /logout): di norma Auth.Authenticate(store). Se
	// nil, le rotte presuppongono che l'identità sia già nel contesto (messa
	// da un middleware a monte) e senza identità rispondono 401.
	RequireAuth func(http.Handler) http.Handler
	// Codes recapita il codice 2FA; nil → OutboxSender{} (riga in
	// mail_outbox per il worker).
	Codes CodeSender
	// Config: soglie di blocco e parametri 2FA; zero → default della 1.x.
	Config Config
	// Random genera codici 2FA e token; nil → crypto/rand.
	Random Random
	// PublicOrigin restituisce l'origine pubblica (schema://host[:porta])
	// dell'istituto della richiesta: è il FRONTEND_URL della 1.x per i link
	// delle mail e i redirect OAuth, e la base dei redirect URI OAuth. nil →
	// RequestOrigin (host della richiesta, già validato dal tenant resolver).
	PublicOrigin func(*http.Request) string
	// ClientIP restituisce l'IP del client (requestIp dei token di reset);
	// nil → RemoteAddr senza porta.
	ClientIP func(*http.Request) string
	// Location è il fuso delle date nelle mail quando l'istituto non ne
	// dichiara uno valido (INSTITUTION_TZ); nil → Europe/Rome.
	Location *time.Location
	// Photos salva le foto del profilo; nil → le rotte /me/photo non sono
	// montate (in attesa dello storage per istituto).
	Photos PhotoStore
	// OAuth configura l'accesso con Google e Microsoft (vedi oauth.go).
	OAuth OAuthDeps
	// Sleep attende il ritardo anti-enumerazione di forgot-password; nil →
	// attesa reale rispettando il contesto.
	Sleep func(ctx context.Context, d time.Duration)
}

// handler raccoglie le dipendenze risolte.
type handler struct {
	auth     *auth.Service
	now      func() time.Time
	codes    CodeSender
	cfg      Config
	random   Random
	protect  func(http.Handler) http.Handler
	origin   func(*http.Request) string
	clientIP func(*http.Request) string
	loc      *time.Location
	photos   PhotoStore
	oauth    *oauthHandler
	sleep    func(ctx context.Context, d time.Duration)
}

// Mux è ciò su cui Register monta le rotte: *http.ServeMux (test) oppure il
// Registrar di httpx.Router.Tenant, che le avvolge con tenant e DB.
type Mux interface {
	Handle(pattern string, handler http.Handler)
}

// Register monta le rotte su mux. Va chiamata all'avvio: con dipendenze non
// valide (Auth nil, Config fuori dai limiti della 1.x) va in panic.
func Register(mux Mux, deps Deps) {
	if deps.Auth == nil {
		panic("authapi: Deps.Auth è obbligatorio")
	}
	cfg, err := deps.Config.withDefaults()
	if err != nil {
		panic(err)
	}
	h := &handler{
		auth: deps.Auth, now: deps.Now, codes: deps.Codes, cfg: cfg, random: deps.Random,
		origin: deps.PublicOrigin, clientIP: deps.ClientIP, loc: deps.Location,
		photos: deps.Photos, sleep: deps.Sleep,
	}
	if h.now == nil {
		h.now = time.Now
	}
	if h.codes == nil {
		h.codes = OutboxSender{Now: h.now}
	}
	if h.random == nil {
		h.random = CryptoRandom{}
	}
	if h.origin == nil {
		h.origin = RequestOrigin
	}
	if h.clientIP == nil {
		h.clientIP = remoteIP
	}
	if h.loc == nil {
		h.loc = defaultLocation()
	}
	if h.sleep == nil {
		h.sleep = sleepContext
	}
	protect := deps.RequireAuth
	if protect == nil {
		protect = func(next http.Handler) http.Handler { return next }
	}
	h.protect = protect
	oh, err := newOAuthHandler(h, deps.OAuth)
	if err != nil {
		panic(err)
	}
	h.oauth = oh
	mux.Handle("POST /api/auth/login", apierror.Handler(h.login))
	mux.Handle("GET /api/auth/me", protect(apierror.Handler(h.getMe)))
	mux.Handle("PATCH /api/auth/me", protect(apierror.Handler(h.patchMe)))
	mux.Handle("POST /api/auth/logout", protect(apierror.Handler(h.logout)))
	mux.Handle("GET /api/auth/permissions", protect(apierror.Handler(h.getPermissions)))
	h.registerFlows(mux)
}

// clock restituisce l'istante corrente troncato al millisecondo: le date
// della 1.x (Date di JavaScript) hanno quella precisione, così i valori
// salvati e quelli serializzati coincidono.
func (h *handler) clock() time.Time {
	return h.now().UTC().Truncate(time.Millisecond)
}

// errNoTenantDB: manca la connessione all'istituto nel contesto, cioè un
// errore di composizione del server (diventa un 500 generico).
var errNoTenantDB = errors.New("authapi: nessun database dell'istituto nel contesto")

func queries(ctx context.Context) (*tenantdb.Queries, error) {
	q, ok := reqctx.Queries(ctx)
	if !ok {
		return nil, errNoTenantDB
	}
	return q, nil
}

// identity restituisce l'utente autenticato; senza identità 401 come
// requireRole della 1.x quando manca req.user.
func identity(r *http.Request) (auth.Identity, error) {
	id, ok := auth.IdentityFromContext(r.Context())
	if !ok {
		return auth.Identity{}, apierror.HTTP(http.StatusUnauthorized, "Non autenticato")
	}
	return id, nil
}

// writeJSON scrive v come res.status(n).json(v) di Express: stesso
// Content-Type, nessun escape HTML (JSON.stringify non lo fa), nessun a capo.
func writeJSON(w http.ResponseWriter, status int, v any) error {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return fmt.Errorf("authapi: serializzazione della risposta: %w", err)
	}
	body := bytes.TrimSuffix(buf.Bytes(), []byte("\n"))
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	w.WriteHeader(status)
	_, err := w.Write(body)
	return err
}
