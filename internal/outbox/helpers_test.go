package outbox_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/config"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/outbox"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/testpg"
)

// poolConns presta le connessioni da un pool per istituto.
type poolConns map[uuid.UUID]*pgxpool.Pool

func (p poolConns) Acquire(ctx context.Context, id uuid.UUID) (tenantdb.DBTX, func(), error) {
	pool, ok := p[id]
	if !ok {
		return nil, nil, fmt.Errorf("istituto %s sconosciuto", id)
	}
	c, err := pool.Acquire(ctx)
	if err != nil {
		return nil, nil, err
	}
	return c, c.Release, nil
}

type staticTenants []uuid.UUID

func (s staticTenants) ActiveTenants(context.Context) ([]uuid.UUID, error) { return s, nil }

// Esiti del finto trasporto, scelti dal destinatario come nel lato Node del
// confronto (testdata/confronto1x.js).
const (
	errTemporaneo  = "451 4.3.0 Errore temporaneo del server"
	errDefinitivo  = "550 5.1.1 Utente sconosciuto"
	errAmbiguo     = "554 5.0.0 Transazione fallita"
	errSenzaCodice = "Connection timeout"
)

// esitoPer è l'errore che il finto trasporto restituisce per un destinatario.
func esitoPer(to string) error {
	switch {
	case strings.HasPrefix(to, "temp"):
		return &outbox.SMTPError{Code: 451, Msg: errTemporaneo}
	case strings.HasPrefix(to, "hard"):
		return &outbox.SMTPError{Code: 550, Msg: errDefinitivo}
	case strings.HasPrefix(to, "ambiguo"):
		return &outbox.SMTPError{Code: 554, Msg: errAmbiguo}
	case strings.HasPrefix(to, "nocode"):
		return errors.New(errSenzaCodice)
	case strings.HasPrefix(to, "lungo"):
		return errors.New(strings.Repeat("é", 1500))
	}
	return nil
}

// sent è un invio registrato dal finto trasporto.
type sent struct {
	Host string // identifica l'istituto (mail_settings.host)
	Cfg  outbox.SMTPConfig
	Msg  outbox.Message
}

// fakeSender è un Sender senza rete: registra i messaggi e risponde secondo
// esitoPer. Hook, se presente, gira prima di ogni invio.
type fakeSender struct {
	mu      sync.Mutex
	sent    []sent // tutti i tentativi, riusciti o no
	dials   int
	dialErr error
	delay   time.Duration
	hook    func(m outbox.Message)
}

func (f *fakeSender) Dial(_ context.Context, cfg outbox.SMTPConfig) (outbox.Session, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.dials++
	if f.dialErr != nil {
		return nil, f.dialErr
	}
	return &fakeSession{f: f, cfg: cfg}, nil
}

func (f *fakeSender) all() []sent {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]sent(nil), f.sent...)
}

type fakeSession struct {
	f   *fakeSender
	cfg outbox.SMTPConfig
}

func (s *fakeSession) Send(_ context.Context, m outbox.Message) error {
	if s.f.hook != nil {
		s.f.hook(m)
	}
	if s.f.delay > 0 {
		time.Sleep(s.f.delay)
	}
	s.f.mu.Lock()
	s.f.sent = append(s.f.sent, sent{Host: s.cfg.Host, Cfg: s.cfg, Msg: m})
	s.f.mu.Unlock()
	return esitoPer(m.To)
}

func (s *fakeSession) Close() error { return nil }

// clock è un orologio di prova, sicuro per l'uso concorrente.
type clock struct {
	mu sync.Mutex
	t  time.Time
}

func newClock() *clock { return &clock{t: time.Now().Truncate(time.Millisecond)} }

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) Add(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

func quietLogger() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

// tenant è un database d'istituto di prova.
type tenant struct {
	id   uuid.UUID
	pool *pgxpool.Pool
}

func newTenant(t *testing.T) tenant {
	t.Helper()
	return tenant{id: uuid.NewV4(), pool: testpg.TenantDB(t)}
}

func exec(t *testing.T, db *pgxpool.Pool, sql string, args ...any) {
	t.Helper()
	if _, err := db.Exec(context.Background(), sql, args...); err != nil {
		t.Fatalf("%v\n%s", err, sql)
	}
}

// setSMTP abilita mail_settings con l'host dato (nessun server reale: il
// fakeSender non si connette).
func setSMTP(t *testing.T, db *pgxpool.Pool, host string, port int, extra string) {
	t.Helper()
	exec(t, db, `DELETE FROM mail_settings`)
	cols, vals := "", ""
	if extra != "" {
		k, v, _ := strings.Cut(extra, "=")
		cols, vals = ", "+k, ", "+v
	}
	exec(t, db, fmt.Sprintf(`INSERT INTO mail_settings (id, "isEnabled", host, port, "fromAddress", "fromName", "replyTo", "createdAt", "updatedAt"%s)
		VALUES (1, true, $1, $2, 'segreteria@prova.test', 'Conservatorio Prova', 'risposte@prova.test', now(), now()%s)`, cols, vals), host, port)
}

// riga è una riga di mail_outbox da inserire.
type riga struct {
	To          string
	Priority    int
	Attempts    int
	MaxAttempts int
	NextAttempt time.Time // zero = adesso
	// NextAttemptIn, se non zero, vale NextAttempt = istante
	// dell'inserimento + NextAttemptIn: la distanza da updatedAt non dipende
	// da quando il caso è stato preparato.
	NextAttemptIn time.Duration
	ReplyTo       string
	Subject       string
}

func insertRow(t *testing.T, db *pgxpool.Pool, r riga) uuid.UUID {
	t.Helper()
	if r.MaxAttempts == 0 {
		r.MaxAttempts = 5
	}
	if r.Priority == 0 {
		r.Priority = 5
	}
	if r.NextAttemptIn != 0 {
		r.NextAttempt = time.Now().Add(r.NextAttemptIn)
	}
	if r.NextAttempt.IsZero() {
		// Già dovuta anche per l'orologio finto dei test, creato prima della
		// preparazione del database: con un solo secondo di margine, sotto
		// carico la riga risultava nel futuro e non veniva prelevata. Resta
		// crescente con l'ordine di inserimento.
		r.NextAttempt = time.Now().Add(-time.Hour)
	}
	if r.Subject == "" {
		r.Subject = "Oggetto per " + r.To
	}
	var replyTo *string
	if r.ReplyTo != "" {
		replyTo = &r.ReplyTo
	}
	id := uuid.NewV4()
	exec(t, db, `INSERT INTO mail_outbox (id, kind, "to", subject, "bodyHtml", "replyTo", priority, status, attempts,
		"maxAttempts", "nextAttemptAt", "createdAt", "updatedAt")
		VALUES ($1, 'confirmation', $2, $3, $4, $5, $6, 'pending', $7, $8, $9, now(), now())`,
		id, r.To, r.Subject, "<p>Corpo per "+r.To+"</p>", replyTo, r.Priority, r.Attempts, r.MaxAttempts, r.NextAttempt)
	return id
}

// statoRiga è lo stato di una riga di mail_outbox.
type statoRiga struct {
	Status        string
	Attempts      int
	MaxAttempts   int
	NextAttemptAt time.Time
	LastError     *string
	SentAt        *time.Time
	UpdatedAt     time.Time
}

func getRow(t *testing.T, db *pgxpool.Pool, id uuid.UUID) statoRiga {
	t.Helper()
	var s statoRiga
	err := db.QueryRow(context.Background(), `SELECT status::text, attempts, "maxAttempts", "nextAttemptAt", "lastError", "sentAt", "updatedAt"
		FROM mail_outbox WHERE id = $1`, id).Scan(&s.Status, &s.Attempts, &s.MaxAttempts, &s.NextAttemptAt, &s.LastError, &s.SentAt, &s.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("riga %s assente", id)
	}
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func countStatus(t *testing.T, db *pgxpool.Pool) map[string]int {
	t.Helper()
	rows, err := db.Query(context.Background(), `SELECT status::text, count(*) FROM mail_outbox GROUP BY status`)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]int{}
	for rows.Next() {
		var s string
		var n int
		if err := rows.Scan(&s, &n); err != nil {
			t.Fatal(err)
		}
		out[s] = n
	}
	return out
}

// newWorker costruisce un worker sui tenant dati con il tuning della 1.x.
func newWorker(t *testing.T, s outbox.Sender, now func() time.Time, ts ...tenant) *outbox.Worker {
	t.Helper()
	return newWorkerWith(t, s, now, config.MailOutbox{}, nil, ts...)
}

func newWorkerWith(t *testing.T, s outbox.Sender, now func() time.Time, o config.MailOutbox, env *config.SMTPEnv, ts ...tenant) *outbox.Worker {
	t.Helper()
	conns := poolConns{}
	var ids staticTenants
	for _, tn := range ts {
		conns[tn.id] = tn.pool
		ids = append(ids, tn.id)
	}
	w, err := outbox.New(outbox.Options{
		Tenants: ids, Conns: conns, Sender: s, Outbox: o, SMTPEnv: env,
		Key: chiave1x(t), Logger: quietLogger(), Now: now,
	})
	if err != nil {
		t.Fatal(err)
	}
	return w
}

func runOnce(t *testing.T, w *outbox.Worker, tn tenant) outbox.Result {
	t.Helper()
	r, err := w.RunOnce(context.Background(), tn.id)
	if err != nil {
		t.Fatal(err)
	}
	return r
}
