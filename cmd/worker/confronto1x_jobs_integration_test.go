package main

import (
	"bufio"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/config"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/tenancy"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/tenanturl"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/testpg"
)

// EnvConfronto1x attiva il confronto con la 1.x: per ogni passo dei job lo
// stesso stato iniziale è caricato in due database; uno lo elabora la 1.x
// (testdata/confronto1x_jobs.js, gli scheduler veri), l'altro il Go. Lo stato
// finale delle tabelle toccate e le righe di mail_outbox devono coincidere.
// Richiede node e backend/node_modules.
//
//	CADENZA_CONFRONTO_1X=1 CADENZA_TEST_DATABASE_URL=… go test ./cmd/worker -run Confronto1x
const EnvConfronto1x = "CADENZA_CONFRONTO_1X"

const (
	confrontoJWT  = "segreto-del-confronto-dei-job"
	confrontoSlug = "monopoli"
)

type archivio1x struct {
	Lines   string         `json:"lines"`
	Sidecar map[string]any `json:"sidecar"`
}

type risposta1x struct {
	Ready    bool        `json:"ready"`
	OK       bool        `json:"ok"`
	Error    string      `json:"error"`
	SendMail int         `json:"sendMail"`
	Archive  *archivio1x `json:"archive"`
}

func TestIntegrazioneConfronto1xJob(t *testing.T) {
	if os.Getenv(EnvConfronto1x) != "1" {
		t.Skipf("%s non impostata: confronto con la 1.x saltato", EnvConfronto1x)
	}
	if os.Getenv(testpg.EnvURL) == "" {
		t.Skipf("%s non impostata", testpg.EnvURL)
	}
	// Orologio fisso vicino all'ora reale (Postgres e Node lo ricevono come
	// parametro; i casi stanno lontani dai bordi).
	now := time.Now().UTC().Truncate(time.Minute).Add(17*time.Second + 250*time.Millisecond)
	origins := testOrigins(t)
	frontendURL := origins.ForSlug(confrontoSlug)

	steps := []struct {
		op    string
		steps []string
	}{
		{StepReminderBookings, []string{StepReminderBookings}},
		{StepGhost, []string{StepGhost}},
		{StepLoans, []string{StepLoans}},
		{StepWaitlist, []string{StepWaitlist}},
		{"retention", []string{StepRateLimit, StepAudit}},
	}
	for _, st := range steps {
		t.Run(st.op, func(t *testing.T) {
			nodeDB := testpg.TenantDB(t)
			goDB := testpg.TenantDB(t)
			seedJobs(t, nodeDB, now, "Conservatorio di Monopoli")
			seedJobs(t, goDB, now, "Conservatorio di Monopoli")
			before := dumpTables(t, goDB)

			// 1.x
			node := startNodeJobs(t, nodeDB, frontendURL)
			res := node.run(t, map[string]any{"op": st.op, "now": now.Format(time.RFC3339Nano)})
			if res.SendMail != 0 {
				t.Fatalf("la 1.x ha tentato %d invii SMTP", res.SendMail)
			}

			// 2.0
			cfg, err := config.LoadJobs(func(k string) string {
				return map[string]string{"JWT_SECRET": confrontoJWT}[k]
			})
			if err != nil {
				t.Fatal(err)
			}
			cfg.AuditArchiveDir = t.TempDir()
			clk := &fakeClock{}
			clk.Set(now)
			deps, err := newJobDeps(cfg, nil, clk.Now, quietLog)
			if err != nil {
				t.Fatal(err)
			}
			tn := mustTenant(t, confrontoSlug)
			ctx := tenanturl.WithBase(tenancy.NewContext(context.Background(), tn.Info), origins.ForSlug(tn.Info.Slug()))
			conn, err := goDB.Acquire(ctx)
			if err != nil {
				t.Fatal(err)
			}
			for _, s := range st.steps {
				if err := deps.RunStep(ctx, tn, conn, s); err != nil {
					t.Fatalf("%s: %v", s, err)
				}
			}
			if st.op == "retention" {
				// pruneMailOutbox della 1.x: nella 2.0 è la pulizia del worker
				// delle mail (MAIL_OUTBOX_RETENTION_DAYS), la stessa query.
				cutoff := now.AddDate(0, 0, -config.DefaultMailOutboxRetentionDays)
				if _, err := tenantdb.New(conn).OutboxPruneSent(ctx, &cutoff); err != nil {
					t.Fatal(err)
				}
			}
			conn.Release()

			goState, nodeState := dumpTables(t, goDB), dumpTables(t, nodeDB)
			if reflect.DeepEqual(goState, before) {
				t.Errorf("il passo non ha cambiato nulla: caso di prova inutile")
			}
			kinds := map[string]int{}
			for _, r := range nodeState["mail_outbox"] {
				kinds[fmt.Sprint(r["kind"])]++
			}
			t.Logf("mail della 1.x dopo il passo: %v", kinds)
			compareStates(t, goState, nodeState)

			if st.op == "retention" {
				compareArchive(t, filepath.Join(cfg.AuditArchiveDir, tn.ID.String()), res.Archive)
			}
		})
	}
}

// compareStates confronta tabella per tabella, riga per riga.
func compareStates(t *testing.T, goState, nodeState map[string][]map[string]any) {
	t.Helper()
	tables := make([]string, 0, len(goState))
	for k := range goState {
		tables = append(tables, k)
	}
	sort.Strings(tables)
	for _, table := range tables {
		g, n := goState[table], nodeState[table]
		if len(g) != len(n) {
			t.Errorf("%s: %d righe nel Go, %d nella 1.x\n go:  %s\n 1.x: %s", table, len(g), len(n), js(g), js(n))
			continue
		}
		for i := range g {
			if !reflect.DeepEqual(g[i], n[i]) {
				t.Errorf("%s, riga %d:\n%s", table, i, diffMaps(g[i], n[i]))
			}
		}
	}
}

func diffMaps(g, n map[string]any) string {
	keys := map[string]bool{}
	for k := range g {
		keys[k] = true
	}
	for k := range n {
		keys[k] = true
	}
	var ks []string
	for k := range keys {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	var b strings.Builder
	for _, k := range ks {
		if !reflect.DeepEqual(g[k], n[k]) {
			fmt.Fprintf(&b, "  %s:\n    go:  %s\n    1.x: %s\n", k, js(g[k]), js(n[k]))
		}
	}
	return b.String()
}

func js(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// compareArchive confronta l'archivio firmato del registro di audit: stesse
// righe e stesso sidecar (la dimensione del .gz dipende dal compressore).
func compareArchive(t *testing.T, dir string, node *archivio1x) {
	t.Helper()
	files, _ := filepath.Glob(filepath.Join(dir, "audit-*.jsonl.gz"))
	if node == nil || len(files) != 1 {
		t.Fatalf("archivi: go %v, 1.x %v", files, node != nil)
	}
	f, err := os.Open(files[0])
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	lines, err := io.ReadAll(zr)
	if err != nil {
		t.Fatal(err)
	}
	if string(lines) != node.Lines {
		t.Errorf("righe dell'archivio diverse:\n go:  %s\n 1.x: %s", lines, node.Lines)
	}
	raw, err := os.ReadFile(files[0] + ".hmac")
	if err != nil {
		t.Fatal(err)
	}
	var sc map[string]any
	if err := json.Unmarshal(raw, &sc); err != nil {
		t.Fatal(err)
	}
	delete(sc, "archiveBytes")
	delete(node.Sidecar, "archiveBytes")
	if !reflect.DeepEqual(sc, node.Sidecar) {
		t.Errorf("sidecar diverso:\n%s", diffMaps(sc, node.Sidecar))
	}
	sum := sha256.Sum256([]byte(confrontoJWT))
	_ = hex.EncodeToString(sum[:]) // la chiave HMAC deriva da JWT_SECRET in entrambi
}

// nodeJobs è il processo node di testdata/confronto1x_jobs.js.
type nodeJobs struct {
	stdin io.WriteCloser
	out   *bufio.Scanner
}

func startNodeJobs(t *testing.T, db *pgxpool.Pool, frontendURL string) *nodeJobs {
	t.Helper()
	root := moduleRoot(t)
	nodeBin, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node non trovato: confronto con la 1.x saltato")
	}
	if _, err := os.Stat(filepath.Join(root, "backend", "node_modules")); err != nil {
		t.Skip("backend/node_modules assente: confronto con la 1.x saltato")
	}
	cfg := db.Config().ConnConfig
	ctx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(ctx, nodeBin, filepath.Join(root, "cmd", "worker", "testdata", "confronto1x_jobs.js"), filepath.Join(root, "backend"))
	cmd.Dir = root
	cmd.Env = append(os.Environ(),
		"NODE_ENV=test",
		"TZ=Europe/Rome",
		"LOG_LEVEL=error",
		"DB_DIALECT=postgres",
		"DB_HOST="+cfg.Host,
		"DB_PORT="+strconv.Itoa(int(cfg.Port)),
		"DB_NAME="+cfg.Database,
		"DB_USER="+cfg.User,
		"DB_PASSWORD="+cfg.Password,
		"DB_PGBOUNCER=false",
		"DB_SSL=false",
		"DB_LOGGING=false",
		"SMTP_HOST=",
		"SMTP_PORT=",
		"SMTP_USER=",
		"SMTP_PASS=",
		"SMTP_FROM=",
		"FRONTEND_URL="+frontendURL,
		"APP_URL=",
		"INSTITUTION_TZ=Europe/Rome",
		"JWT_SECRET="+confrontoJWT,
		"AUDIT_ARCHIVE_HMAC_KEY=",
		"GDPR_AUDIT_LOG_RETENTION_DAYS=",
		"MAIL_OUTBOX_RETENTION_DAYS=",
		"WAITLIST_CLAIM_MINUTES=",
		"GHOST_GRACE_MINUTES=",
		"CHECKIN_EARLY_MINUTES=",
		"SENTRY_DSN=",
	)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	logFile, err := os.Create(filepath.Join(t.TempDir(), "node1x.log"))
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stderr = logFile
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = 5 * time.Second
	if err := cmd.Start(); err != nil {
		cancel()
		t.Fatalf("avvio node: %v", err)
	}
	t.Cleanup(func() {
		_ = stdin.Close()
		done := make(chan struct{})
		go func() { _ = cmd.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			cancel()
			<-done
		}
		cancel()
		_ = logFile.Close()
		if out, err := os.ReadFile(logFile.Name()); err == nil && len(out) > 0 && t.Failed() {
			t.Logf("stderr della 1.x:\n%s", tail(string(out), 4000))
		}
	})
	sc := bufio.NewScanner(stdout)
	sc.Buffer(make([]byte, 1<<20), 16<<20)
	n := &nodeJobs{stdin: stdin, out: sc}
	if r := n.read(t); !r.Ready {
		t.Fatalf("la 1.x non è partita: %s", r.Error)
	}
	return n
}

func (n *nodeJobs) read(t *testing.T) risposta1x {
	t.Helper()
	for n.out.Scan() {
		line, ok := strings.CutPrefix(n.out.Text(), "@@CONFRONTO ")
		if !ok {
			continue
		}
		var r risposta1x
		if err := json.Unmarshal([]byte(line), &r); err != nil {
			t.Fatalf("risposta della 1.x: %v: %s", err, line)
		}
		return r
	}
	t.Fatalf("la 1.x ha chiuso l'output: %v", n.out.Err())
	return risposta1x{}
}

func (n *nodeJobs) run(t *testing.T, cmd map[string]any) risposta1x {
	t.Helper()
	b, err := json.Marshal(cmd)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := n.stdin.Write(append(b, '\n')); err != nil {
		t.Fatalf("comando alla 1.x: %v", err)
	}
	r := n.read(t)
	if !r.OK {
		t.Fatalf("la 1.x ha fallito: %s", r.Error)
	}
	return r
}

func moduleRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("go.mod non trovato")
		}
		dir = parent
	}
}

func tail(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[len(s)-n:]
}
