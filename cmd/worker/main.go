// Comando worker: esegue i job brevi e periodici da River su PostgreSQL (email/outbox, promemoria, retention, verifica backup). Esegue job autorizzati dal core senza duplicarne le regole.
//
// Scheletro della fase 1 (docs/v2/PIANO_V2.md): nessun job registrato,
// resta in attesa del segnale di arresto. Variabili: LOG_LEVEL.
package main

import (
	"context"
	"log/slog"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/service"
)

func main() {
	service.Main("worker", func(ctx context.Context, log *slog.Logger) error {
		log.Warn("nessun job registrato: scheletro della fase 1")
		<-ctx.Done()
		return nil
	})
}
