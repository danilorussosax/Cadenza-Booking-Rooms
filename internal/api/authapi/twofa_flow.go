package authapi

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"math"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/jsonx"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// Verifica in due passaggi via codice email: services/twoFa.js,
// services/twoFaFlow.js e services/authSecurity.js della 1.x.
//
// Attivazione: POST /2fa/setup (Bearer) manda il codice; POST /2fa/verify
// (Bearer + code) attiva e restituisce 10 codici di recupero, mostrati una
// sola volta. Login: POST /login manda il codice e dà il tempToken; POST
// /2fa/verify (tempToken + code o recoveryCode) emette la sessione; POST
// /2fa/resend rimanda il codice.

// Messaggi della 1.x.
const (
	msgSetupSendFailed    = "Impossibile inviare il codice via email. Verifica la configurazione SMTP."
	msgResendSendFailed   = "Invio email fallito"
	msgBadTempToken       = "Token temporaneo non valido o scaduto"
	msgTwoFAInconsistent  = "Stato 2FA inconsistente"
	msgTwoFANotEnabled    = "2FA non attivo"
	msgTwoFAAlreadyActive = "2FA già attivo"
	msgTwoFANotSetup      = "Nessun codice in attesa: richiedi un nuovo invio."
	msgTwoFATooMany       = "Troppi tentativi. Richiedi un nuovo codice."
	msgTwoFAExpired       = "Codice scaduto"
	msgTwoFAInvalidCode   = "Codice non valido"
)

// Codici di recupero: 10 da 80 bit, in gruppi di 4 cifre esadecimali
// maiuscole, salvati come hash bcrypt di costo 4 (generateRecoveryCodes e
// hashRecoveryCodes della 1.x).
const (
	recoveryCodeCount = 10
	recoveryCodeBytes = 10
	recoveryBcrypt    = 4
)

// sendResponse è { sentTo, expiresInMinutes } di setup e resend.
type sendResponse struct {
	SentTo           string `json:"sentTo"`
	ExpiresInMinutes int    `json:"expiresInMinutes"`
}

// errSendFailed: issueAndSend non ha potuto salvare la sfida o accodare la
// mail; ogni rotta risponde 503 con il proprio messaggio.
var errSendFailed = errors.New("authapi: invio del codice 2FA fallito")

// issueAndSend replica twoFaFlow.issueAndSend: genera la sfida, la salva
// solo se l'utente è attivo e con la stessa tokenVersion (mutateUser) e
// recapita il codice. Come nella 1.x la sfida resta salvata anche se la mail
// fallisce: un nuovo invio la sovrascrive.
func (h *handler) issueAndSend(ctx context.Context, q *tenantdb.Queries, user tenantdb.User, purpose string) (sendResponse, error) {
	now := h.clock()
	ttl := h.cfg.TwoFATTLMinutes
	code, record, err := newChallenge(h.random, now, time.Duration(ttl)*time.Minute, purpose)
	if err != nil {
		return sendResponse{}, err
	}
	_, err = q.AuthSetTwoFAChallenge(ctx, tenantdb.AuthSetTwoFAChallengeParams{
		Challenge: record, Now: now, ID: user.ID, TokenVersion: user.TokenVersion,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return sendResponse{}, errSendFailed
	}
	if err != nil {
		return sendResponse{}, err
	}
	subject, html := buildCodeEmail(h.cfg.TwoFAIssuer, user.FirstName, purpose, code, ttl)
	if err := h.codes.SendSecurityEmail(ctx, SecurityEmail{To: user.Email, Subject: subject, HTML: html}); err != nil {
		slog.Default().WarnContext(ctx, "invio del codice 2FA fallito", "userId", user.ID, "purpose", purpose, "err", err)
		return sendResponse{}, errSendFailed
	}
	return sendResponse{SentTo: maskEmail(user.Email), ExpiresInMinutes: ttl}, nil
}

// sendFailed è la risposta 503 TWO_FA_SEND_FAILED con il messaggio della rotta.
func sendFailed(msg string) error {
	return apierror.New(apierror.CodeTwoFASendFailed, msg, apierror.WithStatus(http.StatusServiceUnavailable))
}

// currentUser carica la riga completa dell'utente autenticato (il req.user
// della 1.x).
func currentUser(r *http.Request) (tenantdb.User, *tenantdb.Queries, error) {
	id, err := identity(r)
	if err != nil {
		return tenantdb.User{}, nil, err
	}
	q, err := queries(r.Context())
	if err != nil {
		return tenantdb.User{}, nil, err
	}
	u, err := q.GetUserByID(r.Context(), int32(id.User.ID))
	if errors.Is(err, pgx.ErrNoRows) {
		// Cancellato fra il middleware e qui.
		return tenantdb.User{}, nil, apierror.HTTP(http.StatusUnauthorized, "Utente non valido o disabilitato")
	}
	return u, q, err
}

// twoFASetup è POST /api/auth/2fa/setup: manda il codice di attivazione.
// Non controlla che la 2FA sia già attiva (la conferma risponderà 409).
func (h *handler) twoFASetup(w http.ResponseWriter, r *http.Request) error {
	u, q, err := currentUser(r)
	if err != nil {
		return err
	}
	res, err := h.issueAndSend(r.Context(), q, u, "enroll")
	if errors.Is(err, errSendFailed) {
		return sendFailed(msgSetupSendFailed)
	}
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, res)
}

// twoFAResend è POST /api/auth/2fa/resend: con tempToken rimanda il codice
// del login; senza, richiede il Bearer e rimanda quello di attivazione.
func (h *handler) twoFAResend(w http.ResponseWriter, r *http.Request) error {
	body, err := readBody(w, r)
	if err != nil {
		return err
	}
	if !jsTruthy(body["tempToken"]) {
		return h.withAuth(w, r, func(w http.ResponseWriter, r *http.Request) error {
			u, q, err := currentUser(r)
			if err != nil {
				return err
			}
			res, err := h.issueAndSend(r.Context(), q, u, "enroll")
			if errors.Is(err, errSendFailed) {
				return sendFailed(msgResendSendFailed)
			}
			if err != nil {
				return err
			}
			return writeJSON(w, http.StatusOK, res)
		})
	}
	claims, err := h.parseTempToken(body["tempToken"])
	if err != nil {
		return err
	}
	q, err := queries(r.Context())
	if err != nil {
		return err
	}
	// resolveResendUser: utente assente, disattivato, con un'altra
	// tokenVersion o senza 2FA → 400 (verify invece risponde TOKEN_REVOKED).
	inconsistent := apierror.New(apierror.CodeTwoFAInvalidState, msgTwoFAInconsistent)
	if claims.UserID < 1 || claims.UserID > math.MaxInt32 {
		return inconsistent
	}
	u, err := q.GetUserByID(r.Context(), int32(claims.UserID))
	if errors.Is(err, pgx.ErrNoRows) {
		return inconsistent
	}
	if err != nil {
		return err
	}
	if u.IsActive == nil || !*u.IsActive || int64(u.TokenVersion) != claims.TokenVersion || !u.TwoFaEnabled {
		return inconsistent
	}
	res, err := h.issueAndSend(r.Context(), q, u, "login")
	if errors.Is(err, errSendFailed) {
		return sendFailed(msgResendSendFailed)
	}
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, res)
}

// parseTempToken replica twoFaFlow.parseTempToken: qualunque errore (anche
// un valore che non è una stringa, o un token di sessione) → 401
// TWO_FA_BAD_TEMP_TOKEN.
func (h *handler) parseTempToken(raw json.RawMessage) (auth.Claims, error) {
	bad := apierror.New(apierror.CodeTwoFABadTempToken, msgBadTempToken, apierror.WithStatus(http.StatusUnauthorized))
	s, ok := stringOf(raw)
	if !ok {
		return auth.Claims{}, bad
	}
	c, err := h.auth.VerifyPre2FA(s)
	if err != nil {
		return auth.Claims{}, bad
	}
	return c, nil
}

// twoFAVerify è POST /api/auth/2fa/verify: con tempToken è il secondo passo
// del login (code o recoveryCode → sessione), senza è la conferma
// dell'attivazione (Bearer + code).
func (h *handler) twoFAVerify(w http.ResponseWriter, r *http.Request) error {
	body, err := readBody(w, r)
	if err != nil {
		return err
	}
	if !jsTruthy(body["tempToken"]) {
		return h.withAuth(w, r, func(w http.ResponseWriter, r *http.Request) error {
			return h.manageFactor(w, r, "enroll", body)
		})
	}
	claims, err := h.parseTempToken(body["tempToken"])
	if err != nil {
		return err
	}
	var out loginResponse
	err = serializable(r.Context(), true, func(q *tenantdb.Queries) error {
		u, err := lockUser(r.Context(), q, claims.UserID, claims.TokenVersion)
		if err != nil {
			return err
		}
		if !u.TwoFaEnabled {
			return apierror.New(apierror.CodeTwoFAInvalidState, msgTwoFAInconsistent)
		}
		u, err = h.verifyFactor(r.Context(), q, u, body["code"], body["recoveryCode"], true)
		if err != nil {
			return err
		}
		// startSession: lastLogin e sessione.
		fresh, err := q.AuthStartSession(r.Context(), tenantdb.AuthStartSessionParams{Now: h.clock(), ID: u.ID})
		if err != nil {
			return err
		}
		token, err := h.auth.Sign(authUser(fresh))
		if err != nil {
			return err
		}
		out = loginResponse{Token: token, User: NewSafeUser(fresh)}
		return nil
	})
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, out)
}

func (h *handler) twoFARecovery(w http.ResponseWriter, r *http.Request) error {
	body, err := readBody(w, r)
	if err != nil {
		return err
	}
	return h.manageFactor(w, r, "recovery", body)
}

func (h *handler) twoFADisable(w http.ResponseWriter, r *http.Request) error {
	body, err := readBody(w, r)
	if err != nil {
		return err
	}
	return h.manageFactor(w, r, "disable", body)
}

// manageFactor replica authSecurity.manageFactor:
//
//   - enroll: conferma l'attivazione con il codice della sfida;
//   - recovery: nuovi codici di recupero, verificando un codice email;
//   - disable: disattiva, con un codice email o un codice di recupero.
func (h *handler) manageFactor(w http.ResponseWriter, r *http.Request, action string, body map[string]json.RawMessage) error {
	id, err := identity(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	var out any
	err = serializable(ctx, true, func(q *tenantdb.Queries) error {
		u, err := lockUser(ctx, q, id.User.ID, id.User.TokenVersion)
		if err != nil {
			return err
		}
		switch {
		case action != "enroll" && !u.TwoFaEnabled:
			return apierror.New(apierror.CodeTwoFANotEnabled, msgTwoFANotEnabled)
		case action == "enroll" && u.TwoFaEnabled:
			return apierror.New(apierror.CodeTwoFAInvalidState, msgTwoFAAlreadyActive, apierror.WithStatus(http.StatusConflict))
		case action == "enroll" && isJSONNull(u.TwoFaChallenge):
			return apierror.New(apierror.CodeTwoFANotSetup, msgTwoFANotSetup)
		}
		// Solo la disattivazione accetta un codice di recupero.
		u, err = h.verifyFactor(ctx, q, u, body["code"], body["recoveryCode"], action == "disable")
		if err != nil {
			return err
		}
		now := h.clock()
		if action == "disable" {
			if _, err := q.AuthFlowSaveTwoFA(ctx, tenantdb.AuthFlowSaveTwoFAParams{
				Enabled: false, ActivatedAt: u.TwoFaActivatedAt, Now: now, ID: u.ID,
			}); err != nil {
				return err
			}
			out = struct {
				Enabled bool `json:"enabled"`
			}{false}
			return nil
		}
		codes, hashes, err := h.newRecoveryCodes()
		if err != nil {
			return err
		}
		activated := u.TwoFaActivatedAt
		if action == "enroll" && activated == nil {
			activated = &now
		}
		if _, err := q.AuthFlowSaveTwoFA(ctx, tenantdb.AuthFlowSaveTwoFAParams{
			RecoveryCodes: hashes,
			Enabled:       u.TwoFaEnabled || action == "enroll",
			ActivatedAt:   activated,
			Now:           now,
			ID:            u.ID,
		}); err != nil {
			return err
		}
		out = struct {
			Enabled       bool     `json:"enabled"`
			RecoveryCodes []string `json:"recoveryCodes"`
		}{true, codes}
		return nil
	})
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, out)
}

// newRecoveryCodes genera i codici di recupero in chiaro e il JSON dei loro
// hash, come lo salva la 1.x.
func (h *handler) newRecoveryCodes() ([]string, []byte, error) {
	codes := make([]string, recoveryCodeCount)
	hashes := make([]string, recoveryCodeCount)
	for i := range codes {
		b, err := h.random.Bytes(recoveryCodeBytes)
		if err != nil {
			return nil, nil, err
		}
		raw := strings.ToUpper(hex.EncodeToString(b))
		var groups []string
		for j := 0; j < len(raw); j += 4 {
			groups = append(groups, raw[j:min(j+4, len(raw))])
		}
		codes[i] = strings.Join(groups, "-")
		hashes[i], err = hashBcrypt(codes[i], recoveryBcrypt)
		if err != nil {
			return nil, nil, err
		}
	}
	data, err := json.Marshal(hashes)
	return codes, data, err
}

// verifyFactor replica verifyFactor della 1.x: prova il codice della sfida
// (se c'è) e, se ammesso e il codice non va, il codice di recupero. Salva
// sempre la sfida aggiornata (tentativi, scarto) e i codici di recupero
// rimasti; i fallimenti tornano come errori di dominio, che la transazione
// conferma comunque (i tentativi falliti devono restare contati).
func (h *handler) verifyFactor(ctx context.Context, q *tenantdb.Queries, u tenantdb.User, code, recovery json.RawMessage, allowRecovery bool) (tenantdb.User, error) {
	reason := "BAD_CODE"
	ok := false
	challenge := u.TwoFaChallenge
	challengeChanged := false
	if jsTruthy(code) {
		res := h.consumeChallenge(u.TwoFaChallenge, jsStringValue(code))
		ok, reason = res.ok, res.reason
		// Sequelize segna il campo come modificato salvo null → null.
		challengeChanged = !(isJSONNull(u.TwoFaChallenge) && res.updated == nil)
		challenge = res.updated
	}
	codes := u.TwoFaRecoveryCodes
	codesChanged := false
	if !ok && allowRecovery && jsTruthy(recovery) {
		if list, isArray := jsonArray(u.TwoFaRecoveryCodes); isArray {
			if i := findRecoveryMatch(jsStringValue(recovery), list); i >= 0 {
				rest := append(append([]json.RawMessage{}, list[:i]...), list[i+1:]...)
				codes = compactArray(rest)
				codesChanged = true
				challenge, challengeChanged = nil, !isJSONNull(u.TwoFaChallenge)
				ok = true
			}
		}
	}
	if challengeChanged || codesChanged {
		saved, err := q.AuthFlowSaveTwoFA(ctx, tenantdb.AuthFlowSaveTwoFAParams{
			Challenge:     challenge,
			RecoveryCodes: codes,
			Enabled:       u.TwoFaEnabled,
			ActivatedAt:   u.TwoFaActivatedAt,
			Now:           h.clock(),
			ID:            u.ID,
		})
		if err != nil {
			return u, err
		}
		u = saved
	}
	if ok {
		return u, nil
	}
	switch reason {
	case "TOO_MANY_ATTEMPTS":
		return u, apierror.New(apierror.CodeTwoFATooManyAttempts, msgTwoFATooMany, apierror.WithStatus(http.StatusTooManyRequests))
	case "EXPIRED":
		return u, apierror.New(apierror.CodeTwoFAExpired, msgTwoFAExpired, apierror.WithStatus(http.StatusUnauthorized))
	}
	return u, apierror.New(apierror.CodeTwoFAInvalidCode, msgTwoFAInvalidCode, apierror.WithStatus(http.StatusUnauthorized))
}

// consumeResult è l'esito di consumeChallenge: updated è il nuovo valore
// della sfida (nil = da scartare).
type consumeResult struct {
	ok      bool
	reason  string
	updated []byte
}

// sixDigitsRE è /^\d{6}$/.
var sixDigitsRE = regexp.MustCompile(`^[0-9]{6}$`)

// consumeChallenge replica twoFa.consumeChallenge della 1.x: sfida assente
// → NO_CHALLENGE; scaduta → EXPIRED (scartata); tentativi esauriti →
// TOO_MANY_ATTEMPTS (scartata); formato non valido → tentativo in più;
// codice errato → tentativo in più, scartata alla soglia; giusto → ok e
// scartata (monouso).
func (h *handler) consumeChallenge(stored []byte, code string) consumeResult {
	obj, isObject := parseObject(stored)
	_, isArray := jsonArray(stored)
	if !isObject && !isArray {
		return consumeResult{reason: "NO_CHALLENGE"}
	}
	now := float64(h.clock().UnixMilli())
	// stored.expiresAt ? new Date(stored.expiresAt).getTime() : 0, e
	// Date.now() > NaN è falso: una data illeggibile non scade mai.
	expires := 0.0
	if raw := obj.get("expiresAt"); jsTruthy(raw) {
		expires = jsDateMillis(raw)
	}
	if now > expires {
		return consumeResult{reason: "EXPIRED"}
	}
	attempts := 0.0
	if f, err := strconv.ParseFloat(string(bytes.TrimSpace(obj.get("attempts"))), 64); err == nil {
		attempts = f
	}
	maxAttempts := float64(h.cfg.TwoFAMaxAttempts)
	if attempts >= maxAttempts {
		return consumeResult{reason: "TOO_MANY_ATTEMPTS"}
	}
	clean := strings.Map(func(r rune) rune {
		if isJSSpace(r) {
			return -1
		}
		return r
	}, code)
	if !sixDigitsRE.MatchString(clean) {
		return consumeResult{reason: "INVALID_FORMAT", updated: obj.withAttempts(attempts + 1)}
	}
	hash, _ := stringOf(obj.get("hash"))
	if !auth.VerifyPassword(hash, clean) {
		if attempts+1 >= maxAttempts {
			return consumeResult{reason: "TOO_MANY_ATTEMPTS"}
		}
		return consumeResult{reason: "BAD_CODE", updated: obj.withAttempts(attempts + 1)}
	}
	return consumeResult{ok: true, reason: "OK"}
}

// findRecoveryMatch replica twoFa.findRecoveryMatch: il primo hash che
// corrisponde al codice (trim + maiuscole), -1 se nessuno.
func findRecoveryMatch(plain string, hashes []json.RawMessage) int {
	clean := strings.ToUpper(jsTrim(plain))
	if clean == "" {
		return -1
	}
	for i, raw := range hashes {
		if h, ok := stringOf(raw); ok && auth.VerifyPassword(h, clean) {
			return i
		}
	}
	return -1
}

// twoFAStatus è GET /api/auth/2fa/status: stato per la pagina del profilo.
func (h *handler) twoFAStatus(w http.ResponseWriter, r *http.Request) error {
	u, _, err := currentUser(r)
	if err != nil {
		return err
	}
	remaining := 0
	if list, ok := jsonArray(u.TwoFaRecoveryCodes); ok {
		remaining = len(list)
	}
	// !enabled && !!challenge && new Date(challenge.expiresAt) > Date.now()
	pending := false
	if !u.TwoFaEnabled && jsTruthy(u.TwoFaChallenge) {
		obj, _ := parseObject(u.TwoFaChallenge)
		pending = jsDateMillis(obj.get("expiresAt")) > float64(h.clock().UnixMilli())
	}
	return writeJSON(w, http.StatusOK, struct {
		Enabled                bool        `json:"enabled"`
		PendingSetup           bool        `json:"pendingSetup"`
		RecoveryCodesRemaining int         `json:"recoveryCodesRemaining"`
		ActivatedAt            *jsonx.Time `json:"activatedAt"`
		Email                  string      `json:"email"`
	}{u.TwoFaEnabled, pending, remaining, jsonx.TimePtr(u.TwoFaActivatedAt), maskEmail(u.Email)})
}

// --- JSON con l'ordine delle chiavi ------------------------------------------

// isJSONNull dice se una colonna JSON è NULL (o il letterale null).
func isJSONNull(b []byte) bool {
	t := bytes.TrimSpace(b)
	return len(t) == 0 || string(t) == "null"
}

// jsonArray restituisce gli elementi di un array JSON (Array.isArray).
func jsonArray(b []byte) ([]json.RawMessage, bool) {
	t := bytes.TrimSpace(b)
	if len(t) == 0 || t[0] != '[' {
		return nil, false
	}
	var items []json.RawMessage
	if json.Unmarshal(t, &items) != nil {
		return nil, false
	}
	return items, true
}

// compactArray serializza gli elementi come JSON.stringify di un array.
func compactArray(items []json.RawMessage) []byte {
	var buf bytes.Buffer
	buf.WriteByte('[')
	for i, it := range items {
		if i > 0 {
			buf.WriteByte(',')
		}
		if json.Compact(&buf, it) != nil {
			buf.WriteString("null")
		}
	}
	buf.WriteByte(']')
	return buf.Bytes()
}

// object è un oggetto JSON di primo livello con l'ordine delle chiavi.
type object struct {
	keys []string
	vals map[string]json.RawMessage
}

// parseObject legge un oggetto JSON; ok=false per ogni altro valore.
func parseObject(b []byte) (object, bool) {
	o := object{vals: map[string]json.RawMessage{}}
	t := bytes.TrimSpace(b)
	if len(t) == 0 || t[0] != '{' {
		return o, false
	}
	dec := json.NewDecoder(bytes.NewReader(t))
	if _, err := dec.Token(); err != nil {
		return o, false
	}
	for dec.More() {
		kt, err := dec.Token()
		if err != nil {
			return object{vals: map[string]json.RawMessage{}}, false
		}
		k, _ := kt.(string)
		var v json.RawMessage
		if err := dec.Decode(&v); err != nil {
			return object{vals: map[string]json.RawMessage{}}, false
		}
		if _, dup := o.vals[k]; !dup {
			o.keys = append(o.keys, k)
		}
		o.vals[k] = v
	}
	return o, true
}

func (o object) get(k string) json.RawMessage { return o.vals[k] }

// withAttempts è { ...stored, attempts: n } serializzato da JSON.stringify:
// attempts resta al suo posto o va in coda.
func (o object) withAttempts(n float64) []byte {
	var buf bytes.Buffer
	buf.WriteByte('{')
	keys := o.keys
	if _, ok := o.vals["attempts"]; !ok {
		keys = append(append([]string{}, keys...), "attempts")
	}
	for i, k := range keys {
		if i > 0 {
			buf.WriteByte(',')
		}
		kb, _ := json.Marshal(k)
		buf.Write(kb)
		buf.WriteByte(':')
		if k == "attempts" {
			buf.WriteString(jsNumberString(n))
			continue
		}
		if json.Compact(&buf, o.vals[k]) != nil {
			buf.WriteString("null")
		}
	}
	buf.WriteByte('}')
	return buf.Bytes()
}

// jsDateMillis è new Date(v).getTime() per i valori JSON che può contenere
// la sfida: stringhe ISO 8601 e numeri (millisecondi); null vale 0, il
// resto NaN.
func jsDateMillis(raw json.RawMessage) float64 {
	switch kindOf(raw) {
	case kindNull:
		return 0
	case kindNumber:
		f, err := strconv.ParseFloat(string(bytes.TrimSpace(raw)), 64)
		if err != nil {
			return math.NaN()
		}
		return f
	case kindString:
		s, _ := stringOf(raw)
		for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05.000Z07:00", "2006-01-02"} {
			if t, err := time.Parse(layout, s); err == nil {
				return float64(t.UnixMilli())
			}
		}
	}
	return math.NaN()
}
