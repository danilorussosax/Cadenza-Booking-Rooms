package platform

import (
	"context"
	"errors"
	"fmt"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/tenancy"
)

// HostLookup è la parte del Repository che serve alla risoluzione del tenant.
// *Repository la soddisfa; nei test basta un fake.
type HostLookup interface {
	LookupByHost(ctx context.Context, host string) (Institute, error)
}

// TenancyRegistry adatta il registro centrale a tenancy.Registry, così il
// middleware tenancy.Resolve può leggere gli istituti da cadenza_platform.
//
// Rispetta il contratto di tenancy.Registry: restituisce il tenant in qualunque
// stato (è il middleware a rifiutare quelli non attivi), ErrUnknownHost solo se
// l'host non appartiene a nessun istituto, ogni altro errore come guasto.
// Non tiene cache: va aggiunta prima di metterlo davanti al traffico reale.
type TenancyRegistry struct {
	src HostLookup
}

// NewTenancyRegistry costruisce l'adattatore sopra il registro.
func NewTenancyRegistry(src HostLookup) *TenancyRegistry {
	if src == nil {
		panic("platform: NewTenancyRegistry senza sorgente")
	}
	return &TenancyRegistry{src: src}
}

// LookupByHost implementa tenancy.Registry.
func (r *TenancyRegistry) LookupByHost(ctx context.Context, host string) (tenancy.Tenant, error) {
	inst, err := r.src.LookupByHost(ctx, host)
	if errors.Is(err, ErrNotFound) {
		return tenancy.Tenant{}, tenancy.ErrUnknownHost
	}
	if err != nil {
		return tenancy.Tenant{}, fmt.Errorf("platform: lookup host: %w", err)
	}
	status, err := tenancy.ParseStatus(string(inst.Status))
	if err != nil {
		return tenancy.Tenant{}, fmt.Errorf("platform: istituto %s: %w", inst.ID, err)
	}
	t, err := tenancy.New(tenancy.Spec{
		ID:       inst.ID.String(),
		Slug:     inst.Slug,
		Status:   status,
		TimeZone: inst.Timezone,
		Modules:  inst.Modules,
		Plan:     inst.Plan,
	})
	if err != nil {
		return tenancy.Tenant{}, fmt.Errorf("platform: istituto %s: %w", inst.ID, err)
	}
	return t, nil
}

var _ tenancy.Registry = (*TenancyRegistry)(nil)
