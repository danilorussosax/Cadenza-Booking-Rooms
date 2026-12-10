package outbox_test

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"strings"
	"sync"
	"testing"
)

// fakeSMTP è un server SMTP in-process su 127.0.0.1: accetta le mail senza
// inoltrarle e le conserva per i controlli. Nessuna connessione esce dalla
// macchina.
type fakeSMTP struct {
	ln net.Listener
	wg sync.WaitGroup

	mu       sync.Mutex
	received []receivedMail
	// rejectRcpt: destinatari rifiutati al RCPT TO con la risposta data
	// (es. "550 5.1.1 utente sconosciuto").
	rejectRcpt map[string]string
}

type receivedMail struct {
	From string   // MAIL FROM
	To   []string // RCPT TO
	Data []byte   // messaggio completo
}

func startFakeSMTP(t *testing.T) *fakeSMTP {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &fakeSMTP{ln: ln, rejectRcpt: map[string]string{}}
	s.wg.Go(func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			s.wg.Go(func() { s.serve(c) })
		}
	})
	t.Cleanup(func() {
		_ = ln.Close()
		s.wg.Wait()
	})
	return s
}

func (s *fakeSMTP) addr() (host string, port int) {
	a := s.ln.Addr().(*net.TCPAddr)
	return a.IP.String(), a.Port
}

func (s *fakeSMTP) reject(rcpt, reply string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rejectRcpt[rcpt] = reply
}

func (s *fakeSMTP) mails() []receivedMail {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]receivedMail(nil), s.received...)
}

func (s *fakeSMTP) serve(c net.Conn) {
	defer c.Close()
	r := bufio.NewReader(c)
	w := bufio.NewWriter(c)
	reply := func(lines ...string) bool {
		for _, l := range lines {
			if _, err := w.WriteString(l + "\r\n"); err != nil {
				return false
			}
		}
		return w.Flush() == nil
	}
	reply("220 finto ESMTP pronto")
	var cur receivedMail
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\r\n")
		verb, arg, _ := strings.Cut(line, " ")
		switch strings.ToUpper(verb) {
		case "EHLO":
			reply("250-finto saluta "+arg, "250-8BITMIME", "250 ENHANCEDSTATUSCODES")
		case "HELO":
			reply("250 finto")
		case "MAIL":
			cur = receivedMail{From: addrArg(arg)}
			reply("250 2.1.0 ok")
		case "RCPT":
			to := addrArg(arg)
			s.mu.Lock()
			rej, ko := s.rejectRcpt[to]
			s.mu.Unlock()
			if ko {
				reply(rej)
				continue
			}
			cur.To = append(cur.To, to)
			reply("250 2.1.5 ok")
		case "DATA":
			reply("354 avanti")
			var buf bytes.Buffer
			for {
				l, err := r.ReadString('\n')
				if err != nil {
					return
				}
				if l == ".\r\n" {
					break
				}
				buf.WriteString(strings.TrimPrefix(l, ".")) // dot-unstuffing
			}
			cur.Data = buf.Bytes()
			s.mu.Lock()
			s.received = append(s.received, cur)
			s.mu.Unlock()
			cur = receivedMail{}
			reply("250 2.0.0 accodata")
		case "RSET":
			cur = receivedMail{}
			reply("250 2.0.0 ok")
		case "NOOP":
			reply("250 2.0.0 ok")
		case "QUIT":
			reply("221 2.0.0 ciao")
			return
		default:
			reply("502 5.5.2 comando sconosciuto")
		}
	}
}

// addrArg estrae l'indirizzo da "FROM:<a@b> …" o "TO:<a@b>".
func addrArg(arg string) string {
	i, j := strings.IndexByte(arg, '<'), strings.IndexByte(arg, '>')
	if i < 0 || j < i {
		return ""
	}
	return arg[i+1 : j]
}

// parsedMail è un messaggio ricevuto, decodificato.
type parsedMail struct {
	From, To, ReplyTo, Subject string
	ContentType                string
	HTML                       string
}

func parseMail(t *testing.T, data []byte) parsedMail {
	t.Helper()
	m, err := mail.ReadMessage(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("messaggio non leggibile: %v\n%s", err, data)
	}
	dec := new(mime.WordDecoder)
	h := func(k string) string {
		v, err := dec.DecodeHeader(m.Header.Get(k))
		if err != nil {
			t.Fatalf("intestazione %s: %v", k, err)
		}
		return v
	}
	out := parsedMail{From: h("From"), To: h("To"), ReplyTo: h("Reply-To"), Subject: h("Subject")}
	ct, params, err := mime.ParseMediaType(m.Header.Get("Content-Type"))
	if err != nil {
		t.Fatalf("Content-Type: %v", err)
	}
	body, cte := io.Reader(m.Body), m.Header.Get("Content-Transfer-Encoding")
	if strings.HasPrefix(ct, "multipart/") {
		mr := multipart.NewReader(m.Body, params["boundary"])
		p, err := mr.NextPart()
		if err != nil {
			t.Fatal(err)
		}
		ct, _, _ = mime.ParseMediaType(p.Header.Get("Content-Type"))
		body, cte = p, p.Header.Get("Content-Transfer-Encoding")
	}
	switch strings.ToLower(cte) {
	case "quoted-printable":
		body = quotedprintable.NewReader(body)
	case "base64":
		body = base64.NewDecoder(base64.StdEncoding, body)
	}
	b, err := io.ReadAll(body)
	if err != nil {
		t.Fatal(err)
	}
	out.ContentType, out.HTML = ct, string(b)
	return out
}
