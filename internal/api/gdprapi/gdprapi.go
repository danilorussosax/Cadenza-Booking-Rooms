// Package gdprapi espone i diritti GDPR dell'utente autenticato, con le
// stesse risposte della 1.x (backend/routes/gdpr.js):
//
//	GET  /api/users/me/gdpr/consent         stato dei consensi (ultimo per tipo)
//	POST /api/users/me/gdpr/consent         nuovo consenso (storia append-only, art. 7)
//	GET  /api/users/me/gdpr/export          portabilità dei dati (art. 20)
//	POST /api/users/me/gdpr/delete-request  anonimizzazione e cancellazione (art. 17)
//
// Permessi come nella 1.x: tutte richiedono il login; l'export anche un
// account approvato (requireApproved); export e richiesta di cancellazione
// passano dal limiter GDPR (3 richieste / 24 h / utente), montato dopo
// l'autenticazione perché la chiave è l'utente.
//
// Export e cancellazione scrivono una riga nel registro di audit con la
// stessa catena di hash della 1.x (internal/audit.Append, AuditLog.
// appendChained): azioni GDPR_EXPORT, GDPR_DELETE_OK e GDPR_DELETE_DENIED,
// targetType "gdpr", autore e bersaglio l'utente stesso. Un errore di audit
// non blocca l'operazione (finisce nel log), come nella 1.x.
//
// Differenze volute rispetto alla 1.x:
//
//   - La cancellazione blocca la riga dell'utente (FOR UPDATE) nella
//     transazione: due richieste concorrenti non anonimizzano due volte; la
//     seconda trova l'utente già cancellato e risponde 404 USER_NOT_FOUND.
//   - La promozione della lista d'attesa dopo l'annullo delle prenotazioni
//     future avviene nella stessa transazione (lifecycle.CancelMany), non
//     dopo il commit: se la transazione fallisce non parte nessun avviso.
//
// Difetto della 1.x replicato: l'azione "GDPR_DELETE_DENIED" ha 18
// caratteri e audit_log.action è VARCHAR(16), quindi su PostgreSQL l'INSERT
// fallisce e la riga del rifiuto non c'è mai (né nella 1.x né qui: l'errore
// finisce nel log). Correggerlo richiede una migrazione dello schema.
package gdprapi

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/booking/lifecycle"
)

// Deps sono le dipendenze delle rotte.
type Deps struct {
	// Authenticate è authenticate della 1.x (auth.Service.Authenticate nel
	// core). Obbligatorio: senza, Register va in panic.
	Authenticate func(http.Handler) http.Handler
	// Lifecycle annulla le prenotazioni future dell'utente che chiede la
	// cancellazione (cancelMany della 1.x), dentro la transazione della
	// cancellazione. Obbligatorio.
	Lifecycle *lifecycle.Service
	// GDPRLimiter è gdprLimiter della 1.x (3 / 24 h / utente), montato dopo
	// l'autenticazione su export e richiesta di cancellazione. Nil: nessun
	// limite (test).
	GDPRLimiter func(http.Handler) http.Handler
	// ClientIP dà l'IP del richiedente (req.ip della 1.x) per consensi e
	// audit; nil → l'host di RemoteAddr. Nel core: Security.ClientIP.
	ClientIP func(*http.Request) string
	// RemoveProfilePhoto toglie dal disco la foto profilo dell'utente
	// cancellato, dopo il commit (best effort). Nil: nessuna pulizia.
	RemoveProfilePhoto func(ctx context.Context, url string) error
	// Logger; nil → slog.Default().
	Logger *slog.Logger
	// Now è l'orologio; nil → time.Now.
	Now func() time.Time
}

// Mux è ciò su cui Register monta le rotte: *http.ServeMux (test) oppure il
// Registrar di httpx.Router.Tenant.
type Mux interface {
	Handle(pattern string, handler http.Handler)
}

type handlers struct {
	life        *lifecycle.Service
	clientIP    func(*http.Request) string
	removePhoto func(ctx context.Context, url string) error
	log         *slog.Logger
	now         func() time.Time
}

// Register monta le rotte GDPR su mux.
func Register(mux Mux, deps Deps) {
	if deps.Authenticate == nil {
		panic("gdprapi: Deps.Authenticate obbligatorio")
	}
	if deps.Lifecycle == nil {
		panic("gdprapi: Deps.Lifecycle obbligatorio")
	}
	h := &handlers{
		life:        deps.Lifecycle,
		clientIP:    deps.ClientIP,
		removePhoto: deps.RemoveProfilePhoto,
		log:         deps.Logger,
		now:         deps.Now,
	}
	if h.clientIP == nil {
		h.clientIP = remoteHost
	}
	if h.log == nil {
		h.log = slog.Default()
	}
	if h.now == nil {
		h.now = time.Now
	}
	limiter := deps.GDPRLimiter
	if limiter == nil {
		limiter = func(next http.Handler) http.Handler { return next }
	}
	authed := func(fn apierror.HandlerFunc, mw ...func(http.Handler) http.Handler) http.Handler {
		var next http.Handler = requireIdentity(fn)
		for i := len(mw) - 1; i >= 0; i-- {
			next = mw[i](next)
		}
		return deps.Authenticate(next)
	}

	mux.Handle("GET /api/users/me/gdpr/consent", authed(h.getConsents))
	mux.Handle("POST /api/users/me/gdpr/consent", authed(h.postConsent))
	mux.Handle("GET /api/users/me/gdpr/export", authed(h.export, auth.RequireApproved, limiter))
	mux.Handle("POST /api/users/me/gdpr/delete-request", authed(h.deleteRequest, limiter))
}

// requireIdentity è una seconda difesa dietro Authenticate.
func requireIdentity(next apierror.HandlerFunc) apierror.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		if _, ok := auth.IdentityFromContext(r.Context()); !ok {
			return apierror.HTTP(http.StatusUnauthorized, "Non autenticato")
		}
		return next(w, r)
	}
}

// identity è req.user della 1.x.
func identity(r *http.Request) auth.User {
	id, _ := auth.IdentityFromContext(r.Context())
	return id.User
}

var errBadUserID = errors.New("gdprapi: id utente fuori dall'intervallo di INTEGER")

// userID è l'id dell'utente come INTEGER di PostgreSQL.
func userID(u auth.User) (int32, error) {
	if u.ID <= 0 || u.ID > 1<<31-1 {
		return 0, errBadUserID
	}
	return int32(u.ID), nil
}

// remoteHost è l'IP di RemoteAddr senza porta.
func remoteHost(r *http.Request) string {
	if h, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		return h
	}
	return r.RemoteAddr
}
