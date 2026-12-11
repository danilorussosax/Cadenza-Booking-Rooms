package analyticsapi_test

import (
	"bytes"
	"compress/zlib"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/text/encoding/charmap"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit/confronto"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/testpg"
)

// node1x è la 1.x vera (backend/app.js) sul suo database PostgreSQL, con
// il fuso dell'istituto (INSTITUTION_TZ) e il fuso del processo (TZ)
// scelti dal test: confronto.StartNode1x li fissa entrambi a Europe/Rome.
// Lo script è quello di confronto (testdata/server1x.js).
type node1x struct {
	base   string
	client *http.Client
	tokens map[string]string
}

func startNode1x(t *testing.T, seed, institutionTZ, processTZ string) *node1x {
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
	if _, err := pool.Exec(context.Background(), seed); err != nil {
		t.Fatalf("seed 1.x: %v", err)
	}
	cc := pool.Config().ConnConfig
	port := freePort(t)
	dir := t.TempDir()
	script := filepath.Join(root, "internal", "api", "configkit", "confronto", "testdata", "server1x.js")
	ctx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(ctx, nodeBin, script, filepath.Join(root, "backend"))
	cmd.Dir = root
	cmd.Env = append(os.Environ(),
		"NODE_ENV=test", "PORT="+strconv.Itoa(port), "UPLOADS_DIR="+dir,
		"DB_DIALECT=postgres", "DB_LOGGING=false", "DB_SYNC_MODE=none",
		"DB_HOST="+cc.Host, "DB_PORT="+strconv.Itoa(int(cc.Port)),
		"DB_NAME="+cc.Database, "DB_USER="+cc.User, "DB_PASSWORD="+cc.Password,
		"JWT_SECRET="+confronto.JWTSecret, "SETTINGS_ENCRYPTION_KEY="+confronto.SettingsSecret,
		"SESSION_SECRET=confronto", "BCRYPT_COST=4", "DISABLE_RATE_LIMIT=true",
		"TZ="+processTZ, "INSTITUTION_TZ="+institutionTZ, "SMTP_HOST=", "SENTRY_DSN=",
		"CONFRONTO_MAIL_LOG="+filepath.Join(dir, "mail.jsonl"),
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
	n := &node1x{base: fmt.Sprintf("http://127.0.0.1:%d", port), client: &http.Client{Timeout: 30 * time.Second}, tokens: map[string]string{}}
	for who, u := range confronto.Users {
		if n.tokens[who], err = signer.Sign(u); err != nil {
			t.Fatal(err)
		}
	}
	deadline := time.Now().Add(90 * time.Second)
	for {
		res, err := n.client.Get(n.base + "/api/health")
		if err == nil {
			_ = res.Body.Close()
			if res.StatusCode == http.StatusOK {
				return n
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("la 1.x non risponde su %s: %v", n.base, err)
		}
		time.Sleep(300 * time.Millisecond)
	}
}

func (n *node1x) do(t *testing.T, method, path, who string) confronto.Response {
	t.Helper()
	return confronto.DoRequest(t, n.client, n.base, method, path, n.tokens[who], nil)
}

func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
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

// ---------------------------------------------------------------------------
// Testo di un PDF
// ---------------------------------------------------------------------------

var (
	reStream   = regexp.MustCompile(`(?s)<<([^<>]*(?:<<[^<>]*>>[^<>]*)*)>>\s*stream\r?\n(.*?)\r?\nendstream`)
	reLength   = regexp.MustCompile(`/Length\s+(\d+)(\s+\d+\s+R)?`)
	reTextShow = regexp.MustCompile(`(?s)(\[(?:[^\]\\]|\\.)*\]\s*TJ|\((?:[^()\\]|\\.)*\)\s*Tj)`)
)

// pdfTexts estrae le stringhe mostrate (Tj e TJ) da tutti i flussi di un
// PDF, decompressi se FlateDecode, decodificate da WinAnsi: una voce per
// operatore. Basta per pdfkit (stringhe esadecimali in array TJ) e per
// simplepdf (stringhe letterali con Tj).
func pdfTexts(t *testing.T, pdf []byte) []string {
	t.Helper()
	var out []string
	for _, ix := range reStream.FindAllSubmatchIndex(pdf, -1) {
		dict, data := pdf[ix[2]:ix[3]], pdf[ix[4]:ix[5]]
		// Con /Length diretto si prendono esattamente quei byte: un flusso
		// compresso che finisce con il byte \r perderebbe l'ultimo byte nel
		// "\r?\nendstream" della regex (zlib: unexpected EOF). Il contenuto
		// cambia a ogni minuto ("Generato il …"), quindi capitava a caso.
		if lm := reLength.FindSubmatch(dict); lm != nil && len(lm[2]) == 0 { // non un riferimento indiretto
			if n, err := strconv.Atoi(string(lm[1])); err == nil && ix[4]+n <= len(pdf) {
				data = pdf[ix[4] : ix[4]+n]
			}
		}
		if bytes.Contains(dict, []byte("FlateDecode")) {
			zr, err := zlib.NewReader(bytes.NewReader(data))
			if err != nil {
				continue
			}
			if data, err = io.ReadAll(zr); err != nil {
				t.Fatalf("flusso PDF: %v", err)
			}
		}
		for _, op := range reTextShow.FindAll(data, -1) {
			raw := showBytes(op)
			s, err := charmap.Windows1252.NewDecoder().Bytes(raw)
			if err != nil {
				t.Fatal(err)
			}
			out = append(out, string(s))
		}
	}
	return out
}

// showBytes concatena i byte delle stringhe di un operatore Tj/TJ.
func showBytes(op []byte) []byte {
	var b []byte
	for i := 0; i < len(op); i++ {
		switch op[i] {
		case '<':
			j := bytes.IndexByte(op[i:], '>')
			hex := strings.Join(strings.Fields(string(op[i+1:i+j])), "")
			for k := 0; k+1 < len(hex); k += 2 {
				v, _ := strconv.ParseUint(hex[k:k+2], 16, 8)
				b = append(b, byte(v))
			}
			i += j
		case '(':
			depth := 1
			for i++; i < len(op) && depth > 0; i++ {
				c := op[i]
				switch {
				case c == '\\' && i+1 < len(op):
					i++
					switch e := op[i]; {
					case e >= '0' && e <= '7':
						n := 0
						k := 0
						for ; k < 3 && i < len(op) && op[i] >= '0' && op[i] <= '7'; k++ {
							n = n*8 + int(op[i]-'0')
							i++
						}
						i--
						b = append(b, byte(n))
					case e == 'n':
						b = append(b, '\n')
					case e == 'r':
						b = append(b, '\r')
					case e == 't':
						b = append(b, '\t')
					default:
						b = append(b, e)
					}
				case c == '(':
					depth++
					b = append(b, c)
				case c == ')':
					depth--
					if depth > 0 {
						b = append(b, c)
					}
				default:
					b = append(b, c)
				}
			}
			i--
		}
	}
	return b
}

// sortedTexts è il multinsieme dei testi, ordinato, con i testi variabili
// normalizzati.
func sortedTexts(texts []string, normalize func(string) string) []string {
	out := make([]string, 0, len(texts))
	for _, s := range texts {
		if normalize != nil {
			s = normalize(s)
		}
		out = append(out, s)
	}
	slices.Sort(out)
	return out
}
