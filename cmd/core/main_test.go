package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRoutes(t *testing.T) {
	cases := []struct {
		method, path string
		want         int
		code         string // code atteso nella busta d'errore JSON
	}{
		{http.MethodGet, "/api/health", http.StatusOK, ""},
		{http.MethodPost, "/api/health", http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED"},
		{http.MethodGet, "/api/rotta-che-non-esiste", http.StatusNotFound, "NOT_FOUND"},
	}
	h := routes()
	for _, c := range cases {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(c.method, c.path, nil))
		if rec.Code != c.want {
			t.Errorf("%s %s = %d, want %d", c.method, c.path, rec.Code, c.want)
		}
		if c.code == "" {
			continue
		}
		var body struct{ Error, Code string }
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Errorf("%s %s: risposta non JSON: %q", c.method, c.path, rec.Body.String())
			continue
		}
		if body.Code != c.code || body.Error == "" {
			t.Errorf("%s %s: busta = %+v, want code %s", c.method, c.path, body, c.code)
		}
	}
}
