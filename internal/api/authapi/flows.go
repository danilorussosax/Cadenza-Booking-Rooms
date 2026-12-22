package authapi

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	mrand "math/rand/v2"
	"net"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/reqctx"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// registerFlows monta le rotte oltre a login, profilo e logout. I pattern
// coincidono con quelli dei limiter di httpx.Security.Routes.
func (h *handler) registerFlows(mux Mux) {
	protect := h.protect
	mux.Handle("POST /api/auth/register", apierror.Handler(h.register))

	mux.Handle("POST /api/auth/2fa/setup", protect(apierror.Handler(h.twoFASetup)))
	mux.Handle("POST /api/auth/2fa/resend", apierror.Handler(h.twoFAResend))
	mux.Handle("POST /api/auth/2fa/verify", apierror.Handler(h.twoFAVerify))
	mux.Handle("POST /api/auth/2fa/recovery", protect(apierror.Handler(h.twoFARecovery)))
	mux.Handle("POST /api/auth/2fa/disable", protect(apierror.Handler(h.twoFADisable)))
	mux.Handle("GET /api/auth/2fa/status", protect(apierror.Handler(h.twoFAStatus)))

	mux.Handle("POST /api/auth/change-password", protect(apierror.Handler(h.changePassword)))
	mux.Handle("POST /api/auth/forgot-password", apierror.Handler(h.forgotPassword))
	// Express accetta anche la barra finale (routing non strict): il limiter
	// ha entrambi i pattern.
	mux.Handle("GET /api/auth/reset-password/{token}/validate", apierror.Handler(h.validateResetToken))
	mux.Handle("GET /api/auth/reset-password/{token}/validate/", apierror.Handler(h.validateResetToken))
	mux.Handle("POST /api/auth/reset-password", apierror.Handler(h.resetPassword))

	mux.Handle("GET /api/auth/ical-token", protect(apierror.Handler(h.getIcalToken)))
	mux.Handle("POST /api/auth/ical-token", protect(apierror.Handler(h.regenerateIcalToken)))

	if h.photos != nil {
		mux.Handle("POST /api/auth/me/photo", protect(apierror.Handler(h.uploadPhoto)))
		mux.Handle("DELETE /api/auth/me/photo", protect(apierror.Handler(h.deletePhoto)))
	}

	mux.Handle("GET /api/auth/providers", http.HandlerFunc(h.oauth.providers))
	mux.Handle("GET /api/auth/portale", portal(h.cfg.PortalURL))
	mux.Handle("GET /api/auth/uscita", http.HandlerFunc(uscita))
	mux.Handle("GET /api/auth/uscita.js", http.HandlerFunc(uscitaJS))
	mux.Handle("GET /api/auth/google", http.HandlerFunc(h.oauth.start(providerGoogle)))
	mux.Handle("GET /api/auth/google/callback", http.HandlerFunc(h.oauth.callback(providerGoogle)))
	mux.Handle("GET /api/auth/microsoft", http.HandlerFunc(h.oauth.start(providerMicrosoft)))
	mux.Handle("GET /api/auth/microsoft/callback", http.HandlerFunc(h.oauth.callback(providerMicrosoft)))
}

// withAuth esegue next dietro Deps.RequireAuth dentro un handler già in
// corso: è authenticate(req, res, cb) delle rotte "duali" della 1.x
// (/2fa/resend e /2fa/verify senza tempToken).
func (h *handler) withAuth(w http.ResponseWriter, r *http.Request, next func(http.ResponseWriter, *http.Request) error) error {
	h.protect(apierror.Handler(next)).ServeHTTP(w, r)
	return nil
}

// Random è la sorgente di casualità dei codici 2FA e dei token (reset,
// iCal, codici di recupero). I test la sostituiscono per avere codici noti.
type Random interface {
	// Code restituisce un codice di 6 cifre (zeri iniziali compresi).
	Code() (string, error)
	// Bytes restituisce n byte casuali.
	Bytes(n int) ([]byte, error)
}

// CryptoRandom è Random su crypto/rand, come crypto.randomInt e
// crypto.randomBytes della 1.x.
type CryptoRandom struct{}

// Code implementa Random.
func (CryptoRandom) Code() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%06d", n.Int64()), nil
}

// Bytes implementa Random.
func (CryptoRandom) Bytes(n int) ([]byte, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return nil, err
	}
	return b, nil
}

// RequestOrigin è l'origine pubblica ricavata dalla richiesta: https se la
// connessione è TLS, altrimenti http, più l'host. È sicura solo dietro il
// tenant resolver, che rifiuta gli host che non sono di un istituto; dietro
// un proxy TLS va sostituita (Deps.PublicOrigin) con l'origine canonica.
func RequestOrigin(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}

// remoteIP è l'IP del client senza porta, quando manca Deps.ClientIP.
func remoteIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func defaultLocation() *time.Location {
	loc, err := time.LoadLocation("Europe/Rome")
	if err != nil {
		return time.UTC
	}
	return loc
}

func sleepContext(ctx context.Context, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}

// --- transazioni ------------------------------------------------------------

// txBeginner apre transazioni: *pgxpool.Conn, *pgxpool.Pool, *pgx.Conn.
type txBeginner interface {
	BeginTx(ctx context.Context, opts pgx.TxOptions) (pgx.Tx, error)
}

// Politica di withSerializableRetry della 1.x: 10 retry, backoff
// esponenziale da 5 ms con tetto a 250 ms più un po' di jitter.
const (
	serialMaxRetries = 10
	serialBaseDelay  = 5 * time.Millisecond
	serialMaxDelay   = 250 * time.Millisecond
	serialJitter     = 15 * time.Millisecond
)

const msgContention = "Troppe richieste concorrenti su questa risorsa, riprova fra qualche istante"

// serializable esegue fn in una transazione SERIALIZABLE e la ritenta sugli
// errori di serializzazione e di deadlock (lib/serializableTx.js). fn deve
// rifare tutto il lavoro a ogni tentativo; il suo errore di dominio annulla
// la transazione e arriva al chiamante. Esauriti i tentativi: 409
// TOO_MUCH_CONTENTION, come la 1.x.
//
// commitOnError, se vero, conferma la transazione anche quando fn
// restituisce un *apierror.Error: serve a verifyFactor, i cui tentativi
// falliti devono restare salvati.
func serializable(ctx context.Context, commitOnError bool, fn func(q *tenantdb.Queries) error) error {
	db, ok := reqctx.TenantDB(ctx)
	if !ok {
		return errNoTenantDB
	}
	b, ok := db.(txBeginner)
	if !ok {
		return fmt.Errorf("authapi: la connessione del tenant (%T) non apre transazioni", db)
	}
	var last error
	for attempt := 0; attempt <= serialMaxRetries; attempt++ {
		if attempt > 0 {
			d := serialBaseDelay << min(attempt-1, 20)
			if d > serialMaxDelay || d <= 0 {
				d = serialMaxDelay
			}
			d += mrand.N(serialJitter)
			sleepContext(ctx, d)
			if err := ctx.Err(); err != nil {
				return err
			}
		}
		last = runTx(ctx, b, commitOnError, fn)
		if !isRetryable(last) {
			return last
		}
	}
	return apierror.New(apierror.CodeTooMuchContention, msgContention,
		apierror.WithStatus(http.StatusConflict), apierror.WithCause(last))
}

func runTx(ctx context.Context, b txBeginner, commitOnError bool, fn func(q *tenantdb.Queries) error) error {
	tx, err := b.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.Serializable})
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	ferr := fn(tenantdb.New(tx))
	var domain *apierror.Error
	if ferr != nil && !(commitOnError && errors.As(ferr, &domain)) {
		return ferr
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	return ferr
}

func isRetryable(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && (pg.Code == "40001" || pg.Code == "40P01")
}

// errTokenRevoked è l'esito di mutateUser quando l'utente non è più attivo
// o la sua tokenVersion è cambiata.
func errTokenRevoked() error {
	return apierror.New(apierror.CodeTokenRevoked, msgTokenRevoked, apierror.WithStatus(http.StatusUnauthorized))
}

// lockUser è la prima parte di mutateUser della 1.x: l'utente con lock FOR
// UPDATE; assente, disattivato o con un'altra tokenVersion → TOKEN_REVOKED.
func lockUser(ctx context.Context, q *tenantdb.Queries, id, tokenVersion int64) (tenantdb.User, error) {
	if id < 1 || id > 1<<31-1 {
		return tenantdb.User{}, errTokenRevoked()
	}
	u, err := q.AuthFlowUserForUpdate(ctx, int32(id))
	if errors.Is(err, pgx.ErrNoRows) {
		return tenantdb.User{}, errTokenRevoked()
	}
	if err != nil {
		return tenantdb.User{}, err
	}
	if u.IsActive == nil || !*u.IsActive || int64(u.TokenVersion) != tokenVersion {
		return tenantdb.User{}, errTokenRevoked()
	}
	return u, nil
}

// hashPassword cifra la password con bcrypt. Come bcryptjs contano solo i
// primi 72 byte. A differenza della 1.x, una password che comincia con "$2"
// viene cifrata comunque: l'hook di Sequelize la prendeva per un hash già
// fatto e la salvava in chiaro.
func (h *handler) hashPassword(plain string) (*string, error) {
	b := []byte(plain)
	if len(b) > 72 {
		b = b[:72]
	}
	s, err := hashBcrypt(string(b), h.cfg.BcryptCost)
	if err != nil {
		return nil, err
	}
	return &s, nil
}
