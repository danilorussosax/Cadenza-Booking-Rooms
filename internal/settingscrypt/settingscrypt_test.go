package settingscrypt

import (
	"encoding/json"
	"errors"
	"os"
	"testing"
)

// TestDecryptComeLa1x decifra valori cifrati da lib/crypto.js della 1.x
// (testdata/node_crypto_golden.json, generato da
// internal/api/authapi/testdata/gen/flows.js).
func TestDecryptComeLa1x(t *testing.T) {
	data, err := os.ReadFile("testdata/node_crypto_golden.json")
	if err != nil {
		t.Fatal(err)
	}
	var g struct {
		Key    string      `json:"key"`
		Values [][2]string `json:"values"`
	}
	if err := json.Unmarshal(data, &g); err != nil {
		t.Fatal(err)
	}
	k, err := DeriveKey([]byte(g.Key))
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range g.Values {
		got, ok := k.Decrypt(v[1])
		if !ok || got != v[0] {
			t.Errorf("Decrypt(%q) = %q, %v; atteso %q", v[1], got, ok, v[0])
		}
	}
	other, _ := DeriveKey([]byte("un'altra chiave"))
	if _, ok := other.Decrypt(g.Values[0][1]); ok {
		t.Error("decifrato con la chiave sbagliata")
	}
}

func TestEncryptDecrypt(t *testing.T) {
	k, err := DeriveKey([]byte("segreto"))
	if err != nil {
		t.Fatal(err)
	}
	enc, err := k.Encrypt("client-secret")
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := k.Decrypt(enc); !ok || got != "client-secret" {
		t.Fatalf("giro completo: %q %v", got, ok)
	}
	if enc2, _ := k.Encrypt("client-secret"); enc2 == enc {
		t.Error("IV non casuale")
	}
	if e, _ := k.Encrypt(""); e != "" {
		t.Errorf("stringa vuota cifrata: %q", e)
	}
	for _, bad := range []string{"", "!!!", "QUJD", enc[:len(enc)-4] + "AAAA"} {
		if _, ok := k.Decrypt(bad); ok {
			t.Errorf("Decrypt(%q) accettato", bad)
		}
	}
	var zero Key
	if _, ok := zero.Decrypt(enc); ok || zero.Valid() {
		t.Error("la chiave zero non deve decifrare")
	}
}

func TestResolveSecret(t *testing.T) {
	if s, err := ResolveSecret("dedicata", []byte("jwt"), true); err != nil || string(s) != "dedicata" {
		t.Errorf("chiave dedicata: %q %v", s, err)
	}
	if _, err := ResolveSecret("", []byte("jwt"), true); !errors.Is(err, ErrMissingSecret) {
		t.Errorf("produzione senza chiave: %v", err)
	}
	if s, err := ResolveSecret("", []byte("jwt"), false); err != nil || string(s) != "jwt" {
		t.Errorf("sviluppo: %q %v", s, err)
	}
}
