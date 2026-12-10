// Package bookingsextraapi espone le rotte delle prenotazioni che non stanno
// in bookingsapi e bookingsreadapi, con le stesse risposte della 1.x:
//
//	POST   /api/bookings/{id}/checkin          check-in del proprietario (routes/bookings/checkIn.js)
//	GET    /api/bookings/checkin-candidates    prenotazioni proprie in finestra di check-in (read.js)
//	GET    /api/bookings/pending               richieste in attesa, solo admin (read.js)
//	GET    /api/bookings/pending/count         quante sono, solo admin (approvals.js)
//	GET    /api/bookings/mine/pending          le proprie in attesa (approvals.js)
//	POST   /api/bookings/bulk-cancel           annullo in blocco, solo admin (adminActions.js)
//	POST   /api/bookings/swap                  scambio di due prenotazioni, solo admin (adminActions.js)
//	GET    /api/bookings/{id}/concert          scheda del concerto (concerts.js)
//	PUT    /api/bookings/{id}/concert          crea o aggiorna la scheda
//	DELETE /api/bookings/{id}/concert          cancella la scheda e la locandina
//	POST   /api/bookings/{id}/concert/poster   carica la locandina (solo con Deps.Posters)
//	DELETE /api/bookings/{id}/concert/poster   toglie la locandina
//	POST   /api/bookings/recurring             crea una serie ricorrente (recurring.js)
//	GET    /api/bookings/recurrences/{id}      dettaglio della serie
//	DELETE /api/bookings/recurrences/{id}      annulla le occorrenze future e la serie
//
// Le scritture sulle prenotazioni passano da internal/booking/lifecycle; la
// politica di check-in è internal/booking/checkin.
//
// Rotte dei concerti: nel mux di Go "GET /api/bookings/{id}/concert" si
// sovrappone a "GET /api/bookings/availability/{roomId}" (bookingsreadapi) e
// "DELETE /api/bookings/{id}/concert" a "DELETE /api/bookings/templates/{id}",
// senza che uno dei due sia più specifico: il mux andrebbe in panic. Per
// questo i concerti sono montati come "METODO /api/bookings/{id}/{sub}",
// meno specifico di tutti gli altri: le rotte con un letterale al posto di
// {id} vincono (come in Express, dove waitlist e templates sono montati
// prima), e un {sub} diverso da "concert" risponde 404 come una rotta
// sconosciuta.
//
// Differenze volute rispetto alla 1.x:
//
//   - un id di percorso non numerico o fuori dall'intervallo di INTEGER
//     risponde 404 come un id inesistente (la 1.x su PostgreSQL risponde 500
//     per l'errore di cast); lo stesso per gli id non interi di swap e
//     bulk-cancel e per roomId non interi di checkin-candidates;
//   - PUT della scheda concerto dopo una DELETE: la 1.x tenta un INSERT che
//     viola il vincolo UNIQUE su bookingId (la riga cancellata logicamente
//     resta) e risponde 500; la 2.0 riusa la riga e risponde 201 come una
//     creazione;
//   - POST /recurring: roomId, startTime ed endTime passati come array sono
//     rifiutati con 400 VALIDATION_FAILED (express-validator valida
//     l'array elemento per elemento e lo passa così com'è ai modelli);
//     le date ISO per settimana e ordinali non sono accettate (vedi
//     parseISO).
package bookingsextraapi

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/booking/checkin"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/booking/lifecycle"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/reqctx"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// PosterStore conserva le locandine dei concerti (services/storage.js della
// 1.x con il profilo "poster"). È l'archivio dei file dell'istituto della
// richiesta: l'implementazione lo ricava dal contesto.
type PosterStore interface {
	// Replace elabora l'immagine (in WEBP, come sharp nella 1.x), la salva,
	// rimuove oldURL se gestito e restituisce l'URL pubblico (/storage/…).
	// Un'immagine non decodificabile dà un errore per cui IsFormatError è vero.
	Replace(ctx context.Context, oldURL *string, data []byte, bookingID int64) (string, error)
	// Remove rimuove un file gestito; un URL non gestito o assente non è un
	// errore (removeStored non lancia mai).
	Remove(ctx context.Context, url *string)
	// IsFormatError dice se err è un'immagine non valida.
	IsFormatError(err error) bool
	// MaxBytes è il limite del file caricato (PROFILES.poster.maxBytes).
	MaxBytes() int64
}

// Deps sono le dipendenze delle rotte.
type Deps struct {
	// Authenticate verifica il token e mette l'identità nel contesto
	// (authenticate della 1.x). Obbligatorio.
	Authenticate func(http.Handler) http.Handler
	// Lifecycle esegue le scritture sulle prenotazioni. Obbligatorio.
	Lifecycle *lifecycle.Service
	// CheckIn sono le soglie di check-in; nil = i default della 1.x (5, 15).
	CheckIn *checkin.Thresholds
	// ClientIP è l'IP del client (req.ip di Express con trust proxy); nil →
	// l'host di RemoteAddr.
	ClientIP func(*http.Request) string
	// RecurringLimiter è recurringBookingLimiter (5 serie l'ora per utente),
	// montato dopo l'autenticazione come nella 1.x; nil → nessun limite.
	RecurringLimiter func(http.Handler) http.Handler
	// Posters è l'archivio delle locandine. nil → POST …/concert/poster non è
	// montata (405 METHOD_NOT_ALLOWED, perché la DELETE sullo stesso percorso
	// esiste) e le DELETE aggiornano solo il database senza rimuovere file:
	// una 2.0 senza archivio non può accettare file, e un errore esplicito è
	// meglio di un caricamento finto (il frontend mostra l'errore).
	Posters PosterStore
	// Location è il fuso dell'istituto; nil → quello del tenant della
	// richiesta (Europe/Rome di default).
	Location *time.Location
	// Now è l'orologio; nil → time.Now.
	Now func() time.Time
	// Logger; nil → slog.Default().
	Logger *slog.Logger
}

// Mux è ciò su cui Register monta le rotte: *http.ServeMux (test) oppure il
// Registrar di httpx.Router.Tenant, che le avvolge con tenant e DB.
type Mux = configkit.Mux

type handlers struct {
	life     *lifecycle.Service
	thr      checkin.Thresholds
	clientIP func(*http.Request) string
	posters  PosterStore
	loc      *time.Location
	now      func() time.Time
	log      *slog.Logger
}

// Register monta le rotte su mux. La connessione al database dell'istituto
// (reqctx) deve essere già nel contesto e saper aprire transazioni
// (*pgxpool.Conn nella composizione del core).
func Register(mux Mux, deps Deps) {
	if deps.Authenticate == nil {
		panic("bookingsextraapi: Deps.Authenticate obbligatorio")
	}
	if deps.Lifecycle == nil {
		panic("bookingsextraapi: Deps.Lifecycle obbligatorio")
	}
	h := &handlers{
		life:     deps.Lifecycle,
		thr:      checkin.Default,
		clientIP: deps.ClientIP,
		posters:  deps.Posters,
		loc:      deps.Location,
		now:      deps.Now,
		log:      deps.Logger,
	}
	if deps.CheckIn != nil {
		h.thr = *deps.CheckIn
	}
	if h.clientIP == nil {
		h.clientIP = remoteIP
	}
	if h.now == nil {
		h.now = time.Now
	}
	if h.log == nil {
		h.log = slog.Default()
	}

	chain := func(fn apierror.HandlerFunc, mw ...func(http.Handler) http.Handler) http.Handler {
		var next http.Handler = requireIdentity(fn)
		for i := len(mw) - 1; i >= 0; i-- {
			next = mw[i](next)
		}
		return deps.Authenticate(next)
	}
	adminOnly := auth.RequireRole(auth.RoleAdmin)

	mux.Handle("POST /api/bookings/{id}/checkin", chain(h.checkIn))
	mux.Handle("GET /api/bookings/checkin-candidates", chain(h.checkInCandidates))
	mux.Handle("GET /api/bookings/pending", chain(h.pending, adminOnly))
	mux.Handle("GET /api/bookings/pending/count", chain(h.pendingCount, adminOnly))
	mux.Handle("GET /api/bookings/mine/pending", chain(h.minePending))
	mux.Handle("POST /api/bookings/bulk-cancel", chain(h.bulkCancel, adminOnly))
	mux.Handle("POST /api/bookings/swap", chain(h.swap, adminOnly))

	// Concerti: vedi il commento del pacchetto sui pattern {id}/{sub}.
	concert := func(fn apierror.HandlerFunc) http.Handler {
		authed := chain(fn)
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.PathValue("sub") != "concert" {
				apierror.Write(w, notFoundRoute())
				return
			}
			authed.ServeHTTP(w, r)
		})
	}
	mux.Handle("GET /api/bookings/{id}/{sub}", concert(h.getConcert))
	mux.Handle("PUT /api/bookings/{id}/{sub}", concert(h.putConcert))
	mux.Handle("DELETE /api/bookings/{id}/{sub}", concert(h.deleteConcert))
	if h.posters != nil {
		mux.Handle("POST /api/bookings/{id}/concert/poster", chain(h.uploadPoster))
	}
	mux.Handle("DELETE /api/bookings/{id}/concert/poster", chain(h.deletePoster))

	recurringMW := []func(http.Handler) http.Handler{auth.RequireApproved, auth.RequireCompleteProfile}
	if deps.RecurringLimiter != nil {
		recurringMW = append(recurringMW, deps.RecurringLimiter)
	}
	mux.Handle("POST /api/bookings/recurring", chain(h.createRecurring, recurringMW...))
	mux.Handle("GET /api/bookings/recurrences/{id}", chain(h.getSeries))
	mux.Handle("DELETE /api/bookings/recurrences/{id}", chain(h.deleteSeries))
}

// notFoundRoute è la risposta di una rotta sconosciuta (apierror.JSONFallback).
func notFoundRoute() error {
	return apierror.New(apierror.CodeNotFound, "Risorsa non trovata", apierror.WithStatus(http.StatusNotFound))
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

// remoteIP è l'host di RemoteAddr.
func remoteIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

var errNoTenantDB = errors.New("bookingsextraapi: nessun database dell'istituto nel contesto")

// conn è la connessione del tenant: query e transazioni.
type conn interface {
	tenantdb.DBTX
	lifecycle.TxBeginner
}

func tenantConn(r *http.Request) (conn, error) {
	db, ok := reqctx.TenantDB(r.Context())
	if !ok {
		return nil, errNoTenantDB
	}
	c, ok := db.(conn)
	if !ok {
		return nil, fmt.Errorf("bookingsextraapi: la connessione del tenant (%T) non apre transazioni", db)
	}
	return c, nil
}

func (h *handlers) location(r *http.Request) *time.Location {
	return configkit.Location(r, h.loc)
}

// pathID legge {name} come Number(): spazi ai lati e cifre; un valore non
// intero positivo dentro INTEGER vale 0 (nessuna riga).
func pathID(r *http.Request, name string) int32 {
	return configkit.PathInt32(r, name)
}

// lifecycleError rende un *lifecycle.Error come { error, code? }.
func lifecycleError(err error) error {
	var le *lifecycle.Error
	if !errors.As(err, &le) {
		return err
	}
	e := apierror.HTTP(le.Status, le.Message, apierror.WithCause(le))
	e.Code = apierror.Code(le.Code)
	return e
}

// jsNumberID è Number(x) di un valore del corpo o della query, ridotto a un
// id: ok=false se NaN; valid=false se non è un intero dentro INTEGER (nessuna
// riga lo può avere).
func jsNumberID(f float64) (id int32, valid bool) {
	if f != f || f <= 0 || f > 2147483647 || f != float64(int64(f)) {
		return 0, false
	}
	return int32(f), true
}

// trimSlice255 è s.trim().slice(0, 255).
func trimSlice255(s string) string {
	return configkit.SliceUTF16(configkit.JSTrim(s), 255)
}

// itoa per i messaggi.
func itoa(n int) string { return strconv.Itoa(n) }
