// Package secheaders imposta gli header di sicurezza che la 1.x aggiunge a
// ogni risposta (backend/app.js): helmet 8 con la CSP di Cadenza,
// Reporting-Endpoints per i report CSP e Permissions-Policy.
//
// I valori sono gli stessi byte per byte di quelli della 1.x (verificati nel
// test di confronto). In produzione si aggiungono, come nella 1.x,
// Strict-Transport-Security (2 anni, sottodomini, preload) e la direttiva
// CSP upgrade-insecure-requests.
//
// Non portato di proposito: il CORS della 1.x (cors con credenziali e
// origine riflessa). Nella 2.0 la SPA è servita dallo stesso host
// dell'istituto, quindi le chiamate sono same-origin e il CORS non serve; un
// CORS che riflette l'origine con le credenziali aprirebbe le API di un
// istituto alle pagine di un altro.
package secheaders

import (
	"net/http"
	"strings"
)

// cspDirectives è la CSP della 1.x, nell'ordine in cui helmet la scrive.
var cspDirectives = []string{
	"default-src 'self'",
	"script-src 'self' 'wasm-unsafe-eval'",
	"style-src 'self' 'unsafe-inline' https://fonts.googleapis.com",
	"img-src 'self' data: blob: https://*.googleusercontent.com https://*.microsoftonline.com",
	"connect-src 'self'",
	"font-src 'self' data: https://fonts.gstatic.com",
	"frame-ancestors 'none'",
	"base-uri 'self'",
	"object-src 'none'",
	"form-action 'self'",
	"worker-src 'self' blob:",
	"manifest-src 'self'",
	"report-uri /api/csp-report",
	"report-to cadenza-csp",
}

// CSP restituisce la Content-Security-Policy della 1.x; in produzione con
// upgrade-insecure-requests.
func CSP(production bool) string {
	d := cspDirectives
	if production {
		d = append(d[:len(d):len(d)], "upgrade-insecure-requests")
	}
	return strings.Join(d, ";")
}

// PermissionsPolicy è la Permissions-Policy della 1.x: nessuna API potente,
// fullscreen e WebAuthn solo per il sito stesso.
const PermissionsPolicy = "accelerometer=(), autoplay=(), camera=(), display-capture=(), " +
	"encrypted-media=(), fullscreen=(self), geolocation=(), gyroscope=(), magnetometer=(), " +
	"microphone=(), midi=(), payment=(), picture-in-picture=(), publickey-credentials-get=(self), " +
	"screen-wake-lock=(), usb=(), xr-spatial-tracking=()"

// HSTS è Strict-Transport-Security della 1.x in produzione.
const HSTS = "max-age=63072000; includeSubDomains; preload"

// Options configura Middleware.
type Options struct {
	// Production aggiunge HSTS e upgrade-insecure-requests (NODE_ENV=production
	// nella 1.x, CADENZA_ENV=production qui).
	Production bool
}

// Headers restituisce gli header impostati da Middleware.
func Headers(opts Options) http.Header {
	h := http.Header{}
	h.Set("Content-Security-Policy", CSP(opts.Production))
	h.Set("Cross-Origin-Opener-Policy", "same-origin")
	h.Set("Cross-Origin-Resource-Policy", "same-origin")
	h.Set("Origin-Agent-Cluster", "?1")
	h.Set("Referrer-Policy", "no-referrer")
	if opts.Production {
		h.Set("Strict-Transport-Security", HSTS)
	}
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-DNS-Prefetch-Control", "off")
	h.Set("X-Download-Options", "noopen")
	h.Set("X-Frame-Options", "SAMEORIGIN")
	h.Set("X-Permitted-Cross-Domain-Policies", "none")
	h.Set("X-XSS-Protection", "0")
	h.Set("Reporting-Endpoints", `cadenza-csp="/api/csp-report"`)
	h.Set("Permissions-Policy", PermissionsPolicy)
	return h
}

// Middleware imposta gli header prima dell'handler, così valgono per ogni
// risposta: errori, 404/405 e 500 dopo un panic compresi. Va montato
// all'esterno di tutto (vedi httpx.Middlewares.Outer).
func Middleware(opts Options) func(http.Handler) http.Handler {
	fixed := Headers(opts)
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h := w.Header()
			for k, v := range fixed {
				h[k] = []string{v[0]}
			}
			next.ServeHTTP(w, r)
		})
	}
}
