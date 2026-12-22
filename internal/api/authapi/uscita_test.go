package authapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestUscita(t *testing.T) {
	for site, want := range map[string]int{"": 200, "same-site": 200, "same-origin": 200, "none": 200, "cross-site": 303} {
		r := httptest.NewRequest(http.MethodGet, "/api/auth/uscita", nil)
		if site != "" {
			r.Header.Set("Sec-Fetch-Site", site)
		}
		w := httptest.NewRecorder()
		uscita(w, r)
		if w.Code != want || w.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("Sec-Fetch-Site %q: stato %d, atteso %d", site, w.Code, want)
		}
		if got := strings.Contains(w.Body.String(), "/api/auth/uscita.js"); got != (want == 200) {
			t.Errorf("Sec-Fetch-Site %q: script presente = %v", site, got)
		}
	}
}

func TestPortal(t *testing.T) {
	for _, c := range []struct{ origin, query, want string }{
		{"https://servizi.scuola.test", "", "https://servizi.scuola.test/"},
		{"https://servizi.scuola.test", "?uscita=cadenza", "https://servizi.scuola.test/accesso/servizi?uscita=cadenza"},
		{"https://servizi.scuola.test", "?uscita=tappa", "https://servizi.scuola.test/accesso/uscita-app"},
		{"https://servizi.scuola.test", "?uscita=https://altro.test", "https://servizi.scuola.test/"},
		{"", "?uscita=tappa", "/login"},
	} {
		w := httptest.NewRecorder()
		portal(c.origin)(w, httptest.NewRequest(http.MethodGet, "/api/auth/portale"+c.query, nil))
		if got := w.Header().Get("Location"); w.Code != http.StatusSeeOther || got != c.want {
			t.Errorf("%q %q: %d %q, atteso %q", c.origin, c.query, w.Code, got, c.want)
		}
	}
}
