package auth

import (
	"errors"
	"strings"
	"testing"
)

func TestHashPassword(t *testing.T) {
	tests := []struct {
		name     string
		password string
		cost     int
		err      error // nil = successo; errAny = qualunque errore
	}{
		{"costo minimo", "Test1234!", MinBcryptCost, nil},
		{"unicode", "Pässwörd€1 🎹", MinBcryptCost, nil},
		{"72 byte", strings.Repeat("a", 72), MinBcryptCost, nil},
		{"73 byte", strings.Repeat("a", 73), MinBcryptCost, ErrPasswordTooLong},
		{"costo sotto il minimo", "x", MinBcryptCost - 1, errAny},
		{"costo sopra il massimo", "x", MaxBcryptCost + 1, errAny},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h, err := HashPassword(tc.password, tc.cost)
			switch {
			case tc.err == nil && err != nil:
				t.Fatalf("errore inatteso: %v", err)
			case tc.err == errAny && err == nil, tc.err != nil && tc.err != errAny && !errors.Is(err, tc.err):
				t.Fatalf("errore %v, atteso %v", err, tc.err)
			case tc.err != nil:
				return
			}
			if !strings.HasPrefix(h, "$2a$04$") || len(h) != 60 {
				t.Fatalf("hash %q", h)
			}
			if !VerifyPassword(h, tc.password) {
				t.Fatal("l'hash appena prodotto non verifica la sua password")
			}
			if len(tc.password) < 72 && VerifyPassword(h, tc.password+"x") {
				t.Fatal("l'hash verifica una password diversa")
			}
		})
	}
}

var errAny = errors.New("qualunque errore")

func TestVerifyPasswordEmptyHash(t *testing.T) {
	// Utente solo OAuth o importato senza password: mai valido, nemmeno con
	// password vuota.
	if VerifyPassword("", "") || VerifyPassword("", "x") {
		t.Fatal("hash vuoto accettato")
	}
}
