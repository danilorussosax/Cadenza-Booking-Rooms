package mail_test

import (
	"bufio"
	"context"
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

	"github.com/jackc/pgx/v5"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/booking"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/mail"
)

// EnvConfronto1x attiva il confronto con la 1.x: lo stesso database del test
// è aperto dalla 1.x (testdata/confronto1x.js, emailService.js su
// PostgreSQL) e dal Go; per ogni caso entrambi scrivono le righe di
// mail_outbox, che devono coincidere in tutto tranne id e timestamp.
// Richiede node e backend/node_modules.
//
//	CADENZA_CONFRONTO_1X=1 CADENZA_TEST_DATABASE_URL=… go test ./internal/mail -run Confronto1x
const EnvConfronto1x = "CADENZA_CONFRONTO_1X"

// Fuso di INSTITUTION_TZ della 1.x e di Mailer.Location: diverso da quello
// dell'istituto, per vedere il ripiego quando Institute.timezone è NULL.
const fusoDiRipiego = "America/New_York"

const frontendURL = "https://aule.example.it/"

type caso1x struct {
	nome    string
	setup   []string
	op      string // "booking" | "reminder" | "admins"
	booking string
	kind    booking.MailKind
	// serie: per "admins", le prenotazioni passate al Go; la 1.x riceve la
	// prima, come bookSeries (created[0]).
	serie []string
	// righe attese: controllo di senso oltre all'uguaglianza.
	righe int
}

func casiConfronto1x(f *fixture) []caso1x {
	tpl := func(kind, subject, body string, enabled bool) string {
		return fmt.Sprintf(`INSERT INTO mail_templates (kind, subject, "bodyHtml", "isEnabled", "createdAt", "updatedAt") VALUES (%s, %s, %s, %t, now(), now())`,
			quote(kind), quote(subject), quote(body), enabled)
	}
	tuttoIlContesto := `<ul>{{#if user}}<li>u:{{user.firstName}}|{{user.lastName}}|{{user.email}}|{{user.matricola}}</li>{{/if}}` +
		`<li>b:{{booking.type}}|{{booking.purpose}}|{{!booking.purpose}}|{{booking.cancelReason}}|{{booking.dateLong}}|{{booking.dateShort}}|{{booking.timeRange}}|{{booking.startTime}}|{{booking.endTime}}|{{booking.duration}}</li>` +
		`<li>r:{{room.name}}|{{room.floor}}|{{room.capacity}}|{{building.name}}{{#if room.capacity}}|con capienza{{/if}}{{#if booking.purpose}}|con titolo{{/if}}</li>` +
		`<li>i:{{institute.name}}|{{institute.copyright}}|{{now.dateTime}}|{{now.date}}|{{now.time}}|{{baseUrl}}</li>` +
		`<li>x:{{extra.requesterName}}|{{extra.requesterEmail}}|{{extra}}|{{user}}|{{manca}}|{{ user.firstName }}</li></ul>`
	soggetto := `{{institute.name}} · {{user.lastName}} · {{room.name}} {{booking.purpose}}`

	var casi []caso1x
	add := func(c caso1x) { casi = append(casi, c) }

	for _, k := range []booking.MailKind{booking.MailConfirmation, booking.MailCancellation, booking.MailBookingApproved, booking.MailBookingRejected, booking.MailGhostCancellation} {
		add(caso1x{nome: string(k) + "/predefinito", op: "booking", booking: "base", kind: k, righe: 1})
		add(caso1x{nome: string(k) + "/annullata", op: "booking", booking: "annullata", kind: k, righe: 1})
		add(caso1x{nome: string(k) + "/personalizzato", op: "booking", booking: "ghostEsplicitoSi", kind: k, righe: 1,
			setup: []string{tpl(string(k), soggetto, tuttoIlContesto, true)}})
		add(caso1x{nome: string(k) + "/personalizzato disabilitato", op: "booking", booking: "annullata", kind: k, righe: 1,
			setup: []string{tpl(string(k), "mai", "mai", false)}})
		add(caso1x{nome: string(k) + "/preferenze NULL, tipo NULL", op: "booking", booking: "nullPref", kind: k,
			righe: map[bool]int{true: 0, false: 1}[k == booking.MailGhostCancellation]})
		add(caso1x{nome: string(k) + "/email disattivate", op: "booking", booking: "noEmail", kind: k})
		add(caso1x{nome: string(k) + "/utente cancellato", op: "booking", booking: "utenteCancellato", kind: k})
		add(caso1x{nome: string(k) + "/prenotazione cancellata", op: "booking", booking: "prenotazioneCancellata", kind: k})
		add(caso1x{nome: string(k) + "/hard-bounce", op: "booking", booking: "rimbalzato", kind: k})
	}
	for _, c := range []struct {
		booking string
		kind    booking.MailKind
		righe   int
	}{
		{"noConferme", booking.MailConfirmation, 0},
		{"noConferme", booking.MailBookingApproved, 0},
		{"noConferme", booking.MailCancellation, 1},
		{"noConferme", booking.MailBookingRejected, 1},
		{"noAnnulli", booking.MailCancellation, 0},
		{"noAnnulli", booking.MailBookingRejected, 0},
		{"noAnnulli", booking.MailGhostCancellation, 0},
		{"noAnnulli", booking.MailConfirmation, 1},
		{"ghostEredita", booking.MailGhostCancellation, 1},
		{"ghostEreditaNo", booking.MailGhostCancellation, 0},
		{"ghostEsplicitoNo", booking.MailGhostCancellation, 0},
		{"aulaCancellata", booking.MailGhostCancellation, 1},
		{"aulaCancellata", booking.MailConfirmation, 1},
		{"aulaOrfana", booking.MailGhostCancellation, 0},
		{"aulaOrfana", booking.MailConfirmation, 1},
		{"lunga", booking.MailConfirmation, 1},
	} {
		add(caso1x{nome: fmt.Sprintf("%s/%s", c.kind, c.booking), op: "booking", booking: c.booking, kind: c.kind, righe: c.righe})
	}

	// Promemoria (job "reminder" del worker): utente intero, matricola compresa.
	for _, c := range []struct {
		booking string
		righe   int
		setup   []string
	}{
		{"base", 1, nil},
		{"lunga", 1, nil},
		{"annullata", 1, nil},
		{"ghostEsplicitoSi", 1, []string{tpl(mail.KindReminder, soggetto, tuttoIlContesto, true)}},
		{"nullPref", 1, nil},
		{"noEmail", 0, nil},
		{"utenteCancellato", 0, nil},
		{"prenotazioneCancellata", 0, nil},
		{"rimbalzato", 0, nil},
		{"aulaCancellata", 1, nil},
		{"base", 0, []string{`UPDATE users SET "notifyOnReminder" = false WHERE email = 'mario@test.local'`}},
		{"base", 1, []string{`UPDATE users SET "notifyOnReminder" = NULL WHERE email = 'mario@test.local'`}},
	} {
		nome := "reminder/" + c.booking
		if len(c.setup) > 0 {
			nome += fmt.Sprintf("/variante %d", len(casi))
		}
		add(caso1x{nome: nome, op: "reminder", booking: c.booking, righe: c.righe, setup: c.setup})
	}

	// Istituto, impostazioni, coda.
	add(caso1x{nome: "istituto senza fuso, con copyright", op: "booking", booking: "base", kind: booking.MailConfirmation, righe: 1,
		setup: []string{`UPDATE institutes SET timezone = NULL, copyright = '© 2026 <Conservatorio> & "soci"'`}})
	add(caso1x{nome: "istituto con fuso vuoto e nome vuoto", op: "booking", booking: "base", kind: booking.MailCancellation, righe: 1,
		setup: []string{`UPDATE institutes SET timezone = '', name = ''`}})
	add(caso1x{nome: "istituto in un altro fuso", op: "booking", booking: "lunga", kind: booking.MailConfirmation, righe: 1,
		setup: []string{`UPDATE institutes SET timezone = 'Asia/Tokyo'`}})
	add(caso1x{nome: "istituto cancellato", op: "booking", booking: "base", kind: booking.MailConfirmation, righe: 1,
		setup: []string{`UPDATE institutes SET "deletedAt" = now()`, tpl("confirmation", soggetto, tuttoIlContesto, true)}})
	add(caso1x{nome: "replyTo con SMTP attivo", op: "booking", booking: "base", kind: booking.MailConfirmation, righe: 1,
		setup: []string{`INSERT INTO mail_settings (id, "isEnabled", host, port, "replyTo", "createdAt", "updatedAt") VALUES (1, true, '127.0.0.1', 1, 'segreteria@example.it', now(), now())`}})
	add(caso1x{nome: "replyTo con SMTP disattivato", op: "booking", booking: "base", kind: booking.MailConfirmation, righe: 1,
		setup: []string{`INSERT INTO mail_settings (id, "isEnabled", host, "replyTo", "createdAt", "updatedAt") VALUES (1, false, '127.0.0.1', 'segreteria@example.it', now(), now())`}})
	add(caso1x{nome: "throttle superato", op: "booking", booking: "base", kind: booking.MailConfirmation,
		setup: []string{
			`INSERT INTO mail_settings (id, "throttlePerRecipientPerHour", "createdAt", "updatedAt") VALUES (1, 2, now(), now())`,
			`INSERT INTO mail_outbox (id, kind, "to", subject, "bodyHtml", status, "sentAt", "nextAttemptAt", "createdAt", "updatedAt") VALUES
			  (gen_random_uuid(), 'test', 'mario@test.local', 's', 'b', 'pending', NULL, now(), now(), now()),
			  (gen_random_uuid(), 'test', 'mario@test.local', 's', 'b', 'sent', now() - interval '10 minutes', now(), now(), now())`,
		}})
	add(caso1x{nome: "throttle non superato", op: "booking", booking: "base", kind: booking.MailConfirmation, righe: 1,
		setup: []string{
			`INSERT INTO mail_settings (id, "throttlePerRecipientPerHour", "createdAt", "updatedAt") VALUES (1, 2, now(), now())`,
			`INSERT INTO mail_outbox (id, kind, "to", subject, "bodyHtml", status, "sentAt", "nextAttemptAt", "createdAt", "updatedAt") VALUES
			  (gen_random_uuid(), 'test', 'mario@test.local', 's', 'b', 'sent', now() - interval '2 hours', now(), now(), now()),
			  (gen_random_uuid(), 'test', 'mario@test.local', 's', 'b', 'dead', NULL, now(), now(), now())`,
		}})
	add(caso1x{nome: "chiave già in coda", op: "booking", booking: "base", kind: booking.MailConfirmation,
		setup: []string{fmt.Sprintf(`INSERT INTO mail_outbox (id, kind, "to", subject, "bodyHtml", "idempotencyKey", status, "nextAttemptAt", "createdAt", "updatedAt") VALUES
			  (gen_random_uuid(), 'confirmation', 'altro@test.local', 's', 'b', 'booking:%d:confirmation', 'sent', now(), now(), now())`, f.bookings["base"])}})
	add(caso1x{nome: "oggetto troppo lungo", op: "booking", booking: "base", kind: booking.MailConfirmation,
		setup: []string{tpl("confirmation", strings.Repeat("{{institute.name}}", 14), "corpo", true)}})
	add(caso1x{nome: "oggetto vuoto dopo il rendering", op: "booking", booking: "base", kind: booking.MailConfirmation,
		setup: []string{tpl("confirmation", "{{manca}}", "corpo", true)}})

	// Admin. Dopo la correzione 077eb8d (1.x) ogni admin idoneo riceve la sua
	// riga (chiave con :to:<id>) e il testo parla del richiedente. La 1.x le
	// accoda in parallelo: il confronto ordina le righe per destinatario. Molti
	// casi lasciano un solo admin idoneo per tenere le uscite brevi.
	soloAdmin1 := `UPDATE users SET "emailNotifications" = false WHERE email = 'admin2@test.local'`
	add(caso1x{nome: "admin/predefinito", op: "admins", serie: []string{"pendente"}, righe: 1, setup: []string{soloAdmin1}})
	add(caso1x{nome: "admin/personalizzato", op: "admins", serie: []string{"pendente"}, righe: 1,
		setup: []string{soloAdmin1, tpl(mail.KindPendingAdmin, soggetto, tuttoIlContesto, true)}})
	add(caso1x{nome: "admin/serie", op: "admins", serie: f.series, righe: 1,
		setup: []string{soloAdmin1, tpl(mail.KindPendingAdmin, soggetto, tuttoIlContesto, true)}})
	add(caso1x{nome: "admin/richiedente cancellato", op: "admins", serie: []string{"pendenteSenzaUtente"}, righe: 1,
		setup: []string{soloAdmin1, tpl(mail.KindPendingAdmin, soggetto, tuttoIlContesto, true)}})
	add(caso1x{nome: "admin/primo admin con hard-bounce", op: "admins", serie: []string{"pendente"}, righe: 1,
		setup: []string{`UPDATE users SET "emailBouncedAt" = now() WHERE email = 'admin1@test.local'`}})
	add(caso1x{nome: "admin/tutti con hard-bounce", op: "admins", serie: []string{"pendente"},
		setup: []string{`UPDATE users SET "emailBouncedAt" = now() WHERE email IN ('admin1@test.local', 'admin2@test.local')`}})
	add(caso1x{nome: "admin/più admin idonei", op: "admins", serie: []string{"pendente"}, righe: 2})
	return casi
}

func TestIntegrazioneConfronto1xMail(t *testing.T) {
	if os.Getenv(EnvConfronto1x) != "1" {
		t.Skipf("%s non impostata: confronto con la 1.x saltato", EnvConfronto1x)
	}
	f := newFixture(t) // salta anche se manca il Postgres dei test
	node := startNode1x(t, f)

	loc, err := time.LoadLocation(fusoDiRipiego)
	if err != nil {
		t.Fatal(err)
	}
	// Orologio fisso vicino all'ora reale: la 1.x usa Date.now() per la
	// finestra del throttle, i casi stanno lontani dai bordi.
	now := time.Now().UTC().Truncate(time.Minute).Add(30 * time.Second)
	m := &mail.Mailer{BaseURL: frontendURL, Location: loc, Now: func() time.Time { return now }}
	ctx := context.Background()

	for _, c := range casiConfronto1x(f) {
		t.Run(c.nome, func(t *testing.T) {
			f.resetMutable(t)
			for _, s := range c.setup {
				mustExec(t, f.pool, s)
			}
			before := ids(f.outbox(t))

			// 1.x
			cmd := map[string]any{"op": c.op, "now": now.Format(time.RFC3339Nano)}
			switch c.op {
			case "booking":
				cmd["id"], cmd["kind"] = f.bookings[c.booking], c.kind
			case "reminder":
				cmd["id"] = f.bookings[c.booking]
			default:
				cmd["id"] = f.bookings[c.serie[0]]
			}
			res := node.run(t, cmd)
			if res.SendMail != 0 {
				t.Fatalf("la 1.x ha tentato %d invii SMTP", res.SendMail)
			}
			nodeRows := f.newRows(t, before)

			// 2.0
			f.inTx(t, func(tx pgx.Tx) error {
				switch c.op {
				case "booking":
					return m.BookingEmail(ctx, tx, f.bookings[c.booking], c.kind)
				case "reminder":
					return m.Reminder(ctx, tx, f.bookings[c.booking])
				}
				var list []int64
				for _, k := range c.serie {
					list = append(list, f.bookings[k])
				}
				return m.AdminsPending(ctx, tx, list)
			})
			goRows := f.newRows(t, before)

			if len(nodeRows) != c.righe {
				t.Errorf("la 1.x ha scritto %d righe, attese %d", len(nodeRows), c.righe)
			}
			if len(goRows) != len(nodeRows) {
				t.Fatalf("righe: go %d, 1.x %d\n go:  %v\n 1.x: %v", len(goRows), len(nodeRows), summary(goRows), summary(nodeRows))
			}
			// Ordine indipendente dall'inserimento (la 1.x accoda in parallelo).
			byRecipient := func(rows []outboxRow) {
				sort.Slice(rows, func(a, b int) bool {
					if rows[a].To != rows[b].To {
						return rows[a].To < rows[b].To
					}
					return deref(rows[a].IdempotencyKey) < deref(rows[b].IdempotencyKey)
				})
			}
			byRecipient(goRows)
			byRecipient(nodeRows)
			for i := range goRows {
				g, n := goRows[i], nodeRows[i]
				g.ID, n.ID = "", ""
				g.NextAttemptAt, n.NextAttemptAt = time.Time{}, time.Time{}
				if !reflect.DeepEqual(g, n) {
					t.Errorf("riga %d diversa:\n%s", i, diffRows(g, n))
				}
			}
		})
	}
}

// newRows restituisce (ed elimina) le righe di mail_outbox non presenti in
// before.
func (f *fixture) newRows(t *testing.T, before map[string]bool) []outboxRow {
	t.Helper()
	var out []outboxRow
	for _, r := range f.outbox(t) {
		if !before[r.ID] {
			out = append(out, r)
			mustExec(t, f.pool, `DELETE FROM mail_outbox WHERE id = $1`, r.ID)
		}
	}
	return out
}

func ids(rows []outboxRow) map[string]bool {
	m := map[string]bool{}
	for _, r := range rows {
		m[r.ID] = true
	}
	return m
}

func summary(rows []outboxRow) []string {
	var s []string
	for _, r := range rows {
		s = append(s, r.Kind+"→"+r.To+" "+r.Subject)
	}
	return s
}

func diffRows(g, n outboxRow) string {
	var b strings.Builder
	gv, nv := reflect.ValueOf(g), reflect.ValueOf(n)
	for i := range gv.NumField() {
		a, c := fmt.Sprintf("%v", deepVal(gv.Field(i))), fmt.Sprintf("%v", deepVal(nv.Field(i)))
		if a != c {
			fmt.Fprintf(&b, " %s:\n  go:  %q\n  1.x: %q\n", gv.Type().Field(i).Name, a, c)
		}
	}
	return b.String()
}

func deepVal(v reflect.Value) any {
	if v.Kind() == reflect.Pointer {
		if v.IsNil() {
			return "<nil>"
		}
		return v.Elem().Interface()
	}
	return v.Interface()
}

func quote(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

// node1x è il processo node di testdata/confronto1x.js.
type node1x struct {
	stdin io.WriteCloser
	out   *bufio.Scanner
}

type risposta1x struct {
	Ready           bool   `json:"ready"`
	OK              bool   `json:"ok"`
	Error           string `json:"error"`
	CreateTransport int    `json:"createTransport"`
	SendMail        int    `json:"sendMail"`
}

func startNode1x(t *testing.T, f *fixture) *node1x {
	t.Helper()
	root := moduleRoot(t)
	nodeBin, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node non trovato: confronto con la 1.x saltato")
	}
	if _, err := os.Stat(filepath.Join(root, "backend", "node_modules")); err != nil {
		t.Skip("backend/node_modules assente (npm ci in backend/): confronto con la 1.x saltato")
	}
	cfg := f.pool.Config().ConnConfig

	ctx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(ctx, nodeBin, filepath.Join(root, "internal", "mail", "testdata", "confronto1x.js"), filepath.Join(root, "backend"))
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
		// Nessun SMTP da ambiente (dotenv non sovrascrive le variabili già
		// definite, anche vuote): la 1.x accoda e non invia.
		"SMTP_HOST=",
		"SMTP_PORT=",
		"SMTP_USER=",
		"SMTP_PASS=",
		"SMTP_FROM=",
		"FRONTEND_URL="+frontendURL,
		"APP_URL=",
		"INSTITUTION_TZ="+fusoDiRipiego,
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
				t.Logf("stderr della 1.x:\n%s", tail(string(out), 4000))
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

func (n *node1x) read(t *testing.T) risposta1x {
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

func (n *node1x) run(t *testing.T, cmd map[string]any) risposta1x {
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
