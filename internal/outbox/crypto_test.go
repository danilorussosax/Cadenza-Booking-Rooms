package outbox_test

import (
	"encoding/hex"
	"testing"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/outbox"
)

// Prodotti da backend/lib/crypto.js con SETTINGS_ENCRYPTION_KEY=segretoProva1x:
//
//	node -e "const c=require('./lib/crypto');console.log(c.encrypt(passwordProva1x));
//	         console.log(c.deriveKey(segretoProva1x).toString('hex'))"
const (
	segretoProva1x  = "chiave-di-prova-della-1x"
	chiaveProva1x   = "b9b458e8e0173b78d2b20915dde00b3d165f409d94e2bcd16b05eba537c599a3"
	passwordProva1x = "Pàssword segreta €1"
	blobProva1x     = "xK2j06M9KbhjwU3VLm38C5vpz6Nq82nzukYEmdORb1B5KYPjwhaZ7RYzkswxJwn9XjEbo5tG"
)

func chiave1x(t *testing.T) []byte {
	t.Helper()
	k, err := outbox.DeriveKey(segretoProva1x)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func TestDeriveKeyCome1x(t *testing.T) {
	if got := hex.EncodeToString(chiave1x(t)); got != chiaveProva1x {
		t.Fatalf("chiave derivata %s, la 1.x dà %s", got, chiaveProva1x)
	}
}

func TestDecryptBlobDella1x(t *testing.T) {
	got, ok := outbox.Decrypt(blobProva1x, chiave1x(t))
	if !ok || got != passwordProva1x {
		t.Fatalf("Decrypt = %q, %t", got, ok)
	}
}

func TestEncryptDecrypt(t *testing.T) {
	k := chiave1x(t)
	blob, err := outbox.Encrypt("ciao", k)
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := outbox.Decrypt(blob, k); !ok || got != "ciao" {
		t.Fatalf("Decrypt = %q, %t", got, ok)
	}
	altra, _ := outbox.DeriveKey("altra chiave")
	for name, c := range map[string]struct {
		blob string
		key  []byte
	}{
		"chiave sbagliata": {blobProva1x, altra},
		"vuoto":            {"", k},
		"non base64":       {"%%%", k},
		"troppo corto":     {"AAAA", k},
		"dati alterati":    {blob[:len(blob)-4] + "AAAA", k},
	} {
		if got, ok := outbox.Decrypt(c.blob, c.key); ok || got != "" {
			t.Errorf("%s: Decrypt = %q, %t; atteso fallimento", name, got, ok)
		}
	}
}
