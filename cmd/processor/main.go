// Comando processor: elaborazioni lunghe e pesanti (import Isidata, export Excel, report PDF, backup). Scala separatamente dal core.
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
	service.Main("processor", func(ctx context.Context, log *slog.Logger) error {
		log.Warn("nessun job registrato: scheletro della fase 1")
		<-ctx.Done()
		return nil
	})
}
