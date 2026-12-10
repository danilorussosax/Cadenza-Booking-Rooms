package tenancy

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
)

const bariID = "7d3c2b1a-0f9e-4c8d-b7a6-1e2f3a4b5c6d"

func testDomain(t *testing.T) Domain {
	t.Helper()
	d, err := ParseDomain("cadenza.it")
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestNewStaticRegistryRejects(t *testing.T) {
	d := testDomain(t)
	monopoli := mustTenant(t, validSpec())
	bari := mustTenant(t, Spec{ID: bariID, Slug: "bari", Status: StatusActive})
	sameSlug := mustTenant(t, Spec{ID: bariID, Slug: "monopoli", Status: StatusActive})
	sameID := mustTenant(t, Spec{ID: monopoliID, Slug: "bari", Status: StatusActive})
	statusTenant := mustTenant(t, Spec{ID: bariID, Slug: "status", Status: StatusActive})
	dStatus, err := ParseDomain("cadenza.it", "status")
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name    string
		domain  Domain
		tenants []Tenant
		wantErr string
	}{
		{"valido", d, []Tenant{monopoli, bari}, ""},
		{"vuoto", d, nil, ""},
		{"dominio zero", Domain{}, []Tenant{monopoli}, "dominio"},
		{"tenant zero", d, []Tenant{{}}, "non inizializzato"},
		{"slug duplicato", d, []Tenant{monopoli, sameSlug}, "slug duplicato"},
		{"ID duplicato", d, []Tenant{monopoli, sameID}, "ID duplicato"},
		{"slug riservato dal dominio", dStatus, []Tenant{statusTenant}, "riservato"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := NewStaticRegistry(tc.domain, tc.tenants...)
			switch {
			case tc.wantErr == "" && err != nil:
				t.Fatalf("errore inatteso: %v", err)
			case tc.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tc.wantErr)):
				t.Fatalf("errore = %v, atteso che contenga %q", err, tc.wantErr)
			}
		})
	}
}

func TestStaticRegistryLookup(t *testing.T) {
	suspended := mustTenant(t, Spec{ID: bariID, Slug: "bari", Status: StatusSuspended})
	reg, err := NewStaticRegistry(testDomain(t), mustTenant(t, validSpec()), suspended)
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		host     string
		wantSlug string // "" = atteso ErrUnknownHost
	}{
		{"monopoli.cadenza.it", "monopoli"},
		{"MONOPOLI.cadenza.it:8443", "monopoli"},
		{"monopoli.cadenza.it.", "monopoli"},
		{"bari.cadenza.it", "bari"}, // il registro restituisce anche i non attivi
		{"foggia.cadenza.it", ""},
		{"cadenza.it", ""},
		{"admin.cadenza.it", ""},
		{"www.cadenza.it", ""},
		{"monopoli.cadenza.com", ""},
		{"x.monopoli.cadenza.it", ""},
		{"", ""},
		{"127.0.0.1", ""},
	}
	for _, tc := range tests {
		t.Run(tc.host, func(t *testing.T) {
			got, err := reg.LookupByHost(context.Background(), tc.host)
			if tc.wantSlug == "" {
				if !errors.Is(err, ErrUnknownHost) || !got.IsZero() {
					t.Fatalf("LookupByHost(%q) = %v, %v; atteso ErrUnknownHost", tc.host, got, err)
				}
				return
			}
			if err != nil || got.Slug() != tc.wantSlug {
				t.Fatalf("LookupByHost(%q) = %v, %v; atteso %q", tc.host, got, err, tc.wantSlug)
			}
		})
	}
}

func TestStaticRegistryHonoursContext(t *testing.T) {
	reg, err := NewStaticRegistry(testDomain(t), mustTenant(t, validSpec()))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = reg.LookupByHost(ctx, "monopoli.cadenza.it")
	if !errors.Is(err, context.Canceled) || errors.Is(err, ErrUnknownHost) {
		t.Fatalf("err = %v, atteso context.Canceled e non ErrUnknownHost", err)
	}
}

func TestStaticRegistryConcurrent(t *testing.T) {
	reg, err := NewStaticRegistry(testDomain(t),
		mustTenant(t, validSpec()),
		mustTenant(t, Spec{ID: bariID, Slug: "bari", Status: StatusActive}))
	if err != nil {
		t.Fatal(err)
	}
	hosts := []string{"monopoli.cadenza.it", "bari.cadenza.it", "nessuno.cadenza.it"}
	var wg sync.WaitGroup
	for i := range 64 {
		wg.Go(func() {
			h := hosts[i%len(hosts)]
			tn, err := reg.LookupByHost(context.Background(), h)
			if h == "nessuno.cadenza.it" {
				if !errors.Is(err, ErrUnknownHost) {
					t.Errorf("%s: %v", h, err)
				}
				return
			}
			if err != nil || tn.Slug()+".cadenza.it" != h {
				t.Errorf("%s: %v, %v", h, tn, err)
			}
		})
	}
	wg.Wait()
}
