package platform

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestValidateSlug(t *testing.T) {
	validi := []string{"monopoli", "con-monopoli", "abc", "a1b", "a" + strings.Repeat("b", 38) + "c"}
	for _, s := range validi {
		if err := ValidateSlug(s); err != nil {
			t.Errorf("ValidateSlug(%q) = %v", s, err)
		}
	}
	invalidi := []string{
		"", "ab", "Monopoli", "1monopoli", "-monopoli", "monopoli-", "mono_poli",
		"mono poli", "monopolì", "a" + strings.Repeat("b", 39) + "c", "mono.poli",
		"x\"; DROP", "admin\n",
	}
	for _, s := range invalidi {
		if err := ValidateSlug(s); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("ValidateSlug(%q) = %v, atteso ErrInvalidInput", s, err)
		}
	}
}

func TestNormalizeHost(t *testing.T) {
	ok := map[string]string{
		"monopoli.cadenza.it":        "monopoli.cadenza.it",
		"Monopoli.Cadenza.IT":        "monopoli.cadenza.it",
		"monopoli.cadenza.it:443":    "monopoli.cadenza.it",
		"monopoli.cadenza.it.":       "monopoli.cadenza.it",
		" aule.prenotazioneaule.it ": "aule.prenotazioneaule.it",
		"xn--80ak6aa92e.com":         "xn--80ak6aa92e.com",
		"a-b.c-d.example":            "a-b.c-d.example",
		"monopoli.cadenza.it.:8080":  "monopoli.cadenza.it",
	}
	for in, want := range ok {
		got, err := NormalizeHost(in)
		if err != nil || got != want {
			t.Errorf("NormalizeHost(%q) = %q, %v; atteso %q", in, got, err, want)
		}
	}
	ko := []string{
		"", "localhost", "monopoli", "127.0.0.1", "127.0.0.1:3000", "[::1]:443", "::1",
		"-a.cadenza.it", "a-.cadenza.it", "a..cadenza.it", "a.cadenza.it:", "a.cadenza.it:abc",
		"a_b.cadenza.it", "monopoli.cadenza.it/../admin", "monopoli.cadenza.it\x00.evil",
		"città.it", strings.Repeat("a", 64) + ".it", strings.Repeat("abcdefghi.", 26) + "it",
	}
	for _, in := range ko {
		if got, err := NormalizeHost(in); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("NormalizeHost(%q) = %q, %v; atteso ErrInvalidInput", in, got, err)
		}
	}
}

func TestNormalizeModules(t *testing.T) {
	got, err := NormalizeModules([]string{"monte_ore", "prestiti", "monte_ore"})
	if err != nil || !slices.Equal(got, []string{"monte_ore", "prestiti"}) {
		t.Fatalf("NormalizeModules = %v, %v", got, err)
	}
	if got, err := NormalizeModules(nil); err != nil || got == nil || len(got) != 0 {
		t.Fatalf("NormalizeModules(nil) = %#v, %v", got, err)
	}
	for _, bad := range []string{"", "Monte", "1x", "a,b", "a b", "x"} {
		if _, err := NormalizeModules([]string{bad}); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("modulo %q accettato", bad)
		}
	}
}

func TestValidateTimezone(t *testing.T) {
	for _, tz := range []string{"Europe/Rome", "UTC", "America/Argentina/Buenos_Aires", "Etc/GMT+1"} {
		if err := ValidateTimezone(tz); err != nil {
			t.Errorf("ValidateTimezone(%q) = %v", tz, err)
		}
	}
	for _, tz := range []string{"", "Local", "Europe/Atlantide", "../etc/passwd", "/etc/localtime", "Europe/Rome\x00"} {
		if err := ValidateTimezone(tz); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("ValidateTimezone(%q) accettato", tz)
		}
	}
}

func TestNewInstituteNormalize(t *testing.T) {
	n, err := NewInstitute{Slug: "monopoli", CanonicalHost: "Monopoli.Cadenza.it"}.normalize()
	if err != nil {
		t.Fatal(err)
	}
	if n.CanonicalHost != "monopoli.cadenza.it" || n.Timezone != DefaultTimezone ||
		n.Plan != DefaultPlan || n.Shard != DefaultShard || n.Modules == nil {
		t.Fatalf("default non applicati: %+v", n)
	}
	for _, bad := range []NewInstitute{
		{Slug: "Mono", CanonicalHost: "a.it"},
		{Slug: "mono", CanonicalHost: "localhost"},
		{Slug: "mono", CanonicalHost: "a.it", Timezone: "Mars/Olympus"},
		{Slug: "mono", CanonicalHost: "a.it", Plan: "Piano Gold"},
		{Slug: "mono", CanonicalHost: "a.it", Shard: "pg 1"},
		{Slug: "mono", CanonicalHost: "a.it", Modules: []string{"DROP"}},
	} {
		if _, err := bad.normalize(); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("normalize(%+v) = %v, atteso ErrInvalidInput", bad, err)
		}
	}
}

func TestInstituteHasModule(t *testing.T) {
	i := Institute{Modules: []string{"monte_ore"}}
	if !i.HasModule("monte_ore") || i.HasModule("prestiti") {
		t.Fatal("HasModule errato")
	}
}
