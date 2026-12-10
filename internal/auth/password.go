package auth

import (
	"errors"
	"fmt"

	"golang.org/x/crypto/bcrypt"
)

// Costi bcrypt: stessi limiti e default di BCRYPT_COST nella 1.x
// (backend/lib/config.js: 4–15, default 12).
const (
	MinBcryptCost     = 4
	MaxBcryptCost     = 15
	DefaultBcryptCost = 12
)

// ErrPasswordTooLong: bcrypt usa solo i primi 72 byte. bcryptjs (1.x) tronca
// in silenzio; qui la password più lunga è rifiutata in fase di hash, così
// la validazione può dirlo all'utente. La verifica di hash esistenti resta
// compatibile (vedi VerifyPassword).
var ErrPasswordTooLong = bcrypt.ErrPasswordTooLong

// HashPassword calcola l'hash bcrypt di plain con il costo dato (prefisso
// $2a$, accettato da bcryptjs). Il costo fuori da [MinBcryptCost,
// MaxBcryptCost] è un errore, non un ripiego silenzioso.
func HashPassword(plain string, cost int) (string, error) {
	if cost < MinBcryptCost || cost > MaxBcryptCost {
		return "", fmt.Errorf("auth: costo bcrypt %d fuori da [%d, %d]", cost, MinBcryptCost, MaxBcryptCost)
	}
	h, err := bcrypt.GenerateFromPassword([]byte(plain), cost)
	if err != nil {
		if errors.Is(err, bcrypt.ErrPasswordTooLong) {
			return "", ErrPasswordTooLong
		}
		return "", fmt.Errorf("auth: hash della password: %w", err)
	}
	return string(h), nil
}

// VerifyPassword dice se plain corrisponde a hash, come
// User.verifyPassword della 1.x: hash vuoto (utente solo OAuth o importato
// senza password) o malformato → false. Accetta gli hash di bcryptjs
// ($2a$, $2b$, $2y$); il confronto finale è a tempo costante. Come bcryptjs,
// della password contano solo i primi 72 byte UTF-8.
func VerifyPassword(hash, plain string) bool {
	if hash == "" {
		return false
	}
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(plain)) == nil
}
