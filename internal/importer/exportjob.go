package importer

import (
	"context"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// Export periodico per tutti gli istituti (services/excelExportScheduler.js
// della 1.x, che lo fa per l'unico istituto): un giro ogni Tick, al più
// Concurrency istituti alla volta, mai due export dello stesso istituto
// insieme. Gira nel processor.

// ExportTenant è un istituto da esportare.
type ExportTenant struct {
	ID       string
	Location *time.Location
}

// ExportJob esegue l'export periodico.
type ExportJob struct {
	Exporter *Exporter
	// Tenants elenca gli istituti attivi.
	Tenants func(ctx context.Context) ([]ExportTenant, error)
	// Acquire presta una connessione al database dell'istituto.
	Acquire func(ctx context.Context, tenant string) (db tenantdb.DBTX, release func(), err error)
	// Concurrency sono gli istituti in parallelo (≤ 0 → 1).
	Concurrency int
	// InitialDelay è l'attesa prima del primo giro (30 s nella 1.x).
	InitialDelay time.Duration
}

// Run esegue i giri fino all'annullamento di ctx. Con l'export spento
// ritorna subito.
func (j *ExportJob) Run(ctx context.Context) error {
	if !j.Exporter.Config.Enabled {
		j.Exporter.log().Info("export Excel disabilitato: job non avviato")
		return nil
	}
	timer := time.NewTimer(j.InitialDelay)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-timer.C:
		}
		j.RunOnce(ctx)
		timer.Reset(j.Exporter.Config.Tick)
	}
}

// RunOnce esporta tutti gli istituti attivi una volta. Gli errori finiscono
// nel log e nello stato dell'export dell'istituto, mai fuori.
func (j *ExportJob) RunOnce(ctx context.Context) {
	log := j.Exporter.log()
	tenants, err := j.Tenants(ctx)
	if err != nil {
		log.ErrorContext(ctx, "export Excel: elenco degli istituti", "err", err)
		return
	}
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(max(j.Concurrency, 1))
	for _, t := range tenants {
		g.Go(func() error {
			db, release, err := j.Acquire(gctx, t.ID)
			if err != nil {
				log.WarnContext(gctx, "export Excel: connessione all'istituto", "tenant", t.ID, "err", err)
				return nil
			}
			defer release()
			if res := j.Exporter.ExportNow(gctx, db, t.ID, t.Location); !res.OK {
				log.WarnContext(gctx, "export Excel saltato", "tenant", t.ID, "reason", res.Reason)
			}
			return nil
		})
	}
	_ = g.Wait()
}
