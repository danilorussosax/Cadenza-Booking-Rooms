package loan

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/mail"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/tenanturl"
)

// Mailer accoda le mail del prestito in mail_outbox come
// sendInstrumentLoanEmail della 1.x (services/instrumentLoanEmail.js →
// mailContext.renderAndQueue → enqueueMail): stesso oggetto, stesso HTML,
// stesse colonne, priorità 5, chiave di idempotenza "loan:<id>:<kind>",
// filtri bounce e throttle. Implementa Notifier; lo zero value è
// utilizzabile.
//
// Differenza voluta: la 1.x carica l'utente del prestito con i soli campi
// pubblici (id, nome, email, matricola, ruolo), quindi non vede
// emailNotifications e manda la mail anche a chi ha disattivato le
// notifiche; qui la preferenza è rispettata, come per le prenotazioni.
type Mailer struct {
	// BaseURL è FRONTEND_URL della 1.x: {{baseUrl}} nei modelli; l'origine
	// dell'istituto nel contesto (tenanturl) ha la precedenza.
	BaseURL string
	// Location è il fuso usato se Institute.timezone è vuoto; nil →
	// Europe/Rome.
	Location *time.Location
	// Now è l'orologio; nil → time.Now.
	Now func() time.Time
	// Logger; nil → slog.Default().
	Logger *slog.Logger
}

var _ Notifier = (*Mailer)(nil)

// ErrUnknownKind è restituito per un kind senza modello.
var ErrUnknownKind = errors.New("loan: tipo di mail sconosciuto")

const (
	priorityTransactional = 5
	maxSubjectLen         = 500
	maxToLen              = 320
)

func (m *Mailer) now() time.Time {
	if m.Now != nil {
		return m.Now()
	}
	return time.Now()
}

func (m *Mailer) logger() *slog.Logger {
	if m.Logger != nil {
		return m.Logger
	}
	return slog.Default()
}

// Nomi italiani di dayjs/locale/it.
var (
	weekdaysIT    = [...]string{"domenica", "lunedì", "martedì", "mercoledì", "giovedì", "venerdì", "sabato"}
	monthsIT      = [...]string{"gennaio", "febbraio", "marzo", "aprile", "maggio", "giugno", "luglio", "agosto", "settembre", "ottobre", "novembre", "dicembre"}
	monthsShortIT = [...]string{"gen", "feb", "mar", "apr", "mag", "giu", "lug", "ago", "set", "ott", "nov", "dic"}
)

// DateLong è 'dddd D MMMM YYYY' in italiano.
func DateLong(t time.Time) string {
	return fmt.Sprintf("%s %d %s %d", weekdaysIT[t.Weekday()], t.Day(), monthsIT[t.Month()-1], t.Year())
}

// durationLabel è durationLabel della 1.x (giorni inclusivi).
func durationLabel(from, to time.Time) string {
	days := int(DateOf(to).Sub(DateOf(from)).Hours()/24) + 1
	switch {
	case days <= 0:
		return "—"
	case days == 1:
		return "1 giorno"
	}
	return fmt.Sprintf("%d giorni", days)
}

// LoanEmail implementa Notifier. Nessuna mail (e nessun errore) se il
// prestito o il destinatario non esistono più, se l'utente non ha email o
// ha disattivato le notifiche.
func (m *Mailer) LoanEmail(ctx context.Context, db tenantdb.DBTX, loanID int32, kind string) error {
	tpl, ok := LoanTemplates[kind]
	if !ok {
		return fmt.Errorf("%w: %q", ErrUnknownKind, kind)
	}
	q := tenantdb.New(db)
	l, err := q.LoansByID(ctx, loanID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	user, err := q.LoansMailUser(ctx, l.UserId)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if user.Email == "" || (user.EmailNotifications != nil && !*user.EmailNotifications) {
		return nil
	}
	instr := mail.Context{"name": "", "code": "", "brand": "", "model": "", "serialNumber": ""}
	if in, err := q.LoansInstrumentByID(ctx, l.InstrumentId); err == nil {
		instr = mail.Context{
			"name": in.Name, "code": deref(in.Code), "brand": deref(in.Brand),
			"model": deref(in.Model), "serialNumber": deref(in.SerialNumber),
		}
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}

	// Modello: quello personalizzato di mail_templates se abilitato.
	row, err := q.MailTemplateByKind(ctx, kind)
	switch {
	case err == nil:
		if row.IsEnabled != nil && *row.IsEnabled {
			tpl = mail.Template{Subject: row.Subject, BodyHTML: row.BodyHtml}
		}
	case !errors.Is(err, pgx.ErrNoRows):
		return err
	}

	now := m.now()
	vars, loc, err := m.commonContext(ctx, q, now)
	if err != nil {
		return err
	}
	today := DateOf(now.In(loc))
	vars["user"] = mail.Context{
		"firstName": user.FirstName, "lastName": user.LastName, "email": user.Email, "matricola": deref(user.Matricola),
	}
	vars["instrument"] = instr
	vars["loan"] = mail.Context{
		"fromDateLong":  DateLong(l.FromDate),
		"toDateLong":    DateLong(l.ToDate),
		"fromDateShort": l.FromDate.Format("02/01/2006"),
		"toDateShort":   l.ToDate.Format("02/01/2006"),
		"durationLabel": durationLabel(l.FromDate, l.ToDate),
		"daysToReturn":  max(0, int(DateOf(l.ToDate).Sub(today).Hours()/24)),
		"notes":         deref(l.Notes),
		"status":        string(l.Status),
	}
	return m.enqueue(ctx, q, kind, user.Email, mail.RenderText(tpl.Subject, vars), mail.RenderHTML(tpl.BodyHTML, vars),
		fmt.Sprintf("loan:%d:%s", l.ID, kind), now)
}

// commonContext è buildTemplateContext della 1.x (variante
// "notification"): institute.{name,copyright}, now.* nel fuso
// dell'istituto e baseUrl.
func (m *Mailer) commonContext(ctx context.Context, q *tenantdb.Queries, now time.Time) (mail.Context, *time.Location, error) {
	name, copyright := "Cadenza", mail.DefaultCopyright
	loc := m.Location
	if loc == nil {
		loc = defaultLoc
	}
	inst, err := q.MailInstitute(ctx)
	switch {
	case err == nil:
		if inst.Name != "" {
			name = inst.Name
		}
		if inst.Copyright != nil && *inst.Copyright != "" {
			copyright = *inst.Copyright
		}
		if inst.Timezone != nil && *inst.Timezone != "" {
			if l, err := time.LoadLocation(*inst.Timezone); err == nil {
				loc = l
			}
		}
	case !errors.Is(err, pgx.ErrNoRows):
		return nil, nil, err
	}
	n := now.In(loc)
	return mail.Context{
		"institute": mail.Context{"name": name, "copyright": copyright},
		"now": mail.Context{
			"dateTime": fmt.Sprintf("%02d %s %d · %s", n.Day(), monthsShortIT[n.Month()-1], n.Year(), n.Format("15:04")),
			"date":     n.Format("02/01/2006"),
			"time":     n.Format("15:04"),
		},
		"baseUrl": strings.TrimSuffix(tenanturl.Base(ctx, m.BaseURL), "/"),
	}, loc, nil
}

// enqueue è enqueueMail della 1.x senza transazione propria: niente riga se
// mancano destinatario, oggetto o corpo, se il destinatario ha un
// hard-bounce o supera la soglia oraria; una chiave di idempotenza già
// presente non scrive nulla. Un oggetto o un destinatario troppo lunghi
// (errore di INSERT registrato e ignorato nella 1.x) scartano la mail prima
// di toccare la transazione.
func (m *Mailer) enqueue(ctx context.Context, q *tenantdb.Queries, kind, to, subject, html, key string, now time.Time) error {
	if to == "" || subject == "" || html == "" {
		return nil
	}
	if tooLong(subject, maxSubjectLen) || tooLong(to, maxToLen) {
		m.logger().WarnContext(ctx, "loan: oggetto o destinatario troppo lunghi, mail scartata", "kind", kind)
		return nil
	}
	settings, err := q.MailSettingsRow(ctx)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	var replyTo *string
	if settings.IsEnabled != nil && *settings.IsEnabled && deref(settings.Host) != "" && deref(settings.ReplyTo) != "" {
		replyTo = settings.ReplyTo
	}
	bounced, err := q.MailRecipientBounced(ctx, to)
	if err != nil {
		return err
	}
	if bounced {
		return nil
	}
	if limit := max(0, settings.ThrottlePerRecipientPerHour); limit > 0 {
		since := now.Add(-time.Hour)
		n, err := q.MailRecipientRecentCount(ctx, tenantdb.MailRecipientRecentCountParams{Recipient: to, Since: &since})
		if err != nil {
			return err
		}
		if n >= limit {
			m.logger().InfoContext(ctx, "loan: accodamento limitato (soglia per destinatario)", "kind", kind, "count", n)
			return nil
		}
	}
	_, err = q.MailEnqueue(ctx, tenantdb.MailEnqueueParams{
		Kind: kind, Recipient: to, Subject: subject, BodyHtml: html, ReplyTo: replyTo,
		Priority: priorityTransactional, IdempotencyKey: &key, Now: now.UTC().Truncate(time.Millisecond),
	})
	return err
}

func tooLong(s string, n int) bool {
	if utf8.RuneCountInString(s) <= n {
		return false
	}
	return strings.TrimRight(string([]rune(s)[n:]), " ") != ""
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// ---------------------------------------------------------------------------
// Modelli predefiniti (services/mailTemplateDefaults.js)
// ---------------------------------------------------------------------------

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

func wrap(pillHTML, title, intro string) string {
	return `<!doctype html>
<html lang="it"><head><meta charset="utf-8"><style>` + baseStyles + `</style></head>
<body>
  <div class="card">
    <div style="margin-bottom: 12px">` + pillHTML + `</div>
    <h1>` + title + `</h1>
    <p class="meta">` + intro + `</p>
    <div style="margin-top: 16px">
` + loanRows + `
    </div>
    <p class="footer">{{institute.copyright}}</p>
  </div>
</body></html>`
}

const loanRows = `      <div class="row"><div class="label">Strumento</div><div class="val">{{instrument.name}}{{#if instrument.code}} · {{instrument.code}}{{/if}}{{#if instrument.brand}} · {{instrument.brand}}{{/if}}{{#if instrument.model}} · {{instrument.model}}{{/if}}</div></div>
      <div class="row"><div class="label">Periodo</div><div class="val">{{loan.fromDateLong}} → {{loan.toDateLong}}</div></div>
      <div class="row"><div class="label">Durata</div><div class="val">{{loan.durationLabel}}</div></div>
      {{#if loan.notes}}<div class="row"><div class="label">Note</div><div class="val">{{loan.notes}}</div></div>{{/if}}`

// LoanTemplates sono i modelli predefiniti delle mail del prestito (il
// promemoria e lo scaduto li usa lo scheduler, non ancora portato). Il test
// TestModelliComeLa1x li confronta con quelli della 1.x.
var LoanTemplates = map[string]mail.Template{
	MailRequested: {
		Subject: "Richiesta di prestito ricevuta · {{institute.name}}",
		BodyHTML: wrap(`<span class="pill pill-info">RICHIESTA</span>`, "Richiesta di prestito ricevuta",
			"Ciao {{user.firstName}}, abbiamo ricevuto la tua richiesta di prestito. Ti avviseremo non appena un amministratore l'avrà valutata:"),
	},
	MailApproved: {
		Subject: "Prestito approvato · {{institute.name}}",
		BodyHTML: wrap(`<span class="pill pill-ok">APPROVATO</span>`, "Prestito approvato",
			"Ciao {{user.firstName}}, la tua richiesta è stata approvata. Puoi ritirare lo strumento secondo gli accordi con la segreteria:"),
	},
	MailRejected: {
		Subject: "Prestito non approvato · {{institute.name}}",
		BodyHTML: wrap(`<span class="pill pill-cancel">NON APPROVATO</span>`, "Prestito non approvato",
			"Ciao {{user.firstName}}, la tua richiesta di prestito non è stata approvata. Per maggiori informazioni contatta la segreteria:"),
	},
	MailReturned: {
		Subject: "Restituzione registrata · {{institute.name}}",
		BodyHTML: wrap(`<span class="pill pill-ok">RESTITUITO</span>`, "Restituzione registrata",
			"Ciao {{user.firstName}}, abbiamo registrato la restituzione del seguente strumento:"),
	},
	"loan_reminder": {
		Subject: "Promemoria · Restituzione strumento tra {{loan.daysToReturn}} giorni · {{institute.name}}",
		BodyHTML: wrap(`<span class="pill pill-info">PROMEMORIA</span>`, "Restituzione strumento in scadenza",
			`Ciao {{user.firstName}}, ti ricordiamo che il prestito qui sotto sta per scadere. Riconsegna lo strumento entro la data prevista per non finire in stato "scaduto":`),
	},
	"loan_overdue": {
		Subject: "Restituzione strumento in ritardo · {{institute.name}}",
		BodyHTML: wrap(`<span class="pill pill-cancel">SCADUTO</span>`, "Prestito scaduto: restituisci al più presto",
			"Ciao {{user.firstName}}, il prestito sotto indicato risulta scaduto. Ti chiediamo di restituire lo strumento al più presto:"),
	},
}
