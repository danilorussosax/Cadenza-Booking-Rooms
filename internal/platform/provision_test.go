package platform

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"uuid"
)

// fakeStore è un registro in memoria che applica le stesse regole del
// repository (macchina a stati, checkpoint idempotenti, prerequisiti di active).
type fakeStore struct {
	mu          sync.Mutex
	inst        Institute
	cps         map[Step]*Checkpoint
	transitions []Status
	finishErr   error
}

func newFakeStore(status Status) *fakeStore {
	return &fakeStore{
		inst: Institute{ID: uuid.NewV4(), Slug: "monopoli", Status: status},
		cps:  map[Step]*Checkpoint{},
	}
}

func (s *fakeStore) Get(_ context.Context, id uuid.UUID) (Institute, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if id != s.inst.ID {
		return Institute{}, ErrNotFound
	}
	return s.inst, nil
}

func (s *fakeStore) Transition(_ context.Context, id uuid.UUID, to Status, _ string) (Institute, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if id != s.inst.ID {
		return Institute{}, ErrNotFound
	}
	if err := ValidateTransition(s.inst.Status, to); err != nil {
		return Institute{}, err
	}
	if to == StatusActive && (s.inst.DBSecretRef == "" || s.inst.SchemaVersion == 0) {
		return Institute{}, fmt.Errorf("%w: prerequisiti mancanti", ErrInvalidTransition)
	}
	s.inst.Status = to
	s.transitions = append(s.transitions, to)
	return s.inst, nil
}

func (s *fakeStore) Checkpoints(context.Context, uuid.UUID) ([]Checkpoint, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Checkpoint
	for _, c := range s.cps {
		out = append(out, *c)
	}
	return out, nil
}

func (s *fakeStore) StartStep(_ context.Context, _ uuid.UUID, step Step) (Checkpoint, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.cps[step]
	if !ok {
		c = &Checkpoint{Step: step}
		s.cps[step] = c
	}
	if c.State == StepSucceeded {
		return Checkpoint{}, ErrStepCompleted
	}
	c.State, c.LastError = StepRunning, ""
	c.Attempt++
	return *c, nil
}

func (s *fakeStore) FinishStep(_ context.Context, _ uuid.UUID, step Step, stepErr error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.finishErr != nil {
		return s.finishErr
	}
	c, ok := s.cps[step]
	if !ok || c.State != StepRunning {
		return ErrInvalidTransition
	}
	if stepErr != nil {
		c.State, c.LastError = StepFailed, stepErr.Error()
	} else {
		c.State = StepSucceeded
	}
	return nil
}

// fakeRunner registra gli step eseguiti e fallisce quelli indicati.
type fakeRunner struct {
	store *fakeStore
	ran   []Step
	fail  map[Step]int // quante volte fallire ogni step
	phase map[Step]Status
}

func (r *fakeRunner) RunStep(_ context.Context, inst Institute, step Step) error {
	r.ran = append(r.ran, step)
	if r.phase == nil {
		r.phase = map[Step]Status{}
	}
	r.phase[step] = inst.Status
	if r.fail[step] > 0 {
		r.fail[step]--
		return errors.New("errore simulato")
	}
	r.store.mu.Lock()
	defer r.store.mu.Unlock()
	switch step {
	case StepCreateRole:
		r.store.inst.DBSecretRef = "secret://tenants/" + inst.ID.String()
	case StepMigrateSchema:
		r.store.inst.SchemaVersion = 1
	}
	return nil
}

func TestProvisioningCompleto(t *testing.T) {
	st := newFakeStore(StatusPending)
	rn := &fakeRunner{store: st}
	p := &Provisioner{Store: st, Runner: rn}

	inst, err := p.Run(t.Context(), st.inst.ID)
	if err != nil {
		t.Fatal(err)
	}
	if inst.Status != StatusActive {
		t.Fatalf("stato finale %s", inst.Status)
	}
	if !slices.Equal(rn.ran, Steps) {
		t.Fatalf("step eseguiti %v", rn.ran)
	}
	want := []Status{StatusProvisioning, StatusMigrating, StatusVerifying, StatusActive}
	if !slices.Equal(st.transitions, want) {
		t.Fatalf("transizioni %v", st.transitions)
	}
	// Ogni step gira nella fase giusta.
	for _, s := range Steps {
		if rn.phase[s] != s.Phase() {
			t.Errorf("step %s eseguito in %s, atteso %s", s, rn.phase[s], s.Phase())
		}
	}
	// Un secondo Run su un istituto attivo non fa nulla.
	rn.ran = nil
	if _, err := p.Run(t.Context(), st.inst.ID); err != nil || len(rn.ran) != 0 {
		t.Fatalf("secondo Run: %v, step %v", err, rn.ran)
	}
}

func TestProvisioningRiprendeDalCheckpoint(t *testing.T) {
	st := newFakeStore(StatusPending)
	rn := &fakeRunner{store: st, fail: map[Step]int{StepMigrateSchema: 1}}
	p := &Provisioner{Store: st, Runner: rn}

	inst, err := p.Run(t.Context(), st.inst.ID)
	if err == nil {
		t.Fatal("atteso errore allo step di migrazione")
	}
	if inst.Status != StatusMigrating {
		t.Fatalf("dopo l'errore lo stato deve restare migrating, è %s", inst.Status)
	}
	if c := st.cps[StepMigrateSchema]; c.State != StepFailed || c.LastError == "" || c.Attempt != 1 {
		t.Fatalf("checkpoint %+v", c)
	}

	rn.ran = nil
	inst, err = p.Run(t.Context(), st.inst.ID)
	if err != nil || inst.Status != StatusActive {
		t.Fatalf("ripresa: %v, %s", err, inst.Status)
	}
	// Riprende da migrate_schema senza ripetere gli step già riusciti.
	if !slices.Equal(rn.ran, []Step{StepMigrateSchema, StepVerify}) {
		t.Fatalf("step rieseguiti %v", rn.ran)
	}
	if st.cps[StepMigrateSchema].Attempt != 2 {
		t.Fatalf("tentativo %d", st.cps[StepMigrateSchema].Attempt)
	}
}

func TestProvisioningRiprendeDopoCrash(t *testing.T) {
	// Crash dopo l'ultimo step di provisioning: stato ancora provisioning,
	// step di configurazione riusciti, uno step rimasto running.
	st := newFakeStore(StatusProvisioning)
	st.inst.DBSecretRef = "secret://x"
	for _, s := range []Step{StepCreateRole, StepCreateDatabase, StepConfigureDatabase} {
		st.cps[s] = &Checkpoint{Step: s, State: StepSucceeded, Attempt: 1}
	}
	st.cps[StepMigrateSchema] = &Checkpoint{Step: StepMigrateSchema, State: StepRunning, Attempt: 1}
	rn := &fakeRunner{store: st}

	inst, err := (&Provisioner{Store: st, Runner: rn}).Run(t.Context(), st.inst.ID)
	if err != nil || inst.Status != StatusActive {
		t.Fatalf("Run: %v, %s", err, inst.Status)
	}
	if !slices.Equal(rn.ran, []Step{StepMigrateSchema, StepVerify}) {
		t.Fatalf("step %v", rn.ran)
	}
	if rn.phase[StepMigrateSchema] != StatusMigrating {
		t.Fatalf("lo stato non è stato portato avanti: %s", rn.phase[StepMigrateSchema])
	}
}

func TestProvisioningTentativiEsauriti(t *testing.T) {
	st := newFakeStore(StatusPending)
	rn := &fakeRunner{store: st, fail: map[Step]int{StepCreateDatabase: 100}}
	p := &Provisioner{Store: st, Runner: rn, MaxAttempts: 3}

	for range 3 {
		if _, err := p.Run(t.Context(), st.inst.ID); err == nil || errors.Is(err, ErrAttemptsExhausted) {
			t.Fatalf("errore inatteso: %v", err)
		}
	}
	_, err := p.Run(t.Context(), st.inst.ID)
	if !errors.Is(err, ErrAttemptsExhausted) {
		t.Fatalf("atteso ErrAttemptsExhausted, ottenuto %v", err)
	}
	if n := len(rn.ran); n != 1+3 { // create_role + 3 tentativi
		t.Fatalf("step eseguiti %d: %v", n, rn.ran)
	}
}

func TestProvisioningStatiNonAmmessi(t *testing.T) {
	for _, s := range []Status{StatusSuspended, StatusArchived} {
		st := newFakeStore(s)
		rn := &fakeRunner{store: st}
		_, err := (&Provisioner{Store: st, Runner: rn}).Run(t.Context(), st.inst.ID)
		if !errors.Is(err, ErrInvalidTransition) || len(rn.ran) != 0 {
			t.Errorf("%s: %v, step %v", s, err, rn.ran)
		}
	}
	st := newFakeStore(StatusPending)
	if _, err := (&Provisioner{Store: st, Runner: &fakeRunner{store: st}}).Run(t.Context(), uuid.NewV4()); !errors.Is(err, ErrNotFound) {
		t.Errorf("istituto inesistente: %v", err)
	}
}

func TestProvisioningRegistraEsitoAncheConContestoAnnullato(t *testing.T) {
	st := newFakeStore(StatusPending)
	ctx, cancel := context.WithCancel(t.Context())
	rn := &cancelRunner{cancel: cancel}
	_, err := (&Provisioner{Store: st, Runner: rn}).Run(ctx, st.inst.ID)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("errore %v", err)
	}
	if c := st.cps[StepCreateRole]; c.State != StepFailed {
		t.Fatalf("esito non registrato: %+v", c)
	}
}

type cancelRunner struct{ cancel context.CancelFunc }

func (r *cancelRunner) RunStep(ctx context.Context, _ Institute, _ Step) error {
	r.cancel()
	return ctx.Err()
}

func TestProvisioningErroreRegistrazione(t *testing.T) {
	st := newFakeStore(StatusPending)
	st.finishErr = errors.New("db giù")
	_, err := (&Provisioner{Store: st, Runner: &fakeRunner{store: st}}).Run(t.Context(), st.inst.ID)
	if err == nil || err.Error() != "db giù" {
		t.Fatalf("errore %v", err)
	}
}
