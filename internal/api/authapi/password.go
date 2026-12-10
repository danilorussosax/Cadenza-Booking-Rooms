package authapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/jsonx"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/mail"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// Cambio e reset della password (routes/auth.js, authSecurity.resetPassword,
// services/auth/sendPasswordReset.js della 1.x).

const (
	msgWrongPassword    = "Password attuale errata"
	msgPasswordUpdated  = "Password aggiornata"
	msgResetInvalid     = "Token non valido, già utilizzato o scaduto"
	msgResetUserMissing = "Utente non disponibile"

	// passwordResetTTL è la validità del link di reset (PASSWORD_RESET_TTL_MIN).
	passwordResetTTL = time.Hour
	// passwordResetMaxPerHour: token per utente nell'ultima ora oltre i quali
	// la richiesta è scartata in silenzio (PASSWORD_RESET_MAX_PER_HOUR).
	passwordResetMaxPerHour = 3
	// Colonne di mail_outbox: oltre, PostgreSQL rifiuta la riga.
	maxSubjectLen = 500
	maxToLen      = 320
)

func hashBcrypt(plain string, cost int) (string, error) { return auth.HashPassword(plain, cost) }

func sha256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// changePassword è POST /api/auth/change-password { currentPassword,
// newPassword }: chi ha già una password deve indicare quella attuale (401
// WRONG_PASSWORD); la nuova revoca tutte le sessioni (tokenVersion + 1) e la
// sfida 2FA, e la risposta porta il nuovo token di questa sessione.
func (h *handler) changePassword(w http.ResponseWriter, r *http.Request) error {
	id, err := identity(r)
	if err != nil {
		return err
	}
	body, err := readBody(w, r)
	if err != nil {
		return err
	}
	newPassword, ok := fieldString(body["newPassword"])
	if !ok || validatorLength(newPassword) < passwordMinLen || !passwordPattern(newPassword) {
		return apierror.New(apierror.CodePasswordPolicy, msgPasswordPolicy)
	}
	// currentPassword || '': un valore che non è una stringa non corrisponde
	// mai (la 1.x va in errore dentro bcrypt e risponde 500).
	current := ""
	if jsTruthy(body["currentPassword"]) {
		current, _ = stringOf(body["currentPassword"])
	}
	hash, err := h.hashPassword(newPassword)
	if err != nil {
		return err
	}
	ctx := r.Context()
	var token string
	err = serializable(ctx, true, func(q *tenantdb.Queries) error {
		u, err := lockUser(ctx, q, id.User.ID, id.User.TokenVersion)
		if err != nil {
			return err
		}
		if u.PasswordHash != nil && *u.PasswordHash != "" && !auth.VerifyPassword(*u.PasswordHash, current) {
			return apierror.New(apierror.CodeWrongPassword, msgWrongPassword, apierror.WithStatus(http.StatusUnauthorized))
		}
		fresh, err := q.AuthFlowChangePassword(ctx, tenantdb.AuthFlowChangePasswordParams{
			PasswordHash: hash, Now: h.clock(), ID: u.ID,
		})
		if err != nil {
			return err
		}
		token, err = h.auth.Sign(authUser(fresh))
		return err
	})
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, struct {
		Message string `json:"message"`
		Token   string `json:"token"`
	}{msgPasswordUpdated, token})
}

type okResponse struct {
	OK bool `json:"ok"`
}

// forgotPassword è POST /api/auth/forgot-password { email }: genera un
// token di reset (valido un'ora) e accoda la mail con il link. Risponde
// SEMPRE 200 { ok: true }, anche con email non valida, utente inesistente,
// troppe richieste o errori, per non rivelare quali email esistono.
func (h *handler) forgotPassword(w http.ResponseWriter, r *http.Request) error {
	body, err := readBody(w, r)
	if err != nil {
		return err
	}
	if err := h.forgot(r, body["email"]); err != nil {
		slog.Default().ErrorContext(r.Context(), "forgot-password", "scope", "auth.password_reset", "err", err)
	}
	return writeJSON(w, http.StatusOK, okResponse{true})
}

func (h *handler) forgot(r *http.Request, raw []byte) error {
	s, ok := fieldString(raw)
	if !ok || !isEmail(s) {
		return nil
	}
	email, ok := normalizeEmail(s)
	if !ok {
		return nil
	}
	ctx := r.Context()
	q, err := queries(ctx)
	if err != nil {
		return err
	}
	user, err := q.AuthUserByEmail(ctx, email)
	if errors.Is(err, pgx.ErrNoRows) {
		// Ritardo artificiale: pareggia i tempi del ramo "esiste".
		h.sleep(ctx, 50*time.Millisecond+rand.N(100*time.Millisecond))
		return nil
	}
	if err != nil {
		return err
	}
	now := h.clock()
	n, err := q.AuthFlowRecentResetTokens(ctx, tenantdb.AuthFlowRecentResetTokensParams{
		UserID: user.ID, Since: now.Add(-time.Hour),
	})
	if err != nil {
		return err
	}
	if n >= passwordResetMaxPerHour {
		slog.Default().WarnContext(ctx, "rate-limit per utente superato: richiesta di reset scartata",
			"userId", user.ID, "scope", "auth.password_reset")
		return nil
	}
	b, err := h.random.Bytes(32)
	if err != nil {
		return err
	}
	token := hex.EncodeToString(b)
	expires := now.Add(passwordResetTTL)
	var ip, ua *string
	if s := h.clientIP(r); s != "" {
		ip = &s
	}
	if v, ok := r.Header["User-Agent"]; ok && len(v) > 0 {
		s := sliceUTF16(v[0], 512)
		ua = &s
	}
	if err := q.AuthFlowInsertResetToken(ctx, tenantdb.AuthFlowInsertResetTokenParams{
		UserID: user.ID, TokenHash: sha256Hex(token), ExpiresAt: expires,
		RequestIp: ip, RequestUserAgent: ua, Now: now,
	}); err != nil {
		return err
	}
	// Invio best-effort: l'errore finisce nel log, non nella risposta.
	if err := h.sendResetMail(r, q, user, token, expires, now); err != nil {
		slog.Default().ErrorContext(ctx, "invio della mail di reset fallito",
			"userId", user.ID, "scope", "auth.password_reset", "err", err)
		return nil
	}
	slog.Default().InfoContext(ctx, "token di reset generato e mail accodata",
		"userId", user.ID, "scope", "auth.password_reset")
	return nil
}

// validateResetToken è GET /api/auth/reset-password/{token}/validate: dice
// alla pagina del frontend se il link è ancora valido, senza dati personali.
// Come la 1.x non guarda lo scopo del token (vale anche il primo accesso).
func (h *handler) validateResetToken(w http.ResponseWriter, r *http.Request) error {
	type invalid struct {
		Valid  bool   `json:"valid"`
		Reason string `json:"reason"`
	}
	token := r.PathValue("token")
	if !resetTokenRE.MatchString(token) {
		return writeJSON(w, http.StatusBadRequest, invalid{false, "format"})
	}
	q, err := queries(r.Context())
	if err != nil {
		return err
	}
	row, err := q.AuthFlowResetTokenByHash(r.Context(), sha256Hex(token))
	if errors.Is(err, pgx.ErrNoRows) {
		return writeJSON(w, http.StatusNotFound, invalid{false, "not_found"})
	}
	if err != nil {
		return err
	}
	if row.UsedAt != nil {
		return writeJSON(w, http.StatusBadRequest, invalid{false, "used"})
	}
	if row.ExpiresAt.Before(h.clock()) {
		return writeJSON(w, http.StatusBadRequest, invalid{false, "expired"})
	}
	return writeJSON(w, http.StatusOK, struct {
		Valid     bool       `json:"valid"`
		ExpiresAt jsonx.Time `json:"expiresAt"`
	}{true, jsonx.NewTime(row.ExpiresAt)})
}

// resetPassword è POST /api/auth/reset-password { token, newPassword }:
// token esistente, non usato e non scaduto, utente attivo; poi nuova
// password, revoca di sessioni e sfida 2FA, sblocco dell'account e token
// segnato come usato, tutto in una transazione.
func (h *handler) resetPassword(w http.ResponseWriter, r *http.Request) error {
	body, err := readBody(w, r)
	if err != nil {
		return err
	}
	// errors.array()[0].msg: il primo errore nell'ordine dei validatori.
	token, tokOK := fieldString(body["token"])
	pwd, pwdOK := fieldString(body["newPassword"])
	switch {
	case !tokOK || !resetTokenRE.MatchString(token):
		return apierror.HTTP(http.StatusBadRequest, msgResetTokenFormat)
	case !pwdOK || validatorLength(pwd) < passwordMinLen:
		return apierror.HTTP(http.StatusBadRequest, msgResetPwdLength)
	case !passwordPattern(pwd):
		return apierror.HTTP(http.StatusBadRequest, msgResetPwdPattern)
	}
	hash, err := h.hashPassword(pwd)
	if err != nil {
		return err
	}
	ctx := r.Context()
	err = serializable(ctx, true, func(q *tenantdb.Queries) error {
		now := h.clock()
		row, err := q.AuthFlowResetTokenForUpdate(ctx, sha256Hex(token))
		if errors.Is(err, pgx.ErrNoRows) {
			return apierror.New(apierror.CodeResetTokenInvalid, msgResetInvalid)
		}
		if err != nil {
			return err
		}
		if row.UsedAt != nil || row.ExpiresAt.Before(now) {
			return apierror.New(apierror.CodeResetTokenInvalid, msgResetInvalid)
		}
		u, err := q.AuthFlowUserForUpdate(ctx, row.UserId)
		if errors.Is(err, pgx.ErrNoRows) {
			return apierror.New(apierror.CodeResetTokenInvalid, msgResetUserMissing)
		}
		if err != nil {
			return err
		}
		if u.IsActive == nil || !*u.IsActive {
			return apierror.New(apierror.CodeResetTokenInvalid, msgResetUserMissing)
		}
		if err := q.AuthFlowResetPassword(ctx, tenantdb.AuthFlowResetPasswordParams{
			PasswordHash: hash, Now: now, ID: u.ID,
		}); err != nil {
			return err
		}
		return q.AuthFlowMarkResetTokenUsed(ctx, tenantdb.AuthFlowMarkResetTokenUsedParams{Now: &now, ID: row.ID})
	})
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, okResponse{true})
}

// --- mail password_reset -----------------------------------------------------

// sendResetMail è sendPasswordResetEmail della 1.x: modello password_reset
// (personalizzato se abilitato), contesto "security" (copyright "© anno
// nome", date DD/MM/YYYY HH:mm nell'ora dell'istituto), consegna come mail
// di sicurezza: una riga di mail_outbox con priorità 0.
func (h *handler) sendResetMail(r *http.Request, q *tenantdb.Queries, user tenantdb.User, token string, expires, now time.Time) error {
	ctx := r.Context()
	base := h.frontendURL(r)
	subject, html, err := h.renderSecurityMail(ctx, q, "password_reset", resetDefault, user, base, base+"/reset-password/"+token, expires, now)
	if err != nil {
		return err
	}
	if subject == "" || html == "" || utf8.RuneCountInString(subject) > maxSubjectLen ||
		utf8.RuneCountInString(user.Email) > maxToLen {
		return errors.New("authapi: mail di reset non accodabile")
	}
	return h.codes.SendSecurityEmail(ctx, SecurityEmail{To: user.Email, Subject: subject, HTML: html})
}

// frontendURL è l'origine pubblica dell'istituto senza "/" finale: il
// FRONTEND_URL della 1.x per i link delle mail (reset.url) e il baseUrl.
func (h *handler) frontendURL(r *http.Request) string {
	return strings.TrimSuffix(h.origin(r), "/")
}

// renderSecurityMail compone una mail di sicurezza come
// mailContext.renderAndQueue con deliver 'security'.
// base è l'origine dell'istituto (baseUrl), url il link della mail.
func (h *handler) renderSecurityMail(ctx context.Context, q *tenantdb.Queries, kind string, def mail.Template, user tenantdb.User, base, url string, expires, now time.Time) (subject, html string, err error) {
	tpl := def
	row, err := q.MailTemplateByKind(ctx, kind)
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
			"url":           url,
			"expiresAtLong": at(expires, "02/01/2006 15:04"),
		},
	}
	return mail.RenderText(tpl.Subject, vars), mail.RenderHTML(tpl.BodyHTML, vars), nil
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
	if s.IsEnabled != nil && *s.IsEnabled && s.Host != nil && *s.Host != "" && s.ReplyTo != nil && *s.ReplyTo != "" {
		return s.ReplyTo, nil
	}
	return nil, nil
}

// resetDefault è il modello predefinito password_reset, copiato da
// services/mailTemplateDefaults.js della 1.x (wrap senza footerExtra).
var resetDefault = mail.Template{
	Subject: `Reimposta la tua password · {{institute.name}}`,
	BodyHTML: `<!doctype html>
<html lang="it"><head><meta charset="utf-8"><style>` + mailBaseStyles + `</style></head>
<body>
  <div class="card">
    <div style="margin-bottom: 12px"><span class="pill pill-info">SICUREZZA</span></div>
    <h1>Reimposta la tua password</h1>
    <p class="meta">Ciao {{user.firstName}}, abbiamo ricevuto una richiesta di reimpostazione della tua password. Clicca il pulsante qui sotto per scegliere una nuova password. Il link è valido per 1 ora ed è utilizzabile una sola volta.</p>
    <div style="margin-top: 16px">
<div class="row" style="border:0; padding:16px 0">
        <a href="{{reset.url}}" style="display:inline-block; background:#3762aa; color:#fff; text-decoration:none; padding:12px 28px; border-radius:8px; font-weight:600; font-size:14px;">Reimposta password</a>
      </div>
      <div class="row"><div class="label">Scadenza</div><div class="val">{{reset.expiresAtLong}}</div></div>
      <div class="row"><div class="label">Account</div><div class="val">{{user.email}}</div></div>
      <p class="meta" style="margin-top: 16px; font-size: 12px; color: #6b7a90;">
        Se non sei stato tu a richiedere il reset, ignora questa email: la tua password non verrà modificata.
        Per motivi di sicurezza, dopo la reimpostazione tutte le sessioni attive verranno disconnesse.
      </p>
    </div>
    <p class="footer">{{institute.copyright}}</p>
  </div>
</body></html>`,
}

// mailBaseStyles è BASE_STYLES di services/mailTemplateDefaults.js.
const mailBaseStyles = `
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
