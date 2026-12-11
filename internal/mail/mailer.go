// Package mail compone le notifiche email delle prenotazioni e le accoda in
// mail_outbox, riga per riga come services/emailService.js della 1.x
// (sendBookingEmail → mailContext.renderAndQueue → enqueueMail): stesso
// oggetto, stesso HTML, stesse colonne, così il worker di invio (della 1.x o
// della 2.0) le spedisce identiche.
//
// Il rendering (RenderHTML, RenderText) è quello di templateRenderer.js; il
// contesto (BookingContext) quello di buildBookingContext, con le date in
// italiano nel fuso dell'istituto; i modelli personalizzati di mail_templates
// prevalgono sui Defaults quando sono abilitati.
//
// Mailer implementa booking.Mailer. Tutte le scritture avvengono sulla
// connessione o transazione ricevuta: se la transazione del dominio fallisce,
// nessuna mail resta in coda.
package mail

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"
	_ "time/tzdata" // fusi IANA anche senza tzdata di sistema
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/booking"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/tenanturl"
)

// DefaultTimeZone è il fuso usato quando l'istituto non ne indica uno
// (INSTITUTION_TZ predefinito della 1.x).
const DefaultTimeZone = "Europe/Rome"

// Priorità di enqueueMail: 5 = transazionale (le notifiche di prenotazione).
const priorityTransactional = 5

// Lunghezze massime delle colonne di mail_outbox.
const (
	maxSubjectLen = 500
	maxToLen      = 320
)

// kindPrefs è KIND_PREF_FIELD della 1.x per i kind di prenotazione: la
// preferenza dell'utente che, se false, blocca la mail.
var kindPrefs = map[string]pref{
	string(booking.MailConfirmation):      prefConfirmation,
	string(booking.MailCancellation):      prefCancellation,
	string(booking.MailGhostCancellation): prefCancellation,
	string(booking.MailBookingApproved):   prefConfirmation,
	string(booking.MailBookingRejected):   prefCancellation,
}

type pref int

const (
	prefConfirmation pref = iota
	prefCancellation
)

// Mailer accoda le notifiche di prenotazione in mail_outbox. Lo zero value è
// utilizzabile.
type Mailer struct {
	// BaseURL è FRONTEND_URL (o APP_URL) della 1.x: {{baseUrl}} nei modelli.
	// L'origine dell'istituto nel contesto (tenanturl.WithBase, messa dal
	// core e dal worker) ha la precedenza; il campo resta per i test e come
	// ripiego. Nel core multi-istituto va lasciato vuoto.
	BaseURL string
	// Location è il fuso usato se Institute.timezone è vuoto; nil → Europe/Rome.
	Location *time.Location
	// Now è l'orologio (now.* dei modelli, nextAttemptAt, finestra del
	// throttle); nil → time.Now.
	Now func() time.Time
	// Logger riceve gli avvisi delle mail scartate; nil → slog.Default().
	Logger *slog.Logger
}

var _ booking.Mailer = (*Mailer)(nil)

// ErrUnknownKind è restituito per un kind senza modello predefinito.
var ErrUnknownKind = errors.New("mail: kind di notifica sconosciuto")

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

// BookingEmail implementa booking.Mailer come sendBookingEmail della 1.x con
// la prenotazione caricata da loadFull: nessuna mail (e nessun errore) se la
// prenotazione o il proprietario non esistono, se l'utente ha disattivato le
// email o quel tipo di notifica, se ghost_cancellation riguarda un'aula
// senza check-in. Chiave di idempotenza "booking:<id>:<kind>": un secondo
// accodamento dello stesso kind non scrive nulla. Il promemoria ("reminder")
// non è qui: reminderScheduler della 1.x carica l'utente intero (matricola,
// notifyOnReminder) e va portato con il suo job.
func (m *Mailer) BookingEmail(ctx context.Context, db tenantdb.DBTX, bookingID int64, kind booking.MailKind) error {
	k := string(kind)
	pf, ok := kindPrefs[k]
	if !ok {
		return fmt.Errorf("%w: %q", ErrUnknownKind, k)
	}
	q := tenantdb.New(db)
	b, found, err := loadBooking(ctx, q, bookingID)
	if err != nil || !found {
		return err
	}
	if b.UserID == nil || b.UserEmail == nil || *b.UserEmail == "" || isFalse(b.UserEmailNotifications) {
		return nil
	}
	switch pf {
	case prefConfirmation:
		if isFalse(b.UserNotifyOnConfirmation) {
			return nil
		}
	case prefCancellation:
		if isFalse(b.UserNotifyOnCancellation) {
			return nil
		}
	}
	// Hard guard della 1.x: la mail parla di check-in mancato, non parte per
	// le aule senza check-in. Aula cancellata (null): nessun controllo.
	if kind == booking.MailGhostCancellation && b.RoomID != nil && !checkInRequired(b) {
		return nil
	}
	user := Recipient{FirstName: deref(b.UserFirstName), LastName: deref(b.UserLastName), Email: *b.UserEmail}
	return m.send(ctx, q, k, user, user, b, nil, "")
}

// AdminsPending implementa booking.Mailer come notifyAdminsOfPendingBooking
// della 1.x: per ogni prenotazione (per una serie solo la prima dell'elenco,
// come created[0] di bookSeries) una mail booking_pending_admin a ciascun
// admin attivo con email e notifiche email attive.
//
// Come nella 1.x il contesto "user" è l'admin destinatario (il richiedente è
// in extra.requesterName/extra.requesterEmail) e la chiave di idempotenza
// "booking:<id>:booking_pending_admin" è la stessa per tutti gli admin: la
// riga la ottiene il primo admin (qui per id) non escluso dai filtri bounce e
// throttle, gli altri sono deduplicati. Vedi il report di migrazione.
func (m *Mailer) AdminsPending(ctx context.Context, db tenantdb.DBTX, bookingIDs []int64) error {
	q := tenantdb.New(db)
	var admins []tenantdb.MailActiveAdminsRow
	adminsLoaded := false
	series := map[int32]bool{}
	for _, id := range bookingIDs {
		b, found, err := loadBooking(ctx, q, id)
		if err != nil {
			return err
		}
		if !found {
			continue
		}
		if b.RecurrenceId != nil {
			if series[*b.RecurrenceId] {
				continue
			}
			series[*b.RecurrenceId] = true
		}
		if !adminsLoaded {
			if admins, err = q.MailActiveAdmins(ctx); err != nil {
				return fmt.Errorf("mail: lettura degli admin: %w", err)
			}
			adminsLoaded = true
		}
		extra := map[string]string{
			"requesterName":  jsTrim(deref(b.UserFirstName) + " " + deref(b.UserLastName)),
			"requesterEmail": deref(b.UserEmail),
		}
		if b.UserID == nil {
			extra["requesterName"], extra["requesterEmail"] = "", ""
		}
		for _, a := range admins {
			if a.Email == "" || isFalse(a.EmailNotifications) {
				continue
			}
			admin := Recipient{FirstName: a.FirstName, LastName: a.LastName, Email: a.Email}
			// Come la 1.x dopo 077eb8d: la mail va all'admin ma parla del
			// richiedente ({{user.*}} nel modello; se l'utente non c'è più ricade
			// sull'admin, come aboutUser || user), e la chiave include il
			// destinatario, così ogni admin riceve la sua riga.
			about := admin
			if b.UserID != nil {
				about = Recipient{FirstName: deref(b.UserFirstName), LastName: deref(b.UserLastName), Email: deref(b.UserEmail)}
			}
			if err := m.send(ctx, q, KindPendingAdmin, admin, about, b, extra, fmt.Sprintf(":to:%d", a.ID)); err != nil {
				return err
			}
		}
	}
	return nil
}

// loadBooking carica la prenotazione come loadFull; found=false se non c'è
// (o è cancellata).
func loadBooking(ctx context.Context, q *tenantdb.Queries, id int64) (tenantdb.MailBookingForEmailRow, bool, error) {
	if id <= 0 || id > 1<<31-1 {
		return tenantdb.MailBookingForEmailRow{}, false, nil
	}
	b, err := q.MailBookingForEmail(ctx, int32(id))
	if errors.Is(err, pgx.ErrNoRows) {
		return b, false, nil
	}
	if err != nil {
		return b, false, fmt.Errorf("mail: lettura della prenotazione %d: %w", id, err)
	}
	return b, true, nil
}

// checkInRequired è isCheckInRequired di lib/checkInPolicy.js: l'aula decide
// se esplicita, altrimenti eredita checkInDefault dell'edificio.
func checkInRequired(b tenantdb.MailBookingForEmailRow) bool {
	if b.RoomRequireCheckIn != nil {
		return *b.RoomRequireCheckIn
	}
	return b.BuildingID != nil && b.BuildingCheckInDefault != nil && *b.BuildingCheckInDefault
}

// send è buildBookingContext + renderAndQueue + enqueueMail della 1.x.
// to è il destinatario (indirizzo), about la persona di cui parla la mail
// ({{user.*}}, aboutUser della 1.x); keySuffix distingue i destinatari quando
// la stessa prenotazione avvisa più persone.
func (m *Mailer) send(ctx context.Context, q *tenantdb.Queries, kind string, to, about Recipient, b tenantdb.MailBookingForEmailRow, extra map[string]string, keySuffix string) error {
	now := m.now()

	var inst *InstituteData
	instRow, err := q.MailInstitute(ctx)
	switch {
	case err == nil:
		inst = &InstituteData{Name: instRow.Name, Copyright: instRow.Copyright}
	case !errors.Is(err, pgx.ErrNoRows):
		return fmt.Errorf("mail: lettura dell'istituto: %w", err)
	}
	loc := m.Location
	if loc == nil {
		loc, _ = time.LoadLocation(DefaultTimeZone)
	}
	if inst != nil && instRow.Timezone != nil && *instRow.Timezone != "" {
		l, err := time.LoadLocation(*instRow.Timezone)
		if err != nil {
			// La 1.x fallisce in dayjs.tz e non accoda nulla.
			m.logger().WarnContext(ctx, "mail: fuso dell'istituto non valido, notifica scartata",
				"kind", kind, "timezone", *instRow.Timezone)
			return nil
		}
		loc = l
	}

	data := BookingData{
		Start: b.StartTime, End: b.EndTime,
		Purpose: b.Purpose, CancelReason: b.CancelReason,
	}
	if b.Type != nil {
		t := string(*b.Type)
		data.Type = &t
	}
	if b.RoomID != nil {
		data.Room = &RoomData{
			Name: deref(b.RoomName), Floor: deref(b.RoomFloor), Capacity: b.RoomCapacity,
		}
		if b.BuildingID != nil {
			data.Room.BuildingName = b.BuildingName
		}
	}
	vars := BookingContext(about, data, inst, loc, now, tenanturl.Base(ctx, m.BaseURL), extra)

	tpl, err := templateFor(ctx, q, kind)
	if err != nil {
		return err
	}
	return m.enqueue(ctx, q, outboxMail{
		kind:           kind,
		to:             to.Email,
		subject:        RenderText(tpl.Subject, vars),
		html:           RenderHTML(tpl.BodyHTML, vars),
		idempotencyKey: fmt.Sprintf("booking:%d:%s%s", b.ID, kind, keySuffix),
	}, now)
}

// templateFor è getTemplate della 1.x: il modello di mail_templates se
// abilitato, altrimenti il predefinito.
func templateFor(ctx context.Context, q *tenantdb.Queries, kind string) (Template, error) {
	def, ok := Defaults[kind]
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

type outboxMail struct {
	kind, to, subject, html, idempotencyKey string
}

// enqueue è enqueueMail della 1.x come la chiama sendBookingEmail (priorità
// 5, senza transazione propria): niente riga se mancano oggetto o corpo, se
// il destinatario ha un hard-bounce o se supera la soglia oraria di
// mail_settings; una chiave di idempotenza già presente non scrive nulla.
// Dove la 1.x registrava l'errore di INSERT e proseguiva (oggetto troppo
// lungo), qui la mail è scartata prima, per non interrompere la transazione.
func (m *Mailer) enqueue(ctx context.Context, q *tenantdb.Queries, mail outboxMail, now time.Time) error {
	if mail.to == "" || mail.subject == "" || mail.html == "" {
		return nil
	}
	if tooLong(mail.subject, maxSubjectLen) || tooLong(mail.to, maxToLen) {
		m.logger().WarnContext(ctx, "mail: oggetto o destinatario troppo lunghi, notifica scartata", "kind", mail.kind)
		return nil
	}

	settings, err := q.MailSettingsRow(ctx)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("mail: lettura di mail_settings: %w", err)
	}
	// replyTo vale solo con l'SMTP del database attivo (loadConfig della 1.x).
	var replyTo *string
	if isTrue(settings.IsEnabled) && deref(settings.Host) != "" && deref(settings.ReplyTo) != "" {
		replyTo = settings.ReplyTo
	}

	bounced, err := q.MailRecipientBounced(ctx, mail.to)
	if err != nil {
		return fmt.Errorf("mail: controllo bounce: %w", err)
	}
	if bounced {
		return nil
	}
	if limit := max(0, settings.ThrottlePerRecipientPerHour); limit > 0 {
		since := now.Add(-time.Hour)
		n, err := q.MailRecipientRecentCount(ctx, tenantdb.MailRecipientRecentCountParams{Recipient: mail.to, Since: &since})
		if err != nil {
			return fmt.Errorf("mail: controllo throttle: %w", err)
		}
		if n >= limit {
			m.logger().InfoContext(ctx, "mail: accodamento limitato (soglia per destinatario)",
				"kind", mail.kind, "count", n, "throttle", limit)
			return nil
		}
	}

	key := mail.idempotencyKey
	_, err = q.MailEnqueue(ctx, tenantdb.MailEnqueueParams{
		Kind:           mail.kind,
		Recipient:      mail.to,
		Subject:        mail.subject,
		BodyHtml:       mail.html,
		ReplyTo:        replyTo,
		Priority:       priorityTransactional,
		IdempotencyKey: &key,
		Now:            now.UTC().Truncate(time.Millisecond),
	})
	if err != nil {
		return fmt.Errorf("mail: accodamento di %s: %w", mail.kind, err)
	}
	return nil
}

// tooLong dice se Postgres rifiuterebbe s in un varchar(n): oltre n
// caratteri, a meno che l'eccedenza sia di soli spazi (troncati).
func tooLong(s string, n int) bool {
	if utf8.RuneCountInString(s) <= n {
		return false
	}
	runes := []rune(s)
	return strings.TrimRight(string(runes[n:]), " ") != ""
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func isFalse(p *bool) bool { return p != nil && !*p }
func isTrue(p *bool) bool  { return p != nil && *p }
