package selfhost

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"
	"uuid"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/authapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/config"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/platform"
)

// Plan è il piano registrato per l'istituto self-hosted.
const Plan = "selfhost"

// SetupOptions configura Setup.
type SetupOptions struct {
	// PlatformURL è la DSN del registro (il database viene creato se manca).
	PlatformURL string
	// AdminURL è una DSN di manutenzione dello stesso server con il diritto
	// di CREATE DATABASE; vuota = PlatformURL sul database "postgres".
	AdminURL string
	// SelfHost dà host pubblico e slug.
	SelfHost config.SelfHost
	// Secrets risolve il database dell'istituto (modello di DSN).
	Secrets *config.DSNTemplateStore

	// InstituteName e TimeZone descrivono l'istituto (tabella institutes
	// del suo database e fuso nel registro). Si scrivono solo alla prima
	// esecuzione: dopo li cambia l'admin dall'interfaccia.
	InstituteName string
	TimeZone      string

	// Admin è il primo amministratore.
	Admin AdminAccount
	// ResetAdminPassword reimposta la password dell'amministratore se
	// l'account esiste già (accesso perso). Altrimenti un account esistente
	// non si tocca.
	ResetAdminPassword bool
	// DefaultData carica i dati iniziali della 1.x (livelli dei corsi,
	// regole di prenotazione, tipi di prenotazione e di contratto).
	DefaultData bool
	// BcryptCost è il costo dell'hash della password.
	BcryptCost int
	Log        *slog.Logger
}

// AdminAccount è il primo amministratore.
type AdminAccount struct {
	Email, Password     string
	FirstName, LastName string
}

// SetupResult descrive l'istituto pronto.
type SetupResult struct {
	InstituteID      uuid.UUID
	Host             string
	DBName           string
	SchemaVersion    int64
	InstituteCreated bool // registrato ora nel registro
	AdminCreated     bool
	AdminReset       bool
}

// Validate controlla i dati prima di toccare il database. needPassword è
// falso quando l'amministratore esiste già e non va reimpostato.
func (o *SetupOptions) validate() error {
	var errs []error
	if o.SelfHost.Host == "" {
		errs = append(errs, errors.New("PUBLIC_URL mancante"))
	}
	o.InstituteName = strings.TrimSpace(o.InstituteName)
	if o.InstituteName == "" || utf8.RuneCountInString(o.InstituteName) > 200 {
		errs = append(errs, errors.New("nome dell'istituto mancante o oltre 200 caratteri (INSTITUTE_NAME)"))
	}
	if o.TimeZone == "" {
		o.TimeZone = platform.DefaultTimezone
	}
	if _, err := time.LoadLocation(o.TimeZone); err != nil || platform.ValidateTimezone(o.TimeZone) != nil {
		errs = append(errs, fmt.Errorf("fuso orario %q non valido (INSTITUTE_TIMEZONE, es. Europe/Rome)", o.TimeZone))
	}
	email, ok := authapi.NormalizeEmail(strings.TrimSpace(o.Admin.Email))
	if !ok {
		errs = append(errs, fmt.Errorf("email dell'amministratore %q non valida (ADMIN_EMAIL)", o.Admin.Email))
	}
	o.Admin.Email = email
	if o.Admin.Password != "" && !authapi.ValidPassword(o.Admin.Password) {
		errs = append(errs, errors.New("password dell'amministratore: "+authapi.PasswordPolicy))
	}
	if o.Admin.FirstName = strings.TrimSpace(o.Admin.FirstName); o.Admin.FirstName == "" {
		o.Admin.FirstName = "Amministratore"
	}
	if o.Admin.LastName = strings.TrimSpace(o.Admin.LastName); o.Admin.LastName == "" {
		o.Admin.LastName = "Sistema"
	}
	if o.Secrets == nil {
		errs = append(errs, errors.New("archivio dei segreti mancante"))
	}
	return errors.Join(errs...)
}

// Setup prepara registro, istituto, database, dati iniziali e primo
// amministratore. Ogni passo controlla lo stato e fa solo ciò che manca:
// rieseguirlo non dà errori e non tocca i dati già presenti (l'account
// dell'amministratore compreso, salvo ResetAdminPassword).
func Setup(ctx context.Context, o SetupOptions) (SetupResult, error) {
	var res SetupResult
	if o.Log == nil {
		o.Log = slog.Default()
	}
	if err := o.validate(); err != nil {
		return res, err
	}
	sh := o.SelfHost
	res.Host = sh.Host

	pcfg, err := pgxpool.ParseConfig(o.PlatformURL)
	if err != nil {
		return res, errors.New("PLATFORM_DATABASE_URL non valida")
	}
	admin, err := AdminConn(ctx, o.AdminURL, pcfg.ConnConfig)
	if err != nil {
		return res, err
	}
	defer func() { _ = admin.Close(context.Background()) }()

	// 1. Registro: database e migrazioni.
	if err := EnsureDatabase(ctx, admin, pcfg.ConnConfig.Database, o.Log); err != nil {
		return res, err
	}
	pcfg.MaxConns = 4
	ppool, err := pgxpool.NewWithConfig(ctx, pcfg)
	if err != nil {
		return res, fmt.Errorf("pool del registro: %w", err)
	}
	defer ppool.Close()
	if _, err := platform.Migrate(ctx, ppool, nil); err != nil {
		return res, err
	}
	repo := platform.NewRepository(ppool)

	// 2. Istituto nel registro, con tutti i moduli.
	inst, err := Find(ctx, repo, sh.Slug)
	switch {
	case errors.Is(err, ErrNotSetUp):
		inst, err = repo.Create(ctx, platform.NewInstitute{
			Slug: sh.Slug, CanonicalHost: sh.Host, Timezone: o.TimeZone, Plan: Plan,
		})
		if err != nil {
			return res, fmt.Errorf("registrazione dell'istituto: %w", err)
		}
		res.InstituteCreated = true
		o.Log.Info("istituto registrato", "host", sh.Host, "id", inst.ID)
	case err != nil:
		return res, fmt.Errorf("lettura del registro: %w", err)
	case inst.Status == platform.StatusArchived:
		return res, fmt.Errorf("l'istituto %q è archiviato", inst.Slug)
	}
	res.InstituteID, res.DBName = inst.ID, inst.DBName

	// 3. Database dell'istituto, segreto e migrazioni.
	if err := EnsureDatabase(ctx, admin, inst.DBName, o.Log); err != nil {
		return res, err
	}
	if inst.DBSecretRef == "" {
		inst.DBSecretRef = config.DSNTemplateRef(inst.DBName)
		if err := repo.SetDBSecretRef(ctx, inst.ID, inst.DBSecretRef); err != nil {
			return res, fmt.Errorf("segreto DB: %w", err)
		}
	}
	dsn, err := o.Secrets.TenantDSN(ctx, inst.DBSecretRef, inst.DBName)
	if err != nil {
		return res, err
	}
	tcfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return res, errors.New("DSN dell'istituto non valida")
	}
	tcfg.MaxConns = 2
	tpool, err := pgxpool.NewWithConfig(ctx, tcfg)
	if err != nil {
		return res, fmt.Errorf("pool dell'istituto: %w", err)
	}
	defer tpool.Close()
	version, err := platform.MigrateTenant(ctx, tpool, nil)
	if err != nil {
		return res, err
	}
	if version != inst.SchemaVersion {
		if err := repo.SetSchemaVersion(ctx, inst.ID, version); err != nil {
			return res, fmt.Errorf("versione schema: %w", err)
		}
	}
	res.SchemaVersion = version

	// 4. Dati dell'istituto e primo amministratore, prima dell'attivazione.
	seed, err := seedTenant(ctx, tpool, o)
	if err != nil {
		return res, err
	}
	res.AdminCreated, res.AdminReset = seed.adminCreated, seed.adminReset

	// 5. Stato attivo, passando per la macchina a stati del registro.
	if err := Activate(ctx, repo, inst.ID, inst.Status, "cadenza setup"); err != nil {
		return res, err
	}

	// 6. Host e moduli allineati alla configurazione (anche se PUBLIC_URL è
	// cambiata da un setup precedente).
	if _, err := Reconcile(ctx, ReconcileOptions{Repo: repo, Secrets: o.Secrets, SelfHost: sh, Log: o.Log}); err != nil {
		return res, err
	}
	return res, nil
}
