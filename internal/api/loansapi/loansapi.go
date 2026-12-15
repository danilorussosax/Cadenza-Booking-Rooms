// Package loansapi espone l'inventario degli strumenti e i prestiti con le
// stesse risposte della 1.x (backend/routes/{instruments,
// instrumentLoans}.js) sopra il nucleo internal/loan:
//
//	GET    /api/instruments                       lista (?family, ?q, ?loanable)
//	GET    /api/instruments/export                CSV dell'inventario (admin)
//	POST   /api/instruments/import                import CSV idempotente (admin)
//	POST   /api/instruments/bulk-delete           cancellazione multipla (admin)
//	POST   /api/instruments/bulk-toggle-loanable  prestabilità multipla (admin)
//	GET    /api/instruments/{id}                  dettaglio con gli ultimi 20 prestiti
//	POST   /api/instruments                       creazione (admin)
//	PUT    /api/instruments/{id}                  modifica (admin)
//	DELETE /api/instruments/{id}                  cancellazione (admin)
//	POST   /api/instruments/{id}/photo            foto (admin, solo con Deps.Photos)
//	DELETE /api/instruments/{id}/photo            rimozione della foto (idem)
//	GET    /api/loans/mine                        i prestiti dell'utente
//	GET    /api/loans                             tutti i prestiti, paginati (admin)
//	GET    /api/loans/overdue                     scaduti (admin)
//	GET    /api/loans/expiring                    in scadenza (?days, admin)
//	POST   /api/loans                             richiesta (utente approvato)
//	POST   /api/loans/{id}/approve                approvazione (admin)
//	POST   /api/loans/{id}/reject                 rifiuto (admin)
//	POST   /api/loans/{id}/return                 restituzione (proprietario o admin)
//	DELETE /api/loans/{id}                        cancellazione (proprietario o admin)
//	GET    /api/loans/{id}/pdf                    modulo di consegna/restituzione
//
// Catena di ogni rotta, come app.js: guardia del modulo (404
// MODULE_DISABLED prima ancora dell'autenticazione), authenticate, poi
// requireRole('admin') o requireApproved dove la 1.x li mette. Stati,
// codici, messaggi e campi JSON sono quelli della 1.x; le query sono in
// queries/tenant/loans.sql. Quote e regole (/api/admin/instrument-loan-*)
// sono in internal/api/loanconfigapi.
//
// Differenze volute rispetto alla 1.x:
//
//   - un id non intero o fuori da INTEGER risponde 404 come un id
//     inesistente; lo stesso per i filtri ?family e ?status con un valore
//     fuori dall'ENUM, che qui non trovano nulla (la 1.x risponde 500 per
//     l'errore di PostgreSQL); un ?q ripetuto è ignorato (500 nella 1.x);
//   - POST /api/instruments scrive solo i campi dello strumento: id,
//     photoUrl, createdAt, updatedAt e deletedAt del corpo sono ignorati (la
//     1.x li scrive così come arrivano). Un valore che PostgreSQL rifiuta
//     (famiglia o condizione fuori dall'ENUM, testo troppo lungo) dà 400
//     VALIDATION_FAILED invece di 500; isLoanable "1"/"0" è restituito come
//     booleano;
//   - le date del prestito senza fuso sono nell'ora dell'istituto (la 1.x
//     usa il fuso del processo); le date ISO per settimana o ordinali non
//     passano la validazione (la 1.x le accetta e poi le interpreta male);
//   - le mail del prestito rispettano emailNotifications (vedi loan.Mailer)
//     e vanno in mail_outbox nella transazione della transizione;
//   - il PDF del prestito è quello di Deps.PDF (SimplePDF di default):
//     stesse sezioni e testi, impaginazione più semplice, senza logo;
//   - la guardia del modulo legge il flag a ogni richiesta (la 1.x lo
//     tiene in cache per 30 s per processo).
package loansapi

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/access"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/loan"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/reqctx"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/tenancy"
)

// Deps sono le dipendenze delle rotte.
type Deps struct {
	// Authenticate verifica il token e mette l'identità nel contesto
	// (authenticate della 1.x). Obbligatorio.
	Authenticate func(http.Handler) http.Handler
	// Loans è il nucleo del prestito, di norma con un *loan.Mailer come
	// Notifier. Obbligatorio.
	Loans *loan.Service
	// PDF compone il modulo del prestito; nil → SimplePDF.
	PDF PDFRenderer
	// Photos conserva le foto degli strumenti; nil → le rotte delle foto
	// non sono montate (404) e le cancellazioni non toccano file.
	Photos PhotoStore
	// Logger; nil → slog.Default().
	Logger *slog.Logger
}

// Mux è ciò su cui Register monta le rotte (vedi configkit.Mux).
type Mux = configkit.Mux

type handlers struct {
	loans  *loan.Service
	pdf    PDFRenderer
	photos PhotoStore
	log    *slog.Logger
}

// Register monta le rotte su mux. La connessione al database dell'istituto
// (reqctx) deve essere già nel contesto e saper aprire transazioni
// (*pgxpool.Conn nella composizione del core). Con dipendenze mancanti va in
// panic, come le altre Register.
func Register(mux Mux, deps Deps) {
	if deps.Authenticate == nil {
		panic("loansapi: Deps.Authenticate obbligatorio")
	}
	if deps.Loans == nil {
		panic("loansapi: Deps.Loans obbligatorio")
	}
	h := &handlers{loans: deps.Loans, pdf: deps.PDF, photos: deps.Photos, log: deps.Logger}
	if h.pdf == nil {
		h.pdf = SimplePDF{}
	}
	if h.log == nil {
		h.log = slog.Default()
	}
	authed := func(pattern string, fn apierror.HandlerFunc) {
		mux.Handle(pattern, ModuleGuard(deps.Authenticate(fn)))
	}
	approved := func(pattern string, fn apierror.HandlerFunc) {
		mux.Handle(pattern, ModuleGuard(deps.Authenticate(auth.RequireApproved(fn))))
	}
	admin := func(pattern string, fn apierror.HandlerFunc) {
		mux.Handle(pattern, ModuleGuard(deps.Authenticate(access.Require(access.LoansManage)(fn))))
	}

	authed("GET /api/instruments", h.listInstruments)
	authed("GET /api/instruments/{$}", h.listInstruments)
	admin("GET /api/instruments/export", h.exportInstruments)
	admin("POST /api/instruments/import", h.importInstruments)
	admin("POST /api/instruments/bulk-delete", h.bulkDelete)
	admin("POST /api/instruments/bulk-toggle-loanable", h.bulkToggleLoanable)
	authed("GET /api/instruments/{id}", h.instrument)
	admin("POST /api/instruments", h.createInstrument)
	admin("POST /api/instruments/{$}", h.createInstrument)
	admin("PUT /api/instruments/{id}", h.updateInstrument)
	admin("DELETE /api/instruments/{id}", h.deleteInstrument)
	if h.photos != nil {
		admin("POST /api/instruments/{id}/photo", h.uploadPhoto)
		admin("DELETE /api/instruments/{id}/photo", h.deletePhoto)
	}

	authed("GET /api/loans/mine", h.myLoans)
	admin("GET /api/loans", h.listLoans)
	admin("GET /api/loans/{$}", h.listLoans)
	admin("GET /api/loans/overdue", h.overdueLoans)
	admin("GET /api/loans/expiring", h.expiringLoans)
	approved("POST /api/loans", h.requestLoan)
	approved("POST /api/loans/{$}", h.requestLoan)
	admin("POST /api/loans/{id}/approve", h.approveLoan)
	admin("POST /api/loans/{id}/reject", h.rejectLoan)
	authed("POST /api/loans/{id}/return", h.returnLoan)
	authed("DELETE /api/loans/{id}", h.cancelLoan)
	authed("GET /api/loans/{id}/pdf", h.loanPDF)
}

// ModuleGuard è requireModuleEnabled('instrumentLoans'): con il modulo
// spento ogni rotta risponde 404 MODULE_DISABLED, anche senza login. Senza
// istituti il modulo è attivo.
func ModuleGuard(next http.Handler) http.Handler {
	return apierror.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		db, ok := reqctx.TenantDB(r.Context())
		if !ok {
			return errNoTenantDB
		}
		enabled, err := tenantdb.New(db).LoansModuleEnabled(r.Context())
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			enabled = true
		case err != nil:
			return err
		}
		// Entitlement: il modulo deve essere anche acquistato dall'istituto.
		if !tenancy.ModuleEnabledInContext(r.Context(), tenancy.ModuleInstrumentLoans, enabled) {
			return configkit.WriteJSON(w, http.StatusNotFound, struct {
				Error  string `json:"error"`
				Code   string `json:"code"`
				Module string `json:"module"`
			}{"Modulo non attivo per questa installazione", "MODULE_DISABLED", "instrumentLoans"})
		}
		next.ServeHTTP(w, r)
		return nil
	})
}

var errNoTenantDB = errors.New("loansapi: nessun database dell'istituto nel contesto")

// conn è la connessione del tenant, che deve saper aprire transazioni.
func conn(r *http.Request) (interface {
	tenantdb.DBTX
	loan.TxBeginner
}, error) {
	db, ok := reqctx.TenantDB(r.Context())
	if !ok {
		return nil, errNoTenantDB
	}
	c, ok := db.(interface {
		tenantdb.DBTX
		loan.TxBeginner
	})
	if !ok {
		return nil, errors.New("loansapi: la connessione del tenant non apre transazioni")
	}
	return c, nil
}

func queries(r *http.Request) (*tenantdb.Queries, error) {
	db, ok := reqctx.TenantDB(r.Context())
	if !ok {
		return nil, errNoTenantDB
	}
	return tenantdb.New(db), nil
}

func identity(r *http.Request) auth.User { return configkit.Identity(r) }

func notFound(msg string) error {
	return apierror.New(apierror.CodeNotFound, msg, apierror.WithStatus(http.StatusNotFound))
}

func forbidden() error {
	return apierror.New(apierror.CodeForbidden, "Non autorizzato", apierror.WithStatus(http.StatusForbidden))
}

// ownerOrAdmin è la regola ownerOrAdmin di lib/access.js.
func ownerOrAdmin(u auth.User, ownerID int32) bool {
	return access.Can(u, access.LoansManage) || u.ID == int64(ownerID)
}

// queryString è un parametro della query string come stringa (il primo se
// ripetuto non conta: la 1.x riceverebbe un array).
func queryString(r *http.Request, key string) (string, bool) {
	v, ok := r.URL.Query()[key]
	if !ok || len(v) != 1 {
		return "", false
	}
	return v[0], true
}

func isDigits(s string) bool {
	return s != "" && strings.Trim(s, "0123456789") == ""
}
