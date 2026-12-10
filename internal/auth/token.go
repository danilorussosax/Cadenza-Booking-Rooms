package auth

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// Algoritmo dei JWT della 1.x: jsonwebtoken firma HS256 (default) e verifica
// con algorithms: ['HS256']. Ogni altro algoritmo, "none" compreso, è rifiutato.
const algorithm = "HS256"

// Pre2FATTL è la durata del token temporaneo emesso dopo la password quando
// l'utente ha la 2FA attiva (PRE2FA_TTL = '5m' in services/twoFa.js).
const Pre2FATTL = 5 * time.Minute

// claimPre2FA è il valore del claim "tfa" nei token temporanei pre-2FA.
const claimPre2FA = "pre"

var (
	// ErrInvalidToken copre ogni token rifiutato: firma errata, algoritmo non
	// ammesso, scaduto, non ancora valido, malformato. La 1.x risponde allo
	// stesso modo in tutti questi casi; l'errore avvolto dice il motivo.
	ErrInvalidToken = errors.New("auth: token non valido o scaduto")
	// ErrNotPre2FA: il token è valido ma non è un token temporaneo pre-2FA
	// (TWO_FA_BAD_TEMP_TOKEN nella 1.x).
	ErrNotPre2FA = errors.New("auth: token pre2FA non valido")
)

// Claims è il contenuto verificato di un JWT della 1.x.
type Claims struct {
	// UserID è il claim "id"; 0 se assente o non intero positivo.
	UserID int64
	// Email e Role sono i claim omonimi; vuoti nei token pre-2FA.
	Email string
	Role  string
	// TokenVersion è il claim "tokenVersion"; -1 se assente o non intero,
	// come nella 1.x (il token non corrisponde a nessun utente → revocato).
	TokenVersion int64
	// TwoFA è il claim "tfa": "pre" per i token temporanei pre-2FA, vuoto per
	// i token di sessione.
	TwoFA     string
	IssuedAt  time.Time
	ExpiresAt time.Time
}

// IsPre2FA dice se il token è un token temporaneo pre-2FA.
func (c Claims) IsPre2FA() bool { return c.TwoFA != "" }

// Tokens firma e verifica i JWT con il segreto condiviso con la 1.x.
// È sicuro per l'uso concorrente.
type Tokens struct {
	secret []byte
	ttl    time.Duration
	now    func() time.Time
	parser *jwt.Parser
}

// NewTokens prepara firma e verifica. ttl è la durata dei token di sessione
// (0 → DefaultTTL); now è l'orologio (nil → time.Now).
func NewTokens(secret []byte, ttl time.Duration, now func() time.Time) (*Tokens, error) {
	if len(secret) == 0 {
		return nil, errors.New("auth: segreto JWT vuoto")
	}
	if ttl < 0 {
		return nil, errors.New("auth: durata dei token negativa")
	}
	if ttl == 0 {
		ttl = DefaultTTL
	}
	if now == nil {
		now = time.Now
	}
	t := &Tokens{secret: bytes.Clone(secret), ttl: ttl, now: now}
	t.parser = jwt.NewParser(
		jwt.WithValidMethods([]string{algorithm}),
		// La 1.x accetterebbe un token senza exp; non ne emette mai, quindi
		// richiederlo non tocca nessun token legittimo e chiude un buco.
		jwt.WithExpirationRequired(),
		// jsonwebtoken confronta con Math.floor(Date.now()/1000): troncare
		// ai secondi rende identici i confini di exp e nbf.
		jwt.WithTimeFunc(func() time.Time { return time.Unix(t.now().Unix(), 0) }),
	)
	return t, nil
}

// TTL restituisce la durata dei token di sessione.
func (t *Tokens) TTL() time.Duration { return t.ttl }

// Sign firma un token di sessione per u con la stessa forma di signToken della
// 1.x: header {"alg":"HS256","typ":"JWT"}, payload
// {"id","email","role","tokenVersion","iat","exp"} in quest'ordine, iat in
// secondi interi, exp = iat + ttl arrotondato per difetto al secondo. A
// parità di istante e durata il token è identico byte per byte a quello di
// jsonwebtoken.
func (t *Tokens) Sign(u User) (string, error) {
	iat := t.now().Unix()
	return t.sign(sessionPayload{
		ID:           u.ID,
		Email:        u.Email,
		Role:         u.Role,
		TokenVersion: u.TokenVersion,
		IssuedAt:     iat,
		ExpiresAt:    iat + int64(t.ttl/time.Second),
	})
}

// SignPre2FA firma il token temporaneo emesso dopo la password quando la 2FA
// è attiva, come signPre2faToken della 1.x: {"id","tokenVersion","tfa":"pre",
// "iat","exp"} con durata Pre2FATTL.
func (t *Tokens) SignPre2FA(userID, tokenVersion int64) (string, error) {
	iat := t.now().Unix()
	return t.sign(pre2FAPayload{
		ID:           userID,
		TokenVersion: tokenVersion,
		TwoFA:        claimPre2FA,
		IssuedAt:     iat,
		ExpiresAt:    iat + int64(Pre2FATTL/time.Second),
	})
}

// headerSegment è l'header di jsonwebtoken, {"alg":"HS256","typ":"JWT"}.
var headerSegment = base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))

// sign serializza il payload come JSON.stringify (niente escape HTML di <, >,
// &, che encoding/json applicherebbe anche passando da golang-jwt) e firma
// HMAC-SHA256: il token è identico a quello di jsonwebtoken.
func (t *Tokens) sign(payload any) (string, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(payload); err != nil {
		return "", fmt.Errorf("auth: firma del token: %w", err)
	}
	body := bytes.TrimSuffix(buf.Bytes(), []byte("\n"))
	input := headerSegment + "." + base64.RawURLEncoding.EncodeToString(body)
	mac := hmac.New(sha256.New, t.secret)
	mac.Write([]byte(input))
	return input + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil)), nil
}

// Verify verifica firma (solo HS256), scadenza e nbf come jwt.verify della
// 1.x e restituisce i claim. Non distingue i token di sessione da quelli
// pre-2FA: lo fa Authenticate (vedi Claims.IsPre2FA). Ogni rifiuto avvolge
// ErrInvalidToken.
func (t *Tokens) Verify(token string) (Claims, error) {
	var w wireClaims
	if _, err := t.parser.ParseWithClaims(token, &w, func(tok *jwt.Token) (any, error) {
		if tok.Method.Alg() != algorithm {
			return nil, fmt.Errorf("algoritmo %q non ammesso", tok.Method.Alg())
		}
		return t.secret, nil
	}); err != nil {
		return Claims{}, fmt.Errorf("%w: %w", ErrInvalidToken, err)
	}
	return w.claims(), nil
}

// VerifyPre2FA verifica un token temporaneo pre-2FA (verifyPre2faToken della
// 1.x): ErrInvalidToken se il JWT non è valido, ErrNotPre2FA se è valido ma
// non porta tfa="pre".
func (t *Tokens) VerifyPre2FA(token string) (Claims, error) {
	c, err := t.Verify(token)
	if err != nil {
		return Claims{}, err
	}
	if c.TwoFA != claimPre2FA {
		return Claims{}, ErrNotPre2FA
	}
	return c, nil
}

// --- payload di firma: campi nell'ordine di jsonwebtoken -------------------

// sessionPayload ricalca l'oggetto di signToken: le chiavi del payload nello
// stesso ordine, poi iat ed exp aggiunti da jsonwebtoken.
type sessionPayload struct {
	ID           int64  `json:"id"`
	Email        string `json:"email"`
	Role         string `json:"role"`
	TokenVersion int64  `json:"tokenVersion"`
	IssuedAt     int64  `json:"iat"`
	ExpiresAt    int64  `json:"exp"`
}

type pre2FAPayload struct {
	ID           int64  `json:"id"`
	TokenVersion int64  `json:"tokenVersion"`
	TwoFA        string `json:"tfa"`
	IssuedAt     int64  `json:"iat"`
	ExpiresAt    int64  `json:"exp"`
}

// --- payload in verifica -----------------------------------------------------

// wireClaims legge il payload in modo tollerante sui campi che la 1.x non
// valida (id, tokenVersion, email, role, tfa) e rigoroso sulle date, che
// jsonwebtoken rifiuta se non numeriche ("invalid exp value").
type wireClaims struct {
	ID           json.RawMessage  `json:"id"`
	Email        json.RawMessage  `json:"email"`
	Role         json.RawMessage  `json:"role"`
	TokenVersion json.RawMessage  `json:"tokenVersion"`
	TwoFA        json.RawMessage  `json:"tfa"`
	IssuedAt     *jwt.NumericDate `json:"iat"`
	ExpiresAt    *jwt.NumericDate `json:"exp"`
	NotBefore    *jwt.NumericDate `json:"nbf"`
}

func (w *wireClaims) GetExpirationTime() (*jwt.NumericDate, error) { return w.ExpiresAt, nil }
func (w *wireClaims) GetIssuedAt() (*jwt.NumericDate, error)       { return w.IssuedAt, nil }
func (w *wireClaims) GetNotBefore() (*jwt.NumericDate, error)      { return w.NotBefore, nil }
func (w *wireClaims) GetIssuer() (string, error)                   { return "", nil }
func (w *wireClaims) GetSubject() (string, error)                  { return "", nil }
func (w *wireClaims) GetAudience() (jwt.ClaimStrings, error)       { return nil, nil }

func (w *wireClaims) claims() Claims {
	c := Claims{
		Email:        rawString(w.Email),
		Role:         rawString(w.Role),
		TwoFA:        rawString(w.TwoFA),
		TokenVersion: -1,
	}
	if id, ok := rawInt(w.ID); ok && id > 0 {
		c.UserID = id
	}
	if tv, ok := rawInt(w.TokenVersion); ok {
		c.TokenVersion = tv
	}
	if w.IssuedAt != nil {
		c.IssuedAt = w.IssuedAt.Time
	}
	if w.ExpiresAt != nil {
		c.ExpiresAt = w.ExpiresAt.Time
	}
	return c
}

// rawString restituisce la stringa JSON, o "" se il valore non è una stringa.
func rawString(raw json.RawMessage) string {
	var s string
	if len(raw) == 0 || json.Unmarshal(raw, &s) != nil {
		return ""
	}
	return s
}

// rawInt accetta solo numeri JSON con valore intero (1 e 1.0; non "1", 1.5 né
// null), entro l'intervallo esatto dei numeri JavaScript.
func rawInt(raw json.RawMessage) (int64, bool) {
	var f float64
	if len(raw) == 0 || (raw[0] != '-' && (raw[0] < '0' || raw[0] > '9')) || json.Unmarshal(raw, &f) != nil {
		return 0, false
	}
	const maxSafe = 1<<53 - 1
	if f != math.Trunc(f) || math.Abs(f) > maxSafe {
		return 0, false
	}
	return int64(f), true
}
