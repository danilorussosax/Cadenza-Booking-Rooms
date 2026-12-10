package httpx

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/audit"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/httpx/clientip"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/ratelimit"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/secheaders"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/tenancy"
)

// Variabili d'ambiente dei middleware trasversali (oltre a quelle di
// ratelimit.LoadConfig: RATE_LIMIT_API_PER_MIN, DISABLE_RATE_LIMIT).
const (
	// EnvTrustProxy (true/false): IP del client da X-Forwarded-For e
	// protocollo da X-Forwarded-Proto. Default: true in produzione, false
	// altrimenti, come "trust proxy" della 1.x.
	EnvTrustProxy = "TRUST_PROXY"
	// EnvExtraOrigins: origini in più ammesse dall'origin guard, separate da
	// virgole (l'analogo di FRONTEND_URL della 1.x). Default nessuna.
	EnvExtraOrigins = "ORIGIN_GUARD_EXTRA_ORIGINS"
	// EnvDisableOriginGuard=true spegne l'origin guard (E2E e test di
	// contratto, che non mandano Origin). Vietato in produzione.
	EnvDisableOriginGuard = "DISABLE_ORIGIN_GUARD"
)

// SecurityConfig è la configurazione dei middleware trasversali.
type SecurityConfig struct {
	Production     bool
	TrustProxy     bool
	ExtraOrigins   []string
	OriginGuardOff bool
	RateLimit      ratelimit.Config
}

// LoadSecurityConfig legge la configurazione con la politica di
// internal/config: assente o vuota → default; non valida → errore.
func LoadSecurityConfig(getenv func(string) string, production bool) (SecurityConfig, error) {
	c := SecurityConfig{Production: production, TrustProxy: production}
	var errs []error
	boolVar := func(name string, dst *bool) {
		switch v := getenv(name); v {
		case "":
		case "true":
			*dst = true
		case "false":
			*dst = false
		default:
			errs = append(errs, fmt.Errorf("config: %s: %q non è true/false", name, v))
		}
	}
	boolVar(EnvTrustProxy, &c.TrustProxy)
	boolVar(EnvDisableOriginGuard, &c.OriginGuardOff)
	if c.OriginGuardOff && production {
		errs = append(errs, fmt.Errorf("config: %s: non ammesso in produzione", EnvDisableOriginGuard))
		c.OriginGuardOff = false
	}
	if v := getenv(EnvExtraOrigins); v != "" {
		for _, o := range strings.Split(v, ",") {
			o = strings.TrimSpace(o)
			if o == "" {
				continue
			}
			if normalizeOrigin(o) == "" {
				errs = append(errs, fmt.Errorf("config: %s: %q non è un'origine (schema://host[:porta])", EnvExtraOrigins, o))
				continue
			}
			c.ExtraOrigins = append(c.ExtraOrigins, o)
		}
	}
	rl, err := ratelimit.LoadConfig(getenv, production)
	errs = append(errs, err)
	c.RateLimit = rl
	return c, errors.Join(errs...)
}

// SecurityDeps sono le dipendenze di NewSecurity.
type SecurityDeps struct {
	// Domain è il dominio base degli istituti (origin guard). Obbligatorio.
	Domain tenancy.Domain
	// Tokens verifica il token pre-2FA nelle chiavi dei limiter 2FA.
	// Obbligatorio (auth.Service.Tokens).
	Tokens *auth.Tokens
	// RateStore conserva i contatori; nil → ratelimit.PGStore (tabella
	// rate_limit_buckets del database dell'istituto).
	RateStore ratelimit.Store
	// Logger; nil → slog.Default().
	Logger *slog.Logger
}

// Security raccoglie i middleware trasversali della 1.x già configurati.
type Security struct {
	// Middlewares va in Options.Middlewares dello Stack.
	Middlewares Middlewares
	// Routes sono i limiter per rotta (login, registrazione, 2FA, reset
	// password, iCal, report CSP), da applicare con WithRoutes.
	Routes map[string]Middleware
	// Limiters dà accesso ai singoli limiter, per quelli che i pacchetti API
	// montano dopo l'autenticazione (GDPR, prenotazioni ricorrenti).
	Limiters *ratelimit.Set
	// ClientIP è il risolutore dell'IP condiviso da audit, limiter e log.
	ClientIP func(*http.Request) string
}

// NewSecurity compone i middleware trasversali nell'ordine della 1.x
// (backend/app.js):
//
//	Outer:    RequestID → header di sicurezza (helmet, CSP, Permissions-Policy) → limite del body
//	TenantDB: rate limit di default /api → origin guard → audit
//
// Il rate limit e l'audit usano il database dell'istituto, quindi stanno
// dopo la connessione al DB; l'origin guard sta dopo il limiter come nella
// 1.x (una richiesta bloccata conta e porta gli header RateLimit).
func NewSecurity(cfg SecurityConfig, deps SecurityDeps) (*Security, error) {
	if deps.Domain.IsZero() {
		return nil, errors.New("httpx: NewSecurity senza dominio base")
	}
	if deps.Tokens == nil {
		return nil, errors.New("httpx: NewSecurity senza auth.Tokens")
	}
	log := deps.Logger
	if log == nil {
		log = slog.Default()
	}
	store := deps.RateStore
	if store == nil {
		store = ratelimit.PGStore{}
	}
	ip := clientip.Resolver{TrustProxy: cfg.TrustProxy}.IP
	limiters, err := ratelimit.NewSet(cfg.RateLimit, deps.Tokens, ratelimit.Options{
		Store:    store,
		ClientIP: ip,
		Logger:   log,
	})
	if err != nil {
		return nil, err
	}
	routes := map[string]Middleware{}
	for p, mw := range limiters.Routes() {
		routes[p] = mw
	}
	return &Security{
		Middlewares: Middlewares{
			Outer: []Middleware{
				RequestID,
				secheaders.Middleware(secheaders.Options{Production: cfg.Production}),
				BodyLimit(MaxJSONBody, MaxFormBody),
			},
			TenantDB: []Middleware{
				limiters.APIDefault.Middleware,
				OriginGuard(OriginGuardOptions{
					Domain:       deps.Domain,
					Production:   cfg.Production,
					ExtraOrigins: cfg.ExtraOrigins,
					TrustProxy:   cfg.TrustProxy,
					ClientIP:     ip,
					Logger:       log,
					Disabled:     cfg.OriginGuardOff,
				}),
				audit.Middleware(audit.Options{ClientIP: ip, Logger: log}),
			},
		},
		Routes:   routes,
		Limiters: limiters,
		ClientIP: ip,
	}, nil
}
