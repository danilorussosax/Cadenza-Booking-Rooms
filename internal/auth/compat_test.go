package auth

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Fixture generate da testdata/gen/gen.js con jsonwebtoken e bcryptjs della
// 1.x: l'esito atteso è quello calcolato da Node.

type tokenFixtures struct {
	Versions  map[string]string `json:"versions"`
	Secret    string            `json:"secret"`
	SignCases []struct {
		Name      string         `json:"name"`
		Pre2FA    bool           `json:"pre2fa"`
		User      map[string]any `json:"user"`
		ExpiresIn string         `json:"expiresIn"`
		Iat       int64          `json:"iat"`
		Token     string         `json:"token"`
	} `json:"signCases"`
	VerifyCases []struct {
		Name      string     `json:"name"`
		Token     string     `json:"token"`
		Now       int64      `json:"now"`
		GoDiffers string     `json:"goDiffers"`
		Node      nodeResult `json:"node"`
	} `json:"verifyCases"`
	GoSigned struct {
		Token string     `json:"token"`
		Node  nodeResult `json:"node"`
	} `json:"goSigned"`
}

type nodeResult struct {
	OK      bool           `json:"ok"`
	Error   string         `json:"error"`
	Payload map[string]any `json:"payload"`
}

type passwordFixtures struct {
	Cases []struct {
		Name   string `json:"name"`
		Hash   string `json:"hash"`
		Checks []struct {
			Password string `json:"password"`
			Match    bool   `json:"match"`
		} `json:"checks"`
	} `json:"cases"`
	InvalidHashes []struct {
		Hash     string `json:"hash"`
		Password string `json:"password"`
		Match    bool   `json:"match"`
	} `json:"invalidHashes"`
}

func loadJSON(t *testing.T, name string, v any) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("fixture %s: %v (rigenerala con testdata/gen/gen.js)", name, err)
	}
	if err := json.Unmarshal(b, v); err != nil {
		t.Fatalf("fixture %s: %v", name, err)
	}
}

func loadTokenFixtures(t *testing.T) tokenFixtures {
	t.Helper()
	var f tokenFixtures
	loadJSON(t, "tokens.json", &f)
	if len(f.SignCases) == 0 || len(f.VerifyCases) == 0 {
		t.Fatal("tokens.json senza casi")
	}
	return f
}

func fixedClock(sec int64) func() time.Time {
	return func() time.Time { return time.Unix(sec, 0).Add(250 * time.Millisecond) }
}

func num(t *testing.T, m map[string]any, key string) (int64, bool) {
	t.Helper()
	v, ok := m[key]
	if !ok {
		return 0, false
	}
	f, ok := v.(float64)
	if !ok {
		t.Fatalf("claim %s non numerico: %#v", key, v)
	}
	return int64(f), true
}

func str(m map[string]any, key string) string {
	s, _ := m[key].(string)
	return s
}

// TestVerifyMatchesJsonwebtoken: la 2.0 accetta e rifiuta gli stessi token
// di jwt.verify(token, secret, { algorithms: ['HS256'] }), con gli stessi
// claim, salvo le differenze volute marcate goDiffers.
func TestVerifyMatchesJsonwebtoken(t *testing.T) {
	f := loadTokenFixtures(t)
	for _, c := range f.VerifyCases {
		t.Run(c.Name, func(t *testing.T) {
			tok, err := NewTokens([]byte(f.Secret), 0, fixedClock(c.Now))
			if err != nil {
				t.Fatal(err)
			}
			claims, err := tok.Verify(c.Token)
			wantOK := c.Node.OK && c.GoDiffers == ""
			if gotOK := err == nil; gotOK != wantOK {
				t.Fatalf("Verify ok=%v (err=%v), atteso %v (Node: ok=%v %s; differenza voluta: %q)",
					gotOK, err, wantOK, c.Node.OK, c.Node.Error, c.GoDiffers)
			}
			if err != nil {
				if !errors.Is(err, ErrInvalidToken) {
					t.Fatalf("errore %v non avvolge ErrInvalidToken", err)
				}
				return
			}
			p := c.Node.Payload
			if id, _ := num(t, p, "id"); claims.UserID != id {
				t.Errorf("UserID=%d, Node id=%d", claims.UserID, id)
			}
			wantTV := int64(-1)
			if tv, ok := num(t, p, "tokenVersion"); ok {
				wantTV = tv
			}
			if claims.TokenVersion != wantTV {
				t.Errorf("TokenVersion=%d, atteso %d", claims.TokenVersion, wantTV)
			}
			if claims.Email != str(p, "email") || claims.Role != str(p, "role") || claims.TwoFA != str(p, "tfa") {
				t.Errorf("claim %+v, payload Node %v", claims, p)
			}
			iat, _ := num(t, p, "iat")
			exp, _ := num(t, p, "exp")
			if claims.IssuedAt.Unix() != iat || claims.ExpiresAt.Unix() != exp {
				t.Errorf("iat/exp = %d/%d, Node %d/%d", claims.IssuedAt.Unix(), claims.ExpiresAt.Unix(), iat, exp)
			}
		})
	}
}

// TestSignMatchesJsonwebtoken: a parità di istante e durata Sign e
// SignPre2FA producono lo stesso token di jsonwebtoken, byte per byte.
func TestSignMatchesJsonwebtoken(t *testing.T) {
	f := loadTokenFixtures(t)
	for _, c := range f.SignCases {
		t.Run(c.Name, func(t *testing.T) {
			ttl, err := ParseExpiresIn(c.ExpiresIn)
			if err != nil {
				t.Fatal(err)
			}
			tok, err := NewTokens([]byte(f.Secret), ttl, fixedClock(c.Iat))
			if err != nil {
				t.Fatal(err)
			}
			id, _ := num(t, c.User, "id")
			tv, _ := num(t, c.User, "tokenVersion")
			var got string
			if c.Pre2FA {
				got, err = tok.SignPre2FA(id, tv)
			} else {
				got, err = tok.Sign(User{ID: id, Email: str(c.User, "email"), Role: str(c.User, "role"), TokenVersion: tv})
			}
			if err != nil {
				t.Fatal(err)
			}
			if got != c.Token {
				t.Fatalf("token Go diverso da jsonwebtoken\n go:   %s\n node: %s", got, c.Token)
			}
		})
	}
	t.Run("token firmato dal Go accettato da Node", func(t *testing.T) {
		if !f.GoSigned.Node.OK {
			t.Fatalf("jsonwebtoken ha rifiutato il token Go: %s", f.GoSigned.Node.Error)
		}
		tok, _ := NewTokens([]byte(f.Secret), 2*time.Hour, fixedClock(1765000000))
		got, err := tok.Sign(User{ID: 7, Email: "go@test.local", Role: RoleAdmin, TokenVersion: 2})
		if err != nil {
			t.Fatal(err)
		}
		if got != f.GoSigned.Token {
			t.Fatalf("la firma Go è cambiata: aggiorna GO_SIGNED in gen.js e rigenera\n go: %s", got)
		}
	})
}

// TestPasswordsMatchBcryptjs: VerifyPassword dà lo stesso esito di
// bcrypt.compareSync di bcryptjs su hash $2a$/$2b$/$2y$, password Unicode e
// oltre i 72 byte; gli hash prodotti dal Go sono accettati da bcryptjs.
func TestPasswordsMatchBcryptjs(t *testing.T) {
	var f passwordFixtures
	loadJSON(t, "passwords.json", &f)
	if len(f.Cases) == 0 {
		t.Fatal("passwords.json senza casi")
	}
	for _, c := range f.Cases {
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			for _, ch := range c.Checks {
				if got := VerifyPassword(c.Hash, ch.Password); got != ch.Match {
					t.Errorf("VerifyPassword(%q)=%v, bcryptjs %v", ch.Password, got, ch.Match)
				}
			}
		})
	}
	for _, c := range f.InvalidHashes {
		if got := VerifyPassword(c.Hash, c.Password); got != c.Match {
			t.Errorf("hash %q: VerifyPassword=%v, bcryptjs %v", c.Hash, got, c.Match)
		}
	}
}
