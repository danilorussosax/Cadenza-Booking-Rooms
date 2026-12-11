package usersapi

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/jsonx"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/mail"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/tenanturl"
)

// Link di primo accesso: services/auth/sendSetupLink.js della 1.x con
// purpose 'initial_setup'.

const (
	purposeInitialSetup = "initial_setup"
	ttlSetupDefaultDays = 14
	ttlSetupMinDays     = 1
	ttlSetupMaxDays     = 90
	bulkMax             = 1000
	defaultFrontendURL  = "http://localhost:3000"
	// Colonne di mail_outbox: oltre, PostgreSQL rifiuta la riga e la 1.x
	// risponde SEND_FAILED.
	maxSubjectLen = 500
	maxToLen      = 320
)

// errSendFailed è l'esito { ok: false, code: 'SEND_FAILED' } di
// sendSetupLink: la mail non si può accodare.
var errSendFailed = errors.New("usersapi: mail di primo accesso non accodabile")

// ttlDays replica validateTtlDays: assente o null → nessun override; un
// numero fra 1 e 90 → arrotondato con Math.round; altrimenti 400 INVALID_TTL.
func ttlDays(raw []byte) (*int, error) {
	if k := kindOf(raw); k == kindAbsent || k == kindNull {
		return nil, nil
	}
	n, ok := jsNumberOf(raw)
	if !ok || math.IsNaN(n) || math.IsInf(n, 0) || n < ttlSetupMinDays || n > ttlSetupMaxDays {
		return nil, errorJSON(http.StatusBadRequest, "ttlDays deve essere tra 1 e 90", apierror.CodeInvalidTTL)
	}
	d := int(jsRound(n))
	return &d, nil
}

// sendSetupLink è POST /api/users/{id}/send-setup-link { ttlDays? }: solo per
// chi non ha ancora una password. { sent: true, expiresAt }.
func (h *handlers) sendSetupLink(w http.ResponseWriter, r *http.Request) error {
	b, err := readBody(w, r)
	if err != nil {
		return err
	}
	// Number.parseInt(req.params.id, 10)
	n, ok := jsParseInt(r.PathValue("id"))
	if !ok {
		return errorJSON(http.StatusBadRequest, "id non valido", apierror.CodeInvalidID)
	}
	ttl, err := ttlDays(b["ttlDays"])
	if err != nil {
		return err
	}
	q, err := queries(r)
	if err != nil {
		return err
	}
	notFound := errorJSON(http.StatusNotFound, msgUserNotFound, apierror.CodeNotFound)
	if n < 1 || n > math.MaxInt32 {
		return notFound
	}
	user, err := q.GetUserByID(r.Context(), int32(n))
	if errors.Is(err, pgx.ErrNoRows) {
		return notFound
	}
	if err != nil {
		return h.internal(r, err, "Errore invio link")
	}
	if user.PasswordHash != nil && *user.PasswordHash != "" {
		return errorJSON(http.StatusBadRequest, "Utente con password già impostata: usa il flusso reset", apierror.CodeUserHasPassword)
	}
	var expires time.Time
	err = inTx(r, func(q *tenantdb.Queries) error {
		var err error
		expires, err = h.issueSetupLink(r, q, user, ttl)
		return err
	})
	if errors.Is(err, errSendFailed) {
		h.log.WarnContext(r.Context(), "usersapi: link di primo accesso non inviato", "userId", user.ID)
		return errorJSON(http.StatusBadGateway, "SMTP non configurato", apierror.CodeSendFailed)
	}
	if err != nil {
		return h.internal(r, err, "Errore invio link")
	}
	return writeJSON(w, http.StatusOK, struct {
		Sent      bool       `json:"sent"`
		ExpiresAt jsonx.Time `json:"expiresAt"`
	}{true, jsonx.NewTime(expires)})
}

// internal è il 500 delle rotte dei link, che la 1.x scrive da sé con un
// messaggio proprio: { error, code: 'INTERNAL' }.
func (h *handlers) internal(r *http.Request, err error, msg string) error {
	h.log.ErrorContext(r.Context(), "usersapi: "+msg, "err", err)
	return apierror.New(apierror.CodeInternal, msg, apierror.WithStatus(http.StatusInternalServerError), apierror.WithCause(err))
}

// skippedReasons è il dettaglio dei saltati dell'invio in blocco, con le
// chiavi nell'ordine della 1.x.
type skippedReasons struct {
	UserHasPassword int `json:"USER_HAS_PASSWORD"`
	InvalidEmail    int `json:"INVALID_EMAIL"`
	SendFailed      int `json:"SEND_FAILED"`
	NotFound        int `json:"NOT_FOUND"`
}

// sendSetupLinksBulk è POST /api/users/send-setup-links-bulk { userIds,
// ttlDays?, onlyMissingPassword? (default true) }: { sent, skipped,
// skippedReasons }. Ogni utente ha la sua transazione, come ogni invio della
// 1.x è indipendente.
func (h *handlers) sendSetupLinksBulk(w http.ResponseWriter, r *http.Request) error {
	b, err := readBody(w, r)
	if err != nil {
		return err
	}
	var raw []json.RawMessage
	if kindOf(b["userIds"]) == kindArray {
		_ = json.Unmarshal(b["userIds"], &raw)
	}
	onlyMissing := string(b["onlyMissingPassword"]) != "false"
	if len(raw) == 0 {
		return errorJSON(http.StatusBadRequest, "userIds vuoto", apierror.CodeEmptyList)
	}
	if len(raw) > bulkMax {
		return errorJSON(http.StatusBadRequest, "userIds supera il massimo (1000)", apierror.CodeTooMany)
	}
	// userIds.map(Number).filter((n) => Number.isInteger(n) && n > 0)
	var ids []float64
	dbIDs := []int32{}
	for _, it := range raw {
		n, ok := jsNumberOf(it)
		if !ok || math.IsNaN(n) || math.IsInf(n, 0) || n != math.Trunc(n) || n <= 0 {
			continue
		}
		ids = append(ids, n)
		if n <= math.MaxInt32 {
			dbIDs = append(dbIDs, int32(n))
		}
	}
	if len(ids) == 0 {
		return errorJSON(http.StatusBadRequest, "userIds non validi", apierror.CodeInvalidList)
	}
	ttl, err := ttlDays(b["ttlDays"])
	if err != nil {
		return err
	}
	q, err := queries(r)
	if err != nil {
		return err
	}
	users, err := q.UsersAdminByIDs(r.Context(), dbIDs)
	if err != nil {
		return h.internal(r, err, "Errore invio bulk")
	}
	var reasons skippedReasons
	sent, skipped := 0, 0
	found := make(map[float64]bool, len(users))
	for _, u := range users {
		found[float64(u.ID)] = true
	}
	for _, id := range ids {
		if !found[id] {
			reasons.NotFound++
			skipped++
		}
	}
	for _, u := range users {
		if onlyMissing && u.PasswordHash != nil && *u.PasswordHash != "" {
			reasons.UserHasPassword++
			skipped++
			continue
		}
		if u.Email == "" {
			reasons.InvalidEmail++
			skipped++
			continue
		}
		err := inTx(r, func(q *tenantdb.Queries) error {
			_, err := h.issueSetupLink(r, q, u, ttl)
			return err
		})
		switch {
		case err == nil:
			sent++
		case errors.Is(err, errSendFailed):
			reasons.SendFailed++
			skipped++
		default:
			return h.internal(r, err, "Errore invio bulk")
		}
	}
	h.log.InfoContext(r.Context(), "usersapi: link di primo accesso in blocco", "sent", sent, "skipped", skipped, "ids", len(ids))
	return writeJSON(w, http.StatusOK, struct {
		Sent           int            `json:"sent"`
		Skipped        int            `json:"skipped"`
		SkippedReasons skippedReasons `json:"skippedReasons"`
	}{sent, skipped, reasons})
}

// issueSetupLink è il cuore di sendSetupLink: invalida i link ancora attivi
// dello stesso scopo, salva l'hash del nuovo token con la scadenza e accoda
// la mail initial_setup in mail_outbox (consegna "security": priorità 0,
// nessun filtro bounce o throttle). Restituisce la scadenza.
func (h *handlers) issueSetupLink(r *http.Request, q *tenantdb.Queries, user tenantdb.User, ttl *int) (time.Time, error) {
	ctx := r.Context()
	now := h.clock()
	if err := q.UsersAdminInvalidateResetTokens(ctx, tenantdb.UsersAdminInvalidateResetTokensParams{
		Now: &now, UserID: user.ID, Purpose: purposeInitialSetup,
	}); err != nil {
		return time.Time{}, err
	}

	var tokenBytes [32]byte
	if _, err := rand.Read(tokenBytes[:]); err != nil {
		return time.Time{}, err
	}
	token := hex.EncodeToString(tokenBytes[:])
	sum := sha256.Sum256([]byte(token))

	days := ttlSetupDefaultDays
	if ttl != nil {
		days = *ttl
	} else {
		d, err := q.UsersAdminSetupLinkTTLDays(ctx)
		switch {
		case err == nil:
			days = int(d)
		case !errors.Is(err, pgx.ErrNoRows):
			return time.Time{}, err
		}
	}
	days = max(ttlSetupMinDays, min(ttlSetupMaxDays, days))
	// dayjs().add(days, 'day'): giorni di calendario nel fuso del processo.
	expires := now.In(h.loc).AddDate(0, 0, days).UTC()

	var ip, ua *string
	if s := h.clientIP(r); s != "" {
		ip = &s
	}
	// req.get('user-agent')?.slice(0, 512) ?? null
	if v, ok := r.Header["User-Agent"]; ok && len(v) > 0 {
		s := sliceUTF16(v[0], 512)
		ua = &s
	}
	if err := q.UsersAdminInsertResetToken(ctx, tenantdb.UsersAdminInsertResetTokenParams{
		UserID: user.ID, TokenHash: hex.EncodeToString(sum[:]), ExpiresAt: expires,
		Purpose: purposeInitialSetup, RequestIp: ip, RequestUserAgent: ua, Now: now,
	}); err != nil {
		return time.Time{}, err
	}

	subject, html, err := h.renderSetupMail(ctx, q, user, token, expires, now)
	if err != nil {
		return time.Time{}, err
	}
	if subject == "" || html == "" || utf8.RuneCountInString(subject) > maxSubjectLen ||
		utf8.RuneCountInString(user.Email) > maxToLen {
		return time.Time{}, errSendFailed
	}
	replyTo, err := securityReplyTo(ctx, q)
	if err != nil {
		return time.Time{}, err
	}
	if _, err := q.AuthEnqueueMail(ctx, tenantdb.AuthEnqueueMailParams{
		Kind: "security", Recipient: user.Email, Subject: subject, BodyHtml: html,
		ReplyTo: replyTo, Priority: 0, Now: now,
	}); err != nil {
		return time.Time{}, err
	}
	return expires, nil
}

// securityReplyTo è cfg?.replyTo di enqueueMail: il replyTo delle
// impostazioni mail vale solo con l'SMTP del database attivo.
func securityReplyTo(ctx context.Context, q *tenantdb.Queries) (*string, error) {
	s, err := q.MailSettingsRow(ctx)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if s.IsEnabled != nil && *s.IsEnabled && deref(s.Host) != "" && deref(s.ReplyTo) != "" {
		return s.ReplyTo, nil
	}
	return nil, nil
}

// renderSetupMail è mailContext.renderAndQueue('initial_setup', …) con la
// variante "security": istituto, ora (DD/MM/YYYY HH:mm), copyright
// "© anno nome", baseUrl, utente e link.
func (h *handlers) renderSetupMail(ctx context.Context, q *tenantdb.Queries, user tenantdb.User, token string, expires, now time.Time) (subject, html string, err error) {
	tpl := mail.Template{Subject: setupSubject, BodyHTML: setupBody}
	row, err := q.MailTemplateByKind(ctx, purposeInitialSetup)
	switch {
	case err == nil:
		if row.IsEnabled != nil && *row.IsEnabled {
			tpl = mail.Template{Subject: row.Subject, BodyHTML: row.BodyHtml}
		}
	case !errors.Is(err, pgx.ErrNoRows):
		return "", "", err
	}

	name := "Cadenza"
	loc := h.loc
	inst, err := q.MailInstitute(ctx)
	switch {
	case err == nil:
		if inst.Name != "" {
			name = inst.Name
		}
		// Il fuso dell'istituto, come quello con cui la 1.x allinea
		// institutionTime all'avvio; vuoto o non valido → Deps.Location.
		if inst.Timezone != nil && *inst.Timezone != "" {
			if l, err := time.LoadLocation(*inst.Timezone); err == nil {
				loc = l
			}
		}
	case !errors.Is(err, pgx.ErrNoRows):
		return "", "", err
	}
	at := func(t time.Time, layout string) string { return t.In(loc).Format(layout) }

	// L'origine dell'istituto della richiesta (tenanturl) vince su
	// FrontendURL, che resta il valore fisso dei test di confronto.
	frontendURL := tenanturl.Base(ctx, h.frontendURL)
	base := strings.TrimSuffix(frontendURL, "/")
	resetBase := frontendURL
	if resetBase == "" {
		resetBase = defaultFrontendURL
	}
	vars := mail.Context{
		"institute": mail.Context{"name": name, "copyright": "© " + at(now, "2006") + " " + name},
		"now": mail.Context{
			"dateTime": at(now, "02/01/2006 15:04"),
			"date":     at(now, "02/01/2006"),
			"time":     at(now, "15:04"),
		},
		"baseUrl": base,
		"user": mail.Context{
			"firstName": user.FirstName,
			"lastName":  user.LastName,
			"email":     user.Email,
		},
		"reset": mail.Context{
			"url":           resetBase + "/reset-password/" + token,
			"expiresAtLong": at(expires, "02/01/2006 15:04"),
		},
	}
	return mail.RenderText(tpl.Subject, vars), mail.RenderHTML(tpl.BodyHTML, vars), nil
}

// Modello predefinito initial_setup, copiato da
// services/mailTemplateDefaults.js della 1.x (wrap senza footerExtra).
const setupSubject = `Benvenuto in Cadenza — Gestione aule e prenotazioni — {{institute.name}}`

const setupBaseStyles = `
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

const setupBody = `<!doctype html>
<html lang="it"><head><meta charset="utf-8"><style>` + setupBaseStyles + `</style></head>
<body>
  <div class="card">
    <div style="margin-bottom: 12px"><span class="pill pill-info">PRIMO ACCESSO</span></div>
    <h1>Benvenuto, {{user.firstName}}</h1>
    <p class="meta">L'amministrazione di {{institute.name}} ha creato il tuo account su Cadenza, la piattaforma per la gestione delle aule e delle prenotazioni del Conservatorio. Per iniziare, scegli la tua password cliccando il pulsante qui sotto.</p>
    <div style="margin-top: 16px">
<div class="row" style="border:0; padding:16px 0">
        <a href="{{reset.url}}" style="display:inline-block; background:#3762aa; color:#fff; text-decoration:none; padding:12px 28px; border-radius:8px; font-weight:600; font-size:14px;">Imposta la mia password</a>
      </div>
      <div class="row"><div class="label">Account</div><div class="val">{{user.email}}</div></div>
      <div class="row"><div class="label">Scadenza link</div><div class="val">{{reset.expiresAtLong}}</div></div>
      <p class="meta" style="margin-top: 16px; font-size: 12px; color: #6b7a90;">
        Il link è valido fino alla data indicata e può essere usato una sola volta. Se è scaduto, contatta la
        Segreteria del Conservatorio per riceverne uno nuovo. Una volta impostata la password potrai accedere
        con la tua email.
      </p>
    </div>
    <p class="footer">{{institute.copyright}}</p>
  </div>
</body></html>`
