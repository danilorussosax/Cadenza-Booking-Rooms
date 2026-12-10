package auth

import (
	"errors"
	"testing"
	"time"
)

func TestParseExpiresIn(t *testing.T) {
	tests := []struct {
		in   string
		want time.Duration
		err  bool
	}{
		{"", DefaultTTL, false},
		{"  ", DefaultTTL, false},
		{"2h", 2 * time.Hour, false},
		{"30m", 30 * time.Minute, false},
		{"1d", 24 * time.Hour, false},
		{"1.5h", 90 * time.Minute, false},
		{"2 hours", 2 * time.Hour, false},
		{"2H", 2 * time.Hour, false},
		{"45 mins", 45 * time.Minute, false},
		{"90s", 90 * time.Second, false},
		{"1w", 7 * 24 * time.Hour, false},
		{"1y", time.Duration(365.25 * 24 * float64(time.Hour)), false},
		{"1500ms", 1500 * time.Millisecond, false},
		// Come `ms`: senza unità sono millisecondi.
		{"7200", 7200 * time.Millisecond, false},
		{"0", 0, true},
		{"0h", 0, true},
		{"-1h", 0, true},
		{"2 ore", 0, true},
		{"h", 0, true},
		{".5h", 0, true},
		{"1e3", 0, true},
	}
	for _, tc := range tests {
		t.Run(tc.in, func(t *testing.T) {
			got, err := ParseExpiresIn(tc.in)
			if (err != nil) != tc.err || got != tc.want {
				t.Fatalf("ParseExpiresIn(%q) = %v, %v; atteso %v (errore=%v)", tc.in, got, err, tc.want, tc.err)
			}
		})
	}
}

func TestResolveSecret(t *testing.T) {
	tests := []struct {
		name       string
		value      string
		production bool
		want       string
		err        bool
	}{
		{"prod impostato", "s3greto-forte", true, "s3greto-forte", false},
		{"prod mancante", "", true, "", true},
		{"prod default insicuro", InsecureDefaultSecret, true, "", true},
		{"dev mancante → ripiego", "", false, InsecureDefaultSecret, false},
		{"dev impostato", "abc", false, "abc", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ResolveSecret(tc.value, tc.production)
			if tc.err {
				if !errors.Is(err, ErrInsecureSecret) {
					t.Fatalf("atteso ErrInsecureSecret, got %v", err)
				}
				return
			}
			if err != nil || string(got) != tc.want {
				t.Fatalf("got %q, %v", got, err)
			}
		})
	}
}
