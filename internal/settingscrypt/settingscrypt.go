// Package settingscrypt cifra e decifra i segreti brevi salvati nelle
// impostazioni dell'istituto (client secret OAuth, password SMTP, token dei
// bot) con lo stesso formato di backend/lib/crypto.js della 1.x, così i
// valori scritti da una versione si leggono dall'altra:
//
//	base64( iv[16] | authTag[16] | ciphertext )   AES-256-GCM
//
// La chiave a 256 bit è scrypt(segreto, "aulabook-settings-salt-v1", N=16384,
// r=8, p=1), come crypto.scryptSync di Node con i parametri predefiniti. Il
// segreto è SETTINGS_ENCRYPTION_KEY (obbligatorio in produzione) o, fuori
// produzione, JWT_SECRET (getSettingsEncryptionSecret di lib/secrets.js).
package settingscrypt

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"strings"

	"golang.org/x/crypto/scrypt"
)

const (
	salt    = "aulabook-settings-salt-v1"
	ivLen   = 16
	tagLen  = 16
	keyLen  = 32
	scryptN = 16384
	scryptR = 8
	scryptP = 1
)

// ErrMissingSecret: in produzione SETTINGS_ENCRYPTION_KEY è obbligatorio.
var ErrMissingSecret = errors.New("settingscrypt: SETTINGS_ENCRYPTION_KEY non impostato in produzione")

// ResolveSecret replica getSettingsEncryptionSecret: SETTINGS_ENCRYPTION_KEY
// se impostato; altrimenti errore in produzione, JWT_SECRET (già risolto con
// auth.ResolveSecret) fuori produzione.
func ResolveSecret(settingsKey string, jwtSecret []byte, production bool) ([]byte, error) {
	if settingsKey != "" {
		return []byte(settingsKey), nil
	}
	if production {
		return nil, ErrMissingSecret
	}
	return append([]byte(nil), jwtSecret...), nil
}

// Key è la chiave AES-256 derivata dal segreto. Il valore zero non è valido.
type Key struct {
	k   [keyLen]byte
	set bool
}

// DeriveKey deriva la chiave dal segreto (deriveKey della 1.x). Costa
// qualche decina di millisecondi: va fatto una volta all'avvio.
func DeriveKey(secret []byte) (Key, error) {
	if len(secret) == 0 {
		return Key{}, errors.New("settingscrypt: segreto vuoto")
	}
	b, err := scrypt.Key(secret, []byte(salt), scryptN, scryptR, scryptP, keyLen)
	if err != nil {
		return Key{}, err
	}
	var k Key
	copy(k.k[:], b)
	k.set = true
	return k, nil
}

// Valid dice se la chiave è stata derivata.
func (k Key) Valid() bool { return k.set }

func (k Key) gcm() (cipher.AEAD, error) {
	if !k.set {
		return nil, errors.New("settingscrypt: chiave non inizializzata")
	}
	block, err := aes.NewCipher(k.k[:])
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithNonceSize(block, ivLen)
}

// Encrypt cifra plain (encrypt della 1.x); la stringa vuota non si cifra
// ("" → "", come null nella 1.x).
func (k Key) Encrypt(plain string) (string, error) {
	if plain == "" {
		return "", nil
	}
	aead, err := k.gcm()
	if err != nil {
		return "", err
	}
	iv := make([]byte, ivLen)
	if _, err := rand.Read(iv); err != nil {
		return "", err
	}
	sealed := aead.Seal(nil, iv, []byte(plain), nil) // ciphertext | tag
	ct, tag := sealed[:len(sealed)-tagLen], sealed[len(sealed)-tagLen:]
	out := make([]byte, 0, ivLen+tagLen+len(ct))
	out = append(append(append(out, iv...), tag...), ct...)
	return base64.StdEncoding.EncodeToString(out), nil
}

// Decrypt decifra un valore di Encrypt (decrypt della 1.x): ok=false se il
// valore è vuoto, malformato o cifrato con un'altra chiave.
func (k Key) Decrypt(b64 string) (string, bool) {
	if b64 == "" {
		return "", false
	}
	data, err := decodeBase64(b64)
	if err != nil || len(data) < ivLen+tagLen {
		return "", false
	}
	aead, err := k.gcm()
	if err != nil {
		return "", false
	}
	iv, tag, ct := data[:ivLen], data[ivLen:ivLen+tagLen], data[ivLen+tagLen:]
	plain, err := aead.Open(nil, iv, append(append([]byte(nil), ct...), tag...), nil)
	if err != nil {
		return "", false
	}
	return string(plain), true
}

// decodeBase64 accetta base64 standard o URL-safe, con o senza padding, come
// Buffer.from(s, 'base64').
func decodeBase64(s string) ([]byte, error) {
	s = strings.TrimSpace(s)
	s = strings.NewReplacer("-", "+", "_", "/").Replace(s)
	s = strings.TrimRight(s, "=")
	return base64.RawStdEncoding.DecodeString(s)
}
