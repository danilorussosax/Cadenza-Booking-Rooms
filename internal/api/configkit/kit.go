// Package configkit raccoglie gli attrezzi comuni ai pacchetti delle API di
// configurazione degli admin (rulesapi, quotasapi, mailadminapi, typesapi):
// composizione dei middleware, connessione al database dell'istituto,
// lettura del corpo con le conversioni di JavaScript, validatori di
// express-validator e risposte JSON come res.json di Express.
//
// Permessi: le rotte "admin" della 1.x (authenticate + requireRole('admin'))
// qui richiedono un admin con status "approved" (decisione del 10/12, difetto
// 13 del piano): un admin pending o rejected riceve 403 ACCOUNT_PENDING o
// ACCOUNT_REJECTED invece di usare le API di configurazione.
package configkit

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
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
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/tenancy"
)

// Mux è ciò su cui le Register montano le rotte: *http.ServeMux (test)
// oppure il Registrar di httpx.Router.Tenant, che le avvolge con tenant e DB.
type Mux interface {
	Handle(pattern string, handler http.Handler)
}

// Messaggi di middleware/auth.js della 1.x per l'admin non approvato.
const (
	msgAccountPending  = "Account in attesa di approvazione"
	msgAccountRejected = "Il tuo account è stato rifiutato dall'amministratore"
)

// Routes compone le catene dei middleware delle rotte di un pacchetto.
type Routes struct {
	mux          Mux
	authenticate func(http.Handler) http.Handler
}

// NewRoutes prepara la composizione; authenticate è authenticate della 1.x
// (obbligatorio: con nil va in panic, come le altre Register).
func NewRoutes(pkg string, mux Mux, authenticate func(http.Handler) http.Handler) Routes {
	if authenticate == nil {
		panic(pkg + ": Deps.Authenticate obbligatorio")
	}
	return Routes{mux: mux, authenticate: authenticate}
}

// Authed monta una rotta per qualsiasi utente autenticato (authenticate
// della 1.x, senza controllo dello stato di approvazione).
func (rt Routes) Authed(pattern string, fn apierror.HandlerFunc) {
	rt.mux.Handle(pattern, rt.authenticate(requireIdentity(fn)))
}

// Admin monta una rotta riservata agli admin approvati
// (authenticate + requireRole('admin') della 1.x, più lo stato approved).
func (rt Routes) Admin(pattern string, fn apierror.HandlerFunc) {
	rt.mux.Handle(pattern, rt.authenticate(access.Require(access.SettingsSystem)(requireIdentity(approvedAdmin(fn)))))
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

// approvedAdmin lascia passare solo l'admin con status "approved".
func approvedAdmin(next apierror.HandlerFunc) apierror.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		switch Identity(r).Status {
		case auth.StatusApproved:
			return next(w, r)
		case auth.StatusRejected:
			return apierror.New(apierror.CodeAccountRejected, msgAccountRejected, apierror.WithStatus(http.StatusForbidden))
		default:
			return apierror.New(apierror.CodeAccountPending, msgAccountPending, apierror.WithStatus(http.StatusForbidden))
		}
	}
}

// Identity è l'utente autenticato della richiesta (req.user della 1.x).
func Identity(r *http.Request) auth.User {
	id, _ := auth.IdentityFromContext(r.Context())
	return id.User
}

// ---------------------------------------------------------------------------
// Database
// ---------------------------------------------------------------------------

var errNoTenantDB = errors.New("configkit: nessun database dell'istituto nel contesto")

type txBeginner interface {
	Begin(ctx context.Context) (pgx.Tx, error)
}

// DB è la connessione al database dell'istituto della richiesta.
func DB(r *http.Request) (tenantdb.DBTX, error) {
	db, ok := reqctx.TenantDB(r.Context())
	if !ok {
		return nil, errNoTenantDB
	}
	return db, nil
}

// Queries sono le query sqlc sulla connessione dell'istituto.
func Queries(r *http.Request) (*tenantdb.Queries, error) {
	db, err := DB(r)
	if err != nil {
		return nil, err
	}
	return tenantdb.New(db), nil
}

// InTx esegue fn in una transazione sulla connessione dell'istituto: commit
// se fn non dà errori, rollback altrimenti. fn riceve anche la transazione
// per le query fuori da sqlc.
func InTx(r *http.Request, fn func(q *tenantdb.Queries, tx pgx.Tx) error) error {
	db, err := DB(r)
	if err != nil {
		return err
	}
	b, ok := db.(txBeginner)
	if !ok {
		return fmt.Errorf("configkit: la connessione del tenant (%T) non apre transazioni", db)
	}
	ctx := r.Context()
	tx, err := b.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	if err := fn(tenantdb.New(tx), tx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// IsNoRows dice se err è "nessuna riga".
func IsNoRows(err error) bool { return errors.Is(err, pgx.ErrNoRows) }

// PathInt32 legge {name} come PostgreSQL legge un INTEGER da testo (spazi ai
// lati, segno facoltativo, cifre). Un valore che PostgreSQL non accetta vale
// 0, che non trova nessuna riga: 404 come un id inesistente (la 1.x risponde
// 500 per l'errore di cast).
func PathInt32(r *http.Request, name string) int32 {
	s := strings.TrimSpace(r.PathValue(name))
	id, err := strconv.ParseInt(s, 10, 32)
	if err != nil || id <= 0 {
		return 0
	}
	return int32(id)
}

// pgKeyRE è il parsing del dettaglio di un vincolo UNIQUE fatto da Sequelize:
// "Key (colonna, …)=(valore, …) already exists.".
var pgKeyRE = regexp.MustCompile(`Key \((.*?)\)=\((.*?)\)`)

// MapDBError traduce i vincoli violati come mapSequelizeError della 1.x
// (lib/dbErrors.js): UNIQUE → 409 UNIQUE_VIOLATION con le colonne in
// "fields", FK → 409 FK_VIOLATION, CHECK → 400 CHECK_VIOLATION. Gli altri
// errori restano invariati (500 generico).
func MapDBError(err error) error {
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) {
		return err
	}
	switch pgErr.Code {
	case "23505":
		var fields []string
		if m := pgKeyRE.FindStringSubmatch(strings.ReplaceAll(pgErr.Detail, `"`, "")); m != nil {
			fields = strings.Split(m[1], ", ")
		}
		msg := "Esiste già un record con questi valori"
		if len(fields) > 0 {
			msg = "Esiste già un record con valore duplicato in: " + strings.Join(fields, ", ")
		}
		return apierror.New(apierror.CodeUniqueViolation, msg,
			apierror.WithStatus(http.StatusConflict), apierror.WithFields(fields...), apierror.WithCause(err))
	case "23503":
		return apierror.New(apierror.CodeFKViolation, "Operazione bloccata: il record è ancora referenziato da altri dati",
			apierror.WithStatus(http.StatusConflict), apierror.WithCause(err))
	case "23514":
		return apierror.New(apierror.CodeCheckViolation, "Dati non validi per i vincoli applicati", apierror.WithCause(err))
	}
	return err
}

// ---------------------------------------------------------------------------
// Tempo
// ---------------------------------------------------------------------------

var defaultLoc = func() *time.Location {
	loc, err := time.LoadLocation(tenancy.DefaultTimeZone)
	if err != nil {
		panic("configkit: fuso " + tenancy.DefaultTimeZone + " non disponibile: " + err.Error())
	}
	return loc
}()

// Location è il fuso dell'istituto: quello imposto (non nil), altrimenti
// quello del tenant della richiesta, altrimenti Europe/Rome (INSTITUTION_TZ
// della 1.x).
func Location(r *http.Request, forced *time.Location) *time.Location {
	if forced != nil {
		return forced
	}
	if t, ok := tenancy.FromContext(r.Context()); ok && t.TimeZone() != nil {
		return t.TimeZone()
	}
	return defaultLoc
}

// JSMillis tronca un istante al millisecondo, la precisione delle Date di
// JavaScript con cui la 1.x scrive i timestamp.
func JSMillis(t time.Time) time.Time { return t.UTC().Truncate(time.Millisecond) }

// ---------------------------------------------------------------------------
// Risposte
// ---------------------------------------------------------------------------

// WriteJSON scrive v come res.json di Express: nessun escape HTML, niente a
// capo finale.
func WriteJSON(w http.ResponseWriter, status int, v any) error {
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

// Float è un numero serializzato come JSON.stringify: NaN e ±Infinity
// diventano null (encoding/json li rifiuterebbe).
type Float float64

// MarshalJSON implementa json.Marshaler.
func (f Float) MarshalJSON() ([]byte, error) {
	v := float64(f)
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return []byte("null"), nil
	}
	return []byte(JSNumberString(v)), nil
}

// FloatPtr converte un *float64 nullable.
func FloatPtr(p *float64) *Float {
	if p == nil {
		return nil
	}
	v := Float(*p)
	return &v
}

// RawJSON restituisce il valore di una colonna json come lo rimanda
// Sequelize (JSON.parse e poi JSON.stringify): compatto; nil e "" → null.
func RawJSON(b []byte) json.RawMessage {
	if len(bytes.TrimSpace(b)) == 0 {
		return json.RawMessage("null")
	}
	var buf bytes.Buffer
	if err := json.Compact(&buf, b); err != nil {
		return json.RawMessage("null")
	}
	return json.RawMessage(buf.Bytes())
}
