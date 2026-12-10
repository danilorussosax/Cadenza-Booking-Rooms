package tenancy

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
)

// Codici d'errore restituiti da Resolve nel campo "code", stabili come quelli
// della 1.x (errors.code.<CODE> nelle traduzioni del frontend).
const (
	CodeTenantNotFound     = "TENANT_NOT_FOUND"     // 404: host sconosciuto, riservato o malformato
	CodeTenantUnavailable  = "TENANT_UNAVAILABLE"   // 503: istituto esistente ma non attivo
	CodeTenantLookupFailed = "TENANT_LOOKUP_FAILED" // 503/500: registro in errore o incoerente
)

// Options configura Resolve.
type Options struct {
	// Domain è il dominio base degli istituti (obbligatorio, da ParseDomain).
	Domain Domain

	// TrustForwardedHost fa leggere l'host da X-Forwarded-Host invece che da
	// r.Host.
	//
	// RISCHIO: chiunque raggiunga il processo direttamente può scrivere
	// quell'header e scegliersi l'istituto, aggirando la corrispondenza tra
	// certificato TLS, host e tenant. Va attivato solo se il processo ascolta
	// esclusivamente dietro un proxy che sovrascrive sempre l'header (non lo
	// accoda) e se la porta non è esposta altrove. Con nginx basta di norma
	// proxy_set_header Host $host, che rende inutile questa opzione.
	TrustForwardedHost bool

	// Logger riceve gli esiti negativi della risoluzione; nil = slog.Default().
	Logger *slog.Logger
}

// Resolve restituisce un middleware che risolve il tenant dall'host della
// richiesta e lo mette nel context (leggibile con FromContext):
//
//   - host malformato, riservato (apex, admin, www, api), fuori dal dominio
//     base o non registrato → 404 {"error":"Istituto non trovato","code":"TENANT_NOT_FOUND"};
//   - tenant non attivo, in qualunque altro stato → 503 TENANT_UNAVAILABLE,
//     con lo stesso corpo per ogni stato, così da non rivelare se un istituto
//     è sospeso, archiviato o in provisioning;
//   - errore del registro → 503 TENANT_LOOKUP_FAILED; un tenant restituito con
//     uno slug diverso da quello dell'host → 500 TENANT_LOOKUP_FAILED.
//
// Non esiste fallback: nessuna richiesta prosegue senza tenant. Va in panic se
// reg è nil o il dominio non è configurato, perché sono errori di avvio.
func Resolve(reg Registry, opts Options) func(http.Handler) http.Handler {
	if reg == nil {
		panic("tenancy: Resolve senza Registry")
	}
	if opts.Domain.IsZero() {
		panic("tenancy: Resolve senza Options.Domain")
	}
	log := opts.Logger
	if log == nil {
		log = slog.Default()
	}
	log = log.With("component", "tenancy")

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := r.Context()
			raw, ok := requestHost(r, opts.TrustForwardedHost)
			if !ok {
				log.DebugContext(ctx, "X-Forwarded-Host ambiguo", "values", r.Header.Values("X-Forwarded-Host"))
				notFound(w)
				return
			}
			// Il controllo sul dominio avviene prima del registro: gli host di
			// scanner e bot non arrivano mai al database della piattaforma.
			slug, err := opts.Domain.SlugFromHost(raw)
			if err != nil {
				log.DebugContext(ctx, "host rifiutato", "host", raw, "err", err)
				notFound(w)
				return
			}
			host := opts.Domain.Host(slug)

			t, err := reg.LookupByHost(ctx, host)
			switch {
			case errors.Is(err, ErrUnknownHost):
				log.DebugContext(ctx, "host sconosciuto", "host", host)
				notFound(w)
				return
			case err != nil:
				level := slog.LevelError
				if errors.Is(err, context.Canceled) {
					level = slog.LevelDebug // il client se n'è andato
				}
				log.Log(ctx, level, "registro tenant in errore", "host", host, "err", err)
				writeError(w, http.StatusServiceUnavailable, "Servizio temporaneamente non disponibile", CodeTenantLookupFailed)
				return
			case t.IsZero() || t.Slug() != slug:
				// Un registro che risponde con l'istituto sbagliato è un
				// potenziale accesso cross-tenant: meglio un 500 che servire.
				log.ErrorContext(ctx, "registro tenant incoerente", "host", host, "tenant", t)
				writeError(w, http.StatusInternalServerError, "Errore interno", CodeTenantLookupFailed)
				return
			case !t.Active():
				log.InfoContext(ctx, "tenant non attivo", "tenant", t, "status", t.Status())
				writeError(w, http.StatusServiceUnavailable, "Istituto non disponibile", CodeTenantUnavailable)
				return
			}
			next.ServeHTTP(w, r.WithContext(NewContext(ctx, t)))
		})
	}
}

// requestHost sceglie la fonte dell'host. Con TrustForwardedHost un header
// ripetuto o con più valori separati da virgola è ambiguo e viene rifiutato
// (ok=false) invece di scegliere un elemento a caso; un header assente fa
// ricadere su r.Host.
func requestHost(r *http.Request, trustForwarded bool) (string, bool) {
	if !trustForwarded {
		return r.Host, true
	}
	vals := r.Header.Values("X-Forwarded-Host")
	switch {
	case len(vals) == 0:
		return r.Host, true
	case len(vals) > 1 || strings.Contains(vals[0], ","):
		return "", false
	}
	return strings.TrimSpace(vals[0]), true
}

func notFound(w http.ResponseWriter) {
	writeError(w, http.StatusNotFound, "Istituto non trovato", CodeTenantNotFound)
}

// writeError scrive il corpo d'errore nella forma della 1.x: {error, code}.
func writeError(w http.ResponseWriter, status int, msg, code string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(struct {
		Error string `json:"error"`
		Code  string `json:"code"`
	}{msg, code})
}
