package mailadminapi_test

import (
	"encoding/json"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit/confronto"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/mailadminapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/outbox/smtptest"
)

const (
	smtpUser = "cadenza@conservatorio.test"
	smtpPass = "password-giusta"
	msgAuth  = `Autenticazione SMTP fallita: username o password errati (per Google/Microsoft serve una "App password").`
)

// newSMTPEnv monta le rotte con il Sender reale (go-mail) ed env come
// ripiego SMTP_*.
func newSMTPEnv(t *testing.T, env *mailadminapi.SMTPConfig) *confronto.GoEnv {
	t.Helper()
	return confronto.NewGoEnv(t, func(mux *http.ServeMux, authn func(http.Handler) http.Handler) {
		mailadminapi.Register(mux, mailadminapi.Deps{
			Authenticate: authn, SettingsSecret: []byte(confronto.SettingsSecret), Location: rome,
			Sender: mailadminapi.SMTPSender{Timeout: 5 * time.Second}, EnvSMTP: env,
		})
	}, confronto.SeedUsers)
}

func health(t *testing.T, env *confronto.GoEnv) map[string]any {
	t.Helper()
	return env.JSON(t, "GET", "/api/admin/mail-outbox/health", "admin", nil, 200)
}

func body(v any) string { b, _ := json.Marshal(v); return string(b) }

// TestIntegrazioneSMTPVerificaEInvioDiProva: con mail_settings
// dell'istituto la verifica si autentica sul server senza inviare, le due
// mail di prova arrivano con mittente, destinatario, Reply-To e oggetto
// giusti, e una password sbagliata dà l'errore di autenticazione della 1.x.
func TestIntegrazioneSMTPVerificaEInvioDiProva(t *testing.T) {
	srv := smtptest.Start(t)
	srv.RequireAuth(smtpUser, smtpPass)
	host, port := srv.Addr()
	env := newSMTPEnv(t, nil)
	if res := env.Do(t, "PUT", "/api/admin/mail-settings", "admin", map[string]any{
		"host": host, "port": port, "secure": false, "username": smtpUser, "password": smtpPass,
		"fromName": "Conservatorio G. Verdi", "fromAddress": "noreply@conservatorio.test",
		"replyTo": "segreteria@conservatorio.test", "isEnabled": true,
	}); res.Status != 200 {
		t.Fatalf("PUT: %d %s", res.Status, res.Body)
	}

	if got := body(health(t, env)); got != `{"dead":0,"healthy":true,"pending":0,"smtpConfigured":true,"verifyError":null,"verifyOk":true}` {
		t.Errorf("salute: %s", got)
	}
	if n := len(srv.Mails()); n != 0 {
		t.Fatalf("la verifica ha inviato %d mail", n)
	}

	res := env.JSON(t, "POST", "/api/admin/mail-settings/test", "admin", map[string]any{"to": "prova@test.local"}, 200)
	if got := body(res); got != `{"ok":true,"sentTo":"prova@test.local"}` {
		t.Errorf("prova delle impostazioni: %s", got)
	}
	res = env.JSON(t, "POST", "/api/admin/mail-templates/booking_approved/send-test", "admin",
		map[string]any{"to": "altro@test.local"}, 200)
	if got := body(res); got != `{"ok":true,"sentTo":"altro@test.local","kind":"booking_approved"}` && got != `{"kind":"booking_approved","ok":true,"sentTo":"altro@test.local"}` {
		t.Errorf("prova del modello: %s", got)
	}

	mails := srv.Mails()
	if len(mails) != 2 {
		t.Fatalf("mail ricevute: %d", len(mails))
	}
	for i, want := range []struct{ to, subject string }{
		{"prova@test.local", "Test invio · Cadenza"},
		{"altro@test.local", "[TEST] "},
	} {
		m := mails[i]
		p := smtptest.Parse(t, m.Data)
		if m.From != "noreply@conservatorio.test" || len(m.To) != 1 || m.To[0] != want.to {
			t.Errorf("mail %d: busta %s → %v", i, m.From, m.To)
		}
		if p.From != `"Conservatorio G. Verdi" <noreply@conservatorio.test>` || p.To != "<"+want.to+">" ||
			p.ReplyTo != "<segreteria@conservatorio.test>" || !strings.HasPrefix(p.Subject, want.subject) ||
			p.ContentType != "text/html" {
			t.Errorf("mail %d: %+v", i, p)
		}
	}
	if p := smtptest.Parse(t, mails[0].Data); !strings.Contains(p.HTML, "la configurazione SMTP è corretta") {
		t.Errorf("corpo della prova: %s", p.HTML)
	}

	// Password sbagliata: verifica e invio falliscono con il 535 del server.
	if res := env.Do(t, "PUT", "/api/admin/mail-settings", "admin", map[string]any{"password": "sbagliata"}); res.Status != 200 {
		t.Fatalf("PUT: %d %s", res.Status, res.Body)
	}
	h := health(t, env)
	if h["verifyOk"] != false || h["healthy"] != false || !strings.Contains(h["verifyError"].(string), "535") {
		t.Errorf("salute con password sbagliata: %s", body(h))
	}
	res = env.JSON(t, "POST", "/api/admin/mail-settings/test", "admin", map[string]any{"to": "prova@test.local"}, 200)
	if res["ok"] != false || res["error"] != msgAuth || !strings.Contains(res["raw"].(string), "535") {
		t.Errorf("prova con password sbagliata: %s", body(res))
	}
	if n := len(srv.Mails()); n != 2 {
		t.Errorf("mail ricevute dopo il rifiuto: %d", n)
	}
}

// TestIntegrazioneSMTPRipiegoEServerIrraggiungibile: senza mail_settings
// si usa SMTP_* del processo; un server spento dà l'errore di connessione
// della 1.x.
func TestIntegrazioneSMTPRipiegoEServerIrraggiungibile(t *testing.T) {
	srv := smtptest.Start(t)
	host, port := srv.Addr()
	env := newSMTPEnv(t, &mailadminapi.SMTPConfig{Host: host, Port: port, From: "Cadenza <noreply@cadenza.local>"})
	if got := body(health(t, env)); got != `{"dead":0,"healthy":true,"pending":0,"smtpConfigured":true,"verifyError":null,"verifyOk":true}` {
		t.Errorf("salute con SMTP_*: %s", got)
	}
	res := env.JSON(t, "POST", "/api/admin/mail-settings/test", "admin", nil, 200)
	if res["ok"] != true {
		t.Fatalf("prova con SMTP_*: %s", body(res))
	}
	if m := srv.Mails(); len(m) != 1 || m[0].From != "noreply@cadenza.local" || m[0].To[0] != "admin@test.local" {
		t.Errorf("mail con SMTP_*: %+v", m)
	}

	// Una porta chiusa.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closed := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	if r := env.Do(t, "PUT", "/api/admin/mail-settings", "admin", map[string]any{
		"host": "127.0.0.1", "port": closed, "isEnabled": true,
	}); r.Status != 200 {
		t.Fatalf("PUT: %d %s", r.Status, r.Body)
	}
	h := health(t, env)
	if h["verifyOk"] != false || !strings.Contains(h["verifyError"].(string), "connection refused") {
		t.Errorf("salute con server spento: %s", body(h))
	}
	res = env.JSON(t, "POST", "/api/admin/mail-settings/test", "admin", map[string]any{"to": "prova@test.local"}, 200)
	if res["ok"] != false || res["error"] != "Connessione rifiutata o scaduta. Verifica host, porta e firewall." {
		t.Errorf("prova con server spento: %s", body(res))
	}
}
