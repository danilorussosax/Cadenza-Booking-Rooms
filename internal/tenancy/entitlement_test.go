package tenancy

import (
	"context"
	"slices"
	"testing"
)

func TestModuleCatalog(t *testing.T) {
	if got := EntitlementKeys(); !slices.Equal(got, []string{"monte_ore", "prestiti"}) {
		t.Fatalf("EntitlementKeys = %v", got)
	}
	for _, k := range []string{"monte_ore", "monteOre"} {
		if m, ok := LookupModule(k); !ok || m.Key != EntitlementMonteOre || m.LegacyColumn != "moduleMonteOreEnabled" {
			t.Errorf("LookupModule(%q) = %+v, %v", k, m, ok)
		}
	}
	for _, k := range []string{"prestiti", "instrumentLoans"} {
		if m, ok := LookupModule(k); !ok || m.Key != EntitlementPrestiti {
			t.Errorf("LookupModule(%q) = %+v, %v", k, m, ok)
		}
	}
	for _, k := range []string{"", "monteore", "MONTE_ORE", "analytics"} {
		if _, ok := LookupModule(k); ok {
			t.Errorf("LookupModule(%q) trovato", k)
		}
	}
	c := ModuleCatalog()
	c[0].Key = "manomesso"
	if _, ok := LookupModule("manomesso"); ok {
		t.Fatal("ModuleCatalog deve restituire una copia")
	}
}

// Il registro salva le chiavi canoniche con il trattino basso: il tenant deve
// restare costruibile.
func TestModuliConTrattinoBasso(t *testing.T) {
	tn := mustTenant(t, Spec{ID: monopoliID, Slug: "monopoli", Status: StatusActive,
		Modules: []string{"monte_ore", "prestiti"}})
	if !tn.HasModule("monte_ore") {
		t.Fatal("monte_ore assente")
	}
	if _, err := New(Spec{ID: monopoliID, Slug: "x", Status: StatusActive, Modules: []string{"_x"}}); err == nil {
		t.Fatal("un modulo che inizia con _ va rifiutato")
	}
}

// Matrice entitlement × flag dell'istituto, per tutte le chiavi.
func TestModuleEnabledMatrice(t *testing.T) {
	for _, tc := range []struct {
		name     string
		modules  []string
		flag     bool
		module   string
		expected bool
	}{
		{"acquistato e acceso", []string{"monte_ore"}, true, "monte_ore", true},
		{"acquistato e acceso, chiave 1.x", []string{"monte_ore"}, true, "monteOre", true},
		{"acquistato ma spento dall'admin", []string{"monte_ore"}, false, "monteOre", false},
		{"non acquistato ma acceso dall'admin", []string{"prestiti"}, true, "monteOre", false},
		{"non acquistato e spento", nil, false, "monte_ore", false},
		{"prestiti acquistato e acceso", []string{"prestiti"}, true, "instrumentLoans", true},
		{"prestiti non acquistato", []string{"monte_ore"}, true, "instrumentLoans", false},
		{"modulo fuori catalogo", []string{"analytics"}, true, "analytics", false},
		{"chiave 1.x nel tenant in memoria", []string{"monteOre"}, true, "monte_ore", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tn := mustTenant(t, Spec{ID: monopoliID, Slug: "monopoli", Status: StatusActive, Modules: tc.modules})
			if got := ModuleEnabled(tn, tc.module, tc.flag); got != tc.expected {
				t.Fatalf("ModuleEnabled = %v, atteso %v", got, tc.expected)
			}
			ctx := NewContext(context.Background(), tn)
			if got := ModuleEnabledInContext(ctx, tc.module, tc.flag); got != tc.expected {
				t.Fatalf("ModuleEnabledInContext = %v, atteso %v", got, tc.expected)
			}
		})
	}
	if ModuleEnabledInContext(context.Background(), "monte_ore", true) {
		t.Fatal("senza tenant il modulo deve restare chiuso")
	}
	if ModuleEnabled(Tenant{}, "monte_ore", true) {
		t.Fatal("tenant zero: modulo chiuso")
	}
}
