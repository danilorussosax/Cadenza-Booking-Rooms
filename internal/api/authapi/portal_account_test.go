package authapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPortalAccount(t *testing.T) {
	for _, c := range []struct{ name, provider, target, cookie, want string }{
		{"dal portale", providerGoogle, "/api/auth/google?portale=1", "12345", "12345"},
		{"dal pulsante del login", providerGoogle, "/api/auth/google", "12345", ""},
		{"altro provider", providerMicrosoft, "/api/auth/microsoft?portale=1", "12345", ""},
		{"senza cookie", providerGoogle, "/api/auth/google?portale=1", "", ""},
		{"valore non numerico", providerGoogle, "/api/auth/google?portale=1", "a@b.it", ""},
		{"valore troppo lungo", providerGoogle, "/api/auth/google?portale=1", strings.Repeat("1", 31), ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, c.target, nil)
			if c.cookie != "" {
				r.AddCookie(&http.Cookie{Name: portalAccountCookie, Value: c.cookie})
			}
			if got := portalAccount(r, c.provider); got != c.want {
				t.Errorf("portalAccount = %q, atteso %q", got, c.want)
			}
		})
	}
}
