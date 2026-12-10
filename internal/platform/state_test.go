package platform

import (
	"errors"
	"slices"
	"testing"
)

func TestTransizioniAmmesse(t *testing.T) {
	ammesse := map[[2]Status]bool{
		{StatusPending, StatusProvisioning}:   true,
		{StatusProvisioning, StatusMigrating}: true,
		{StatusMigrating, StatusVerifying}:    true,
		{StatusVerifying, StatusActive}:       true,
		{StatusActive, StatusSuspended}:       true,
		{StatusSuspended, StatusActive}:       true,
		{StatusPending, StatusArchived}:       true,
		{StatusProvisioning, StatusArchived}:  true,
		{StatusMigrating, StatusArchived}:     true,
		{StatusVerifying, StatusArchived}:     true,
		{StatusActive, StatusArchived}:        true,
		{StatusSuspended, StatusArchived}:     true,
	}
	// Matrice completa: tutto ciò che non è elencato è vietato, compresi i
	// passaggi su sé stessi, i salti di fase e l'uscita da archived.
	for _, from := range AllStatuses {
		for _, to := range AllStatuses {
			want := ammesse[[2]Status{from, to}]
			if got := CanTransition(from, to); got != want {
				t.Errorf("CanTransition(%s, %s) = %v, atteso %v", from, to, got, want)
			}
			err := ValidateTransition(from, to)
			if want && err != nil {
				t.Errorf("ValidateTransition(%s, %s) = %v", from, to, err)
			}
			if !want && !errors.Is(err, ErrInvalidTransition) {
				t.Errorf("ValidateTransition(%s, %s) = %v, atteso ErrInvalidTransition", from, to, err)
			}
		}
	}
	if err := ValidateTransition(StatusActive, "deleted"); !errors.Is(err, ErrInvalidTransition) {
		t.Errorf("stato sconosciuto accettato: %v", err)
	}
	if CanTransition("", StatusPending) || CanTransition("boh", StatusActive) {
		t.Error("transizione da stato sconosciuto accettata")
	}
}

func TestStatoArchiviatoTerminale(t *testing.T) {
	for _, to := range AllStatuses {
		if CanTransition(StatusArchived, to) {
			t.Errorf("archived → %s non deve essere ammessa", to)
		}
	}
}

func TestStepFasi(t *testing.T) {
	for _, s := range Steps {
		if !s.Phase().Valid() {
			t.Errorf("step %s senza fase", s)
		}
	}
	if Step("drop_database").Valid() || Step("drop_database").Phase() != "" {
		t.Error("step sconosciuto considerato valido")
	}
	// Le fasi seguono l'ordine del provisioning.
	prev := -1
	for _, s := range Steps {
		o := statusOrder(s.Phase())
		if o < prev {
			t.Errorf("step %s fuori ordine", s)
		}
		prev = o
	}
}

func cp(step Step, state StepState) Checkpoint {
	return Checkpoint{Step: step, State: state, Attempt: 1}
}

func TestNextStep(t *testing.T) {
	tests := []struct {
		name string
		cps  []Checkpoint
		want Step
		more bool
		err  bool
	}{
		{name: "nessun checkpoint", want: StepCreateRole, more: true},
		{name: "primo riuscito", cps: []Checkpoint{cp(StepCreateRole, StepSucceeded)}, want: StepCreateDatabase, more: true},
		{name: "fallito si ritenta", cps: []Checkpoint{
			cp(StepCreateRole, StepSucceeded), cp(StepCreateDatabase, StepFailed),
		}, want: StepCreateDatabase, more: true},
		{name: "running interrotto si ritenta", cps: []Checkpoint{
			cp(StepCreateRole, StepRunning),
		}, want: StepCreateRole, more: true},
		{name: "ordine dei checkpoint irrilevante", cps: []Checkpoint{
			cp(StepCreateDatabase, StepSucceeded), cp(StepCreateRole, StepSucceeded),
			cp(StepConfigureDatabase, StepSucceeded),
		}, want: StepMigrateSchema, more: true},
		{name: "tutti riusciti", cps: []Checkpoint{
			cp(StepCreateRole, StepSucceeded), cp(StepCreateDatabase, StepSucceeded),
			cp(StepConfigureDatabase, StepSucceeded), cp(StepMigrateSchema, StepSucceeded),
			cp(StepVerify, StepSucceeded),
		}, more: false},
		{name: "buco nella sequenza", cps: []Checkpoint{
			cp(StepCreateRole, StepSucceeded), cp(StepMigrateSchema, StepSucceeded),
		}, err: true},
		{name: "step sconosciuto", cps: []Checkpoint{cp("drop_everything", StepSucceeded)}, err: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, more, err := NextStep(tt.cps)
			if tt.err {
				if err == nil {
					t.Fatalf("atteso errore, ottenuto %s", got)
				}
				return
			}
			if err != nil || got != tt.want || more != tt.more {
				t.Fatalf("NextStep = %q, %v, %v; atteso %q, %v", got, more, err, tt.want, tt.more)
			}
		})
	}
}

func TestPathTo(t *testing.T) {
	got, err := PathTo(StatusPending, StatusMigrating)
	if err != nil || !slices.Equal(got, []Status{StatusProvisioning, StatusMigrating}) {
		t.Fatalf("PathTo(pending, migrating) = %v, %v", got, err)
	}
	got, err = PathTo(StatusVerifying, StatusVerifying)
	if err != nil || len(got) != 0 {
		t.Fatalf("PathTo(stesso stato) = %v, %v", got, err)
	}
	// Ogni passo del percorso è una transizione ammessa.
	got, _ = PathTo(StatusPending, StatusActive)
	from := StatusPending
	for _, s := range got {
		if !CanTransition(from, s) {
			t.Errorf("percorso con transizione vietata %s → %s", from, s)
		}
		from = s
	}
	for _, bad := range [][2]Status{
		{StatusMigrating, StatusProvisioning}, // all'indietro
		{StatusSuspended, StatusActive},       // fuori dal provisioning
		{StatusPending, StatusArchived},
		{StatusArchived, StatusActive},
	} {
		if _, err := PathTo(bad[0], bad[1]); !errors.Is(err, ErrInvalidTransition) {
			t.Errorf("PathTo(%s, %s) = %v, atteso ErrInvalidTransition", bad[0], bad[1], err)
		}
	}
}
