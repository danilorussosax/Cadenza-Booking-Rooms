// Package ratelimit limita le richieste come backend/middleware/rateLimit.js
// della 1.x (express-rate-limit 8): finestre fisse per chiave, stesse
// soglie, stessi nomi dei limiter (prefissi delle chiavi), stesse risposte
// 429 e stessi header.
//
//   - Header draft-7 a ogni richiesta contata: "RateLimit-Policy: 300;w=60"
//     e "RateLimit: limit=300, remaining=299, reset=60" (reset = secondi
//     alla fine della finestra).
//   - Oltre il limite: 429 {"error":"Troppe richieste, riprova più tardi",
//     "code":"RATE_LIMITED","retryAfter":N} con "Retry-After: N", dove N è
//     la durata intera della finestra (come buildHandler della 1.x, non il
//     tempo che manca).
//   - Chiave predefinita: l'IP del client con gli IPv6 raggruppati per /56
//     (ipKeyGenerator); alcuni limiter usano l'utente.
//
// L'archivio (Store) è PGStore: la tabella rate_limit_buckets del database
// dell'istituto, come PgRateLimitStore. Un'interfaccia permette di passare a
// Valkey.
//
// Differenza voluta: se l'archivio fallisce la richiesta passa (e l'errore
// va nel log). express-rate-limit, senza passOnStoreError, risponde 500.
package ratelimit

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/httpx/clientip"
)

// Messaggio e codice del 429 della 1.x.
const (
	MsgRateLimited = "Troppe richieste, riprova più tardi"
	// MsgDefault è il messaggio predefinito di express-rate-limit, usato dal
	// limiter dei report CSP che non ha un handler proprio.
	MsgDefault = "Too many requests, please try again later."
)

// KeyFunc ricava la chiave di una richiesta; ip è l'IP del client.
type KeyFunc func(r *http.Request, ip string) string

// HeaderStyle è la versione degli header RateLimit.
type HeaderStyle uint8

// Versioni degli header (standardHeaders di express-rate-limit).
const (
	Draft7 HeaderStyle = iota // RateLimit-Policy + RateLimit (default della 1.x)
	Draft6                    // RateLimit-Policy, -Limit, -Remaining, -Reset
)

// Policy descrive un limiter.
type Policy struct {
	// Name è il nome del limiter della 1.x, usato come prefisso delle chiavi
	// nell'archivio ("loginLimiter", …): con PGStore le chiavi coincidono
	// con quelle della 1.x.
	Name string
	// Limit è il numero di richieste ammesse per finestra.
	Limit int
	// Window è la durata della finestra.
	Window time.Duration
	// Key ricava la chiave; nil → IPKey.
	Key KeyFunc
	// Hint compare nel log dei 429.
	Hint string
	// Headers è la versione degli header (Draft7 se zero).
	Headers HeaderStyle
	// PlainResponse usa la risposta predefinita di express-rate-limit
	// (testo MsgDefault, Retry-After = secondi rimanenti) invece del 429
	// JSON RATE_LIMITED.
	PlainResponse bool
}

// Options sono le dipendenze comuni dei limiter.
type Options struct {
	// Store conserva i contatori (obbligatorio).
	Store Store
	// ClientIP dà l'IP del client; nil → clientip.Remote (nessun proxy).
	ClientIP func(*http.Request) string
	// Logger; nil → slog.Default().
	Logger *slog.Logger
	// Now è l'orologio per i secondi al reset; nil → time.Now.
	Now func() time.Time
	// Disabled lascia passare tutto senza contare (DISABLE_RATE_LIMIT).
	Disabled bool
}

// Limiter applica una Policy.
type Limiter struct {
	p   Policy
	o   Options
	log *slog.Logger
}

// New crea un limiter. Gli errori sono di configurazione, all'avvio.
func New(p Policy, o Options) (*Limiter, error) {
	switch {
	case p.Name == "":
		return nil, fmt.Errorf("ratelimit: nome del limiter mancante")
	case p.Limit < 1:
		return nil, fmt.Errorf("ratelimit: %s: limite %d non valido", p.Name, p.Limit)
	case p.Window < time.Second:
		return nil, fmt.Errorf("ratelimit: %s: finestra %s troppo breve", p.Name, p.Window)
	case o.Store == nil && !o.Disabled:
		return nil, fmt.Errorf("ratelimit: %s: archivio mancante", p.Name)
	}
	if p.Key == nil {
		p.Key = IPOnly
	}
	if o.ClientIP == nil {
		o.ClientIP = clientip.Remote
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	log := o.Logger
	if log == nil {
		log = slog.Default()
	}
	return &Limiter{p: p, o: o, log: log.With("component", "ratelimit", "limiter", p.Name)}, nil
}

// Policy restituisce la policy del limiter.
func (l *Limiter) Policy() Policy { return l.p }

// Middleware conta la richiesta e risponde 429 oltre il limite.
func (l *Limiter) Middleware(next http.Handler) http.Handler {
	if l.o.Disabled {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip := l.o.ClientIP(r)
		key := l.p.Key(r, ip)
		res, err := l.o.Store.Increment(r.Context(), l.p.Name+":"+key, l.p.Window)
		if err != nil {
			l.log.ErrorContext(r.Context(), "archivio del rate limiting in errore: richiesta lasciata passare", "err", err)
			next.ServeHTTP(w, r)
			return
		}
		reset := l.resetSeconds(res.ResetAt)
		l.setHeaders(w.Header(), res.Hits, reset)
		if res.Hits > l.p.Limit {
			l.reject(w, r, ip, reset)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// resetSeconds sono i secondi interi (per eccesso) alla fine della finestra,
// mai negativi (getResetSeconds).
func (l *Limiter) resetSeconds(resetAt time.Time) int {
	ms := resetAt.Sub(l.o.Now()).Milliseconds()
	return max(0, int(math.Ceil(float64(ms)/1000)))
}

func (l *Limiter) windowSeconds() int {
	return int(math.Ceil(float64(l.p.Window.Milliseconds()) / 1000))
}

func (l *Limiter) setHeaders(h http.Header, hits, reset int) {
	remaining := max(l.p.Limit-hits, 0)
	h.Set("RateLimit-Policy", strconv.Itoa(l.p.Limit)+";w="+strconv.Itoa(l.windowSeconds()))
	switch l.p.Headers {
	case Draft6:
		h.Set("RateLimit-Limit", strconv.Itoa(l.p.Limit))
		h.Set("RateLimit-Remaining", strconv.Itoa(remaining))
		h.Set("RateLimit-Reset", strconv.Itoa(reset))
	default:
		h.Set("RateLimit", fmt.Sprintf("limit=%d, remaining=%d, reset=%d", l.p.Limit, remaining, reset))
	}
}

func (l *Limiter) reject(w http.ResponseWriter, r *http.Request, ip string, reset int) {
	if l.p.PlainResponse {
		// Handler predefinito di express-rate-limit: Retry-After = secondi
		// rimanenti, corpo testo con res.send.
		w.Header().Set("Retry-After", strconv.Itoa(reset))
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(MsgDefault))
		return
	}
	retryAfter := l.windowSeconds()
	w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
	l.log.WarnContext(r.Context(), "rate limit exceeded", "ip", ip, "path", r.URL.RequestURI(), "hint", l.p.Hint)
	apierror.Write(w, apierror.New(apierror.CodeRateLimited, MsgRateLimited,
		apierror.WithStatus(http.StatusTooManyRequests),
		apierror.WithExtra("retryAfter", retryAfter)))
}

// Reset azzera il contatore di una chiave (resetKey della 1.x).
func (l *Limiter) Reset(ctx context.Context, key string) error {
	if l.o.Store == nil {
		return nil
	}
	return l.o.Store.Reset(ctx, l.p.Name+":"+key)
}

// ---------------------------------------------------------------------------
// Chiavi
// ---------------------------------------------------------------------------

// IPKey è ipKeyGenerator di express-rate-limit: un IPv4 (anche mappato in
// IPv6, ::ffff:1.2.3.4) resta com'è; un IPv6 diventa la sua rete /56
// ("2001:db8:abcd:1200::/56"), perché un singolo utente IPv6 dispone di
// solito di un'intera sottorete. Ciò che non è un IP resta invariato.
func IPKey(ip string) string {
	if !strings.Contains(ip, ":") {
		return ip
	}
	addr, err := netip.ParseAddr(ip)
	if err != nil {
		return ip
	}
	addr = addr.WithZone("")
	if addr.Is4In6() {
		return addr.Unmap().String()
	}
	// Notazione IPv4-compatibile deprecata (::1.2.3.4): conta la scrittura,
	// perché lo stesso intervallo contiene anche :: e ::1.
	if strings.Contains(ip, ".") {
		b := addr.As16()
		if [12]byte(b[:12]) == [12]byte{} {
			return netip.AddrFrom4([4]byte(b[12:])).String()
		}
	}
	p, err := addr.Prefix(56)
	if err != nil {
		return ip
	}
	return p.String()
}

// IPOnly è la chiave predefinita: IPKey dell'IP del client.
func IPOnly(_ *http.Request, ip string) string { return IPKey(ip) }

// UserOrIP è la chiave dei limiter per utente (gdpr, ricorrenze): "u:<id>"
// se la richiesta è autenticata, altrimenti l'IP. Va montato dopo
// l'autenticazione, come nella 1.x.
func UserOrIP(r *http.Request, ip string) string {
	if id, ok := auth.IdentityFromContext(r.Context()); ok {
		return "u:" + strconv.FormatInt(id.User.ID, 10)
	}
	return IPKey(ip)
}
