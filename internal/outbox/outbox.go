// Package outbox spedisce le mail accodate in mail_outbox dai database degli
// istituti: è il worker di services/mailOutboxScheduler.js della 1.x portato
// alla 2.0 multi-istituto.
//
// Per ogni istituto attivo il worker preleva le righe dovute (status
// 'pending', nextAttemptAt passato) per priorità, con lo stesso lease della
// 1.x: FOR UPDATE SKIP LOCKED più nextAttemptAt spostato avanti di ClaimTTL
// (5 minuti). Più istanze Go, o un worker 1.x sullo stesso database, non
// prendono mai la stessa riga finché il lease è valido; il nuovo
// nextAttemptAt fa da gettone, così una riga ripresa da altri dopo la
// scadenza non viene sovrascritta.
//
// Esiti, identici alla 1.x:
//   - invio riuscito → 'sent', sentAt, lastError NULL;
//   - hard bounce (SMTP 550/551/553/511/521) → 'dead' subito, lastError
//     "[SMTP <codice>] …", e l'utente con quell'indirizzo segnato in
//     emailBouncedAt/emailBouncedReason;
//   - altro errore → attempts+1 e nuovo tentativo dopo 2^attempts × 30s
//     (al massimo MaxBackoff, 1 ora); a maxAttempts la riga diventa 'dead'
//     e nextAttemptAt resta quello del lease.
//
// Pulizia: le righe 'sent' più vecchie di RetentionDays si eliminano (le
// 'dead' restano per l'admin), come pruneMailOutbox della 1.x.
//
// Equità: ogni istituto ha il suo ciclo, ma un istituto lavora un solo
// batch per volta e per ogni batch prende un posto da un semaforo FIFO
// (Concurrency posti in tutto). Un istituto con migliaia di mail torna in
// fondo alla fila dopo ogni batch, così gli altri aspettano al più un batch
// per posto.
//
// Arresto ordinato: annullato il contesto, l'invio in corso si conclude e
// viene registrato; le righe prelevate e non ancora tentate tornano
// disponibili con la loro scadenza originale.
package outbox

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"time"
	"unicode/utf16"
	"uuid"

	"github.com/jackc/pgx/v5/pgtype"
	"golang.org/x/sync/semaphore"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/config"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// Tenants elenca gli istituti da servire (quelli attivi nel registro).
type Tenants interface {
	ActiveTenants(ctx context.Context) ([]uuid.UUID, error)
}

// Conns presta una connessione al database di un istituto per una singola
// operazione; release la restituisce. Il worker non tiene connessioni durante
// l'invio SMTP.
type Conns interface {
	Acquire(ctx context.Context, tenant uuid.UUID) (db tenantdb.DBTX, release func(), err error)
}

// DefaultSettingsTTL è la durata della configurazione SMTP in cache per
// istituto (CACHE_TTL_MS della 1.x).
const DefaultSettingsTTL = time.Minute

// dbTimeout limita le scritture che seguono un invio o l'arresto, fatte con
// un contesto non annullabile.
const dbTimeout = 10 * time.Second

// Options configura il Worker.
type Options struct {
	Tenants Tenants // obbligatorio per Run
	Conns   Conns   // obbligatorio
	Sender  Sender  // obbligatorio
	// Outbox è il tuning; i campi a zero prendono i default della 1.x.
	Outbox config.MailOutbox
	// SMTPEnv è il ripiego SMTP_* (nil o Host vuoto = nessun ripiego).
	SMTPEnv *config.SMTPEnv
	// Key è la chiave AES delle password in mail_settings (DeriveKey).
	Key []byte
	// SettingsTTL è la durata della configurazione in cache (default 1 minuto).
	SettingsTTL time.Duration
	Logger      *slog.Logger     // nil → slog.Default()
	Now         func() time.Time // nil → time.Now
}

// Worker spedisce le righe di mail_outbox di tutti gli istituti.
type Worker struct {
	o   Options
	cfg config.MailOutbox
	log *slog.Logger
	now func() time.Time
	sem *semaphore.Weighted

	mu     sync.Mutex
	states map[uuid.UUID]*tenantState
}

// tenantState è lo stato del worker per un istituto.
type tenantState struct {
	mu sync.Mutex // un batch per volta per istituto

	smtp        *SMTPConfig
	smtpSource  string
	smtpExpires time.Time
	lastPrune   time.Time
}

// New costruisce il worker.
func New(o Options) (*Worker, error) {
	if o.Conns == nil || o.Sender == nil {
		return nil, errors.New("outbox: Conns e Sender sono obbligatori")
	}
	c := o.Outbox
	def := func(v *time.Duration, d time.Duration) {
		if *v <= 0 {
			*v = d
		}
	}
	def(&c.Tick, config.DefaultMailOutboxTick)
	def(&c.ClaimTTL, config.DefaultMailOutboxClaimTTL)
	def(&c.MaxBackoff, config.DefaultMailOutboxMaxBackoff)
	def(&c.PruneEvery, config.DefaultMailOutboxPruneEvery)
	def(&c.RegistryRefresh, config.DefaultWorkerRegistryRefresh)
	def(&c.SMTPTimeout, config.DefaultSMTPTimeout)
	def(&o.SettingsTTL, DefaultSettingsTTL)
	if c.BatchSize <= 0 {
		c.BatchSize = config.DefaultMailOutboxBatchSize
	}
	if c.RetentionDays <= 0 {
		c.RetentionDays = config.DefaultMailOutboxRetentionDays
	}
	if c.Concurrency <= 0 {
		c.Concurrency = config.DefaultMailWorkerConcurrency
	}
	if o.Logger == nil {
		o.Logger = slog.Default()
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	return &Worker{
		o:      o,
		cfg:    c,
		log:    o.Logger.With("scope", "mailOutbox"),
		now:    o.Now,
		sem:    semaphore.NewWeighted(int64(c.Concurrency)),
		states: make(map[uuid.UUID]*tenantState),
	}, nil
}

// Run serve gli istituti finché ctx non viene annullato, poi attende la fine
// dei batch in corso (che rilasciano le righe non tentate) e restituisce nil.
// L'elenco degli istituti si rilegge ogni RegistryRefresh: un istituto nuovo
// parte subito, uno sospeso smette dopo il batch in corso.
func (w *Worker) Run(ctx context.Context) error {
	if w.o.Tenants == nil {
		return errors.New("outbox: Tenants è obbligatorio per Run")
	}
	type loop struct {
		cancel context.CancelFunc
	}
	loops := make(map[uuid.UUID]loop)
	var wg sync.WaitGroup

	refresh := func() {
		ids, err := w.o.Tenants.ActiveTenants(ctx)
		if err != nil {
			if ctx.Err() == nil {
				w.log.Warn("elenco degli istituti non disponibile", "err", err)
			}
			return
		}
		active := make(map[uuid.UUID]bool, len(ids))
		for _, id := range ids {
			active[id] = true
			if _, ok := loops[id]; ok {
				continue
			}
			lctx, cancel := context.WithCancel(ctx)
			loops[id] = loop{cancel: cancel}
			wg.Go(func() { w.tenantLoop(lctx, id) })
		}
		for id, l := range loops {
			if !active[id] {
				l.cancel()
				delete(loops, id)
			}
		}
	}

	w.log.Info("worker della coda mail avviato",
		"tick", w.cfg.Tick.String(), "batch", w.cfg.BatchSize, "lease", w.cfg.ClaimTTL.String(),
		"concurrency", w.cfg.Concurrency)
	refresh()
	t := time.NewTicker(w.cfg.RegistryRefresh)
	defer t.Stop()
	for done := false; !done; {
		select {
		case <-t.C:
			refresh()
		case <-ctx.Done():
			done = true
		}
	}
	for _, l := range loops {
		l.cancel()
	}
	wg.Wait()
	return nil
}

// tenantLoop lavora un istituto: un batch per posto del semaforo; se il
// batch era pieno (arretrato) si rimette subito in fila, altrimenti aspetta
// il tick.
func (w *Worker) tenantLoop(ctx context.Context, id uuid.UUID) {
	log := w.log.With("tenant", id.String())
	for {
		if err := w.sem.Acquire(ctx, 1); err != nil {
			return
		}
		res, err := w.RunOnce(ctx, id)
		w.sem.Release(1)
		if err != nil && ctx.Err() == nil {
			log.Warn("giro della coda fallito", "err", err)
		}
		if ctx.Err() != nil {
			return
		}
		if err == nil && res.Claimed >= w.cfg.BatchSize {
			continue // arretrato: in fondo alla fila del semaforo
		}
		t := time.NewTimer(w.cfg.Tick)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C:
		}
	}
}

// Result riassume un batch.
type Result struct {
	Claimed  int // righe prelevate
	Sent     int // inviate
	Retried  int // fallite, con un nuovo tentativo in programma
	Dead     int // fallite in modo definitivo (maxAttempts o hard bounce)
	Released int // restituite senza tentativo (arresto, lease in scadenza)
	Lost     int // lease perso: la riga era già stata ripresa da altri
	Pruned   int64
}

func (w *Worker) state(id uuid.UUID) *tenantState {
	w.mu.Lock()
	defer w.mu.Unlock()
	st, ok := w.states[id]
	if !ok {
		st = &tenantState{}
		w.states[id] = st
	}
	return st
}

// withQueries esegue fn con una connessione dell'istituto.
func (w *Worker) withQueries(ctx context.Context, id uuid.UUID, fn func(q *tenantdb.Queries) error) error {
	db, release, err := w.o.Conns.Acquire(ctx, id)
	if err != nil {
		return err
	}
	defer release()
	return fn(tenantdb.New(db))
}

// RunOnce esegue un giro per un istituto: pulizia se dovuta, poi un batch
// (prelievo, invio, registrazione degli esiti). Senza SMTP configurato non
// preleva nulla: la coda resta in attesa, come nella 1.x.
func (w *Worker) RunOnce(ctx context.Context, id uuid.UUID) (Result, error) {
	st := w.state(id)
	st.mu.Lock()
	defer st.mu.Unlock()
	log := w.log.With("tenant", id.String())

	var res Result
	if now := w.now(); now.Sub(st.lastPrune) >= w.cfg.PruneEvery {
		st.lastPrune = now
		n, err := w.prune(ctx, id, now)
		if err != nil {
			log.Error("pulizia di mail_outbox fallita", "err", err)
		} else if n > 0 {
			log.Info("pulizia di mail_outbox", "removed", n, "retentionDays", w.cfg.RetentionDays)
		}
		res.Pruned = n
	}

	smtp, err := w.smtpFor(ctx, id, st, log)
	if err != nil || smtp == nil {
		return res, err
	}

	now := w.now().Truncate(time.Microsecond)
	leaseUntil := now.Add(w.cfg.ClaimTTL)
	var rows []tenantdb.OutboxClaimRow
	err = w.withQueries(ctx, id, func(q *tenantdb.Queries) error {
		var err error
		rows, err = q.OutboxClaim(ctx, tenantdb.OutboxClaimParams{
			Now: now, LeaseUntil: leaseUntil, Batch: int32(w.cfg.BatchSize),
		})
		return err
	})
	if err != nil {
		return res, fmt.Errorf("prelievo da mail_outbox: %w", err)
	}
	res.Claimed = len(rows)
	if len(rows) == 0 {
		return res, nil
	}
	// RETURNING non garantisce l'ordine: si torna a quello del prelievo.
	slices.SortStableFunc(rows, func(a, b tenantdb.OutboxClaimRow) int {
		if c := cmp.Compare(a.Priority, b.Priority); c != 0 {
			return c
		}
		return a.PreviousAttemptAt.Compare(b.PreviousAttemptAt)
	})
	w.deliver(ctx, id, *smtp, rows, leaseUntil, &res, log)
	if res.Sent+res.Retried+res.Dead > 0 {
		log.Info("mail outbox tick processed", "ok", res.Sent, "retry", res.Retried, "dead", res.Dead,
			"released", res.Released, "lost", res.Lost)
	}
	return res, nil
}

// smtpFor restituisce la configurazione SMTP dell'istituto, dalla cache se
// ancora valida.
func (w *Worker) smtpFor(ctx context.Context, id uuid.UUID, st *tenantState, log *slog.Logger) (*SMTPConfig, error) {
	now := w.now()
	if now.Before(st.smtpExpires) {
		return st.smtp, nil
	}
	var r settingsResult
	err := w.withQueries(ctx, id, func(q *tenantdb.Queries) error {
		var err error
		r, err = resolveSMTP(ctx, q, w.o.Key, w.o.SMTPEnv)
		return err
	})
	if err != nil {
		return nil, err
	}
	if r.source != st.smtpSource || st.smtpExpires.IsZero() {
		if r.cfg == nil {
			log.Warn("nessuna configurazione SMTP (mail_settings o ambiente): invio sospeso")
		} else {
			log.Info("configurazione SMTP", "source", r.source, "host", r.cfg.Host, "port", r.cfg.Port, "secure", r.cfg.Secure)
		}
	}
	if r.badPassword {
		log.Warn("password SMTP di mail_settings non decifrabile (SETTINGS_ENCRYPTION_KEY diversa da quella della 1.x?): invio senza password")
	}
	st.smtp, st.smtpSource, st.smtpExpires = r.cfg, r.source, now.Add(w.o.SettingsTTL)
	return r.cfg, nil
}

// deliver invia le righe prelevate in ordine e ne registra l'esito.
func (w *Worker) deliver(ctx context.Context, id uuid.UUID, smtp SMTPConfig, rows []tenantdb.OutboxClaimRow,
	leaseUntil time.Time, res *Result, log *slog.Logger) {
	// Le scritture dopo un invio, e il rilascio all'arresto, non vanno perse
	// per l'annullamento del contesto.
	bg := context.WithoutCancel(ctx)
	var sess Session
	var dialErr error
	defer func() {
		if sess != nil {
			_ = sess.Close()
		}
	}()

	for i, row := range rows {
		// Arresto, oppure lease troppo vicino alla scadenza per una
		// connessione più un invio completi: le righe restanti tornano
		// disponibili.
		if ctx.Err() != nil || !w.now().Add(2*w.cfg.SMTPTimeout).Before(leaseUntil) {
			w.release(bg, id, rows[i:], leaseUntil, res, log)
			return
		}
		var sendErr error
		switch {
		case dialErr != nil:
			sendErr = dialErr
		case sess == nil:
			s, err := w.o.Sender.Dial(ctx, smtp)
			if err != nil {
				if ctx.Err() != nil {
					w.release(bg, id, rows[i:], leaseUntil, res, log)
					return
				}
				if !errors.Is(err, ErrDial) {
					err = fmt.Errorf("%w: %w", ErrDial, err)
				}
				dialErr, sendErr = err, err
				break
			}
			sess = s
			fallthrough
		default:
			sendErr = sess.Send(bg, messageFor(row, smtp))
			if errors.Is(sendErr, ErrDial) {
				dialErr = sendErr
			}
		}
		w.record(bg, id, row, leaseUntil, sendErr, res, log)
	}
}

// messageFor compone il messaggio di una riga: replyTo della riga o, in
// mancanza, quello delle impostazioni (row.replyTo || cfg.replyTo).
func messageFor(row tenantdb.OutboxClaimRow, smtp SMTPConfig) Message {
	replyTo := deref(row.ReplyTo)
	if replyTo == "" {
		replyTo = smtp.ReplyTo
	}
	return Message{
		FromName:    smtp.FromName,
		FromAddress: smtp.FromAddress,
		To:          row.To,
		ReplyTo:     replyTo,
		Subject:     row.Subject,
		HTML:        row.BodyHtml,
	}
}

// Backoff è backoffMs della 1.x: 2^attempts × 30s, al massimo maxBackoff.
func Backoff(attempts int, maxBackoff time.Duration) time.Duration {
	if attempts >= 30 {
		return maxBackoff
	}
	return min(time.Duration(1<<attempts)*30*time.Second, maxBackoff)
}

// record registra l'esito di un invio (processOne della 1.x).
func (w *Worker) record(ctx context.Context, id uuid.UUID, row tenantdb.OutboxClaimRow, leaseUntil time.Time,
	sendErr error, res *Result, log *slog.Logger) {
	ctx, cancel := context.WithTimeout(ctx, dbTimeout)
	defer cancel()
	now := w.now()
	rowLog := log.With("id", uuidString(row.ID))

	var n int64
	err := w.withQueries(ctx, id, func(q *tenantdb.Queries) error {
		var err error
		if sendErr == nil {
			n, err = q.OutboxMarkSent(ctx, tenantdb.OutboxMarkSentParams{Now: now, ID: row.ID, LeaseUntil: leaseUntil})
			return err
		}
		lastError := jsSlice(sendErr.Error(), 1000)
		attempts := row.Attempts + 1
		p := tenantdb.OutboxMarkFailedParams{
			Attempts: attempts, Now: now, ID: row.ID, LeaseUntil: leaseUntil,
			// dead: nextAttemptAt resta quello del lease, come nella 1.x.
			NextAttemptAt: leaseUntil,
			Status:        tenantdb.EnumMailOutboxStatusDead,
		}
		code, hard := isHardBounce(sendErr)
		switch {
		case hard:
			p.LastError = ptr(fmt.Sprintf("[SMTP %d] %s", code, lastError))
		case attempts >= row.MaxAttempts:
			p.LastError = &lastError
		default:
			p.LastError = &lastError
			p.Status = tenantdb.EnumMailOutboxStatusPending
			p.NextAttemptAt = now.Add(Backoff(int(attempts), w.cfg.MaxBackoff))
		}
		if n, err = q.OutboxMarkFailed(ctx, p); err != nil || n == 0 {
			return err
		}
		if hard {
			reason := fmt.Sprintf("SMTP %d: %s", code, jsSlice(lastError, 400))
			if _, err := q.OutboxMarkUserBounced(ctx, tenantdb.OutboxMarkUserBouncedParams{
				Now: now, Reason: &reason, Email: row.To,
			}); err != nil {
				rowLog.Warn("failed to mark User as bounced", "err", err)
			}
			rowLog.Warn("hard bounce — marked dead and user bounced", "code", code)
		}
		switch {
		case p.Status == tenantdb.EnumMailOutboxStatusDead:
			res.Dead++
		default:
			res.Retried++
		}
		return nil
	})
	switch {
	case err != nil:
		// La riga resta prelevata: tornerà disponibile alla scadenza del
		// lease (con il rischio di un secondo invio, come nella 1.x).
		rowLog.Error("esito dell'invio non registrato", "err", err, "sent", sendErr == nil)
	case n == 0:
		res.Lost++
		rowLog.Warn("lease perso: la riga era già stata ripresa o modificata", "sent", sendErr == nil)
	case sendErr == nil:
		res.Sent++
	}
}

// release restituisce le righe non tentate con la scadenza originale.
func (w *Worker) release(ctx context.Context, id uuid.UUID, rows []tenantdb.OutboxClaimRow, leaseUntil time.Time,
	res *Result, log *slog.Logger) {
	ctx, cancel := context.WithTimeout(ctx, dbTimeout)
	defer cancel()
	now := w.now()
	err := w.withQueries(ctx, id, func(q *tenantdb.Queries) error {
		for _, row := range rows {
			n, err := q.OutboxRelease(ctx, tenantdb.OutboxReleaseParams{
				PreviousAttemptAt: row.PreviousAttemptAt, Now: now, ID: row.ID, LeaseUntil: leaseUntil,
			})
			if err != nil {
				return err
			}
			res.Released += int(n)
		}
		return nil
	})
	if err != nil {
		// Torneranno comunque disponibili alla scadenza del lease.
		log.Warn("rilascio delle righe prelevate fallito", "err", err, "rows", len(rows))
	}
}

// prune elimina le righe 'sent' più vecchie della retention.
func (w *Worker) prune(ctx context.Context, id uuid.UUID, now time.Time) (int64, error) {
	cutoff := now.AddDate(0, 0, -w.cfg.RetentionDays)
	var n int64
	err := w.withQueries(ctx, id, func(q *tenantdb.Queries) error {
		var err error
		n, err = q.OutboxPruneSent(ctx, &cutoff)
		return err
	})
	return n, err
}

// jsSlice è String.prototype.slice(0, n) di JavaScript: tronca a n unità
// UTF-16 (una coppia surrogata tagliata a metà si perde).
func jsSlice(s string, n int) string {
	units := 0
	for i, r := range s {
		l := utf16.RuneLen(r)
		if l < 0 {
			l = 1
		}
		if units+l > n {
			return s[:i]
		}
		units += l
	}
	return s
}

func uuidString(id pgtype.UUID) string {
	if !id.Valid {
		return ""
	}
	return uuid.UUID(id.Bytes).String()
}

func ptr[T any](v T) *T { return &v }
