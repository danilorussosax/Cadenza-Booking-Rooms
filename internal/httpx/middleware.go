package httpx

import (
	"context"
	"mime"
	"net/http"
	"uuid"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
)

// Middlewares sono i middleware trasversali da inserire nelle catene dello
// Stack, nei tre punti in cui la 1.x li applica a tutte le richieste /api
// (backend/app.js). Ogni lista si applica nell'ordine dato: il primo
// elemento è il più esterno.
type Middlewares struct {
	// Outer avvolge l'handler intero del Router, sonde e 404/405 compresi:
	// request id, header di sicurezza, limite del body.
	Outer []Middleware
	// Tenant sta dopo la risoluzione del tenant e prima della connessione al
	// database (controlli che non hanno bisogno del DB).
	Tenant []Middleware
	// TenantDB sta dopo la connessione al database dell'istituto e prima
	// dell'handler (e dell'autenticazione delle rotte): rate limiting di
	// default, origin guard e audit, nello stesso ordine della 1.x.
	TenantDB []Middleware
}

// Chain compone i middleware: Chain(a, b)(h) = a(b(h)).
func Chain(mws ...Middleware) Middleware {
	return func(h http.Handler) http.Handler {
		for i := len(mws) - 1; i >= 0; i-- {
			if mws[i] != nil {
				h = mws[i](h)
			}
		}
		return h
	}
}

// WithRoutes restituisce un Registrar che avvolge le rotte indicate con il
// loro middleware (per pattern esatto, come lo scrivono i pacchetti API) e
// lascia le altre invariate. Serve a mettere i limiter della 1.x sulle rotte
// di login, registrazione, 2FA, … senza toccare i pacchetti che le
// registrano. Il middleware sta dentro la catena del tenant e fuori
// dall'autenticazione della rotta.
func WithRoutes(reg Registrar, routes map[string]Middleware) Registrar {
	return routeRegistrar{reg: reg, routes: routes}
}

type routeRegistrar struct {
	reg    Registrar
	routes map[string]Middleware
}

func (r routeRegistrar) Handle(pattern string, h http.Handler) {
	if mw, ok := r.routes[pattern]; ok && mw != nil {
		h = mw(h)
	}
	r.reg.Handle(pattern, h)
}

// ---------------------------------------------------------------------------
// Request id
// ---------------------------------------------------------------------------

// HeaderRequestID è l'header dell'id di correlazione, come nella 1.x.
const HeaderRequestID = "X-Request-Id"

type requestIDKey struct{}

// RequestIDFromContext restituisce l'id della richiesta messo da RequestID.
func RequestIDFromContext(ctx context.Context) string {
	id, _ := ctx.Value(requestIDKey{}).(string)
	return id
}

// RequestID riprende X-Request-Id dalla richiesta o ne genera uno (UUID v4),
// lo rimanda nella risposta e lo mette nel contesto, come la 1.x. Un id in
// ingresso è accettato solo se breve (≤ 128) e fatto di caratteri sicuri per
// i log; altrimenti se ne genera uno nuovo (la 1.x lo riprende così com'è).
func RequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get(HeaderRequestID)
		if !validRequestID(id) {
			id = uuid.NewV4().String()
		}
		w.Header().Set(HeaderRequestID, id)
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), requestIDKey{}, id)))
	})
}

func validRequestID(s string) bool {
	if s == "" || len(s) > 128 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		ok := c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' ||
			c == '-' || c == '_' || c == '.' || c == ':'
		if !ok {
			return false
		}
	}
	return true
}

// ---------------------------------------------------------------------------
// Limite del body
// ---------------------------------------------------------------------------

// Limiti dei body parser della 1.x.
const (
	// MaxJSONBody è il limit '2mb' di express.json.
	MaxJSONBody = 2 << 20
	// MaxFormBody è il limite predefinito di express.urlencoded (100 KB).
	MaxFormBody = 100 << 10
)

// BodyLimit limita i body JSON (jsonLimit) e urlencoded (formLimit) come i
// body parser globali della 1.x: un Content-Length oltre il limite riceve
// subito 413; senza Content-Length (chunked) la lettura si interrompe al
// limite con *http.MaxBytesError, che gli handler (apierror) rendono 413.
// Gli altri tipi (upload multipart) non sono toccati: nella 1.x li limitano
// le singole rotte. Un limite ≤ 0 disattiva quel tipo.
func BodyLimit(jsonLimit, formLimit int64) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Body == nil || r.Body == http.NoBody {
				next.ServeHTTP(w, r)
				return
			}
			mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
			var limit int64
			switch mt {
			case "application/json":
				limit = jsonLimit
			case "application/x-www-form-urlencoded":
				limit = formLimit
			}
			if limit <= 0 {
				next.ServeHTTP(w, r)
				return
			}
			if r.ContentLength > limit {
				apierror.Write(w, &http.MaxBytesError{Limit: limit})
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, limit)
			next.ServeHTTP(w, r)
		})
	}
}
