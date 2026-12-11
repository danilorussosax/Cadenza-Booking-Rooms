package main

// Job periodici della 1.x eseguiti dal worker per ogni istituto attivo:
//
//	reminder   ogni JOBS_REMINDER_TICK (5 min): tickAll di
//	           services/reminderScheduler.js, nello stesso ordine —
//	           promemoria delle prenotazioni, annullo dei check-in mancati,
//	           promemoria e scadenze dei prestiti, voci scadute della lista
//	           d'attesa (il ghost-cancel promuove la lista d'attesa);
//	retention  ogni giorno alle JOBS_RETENTION_HOUR:MINUTE (03:00) nel fuso
//	           dell'istituto: services/retentionScheduler.js — contatori del
//	           rate limit scaduti, registro di audit archiviato e cancellato.
//
// Restano fuori, con il motivo:
//   - pulizia di mail_outbox: la fa già il worker delle mail
//     (MAIL_OUTBOX_PRUNE_EVERY, internal/outbox);
//   - foto profilo degli utenti cancellati: il core le rimuove subito alla
//     cancellazione (usersapi.Deps.RemoveProfilePhoto sopra internal/storage);
//     snapshot pre-restore e file temporanei delle integrazioni: file locali
//     della 1.x; i file temporanei degli import si puliscono nel core
//     (importer.TempStore);
//   - backup e verifica dei backup: job a parte del worker (backups.go);
//     export Excel: processor.

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/booking/checkin"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/booking/lifecycle"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/booking/validate"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/booking/waitlist"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/config"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/loan"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/mail"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/outbox"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/platform"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/tenancy"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/tenanturl"
)

// Nomi dei job (turni "worker:<nome>" in scheduler_leases).
const (
	JobReminder  = "reminder"
	JobRetention = "retention"
)

// jobDeps sono le dipendenze dei job, condivise fra gli istituti.
type jobDeps struct {
	lifecycle  *lifecycle.Service
	mailer     *mail.Mailer
	promoter   *waitlist.Promoter
	loans      *loan.Service
	thresholds checkin.Thresholds
	smtpEnv    *config.SMTPEnv
	audit      auditRetention
	now        func() time.Time
	log        *slog.Logger
}

// newJobDeps compone i servizi di dominio usati dai job: gli stessi del core
// (ciclo di vita, lista d'attesa, prestiti, mail), senza regole ripetute.
func newJobDeps(cfg config.Jobs, smtpEnv *config.SMTPEnv, now func() time.Time, log *slog.Logger) (*jobDeps, error) {
	if now == nil {
		now = time.Now
	}
	if log == nil {
		log = slog.Default()
	}
	envSMTP := smtpEnv != nil && smtpEnv.Host != ""
	mailer := &mail.Mailer{Now: now, Logger: log}
	promoter := waitlist.New(waitlist.Config{
		ClaimWindow: cfg.WaitlistClaim,
		Notifier:    &waitlist.MailNotifier{EnvSMTP: envSMTP, Now: now, Logger: log},
		Now:         now,
	})
	lc, err := lifecycle.New(lifecycle.Config{
		Validator: validate.New(), Mailer: mailer, Waitlist: promoter, Now: now, Logger: log,
	})
	if err != nil {
		return nil, err
	}
	return &jobDeps{
		lifecycle: lc,
		mailer:    mailer,
		promoter:  promoter,
		loans:     loan.New(loan.Config{Notifier: &loan.Mailer{Now: now, Logger: log}, Now: now, Logger: log}),
		thresholds: checkin.Thresholds{
			EarlyMinutes: cfg.CheckInEarlyMinutes, GraceMinutes: cfg.GhostGraceMinutes,
		},
		smtpEnv: smtpEnv,
		audit: auditRetention{
			Dir: cfg.AuditArchiveDir, Days: cfg.AuditRetentionDays,
			HMACKey: []byte(cfg.AuditArchiveHMACKey), Now: now,
		},
		now: now,
		log: log.With("scope", "jobs"),
	}, nil
}

// jobs restituisce i job pianificati con gli intervalli della configurazione.
func (d *jobDeps) jobs(cfg config.Jobs) []Job {
	return []Job{
		{Name: JobReminder, Schedule: Every(cfg.ReminderTick), Run: d.reminder},
		{Name: JobRetention, Schedule: Daily{Hour: cfg.RetentionHour, Minute: cfg.RetentionMinute}, Run: d.retention},
	}
}

// Passi del job reminder, nell'ordine di tickAll della 1.x.
const (
	StepReminderBookings = "reminder.bookings"
	StepGhost            = "reminder.ghost"
	StepLoans            = "reminder.loans"
	StepWaitlist         = "reminder.waitlist"
	StepRateLimit        = "retention.rateLimit"
	StepAudit            = "retention.audit"
)

// step esegue un passo: come nella 1.x ognuno ha il suo try/catch, un errore
// è registrato e non ferma i passi successivi.
func (d *jobDeps) step(ctx context.Context, t JobTenant, name string, fn func() (int64, error)) error {
	n, err := fn()
	log := d.log.With("tenant", t.ID.String(), "slug", t.Info.Slug(), "step", name)
	if err != nil {
		if ctx.Err() == nil {
			log.Error("passo del job fallito", "err", err)
		}
		return fmt.Errorf("%s: %w", name, err)
	}
	if n > 0 {
		log.Info("passo del job eseguito", "count", n)
	}
	return nil
}

// reminder è tickAll di reminderScheduler.js per un istituto.
func (d *jobDeps) reminder(ctx context.Context, t JobTenant, db TenantDB) error {
	return errors.Join(
		d.RunStep(ctx, t, db, StepReminderBookings),
		d.RunStep(ctx, t, db, StepGhost),
		d.RunStep(ctx, t, db, StepLoans),
		d.RunStep(ctx, t, db, StepWaitlist),
	)
}

// retention è tick di retentionScheduler.js per un istituto (le parti
// portate: vedi l'elenco in testa al file).
func (d *jobDeps) retention(ctx context.Context, t JobTenant, db TenantDB) error {
	return errors.Join(
		d.RunStep(ctx, t, db, StepRateLimit),
		d.RunStep(ctx, t, db, StepAudit),
	)
}

// RunStep esegue un singolo passo di un job; i test di confronto con la 1.x
// li chiamano uno per uno, come le funzioni tick* esportate dalla 1.x.
func (d *jobDeps) RunStep(ctx context.Context, t JobTenant, db TenantDB, name string) error {
	mailOn := func() (bool, error) { return outbox.MailEnabled(ctx, db, d.smtpEnv) }
	switch name {
	case StepReminderBookings:
		return d.step(ctx, t, name, func() (int64, error) {
			if on, err := mailOn(); err != nil || !on {
				return 0, err // posta spenta: nessun promemoria (emailEnabled della 1.x)
			}
			n, err := d.lifecycle.SendReminders(ctx, db, d.mailer)
			return int64(n), err
		})
	case StepGhost:
		return d.step(ctx, t, name, func() (int64, error) {
			on, err := mailOn()
			if err != nil {
				return 0, err
			}
			n, err := d.lifecycle.SweepGhosts(ctx, db, lifecycle.SweepGhostsInput{Thresholds: d.thresholds, MailEnabled: on})
			return int64(n), err
		})
	case StepLoans:
		return d.step(ctx, t, name, func() (int64, error) {
			if on, err := mailOn(); err != nil || !on {
				return 0, err // come tickLoans: senza posta nemmeno lo stato "overdue"
			}
			r, err := d.loans.RunJobs(ctx, db)
			return int64(r.Reminded + r.Overdue), err
		})
	case StepWaitlist:
		return d.step(ctx, t, name, func() (int64, error) {
			n, err := d.promoter.CleanupExpired(ctx, db)
			return int64(n), err
		})
	case StepRateLimit:
		return d.step(ctx, t, name, func() (int64, error) {
			return tenantdb.New(db).JobsPruneRateLimit(ctx, d.now())
		})
	case StepAudit:
		return d.step(ctx, t, name, func() (int64, error) {
			n, _, err := d.audit.prune(ctx, db, t.ID.String(), t.Info.TimeZone())
			return n, err
		})
	}
	return fmt.Errorf("passo %q sconosciuto", name)
}

// registryInstitutes elenca gli istituti attivi del registro con slug e
// fuso, a pagine come registryTenants.
type registryInstitutes struct{ repo lister }

func (r registryInstitutes) ActiveInstitutes(ctx context.Context) ([]JobTenant, error) {
	var out []JobTenant
	after := ""
	for {
		page, err := r.repo.List(ctx, platform.ListOptions{Status: platform.StatusActive, AfterSlug: after, Limit: listPage})
		if err != nil {
			return nil, err
		}
		for _, inst := range page {
			t, err := tenancy.New(tenancy.Spec{
				ID: inst.ID.String(), Slug: inst.Slug, Status: tenancy.StatusActive,
				TimeZone: inst.Timezone, Modules: inst.Modules, Plan: inst.Plan,
			})
			if err != nil {
				// Riga incoerente: l'istituto resta fuori finché non si corregge.
				slog.Default().Warn("istituto non valido nel registro: job saltati", "id", inst.ID.String(), "err", err)
				continue
			}
			out = append(out, JobTenant{ID: inst.ID, Info: t})
		}
		if len(page) < listPage {
			return out, nil
		}
		after = page[len(page)-1].Slug
	}
}

// poolJobConns presta le connessioni dal gestore dei pool dei tenant.
type poolJobConns struct {
	pools *platform.PoolManager[*pgxpool.Conn]
}

func (p poolJobConns) Acquire(ctx context.Context, id uuid.UUID) (TenantDB, func(), error) {
	l, err := p.pools.Acquire(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	return l.Conn(), l.Release, nil
}

// JobsWiring sono le dipendenze di NewJobsScheduler prese da run().
type JobsWiring struct {
	Jobs      config.Jobs
	TenantURL config.TenantURL
	SMTP      *config.SMTPEnv
	Registry  lister
	Pools     *platform.PoolManager[*pgxpool.Conn]
	// RegistryRefresh come quello della coda mail (WORKER_REGISTRY_REFRESH).
	RegistryRefresh time.Duration
	Logger          *slog.Logger
}

// NewJobsScheduler compone lo scheduler dei job per run(): main.go chiama
// Run in una goroutine accanto al worker delle mail e ne attende la fine
// allo spegnimento.
func NewJobsScheduler(w JobsWiring) (*Scheduler, error) {
	origins, err := tenanturl.New(w.TenantURL.Domain, w.TenantURL.Scheme, w.TenantURL.Port)
	if err != nil {
		return nil, err
	}
	deps, err := newJobDeps(w.Jobs, w.SMTP, nil, w.Logger)
	if err != nil {
		return nil, err
	}
	return NewScheduler(SchedulerOptions{
		Tenants:         registryInstitutes{w.Registry},
		Conns:           poolJobConns{w.Pools},
		Jobs:            deps.jobs(w.Jobs),
		Origins:         origins,
		Poll:            w.Jobs.Poll,
		LeaseTTL:        w.Jobs.LeaseTTL,
		Concurrency:     w.Jobs.Concurrency,
		RegistryRefresh: w.RegistryRefresh,
		Logger:          w.Logger,
	})
}
