package ratelimit

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"sync"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/reqctx"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// Store conta le richieste per chiave in finestre fisse. È l'interfaccia per
// passare più avanti a Valkey (INCR + PEXPIRE NX in uno script) senza
// toccare i limiter.
type Store interface {
	// Increment conta un colpo per key e restituisce i colpi nella finestra
	// corrente e la sua scadenza. Una finestra scaduta riparte da 1.
	Increment(ctx context.Context, key string, window time.Duration) (Result, error)
	// Decrement toglie un colpo (mai sotto zero).
	Decrement(ctx context.Context, key string) error
	// Reset azzera la chiave.
	Reset(ctx context.Context, key string) error
}

// Result è lo stato di una chiave dopo Increment.
type Result struct {
	Hits    int
	ResetAt time.Time
}

// ErrNoTenantDB: PGStore usato fuori dalla catena del tenant.
var ErrNoTenantDB = errors.New("ratelimit: nessun database dell'istituto nel contesto")

// PGStore conserva i contatori nella tabella rate_limit_buckets del database
// dell'istituto della richiesta (reqctx.TenantDB), come PgRateLimitStore
// della 1.x: stessa tabella, stesso UPSERT atomico con l'orologio del
// database, stessa chiave sha256("<nome del limiter>:<chiave>"). Un
// istituto migrato dalla 1.x conserva quindi i contatori in corso.
//
// La tabella vive nel DB di ogni istituto: i contatori di un istituto non
// toccano quelli di un altro e nessuna chiave può collidere fra istituti.
type PGStore struct{}

// Increment implementa Store.
func (PGStore) Increment(ctx context.Context, key string, window time.Duration) (Result, error) {
	q, ok := reqctx.Queries(ctx)
	if !ok {
		return Result{}, ErrNoTenantDB
	}
	row, err := q.RateLimitIncrement(ctx, tenantdb.RateLimitIncrementParams{
		Key:      hashKey(key),
		WindowMs: float64(window.Milliseconds()),
	})
	if err != nil {
		return Result{}, err
	}
	return Result{Hits: int(row.Hits), ResetAt: row.ResetAt}, nil
}

// Decrement implementa Store.
func (PGStore) Decrement(ctx context.Context, key string) error {
	q, ok := reqctx.Queries(ctx)
	if !ok {
		return ErrNoTenantDB
	}
	return q.RateLimitDecrement(ctx, hashKey(key))
}

// Reset implementa Store.
func (PGStore) Reset(ctx context.Context, key string) error {
	q, ok := reqctx.Queries(ctx)
	if !ok {
		return ErrNoTenantDB
	}
	return q.RateLimitReset(ctx, hashKey(key))
}

// hashKey è PgRateLimitStore.key: sha256 esadecimale di "<prefisso>:<valore>"
// (la colonna key è VARCHAR(64)).
func hashKey(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:])
}

// MemoryStore tiene i contatori in memoria, per processo: per i test e per
// un core senza database (non condiviso fra istanze).
type MemoryStore struct {
	mu      sync.Mutex
	buckets map[string]Result
	now     func() time.Time
	lastGC  time.Time
}

// NewMemoryStore crea un archivio in memoria; now nil → time.Now.
func NewMemoryStore(now func() time.Time) *MemoryStore {
	if now == nil {
		now = time.Now
	}
	return &MemoryStore{buckets: map[string]Result{}, now: now}
}

// Increment implementa Store.
func (m *MemoryStore) Increment(_ context.Context, key string, window time.Duration) (Result, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	if now.Sub(m.lastGC) > time.Minute {
		for k, b := range m.buckets {
			if !b.ResetAt.After(now) {
				delete(m.buckets, k)
			}
		}
		m.lastGC = now
	}
	b, ok := m.buckets[key]
	if !ok || !b.ResetAt.After(now) {
		b = Result{ResetAt: now.Add(window)}
	}
	b.Hits++
	m.buckets[key] = b
	return b, nil
}

// Decrement implementa Store.
func (m *MemoryStore) Decrement(_ context.Context, key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if b, ok := m.buckets[key]; ok && b.Hits > 0 {
		b.Hits--
		m.buckets[key] = b
	}
	return nil
}

// Reset implementa Store.
func (m *MemoryStore) Reset(_ context.Context, key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.buckets, key)
	return nil
}
