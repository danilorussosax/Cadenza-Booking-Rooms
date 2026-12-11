package announcementsapi

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/mail"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/tenanturl"
)

// KindAnnouncementPublished è il kind della mail di un avviso.
const KindAnnouncementPublished = "announcement_published"

// Priorità delle mail degli avvisi in mail_outbox: 9, sotto le
// transazionali (5), come la 1.x.
const priorityAnnouncement = 9

// Motivi di "skipped" della 1.x.
const (
	SkippedNotFound        = "not_found"
	SkippedInactive        = "inactive"
	SkippedAlreadySent     = "already_sent"
	SkippedFutureDated     = "future_dated"
	SkippedSMTPOff         = "smtp_off"
	SkippedNoAudienceMatch = "no_audience_match"
	SkippedNoRecipients    = "no_recipients"
)

// BroadcastResult è il risultato di sendAnnouncementBroadcast:
// { sent, skipped } oppure { sent, recipients }.
type BroadcastResult struct {
	Sent       int     `json:"sent"`
	Skipped    *string `json:"skipped,omitempty"`
	Recipients *int    `json:"recipients,omitempty"`
}

func skipped(reason string) BroadcastResult { return BroadcastResult{Skipped: &reason} }

// Broadcaster accoda in mail_outbox la mail di un avviso ai destinatari
// della sua audience, come services/announcementEmail.js della 1.x. È anche
// la funzione che un job potrà chiamare per gli avvisi pubblicati in futuro.
type Broadcaster struct {
	// BaseURL è FRONTEND_URL della 1.x ({{baseUrl}} del modello); l'origine
	// dell'istituto nel contesto (tenanturl) ha la precedenza.
	BaseURL string
	// EnvSMTP dice se l'SMTP è configurato dall'ambiente (SMTP_HOST della
	// 1.x): la posta vale attiva anche senza mail_settings abilitato.
	EnvSMTP bool
	// Location è il fuso usato se Institute.timezone è vuoto; nil → Europe/Rome.
	Location *time.Location
	// Now è l'orologio; nil → time.Now.
	Now func() time.Time
	// Logger; nil → slog.Default().
	Logger *slog.Logger
}

func (b *Broadcaster) now() time.Time {
	if b.Now != nil {
		return b.Now()
	}
	return time.Now()
}

func (b *Broadcaster) logger() *slog.Logger {
	if b.Logger != nil {
		return b.Logger
	}
	return slog.Default()
}

// Broadcast è sendAnnouncementBroadcast: idempotente grazie a emailSentAt
// (un avviso già inviato non riparte) e alla chiave
// "announcement:<id>:user:<uid>" di ogni riga. Gira sulla connessione db
// senza transazione propria, come la 1.x: ogni accodamento è a sé e un suo
// errore salta solo quel destinatario.
func (b *Broadcaster) Broadcast(ctx context.Context, db tenantdb.DBTX, id int32) (BroadcastResult, error) {
	q := tenantdb.New(db)
	ann, err := q.AnnGet(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return skipped(SkippedNotFound), nil
	}
	if err != nil {
		return BroadcastResult{}, err
	}
	now := configkit.JSMillis(b.now())
	switch {
	case !ann.IsActive:
		return skipped(SkippedInactive), nil
	case ann.EmailSentAt != nil:
		return skipped(SkippedAlreadySent), nil
	case ann.PublishedAt.After(now):
		return skipped(SkippedFutureDated), nil
	}
	settings, err := q.MailSettingsRow(ctx)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return BroadcastResult{}, err
	}
	dbSMTP := settings.IsEnabled != nil && *settings.IsEnabled && deref(settings.Host) != ""
	if !dbSMTP && !b.EnvSMTP {
		return skipped(SkippedSMTPOff), nil
	}

	aud := ParseAudience(ann.Audience)
	var filter tenantdb.AnnRecipientsParams
	switch aud.Kind {
	case KindBuilding:
		return skipped(SkippedNoAudienceMatch), nil
	case KindRole:
		r := tenantdb.EnumUsersRole(aud.Role)
		filter.Role = &r
	case KindCourse:
		cid, ok := aud.int32ID()
		if !ok {
			cid = -1 // nessun corso può avere questo id
		}
		filter.CourseID = &cid
	}
	recipients, err := q.AnnRecipients(ctx, filter)
	if err != nil {
		return BroadcastResult{}, err
	}
	markSent := func() error {
		t := configkit.JSMillis(b.now())
		return q.AnnSetEmailSentAt(ctx, tenantdb.AnnSetEmailSentAtParams{ID: ann.ID, EmailSentAt: &t, Now: t})
	}
	if len(recipients) == 0 {
		if err := markSent(); err != nil {
			return BroadcastResult{}, err
		}
		return skipped(SkippedNoRecipients), nil
	}

	tpl, err := announcementTemplate(ctx, q)
	if err != nil {
		return BroadcastResult{}, err
	}
	common, loc, err := b.templateContext(ctx, q, now)
	if err != nil {
		return BroadcastResult{}, err
	}
	var replyTo *string
	if dbSMTP && deref(settings.ReplyTo) != "" {
		replyTo = settings.ReplyTo
	}
	expiresLong := ""
	if ann.ExpiresAt != nil {
		expiresLong = formatDateLong(ann.ExpiresAt.In(loc))
	}
	queued := 0
	for _, u := range recipients {
		vars := mail.Context{}
		for k, v := range common {
			vars[k] = v
		}
		vars["user"] = mail.Context{"firstName": u.FirstName, "lastName": u.LastName, "email": u.Email}
		vars["announcement"] = mail.Context{
			"title":           ann.Title,
			"body":            ann.Body,
			"publishedAtLong": formatDateLong(ann.PublishedAt.In(loc)),
			"expiresAtLong":   expiresLong,
		}
		ok, err := b.enqueue(ctx, q, settings, outboxMail{
			to:             u.Email,
			subject:        mail.RenderText(tpl.Subject, vars),
			html:           mail.RenderHTML(tpl.BodyHTML, vars),
			replyTo:        replyTo,
			idempotencyKey: fmt.Sprintf("announcement:%d:user:%d", ann.ID, u.ID),
		})
		if err != nil {
			if ctx.Err() != nil {
				return BroadcastResult{}, err
			}
			// enqueueMail della 1.x: l'errore è registrato e l'invio prosegue.
			b.logger().ErrorContext(ctx, "avvisi: accodamento della mail fallito", "announcement", ann.ID, "err", err)
			continue
		}
		if ok {
			queued++
		}
	}
	if err := markSent(); err != nil {
		return BroadcastResult{}, err
	}
	n := len(recipients)
	return BroadcastResult{Sent: queued, Recipients: &n}, nil
}

// announcementTemplate è getTemplate('announcement_published').
func announcementTemplate(ctx context.Context, q *tenantdb.Queries) (mail.Template, error) {
	row, err := q.MailTemplateByKind(ctx, KindAnnouncementPublished)
	if errors.Is(err, pgx.ErrNoRows) {
		return defaultTemplate, nil
	}
	if err != nil {
		return mail.Template{}, err
	}
	if row.IsEnabled != nil && *row.IsEnabled {
		return mail.Template{Subject: row.Subject, BodyHTML: row.BodyHtml}, nil
	}
	return defaultTemplate, nil
}

// templateContext è buildTemplateContext({ institute, footerHint: 'avvisi' })
// della 1.x; restituisce anche il fuso dell'istituto per le date dell'avviso.
func (b *Broadcaster) templateContext(ctx context.Context, q *tenantdb.Queries, now time.Time) (mail.Context, *time.Location, error) {
	name, copyright := "Cadenza", "Cadenza · Per disattivare le notifiche avvisi vai sul tuo profilo."
	loc := b.Location
	if loc == nil {
		loc, _ = time.LoadLocation(mail.DefaultTimeZone)
	}
	inst, err := q.MailInstitute(ctx)
	switch {
	case err == nil:
		if inst.Name != "" {
			name = inst.Name
		}
		if deref(inst.Copyright) != "" {
			copyright = *inst.Copyright
		}
		if tz := deref(inst.Timezone); tz != "" {
			if l, err := time.LoadLocation(tz); err == nil {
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
		"baseUrl": strings.TrimSuffix(tenanturl.Base(ctx, b.BaseURL), "/"),
	}, loc, nil
}

type outboxMail struct {
	to, subject, html, idempotencyKey string
	replyTo                           *string
}

// enqueue è enqueueMail della 1.x senza transazione, priorità 9: niente
// riga senza destinatario, oggetto o corpo, se il destinatario ha un
// hard-bounce (un errore del controllo non blocca) o se supera la soglia
// oraria; una chiave già presente non scrive nulla. ok = riga accodata.
func (b *Broadcaster) enqueue(ctx context.Context, q *tenantdb.Queries, settings tenantdb.MailSettingsRowRow, m outboxMail) (bool, error) {
	if m.to == "" || m.subject == "" || m.html == "" {
		return false, nil
	}
	if bounced, err := q.MailRecipientBounced(ctx, m.to); err == nil && bounced {
		return false, nil
	}
	now := configkit.JSMillis(b.now())
	if limit := max(0, settings.ThrottlePerRecipientPerHour); limit > 0 {
		since := now.Add(-time.Hour)
		n, err := q.MailRecipientRecentCount(ctx, tenantdb.MailRecipientRecentCountParams{Recipient: m.to, Since: &since})
		if err != nil {
			return false, err
		}
		if n >= limit {
			b.logger().InfoContext(ctx, "avvisi: accodamento limitato (soglia per destinatario)", "count", n, "throttle", limit)
			return false, nil
		}
	}
	key := m.idempotencyKey
	rows, err := q.MailEnqueue(ctx, tenantdb.MailEnqueueParams{
		Kind:           KindAnnouncementPublished,
		Recipient:      m.to,
		Subject:        m.subject,
		BodyHtml:       m.html,
		ReplyTo:        m.replyTo,
		Priority:       priorityAnnouncement,
		IdempotencyKey: &key,
		Now:            now,
	})
	if err != nil {
		return false, err
	}
	return rows > 0, nil
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}
