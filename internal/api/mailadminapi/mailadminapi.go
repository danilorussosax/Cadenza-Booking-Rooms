// Package mailadminapi espone l'amministrazione della posta con le stesse
// risposte della 1.x (backend/routes/mailOutbox.js, mailTemplates.js e
// mailSettings.js):
//
//	GET    /api/admin/mail-outbox                     coda di invio, paginata e filtrata
//	GET    /api/admin/mail-outbox/counts              righe per stato
//	GET    /api/admin/mail-outbox/health              stato SMTP e coda
//	POST   /api/admin/mail-outbox/{id}/retry          dead → pending
//	DELETE /api/admin/mail-outbox/{id}                elimina una riga
//	GET    /api/admin/mail-templates                  modelli (crea i mancanti)
//	GET    /api/admin/mail-templates/{kind}           un modello con i default
//	PUT    /api/admin/mail-templates/{kind}           modifica
//	POST   /api/admin/mail-templates/{kind}/reset     torna al modello predefinito
//	POST   /api/admin/mail-templates/{kind}/preview   anteprima con dati d'esempio
//	POST   /api/admin/mail-templates/{kind}/send-test invio di prova del modello
//	GET    /api/admin/mail-settings                   impostazioni SMTP (senza password)
//	PUT    /api/admin/mail-settings                   modifica (password cifrata)
//	POST   /api/admin/mail-settings/test              invio di prova
//
// Tutte richiedono un admin approvato (configkit). La password SMTP non esce
// mai: le risposte dicono solo passwordSet, come la 1.x; in mail_settings è
// cifrata come lib/crypto.js (AES-256-GCM, chiave scrypt da
// SETTINGS_ENCRYPTION_KEY o JWT_SECRET), quindi le due versioni leggono le
// stesse righe.
//
// La verifica (/health) e gli invii di prova passano da Deps.Sender:
// SMTPSender è quello reale, con lo stesso trasporto del worker delle mail
// (outbox.GoMailSender) sulla configurazione risolta qui (mail_settings
// dell'istituto, altrimenti Deps.EnvSMTP). Il retry dell'outbox non invia
// nulla: rimette la riga in coda, come la 1.x, e la spedisce il worker.
//
// Differenze volute rispetto alla 1.x:
//
//   - la creazione dei modelli mancanti è sicura con richieste concorrenti
//     (nella 1.x due GET parallele possono fallire con UNIQUE_VIOLATION) e
//     segue l'ordine dei kind (nella 1.x gli id dipendono dall'ordine di
//     completamento di Promise.all);
//   - ?page e ?limit ripetuti nella query string rispondono 400 (la 1.x
//     calcola un offset NaN);
//   - un kind che è una proprietà di Object.prototype ("constructor",
//     "toString", …) è sconosciuto (404); la 1.x lo tratta come un modello.
package mailadminapi

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// SMTPConfig è la configurazione di invio risolta come readConfig di
// services/emailService.js: dalla riga di mail_settings se abilitata e con
// un host, altrimenti dalle variabili SMTP_* del processo.
type SMTPConfig struct {
	Host     string
	Port     int
	Secure   bool
	Username string // "" = nessuna autenticazione
	Password string // in chiaro, solo per il Sender
	From     string // "Nome <indirizzo>" o indirizzo; mai vuoto
	ReplyTo  string // "" = nessuno
}

// Message è una mail di prova.
type Message struct {
	From    string
	To      string
	ReplyTo string
	Subject string
	HTML    string
}

// Sender è la connessione SMTP (transporter di nodemailer nella 1.x).
// L'errore di Verify e Send è mostrato all'admin: il suo testo passa da
// smtpHumanError come nella 1.x (raw = err.Error()).
type Sender interface {
	// Verify controlla connessione e autenticazione (transporter.verify()).
	Verify(ctx context.Context, cfg SMTPConfig) error
	// Send invia subito un messaggio (transporter.sendMail()).
	Send(ctx context.Context, cfg SMTPConfig, msg Message) error
}

// ErrSenderUnavailable è l'errore del Sender predefinito (Deps.Sender nil):
// nessuna connessione SMTP, per i test che non ne hanno bisogno.
var ErrSenderUnavailable = errors.New("invio SMTP non disponibile in questa versione")

type unavailableSender struct{}

func (unavailableSender) Verify(context.Context, SMTPConfig) error { return ErrSenderUnavailable }
func (unavailableSender) Send(context.Context, SMTPConfig, Message) error {
	return ErrSenderUnavailable
}

// Deps sono le dipendenze delle rotte.
type Deps struct {
	// Authenticate verifica il token e mette l'identità nel contesto
	// (authenticate della 1.x). Obbligatorio.
	Authenticate func(http.Handler) http.Handler
	// SettingsSecret è il segreto da cui si deriva la chiave della password
	// SMTP: SETTINGS_ENCRYPTION_KEY, o JWT_SECRET dove la 1.x ricade su di
	// esso (sviluppo e test). Obbligatorio.
	SettingsSecret []byte
	// EnvSMTP è la configurazione delle variabili SMTP_* (SMTP_HOST, …) del
	// processo, usata quando mail_settings non è abilitata; nil = assente.
	EnvSMTP *SMTPConfig
	// Sender verifica e invia via SMTP; nil → nessun invio possibile
	// (ErrSenderUnavailable).
	Sender Sender
	// Location è il fuso del processo della 1.x (dayjs locale) per le date
	// dei dati d'esempio e della mail di prova; nil → quello del tenant
	// della richiesta, o Europe/Rome.
	Location *time.Location
	// Now è l'orologio; nil → time.Now.
	Now func() time.Time
	// Logger; nil → slog.Default().
	Logger *slog.Logger
}

// Mux è ciò su cui Register monta le rotte (vedi configkit.Mux).
type Mux = configkit.Mux

type handlers struct {
	key    []byte
	env    *SMTPConfig
	sender Sender
	loc    *time.Location
	now    func() time.Time
	log    *slog.Logger
}

// Register monta le rotte su mux. La connessione al database dell'istituto
// (reqctx) deve essere già nel contesto e saper aprire transazioni. Con
// dipendenze non valide va in panic, come le altre Register.
func Register(mux Mux, deps Deps) {
	rt := configkit.NewRoutes("mailadminapi", mux, deps.Authenticate)
	if len(deps.SettingsSecret) == 0 {
		panic("mailadminapi: Deps.SettingsSecret obbligatorio")
	}
	key, err := DeriveKey(deps.SettingsSecret)
	if err != nil {
		panic(fmt.Sprintf("mailadminapi: chiave delle impostazioni: %v", err))
	}
	h := &handlers{key: key, env: deps.EnvSMTP, sender: deps.Sender, loc: deps.Location, now: deps.Now, log: deps.Logger}
	if h.sender == nil {
		h.sender = unavailableSender{}
	}
	if h.now == nil {
		h.now = time.Now
	}
	if h.log == nil {
		h.log = slog.Default()
	}

	rt.Admin("GET /api/admin/mail-outbox", h.outboxList)
	rt.Admin("GET /api/admin/mail-outbox/counts", h.outboxCounts)
	rt.Admin("GET /api/admin/mail-outbox/health", h.outboxHealth)
	rt.Admin("POST /api/admin/mail-outbox/{id}/retry", h.outboxRetry)
	rt.Admin("DELETE /api/admin/mail-outbox/{id}", h.outboxDelete)

	rt.Admin("GET /api/admin/mail-templates", h.templatesList)
	rt.Admin("GET /api/admin/mail-templates/{kind}", h.templateGet)
	rt.Admin("PUT /api/admin/mail-templates/{kind}", h.templatePut)
	rt.Admin("POST /api/admin/mail-templates/{kind}/reset", h.templateReset)
	rt.Admin("POST /api/admin/mail-templates/{kind}/preview", h.templatePreview)
	rt.Admin("POST /api/admin/mail-templates/{kind}/send-test", h.templateSendTest)

	rt.Admin("GET /api/admin/mail-settings", h.settingsGet)
	rt.Admin("PUT /api/admin/mail-settings", h.settingsPut)
	rt.Admin("POST /api/admin/mail-settings/test", h.settingsTest)
}

func (h *handlers) clock() time.Time { return configkit.JSMillis(h.now()) }

// defaultFrom è il mittente di ripiego della 1.x.
const defaultFrom = "Cadenza <noreply@cadenza.local>"

// smtpConfig è readConfig della 1.x: nil se l'invio è disabilitato (nessun
// transporter).
func (h *handlers) smtpConfig(ctx context.Context, q *tenantdb.Queries) (*SMTPConfig, error) {
	row, err := q.MailAdminSettings(ctx)
	if err != nil && !configkit.IsNoRows(err) {
		return nil, err
	}
	if err == nil && row.IsEnabled != nil && *row.IsEnabled && row.Host != nil && *row.Host != "" {
		cfg := &SMTPConfig{Host: *row.Host, Port: 587}
		if row.Port != nil && *row.Port != 0 {
			cfg.Port = int(*row.Port)
		}
		cfg.Secure = row.Secure != nil && *row.Secure
		if row.Username != nil {
			cfg.Username = *row.Username
		}
		if row.PasswordEncrypted != nil {
			if plain, ok := Decrypt(*row.PasswordEncrypted, h.key); ok {
				cfg.Password = plain
			}
		}
		fromAddr := cfg.Username
		if row.FromAddress != nil && *row.FromAddress != "" {
			fromAddr = *row.FromAddress
		}
		switch {
		case fromAddr == "":
			cfg.From = defaultFrom
		case row.FromName != nil && *row.FromName != "":
			cfg.From = *row.FromName + " <" + fromAddr + ">"
		default:
			cfg.From = fromAddr
		}
		if row.ReplyTo != nil {
			cfg.ReplyTo = *row.ReplyTo
		}
		return cfg, nil
	}
	if h.env != nil && h.env.Host != "" {
		cfg := *h.env
		if cfg.Port == 0 {
			cfg.Port = 587
		}
		if cfg.From == "" {
			cfg.From = defaultFrom
		}
		return &cfg, nil
	}
	return nil, nil
}
