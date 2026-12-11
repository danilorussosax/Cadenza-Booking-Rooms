package outbox_test

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/config"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/outbox"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/outbox/smtptest"
)

const leaseTTL = config.DefaultMailOutboxClaimTTL

func TestIntegrazioneInvioRiuscito(t *testing.T) {
	tn := newTenant(t)
	setSMTP(t, tn.pool, "smtp.prova.test", 2525, "")
	ck := newClock()
	f := &fakeSender{}
	w := newWorker(t, f, ck.Now, tn)

	conReply := insertRow(t, tn.pool, riga{To: "mario@prova.test", ReplyTo: "docente@prova.test"})
	senzaReply := insertRow(t, tn.pool, riga{To: "anna@prova.test"})
	futura := insertRow(t, tn.pool, riga{To: "luca@prova.test", NextAttempt: ck.Now().Add(time.Hour)})

	r := runOnce(t, w, tn)
	if r.Claimed != 2 || r.Sent != 2 {
		t.Fatalf("esito %+v", r)
	}
	for _, id := range []uuid.UUID{conReply, senzaReply} {
		s := getRow(t, tn.pool, id)
		if s.Status != "sent" || s.SentAt == nil || !s.SentAt.Equal(ck.Now()) || s.LastError != nil || s.Attempts != 0 {
			t.Fatalf("riga %s: %+v", id, s)
		}
		// nextAttemptAt resta quello del lease, come nella 1.x.
		if !s.NextAttemptAt.Equal(ck.Now().Add(leaseTTL)) {
			t.Fatalf("nextAttemptAt %s", s.NextAttemptAt)
		}
	}
	if s := getRow(t, tn.pool, futura); s.Status != "pending" {
		t.Fatalf("riga futura toccata: %+v", s)
	}
	got := f.all()
	if len(got) != 2 {
		t.Fatalf("invii %d", len(got))
	}
	byTo := map[string]outbox.Message{}
	for _, s := range got {
		byTo[s.Msg.To] = s.Msg
	}
	m := byTo["mario@prova.test"]
	if m.FromName != "Conservatorio Prova" || m.FromAddress != "segreteria@prova.test" || m.ReplyTo != "docente@prova.test" ||
		m.Subject != "Oggetto per mario@prova.test" || m.HTML != "<p>Corpo per mario@prova.test</p>" {
		t.Fatalf("messaggio %+v", m)
	}
	// Senza replyTo nella riga vale quello delle impostazioni.
	if byTo["anna@prova.test"].ReplyTo != "risposte@prova.test" {
		t.Fatalf("replyTo %q", byTo["anna@prova.test"].ReplyTo)
	}
}

func TestIntegrazionePrioritaEBatch(t *testing.T) {
	tn := newTenant(t)
	setSMTP(t, tn.pool, "smtp.prova.test", 2525, "")
	ck := newClock()
	f := &fakeSender{}
	w := newWorkerWith(t, f, ck.Now, config.MailOutbox{BatchSize: 3}, nil, tn)
	base := ck.Now().Add(-time.Hour)
	insertRow(t, tn.pool, riga{To: "p9@prova.test", Priority: 9, NextAttempt: base})
	insertRow(t, tn.pool, riga{To: "p5-tardi@prova.test", Priority: 5, NextAttempt: base.Add(2 * time.Minute)})
	insertRow(t, tn.pool, riga{To: "p5-presto@prova.test", Priority: 5, NextAttempt: base.Add(time.Minute)})
	insertRow(t, tn.pool, riga{To: "p1@prova.test", Priority: 1, NextAttempt: base.Add(30 * time.Minute)})

	if r := runOnce(t, w, tn); r.Claimed != 3 || r.Sent != 3 {
		t.Fatalf("esito %+v", r)
	}
	var order []string
	for _, s := range f.all() {
		order = append(order, s.Msg.To)
	}
	want := "p1@prova.test p5-presto@prova.test p5-tardi@prova.test"
	if strings.Join(order, " ") != want {
		t.Fatalf("ordine %v, atteso %s", order, want)
	}
}

func TestIntegrazioneRetryBackoffEMaxAttempts(t *testing.T) {
	tn := newTenant(t)
	setSMTP(t, tn.pool, "smtp.prova.test", 2525, "")
	ck := newClock()
	f := &fakeSender{}
	w := newWorker(t, f, ck.Now, tn)
	id := insertRow(t, tn.pool, riga{To: "temp@prova.test", MaxAttempts: 4})

	// Tentativi 1..3: pending, attesa 2^n × 30s.
	for n := 1; n <= 3; n++ {
		r := runOnce(t, w, tn)
		if r.Claimed != 1 || r.Retried != 1 {
			t.Fatalf("tentativo %d: %+v", n, r)
		}
		s := getRow(t, tn.pool, id)
		wantNext := ck.Now().Add(outbox.Backoff(n, time.Hour))
		if s.Status != "pending" || s.Attempts != n || !s.NextAttemptAt.Equal(wantNext) ||
			s.LastError == nil || *s.LastError != errTemporaneo || s.SentAt != nil {
			t.Fatalf("tentativo %d: %+v (nextAttemptAt atteso %s)", n, s, wantNext)
		}
		// Prima della scadenza non si riprova.
		ck.Add(outbox.Backoff(n, time.Hour) - time.Second)
		if r := runOnce(t, w, tn); r.Claimed != 0 {
			t.Fatalf("ripresa prima del backoff: %+v", r)
		}
		ck.Add(time.Second)
	}
	// Quarto tentativo = maxAttempts: dead, nextAttemptAt del lease.
	r := runOnce(t, w, tn)
	if r.Dead != 1 {
		t.Fatalf("esito %+v", r)
	}
	s := getRow(t, tn.pool, id)
	if s.Status != "dead" || s.Attempts != 4 || !s.NextAttemptAt.Equal(ck.Now().Add(leaseTTL)) || *s.LastError != errTemporaneo {
		t.Fatalf("dopo maxAttempts: %+v", s)
	}
	ck.Add(24 * time.Hour)
	if r := runOnce(t, w, tn); r.Claimed != 0 {
		t.Fatalf("riga dead ripresa: %+v", r)
	}
	if n := len(f.all()); n != 4 {
		t.Fatalf("tentativi d'invio %d, attesi 4", n)
	}
}

func TestIntegrazioneErroriDefinitiviETemporanei(t *testing.T) {
	tn := newTenant(t)
	setSMTP(t, tn.pool, "smtp.prova.test", 2525, "")
	ck := newClock()
	w := newWorker(t, &fakeSender{}, ck.Now, tn)
	exec(t, tn.pool, `INSERT INTO users (email, "firstName", "lastName", "createdAt", "updatedAt") VALUES
		('hard@prova.test', 'Mario', 'Rossi', now(), now()),
		('hard-cancellato@prova.test', 'Vecchio', 'Cancellato', now(), now())`)
	exec(t, tn.pool, `UPDATE users SET "deletedAt" = now() WHERE "firstName" = 'Vecchio'`)

	hard := insertRow(t, tn.pool, riga{To: "hard@prova.test"})
	insertRow(t, tn.pool, riga{To: "hard-cancellato@prova.test"})
	ambiguo := insertRow(t, tn.pool, riga{To: "ambiguo@prova.test"})
	nocode := insertRow(t, tn.pool, riga{To: "nocode@prova.test", Attempts: 2})
	lungo := insertRow(t, tn.pool, riga{To: "lungo@prova.test"})
	r := runOnce(t, w, tn)
	if r.Dead != 2 || r.Retried != 3 {
		t.Fatalf("esito %+v", r)
	}

	s := getRow(t, tn.pool, hard)
	if s.Status != "dead" || s.Attempts != 1 || *s.LastError != "[SMTP 550] "+errDefinitivo ||
		!s.NextAttemptAt.Equal(ck.Now().Add(leaseTTL)) {
		t.Fatalf("hard bounce: %+v", s)
	}
	var attivo, cancellato *string
	if err := tn.pool.QueryRow(context.Background(), `SELECT
		(SELECT "emailBouncedReason" FROM users WHERE "firstName" = 'Mario'),
		(SELECT "emailBouncedReason" FROM users WHERE "firstName" = 'Vecchio')`).Scan(&attivo, &cancellato); err != nil {
		t.Fatal(err)
	}
	if attivo == nil || *attivo != "SMTP 550: "+errDefinitivo || cancellato != nil {
		t.Fatalf("bounce dell'utente: attivo %v, cancellato %v", attivo, cancellato)
	}

	for id, want := range map[uuid.UUID]struct {
		attempts int
		err      string
	}{ambiguo: {1, errAmbiguo}, nocode: {3, errSenzaCodice}} {
		s := getRow(t, tn.pool, id)
		if s.Status != "pending" || s.Attempts != want.attempts || *s.LastError != want.err ||
			!s.NextAttemptAt.Equal(ck.Now().Add(outbox.Backoff(want.attempts, time.Hour))) {
			t.Fatalf("%s: %+v", want.err, s)
		}
	}
	// lastError troncato a 1000 unità UTF-16, come err.message.slice(0, 1000).
	if s := getRow(t, tn.pool, lungo); len([]rune(*s.LastError)) != 1000 {
		t.Fatalf("lastError di %d caratteri", len([]rune(*s.LastError)))
	}
}

func TestIntegrazioneServerIrraggiungibile(t *testing.T) {
	tn := newTenant(t)
	setSMTP(t, tn.pool, "smtp.prova.test", 2525, "")
	ck := newClock()
	f := &fakeSender{dialErr: outbox.ErrDial}
	w := newWorker(t, f, ck.Now, tn)
	for range 5 {
		insertRow(t, tn.pool, riga{To: "mario@prova.test"})
	}
	r := runOnce(t, w, tn)
	if r.Retried != 5 || f.dials != 1 {
		t.Fatalf("esito %+v, connessioni %d (attesa 1 per batch)", r, f.dials)
	}
	if c := countStatus(t, tn.pool); c["pending"] != 5 {
		t.Fatalf("stati %v", c)
	}
}

func TestIntegrazioneSenzaSMTPNonPreleva(t *testing.T) {
	tn := newTenant(t)
	ck := newClock()
	f := &fakeSender{}
	w := newWorker(t, f, ck.Now, tn)
	id := insertRow(t, tn.pool, riga{To: "mario@prova.test"})
	before := getRow(t, tn.pool, id)
	if r := runOnce(t, w, tn); r.Claimed != 0 {
		t.Fatalf("esito %+v", r)
	}
	// mail_settings presente ma disabilitata: nessun invio.
	exec(t, tn.pool, `INSERT INTO mail_settings (id, "isEnabled", host, "createdAt", "updatedAt") VALUES (1, false, 'smtp.prova.test', now(), now())`)
	ck.Add(2 * outbox.DefaultSettingsTTL)
	if r := runOnce(t, w, tn); r.Claimed != 0 {
		t.Fatalf("esito %+v", r)
	}
	if after := getRow(t, tn.pool, id); !after.NextAttemptAt.Equal(before.NextAttemptAt) || len(f.all()) != 0 {
		t.Fatalf("riga toccata: %+v", after)
	}
}

func TestIntegrazionePasswordCifrata(t *testing.T) {
	tn := newTenant(t)
	ck := newClock()
	f := &fakeSender{}
	env := &config.SMTPEnv{Host: "smtp.ambiente.test", Port: 2526, User: "env-user", Password: "env-pass",
		FromName: "Cadenza", FromAddress: "noreply@cadenza.local"}
	w := newWorkerWith(t, f, ck.Now, config.MailOutbox{}, env, tn)

	// 1) Nessuna mail_settings: ripiego sulle variabili SMTP_*.
	insertRow(t, tn.pool, riga{To: "a@prova.test"})
	runOnce(t, w, tn)
	// 2) mail_settings con la password cifrata dalla 1.x.
	exec(t, tn.pool, `INSERT INTO mail_settings (id, "isEnabled", host, port, secure, username, "passwordEncrypted",
		"fromAddress", "fromName", "createdAt", "updatedAt")
		VALUES (1, true, 'smtp.istituto.test', 465, true, 'utente@istituto.test', $1, NULL, NULL, now(), now())`, blobProva1x)
	ck.Add(2 * outbox.DefaultSettingsTTL)
	insertRow(t, tn.pool, riga{To: "b@prova.test"})
	runOnce(t, w, tn)
	// 3) Password cifrata con un'altra chiave: si invia senza, come la 1.x.
	altra, _ := outbox.DeriveKey("chiave diversa")
	blob, _ := outbox.Encrypt("x", altra)
	exec(t, tn.pool, `UPDATE mail_settings SET "passwordEncrypted" = $1, port = NULL, "fromName" = 'Segreteria', "fromAddress" = 'info@istituto.test'`, blob)
	ck.Add(2 * outbox.DefaultSettingsTTL)
	insertRow(t, tn.pool, riga{To: "c@prova.test"})
	runOnce(t, w, tn)

	got := f.all()
	if len(got) != 3 {
		t.Fatalf("invii %d", len(got))
	}
	want := []outbox.SMTPConfig{
		{Host: "smtp.ambiente.test", Port: 2526, User: "env-user", Password: "env-pass", FromName: "Cadenza", FromAddress: "noreply@cadenza.local"},
		// fromAddress NULL → lo username fa da mittente, senza nome.
		{Host: "smtp.istituto.test", Port: 465, Secure: true, User: "utente@istituto.test", Password: passwordProva1x, FromAddress: "utente@istituto.test"},
		// port NULL → 587.
		{Host: "smtp.istituto.test", Port: 587, Secure: true, User: "utente@istituto.test", FromName: "Segreteria", FromAddress: "info@istituto.test"},
	}
	for i := range want {
		if got[i].Cfg != want[i] {
			t.Errorf("invio %d: %+v\natteso %+v", i, got[i].Cfg, want[i])
		}
	}
}

func TestIntegrazioneLeaseConcorrente(t *testing.T) {
	tn := newTenant(t)
	setSMTP(t, tn.pool, "smtp.prova.test", 2525, "")
	const n = 120
	for i := range n {
		insertRow(t, tn.pool, riga{To: "mario@prova.test", Priority: i % 3, Subject: uuid.NewV4().String()})
	}
	f := &fakeSender{delay: time.Millisecond}
	// Due worker indipendenti (come due istanze) sullo stesso database.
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
	wg.Wait()
	seen := map[string]int{}
	for _, s := range f.all() {
		seen[s.Msg.Subject]++
	}
	if len(seen) != n {
		t.Fatalf("righe inviate %d, attese %d", len(seen), n)
	}
	for subj, c := range seen {
		if c != 1 {
			t.Fatalf("riga %s inviata %d volte", subj, c)
		}
	}
	if c := countStatus(t, tn.pool); c["sent"] != n {
		t.Fatalf("stati %v", c)
	}
}

func TestIntegrazioneLeasePerso(t *testing.T) {
	tn := newTenant(t)
	setSMTP(t, tn.pool, "smtp.prova.test", 2525, "")
	id := insertRow(t, tn.pool, riga{To: "mario@prova.test"})
	f := &fakeSender{hook: func(outbox.Message) {
		// Durante l'invio un altro worker riprende la riga (lease scaduto).
		exec(t, tn.pool, `UPDATE mail_outbox SET "nextAttemptAt" = now() + interval '1 hour' WHERE id = $1`, id)
	}}
	w := newWorker(t, f, nil, tn)
	if r := runOnce(t, w, tn); r.Lost != 1 || r.Sent != 0 {
		t.Fatalf("esito %+v", r)
	}
	if s := getRow(t, tn.pool, id); s.Status != "pending" || s.SentAt != nil {
		t.Fatalf("riga sovrascritta: %+v", s)
	}
}

func TestIntegrazioneArrestoOrdinato(t *testing.T) {
	tn := newTenant(t)
	setSMTP(t, tn.pool, "smtp.prova.test", 2525, "")
	ck := newClock()
	var ids []uuid.UUID
	var original []time.Time
	for i := range 5 {
		next := ck.Now().Add(-time.Duration(10-i) * time.Minute)
		ids = append(ids, insertRow(t, tn.pool, riga{To: "mario@prova.test", NextAttempt: next}))
		original = append(original, next)
	}
	ctx, cancel := context.WithCancel(context.Background())
	inviati := 0
	f := &fakeSender{hook: func(outbox.Message) {
		// Il segnale d'arresto arriva durante il secondo invio.
		if inviati++; inviati == 2 {
			cancel()
		}
	}}
	w := newWorker(t, f, ck.Now, tn)
	r, err := w.RunOnce(ctx, tn.id)
	if err != nil {
		t.Fatal(err)
	}
	// I due invii iniziati si concludono e vengono registrati; gli altri tre
	// tornano disponibili con la scadenza originale e nessun tentativo.
	if r.Sent != 2 || r.Released != 3 {
		t.Fatalf("esito %+v", r)
	}
	for i, id := range ids {
		s := getRow(t, tn.pool, id)
		if i < 2 {
			if s.Status != "sent" {
				t.Fatalf("riga %d: %+v", i, s)
			}
			continue
		}
		if s.Status != "pending" || s.Attempts != 0 || !s.NextAttemptAt.Equal(original[i]) {
			t.Fatalf("riga %d non rilasciata: %+v (atteso %s)", i, s, original[i])
		}
	}
	// Un altro worker le riprende subito.
	if r := runOnce(t, newWorker(t, &fakeSender{}, ck.Now, tn), tn); r.Sent != 3 {
		t.Fatalf("ripresa: %+v", r)
	}
}

func TestIntegrazionePulizia(t *testing.T) {
	tn := newTenant(t)
	ck := newClock()
	w := newWorker(t, &fakeSender{}, ck.Now, tn)
	exec(t, tn.pool, `INSERT INTO mail_outbox (id, kind, "to", subject, "bodyHtml", status, "sentAt", "nextAttemptAt", "createdAt", "updatedAt") VALUES
		(gen_random_uuid(), 'test', 'a@prova.test', 'vecchia', 'b', 'sent', $1::timestamptz - interval '31 days', now(), now(), now()),
		(gen_random_uuid(), 'test', 'a@prova.test', 'recente', 'b', 'sent', $1::timestamptz - interval '29 days', now(), now(), now()),
		(gen_random_uuid(), 'test', 'a@prova.test', 'morta',   'b', 'dead', NULL, now() - interval '90 days', now(), now()),
		(gen_random_uuid(), 'test', 'a@prova.test', 'attesa',  'b', 'pending', NULL, now() + interval '1 day', now(), now())`, ck.Now())
	if r := runOnce(t, w, tn); r.Pruned != 1 {
		t.Fatalf("esito %+v", r)
	}
	if c := countStatus(t, tn.pool); c["sent"] != 1 || c["dead"] != 1 || c["pending"] != 1 {
		t.Fatalf("stati %v", c)
	}
	// La pulizia non si ripete prima di PruneEvery.
	exec(t, tn.pool, `UPDATE mail_outbox SET "sentAt" = now() - interval '60 days' WHERE status = 'sent'`)
	if r := runOnce(t, w, tn); r.Pruned != 0 {
		t.Fatalf("pulizia ripetuta: %+v", r)
	}
	ck.Add(config.DefaultMailOutboxPruneEvery)
	if r := runOnce(t, w, tn); r.Pruned != 1 {
		t.Fatalf("pulizia dopo PruneEvery: %+v", r)
	}
}

func TestIntegrazioneEquitaFraIstituti(t *testing.T) {
	grande, piccolo := newTenant(t), newTenant(t)
	setSMTP(t, grande.pool, "smtp.grande.test", 2525, "")
	setSMTP(t, piccolo.pool, "smtp.piccolo.test", 2525, "")
	const nGrande, nPiccolo, batch = 300, 5, 10
	for range nGrande {
		insertRow(t, grande.pool, riga{To: "mario@grande.test"})
	}
	for range nPiccolo {
		insertRow(t, piccolo.pool, riga{To: "anna@piccolo.test"})
	}
	f := &fakeSender{delay: 2 * time.Millisecond}
	w := newWorkerWith(t, f, nil, config.MailOutbox{BatchSize: batch, Concurrency: 1, Tick: time.Second}, nil, grande, piccolo)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- w.Run(ctx) }()
	deadline := time.Now().Add(60 * time.Second)
	for len(f.all()) < nGrande+nPiccolo && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}

	got := f.all()
	if len(got) != nGrande+nPiccolo {
		t.Fatalf("invii %d, attesi %d", len(got), nGrande+nPiccolo)
	}
	last := -1
	for i, s := range got {
		if s.Host == "smtp.piccolo.test" {
			last = i
		}
	}
	// Con un solo posto e il semaforo FIFO, l'istituto piccolo aspetta al
	// più un batch del grande: tutte le sue mail partono entro i primi
	// 2 batch + le sue, non dopo le 300 del grande.
	if last >= 2*batch+nPiccolo {
		t.Fatalf("l'istituto piccolo ha finito all'invio %d: il grande lo ha bloccato", last)
	}
	if c := countStatus(t, grande.pool); c["sent"] != nGrande {
		t.Fatalf("grande: %v", c)
	}
	if c := countStatus(t, piccolo.pool); c["sent"] != nPiccolo {
		t.Fatalf("piccolo: %v", c)
	}
}

func TestIntegrazioneEndToEndSMTPFinto(t *testing.T) {
	tn := newTenant(t)
	srv := smtptest.Start(t)
	srv.Reject("ignoto@prova.test", "550 5.1.1 <ignoto@prova.test>: utente sconosciuto")
	host, port := srv.Addr()
	setSMTP(t, tn.pool, host, port, "")
	exec(t, tn.pool, `INSERT INTO users (email, "firstName", "lastName", "createdAt", "updatedAt") VALUES ('ignoto@prova.test', 'Ignoto', 'Utente', now(), now())`)

	subject := "Conferma prenotazione · Aula «Verdi»"
	html := `<!doctype html><html><body><h1>Ciao Mario</h1><p>Aula Verdi, giovedì 10:00–11:00 &amp; altro</p></body></html>`
	id := uuid.NewV4()
	exec(t, tn.pool, `INSERT INTO mail_outbox (id, kind, "to", subject, "bodyHtml", priority, status, attempts, "maxAttempts",
		"nextAttemptAt", "createdAt", "updatedAt") VALUES ($1, 'confirmation', 'mario@prova.test', $2, $3, 5, 'pending', 0, 5, now(), now(), now())`,
		id, subject, html)
	rifiutata := insertRow(t, tn.pool, riga{To: "ignoto@prova.test"})

	w := newWorkerWith(t, outbox.GoMailSender{Timeout: 5 * time.Second}, nil, config.MailOutbox{}, nil, tn)
	r := runOnce(t, w, tn)
	if r.Sent != 1 || r.Dead != 1 {
		t.Fatalf("esito %+v", r)
	}
	if s := getRow(t, tn.pool, id); s.Status != "sent" || s.SentAt == nil {
		t.Fatalf("riga: %+v", s)
	}
	mails := srv.Mails()
	if len(mails) != 1 {
		t.Fatalf("ricevute %d", len(mails))
	}
	if mails[0].From != "segreteria@prova.test" || len(mails[0].To) != 1 || mails[0].To[0] != "mario@prova.test" {
		t.Fatalf("busta %+v", mails[0])
	}
	p := smtptest.Parse(t, mails[0].Data)
	if p.From != `"Conservatorio Prova" <segreteria@prova.test>` || p.To != "<mario@prova.test>" ||
		p.ReplyTo != "<risposte@prova.test>" || p.Subject != subject || p.ContentType != "text/html" ||
		strings.TrimSpace(p.HTML) != html {
		t.Fatalf("messaggio %+v", p)
	}
	// Il 550 reale passa per go-mail: hard bounce come nella 1.x.
	s := getRow(t, tn.pool, rifiutata)
	if s.Status != "dead" || s.Attempts != 1 || !strings.HasPrefix(*s.LastError, "[SMTP 550] ") {
		t.Fatalf("rifiutata: %+v", s)
	}
	var bounced bool
	if err := tn.pool.QueryRow(context.Background(), `SELECT "emailBouncedAt" IS NOT NULL FROM users WHERE email = 'ignoto@prova.test'`).Scan(&bounced); err != nil || !bounced {
		t.Fatalf("utente non segnato: %v %v", bounced, err)
	}
}
