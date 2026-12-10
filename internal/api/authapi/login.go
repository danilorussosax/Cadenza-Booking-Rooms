package authapi

import (
	"errors"
	"log/slog"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// Messaggi della 1.x (routes/auth.js, services/authSession.js,
// config/passport.js).
const (
	msgInvalidCredentials = "Email o password non validi"
	msgAccountLocked      = "Account temporaneamente bloccato per troppi tentativi falliti"
	msgOAuthOnly          = "Questo account è collegato solo a OAuth. Usa Google/Microsoft."
	msgPasswordNotSet     = "Imposta la password tramite il link che hai ricevuto via email. " +
		"Se non l'hai ricevuto, contatta l'amministrazione."
	msgTwoFASendFailed = "Impossibile inviare il codice 2FA. Riprova tra qualche istante."
)

// loginResponse è { token, user } del login riuscito.
type loginResponse struct {
	Token string   `json:"token"`
	User  SafeUser `json:"user"`
}

// twoFAResponse è la risposta del login quando serve il secondo fattore.
type twoFAResponse struct {
	NeedsTwoFa       bool   `json:"needsTwoFa"`
	TempToken        string `json:"tempToken"`
	SentTo           string `json:"sentTo"`
	ExpiresInMinutes int    `json:"expiresInMinutes"`
}

// login replica POST /api/auth/login della 1.x:
//
//  1. pre-controllo del blocco PRIMA di bcrypt (email trim + minuscole):
//     423 ACCOUNT_LOCKED con retryAfterMinutes;
//  2. verifica come la strategia passport-local: utente inesistente,
//     disattivato o password errata → 401 INVALID_CREDENTIALS; senza
//     password locale → 401 OAUTH_ONLY o PASSWORD_NOT_SET; ogni fallimento
//     incrementa il contatore (solo per utenti con password) e alla soglia
//     blocca l'account;
//  3. successo: azzera contatore e blocco; con la 2FA attiva emette la sfida
//     e il tempToken, altrimenti aggiorna lastLogin e firma la sessione.
//
// Gli utenti pending e rejected entrano normalmente, come nella 1.x: il loro
// stato è controllato dalle rotte (RequireApproved), non dal login.
func (h *handler) login(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	body, err := readBody(w, r)
	if err != nil {
		return err
	}
	q, err := queries(ctx)
	if err != nil {
		return err
	}
	now := h.clock()

	rawEmail, emailIsString := stringOf(body["email"])
	password, passwordIsString := stringOf(body["password"])
	// Email del blocco e del contatore: trim + minuscole (routes/auth.js).
	lockEmail := ""
	if emailIsString {
		lockEmail = strings.ToLower(jsTrim(rawEmail))
	}

	var lockCandidate *tenantdb.User
	if lockEmail != "" {
		u, err := userByEmail(r, q, lockEmail)
		if err != nil {
			return err
		}
		lockCandidate = u
		if u != nil && u.LockedUntil != nil && u.LockedUntil.After(now) {
			retry := int(math.Ceil(float64(u.LockedUntil.Sub(now).Milliseconds()) / 60_000))
			return apierror.New(apierror.CodeAccountLocked, msgAccountLocked,
				apierror.WithStatus(http.StatusLocked),
				apierror.WithExtra("retryAfterMinutes", retry))
		}
	}

	// passport-local: credenziali mancanti (stringa vuota compresa) →
	// fallimento. Valori non stringa: la 1.x va in errore (500), qui sono
	// credenziali non valide.
	if !emailIsString || !passwordIsString || rawEmail == "" || password == "" {
		return h.failLogin(r, q, lockEmail, now, apierror.CodeInvalidCredentials, msgInvalidCredentials)
	}
	// passport-local cerca l'email in minuscolo ma SENZA trim: un'email con
	// spazi non trova l'utente (pur contando come tentativo sull'email pulita).
	authEmail := strings.ToLower(rawEmail)
	user := lockCandidate
	if authEmail != lockEmail {
		if user, err = userByEmail(r, q, authEmail); err != nil {
			return err
		}
	}
	switch {
	case user == nil || user.IsActive == nil || !*user.IsActive:
		return h.failLogin(r, q, lockEmail, now, apierror.CodeInvalidCredentials, msgInvalidCredentials)
	case user.PasswordHash == nil || *user.PasswordHash == "":
		if nonEmpty(user.GoogleId) || nonEmpty(user.MicrosoftId) {
			return h.failLogin(r, q, lockEmail, now, apierror.CodeOAuthOnly, msgOAuthOnly)
		}
		return h.failLogin(r, q, lockEmail, now, apierror.CodePasswordNotSet, msgPasswordNotSet)
	case !auth.VerifyPassword(*user.PasswordHash, password):
		return h.failLogin(r, q, lockEmail, now, apierror.CodeInvalidCredentials, msgInvalidCredentials)
	}

	if user.FailedLoginAttempts > 0 || user.LockedUntil != nil {
		if err := q.AuthClearFailedLogins(ctx, tenantdb.AuthClearFailedLoginsParams{Now: now, ID: user.ID}); err != nil {
			return err
		}
	}
	if user.TwoFaEnabled {
		return h.startTwoFA(w, r, q, *user, now)
	}
	fresh, err := q.AuthStartSession(ctx, tenantdb.AuthStartSessionParams{Now: now, ID: user.ID})
	if err != nil {
		return err
	}
	token, err := h.auth.Sign(authUser(fresh))
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, loginResponse{Token: token, User: NewSafeUser(fresh)})
}

// failLogin registra il tentativo fallito (recordFailedAttempt) e risponde 401.
func (h *handler) failLogin(r *http.Request, q *tenantdb.Queries, email string, now time.Time, code apierror.Code, msg string) error {
	if email != "" {
		row, err := q.AuthRecordFailedLogin(r.Context(), tenantdb.AuthRecordFailedLoginParams{
			MaxFailed:   int32(h.cfg.LockoutMaxFailed),
			LockedUntil: now.Add(h.cfg.LockoutDuration),
			Now:         now,
			Email:       email,
		})
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			// Email sconosciuta o utente senza password: nessun contatore.
		case err != nil:
			return err
		case row.FailedLoginAttempts >= int32(h.cfg.LockoutMaxFailed):
			slog.Default().WarnContext(r.Context(), "account bloccato: raggiunto il massimo di tentativi falliti",
				"attempts", row.FailedLoginAttempts, "lockedUntil", row.LockedUntil)
		}
	}
	return apierror.New(code, msg, apierror.WithStatus(http.StatusUnauthorized))
}

// startTwoFA replica il ramo 2FA del login (twoFaFlow.issueAndSend): salva
// la sfida, recapita il codice e solo allora emette il tempToken pre-2FA.
// Come nella 1.x la sfida resta salvata anche se la mail fallisce.
func (h *handler) startTwoFA(w http.ResponseWriter, r *http.Request, q *tenantdb.Queries, user tenantdb.User, now time.Time) error {
	ctx := r.Context()
	sentTo := maskEmail(user.Email)
	sendFailed := apierror.New(apierror.CodeTwoFASendFailed, msgTwoFASendFailed,
		apierror.WithStatus(http.StatusServiceUnavailable),
		apierror.WithExtra("sentTo", sentTo))

	ttl := h.cfg.TwoFATTLMinutes
	code, record, err := newChallenge(h.random, now, time.Duration(ttl)*time.Minute, "login")
	if err != nil {
		return err
	}
	_, err = q.AuthSetTwoFAChallenge(ctx, tenantdb.AuthSetTwoFAChallengeParams{
		Challenge:    record,
		Now:          now,
		ID:           user.ID,
		TokenVersion: user.TokenVersion,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		// Utente disattivato o tokenVersion cambiata nel frattempo.
		return sendFailed
	}
	if err != nil {
		return err
	}
	subject, html := buildCodeEmail(h.cfg.TwoFAIssuer, user.FirstName, "login", code, ttl)
	if err := h.codes.SendSecurityEmail(ctx, SecurityEmail{To: user.Email, Subject: subject, HTML: html}); err != nil {
		slog.Default().WarnContext(ctx, "invio del codice 2FA fallito", "userId", user.ID, "err", err)
		// Niente tempToken: senza di esso non c'è materiale per /2fa/verify.
		return sendFailed
	}
	temp, err := h.auth.SignPre2FA(int64(user.ID), int64(user.TokenVersion))
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, twoFAResponse{
		NeedsTwoFa:       true,
		TempToken:        temp,
		SentTo:           sentTo,
		ExpiresInMinutes: ttl,
	})
}

// userByEmail carica l'utente (non cancellato) con quell'email; nil se non c'è.
func userByEmail(r *http.Request, q *tenantdb.Queries, email string) (*tenantdb.User, error) {
	u, err := q.AuthUserByEmail(r.Context(), email)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &u, nil
}

// authUser converte la riga nella vista che firma i token.
func authUser(u tenantdb.User) auth.User {
	return auth.User{
		ID:           int64(u.ID),
		Email:        u.Email,
		Role:         string(u.Role),
		Status:       string(u.Status),
		IsActive:     u.IsActive != nil && *u.IsActive,
		TokenVersion: int64(u.TokenVersion),
		TwoFAEnabled: u.TwoFaEnabled,
	}
}

func nonEmpty(s *string) bool { return s != nil && *s != "" }
