package provisioning_test

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"uuid"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/platform"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/provisioning"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/provisioning/provisioningtest"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/tenancy"
)

var (
	errSimulato = errors.New("guasto simulato")
	quiet       = slog.New(slog.DiscardHandler)
)

// faultRunner avvolge l'esecutore reale e fa fallire uno step una volta,
// prima o dopo averne applicato gli effetti (dopo = processo che cade fra
// l'effetto e il checkpoint).
type faultRunner struct {
	inner  platform.StepRunner
	step   platform.Step
	after  bool
	failed atomic.Bool
}

func (f *faultRunner) RunStep(ctx context.Context, inst platform.Institute, step platform.Step) error {
	if step == f.step && !f.after && f.failed.CompareAndSwap(false, true) {
		return errSimulato
	}
	if err := f.inner.RunStep(ctx, inst, step); err != nil {
		return err
	}
	if step == f.step && f.after && f.failed.CompareAndSwap(false, true) {
		return errSimulato
	}
	return nil
}

func (f *faultRunner) Compensate(ctx context.Context, inst platform.Institute) error {
	return f.inner.(provisioning.Compensator).Compensate(ctx, inst)
}

// gateRunner blocca il primo step finché gate non si chiude.
type gateRunner struct {
	inner   platform.StepRunner
	entered chan struct{}
	gate    chan struct{}
	once    sync.Once
	calls   atomic.Int32
}

func (g *gateRunner) RunStep(ctx context.Context, inst platform.Institute, step platform.Step) error {
	g.calls.Add(1)
	if step == platform.StepCreateRole {
		g.once.Do(func() { close(g.entered) })
		select {
		case <-g.gate:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return g.inner.RunStep(ctx, inst, step)
}

func newService(env *provisioningtest.Env, runner platform.StepRunner, holder string) *provisioning.Service {
	return provisioning.New(env.Repo, runner, provisioning.Options{Holder: holder, LeaseTTL: 3 * time.Second, Log: quiet})
}

func create(t *testing.T, svc *provisioning.Service, slug string) platform.Institute {
	t.Helper()
	inst, err := svc.Create(t.Context(), platform.NewInstitute{Slug: slug, CanonicalHost: slug + ".cadenza.test"})
	if err != nil {
		t.Fatal(err)
	}
	return inst
}

// assertActive controlla registro, checkpoint ed effetti reali sul cluster.
func assertActive(t *testing.T, env *provisioningtest.Env, svc *provisioning.Service, id uuid.UUID) {
	t.Helper()
	rep, err := svc.Status(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	inst := rep.Institute
	want, err := provisioning.LatestTenantVersion()
	if err != nil {
		t.Fatal(err)
	}
	if inst.Status != platform.StatusActive || inst.SchemaVersion != want || inst.DBSecretRef == "" {
		t.Fatalf("istituto non attivo: %+v", inst)
	}
	if rep.Run == nil || rep.Run.State != platform.RunSucceeded || rep.Run.Holder != "" || rep.Run.LastError != "" {
		t.Fatalf("esecuzione: %+v", rep.Run)
	}
	if len(rep.Checkpoints) != len(platform.Steps) {
		t.Fatalf("checkpoint: %+v", rep.Checkpoints)
	}
	for i, c := range rep.Checkpoints {
		if c.Step != platform.Steps[i] || c.State != platform.StepSucceeded {
			t.Fatalf("checkpoint %d: %+v", i, c)
		}
	}
	names, _ := inst.DDLNames()
	if !env.DatabaseExists(t, names.Database) || !env.RoleExists(t, names.Role) {
		t.Fatal("database o ruolo assenti")
	}
	pool := env.TenantPool(t, inst)
	var tables int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM information_schema.tables
		WHERE table_schema = 'public' AND table_type = 'BASE TABLE' AND table_name <> 'goose_db_version'`).Scan(&tables); err != nil {
		t.Fatal(err)
	}
	if tables != 48 {
		t.Fatalf("tabelle del tenant = %d (attese 48: 45 della 1.x + 3 dei ruoli)", tables)
	}
}

func TestIntegrazioneProvisioningCompleto(t *testing.T) {
	env := provisioningtest.New(t)
	svc := newService(env, env.Runner, "processo-a")
	inst := create(t, svc, "monopoli")
	if inst.Status != platform.StatusPending || !slices.Equal(inst.Modules, []string{"monte_ore", "prestiti"}) {
		t.Fatalf("istituto appena creato: %+v", inst)
	}
	got, err := svc.Provision(t.Context(), inst.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != platform.StatusActive {
		t.Fatalf("stato finale %s", got.Status)
	}
	assertActive(t, env, svc, inst.ID)

	// Le transizioni sono passate per tutta la macchina a stati.
	rows, err := env.Registry.Query(t.Context(), `SELECT from_status || '>' || to_status
		FROM institute_status_events WHERE institute_id = $1 ORDER BY id`, inst.ID.String())
	if err != nil {
		t.Fatal(err)
	}
	var path []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		path = append(path, s)
	}
	rows.Close()
	wantPath := []string{"pending>provisioning", "provisioning>migrating", "migrating>verifying", "verifying>active"}
	if !slices.Equal(path, wantPath) {
		t.Fatalf("transizioni %v, attese %v", path, wantPath)
	}

	// Un secondo provisioning di un istituto attivo non fa nulla.
	if again, err := svc.Provision(t.Context(), inst.ID); err != nil || again.Status != platform.StatusActive {
		t.Fatalf("secondo Provision: %v, %v", again.Status, err)
	}
	if rep, _ := svc.Status(t.Context(), inst.ID); rep.Run.Runs != 1 {
		t.Fatalf("esecuzioni = %d, attesa 1", rep.Run.Runs)
	}
	// Slug riservato e moduli fuori catalogo rifiutati.
	if _, err := svc.Create(t.Context(), platform.NewInstitute{Slug: "admin", CanonicalHost: "admin.cadenza.test"}); !errors.Is(err, platform.ErrInvalidInput) {
		t.Fatalf("slug riservato: %v", err)
	}
	if _, err := svc.Create(t.Context(), platform.NewInstitute{Slug: "bari", CanonicalHost: "bari.cadenza.test",
		Modules: []string{"monteOre"}}); !errors.Is(err, platform.ErrInvalidInput) {
		t.Fatalf("modulo 1.x: %v", err)
	}
}

// Un errore simulato a ogni step, prima e dopo gli effetti: l'istituto resta
// nella fase dello step con l'esecuzione «failed» e la causa; il nuovo
// tentativo riparte dal checkpoint e arriva ad active.
func TestIntegrazioneRipresaDopoErrore(t *testing.T) {
	env := provisioningtest.New(t)
	for i, step := range platform.Steps {
		for _, after := range []bool{false, true} {
			name := fmt.Sprintf("%s/prima", step)
			if after {
				name = fmt.Sprintf("%s/dopo", step)
			}
			t.Run(name, func(t *testing.T) {
				fr := &faultRunner{inner: env.Runner, step: step, after: after}
				svc := newService(env, fr, "processo-guasto")
				slug := fmt.Sprintf("ripresa-%d-%t", i, after)
				inst := create(t, svc, slug)

				_, err := svc.Provision(t.Context(), inst.ID)
				if !errors.Is(err, errSimulato) {
					t.Fatalf("primo tentativo: %v", err)
				}
				rep, err := svc.Status(t.Context(), inst.ID)
				if err != nil {
					t.Fatal(err)
				}
				if rep.Institute.Status != step.Phase() {
					t.Fatalf("stato %s, atteso %s", rep.Institute.Status, step.Phase())
				}
				if rep.Run == nil || rep.Run.State != platform.RunFailed || rep.Run.FailedStep != step ||
					!strings.Contains(rep.Run.LastError, errSimulato.Error()) || rep.Run.Holder != "" {
					t.Fatalf("esecuzione: %+v", rep.Run)
				}
				for _, c := range rep.Checkpoints {
					if c.Step == step && (c.State != platform.StepFailed || c.Attempt != 1) {
						t.Fatalf("checkpoint %+v", c)
					}
				}

				if _, err := svc.Provision(t.Context(), inst.ID); err != nil {
					t.Fatalf("ripresa: %v", err)
				}
				assertActive(t, env, svc, inst.ID)
				rep, _ = svc.Status(t.Context(), inst.ID)
				for _, c := range rep.Checkpoints {
					wantAttempt := 1
					if c.Step == step {
						wantAttempt = 2
					}
					if c.Attempt != wantAttempt {
						t.Fatalf("step %s: tentativi %d, attesi %d", c.Step, c.Attempt, wantAttempt)
					}
				}
				if rep.Run.Runs != 2 {
					t.Fatalf("esecuzioni %d", rep.Run.Runs)
				}
			})
		}
	}
}

// Più processi (servizi con holder e pool distinti) avviano insieme il
// provisioning dello stesso istituto: uno solo procede, gli altri ricevono
// ErrProvisioningBusy senza eseguire step.
func TestIntegrazioneProvisioningConcorrente(t *testing.T) {
	env := provisioningtest.New(t)
	gr := &gateRunner{inner: env.Runner, entered: make(chan struct{}), gate: make(chan struct{})}
	primo := newService(env, gr, "processo-1")
	inst := create(t, primo, "concorrente")

	run, started, err := primo.StartProvision(t.Context(), inst.ID)
	if err != nil || !started || run.State != platform.RunRunning || run.Holder != "processo-1" {
		t.Fatalf("StartProvision: %+v %v %v", run, started, err)
	}
	<-gr.entered

	const altri = 8
	var (
		wg   sync.WaitGroup
		busy atomic.Int32
	)
	for i := range altri {
		wg.Add(1)
		go func() {
			defer wg.Done()
			other := newService(env, env.Runner, fmt.Sprintf("processo-%d", i+2))
			var err error
			if i%2 == 0 {
				_, err = other.Provision(context.Background(), inst.ID)
			} else {
				_, _, err = other.StartProvision(context.Background(), inst.ID)
			}
			if errors.Is(err, platform.ErrProvisioningBusy) {
				busy.Add(1)
			} else {
				t.Errorf("processo %d: %v", i+2, err)
			}
		}()
	}
	wg.Wait()
	if busy.Load() != altri {
		t.Fatalf("rifiutati %d su %d", busy.Load(), altri)
	}
	close(gr.gate)
	if err := primo.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	assertActive(t, env, primo, inst.ID)
	if n := gr.calls.Load(); n != int32(len(platform.Steps)) {
		t.Fatalf("step eseguiti %d, attesi %d", n, len(platform.Steps))
	}
}

// Un processo morto lascia il lease: alla scadenza un altro subentra e
// riprende dal checkpoint.
func TestIntegrazioneLeaseScaduto(t *testing.T) {
	env := provisioningtest.New(t)
	svc := newService(env, env.Runner, "superstite")
	inst := create(t, svc, "lease")
	if _, err := env.Repo.AcquireProvisioning(t.Context(), inst.ID, "morto", time.Minute); err != nil {
		t.Fatal(err)
	}
	if _, err := env.Repo.StartStep(t.Context(), inst.ID, platform.StepCreateRole); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Provision(t.Context(), inst.ID); !errors.Is(err, platform.ErrProvisioningBusy) {
		t.Fatalf("lease valido: %v", err)
	}
	if _, err := env.Registry.Exec(t.Context(), `UPDATE provisioning_runs
		SET lease_expires_at = now() - interval '1 second' WHERE institute_id = $1`, inst.ID.String()); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Provision(t.Context(), inst.ID); err != nil {
		t.Fatalf("dopo la scadenza: %v", err)
	}
	assertActive(t, env, svc, inst.ID)
	// Il processo morto, se torna, non può chiudere l'esecuzione altrui.
	if err := env.Repo.ReleaseProvisioning(t.Context(), inst.ID, "morto", platform.RunSucceeded, "", nil); !errors.Is(err, platform.ErrLeaseLost) {
		t.Fatalf("rilascio del processo morto: %v", err)
	}
}

func TestIntegrazioneSospensione(t *testing.T) {
	env := provisioningtest.New(t)
	svc := newService(env, env.Runner, "processo")
	inst := create(t, svc, "sospeso")
	ctx := t.Context()

	if _, err := svc.Suspend(ctx, inst.ID, ""); !errors.Is(err, platform.ErrInvalidTransition) {
		t.Fatalf("sospensione di un pending: %v", err)
	}
	if _, err := svc.Provision(ctx, inst.ID); err != nil {
		t.Fatal(err)
	}
	reg := platform.NewTenancyRegistry(env.Repo)
	if tn, err := reg.LookupByHost(ctx, inst.CanonicalHost); err != nil || !tn.Active() {
		t.Fatalf("tenant attivo: %v %v", tn, err)
	}

	got, err := svc.Suspend(ctx, inst.ID, "fattura non pagata")
	if err != nil || got.Status != platform.StatusSuspended || got.Status.Serviceable() {
		t.Fatalf("Suspend: %+v %v", got, err)
	}
	tn, err := reg.LookupByHost(ctx, inst.CanonicalHost)
	if err != nil || tn.Active() || tn.Status() != tenancy.StatusSuspended {
		t.Fatalf("tenant sospeso: %v %v", tn, err)
	}
	// Sospeso: nessun provisioning, nessuna seconda sospensione.
	if _, err := svc.Provision(ctx, inst.ID); !errors.Is(err, platform.ErrInvalidTransition) {
		t.Fatalf("Provision su sospeso: %v", err)
	}
	if _, err := svc.Suspend(ctx, inst.ID, ""); !errors.Is(err, platform.ErrInvalidTransition) {
		t.Fatalf("doppia sospensione: %v", err)
	}
	// I dati restano: il database esiste ancora.
	if !env.DatabaseExists(t, inst.DBName) {
		t.Fatal("la sospensione non deve toccare il database")
	}
	if got, err := svc.Resume(ctx, inst.ID, ""); err != nil || got.Status != platform.StatusActive {
		t.Fatalf("Resume: %+v %v", got, err)
	}
	if _, err := svc.Resume(ctx, inst.ID, ""); !errors.Is(err, platform.ErrInvalidTransition) {
		t.Fatalf("Resume di un attivo: %v", err)
	}
	// Un istituto stato attivo non si abbandona.
	if _, err := svc.Abandon(ctx, inst.ID, ""); !errors.Is(err, provisioning.ErrNotCompensable) {
		t.Fatalf("Abandon di un attivo: %v", err)
	}
}

// Abandon compensa un provisioning fermo: database e ruolo spariscono,
// l'istituto è archiviato e l'esecuzione «aborted».
func TestIntegrazioneAbbandono(t *testing.T) {
	env := provisioningtest.New(t)
	fr := &faultRunner{inner: env.Runner, step: platform.StepMigrateSchema}
	svc := newService(env, fr, "processo")
	inst := create(t, svc, "abbandonato")
	if _, err := svc.Provision(t.Context(), inst.ID); !errors.Is(err, errSimulato) {
		t.Fatal(err)
	}
	names, _ := inst.DDLNames()
	if !env.DatabaseExists(t, names.Database) || !env.RoleExists(t, names.Role) {
		t.Fatal("database e ruolo dovrebbero esistere")
	}
	got, err := svc.Abandon(t.Context(), inst.ID, "cliente ritirato")
	if err != nil || got.Status != platform.StatusArchived {
		t.Fatalf("Abandon: %+v %v", got, err)
	}
	if env.DatabaseExists(t, names.Database) || env.RoleExists(t, names.Role) {
		t.Fatal("compensazione incompleta")
	}
	rep, _ := svc.Status(t.Context(), inst.ID)
	if rep.Run.State != platform.RunAborted {
		t.Fatalf("esecuzione: %+v", rep.Run)
	}
	if _, err := svc.Provision(t.Context(), inst.ID); !errors.Is(err, platform.ErrInvalidTransition) {
		t.Fatalf("Provision di un archiviato: %v", err)
	}
	if _, err := svc.SetModules(t.Context(), inst.ID, []string{"prestiti"}, ""); !errors.Is(err, platform.ErrInvalidTransition) {
		t.Fatalf("moduli di un archiviato: %v", err)
	}
}

// Matrice entitlement del registro × flag dell'istituto nel suo database,
// letti come li leggeranno le guardie (registro → tenancy.Tenant, flag con le
// query di tenantdb).
func TestIntegrazioneEntitlementPerFlag(t *testing.T) {
	env := provisioningtest.New(t)
	svc := newService(env, env.Runner, "processo")
	inst := create(t, svc, "entitlement")
	ctx := t.Context()
	inst, err := svc.Provision(ctx, inst.ID)
	if err != nil {
		t.Fatal(err)
	}
	pool := env.TenantPool(t, inst)
	if _, err := pool.Exec(ctx, `INSERT INTO institutes (name, "createdAt", "updatedAt") VALUES ('Conservatorio', now(), now())`); err != nil {
		t.Fatal(err)
	}
	q := tenantdb.New(pool)
	reg := platform.NewTenancyRegistry(env.Repo)

	for _, mods := range [][]string{{}, {"monte_ore"}, {"prestiti"}, {"monte_ore", "prestiti"}} {
		if _, err := svc.SetModules(ctx, inst.ID, mods, "test"); err != nil {
			t.Fatal(err)
		}
		tn, err := reg.LookupByHost(ctx, inst.CanonicalHost)
		if err != nil {
			t.Fatal(err)
		}
		for _, flags := range [][2]bool{{false, false}, {true, false}, {false, true}, {true, true}} {
			if _, err := pool.Exec(ctx, `UPDATE institutes SET "moduleMonteOreEnabled" = $1, "moduleInstrumentLoansEnabled" = $2`,
				flags[0], flags[1]); err != nil {
				t.Fatal(err)
			}
			mo, err := q.MoModuleEnabled(ctx)
			if err != nil {
				t.Fatal(err)
			}
			lo, err := q.LoansModuleEnabled(ctx)
			if err != nil {
				t.Fatal(err)
			}
			wantMO := slices.Contains(mods, "monte_ore") && flags[0]
			wantLO := slices.Contains(mods, "prestiti") && flags[1]
			if got := tenancy.ModuleEnabled(tn, tenancy.ModuleMonteOre, mo); got != wantMO {
				t.Errorf("moduli %v flag %v: monte ore %v, atteso %v", mods, flags, got, wantMO)
			}
			if got := tenancy.ModuleEnabled(tn, tenancy.ModuleInstrumentLoans, lo); got != wantLO {
				t.Errorf("moduli %v flag %v: prestiti %v, atteso %v", mods, flags, got, wantLO)
			}
		}
	}
	// Ogni modifica effettiva è nello storico; la ripetizione no.
	if _, err := svc.SetModules(ctx, inst.ID, []string{"prestiti", "monte_ore"}, "ripetuta"); err != nil {
		t.Fatal(err)
	}
	var events int
	if err := env.Registry.QueryRow(ctx, `SELECT count(*) FROM institute_module_events WHERE institute_id = $1`,
		inst.ID.String()).Scan(&events); err != nil {
		t.Fatal(err)
	}
	if events != 4 {
		t.Fatalf("eventi dei moduli %d, attesi 4", events)
	}
	if _, err := svc.SetModules(ctx, inst.ID, []string{"analytics"}, ""); !errors.Is(err, platform.ErrInvalidInput) {
		t.Fatalf("modulo fuori catalogo: %v", err)
	}
}
