// Comando core: API HTTP del dominio (prenotazioni, Monte Ore, strutture,
// utenti). È l'unico processo che scrive nei database degli istituti.
//
// Composizione: configurazione (internal/config) → pool del registro
// cadenza_platform con le sue migrazioni → cache del registro → gestore dei
// pool dei tenant → autenticazione → rotte. Variabili d'ambiente: vedi
// internal/config (CORE_ADDR, PLATFORM_DATABASE_URL, TENANT_BASE_DOMAIN,
// TENANT_DSN_TEMPLATE, JWT_SECRET, …) e LOG_LEVEL; in più:
//
//   - UPLOADS_DIR: cartella dei file caricati (logo, foto, locandine), una
//     sottocartella per istituto, servita come /storage/<file>;
//   - BACKUP_DIR e BACKUP_* (config.LoadBackup): backup per istituto,
//     condivisi con il worker;
//   - TENANT_PUBLIC_SCHEME e TENANT_PUBLIC_PORT (config.LoadTenantURL):
//     origine pubblica di ogni istituto per i link delle mail e i redirect;
//   - SECURITY_MAIL_SYNC, SECURITY_MAIL_TIMEOUT e SMTP_*
//     (config.LoadSecurityMail): invio immediato delle mail di sicurezza;
//   - CADENZA_MODE (saas o selfhost): in selfhost un solo istituto,
//     raggiungibile dagli host di PUBLIC_URL, con tutti i moduli; all'avvio
//     il registro si riallinea alla configurazione e il database
//     dell'istituto riceve le migrazioni mancanti (internal/selfhost);
//   - WEB_DIR: cartella della build del frontend (frontend/dist), servita
//     con il fallback della SPA come la 1.x (internal/web); senza, solo API.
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
	netmail "net/mail"
	"os"
	"path/filepath"
	"slices"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/access"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/accessapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/analyticsapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/announcementsapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/auditapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/authapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/backupsapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/bookingsapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/bookingsextraapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/bookingsreadapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/bookingtemplatesapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/docsapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/gdprapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/icalapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/importapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/loanconfigapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/loansapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/mailadminapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/messagingapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/monteoreadminapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/monteoreapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/oauthadminapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/opsapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/publicapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/quotasapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/rulesapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/structureapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/typesapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/usersapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/waitlistapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/backup"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/booking/lifecycle"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/booking/validate"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/booking/waitlist"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/config"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/health"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/httpx"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/importer"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/loan"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/mail"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/messaging"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/monteore"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/monteore/bookingadapter"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/outbox"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/platform"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/selfhost"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/service"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/settingscrypt"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/storage"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/tenancy"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/tenanturl"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/web"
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
	var src tenancy.Registry = platform.NewTenancyRegistry(repo)
	if cfg.Mode == config.ModeSelfHost {
		// Self-hosted: l'istituto installato ha tutti i moduli; l'admin li
		// accende e spegne come nella 1.x.
		src = tenancy.FullEntitlement(src)
	}
	registry := tenancy.NewCachedRegistry(src, tenancy.CacheOptions{
		TTL:         cfg.RegistryCacheTTL,
		NegativeTTL: cfg.RegistryCacheNegativeTTL,
	})

	secrets, err := newSecretStore(cfg)
	if err != nil {
		return nil, err
	}
	if cfg.Mode == config.ModeSelfHost {
		// Aggiornamenti automatici: host e moduli dalla configurazione,
		// migrazioni mancanti del database dell'istituto (con lock).
		res, err := selfhost.Reconcile(ctx, selfhost.ReconcileOptions{Repo: repo, Secrets: secrets, SelfHost: cfg.SelfHost, Log: log})
		switch {
		case errors.Is(err, selfhost.ErrNotSetUp):
			log.Warn("nessun istituto configurato: eseguire «cadenza setup»; fino ad allora le API rispondono 404 TENANT_NOT_FOUND",
				"public_url", cfg.SelfHost.PublicURL)
		case err != nil:
			return nil, err
		default:
			log.Info("istituto pronto", "public_url", cfg.SelfHost.PublicURL, "stato", res.Institute.Status,
				"schema_version", res.SchemaVersion)
		}
	}

	// Interfaccia web (WEB_DIR, di solito frontend/dist): facoltativa, senza
	// il core serve solo le API (sviluppo con Vite, o un altro server
	// davanti).
	var webUI *web.Handler
	if dir := os.Getenv("WEB_DIR"); dir != "" {
		webUI, err = web.New(web.Options{Dir: dir, LogoAppDir: os.Getenv("APP_ICONS_DIR")})
		if err != nil {
			return nil, err
		}
		log.Info("interfaccia web", "dir", webUI.Dir())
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
		// L'obbligo del 2FA vale anche per chi ha permessi sensibili da un ruolo
		// configurabile (ADR-001, regola 5), non solo per gli admin.
		TwoFARequired: access.RequiresTwoFA,
		OnError: func(w http.ResponseWriter, r *http.Request, err error) {
			log.ErrorContext(r.Context(), "autenticazione: lettura utente fallita", "err", err)
			apierror.Write(w, apierror.New(apierror.CodeInternal, "", apierror.WithStatus(http.StatusInternalServerError)))
		},
	})
	if err != nil {
		return nil, err
	}

	// Middleware trasversali della 1.x (app.js): header di sicurezza, limite
	// del body, rate limit, origin guard, audit con catena di hash.
	secCfg, err := httpx.LoadSecurityConfig(os.Getenv, cfg.Production())
	if err != nil {
		return nil, err
	}
	sec, err := httpx.NewSecurity(secCfg, httpx.SecurityDeps{
		Domain: cfg.BaseDomain,
		Tokens: authSvc.Tokens,
		Logger: log,
	})
	if err != nil {
		return nil, err
	}

	// Segreto delle impostazioni cifrate (password SMTP, client secret
	// OAuth): SETTINGS_ENCRYPTION_KEY, obbligatorio in produzione; fuori
	// produzione JWT_SECRET, come getSettingsEncryptionSecret della 1.x.
	settingsSecret, err := settingscrypt.ResolveSecret(os.Getenv("SETTINGS_ENCRYPTION_KEY"), cfg.JWTSecret, cfg.Production())
	if err != nil {
		return nil, err
	}

	// Export Excel delle prenotazioni (EXCEL_EXPORT_*): la rotta «esporta ora»
	// del core e il job periodico del processor scrivono nella stessa cartella.
	exportCfg, err := config.LoadExcelExport(os.Getenv)
	if err != nil {
		return nil, err
	}

	// Backup per istituto (BACKUP_*): stessa cartella del worker, che fa i
	// backup pianificati; il core serve le rotte admin (elenco, avvio,
	// download, ripristino).
	backupCfg, err := config.LoadBackup(os.Getenv)
	if err != nil {
		return nil, err
	}

	// File caricati (UPLOADS_DIR): una sottocartella per istituto.
	fsStore, err := storage.NewFS(absDir("UPLOADS_DIR", "uploads"))
	if err != nil {
		return nil, err
	}
	files := storage.NewFiles(fsStore, storage.Options{})

	// Origine pubblica di ogni istituto (il FRONTEND_URL della 1.x): link
	// delle mail, redirect OAuth, QR di check-in.
	tu, err := config.LoadTenantURL(os.Getenv)
	if err != nil {
		return nil, err
	}
	origins, err := tenanturl.New(cfg.BaseDomain, tu.Scheme, tu.Port)
	if err != nil {
		return nil, err
	}

	// Mail di sicurezza (codici 2FA, reset): accodate e, se possibile,
	// spedite subito come sendSecurityEmail della 1.x; altrimenti le spedisce
	// il worker.
	secMail, err := config.LoadSecurityMail(os.Getenv)
	if err != nil {
		return nil, err
	}
	var codes authapi.CodeSender
	if secMail.Enabled {
		key, err := outbox.DeriveKey(string(settingsSecret))
		if err != nil {
			return nil, err
		}
		codes = authapi.OutboxSender{Immediate: &outbox.Immediate{
			Sender:  outbox.GoMailSender{Timeout: secMail.Timeout},
			Key:     key,
			SMTPEnv: &secMail.SMTP,
			Timeout: secMail.Timeout,
			Logger:  log,
		}}
	}

	// L'origine dell'istituto entra nel contesto subito dopo la risoluzione
	// del tenant, così Mailer e Notifier la trovano con tenanturl.Base.
	mws := sec.Middlewares
	mws.Tenant = append(slices.Clone(mws.Tenant), origins.Middleware)

	stack, err := httpx.NewStack(httpx.Options{
		Registry: registry,
		Tenancy: tenancy.Options{
			Domain:             cfg.BaseDomain,
			TrustForwardedHost: cfg.TrustForwardedHost,
			Logger:             log,
		},
		Conns:       httpx.PoolConns(pools),
		Auth:        authSvc,
		Logger:      log,
		Middlewares: mws,
	})
	if err != nil {
		return nil, err
	}

	return &app{
		platformPool: ppool,
		pools:        pools,
		registry:     registry,
		auth:         authSvc,
		handler: routes(routeDeps{
			Stack: stack, Auth: authSvc, DB: ppool,
			Security: sec, BcryptCost: cfg.BcryptCost,
			JWTSecret: cfg.JWTSecret, SettingsSecret: settingsSecret,
			DocsDir: absDir("DOCS_DIR", "docs"), AppIconsDir: absDir("APP_ICONS_DIR", "frontend/public/logo-app"),
			ExcelExport: exportCfg,
			Files:       files,
			Backups:     &backup.Service{Config: backupCfg, DSN: backup.DSNFunc(tenantDSN(repo, secrets)), Log: log},
			Origins:     origins.FromRequest,
			Codes:       codes,
			EnvSMTP:     secMail.SMTP.Host != "",
			MailAdmin:   mailAdminSMTP(secMail),
			Web:         webUI,
			SelfHost:    cfg.Mode == config.ModeSelfHost,
			PortalURL:   cfg.SelfHost.PortalURL,
		}, extra...),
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
	// Security porta i limiter per rotta (login, 2FA, reset, …); nil nei
	// test che compongono le rotte senza middleware trasversali.
	Security   *httpx.Security
	BcryptCost int // per le password impostate dall'admin
	// JWTSecret firma anche il cookie del flusso OAuth (uguale fra le
	// istanze); vuoto nei test → chiave casuale del processo.
	JWTSecret []byte
	// SettingsSecret decifra password SMTP e client secret OAuth salvati
	// nel database dell'istituto. Obbligatorio.
	SettingsSecret []byte
	// DocsDir e AppIconsDir: manuali (con gli screenshot) e icone dell'app
	// serviti da docsapi; percorsi assoluti.
	DocsDir, AppIconsDir string
	// ExcelExport configura l'export Excel delle prenotazioni.
	ExcelExport config.ExcelExport
	// Files è l'archivio dei file caricati, per istituto. Obbligatorio.
	Files *storage.Files
	// Backups è il servizio dei backup per istituto. Obbligatorio.
	Backups *backup.Service
	// Origins dà l'origine pubblica dell'istituto della richiesta
	// (tenanturl.Origins.FromRequest); nil → host della richiesta.
	Origins func(*http.Request) string
	// Codes spedisce le mail di sicurezza; nil → solo coda (worker).
	Codes authapi.CodeSender
	// EnvSMTP dice se c'è un SMTP di ripiego dall'ambiente (SMTP_HOST).
	EnvSMTP bool
	// MailAdmin è la connessione SMTP dell'amministrazione della posta
	// (verifica e invii di prova) con il ripiego SMTP_*; zero → nessun
	// invio possibile (mailadminapi.ErrSenderUnavailable).
	MailAdmin mailAdmin
	// Web serve l'interfaccia (WEB_DIR); nil = solo API.
	Web *web.Handler
	// SelfHost dice se l'installazione è self-hosted (CADENZA_MODE=selfhost):
	// la macchina, i backup e il worker sono dell'unico istituto, quindi
	// il pannello operativo li mostra.
	SelfHost bool
	// PortalURL è l'origine del portale dei servizi (PORTAL_URL).
	PortalURL string
}

// routes compone l'handler HTTP del core.
func routes(d routeDeps, extra ...func(*httpx.Router)) http.Handler {
	rt := httpx.NewRouter(d.Stack)

	// Sonde operative: fuori dalla risoluzione del tenant, rispondono su
	// qualunque host (deploy.sh e il monitoraggio le interrogano per IP).
	rt.Platform("GET /api/health", health.Liveness(nil))
	rt.Platform("GET /api/ready", readiness(d.DB))

	// API di dominio: ogni rotta è montata dentro la catena del tenant
	// (risoluzione dall'host + connessione al DB dell'istituto); quelle che
	// richiedono login aggiungono Stack.RequireUser.
	tenant := rt.Tenant()
	if d.Files == nil || d.Backups == nil {
		panic("core: Files e Backups sono obbligatori")
	}
	if d.Security != nil {
		// Limiter specifici per rotta, come in app.js (login 5/15 min, …).
		tenant = httpx.WithRoutes(tenant, d.Security.Routes)
	}
	settingsKey, err := settingscrypt.DeriveKey(d.SettingsSecret)
	if err != nil {
		panic("core: chiave delle impostazioni: " + err.Error())
	}
	var clientIP func(*http.Request) string
	if d.Security != nil {
		clientIP = d.Security.ClientIP
	}
	// File caricati dell'istituto della richiesta: /storage/<file>.
	tenant.Handle(storage.ServePattern, d.Files.Handler())

	// Autenticazione completa: login, 2FA, registrazione, password, iCal,
	// OAuth, foto del profilo. Link delle mail e redirect OAuth usano
	// l'origine pubblica dell'istituto (tenanturl).
	authapi.Register(tenant, authapi.Deps{
		Auth:         d.Auth,
		RequireAuth:  d.Stack.RequireUser,
		Codes:        d.Codes,
		Config:       authapi.Config{BcryptCost: d.BcryptCost, PortalURL: d.PortalURL},
		PublicOrigin: d.Origins,
		ClientIP:     clientIP,
		Photos:       authapi.NewPhotoStore(d.Files),
		OAuth:        authapi.OAuthDeps{StateKey: d.JWTSecret, SettingsKey: settingsKey},
	})
	structureapi.Register(tenant, structureapi.Deps{
		Authenticate:  d.Stack.RequireUser,
		Files:         d.Files,
		PublicBaseURL: d.Origins,
		ClientIP:      clientIP,
	})

	// Prenotazioni: validazione e alternative identiche alla 1.x, ciclo di
	// vita in transazione SERIALIZABLE, mail scritte in mail_outbox nella
	// stessa transazione. I link delle mail usano l'origine dell'istituto
	// messa nel contesto da tenanturl (BaseURL dei Mailer vuoto).
	validator := validate.New()
	// Un solo promoter della lista d'attesa per il ciclo di vita (annulli) e
	// per waitlistapi (iscrizioni e riscatti).
	promoter := waitlist.New(waitlist.Config{Notifier: &waitlist.MailNotifier{EnvSMTP: d.EnvSMTP}})
	bookings, err := lifecycle.New(lifecycle.Config{
		Validator: validator,
		Mailer:    &mail.Mailer{},
		Waitlist:  promoter,
	})
	if err != nil {
		// Solo con una configurazione sbagliata: errore di avvio, come le Register.
		panic("core: ciclo di vita delle prenotazioni: " + err.Error())
	}
	bookingsreadapi.Register(tenant, bookingsreadapi.Deps{
		Authenticate: d.Stack.RequireUser,
	})
	bookingsapi.Register(tenant, bookingsapi.Deps{
		Authenticate: d.Stack.RequireUser,
		Lifecycle:    bookings,
		Suggester:    validator.Suggester(),
	})

	// Utenti e registro di audit (solo admin). FrontendURL vuoto come per il
	// Mailer: il link di primo accesso usa l'origine dell'istituto.
	usersapi.Register(tenant, usersapi.Deps{
		Authenticate:       d.Stack.RequireUser,
		BcryptCost:         d.BcryptCost,
		RemoveProfilePhoto: d.Files.Remove,
	})
	auditapi.Register(tenant, auditapi.Deps{
		Authenticate: d.Stack.RequireUser,
	})
	// Ruoli configurabili e loro assegnazione (ADR-001).
	accessapi.Register(tenant, accessapi.Deps{
		Authenticate: d.Stack.RequireUser,
	})

	// Monte Ore: un solo servizio per docenti e coordinatori. Le prenotazioni
	// del piano passano dallo stesso validatore delle prenotazioni; le mail
	// delle decisioni e del calendario vanno in mail_outbox.
	moBookings, err := bookingadapter.New(bookingadapter.Config{Validator: validator})
	if err != nil {
		panic("core: prenotazioni del Monte Ore: " + err.Error())
	}
	mo := monteore.New(monteore.Config{Bookings: moBookings, Notifier: &mail.Mailer{}})
	monteoreapi.Register(tenant, monteoreapi.Deps{
		Authenticate: d.Stack.RequireUser,
		Service:      mo,
	})
	monteoreadminapi.Register(tenant, monteoreadminapi.Deps{
		Authenticate: d.Stack.RequireUser,
		MonteOre:     mo,
	})
	// Import di file (Monte Ore da Excel, corsi, Isidata/ESSE3) ed export
	// Excel: rispondono nella richiesta, come nella 1.x. Con più istanze del
	// core la cartella dei file temporanei deve essere condivisa.
	importapi.Register(tenant, importapi.Deps{
		Authenticate: d.Stack.RequireUser,
		MonteOre:     mo,
		Exporter:     &importer.Exporter{Config: d.ExcelExport},
	})

	// Configurazione degli admin: regole ed eccezioni, quote, tipi, posta.
	// Senza Sender le prove SMTP rispondono come la 1.x con SMTP guasto:
	// l'invio vero arriva con il worker.
	rulesapi.Register(tenant, rulesapi.Deps{
		Authenticate: d.Stack.RequireUser,
		Validator:    validator,
	})
	quotasapi.Register(tenant, quotasapi.Deps{Authenticate: d.Stack.RequireUser})
	typesapi.Register(tenant, typesapi.Deps{Authenticate: d.Stack.RequireUser})
	mailadminapi.Register(tenant, mailadminapi.Deps{
		Authenticate:   d.Stack.RequireUser,
		SettingsSecret: d.SettingsSecret,
		Sender:         d.MailAdmin.Sender,
		EnvSMTP:        d.MailAdmin.Env,
	})

	// Prenotazioni: check-in, concerti (con le locandine), approvazioni,
	// serie, template, lista d'attesa, iCal.
	var gdprLimiter, recurringLimiter func(http.Handler) http.Handler
	if d.Security != nil {
		gdprLimiter = d.Security.Limiters.GDPR.Middleware
		recurringLimiter = d.Security.Limiters.RecurringBooking.Middleware
	}
	bookingsextraapi.Register(tenant, bookingsextraapi.Deps{
		Authenticate:     d.Stack.RequireUser,
		Lifecycle:        bookings,
		ClientIP:         clientIP,
		RecurringLimiter: recurringLimiter,
		Posters:          bookingsextraapi.NewPosterStore(d.Files, nil),
	})
	bookingtemplatesapi.Register(tenant, bookingtemplatesapi.Deps{Authenticate: d.Stack.RequireUser, Lifecycle: bookings})
	waitlistapi.Register(tenant, waitlistapi.Deps{
		Authenticate: d.Stack.RequireUser,
		Lifecycle:    bookings,
		Validator:    validator,
		Waitlist:     promoter,
	})
	icalapi.Register(tenant, icalapi.Deps{Tokens: d.Auth.Tokens})

	// Kiosk pubblico e annunci.
	publicapi.Register(tenant, publicapi.Deps{})
	announcementsapi.Register(tenant, announcementsapi.Deps{Authenticate: d.Stack.RequireUser, EnvSMTP: d.EnvSMTP})

	// Prestito strumenti, con le foto.
	loansapi.Register(tenant, loansapi.Deps{
		Authenticate: d.Stack.RequireUser,
		Loans:        loan.New(loan.Config{Notifier: &loan.Mailer{}}),
		Photos:       loansapi.NewPhotoStore(d.Files),
	})
	loanconfigapi.Register(tenant, loanconfigapi.Deps{Authenticate: d.Stack.RequireUser})

	// GDPR dell'utente, impostazioni OAuth e gruppi M365, manuali e icone.
	gdprapi.Register(tenant, gdprapi.Deps{
		Authenticate: d.Stack.RequireUser,
		Lifecycle:    bookings,
		GDPRLimiter:  gdprLimiter,
		ClientIP:     clientIP,
	})
	oauthadminapi.Register(tenant, oauthadminapi.Deps{Authenticate: d.Stack.RequireUser, SettingsKey: settingsKey})
	docsapi.Register(tenant, docsapi.Deps{Authenticate: d.Stack.RequireUser, DocsDir: d.DocsDir, AppIconsDir: d.AppIconsDir})

	// Bot di messaggistica (Telegram, WhatsApp, Signal): ogni istituto ha il
	// suo bot; i webhook arrivano sull'host dell'istituto e si verificano con
	// i segreti salvati nel suo database. Le prenotazioni passano dal ciclo
	// di vita.
	bot, err := messaging.NewBot(messaging.BotConfig{Bookings: bookings, Logger: slog.Default()})
	if err != nil {
		panic("core: bot di messaggistica: " + err.Error())
	}
	messagingapi.Register(tenant, messagingapi.Deps{
		Authenticate: d.Stack.RequireUser,
		SettingsKey:  settingsKey,
		Bot:          bot,
		PublicOrigin: d.Origins,
	})

	// Statistiche, pannello operativo e backup (solo admin).
	analyticsapi.Register(tenant, analyticsapi.Deps{Authenticate: d.Stack.RequireUser})
	opsapi.Register(tenant, opsDeps(d))
	backupsapi.Register(tenant, backupsapi.Deps{Authenticate: d.Stack.RequireUser, Service: d.Backups})

	for _, f := range extra {
		f(rt)
	}
	if d.Web != nil {
		// Interfaccia web e fallback della SPA per le GET senza rotta fuori
		// da /api, come app.js della 1.x.
		rt.Web(d.Web, web.Accepts)
	}
	return rt.Handler()
}

// mailAdmin sono la connessione SMTP e il ripiego SMTP_* di mailadminapi.
type mailAdmin struct {
	Sender mailadminapi.Sender
	Env    *mailadminapi.SMTPConfig
}

// mailAdminSMTP compone mailAdmin con lo stesso trasporto del worker e
// delle mail di sicurezza (go-mail, timeout SECURITY_MAIL_TIMEOUT). La
// configurazione è quella dell'istituto della richiesta (mail_settings),
// in self-hosted come in SaaS, con il ripiego SMTP_* del processo.
func mailAdminSMTP(sm config.SecurityMail) mailAdmin {
	out := mailAdmin{Sender: mailadminapi.SMTPSender{Timeout: sm.Timeout}}
	if e := sm.SMTP; e.Host != "" {
		from := (&netmail.Address{Name: e.FromName, Address: e.FromAddress}).String()
		out.Env = &mailadminapi.SMTPConfig{Host: e.Host, Port: e.Port, Secure: e.Secure,
			Username: e.User, Password: e.Password, From: from}
	}
	return out
}

// opsDeps sono le dipendenze del pannello operativo. In SaaS macchina,
// backup e worker sono della piattaforma e non si espongono agli istituti
// (Host, Backups e Schedulers nil); in self-hosted sono dell'unico istituto
// e si mostrano: stato della macchina (dentro il container /proc è quello
// dell'host), backup della sua cartella e turni del worker.
func opsDeps(d routeDeps) opsapi.Deps {
	deps := opsapi.Deps{Authenticate: d.Stack.RequireUser}
	if d.SelfHost {
		deps.Host = opsapi.SystemHost
		deps.Backups = opsapi.SelfHostBackups(d.Backups, nil)
		deps.Schedulers = opsapi.SelfHostSchedulers(d.Backups, nil)
	}
	return deps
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

// absDir legge una cartella dall'ambiente (default relativo alla cartella di
// lavoro) e la rende assoluta.
func absDir(env, def string) string {
	dir := os.Getenv(env)
	if dir == "" {
		dir = def
	}
	if abs, err := filepath.Abs(dir); err == nil {
		return abs
	}
	return dir
}
