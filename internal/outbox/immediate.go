package outbox

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/config"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// Immediate è l'invio sincrono delle mail di sicurezza dal core
// (sendSecurityEmail della 1.x, deliver: 'security'): codici 2FA e link di
// reset devono arrivare mentre l'utente aspetta, senza il giro del worker.
//
// Il chiamante ha già accodato la riga in mail_outbox (come oggi). DeliverNow
// la preleva con lo stesso lease del worker (nessun worker la spedisce una
// seconda volta), la invia con lo stesso Sender del worker entro Timeout e:
//
//   - se l'invio riesce, elimina la riga: come nella 1.x una mail di
//     sicurezza consegnata subito non lascia tracce in coda (né il codice né
//     il link restano a riposo nel database);
//   - se l'SMTP non è configurato, il prelievo non riesce o l'invio fallisce,
//     la riga resta pending con la sua scadenza originale e la spedirà il
//     worker, come il ripiego sulla coda della 1.x.
//
// È sicuro per l'uso concorrente; lo zero value non è utilizzabile (serve
// Sender).
type Immediate struct {
	// Sender è lo stesso del worker (GoMailSender). Obbligatorio.
	Sender Sender
	// Key è la chiave delle password in mail_settings (DeriveKey).
	Key []byte
	// SMTPEnv è il ripiego SMTP_* (nil = nessuno).
	SMTPEnv *config.SMTPEnv
	// Timeout limita connessione e invio; 0 → DefaultImmediateTimeout.
	Timeout time.Duration
	// Now è l'orologio; nil → time.Now.
	Now func() time.Time
	// Logger; nil → slog.Default().
	Logger *slog.Logger
}

// DefaultImmediateTimeout è il tempo concesso all'invio sincrono: breve,
// perché l'utente aspetta la risposta del login (connectionTimeout e
// greetingTimeout di 5 s della 1.x).
const DefaultImmediateTimeout = 5 * time.Second

// ErrNotDelivered segnala che la mail non è partita subito ed è rimasta in
// coda per il worker.
var ErrNotDelivered = errors.New("outbox: invio immediato non riuscito, la mail resta in coda")

// DeliverNow prova a spedire subito la riga id appena accodata sulla
// connessione db. nil = consegnata (riga eliminata); un errore che avvolge
// ErrNotDelivered = la riga resta in coda e la spedirà il worker; altri
// errori sono guasti del database (la riga, se c'è, resta comunque
// recuperabile dal worker alla scadenza del lease).
func (d *Immediate) DeliverNow(ctx context.Context, db tenantdb.DBTX, id pgtype.UUID) error {
	if d.Sender == nil {
		return errors.New("outbox: Immediate senza Sender")
	}
	now := time.Now
	if d.Now != nil {
		now = d.Now
	}
	log := d.Logger
	if log == nil {
		log = slog.Default()
	}
	timeout := d.Timeout
	if timeout <= 0 {
		timeout = DefaultImmediateTimeout
	}
	q := tenantdb.New(db)

	r, err := resolveSMTP(ctx, q, d.Key, d.SMTPEnv)
	if err != nil {
		return err
	}
	if r.cfg == nil {
		return fmt.Errorf("%w: SMTP non configurato", ErrNotDelivered)
	}

	// Lease: abbastanza lungo da coprire connessione e invio più le
	// scritture, poi la riga torna comunque al worker.
	t := now().Truncate(time.Microsecond)
	leaseUntil := t.Add(2*timeout + dbTimeout)
	row, err := q.OutboxClaimOne(ctx, tenantdb.OutboxClaimOneParams{LeaseUntil: leaseUntil, Now: t, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		// Già presa dal worker (o non ancora dovuta): ci pensa lui.
		return fmt.Errorf("%w: riga già prelevata", ErrNotDelivered)
	}
	if err != nil {
		return err
	}

	sendCtx, cancel := context.WithTimeout(ctx, timeout)
	sendErr := d.send(sendCtx, *r.cfg, row)
	cancel()

	bg, cancel := context.WithTimeout(context.WithoutCancel(ctx), dbTimeout)
	defer cancel()
	if sendErr == nil {
		if _, err := q.OutboxDeleteDelivered(bg, tenantdb.OutboxDeleteDeliveredParams{ID: id, LeaseUntil: leaseUntil}); err != nil {
			// Mail partita ma riga rimasta: il worker la rispedirebbe alla
			// scadenza del lease. Meglio un doppio codice che nessuno.
			log.WarnContext(ctx, "mail di sicurezza inviata ma non tolta dalla coda", "err", err)
		}
		return nil
	}
	if _, err := q.OutboxRelease(bg, tenantdb.OutboxReleaseParams{
		PreviousAttemptAt: row.PreviousAttemptAt, Now: now(), ID: id, LeaseUntil: leaseUntil,
	}); err != nil {
		log.WarnContext(ctx, "mail di sicurezza: rilascio della riga fallito (tornerà al worker alla scadenza del lease)", "err", err)
	}
	log.WarnContext(ctx, "security email sync send failed, falling back to outbox", "err", sendErr)
	return fmt.Errorf("%w: %w", ErrNotDelivered, sendErr)
}

func (d *Immediate) send(ctx context.Context, smtp SMTPConfig, row tenantdb.OutboxClaimOneRow) error {
	sess, err := d.Sender.Dial(ctx, smtp)
	if err != nil {
		return err
	}
	defer func() { _ = sess.Close() }()
	return sess.Send(ctx, messageFor(tenantdb.OutboxClaimRow(row), smtp))
}
