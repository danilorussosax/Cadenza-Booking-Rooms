// Package smtptest è un server SMTP finto per i test: in-process su
// 127.0.0.1, accetta le mail senza inoltrarle e le conserva per i
// controlli. Nessuna connessione esce dalla macchina. Lo usano i test di
// internal/outbox (worker e invio immediato) e di mailadminapi (verifica e
// invii di prova).
package smtptest

import (
	"bufio"
	"bytes"
	"crypto/hmac"
	"crypto/md5"
	"encoding/base64"
	"encoding/hex"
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

// Server è il server finto.
type Server struct {
	ln net.Listener
	wg sync.WaitGroup

	mu       sync.Mutex
	received []Received
	// rejectRcpt: destinatari rifiutati al RCPT TO con la risposta data
	// (es. "550 5.1.1 utente sconosciuto").
	rejectRcpt map[string]string
	// user e pass: se user non è vuoto il server offre AUTH CRAM-MD5,
	// PLAIN e LOGIN e rifiuta MAIL FROM prima dell'autenticazione. Senza
	// TLS go-mail usa solo CRAM-MD5 (PLAIN e LOGIN manderebbero la password
	// in chiaro).
	user, pass string
}

// Received è una mail ricevuta.
type Received struct {
	From string   // MAIL FROM
	To   []string // RCPT TO
	Data []byte   // messaggio completo
}

// Start avvia il server; si ferma alla fine del test.
func Start(t testing.TB) *Server {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{ln: ln, rejectRcpt: map[string]string{}}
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

// Addr è l'indirizzo del server.
func (s *Server) Addr() (host string, port int) {
	a := s.ln.Addr().(*net.TCPAddr)
	return a.IP.String(), a.Port
}

// Reject fa rifiutare rcpt al RCPT TO con reply.
func (s *Server) Reject(rcpt, reply string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rejectRcpt[rcpt] = reply
}

// RequireAuth fa chiedere l'autenticazione con queste credenziali.
func (s *Server) RequireAuth(user, pass string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.user, s.pass = user, pass
}

// Mails sono le mail ricevute.
func (s *Server) Mails() []Received {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Received(nil), s.received...)
}

func (s *Server) creds() (string, string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.user, s.pass
}

func (s *Server) serve(c net.Conn) {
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
	readLine := func() (string, bool) {
		line, err := r.ReadString('\n')
		if err != nil {
			return "", false
		}
		return strings.TrimRight(line, "\r\n"), true
	}
	user, pass := s.creds()
	authed := user == ""
	// login controlla le credenziali e risponde.
	login := func(u, p string) {
		if u == user && p == pass {
			authed = true
			reply("235 2.7.0 autenticato")
		} else {
			reply("535 5.7.8 Authentication credentials invalid")
		}
	}
	b64 := func(s string) string {
		b, _ := base64.StdEncoding.DecodeString(s)
		return string(b)
	}
	reply("220 finto ESMTP pronto")
	var cur Received
	for {
		line, ok := readLine()
		if !ok {
			return
		}
		verb, arg, _ := strings.Cut(line, " ")
		switch strings.ToUpper(verb) {
		case "EHLO":
			if user != "" {
				reply("250-finto saluta "+arg, "250-8BITMIME", "250-AUTH CRAM-MD5 PLAIN LOGIN", "250 ENHANCEDSTATUSCODES")
			} else {
				reply("250-finto saluta "+arg, "250-8BITMIME", "250 ENHANCEDSTATUSCODES")
			}
		case "HELO":
			reply("250 finto")
		case "AUTH":
			mech, initial, _ := strings.Cut(arg, " ")
			switch strings.ToUpper(mech) {
			case "CRAM-MD5":
				challenge := "<1896.697170952@finto.test>"
				reply("334 " + base64.StdEncoding.EncodeToString([]byte(challenge)))
				resp, ok := readLine()
				if !ok {
					return
				}
				u, digest, _ := strings.Cut(b64(resp), " ")
				mac := hmac.New(md5.New, []byte(pass))
				mac.Write([]byte(challenge))
				if u == user && hmac.Equal([]byte(digest), []byte(hex.EncodeToString(mac.Sum(nil)))) {
					authed = true
					reply("235 2.7.0 autenticato")
				} else {
					reply("535 5.7.8 Authentication credentials invalid")
				}
			case "PLAIN":
				if initial == "" {
					reply("334 ")
					if initial, ok = readLine(); !ok {
						return
					}
				}
				parts := strings.Split(b64(initial), "\x00")
				if len(parts) != 3 {
					reply("501 5.5.2 sintassi")
					continue
				}
				login(parts[1], parts[2])
			case "LOGIN":
				reply("334 " + base64.StdEncoding.EncodeToString([]byte("Username:")))
				u, ok := readLine()
				if !ok {
					return
				}
				reply("334 " + base64.StdEncoding.EncodeToString([]byte("Password:")))
				p, ok := readLine()
				if !ok {
					return
				}
				login(b64(u), b64(p))
			default:
				reply("504 5.5.4 meccanismo non supportato")
			}
		case "MAIL":
			if !authed {
				reply("530 5.7.0 Authentication required")
				continue
			}
			cur = Received{From: addrArg(arg)}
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
			cur = Received{}
			reply("250 2.0.0 accodata")
		case "RSET":
			cur = Received{}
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

// Parsed è un messaggio ricevuto, decodificato.
type Parsed struct {
	From, To, ReplyTo, Subject string
	ContentType                string
	HTML                       string
}

// Parse decodifica un messaggio ricevuto.
func Parse(t testing.TB, data []byte) Parsed {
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
	out := Parsed{From: h("From"), To: h("To"), ReplyTo: h("Reply-To"), Subject: h("Subject")}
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
