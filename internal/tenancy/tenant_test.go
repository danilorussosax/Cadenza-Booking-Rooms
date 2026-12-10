package tenancy

import (
	"bytes"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"
)

const monopoliID = "0b9e6a52-3c1f-4d7e-9a41-5f2c8e7d1a30"

func validSpec() Spec {
	return Spec{
		ID:      monopoliID,
		Slug:    "monopoli",
		Status:  StatusActive,
		Modules: []string{ModuleMonteOre},
		Plan:    "pilota",
	}
}

func mustTenant(t *testing.T, s Spec) Tenant {
	t.Helper()
	tn, err := New(s)
	if err != nil {
		t.Fatalf("New(%+v): %v", s, err)
	}
	return tn
}

func TestNewValidates(t *testing.T) {
	tests := []struct {
		name    string
		mutate  func(*Spec)
		wantErr string // sottostringa; "" = nessun errore
	}{
		{"valido", func(*Spec) {}, ""},
		{"UUID maiuscolo ammesso", func(s *Spec) { s.ID = strings.ToUpper(monopoliID) }, ""},
		{"ID vuoto", func(s *Spec) { s.ID = "" }, "UUID canonico"},
		{"UUID nullo", func(s *Spec) { s.ID = "00000000-0000-0000-0000-000000000000" }, "nullo"},
		{"UUID compatto", func(s *Spec) { s.ID = strings.ReplaceAll(monopoliID, "-", "") }, "UUID canonico"},
		{"UUID tra graffe", func(s *Spec) { s.ID = "{" + monopoliID[:34] + "}" }, "UUID canonico"},
		{"UUID trattino fuori posto", func(s *Spec) { s.ID = "0b9e6a523-c1f-4d7e-9a41-5f2c8e7d1a30" }, "UUID canonico"},
		{"UUID carattere non esadecimale", func(s *Spec) { s.ID = "0b9e6a52-3c1f-4d7e-9a41-5f2c8e7d1a3g" }, "UUID canonico"},
		{"slug vuoto", func(s *Spec) { s.Slug = "" }, "slug non valido"},
		{"slug maiuscolo", func(s *Spec) { s.Slug = "Monopoli" }, "slug non valido"},
		{"slug con punto", func(s *Spec) { s.Slug = "a.b" }, "slug non valido"},
		{"slug con underscore", func(s *Spec) { s.Slug = "mono_poli" }, "slug non valido"},
		{"slug trattino iniziale", func(s *Spec) { s.Slug = "-monopoli" }, "slug non valido"},
		{"slug trattino finale", func(s *Spec) { s.Slug = "monopoli-" }, "slug non valido"},
		{"slug 64 caratteri", func(s *Spec) { s.Slug = strings.Repeat("a", 64) }, "slug non valido"},
		{"slug 63 caratteri", func(s *Spec) { s.Slug = strings.Repeat("a", 63) }, ""},
		{"slug con trattino interno", func(s *Spec) { s.Slug = "bari-piccinni" }, ""},
		{"slug riservato admin", func(s *Spec) { s.Slug = "admin" }, "riservato"},
		{"slug riservato www", func(s *Spec) { s.Slug = "www" }, "riservato"},
		{"slug riservato api", func(s *Spec) { s.Slug = "api" }, "riservato"},
		{"slug punycode", func(s *Spec) { s.Slug = "xn--monopli-x9a" }, "punycode"},
		{"stato vuoto", func(s *Spec) { s.Status = "" }, "stato"},
		{"stato sconosciuto", func(s *Spec) { s.Status = "deleted" }, "stato"},
		{"fuso esplicito", func(s *Spec) { s.TimeZone = "Europe/Berlin" }, ""},
		{"fuso UTC", func(s *Spec) { s.TimeZone = "UTC" }, ""},
		{"fuso inesistente", func(s *Spec) { s.TimeZone = "Europe/Atlantide" }, "fuso orario"},
		{"fuso Local", func(s *Spec) { s.TimeZone = "Local" }, "Local"},
		{"modulo vuoto", func(s *Spec) { s.Modules = []string{""} }, "modulo"},
		{"modulo con spazio", func(s *Spec) { s.Modules = []string{"monte ore"} }, "modulo"},
		{"modulo che inizia con cifra", func(s *Spec) { s.Modules = []string{"1x"} }, "modulo"},
		{"nessun modulo", func(s *Spec) { s.Modules = nil }, ""},
		{"piano vuoto", func(s *Spec) { s.Plan = "" }, ""},
		{"piano con a capo", func(s *Spec) { s.Plan = "base\nadmin" }, "piano"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s := validSpec()
			tc.mutate(&s)
			_, err := New(s)
			switch {
			case tc.wantErr == "" && err != nil:
				t.Fatalf("errore inatteso: %v", err)
			case tc.wantErr != "" && err == nil:
				t.Fatalf("atteso errore con %q, nessun errore", tc.wantErr)
			case tc.wantErr != "" && !strings.Contains(err.Error(), tc.wantErr):
				t.Fatalf("errore = %q, atteso che contenga %q", err, tc.wantErr)
			}
		})
	}
}

func TestTenantAccessors(t *testing.T) {
	s := validSpec()
	s.ID = strings.ToUpper(monopoliID)
	s.Modules = []string{ModuleMonteOre, ModuleInstrumentLoans, ModuleMonteOre}
	tn := mustTenant(t, s)

	if tn.ID() != monopoliID {
		t.Errorf("ID = %q, atteso minuscolo %q", tn.ID(), monopoliID)
	}
	if tn.Slug() != "monopoli" || tn.Status() != StatusActive || !tn.Active() || tn.Plan() != "pilota" {
		t.Errorf("campi inattesi: %v %v %v", tn.Slug(), tn.Status(), tn.Plan())
	}
	if got := tn.TimeZone().String(); got != DefaultTimeZone {
		t.Errorf("TimeZone = %q, atteso default %q", got, DefaultTimeZone)
	}
	if got := strings.Join(tn.Modules(), ","); got != "instrumentLoans,monteOre" {
		t.Errorf("Modules = %q, attesi ordinati e senza duplicati", got)
	}
	if !tn.HasModule(ModuleMonteOre) || !tn.HasModule(ModuleInstrumentLoans) || tn.HasModule("analytics") {
		t.Error("HasModule incoerente")
	}
	if tn.HasModule("monteore") {
		t.Error("HasModule deve distinguere maiuscole e minuscole")
	}
	if tn.IsZero() || !(Tenant{}).IsZero() {
		t.Error("IsZero incoerente")
	}
	if got := tn.String(); got != "tenant(monopoli "+monopoliID+")" {
		t.Errorf("String = %q", got)
	}
	if got := (Tenant{}).String(); got != "tenant(nessuno)" {
		t.Errorf("String zero = %q", got)
	}
}

// Il Tenant non deve condividere memoria né con la Spec di partenza né con chi
// legge i moduli: è la garanzia di immutabilità del contesto per richiesta.
func TestTenantIsImmutable(t *testing.T) {
	s := validSpec()
	s.Modules = []string{ModuleMonteOre, ModuleInstrumentLoans}
	tn := mustTenant(t, s)

	s.Modules[0] = "hacked"
	s.Modules = append(s.Modules, "extra")
	if tn.HasModule("hacked") || tn.HasModule("extra") || !tn.HasModule(ModuleMonteOre) {
		t.Fatal("modificare la Spec ha alterato il tenant")
	}

	got := tn.Modules()
	got[0] = "hacked"
	_ = append(got[:1], "extra")
	if strings.Join(tn.Modules(), ",") != "instrumentLoans,monteOre" {
		t.Fatalf("modificare Modules() ha alterato il tenant: %v", tn.Modules())
	}

	if m := mustTenant(t, Spec{ID: monopoliID, Slug: "x", Status: StatusActive}).Modules(); len(m) != 0 {
		t.Errorf("Modules senza moduli = %v", m)
	}
}

func TestTimeZoneAppliesToInstitutionalTime(t *testing.T) {
	rome := mustTenant(t, validSpec())
	s := validSpec()
	s.TimeZone = "America/New_York"
	ny := mustTenant(t, s)

	// Stesso istante, giorno istituzionale diverso: è il motivo per cui il
	// fuso sta nel tenant e non nel processo.
	at := time.Date(2026, 12, 10, 3, 30, 0, 0, time.UTC)
	if d := at.In(rome.TimeZone()).Day(); d != 10 {
		t.Errorf("giorno a Roma = %d, atteso 10", d)
	}
	if d := at.In(ny.TimeZone()).Day(); d != 9 {
		t.Errorf("giorno a New York = %d, atteso 9", d)
	}
	// Il secondo tenant con lo stesso fuso riusa la stessa Location.
	if rome.TimeZone() != mustTenant(t, validSpec()).TimeZone() {
		t.Error("Location non condivisa tra tenant con lo stesso fuso")
	}
}

func TestParseStatus(t *testing.T) {
	for _, s := range []Status{StatusPending, StatusProvisioning, StatusMigrating, StatusVerifying, StatusActive, StatusSuspended, StatusArchived} {
		got, err := ParseStatus(string(s))
		if err != nil || got != s {
			t.Errorf("ParseStatus(%q) = %q, %v", s, got, err)
		}
	}
	for _, v := range []string{"", "Active", " active", "deleted"} {
		if _, err := ParseStatus(v); err == nil {
			t.Errorf("ParseStatus(%q): atteso errore", v)
		}
	}
}

func TestLogValue(t *testing.T) {
	var buf bytes.Buffer
	slog.New(slog.NewTextHandler(&buf, nil)).Info("x", "tenant", mustTenant(t, validSpec()))
	out := buf.String()
	if !strings.Contains(out, "tenant.id="+monopoliID) || !strings.Contains(out, "tenant.slug=monopoli") {
		t.Errorf("log = %q", out)
	}
	if strings.Contains(out, "pilota") || strings.Contains(out, "monteOre") {
		t.Errorf("il log non deve includere piano e moduli: %q", out)
	}
}

func TestNewConcurrent(t *testing.T) {
	zones := []string{"Europe/Rome", "Europe/Paris", "UTC", "Asia/Tokyo"}
	var wg sync.WaitGroup
	for i := range 32 {
		wg.Go(func() {
			s := validSpec()
			s.TimeZone = zones[i%len(zones)]
			if _, err := New(s); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
}
