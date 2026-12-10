package platform

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Errori del gestore dei pool.
var (
	// ErrPoolClosed: il gestore è in chiusura o chiuso.
	ErrPoolClosed = errors.New("platform: gestore dei pool chiuso")
	// ErrAcquireTimeout: nessuna connessione disponibile entro il timeout
	// (tetto globale o del tenant raggiunto). Avvolge anche
	// context.DeadlineExceeded.
	ErrAcquireTimeout = errors.New("platform: timeout in attesa di una connessione")
)

// Conn è una connessione presa in prestito da un pool; Release la restituisce.
// *pgxpool.Conn la implementa.
type Conn interface{ Release() }

// TenantPool è il pool di connessioni di un tenant.
// *pgxpool.Pool la implementa con C = *pgxpool.Conn.
type TenantPool[C Conn] interface {
	Acquire(ctx context.Context) (C, error)
	Close()
}

// Opener apre il pool di un tenant. Viene chiamato al primo Acquire e di
// nuovo dopo una chiusura per inattività. Deve essere economico (pgxpool non
// si connette finché non serve) e non tenere connessioni minime aperte.
type Opener[C Conn] func(ctx context.Context, tenantID uuid.UUID) (TenantPool[C], error)

// PoolConfig configura il gestore.
type PoolConfig struct {
	// MaxConns è il tetto globale di connessioni in uso nel processo,
	// sommando tutti i tenant. Obbligatorio (> 0).
	MaxConns int
	// MaxConnsPerTenant impedisce a un tenant di occupare tutto il tetto
	// globale (default MaxConns). Va allineato al MaxConns del pool del tenant.
	MaxConnsPerTenant int
	// AcquireTimeout è l'attesa massima di Acquire (default 5s; < 0 = solo ctx).
	AcquireTimeout time.Duration
	// IdleTimeout: un pool senza connessioni in uso da questo tempo viene
	// chiuso (default 5 minuti).
	IdleTimeout time.Duration
	// ReapInterval è il periodo del controllo di inattività (default
	// IdleTimeout/2; < 0 disattiva il controllo in background).
	ReapInterval time.Duration

	// now sostituisce l'orologio nei test.
	now func() time.Time
}

func (c *PoolConfig) applyDefaults() error {
	if c.MaxConns <= 0 {
		return fmt.Errorf("%w: MaxConns deve essere > 0", ErrInvalidInput)
	}
	if c.MaxConnsPerTenant <= 0 || c.MaxConnsPerTenant > c.MaxConns {
		c.MaxConnsPerTenant = c.MaxConns
	}
	if c.AcquireTimeout == 0 {
		c.AcquireTimeout = 5 * time.Second
	}
	if c.IdleTimeout <= 0 {
		c.IdleTimeout = 5 * time.Minute
	}
	if c.ReapInterval == 0 {
		c.ReapInterval = c.IdleTimeout / 2
	}
	if c.now == nil {
		c.now = time.Now
	}
	return nil
}

// PoolManager gestisce un pool per tenant: aperto al primo uso (nessuna
// connessione minima), chiuso dopo IdleTimeout senza connessioni in uso, con
// un tetto globale e uno per tenant alle connessioni in uso.
//
// Il tetto conta le connessioni prese in prestito. Le connessioni inattive
// tenute dai pool vanno limitate nella configurazione del pool (MaxConns,
// MaxConnIdleTime: vedi NewPgxOpener) e spariscono comunque con il pool.
type PoolManager[C Conn] struct {
	cfg    PoolConfig
	open   Opener[C]
	global chan struct{} // semaforo del tetto globale

	mu     sync.Mutex
	pools  map[uuid.UUID]*poolEntry[C]
	closed bool
	leases sync.WaitGroup // prenotazioni e prestiti in corso

	stopReaper chan struct{}
	reaperDone chan struct{}
}

type poolEntry[C Conn] struct {
	ready chan struct{} // chiuso quando l'apertura è terminata
	pool  TenantPool[C] // valido dopo ready se err == nil
	err   error
	sem   chan struct{} // semaforo del tetto per tenant

	// Protetti da PoolManager.mu.
	inUse    int // prenotazioni attive (in attesa o con connessione)
	lastUsed time.Time
	closing  bool
}

// NewPoolManager crea il gestore e avvia il controllo di inattività.
func NewPoolManager[C Conn](open Opener[C], cfg PoolConfig) (*PoolManager[C], error) {
	if open == nil {
		return nil, fmt.Errorf("%w: opener nil", ErrInvalidInput)
	}
	if err := cfg.applyDefaults(); err != nil {
		return nil, err
	}
	m := &PoolManager[C]{
		cfg:        cfg,
		open:       open,
		global:     make(chan struct{}, cfg.MaxConns),
		pools:      make(map[uuid.UUID]*poolEntry[C]),
		stopReaper: make(chan struct{}),
		reaperDone: make(chan struct{}),
	}
	if cfg.ReapInterval > 0 {
		go m.reapLoop(cfg.ReapInterval)
	} else {
		close(m.reaperDone)
	}
	return m, nil
}

// Lease è una connessione presa in prestito: va restituita con Release
// (idempotente, sicuro da chiamare più volte).
type Lease[C Conn] struct {
	conn C
	m    *PoolManager[C]
	e    *poolEntry[C]
	once sync.Once
}

// Conn restituisce la connessione del prestito.
func (l *Lease[C]) Conn() C { return l.conn }

// Release restituisce la connessione al pool e libera i posti nei tetti.
func (l *Lease[C]) Release() {
	l.once.Do(func() {
		l.conn.Release()
		<-l.m.global
		<-l.e.sem
		l.m.unreserve(l.e)
	})
}

// Acquire prende in prestito una connessione del tenant, aprendone il pool se
// serve. Attende al massimo AcquireTimeout (o la scadenza di ctx).
func (m *PoolManager[C]) Acquire(ctx context.Context, tenantID uuid.UUID) (*Lease[C], error) {
	if m.cfg.AcquireTimeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, m.cfg.AcquireTimeout)
		defer cancel()
	}

	e, err := m.reserve(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	// Prima il posto del tenant, poi quello globale: chi aspetta un tenant
	// saturo non sottrae posti globali agli altri tenant.
	select {
	case e.sem <- struct{}{}:
	case <-ctx.Done():
		m.unreserve(e)
		return nil, waitErr(ctx)
	}
	select {
	case m.global <- struct{}{}:
	case <-ctx.Done():
		<-e.sem
		m.unreserve(e)
		return nil, waitErr(ctx)
	}
	conn, err := e.pool.Acquire(ctx)
	if err != nil {
		<-m.global
		<-e.sem
		m.unreserve(e)
		if ctx.Err() != nil {
			return nil, waitErr(ctx)
		}
		return nil, fmt.Errorf("platform: connessione al tenant %s: %w", tenantID, err)
	}
	return &Lease[C]{conn: conn, m: m, e: e}, nil
}

// waitErr traduce la fine del contesto durante un'attesa.
func waitErr(ctx context.Context) error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return fmt.Errorf("%w: %w", ErrAcquireTimeout, ctx.Err())
	}
	return ctx.Err()
}

// reserve trova o apre il pool del tenant e lo segna in uso, così il
// controllo di inattività non lo chiude mentre lo si usa.
func (m *PoolManager[C]) reserve(ctx context.Context, id uuid.UUID) (*poolEntry[C], error) {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return nil, ErrPoolClosed
	}
	e, ok := m.pools[id]
	if !ok {
		e = &poolEntry[C]{
			ready: make(chan struct{}),
			sem:   make(chan struct{}, m.cfg.MaxConnsPerTenant),
		}
		m.pools[id] = e
	}
	e.inUse++
	m.leases.Add(1)
	m.mu.Unlock()

	if !ok {
		p, err := m.open(ctx, id)
		m.mu.Lock()
		if err != nil {
			e.err = fmt.Errorf("platform: apertura pool del tenant %s: %w", id, err)
			// Una voce fallita non resta in mappa: il prossimo Acquire riprova.
			if m.pools[id] == e {
				delete(m.pools, id)
			}
		} else {
			e.pool = p
		}
		close(e.ready)
		m.mu.Unlock()
	}

	select {
	case <-e.ready:
	case <-ctx.Done():
		m.unreserve(e)
		return nil, waitErr(ctx)
	}
	if e.err != nil {
		m.unreserve(e)
		return nil, e.err
	}
	return e, nil
}

// unreserve annulla una prenotazione. A gestore chiuso, l'ultimo a lasciare
// un pool lo chiude.
func (m *PoolManager[C]) unreserve(e *poolEntry[C]) {
	var toClose TenantPool[C]
	m.mu.Lock()
	e.inUse--
	e.lastUsed = m.cfg.now()
	if m.closed && e.inUse == 0 && e.pool != nil && !e.closing {
		e.closing = true
		toClose = e.pool
	}
	m.mu.Unlock()
	if toClose != nil {
		toClose.Close()
	}
	m.leases.Done()
}

func (m *PoolManager[C]) reapLoop(every time.Duration) {
	defer close(m.reaperDone)
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-m.stopReaper:
			return
		case <-t.C:
			m.reapIdle()
		}
	}
}

// reapIdle chiude i pool senza connessioni in uso da almeno IdleTimeout e
// restituisce quanti ne ha chiusi.
func (m *PoolManager[C]) reapIdle() int {
	now := m.cfg.now()
	var victims []TenantPool[C]
	m.mu.Lock()
	for id, e := range m.pools {
		// inUse == 0 implica apertura terminata con successo: chi apre tiene
		// una prenotazione e le aperture fallite escono dalla mappa.
		if e.inUse == 0 && e.pool != nil && !e.closing && now.Sub(e.lastUsed) >= m.cfg.IdleTimeout {
			e.closing = true
			delete(m.pools, id)
			victims = append(victims, e.pool)
		}
	}
	m.mu.Unlock()
	for _, p := range victims {
		p.Close()
	}
	return len(victims)
}

// PoolStats è una fotografia del gestore (metriche e test).
type PoolStats struct {
	OpenPools int // pool aperti o in apertura
	InUse     int // connessioni prese in prestito (tetto globale occupato)
}

// Stats restituisce lo stato corrente del gestore.
func (m *PoolManager[C]) Stats() PoolStats {
	m.mu.Lock()
	n := len(m.pools)
	m.mu.Unlock()
	return PoolStats{OpenPools: n, InUse: len(m.global)}
}

// Close chiude il gestore in modo ordinato: rifiuta nuovi Acquire, attende
// la restituzione dei prestiti in corso (fino alla scadenza di ctx) e chiude
// i pool. Se ctx scade prima, chiude subito i pool liberi e restituisce
// l'errore del contesto; gli altri si chiudono al rilascio dell'ultimo
// prestito. Chiamate successive alla prima restituiscono nil.
func (m *PoolManager[C]) Close(ctx context.Context) error {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return nil
	}
	m.closed = true
	m.mu.Unlock()

	close(m.stopReaper)
	<-m.reaperDone

	drained := make(chan struct{})
	go func() {
		m.leases.Wait()
		close(drained)
	}()
	var err error
	select {
	case <-drained:
	case <-ctx.Done():
		err = fmt.Errorf("platform: chiusura pool con prestiti ancora in corso: %w", ctx.Err())
	}

	var victims []TenantPool[C]
	m.mu.Lock()
	for _, e := range m.pools {
		if e.inUse == 0 && e.pool != nil && !e.closing {
			e.closing = true
			victims = append(victims, e.pool)
		}
	}
	m.mu.Unlock()
	for _, p := range victims {
		p.Close()
	}
	return err
}

// DSNFunc restituisce la stringa di connessione al database del tenant, con
// le credenziali risolte dal segreto (Institute.DBSecretRef). Non va mai
// registrata nei log.
type DSNFunc func(ctx context.Context, tenantID uuid.UUID) (string, error)

// PgxPoolSettings configura i pool pgx dei tenant.
type PgxPoolSettings struct {
	// MaxConns per tenant (default 4): allinearlo a PoolConfig.MaxConnsPerTenant.
	MaxConns int32
	// MaxConnIdleTime chiude le singole connessioni inattive (default 1 minuto).
	MaxConnIdleTime time.Duration
	// MaxConnLifetime ricicla le connessioni (default 30 minuti).
	MaxConnLifetime time.Duration
}

// NewPgxOpener restituisce un Opener che crea pool pgxpool con minimo zero
// connessioni: pgxpool.NewWithConfig non si connette finché non serve.
func NewPgxOpener(dsn DSNFunc, s PgxPoolSettings) Opener[*pgxpool.Conn] {
	if s.MaxConns <= 0 {
		s.MaxConns = 4
	}
	if s.MaxConnIdleTime <= 0 {
		s.MaxConnIdleTime = time.Minute
	}
	if s.MaxConnLifetime <= 0 {
		s.MaxConnLifetime = 30 * time.Minute
	}
	return func(ctx context.Context, id uuid.UUID) (TenantPool[*pgxpool.Conn], error) {
		connString, err := dsn(ctx, id)
		if err != nil {
			return nil, err
		}
		cfg, err := pgxpool.ParseConfig(connString)
		if err != nil {
			// Il messaggio di ParseConfig può contenere la DSN: non propagarlo.
			return nil, fmt.Errorf("platform: DSN del tenant %s non valida", id)
		}
		cfg.MinConns = 0
		cfg.MinIdleConns = 0
		cfg.MaxConns = s.MaxConns
		cfg.MaxConnIdleTime = s.MaxConnIdleTime
		cfg.MaxConnLifetime = s.MaxConnLifetime
		p, err := pgxpool.NewWithConfig(ctx, cfg)
		if err != nil {
			return nil, fmt.Errorf("platform: pool del tenant %s: %w", id, err)
		}
		return p, nil
	}
}
