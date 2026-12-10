package validate

import (
	"context"
	"errors"
	"sync"

	"github.com/jackc/pgx/v5"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// cache è l'equivalente di createValidationCache della 1.x: dati invarianti
// per una serie di validazioni ravvicinate (ricorrenze, alternative), letti
// una volta sola. Le prenotazioni non sono mai in cache. Il mutex rende
// sicuro l'uso da più goroutine, anche se una transazione si usa da una sola.
type cache struct {
	mu                 sync.Mutex
	rule               map[string]*tenantdb.BookingRule // ruolo → regola (nil = assente)
	quotas             map[string][]tenantdb.BookingQuota
	exceptions         map[string][]tenantdb.BookingRuleException
	room               map[int32]*tenantdb.Room // id → aula (nil = assente)
	roomEquipmentTypes map[int32]map[string]bool
	roomsByType        map[string][]int32
	roomsByBuilding    map[int32][]int32
	roomsByEquipment   map[string][]int32
}

func newCache() *cache {
	return &cache{
		rule:               map[string]*tenantdb.BookingRule{},
		quotas:             map[string][]tenantdb.BookingQuota{},
		exceptions:         map[string][]tenantdb.BookingRuleException{},
		room:               map[int32]*tenantdb.Room{},
		roomEquipmentTypes: map[int32]map[string]bool{},
		roomsByType:        map[string][]int32{},
		roomsByBuilding:    map[int32][]int32{},
		roomsByEquipment:   map[string][]int32{},
	}
}

// cached legge m[k] o, se manca, lo carica con load e lo memorizza. Il
// caricamento avviene fuori dal lock: due goroutine possono caricare la
// stessa chiave, con lo stesso risultato.
func cached[K comparable, V any](c *cache, m map[K]V, k K, load func() (V, error)) (V, error) {
	c.mu.Lock()
	v, ok := m[k]
	c.mu.Unlock()
	if ok {
		return v, nil
	}
	v, err := load()
	if err != nil {
		return v, err
	}
	c.mu.Lock()
	m[k] = v
	c.mu.Unlock()
	return v, nil
}

func (c *cache) getRoom(ctx context.Context, q *tenantdb.Queries, id int32) (*tenantdb.Room, error) {
	return cached(c, c.room, id, func() (*tenantdb.Room, error) {
		r, err := q.ValRoom(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		return &r, nil
	})
}

func (c *cache) getRule(ctx context.Context, q *tenantdb.Queries, role string) (*tenantdb.BookingRule, error) {
	return cached(c, c.rule, role, func() (*tenantdb.BookingRule, error) {
		r, err := q.ValBookingRule(ctx, role)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		return &r, nil
	})
}

func (c *cache) getQuotas(ctx context.Context, q *tenantdb.Queries, role string) ([]tenantdb.BookingQuota, error) {
	return cached(c, c.quotas, role, func() ([]tenantdb.BookingQuota, error) {
		return q.ValActiveQuotas(ctx, role)
	})
}

func (c *cache) getExceptions(ctx context.Context, q *tenantdb.Queries, role string) ([]tenantdb.BookingRuleException, error) {
	return cached(c, c.exceptions, role, func() ([]tenantdb.BookingRuleException, error) {
		return q.ValActiveExceptions(ctx, role)
	})
}

func (c *cache) getRoomEquipmentTypes(ctx context.Context, q *tenantdb.Queries, roomID int32) (map[string]bool, error) {
	return cached(c, c.roomEquipmentTypes, roomID, func() (map[string]bool, error) {
		list, err := q.ValRoomEquipmentTypes(ctx, roomID)
		if err != nil {
			return nil, err
		}
		set := make(map[string]bool, len(list))
		for _, t := range list {
			set[t] = true
		}
		return set, nil
	})
}

func (c *cache) getRoomsByType(ctx context.Context, q *tenantdb.Queries, typ string) ([]int32, error) {
	return cached(c, c.roomsByType, typ, func() ([]int32, error) {
		return q.ValRoomIDsByType(ctx, typ)
	})
}

func (c *cache) getRoomsByBuilding(ctx context.Context, q *tenantdb.Queries, buildingID int32) ([]int32, error) {
	return cached(c, c.roomsByBuilding, buildingID, func() ([]int32, error) {
		return q.ValRoomIDsByBuilding(ctx, buildingID)
	})
}

func (c *cache) getRoomsByEquipment(ctx context.Context, q *tenantdb.Queries, typ string) ([]int32, error) {
	return cached(c, c.roomsByEquipment, typ, func() ([]int32, error) {
		return q.ValRoomIDsByEquipmentType(ctx, typ)
	})
}
