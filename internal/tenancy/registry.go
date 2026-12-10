package tenancy

import (
	"context"
	"errors"
	"fmt"
)

// ErrUnknownHost indica che l'host non corrisponde a nessun istituto. Non
// esiste un istituto di default: chi riceve questo errore deve rifiutare la
// richiesta.
var ErrUnknownHost = errors.New("tenancy: host sconosciuto")

// Registry traduce un host nel tenant che lo possiede.
//
// LookupByHost riceve l'host di una richiesta e restituisce il Tenant in
// qualunque stato (è il chiamante a decidere se servirlo), oppure un errore
// che soddisfa errors.Is(err, ErrUnknownHost) se l'host non appartiene a un
// istituto. Ogni altro errore è un guasto del registro (database
// irraggiungibile, context annullato) e non va confuso con un host
// sconosciuto. Le implementazioni devono essere sicure per l'uso concorrente
// e non devono fidarsi che l'host sia già normalizzato.
type Registry interface {
	LookupByHost(ctx context.Context, host string) (Tenant, error)
}

// StaticRegistry è un Registry in memoria, fisso dopo la costruzione: adatto
// a test e sviluppo. È sicuro per l'uso concorrente senza lock perché nessun
// metodo lo modifica.
type StaticRegistry struct {
	domain Domain
	bySlug map[string]Tenant
}

var _ Registry = (*StaticRegistry)(nil)

// NewStaticRegistry costruisce un registro con i tenant indicati, raggiungibili
// come <slug>.<dominio base>. Rifiuta tenant zero, slug o ID duplicati e slug
// riservati dal dominio, che sarebbero irraggiungibili.
func NewStaticRegistry(d Domain, tenants ...Tenant) (*StaticRegistry, error) {
	if d.IsZero() {
		return nil, errors.New("tenancy: dominio base non configurato")
	}
	bySlug := make(map[string]Tenant, len(tenants))
	ids := make(map[string]struct{}, len(tenants))
	for _, t := range tenants {
		switch {
		case t.IsZero():
			return nil, errors.New("tenancy: tenant non inizializzato nel registro")
		case d.Reserved(t.Slug()):
			return nil, fmt.Errorf("tenancy: slug %q riservato dal dominio", t.Slug())
		}
		if _, dup := bySlug[t.Slug()]; dup {
			return nil, fmt.Errorf("tenancy: slug duplicato %q", t.Slug())
		}
		if _, dup := ids[t.ID()]; dup {
			return nil, fmt.Errorf("tenancy: ID duplicato %s", t.ID())
		}
		bySlug[t.Slug()] = t
		ids[t.ID()] = struct{}{}
	}
	return &StaticRegistry{domain: d, bySlug: bySlug}, nil
}

// LookupByHost implementa Registry. Gli host malformati, riservati o fuori
// dal dominio base danno ErrUnknownHost come quelli non registrati.
func (s *StaticRegistry) LookupByHost(ctx context.Context, host string) (Tenant, error) {
	if err := ctx.Err(); err != nil {
		return Tenant{}, err
	}
	slug, err := s.domain.SlugFromHost(host)
	if err != nil {
		if errors.Is(err, ErrUnknownHost) {
			return Tenant{}, err
		}
		return Tenant{}, fmt.Errorf("%w: %w", ErrUnknownHost, err)
	}
	t, ok := s.bySlug[slug]
	if !ok {
		return Tenant{}, fmt.Errorf("%w: %q", ErrUnknownHost, s.domain.Host(slug))
	}
	return t, nil
}
