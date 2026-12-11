package provisioning

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
	"uuid"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/platform"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/tenancy"
)

// Compensator annulla gli effetti del provisioning di un istituto (vedi
// Runner.Compensate).
type Compensator interface {
	Compensate(ctx context.Context, inst platform.Institute) error
}

// Default di Options.
const (
	DefaultLeaseTTL      = 2 * time.Minute
	defaultFinishTimeout = 10 * time.Second
)

// Options configura il Service.
type Options struct {
	// Holder identifica il processo nel lease; vuoto = host:pid:casuale.
	Holder string
	// LeaseTTL è la durata del lease, rinnovato ogni LeaseTTL/3 (default 2m,
	// minimo 1s). Uno step non deve bloccarsi più a lungo senza che il
	// processo resti vivo: alla scadenza un altro processo può subentrare.
	LeaseTTL time.Duration
	// Log; nil = slog.Default().
	Log *slog.Logger
}

// Service orchestra il ciclo di vita degli istituti: creazione, provisioning
// con lock nel registro, sospensione, riattivazione, moduli e abbandono.
// È sicuro per l'uso concorrente.
type Service struct {
	repo   *platform.Repository
	runner platform.StepRunner
	prov   *platform.Provisioner
	holder string
	ttl    time.Duration
	log    *slog.Logger

	// Esecuzioni in background (StartProvision).
	bg       context.Context
	cancelBg context.CancelFunc
	wg       sync.WaitGroup
}

// New crea il servizio sul registro e sull'esecutore degli step. Se runner
// implementa Compensator, Abandon può eliminare database e ruolo.
func New(repo *platform.Repository, runner platform.StepRunner, opt Options) *Service {
	if repo == nil || runner == nil {
		panic("provisioning: New senza registro o esecutore")
	}
	if opt.Holder == "" {
		opt.Holder = defaultHolder()
	}
	if opt.LeaseTTL < time.Second {
		opt.LeaseTTL = DefaultLeaseTTL
	}
	if opt.Log == nil {
		opt.Log = slog.Default()
	}
	bg, cancel := context.WithCancel(context.Background())
	return &Service{
		repo:     repo,
		runner:   runner,
		prov:     &platform.Provisioner{Store: repo, Runner: runner, FinishTimeout: defaultFinishTimeout},
		holder:   opt.Holder,
		ttl:      opt.LeaseTTL,
		log:      opt.Log,
		bg:       bg,
		cancelBg: cancel,
	}
}

func defaultHolder() string {
	host, _ := os.Hostname()
	if host == "" {
		host = "sconosciuto"
	}
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	h := host + ":" + strconv.Itoa(os.Getpid()) + ":" + hex.EncodeToString(b)
	if len(h) > 200 {
		h = h[len(h)-200:]
	}
	return h
}

// Holder restituisce l'identificativo del processo nei lease.
func (s *Service) Holder() string { return s.holder }

// Create registra un istituto in stato pending, senza avviare il
// provisioning. Lo slug deve essere valido anche come sottodominio (niente
// admin, www, api); i moduli, se indicati, devono essere chiavi del catalogo
// (nil = tutto il catalogo).
func (s *Service) Create(ctx context.Context, n platform.NewInstitute) (platform.Institute, error) {
	if err := tenancy.ValidateSlug(n.Slug); err != nil {
		return platform.Institute{}, fmt.Errorf("%w: %w", platform.ErrInvalidInput, err)
	}
	if n.Modules != nil {
		mods, err := platform.ValidateCatalogModules(n.Modules)
		if err != nil {
			return platform.Institute{}, err
		}
		n.Modules = mods
	}
	inst, err := s.repo.Create(ctx, n)
	if err != nil {
		return platform.Institute{}, err
	}
	s.log.Info("istituto registrato", "istituto", inst.ID, "slug", inst.Slug)
	return inst, nil
}

// precheck decide se il provisioning ha senso: un istituto attivo è già
// pronto (done), uno sospeso o archiviato non si provisiona.
func (s *Service) precheck(ctx context.Context, id uuid.UUID) (inst platform.Institute, done bool, err error) {
	inst, err = s.repo.Get(ctx, id)
	if err != nil {
		return inst, false, err
	}
	switch inst.Status {
	case platform.StatusActive:
		return inst, true, nil
	case platform.StatusSuspended, platform.StatusArchived:
		return inst, false, fmt.Errorf("%w: provisioning di un istituto %s", platform.ErrInvalidTransition, inst.Status)
	}
	return inst, false, nil
}

// Provision esegue (o riprende) il provisioning e attende la fine. Se un
// altro processo lo sta già eseguendo restituisce platform.ErrProvisioningBusy
// senza fare nulla. Un istituto già attivo è un successo senza effetti.
func (s *Service) Provision(ctx context.Context, id uuid.UUID) (platform.Institute, error) {
	inst, done, err := s.precheck(ctx, id)
	if err != nil || done {
		return inst, err
	}
	if _, err := s.repo.AcquireProvisioning(ctx, id, s.holder, s.ttl); err != nil {
		return inst, err
	}
	return s.runLocked(ctx, id)
}

// StartProvision prende il lock subito (così l'errore ErrProvisioningBusy
// arriva al chiamante) ed esegue il provisioning in background. Restituisce
// l'esecuzione appena avviata; per un istituto già attivo restituisce
// started = false e nessun errore.
func (s *Service) StartProvision(ctx context.Context, id uuid.UUID) (run platform.ProvisioningRun, started bool, err error) {
	_, done, err := s.precheck(ctx, id)
	if err != nil || done {
		return run, false, err
	}
	if err := s.bg.Err(); err != nil {
		return run, false, errors.New("provisioning: servizio in chiusura")
	}
	run, err = s.repo.AcquireProvisioning(ctx, id, s.holder, s.ttl)
	if err != nil {
		return run, false, err
	}
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		if _, err := s.runLocked(s.bg, id); err != nil {
			s.log.Warn("provisioning non completato", "istituto", id, "err", err)
		}
	}()
	return run, true, nil
}

// runLocked esegue il provisioning con il lease già preso: lo rinnova mentre
// lavora (se lo perde annulla il lavoro) e alla fine registra l'esito.
func (s *Service) runLocked(ctx context.Context, id uuid.UUID) (platform.Institute, error) {
	runCtx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	hbDone := make(chan struct{})
	go func() {
		defer close(hbDone)
		t := time.NewTicker(s.ttl / 3)
		defer t.Stop()
		for {
			select {
			case <-runCtx.Done():
				return
			case <-t.C:
				if err := s.repo.RenewProvisioning(runCtx, id, s.holder, s.ttl); err != nil {
					if errors.Is(err, platform.ErrLeaseLost) {
						cancel(err)
						return
					}
					// Errore transitorio: si riprova al prossimo giro, il
					// lease dura ancora almeno 2/3 del TTL.
					s.log.Warn("rinnovo lease di provisioning fallito", "istituto", id, "err", err)
				}
			}
		}
	}()

	inst, runErr := s.prov.Run(runCtx, id)
	if cause := context.Cause(runCtx); runErr != nil && errors.Is(cause, platform.ErrLeaseLost) {
		runErr = errors.Join(runErr, cause)
	}
	cancel(nil)
	<-hbDone

	// L'esito si registra anche se ctx è stato annullato.
	fctx, fcancel := context.WithTimeout(context.WithoutCancel(ctx), defaultFinishTimeout)
	defer fcancel()
	var relErr error
	if runErr == nil && inst.Status == platform.StatusActive {
		relErr = s.repo.ReleaseProvisioning(fctx, id, s.holder, platform.RunSucceeded, "", nil)
		s.log.Info("istituto attivo", "istituto", id)
	} else {
		if runErr == nil {
			runErr = fmt.Errorf("provisioning: terminato nello stato %s", inst.Status)
		}
		relErr = s.repo.ReleaseProvisioning(fctx, id, s.holder, platform.RunFailed, s.failedStep(fctx, id), runErr)
	}
	if relErr != nil && !errors.Is(relErr, platform.ErrLeaseLost) {
		return inst, errors.Join(runErr, fmt.Errorf("provisioning: registrazione esito: %w", relErr))
	}
	return inst, runErr
}

// failedStep è lo step fermo (fallito o interrotto), "" se nessuno.
func (s *Service) failedStep(ctx context.Context, id uuid.UUID) platform.Step {
	cps, err := s.repo.Checkpoints(ctx, id)
	if err != nil {
		return ""
	}
	for _, step := range platform.Steps {
		for _, c := range cps {
			if c.Step == step && c.State != platform.StepSucceeded {
				return step
			}
		}
	}
	return ""
}

// List elenca gli istituti del registro (vedi platform.ListOptions).
func (s *Service) List(ctx context.Context, opt platform.ListOptions) ([]platform.Institute, error) {
	return s.repo.List(ctx, opt)
}

// Report è lo stato di provisioning di un istituto.
type Report struct {
	Institute   platform.Institute
	Run         *platform.ProvisioningRun // nil se mai eseguito
	Checkpoints []platform.Checkpoint     // nell'ordine di platform.Steps
}

// Status legge istituto, ultima esecuzione e checkpoint.
func (s *Service) Status(ctx context.Context, id uuid.UUID) (Report, error) {
	inst, err := s.repo.Get(ctx, id)
	if err != nil {
		return Report{}, err
	}
	rep := Report{Institute: inst, Checkpoints: []platform.Checkpoint{}}
	if run, ok, err := s.repo.ProvisioningRun(ctx, id); err != nil {
		return Report{}, err
	} else if ok {
		rep.Run = &run
	}
	cps, err := s.repo.Checkpoints(ctx, id)
	if err != nil {
		return Report{}, err
	}
	for _, step := range platform.Steps {
		for _, c := range cps {
			if c.Step == step {
				rep.Checkpoints = append(rep.Checkpoints, c)
			}
		}
	}
	return rep, nil
}

// Suspend sospende un istituto attivo: i dati restano, il tenant resolver
// smette di servirlo (Status.Serviceable).
func (s *Service) Suspend(ctx context.Context, id uuid.UUID, reason string) (platform.Institute, error) {
	inst, err := s.repo.Get(ctx, id)
	if err != nil {
		return inst, err
	}
	if inst.Status != platform.StatusActive {
		return inst, fmt.Errorf("%w: sospensione di un istituto %s", platform.ErrInvalidTransition, inst.Status)
	}
	return s.repo.Transition(ctx, id, platform.StatusSuspended, reasonOr(reason, "sospensione"))
}

// Resume riattiva un istituto sospeso. Non serve a completare un
// provisioning: per quello c'è Provision.
func (s *Service) Resume(ctx context.Context, id uuid.UUID, reason string) (platform.Institute, error) {
	inst, err := s.repo.Get(ctx, id)
	if err != nil {
		return inst, err
	}
	if inst.Status != platform.StatusSuspended {
		return inst, fmt.Errorf("%w: riattivazione di un istituto %s", platform.ErrInvalidTransition, inst.Status)
	}
	return s.repo.Transition(ctx, id, platform.StatusActive, reasonOr(reason, "riattivazione"))
}

// SetModules assegna i moduli acquistati: solo chiavi del catalogo.
func (s *Service) SetModules(ctx context.Context, id uuid.UUID, modules []string, reason string) (platform.Institute, error) {
	if modules == nil {
		modules = []string{}
	}
	mods, err := platform.ValidateCatalogModules(modules)
	if err != nil {
		return platform.Institute{}, err
	}
	return s.repo.SetModules(ctx, id, mods, reasonOr(reason, "assegnazione moduli"))
}

// ErrNotCompensable: l'istituto è stato attivo (può avere dati) o il
// servizio non sa compensare: Abandon rifiuta.
var ErrNotCompensable = errors.New("provisioning: compensazione non ammessa")

// Abandon abbandona il provisioning di un istituto mai stato attivo: con il
// lock preso, elimina database e ruolo (compensazioni, in ordine inverso) e
// archivia. Se la compensazione fallisce l'istituto resta com'è, con
// l'esecuzione «failed», e Abandon si può ripetere.
func (s *Service) Abandon(ctx context.Context, id uuid.UUID, reason string) (platform.Institute, error) {
	comp, ok := s.runner.(Compensator)
	if !ok {
		return platform.Institute{}, fmt.Errorf("%w: esecutore senza compensazioni", ErrNotCompensable)
	}
	inst, err := s.repo.Get(ctx, id)
	if err != nil {
		return inst, err
	}
	switch inst.Status {
	case platform.StatusActive, platform.StatusSuspended:
		return inst, fmt.Errorf("%w: istituto %s", ErrNotCompensable, inst.Status)
	case platform.StatusArchived:
		return inst, fmt.Errorf("%w: istituto già archiviato", platform.ErrInvalidTransition)
	}
	ever, err := s.repo.EverActive(ctx, id)
	if err != nil {
		return inst, err
	}
	if ever {
		return inst, fmt.Errorf("%w: l'istituto è stato attivo", ErrNotCompensable)
	}
	if _, err := s.repo.AcquireProvisioning(ctx, id, s.holder, s.ttl); err != nil {
		return inst, err
	}
	fctx, fcancel := context.WithTimeout(context.WithoutCancel(ctx), defaultFinishTimeout)
	defer fcancel()
	if err := comp.Compensate(ctx, inst); err != nil {
		_ = s.repo.ReleaseProvisioning(fctx, id, s.holder, platform.RunFailed, "", err)
		return inst, err
	}
	archived, err := s.repo.Transition(ctx, id, platform.StatusArchived, reasonOr(reason, "provisioning abbandonato"))
	if err != nil {
		_ = s.repo.ReleaseProvisioning(fctx, id, s.holder, platform.RunFailed, "", err)
		return inst, err
	}
	if err := s.repo.ReleaseProvisioning(fctx, id, s.holder, platform.RunAborted, "", nil); err != nil {
		return archived, err
	}
	return archived, nil
}

// Close attende le esecuzioni in background fino alla scadenza di ctx, poi le
// annulla (lo step in corso risulterà fallito e si potrà riprendere) e
// attende che registrino l'esito.
func (s *Service) Close(ctx context.Context) error {
	done := make(chan struct{})
	go func() {
		s.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
		s.cancelBg()
		return nil
	case <-ctx.Done():
		s.cancelBg()
		<-done
		return ctx.Err()
	}
}

func reasonOr(reason, def string) string {
	if reason == "" {
		return def
	}
	if len(reason) > 500 {
		reason = reason[:500]
	}
	// Il registro rifiuta NUL e UTF-8 non valido (anche da un taglio a metà rune).
	return strings.ToValidUTF8(strings.ReplaceAll(reason, "\x00", ""), "")
}
