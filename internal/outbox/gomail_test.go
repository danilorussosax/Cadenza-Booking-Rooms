package outbox_test

import (
	"context"
	"errors"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/outbox"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/outbox/smtptest"
)

func fakeConfig(s *smtptest.Server) outbox.SMTPConfig {
	host, port := s.Addr()
	return outbox.SMTPConfig{Host: host, Port: port, FromName: "Conservatorio Prova", FromAddress: "segreteria@prova.test"}
}

func TestGoMailSenderConServerFinto(t *testing.T) {
	s := smtptest.Start(t)
	s.Reject("ignoto@prova.test", "550 5.1.1 utente sconosciuto")
	s.Reject("pieno@prova.test", "452 4.2.2 casella piena")

	ctx := context.Background()
	sess, err := outbox.GoMailSender{Timeout: 5 * time.Second}.Dial(ctx, fakeConfig(s))
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()

	html := "<p>Prenotazione confermata: aula <b>Verdi</b> — ore 10:00 · «prova» " + strings.Repeat("lungo ", 40) + "</p>"
	msg := outbox.Message{
		FromName: "Conservatorio Prova", FromAddress: "segreteria@prova.test",
		To: "mario@prova.test", ReplyTo: "risposte@prova.test",
		Subject: "Conferma prenotazione · Aula Verdi", HTML: html,
	}
	if err := sess.Send(ctx, msg); err != nil {
		t.Fatal(err)
	}

	// Rifiuto definitivo e temporaneo, sulla stessa sessione.
	err = sess.Send(ctx, outbox.Message{FromAddress: "segreteria@prova.test", To: "ignoto@prova.test", Subject: "x", HTML: "y"})
	var se *outbox.SMTPError
	if !errors.As(err, &se) || se.Code != 550 {
		t.Fatalf("rifiuto 550: %v (%#v)", err, se)
	}
	err = sess.Send(ctx, outbox.Message{FromAddress: "segreteria@prova.test", To: "pieno@prova.test", Subject: "x", HTML: "y"})
	if !errors.As(err, &se) || se.Code != 452 {
		t.Fatalf("rifiuto 452: %v", err)
	}
	// La sessione resta utilizzabile dopo un rifiuto.
	if err := sess.Send(ctx, outbox.Message{FromAddress: "segreteria@prova.test", To: "anna@prova.test", Subject: "dopo", HTML: "<p>ok</p>"}); err != nil {
		t.Fatal(err)
	}

	got := s.Mails()
	if len(got) != 2 {
		t.Fatalf("ricevute %d mail, attese 2", len(got))
	}
	if got[0].From != "segreteria@prova.test" || len(got[0].To) != 1 || got[0].To[0] != "mario@prova.test" {
		t.Fatalf("busta: %+v", got[0])
	}
	p := smtptest.Parse(t, got[0].Data)
	if p.From != `"Conservatorio Prova" <segreteria@prova.test>` || p.To != "<mario@prova.test>" ||
		p.ReplyTo != "<risposte@prova.test>" || p.Subject != msg.Subject || p.ContentType != "text/html" ||
		strings.TrimSpace(p.HTML) != html {
		t.Fatalf("messaggio: %+v", p)
	}
}

func TestGoMailSenderServerIrraggiungibile(t *testing.T) {
	// Una porta chiusa su 127.0.0.1: nessuna connessione esterna.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	_, err = outbox.GoMailSender{Timeout: 2 * time.Second}.Dial(context.Background(),
		outbox.SMTPConfig{Host: "127.0.0.1", Port: port, FromAddress: "a@prova.test"})
	if !errors.Is(err, outbox.ErrDial) {
		t.Fatalf("errore %v, atteso ErrDial", err)
	}
}
