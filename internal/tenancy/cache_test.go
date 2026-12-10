package tenancy

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// countingRegistry conta le letture e può bloccarle fino a release.
type countingRegistry struct {
	mu      sync.Mutex
	tenants map[string]Tenant // host → tenant
	err     error             // se non nil, restituito a ogni lettura
	calls   atomic.Int64
	gate    chan struct{} // se non nil, ogni lettura aspetta che si chiuda
	started chan struct{} // se non nil, riceve un segnale a ogni lettura iniziata
}

func (f *countingRegistry) LookupByHost(ctx context.Context, host string) (Tenant, error) {
	f.calls.Add(1)
	if f.started != nil {
		f.started <- struct{}{}
	}
	if f.gate != nil {
		select {
		case <-f.gate:
		case <-ctx.Done():
			return Tenant{}, ctx.Err()
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return Tenant{}, f.err
	}
	t, ok := f.tenants[host]
	if !ok {
		return Tenant{}, ErrUnknownHost
	}
	return t, nil
}

func (f *countingRegistry) set(host string, t Tenant) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.tenants[host] = t
}

// clock è un orologio manuale sicuro per l'uso concorrente.
type manualClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *manualClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *manualClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

func newCacheFixture(t *testing.T) (*countingRegistry, *manualClock, *CachedRegistry) {
	t.Helper()
	src := &countingRegistry{tenants: map[string]Tenant{
		"monopoli.cadenza.it": mustTenant(t, validSpec()),
	}}
	clk := &manualClock{now: time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)}
	c := NewCachedRegistry(src, CacheOptions{TTL: 30 * time.Second, NegativeTTL: 5 * time.Second, Now: clk.Now})
	return src, clk, c
}

func TestCachePositiva(t *testing.T) {
	src, clk, c := newCacheFixture(t)
	ctx := context.Background()
	for _, h := range []string{"monopoli.cadenza.it", "MONOPOLI.cadenza.it:443", "monopoli.cadenza.it."} {
		got, err := c.LookupByHost(ctx, h)
		if err != nil || got.Slug() != "monopoli" {
			t.Fatalf("LookupByHost(%q) = %v, %v", h, got, err)
		}
	}
	if n := src.calls.Load(); n != 1 {
		t.Errorf("letture del registro = %d, want 1 (host normalizzato come chiave)", n)
	}
	clk.Advance(29 * time.Second)
	if _, err := c.LookupByHost(ctx, "monopoli.cadenza.it"); err != nil {
		t.Fatal(err)
	}
	if n := src.calls.Load(); n != 1 {
		t.Errorf("prima della scadenza: letture = %d, want 1", n)
	}
	clk.Advance(time.Second)
	if _, err := c.LookupByHost(ctx, "monopoli.cadenza.it"); err != nil {
		t.Fatal(err)
	}
	if n := src.calls.Load(); n != 2 {
		t.Errorf("dopo il TTL: letture = %d, want 2", n)
	}
}

func TestCacheNegativaBreve(t *testing.T) {
	src, clk, c := newCacheFixture(t)
	ctx := context.Background()
	for range 3 {
		if _, err := c.LookupByHost(ctx, "bari.cadenza.it"); !errors.Is(err, ErrUnknownHost) {
			t.Fatalf("err = %v, want ErrUnknownHost", err)
		}
	}
	if n := src.calls.Load(); n != 1 {
		t.Errorf("letture = %d, want 1", n)
	}
	// L'istituto viene attivato: entro NegativeTTL diventa raggiungibile.
	src.set("bari.cadenza.it", mustTenant(t, Spec{ID: bariID, Slug: "bari", Status: StatusActive}))
	clk.Advance(5 * time.Second)
	got, err := c.LookupByHost(ctx, "bari.cadenza.it")
	if err != nil || got.Slug() != "bari" {
		t.Fatalf("dopo NegativeTTL = %v, %v", got, err)
	}
}

// I guasti del registro non si memorizzano: la richiesta dopo riprova.
func TestCacheNonMemorizzaGuasti(t *testing.T) {
	src, _, c := newCacheFixture(t)
	ctx := context.Background()
	boom := errors.New("registro giù")
	src.err = boom
	for range 2 {
		if _, err := c.LookupByHost(ctx, "monopoli.cadenza.it"); !errors.Is(err, boom) {
			t.Fatalf("err = %v, want %v", err, boom)
		}
	}
	if n := src.calls.Load(); n != 2 {
		t.Errorf("letture = %d, want 2", n)
	}
	src.err = nil
	if _, err := c.LookupByHost(ctx, "monopoli.cadenza.it"); err != nil {
		t.Fatal(err)
	}
	if c.Len() != 1 {
		t.Errorf("voci = %d, want 1", c.Len())
	}
}

func TestCacheHostMalformato(t *testing.T) {
	src, _, c := newCacheFixture(t)
	if _, err := c.LookupByHost(context.Background(), "[::1]:80"); !errors.Is(err, ErrUnknownHost) {
		t.Errorf("err = %v, want ErrUnknownHost", err)
	}
	if src.calls.Load() != 0 || c.Len() != 0 {
		t.Errorf("un host malformato non deve arrivare al registro né in cache")
	}
}

func TestCacheInvalidazione(t *testing.T) {
	src, _, c := newCacheFixture(t)
	ctx := context.Background()
	if _, err := c.LookupByHost(ctx, "monopoli.cadenza.it"); err != nil {
		t.Fatal(err)
	}
	// L'istituto viene sospeso: dopo Invalidate si vede subito.
	s := validSpec()
	s.Status = StatusSuspended
	src.set("monopoli.cadenza.it", mustTenant(t, s))
	c.Invalidate("Monopoli.Cadenza.it:8443")
	got, err := c.LookupByHost(ctx, "monopoli.cadenza.it")
	if err != nil || got.Status() != StatusSuspended {
		t.Fatalf("dopo Invalidate = %v (%s), %v", got, got.Status(), err)
	}

	c.InvalidateTenant(stringsToUpper(monopoliID))
	if c.Len() != 0 {
		t.Errorf("InvalidateTenant: voci = %d, want 0", c.Len())
	}
	if _, err := c.LookupByHost(ctx, "monopoli.cadenza.it"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.LookupByHost(ctx, "bari.cadenza.it"); !errors.Is(err, ErrUnknownHost) {
		t.Fatal(err)
	}
	c.InvalidateAll()
	if c.Len() != 0 {
		t.Errorf("InvalidateAll: voci = %d, want 0", c.Len())
	}
	if n := src.calls.Load(); n != 4 {
		t.Errorf("letture = %d, want 4", n)
	}
}

func stringsToUpper(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'a' && c <= 'z' {
			b[i] = c - 'a' + 'A'
		}
	}
	return string(b)
}

// Molte richieste concorrenti sullo stesso host fanno una sola lettura.
func TestCacheSingleflight(t *testing.T) {
	src, _, c := newCacheFixture(t)
	src.gate = make(chan struct{})
	src.started = make(chan struct{}, 100)
	const n = 50
	var wg sync.WaitGroup
	errs := make(chan error, n)
	for range n {
		wg.Go(func() {
			got, err := c.LookupByHost(context.Background(), "monopoli.cadenza.it")
			if err == nil && got.Slug() != "monopoli" {
				err = errors.New("tenant sbagliato")
			}
			errs <- err
		})
	}
	<-src.started
	// Lascia il tempo alle altre goroutine di accodarsi alla lettura in corso.
	time.Sleep(20 * time.Millisecond)
	close(src.gate)
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if got := src.calls.Load(); got != 1 {
		t.Errorf("letture = %d, want 1", got)
	}
}

// Chi abbandona l'attesa non annulla la lettura per gli altri.
func TestCacheContextDelChiamante(t *testing.T) {
	src, _, c := newCacheFixture(t)
	src.gate = make(chan struct{})
	src.started = make(chan struct{}, 10)

	ctx1, cancel1 := context.WithCancel(context.Background())
	res1 := make(chan error, 1)
	go func() {
		_, err := c.LookupByHost(ctx1, "monopoli.cadenza.it")
		res1 <- err
	}()
	<-src.started
	res2 := make(chan error, 1)
	go func() {
		_, err := c.LookupByHost(context.Background(), "monopoli.cadenza.it")
		res2 <- err
	}()
	cancel1()
	if err := <-res1; !errors.Is(err, context.Canceled) {
		t.Fatalf("primo chiamante: err = %v, want context.Canceled", err)
	}
	close(src.gate)
	if err := <-res2; err != nil {
		t.Fatalf("secondo chiamante: err = %v (la lettura condivisa non va annullata)", err)
	}
	if c.Len() != 1 {
		t.Errorf("voci = %d, want 1", c.Len())
	}
}

// Una lettura in corso durante l'invalidazione non rimette in cache il valore
// vecchio, e le richieste successive non si accodano a quella lettura.
func TestCacheInvalidazioneDuranteLettura(t *testing.T) {
	src, _, c := newCacheFixture(t)
	src.gate = make(chan struct{})
	src.started = make(chan struct{}, 10)

	old := make(chan Tenant, 1)
	go func() {
		got, _ := c.LookupByHost(context.Background(), "monopoli.cadenza.it")
		old <- got
	}()
	<-src.started
	c.Invalidate("monopoli.cadenza.it")

	// La nuova richiesta parte con una lettura propria.
	fresh := make(chan Tenant, 1)
	go func() {
		got, _ := c.LookupByHost(context.Background(), "monopoli.cadenza.it")
		fresh <- got
	}()
	<-src.started
	s := validSpec()
	s.Status = StatusSuspended
	src.set("monopoli.cadenza.it", mustTenant(t, s))
	close(src.gate)
	<-old
	if got := <-fresh; got.Status() != StatusSuspended {
		t.Errorf("lettura dopo l'invalidazione = %s, want suspended", got.Status())
	}
	got, err := c.LookupByHost(context.Background(), "monopoli.cadenza.it")
	if err != nil || got.Status() != StatusSuspended {
		t.Errorf("in cache = %s, %v; want suspended", got.Status(), err)
	}
	if n := src.calls.Load(); n != 2 {
		t.Errorf("letture = %d, want 2", n)
	}
}

// Oltre MaxEntries le voci negative non si memorizzano più; i tenant trovati
// fanno posto togliendone una.
func TestCacheLimiteVoci(t *testing.T) {
	src := &countingRegistry{tenants: map[string]Tenant{
		"monopoli.cadenza.it": mustTenant(t, validSpec()),
		"bari.cadenza.it":     mustTenant(t, Spec{ID: bariID, Slug: "bari", Status: StatusActive}),
	}}
	c := NewCachedRegistry(src, CacheOptions{MaxEntries: 2})
	ctx := context.Background()
	for _, h := range []string{"x1.cadenza.it", "x2.cadenza.it", "x3.cadenza.it"} {
		if _, err := c.LookupByHost(ctx, h); !errors.Is(err, ErrUnknownHost) {
			t.Fatal(err)
		}
	}
	if c.Len() != 2 {
		t.Fatalf("voci = %d, want 2", c.Len())
	}
	for _, h := range []string{"monopoli.cadenza.it", "bari.cadenza.it"} {
		if _, err := c.LookupByHost(ctx, h); err != nil {
			t.Fatal(err)
		}
	}
	before := src.calls.Load()
	for _, h := range []string{"monopoli.cadenza.it", "bari.cadenza.it"} {
		if _, err := c.LookupByHost(ctx, h); err != nil {
			t.Fatal(err)
		}
	}
	if src.calls.Load() != before {
		t.Errorf("i tenant trovati devono restare in cache al posto delle voci negative")
	}
}

// Uso concorrente con invalidazioni: nessuna corsa (go test -race).
func TestCacheConcorrente(t *testing.T) {
	src, clk, c := newCacheFixture(t)
	src.set("bari.cadenza.it", mustTenant(t, Spec{ID: bariID, Slug: "bari", Status: StatusActive}))
	var wg sync.WaitGroup
	for i := range 16 {
		wg.Go(func() {
			for j := range 200 {
				host := []string{"monopoli.cadenza.it", "bari.cadenza.it", "ignoto.cadenza.it"}[(i+j)%3]
				_, err := c.LookupByHost(context.Background(), host)
				if err != nil && !errors.Is(err, ErrUnknownHost) {
					t.Error(err)
					return
				}
				switch j % 50 {
				case 0:
					c.Invalidate(host)
				case 25:
					c.InvalidateTenant(bariID)
				case 49:
					clk.Advance(time.Second)
				}
			}
		})
	}
	wg.Wait()
	c.InvalidateAll()
}

func TestNewCachedRegistrySenzaSorgente(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("atteso panic")
		}
	}()
	NewCachedRegistry(nil, CacheOptions{})
}
