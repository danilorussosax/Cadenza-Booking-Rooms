package announcementsapi

import (
	"fmt"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/mail"
)

// defaultTemplate è il modello predefinito announcement_published di
// services/mailTemplateDefaults.js della 1.x (wrap() con il pill AVVISO),
// copiato carattere per carattere (TestModelloComeLa1x lo confronta con
// quello di Node): vale quando mail_templates non ha una riga abilitata.
var defaultTemplate = mail.Template{
	Subject: "Avviso: {{announcement.title}} · {{institute.name}}",
	BodyHTML: `<!doctype html>
<html lang="it"><head><meta charset="utf-8"><style>` + baseStyles + `</style></head>
<body>
  <div class="card">
    <div style="margin-bottom: 12px"><span class="pill pill-info">AVVISO</span></div>
    <h1>{{announcement.title}}</h1>
    <p class="meta">Ciao {{user.firstName}}, è stato pubblicato un nuovo avviso che ti riguarda:</p>
    <div style="margin-top: 16px">
<div class="row"><div class="val" style="white-space:pre-wrap;line-height:1.6;font-size:14px">{{announcement.body}}</div></div>
      {{#if announcement.expiresAtLong}}<div class="row"><div class="label">Scade</div><div class="val">{{announcement.expiresAtLong}}</div></div>{{/if}}
    </div>
    <p class="footer">{{institute.copyright}}</p>
  </div>
</body></html>`,
}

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

// Nomi italiani di dayjs/locale/it, minuscoli come nella 1.x.
var (
	weekdaysIT    = [...]string{"domenica", "lunedì", "martedì", "mercoledì", "giovedì", "venerdì", "sabato"}
	monthsIT      = [...]string{"gennaio", "febbraio", "marzo", "aprile", "maggio", "giugno", "luglio", "agosto", "settembre", "ottobre", "novembre", "dicembre"}
	monthsShortIT = [...]string{"gen", "feb", "mar", "apr", "mag", "giu", "lug", "ago", "set", "ott", "nov", "dic"}
)

// formatDateLong è il formato dayjs 'dddd D MMMM YYYY' in italiano.
func formatDateLong(t time.Time) string {
	return fmt.Sprintf("%s %d %s %d", weekdaysIT[t.Weekday()], t.Day(), monthsIT[t.Month()-1], t.Year())
}
