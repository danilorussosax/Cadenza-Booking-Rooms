package backup

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"
)

// pgCandidates sono le installazioni note degli strumenti di PostgreSQL
// (lib/pgBin.js della 1.x), provate se l'eseguibile non è nel PATH.
var pgCandidates = []string{
	"/usr/bin", "/usr/local/bin", "/opt/homebrew/bin",
	"/Library/PostgreSQL/18/bin", "/Library/PostgreSQL/17/bin", "/Library/PostgreSQL/16/bin",
	"/Applications/Postgres.app/Contents/Versions/latest/bin",
}

// resolveTool trova l'eseguibile name: il percorso configurato, il PATH, le
// installazioni note.
func resolveTool(configured, name, envVar string) (string, error) {
	if configured != "" {
		if _, err := os.Stat(configured); err != nil {
			return "", fmt.Errorf("%s=%s non esiste", envVar, configured)
		}
		return configured, nil
	}
	if p, err := exec.LookPath(name); err == nil {
		return p, nil
	}
	for _, dir := range pgCandidates {
		p := dir + "/" + name
		if _, err := os.Stat(p); err == nil {
			return p, nil
		}
	}
	return "", fmt.Errorf("%s non trovato: imposta %s con il percorso completo o aggiungi la cartella bin di PostgreSQL al PATH", name, envVar)
}

// connArgs traduce la DSN negli argomenti di pg_dump/psql e nelle variabili
// d'ambiente: la password va in PGPASSWORD, mai sulla riga di comando
// (visibile in ps).
func connArgs(dsn string) (args []string, env []string, err error) {
	cfg, err := pgconn.ParseConfig(dsn)
	if err != nil {
		return nil, nil, errors.New("DSN dell'istituto non valida") // il dettaglio può contenere la password
	}
	args = []string{"-h", cfg.Host, "-p", strconv.Itoa(int(cfg.Port)), "-U", cfg.User, "-d", cfg.Database}
	env = []string{"PGPASSWORD=" + cfg.Password, "PGCONNECT_TIMEOUT=10"}
	if mode := sslMode(dsn); mode != "" {
		env = append(env, "PGSSLMODE="+mode)
	}
	return args, env, nil
}

var sslModeKV = regexp.MustCompile(`(?:^|\s)sslmode\s*=\s*'?([a-z-]+)`)

// sslMode estrae sslmode dalla DSN (URL o chiave=valore).
func sslMode(dsn string) string {
	if strings.HasPrefix(dsn, "postgres://") || strings.HasPrefix(dsn, "postgresql://") {
		if u, err := url.Parse(dsn); err == nil {
			return u.Query().Get("sslmode")
		}
		return ""
	}
	if m := sslModeKV.FindStringSubmatch(dsn); m != nil {
		return m[1]
	}
	return ""
}

// toolEnv è l'ambiente del processo senza le variabili PG* (che
// cambierebbero il database di destinazione), più extra.
func toolEnv(extra []string) []string {
	var out []string
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "PG") {
			continue
		}
		out = append(out, kv)
	}
	return append(out, extra...)
}

// runTool esegue bin con args; l'errore riporta la coda dello stderr (che
// non contiene la password: non è mai sulla riga di comando).
func runTool(ctx context.Context, bin string, args, env []string) error {
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = toolEnv(env)
	var stderr bytes.Buffer
	cmd.Stderr = &tail{buf: &stderr, max: 4096}
	cmd.Stdout = nil
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return fmt.Errorf("%s interrotto: %w", base(bin), ctx.Err())
		}
		return fmt.Errorf("%s: %w: %s", base(bin), err, strings.TrimSpace(stderr.String()))
	}
	return nil
}

func base(p string) string {
	if i := strings.LastIndexByte(p, '/'); i >= 0 {
		return p[i+1:]
	}
	return p
}

// tail tiene gli ultimi max byte scritti.
type tail struct {
	buf *bytes.Buffer
	max int
}

func (t *tail) Write(p []byte) (int, error) {
	t.buf.Write(p)
	if over := t.buf.Len() - t.max; over > 0 {
		t.buf.Next(over)
	}
	return len(p), nil
}
