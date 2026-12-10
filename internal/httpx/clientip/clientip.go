// Package clientip ricava l'IP del client come req.ip di Express nella 1.x,
// per il registro di audit, il rate limiting e i log dell'origin guard.
//
// La 1.x imposta "trust proxy" a 1 in produzione (dietro nginx): req.ip è
// allora l'ultimo indirizzo di X-Forwarded-For, quello che il proxy ha visto;
// altrimenti è l'indirizzo della connessione.
package clientip

import (
	"net"
	"net/http"
	"strings"
)

// Resolver risolve l'IP del client. Lo zero non si fida dei proxy.
type Resolver struct {
	// TrustProxy fa leggere l'ultimo indirizzo di X-Forwarded-For ("trust
	// proxy" = 1 di Express). Va attivato solo se il processo è raggiungibile
	// esclusivamente attraverso un proxy che aggiunge l'header (nginx con
	// proxy_add_x_forwarded_for): altrimenti chiunque si sceglie l'IP e
	// aggira il rate limiting.
	TrustProxy bool
}

// IP restituisce l'IP del client, senza porta. "" se non è ricavabile.
func (res Resolver) IP(r *http.Request) string {
	if res.TrustProxy {
		if ip := lastForwarded(r.Header.Values("X-Forwarded-For")); ip != "" {
			return ip
		}
	}
	return Remote(r)
}

// Remote è l'host di RemoteAddr (l'indirizzo della connessione).
func Remote(r *http.Request) string {
	if h, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		return h
	}
	return r.RemoteAddr
}

// lastForwarded è l'ultimo elemento di X-Forwarded-For (più header si
// concatenano nell'ordine di arrivo, come in Node).
func lastForwarded(vals []string) string {
	if len(vals) == 0 {
		return ""
	}
	all := strings.Join(vals, ",")
	i := strings.LastIndexByte(all, ',')
	return strings.TrimSpace(all[i+1:])
}
