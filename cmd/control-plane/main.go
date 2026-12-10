// Comando control-plane: console SaaS (admin.cadenza.it): registro istituti, piani, provisioning, stato delle migrazioni. Ha credenziali proprie e nessun accesso ordinario ai dati personali dei tenant.
//
// Scheletro della fase 1 (docs/v2/PIANO_V2.md): per ora espone solo la sonda
// di liveness. Variabili: CONTROL_PLANE_ADDR (default :3102), LOG_LEVEL.
package main

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/health"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/service"
)

func main() {
	service.Main("control-plane", func(ctx context.Context, log *slog.Logger) error {
		mux := http.NewServeMux()
		mux.Handle("GET /api/health", health.Liveness(nil))
		return service.ServeHTTP(ctx, log, service.Addr("CONTROL_PLANE_ADDR", ":3102"), mux, nil)
	})
}
