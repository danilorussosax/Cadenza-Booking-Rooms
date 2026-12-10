// Comando core: API HTTP del dominio (prenotazioni, Monte Ore, strutture,
// utenti). È l'unico processo che scrive nei database degli istituti.
//
// Variabili: CORE_ADDR (default :3100), LOG_LEVEL.
package main

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/health"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/service"
)

func main() {
	service.Main("core", func(ctx context.Context, log *slog.Logger) error {
		return service.ServeHTTP(ctx, log, service.Addr("CORE_ADDR", ":3100"), routes(), nil)
	})
}

func routes() http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /api/health", health.Liveness(nil))
	// Rotte sconosciute e metodi non ammessi in JSON (la 1.x risponde con
	// la pagina HTML di Express): {"error","code":"NOT_FOUND"|"METHOD_NOT_ALLOWED"}.
	return apierror.JSONFallback(mux)
}
