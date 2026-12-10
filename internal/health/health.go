// Package health espone le sonde operative con lo stesso contratto della 1.x
// (e2e/contract/platform.spec.ts): deploy.sh e il monitoraggio le interrogano.
package health

import (
	"encoding/json"
	"net/http"
	"time"
)

// Liveness risponde 200 {"status":"ok","timestamp":…} senza toccare dipendenze:
// dice solo che il processo è vivo.
func Liveness(now func() time.Time) http.HandlerFunc {
	if now == nil {
		now = time.Now
	}
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(struct {
			Status    string `json:"status"`
			Timestamp string `json:"timestamp"`
		}{"ok", now().UTC().Format("2006-01-02T15:04:05.000Z07:00")})
	}
}
