package mailadminapi

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/config"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/outbox"
)

// SMTPSender è il Sender reale: lo stesso trasporto del worker delle mail
// e delle mail di sicurezza (outbox.GoMailSender, go-mail), sulla
// configurazione che le rotte risolvono come la 1.x (mail_settings
// dell'istituto della richiesta con la password decifrata, altrimenti
// SMTP_*).
type SMTPSender struct {
	// Transport apre le sessioni SMTP; nil → outbox.GoMailSender con
	// Timeout.
	Transport outbox.Sender
	// Timeout limita connessione, autenticazione e invio (il socketTimeout
	// della 1.x); 0 → 10 s.
	Timeout time.Duration
}

var _ Sender = SMTPSender{}

func (s SMTPSender) timeout() time.Duration {
	if s.Timeout > 0 {
		return s.Timeout
	}
	return 10 * time.Second
}

func (s SMTPSender) transport() outbox.Sender {
	if s.Transport != nil {
		return s.Transport
	}
	return outbox.GoMailSender{Timeout: s.timeout()}
}

// outboxConfig traduce la configurazione delle rotte in quella del
// trasporto: il mittente "Nome <indirizzo>" si divide come readConfig della
// 1.x lo passa a nodemailer.
func outboxConfig(cfg SMTPConfig) (outbox.SMTPConfig, error) {
	out := outbox.SMTPConfig{
		Host: cfg.Host, Port: cfg.Port, Secure: cfg.Secure,
		User: cfg.Username, Password: cfg.Password, ReplyTo: cfg.ReplyTo,
	}
	name, addr, err := splitFrom(cfg.From)
	if err != nil {
		return out, err
	}
	out.FromName, out.FromAddress = name, addr
	return out, nil
}

// splitFrom divide "Nome <indirizzo>" o "indirizzo". smtpConfig compone il
// mittente di mail_settings senza virgolette ("Conservatorio G. Verdi
// <…>"), che net/mail può rifiutare e nodemailer accetta: in quel caso si
// divide sull'ultima "<".
func splitFrom(from string) (name, addr string, err error) {
	if a, perr := config.ParseMailFrom(from); perr == nil {
		return a.Name, a.Address, nil
	}
	s := strings.TrimSpace(from)
	if i := strings.LastIndexByte(s, '<'); i >= 0 && strings.HasSuffix(s, ">") {
		name = strings.Trim(strings.TrimSpace(s[:i]), `"`)
		addr = strings.TrimSpace(s[i+1 : len(s)-1])
		if _, perr := config.ParseMailFrom(addr); perr == nil {
			return name, addr, nil
		}
	}
	return "", "", errors.New("mittente non valido: " + from)
}

// Verify implementa Sender (transporter.verify()): apre la connessione,
// negozia TLS e si autentica, senza inviare nulla.
func (s SMTPSender) Verify(ctx context.Context, cfg SMTPConfig) error {
	oc, err := outboxConfig(cfg)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, s.timeout())
	defer cancel()
	sess, err := s.transport().Dial(ctx, oc)
	if err != nil {
		return err
	}
	_ = sess.Close() // connessione e autenticazione riuscite: il QUIT non conta
	return nil
}

// Send implementa Sender (transporter.sendMail()).
func (s SMTPSender) Send(ctx context.Context, cfg SMTPConfig, msg Message) error {
	oc, err := outboxConfig(cfg)
	if err != nil {
		return err
	}
	m := outbox.Message{FromName: oc.FromName, FromAddress: oc.FromAddress,
		To: msg.To, ReplyTo: msg.ReplyTo, Subject: msg.Subject, HTML: msg.HTML}
	if msg.From != "" && msg.From != cfg.From {
		if m.FromName, m.FromAddress, err = splitFrom(msg.From); err != nil {
			return err
		}
	}
	ctx, cancel := context.WithTimeout(ctx, s.timeout())
	defer cancel()
	sess, err := s.transport().Dial(ctx, oc)
	if err != nil {
		return err
	}
	// La chiusura (QUIT) non cambia l'esito: la mail è già consegnata o
	// rifiutata.
	defer func() { _ = sess.Close() }()
	return sess.Send(ctx, m)
}
