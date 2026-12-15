// Package httpx compone i middleware del core in un ordine fisso:
//
//  1. tenancy.Resolve: host → istituto attivo, altrimenti 404/503 JSON;
//  2. connessione al database dell'istituto presa dal suo pool
//     (platform.PoolManager, Acquire con timeout), messa nel contesto con
//     reqctx.WithTenantDB e restituita a fine richiesta, anche dopo un panic;
//  3. i middleware trasversali di Options.Middlewares.TenantDB (rate limit,
//     origin guard, audit: vedi NewSecurity);
//  4. solo sulle rotte autenticate, auth.Service.Authenticate con lo
//     UserStore del tenant (authstore.Store), seguito da audit.CaptureActor.
//
// Options.Middlewares.Outer avvolge l'intero handler del Router (header di
// sicurezza, limite del body) e .Tenant sta fra 1 e 2.
//
// L'autenticazione non vale per tutte le rotte: Stack.Public e
// Stack.Authenticated avvolgono il singolo handler, Router li applica per
// pattern. Le sonde (/api/health) si montano con Router.Platform, fuori dalla
// risoluzione del tenant. Il lavoro (registro, DB) si fa solo per le rotte
// che esistono: una rotta sconosciuta risponde 404 JSON senza toccare nulla.
package httpx

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"sync"
	"uuid"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/audit"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/authstore"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/platform"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/reqctx"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/tenancy"
)

// Middleware avvolge un handler.
type Middleware func(http.Handler) http.Handler

// TenantConn è una connessione in prestito al database di un istituto.
type TenantConn interface {
	// DB è la connessione da usare nelle query. Con PoolConns è un
	// *pgxpool.Conn: chi vuole una transazione può fare un type assertion
	// a interface{ Begin(context.Context) (pgx.Tx, error) }.
	DB() tenantdb.DBTX
	// Release restituisce la connessione; deve essere idempotente.
	Release()
}

// TenantConns presta connessioni ai database degli istituti. Acquire deve
// rispettare un proprio timeout (platform.PoolConfig.AcquireTimeout) oltre
// alla scadenza di ctx.
type TenantConns interface {
	Acquire(ctx context.Context, tenantID uuid.UUID) (TenantConn, error)
}

// PoolConns adatta platform.PoolManager a TenantConns.
func PoolConns(m *platform.PoolManager[*pgxpool.Conn]) TenantConns {
	if m == nil {
		panic("httpx: PoolConns senza PoolManager")
	}
	return poolConns{m}
}

type poolConns struct {
	m *platform.PoolManager[*pgxpool.Conn]
}

func (p poolConns) Acquire(ctx context.Context, id uuid.UUID) (TenantConn, error) {
	l, err := p.m.Acquire(ctx, id)
	if err != nil {
		return nil, err
	}
	return lease{l}, nil
}

type lease struct {
	l *platform.Lease[*pgxpool.Conn]
}

func (l lease) DB() tenantdb.DBTX { return l.l.Conn() }
func (l lease) Release()          { l.l.Release() }

// Options configura lo Stack.
type Options struct {
	// Registry risolve gli host (di norma un *tenancy.CachedRegistry).
	Registry tenancy.Registry
	// Tenancy sono le opzioni di tenancy.Resolve (Domain obbligatorio).
	Tenancy tenancy.Options
	// Conns presta le connessioni ai database degli istituti.
	Conns TenantConns
	// Auth è il servizio di autenticazione.
	Auth *auth.Service
	// Users carica gli utenti; nil → authstore.Store{} (DB del tenant).
	Users auth.UserStore
	// Logger; nil → slog.Default().
	Logger *slog.Logger
	// Middlewares sono i middleware trasversali (NewSecurity); zero = nessuno.
	Middlewares Middlewares
}

// Stack contiene le catene di middleware già composte. È immutabile e sicuro
// per l'uso concorrente.
type Stack struct {
	resolve Middleware
	authn   Middleware
	conns   TenantConns
	log     *slog.Logger
	outer   Middleware // Middlewares.Outer
	tenant  Middleware // Middlewares.Tenant
	afterDB Middleware // Middlewares.TenantDB
}

// NewStack compone i middleware. Gli errori sono di cablaggio, all'avvio.
func NewStack(opts Options) (*Stack, error) {
	switch {
	case opts.Registry == nil:
		return nil, errors.New("httpx: Registry mancante")
	case opts.Tenancy.Domain.IsZero():
		return nil, errors.New("httpx: dominio base mancante")
	case opts.Conns == nil:
		return nil, errors.New("httpx: Conns mancante")
	case opts.Auth == nil:
		return nil, errors.New("httpx: Auth mancante")
	}
	log := opts.Logger
	if log == nil {
		log = slog.Default()
	}
	if opts.Tenancy.Logger == nil {
		opts.Tenancy.Logger = log
	}
	users := opts.Users
	if users == nil {
		users = authstore.Store{}
	}
	// CaptureActor passa l'utente autenticato al middleware di audit, che
	// sta più in alto nella catena e non vede il contesto a valle.
	return &Stack{
		resolve: tenancy.Resolve(opts.Registry, opts.Tenancy),
		authn:   Chain(opts.Auth.Authenticate(users), audit.CaptureActor),
		conns:   opts.Conns,
		log:     log.With("component", "httpx"),
		outer:   Chain(opts.Middlewares.Outer...),
		tenant:  Chain(opts.Middlewares.Tenant...),
		afterDB: Chain(opts.Middlewares.TenantDB...),
	}, nil
}

// Public avvolge h con tenant e connessione al DB, senza autenticazione
// (login, dati pubblici dell'istituto, registrazione).
func (s *Stack) Public(h http.Handler) http.Handler {
	return s.resolve(s.tenant(s.tenantDB(s.afterDB(h))))
}

// Authenticated avvolge h con tenant, connessione al DB e autenticazione:
// h trova l'utente con auth.IdentityFromContext. Ruoli, approvazione e
// profilo (auth.RequireRole, auth.RequireApproved, …) si aggiungono attorno
// a h, dentro questa catena.
func (s *Stack) Authenticated(h http.Handler) http.Handler {
	return s.Public(s.authn(h))
}

// RequireUser applica solo l'autenticazione, per rotte già dentro la catena
// Public (tenant e DB presenti): è il middleware da passare ai pacchetti API
// che montano rotte con e senza login sullo stesso Registrar di Router.Tenant.
func (s *Stack) RequireUser(h http.Handler) http.Handler { return s.authn(h) }

// tenantDB prende la connessione del tenant risolto e la rilascia a fine
// richiesta. Il rilascio è in un defer: avviene anche se h va in panic (e
// pgxpool distrugge una connessione lasciata a metà transazione).
func (s *Stack) tenantDB(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		t, ok := tenancy.FromContext(ctx)
		if !ok {
			// Solo un errore di cablaggio può portare qui senza tenant.
			s.log.ErrorContext(ctx, "connessione al DB richiesta senza tenant nel contesto")
			apierror.Write(w, apierror.New(apierror.CodeInternal, "", apierror.WithStatus(http.StatusInternalServerError)))
			return
		}
		id, err := uuid.Parse(t.ID())
		if err != nil {
			s.log.ErrorContext(ctx, "ID tenant non valido", "tenant", t)
			apierror.Write(w, apierror.New(apierror.CodeInternal, "", apierror.WithStatus(http.StatusInternalServerError)))
			return
		}
		conn, err := s.conns.Acquire(ctx, id)
		if err != nil {
			s.acquireFailed(w, r, t, err)
			return
		}
		defer conn.Release()
		next.ServeHTTP(w, r.WithContext(reqctx.WithTenantDB(ctx, conn.DB())))
	})
}

// acquireFailed risponde 503 senza dettagli: il motivo (pool saturo, DB
// irraggiungibile, segreto mancante) resta nei log, mai nella risposta.
func (s *Stack) acquireFailed(w http.ResponseWriter, r *http.Request, t tenancy.Tenant, err error) {
	ctx := r.Context()
	switch {
	case errors.Is(err, context.Canceled):
		s.log.DebugContext(ctx, "richiesta annullata in attesa del DB", "tenant", t)
	case errors.Is(err, platform.ErrAcquireTimeout):
		s.log.WarnContext(ctx, "nessuna connessione libera al DB del tenant", "tenant", t, "err", err)
		w.Header().Set("Retry-After", "1")
	default:
		s.log.ErrorContext(ctx, "DB del tenant non disponibile", "tenant", t, "err", err)
	}
	w.Header().Set("Cache-Control", "no-store")
	apierror.Write(w, apierror.HTTP(http.StatusServiceUnavailable, "Servizio temporaneamente non disponibile"))
}

// Router monta le rotte su un http.ServeMux scegliendo la catena per
// pattern. Gli handler degli altri pacchetti possono anche ricevere Mux() e
// lo Stack e avvolgersi da sé con Public e Authenticated.
type Router struct {
	mux   *http.ServeMux
	stack *Stack
	// patterns sono i pattern montati tramite il Router (Platform, Public,
	// Authenticated, Tenant): servono ai test che verificano le rotte.
	mu       sync.Mutex
	patterns []string
	// web e webAccepts: interfaccia web per le richieste senza rotta (Web).
	web        http.Handler
	webAccepts func(*http.Request) bool
}

// NewRouter crea un router con un mux nuovo.
func NewRouter(s *Stack) *Router {
	if s == nil {
		panic("httpx: NewRouter senza Stack")
	}
	return &Router{mux: http.NewServeMux(), stack: s}
}

// Platform monta h senza tenant né autenticazione (sonde operative).
func (rt *Router) Platform(pattern string, h http.Handler) {
	rt.record(pattern)
	rt.mux.Handle(pattern, h)
}

// Public monta h con tenant e DB, senza autenticazione.
func (rt *Router) Public(pattern string, h http.Handler) {
	rt.record(pattern)
	rt.mux.Handle(pattern, rt.stack.Public(h))
}

// Authenticated monta h con tenant, DB e autenticazione.
func (rt *Router) Authenticated(pattern string, h http.Handler) {
	rt.record(pattern)
	rt.mux.Handle(pattern, rt.stack.Authenticated(h))
}

// record ricorda un pattern montato.
func (rt *Router) record(pattern string) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	rt.patterns = append(rt.patterns, pattern)
}

// Patterns restituisce i pattern montati tramite Platform, Public,
// Authenticated e Tenant, in ordine di registrazione. Le rotte montate
// direttamente su Mux() non compaiono: per questo il core non le usa.
func (rt *Router) Patterns() []string {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	return slices.Clone(rt.patterns)
}

// Mux restituisce il mux sottostante, per le funzioni Register degli altri
// pacchetti.
func (rt *Router) Mux() *http.ServeMux { return rt.mux }

// Registrar è ciò che le funzioni Register dei pacchetti API usano per montare
// le rotte; *http.ServeMux lo soddisfa (nei test dei pacchetti).
type Registrar interface {
	Handle(pattern string, h http.Handler)
}

// Tenant restituisce un Registrar che monta ogni rotta dentro la catena
// Public (tenant e connessione al DB): le rotte che richiedono login si
// avvolgono in più con Stack.RequireUser. Le rotte non registrate restano
// fuori dalla catena e rispondono 404/405 JSON senza toccare il registro.
func (rt *Router) Tenant() Registrar { return tenantRegistrar{rt} }

type tenantRegistrar struct{ rt *Router }

func (t tenantRegistrar) Handle(pattern string, h http.Handler) { t.rt.Public(pattern, h) }

// Stack restituisce lo stack del router.
func (rt *Router) Stack() *Stack { return rt.stack }

// Web monta l'interfaccia web: riceve le richieste che nessuna rotta
// riconosce e per cui accepts è vero (web.Accepts: GET e HEAD fuori da /api).
// Tutto il resto, /api/* sconosciute comprese, resta 404/405 JSON. Passa
// dai middleware Outer (header di sicurezza) ma non dalla risoluzione del
// tenant: i file sono gli stessi per ogni istituto.
func (rt *Router) Web(h http.Handler, accepts func(*http.Request) bool) {
	rt.web, rt.webAccepts = h, accepts
}

// Handler restituisce l'handler completo: recupero dai panic, middleware
// Outer dello Stack (header di sicurezza, limite del body) e 404/405 in JSON
// per le rotte sconosciute (apierror.JSONFallback), salvo quelle
// dell'interfaccia web (Web).
func (rt *Router) Handler() http.Handler {
	h := apierror.JSONFallback(rt.mux)
	if rt.web != nil {
		api, web, accepts := h, rt.web, rt.webAccepts
		h = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if accepts(r) {
				if _, pattern := rt.mux.Handler(r); pattern == "" {
					web.ServeHTTP(w, r)
					return
				}
			}
			api.ServeHTTP(w, r)
		})
	}
	return Recover(rt.stack.log)(rt.stack.outer(h))
}
