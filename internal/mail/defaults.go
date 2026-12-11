package mail

// Template è un modello di mail: oggetto (testo) e corpo HTML con i
// segnaposto di RenderText/RenderHTML.
type Template struct {
	Subject  string
	BodyHTML string
}

// Modelli predefiniti delle notifiche di prenotazione, copiati da
// services/mailTemplateDefaults.js della 1.x (DEFAULTS). Valgono quando
// mail_templates non ha una riga abilitata per il kind. Il test
// TestDefaultsComeLa1x li confronta con il golden generato da Node.

const baseStyles = `
  body { font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", Inter, sans-serif; color: #1a2234; background: #f7f9fc; margin: 0; padding: 24px; }
  .card { max-width: 540px; margin: 0 auto; background: #fff; border: 1px solid #e2e8f0; border-radius: 14px; padding: 28px; }
  h1 { font-size: 20px; margin: 0 0 8px; color: #3762aa; }
  .meta { color: #4a5568; font-size: 14px; line-height: 1.6; }
  .pill { display: inline-block; padding: 2px 10px; border-radius: 999px; font-size: 12px; font-weight: 500; }
  .pill-ok { background: #d1fae5; color: #065f46; }
  .pill-cancel { background: #fee2e2; color: #991b1b; }
  .pill-info { background: #dbeafe; color: #1e40af; }
  .row { display: flex; gap: 8px; padding: 8px 0; border-bottom: 1px solid #f1f5f9; }
  .row:last-child { border: 0; }
  .label { width: 110px; color: #6b7a90; font-size: 12px; text-transform: uppercase; letter-spacing: 0.04em; padding-top: 2px; }
  .val { flex: 1; font-size: 14px; }
  .footer { margin-top: 16px; color: #9aa5b4; font-size: 11px; text-transform: uppercase; letter-spacing: 0.06em; text-align: center; }
`

// wrap è wrap() della 1.x senza footerExtra (mai usato dai modelli delle
// prenotazioni).
func wrap(pillHTML, title, intro, rowsHTML string) string {
	return `<!doctype html>
<html lang="it"><head><meta charset="utf-8"><style>` + baseStyles + `</style></head>
<body>
  <div class="card">
    <div style="margin-bottom: 12px">` + pillHTML + `</div>
    <h1>` + title + `</h1>
    <p class="meta">` + intro + `</p>
    <div style="margin-top: 16px">
` + rowsHTML + `
    </div>
    <p class="footer">{{institute.copyright}}</p>
  </div>
</body></html>`
}

const commonRows = `      <div class="row"><div class="label">Aula</div><div class="val">{{room.name}}{{#if building.name}} · {{building.name}}{{/if}}{{#if room.floor}} · {{room.floor}}{{/if}}</div></div>
      <div class="row"><div class="label">Quando</div><div class="val">{{booking.dateLong}}</div></div>
      <div class="row"><div class="label">Orario</div><div class="val">{{booking.timeRange}}</div></div>
      <div class="row"><div class="label">Tipo</div><div class="val">{{booking.type}}</div></div>
      {{#if booking.purpose}}<div class="row"><div class="label">Titolo</div><div class="val">{{booking.purpose}}</div></div>{{/if}}`

const cancelReasonRow = `
      {{#if booking.cancelReason}}<div class="row"><div class="label">Motivo</div><div class="val">{{booking.cancelReason}}</div></div>{{/if}}`

// KindPendingAdmin è il kind dell'avviso agli admin di AdminsPending, che
// completa i booking.MailKind.
const KindPendingAdmin = "booking_pending_admin"

// Defaults sono i modelli predefiniti per kind. Non modificarli: sono la
// copia di quelli della 1.x.
var Defaults = map[string]Template{
	"confirmation": {
		Subject: "Prenotazione confermata · {{institute.name}}",
		BodyHTML: wrap(
			`<span class="pill pill-ok">CONFERMATA</span>`,
			"Prenotazione confermata",
			"Ciao {{user.firstName}}, la tua prenotazione è stata registrata. Ecco i dettagli:",
			commonRows,
		),
	},
	KindReminder: {
		Subject: "Promemoria · La tua prenotazione tra 1 ora · {{institute.name}}",
		BodyHTML: wrap(
			`<span class="pill pill-info">PROMEMORIA</span>`,
			"La tua sessione inizia tra circa 1 ora",
			"Ciao {{user.firstName}}, ti ricordiamo l'appuntamento di oggi:",
			commonRows,
		),
	},
	"cancellation": {
		Subject: "Prenotazione annullata · {{institute.name}}",
		BodyHTML: wrap(
			`<span class="pill pill-cancel">ANNULLATA</span>`,
			"Prenotazione annullata",
			"Ciao {{user.firstName}}, ti confermiamo l'annullamento della seguente prenotazione:",
			commonRows+cancelReasonRow,
		),
	},
	"ghost_cancellation": {
		Subject: "Prenotazione annullata: nessun check-in · {{institute.name}}",
		BodyHTML: wrap(
			`<span class="pill pill-cancel">AUTO-ANNULLATA</span>`,
			"Prenotazione annullata per mancato check-in",
			"Ciao {{user.firstName}}, la tua prenotazione è stata annullata automaticamente perché non è stato registrato il check-in entro il tempo di tolleranza. L'aula è stata liberata e resa disponibile ad altri utenti. Per la prossima prenotazione ricordati di scansionare il QR all'ingresso dell'aula:",
			commonRows,
		),
	},
	KindPendingAdmin: {
		Subject: "Nuova richiesta di prenotazione da approvare · {{institute.name}}",
		BodyHTML: wrap(
			`<span class="pill pill-info">DA APPROVARE</span>`,
			"Richiesta di prenotazione in attesa",
			"{{user.firstName}} {{user.lastName}} ha richiesto la prenotazione di un'aula soggetta ad approvazione. Verifica i dettagli e approva o rifiuta dal pannello amministratore.",
			commonRows+`
      <div class="row"><div class="label">Richiedente</div><div class="val">{{user.firstName}} {{user.lastName}} · {{user.email}}</div></div>`,
		),
	},
	"booking_approved": {
		Subject: "Prenotazione approvata · {{institute.name}}",
		BodyHTML: wrap(
			`<span class="pill pill-ok">APPROVATA</span>`,
			"La tua prenotazione è stata approvata",
			"Ciao {{user.firstName}}, la richiesta per un'aula soggetta ad approvazione è stata accolta. La prenotazione è ora confermata:",
			commonRows,
		),
	},
	"booking_rejected": {
		Subject: "Prenotazione non approvata · {{institute.name}}",
		BodyHTML: wrap(
			`<span class="pill pill-cancel">NON APPROVATA</span>`,
			"La tua richiesta non è stata approvata",
			"Ciao {{user.firstName}}, la richiesta per la seguente prenotazione non è stata approvata. Puoi contattare la segreteria per maggiori informazioni o presentare una nuova richiesta.",
			commonRows+cancelReasonRow,
		),
	},
}
