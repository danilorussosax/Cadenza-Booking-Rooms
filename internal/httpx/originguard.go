package httpx

import (
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/httpx/clientip"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/tenancy"
)

// Risposta dell'origin guard, identica alla 1.x.
const msgOriginForbidden = "Origine della richiesta non autorizzata"

// originExemptPrefixes sono i percorsi chiamati da server, non da browser
// (webhook senza Origin), e i report CSP che il browser invia da un
// contesto interno.
var originExemptPrefixes = []string{"/api/messaging/", "/api/csp-report"}

// devLocalhost è l'eccezione di sviluppo della 1.x: qualunque porta di
// localhost o 127.0.0.1 (il dev server di Vite).
var devLocalhost = regexp.MustCompile(`(?i)^https?://(localhost|127\.0\.0\.1)(:\d+)?$`)

// OriginGuardOptions configura OriginGuard.
type OriginGuardOptions struct {
	// Domain è il dominio base degli istituti (obbligatorio): l'origine
	// canonica di un istituto è https://<slug>.<dominio>.
	Domain tenancy.Domain
	// Production restringe le origini canoniche a https sulla porta
	// predefinita e toglie l'eccezione per localhost.
	Production bool
	// ExtraOrigins sono origini esatte ammesse per ogni istituto (l'analogo
	// di FRONTEND_URL della 1.x), per esempio un frontend su un altro host.
	ExtraOrigins []string
	// TrustProxy fa leggere il protocollo da X-Forwarded-Proto per il
	// confronto same-origin (trust proxy di Express).
	TrustProxy bool
	// ClientIP e Logger servono al log delle richieste bloccate.
	ClientIP func(*http.Request) string
	Logger   *slog.Logger
	// Disabled lascia passare tutto (la 1.x salta il controllo con
	// NODE_ENV=test): per E2E e test di contratto, mai in produzione.
	Disabled bool
}

// OriginGuard replica originGuard della 1.x (protezione CSRF per il modello
// con token Bearer): i metodi che modificano (tutto tranne GET, HEAD,
// OPTIONS) devono arrivare con un Origin, o in mancanza un Referer, ammesso;
// altrimenti 403 {"error":"Origine della richiesta non autorizzata",
// "code":"ORIGIN_FORBIDDEN"}. Sono esenti i webhook (/api/messaging/) e i
// report CSP (/api/csp-report).
//
// Origini ammesse in multi-tenant:
//
//  1. same-origin come nella 1.x: <protocollo>://<Host della richiesta>;
//  2. l'origine canonica dell'istituto della richiesta: l'host dell'Origin
//     deve risolversi, con le regole di tenancy, allo STESSO istituto (stesso
//     slug); in produzione solo https sulla porta predefinita. Copre il TLS
//     terminato dal proxy, dove il processo vede http;
//  3. ExtraOrigins, uguali per tutti gli istituti;
//  4. fuori produzione, localhost e 127.0.0.1 su qualunque porta.
//
// Un'origine di un altro istituto (altro.cadenza.it verso monopoli.cadenza.it)
// non è mai ammessa: è un sito diverso anche se condivide il dominio base.
// Per la regola 2 serve il tenant nel contesto: il middleware va montato
// dopo tenancy.Resolve.
func OriginGuard(opts OriginGuardOptions) Middleware {
	if opts.Disabled {
		return func(next http.Handler) http.Handler { return next }
	}
	if opts.Domain.IsZero() {
		panic("httpx: OriginGuard senza dominio base")
	}
	log := opts.Logger
	if log == nil {
		log = slog.Default()
	}
	log = log.With("component", "originguard")
	ipOf := opts.ClientIP
	if ipOf == nil {
		ipOf = clientip.Remote
	}
	extra := map[string]bool{}
	for _, o := range opts.ExtraOrigins {
		if n := normalizeOrigin(o); n != "" {
			extra[n] = true
		}
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.Method {
			case http.MethodGet, http.MethodHead, http.MethodOptions:
				next.ServeHTTP(w, r)
				return
			}
			path := r.URL.EscapedPath()
			for _, p := range originExemptPrefixes {
				if strings.HasPrefix(path, p) {
					next.ServeHTTP(w, r)
					return
				}
			}
			origin := normalizeOrigin(r.Header.Get("Origin"))
			if origin == "" {
				origin = normalizeOrigin(r.Header.Get("Referer"))
			}
			if origin != "" && (extra[origin] || origin == sameOrigin(r, opts.TrustProxy) ||
				tenantOrigin(r, origin, opts) || (!opts.Production && devLocalhost.MatchString(origin))) {
				next.ServeHTTP(w, r)
				return
			}
			log.WarnContext(r.Context(), "origin guard: request blocked",
				"ip", ipOf(r), "method", r.Method, "path", r.URL.RequestURI(),
				"origin", r.Header.Get("Origin"), "referer", r.Header.Get("Referer"),
				"requestId", RequestIDFromContext(r.Context()))
			apierror.Write(w, apierror.New(apierror.CodeOriginForbidden, msgOriginForbidden,
				apierror.WithStatus(http.StatusForbidden)))
		})
	}
}

// normalizeOrigin è normalizeOrigin della 1.x (new URL(value) →
// protocollo//host): schema e host in minuscolo, porta predefinita tolta;
// "" se il valore non è un URL assoluto con host.
func normalizeOrigin(v string) string {
	if v == "" {
		return ""
	}
	u, err := url.Parse(strings.TrimSpace(v))
	if err != nil || u.Scheme == "" || u.Host == "" {
		return ""
	}
	scheme := strings.ToLower(u.Scheme)
	return scheme + "://" + canonicalHost(scheme, u.Host)
}

// canonicalHost abbassa l'host e toglie la porta predefinita dello schema.
func canonicalHost(scheme, host string) string {
	host = strings.ToLower(host)
	switch {
	case scheme == "http" && strings.HasSuffix(host, ":80"):
		return strings.TrimSuffix(host, ":80")
	case scheme == "https" && strings.HasSuffix(host, ":443"):
		return strings.TrimSuffix(host, ":443")
	}
	return host
}

// sameOrigin è l'origine attesa dalla 1.x: req.protocol + "://" + Host.
func sameOrigin(r *http.Request, trustProxy bool) string {
	if r.Host == "" {
		return ""
	}
	proto := "http"
	if r.TLS != nil {
		proto = "https"
	}
	if trustProxy {
		if fp := r.Header.Get("X-Forwarded-Proto"); fp != "" {
			first, _, _ := strings.Cut(fp, ",")
			proto = strings.ToLower(strings.TrimSpace(first))
		}
	}
	return proto + "://" + canonicalHost(proto, r.Host)
}

// tenantOrigin dice se origin è un'origine dell'istituto della richiesta.
func tenantOrigin(r *http.Request, origin string, opts OriginGuardOptions) bool {
	t, ok := tenancy.FromContext(r.Context())
	if !ok {
		return false
	}
	scheme, host, _ := strings.Cut(origin, "://")
	switch {
	case scheme == "https":
	case scheme == "http" && !opts.Production:
	default:
		return false
	}
	if opts.Production && strings.Contains(host, ":") {
		return false // porta non predefinita
	}
	slug, err := opts.Domain.SlugFromHost(host)
	return err == nil && slug == t.Slug()
}
