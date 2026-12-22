package authapi

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/textproto"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/oauth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/settingscrypt"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/testpg"
)

// queueRandom restituisce i codici e i byte messi in coda, poi quelli veri.
type queueRandom struct {
	mu    sync.Mutex
	codes []string
	bytes [][]byte
}

func (q *queueRandom) Code() (string, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.codes) > 0 {
		c := q.codes[0]
		q.codes = q.codes[1:]
		return c, nil
	}
	return CryptoRandom{}.Code()
}

func (q *queueRandom) Bytes(n int) ([]byte, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.bytes) > 0 && len(q.bytes[0]) == n {
		b := q.bytes[0]
		q.bytes = q.bytes[1:]
		return b, nil
	}
	return CryptoRandom{}.Bytes(n)
}

func (q *queueRandom) pushCode(c string) { q.mu.Lock(); q.codes = append(q.codes, c); q.mu.Unlock() }
func (q *queueRandom) pushBytes(b []byte) {
	q.mu.Lock()
	q.bytes = append(q.bytes, b)
	q.mu.Unlock()
}

// memPhotos è un PhotoStore in memoria.
type memPhotos struct {
	mu      sync.Mutex
	files   map[string][]byte
	removed []string
}

func (m *memPhotos) Save(_ context.Context, name string, data []byte) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.files[name] = data
	return "/storage/" + name, nil
}

func (m *memPhotos) Remove(_ context.Context, url string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.removed = append(m.removed, url)
	return nil
}

const settingsSecret = "chiave-impostazioni-di-test"

// flowEnv è env con le dipendenze dei nuovi flussi: casualità controllata,
// foto in memoria, provider OIDC e Graph finti.
type flowEnv struct {
	*env
	rnd    *queueRandom
	photos *memPhotos
	idp    *fakeIdP
	graph  *fakeGraph
	key    settingscrypt.Key
}

func newFlowEnv(t *testing.T) *flowEnv {
	t.Helper()
	pool := testpg.TenantDB(t)
	clock := &fakeClock{t: time.Now().UTC().Truncate(time.Second)}
	svc, err := auth.New(auth.Config{Secret: []byte("segreto-di-test"), TwoFAGraceDays: auth.DefaultTwoFAGraceDays, Now: clock.Now})
	if err != nil {
		t.Fatal(err)
	}
	key, err := settingscrypt.DeriveKey([]byte(settingsSecret))
	if err != nil {
		t.Fatal(err)
	}
	f := &flowEnv{
		env:    &env{t: t, pool: pool, clock: clock, auth: svc, ids: map[string]int32{}},
		rnd:    &queueRandom{},
		photos: &memPhotos{files: map[string][]byte{}},
		idp:    newFakeIdP(t),
		graph:  &fakeGraph{users: map[string]oauth.GraphUser{}, groups: map[string][]string{}},
		key:    key,
	}
	f.sender = &recordingSender{next: OutboxSender{Now: clock.Now}}
	client := oauth.NewClient(oauth.Options{
		GoogleIssuer: f.idp.srv.URL, MicrosoftAuthority: f.idp.srv.URL,
		HTTPClient: f.idp.srv.Client(), Graph: f.graph,
		// L'id_token è firmato con l'orologio vero.
		Now: time.Now,
	})
	mux := http.NewServeMux()
	Register(mux, Deps{
		Auth:        svc,
		Now:         clock.Now,
		RequireAuth: svc.Authenticate(userStore(pool)),
		Codes:       f.sender,
		Config:      Config{BcryptCost: 4},
		Random:      f.rnd,
		Photos:      f.photos,
		Sleep:       func(context.Context, time.Duration) {},
		OAuth:       OAuthDeps{Client: client, StateKey: []byte("chiave-del-flusso"), SettingsKey: key},
	})
	f.srv = httptest.NewServer(tenantMiddleware(pool, mux))
	t.Cleanup(f.srv.Close)
	f.seed()
	return f
}

func (f *flowEnv) count(sql string, args ...any) int {
	f.t.Helper()
	var n int
	if err := f.pool.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		f.t.Fatalf("%s: %v", sql, err)
	}
	return n
}

func (f *flowEnv) lastMail() SecurityEmail {
	f.t.Helper()
	if len(f.sender.sent) == 0 {
		f.t.Fatal("nessuna mail")
	}
	return f.sender.sent[len(f.sender.sent)-1]
}

// --- registrazione ---------------------------------------------------------------

func TestIntegrazioneRegistrazione(t *testing.T) {
	f := newFlowEnv(t)
	reg := func(body map[string]any) resp { return f.post("/api/auth/register", "", body) }
	base := func(kv ...any) map[string]any {
		m := map[string]any{"email": "nuovo@test.local", "password": "Password123", "firstName": "Nina", "lastName": "Nuova"}
		for i := 0; i+1 < len(kv); i += 2 {
			m[kv[i].(string)] = kv[i+1]
		}
		return m
	}

	m := expectError(t, reg(map[string]any{}), http.StatusBadRequest, "VALIDATION_FAILED")
	if d, _ := m["details"].([]any); len(d) != 5 {
		t.Errorf("details: %v", m["details"])
	}
	expectError(t, reg(base("password", "debolissima")), http.StatusBadRequest, "VALIDATION_FAILED")
	expectError(t, reg(base("role", "admin")), http.StatusBadRequest, "VALIDATION_FAILED")
	expectError(t, reg(base("courseId", 2)), http.StatusBadRequest, "COURSE_INVALID")
	expectError(t, reg(base("courseId", "0")), http.StatusBadRequest, "COURSE_INVALID")
	expectError(t, reg(base("email", " STUDENTE@test.local")), http.StatusBadRequest, "VALIDATION_FAILED")
	expectError(t, reg(base("email", "STUDENTE@Test.Local")), http.StatusConflict, "EMAIL_ALREADY_REGISTERED")
	// Anche l'email di un utente cancellato è occupata.
	expectError(t, reg(base("email", "cancellato@test.local")), http.StatusConflict, "EMAIL_ALREADY_REGISTERED")
	expectError(t, reg(base("matricola", " STU001 ")), http.StatusConflict, "MATRICOLA_ALREADY_USED")
	// normalizeEmail restituisce false: la validazione del modello fallisce.
	m = expectError(t, reg(base("email", "+solo@gmail.com")), http.StatusBadRequest, "VALIDATION_FAILED")
	if d, _ := m["details"].([]any); len(d) != 1 || d[0].(map[string]any)["field"] != "email" {
		t.Errorf("details: %v", m["details"])
	}

	// Studente completo: approvato. Email normalizzata, password "$2…"
	// cifrata comunque.
	r := reg(base("email", "Nina.Nuova+x@GoogleMail.com", "password", "$2a$10$Abcdefghij1", "firstName", " Nina ",
		"matricola", " NN001 ", "courseId", "1"))
	if r.status != http.StatusCreated {
		t.Fatalf("registrazione: %d %s", r.status, r.body)
	}
	expectNoSecrets(t, r)
	body := r.json(t)
	user := body["user"].(map[string]any)
	if user["email"] != "ninanuova@gmail.com" || user["firstName"] != "Nina" || user["matricola"] != "NN001" ||
		user["courseId"] != 1.0 || user["status"] != "approved" || user["role"] != "studente" {
		t.Errorf("utente: %v", user)
	}
	claims, err := f.auth.Verify(body["token"].(string))
	if err != nil || claims.UserID != int64(user["id"].(float64)) || claims.Role != "studente" {
		t.Errorf("token: %+v %v", claims, err)
	}
	var hash string
	if err := f.pool.QueryRow(context.Background(), `SELECT "passwordHash" FROM users WHERE email = 'ninanuova@gmail.com'`).Scan(&hash); err != nil {
		t.Fatal(err)
	}
	if hash == "$2a$10$Abcdefghij1" || !auth.VerifyPassword(hash, "$2a$10$Abcdefghij1") {
		t.Errorf("password salvata in chiaro o non verificabile: %q", hash)
	}
	if r := f.login("ninanuova@gmail.com", "$2a$10$Abcdefghij1"); r.status != http.StatusOK {
		t.Errorf("login dopo la registrazione: %d %s", r.status, r.body)
	}

	// Docente: in attesa anche con il corso; studente senza matricola: in attesa.
	r = reg(base("email", "doc@test.local", "role", "docente", "courseId", 1))
	if r.status != http.StatusCreated || r.json(t)["user"].(map[string]any)["status"] != "pending" {
		t.Errorf("docente: %d %s", r.status, r.body)
	}
	r = reg(base("email", "stu2@test.local", "courseId", 0, "matricola", nil))
	if u := r.json(t)["user"].(map[string]any); r.status != http.StatusCreated || u["status"] != "pending" || u["courseId"] != nil {
		t.Errorf("studente incompleto: %d %s", r.status, r.body)
	}
}

// --- 2FA: attivazione, codici di recupero, disattivazione ------------------------

func TestIntegrazioneDueFattoriAttivazione(t *testing.T) {
	f := newFlowEnv(t)
	tok := f.token("studente@test.local")

	expectError(t, f.post("/api/auth/2fa/verify", tok, map[string]any{"code": "123456"}), http.StatusBadRequest, "TWO_FA_NOT_SETUP")
	expectError(t, f.post("/api/auth/2fa/disable", tok, map[string]any{"code": "123456"}), http.StatusBadRequest, "TWO_FA_NOT_ENABLED")

	f.rnd.pushCode("012345")
	r := f.post("/api/auth/2fa/setup", tok, nil)
	if r.status != http.StatusOK || string(r.body) != `{"sentTo":"stu*****@test.local","expiresInMinutes":10}` {
		t.Fatalf("setup: %d %s", r.status, r.body)
	}
	mail := f.lastMail()
	if extractCode(t, mail.HTML) != "012345" || !strings.Contains(mail.HTML, "attivare la verifica in due passaggi") {
		t.Errorf("mail di attivazione: %s", mail.HTML)
	}
	st := f.do(http.MethodGet, "/api/auth/2fa/status", tok, "", "")
	if string(st.body) != `{"enabled":false,"pendingSetup":true,"recoveryCodesRemaining":1,"activatedAt":null,"email":"stu*****@test.local"}` {
		// Il seed ha un codice di recupero fittizio.
		t.Errorf("stato: %s", st.body)
	}

	// Codice errato: tentativo contato e salvato anche se la risposta è 401.
	expectError(t, f.post("/api/auth/2fa/verify", tok, map[string]any{"code": "999999"}), http.StatusUnauthorized, "TWO_FA_INVALID_CODE")
	if ch := f.user("studente").TwoFaChallenge; !bytes.Contains(ch, []byte(`"attempts":1`)) {
		t.Errorf("tentativo non salvato: %s", ch)
	}
	f.rnd.pushBytes(bytes.Repeat([]byte{0xab}, 10))
	r = f.post("/api/auth/2fa/verify", tok, map[string]any{"code": " 012 345 "})
	if r.status != http.StatusOK {
		t.Fatalf("conferma: %d %s", r.status, r.body)
	}
	var enroll struct {
		Enabled       bool     `json:"enabled"`
		RecoveryCodes []string `json:"recoveryCodes"`
	}
	_ = json.Unmarshal(r.body, &enroll)
	if !enroll.Enabled || len(enroll.RecoveryCodes) != 10 || enroll.RecoveryCodes[0] != "ABAB-ABAB-ABAB-ABAB-ABAB" {
		t.Fatalf("codici: %s", r.body)
	}
	u := f.user("studente")
	if !u.TwoFaEnabled || u.TwoFaActivatedAt == nil || u.TwoFaChallenge != nil {
		t.Errorf("utente dopo l'attivazione: enabled=%v activated=%v challenge=%s", u.TwoFaEnabled, u.TwoFaActivatedAt, u.TwoFaChallenge)
	}
	expectError(t, f.post("/api/auth/2fa/verify", tok, map[string]any{"code": "012345"}), http.StatusConflict, "TWO_FA_INVALID_STATE")

	// Nuovi codici di recupero: serve un codice email (setup), non un codice
	// di recupero.
	expectError(t, f.post("/api/auth/2fa/recovery", tok, map[string]any{"recoveryCode": enroll.RecoveryCodes[1]}), http.StatusUnauthorized, "TWO_FA_INVALID_CODE")
	f.rnd.pushCode("111111")
	if r := f.post("/api/auth/2fa/setup", tok, nil); r.status != http.StatusOK {
		t.Fatalf("setup: %d %s", r.status, r.body)
	}
	r = f.post("/api/auth/2fa/recovery", tok, map[string]any{"code": "111111"})
	var rec struct {
		RecoveryCodes []string `json:"recoveryCodes"`
	}
	_ = json.Unmarshal(r.body, &rec)
	if r.status != http.StatusOK || len(rec.RecoveryCodes) != 10 || rec.RecoveryCodes[0] == enroll.RecoveryCodes[0] {
		t.Fatalf("rigenerazione: %d %s", r.status, r.body)
	}

	// Disattivazione con un codice di recupero (minuscolo, con spazi).
	expectError(t, f.post("/api/auth/2fa/disable", tok, map[string]any{"recoveryCode": enroll.RecoveryCodes[2]}), http.StatusUnauthorized, "TWO_FA_INVALID_CODE")
	r = f.post("/api/auth/2fa/disable", tok, map[string]any{"code": "", "recoveryCode": "  " + strings.ToLower(rec.RecoveryCodes[3]) + " "})
	if r.status != http.StatusOK || string(r.body) != `{"enabled":false}` {
		t.Fatalf("disattivazione: %d %s", r.status, r.body)
	}
	u = f.user("studente")
	if u.TwoFaEnabled || u.TwoFaRecoveryCodes != nil || u.TwoFaActivatedAt == nil {
		t.Errorf("dopo la disattivazione: enabled=%v codes=%s activated=%v", u.TwoFaEnabled, u.TwoFaRecoveryCodes, u.TwoFaActivatedAt)
	}
	st = f.do(http.MethodGet, "/api/auth/2fa/status", tok, "", "")
	if m := st.json(t); m["enabled"] != false || m["recoveryCodesRemaining"] != 0.0 || m["activatedAt"] == nil {
		t.Errorf("stato finale: %s", st.body)
	}
	// Senza login: 401.
	expectError(t, f.post("/api/auth/2fa/setup", "", nil), http.StatusUnauthorized, "")
	expectError(t, f.post("/api/auth/2fa/verify", "", map[string]any{"code": "1"}), http.StatusUnauthorized, "")
	expectError(t, f.post("/api/auth/2fa/resend", "", nil), http.StatusUnauthorized, "")
}

// --- 2FA: secondo passo del login ---------------------------------------------

func TestIntegrazioneDueFattoriLogin(t *testing.T) {
	f := newFlowEnv(t)
	f.rnd.pushCode("222222")
	r := f.login("mario.rossi@test.local", testPassword)
	temp, _ := r.json(t)["tempToken"].(string)
	if temp == "" {
		t.Fatalf("login: %s", r.body)
	}
	// Il codice di recupero del seed non è un hash valido: non corrisponde.
	expectError(t, f.post("/api/auth/2fa/verify", "", map[string]any{"tempToken": temp, "recoveryCode": "hash-recovery"}), http.StatusUnauthorized, "TWO_FA_INVALID_CODE")

	// Resend: nuovo codice, il vecchio non vale più.
	f.rnd.pushCode("333333")
	r = f.post("/api/auth/2fa/resend", "", map[string]any{"tempToken": temp})
	if r.status != http.StatusOK || string(r.body) != `{"sentTo":"mar********@test.local","expiresInMinutes":10}` {
		t.Fatalf("resend: %d %s", r.status, r.body)
	}
	expectError(t, f.post("/api/auth/2fa/verify", "", map[string]any{"tempToken": temp, "code": "222222"}), http.StatusUnauthorized, "TWO_FA_INVALID_CODE")
	r = f.post("/api/auth/2fa/verify", "", map[string]any{"tempToken": temp, "code": "333333"})
	if r.status != http.StatusOK {
		t.Fatalf("verify: %d %s", r.status, r.body)
	}
	expectNoSecrets(t, r)
	body := r.json(t)
	if _, err := f.auth.Verify(body["token"].(string)); err != nil || body["user"].(map[string]any)["lastLogin"] == nil {
		t.Errorf("sessione: %s", r.body)
	}
	// Codice monouso.
	expectError(t, f.post("/api/auth/2fa/verify", "", map[string]any{"tempToken": temp, "code": "333333"}), http.StatusUnauthorized, "TWO_FA_INVALID_CODE")

	// Tentativi esauriti: 5 errori → 429 e sfida scartata.
	f.rnd.pushCode("444444")
	f.post("/api/auth/2fa/resend", "", map[string]any{"tempToken": temp})
	for i := 0; i < 4; i++ {
		expectError(t, f.post("/api/auth/2fa/verify", "", map[string]any{"tempToken": temp, "code": "000000"}), http.StatusUnauthorized, "TWO_FA_INVALID_CODE")
	}
	expectError(t, f.post("/api/auth/2fa/verify", "", map[string]any{"tempToken": temp, "code": "000000"}), http.StatusTooManyRequests, "TWO_FA_TOO_MANY_ATTEMPTS")
	if f.user("twofa").TwoFaChallenge != nil {
		t.Error("sfida non scartata dopo i tentativi")
	}

	// Scadenza della sfida (10 minuti, oltre la vita del tempToken: si
	// sposta indietro la scadenza salvata): codice scaduto e sfida scartata.
	f.rnd.pushCode("555555")
	f.post("/api/auth/2fa/resend", "", map[string]any{"tempToken": temp})
	past := f.clock.Now().Add(-time.Millisecond).UTC().Format("2006-01-02T15:04:05.000Z")
	f.exec(`UPDATE users SET "twoFaChallenge" = json_build_object('hash', "twoFaChallenge"->>'hash', 'expiresAt', $1::text, 'attempts', 0, 'purpose', 'login') WHERE id = $2`, past, f.ids["twofa"])
	expectError(t, f.post("/api/auth/2fa/verify", "", map[string]any{"tempToken": temp, "code": "555555"}), http.StatusUnauthorized, "TWO_FA_EXPIRED")
	if f.user("twofa").TwoFaChallenge != nil {
		t.Error("sfida scaduta non scartata")
	}
	// Dopo 5 minuti scade anche il tempToken.
	f.clock.Advance(5*time.Minute + time.Second)
	expectError(t, f.post("/api/auth/2fa/verify", "", map[string]any{"tempToken": temp, "code": "555555"}), http.StatusUnauthorized, "TWO_FA_BAD_TEMP_TOKEN")

	// Token non pre-2FA, non stringa, tokenVersion cambiata.
	session := f.token("studente@test.local")
	expectError(t, f.post("/api/auth/2fa/verify", "", map[string]any{"tempToken": session, "code": "1"}), http.StatusUnauthorized, "TWO_FA_BAD_TEMP_TOKEN")
	expectError(t, f.post("/api/auth/2fa/resend", "", map[string]any{"tempToken": 42}), http.StatusUnauthorized, "TWO_FA_BAD_TEMP_TOKEN")
	f.rnd.pushCode("666666")
	temp = f.login("mario.rossi@test.local", testPassword).json(t)["tempToken"].(string)
	f.exec(`UPDATE users SET "tokenVersion" = "tokenVersion" + 1 WHERE id = $1`, f.ids["twofa"])
	expectError(t, f.post("/api/auth/2fa/resend", "", map[string]any{"tempToken": temp}), http.StatusBadRequest, "TWO_FA_INVALID_STATE")
	expectError(t, f.post("/api/auth/2fa/verify", "", map[string]any{"tempToken": temp, "code": "666666"}), http.StatusUnauthorized, "TOKEN_REVOKED")

	// Utente senza 2FA con un tempToken valido: stato inconsistente.
	nofa, _ := f.auth.SignPre2FA(int64(f.ids["studente"]), 0)
	expectError(t, f.post("/api/auth/2fa/verify", "", map[string]any{"tempToken": nofa, "code": "1"}), http.StatusBadRequest, "TWO_FA_INVALID_STATE")
	expectError(t, f.post("/api/auth/2fa/resend", "", map[string]any{"tempToken": nofa}), http.StatusBadRequest, "TWO_FA_INVALID_STATE")

	// Invio fallito.
	f.sender.fail = true
	m := expectError(t, f.post("/api/auth/2fa/setup", session, nil), http.StatusServiceUnavailable, "TWO_FA_SEND_FAILED")
	if m["error"] != msgSetupSendFailed {
		t.Errorf("messaggio: %v", m["error"])
	}
}

// --- cambio password ----------------------------------------------------------------

func TestIntegrazioneCambioPassword(t *testing.T) {
	f := newFlowEnv(t)
	tok := f.token("studente@test.local")
	cp := func(token string, body map[string]any) resp { return f.post("/api/auth/change-password", token, body) }

	m := expectError(t, cp(tok, map[string]any{"newPassword": "corta"}), http.StatusBadRequest, "PASSWORD_POLICY")
	if m["error"] != msgPasswordPolicy {
		t.Errorf("messaggio: %v", m["error"])
	}
	expectError(t, cp(tok, map[string]any{"currentPassword": "Sbagliata123", "newPassword": "NuovaPassword1"}), http.StatusUnauthorized, "WRONG_PASSWORD")
	expectError(t, cp(tok, map[string]any{"newPassword": "NuovaPassword1"}), http.StatusUnauthorized, "WRONG_PASSWORD")
	f.exec(`UPDATE users SET "twoFaChallenge" = '{"hash":"x"}' WHERE id = $1`, f.ids["studente"])
	r := cp(tok, map[string]any{"currentPassword": testPassword, "newPassword": "NuovaPassword1"})
	if r.status != http.StatusOK {
		t.Fatalf("cambio: %d %s", r.status, r.body)
	}
	body := r.json(t)
	if body["message"] != msgPasswordUpdated {
		t.Errorf("corpo: %s", r.body)
	}
	expectError(t, f.do(http.MethodGet, "/api/auth/me", tok, "", ""), http.StatusUnauthorized, "TOKEN_REVOKED")
	if r := f.do(http.MethodGet, "/api/auth/me", body["token"].(string), "", ""); r.status != http.StatusOK {
		t.Errorf("nuovo token: %d %s", r.status, r.body)
	}
	if u := f.user("studente"); u.TokenVersion != 1 || u.TwoFaChallenge != nil {
		t.Errorf("tokenVersion %d, sfida %s", u.TokenVersion, u.TwoFaChallenge)
	}
	if r := f.login("studente@test.local", "NuovaPassword1"); r.status != http.StatusOK {
		t.Errorf("login con la nuova password: %d", r.status)
	}

	// Utente solo OAuth: imposta la password senza quella attuale.
	oauthTok, _ := f.auth.Sign(auth.User{ID: int64(f.ids["oauth"]), Email: "oauth@test.local", Role: "studente"})
	if r := cp(oauthTok, map[string]any{"newPassword": "PrimaPassword1"}); r.status != http.StatusOK {
		t.Errorf("utente OAuth: %d %s", r.status, r.body)
	}
}

// --- password dimenticata e reset ------------------------------------------------

func TestIntegrazioneResetPassword(t *testing.T) {
	f := newFlowEnv(t)
	forgot := func(email any) resp { return f.post("/api/auth/forgot-password", "", map[string]any{"email": email}) }
	tokens := func() int { return f.count(`SELECT count(*) FROM password_reset_tokens`) }

	for _, e := range []any{"non-una-email", "nessuno@test.local", 42, nil} {
		if r := forgot(e); r.status != http.StatusOK || string(r.body) != `{"ok":true}` {
			t.Errorf("forgot %v: %d %s", e, r.status, r.body)
		}
	}
	if n := tokens(); n != 0 {
		t.Fatalf("token creati per email non valide o sconosciute: %d", n)
	}

	plain := bytes.Repeat([]byte{0x5a}, 32)
	token := hex.EncodeToString(plain)
	f.rnd.pushBytes(plain)
	f.exec(`UPDATE users SET "failedLoginAttempts" = 7, "lockedUntil" = now() + interval '1 hour' WHERE id = $1`, f.ids["studente"])
	if r := forgot(" Studente@Test.local"); r.status != http.StatusOK {
		t.Fatalf("forgot: %d", r.status)
	}
	if n := tokens(); n != 0 {
		t.Fatal("un'email con spazi non è valida: nessun token")
	}
	if r := forgot("Studente@Test.local"); r.status != http.StatusOK {
		t.Fatalf("forgot: %d", r.status)
	}
	if n := tokens(); n != 1 {
		t.Fatalf("token: %d", n)
	}
	mail := f.lastMail()
	if mail.To != "studente@test.local" || mail.Subject != "Reimposta la tua password · Cadenza" ||
		!strings.Contains(mail.HTML, f.srv.URL+"/reset-password/"+token) {
		t.Errorf("mail di reset: %s\n%s", mail.Subject, mail.HTML)
	}
	if n := f.count(`SELECT count(*) FROM mail_outbox WHERE kind = 'security' AND priority = 0 AND "to" = 'studente@test.local'`); n != 1 {
		t.Errorf("righe outbox: %d", n)
	}

	val := func(tk string) resp {
		return f.do(http.MethodGet, "/api/auth/reset-password/"+tk+"/validate", "", "", "")
	}
	if r := val("xyz"); r.status != http.StatusBadRequest || string(r.body) != `{"valid":false,"reason":"format"}` {
		t.Errorf("formato: %d %s", r.status, r.body)
	}
	if r := val(strings.Repeat("0", 64)); r.status != http.StatusNotFound || string(r.body) != `{"valid":false,"reason":"not_found"}` {
		t.Errorf("inesistente: %d %s", r.status, r.body)
	}
	if r := val(token); r.status != http.StatusOK || !strings.HasPrefix(string(r.body), `{"valid":true,"expiresAt":"`) {
		t.Errorf("valido: %d %s", r.status, r.body)
	}
	if r := val(token + "/"); r.status != http.StatusNotFound && r.status != http.StatusOK {
		t.Errorf("barra finale: %d", r.status)
	}

	reset := func(body map[string]any) resp { return f.post("/api/auth/reset-password", "", body) }
	for _, c := range []struct {
		body map[string]any
		msg  string
	}{
		{map[string]any{}, msgResetTokenFormat},
		{map[string]any{"token": token}, msgResetPwdLength},
		{map[string]any{"token": token, "newPassword": "senzamaiuscole1"}, msgResetPwdPattern},
	} {
		r := reset(c.body)
		if r.status != http.StatusBadRequest || r.json(t)["error"] != c.msg || r.json(t)["code"] != nil {
			t.Errorf("%v: %d %s", c.body, r.status, r.body)
		}
	}
	expectError(t, reset(map[string]any{"token": strings.Repeat("0", 64), "newPassword": "NuovaPassword1"}), http.StatusBadRequest, "RESET_TOKEN_INVALID")
	old := f.token("docente@test.local")
	_ = old
	stuTok := f.token("rejected@test.local") // un'altra sessione, non toccata
	if r := reset(map[string]any{"token": token, "newPassword": "NuovaPassword1"}); r.status != http.StatusOK || string(r.body) != `{"ok":true}` {
		t.Fatalf("reset: %d %s", r.status, r.body)
	}
	u := f.user("studente")
	if u.TokenVersion != 1 || u.FailedLoginAttempts != 0 || u.LockedUntil != nil {
		t.Errorf("dopo il reset: tv=%d failed=%d locked=%v", u.TokenVersion, u.FailedLoginAttempts, u.LockedUntil)
	}
	if r := f.login("studente@test.local", "NuovaPassword1"); r.status != http.StatusOK {
		t.Errorf("login: %d %s", r.status, r.body)
	}
	if r := f.do(http.MethodGet, "/api/auth/me", stuTok, "", ""); r.status != http.StatusOK {
		t.Errorf("sessione di un altro utente revocata: %d", r.status)
	}
	expectError(t, reset(map[string]any{"token": token, "newPassword": "AltraPassword1"}), http.StatusBadRequest, "RESET_TOKEN_INVALID")
	if r := val(token); r.status != http.StatusBadRequest || string(r.body) != `{"valid":false,"reason":"used"}` {
		t.Errorf("usato: %d %s", r.status, r.body)
	}

	// Scadenza e utente disattivato.
	plain2 := bytes.Repeat([]byte{0x6b}, 32)
	f.rnd.pushBytes(plain2)
	forgot("disabled@test.local")
	tok2 := hex.EncodeToString(plain2)
	expectError(t, reset(map[string]any{"token": tok2, "newPassword": "NuovaPassword1"}), http.StatusBadRequest, "RESET_TOKEN_INVALID")
	plain3 := bytes.Repeat([]byte{0x7c}, 32)
	f.rnd.pushBytes(plain3)
	forgot("docente@test.local")
	f.clock.Advance(time.Hour + time.Second)
	if r := val(hex.EncodeToString(plain3)); string(r.body) != `{"valid":false,"reason":"expired"}` {
		t.Errorf("scaduto: %s", r.body)
	}
	expectError(t, reset(map[string]any{"token": hex.EncodeToString(plain3), "newPassword": "NuovaPassword1"}), http.StatusBadRequest, "RESET_TOKEN_INVALID")

	// Al massimo 3 token per utente nell'ultima ora (anche di primo accesso).
	before := tokens()
	for i := 0; i < 5; i++ {
		forgot("docente@test.local")
	}
	if n := tokens() - before; n != 3 {
		t.Errorf("token in un'ora: %d, attesi 3", n)
	}
}

// --- iCal e foto ----------------------------------------------------------------------

func TestIntegrazioneIcalToken(t *testing.T) {
	f := newFlowEnv(t)
	tok := f.token("docente@test.local")
	plain := bytes.Repeat([]byte{0x01}, 32)
	f.rnd.pushBytes(plain)
	r := f.do(http.MethodGet, "/api/auth/ical-token", tok, "", "")
	if r.status != http.StatusOK || string(r.body) != `{"token":"`+hex.EncodeToString(plain)+`","hasToken":true}` {
		t.Fatalf("primo GET: %d %s", r.status, r.body)
	}
	if h := f.user("docente").IcalTokenHash; h == nil || *h != sha256Hex(hex.EncodeToString(plain)) {
		t.Errorf("hash salvato: %v", h)
	}
	if r := f.do(http.MethodGet, "/api/auth/ical-token", tok, "", ""); string(r.body) != `{"token":null,"hasToken":true}` {
		t.Errorf("secondo GET: %s", r.body)
	}
	r = f.post("/api/auth/ical-token", tok, nil)
	var out struct{ Token string }
	_ = json.Unmarshal(r.body, &out)
	if r.status != http.StatusOK || len(out.Token) != 64 || *f.user("docente").IcalTokenHash != sha256Hex(out.Token) {
		t.Errorf("rigenerazione: %d %s", r.status, r.body)
	}
	expectError(t, f.do(http.MethodGet, "/api/auth/ical-token", "", "", ""), http.StatusUnauthorized, "")
}

func multipartPhoto(t *testing.T, field, name, contentType string, data []byte) (string, string) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	h := make(textproto.MIMEHeader)
	h.Set("Content-Disposition", `form-data; name="`+field+`"; filename="`+name+`"`)
	h.Set("Content-Type", contentType)
	p, err := mw.CreatePart(h)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = p.Write(data)
	_ = mw.Close()
	return buf.String(), mw.FormDataContentType()
}

func TestIntegrazioneFotoProfilo(t *testing.T) {
	f := newFlowEnv(t)
	tok := f.token("studente@test.local")
	up := func(field, name, ct string, data []byte) resp {
		body, mct := multipartPhoto(t, field, name, ct, data)
		return f.do(http.MethodPost, "/api/auth/me/photo", tok, mct, body)
	}
	expectError(t, up("altro", "a.png", "image/png", []byte("x")), http.StatusBadRequest, "")
	expectError(t, up("file", "a.gif", "image/gif", []byte("x")), http.StatusBadRequest, "")
	expectError(t, up("file", "a.html", "image/png", []byte("x")), http.StatusBadRequest, "")
	expectError(t, up("file", "a.png", "image/png", make([]byte, maxPhotoBytes+1)), http.StatusRequestEntityTooLarge, "")

	r := up("file", "foto.JPEG", "image/jpeg", []byte("jpeg"))
	if r.status != http.StatusOK {
		t.Fatalf("upload: %d %s", r.status, r.body)
	}
	url1 := r.json(t)["profilePhotoUrl"].(string)
	if !strings.HasPrefix(url1, "/storage/user-") || !strings.HasSuffix(url1, ".jpg") {
		t.Errorf("url: %s", url1)
	}
	f.clock.Advance(time.Second)
	r = up("file", "foto.png", "image/png", []byte("png"))
	url2 := r.json(t)["profilePhotoUrl"].(string)
	if url2 == url1 || len(f.photos.removed) != 1 || f.photos.removed[0] != url1 {
		t.Errorf("sostituzione: %s, rimosse %v", url2, f.photos.removed)
	}
	r = f.do(http.MethodDelete, "/api/auth/me/photo", tok, "", "")
	if r.status != http.StatusOK || r.json(t)["user"].(map[string]any)["profilePhotoUrl"] != nil || len(f.photos.removed) != 2 {
		t.Errorf("rimozione: %d %s", r.status, r.body)
	}
}

// --- OAuth ------------------------------------------------------------------------------

// oauthClient segue il giro di redirect fra Cadenza e il provider finto,
// con i cookie, e restituisce l'ultima Location (verso il frontend).
func (f *flowEnv) oauthLogin(provider string) string {
	f.t.Helper()
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	next := f.srv.URL + "/api/auth/" + provider
	for i := 0; i < 5; i++ {
		res, err := c.Get(next)
		if err != nil {
			f.t.Fatal(err)
		}
		_ = res.Body.Close()
		if res.StatusCode != http.StatusFound {
			f.t.Fatalf("%s: stato %d", next, res.StatusCode)
		}
		next = res.Header.Get("Location")
		if !strings.HasPrefix(next, f.srv.URL+"/api/") && !strings.HasPrefix(next, f.idp.srv.URL) {
			return next
		}
	}
	f.t.Fatal("troppi redirect")
	return ""
}

// oauthToken estrae token e needsProfile dal redirect di successo.
func (f *flowEnv) oauthToken(loc string) (auth.Claims, string) {
	f.t.Helper()
	prefix := f.srv.URL + "/oauth-callback.html#token="
	if !strings.HasPrefix(loc, prefix) {
		f.t.Fatalf("redirect inatteso: %s", loc)
	}
	tok, needs, _ := strings.Cut(strings.TrimPrefix(loc, prefix), "&needsProfile=")
	c, err := f.auth.Verify(tok)
	if err != nil {
		f.t.Fatal(err)
	}
	return c, needs
}

func (f *flowEnv) enableOAuth(extra string) {
	f.t.Helper()
	g, err := f.key.Encrypt("segreto-google")
	if err != nil {
		f.t.Fatal(err)
	}
	m, _ := f.key.Encrypt("segreto-microsoft")
	f.idp.secrets["client-google"] = "segreto-google"
	f.idp.secrets["client-ms"] = "segreto-microsoft"
	f.exec(`INSERT INTO oauth_settings (id, "googleEnabled", "googleClientId", "googleClientSecretEncrypted",
		"microsoftEnabled", "microsoftClientId", "microsoftClientSecretEncrypted", "createdAt", "updatedAt")
		VALUES (1, true, 'client-google', $1, true, 'client-ms', $2, now(), now())`, g, m)
	if extra != "" {
		f.exec(extra)
	}
}

// TestIntegrazioneOAuthProviders: GET /api/auth/providers dice al login
// quali pulsanti mostrare, con la stessa regola dell'avvio del flusso.
func TestIntegrazioneOAuthProviders(t *testing.T) {
	f := newFlowEnv(t)
	get := func() string {
		t.Helper()
		res, err := http.Get(f.srv.URL + "/api/auth/providers")
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = res.Body.Close() }()
		body, _ := io.ReadAll(res.Body)
		if res.StatusCode != http.StatusOK || res.Header.Get("Cache-Control") != "no-store" {
			t.Fatalf("stato %d, Cache-Control %q", res.StatusCode, res.Header.Get("Cache-Control"))
		}
		return strings.TrimSpace(string(body))
	}
	if got := get(); got != `{"google":false,"microsoft":false,"portal":false}` {
		t.Errorf("senza configurazione: %s", got)
	}
	f.enableOAuth("")
	if got := get(); got != `{"google":true,"microsoft":true,"portal":false}` {
		t.Errorf("entrambi attivi: %s", got)
	}
	// Spento o senza client ID: il pulsante sparisce.
	f.exec(`UPDATE oauth_settings SET "microsoftEnabled" = false, "googleClientId" = ''`)
	if got := get(); got != `{"google":false,"microsoft":false,"portal":false}` {
		t.Errorf("spenti: %s", got)
	}
}

func TestIntegrazioneOAuthGoogle(t *testing.T) {
	f := newFlowEnv(t)
	if loc := f.oauthLogin("google"); loc != f.srv.URL+"/auth/oauth-unavailable?provider=google" {
		t.Fatalf("senza configurazione: %s", loc)
	}
	f.enableOAuth("")

	// Primo accesso: utente nuovo, studente in attesa, profilo da completare.
	f.idp.next = idpUser{sub: "g-nuovo", email: "Nuovo.Utente@Test.Local", given: "Nuovo", family: ""}
	c, needs := f.oauthToken(f.oauthLogin("google"))
	if needs != "true" || c.Role != "studente" {
		t.Errorf("primo accesso: %+v needsProfile=%s", c, needs)
	}
	q := f.idp.lastAuthorize
	if q.Get("redirect_uri") != f.srv.URL+"/api/auth/google/callback" || q.Get("client_id") != "client-google" ||
		q.Get("scope") != "openid profile email" {
		t.Errorf("autorizzazione: %v", q)
	}
	var email, last, status, groups string
	var gid *string
	var lastLogin *time.Time
	if err := f.pool.QueryRow(context.Background(), `SELECT email, "lastName", status::text, "m365Groups"::text, "googleId", "lastLogin"
		FROM users WHERE id = $1`, c.UserID).Scan(&email, &last, &status, &groups, &gid, &lastLogin); err != nil {
		t.Fatal(err)
	}
	if email != "nuovo.utente@test.local" || last != "Google" || status != "pending" || groups != "[]" || *gid != "g-nuovo" || lastLogin == nil {
		t.Errorf("utente creato: %s %s %s %s %v", email, last, status, groups, gid)
	}
	// Secondo accesso: stesso utente.
	c2, _ := f.oauthToken(f.oauthLogin("google"))
	if c2.UserID != c.UserID {
		t.Errorf("secondo accesso: utente %d, atteso %d", c2.UserID, c.UserID)
	}

	// Collegamento a un utente locale con la stessa email.
	f.idp.next = idpUser{sub: "g-stud", email: "STUDENTE@test.local"}
	c3, needs := f.oauthToken(f.oauthLogin("google"))
	if c3.UserID != int64(f.ids["studente"]) || needs != "false" || deref(f.user("studente").GoogleId) != "g-stud" {
		t.Errorf("collegamento: %+v %s", c3, needs)
	}

	// Utente disattivato: nessun token.
	f.idp.next = idpUser{sub: "g-dis", email: "disabled@test.local"}
	if loc := f.oauthLogin("google"); loc != f.srv.URL+"/login?error=oauth_failed" {
		t.Errorf("disattivato: %s", loc)
	}

	// Dominio non ammesso.
	f.exec(`UPDATE oauth_settings SET "allowedEmailDomains" = 'conservatorio.it, @Altro.IT'`)
	f.idp.next = idpUser{sub: "g-x", email: "x@esterno.com"}
	if loc := f.oauthLogin("google"); loc != f.srv.URL+"/login?error=oauth_domain_not_allowed&domain=esterno.com" {
		t.Errorf("dominio: %s", loc)
	}
	f.idp.next = idpUser{sub: "g-y", email: "y@altro.it"}
	if _, needs := f.oauthToken(f.oauthLogin("google")); needs != "true" {
		t.Error("dominio ammesso rifiutato")
	}

	// Nonce diverso: id_token rifiutato.
	f.idp.badNonce = true
	if loc := f.oauthLogin("google"); loc != f.srv.URL+"/login?error=oauth_failed" {
		t.Errorf("nonce: %s", loc)
	}
	f.idp.badNonce = false

	// Callback senza il cookie di flusso (login CSRF) o con un altro state.
	for _, path := range []string{"/api/auth/google/callback?code=x&state=y", "/api/auth/google/callback?error=access_denied"} {
		res, err := (&http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}).Get(f.srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		if loc := res.Header.Get("Location"); loc != f.srv.URL+"/login?error=oauth_failed" {
			t.Errorf("%s: %s", path, loc)
		}
	}

	// Secret cifrato con un'altra chiave: provider non configurato.
	otherKey, _ := settingscrypt.DeriveKey([]byte("un'altra chiave"))
	foreign, _ := otherKey.Encrypt("segreto-google")
	f.exec(`UPDATE oauth_settings SET "googleClientSecretEncrypted" = $1`, foreign)
	if loc := f.oauthLogin("google"); loc != f.srv.URL+"/auth/oauth-unavailable?provider=google" {
		t.Errorf("secret illeggibile: %s", loc)
	}
}

// TestIntegrazioneOAuthRuoliDaiGruppi è la fase 3 dell'ADR-001: oltre al ruolo
// base, un gruppo SSO dà ruoli configurabili. Quelli dati dal gruppo si
// riallineano a ogni accesso; quelli dell'amministratore non si toccano.
func TestIntegrazioneOAuthRuoliDaiGruppi(t *testing.T) {
	f := newFlowEnv(t)
	f.enableOAuth(`UPDATE oauth_settings SET "groupGateEnabled" = true, "groupDocenti" = 'Corpo Docente',
		"microsoftTenant" = '` + f.idp.tid + `'`)
	f.exec(`INSERT INTO access_group_roles ("groupName", "roleId") SELECT 'segreteria amministrativa', id FROM access_roles WHERE key = 'segreteria'`)

	roles := func() map[string]string {
		rows, err := f.pool.Query(context.Background(), `SELECT r.key, ur.source FROM access_user_roles ur
			JOIN access_roles r ON r.id = ur."roleId" WHERE ur."userId" = $1`, f.ids["docente"])
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		out := map[string]string{}
		for rows.Next() {
			var k, src string
			if err := rows.Scan(&k, &src); err != nil {
				t.Fatal(err)
			}
			out[k] = src
		}
		return out
	}
	login := func(sub string, groups []string) {
		t.Helper()
		f.idp.next = idpUser{sub: sub}
		f.graph.users["at-"+sub] = oauth.GraphUser{ID: "oid-" + sub, Mail: "docente@test.local"}
		f.graph.groups["at-"+sub] = groups
		f.oauthToken(f.oauthLogin("microsoft"))
	}

	// Il gruppo (con maiuscole e spazi diversi) dà il ruolo, marcato sso.
	login("sub-a", []string{"Corpo Docente", " Segreteria Amministrativa "})
	if got := roles(); len(got) != 1 || got["segreteria"] != "sso" {
		t.Fatalf("dopo l'accesso con il gruppo: %v", got)
	}
	if u := f.user("docente"); u.Role != "docente" {
		t.Errorf("il ruolo base non cambia: %s", u.Role)
	}

	// Un ruolo dato a mano resta anche se il gruppo non c'è più.
	f.exec(`INSERT INTO access_user_roles ("userId", "roleId") SELECT $1, id FROM access_roles WHERE key = 'delegato'`, f.ids["docente"])
	login("sub-b", []string{"Corpo Docente"})
	got := roles()
	if _, ok := got["segreteria"]; ok || got["delegato"] != "manual" {
		t.Fatalf("senza il gruppo: %v (il ruolo sso va tolto, quello manuale resta)", got)
	}

	// Graph irraggiungibile: i gruppi non si leggono, i ruoli non si toccano.
	f.exec(`INSERT INTO access_user_roles ("userId", "roleId", source) SELECT $1, id, 'sso' FROM access_roles WHERE key = 'segreteria'`, f.ids["docente"])
	f.graph.fail = true
	login("sub-c", nil)
	if got := roles(); got["segreteria"] != "sso" || got["delegato"] != "manual" {
		t.Fatalf("senza Graph i ruoli non devono cambiare: %v", got)
	}
}

func TestIntegrazioneOAuthMicrosoftGruppi(t *testing.T) {
	f := newFlowEnv(t)
	// Tenant dell'istituto (GUID): l'email del profilo è affidabile.
	f.enableOAuth(`UPDATE oauth_settings SET "groupGateEnabled" = true, "groupDocenti" = 'Corpo Docente',
		"microsoftTenant" = '` + f.idp.tid + `'`)

	// Primo accesso con gruppo noto: docente approvato, istantanea dei gruppi.
	f.idp.next = idpUser{sub: "ms-sub-1"}
	f.graph.users["at-ms-sub-1"] = oauth.GraphUser{ID: "oid-1", Mail: "", UserPrincipalName: "Prof.Verdi@Conservatorio.IT", GivenName: "Paolo", Surname: "Verdi"}
	f.graph.groups["at-ms-sub-1"] = []string{"corpo docente", "<altro> & c"}
	c, needs := f.oauthToken(f.oauthLogin("microsoft"))
	if c.Role != "docente" || needs != "true" {
		t.Errorf("primo accesso: %+v %s", c, needs)
	}
	q := f.idp.lastAuthorize
	if q.Get("scope") != "openid profile email User.Read GroupMember.Read.All" || q.Get("redirect_uri") != f.srv.URL+"/api/auth/microsoft/callback" {
		t.Errorf("autorizzazione: %v", q)
	}
	var email, status, groups string
	var mid *string
	if err := f.pool.QueryRow(context.Background(), `SELECT email, status::text, "m365Groups"::text, "microsoftId" FROM users WHERE id = $1`, c.UserID).
		Scan(&email, &status, &groups, &mid); err != nil {
		t.Fatal(err)
	}
	if email != "prof.verdi@conservatorio.it" || status != "approved" || groups != `["corpo docente","<altro> & c"]` || *mid != "oid-1" {
		t.Errorf("utente: %s %s %s %v", email, status, groups, mid)
	}

	// Utente esistente in attesa: ruolo allineato e approvato.
	f.idp.next = idpUser{sub: "ms-sub-2"}
	f.graph.users["at-ms-sub-2"] = oauth.GraphUser{ID: "oid-2", Mail: "PENDING@test.local"}
	f.graph.groups["at-ms-sub-2"] = []string{"direzione"}
	c, _ = f.oauthToken(f.oauthLogin("microsoft"))
	u := f.user("pending")
	if c.UserID != int64(f.ids["pending"]) || u.Role != "admin" || u.Status != "approved" || string(u.M365Groups) != `["direzione"]` {
		t.Errorf("allineamento: %+v ruolo=%s stato=%s gruppi=%s", c, u.Role, u.Status, u.M365Groups)
	}

	// Docente in attesa nel gruppo dei docenti: il ruolo non cambia, ma la
	// regola lo riconosce e lo approva.
	f.idp.next = idpUser{sub: "ms-sub-4"}
	f.graph.users["at-ms-sub-4"] = oauth.GraphUser{ID: "oid-4", Mail: "pendingdoc@test.local"}
	f.graph.groups["at-ms-sub-4"] = []string{"Corpo Docente"}
	c, _ = f.oauthToken(f.oauthLogin("microsoft"))
	u = f.user("pendingDoc")
	if c.UserID != int64(f.ids["pendingDoc"]) || u.Role != "docente" || u.Status != "approved" {
		t.Errorf("docente in attesa: %+v ruolo=%s stato=%s", c, u.Role, u.Status)
	}

	// Graph irraggiungibile: accesso senza gate (ruolo e gruppi invariati).
	f.graph.fail = true
	f.idp.next = idpUser{sub: "ms-sub-3"}
	f.graph.users["at-ms-sub-3"] = oauth.GraphUser{ID: "oid-3", Mail: "docente@test.local"}
	c, _ = f.oauthToken(f.oauthLogin("microsoft"))
	u = f.user("docente")
	if c.UserID != int64(f.ids["docente"]) || u.Role != "docente" || string(u.M365Groups) != "[]" || deref(u.MicrosoftId) != "oid-3" {
		t.Errorf("senza Graph: ruolo=%s gruppi=%s mid=%v", u.Role, u.M365Groups, u.MicrosoftId)
	}

	// Tenant configurato come GUID diverso da quello del token: rifiutato.
	f.exec(`UPDATE oauth_settings SET "microsoftTenant" = '99999999-2222-3333-4444-555555555555'`)
	f.idp.next = idpUser{sub: "ms-sub-1"}
	if loc := f.oauthLogin("microsoft"); loc != f.srv.URL+"/login?error=oauth_failed" {
		t.Errorf("tenant diverso: %s", loc)
	}
}

// TestIntegrazioneOAuthEmailNonAffidabile: nOAuth (9b5728a della 1.x). Con
// un'authority Microsoft multi-tenant o un'email Google dichiarata non
// verificata l'email non collega né crea account: entra solo chi è già
// collegato all'ID del provider.
func TestIntegrazioneOAuthEmailNonAffidabile(t *testing.T) {
	f := newFlowEnv(t)
	f.enableOAuth("") // microsoftTenant assente → common
	untrusted := f.srv.URL + "/login?error=oauth_email_untrusted"
	users := f.count(`SELECT count(*)::int FROM users`)

	// Google, email non verificata: niente collegamento né creazione.
	for _, v := range []any{false, "false"} {
		f.idp.next = idpUser{sub: "g-docente", email: "docente@test.local", verified: v}
		if loc := f.oauthLogin("google"); loc != untrusted {
			t.Errorf("Google non verificata (%v): %s", v, loc)
		}
	}
	f.idp.next = idpUser{sub: "g-nuovo", email: "nuovo@test.local", verified: false}
	if loc := f.oauthLogin("google"); loc != untrusted {
		t.Errorf("Google non verificata, utente nuovo: %s", loc)
	}
	if f.user("docente").GoogleId != nil || f.count(`SELECT count(*)::int FROM users`) != users {
		t.Error("email non verificata: account collegato o creato")
	}
	// Già collegato per ID: entra anche con l'email non verificata.
	f.idp.next = idpUser{sub: "g-1", email: "altra@test.local", verified: false}
	if c, _ := f.oauthToken(f.oauthLogin("google")); c.UserID != int64(f.ids["oauth"]) {
		t.Errorf("collegato per ID: utente %d", c.UserID)
	}
	// Verificata: collegamento per email.
	f.idp.next = idpUser{sub: "g-docente", email: "docente@test.local", verified: true}
	if c, _ := f.oauthToken(f.oauthLogin("google")); c.UserID != int64(f.ids["docente"]) {
		t.Errorf("Google verificata: utente %d", c.UserID)
	}

	// Microsoft multi-tenant (common, organizations, consumers).
	for _, tenant := range []string{"", "organizations"} {
		if tenant != "" {
			f.exec(`UPDATE oauth_settings SET "microsoftTenant" = $1`, tenant)
		}
		f.idp.next = idpUser{sub: "ms-x"}
		f.graph.users["at-ms-x"] = oauth.GraphUser{ID: "oid-x", Mail: "studente@test.local"}
		if loc := f.oauthLogin("microsoft"); loc != untrusted {
			t.Errorf("Microsoft %q, collegamento per email: %s", tenant, loc)
		}
	}
	f.exec(`UPDATE oauth_settings SET "microsoftTenant" = NULL`)
	f.idp.next = idpUser{sub: "ms-y"}
	f.graph.users["at-ms-y"] = oauth.GraphUser{ID: "oid-y", Mail: "sconosciuto@test.local"}
	if loc := f.oauthLogin("microsoft"); loc != untrusted {
		t.Errorf("Microsoft multi-tenant, utente nuovo: %s", loc)
	}
	if f.user("studente").MicrosoftId != nil || f.count(`SELECT count(*)::int FROM users`) != users {
		t.Error("multi-tenant: account collegato o creato")
	}
	// Già collegato all'ID Microsoft: entra.
	f.exec(`UPDATE users SET "microsoftId" = 'oid-x' WHERE id = $1`, f.ids["studente"])
	f.idp.next = idpUser{sub: "ms-x"}
	if c, _ := f.oauthToken(f.oauthLogin("microsoft")); c.UserID != int64(f.ids["studente"]) {
		t.Errorf("Microsoft collegato per ID: utente %d", c.UserID)
	}
}

// TestIntegrazioneOAuthDueFattori: chi ha la 2FA attiva la completa anche
// dopo Google/Microsoft (9b5728a della 1.x).
func TestIntegrazioneOAuthDueFattori(t *testing.T) {
	f := newFlowEnv(t)
	f.enableOAuth("")
	f.exec(`UPDATE users SET "googleId" = 'g-twofa' WHERE id = $1`, f.ids["twofa"])
	f.idp.next = idpUser{sub: "g-twofa", email: "mario.rossi@test.local"}
	lastLogin := f.user("twofa").LastLogin

	loc := f.oauthLogin("google")
	prefix := f.srv.URL + "/oauth-callback.html#"
	if !strings.HasPrefix(loc, prefix) {
		t.Fatalf("redirect: %s", loc)
	}
	frag, err := url.ParseQuery(strings.TrimPrefix(loc, prefix))
	if err != nil {
		t.Fatal(err)
	}
	if frag.Get("twoFa") != "1" || frag.Get("sentTo") != "mar********@test.local" || frag.Get("expiresInMinutes") != "10" || frag.Has("token") {
		t.Errorf("frammento: %v", frag)
	}
	if !strings.Contains(loc, "sentTo=mar********%40test.local&expiresInMinutes=10") || !strings.Contains(loc, "#twoFa=1&tempToken=") {
		t.Errorf("codifica come URLSearchParams: %s", loc)
	}
	c, err := f.auth.VerifyPre2FA(frag.Get("tempToken"))
	if err != nil || c.UserID != int64(f.ids["twofa"]) {
		t.Errorf("tempToken: %+v %v", c, err)
	}
	if f.lastMail().To != "mario.rossi@test.local" || f.user("twofa").TwoFaChallenge == nil {
		t.Error("codice non inviato")
	}
	if l := f.user("twofa").LastLogin; (l == nil) != (lastLogin == nil) || (l != nil && !l.Equal(*lastLogin)) {
		t.Error("sessione avviata prima della 2FA")
	}

	// Mail del codice non partita: nessun tempToken.
	f.sender.fail = true
	if loc := f.oauthLogin("google"); loc != f.srv.URL+"/login?error=twofa_send_failed" {
		t.Errorf("invio fallito: %s", loc)
	}
}

// TestIntegrazioneOAuthUltimoAdmin: il riallineamento del ruolo dai gruppi
// M365 non toglie l'ultimo admin attivo e approvato (1d995a2 della 1.x).
func TestIntegrazioneOAuthUltimoAdmin(t *testing.T) {
	f := newFlowEnv(t)
	f.enableOAuth(`UPDATE oauth_settings SET "groupGateEnabled" = true, "groupDocenti" = 'Corpo Docente',
		"microsoftTenant" = '` + f.idp.tid + `'`)
	f.exec(`UPDATE users SET "microsoftId" = 'oid-admin' WHERE id = $1`, f.ids["admin"])
	f.idp.next = idpUser{sub: "ms-admin"}
	f.graph.users["at-ms-admin"] = oauth.GraphUser{ID: "oid-admin", Mail: "admin@test.local"}
	f.graph.groups["at-ms-admin"] = []string{"Corpo Docente"}

	c, _ := f.oauthToken(f.oauthLogin("microsoft"))
	u := f.user("admin")
	if c.UserID != int64(f.ids["admin"]) || u.Role != "admin" || string(u.M365Groups) != `["corpo docente"]` {
		t.Errorf("ultimo admin: ruolo %s, gruppi %s", u.Role, u.M365Groups)
	}

	// Con un altro admin attivo e approvato il ruolo si allinea.
	f.exec(`UPDATE users SET role = 'admin' WHERE id = $1`, f.ids["docente"])
	f.oauthToken(f.oauthLogin("microsoft"))
	if u := f.user("admin"); u.Role != "docente" {
		t.Errorf("con un altro admin: ruolo %s", u.Role)
	}
}

// TestIntegrazioneOAuthRedirectURI: callback assoluto da oauth_settings e
// cookie legato all'host.
func TestIntegrazioneOAuthRedirectURI(t *testing.T) {
	f := newFlowEnv(t)
	f.enableOAuth(`UPDATE oauth_settings SET "googleCallbackUrl" = 'https://aule.example.it/api/auth/google/callback'`)
	res, err := (&http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}).Get(f.srv.URL + "/api/auth/google")
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	u, err := url.Parse(res.Header.Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	if u.Query().Get("redirect_uri") != "https://aule.example.it/api/auth/google/callback" {
		t.Errorf("redirect_uri: %s", u.Query().Get("redirect_uri"))
	}
	var cookie *http.Cookie
	for _, c := range res.Cookies() {
		if c.Name == flowCookie {
			cookie = c
		}
	}
	if cookie == nil || !cookie.HttpOnly || cookie.Path != flowPath || cookie.SameSite != http.SameSiteLaxMode || cookie.MaxAge != 600 {
		t.Fatalf("cookie di flusso: %+v", cookie)
	}
	if strings.Contains(cookie.Value, u.Query().Get("state")) {
		t.Error("state in chiaro nel cookie")
	}
	if !errors.Is(oauth.ErrBadFlow, oauth.ErrBadFlow) {
		t.Fatal("sentinella")
	}
}
