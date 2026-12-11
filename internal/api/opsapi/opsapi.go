// Package opsapi espone il monitoraggio degli admin con le stesse forme di
// risposta della 1.x (backend/routes/ops.js, services/opsSnapshot.js,
// lib/slowQueryRecorder.js e la prova di Sentry in app.js):
//
//	GET  /api/admin/ops/snapshot                  stato dell'istituto (cache 5 s, ?force=1 la salta)
//	GET  /api/admin/ops/slow-queries              query lente (?limit, ?since, ?route)
//	GET  /api/admin/ops/slow-queries/aggregate    query lente aggregate (?by=route|model|pattern)
//	POST /api/admin/_sentry/test                  prova di Sentry: 503, Sentry non c'è
//
// Tutte richiedono un admin approvato (configkit.Routes.Admin).
//
// # Multi-tenant
//
// Nella 1.x queste rotte descrivono il server (una installazione = un
// istituto). Nella 2.0 lo stesso processo e lo stesso cluster PostgreSQL
// servono molti istituti, e l'admin di un istituto vede solo ciò che è
// suo:
//
//   - postgres: il database dell'istituto (connessioni da pg_stat_activity
//     filtrate su current_database(), cioè quelle di tutte le istanze del
//     core e dei worker verso quel database; dimensione; le 5 tabelle più
//     grandi). Ogni istituto ha il proprio database, quindi nessuna riga di
//     altri istituti;
//   - mailOutbox: la coda mail_outbox del database dell'istituto;
//   - vps: in SaaS la macchina è condivisa, quindi di default non è
//     esposta (hostname vuoto, carico, memoria, disco e uptime a zero):
//     restano piattaforma, architettura e CPU, l'uptime del processo e la
//     versione di Go nel campo nodeVersion della 1.x (la UI lo chiama
//     «Runtime»). Deps.Host la espone (SystemHost): cmd/core lo fa in
//     self-hosted, dove la macchina è dell'istituto;
//   - backups e schedulers: in SaaS sono della piattaforma (worker,
//     processor), non del processo che risponde. Senza Deps.Backups la
//     sezione risponde con un errore esplicito (la card della UI lo mostra
//     così com'è), senza Deps.Schedulers l'elenco è vuoto. In self-hosted
//     cmd/core monta SelfHostBackups e SelfHostSchedulers (selfhost.go):
//     backup della cartella dell'istituto e turni del worker;
//   - slow-queries: la 1.x registra in memoria le query del processo oltre
//     SLOW_QUERY_MS. Qui si leggono da pg_stat_statements, filtrate sul
//     database dell'istituto (dbid = current_database()), se l'estensione
//     è caricata e creata in quel database; altrimenti la risposta è quella
//     della 1.x con il buffer vuoto. Vedi slowqueries.go per come le
//     statistiche cumulative diventano «query lente».
//
// La cache dello snapshot (5 s, come la 1.x) è per istituto.
package opsapi

import (
	"context"
	"net/http"
	"runtime"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/tenancy"
)

// Deps sono le dipendenze delle rotte.
type Deps struct {
	// Authenticate verifica il token e mette l'identità nel contesto
	// (authenticate della 1.x). Obbligatorio.
	Authenticate func(http.Handler) http.Handler
	// Host legge lo stato della macchina; nil → non esposto (vedi il
	// commento del pacchetto). SystemHost legge quello del sistema.
	Host func(ctx context.Context) HostStats
	// Backups è la sezione backups dello snapshot, letta con db (il
	// database dell'istituto della richiesta); nil → un errore che dice che
	// i backup sono della piattaforma. SelfHostBackups la legge dal
	// servizio dei backup.
	Backups func(ctx context.Context, db tenantdb.DBTX) any
	// Schedulers è la sezione schedulers; nil → elenco vuoto.
	// SelfHostSchedulers la legge dai turni del worker.
	Schedulers func(ctx context.Context, db tenantdb.DBTX) []any
	// SlowQueryThreshold è la soglia delle query lente (SLOW_QUERY_MS della
	// 1.x); 0 → 500 ms.
	SlowQueryThreshold time.Duration
	// CacheTTL è la durata della cache dello snapshot; 0 → 5 s, negativa →
	// nessuna cache.
	CacheTTL time.Duration
	// Now è l'orologio; nil → time.Now.
	Now func() time.Time
	// StartedAt è l'avvio del processo; zero → l'istante di Register.
	StartedAt time.Time
}

// Mux è ciò su cui Register monta le rotte (vedi configkit.Mux).
type Mux = configkit.Mux

// HostStats è lo stato della macchina (VPS nella 1.x).
type HostStats struct {
	Hostname  string
	LoadAvg   [3]float64
	MemTotal  uint64
	MemFree   uint64
	UptimeSec float64
	// Disk è il filesystem radice; nil se non disponibile.
	Disk *DiskStats
}

// DiskStats è lo spazio del filesystem radice in byte.
type DiskStats struct {
	Total, Avail uint64
}

const (
	defaultThreshold = 500 * time.Millisecond
	defaultCacheTTL  = 5 * time.Second
	// msgBackups è la sezione backups senza Deps.Backups.
	msgBackups = "Backup gestiti dalla piattaforma: stato non disponibile per l'istituto"
)

type handlers struct {
	deps      Deps
	threshold time.Duration
	ttl       time.Duration
	now       func() time.Time
	started   time.Time

	group singleflight.Group
	mu    sync.Mutex
	cache map[string]cached
}

type cached struct {
	at   time.Time
	snap Snapshot
}

// Register monta le rotte su mux. La connessione al database dell'istituto
// (reqctx) deve essere già nel contesto. Senza Authenticate va in panic.
func Register(mux Mux, deps Deps) {
	rt := configkit.NewRoutes("opsapi", mux, deps.Authenticate)
	h := &handlers{deps: deps, threshold: deps.SlowQueryThreshold, ttl: deps.CacheTTL, now: deps.Now,
		started: deps.StartedAt, cache: map[string]cached{}}
	if h.threshold <= 0 {
		h.threshold = defaultThreshold
	}
	if h.ttl == 0 {
		h.ttl = defaultCacheTTL
	}
	if h.now == nil {
		h.now = time.Now
	}
	if h.started.IsZero() {
		h.started = h.now()
	}
	rt.Admin("GET /api/admin/ops/snapshot", h.snapshot)
	rt.Admin("GET /api/admin/ops/slow-queries", h.slowQueries)
	rt.Admin("GET /api/admin/ops/slow-queries/aggregate", h.slowQueriesAggregate)
	rt.Admin("POST /api/admin/_sentry/test", sentryTest)
}

// sentryTest è POST /api/admin/_sentry/test della 1.x senza SENTRY_DSN:
// la 2.0 non integra Sentry, quindi la risposta è sempre questa.
func sentryTest(w http.ResponseWriter, _ *http.Request) error {
	return configkit.WriteJSON(w, http.StatusServiceUnavailable, struct {
		OK      bool   `json:"ok"`
		Message string `json:"message"`
	}{false, "Sentry non inizializzato (SENTRY_DSN non impostato)"})
}

// tenantKey è la chiave della cache: l'istituto della richiesta.
func tenantKey(ctx context.Context) string {
	if t, ok := tenancy.FromContext(ctx); ok {
		return t.ID()
	}
	return ""
}

func (h *handlers) snapshot(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	force := r.URL.Query().Get("force") == "1" || r.URL.Query().Get("force") == "true"
	key := tenantKey(ctx)
	if !force && h.ttl > 0 {
		h.mu.Lock()
		c, ok := h.cache[key]
		h.mu.Unlock()
		if ok && h.now().Sub(c.at) < h.ttl {
			return configkit.WriteJSON(w, http.StatusOK, c.snap)
		}
	}
	v, err, _ := h.group.Do(key, func() (any, error) {
		snap, err := h.build(context.WithoutCancel(ctx), r)
		if err != nil {
			return nil, err
		}
		if h.ttl > 0 {
			h.mu.Lock()
			h.cache[key] = cached{at: h.now(), snap: snap}
			h.mu.Unlock()
		}
		return snap, nil
	})
	if err != nil {
		return configkit.WriteJSON(w, http.StatusInternalServerError, map[string]string{
			"error": "Snapshot non disponibile", "detail": shortMsg(err),
		})
	}
	return configkit.WriteJSON(w, http.StatusOK, v.(Snapshot))
}

// shortMsg è shortMsg della 1.x: il messaggio troncato a 200 caratteri.
func shortMsg(err error) string {
	s := []rune(err.Error())
	if len(s) > 200 {
		s = s[:200]
	}
	return string(s)
}

// nodeArch traduce GOARCH nei nomi di os.arch() di Node.
func nodeArch() string {
	switch runtime.GOARCH {
	case "amd64":
		return "x64"
	case "386":
		return "ia32"
	}
	return runtime.GOARCH
}
