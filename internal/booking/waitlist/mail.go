package waitlist

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/mail"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/tenanturl"
)

// KindClaim è il kind della mail al candidato avvisato.
const KindClaim = "claim_waitlist"

// ClaimTemplate è il modello predefinito di claim_waitlist, copiato da
// services/mailTemplateDefaults.js della 1.x (vale se mail_templates non ha
// una riga abilitata per il kind).
var ClaimTemplate = mail.Template{
	Subject: "È il tuo turno: aula liberata · {{institute.name}}",
	BodyHTML: `<!doctype html>
<html lang="it"><head><meta charset="utf-8"><style>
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
</style></head>
<body>
  <div class="card">
    <div style="margin-bottom: 12px"><span class="pill pill-ok">DISPONIBILE</span></div>
    <h1>L'aula che attendevi è libera</h1>
    <p class="meta">Ciao {{user.firstName}}, una prenotazione è stata cancellata e ora puoi confermare il tuo posto. Hai 30 minuti di tempo: oltre questo limite la coda passa al successivo.</p>
    <div style="margin-top: 16px">
      <div class="row"><div class="label">Aula</div><div class="val">{{room.name}}{{#if building.name}} · {{building.name}}{{/if}}{{#if room.floor}} · {{room.floor}}{{/if}}</div></div>
      <div class="row"><div class="label">Quando</div><div class="val">{{booking.dateLong}}</div></div>
      <div class="row"><div class="label">Orario</div><div class="val">{{booking.timeRange}}</div></div>
      <div class="row"><div class="label">Tipo</div><div class="val">{{booking.type}}</div></div>
      {{#if booking.purpose}}<div class="row"><div class="label">Titolo</div><div class="val">{{booking.purpose}}</div></div>{{/if}}
      <div style="margin-top:24px;text-align:center;">
        <a href="{{extra.claimUrl}}" style="display:inline-block;background:#0f5132;color:#fff;font-weight:600;padding:12px 24px;border-radius:8px;text-decoration:none;">Conferma prenotazione</a>
      </div>
      <p style="margin-top:16px;font-size:12px;color:#6b7280;">Scade alle {{extra.expiresAt}}.</p>
    </div>
    <p class="footer">{{institute.copyright}}</p>
  </div>
</body></html>`,
}

// MailNotifier implementa Notifier come notifyNextOnSlot della 1.x: se la
// posta è attiva (emailEnabled), sendBookingEmail con kind claim_waitlist,
// la voce della coda come "booking" ed extra { claimUrl, expiresAt }. La riga
// di mail_outbox è la stessa della 1.x: oggetto, HTML, priorità 5, replyTo e
// chiave di idempotenza "booking:<id voce>:claim_waitlist" (la 1.x usa l'id
// della voce al posto di quello della prenotazione).
//
// Lo zero value è utilizzabile.
type MailNotifier struct {
	// BaseURL è FRONTEND_URL (o APP_URL) della 1.x: rende assoluto claimUrl
	// e vale {{baseUrl}} nei modelli. L'origine dell'istituto nel contesto
	// (tenanturl) ha la precedenza.
	BaseURL string
	// EnvSMTP dice se c'è un SMTP configurato fuori dal database (SMTP_HOST
	// della 1.x): con la posta del database spenta la mail parte lo stesso.
	EnvSMTP bool
	// Location è il fuso se Institute.timezone è vuoto; nil → Europe/Rome.
	Location *time.Location
	// Now è l'orologio (now.* del modello, finestra del throttle); nil →
	// time.Now.
	Now func() time.Time
	// Logger; nil → slog.Default().
	Logger *slog.Logger
}

var _ Notifier = (*MailNotifier)(nil)

func (m *MailNotifier) now() time.Time {
	if m.Now != nil {
		return m.Now()
	}
	return time.Now()
}

func (m *MailNotifier) logger() *slog.Logger {
	if m.Logger != nil {
		return m.Logger
	}
	return slog.Default()
}

// WaitlistClaim implementa Notifier.
func (m *MailNotifier) WaitlistClaim(ctx context.Context, db tenantdb.DBTX, entryID int64, expiresAt time.Time) error {
	if entryID <= 0 || entryID > maxInt32 {
		return nil
	}
	q := tenantdb.New(db)
	settings, err := q.MailSettingsRow(ctx)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("waitlist: lettura di mail_settings: %w", err)
	}
	dbSMTP := settings.IsEnabled != nil && *settings.IsEnabled && deref(settings.Host) != ""
	if !dbSMTP && !m.EnvSMTP {
		return nil // emailEnabled() falso: nessuna mail
	}

	entry, err := q.WlApiByID(ctx, int32(entryID))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("waitlist: lettura della voce %d: %w", entryID, err)
	}
	user, err := q.WlApiClaimUser(ctx, entry.UserId)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("waitlist: lettura dell'utente %d: %w", entry.UserId, err)
	}
	// sendBookingEmail: indirizzo, interruttore generale e preferenza della
	// conferma (claim_waitlist → notifyOnConfirmation).
	if user.Email == "" || isFalse(user.EmailNotifications) || isFalse(user.NotifyOnConfirmation) {
		return nil
	}

	var inst *mail.InstituteData
	instRow, err := q.MailInstitute(ctx)
	switch {
	case err == nil:
		inst = &mail.InstituteData{Name: instRow.Name, Copyright: instRow.Copyright}
	case !errors.Is(err, pgx.ErrNoRows):
		return fmt.Errorf("waitlist: lettura dell'istituto: %w", err)
	}
	loc := m.Location
	if loc == nil {
		loc, _ = time.LoadLocation(mail.DefaultTimeZone)
	}
	if inst != nil && instRow.Timezone != nil && *instRow.Timezone != "" {
		l, err := time.LoadLocation(*instRow.Timezone)
		if err != nil {
			m.logger().WarnContext(ctx, "waitlist: fuso dell'istituto non valido, mail scartata", "timezone", *instRow.Timezone)
			return nil
		}
		loc = l
	}

	data := mail.BookingData{Start: entry.StartTime, End: entry.EndTime, Purpose: entry.Purpose, CancelReason: entry.CancelReason}
	if entry.Type != nil {
		t := string(*entry.Type)
		data.Type = &t
	}
	room, err := q.WlApiClaimRoom(ctx, entry.RoomId)
	switch {
	case err == nil:
		data.Room = &mail.RoomData{Name: room.Name, Floor: room.Floor, Capacity: room.Capacity}
		if room.BuildingID != nil {
			data.Room.BuildingName = room.BuildingName
		}
	case !errors.Is(err, pgx.ErrNoRows):
		return fmt.Errorf("waitlist: lettura dell'aula: %w", err)
	}

	baseURL := tenanturl.Base(ctx, m.BaseURL) // origine dell'istituto (tenanturl)
	base := strings.TrimSuffix(baseURL, "/")
	extra := map[string]string{
		"claimUrl":  base + "/waitlist/claim/" + strconv.FormatInt(entryID, 10),
		"expiresAt": formatNotification(expiresAt.In(loc)),
	}
	recipient := mail.Recipient{FirstName: user.FirstName, LastName: user.LastName, Email: user.Email, Matricola: deref(user.Matricola)}
	now := m.now()
	vars := mail.BookingContext(recipient, data, inst, loc, now, baseURL, extra)

	tpl := ClaimTemplate
	row, err := q.MailTemplateByKind(ctx, KindClaim)
	switch {
	case err == nil:
		if row.IsEnabled != nil && *row.IsEnabled {
			tpl = mail.Template{Subject: row.Subject, BodyHTML: row.BodyHtml}
		}
	case !errors.Is(err, pgx.ErrNoRows):
		return fmt.Errorf("waitlist: lettura del modello: %w", err)
	}
	subject := mail.RenderText(tpl.Subject, vars)
	html := mail.RenderHTML(tpl.BodyHTML, vars)
	return m.enqueue(ctx, q, settings, user.Email, subject, html, fmt.Sprintf("booking:%d:%s", entryID, KindClaim), now)
}

// enqueue è enqueueMail della 1.x chiamato da sendBookingEmail (priorità 5,
// filtri bounce e throttle, replyTo dell'SMTP del database).
func (m *MailNotifier) enqueue(ctx context.Context, q *tenantdb.Queries, settings tenantdb.MailSettingsRowRow, to, subject, html, key string, now time.Time) error {
	if to == "" || subject == "" || html == "" {
		return nil
	}
	if tooLong(subject, 500) || tooLong(to, 320) {
		m.logger().WarnContext(ctx, "waitlist: oggetto o destinatario troppo lunghi, mail scartata")
		return nil
	}
	var replyTo *string
	if settings.IsEnabled != nil && *settings.IsEnabled && deref(settings.Host) != "" && deref(settings.ReplyTo) != "" {
		replyTo = settings.ReplyTo
	}
	bounced, err := q.MailRecipientBounced(ctx, to)
	if err != nil {
		return fmt.Errorf("waitlist: controllo bounce: %w", err)
	}
	if bounced {
		return nil
	}
	if limit := max(0, settings.ThrottlePerRecipientPerHour); limit > 0 {
		since := now.Add(-time.Hour)
		n, err := q.MailRecipientRecentCount(ctx, tenantdb.MailRecipientRecentCountParams{Recipient: to, Since: &since})
		if err != nil {
			return fmt.Errorf("waitlist: controllo throttle: %w", err)
		}
		if n >= limit {
			return nil
		}
	}
	_, err = q.MailEnqueue(ctx, tenantdb.MailEnqueueParams{
		Kind:           KindClaim,
		Recipient:      to,
		Subject:        subject,
		BodyHtml:       html,
		ReplyTo:        replyTo,
		Priority:       5,
		IdempotencyKey: &key,
		Now:            now.UTC().Truncate(time.Millisecond),
	})
	if err != nil {
		return fmt.Errorf("waitlist: accodamento della mail: %w", err)
	}
	return nil
}

var monthsShortIT = [...]string{"gen", "feb", "mar", "apr", "mag", "giu", "lug", "ago", "set", "ott", "nov", "dic"}

// formatNotification è 'DD MMM YYYY · HH:mm' di dayjs in italiano.
func formatNotification(t time.Time) string {
	return fmt.Sprintf("%02d %s %d · %s", t.Day(), monthsShortIT[t.Month()-1], t.Year(), t.Format("15:04"))
}

// tooLong dice se PostgreSQL rifiuterebbe s in un varchar(n).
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

func isFalse(p *bool) bool { return p != nil && !*p }
