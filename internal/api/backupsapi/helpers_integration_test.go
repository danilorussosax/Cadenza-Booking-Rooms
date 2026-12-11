package backupsapi_test

import (
	"bytes"
	"context"
	"fmt"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"sync"
	"syscall"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/backupsapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit/confronto"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/backup"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/config"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/reqctx"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/tenancy"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/testpg"
)

// dsnOf è la DSN del database del pool.
func dsnOf(t *testing.T, p *pgxpool.Pool) string {
	t.Helper()
	u, err := url.Parse(os.Getenv(testpg.EnvURL))
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + p.Config().ConnConfig.Database
	return u.String()
}

// goBackups è la 2.0: un Service condiviso (stessa BACKUP_DIR) e un server
// per istituto, con tenant e connessione nel contesto come nel core.
type goBackups struct {
	svc  *backup.Service
	mu   sync.Mutex
	dsns map[uuid.UUID]string
}

func newGoBackups(t *testing.T, dir string) *goBackups {
	t.Helper()
	cfg, err := config.LoadBackup(func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	cfg.Dir = dir
	cfg.UploadsDir = filepath.Join(dir, "uploads")
	cfg.Timeout = 2 * time.Minute
	g := &goBackups{dsns: map[uuid.UUID]string{}}
	g.svc = &backup.Service{Config: cfg, DSN: func(_ context.Context, id uuid.UUID) (string, error) {
		g.mu.Lock()
		defer g.mu.Unlock()
		d, ok := g.dsns[id]
		if !ok {
			return "", fmt.Errorf("istituto %s sconosciuto", id)
		}
		return d, nil
	}}
	return g
}

// goTenant è un istituto servito dalla 2.0.
type goTenant struct {
	ID   uuid.UUID
	Pool *pgxpool.Pool
	Srv  *httptest.Server
	Dir  string
}

// tenant crea il database dell'istituto (con i seed) e il suo server.
func (g *goBackups) tenant(t *testing.T, slug string, seed ...string) *goTenant {
	t.Helper()
	pool := testpg.TenantDB(t)
	for _, s := range seed {
		if _, err := pool.Exec(context.Background(), s); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	id := uuid.NewV4()
	g.mu.Lock()
	g.dsns[id] = dsnOf(t, pool)
	g.mu.Unlock()
	tn, err := tenancy.New(tenancy.Spec{ID: id.String(), Slug: slug, Status: tenancy.StatusActive, TimeZone: "Europe/Rome"})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	backupsapi.Register(mux, backupsapi.Deps{Authenticate: confronto.FakeAuthenticate, Service: g.svc})
	handler := apierror.JSONFallback(mux)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := pool.Acquire(r.Context())
		if err != nil {
			apierror.Write(w, err)
			return
		}
		defer conn.Release()
		ctx := tenancy.NewContext(reqctx.WithTenantDB(r.Context(), conn), tn)
		handler.ServeHTTP(w, r.WithContext(ctx))
	}))
	t.Cleanup(srv.Close)
	return &goTenant{ID: id, Pool: pool, Srv: srv, Dir: g.svc.Dir(backup.Tenant{ID: id})}
}

func (gt *goTenant) do(t *testing.T, method, path, who string, body any) confronto.Response {
	t.Helper()
	return confronto.DoRequest(t, gt.Srv.Client(), gt.Srv.URL, method, path, who, body)
}

// multipartFile è un corpo multipart con il campo "file".
func multipartFile(t *testing.T, field, name string, data []byte) confronto.Raw {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, err := mw.CreateFormFile(field, name)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fw.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	return confronto.Raw{ContentType: mw.FormDataContentType(), Data: buf.Bytes()}
}

// node1x è la 1.x avviata sul suo database con lo scheduler dei backup.
type node1x struct {
	Base   string
	Client *http.Client
	Pool   *pgxpool.Pool
	Dir    string
	tokens map[string]string
}

// startNode1x crea il database della 1.x con il seed e avvia
// testdata/server1x.js con BACKUP_DIR propria (TZ Europe/Rome). Senza node o
// backend/node_modules il test è saltato.
func startNode1x(t *testing.T, seed ...string) *node1x {
	t.Helper()
	root := moduleRoot(t)
	nodeBin, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node non trovato: confronto con la 1.x saltato")
	}
	if _, err := os.Stat(filepath.Join(root, "backend", "node_modules")); err != nil {
		t.Skip("backend/node_modules assente: confronto con la 1.x saltato")
	}
	pool := testpg.TenantDB(t)
	for _, s := range seed {
		if _, err := pool.Exec(context.Background(), s); err != nil {
			t.Fatalf("seed 1.x: %v", err)
		}
	}
	cc := pool.Config().ConnConfig
	port := freePort(t)
	dir := t.TempDir()
	backupDir := filepath.Join(dir, "backups")
	_, self, _, _ := runtime.Caller(0)
	script := filepath.Join(filepath.Dir(self), "testdata", "server1x.js")
	ctx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(ctx, nodeBin, script, filepath.Join(root, "backend"))
	cmd.Dir = root
	cmd.Env = append(os.Environ(),
		"NODE_ENV=test", "PORT="+strconv.Itoa(port), "UPLOADS_DIR="+filepath.Join(dir, "uploads"),
		"BACKUP_DIR="+backupDir,
		"DB_DIALECT=postgres", "DB_LOGGING=false", "DB_SYNC_MODE=none",
		"DB_HOST="+cc.Host, "DB_PORT="+strconv.Itoa(int(cc.Port)),
		"DB_NAME="+cc.Database, "DB_USER="+cc.User, "DB_PASSWORD="+cc.Password,
		"JWT_SECRET="+confronto.JWTSecret, "SETTINGS_ENCRYPTION_KEY="+confronto.SettingsSecret,
		"SESSION_SECRET=confronto", "BCRYPT_COST=4", "DISABLE_RATE_LIMIT=true",
		"TZ=Europe/Rome", "SMTP_HOST=",
	)
	logFile, err := os.Create(filepath.Join(dir, "node1x.log"))
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stdout, cmd.Stderr = logFile, logFile
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = 5 * time.Second
	if err := cmd.Start(); err != nil {
		cancel()
		t.Fatalf("avvio node: %v", err)
	}
	t.Cleanup(func() {
		cancel()
		_ = cmd.Wait()
		_ = logFile.Close()
		if t.Failed() {
			if out, err := os.ReadFile(logFile.Name()); err == nil {
				s := string(out)
				if len(s) > 4000 {
					s = "…" + s[len(s)-4000:]
				}
				t.Logf("log della 1.x:\n%s", s)
			}
		}
	})
	signer, err := auth.NewTokens([]byte(confronto.JWTSecret), time.Hour, nil)
	if err != nil {
		t.Fatal(err)
	}
	n := &node1x{Base: fmt.Sprintf("http://127.0.0.1:%d", port), Client: &http.Client{Timeout: 60 * time.Second},
		Pool: pool, Dir: backupDir, tokens: map[string]string{}}
	for who, u := range confronto.Users {
		if n.tokens[who], err = signer.Sign(u); err != nil {
			t.Fatal(err)
		}
	}
	deadline := time.Now().Add(90 * time.Second)
	for {
		res, err := n.Client.Get(n.Base + "/api/health")
		if err == nil {
			_ = res.Body.Close()
			if res.StatusCode == http.StatusOK {
				return n
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("la 1.x non risponde su %s: %v", n.Base, err)
		}
		time.Sleep(300 * time.Millisecond)
	}
}

func (n *node1x) do(t *testing.T, method, path, who string, body any) confronto.Response {
	t.Helper()
	return confronto.DoRequest(t, n.Client, n.Base, method, path, n.tokens[who], body)
}

func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	return l.Addr().(*net.TCPAddr).Port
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
