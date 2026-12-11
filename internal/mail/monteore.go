package mail

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/monteore"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/tenanturl"
)

// Mail del Monte Ore: Mailer implementa monteore.Notifier (decisioni sulle
// variazioni, mailContext.renderAndQueue con transaction della 1.x) e
// monteore.CalendarNotifier (aggiornamento del calendario, MailOutbox.create
// di monteOreCalendarUpdateService.js). Le righe vanno in mail_outbox nella
// transazione del dominio, senza filtri bounce e throttle (con transaction
// la 1.x li salta) e senza ON CONFLICT: un errore fa fallire l'operazione.

var (
	_ monteore.Notifier         = (*Mailer)(nil)
	_ monteore.CalendarNotifier = (*Mailer)(nil)
)

// monteOreDecisionTemplate è il modello predefinito delle tre decisioni
// (monte_ore_approved, _modified, _rejected) di mailTemplateDefaults.js.
var monteOreDecisionTemplate = Template{
	Subject: "Monte ore {{academicYear}}: variazione {{outcome}}",
	BodyHTML: wrap(
		"",
		"Variazione monte ore {{outcome}}",
		"Gentile {{firstName}}, il revisore ha deciso la tua richiesta.",
		`<p>Anno accademico: {{academicYear}}</p><p>Motivazione: {{reason}}</p><h2>Prima</h2><pre>{{before}}</pre><h2>Dopo</h2><pre>{{after}}</pre><p>Ore annuali: {{hours}} · Richieste residue: {{remaining}}</p><p><a href="{{url}}">Consulta la richiesta</a></p>`,
	),
}

// MonteOreDefaults sono i modelli predefiniti delle mail del Monte Ore
// personalizzabili da mail_templates (la mail del calendario ha testo fisso).
var MonteOreDefaults = map[string]Template{
	monteore.MailMonteOreApproved: monteOreDecisionTemplate,
	monteore.MailMonteOreModified: monteOreDecisionTemplate,
	monteore.MailMonteOreRejected: monteOreDecisionTemplate,
}

// calendarSubject e calendarBody sono la mail fissa dell'aggiornamento del
// calendario.
const (
	calendarSubject = "Monte ore %s: calendario aggiornato"
	calendarBody    = "<p>Gentile {{name}}, il revisore ha sospeso queste lezioni: {{dates}}.</p><p>Il piano deve essere rivalidato. La modifica non consuma il limite delle tue richieste.</p>"
)

// monteOreTemplate è getTemplate della 1.x per i kind del Monte Ore.
func monteOreTemplate(ctx context.Context, q *tenantdb.Queries, kind string) (Template, error) {
	def, ok := MonteOreDefaults[kind]
	if !ok {
		return Template{}, fmt.Errorf("%w: %q", ErrUnknownKind, kind)
	}
	row, err := q.MailTemplateByKind(ctx, kind)
	if errors.Is(err, pgx.ErrNoRows) {
		return def, nil
	}
	if err != nil {
		return Template{}, fmt.Errorf("mail: lettura del modello %s: %w", kind, err)
	}
	if row.IsEnabled != nil && *row.IsEnabled {
		return Template{Subject: row.Subject, BodyHTML: row.BodyHtml}, nil
	}
	return def, nil
}

// templateContext è buildTemplateContext della 1.x (variante
// "notification"): institute.{name,copyright}, now.* nel fuso dell'istituto
// e baseUrl.
func (m *Mailer) templateContext(ctx context.Context, q *tenantdb.Queries, now time.Time) (Context, error) {
	name, copyright := "Cadenza", DefaultCopyright
	loc := m.Location
	if loc == nil {
		loc, _ = time.LoadLocation(DefaultTimeZone)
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
		return nil, fmt.Errorf("mail: lettura dell'istituto: %w", err)
	}
	n := now.In(loc)
	return Context{
		"institute": Context{"name": name, "copyright": copyright},
		"now": Context{
			"dateTime": formatNotificationDateTime(n),
			"date":     formatDateShort(n),
			"time":     formatHHmm(n),
		},
		"baseUrl": strings.TrimSuffix(tenanturl.Base(ctx, m.BaseURL), "/"),
	}, nil
}

// replyTo è il replyTo di loadConfig: solo con l'SMTP del database attivo.
func replyTo(ctx context.Context, q *tenantdb.Queries) (*string, error) {
	s, err := q.MailSettingsRow(ctx)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("mail: lettura di mail_settings: %w", err)
	}
	if isTrue(s.IsEnabled) && deref(s.Host) != "" && deref(s.ReplyTo) != "" {
		return s.ReplyTo, nil
	}
	return nil, nil
}

// AmendmentDecision implementa monteore.Notifier: la mail della decisione su
// una variazione (enqueueDecision della 1.x), priorità 4, chiave
// "monte-ore:<id>:decision". {{url}} è FRONTEND_URL senza normalizzazione,
// come la 1.x.
func (m *Mailer) AmendmentDecision(ctx context.Context, db tenantdb.DBTX, d monteore.DecisionMail) error {
	q := tenantdb.New(db)
	tpl, err := monteOreTemplate(ctx, q, d.Kind)
	if err != nil {
		return err
	}
	now := m.now()
	vars, err := m.templateContext(ctx, q, now)
	if err != nil {
		return err
	}
	vars["firstName"] = d.FirstName
	vars["academicYear"] = d.AcademicYear
	vars["outcome"] = d.Outcome
	vars["reason"] = d.Reason
	vars["before"] = d.Before
	vars["after"] = d.After
	vars["hours"] = d.Hours
	vars["remaining"] = d.Remaining
	vars["url"] = fmt.Sprintf("%s/monte-ore?request=%d", tenanturl.Base(ctx, m.BaseURL), d.AmendmentID)
	subject, html := RenderText(tpl.Subject, vars), RenderHTML(tpl.BodyHTML, vars)
	if d.To == "" || subject == "" || html == "" {
		return nil // enqueueMail: { ok: false }, nessuna riga
	}
	rt, err := replyTo(ctx, q)
	if err != nil {
		return err
	}
	return m.enqueueMonteOre(ctx, q, d.Kind, d.To, subject, html, rt, d.Priority, d.IdempotencyKey, now)
}

// CalendarUpdate implementa monteore.CalendarNotifier: la mail fissa al
// docente le cui lezioni sono sospese dal calendario (MailOutbox.create,
// senza replyTo).
func (m *Mailer) CalendarUpdate(ctx context.Context, db tenantdb.DBTX, c monteore.CalendarMail) error {
	html := RenderHTML(calendarBody, Context{"name": c.FirstName, "dates": c.Dates})
	return m.enqueueMonteOre(ctx, tenantdb.New(db), monteore.MailMonteOreCalendar, c.To,
		fmt.Sprintf(calendarSubject, c.AcademicYear), html, nil, c.Priority, c.IdempotencyKey, m.now())
}

func (m *Mailer) enqueueMonteOre(ctx context.Context, q *tenantdb.Queries, kind, to, subject, html string, replyTo *string, priority int, key string, now time.Time) error {
	var k *string
	if key != "" {
		k = &key
	}
	if err := q.MailMoEnqueue(ctx, tenantdb.MailMoEnqueueParams{
		Kind: kind, Recipient: to, Subject: subject, BodyHtml: html, ReplyTo: replyTo,
		Priority: int16(priority), IdempotencyKey: k, Now: now.UTC().Truncate(time.Millisecond),
	}); err != nil {
		return fmt.Errorf("mail: accodamento di %s: %w", kind, err)
	}
	return nil
}
