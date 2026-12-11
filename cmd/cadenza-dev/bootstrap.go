package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/config"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/platform"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/selfhost"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/tenancy"
)

// bootstrapOptions configura bootstrap.
type bootstrapOptions struct {
	// PlatformURL è la DSN del registro (il database viene creato se manca).
	PlatformURL string
	// AdminURL è una DSN di manutenzione dello stesso server con il diritto
	// di CREATE DATABASE; vuota = PlatformURL sul database "postgres".
	AdminURL string
	// Domain e Slug danno l'host dell'istituto: <slug>.<dominio>.
	Domain tenancy.Domain
	Slug   string
	// Secrets risolve db_secret_ref nella DSN del database dell'istituto.
	Secrets *config.DSNTemplateStore
	// BcryptCost è il costo degli hash delle password del seed.
	BcryptCost int
	// Now è l'orologio del seed (anno accademico, prenotazione); nil = time.Now.
	Now func() time.Time
	// Log; nil = slog.Default().
	Log *slog.Logger
}

// bootstrapResult descrive l'istituto pronto.
type bootstrapResult struct {
	InstituteID   uuid.UUID
	Host          string
	DBName        string
	SchemaVersion int64
}

// bootstrap prepara registro, istituto, database e seed. Ogni passo controlla
// lo stato e fa solo ciò che manca: rieseguirlo non dà errori e riporta il
// seed allo stato iniziale (credenziali comprese).
func bootstrap(ctx context.Context, o bootstrapOptions) (bootstrapResult, error) {
	if o.Log == nil {
		o.Log = slog.Default()
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Domain.IsZero() || o.Secrets == nil {
		return bootstrapResult{}, errors.New("bootstrap: dominio o archivio dei segreti mancanti")
	}
	if err := tenancy.ValidateSlug(o.Slug); err != nil {
		return bootstrapResult{}, err
	}
	host := o.Domain.Host(o.Slug)

	pcfg, err := pgxpool.ParseConfig(o.PlatformURL)
	if err != nil {
		return bootstrapResult{}, errors.New("bootstrap: DSN del registro non valida")
	}
	admin, err := selfhost.AdminConn(ctx, o.AdminURL, pcfg.ConnConfig)
	if err != nil {
		return bootstrapResult{}, err
	}
	defer func() { _ = admin.Close(context.Background()) }()

	// 1. Registro: database e migrazioni.
	if err := selfhost.EnsureDatabase(ctx, admin, pcfg.ConnConfig.Database, o.Log); err != nil {
		return bootstrapResult{}, err
	}
	ppool, err := pgxpool.NewWithConfig(ctx, pcfg)
	if err != nil {
		return bootstrapResult{}, fmt.Errorf("bootstrap: pool del registro: %w", err)
	}
	defer ppool.Close()
	if _, err := platform.Migrate(ctx, ppool, nil); err != nil {
		return bootstrapResult{}, err
	}
	repo := platform.NewRepository(ppool)

	// 2. Istituto nel registro.
	inst, err := repo.LookupByHost(ctx, host)
	switch {
	case errors.Is(err, platform.ErrNotFound):
		inst, err = repo.Create(ctx, platform.NewInstitute{Slug: o.Slug, CanonicalHost: host, Plan: "sviluppo"})
		if err != nil {
			return bootstrapResult{}, fmt.Errorf("bootstrap: registrazione istituto: %w", err)
		}
		o.Log.Info("istituto registrato", "host", host, "id", inst.ID)
	case err != nil:
		return bootstrapResult{}, fmt.Errorf("bootstrap: lettura registro: %w", err)
	case inst.Slug != o.Slug:
		return bootstrapResult{}, fmt.Errorf("bootstrap: l'host %s appartiene all'istituto %q", host, inst.Slug)
	case inst.Status == platform.StatusArchived:
		return bootstrapResult{}, fmt.Errorf("bootstrap: l'istituto %s è archiviato", host)
	}

	// 3. Database dell'istituto, segreto e migrazioni.
	if err := selfhost.EnsureDatabase(ctx, admin, inst.DBName, o.Log); err != nil {
		return bootstrapResult{}, err
	}
	ref := inst.DBSecretRef
	if ref == "" {
		ref = config.DSNTemplateRef(inst.DBName)
		if err := repo.SetDBSecretRef(ctx, inst.ID, ref); err != nil {
			return bootstrapResult{}, fmt.Errorf("bootstrap: segreto DB: %w", err)
		}
	}
	dsn, err := o.Secrets.TenantDSN(ctx, ref, inst.DBName)
	if err != nil {
		return bootstrapResult{}, err
	}
	tcfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return bootstrapResult{}, errors.New("bootstrap: DSN dell'istituto non valida")
	}
	tpool, err := pgxpool.NewWithConfig(ctx, tcfg)
	if err != nil {
		return bootstrapResult{}, fmt.Errorf("bootstrap: pool dell'istituto: %w", err)
	}
	defer tpool.Close()
	version, err := platform.MigrateTenant(ctx, tpool, nil)
	if err != nil {
		return bootstrapResult{}, err
	}
	if version != inst.SchemaVersion {
		if err := repo.SetSchemaVersion(ctx, inst.ID, version); err != nil {
			return bootstrapResult{}, fmt.Errorf("bootstrap: versione schema: %w", err)
		}
	}

	// 4. Seed, prima dell'attivazione: l'istituto apre già con i dati.
	if err := seedE2E(ctx, tpool, o.BcryptCost, o.Now()); err != nil {
		return bootstrapResult{}, err
	}

	// 5. Stato attivo, passando per la macchina a stati del registro.
	if err := selfhost.Activate(ctx, repo, inst.ID, inst.Status, "cadenza-dev bootstrap"); err != nil {
		return bootstrapResult{}, err
	}
	return bootstrapResult{InstituteID: inst.ID, Host: host, DBName: inst.DBName, SchemaVersion: version}, nil
}
