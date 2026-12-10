package tenancy

import (
	"errors"
	"strings"
	"testing"
)

func TestNormalizeHost(t *testing.T) {
	long63 := strings.Repeat("a", 63)
	tests := []struct {
		in   string
		want string // "" = atteso ErrInvalidHost
	}{
		// Forme accettate.
		{"monopoli.cadenza.it", "monopoli.cadenza.it"},
		{"MONOPOLI.Cadenza.IT", "monopoli.cadenza.it"},
		{"monopoli.cadenza.it:443", "monopoli.cadenza.it"},
		{"monopoli.cadenza.it:8080", "monopoli.cadenza.it"},
		{"monopoli.cadenza.it:", "monopoli.cadenza.it"},
		{"monopoli.cadenza.it.", "monopoli.cadenza.it"},
		{"monopoli.cadenza.it.:443", "monopoli.cadenza.it"},
		{"localhost", "localhost"},
		{"bari-piccinni.cadenza.it", "bari-piccinni.cadenza.it"},
		{"3d.cadenza.it", "3d.cadenza.it"},
		{long63 + ".cadenza.it", long63 + ".cadenza.it"},

		// Vuoti.
		{"", ""},
		{".", ""},
		{":443", ""},
		{" ", ""},

		// IP letterali.
		{"127.0.0.1", ""},
		{"127.0.0.1:3000", ""},
		{"10.0.0.1.", ""},
		{"[::1]", ""},
		{"[::1]:443", ""},
		{"::1", ""},
		{"fe80::1%25en0", ""},
		{"127.1", ""},
		{"0x7f.1", ""},
		{"2130706433", ""},

		// Caratteri e struttura non validi.
		{"mono poli.cadenza.it", ""},
		{"mono_poli.cadenza.it", ""},
		{"user@monopoli.cadenza.it", ""},
		{"monopoli.cadenza.it/x", ""},
		{"monopoli%2ecadenza.it", ""},
		{"monopoli.cadenza.it\x00", ""},
		{"monopoli.cadenza.it\r\n", ""},
		{"monópoli.cadenza.it", ""},
		{"Kadenza.it", ""}, // segno Kelvin: ToLower lo renderebbe "k"
		{"monopoli..cadenza.it", ""},
		{".monopoli.cadenza.it", ""},
		{"monopoli.cadenza.it..", ""},
		{"-monopoli.cadenza.it", ""},
		{"monopoli-.cadenza.it", ""},
		{strings.Repeat("a", 64) + ".cadenza.it", ""},
		{strings.Repeat(long63+".", 4) + "it", ""}, // 256 caratteri
		{"monopoli.cadenza.it:https", ""},
		{"monopoli.cadenza.it:123456", ""},
		{"monopoli.cadenza.it:-1", ""},
		{"monopoli.cadenza.it:443:443", ""},
	}
	for _, tc := range tests {
		t.Run(tc.in, func(t *testing.T) {
			got, err := NormalizeHost(tc.in)
			if tc.want == "" {
				if !errors.Is(err, ErrInvalidHost) {
					t.Fatalf("NormalizeHost(%q) = %q, %v; atteso ErrInvalidHost", tc.in, got, err)
				}
				return
			}
			if err != nil || got != tc.want {
				t.Fatalf("NormalizeHost(%q) = %q, %v; atteso %q", tc.in, got, err, tc.want)
			}
		})
	}
}

func TestNormalizeHostIdempotent(t *testing.T) {
	for _, in := range []string{"A.B.C:1", "x.cadenza.it.", "localhost:3000"} {
		once, err := NormalizeHost(in)
		if err != nil {
			t.Fatal(err)
		}
		twice, err := NormalizeHost(once)
		if err != nil || twice != once {
			t.Errorf("NormalizeHost non idempotente su %q: %q → %q, %v", in, once, twice, err)
		}
	}
}

func TestParseDomain(t *testing.T) {
	tests := []struct {
		base     string
		extra    []string
		wantBase string // "" = atteso errore
	}{
		{"cadenza.it", nil, "cadenza.it"},
		{"Cadenza.IT.", nil, "cadenza.it"},
		{"localhost", nil, "localhost"},
		{"staging.cadenza.it", []string{"status", "MAIL"}, "staging.cadenza.it"},
		{"", nil, ""},
		{"cadenza.it:443", nil, ""},
		{"127.0.0.1", nil, ""},
		{"[::1]", nil, ""},
		{"cadenza..it", nil, ""},
		{"cadenza.it", []string{"bad label"}, ""},
		{"cadenza.it", []string{""}, ""},
	}
	for _, tc := range tests {
		t.Run(tc.base, func(t *testing.T) {
			d, err := ParseDomain(tc.base, tc.extra...)
			if tc.wantBase == "" {
				if err == nil {
					t.Fatalf("ParseDomain(%q, %q): atteso errore, ottenuto %q", tc.base, tc.extra, d.Base())
				}
				return
			}
			if err != nil || d.Base() != tc.wantBase || d.IsZero() {
				t.Fatalf("ParseDomain(%q) = %q, %v; atteso %q", tc.base, d.Base(), err, tc.wantBase)
			}
		})
	}
	if !(Domain{}).IsZero() {
		t.Error("il Domain zero deve risultare IsZero")
	}
}

func TestSlugFromHost(t *testing.T) {
	d, err := ParseDomain("cadenza.it", "status")
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		host    string
		want    string
		wantErr error
	}{
		{"monopoli.cadenza.it", "monopoli", nil},
		{"Monopoli.Cadenza.It:443", "monopoli", nil},
		{"monopoli.cadenza.it.", "monopoli", nil},
		{"bari-piccinni.cadenza.it", "bari-piccinni", nil},

		// Apex e riservati: mai un tenant.
		{"cadenza.it", "", ErrUnknownHost},
		{"cadenza.it.", "", ErrUnknownHost},
		{"admin.cadenza.it", "", ErrUnknownHost},
		{"ADMIN.cadenza.it:443", "", ErrUnknownHost},
		{"www.cadenza.it", "", ErrUnknownHost},
		{"api.cadenza.it", "", ErrUnknownHost},
		{"status.cadenza.it", "", ErrUnknownHost}, // riservato in più
		{"xn--monopli-x9a.cadenza.it", "", ErrUnknownHost},

		// Fuori dal dominio base, anche per somiglianza di suffisso.
		{"monopoli.cadenza.com", "", ErrUnknownHost},
		{"monopolicadenza.it", "", ErrUnknownHost},
		{"evilcadenza.it", "", ErrUnknownHost},
		{"monopoli.cadenza.it.evil.com", "", ErrUnknownHost},
		{"localhost", "", ErrUnknownHost},

		// Sottodomini annidati: nessuna risoluzione per il primo livello.
		{"a.monopoli.cadenza.it", "", ErrUnknownHost},
		{"admin.monopoli.cadenza.it", "", ErrUnknownHost},

		// Malformati.
		{"", "", ErrInvalidHost},
		{"127.0.0.1", "", ErrInvalidHost},
		{"[::1]:443", "", ErrInvalidHost},
		{"mono_poli.cadenza.it", "", ErrInvalidHost},
	}
	for _, tc := range tests {
		t.Run(tc.host, func(t *testing.T) {
			got, err := d.SlugFromHost(tc.host)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("SlugFromHost(%q) = %q, %v; atteso %v", tc.host, got, err, tc.wantErr)
				}
				return
			}
			if err != nil || got != tc.want {
				t.Fatalf("SlugFromHost(%q) = %q, %v; atteso %q", tc.host, got, err, tc.want)
			}
		})
	}

	if _, err := (Domain{}).SlugFromHost("monopoli.cadenza.it"); err == nil {
		t.Error("un Domain zero non deve risolvere nulla")
	}
	if got := d.Host("monopoli"); got != "monopoli.cadenza.it" {
		t.Errorf("Host = %q", got)
	}
}

// Con dominio base "localhost" lo sviluppo locale usa monopoli.localhost.
func TestSlugFromHostLocalhost(t *testing.T) {
	d, err := ParseDomain("localhost")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := d.SlugFromHost("monopoli.localhost:5173"); err != nil || got != "monopoli" {
		t.Fatalf("SlugFromHost = %q, %v", got, err)
	}
	if _, err := d.SlugFromHost("localhost:5173"); !errors.Is(err, ErrUnknownHost) {
		t.Fatalf("apex localhost: %v", err)
	}
}

func TestDomainReserved(t *testing.T) {
	d, err := ParseDomain("cadenza.it", "Status")
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range []string{"admin", "www", "api", "status"} {
		if !d.Reserved(l) {
			t.Errorf("%q dovrebbe essere riservato", l)
		}
	}
	if d.Reserved("monopoli") {
		t.Error("monopoli non è riservato")
	}
}
