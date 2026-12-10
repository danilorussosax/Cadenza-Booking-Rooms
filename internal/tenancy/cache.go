package tenancy

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"
)

// Default di CachedRegistry.
const (
	DefaultCacheTTL           = 30 * time.Second
	DefaultCacheNegativeTTL   = 5 * time.Second
	DefaultCacheMaxEntries    = 10_000
	DefaultCacheLookupTimeout = 5 * time.Second
)

// CacheOptions configura CachedRegistry. I campi a zero prendono i default.
type CacheOptions struct {
	// TTL è la durata di un tenant in cache, in qualunque stato (default 30s).
	// È anche il ritardo massimo con cui una sospensione fatta altrove
	// diventa visibile, se nessuno chiama Invalidate.
	TTL time.Duration
	// NegativeTTL è la durata di un host sconosciuto in cache (default 5s):
	// breve, perché un istituto appena attivato deve diventare raggiungibile
	// in fretta.
	NegativeTTL time.Duration
	// MaxEntries limita le voci in cache (default 10.000). Oltre il limite le
	// risposte negative non vengono più memorizzate: uno scanner che prova
	// sottodomini a caso non può far crescere la memoria senza limite.
	MaxEntries int
	// LookupTimeout limita la lettura dal registro sottostante, che è
	// condivisa tra le richieste in attesa sullo stesso host e quindi non usa
	// il context di nessuna di loro (default 5s).
	LookupTimeout time.Duration
	// Now sostituisce l'orologio nei test.
	Now func() time.Time
}

// CachedRegistry avvolge un Registry con una cache in memoria:
//
//   - un tenant trovato resta in cache per TTL, in qualunque stato (è
//     Resolve a decidere se servirlo);
//   - un host sconosciuto (ErrUnknownHost) resta in cache per NegativeTTL;
//   - gli altri errori (registro irraggiungibile) non si memorizzano mai;
//   - le richieste concorrenti sullo stesso host fanno una sola lettura
//     (singleflight); ciascuna smette di aspettare quando scade il proprio
//     context, senza annullare la lettura per le altre;
//   - Invalidate, InvalidateTenant e InvalidateAll tolgono voci subito, e
//     una lettura già in corso al momento dell'invalidazione non rimette in
//     cache il valore vecchio.
//
// È sicuro per l'uso concorrente.
type CachedRegistry struct {
	src  Registry
	opts CacheOptions
	sf   singleflight.Group

	mu      sync.Mutex
	entries map[string]cacheEntry
	// gen cresce a ogni invalidazione: una lettura iniziata prima non può
	// scrivere in cache il proprio risultato.
	gen uint64
}

type cacheEntry struct {
	tenant  Tenant // zero per una voce negativa
	expires time.Time
}

var _ Registry = (*CachedRegistry)(nil)

// NewCachedRegistry costruisce la cache sopra src. Va in panic se src è nil.
func NewCachedRegistry(src Registry, opts CacheOptions) *CachedRegistry {
	if src == nil {
		panic("tenancy: NewCachedRegistry senza Registry")
	}
	if opts.TTL <= 0 {
		opts.TTL = DefaultCacheTTL
	}
	if opts.NegativeTTL <= 0 {
		opts.NegativeTTL = DefaultCacheNegativeTTL
	}
	if opts.MaxEntries <= 0 {
		opts.MaxEntries = DefaultCacheMaxEntries
	}
	if opts.LookupTimeout <= 0 {
		opts.LookupTimeout = DefaultCacheLookupTimeout
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	return &CachedRegistry{src: src, opts: opts, entries: make(map[string]cacheEntry)}
}

// lookupResult è il risultato condiviso dal singleflight.
type lookupResult struct {
	tenant Tenant
	err    error
}

// LookupByHost implementa Registry.
func (c *CachedRegistry) LookupByHost(ctx context.Context, host string) (Tenant, error) {
	if err := ctx.Err(); err != nil {
		return Tenant{}, err
	}
	key, err := NormalizeHost(host)
	if err != nil {
		return Tenant{}, fmt.Errorf("%w: %w", ErrUnknownHost, err)
	}
	t, hit, known, gen := c.get(key)
	if hit {
		if !known {
			return Tenant{}, fmt.Errorf("%w: %q", ErrUnknownHost, key)
		}
		return t, nil
	}

	// La generazione fa parte della chiave: dopo un'invalidazione le nuove
	// richieste non si accodano a una lettura iniziata prima.
	ch := c.sf.DoChan(strconv.FormatUint(gen, 10)+"|"+key, func() (any, error) {
		// La lettura è condivisa: non dipende dal context di chi l'ha
		// avviata (che potrebbe andarsene), ma conserva i suoi valori.
		lctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), c.opts.LookupTimeout)
		defer cancel()
		t, err := c.src.LookupByHost(lctx, key)
		c.store(key, gen, t, err)
		return lookupResult{t, err}, nil
	})
	select {
	case <-ctx.Done():
		return Tenant{}, ctx.Err()
	case res := <-ch:
		r := res.Val.(lookupResult)
		return r.tenant, r.err
	}
}

// get legge la cache: hit=false se la voce manca o è scaduta; known=false per
// una voce negativa; gen è la generazione corrente.
func (c *CachedRegistry) get(key string) (t Tenant, hit, known bool, gen uint64) {
	now := c.opts.Now()
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.entries[key]
	if !ok {
		return Tenant{}, false, false, c.gen
	}
	if !now.Before(e.expires) {
		delete(c.entries, key)
		return Tenant{}, false, false, c.gen
	}
	return e.tenant, true, !e.tenant.IsZero(), c.gen
}

// store memorizza l'esito di una lettura iniziata alla generazione gen.
func (c *CachedRegistry) store(key string, gen uint64, t Tenant, err error) {
	var ttl time.Duration
	switch {
	case err == nil && !t.IsZero():
		ttl = c.opts.TTL
	case errors.Is(err, ErrUnknownHost):
		ttl, t = c.opts.NegativeTTL, Tenant{}
	default:
		return // guasto del registro o risposta incoerente: mai in cache
	}
	now := c.opts.Now()
	c.mu.Lock()
	defer c.mu.Unlock()
	if gen != c.gen {
		return // invalidato durante la lettura
	}
	if _, exists := c.entries[key]; !exists && len(c.entries) >= c.opts.MaxEntries {
		c.sweepLocked(now)
		if len(c.entries) >= c.opts.MaxEntries && t.IsZero() {
			return // piena: le voci negative si sacrificano per prime
		}
		if len(c.entries) >= c.opts.MaxEntries {
			c.evictOneLocked()
		}
	}
	c.entries[key] = cacheEntry{tenant: t, expires: now.Add(ttl)}
}

// sweepLocked toglie le voci scadute.
func (c *CachedRegistry) sweepLocked(now time.Time) {
	for k, e := range c.entries {
		if !now.Before(e.expires) {
			delete(c.entries, k)
		}
	}
}

// evictOneLocked fa posto a un tenant trovato: prima una voce negativa,
// altrimenti una voce qualsiasi.
func (c *CachedRegistry) evictOneLocked() {
	victim := ""
	for k, e := range c.entries {
		victim = k
		if e.tenant.IsZero() {
			break
		}
	}
	delete(c.entries, victim)
}

// Invalidate toglie dalla cache l'host indicato (in qualunque forma: viene
// normalizzato). Da chiamare quando un istituto cambia stato, host o moduli.
func (c *CachedRegistry) Invalidate(host string) {
	key, err := NormalizeHost(host)
	if err != nil {
		return
	}
	c.mu.Lock()
	delete(c.entries, key)
	c.gen++
	c.mu.Unlock()
}

// InvalidateTenant toglie dalla cache tutte le voci del tenant con quell'ID
// (UUID, maiuscole ammesse).
func (c *CachedRegistry) InvalidateTenant(id string) {
	id, err := canonicalUUID(id)
	if err != nil {
		return
	}
	c.mu.Lock()
	for k, e := range c.entries {
		if e.tenant.ID() == id {
			delete(c.entries, k)
		}
	}
	c.gen++
	c.mu.Unlock()
}

// InvalidateAll svuota la cache.
func (c *CachedRegistry) InvalidateAll() {
	c.mu.Lock()
	clear(c.entries)
	c.gen++
	c.mu.Unlock()
}

// Len restituisce il numero di voci in cache, scadute comprese (metriche e
// test).
func (c *CachedRegistry) Len() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.entries)
}
