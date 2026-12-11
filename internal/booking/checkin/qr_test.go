package checkin

import "testing"

func TestQRProofError(t *testing.T) {
	tok := "qr-101"
	empty := ""
	cases := []struct {
		name  string
		room  *string
		token string
		admin bool
		want  QRError
	}{
		{"senza QR, non admin", &tok, "", false, QRRequired},
		{"senza QR, admin approvato", &tok, "", true, QROK},
		{"QR giusto", &tok, "qr-101", false, QROK},
		{"QR sbagliato", &tok, "qr-100", false, QRInvalid},
		{"QR sbagliato anche per l'admin", &tok, "vecchio", true, QRInvalid},
		{"aula senza token", nil, "qr-101", true, QRInvalid},
		{"aula con token vuoto", &empty, "x", false, QRInvalid},
		{"aula mancante, senza QR", nil, "", false, QRRequired},
	}
	for _, c := range cases {
		if got := QRProofError(c.room, c.token, c.admin); got != c.want {
			t.Errorf("%s: %q, atteso %q", c.name, got, c.want)
		}
	}
}
