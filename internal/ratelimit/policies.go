package ratelimit

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
)

// Chiavi di configurazione (stessi nomi della 1.x).
const (
	// EnvAPIPerMin è RATE_LIMIT_API_PER_MIN: richieste al minuto per IP del
	// limiter di default su /api (10–10000, default 300).
	EnvAPIPerMin = "RATE_LIMIT_API_PER_MIN"
	// EnvDisable è DISABLE_RATE_LIMIT=true: nessun limite. Nella 1.x i
	// limiter sono spenti con NODE_ENV=test; qui serve agli E2E e ai test di
	// contratto, ed è vietato in produzione.
	EnvDisable = "DISABLE_RATE_LIMIT"
)

// DefaultAPIPerMin è il default di RATE_LIMIT_API_PER_MIN.
const DefaultAPIPerMin = 300

// Config è la configurazione dei limiter.
type Config struct {
	APIPerMin int
	Disabled  bool
}

// LoadConfig legge la configurazione con la politica di internal/config:
// assente o vuota → default; presente ma non valida → errore.
func LoadConfig(getenv func(string) string, production bool) (Config, error) {
	c := Config{APIPerMin: DefaultAPIPerMin}
	var errs []error
	if v := getenv(EnvAPIPerMin); v != "" {
		n, err := strconv.Atoi(v)
		switch {
		case err != nil:
			errs = append(errs, fmt.Errorf("config: %s: %q non è un intero", EnvAPIPerMin, v))
		case n < 10:
			errs = append(errs, fmt.Errorf("config: %s: %d < minimo 10", EnvAPIPerMin, n))
		case n > 10000:
			errs = append(errs, fmt.Errorf("config: %s: %d > massimo 10000", EnvAPIPerMin, n))
		default:
			c.APIPerMin = n
		}
	}
	switch v := getenv(EnvDisable); v {
	case "", "false":
	case "true":
		if production {
			errs = append(errs, fmt.Errorf("config: %s: non ammesso in produzione", EnvDisable))
		} else {
			c.Disabled = true
		}
	default:
		errs = append(errs, fmt.Errorf("config: %s: %q non è true/false", EnvDisable, v))
	}
	return c, errors.Join(errs...)
}

// Set sono i limiter della 1.x (middleware/rateLimit.js e il limiter di
// routes/cspReport.js), con le stesse soglie e finestre.
type Set struct {
	// APIDefault: RATE_LIMIT_API_PER_MIN richieste / 1 min / IP su tutte le
	// rotte /api.
	APIDefault *Limiter
	// Login: 5 / 15 min / IP.
	Login *Limiter
	// Register: 3 / 30 min / IP.
	Register *Limiter
	// GDPR (export, richiesta di cancellazione): 3 / 24 h / utente.
	GDPR *Limiter
	// TFAVerify: 10 / 15 min per utente del token pre-2FA, altrimenti IP.
	TFAVerify *Limiter
	// TFAResend: 5 / 15 min, stessa chiave di TFAVerify.
	TFAResend *Limiter
	// ICal: 30 / 1 h / IP.
	ICal *Limiter
	// RecurringBooking: 5 / 1 h / utente.
	RecurringBooking *Limiter
	// PasswordResetRequest: 3 / 30 min / IP.
	PasswordResetRequest *Limiter
	// PasswordResetConfirm: 10 / 15 min / IP.
	PasswordResetConfirm *Limiter
	// CSPReport: 60 / 1 min / IP, header draft-6 e risposta predefinita di
	// express-rate-limit. Nella 1.x usa la memoria del processo; qui
	// l'archivio comune.
	CSPReport *Limiter
}

// NewSet crea tutti i limiter. tokens verifica il token pre-2FA delle chiavi
// dei limiter 2FA (obbligatorio).
func NewSet(cfg Config, tokens *auth.Tokens, o Options) (*Set, error) {
	if tokens == nil {
		return nil, errors.New("ratelimit: NewSet senza auth.Tokens")
	}
	if cfg.APIPerMin == 0 {
		cfg.APIPerMin = DefaultAPIPerMin
	}
	o.Disabled = o.Disabled || cfg.Disabled
	tfa := TFAKey(tokens)
	s := &Set{}
	var errs []error
	add := func(dst **Limiter, p Policy) {
		l, err := New(p, o)
		errs = append(errs, err)
		*dst = l
	}
	add(&s.APIDefault, Policy{Name: "apiDefaultLimiter", Limit: cfg.APIPerMin, Window: time.Minute, Hint: "api_default"})
	add(&s.Login, Policy{Name: "loginLimiter", Limit: 5, Window: 15 * time.Minute, Hint: "auth_login"})
	add(&s.Register, Policy{Name: "registerLimiter", Limit: 3, Window: 30 * time.Minute, Hint: "auth_register"})
	add(&s.GDPR, Policy{Name: "gdprLimiter", Limit: 3, Window: 24 * time.Hour, Key: UserOrIP, Hint: "gdpr"})
	add(&s.TFAVerify, Policy{Name: "tfaVerifyLimiter", Limit: 10, Window: 15 * time.Minute, Key: tfa, Hint: "auth_2fa_verify"})
	add(&s.TFAResend, Policy{Name: "tfaResendLimiter", Limit: 5, Window: 15 * time.Minute, Key: tfa, Hint: "auth_2fa_resend"})
	add(&s.ICal, Policy{Name: "icalLimiter", Limit: 30, Window: time.Hour, Hint: "ical"})
	add(&s.RecurringBooking, Policy{Name: "recurringBookingLimiter", Limit: 5, Window: time.Hour, Key: UserOrIP, Hint: "recurring_booking"})
	add(&s.PasswordResetRequest, Policy{Name: "passwordResetRequestLimiter", Limit: 3, Window: 30 * time.Minute, Hint: "auth_password_reset_request"})
	add(&s.PasswordResetConfirm, Policy{Name: "passwordResetConfirmLimiter", Limit: 10, Window: 15 * time.Minute, Hint: "auth_password_reset_confirm"})
	add(&s.CSPReport, Policy{Name: "cspReportLimiter", Limit: 60, Window: time.Minute, Headers: Draft6, PlainResponse: true, Hint: "csp_report"})
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	return s, nil
}

// Routes restituisce i limiter da applicare per rotta, con i pattern delle
// rotte della 1.x. Valgono per le rotte dove la 1.x mette il limiter prima
// dell'autenticazione (o senza autenticazione): si montano attorno
// all'handler intero (httpx.WithRoutes). I limiter per utente (GDPR,
// RecurringBooking) non sono qui: vanno montati dai pacchetti API dopo
// l'autenticazione, come nella 1.x.
func (s *Set) Routes() map[string]func(http.Handler) http.Handler {
	return map[string]func(http.Handler) http.Handler{
		"POST /api/auth/login":                           s.Login.Middleware,
		"POST /api/auth/register":                        s.Register.Middleware,
		"POST /api/auth/2fa/verify":                      s.TFAVerify.Middleware,
		"POST /api/auth/2fa/resend":                      s.TFAResend.Middleware,
		"POST /api/auth/2fa/setup":                       s.TFAResend.Middleware,
		"POST /api/auth/2fa/recovery":                    s.TFAVerify.Middleware,
		"POST /api/auth/2fa/disable":                     s.TFAVerify.Middleware,
		"POST /api/auth/forgot-password":                 s.PasswordResetRequest.Middleware,
		"POST /api/auth/reset-password":                  s.PasswordResetConfirm.Middleware,
		"GET /api/auth/reset-password/{token}/validate":  s.PasswordResetConfirm.Middleware,
		"GET /api/bookings/ical":                         s.ICal.Middleware,
		"POST /api/csp-report":                           s.CSPReport.Middleware,
		"POST /api/csp-report/{$}":                       s.CSPReport.Middleware,
		"GET /api/auth/reset-password/{token}/validate/": s.PasswordResetConfirm.Middleware,
	}
}

// TFAKey è tfaKey della 1.x: "tfa-u:<id>" se il body porta un tempToken
// pre-2FA valido (chi ruota gli IP non aggira il limite per utente),
// altrimenti l'IP.
func TFAKey(tokens *auth.Tokens) KeyFunc {
	return func(r *http.Request, ip string) string {
		if t := bodyString(r, "tempToken"); t != "" {
			if c, err := tokens.VerifyPre2FA(t); err == nil {
				return "tfa-u:" + strconv.FormatInt(c.UserID, 10)
			}
		}
		return IPKey(ip)
	}
}

// maxPeek è il body più grande letto per la chiave (il limite di express.json).
const maxPeek = 2 << 20

// bodyString legge il campo stringa field dal body JSON o urlencoded senza
// consumarlo: l'handler ritrova il body intero.
func bodyString(r *http.Request, field string) string {
	if r.Body == nil || r.Body == http.NoBody {
		return ""
	}
	mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if mt != "application/json" && mt != "application/x-www-form-urlencoded" {
		return ""
	}
	buf, err := io.ReadAll(io.LimitReader(r.Body, maxPeek+1))
	r.Body = struct {
		io.Reader
		io.Closer
	}{io.MultiReader(bytes.NewReader(buf), r.Body), r.Body}
	if err != nil || len(buf) > maxPeek {
		return ""
	}
	if mt == "application/x-www-form-urlencoded" {
		vals, _ := url.ParseQuery(string(buf))
		if vs := vals[field]; len(vs) == 1 { // più valori: un array, non una stringa
			return vs[0]
		}
		return ""
	}
	var body map[string]json.RawMessage
	if json.Unmarshal(buf, &body) != nil {
		return ""
	}
	var s string
	if json.Unmarshal(body[field], &s) != nil {
		return ""
	}
	return s
}
