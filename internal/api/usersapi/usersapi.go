// Package usersapi espone la gestione degli utenti da parte dell'admin con le
// stesse risposte della 1.x (backend/routes/users.js e
// backend/routes/usersOverview.js):
//
//	GET    /api/users                          lista con filtri e paginazione
//	POST   /api/users                          creazione (201 { user })
//	GET    /api/users/export.csv               esportazione CSV
//	POST   /api/users/import                   import CSV/XLSX (multipart, campo "file")
//	GET    /api/users/pending/count            docenti in attesa
//	POST   /api/users/bulk-approve             approvazione o rifiuto in blocco
//	POST   /api/users/bulk-delete              cancellazione in blocco
//	POST   /api/users/send-setup-links-bulk    link di primo accesso in blocco
//	GET    /api/users/{id}                     dettaglio
//	PUT    /api/users/{id}                     modifica (ruolo, stato, password, contratto…)
//	DELETE /api/users/{id}                     cancellazione con le prenotazioni
//	POST   /api/users/{id}/approve             approvazione
//	POST   /api/users/{id}/reject              rifiuto
//	POST   /api/users/{id}/reset-bounce        azzera l'hard-bounce
//	PUT    /api/users/{id}/monte-ore-override  deroghe Monte Ore del docente
//	POST   /api/users/{id}/send-setup-link     link di primo accesso
//	GET    /api/admin/users-overview           allineamento gruppi M365 ↔ ruoli
//	POST   /api/admin/users-overview/realign   riallinea un utente al ruolo risolto
//
// Tutte richiedono un admin (authenticate + requireRole('admin') della 1.x).
// Le rotte di /api/users/me/gdpr e /api/users/me/bot-bindings stanno altrove.
//
// Stessi stati HTTP, codici, messaggi e campi JSON della 1.x; le query sono in
// queries/tenant/users_admin.sql e girano sulla connessione dell'istituto
// della richiesta (reqctx). Le scritture con più passi sono in una
// transazione, con la riga dell'utente bloccata (FOR UPDATE).
//
// Differenze volute rispetto alla 1.x:
//
//   - un id non numerico o fuori dall'intervallo di INTEGER risponde 404 come
//     un id inesistente (la 1.x su PostgreSQL risponde 500 per l'errore di
//     cast); lo stesso per i filtri ?role e ?status con un valore fuori
//     dall'ENUM, che qui non trovano nulla;
//   - a parità di cognome l'ordine è per id (la 1.x lascia l'ordine al piano
//     di esecuzione, quindi la paginazione non è stabile);
//   - POST /api/users con nome, cognome, email o matricola che non sono
//     stringhe risponde 400 VALIDATION_FAILED (la 1.x va in TypeError, 500);
//     una password che non è una stringa non rispetta mai la policy;
//   - una password che comincia con "$2" viene sempre cifrata: la 1.x la
//     scambia per un hash bcrypt e la salva in chiaro (difetto);
//   - un campo testo mandato come numero (es. monteOreOverrideReason: 12)
//     esce nella risposta come testo, com'è salvato; la 1.x risponde con il
//     numero del corpo;
//   - le operazioni che possono togliere un admin (modifica, cancellazione,
//     cancellazione in blocco) sono messe in fila da un lock advisory: due
//     richieste concorrenti non lasciano l'istituto senza admin attivi, cosa
//     che nella 1.x può succedere;
//   - il link di primo accesso è scritto in una transazione: se la mail non
//     si può accodare, il token non resta valido (la 1.x lo lascia);
//   - le mail di sicurezza vanno sempre in mail_outbox (la 1.x le manda
//     subito via SMTP quando è configurato, come authapi.OutboxSender);
//   - import: un file oltre 10 MB risponde 400 FILE_TOO_LARGE e un tipo non
//     ammesso 400 (la 1.x risponde 500 con l'errore di multer); dell'XLSX si
//     leggono stringhe, numeri e booleani del primo foglio (le celle data
//     restano numeri seriali, la 1.x le scrive come Date.toString()).
//
// Non portati qui: il middleware di audit della 1.x (trasversale, vedi il
// piano) e la rimozione dal disco della foto profilo, delegata a
// Deps.RemoveProfilePhoto.
package usersapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/access"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/reqctx"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// DefaultBcryptCost è BCRYPT_COST della 1.x fuori dai test.
const DefaultBcryptCost = 12

// importBcryptCost è il costo fisso della password temporanea dell'import
// (bcrypt.hash(tempPassword, 12) in services/users/csvImport.js).
const importBcryptCost = 12

// Deps sono le dipendenze delle rotte.
type Deps struct {
	// Authenticate verifica il token e mette l'identità nel contesto
	// (authenticate della 1.x). Obbligatorio.
	Authenticate func(http.Handler) http.Handler
	// BcryptCost è BCRYPT_COST (4–15) per le password scelte dall'admin;
	// 0 → DefaultBcryptCost.
	BcryptCost int
	// FrontendURL è FRONTEND_URL della 1.x: base del link nella mail di primo
	// accesso ("" → http://localhost:3000, come la 1.x) e {{baseUrl}} dei
	// modelli (senza la "/" finale).
	FrontendURL string
	// Location è il fuso del processo della 1.x (dayjs locale): scadenza del
	// link di primo accesso e ora delle mail quando l'istituto non ha un fuso;
	// nil → Europe/Rome.
	Location *time.Location
	// ClientIP dà l'IP del richiedente (req.ip della 1.x, con trust proxy);
	// nil → l'host di RemoteAddr.
	ClientIP func(*http.Request) string
	// RemoveProfilePhoto toglie dal disco la foto profilo di un utente
	// cancellato, dopo il commit (best-effort, come la 1.x); nil → nessuna
	// rimozione.
	RemoveProfilePhoto func(ctx context.Context, url string) error
	// Now è l'orologio; nil → time.Now.
	Now func() time.Time
	// Logger; nil → slog.Default().
	Logger *slog.Logger
}

// Mux è ciò su cui Register monta le rotte: *http.ServeMux (test) oppure il
// Registrar di httpx.Router.Tenant, che le avvolge con tenant e DB.
type Mux interface {
	Handle(pattern string, handler http.Handler)
}

type handlers struct {
	bcryptCost  int
	frontendURL string
	loc         *time.Location
	clientIP    func(*http.Request) string
	removePhoto func(ctx context.Context, url string) error
	now         func() time.Time
	log         *slog.Logger
}

// Register monta le rotte su mux. La connessione al database dell'istituto
// (reqctx) deve essere già nel contesto e saper aprire transazioni
// (*pgxpool.Conn nella composizione del core). Con dipendenze non valide va
// in panic, come le altre Register.
func Register(mux Mux, deps Deps) {
	if deps.Authenticate == nil {
		panic("usersapi: Deps.Authenticate obbligatorio")
	}
	h := &handlers{
		bcryptCost:  deps.BcryptCost,
		frontendURL: deps.FrontendURL,
		loc:         deps.Location,
		clientIP:    deps.ClientIP,
		removePhoto: deps.RemoveProfilePhoto,
		now:         deps.Now,
		log:         deps.Logger,
	}
	if h.bcryptCost == 0 {
		h.bcryptCost = DefaultBcryptCost
	}
	if h.bcryptCost < 4 || h.bcryptCost > 15 {
		panic(fmt.Sprintf("usersapi: BcryptCost=%d fuori da [4, 15]", h.bcryptCost))
	}
	if h.loc == nil {
		loc, err := time.LoadLocation("Europe/Rome")
		if err != nil {
			panic("usersapi: fuso Europe/Rome non disponibile: " + err.Error())
		}
		h.loc = loc
	}
	if h.clientIP == nil {
		h.clientIP = remoteHost
	}
	if h.now == nil {
		h.now = time.Now
	}
	if h.log == nil {
		h.log = slog.Default()
	}

	admin := func(pattern string, fn apierror.HandlerFunc) {
		mux.Handle(pattern, deps.Authenticate(access.Require(access.UsersManage)(requireIdentity(fn))))
	}

	admin("GET /api/users/export.csv", h.exportCSV)
	admin("POST /api/users/import", h.importUsers)
	admin("POST /api/users", h.create)
	admin("GET /api/users", h.list)
	admin("GET /api/users/pending/count", h.pendingCount)
	admin("POST /api/users/{id}/approve", h.setStatus(tenantdb.EnumUsersStatusApproved))
	admin("POST /api/users/{id}/reject", h.setStatus(tenantdb.EnumUsersStatusRejected))
	admin("POST /api/users/{id}/reset-bounce", h.resetBounce)
	admin("GET /api/users/{id}", h.detail)
	admin("PUT /api/users/{id}/monte-ore-override", h.monteOreOverride)
	admin("PUT /api/users/{id}", h.update)
	admin("DELETE /api/users/{id}", h.remove)
	admin("POST /api/users/bulk-approve", h.bulkApprove)
	admin("POST /api/users/bulk-delete", h.bulkDelete)
	admin("POST /api/users/{id}/send-setup-link", h.sendSetupLink)
	admin("POST /api/users/send-setup-links-bulk", h.sendSetupLinksBulk)

	admin("GET /api/admin/users-overview", h.overview)
	admin("POST /api/admin/users-overview/realign", h.realign)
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

func identity(r *http.Request) auth.User {
	id, _ := auth.IdentityFromContext(r.Context())
	return id.User
}

// remoteHost è l'IP di RemoteAddr senza la porta.
func remoteHost(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// clock è l'ora attuale troncata al millisecondo, la precisione delle Date
// di JavaScript con cui la 1.x scrive i timestamp.
func (h *handlers) clock() time.Time {
	return h.now().UTC().Truncate(time.Millisecond)
}

// ---------------------------------------------------------------------------
// Database
// ---------------------------------------------------------------------------

var errNoTenantDB = errors.New("usersapi: nessun database dell'istituto nel contesto")

// txBeginner è la connessione del tenant che apre transazioni
// (*pgxpool.Conn).
type txBeginner interface {
	Begin(ctx context.Context) (pgx.Tx, error)
}

func tenantDB(r *http.Request) (tenantdb.DBTX, error) {
	db, ok := reqctx.TenantDB(r.Context())
	if !ok {
		return nil, errNoTenantDB
	}
	return db, nil
}

func queries(r *http.Request) (*tenantdb.Queries, error) {
	db, err := tenantDB(r)
	if err != nil {
		return nil, err
	}
	return tenantdb.New(db), nil
}

// inTx esegue fn in una transazione sulla connessione del tenant: commit se
// fn non dà errori, rollback altrimenti.
func inTx(r *http.Request, fn func(q *tenantdb.Queries) error) error {
	db, err := tenantDB(r)
	if err != nil {
		return err
	}
	b, ok := db.(txBeginner)
	if !ok {
		return fmt.Errorf("usersapi: la connessione del tenant (%T) non apre transazioni", db)
	}
	ctx := r.Context()
	tx, err := b.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	if err := fn(tenantdb.New(tx)); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// pathID legge {id} come PostgreSQL legge un INTEGER da testo (spazi ai
// lati, segno facoltativo, cifre). Un valore che PostgreSQL non accetta vale
// 0, che non trova nessun utente (404; la 1.x risponde 500).
func pathID(r *http.Request) int32 {
	s := strings.TrimSpace(r.PathValue("id"))
	id, err := strconv.ParseInt(s, 10, 32)
	if err != nil || id <= 0 {
		return 0
	}
	return int32(id)
}

// Messaggi e codici comuni della 1.x.
const (
	msgUserNotFound = "Utente non trovato"
	msgPasswordRule = "La password deve avere almeno 10 caratteri, con almeno una maiuscola e una cifra"
	msgFKViolation  = "Operazione bloccata: il record è ancora referenziato da altri dati"
)

func errUserNotFound() error {
	return apierror.New(apierror.CodeUserNotFound, msgUserNotFound, apierror.WithStatus(http.StatusNotFound))
}

// loadUser è User.findByPk della 1.x (paranoid) dentro una transazione, con
// la riga bloccata fino al commit. 404 USER_NOT_FOUND se non c'è.
func loadUser(ctx context.Context, q *tenantdb.Queries, id int32) (tenantdb.User, error) {
	u, err := q.UsersAdminByIDForUpdate(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return u, errUserNotFound()
	}
	return u, err
}

// pgKeyRE è il parsing del dettaglio di un vincolo UNIQUE fatto da Sequelize
// (query.js della 1.x): "Key (colonna, …)=(valore, …) already exists.".
var pgKeyRE = regexp.MustCompile(`Key \((.*?)\)=\((.*?)\)`)

// mapDBError traduce i vincoli violati come mapSequelizeError della 1.x
// (lib/dbErrors.js): UNIQUE → 409 UNIQUE_VIOLATION con le colonne in
// "fields", FK → 409 FK_VIOLATION, CHECK → 400 CHECK_VIOLATION. Gli altri
// errori restano invariati (500 generico).
func mapDBError(err error) error {
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) {
		return err
	}
	switch pgErr.Code {
	case "23505":
		fields := uniqueFields(pgErr)
		msg := "Esiste già un record con questi valori"
		if len(fields) > 0 {
			msg = "Esiste già un record con valore duplicato in: " + strings.Join(fields, ", ")
		}
		return apierror.New(apierror.CodeUniqueViolation, msg,
			apierror.WithStatus(http.StatusConflict), apierror.WithFields(fields...), apierror.WithCause(err))
	case "23503":
		return apierror.New(apierror.CodeFKViolation, msgFKViolation,
			apierror.WithStatus(http.StatusConflict), apierror.WithCause(err))
	case "23514":
		return apierror.New(apierror.CodeCheckViolation, "Dati non validi per i vincoli applicati", apierror.WithCause(err))
	}
	return err
}

// uniqueFields sono le colonne di un vincolo UNIQUE violato, come le ricava
// Sequelize dal dettaglio dell'errore.
func uniqueFields(pgErr *pgconn.PgError) []string {
	m := pgKeyRE.FindStringSubmatch(strings.ReplaceAll(pgErr.Detail, `"`, ""))
	if m == nil {
		return nil
	}
	return strings.Split(m[1], ", ")
}

// ---------------------------------------------------------------------------
// Risposte
// ---------------------------------------------------------------------------

// writeJSON scrive v come res.json di Express: nessun escape HTML, niente a
// capo finale.
func writeJSON(w http.ResponseWriter, status int, v any) error {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return err
	}
	data := bytes.TrimSuffix(buf.Bytes(), []byte("\n"))
	h := w.Header()
	h.Set("Content-Type", "application/json; charset=utf-8")
	h.Set("Content-Length", strconv.Itoa(len(data)))
	w.WriteHeader(status)
	_, _ = w.Write(data)
	return nil
}

// errorJSON è una risposta d'errore scritta direttamente dalla rotta
// (res.status(n).json({ error, code })), non dal gestore centrale.
func errorJSON(status int, msg string, code apierror.Code) error {
	return apierror.New(code, msg, apierror.WithStatus(status))
}
