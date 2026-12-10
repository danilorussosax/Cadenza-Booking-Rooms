package mailadminapi

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"

	"golang.org/x/crypto/scrypt"
)

// Cifratura delle impostazioni come backend/lib/crypto.js: AES-256-GCM con
// IV di 16 byte, chiave da scrypt(segreto, sale fisso, 32) con i parametri
// predefiniti di crypto.scryptSync (N=16384, r=8, p=1), blob base64 di
// iv(16) | authTag(16) | ciphertext.

const (
	scryptSalt = "aulabook-settings-salt-v1"
	ivSize     = 16
	tagSize    = 16
)

// DeriveKey è deriveKey della 1.x.
func DeriveKey(secret []byte) ([]byte, error) {
	return scrypt.Key(secret, []byte(scryptSalt), 16384, 8, 1, 32)
}

func newGCM(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithNonceSize(block, ivSize)
}

// Encrypt è encrypt della 1.x; plain vuoto → "" (null nella 1.x).
func Encrypt(plain string, key []byte) (string, error) {
	if plain == "" {
		return "", nil
	}
	gcm, err := newGCM(key)
	if err != nil {
		return "", err
	}
	iv := make([]byte, ivSize)
	if _, err := rand.Read(iv); err != nil {
		return "", err
	}
	sealed := gcm.Seal(nil, iv, []byte(plain), nil) // ciphertext | tag
	ct, tag := sealed[:len(sealed)-tagSize], sealed[len(sealed)-tagSize:]
	out := make([]byte, 0, ivSize+tagSize+len(ct))
	out = append(append(append(out, iv...), tag...), ct...)
	return base64.StdEncoding.EncodeToString(out), nil
}

// Decrypt è decrypt della 1.x: ok=false se il blob è vuoto, malformato o se
// chiave e tag non corrispondono.
func Decrypt(b64 string, key []byte) (string, bool) {
	if b64 == "" {
		return "", false
	}
	data, err := base64.StdEncoding.DecodeString(b64)
	if err != nil || len(data) < ivSize+tagSize {
		return "", false
	}
	gcm, err := newGCM(key)
	if err != nil {
		return "", false
	}
	iv, tag, ct := data[:ivSize], data[ivSize:ivSize+tagSize], data[ivSize+tagSize:]
	plain, err := gcm.Open(nil, iv, append(append([]byte{}, ct...), tag...), nil)
	if err != nil {
		return "", false
	}
	return string(plain), true
}
