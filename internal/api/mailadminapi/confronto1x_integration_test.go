package mailadminapi_test

import (
	"context"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit/confronto"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/mailadminapi"
)

// seedPosta: righe dell'outbox in ogni stato, due modelli già salvati (uno
// personalizzato, uno disattivato), nessuna impostazione SMTP.
const seedPosta = confronto.SeedUsers + `
INSERT INTO mail_outbox (id, kind, "to", subject, "bodyHtml", "replyTo", priority, "idempotencyKey", status, attempts, "maxAttempts", "nextAttemptAt", "lastError", "sentAt", "createdAt", "updatedAt") VALUES
  ('11111111-1111-4111-8111-111111111111', 'confirmation', 'mario@test.local', 'Prenotazione confermata', '<p>x</p>', NULL, 5, 'booking:1:confirmation', 'sent', 1, 5, '2026-01-01', NULL, '2026-01-01', '2026-01-01', '2026-01-01'),
  ('22222222-2222-4222-8222-222222222222', 'security', 'admin@test.local', 'Codice 2FA', '<p>x</p>', NULL, 0, NULL, 'pending', 0, 5, '2026-01-01', NULL, NULL, '2025-12-31', '2026-01-01'),
  ('33333333-3333-4333-8333-333333333333', 'reminder', 'luigi@test.local', 'Promemoria 50%_off', '<p>x</p>', 'segreteria@test.local', 5, NULL, 'dead', 5, 5, '2026-01-01', 'SMTP 550', NULL, '2025-12-30', '2026-01-01'),
  ('44444444-4444-4444-8444-444444444444', 'announcement', 'mario@test.local', 'Avviso', '<p>x</p>', NULL, 9, NULL, 'dead', 5, 5, '2026-01-01', 'timeout', NULL, '2025-12-29', '2026-01-01'),
  ('55555555-5555-4555-8555-555555555555', 'confirmation', 'anna@test.local', 'Prenotazione confermata', '<p>x</p>', NULL, 5, NULL, 'pending', 2, 5, '2026-01-01', 'retry', NULL, '2025-12-28', '2026-01-01');

INSERT INTO mail_templates (id, kind, subject, "bodyHtml", "isEnabled", "createdAt", "updatedAt") VALUES
  (1, 'confirmation', 'Confermata: {{booking.dateShort}}', '<p>Ciao {{user.firstName}} {{#if room.name}}in {{room.name}}{{/if}} {{!institute.name}}</p>', true, '2026-01-01', '2026-01-01'),
  (2, 'reminder', 'Promemoria', '<p>{{ booking.timeRange }}</p>', false, '2026-01-01', '2026-01-01');
SELECT setval('mail_templates_id_seq', 2);
`

var tabellePosta = []confronto.Table{
	{Name: "mail_outbox", Query: `SELECT to_jsonb(t) FROM mail_outbox t ORDER BY id`},
	{Name: "mail_templates", Query: `SELECT to_jsonb(t) - 'id' FROM mail_templates t ORDER BY kind`},
	{Name: "mail_settings", Query: `SELECT to_jsonb(t) - 'passwordEncrypted' || jsonb_build_object('passwordSet', "passwordEncrypted" IS NOT NULL) FROM mail_settings t ORDER BY id`},
}

// fakeSender adatta confronto.FakeSender all'interfaccia Sender.
type fakeSender struct{ f *confronto.FakeSender }

func (s fakeSender) Verify(_ context.Context, cfg mailadminapi.SMTPConfig) error {
	return s.f.Verify(cfg.Host)
}

func (s fakeSender) Send(_ context.Context, cfg mailadminapi.SMTPConfig, m mailadminapi.Message) error {
	return s.f.Send(confronto.Sent{
		Host: cfg.Host, Port: cfg.Port, Secure: cfg.Secure, User: cfg.Username, Pass: cfg.Password,
		From: m.From, To: m.To, ReplyTo: m.ReplyTo, Subject: m.Subject, HTML: m.HTML,
	})
}

var rome = func() *time.Location {
	loc, err := time.LoadLocation("Europe/Rome")
	if err != nil {
		panic(err)
	}
	return loc
}()

// TestIntegrazioneConfronto1xPosta confronta outbox, modelli e impostazioni
// SMTP con la 1.x vera: risposte, stato del database e mail di prova
// mandate ai due finti SMTP (comprese le credenziali decifrate), per
// anonimo, studente, docente e admin.
//
//	CADENZA_CONFRONTO_1X=1 CADENZA_TEST_DATABASE_URL=… go test ./internal/api/mailadminapi -run Confronto1x
func TestIntegrazioneConfronto1xPosta(t *testing.T) {
	if os.Getenv(confronto.Env) != "1" {
		t.Skipf("%s non impostata: confronto con la 1.x saltato", confronto.Env)
	}
	sender := &confronto.FakeSender{}
	goEnv := confronto.NewGoEnv(t, func(mux *http.ServeMux, authn func(http.Handler) http.Handler) {
		mailadminapi.Register(mux, mailadminapi.Deps{
			Authenticate: authn, SettingsSecret: []byte(confronto.SettingsSecret),
			Sender: fakeSender{sender}, Location: rome,
		})
	}, seedPosta)
	node := confronto.StartNode1x(t, seedPosta)

	A, S, D := "admin", "studente", "docente"
	id3 := "/api/admin/mail-outbox/33333333-3333-4333-8333-333333333333"
	volute := map[string]confronto.Voluta{
		"admin non approvato":          {Reason: "decisione 10/12: le API admin richiedono un admin approvato", GoStatus: 403},
		"admin non approvato: modelli": {Reason: "decisione 10/12: le API admin richiedono un admin approvato", GoStatus: 403},
	}
	smtp := map[string]any{
		"host": confronto.FakeOKHost, "port": "465", "secure": "false", "username": "utente@test.local",
		"password": "segreta", "fromAddress": "noreply@test.local", "fromName": "Cadenza E2E", "replyTo": nil,
		"isEnabled": true, "throttlePerRecipientPerHour": "5", "ignoto": 1,
	}
	casi := []confronto.Case{
		// Permessi.
		{"anonimo", "GET", "/api/admin/mail-outbox", "", nil},
		{"studente", "GET", "/api/admin/mail-outbox", S, nil},
		{"docente sulle impostazioni", "PUT", "/api/admin/mail-settings", D, map[string]any{"host": "x"}},
		{"admin non approvato", "GET", "/api/admin/mail-outbox/counts", "pending", nil},
		{"admin non approvato: modelli", "POST", "/api/admin/mail-templates/confirmation/preview", "pending", map[string]any{"subject": "x"}},

		// Outbox.
		{"outbox", "GET", "/api/admin/mail-outbox", A, nil},
		{"outbox morte", "GET", "/api/admin/mail-outbox?status=dead", A, nil},
		{"outbox più stati", "GET", "/api/admin/mail-outbox?status=pending&status=dead", A, nil},
		{"outbox per kind e destinatario", "GET", "/api/admin/mail-outbox?kind=confirmation&to=mario@test.local", A, nil},
		{"outbox ricerca", "GET", "/api/admin/mail-outbox?q=50%25_", A, nil},
		{"outbox ricerca con jolly", "GET", "/api/admin/mail-outbox?q=_o", A, nil},
		{"outbox pagina", "GET", "/api/admin/mail-outbox?page=2&limit=2", A, nil},
		{"outbox validazione", "GET", "/api/admin/mail-outbox?status=x&limit=0&page=0&kind=" + strings.Repeat("k", 41), A, nil},
		{"outbox limite massimo", "GET", "/api/admin/mail-outbox?limit=101", A, nil},
		{"outbox stato vuoto", "GET", "/api/admin/mail-outbox?status=", A, nil},
		{"outbox kind ripetuto", "GET", "/api/admin/mail-outbox?kind=a&kind=b", A, nil},
		{"conteggi", "GET", "/api/admin/mail-outbox/counts", A, nil},
		{"salute senza SMTP", "GET", "/api/admin/mail-outbox/health", A, nil},
		{"retry id non valido", "POST", "/api/admin/mail-outbox/abc/retry", A, nil},
		{"retry inesistente", "POST", "/api/admin/mail-outbox/66666666-6666-4666-8666-666666666666/retry", A, nil},
		{"retry non morta", "POST", "/api/admin/mail-outbox/11111111-1111-4111-8111-111111111111/retry", A, nil},
		{"retry", "POST", id3 + "/retry", A, nil},
		{"retry di nuovo", "POST", id3 + "/retry", A, nil},
		{"elimina id non valido", "DELETE", "/api/admin/mail-outbox/123", A, nil},
		{"elimina inesistente", "DELETE", "/api/admin/mail-outbox/66666666-6666-4666-8666-666666666666", A, nil},
		{"elimina", "DELETE", "/api/admin/mail-outbox/44444444-4444-4444-8444-444444444444", A, nil},
		{"conteggi dopo", "GET", "/api/admin/mail-outbox/counts", A, nil},

		// Impostazioni SMTP.
		{"impostazioni assenti", "GET", "/api/admin/mail-settings", A, nil},
		{"test senza SMTP", "POST", "/api/admin/mail-settings/test", A, nil},
		{"impostazioni: validazione", "PUT", "/api/admin/mail-settings", A, map[string]any{
			"host": 5, "port": 0, "secure": "si", "fromAddress": "non-mail", "throttlePerRecipientPerHour": 2000,
			"replyTo": nil, "username": nil, "isEnabled": "forse",
		}},
		{"impostazioni: crea", "PUT", "/api/admin/mail-settings", A, smtp},
		{"impostazioni", "GET", "/api/admin/mail-settings", A, nil},
		{"impostazioni: porta uguale", "PUT", "/api/admin/mail-settings", A, map[string]any{"port": 465, "secure": true}},
		{"impostazioni: nessun cambio", "PUT", "/api/admin/mail-settings", A, map[string]any{"port": 465, "fromName": "Cadenza E2E"}},
		{"salute", "GET", "/api/admin/mail-outbox/health", A, nil},
		{"test all'admin", "POST", "/api/admin/mail-settings/test", A, map[string]any{"message": `<b>"ciao"</b> & l'altro`}},
		{"test rifiutato", "POST", "/api/admin/mail-settings/test", A, map[string]any{"to": "rifiuta@test.local"}},
		{"test a un indirizzo non valido", "POST", "/api/admin/mail-settings/test", A, map[string]any{"to": "non-mail"}},

		// Modelli.
		{"modello: prima della lista", "PUT", "/api/admin/mail-templates/cancellation", A, map[string]any{"isEnabled": false}}, // id 3
		{"modelli", "GET", "/api/admin/mail-templates", A, nil},
		{"modello", "GET", "/api/admin/mail-templates/confirmation", A, nil},
		{"modello predefinito", "GET", "/api/admin/mail-templates/monte_ore_approved", A, nil},
		{"modello sconosciuto", "GET", "/api/admin/mail-templates/sconosciuto", A, nil},
		{"modello: validazione", "PUT", "/api/admin/mail-templates/confirmation", A, map[string]any{"subject": "   ", "bodyHtml": nil, "isEnabled": "si"}},
		{"modello: oggetto non stringa", "PUT", "/api/admin/mail-templates/confirmation", A, map[string]any{"subject": 5}},
		{"modello: sconosciuto", "PUT", "/api/admin/mail-templates/sconosciuto", A, map[string]any{"subject": "x"}},
		{"modello: modifica", "PUT", "/api/admin/mail-templates/confirmation", A, map[string]any{
			"subject": "  Nuova {{user.firstName}} · {{booking.dateShort}}  ", "isEnabled": "0",
		}},
		{"modello: senza cambi", "PUT", "/api/admin/mail-templates/confirmation", A, map[string]any{"isEnabled": true}},
		{"modello: ripristina", "POST", "/api/admin/mail-templates/reminder/reset", A, nil},
		{"modello: ripristina di nuovo", "POST", "/api/admin/mail-templates/reminder/reset", A, nil},
		{"modello: ripristina sconosciuto", "POST", "/api/admin/mail-templates/x/reset", A, nil},
		{"anteprima", "POST", "/api/admin/mail-templates/confirmation/preview", A, nil},
		{"anteprima di una bozza", "POST", "/api/admin/mail-templates/loan_approved/preview", A, map[string]any{
			"subject": 5, "bodyHtml": "<p>{{user.firstName}} {{room.capacity}} {{loan.daysToReturn}} {{#if loan.notes}}{{loan.notes}}{{/if}} {{!extra.claimUrl}} {{manca}}</p>",
		}},
		{"anteprima vuota", "POST", "/api/admin/mail-templates/reminder/preview", A, map[string]any{"subject": "", "bodyHtml": false}},
		{"anteprima sconosciuta", "POST", "/api/admin/mail-templates/x/preview", A, nil},
		{"invio di prova: destinatario non valido", "POST", "/api/admin/mail-templates/confirmation/send-test", A, map[string]any{"to": "x"}},
		{"invio di prova: sconosciuto", "POST", "/api/admin/mail-templates/x/send-test", A, map[string]any{"to": "a@test.local"}},
		{"invio di prova", "POST", "/api/admin/mail-templates/booking_approved/send-test", A, map[string]any{"to": "prova@test.local", "subject": "Bozza {{institute.name}}"}},
		{"invio di prova rifiutato", "POST", "/api/admin/mail-templates/confirmation/send-test", A, map[string]any{"to": "rifiuta@test.local"}},

		// Impostazioni: host sbagliato, password tolta, invio disattivato.
		{"impostazioni: host sbagliato", "PUT", "/api/admin/mail-settings", A, map[string]any{"host": "smpt.example.it", "password": ""}},
		{"salute con host sbagliato", "GET", "/api/admin/mail-outbox/health", A, nil},
		{"test con host sbagliato", "POST", "/api/admin/mail-settings/test", A, map[string]any{"to": "x@test.local"}},
		{"impostazioni: disattiva", "PUT", "/api/admin/mail-settings", A, map[string]any{"isEnabled": false, "host": "", "password": nil}},
		{"test disattivato", "POST", "/api/admin/mail-templates/confirmation/send-test", A, map[string]any{"to": "a@test.local"}},
		{"impostazioni disattivate", "GET", "/api/admin/mail-settings", A, nil},
	}
	confronto.Run(t, node, goEnv, tabellePosta, sender, casi, volute, nil)
}
