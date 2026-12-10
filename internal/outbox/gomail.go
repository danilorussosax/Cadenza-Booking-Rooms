package outbox

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	gomail "github.com/wneessen/go-mail"
)

// GoMailSender invia con github.com/wneessen/go-mail, con le scelte del
// trasporto nodemailer della 1.x: TLS implicito se Secure, altrimenti
// STARTTLS quando il server lo offre; autenticazione solo se c'è un utente.
//
// Differenza voluta: senza cifratura go-mail non manda PLAIN/LOGIN (la
// password viaggerebbe in chiaro), mentre nodemailer lo fa.
type GoMailSender struct {
	// Timeout limita la connessione e ogni messaggio (default 10s, il
	// socketTimeout della 1.x).
	Timeout time.Duration
}

var _ Sender = GoMailSender{}

// Dial implementa Sender.
func (s GoMailSender) Dial(ctx context.Context, cfg SMTPConfig) (Session, error) {
	timeout := s.Timeout
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	opts := []gomail.Option{
		gomail.WithPort(cfg.Port),
		gomail.WithTimeout(timeout),
	}
	if cfg.Secure {
		opts = append(opts, gomail.WithSSL())
	} else {
		opts = append(opts, gomail.WithTLSPolicy(gomail.TLSOpportunistic))
	}
	if cfg.User != "" {
		opts = append(opts,
			gomail.WithSMTPAuth(gomail.SMTPAuthAutoDiscover),
			gomail.WithUsername(cfg.User),
			gomail.WithPassword(cfg.Password))
	}
	c, err := gomail.NewClient(cfg.Host, opts...)
	if err != nil {
		return nil, fmt.Errorf("%w: configurazione: %w", ErrDial, err)
	}
	sess := &goMailSession{client: c}
	if err := sess.dial(ctx); err != nil {
		return nil, err
	}
	return sess, nil
}

type goMailSession struct {
	client    *gomail.Client
	connected bool
}

func (s *goMailSession) dial(ctx context.Context) error {
	if err := s.client.DialWithContext(ctx); err != nil {
		return fmt.Errorf("%w: %w", ErrDial, err)
	}
	s.connected = true
	return nil
}

// Send implementa Session. Se la connessione è caduta (il NOOP di controllo
// di go-mail fallisce) la riapre una volta e ritenta.
func (s *goMailSession) Send(ctx context.Context, m Message) error {
	msg, err := buildMsg(m)
	if err != nil {
		return err
	}
	if !s.connected {
		if err := s.dial(ctx); err != nil {
			return err
		}
	}
	err = s.client.Send(msg)
	var se *gomail.SendError
	if errors.As(err, &se) && se.Reason == gomail.ErrConnCheck {
		_ = s.client.Close()
		s.connected = false
		if err := s.dial(ctx); err != nil {
			return err
		}
		err = s.client.Send(msg)
	}
	if err == nil {
		return nil
	}
	if errors.As(err, &se) {
		if se.Reason == gomail.ErrConnCheck {
			s.connected = false
			return fmt.Errorf("%w: %w", ErrDial, err)
		}
		return &SMTPError{Code: se.ErrorCode(), Msg: err.Error()}
	}
	return err
}

// Close implementa Session.
func (s *goMailSession) Close() error {
	if !s.connected {
		return nil
	}
	s.connected = false
	return s.client.Close()
}

// buildMsg compone il messaggio come sendMail della 1.x: mittente, un
// destinatario, Reply-To facoltativo, oggetto e corpo HTML.
func buildMsg(m Message) (*gomail.Msg, error) {
	msg := gomail.NewMsg()
	var err error
	if m.FromName != "" {
		err = msg.FromFormat(m.FromName, m.FromAddress)
	} else {
		err = msg.From(m.FromAddress)
	}
	if err != nil {
		return nil, fmt.Errorf("mittente non valido: %w", err)
	}
	if err := msg.To(strings.TrimSpace(m.To)); err != nil {
		return nil, fmt.Errorf("destinatario non valido: %w", err)
	}
	if m.ReplyTo != "" {
		// nodemailer tollera un Reply-To malformato: qui lo si omette invece
		// di far fallire la mail.
		_ = msg.ReplyTo(m.ReplyTo)
	}
	msg.Subject(m.Subject)
	msg.SetBodyString(gomail.TypeTextHTML, m.HTML)
	return msg, nil
}
