package platform

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"uuid"
)

// fakeConn e fakePool simulano un pool senza database.
type fakeConn struct {
	pool     *fakePool
	released atomic.Bool
}

func (c *fakeConn) Release() {
	if c.released.Swap(true) {
		panic("Release chiamato due volte sulla stessa connessione")
	}
	c.pool.out.Add(-1)
}

type fakePool struct {
	id     uuid.UUID
	out    atomic.Int64 // connessioni prestate
	closed atomic.Bool
	fail   error
}

func (p *fakePool) Acquire(ctx context.Context) (*fakeConn, error) {
	if p.closed.Load() {
		panic("Acquire su un pool chiuso")
	}
	if p.fail != nil {
		return nil, p.fail
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	p.out.Add(1)
	return &fakeConn{pool: p}, nil
}

func (p *fakePool) Close() {
	if p.out.Load() != 0 {
		panic("Close con connessioni ancora in prestito")
	}
	if p.closed.Swap(true) {
		panic("Close chiamato due volte")
	}
}

// fakeOpener conta le aperture e tiene i pool creati.
type fakeOpener struct {
	mu      sync.Mutex
	opened  map[uuid.UUID][]*fakePool
	calls   atomic.Int64
	failNow atomic.Bool
	delay   time.Duration
}

func newFakeOpener() *fakeOpener { return &fakeOpener{opened: map[uuid.UUID][]*fakePool{}} }

func (o *fakeOpener) open(ctx context.Context, id uuid.UUID) (TenantPool[*fakeConn], error) {
	o.calls.Add(1)
	if o.delay > 0 {
		select {
		case <-time.After(o.delay):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if o.failNow.Load() {
		return nil, errors.New("database irraggiungibile")
	}
	p := &fakePool{id: id}
	o.mu.Lock()
	o.opened[id] = append(o.opened[id], p)
	o.mu.Unlock()
	return p, nil
}

func (o *fakeOpener) pools(id uuid.UUID) []*fakePool {
	o.mu.Lock()
	defer o.mu.Unlock()
	return append([]*fakePool(nil), o.opened[id]...)
}

// fakeClock è un orologio manuale per il controllo di inattività.
type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	c.mu.Unlock()
}

func newTestManager(t *testing.T, o *fakeOpener, cfg PoolConfig) (*PoolManager[*fakeConn], *fakeClock) {
	t.Helper()
	clk := &fakeClock{now: time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)}
	cfg.now = clk.Now
	if cfg.ReapInterval == 0 {
		cfg.ReapInterval = -1 // i test chiamano reapIdle a mano
	}
	m, err := NewPoolManager(o.open, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Close(context.Background()) })
	return m, clk
}

func TestPoolConfigNonValida(t *testing.T) {
	if _, err := NewPoolManager(newFakeOpener().open, PoolConfig{}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("MaxConns 0 accettato: %v", err)
	}
	if _, err := NewPoolManager[*fakeConn](nil, PoolConfig{MaxConns: 1}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("opener nil accettato: %v", err)
	}
}

func TestPoolApertoSuRichiesta(t *testing.T) {
	o := newFakeOpener()
	m, _ := newTestManager(t, o, PoolConfig{MaxConns: 4})
	if s := m.Stats(); s.OpenPools != 0 || o.calls.Load() != 0 {
		t.Fatalf("pool aperti prima del primo uso: %+v", s)
	}
	a := uuid.NewV4()
	l, err := m.Acquire(t.Context(), a)
	if err != nil {
		t.Fatal(err)
	}
	if l.Conn().pool.id != a {
		t.Fatal("connessione del tenant sbagliato")
	}
	if s := m.Stats(); s.OpenPools != 1 || s.InUse != 1 {
		t.Fatalf("stats %+v", s)
	}
	l.Release()
	l.Release() // idempotente
	if s := m.Stats(); s.InUse != 0 {
		t.Fatalf("stats dopo Release %+v", s)
	}
	// Il pool resta aperto e viene riusato.
	l2, err := m.Acquire(t.Context(), a)
	if err != nil {
		t.Fatal(err)
	}
	l2.Release()
	if o.calls.Load() != 1 {
		t.Fatalf("aperture %d, attesa 1", o.calls.Load())
	}
}

func TestPoolAperturaUnicaConcorrente(t *testing.T) {
	o := newFakeOpener()
	o.delay = 20 * time.Millisecond
	m, _ := newTestManager(t, o, PoolConfig{MaxConns: 64})
	a := uuid.NewV4()
	var wg sync.WaitGroup
	for range 32 {
		wg.Go(func() {
			l, err := m.Acquire(t.Context(), a)
			if err != nil {
				t.Error(err)
				return
			}
			l.Release()
		})
	}
	wg.Wait()
	if n := o.calls.Load(); n != 1 {
		t.Fatalf("il pool è stato aperto %d volte", n)
	}
}

func TestPoolTettoGlobale(t *testing.T) {
	o := newFakeOpener()
	m, _ := newTestManager(t, o, PoolConfig{MaxConns: 2, AcquireTimeout: 30 * time.Millisecond})
	l1, err := m.Acquire(t.Context(), uuid.NewV4())
	if err != nil {
		t.Fatal(err)
	}
	l2, err := m.Acquire(t.Context(), uuid.NewV4())
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	_, err = m.Acquire(t.Context(), uuid.NewV4())
	if !errors.Is(err, ErrAcquireTimeout) || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("atteso ErrAcquireTimeout, ottenuto %v", err)
	}
	if time.Since(start) < 25*time.Millisecond {
		t.Fatal("timeout non rispettato")
	}
	// Liberato un posto, il terzo tenant entra.
	l1.Release()
	l3, err := m.Acquire(t.Context(), uuid.NewV4())
	if err != nil {
		t.Fatal(err)
	}
	l2.Release()
	l3.Release()
	if s := m.Stats(); s.InUse != 0 {
		t.Fatalf("stats %+v", s)
	}
}

func TestPoolTettoPerTenantNonBloccaGliAltri(t *testing.T) {
	o := newFakeOpener()
	m, _ := newTestManager(t, o, PoolConfig{MaxConns: 3, MaxConnsPerTenant: 1, AcquireTimeout: 30 * time.Millisecond})
	a, b := uuid.NewV4(), uuid.NewV4()
	la, err := m.Acquire(t.Context(), a)
	if err != nil {
		t.Fatal(err)
	}
	// Molti in attesa sul tenant saturo: non devono occupare il tetto globale.
	var wg sync.WaitGroup
	for range 5 {
		wg.Go(func() {
			if _, err := m.Acquire(t.Context(), a); !errors.Is(err, ErrAcquireTimeout) {
				t.Errorf("atteso timeout sul tenant saturo, ottenuto %v", err)
			}
		})
	}
	lb, err := m.Acquire(t.Context(), b)
	if err != nil {
		t.Fatalf("il tenant b è stato bloccato dal tenant a: %v", err)
	}
	wg.Wait()
	la.Release()
	lb.Release()
}

func TestPoolContestoAnnullato(t *testing.T) {
	o := newFakeOpener()
	m, _ := newTestManager(t, o, PoolConfig{MaxConns: 1})
	l, err := m.Acquire(t.Context(), uuid.NewV4())
	if err != nil {
		t.Fatal(err)
	}
	defer l.Release()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := m.Acquire(ctx, uuid.NewV4()); !errors.Is(err, context.Canceled) || errors.Is(err, ErrAcquireTimeout) {
		t.Fatalf("atteso context.Canceled, ottenuto %v", err)
	}
}

func TestPoolChiusuraPerInattivita(t *testing.T) {
	o := newFakeOpener()
	m, clk := newTestManager(t, o, PoolConfig{MaxConns: 4, IdleTimeout: time.Minute})
	a, b := uuid.NewV4(), uuid.NewV4()

	la, _ := m.Acquire(t.Context(), a)
	la.Release()
	lb, _ := m.Acquire(t.Context(), b) // b resta in uso

	clk.Advance(59 * time.Second)
	if n := m.reapIdle(); n != 0 {
		t.Fatalf("chiusi %d pool prima del timeout", n)
	}
	clk.Advance(2 * time.Second)
	if n := m.reapIdle(); n != 1 {
		t.Fatalf("chiusi %d pool, atteso 1 (solo a)", n)
	}
	if !o.pools(a)[0].closed.Load() || o.pools(b)[0].closed.Load() {
		t.Fatal("chiuso il pool sbagliato")
	}
	if s := m.Stats(); s.OpenPools != 1 {
		t.Fatalf("stats %+v", s)
	}

	// b rilasciato: il conto dell'inattività parte dal rilascio.
	lb.Release()
	clk.Advance(30 * time.Second)
	if n := m.reapIdle(); n != 0 {
		t.Fatal("pool chiuso prima del timeout dall'ultimo uso")
	}
	clk.Advance(31 * time.Second)
	if n := m.reapIdle(); n != 1 {
		t.Fatal("pool b non chiuso")
	}

	// Un nuovo Acquire riapre il pool.
	la, err := m.Acquire(t.Context(), a)
	if err != nil {
		t.Fatal(err)
	}
	la.Release()
	if got := len(o.pools(a)); got != 2 {
		t.Fatalf("pool di a aperti %d volte, attese 2", got)
	}
}

func TestPoolControlloInattivitaInBackground(t *testing.T) {
	o := newFakeOpener()
	clk := &fakeClock{now: time.Now()}
	m, err := NewPoolManager(o.open, PoolConfig{
		MaxConns: 2, IdleTimeout: time.Minute, ReapInterval: 2 * time.Millisecond, now: clk.Now,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = m.Close(context.Background()) }()
	a := uuid.NewV4()
	l, _ := m.Acquire(t.Context(), a)
	l.Release()
	clk.Advance(2 * time.Minute)
	deadline := time.Now().Add(2 * time.Second)
	for m.Stats().OpenPools != 0 {
		if time.Now().After(deadline) {
			t.Fatal("il controllo in background non ha chiuso il pool inattivo")
		}
		time.Sleep(time.Millisecond)
	}
	if !o.pools(a)[0].closed.Load() {
		t.Fatal("pool non chiuso")
	}
}

func TestPoolErroreDiAperturaSiRitenta(t *testing.T) {
	o := newFakeOpener()
	m, _ := newTestManager(t, o, PoolConfig{MaxConns: 2})
	a := uuid.NewV4()
	o.failNow.Store(true)
	if _, err := m.Acquire(t.Context(), a); err == nil {
		t.Fatal("atteso errore di apertura")
	}
	if s := m.Stats(); s.OpenPools != 0 || s.InUse != 0 {
		t.Fatalf("stato sporco dopo l'errore: %+v", s)
	}
	o.failNow.Store(false)
	l, err := m.Acquire(t.Context(), a)
	if err != nil {
		t.Fatal(err)
	}
	l.Release()
}

func TestPoolErroreDiAcquireLiberaIPosti(t *testing.T) {
	failing := errors.New("connessione rifiutata")
	m, err := NewPoolManager(func(context.Context, uuid.UUID) (TenantPool[*fakeConn], error) {
		return &fakePool{fail: failing}, nil
	}, PoolConfig{MaxConns: 1, ReapInterval: -1})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = m.Close(context.Background()) }()
	for range 3 { // se i posti non si liberassero, il secondo giro andrebbe in timeout
		if _, err := m.Acquire(t.Context(), uuid.NewV4()); !errors.Is(err, failing) {
			t.Fatalf("errore %v", err)
		}
	}
	if s := m.Stats(); s.InUse != 0 {
		t.Fatalf("posti non liberati: %+v", s)
	}
}

func TestPoolChiusuraOrdinata(t *testing.T) {
	o := newFakeOpener()
	m, _ := newTestManager(t, o, PoolConfig{MaxConns: 4})
	a, b := uuid.NewV4(), uuid.NewV4()
	la, _ := m.Acquire(t.Context(), a)
	lb, _ := m.Acquire(t.Context(), b)
	lb.Release()

	done := make(chan error, 1)
	go func() { done <- m.Close(context.Background()) }()

	// Close attende il prestito in corso; intanto i nuovi Acquire sono rifiutati.
	deadline := time.Now().Add(2 * time.Second)
	for {
		l, err := m.Acquire(t.Context(), uuid.NewV4())
		if errors.Is(err, ErrPoolClosed) {
			break
		}
		if err == nil {
			l.Release() // Close non ancora iniziata: restituisci e riprova
		}
		if time.Now().After(deadline) {
			t.Fatal("Acquire non rifiutato dopo Close")
		}
	}
	select {
	case err := <-done:
		t.Fatalf("Close è tornato con un prestito in corso: %v", err)
	case <-time.After(20 * time.Millisecond):
	}
	la.Release()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	for _, id := range []uuid.UUID{a, b} {
		if !o.pools(id)[0].closed.Load() {
			t.Errorf("pool %s non chiuso", id)
		}
	}
	if err := m.Close(context.Background()); err != nil {
		t.Fatalf("seconda Close: %v", err)
	}
}

func TestPoolChiusuraConScadenza(t *testing.T) {
	o := newFakeOpener()
	m, _ := newTestManager(t, o, PoolConfig{MaxConns: 4})
	a, b := uuid.NewV4(), uuid.NewV4()
	la, _ := m.Acquire(t.Context(), a)
	lb, _ := m.Acquire(t.Context(), b)
	lb.Release()

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Millisecond)
	defer cancel()
	if err := m.Close(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("atteso DeadlineExceeded, ottenuto %v", err)
	}
	// Il pool libero è chiuso subito, quello occupato al rilascio.
	if !o.pools(b)[0].closed.Load() || o.pools(a)[0].closed.Load() {
		t.Fatal("chiusura parziale errata")
	}
	la.Release()
	if !o.pools(a)[0].closed.Load() {
		t.Fatal("pool non chiuso al rilascio dell'ultimo prestito")
	}
}

// Stress con il race detector: molti tenant, tetto stretto, controllo di
// inattività attivo, chiusura finale. Verifica l'invariante del tetto.
func TestPoolStressConcorrente(t *testing.T) {
	o := newFakeOpener()
	const maxConns = 5
	m, err := NewPoolManager(o.open, PoolConfig{
		MaxConns: maxConns, MaxConnsPerTenant: 2, AcquireTimeout: time.Second,
		IdleTimeout: time.Millisecond, ReapInterval: time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	tenants := make([]uuid.UUID, 8)
	for i := range tenants {
		tenants[i] = uuid.NewV4()
	}
	var inUse, peak atomic.Int64
	var wg sync.WaitGroup
	for g := range 32 {
		wg.Go(func() {
			for i := range 50 {
				l, err := m.Acquire(t.Context(), tenants[(g+i)%len(tenants)])
				if err != nil {
					t.Error(err)
					return
				}
				n := inUse.Add(1)
				for {
					p := peak.Load()
					if n <= p || peak.CompareAndSwap(p, n) {
						break
					}
				}
				if l.Conn().pool.closed.Load() {
					t.Error("connessione da un pool chiuso")
				}
				time.Sleep(50 * time.Microsecond)
				inUse.Add(-1)
				l.Release()
			}
		})
	}
	wg.Wait()
	if p := peak.Load(); p > maxConns {
		t.Fatalf("tetto superato: picco %d > %d", p, maxConns)
	}
	if err := m.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, id := range tenants {
		for _, p := range o.pools(id) {
			if !p.closed.Load() {
				t.Errorf("pool di %s rimasto aperto", id)
			}
		}
	}
}

func TestPgxOpenerNonEsponeLaDSN(t *testing.T) {
	bad := NewPgxOpener(func(context.Context, uuid.UUID) (string, error) {
		return "postgres://u:supersegreta@%zz/db", nil
	}, PgxPoolSettings{})
	_, err := bad(t.Context(), uuid.NewV4())
	if err == nil || strings.Contains(err.Error(), "supersegreta") {
		t.Fatalf("errore DSN: %v", err)
	}
	failing := NewPgxOpener(func(context.Context, uuid.UUID) (string, error) {
		return "", errors.New("segreto non trovato")
	}, PgxPoolSettings{})
	if _, err := failing(t.Context(), uuid.NewV4()); err == nil {
		t.Fatal("errore del DSNFunc ignorato")
	}
}
