// Comando core: API HTTP del dominio (prenotazioni, Monte Ore, strutture,
// utenti). È l'unico processo che scrive nei database degli istituti.
//
// Composizione: configurazione (internal/config) → pool del registro
// cadenza_platform con le sue migrazioni → cache del registro → gestore dei
// pool dei tenant → autenticazione → rotte. Variabili d'ambiente: vedi
// internal/config (CORE_ADDR, PLATFORM_DATABASE_URL, TENANT_BASE_DOMAIN,
// TENANT_DSN_TEMPLATE, JWT_SECRET, …) e LOG_LEVEL.
//
// Arresto ordinato su SIGTERM: prima il server HTTP smette di accettare e
// finisce le richieste in corso, poi si chiudono i pool dei tenant (che
// aspettano i prestiti ancora aperti) e infine il pool del registro.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/config"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/health"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/httpx"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/platform"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/service"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/tenancy"
)

// closeTimeout è il tempo concesso alla chiusura dei pool dopo lo shutdown
// del server HTTP.
const closeTimeout = 10 * time.Second

func main() {
	service.Main("core", func(ctx context.Context, log *slog.Logger) error {
		cfg, err := config.Load(os.Getenv)
		if err != nil {
			return err
		}
		a, err := newApp(ctx, cfg, log)
		if err != nil {
			return err
		}
		defer a.close(log)
		return service.ServeHTTP(ctx, log, cfg.Addr, a.handler, nil)
	})
}

// app tiene le risorse del processo da chiudere allo spegnimento.
type app struct {
	platformPool *pgxpool.Pool
	pools        *platform.PoolManager[*pgxpool.Conn]
	registry     *tenancy.CachedRegistry
	auth         *auth.Service
	handler      http.Handler
}

// newApp apre le risorse e compone le rotte. extra, se presenti, montano
// rotte aggiuntive (i test le usano per una rotta autenticata di prova).
func newApp(ctx context.Context, cfg config.Core, log *slog.Logger, extra ...func(*httpx.Router)) (a *app, err error) {
	log.Info("configurazione", "config", cfg.String())

	pcfg, err := pgxpool.ParseConfig(cfg.PlatformDatabaseURL)
	if err != nil {
		return nil, errors.New("PLATFORM_DATABASE_URL non valida") // il dettaglio può contenere la password
	}
	pcfg.MaxConns = cfg.PlatformMaxConns
	ppool, err := pgxpool.NewWithConfig(ctx, pcfg)
	if err != nil {
		return nil, fmt.Errorf("pool del registro: %w", err)
	}
	defer func() {
		if err != nil {
			ppool.Close()
		}
	}()
	pingCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	err = ppool.Ping(pingCtx)
	cancel()
	if err != nil {
		return nil, fmt.Errorf("registro irraggiungibile: %w", err)
	}
	v, err := platform.Migrate(ctx, ppool, log)
	if err != nil {
		return nil, err
	}
	log.Info("registro pronto", "schema_version", v)

	repo := platform.NewRepository(ppool)
	registry := tenancy.NewCachedRegistry(platform.NewTenancyRegistry(repo), tenancy.CacheOptions{
		TTL:         cfg.RegistryCacheTTL,
		NegativeTTL: cfg.RegistryCacheNegativeTTL,
	})

	secrets, err := newSecretStore(cfg)
	if err != nil {
		return nil, err
	}
	tp := cfg.TenantPools
	opener := platform.NewPgxOpener(tenantDSN(repo, secrets), platform.PgxPoolSettings{
		MaxConns:        int32(tp.MaxConnsPerTenant),
		MaxConnIdleTime: tp.ConnIdleTime,
		MaxConnLifetime: tp.ConnMaxLifetime,
	})
	pools, err := platform.NewPoolManager(opener, platform.PoolConfig{
		MaxConns:          tp.MaxConns,
		MaxConnsPerTenant: tp.MaxConnsPerTenant,
		AcquireTimeout:    tp.AcquireTimeout,
		IdleTimeout:       tp.IdleTimeout,
	})
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			_ = pools.Close(context.Background())
		}
	}()

	authSvc, err := auth.New(auth.Config{
		Secret:         cfg.JWTSecret,
		TTL:            cfg.JWTTTL,
		TwoFAGraceDays: cfg.TwoFAGraceDays,
		OnError: func(w http.ResponseWriter, r *http.Request, err error) {
			log.ErrorContext(r.Context(), "autenticazione: lettura utente fallita", "err", err)
			apierror.Write(w, apierror.New(apierror.CodeInternal, "", apierror.WithStatus(http.StatusInternalServerError)))
		},
	})
	if err != nil {
		return nil, err
	}

	stack, err := httpx.NewStack(httpx.Options{
		Registry: registry,
		Tenancy: tenancy.Options{
			Domain:             cfg.BaseDomain,
			TrustForwardedHost: cfg.TrustForwardedHost,
			Logger:             log,
		},
		Conns:  httpx.PoolConns(pools),
		Auth:   authSvc,
		Logger: log,
	})
	if err != nil {
		return nil, err
	}

	return &app{
		platformPool: ppool,
		pools:        pools,
		registry:     registry,
		auth:         authSvc,
		handler:      routes(routeDeps{Stack: stack, Auth: authSvc, DB: ppool}, extra...),
	}, nil
}

// close libera le risorse dopo lo shutdown del server HTTP.
func (a *app) close(log *slog.Logger) {
	ctx, cancel := context.WithTimeout(context.Background(), closeTimeout)
	defer cancel()
	if err := a.pools.Close(ctx); err != nil {
		log.Warn("chiusura pool dei tenant", "err", err)
	}
	a.platformPool.Close()
}

// newSecretStore sceglie l'archivio delle credenziali dei DB tenant.
func newSecretStore(cfg config.Core) (config.SecretStore, error) {
	switch cfg.SecretStore {
	case config.SecretStoreDSNTemplate:
		return config.NewDSNTemplateStore(cfg.TenantDSNTemplate)
	default:
		return nil, fmt.Errorf("archivio dei segreti %q non supportato", cfg.SecretStore)
	}
}

// tenantDSN risolve la DSN di un istituto dal registro: db_secret_ref e
// db_name passano dall'archivio dei segreti. Si chiama solo all'apertura di
// un pool, non a ogni richiesta.
func tenantDSN(repo *platform.Repository, secrets config.SecretStore) platform.DSNFunc {
	return func(ctx context.Context, id uuid.UUID) (string, error) {
		inst, err := repo.Get(ctx, id)
		if err != nil {
			return "", fmt.Errorf("istituto %s: %w", id, err)
		}
		if !inst.Status.Serviceable() {
			return "", fmt.Errorf("istituto %s in stato %s: database non servibile", id, inst.Status)
		}
		return secrets.TenantDSN(ctx, inst.DBSecretRef, inst.DBName)
	}
}

// pinger è la dipendenza della sonda di readiness.
type pinger interface {
	Ping(ctx context.Context) error
}

// routeDeps sono le dipendenze delle rotte.
type routeDeps struct {
	Stack *httpx.Stack  // catene Public e Authenticated
	Auth  *auth.Service // firma e verifica dei token (login)
	DB    pinger        // registro, per la readiness
}

// routes compone l'handler HTTP del core.
func routes(d routeDeps, extra ...func(*httpx.Router)) http.Handler {
	rt := httpx.NewRouter(d.Stack)

	// Sonde operative: fuori dalla risoluzione del tenant, rispondono su
	// qualunque host (deploy.sh e il monitoraggio le interrogano per IP).
	rt.Platform("GET /api/health", health.Liveness(nil))
	rt.Platform("GET /api/ready", readiness(d.DB))

	// Punto di aggancio delle API di dominio. Ogni pacchetto riceve il mux e
	// le catene di middleware e sceglie per ogni rotta quella giusta; gli
	// handler leggono tenant (tenancy.FromContext), connessione
	// (reqctx.Queries / reqctx.TenantDB) e utente (auth.IdentityFromContext):
	//
	//	authapi.Register(rt.Mux(), authapi.Deps{
	//		Public:        d.Stack.Public,        // login, registrazione
	//		Authenticated: d.Stack.Authenticated, // /api/auth/me, logout, …
	//		Auth:          d.Auth,                // firma dei token
	//	})
	//	structureapi.Register(rt.Mux(), structureapi.Deps{
	//		Public:        d.Stack.Public,
	//		Authenticated: d.Stack.Authenticated,
	//	})
	//
	// In alternativa: rt.Public(pattern, h) e rt.Authenticated(pattern, h).
	_ = d.Auth

	for _, f := range extra {
		f(rt)
	}
	return rt.Handler()
}

// readiness risponde come /api/ready della 1.x:
// {"status":"ready"|"not_ready","checks":{"database":{"ok":…}},"timestamp":…}.
// Il database controllato è il registro: senza registro nessun istituto è
// raggiungibile. Il messaggio d'errore del driver non esce mai.
func readiness(db pinger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		type check struct {
			OK        bool   `json:"ok"`
			LatencyMs *int64 `json:"latencyMs,omitempty"`
			Error     string `json:"error,omitempty"`
		}
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		start := time.Now()
		dbCheck := check{OK: true}
		status, code := "ready", http.StatusOK
		if err := db.Ping(ctx); err != nil {
			slog.Default().WarnContext(r.Context(), "readiness: registro irraggiungibile", "err", err)
			dbCheck = check{Error: "database_unreachable"}
			status, code = "not_ready", http.StatusServiceUnavailable
		} else {
			dbCheck.LatencyMs = ptr(time.Since(start).Milliseconds())
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(struct {
			Status    string           `json:"status"`
			Checks    map[string]check `json:"checks"`
			Timestamp string           `json:"timestamp"`
		}{status, map[string]check{"database": dbCheck}, time.Now().UTC().Format("2006-01-02T15:04:05.000Z07:00")})
	}
}

func ptr[T any](v T) *T { return &v }
