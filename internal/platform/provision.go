package platform

import (
	"context"
	"errors"
	"fmt"
	"time"
	"uuid"
)

// ErrAttemptsExhausted: uno step ha superato i tentativi ammessi e serve un
// intervento manuale (i dati parziali restano dove sono, nulla si cancella).
var ErrAttemptsExhausted = errors.New("platform: tentativi di provisioning esauriti")

// ProvisionStore è ciò che il motore di provisioning chiede al registro.
// *Repository lo implementa; i test usano un fake in memoria.
type ProvisionStore interface {
	Get(ctx context.Context, id uuid.UUID) (Institute, error)
	Transition(ctx context.Context, id uuid.UUID, to Status, reason string) (Institute, error)
	Checkpoints(ctx context.Context, id uuid.UUID) ([]Checkpoint, error)
	StartStep(ctx context.Context, id uuid.UUID, step Step) (Checkpoint, error)
	FinishStep(ctx context.Context, id uuid.UUID, step Step, stepErr error) error
}

// StepRunner esegue gli effetti di uno step (DDL, segreti, migrazioni).
// Ogni step deve essere idempotente. Lo step che crea il ruolo imposta
// db_secret_ref, quello di migrazione schema_version: il registro li richiede
// prima dell'attivazione.
type StepRunner interface {
	RunStep(ctx context.Context, inst Institute, step Step) error
}

// Provisioner porta un istituto da pending ad active eseguendo gli step in
// ordine e registrando un checkpoint per ciascuno. Un errore lascia lo stato
// com'è: rilanciare Run riparte dal primo step non riuscito.
//
// Run non va eseguito in parallelo sullo stesso istituto: chi lo invoca
// (job con chiave univoca o advisory lock) garantisce l'esclusione.
type Provisioner struct {
	Store  ProvisionStore
	Runner StepRunner
	// MaxAttempts limita i tentativi per step (0 = senza limite).
	MaxAttempts int
	// FinishTimeout è il tempo concesso per registrare l'esito di uno step
	// anche se ctx è già stato annullato (default 10s).
	FinishTimeout time.Duration
}

// Run esegue (o riprende) il provisioning dell'istituto e restituisce lo
// stato finale. Un istituto già attivo è un successo senza effetti; sospeso o
// archiviato è un errore ErrInvalidTransition.
func (p *Provisioner) Run(ctx context.Context, id uuid.UUID) (Institute, error) {
	inst, err := p.Store.Get(ctx, id)
	if err != nil {
		return Institute{}, err
	}
	switch inst.Status {
	case StatusActive:
		return inst, nil
	case StatusSuspended, StatusArchived:
		return inst, fmt.Errorf("%w: provisioning di un istituto %s", ErrInvalidTransition, inst.Status)
	}

	for {
		cps, err := p.Store.Checkpoints(ctx, id)
		if err != nil {
			return inst, err
		}
		step, more, err := NextStep(cps)
		if err != nil {
			return inst, err
		}
		target := StatusActive
		if more {
			target = step.Phase()
		}
		path, err := PathTo(inst.Status, target)
		if err != nil {
			return inst, err
		}
		for _, s := range path {
			inst, err = p.Store.Transition(ctx, id, s, "provisioning")
			if err != nil {
				return inst, err
			}
		}
		if !more {
			return inst, nil
		}

		if p.MaxAttempts > 0 {
			for _, c := range cps {
				if c.Step == step && c.Attempt >= p.MaxAttempts {
					return inst, fmt.Errorf("%w: step %s dopo %d tentativi (ultimo errore: %s)",
						ErrAttemptsExhausted, step, c.Attempt, c.LastError)
				}
			}
		}

		if _, err := p.Store.StartStep(ctx, id, step); err != nil {
			return inst, err
		}
		runErr := p.Runner.RunStep(ctx, inst, step)
		if err := p.finish(ctx, id, step, runErr); err != nil {
			return inst, errors.Join(runErr, err)
		}
		if runErr != nil {
			return inst, fmt.Errorf("platform: step %s: %w", step, runErr)
		}
		// Rilegge l'istituto: lo step può aver aggiornato secret ref o schema.
		if inst, err = p.Store.Get(ctx, id); err != nil {
			return inst, err
		}
	}
}

// finish registra l'esito anche se ctx è stato annullato durante lo step.
func (p *Provisioner) finish(ctx context.Context, id uuid.UUID, step Step, runErr error) error {
	d := p.FinishTimeout
	if d <= 0 {
		d = 10 * time.Second
	}
	fctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), d)
	defer cancel()
	return p.Store.FinishStep(fctx, id, step, runErr)
}
