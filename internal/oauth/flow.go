package oauth

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"time"

	"golang.org/x/oauth2"
)

// FlowTTL è la durata massima fra l'avvio del login e il ritorno dal
// provider.
const FlowTTL = 10 * time.Minute

// ErrBadFlow copre ogni cookie di flusso non valido: assente, alterato,
// scaduto, di un altro provider o di un altro istituto.
var ErrBadFlow = errors.New("oauth: flusso di accesso non valido o scaduto")

// Flow è lo stato di un login OAuth in corso, conservato nel browser in un
// cookie cifrato (nessuna sessione lato server, come la 1.x senza
// express-session):
//
//   - State lega il ritorno dal provider al browser che ha avviato il
//     login (contro il login CSRF; la 1.x non lo usa);
//   - Nonce lega l'id_token a questo login (contro il replay);
//   - Verifier è il code_verifier PKCE;
//   - Host e RedirectURI legano il flusso all'istituto e all'URI usato
//     nell'autorizzazione, che lo scambio del codice deve ripetere identico.
type Flow struct {
	Provider    string    `json:"p"`
	State       string    `json:"s"`
	Nonce       string    `json:"n"`
	Verifier    string    `json:"v"`
	Host        string    `json:"h"`
	RedirectURI string    `json:"r"`
	Expires     time.Time `json:"e"`
}

// NewFlow prepara un flusso con state, nonce e verifier casuali.
func NewFlow(provider, host, redirectURI string, now time.Time) (Flow, error) {
	state, err := randomString(32)
	if err != nil {
		return Flow{}, err
	}
	nonce, err := randomString(32)
	if err != nil {
		return Flow{}, err
	}
	return Flow{
		Provider:    provider,
		State:       state,
		Nonce:       nonce,
		Verifier:    oauth2.GenerateVerifier(),
		Host:        host,
		RedirectURI: redirectURI,
		Expires:     now.Add(FlowTTL),
	}, nil
}

func randomString(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// Sealer cifra e autentica i Flow (AES-256-GCM) per il cookie.
type Sealer struct {
	aead cipher.AEAD
}

// NewSealer deriva la chiave del cookie da secret (di norma lo stesso
// segreto dei JWT: la chiave derivata è distinta e non firma token).
func NewSealer(secret []byte) (*Sealer, error) {
	if len(secret) == 0 {
		return nil, errors.New("oauth: segreto del cookie di flusso vuoto")
	}
	k := sha256.Sum256(append([]byte("cadenza-oauth-flow\x00"), secret...))
	block, err := aes.NewCipher(k[:])
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &Sealer{aead: aead}, nil
}

// Seal cifra il flusso in un valore adatto a un cookie.
func (s *Sealer) Seal(f Flow) (string, error) {
	plain, err := json.Marshal(f)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, s.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(s.aead.Seal(nonce, nonce, plain, nil)), nil
}

// Open decifra e controlla il flusso: provider e host devono coincidere e
// non deve essere scaduto.
func (s *Sealer) Open(value, provider, host string, now time.Time) (Flow, error) {
	data, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil || len(data) < s.aead.NonceSize() {
		return Flow{}, ErrBadFlow
	}
	n := s.aead.NonceSize()
	plain, err := s.aead.Open(nil, data[:n], data[n:], nil)
	if err != nil {
		return Flow{}, ErrBadFlow
	}
	var f Flow
	if err := json.Unmarshal(plain, &f); err != nil {
		return Flow{}, ErrBadFlow
	}
	if f.Provider != provider || f.Host != host || !now.Before(f.Expires) || f.State == "" {
		return Flow{}, ErrBadFlow
	}
	return f, nil
}
