package mail_test

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/booking"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/mail"
)

var istante = time.Date(2026, 3, 1, 17, 4, 5, 678_900_000, time.UTC)

func newMailer() *mail.Mailer {
	return &mail.Mailer{BaseURL: "https://aule.example.it/", Now: func() time.Time { return istante }}
}

// inTx esegue fn in una transazione e la conferma.
func (f *fixture) inTx(t *testing.T, fn func(tx pgx.Tx) error) {
	t.Helper()
	ctx := context.Background()
	tx, err := f.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := fn(tx); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestIntegrazioneMailConferma(t *testing.T) {
	f := newFixture(t)
	f.resetMutable(t)
	m := newMailer()
	id := f.bookings["base"]
	f.inTx(t, func(tx pgx.Tx) error { return m.BookingEmail(context.Background(), tx, id, booking.MailConfirmation) })

	rows := f.outbox(t)
	if len(rows) != 1 {
		t.Fatalf("righe: %d, attesa 1", len(rows))
	}
	r := rows[0]
	if r.Kind != "confirmation" || r.To != "mario@test.local" || r.Status != "pending" || r.Priority != 5 ||
		r.Attempts != 0 || r.MaxAttempts != 5 || r.ReplyTo != nil || r.LastError != nil || r.SentAt != nil {
		t.Errorf("riga inattesa: %+v", r)
	}
	if deref(r.IdempotencyKey) != "booking:"+itoa(id)+":confirmation" {
		t.Errorf("chiave: %s", deref(r.IdempotencyKey))
	}
	if !r.NextAttemptAt.Equal(istante.Truncate(time.Millisecond)) {
		t.Errorf("nextAttemptAt: %v", r.NextAttemptAt)
	}
	// L'oggetto non ha escape, il corpo sì.
	if r.Subject != "Prenotazione confermata · "+nomeIstituto {
		t.Errorf("oggetto: %q", r.Subject)
	}
	for _, want := range []string{
		"Ciao Mario,",
		"Aula &lt;1&gt; · Sede &quot;Centrale&quot; &amp; Uffici · Primo piano",
		"lunedì 2 marzo 2026", // 08:00 UTC = 09:00 a Roma
		"09:00 – 10:30",       // fuso dell'istituto
		"Lezione",             // etichetta del tipo
		"Scale &amp; arpeggi &lt;op. 10&gt; &quot;veloci&quot;",
		mail.DefaultCopyright,
	} {
		if !strings.Contains(r.BodyHTML, want) {
			t.Errorf("corpo senza %q", want)
		}
	}
}

func TestIntegrazioneMailPreferenzeECheckIn(t *testing.T) {
	f := newFixture(t)
	m := newMailer()
	cases := []struct {
		booking string
		kind    booking.MailKind
		want    int
	}{
		{"noConferme", booking.MailConfirmation, 0},
		{"noConferme", booking.MailBookingApproved, 0},
		{"noConferme", booking.MailCancellation, 1},
		{"noAnnulli", booking.MailCancellation, 0},
		{"noAnnulli", booking.MailBookingRejected, 0},
		{"noAnnulli", booking.MailGhostCancellation, 0},
		{"noAnnulli", booking.MailConfirmation, 1},
		{"noEmail", booking.MailConfirmation, 0},
		{"nullPref", booking.MailConfirmation, 1},
		{"utenteCancellato", booking.MailConfirmation, 0},
		{"prenotazioneCancellata", booking.MailConfirmation, 0},
		{"rimbalzato", booking.MailConfirmation, 0},
		{"ghostEredita", booking.MailGhostCancellation, 1},
		{"ghostEreditaNo", booking.MailGhostCancellation, 0},
		{"ghostEsplicitoNo", booking.MailGhostCancellation, 0},
		{"ghostEsplicitoSi", booking.MailGhostCancellation, 1},
		{"aulaCancellata", booking.MailGhostCancellation, 1}, // aula null: nessun controllo, come la 1.x
		{"aulaOrfana", booking.MailGhostCancellation, 0},     // edificio cancellato: non eredita
	}
	for _, c := range cases {
		f.resetMutable(t)
		f.inTx(t, func(tx pgx.Tx) error {
			return m.BookingEmail(context.Background(), tx, f.bookings[c.booking], c.kind)
		})
		if got := len(f.outbox(t)); got != c.want {
			t.Errorf("%s/%s: %d righe, attese %d", c.booking, c.kind, got, c.want)
		}
	}
	if err := m.BookingEmail(context.Background(), f.pool, f.bookings["base"], "reminder"); !errors.Is(err, mail.ErrUnknownKind) {
		t.Errorf("kind sconosciuto: %v", err)
	}
	if err := m.BookingEmail(context.Background(), f.pool, 999_999, booking.MailConfirmation); err != nil {
		t.Errorf("prenotazione inesistente: %v", err)
	}
}

// Se la transazione del dominio fallisce, nessuna mail resta in coda.
func TestIntegrazioneMailRollback(t *testing.T) {
	f := newFixture(t)
	f.resetMutable(t)
	m := newMailer()
	ctx := context.Background()
	tx, err := f.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// Rilascia la connessione anche se il test si ferma prima: senza, la
	// pulizia del pool aspetta per sempre.
	defer func() { _ = tx.Rollback(context.Background()) }()
	if err := m.BookingEmail(ctx, tx, f.bookings["base"], booking.MailConfirmation); err != nil {
		t.Fatal(err)
	}
	if err := m.AdminsPending(ctx, tx, []int64{f.bookings["pendente"]}); err != nil {
		t.Fatal(err)
	}
	var inTx int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM mail_outbox`).Scan(&inTx); err != nil {
		t.Fatal(err)
	}
	// La conferma più un avviso per ciascuno dei due admin idonei (correzione
	// 077eb8d della 1.x: una riga per admin).
	if inTx != 3 {
		t.Fatalf("righe nella transazione: %d, attese 3", inTx)
	}
	// Il dominio fallisce dopo l'accodamento.
	if _, err := tx.Exec(ctx, `SELECT 1/0`); err == nil {
		t.Fatal("errore atteso")
	}
	_ = tx.Rollback(ctx)
	if got := len(f.outbox(t)); got != 0 {
		t.Fatalf("dopo il rollback: %d righe", got)
	}
}

// Stesso kind due volte (anche nella stessa transazione): una riga sola e la
// transazione resta valida (ON CONFLICT, non errore di unicità).
func TestIntegrazioneMailIdempotenza(t *testing.T) {
	f := newFixture(t)
	f.resetMutable(t)
	m := newMailer()
	ctx := context.Background()
	f.inTx(t, func(tx pgx.Tx) error {
		for range 2 {
			if err := m.BookingEmail(ctx, tx, f.bookings["base"], booking.MailConfirmation); err != nil {
				return err
			}
		}
		_, err := tx.Exec(ctx, `SELECT 1`)
		return err
	})
	f.inTx(t, func(tx pgx.Tx) error { return m.BookingEmail(ctx, tx, f.bookings["base"], booking.MailConfirmation) })
	if got := len(f.outbox(t)); got != 1 {
		t.Fatalf("righe: %d, attesa 1", got)
	}
}

func TestIntegrazioneMailAdminsPending(t *testing.T) {
	f := newFixture(t)
	m := newMailer()
	ctx := context.Background()

	// Serie: una notifica sola, per la prima prenotazione dell'elenco; ogni
	// admin idoneo riceve la sua riga (chiave con :to:<id>, correzione 077eb8d
	// della 1.x) e il testo nomina il richiedente, non l'admin.
	f.resetMutable(t)
	ids := []int64{f.bookings["serie1"], f.bookings["serie2"], f.bookings["serie3"], f.bookings["pendente"], 999_999}
	f.inTx(t, func(tx pgx.Tx) error { return m.AdminsPending(ctx, tx, ids) })
	rows := f.outbox(t)
	if len(rows) != 4 {
		t.Fatalf("righe: %d, attese 4 (serie + pendente, per due admin)", len(rows))
	}
	got := map[string]mailRowSummary{}
	for _, r := range rows {
		if r.Kind != mail.KindPendingAdmin {
			t.Errorf("kind inatteso: %s", r.Kind)
		}
		got[deref(r.IdempotencyKey)] = mailRowSummary{to: r.To, html: r.BodyHTML}
	}
	for _, c := range []struct{ booking, requester string }{{"serie1", "Nino Ann"}, {"pendente", "Mario"}} {
		for _, a := range []struct{ key, email string }{{"admin1", "admin1@test.local"}, {"admin2", "admin2@test.local"}} {
			key := "booking:" + itoa(f.bookings[c.booking]) + ":booking_pending_admin:to:" + itoa(f.users[a.key])
			r, ok := got[key]
			if !ok || r.to != a.email {
				t.Errorf("%s → %s: riga %q mancante o al destinatario sbagliato (%q)", c.booking, a.email, key, r.to)
				continue
			}
			if !strings.Contains(r.html, c.requester) || strings.Contains(r.html, "Anna Admin") || strings.Contains(r.html, "Bruno Admin") {
				t.Errorf("%s → %s: il testo deve nominare %s, non gli admin", c.booking, a.email, c.requester)
			}
		}
	}

	// Primo admin con hard-bounce: resta solo la riga del secondo.
	f.resetMutable(t)
	mustExec(t, f.pool, `UPDATE users SET "emailBouncedAt" = now() WHERE email = 'admin1@test.local'`)
	f.inTx(t, func(tx pgx.Tx) error { return m.AdminsPending(ctx, tx, []int64{f.bookings["pendente"]}) })
	if rows := f.outbox(t); len(rows) != 1 || rows[0].To != "admin2@test.local" {
		t.Fatalf("con il primo admin rimbalzato: %+v", rows)
	}
}

func TestIntegrazioneMailImpostazioni(t *testing.T) {
	f := newFixture(t)
	m := newMailer()
	ctx := context.Background()

	// replyTo solo con l'SMTP del database attivo.
	for _, c := range []struct {
		enabled bool
		host    string
		want    string
	}{{true, "smtp.example.it", "segreteria@example.it"}, {false, "smtp.example.it", "<nil>"}, {true, "", "<nil>"}} {
		f.resetMutable(t)
		mustExec(t, f.pool, `INSERT INTO mail_settings (id, "isEnabled", host, "replyTo", "createdAt", "updatedAt") VALUES (1, $1, $2, 'segreteria@example.it', now(), now())`, c.enabled, c.host)
		f.inTx(t, func(tx pgx.Tx) error { return m.BookingEmail(ctx, tx, f.bookings["base"], booking.MailConfirmation) })
		if rows := f.outbox(t); len(rows) != 1 || deref(rows[0].ReplyTo) != c.want {
			t.Errorf("replyTo con isEnabled=%v host=%q: %+v", c.enabled, c.host, rows)
		}
	}

	// Throttle: 2 mail/ora per destinatario; ne conta una in coda e una
	// inviata 10 minuti fa, non quella di 2 ore fa.
	f.resetMutable(t)
	mustExec(t, f.pool, `INSERT INTO mail_settings (id, "throttlePerRecipientPerHour", "createdAt", "updatedAt") VALUES (1, 2, now(), now())`)
	mustExec(t, f.pool, `INSERT INTO mail_outbox (id, kind, "to", subject, "bodyHtml", status, "sentAt", "nextAttemptAt", "createdAt", "updatedAt") VALUES
		(gen_random_uuid(), 'test', 'mario@test.local', 's', 'b', 'pending', NULL, now(), now(), now()),
		(gen_random_uuid(), 'test', 'mario@test.local', 's', 'b', 'sent', $1::timestamptz - interval '10 minutes', now(), now(), now()),
		(gen_random_uuid(), 'test', 'noann@test.local', 's', 'b', 'sent', $1::timestamptz - interval '2 hours', now(), now(), now()),
		(gen_random_uuid(), 'test', 'noann@test.local', 's', 'b', 'dead', NULL, now(), now(), now())`, istante)
	f.inTx(t, func(tx pgx.Tx) error {
		if err := m.BookingEmail(ctx, tx, f.bookings["base"], booking.MailConfirmation); err != nil {
			return err
		}
		return m.BookingEmail(ctx, tx, f.bookings["noAnnulli"], booking.MailConfirmation)
	})
	var got []string
	for _, r := range f.outbox(t) {
		if r.Kind == "confirmation" {
			got = append(got, r.To)
		}
	}
	if len(got) != 1 || got[0] != "noann@test.local" {
		t.Errorf("throttle: mail accodate a %v, attesa solo noann@test.local", got)
	}

	// Modello personalizzato abilitato (prevale) e disabilitato (default).
	f.resetMutable(t)
	mustExec(t, f.pool, `INSERT INTO mail_templates (kind, subject, "bodyHtml", "isEnabled", "createdAt", "updatedAt") VALUES
		('confirmation', 'Ok {{user.lastName}} {{room.name}}', '<p>{{!booking.purpose}}|{{booking.purpose}}|{{user.matricola}}|{{baseUrl}}|{{now.dateTime}}</p>', true, now(), now()),
		('cancellation', 'mai', 'mai', false, now(), now())`)
	f.inTx(t, func(tx pgx.Tx) error {
		if err := m.BookingEmail(ctx, tx, f.bookings["base"], booking.MailConfirmation); err != nil {
			return err
		}
		return m.BookingEmail(ctx, tx, f.bookings["annullata"], booking.MailCancellation)
	})
	rows := f.outbox(t)
	if len(rows) != 2 {
		t.Fatalf("righe: %d", len(rows))
	}
	if rows[0].Kind != "cancellation" || !strings.HasPrefix(rows[0].Subject, "Prenotazione annullata") ||
		!strings.Contains(rows[0].BodyHTML, "Malattia &#39;improvvisa&#39; &amp; &lt;altro&gt;") {
		t.Errorf("annullamento con modello disabilitato: %q", rows[0].Subject)
	}
	wantBody := `<p>Scale & arpeggi <op. 10> "veloci"|Scale &amp; arpeggi &lt;op. 10&gt; &quot;veloci&quot;||https://aule.example.it|01 mar 2026 · 18:04</p>`
	if rows[1].Subject != "Ok "+cognomeMario+" Aula <1>" || rows[1].BodyHTML != wantBody {
		t.Errorf("modello personalizzato:\n %q\n %q", rows[1].Subject, rows[1].BodyHTML)
	}
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

type mailRowSummary struct{ to, html string }
