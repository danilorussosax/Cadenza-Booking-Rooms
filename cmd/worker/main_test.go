package main

import (
	"context"
	"fmt"
	"testing"
	"uuid"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/platform"
)

// fakeLister simula il registro: n istituti attivi, ordinati per slug.
type fakeLister struct {
	n     int
	calls []platform.ListOptions
}

func (f *fakeLister) List(_ context.Context, opt platform.ListOptions) ([]platform.Institute, error) {
	f.calls = append(f.calls, opt)
	var out []platform.Institute
	for i := range f.n {
		slug := fmt.Sprintf("ist-%05d", i)
		if slug <= opt.AfterSlug {
			continue
		}
		out = append(out, platform.Institute{ID: uuid.NewV4(), Slug: slug})
		if len(out) == opt.Limit {
			break
		}
	}
	return out, nil
}

func TestRegistryTenantsPagina(t *testing.T) {
	for _, n := range []int{0, 3, listPage, listPage + 1, 2*listPage + 5} {
		f := &fakeLister{n: n}
		ids, err := registryTenants{f}.ActiveTenants(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if len(ids) != n {
			t.Errorf("n=%d: %d istituti", n, len(ids))
		}
		for _, c := range f.calls {
			if c.Status != platform.StatusActive {
				t.Errorf("n=%d: filtro di stato %q", n, c.Status)
			}
		}
		if want := n/listPage + 1; len(f.calls) != want {
			t.Errorf("n=%d: %d pagine, attese %d", n, len(f.calls), want)
		}
	}
}
