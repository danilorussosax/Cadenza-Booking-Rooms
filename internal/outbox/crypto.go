package outbox

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"strings"

	"golang.org/x/crypto/scrypt"
)

// settingsSalt è SCRYPT_SALT di backend/lib/crypto.js: va mantenuto identico
// perché la 2.0 legga le password cifrate dalla 1.x.
const settingsSalt = "aulabook-settings-salt-v1"

// Formato di lib/crypto.js: base64 di [iv(16) | authTag(16) | ciphertext],
// AES-256-GCM con nonce di 16 byte.
const (
	ivLen  = 16
	tagLen = 16
)

// DeriveKey deriva la chiave AES-256 dal segreto (SETTINGS_ENCRYPTION_KEY o il
// ripiego di sviluppo) come deriveKey della 1.x: scrypt con i parametri
// predefiniti di Node (N=16384, r=8, p=1), 32 byte.
func DeriveKey(secret string) ([]byte, error) {
	return scrypt.Key([]byte(secret), []byte(settingsSalt), 16384, 8, 1, 32)
}

func newGCM(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithNonceSize(block, ivLen)
}

// Decrypt decifra un blob prodotto da encrypt della 1.x (o da Encrypt).
// Come decrypt della 1.x, un blob vuoto, malformato o cifrato con un'altra
// chiave dà ok=false, senza dettagli.
func Decrypt(b64 string, key []byte) (plain string, ok bool) {
	b64 = strings.TrimSpace(b64)
	if b64 == "" {
		return "", false
	}
	data, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		// Buffer.from(…, 'base64') accetta anche il base64 senza padding.
		if data, err = base64.RawStdEncoding.DecodeString(strings.TrimRight(b64, "=")); err != nil {
			return "", false
		}
	}
	if len(data) < ivLen+tagLen {
		return "", false
	}
	aead, err := newGCM(key)
	if err != nil {
		return "", false
	}
	iv, tag, ct := data[:ivLen], data[ivLen:ivLen+tagLen], data[ivLen+tagLen:]
	// Go vuole ciphertext||tag; la 1.x salva il tag prima.
	sealed := make([]byte, 0, len(ct)+len(tag))
	sealed = append(append(sealed, ct...), tag...)
	out, err := aead.Open(nil, iv, sealed, nil)
	if err != nil {
		return "", false
	}
	return string(out), true
}

// Encrypt cifra plain nel formato della 1.x. Il worker non ne ha bisogno: è
// esposta per i test e per gli strumenti che scrivono mail_settings.
func Encrypt(plain string, key []byte) (string, error) {
	if plain == "" {
		return "", errors.New("outbox: niente da cifrare")
	}
	aead, err := newGCM(key)
	if err != nil {
		return "", err
	}
	iv := make([]byte, ivLen)
	if _, err := rand.Read(iv); err != nil {
		return "", err
	}
	sealed := aead.Seal(nil, iv, []byte(plain), nil)
	ct, tag := sealed[:len(sealed)-tagLen], sealed[len(sealed)-tagLen:]
	out := make([]byte, 0, ivLen+tagLen+len(ct))
	out = append(append(append(out, iv...), tag...), ct...)
	return base64.StdEncoding.EncodeToString(out), nil
}
