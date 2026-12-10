package platform

import (
	"fmt"
	"slices"
	"time"
)

// Status è lo stato del ciclo di vita di un istituto.
type Status string

// Stati del ciclo di vita, nell'ordine del provisioning.
const (
	StatusPending      Status = "pending"      // registrato, nulla di creato
	StatusProvisioning Status = "provisioning" // creazione ruolo e database
	StatusMigrating    Status = "migrating"    // migrazioni dello schema tenant
	StatusVerifying    Status = "verifying"    // controlli prima dell'apertura
	StatusActive       Status = "active"       // servito
	StatusSuspended    Status = "suspended"    // dati intatti, accesso bloccato
	StatusArchived     Status = "archived"     // terminale, dati conservati
)

// AllStatuses elenca gli stati validi (stesso insieme del vincolo SQL).
var AllStatuses = []Status{
	StatusPending, StatusProvisioning, StatusMigrating, StatusVerifying,
	StatusActive, StatusSuspended, StatusArchived,
}

// Valid dice se s è uno stato conosciuto.
func (s Status) Valid() bool { return slices.Contains(AllStatuses, s) }

// Serviceable dice se il tenant può ricevere richieste applicative.
func (s Status) Serviceable() bool { return s == StatusActive }

// transitions è la tabella delle transizioni ammesse.
//
//   - Il provisioning avanza solo in avanti: pending → provisioning →
//     migrating → verifying → active. Un errore non cambia stato: il nuovo
//     tentativo riparte dal checkpoint nello stesso stato (vedi NextStep).
//   - active ↔ suspended: la sospensione blocca l'accesso, non tocca i dati.
//   - Da ogni stato non terminale si può archiviare. archived è terminale:
//     il ripristino è un'operazione manuale, fuori dalla macchina a stati.
//   - Nessuna transizione cancella dati: la rimozione di database e ruolo
//     non è mai automatica.
var transitions = map[Status][]Status{
	StatusPending:      {StatusProvisioning, StatusArchived},
	StatusProvisioning: {StatusMigrating, StatusArchived},
	StatusMigrating:    {StatusVerifying, StatusArchived},
	StatusVerifying:    {StatusActive, StatusArchived},
	StatusActive:       {StatusSuspended, StatusArchived},
	StatusSuspended:    {StatusActive, StatusArchived},
	StatusArchived:     nil,
}

// CanTransition dice se il passaggio from → to è ammesso.
func CanTransition(from, to Status) bool {
	return slices.Contains(transitions[from], to)
}

// ValidateTransition restituisce un errore che avvolge ErrInvalidTransition
// se il passaggio from → to non è ammesso.
func ValidateTransition(from, to Status) error {
	if !to.Valid() {
		return fmt.Errorf("%w: stato di destinazione %q sconosciuto", ErrInvalidTransition, to)
	}
	if !CanTransition(from, to) {
		return fmt.Errorf("%w: %s → %s", ErrInvalidTransition, from, to)
	}
	return nil
}

// Step è un passo del provisioning. Ogni step deve essere idempotente: dopo
// un'interruzione può essere rieseguito su uno stato parzialmente applicato.
type Step string

// Step del provisioning, in ordine di esecuzione.
const (
	StepCreateRole        Step = "create_role"        // ruolo + segreto, imposta db_secret_ref
	StepCreateDatabase    Step = "create_database"    // CREATE DATABASE con owner il ruolo
	StepConfigureDatabase Step = "configure_database" // REVOKE da PUBLIC, estensioni
	StepMigrateSchema     Step = "migrate_schema"     // Goose tenant, aggiorna schema_version
	StepVerify            Step = "verify"             // controlli di salute e isolamento
)

// Steps è la sequenza ordinata degli step (stesso insieme del vincolo SQL).
var Steps = []Step{
	StepCreateRole, StepCreateDatabase, StepConfigureDatabase,
	StepMigrateSchema, StepVerify,
}

// Phase restituisce lo stato dell'istituto durante l'esecuzione dello step.
func (s Step) Phase() Status {
	switch s {
	case StepCreateRole, StepCreateDatabase, StepConfigureDatabase:
		return StatusProvisioning
	case StepMigrateSchema:
		return StatusMigrating
	case StepVerify:
		return StatusVerifying
	}
	return ""
}

// Valid dice se s è uno step conosciuto.
func (s Step) Valid() bool { return slices.Contains(Steps, s) }

// StepState è l'esito registrato di uno step.
type StepState string

// Stati di un checkpoint.
const (
	StepRunning   StepState = "running"   // avviato; se resta tale il processo si è interrotto
	StepSucceeded StepState = "succeeded" // completato, non si ripete
	StepFailed    StepState = "failed"    // fallito, si ritenta
)

// Checkpoint è l'ultimo esito di uno step per un istituto.
type Checkpoint struct {
	Step       Step
	State      StepState
	Attempt    int
	LastError  string
	StartedAt  time.Time
	FinishedAt time.Time // zero se lo step non è terminato
}

// NextStep restituisce il primo step non ancora riuscito, nell'ordine di
// Steps; ok è false se sono tutti riusciti. Uno step riuscito dopo uno non
// riuscito è un'incoerenza (checkpoint manomessi): viene segnalata con un
// errore invece di saltare passi.
func NextStep(cps []Checkpoint) (step Step, ok bool, err error) {
	done := make(map[Step]bool, len(cps))
	for _, c := range cps {
		if !c.Step.Valid() {
			return "", false, fmt.Errorf("%w: step %q sconosciuto", ErrInvalidInput, c.Step)
		}
		done[c.Step] = c.State == StepSucceeded
	}
	for i, s := range Steps {
		if done[s] {
			continue
		}
		for _, later := range Steps[i+1:] {
			if done[later] {
				return "", false, fmt.Errorf("%w: step %s riuscito prima di %s", ErrInvalidInput, later, s)
			}
		}
		return s, true, nil
	}
	return "", false, nil
}

// statusOrder dà la posizione di uno stato nella sequenza di provisioning.
func statusOrder(s Status) int {
	switch s {
	case StatusPending:
		return 0
	case StatusProvisioning:
		return 1
	case StatusMigrating:
		return 2
	case StatusVerifying:
		return 3
	case StatusActive:
		return 4
	}
	return -1
}

// PathTo restituisce le transizioni necessarie per portare un istituto in
// provisioning da from a to (escluso from). Serve a riprendere da un
// checkpoint: se lo stato è rimasto indietro rispetto allo step da eseguire
// (es. crash dopo l'ultimo step di una fase), lo si porta avanti. Non torna
// mai indietro e non attraversa stati fuori dal provisioning.
func PathTo(from, to Status) ([]Status, error) {
	a, b := statusOrder(from), statusOrder(to)
	if a < 0 || b < 0 || b < a {
		return nil, fmt.Errorf("%w: %s → %s", ErrInvalidTransition, from, to)
	}
	order := []Status{StatusPending, StatusProvisioning, StatusMigrating, StatusVerifying, StatusActive}
	return slices.Clone(order[a+1 : b+1]), nil
}
