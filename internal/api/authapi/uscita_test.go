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
