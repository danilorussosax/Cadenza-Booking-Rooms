package health

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestLivenessMatchesV1Contract(t *testing.T) {
	fixed := time.Date(2026, 12, 10, 8, 13, 47, 92_000_000, time.FixedZone("CET", 3600))
	rec := httptest.NewRecorder()
	Liveness(func() time.Time { return fixed })(rec, httptest.NewRequest(http.MethodGet, "/api/health", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json; charset=utf-8" {
		t.Errorf("Content-Type = %q", ct)
	}
	var body map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	// Stesso formato di Date.prototype.toISOString() della 1.x: UTC, millisecondi, Z.
	want := map[string]string{"status": "ok", "timestamp": "2026-12-10T07:13:47.092Z"}
	if len(body) != len(want) || body["status"] != want["status"] || body["timestamp"] != want["timestamp"] {
		t.Errorf("body = %v, want %v", body, want)
	}
}
