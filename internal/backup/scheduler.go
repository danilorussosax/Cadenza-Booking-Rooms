package backup

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"slices"
	"sync"
	"time"
	"uuid"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// Scheduler è il job dei backup pianificati, nel worker: ogni Tick guarda
// gli istituti attivi e fa il backup di quelli il cui orario (impostazioni
// dell'istituto, nel suo fuso) è passato da meno di CatchUp e non è ancora
// stato servito. È il backupScheduler della 1.x per molti istituti.
//
// A differenza del timer della 1.x, un orario mancato (worker fermo, orario
// appena spostato all'indietro) si recupera entro CatchUp. Il tentativo
// conta anche se fallisce: il successivo è il giorno dopo, come nella 1.x.
// Dopo ogni backup si verifica l'archivio (la 1.x lo fa una volta a
// settimana, con un job a parte); l'esito sta in lastRun.verify e un
// archivio che non passa la verifica rende lastRun.status "error".
//
// Equità: Concurrency backup alla volta in tutto; gli istituti in attesa
// partono per orario pianificato e, a parità, da quello servito meno di
// recente. Più worker possono girare insieme: il lock per istituto evita
// due backup dello stesso istituto, e chi lo trova occupato ci riprova al
// giro dopo.
type Scheduler struct {
	Service *Service
	// Tenants elenca gli istituti attivi con il loro fuso.
	Tenants func(ctx context.Context) ([]Tenant, error)
	// Acquire presta una connessione al database di un istituto.
	Acquire func(ctx context.Context, id uuid.UUID) (tenantdb.DBTX, func(), error)
	// Concurrency, Tick e CatchUp come in config.Backup.
	Concurrency int
	Tick        time.Duration
	CatchUp     time.Duration
	Log         *slog.Logger
}

type due struct {
	t        Tenant
	slot     time.Time
	lastDone string
}

// RunOnce fa un giro: trova gli istituti con un backup dovuto e li serve.
// Restituisce quanti backup ha tentato.
func (s *Scheduler) RunOnce(ctx context.Context) (int, error) {
	tenants, err := s.Tenants(ctx)
	if err != nil {
		return 0, err
	}
	now := s.Service.now()
	var list []due
	for _, t := range tenants {
		if ctx.Err() != nil {
			return 0, ctx.Err()
		}
		d, ok, err := s.isDue(ctx, t, now)
		if err != nil {
			s.log().WarnContext(ctx, "backup: impostazioni dell'istituto illeggibili", "istituto", t.ID, "err", err)
			continue
		}
		if ok {
			list = append(list, d)
		}
	}
	slices.SortFunc(list, func(a, b due) int {
		if c := a.slot.Compare(b.slot); c != 0 {
			return c
		}
		return cmp.Compare(a.lastDone, b.lastDone)
	})
	conc := max(s.Concurrency, 1)
	sem := make(chan struct{}, conc)
	var wg sync.WaitGroup
	n := 0
	for _, d := range list {
		select {
		case sem <- struct{}{}:
		case <-ctx.Done():
			wg.Wait()
			return n, ctx.Err()
		}
		n++
		wg.Go(func() {
			defer func() { <-sem }()
			s.run(ctx, d)
		})
	}
	wg.Wait()
	return n, nil
}

func (s *Scheduler) log() *slog.Logger {
	if s.Log != nil {
		return s.Log
	}
	return s.Service.log()
}

// isDue dice se l'istituto ha un backup dovuto.
func (s *Scheduler) isDue(ctx context.Context, t Tenant, now time.Time) (due, bool, error) {
	db, release, err := s.Acquire(ctx, t.ID)
	if err != nil {
		return due{}, false, err
	}
	st, _, err := s.Service.Settings(ctx, db)
	release()
	if err != nil {
		return due{}, false, err
	}
	if !st.AutoEnabled {
		return due{}, false, nil
	}
	slot := LastSlot(now, st.Hour, st.Minute, t.loc())
	if now.Sub(slot) > s.CatchUp {
		return due{}, false, nil
	}
	state, err := ReadState(s.Service.Dir(t))
	if err != nil {
		return due{}, false, err
	}
	if !state.LastSlot.Before(slot) {
		return due{}, false, nil
	}
	d := due{t: t, slot: slot}
	if state.LastRun != nil {
		d.lastDone = state.LastRun.FinishedAt
	}
	return d, true, nil
}

// run esegue il backup pianificato di un istituto e ne salva l'esito.
func (s *Scheduler) run(ctx context.Context, d due) {
	log := s.log().With("istituto", d.t.ID)
	start := time.Now()
	db, release, err := s.Acquire(ctx, d.t.ID)
	if err != nil {
		log.WarnContext(ctx, "backup: connessione all'istituto non disponibile", "err", err)
		return // nessun tentativo: si riprova al giro dopo
	}
	defer release()
	st, _, err := s.Service.Settings(ctx, db)
	if err != nil {
		log.WarnContext(ctx, "backup: impostazioni illeggibili", "err", err)
		return
	}
	res, err := s.Service.Create(ctx, db, d.t, CreateOptions{Keep: st.Keep()})
	if errors.Is(err, ErrLocked) {
		log.InfoContext(ctx, "backup: un altro backup dell'istituto è in corso, salto il giro")
		return
	}
	if ctx.Err() != nil {
		log.WarnContext(ctx, "backup: interrotto dall'arresto del worker")
		return // nessun tentativo registrato: si recupera al riavvio
	}
	lr := &LastRun{DurationMs: time.Since(start).Milliseconds()}
	if err != nil {
		lr.Status, lr.Error = "error", err.Error()
		log.ErrorContext(ctx, "backup: backup pianificato fallito", "err", err)
	} else {
		lr.Status, lr.File, lr.SizeBytes, lr.Kept, lr.Deleted = "ok", res.File, res.SizeBytes, res.Kept, res.Deleted
		rep, verr := s.Service.Verify(ctx, db, d.t, res.File)
		if verr != nil {
			rep = Report{Reason: "verify_error", Checks: []Check{{Name: "verify", Detail: verr.Error()}}}
		}
		lr.Verify = &rep
		if !rep.OK {
			lr.Status, lr.Error = "error", "verifica d'integrità fallita: "+rep.Reason
			log.ErrorContext(ctx, "backup: verifica d'integrità fallita", "file", res.File, "motivo", rep.Reason, "verifiche", rep.Checks)
		} else {
			log.InfoContext(ctx, "backup: completato", "file", res.File, "byte", res.SizeBytes,
				"rimossi", len(res.Deleted), "durata_ms", lr.DurationMs)
		}
		lr.DurationMs = time.Since(start).Milliseconds()
	}
	lr.FinishedAt = JSTime(s.Service.now())
	if err := WriteState(s.Service.Dir(d.t), State{LastSlot: d.slot, LastRun: lr}); err != nil {
		log.ErrorContext(ctx, "backup: stato non salvato", "err", err)
	}
}

// Run ripete RunOnce ogni Tick finché ctx non è annullato.
func (s *Scheduler) Run(ctx context.Context) error {
	tick := s.Tick
	if tick <= 0 {
		tick = time.Minute
	}
	for {
		if _, err := s.RunOnce(ctx); err != nil && ctx.Err() == nil {
			s.log().WarnContext(ctx, "backup: giro della pianificazione fallito", "err", err)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(tick):
		}
	}
}
