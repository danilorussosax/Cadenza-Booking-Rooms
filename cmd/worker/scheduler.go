package main

// Pianificatore dei job periodici del worker (services/jobs.js e
// lib/jobRunner.js della 1.x, portati alla 2.0 multi-istituto).
//
// Scelta: uno scheduler semplice su PostgreSQL, senza River né Valkey. I job
// della 1.x sono pochi, brevi e idempotenti (promemoria, check-in mancati,
// scadenze, pulizie) e già scrivono le mail in mail_outbox nella propria
// transazione: non serve una coda di job con retry propri, e un Valkey
// aggiungerebbe uno stato fuori dal database dell'istituto proprio dove
// serve la garanzia "un solo esecutore". River resta per i job accodati dal
// dominio (export, import), dove porta valore.
//
// Un solo esecutore per job e per istituto: il turno sta nella riga
// scheduler_leases del database dell'istituto (queries/tenant/jobs.sql).
// Prendere il turno è un UPDATE condizionato ("leaseUntil" passato): fra più
// worker uno solo lo ottiene, gli altri leggono quando riprovare. La riga
// conserva anche la prossima esecuzione, così un riavvio non anticipa né
// ripete un job e non serve un'elezione del leader globale; un worker caduto
// a metà lascia scadere il lease (rinnovato ogni LeaseTTL/3 mentre il job
// gira) e un altro lo riprende.
//
// Equità: ogni istituto ha il suo ciclo che esegue i suoi job uno alla
// volta; ogni esecuzione prende un posto da un semaforo FIFO
// (Concurrency posti fra tutti gli istituti), come il worker delle mail.
//
// Arresto ordinato: annullato il contesto, i job in corso ricevono il
// contesto annullato, finiscono la transazione corrente e il turno viene
// rilasciato subito (dovuto di nuovo), così un altro worker lo riprende.

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"sync"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"golang.org/x/sync/semaphore"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/tenancy"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/tenanturl"
)

// TenantDB è la connessione al database di un istituto prestata a un job:
// query e transazioni (la soddisfa *pgxpool.Conn).
type TenantDB interface {
	tenantdb.DBTX
	BeginTx(ctx context.Context, opts pgx.TxOptions) (pgx.Tx, error)
}

// JobConns presta le connessioni ai database degli istituti.
type JobConns interface {
	Acquire(ctx context.Context, tenant uuid.UUID) (db TenantDB, release func(), err error)
}

// JobTenant è un istituto attivo con i dati che servono ai job: l'id per i
// pool, il tenant (slug, fuso) per il contesto.
type JobTenant struct {
	ID   uuid.UUID
	Info tenancy.Tenant
}

// JobTenants elenca gli istituti attivi.
type JobTenants interface {
	ActiveInstitutes(ctx context.Context) ([]JobTenant, error)
}

// Schedule decide quando un job è dovuto.
type Schedule interface {
	// First è la prima scadenza in un istituto che non ha mai eseguito il job.
	First(now time.Time, loc *time.Location) time.Time
	// Next è la scadenza successiva a un'esecuzione iniziata a start e
	// finita a end.
	Next(start, end time.Time, loc *time.Location) time.Time
}

// Every è un intervallo fisso ({ type: 'interval' } della 1.x): la prima
// esecuzione subito, poi ogni d dall'inizio della precedente.
type Every time.Duration

// First implementa Schedule.
func (e Every) First(now time.Time, _ *time.Location) time.Time { return now }

// Next implementa Schedule.
func (e Every) Next(start, _ time.Time, _ *time.Location) time.Time {
	return start.Add(time.Duration(e))
}

// Daily è un orario "da muro" nel fuso dell'istituto ({ type: 'daily' }
// della 1.x, msUntilNextRun): nei giorni del cambio d'ora resta alle HH:MM
// locali. Non parte all'avvio: la prima volta aspetta l'orario.
type Daily struct{ Hour, Minute int }

// First implementa Schedule.
func (d Daily) First(now time.Time, loc *time.Location) time.Time { return d.after(now, loc) }

// Next implementa Schedule.
func (d Daily) Next(_, end time.Time, loc *time.Location) time.Time { return d.after(end, loc) }

// after è la prima occorrenza di HH:MM strettamente dopo t.
func (d Daily) after(t time.Time, loc *time.Location) time.Time {
	if loc == nil {
		loc = time.UTC
	}
	l := t.In(loc)
	y, m, day := l.Date()
	for i := 0; ; i++ {
		c := time.Date(y, m, day+i, d.Hour, d.Minute, 0, 0, loc)
		if c.After(t) {
			return c
		}
	}
}

// Job è un lavoro periodico eseguito per ogni istituto attivo.
type Job struct {
	// Name identifica il job; il turno è la riga "worker:<Name>" di
	// scheduler_leases (al più 64 caratteri in tutto).
	Name     string
	Schedule Schedule
	// Run esegue il job per un istituto. Il contesto porta il tenant
	// (tenancy) e la sua origine pubblica (tenanturl); db è la connessione
	// al suo database, valida fino al ritorno.
	Run func(ctx context.Context, t JobTenant, db TenantDB) error
}

func (j Job) leaseName() string { return "worker:" + j.Name }

// SchedulerOptions configura lo Scheduler.
type SchedulerOptions struct {
	Tenants JobTenants // obbligatorio per Run
	Conns   JobConns   // obbligatorio
	Jobs    []Job
	// Origins dà l'origine pubblica dell'istituto per i link delle mail.
	Origins tenanturl.Origins
	// Poll è l'attesa fra due controlli dei turni di un istituto.
	Poll time.Duration
	// LeaseTTL è la durata del turno, rinnovato ogni LeaseTTL/3.
	LeaseTTL time.Duration
	// Concurrency è il numero di job eseguiti insieme fra tutti gli istituti.
	Concurrency int
	// RegistryRefresh è l'intervallo di rilettura degli istituti attivi.
	RegistryRefresh time.Duration
	// Holder identifica il worker nel lease; "" → host:pid:casuale.
	Holder string
	Logger *slog.Logger     // nil → slog.Default()
	Now    func() time.Time // nil → time.Now
}

// Scheduler esegue i job di tutti gli istituti attivi.
type Scheduler struct {
	o   SchedulerOptions
	log *slog.Logger
	now func() time.Time
	sem *semaphore.Weighted

	mu     sync.Mutex
	states map[uuid.UUID]*schedState
}

// schedState è lo stato locale di un istituto: un giro per volta e, per ogni
// job, l'istante prima del quale è inutile riprovare.
type schedState struct {
	mu      sync.Mutex
	notTill map[string]time.Time
}

// NewScheduler costruisce lo scheduler.
func NewScheduler(o SchedulerOptions) (*Scheduler, error) {
	if o.Conns == nil {
		return nil, errors.New("scheduler: Conns obbligatorio")
	}
	for _, j := range o.Jobs {
		if j.Name == "" || j.Schedule == nil || j.Run == nil || len(j.leaseName()) > 64 {
			return nil, fmt.Errorf("scheduler: job %q incompleto", j.Name)
		}
	}
	if o.Poll <= 0 {
		o.Poll = 30 * time.Second
	}
	if o.LeaseTTL <= 0 {
		o.LeaseTTL = 10 * time.Minute
	}
	if o.Concurrency <= 0 {
		o.Concurrency = 1
	}
	if o.RegistryRefresh <= 0 {
		o.RegistryRefresh = 30 * time.Second
	}
	if o.Holder == "" {
		o.Holder = instanceID()
	}
	if o.Logger == nil {
		o.Logger = slog.Default()
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	return &Scheduler{
		o:      o,
		log:    o.Logger.With("scope", "jobs"),
		now:    o.Now,
		sem:    semaphore.NewWeighted(int64(o.Concurrency)),
		states: make(map[uuid.UUID]*schedState),
	}, nil
}

// instanceID è INSTANCE_ID di lib/leaderElection.js: host:pid:casuale.
func instanceID() string {
	host, _ := os.Hostname()
	var b [4]byte
	_, _ = rand.Read(b[:])
	id := fmt.Sprintf("%s:%d:%s", host, os.Getpid(), hex.EncodeToString(b[:]))
	if len(id) > 128 {
		id = id[len(id)-128:]
	}
	return id
}

// Run serve gli istituti finché ctx non viene annullato, poi attende la fine
// dei job in corso e restituisce nil.
func (s *Scheduler) Run(ctx context.Context) error {
	if s.o.Tenants == nil {
		return errors.New("scheduler: Tenants è obbligatorio per Run")
	}
	loops := make(map[uuid.UUID]context.CancelFunc)
	var wg sync.WaitGroup
	refresh := func() {
		list, err := s.o.Tenants.ActiveInstitutes(ctx)
		if err != nil {
			if ctx.Err() == nil {
				s.log.Warn("elenco degli istituti non disponibile", "err", err)
			}
			return
		}
		active := make(map[uuid.UUID]bool, len(list))
		for _, t := range list {
			active[t.ID] = true
			if _, ok := loops[t.ID]; ok {
				continue
			}
			lctx, cancel := context.WithCancel(ctx)
			loops[t.ID] = cancel
			wg.Go(func() { s.tenantLoop(lctx, t) })
		}
		for id, cancel := range loops {
			if !active[id] {
				cancel()
				delete(loops, id)
			}
		}
	}

	names := make([]string, len(s.o.Jobs))
	for i, j := range s.o.Jobs {
		names[i] = j.Name
	}
	s.log.Info("job pianificati avviati", "jobs", names, "poll", s.o.Poll.String(),
		"leaseTTL", s.o.LeaseTTL.String(), "concurrency", s.o.Concurrency, "holder", s.o.Holder)
	refresh()
	t := time.NewTicker(s.o.RegistryRefresh)
	defer t.Stop()
	for done := false; !done; {
		select {
		case <-t.C:
			refresh()
		case <-ctx.Done():
			done = true
		}
	}
	for _, cancel := range loops {
		cancel()
	}
	wg.Wait()
	return nil
}

// tenantLoop controlla i turni di un istituto ogni Poll.
func (s *Scheduler) tenantLoop(ctx context.Context, t JobTenant) {
	for {
		s.RunOnce(ctx, t)
		timer := time.NewTimer(s.o.Poll)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}

func (s *Scheduler) state(id uuid.UUID) *schedState {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, ok := s.states[id]
	if !ok {
		st = &schedState{notTill: map[string]time.Time{}}
		s.states[id] = st
	}
	return st
}

// RunOnce esegue i job dovuti di un istituto, uno alla volta, e restituisce
// i nomi di quelli eseguiti da questo worker.
func (s *Scheduler) RunOnce(ctx context.Context, t JobTenant) []string {
	st := s.state(t.ID)
	st.mu.Lock()
	defer st.mu.Unlock()
	var ran []string
	for _, j := range s.o.Jobs {
		if ctx.Err() != nil {
			break
		}
		if s.now().Before(st.notTill[j.Name]) {
			continue
		}
		if err := s.sem.Acquire(ctx, 1); err != nil {
			break
		}
		ok, next, err := s.runJob(ctx, t, j)
		s.sem.Release(1)
		if err != nil && ctx.Err() == nil {
			s.log.Warn("turno del job non gestito", "tenant", t.ID.String(), "job", j.Name, "err", err)
			next = s.now().Add(s.o.Poll)
		}
		st.notTill[j.Name] = next
		if ok {
			ran = append(ran, j.Name)
		}
	}
	return ran
}

// dbTimeout limita le scritture del turno fatte dopo l'annullamento.
const jobsDBTimeout = 10 * time.Second

// runJob prova a prendere il turno di j e, se lo ottiene, esegue il job.
// Restituisce se l'ha eseguito e quando riprovare.
func (s *Scheduler) runJob(ctx context.Context, t JobTenant, j Job) (ran bool, next time.Time, err error) {
	loc := t.Info.TimeZone()
	db, release, err := s.o.Conns.Acquire(ctx, t.ID)
	if err != nil {
		return false, time.Time{}, err
	}
	defer release()
	q := tenantdb.New(db)
	name := j.leaseName()
	now := s.now().Truncate(time.Microsecond)
	first := j.Schedule.First(now, loc)
	if err := q.JobsLeaseInit(ctx, tenantdb.JobsLeaseInitParams{Name: name, FirstDue: &first}); err != nil {
		return false, time.Time{}, fmt.Errorf("inizializzazione del turno: %w", err)
	}
	leaseUntil := now.Add(s.o.LeaseTTL)
	_, err = q.JobsLeaseClaim(ctx, tenantdb.JobsLeaseClaimParams{
		Holder: s.o.Holder, Now: &now, LeaseUntil: &leaseUntil, Name: name,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		// Non dovuto o preso da un altro worker: si riprova alla scadenza.
		row, err := q.JobsLeaseState(ctx, name)
		if err != nil {
			return false, time.Time{}, fmt.Errorf("stato del turno: %w", err)
		}
		if row.LeaseUntil == nil {
			return false, now.Add(s.o.Poll), nil
		}
		return false, *row.LeaseUntil, nil
	}
	if err != nil {
		return false, time.Time{}, fmt.Errorf("presa del turno: %w", err)
	}

	log := s.log.With("tenant", t.ID.String(), "slug", t.Info.Slug(), "job", j.Name)
	jctx, cancel := context.WithCancel(ctx)
	defer cancel()
	jctx = tenancy.NewContext(jctx, t.Info)
	jctx = tenanturl.WithBase(jctx, s.o.Origins.ForSlug(t.Info.Slug()))

	// Rinnovo del lease mentre il job gira; perso il lease, il job si ferma.
	hbDone := make(chan struct{})
	go func() {
		defer close(hbDone)
		s.heartbeat(jctx, cancel, t.ID, name, log)
	}()

	start := s.now()
	runErr := j.Run(jctx, t, db)
	cancel()
	<-hbDone
	end := s.now().Truncate(time.Microsecond)

	reason := "done"
	next = j.Schedule.Next(start, end, loc)
	switch {
	case ctx.Err() != nil:
		// Arresto: il turno torna subito disponibile per un altro worker.
		reason, next = "shutdown", end
	case runErr != nil:
		reason = "error"
		log.Error("job fallito", "err", runErr)
	}
	fctx, fcancel := context.WithTimeout(context.WithoutCancel(ctx), jobsDBTimeout)
	defer fcancel()
	n, err := tenantdb.New(db).JobsLeaseFinish(fctx, tenantdb.JobsLeaseFinishParams{
		Now: &end, NextDue: &next, Reason: &reason, Name: name, Holder: s.o.Holder,
	})
	if err != nil {
		// Il lease scadrà da sé: il job sarà ripreso dopo LeaseTTL.
		log.Warn("rilascio del turno fallito", "err", err)
		return true, end.Add(s.o.LeaseTTL), nil
	}
	if n == 0 {
		log.Warn("turno perso durante l'esecuzione (lease scaduto e ripreso da un altro worker)")
	}
	log.Debug("job eseguito", "reason", reason, "next", next, "duration", end.Sub(start).String())
	return true, next, nil
}

// heartbeat rinnova il lease ogni LeaseTTL/3 finché ctx è vivo; se il lease
// risulta perso chiama stop.
func (s *Scheduler) heartbeat(ctx context.Context, stop context.CancelFunc, id uuid.UUID, name string, log *slog.Logger) {
	tick := time.NewTicker(s.o.LeaseTTL / 3)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		err := func() error {
			db, release, err := s.o.Conns.Acquire(ctx, id)
			if err != nil {
				return err
			}
			defer release()
			now := s.now().Truncate(time.Microsecond)
			until := now.Add(s.o.LeaseTTL)
			n, err := tenantdb.New(db).JobsLeaseRenew(ctx, tenantdb.JobsLeaseRenewParams{
				Now: &now, LeaseUntil: &until, Name: name, Holder: s.o.Holder,
			})
			if err == nil && n == 0 {
				log.Warn("lease del job perso: esecuzione interrotta")
				stop()
			}
			return err
		}()
		if err != nil && ctx.Err() == nil {
			log.Warn("rinnovo del lease fallito", "err", err)
		}
	}
}
