// Comando gateway: punto d'ingresso per webhook e canali esterni (bot di messaggistica, callback delle integrazioni). Inoltra al core, non scrive nel dominio.
//
// Scheletro della fase 1 (docs/v2/PIANO_V2.md): per ora espone solo la sonda
// di liveness. Variabili: GATEWAY_ADDR (default :3101), LOG_LEVEL.
package main

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/health"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/service"
)

func main() {
	service.Main("gateway", func(ctx context.Context, log *slog.Logger) error {
		mux := http.NewServeMux()
		mux.Handle("GET /api/health", health.Liveness(nil))
		return service.ServeHTTP(ctx, log, service.Addr("GATEWAY_ADDR", ":3101"), mux, nil)
	})
}
