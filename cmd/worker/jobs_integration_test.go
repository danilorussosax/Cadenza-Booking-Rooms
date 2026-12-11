package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/config"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/tenancy"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/tenanturl"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/testpg"
)

var quietLog = slog.New(slog.NewTextHandler(io.Discard, nil))

// runCounter conta le esecuzioni per istituto e job.
type runCounter struct {
	mu sync.Mutex
	n  map[string]int
}

func (c *runCounter) wrap(jobs []Job) []Job {
	out := make([]Job, len(jobs))
	for i, j := range jobs {
		run := j.Run
		j.Run = func(ctx context.Context, t JobTenant, db TenantDB) error {
			c.mu.Lock()
			c.n[t.Info.Slug()+"/"+j.Name]++
			c.mu.Unlock()
			return run(ctx, t, db)
		}
		out[i] = j
	}
	return out
}

func (c *runCounter) get(key string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.n[key]
}

// twoTenants prepara due istituti con lo stesso stato iniziale.
type twoTenants struct {
	tenants []JobTenant
	pools   map[string]*pgxpool.Pool // per slug
	conns   mapJobConns
	seeds   map[string]jobsSeed
}

func newTwoTenants(t *testing.T, now time.Time) *twoTenants {
	tt := &twoTenants{pools: map[string]*pgxpool.Pool{}, conns: mapJobConns{}, seeds: map[string]jobsSeed{}}
	for _, slug := range []string{"monopoli", "bari"} {
		pool := testpg.TenantDB(t)
		tn := mustTenant(t, slug)
		tt.tenants = append(tt.tenants, tn)
		tt.pools[slug] = pool
		tt.conns[tn.ID] = pool
		tt.seeds[slug] = seedJobs(t, pool, now, "Conservatorio di "+slug)
		// Modello del promemoria con un link: mostra l'host dell'istituto.
		mustExec(t, pool, `INSERT INTO mail_templates (kind, subject, "bodyHtml", "isEnabled", "createdAt", "updatedAt")
			VALUES ('reminder', 'Promemoria {{institute.name}}', '<a href="{{baseUrl}}/prenotazioni">Le tue prenotazioni</a>', true, $1, $1)`, now)
	}
	return tt
}

func jobsTestConfig(t *testing.T) config.Jobs {
	t.Helper()
	cfg, err := config.LoadJobs(func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	cfg.AuditArchiveDir = t.TempDir()
	return cfg
}

func testOrigins(t *testing.T) tenanturl.Origins {
	t.Helper()
	d, err := tenancy.ParseDomain("cadenza.test")
	if err != nil {
		t.Fatal(err)
	}
	o, err := tenanturl.New(d, "https", 0)
	if err != nil {
		t.Fatal(err)
	}
	return o
}

// mailCount conta le righe di mail_outbox per kind.
func mailCount(t *testing.T, pool *pgxpool.Pool) map[string]int {
	t.Helper()
	rows, err := pool.Query(context.Background(), `SELECT kind, count(*) FROM mail_outbox GROUP BY kind`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var k string
		var n int
		if err := rows.Scan(&k, &n); err != nil {
			t.Fatal(err)
		}
		out[k] = n
	}
	return out
}

// TestIntegrazioneJobsDueWorker: due worker in goroutine sugli stessi due
// istituti, con l'orologio controllato. Ogni job gira una sola volta per
// istituto e per scadenza, le mail non sono doppie, i link usano l'host
// dell'istituto.
func TestIntegrazioneJobsDueWorker(t *testing.T) {
	now := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC) // 11:00 a Roma
	clk := &fakeClock{}
	clk.Set(now)
	tt := newTwoTenants(t, now)
	cfg := jobsTestConfig(t)
	counter := &runCounter{n: map[string]int{}}

	mk := func(holder string) *Scheduler {
		deps, err := newJobDeps(cfg, nil, clk.Now, quietLog)
		if err != nil {
			t.Fatal(err)
		}
		s, err := NewScheduler(SchedulerOptions{
			Tenants: staticInstitutes(tt.tenants), Conns: tt.conns, Jobs: counter.wrap(deps.jobs(cfg)),
			Origins: testOrigins(t), Poll: 2 * time.Millisecond, LeaseTTL: time.Minute, Concurrency: 2,
			RegistryRefresh: time.Hour, Holder: holder, Logger: quietLog, Now: clk.Now,
		})
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	workers := []*Scheduler{mk("worker-1"), mk("worker-2")}
	phase := func() {
		ctx, cancel := context.WithCancel(context.Background())
		var wg sync.WaitGroup
		for _, w := range workers {
			wg.Go(func() {
				if err := w.Run(ctx); err != nil {
					t.Error(err)
				}
			})
		}
		time.Sleep(400 * time.Millisecond)
		cancel()
		wg.Wait()
	}
	expect := func(fase string, want map[string]int) {
		t.Helper()
		for k, v := range want {
			if got := counter.get(k); got != v {
				t.Errorf("%s: %s eseguito %d volte, attese %d", fase, k, got, v)
			}
		}
	}

	// 1. Primo giro: reminder subito, retention aspetta le 03:00.
	phase()
	expect("primo giro", map[string]int{
		"monopoli/reminder": 1, "bari/reminder": 1, "monopoli/retention": 0, "bari/retention": 0,
	})
	for _, slug := range []string{"monopoli", "bari"} {
		got := mailCount(t, tt.pools[slug])
		want := map[string]int{"reminder": 1, "ghost_cancellation": 1, "loan_reminder": 2, "loan_overdue": 1, "claim_waitlist": 1, "test": 2}
		for k, v := range want {
			if got[k] != v {
				t.Errorf("%s: %d mail %s, attese %d (%v)", slug, got[k], k, v, got)
			}
		}
		// Link assoluti verso l'host dell'istituto.
		host := "https://" + slug + ".cadenza.test"
		var body, claim string
		if err := tt.pools[slug].QueryRow(context.Background(), `SELECT "bodyHtml" FROM mail_outbox WHERE kind = 'reminder'`).Scan(&body); err != nil {
			t.Fatal(err)
		}
		if err := tt.pools[slug].QueryRow(context.Background(), `SELECT "bodyHtml" FROM mail_outbox WHERE kind = 'claim_waitlist'`).Scan(&claim); err != nil {
			t.Fatal(err)
		}
		if want := `<a href="` + host + `/prenotazioni">`; !strings.Contains(body, want) {
			t.Errorf("%s: promemoria senza %q:\n%s", slug, want, body)
		}
		if want := fmt.Sprintf(`%s/waitlist/claim/%d`, host, tt.seeds[slug].waitlist["successiva"]); !strings.Contains(claim, want) {
			t.Errorf("%s: claim_waitlist senza %q", slug, want)
		}
		for _, other := range []string{"monopoli", "bari"} {
			if other != slug && (strings.Contains(body, other+".cadenza.test") || strings.Contains(claim, other+".cadenza.test")) {
				t.Errorf("%s: link verso l'istituto %s", slug, other)
			}
		}
	}

	// 2. Dopo 4 minuti nulla è dovuto; dopo 5 il reminder rigira una volta.
	clk.Set(now.Add(4 * time.Minute))
	phase()
	expect("4 minuti", map[string]int{"monopoli/reminder": 1, "bari/reminder": 1})
	clk.Set(now.Add(5 * time.Minute))
	phase()
	expect("5 minuti", map[string]int{"monopoli/reminder": 2, "bari/reminder": 2, "monopoli/retention": 0})
	if got := mailCount(t, tt.pools["monopoli"])["reminder"]; got != 1 {
		t.Errorf("promemoria ripetuto: %d righe", got)
	}

	// 3. Alle 03:01 di Roma del giorno dopo: retention una volta per istituto.
	clk.Set(time.Date(2026, 12, 10, 2, 1, 0, 0, time.UTC))
	phase()
	expect("03:01", map[string]int{"monopoli/retention": 1, "bari/retention": 1, "monopoli/reminder": 3, "bari/reminder": 3})
	for _, tn := range tt.tenants {
		pool := tt.pools[tn.Info.Slug()]
		var audit, buckets int
		if err := pool.QueryRow(context.Background(), `SELECT (SELECT count(*) FROM audit_log), (SELECT count(*) FROM rate_limit_buckets)`).Scan(&audit, &buckets); err != nil {
			t.Fatal(err)
		}
		if audit != 1 || buckets != 0 {
			// Il bucket "attivo" scadeva un minuto dopo l'inizio del test.
			t.Errorf("%s: %d righe di audit (attesa 1), %d bucket (attesi 0)", tn.Info.Slug(), audit, buckets)
		}
		files, _ := filepath.Glob(filepath.Join(cfg.AuditArchiveDir, tn.ID.String(), "audit-*.jsonl.gz"))
		sidecars, _ := filepath.Glob(filepath.Join(cfg.AuditArchiveDir, tn.ID.String(), "audit-*.jsonl.gz.hmac"))
		if len(files) != 1 || len(sidecars) != 1 {
			t.Errorf("%s: archivi %v %v", tn.Info.Slug(), files, sidecars)
		}
		// Turni liberi, con la prossima scadenza.
		var holders int
		if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM scheduler_leases WHERE "holderId" <> ''`).Scan(&holders); err != nil {
			t.Fatal(err)
		}
		if holders != 0 {
			t.Errorf("%s: %d turni ancora presi dopo l'arresto", tn.Info.Slug(), holders)
		}
	}
	// Nessuna chiave di idempotenza ripetuta (ogni mail una volta).
	for slug, pool := range tt.pools {
		var dup int
		if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM (SELECT "idempotencyKey" FROM mail_outbox WHERE "idempotencyKey" IS NOT NULL GROUP BY 1 HAVING count(*) > 1) d`).Scan(&dup); err != nil {
			t.Fatal(err)
		}
		if dup != 0 {
			t.Errorf("%s: %d mail doppie", slug, dup)
		}
	}
}

// TestIntegrazioneJobsLease: un turno preso da un worker vivo non si
// esegue, uno scaduto (worker caduto) sì; all'arresto il job in corso
// riceve il contesto annullato e il turno torna subito disponibile.
func TestIntegrazioneJobsLease(t *testing.T) {
	now := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	clk := &fakeClock{}
	clk.Set(now)
	pool := testpg.TenantDB(t)
	tn := mustTenant(t, "monopoli")
	conns := mapJobConns{tn.ID: pool}

	var mu sync.Mutex
	runs := 0
	started := make(chan struct{}, 1)
	block := false
	job := Job{Name: "prova", Schedule: Every(time.Minute), Run: func(ctx context.Context, _ JobTenant, _ TenantDB) error {
		mu.Lock()
		runs++
		b := block
		mu.Unlock()
		if b {
			started <- struct{}{}
			<-ctx.Done()
			return ctx.Err()
		}
		return nil
	}}
	mk := func(holder string) *Scheduler {
		s, err := NewScheduler(SchedulerOptions{
			Tenants: staticInstitutes{tn}, Conns: conns, Jobs: []Job{job}, Poll: 2 * time.Millisecond,
			LeaseTTL: time.Minute, Holder: holder, Logger: quietLog, Now: clk.Now,
		})
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	count := func() int { mu.Lock(); defer mu.Unlock(); return runs }

	// Turno preso da un worker vivo (lease valido): non si esegue.
	mustExec(t, pool, `INSERT INTO scheduler_leases (name, "holderId", "leaseUntil") VALUES ('worker:prova', 'altro', $1)`, now.Add(30*time.Second))
	w := mk("w1")
	if ran := w.RunOnce(context.Background(), tn); len(ran) != 0 || count() != 0 {
		t.Fatalf("eseguito con il turno di un altro: %v", ran)
	}
	// Il worker "altro" è caduto: dopo la scadenza del lease si riprende.
	clk.Set(now.Add(31 * time.Second))
	if ran := w.RunOnce(context.Background(), tn); len(ran) != 1 || count() != 1 {
		t.Fatalf("turno scaduto non ripreso: %v", ran)
	}
	// Un secondo worker non lo ripete finché non è dovuto.
	if ran := mk("w2").RunOnce(context.Background(), tn); len(ran) != 0 {
		t.Fatalf("eseguito due volte: %v", ran)
	}

	// Arresto durante l'esecuzione.
	mu.Lock()
	block = true
	mu.Unlock()
	clk.Set(now.Add(2 * time.Minute))
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { _ = mk("w3").Run(ctx); close(done) }()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("il job non è partito")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("arresto non ordinato: Run non è tornato")
	}
	var holder, reason string
	var until time.Time
	if err := pool.QueryRow(context.Background(), `SELECT "holderId", "lastReleaseReason", "leaseUntil" FROM scheduler_leases WHERE name = 'worker:prova'`).Scan(&holder, &reason, &until); err != nil {
		t.Fatal(err)
	}
	if holder != "" || reason != "shutdown" || until.After(clk.Now()) {
		t.Errorf("dopo l'arresto: holder %q, motivo %q, scadenza %s", holder, reason, until)
	}
	// Il turno rilasciato all'arresto è subito di un altro worker.
	mu.Lock()
	block = false
	mu.Unlock()
	if ran := mk("w4").RunOnce(context.Background(), tn); len(ran) != 1 {
		t.Errorf("turno rilasciato all'arresto non ripreso: %v", ran)
	}
}
