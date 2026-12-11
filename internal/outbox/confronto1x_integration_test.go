package outbox_test

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	osexec "os/exec"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/config"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/outbox"
)

// EnvConfronto1x attiva il confronto con la 1.x: lo stesso database del test
// è servito una volta dal worker della 1.x (testdata/confronto1x.js, tick di
// services/mailOutboxScheduler.js su PostgreSQL) e una volta dal worker Go;
// per ogni caso gli stati delle righe, gli utenti segnati come bounced e i
// messaggi tentati devono coincidere. Richiede node e backend/node_modules.
//
//	CADENZA_CONFRONTO_1X=1 CADENZA_TEST_DATABASE_URL=… go test ./internal/outbox -run Confronto1x
const EnvConfronto1x = "CADENZA_CONFRONTO_1X"

// invio1x è un messaggio passato a sendMail, nel formato della 1.x.
type invio1x struct {
	From    string `json:"from"`
	To      string `json:"to"`
	ReplyTo string `json:"replyTo"`
	Subject string `json:"subject"`
	HTML    string `json:"html"`
}

type risposta1x struct {
	Ready bool      `json:"ready"`
	OK    bool      `json:"ok"`
	Error string    `json:"error"`
	Sends []invio1x `json:"sends"`
}

type node1x struct {
	mu    sync.Mutex
	stdin io.Writer
	out   *bufio.Scanner
}

// tick fa eseguire un tick al worker della 1.x e restituisce gli invii tentati.
func (n *node1x) tick(t *testing.T, delayMs int) []invio1x {
	n.mu.Lock()
	defer n.mu.Unlock()
	if _, err := fmt.Fprintf(n.stdin, `{"op":"tick","delayMs":%d}`+"\n", delayMs); err != nil {
		t.Errorf("scrittura alla 1.x: %v", err)
		return nil
	}
	r := n.read(t)
	if !r.OK {
		t.Errorf("tick della 1.x fallito: %s", r.Error)
	}
	return r.Sends
}

func (n *node1x) read(t *testing.T) risposta1x {
	for n.out.Scan() {
		line, ok := strings.CutPrefix(n.out.Text(), "@@CONFRONTO ")
		if !ok {
			continue
		}
		var r risposta1x
		if err := json.Unmarshal([]byte(line), &r); err != nil {
			t.Errorf("risposta della 1.x non valida: %v", err)
		}
		return r
	}
	t.Errorf("la 1.x ha chiuso l'output: %v", n.out.Err())
	return risposta1x{}
}

func startNode1x(t *testing.T, pool *pgxpool.Pool) *node1x {
	t.Helper()
	root := moduleRoot(t)
	nodeBin, err := osexec.LookPath("node")
	if err != nil {
		t.Skip("node non trovato: confronto con la 1.x saltato")
	}
	if _, err := os.Stat(filepath.Join(root, "backend", "node_modules")); err != nil {
		t.Skip("backend/node_modules assente (npm ci in backend/): confronto con la 1.x saltato")
	}
	cfg := pool.Config().ConnConfig
	ctx, cancel := context.WithCancel(context.Background())
	cmd := osexec.CommandContext(ctx, nodeBin, filepath.Join(root, "internal", "outbox", "testdata", "confronto1x.js"), filepath.Join(root, "backend"))
	cmd.Dir = root
	cmd.Env = append(os.Environ(),
		"NODE_ENV=test",
		"LOG_LEVEL=silent",
		"DB_DIALECT=postgres",
		"DB_HOST="+cfg.Host,
		"DB_PORT="+strconv.Itoa(int(cfg.Port)),
		"DB_NAME="+cfg.Database,
		"DB_USER="+cfg.User,
		"DB_PASSWORD="+cfg.Password,
		"DB_PGBOUNCER=false",
		"DB_SSL=false",
		"DB_LOGGING=false",
		// Nessun SMTP da ambiente: vale mail_settings del database (e il
		// trasporto è comunque finto).
		"SMTP_HOST=", "SMTP_PORT=", "SMTP_USER=", "SMTP_PASS=", "SMTP_FROM=",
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
		_ = stdin.Close() // fine dei comandi: lo script chiude la connessione ed esce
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
		if t.Failed() {
			if out, err := os.ReadFile(logFile.Name()); err == nil && len(out) > 0 {
				s := string(out)
				if len(s) > 4000 {
					s = s[len(s)-4000:]
				}
				t.Logf("stderr della 1.x:\n%s", s)
			}
		}
	})
	sc := bufio.NewScanner(stdout)
	sc.Buffer(make([]byte, 1<<20), 16<<20)
	n := &node1x{stdin: stdin, out: sc}
	if r := n.read(t); !r.Ready {
		t.Fatalf("la 1.x non è partita: %s", r.Error)
	}
	return n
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

// esitoRiga è lo stato di una riga dopo un giro, senza id e istanti assoluti:
// nextAttemptAt è espresso come distanza (in secondi arrotondati) da
// updatedAt, cioè dal momento dell'ultima scrittura.
type esitoRiga struct {
	Status    string
	Attempts  int
	LastError string
	SentAt    bool
	NextDelta int64
}

type esitoCaso struct {
	Righe   map[string]esitoRiga // per oggetto
	Bounced map[string]string    // email → emailBouncedReason
	Invii   []invio1x            // nell'ordine di invio
}

func snapshot(t *testing.T, db *pgxpool.Pool) (map[string]esitoRiga, map[string]string) {
	t.Helper()
	ctx := context.Background()
	rows, err := db.Query(ctx, `SELECT subject, status::text, attempts, coalesce("lastError", ''), "sentAt" IS NOT NULL,
		extract(epoch FROM "nextAttemptAt" - "updatedAt")::float8 FROM mail_outbox`)
	if err != nil {
		t.Fatal(err)
	}
	righe := map[string]esitoRiga{}
	for rows.Next() {
		var subj string
		var e esitoRiga
		var delta float64
		if err := rows.Scan(&subj, &e.Status, &e.Attempts, &e.LastError, &e.SentAt, &delta); err != nil {
			t.Fatal(err)
		}
		e.NextDelta = int64(math.Round(delta))
		righe[subj] = e
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	bounced := map[string]string{}
	urows, err := db.Query(ctx, `SELECT email, coalesce("emailBouncedReason", '') FROM users WHERE "emailBouncedAt" IS NOT NULL`)
	if err != nil {
		t.Fatal(err)
	}
	for urows.Next() {
		var e, r string
		if err := urows.Scan(&e, &r); err != nil {
			t.Fatal(err)
		}
		bounced[e] = r
	}
	return righe, bounced
}

// allinea restituisce una copia di b in cui NextDelta prende il valore di a
// se i due differiscono al più di 1 s. NextDelta è nextAttemptAt −
// updatedAt: quando nextAttemptAt resta il marcatore del prelievo (riga
// esaurita: now+5 min scritto prima dell'invio) o il backoff è calcolato
// prima della scrittura, la distanza perde il tempo passato fra i due
// istanti, che sotto carico supera il mezzo secondo e sposta l'arrotondamento.
// Una differenza di regola (backoff, marcatore) vale minuti, non secondi.
func allinea(a, b esitoCaso) esitoCaso {
	out := b
	out.Righe = make(map[string]esitoRiga, len(b.Righe))
	for k, r := range b.Righe {
		if w, ok := a.Righe[k]; ok && w.NextDelta != r.NextDelta && w.NextDelta-r.NextDelta <= 1 && r.NextDelta-w.NextDelta <= 1 {
			r.NextDelta = w.NextDelta
		}
		out.Righe[k] = r
	}
	return out
}

func resetDB(t *testing.T, db *pgxpool.Pool) {
	t.Helper()
	exec(t, db, `DELETE FROM mail_outbox`)
	exec(t, db, `UPDATE users SET "emailBouncedAt" = NULL, "emailBouncedReason" = NULL`)
}

// mittente1x è il from passato a sendMail dalla 1.x.
func mittente1x(m outbox.Message) string {
	if m.FromName != "" {
		return m.FromName + " <" + m.FromAddress + ">"
	}
	return m.FromAddress
}

func TestIntegrazioneConfronto1xWorker(t *testing.T) {
	if os.Getenv(EnvConfronto1x) != "1" {
		t.Skipf("%s non impostata: confronto con la 1.x saltato", EnvConfronto1x)
	}
	tn := newTenant(t)
	setSMTP(t, tn.pool, "smtp.finto.invalid", 2525, "")
	exec(t, tn.pool, `INSERT INTO users (email, "firstName", "lastName", "createdAt", "updatedAt") VALUES
		('hard@prova.test', 'Mario', 'Rossi', now(), now()),
		('hard-cancellato@prova.test', 'Vecchio', 'Cancellato', now(), now())`)
	exec(t, tn.pool, `UPDATE users SET "deletedAt" = now() WHERE "firstName" = 'Vecchio'`)
	node := startNode1x(t, tn.pool)

	type caso struct {
		nome  string
		righe []riga
	}
	r := func(to string, mod ...func(*riga)) riga {
		x := riga{To: to}
		for _, m := range mod {
			m(&x)
		}
		return x
	}
	tentativi := func(a, maxA int) func(*riga) {
		return func(x *riga) { x.Attempts, x.MaxAttempts = a, maxA }
	}
	casi := []caso{
		{"successo", []riga{r("ok@prova.test"), r("ok-reply@prova.test", func(x *riga) { x.ReplyTo = "docente@prova.test" })}},
		{"errore temporaneo", []riga{r("temp@prova.test")}},
		{"errore temporaneo al quarto tentativo", []riga{r("temp@prova.test", tentativi(3, 5))}},
		{"backoff al tetto di un'ora", []riga{r("temp@prova.test", tentativi(9, 20))}},
		{"esaurimento dei tentativi", []riga{r("temp@prova.test", tentativi(4, 5))}},
		{"maxAttempts già superato", []riga{r("temp@prova.test", tentativi(7, 5))}},
		{"errore definitivo (hard bounce)", []riga{r("hard@prova.test")}},
		{"hard bounce di un utente cancellato", []riga{r("hard-cancellato@prova.test")}},
		{"hard bounce all'ultimo tentativo", []riga{r("hard@prova.test", tentativi(4, 5))}},
		{"codice 554 ambiguo", []riga{r("ambiguo@prova.test", tentativi(1, 5))}},
		{"errore senza codice", []riga{r("nocode@prova.test")}},
		{"errore lungo troncato", []riga{r("lungo@prova.test")}},
		{"riga non ancora dovuta", []riga{r("ok@prova.test", func(x *riga) { x.NextAttemptIn = time.Hour })}},
	}
	// Batch e priorità: 25 righe, ne partono 20 (BATCH_SIZE), nell'ordine
	// priority ASC, nextAttemptAt ASC.
	var batch []riga
	base := time.Now().Add(-time.Hour)
	for i := range 25 {
		batch = append(batch, r(fmt.Sprintf("ok-%02d@prova.test", i), func(x *riga) {
			x.Priority = []int{9, 5, 1, 5, 0}[i%5]
			x.NextAttempt = base.Add(time.Duration((i*7)%25) * time.Minute)
		}))
	}
	casi = append(casi, caso{"batch e priorità", batch},
		caso{"esiti misti nello stesso batch", []riga{
			r("ok@prova.test"), r("temp@prova.test", tentativi(2, 5)), r("hard@prova.test"),
			r("temp-fine@prova.test", tentativi(4, 5)), r("nocode@prova.test", func(x *riga) { x.Priority = 0 }),
		}})

	run := func(c caso, giro func() []invio1x) esitoCaso {
		resetDB(t, tn.pool)
		for i, x := range c.righe {
			x.Subject = fmt.Sprintf("%s #%02d", c.nome, i)
			insertRow(t, tn.pool, x)
		}
		invii := giro()
		righe, bounced := snapshot(t, tn.pool)
		return esitoCaso{Righe: righe, Bounced: bounced, Invii: invii}
	}
	for _, c := range casi {
		t.Run(c.nome, func(t *testing.T) {
			got1x := run(c, func() []invio1x { return node.tick(t, 0) })
			f := &fakeSender{}
			w := newWorker(t, f, nil, tn)
			gotGo := run(c, func() []invio1x {
				runOnce(t, w, tn)
				out := []invio1x{}
				for _, s := range f.all() {
					out = append(out, invio1x{From: mittente1x(s.Msg), To: s.Msg.To, ReplyTo: s.Msg.ReplyTo, Subject: s.Msg.Subject, HTML: s.Msg.HTML})
				}
				return out
			})
			if !reflect.DeepEqual(got1x, allinea(got1x, gotGo)) {
				t.Errorf("esiti diversi\n1.x: %+v\nGo:  %+v", got1x, gotGo)
			}
			if len(c.righe) > 0 && len(got1x.Righe) != len(c.righe) {
				t.Errorf("righe %d, attese %d", len(got1x.Righe), len(c.righe))
			}
		})
	}

	// Coesistenza: due worker Go e il worker 1.x sulla stessa coda, in
	// parallelo. Ogni riga deve partire una volta sola.
	t.Run("coesistenza con un worker 1.x", func(t *testing.T) {
		resetDB(t, tn.pool)
		const n = 150
		for i := range n {
			insertRow(t, tn.pool, riga{To: fmt.Sprintf("ok-%03d@prova.test", i), Subject: fmt.Sprintf("coesistenza #%03d", i), Priority: i % 3})
		}
		f := &fakeSender{delay: 2 * time.Millisecond}
		var wg sync.WaitGroup
		for range 2 {
			w := newWorkerWith(t, f, nil, config.MailOutbox{BatchSize: 7}, nil, tn)
			wg.Go(func() {
				for {
					r, err := w.RunOnce(context.Background(), tn.id)
					if err != nil {
						t.Error(err)
						return
					}
					if r.Claimed == 0 {
						return
					}
				}
			})
		}
		var invii1x []invio1x
		wg.Go(func() {
			for {
				s := node.tick(t, 2)
				if len(s) == 0 || t.Failed() {
					return
				}
				invii1x = append(invii1x, s...)
			}
		})
		wg.Wait()
		count := map[string]int{}
		for _, s := range invii1x {
			count[s.Subject]++
		}
		for _, s := range f.all() {
			count[s.Msg.Subject]++
		}
		var doppi []string
		for subj, c := range count {
			if c != 1 {
				doppi = append(doppi, fmt.Sprintf("%s×%d", subj, c))
			}
		}
		sort.Strings(doppi)
		if len(count) != n || len(doppi) > 0 {
			t.Fatalf("righe inviate %d/%d, doppioni %v", len(count), n, doppi)
		}
		if c := countStatus(t, tn.pool); c["sent"] != n {
			t.Fatalf("stati %v", c)
		}
		t.Logf("inviate dalla 1.x: %d, dal Go: %d", len(invii1x), len(f.all()))
		if len(invii1x) == 0 || len(f.all()) == 0 {
			t.Logf("attenzione: uno dei due worker non ha inviato nulla, la concorrenza non è stata esercitata")
		}
	})
}
