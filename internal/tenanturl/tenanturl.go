// Package tenanturl è l'unico punto che ricava l'origine pubblica di un
// istituto (https://<slug>.<dominio>, in sviluppo http://<slug>.localhost:<porta>):
// è il FRONTEND_URL della 1.x, che nella 2.0 multi-istituto non può più
// essere una variabile d'ambiente unica.
//
// Due fonti, un solo calcolo (Origins.ForSlug):
//
//   - nel core, Origins.Middleware legge il tenant risolto dall'host
//     (tenancy.FromContext) e mette l'origine nel contesto della richiesta;
//   - nel worker, il ciclo di ogni istituto la mette nel contesto con WithBase
//     partendo dalla riga del registro (slug).
//
// I Mailer e i Notifier la leggono con Base(ctx, fallback): l'origine del
// contesto vince, altrimenti resta il loro campo BaseURL (vuoto in
// produzione, fisso nei test di confronto con la 1.x). Così a parità di
// BaseURL le mail restano identiche byte per byte.
package tenanturl

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/tenancy"
)

// Origins costruisce le origini pubbliche degli istituti di un dominio. È un
// valore immutabile; lo zero value non è utilizzabile (New).
type Origins struct {
	domain tenancy.Domain
	scheme string
	port   int
}

// New valida la configurazione: scheme "https" o "http", port 0 (porta
// implicita dello schema) oppure 1–65535.
func New(domain tenancy.Domain, scheme string, port int) (Origins, error) {
	switch {
	case domain.IsZero():
		return Origins{}, errors.New("tenanturl: dominio base mancante")
	case scheme != "https" && scheme != "http":
		return Origins{}, fmt.Errorf("tenanturl: schema %q non ammesso (https o http)", scheme)
	case port < 0 || port > 65535:
		return Origins{}, fmt.Errorf("tenanturl: porta %d fuori da [0, 65535]", port)
	}
	if (scheme == "https" && port == 443) || (scheme == "http" && port == 80) {
		port = 0 // porta implicita: l'origine non la riporta, come un browser
	}
	return Origins{domain: domain, scheme: scheme, port: port}, nil
}

// IsZero dice se o non è configurato.
func (o Origins) IsZero() bool { return o.domain.IsZero() }

// ForSlug restituisce l'origine dell'istituto, senza "/" finale.
func (o Origins) ForSlug(slug string) string {
	if o.IsZero() || slug == "" {
		return ""
	}
	host := o.domain.Host(slug)
	if o.port != 0 {
		host += ":" + strconv.Itoa(o.port)
	}
	return o.scheme + "://" + host
}

// ForContext restituisce l'origine del tenant nel contesto (tenancy), "" se
// manca.
func (o Origins) ForContext(ctx context.Context) string {
	t, ok := tenancy.FromContext(ctx)
	if !ok {
		return ""
	}
	return o.ForSlug(t.Slug())
}

// FromRequest è la forma adatta alle dipendenze delle rotte che chiedono
// l'origine della richiesta (authapi.Deps.PublicOrigin,
// structureapi.Deps.PublicBaseURL, messagingapi.Deps.PublicOrigin): prima
// quella già nel contesto, poi quella del tenant risolto.
func (o Origins) FromRequest(r *http.Request) string {
	if b, ok := FromContext(r.Context()); ok {
		return b
	}
	return o.ForContext(r.Context())
}

// Middleware mette nel contesto l'origine del tenant risolto dall'host. Va
// montato dopo la risoluzione del tenant (httpx.Middlewares.Tenant); senza
// tenant la richiesta passa invariata.
func (o Origins) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if b := o.ForContext(r.Context()); b != "" {
			r = r.WithContext(WithBase(r.Context(), b))
		}
		next.ServeHTTP(w, r)
	})
}

type ctxKey struct{}

// WithBase restituisce un contesto che porta l'origine pubblica base (senza
// "/" finale). Un valore vuoto non viene inserito.
func WithBase(ctx context.Context, base string) context.Context {
	base = strings.TrimSuffix(base, "/")
	if base == "" {
		return ctx
	}
	return context.WithValue(ctx, ctxKey{}, base)
}

// FromContext restituisce l'origine messa da WithBase.
func FromContext(ctx context.Context) (string, bool) {
	b, ok := ctx.Value(ctxKey{}).(string)
	return b, ok && b != ""
}

// Base è la BaseURL da usare per le mail: l'origine del contesto se c'è,
// altrimenti fallback così com'è (il campo BaseURL del Mailer, che i modelli
// normalizzano da sé dove la 1.x lo faceva).
func Base(ctx context.Context, fallback string) string {
	if b, ok := FromContext(ctx); ok {
		return b
	}
	return fallback
}
