package authapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/reqctx"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// codeBcryptCost è CODE_BCRYPT_COST di services/twoFa.js: il codice è corto
// e scade in pochi minuti, basta un costo basso.
const codeBcryptCost = 8

// SecurityEmail è una mail di sicurezza (codice 2FA) già composta, come gli
// argomenti di emailService.sendSecurityEmail della 1.x.
type SecurityEmail struct {
	To      string
	Subject string
	HTML    string
}

// CodeSender recapita la mail con il codice 2FA. Un errore significa che il
// codice non partirà: il login risponde 503 TWO_FA_SEND_FAILED e non emette
// il tempToken.
//
// L'implementazione predefinita è OutboxSender, che accoda la mail in
// mail_outbox per il worker; con OutboxSender.Immediate prova anche l'invio
// SMTP sincrono della 1.x, con ripiego sulla coda.
type CodeSender interface {
	SendSecurityEmail(ctx context.Context, msg SecurityEmail) error
}

// CodeSenderFunc adatta una funzione a CodeSender.
type CodeSenderFunc func(ctx context.Context, msg SecurityEmail) error

// SendSecurityEmail implementa CodeSender.
func (f CodeSenderFunc) SendSecurityEmail(ctx context.Context, msg SecurityEmail) error {
	return f(ctx, msg)
}

// OutboxSender accoda la mail nella tabella mail_outbox del database
// dell'istituto della richiesta, con la stessa riga che scrive enqueueMail
// della 1.x per le mail di sicurezza: kind "security", priorità 0 (nessun
// filtro bounce o throttle), stato "pending", 5 tentativi, invio immediato,
// replyTo delle impostazioni mail (cfg?.replyTo di enqueueMail).
// La 1.x passa dalla coda solo se l'SMTP non è configurato o l'invio
// sincrono fallisce: lo stesso fa Immediate, se impostato.
type OutboxSender struct {
	// ReplyTo è il "replyTo" della riga; vuoto → quello delle impostazioni
	// mail dell'istituto (SMTP del database attivo), altrimenti NULL.
	ReplyTo string
	// Now è l'orologio per nextAttemptAt/createdAt; nil → time.Now.
	Now func() time.Time
	// Immediate, se impostato, prova a spedire subito la riga appena
	// accodata (sendSecurityEmail della 1.x: l'utente aspetta il codice).
	// Se non riesce la riga resta in coda per il worker e l'invio vale
	// comunque riuscito, come { ok: true, queued: true } della 1.x: il 503
	// resta per la sola mail che non si riesce nemmeno ad accodare.
	Immediate ImmediateDelivery
}

// ImmediateDelivery spedisce subito una riga di mail_outbox appena accodata
// (outbox.Immediate). Un errore lascia la riga in coda.
type ImmediateDelivery interface {
	DeliverNow(ctx context.Context, db tenantdb.DBTX, id pgtype.UUID) error
}

// SendSecurityEmail implementa CodeSender.
func (s OutboxSender) SendSecurityEmail(ctx context.Context, msg SecurityEmail) error {
	if msg.To == "" {
		return errors.New("authapi: mail senza destinatario")
	}
	q, ok := reqctx.Queries(ctx)
	if !ok {
		return errNoTenantDB
	}
	now := time.Now
	if s.Now != nil {
		now = s.Now
	}
	var replyTo *string
	if s.ReplyTo != "" {
		replyTo = &s.ReplyTo
	} else {
		r, err := securityReplyTo(ctx, q)
		if err != nil {
			return fmt.Errorf("authapi: impostazioni mail: %w", err)
		}
		replyTo = r
	}
	id, err := q.AuthEnqueueMail(ctx, tenantdb.AuthEnqueueMailParams{
		Kind:      "security",
		Recipient: msg.To,
		Subject:   msg.Subject,
		BodyHtml:  msg.HTML,
		ReplyTo:   replyTo,
		Priority:  0,
		Now:       now().UTC().Truncate(time.Millisecond),
	})
	if err != nil {
		return fmt.Errorf("authapi: accodamento della mail: %w", err)
	}
	if s.Immediate != nil {
		if db, ok := reqctx.TenantDB(ctx); ok {
			// L'esito si registra nel log di DeliverNow: la mail è partita
			// oppure è in coda.
			_ = s.Immediate.DeliverNow(ctx, db, id)
		}
	}
	return nil
}

// challengeRecord è twoFaChallenge come lo salva createChallenge della 1.x:
// { hash, expiresAt (ISO), attempts, purpose }, in quest'ordine.
type challengeRecord struct {
	Hash      string `json:"hash"`
	ExpiresAt string `json:"expiresAt"`
	Attempts  int    `json:"attempts"`
	Purpose   string `json:"purpose"`
}

// newChallenge genera codice (generateCode della 1.x: 6 cifre con gli zeri
// iniziali) e record della sfida, che scade dopo ttl.
func newChallenge(rnd Random, now time.Time, ttl time.Duration, purpose string) (code string, record []byte, err error) {
	code, err = rnd.Code()
	if err != nil {
		return "", nil, err
	}
	hash, err := auth.HashPassword(code, codeBcryptCost)
	if err != nil {
		return "", nil, err
	}
	expires := now.Add(ttl).UTC().Truncate(time.Millisecond).Format("2006-01-02T15:04:05.000Z")
	record, err = json.Marshal(challengeRecord{Hash: hash, ExpiresAt: expires, Purpose: purpose})
	if err != nil {
		return "", nil, err
	}
	return code, record, nil
}

// maskEmail replica maskEmail della 1.x: i primi 3 caratteri della parte
// locale (almeno 1, mai tutta se lunga più di 1), asterischi per il resto,
// dominio intero. Come split('@') in JavaScript, il "dominio" è il tratto
// fra il primo e il secondo '@'. Le lunghezze sono in unità UTF-16.
func maskEmail(email string) string {
	if !strings.Contains(email, "@") {
		return ""
	}
	parts := strings.Split(email, "@")
	local := utf16.Encode([]rune(parts[0]))
	domain := parts[1]
	n := min(3, max(1, len(local)-1))
	n = min(n, len(local))
	visible := string(utf16.Decode(local[:n]))
	masked := strings.Repeat("*", max(1, len(local)-n))
	return visible + masked + "@" + domain
}

// escapeHTML replica escapeHtml di services/twoFaFlow.js (&, <, >, ").
func escapeHTML(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;").Replace(s)
}

// buildCodeEmail replica buildCodeEmail di services/twoFaFlow.js, carattere
// per carattere (l'issuer, come nella 1.x, non è sottoposto a escape: viene
// dalla configurazione).
func buildCodeEmail(issuer, firstName, purpose, code string, expires int) (subject, html string) {
	subject = issuer + " · Codice di accesso"
	action := "completare l'accesso"
	if purpose == "enroll" {
		action = "attivare la verifica in due passaggi"
	}
	html = `<!doctype html><html><body style="font-family:-apple-system,BlinkMacSystemFont,Segoe UI,Inter,sans-serif;background:#f7f9fc;margin:0;padding:24px;">
    <div style="max-width:480px;margin:0 auto;background:#fff;border:1px solid #e2e8f0;border-radius:14px;padding:28px;">
      <h1 style="font-size:18px;color:#3762aa;margin:0 0 12px;">Codice di verifica · ` + issuer + `</h1>
      <p style="color:#1a2234;font-size:14px;margin:0 0 16px;">Ciao ` + escapeHTML(firstName) + `,</p>
      <p style="color:#1a2234;font-size:14px;margin:0 0 16px;">Inserisci questo codice per ` + action + `. Il codice scade tra <b>` + fmt.Sprint(expires) + ` minuti</b> e può essere usato una sola volta.</p>
      <div style="margin:20px 0;text-align:center;">
        <span style="display:inline-block;font-family:'SF Mono',Menlo,Consolas,monospace;font-size:34px;letter-spacing:10px;font-weight:700;color:#1a2234;background:#f1f5f9;border:1px solid #e2e8f0;border-radius:10px;padding:14px 22px;">` + code + `</span>
      </div>
      <p style="color:#6b7a90;font-size:12px;margin:0 0 8px;">Se non hai richiesto tu questo codice, ignora questa email — qualcuno potrebbe aver provato ad accedere al tuo account. Considera anche di cambiare la password.</p>
      <p style="color:#9aa5b4;font-size:11px;margin-top:24px;text-transform:uppercase;letter-spacing:0.06em;text-align:center;">` + issuer + ` · email automatica</p>
    </div>
  </body></html>`
	return subject, html
}
