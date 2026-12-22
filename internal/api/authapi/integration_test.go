package authapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/reqctx"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/testpg"
)

const testPassword = "Password1!"

var secretKeys = []string{"passwordHash", "twoFaSecretEncrypted", "twoFaChallenge", "twoFaRecoveryCodes", "botBindingChallenge"}

// fakeClock è un orologio regolabile condiviso da handler e token.
type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

// recordingSender registra le mail; se fail è impostato restituisce errore.
type recordingSender struct {
	mu   sync.Mutex
	sent []SecurityEmail
	fail bool
	next CodeSender // se impostato, inoltra (es. OutboxSender)
}

func (s *recordingSender) SendSecurityEmail(ctx context.Context, msg SecurityEmail) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fail {
		return errors.New("smtp giù")
	}
	s.sent = append(s.sent, msg)
	if s.next != nil {
		return s.next.SendSecurityEmail(ctx, msg)
	}
	return nil
}

// env è un server di prova sul database di un istituto reale.
type env struct {
	t      *testing.T
	pool   *pgxpool.Pool
	srv    *httptest.Server
	clock  *fakeClock
	auth   *auth.Service
	sender *recordingSender
	ids    map[string]int32
}

// tenantMiddleware fa la parte del middleware di composizione del core:
// mette la connessione all'istituto nel contesto.
func tenantMiddleware(pool *pgxpool.Pool, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(reqctx.WithTenantDB(r.Context(), pool)))
	})
}

// userStore è lo UserStore di prova per auth.Authenticate, sullo stesso DB.
func userStore(pool *pgxpool.Pool) auth.UserStore {
	return auth.UserStoreFunc(func(ctx context.Context, id int64) (*auth.User, error) {
		u, err := tenantdb.New(pool).GetUserByID(ctx, int32(id))
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, auth.ErrUserNotFound
		}
		if err != nil {
			return nil, err
		}
		au := authUser(u)
		au.TwoFAActivatedAt = u.TwoFaActivatedAt
		au.CreatedAt = u.CreatedAt
		// Come authstore.Store: i permessi dei ruoli assegnati.
		perms, err := tenantdb.New(pool).AccessPermsForUser(ctx, int32(id))
		if err != nil {
			return nil, err
		}
		au.Perms = perms
		if u.Matricola != nil {
			au.Matricola = *u.Matricola
		}
		if u.CourseId != nil {
			c := int64(*u.CourseId)
			au.CourseID = &c
		}
		return &au, nil
	})
}

func newEnv(t *testing.T, cfg Config) *env {
	t.Helper()
	pool := testpg.TenantDB(t)
	clock := &fakeClock{t: time.Now().UTC().Truncate(time.Second)}
	svc, err := auth.New(auth.Config{Secret: []byte("segreto-di-test"), TwoFAGraceDays: auth.DefaultTwoFAGraceDays, Now: clock.Now})
	if err != nil {
		t.Fatal(err)
	}
	e := &env{t: t, pool: pool, clock: clock, auth: svc, ids: map[string]int32{}}
	e.sender = &recordingSender{next: OutboxSender{Now: clock.Now}}
	mux := http.NewServeMux()
	Register(mux, Deps{
		Auth:        svc,
		Now:         clock.Now,
		RequireAuth: svc.Authenticate(userStore(pool)),
		Codes:       e.sender,
		Config:      cfg,
	})
	e.srv = httptest.NewServer(tenantMiddleware(pool, mux))
	t.Cleanup(e.srv.Close)
	e.seed()
	return e
}

func (e *env) exec(sql string, args ...any) {
	e.t.Helper()
	if _, err := e.pool.Exec(context.Background(), sql, args...); err != nil {
		e.t.Fatalf("%s: %v", sql, err)
	}
}

// seed crea corsi e utenti nei vari stati.
func (e *env) seed() {
	e.t.Helper()
	ctx := context.Background()
	hash, err := auth.HashPassword(testPassword, 4)
	if err != nil {
		e.t.Fatal(err)
	}
	e.exec(`INSERT INTO courses (id, code, name, "isActive", "createdAt", "updatedAt") VALUES
		(1, 'PIA', 'Pianoforte', true, now(), now()),
		(2, 'OLD', 'Corso spento', false, now(), now())`)
	e.exec(`INSERT INTO courses (id, code, name, levels, "isActive", "createdAt", "updatedAt", "deletedAt") VALUES
		(3, 'DEL', 'Corso cancellato', '["master"]', true, now(), now(), now())`)
	users := []struct {
		key, email, role, status string
		matricola                *string
		course                   *int32
		hash                     *string
		active                   bool
		google                   *string
		twoFA                    bool
		deleted                  bool
	}{
		{key: "studente", email: "studente@test.local", role: "studente", status: "approved", matricola: ptr("STU001"), course: ptr(int32(1)), hash: &hash, active: true},
		{key: "docente", email: "docente@test.local", role: "docente", status: "approved", course: ptr(int32(1)), hash: &hash, active: true},
		{key: "admin", email: "admin@test.local", role: "admin", status: "approved", hash: &hash, active: true},
		{key: "pending", email: "pending@test.local", role: "studente", status: "pending", hash: &hash, active: true},
		{key: "pendingDoc", email: "pendingdoc@test.local", role: "docente", status: "pending", hash: &hash, active: true},
		{key: "rejected", email: "rejected@test.local", role: "studente", status: "rejected", hash: &hash, active: true},
		{key: "disabled", email: "disabled@test.local", role: "studente", status: "approved", hash: &hash, active: false},
		{key: "oauth", email: "oauth@test.local", role: "studente", status: "approved", google: ptr("g-1"), active: true},
		{key: "nopass", email: "nopass@test.local", role: "studente", status: "approved", active: true},
		{key: "twofa", email: "mario.rossi@test.local", role: "docente", status: "approved", hash: &hash, active: true, twoFA: true},
		{key: "cancellato", email: "cancellato@test.local", role: "studente", status: "approved", matricola: ptr("DEL001"), hash: &hash, active: true, deleted: true},
		{key: "nocourse", email: "nocourse@test.local", role: "docente", status: "approved", course: ptr(int32(3)), hash: &hash, active: true},
	}
	for _, u := range users {
		var deletedAt *time.Time
		if u.deleted {
			now := time.Now()
			deletedAt = &now
		}
		var id int32
		err := e.pool.QueryRow(ctx, `INSERT INTO users (email, "passwordHash", "firstName", "lastName", role, status,
			matricola, "courseId", "isActive", "googleId", "twoFaEnabled",
			"twoFaSecretEncrypted", "twoFaRecoveryCodes", "botBindingChallenge", "createdAt", "updatedAt", "deletedAt")
			VALUES ($1, $2, 'Mario', 'Rossi', $3, $4, $5, $6, $7, $8, $9,
			'segreto-totp', '["hash-recovery"]', '{"tokenHash":"segreto-bot"}', now(), now(), $10) RETURNING id`,
			u.email, u.hash, u.role, u.status, u.matricola, u.course, u.active, u.google, u.twoFA, deletedAt).Scan(&id)
		if err != nil {
			e.t.Fatalf("seed %s: %v", u.key, err)
		}
		e.ids[u.key] = id
	}
}

func (e *env) user(key string) tenantdb.User {
	e.t.Helper()
	u, err := tenantdb.New(e.pool).GetUserByID(context.Background(), e.ids[key])
	if err != nil {
		e.t.Fatal(err)
	}
	return u
}

// resp è una risposta già letta.
type resp struct {
	status int
	header http.Header
	body   []byte
}

func (r resp) json(t *testing.T) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(r.body, &m); err != nil {
		t.Fatalf("risposta non JSON (%d): %s", r.status, r.body)
	}
	return m
}

func (e *env) do(method, path, token, contentType string, body string) resp {
	e.t.Helper()
	var rd io.Reader
	if body != "" {
		rd = strings.NewReader(body)
	}
	req, err := http.NewRequest(method, e.srv.URL+path, rd)
	if err != nil {
		e.t.Fatal(err)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := e.srv.Client().Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer res.Body.Close()
	data, _ := io.ReadAll(res.Body)
	return resp{status: res.StatusCode, header: res.Header, body: data}
}

func (e *env) post(path, token string, body any) resp {
	e.t.Helper()
	data, _ := json.Marshal(body)
	return e.do(http.MethodPost, path, token, "application/json", string(data))
}

func (e *env) login(email, password string) resp {
	e.t.Helper()
	return e.post("/api/auth/login", "", map[string]any{"email": email, "password": password})
}

func (e *env) token(email string) string {
	e.t.Helper()
	r := e.login(email, testPassword)
	if r.status != http.StatusOK {
		e.t.Fatalf("login %s: %d %s", email, r.status, r.body)
	}
	return r.json(e.t)["token"].(string)
}

func expectError(t *testing.T, r resp, status int, code string) map[string]any {
	t.Helper()
	if r.status != status {
		t.Fatalf("status = %d, atteso %d: %s", r.status, status, r.body)
	}
	m := r.json(t)
	if msg, _ := m["error"].(string); msg == "" {
		t.Errorf("manca il campo error: %s", r.body)
	}
	got, _ := m["code"].(string)
	if got != code {
		t.Errorf("code = %q, atteso %q: %s", got, code, r.body)
	}
	return m
}

// expectNoSecrets verifica che nessun segreto compaia nella risposta,
// né come chiave né come valore.
func expectNoSecrets(t *testing.T, r resp) {
	t.Helper()
	for _, k := range secretKeys {
		if bytes.Contains(r.body, []byte(`"`+k+`"`)) {
			t.Errorf("segreto %q esposto: %s", k, r.body)
		}
	}
	for _, v := range []string{"segreto-totp", "hash-recovery", "segreto-bot", "$2a$"} {
		if bytes.Contains(r.body, []byte(v)) {
			t.Errorf("valore segreto %q esposto", v)
		}
	}
}

func userJSON(t *testing.T, r resp) []byte {
	t.Helper()
	var m map[string]json.RawMessage
	if err := json.Unmarshal(r.body, &m); err != nil {
		t.Fatal(err)
	}
	return m["user"]
}

// --- login --------------------------------------------------------------------

func TestIntegrazioneLoginRiuscito(t *testing.T) {
	e := newEnv(t, Config{})
	shape := loadNodeShape(t)
	r := e.login("studente@test.local", testPassword)
	if r.status != http.StatusOK {
		t.Fatalf("status %d: %s", r.status, r.body)
	}
	if ct := r.header.Get("Content-Type"); ct != "application/json; charset=utf-8" {
		t.Errorf("Content-Type = %q", ct)
	}
	if got := orderedKeys(t, r.body); !reflect.DeepEqual(got, shape.LoginKeys) {
		t.Errorf("chiavi = %v, attese %v", got, shape.LoginKeys)
	}
	// Chiavi, ordine e tipi identici alla risposta della 1.x per lo stesso utente.
	if got := jsTypes(t, userJSON(t, r)); !reflect.DeepEqual(got, shape.LoginUser) {
		t.Errorf("utente:\n got  %v\n want %v", got, shape.LoginUser)
	}
	expectNoSecrets(t, r)

	m := r.json(t)
	claims, err := e.auth.Verify(m["token"].(string))
	if err != nil {
		t.Fatal(err)
	}
	if claims.UserID != int64(e.ids["studente"]) || claims.TokenVersion != 0 || claims.Role != "studente" || claims.IsPre2FA() {
		t.Errorf("claims = %+v", claims)
	}
	u := e.user("studente")
	if u.LastLogin == nil || !u.LastLogin.Equal(e.clock.Now()) {
		t.Errorf("lastLogin = %v, atteso %v", u.LastLogin, e.clock.Now())
	}
	user := m["user"].(map[string]any)
	if user["lastLogin"] != e.clock.Now().UTC().Format("2006-01-02T15:04:05.000Z") {
		t.Errorf("lastLogin nella risposta = %v", user["lastLogin"])
	}
}

// Anche il corpo form-urlencoded funziona, come con express.urlencoded.
func TestIntegrazioneLoginForm(t *testing.T) {
	e := newEnv(t, Config{})
	form := url.Values{"email": {"docente@test.local"}, "password": {testPassword}}.Encode()
	r := e.do(http.MethodPost, "/api/auth/login", "", "application/x-www-form-urlencoded", form)
	if r.status != http.StatusOK {
		t.Fatalf("status %d: %s", r.status, r.body)
	}
}

// Ogni fallimento ha la stessa risposta (anti-enumerazione).
func TestIntegrazioneLoginCredenzialiNonValide(t *testing.T) {
	e := newEnv(t, Config{})
	cases := []struct {
		name, ct, body string
	}{
		{"password errata", "application/json", `{"email":"admin@test.local","password":"sbagliata"}`},
		{"utente inesistente", "application/json", `{"email":"nessuno@test.local","password":"Password1!"}`},
		{"utente cancellato", "application/json", `{"email":"cancellato@test.local","password":"Password1!"}`},
		{"corpo vuoto", "application/json", `{}`},
		{"senza corpo", "", ""},
		{"senza password", "application/json", `{"email":"admin@test.local"}`},
		{"password vuota", "application/json", `{"email":"admin@test.local","password":""}`},
		{"email non stringa", "application/json", `{"email":5,"password":"x"}`},
		{"password non stringa", "application/json", `{"email":"admin@test.local","password":12345}`},
		{"array", "application/json", `[1,2]`},
		{"content-type ignoto", "text/plain", `{"email":"admin@test.local","password":"Password1!"}`},
		{"utente disattivato", "application/json", `{"email":"disabled@test.local","password":"Password1!"}`},
		// passport-local cerca l'email senza trim: con gli spazi l'utente non si trova.
		{"email con spazi", "application/json", `{"email":" docente@test.local ","password":"Password1!"}`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := e.do(http.MethodPost, "/api/auth/login", "", c.ct, c.body)
			m := expectError(t, r, http.StatusUnauthorized, "INVALID_CREDENTIALS")
			if m["error"] != msgInvalidCredentials || len(m) != 2 {
				t.Errorf("corpo = %s", r.body)
			}
		})
	}
	// L'email in maiuscolo invece va bene (toLowerCase).
	if r := e.login("STUDENTE@Test.Local", testPassword); r.status != http.StatusOK {
		t.Errorf("email maiuscola: %d %s", r.status, r.body)
	}
	// I tentativi contano sull'email pulita (trim + minuscole), anche per
	// l'utente disattivato, ma non per email sconosciute.
	if got := e.user("admin").FailedLoginAttempts; got != 4 {
		t.Errorf("admin: failedLoginAttempts = %d, attesi 4 (errata, senza password, vuota, non stringa)", got)
	}
	if got := e.user("disabled").FailedLoginAttempts; got != 1 {
		t.Errorf("disattivato: failedLoginAttempts = %d, atteso 1", got)
	}
	if got := e.user("docente").FailedLoginAttempts; got != 1 {
		t.Errorf("email con spazi: failedLoginAttempts = %d, atteso 1", got)
	}
}

func TestIntegrazioneLoginJSONMalformato(t *testing.T) {
	e := newEnv(t, Config{})
	r := e.do(http.MethodPost, "/api/auth/login", "", "application/json", `{bad`)
	expectError(t, r, http.StatusBadRequest, "")
}

// Senza password locale: OAUTH_ONLY o PASSWORD_NOT_SET (CTA per la UX), e
// nessun tentativo registrato (l'account non si può bloccare da fuori).
func TestIntegrazioneLoginSenzaPassword(t *testing.T) {
	e := newEnv(t, Config{})
	r := e.login("oauth@test.local", "qualsiasi")
	m := expectError(t, r, http.StatusUnauthorized, "OAUTH_ONLY")
	if m["error"] != msgOAuthOnly {
		t.Errorf("messaggio = %v", m["error"])
	}
	r = e.login("nopass@test.local", "qualsiasi")
	m = expectError(t, r, http.StatusUnauthorized, "PASSWORD_NOT_SET")
	if m["error"] != msgPasswordNotSet {
		t.Errorf("messaggio = %v", m["error"])
	}
	for _, k := range []string{"oauth", "nopass"} {
		if got := e.user(k).FailedLoginAttempts; got != 0 {
			t.Errorf("%s: failedLoginAttempts = %d", k, got)
		}
	}
}

// pending e rejected entrano: lo stato è controllato dalle rotte, non dal login.
func TestIntegrazioneLoginPendingERejected(t *testing.T) {
	e := newEnv(t, Config{})
	for _, email := range []string{"pending@test.local", "rejected@test.local"} {
		r := e.login(email, testPassword)
		if r.status != http.StatusOK {
			t.Errorf("%s: %d %s", email, r.status, r.body)
		}
	}
}

func TestIntegrazioneLockout(t *testing.T) {
	e := newEnv(t, Config{LockoutMaxFailed: 3, LockoutDuration: 30 * time.Minute})
	for i := 1; i <= 3; i++ {
		expectError(t, e.login("docente@test.local", "no"), http.StatusUnauthorized, "INVALID_CREDENTIALS")
	}
	u := e.user("docente")
	if u.FailedLoginAttempts != 3 || u.LockedUntil == nil || !u.LockedUntil.Equal(e.clock.Now().Add(30*time.Minute)) {
		t.Fatalf("dopo 3 errori: attempts=%d lockedUntil=%v", u.FailedLoginAttempts, u.LockedUntil)
	}
	// Bloccato anche con la password giusta e l'email "sporca" (trim + minuscole).
	e.clock.Advance(90 * time.Second)
	r := e.login("  DOCENTE@test.local ", testPassword)
	m := expectError(t, r, http.StatusLocked, "ACCOUNT_LOCKED")
	if m["retryAfterMinutes"] != 29.0 || m["error"] != msgAccountLocked {
		t.Errorf("corpo = %s", r.body)
	}
	if got := orderedKeys(t, r.body); !reflect.DeepEqual(got, []string{"error", "code", "retryAfterMinutes"}) {
		t.Errorf("chiavi = %v", got)
	}
	// Il pre-controllo non conta il tentativo.
	if got := e.user("docente").FailedLoginAttempts; got != 3 {
		t.Errorf("attempts durante il blocco = %d", got)
	}
	// Scaduto il blocco si entra, e contatore e blocco si azzerano.
	e.clock.Advance(30 * time.Minute)
	if r := e.login("docente@test.local", testPassword); r.status != http.StatusOK {
		t.Fatalf("dopo la scadenza: %d %s", r.status, r.body)
	}
	u = e.user("docente")
	if u.FailedLoginAttempts != 0 || u.LockedUntil != nil {
		t.Errorf("dopo il login: attempts=%d lockedUntil=%v", u.FailedLoginAttempts, u.LockedUntil)
	}
}

// --- 2FA ------------------------------------------------------------------------

func TestIntegrazioneLoginDueFattori(t *testing.T) {
	e := newEnv(t, Config{})
	r := e.login("mario.rossi@test.local", testPassword)
	if r.status != http.StatusOK {
		t.Fatalf("status %d: %s", r.status, r.body)
	}
	if got := orderedKeys(t, r.body); !reflect.DeepEqual(got, []string{"needsTwoFa", "tempToken", "sentTo", "expiresInMinutes"}) {
		t.Errorf("chiavi = %v", got)
	}
	m := r.json(t)
	if m["needsTwoFa"] != true || m["sentTo"] != "mar********@test.local" || m["expiresInMinutes"] != 10.0 {
		t.Errorf("corpo = %s", r.body)
	}
	expectNoSecrets(t, r)

	// tempToken: pre-2FA, con id e tokenVersion; NON vale come sessione.
	temp := m["tempToken"].(string)
	claims, err := e.auth.VerifyPre2FA(temp)
	if err != nil || claims.UserID != int64(e.ids["twofa"]) || claims.TokenVersion != 0 {
		t.Fatalf("tempToken: %+v %v", claims, err)
	}
	expectError(t, e.do(http.MethodGet, "/api/auth/me", temp, "", ""), http.StatusUnauthorized, "")

	// La sfida salvata corrisponde al codice spedito; lastLogin non cambia.
	u := e.user("twofa")
	if u.LastLogin != nil {
		t.Errorf("lastLogin aggiornato prima del secondo fattore: %v", u.LastLogin)
	}
	var ch challengeRecord
	if err := json.Unmarshal(u.TwoFaChallenge, &ch); err != nil {
		t.Fatalf("sfida: %v (%s)", err, u.TwoFaChallenge)
	}
	wantExp := e.clock.Now().Add(10 * time.Minute).UTC().Format("2006-01-02T15:04:05.000Z")
	if ch.Purpose != "login" || ch.Attempts != 0 || ch.ExpiresAt != wantExp {
		t.Errorf("sfida = %+v", ch)
	}
	if len(e.sender.sent) != 1 {
		t.Fatalf("mail inviate = %d", len(e.sender.sent))
	}
	mail := e.sender.sent[0]
	code := extractCode(t, mail.HTML)
	if !auth.VerifyPassword(ch.Hash, code) {
		t.Error("l'hash della sfida non corrisponde al codice spedito")
	}
	if mail.To != "mario.rossi@test.local" || mail.Subject != "Cadenza · Codice di accesso" {
		t.Errorf("mail = %+v", mail)
	}

	// La mail è accodata in mail_outbox come fa enqueueMail della 1.x.
	var kind, to, subject, status string
	var prio int16
	var attempts, maxAttempts int32
	var replyTo, idem *string
	var next time.Time
	err = e.pool.QueryRow(context.Background(), `SELECT kind, "to", subject, status, priority, attempts, "maxAttempts", "replyTo", "idempotencyKey", "nextAttemptAt" FROM mail_outbox`).
		Scan(&kind, &to, &subject, &status, &prio, &attempts, &maxAttempts, &replyTo, &idem, &next)
	if err != nil {
		t.Fatal(err)
	}
	if kind != "security" || to != mail.To || subject != mail.Subject || status != "pending" || prio != 0 ||
		attempts != 0 || maxAttempts != 5 || replyTo != nil || idem != nil || !next.Equal(e.clock.Now()) {
		t.Errorf("riga outbox: %s %s %s %s %d %d %d %v %v %v", kind, to, subject, status, prio, attempts, maxAttempts, replyTo, idem, next)
	}
}

// Invio fallito: 503 TWO_FA_SEND_FAILED con sentTo e senza tempToken.
func TestIntegrazioneLoginDueFattoriInvioFallito(t *testing.T) {
	e := newEnv(t, Config{})
	e.sender.fail = true
	r := e.login("mario.rossi@test.local", testPassword)
	m := expectError(t, r, http.StatusServiceUnavailable, "TWO_FA_SEND_FAILED")
	if m["sentTo"] != "mar********@test.local" || m["error"] != msgTwoFASendFailed {
		t.Errorf("corpo = %s", r.body)
	}
	if _, ok := m["tempToken"]; ok {
		t.Error("tempToken emesso nonostante l'invio fallito")
	}
	// Come nella 1.x, la sfida resta salvata.
	if e.user("twofa").TwoFaChallenge == nil {
		t.Error("sfida non salvata")
	}
}

func extractCode(t *testing.T, html string) string {
	t.Helper()
	const marker = `padding:14px 22px;">`
	i := strings.Index(html, marker)
	if i < 0 || len(html) < i+len(marker)+6 {
		t.Fatalf("codice non trovato nella mail")
	}
	return html[i+len(marker) : i+len(marker)+6]
}

// --- /me ------------------------------------------------------------------------

func TestIntegrazioneGetMe(t *testing.T) {
	e := newEnv(t, Config{})
	shape := loadNodeShape(t)
	r := e.do(http.MethodGet, "/api/auth/me", e.token("studente@test.local"), "", "")
	if r.status != http.StatusOK {
		t.Fatalf("status %d: %s", r.status, r.body)
	}
	if got := orderedKeys(t, r.body); !reflect.DeepEqual(got, shape.MeKeys) {
		t.Errorf("chiavi = %v", got)
	}
	user := userJSON(t, r)
	if got := jsTypes(t, user); !reflect.DeepEqual(got, shape.MeUser) {
		t.Errorf("utente:\n got  %v\n want %v", got, shape.MeUser)
	}
	var withCourse struct {
		Course json.RawMessage `json:"course"`
	}
	_ = json.Unmarshal(user, &withCourse)
	if got := jsTypes(t, withCourse.Course); !reflect.DeepEqual(got, shape.MeCourse) {
		t.Errorf("corso:\n got  %v\n want %v", got, shape.MeCourse)
	}
	if !bytes.Contains(withCourse.Course, []byte(`"levels":["triennio","biennio"],"id":1,"code":"PIA"`)) {
		t.Errorf("corso = %s", withCourse.Course)
	}
	expectNoSecrets(t, r)

	// Senza corso, o con il corso cancellato: course null.
	for _, email := range []string{"admin@test.local", "nocourse@test.local"} {
		r := e.do(http.MethodGet, "/api/auth/me", e.token(email), "", "")
		if r.status != http.StatusOK || !bytes.HasSuffix(userJSON(t, r), []byte(`"course":null}`)) {
			t.Errorf("%s: %d %s", email, r.status, r.body)
		}
	}
}

func TestIntegrazioneMeSenzaToken(t *testing.T) {
	e := newEnv(t, Config{})
	expectError(t, e.do(http.MethodGet, "/api/auth/me", "", "", ""), http.StatusUnauthorized, "")
	expectError(t, e.do(http.MethodGet, "/api/auth/me", "non-un-jwt", "", ""), http.StatusUnauthorized, "")
	expectError(t, e.do(http.MethodPatch, "/api/auth/me", "", "application/json", `{}`), http.StatusUnauthorized, "")
	expectError(t, e.do(http.MethodPost, "/api/auth/logout", "", "", ""), http.StatusUnauthorized, "")
}

func (e *env) patchMe(token, body string) resp {
	e.t.Helper()
	return e.do(http.MethodPatch, "/api/auth/me", token, "application/json", body)
}

func TestIntegrazionePatchMeValidazione(t *testing.T) {
	e := newEnv(t, Config{})
	tok := e.token("studente@test.local")
	r := e.patchMe(tok, `{"firstName":"  ","courseId":"x","emailNotifications":"maybe"}`)
	m := expectError(t, r, http.StatusBadRequest, "")
	// Stessa risposta della 1.x (catturata dal server E2E Node).
	want := `{"error":"Validazione fallita","details":[{"type":"field","value":"x","msg":"Invalid value","path":"courseId","location":"body"},{"type":"field","value":"","msg":"Invalid value","path":"firstName","location":"body"},{"type":"field","value":"maybe","msg":"Invalid value","path":"emailNotifications","location":"body"}]}`
	var wantM map[string]any
	_ = json.Unmarshal([]byte(want), &wantM)
	if !reflect.DeepEqual(m, wantM) {
		t.Errorf("corpo:\n got  %s\n want %s", r.body, want)
	}
	expectError(t, e.patchMe(tok, `{"courseId":999}`), http.StatusBadRequest, "COURSE_INVALID")
	expectError(t, e.patchMe(tok, `{"courseId":2}`), http.StatusBadRequest, "COURSE_INVALID")   // inattivo
	expectError(t, e.patchMe(tok, `{"courseId":3}`), http.StatusBadRequest, "COURSE_INVALID")   // cancellato
	expectError(t, e.patchMe(tok, `{"courseId":"0"}`), http.StatusBadRequest, "COURSE_INVALID") // stringa: vera in JS
	// courseId 0 (numero) salta il controllo e viola la FK, come nella 1.x.
	expectError(t, e.patchMe(tok, `{"courseId":0}`), http.StatusConflict, "FK_VIOLATION")
	// Matricola di un altro utente attivo / di un utente cancellato.
	e.exec(`UPDATE users SET matricola = 'DOC001' WHERE id = $1`, e.ids["docente"])
	expectError(t, e.patchMe(tok, `{"matricola":" DOC001 "}`), http.StatusConflict, "MATRICOLA_ALREADY_USED")
	m = expectError(t, e.patchMe(tok, `{"matricola":"DEL001"}`), http.StatusConflict, "UNIQUE_VIOLATION")
	if !reflect.DeepEqual(m["fields"], []any{"matricola"}) {
		t.Errorf("fields = %v", m["fields"])
	}
	// Nulla è cambiato.
	if u := e.user("studente"); *u.Matricola != "STU001" || *u.CourseId != 1 {
		t.Errorf("utente modificato: %v %v", *u.Matricola, *u.CourseId)
	}
}

func TestIntegrazionePatchMeAggiornamento(t *testing.T) {
	e := newEnv(t, Config{})
	tok := e.token("studente@test.local")
	before := e.user("studente")
	e.clock.Advance(time.Minute)

	// Nessuna modifica: nessuna scrittura, updatedAt invariato.
	r := e.patchMe(tok, `{"matricola":"STU001","emailNotifications":"false"}`)
	if r.status != http.StatusOK {
		t.Fatalf("%d %s", r.status, r.body)
	}
	if u := e.user("studente"); !u.UpdatedAt.Equal(before.UpdatedAt) {
		t.Errorf("updatedAt cambiato senza modifiche")
	}

	r = e.patchMe(tok, `{"firstName":"  Anna ","lastName":null,"courseId":"1","notifyOnReminder":false,"role":"admin","status":"rejected","email":"x@y.z"}`)
	if r.status != http.StatusOK {
		t.Fatalf("%d %s", r.status, r.body)
	}
	expectNoSecrets(t, r)
	if got := orderedKeys(t, r.body); !reflect.DeepEqual(got, []string{"user"}) {
		t.Errorf("chiavi = %v", got)
	}
	// Nella PATCH l'utente non include "course" (req.user senza include).
	if bytes.Contains(r.body, []byte(`"course"`)) {
		t.Error("la PATCH non deve includere course")
	}
	u := e.user("studente")
	if u.FirstName != "Anna" || u.LastName != "Rossi" || *u.NotifyOnReminder || u.Role != "studente" ||
		u.Status != "approved" || u.Email != "studente@test.local" || !u.UpdatedAt.Equal(e.clock.Now()) {
		t.Errorf("utente = %+v", u)
	}
	// matricola null o vuota → NULL; courseId null → NULL.
	r = e.patchMe(tok, `{"matricola":"   ","courseId":null}`)
	if r.status != http.StatusOK {
		t.Fatalf("%d %s", r.status, r.body)
	}
	if u := e.user("studente"); u.Matricola != nil || u.CourseId != nil {
		t.Errorf("matricola=%v courseId=%v", u.Matricola, u.CourseId)
	}
}

// Completamento del profilo: transizioni di stato come nella 1.x.
func TestIntegrazionePatchMeTransizioni(t *testing.T) {
	e := newEnv(t, Config{})
	tok := e.token("pending@test.local")
	expectError(t, e.patchMe(tok, `{"courseId":1}`), http.StatusBadRequest, "MATRICOLA_REQUIRED")
	expectError(t, e.patchMe(tok, `{"matricola":"NEW1"}`), http.StatusBadRequest, "COURSE_REQUIRED")
	if u := e.user("pending"); u.Matricola != nil || u.CourseId != nil {
		t.Fatalf("salvato nonostante l'errore: %+v", u)
	}
	r := e.patchMe(tok, `{"matricola":"NEW1","courseId":1}`)
	if r.status != http.StatusOK || r.json(t)["user"].(map[string]any)["status"] != "approved" {
		t.Fatalf("studente: %d %s", r.status, r.body)
	}

	// Docente: con il corso resta pending (attende l'admin).
	tok = e.token("pendingdoc@test.local")
	expectError(t, e.patchMe(tok, `{"firstName":"Ugo"}`), http.StatusBadRequest, "COURSE_REQUIRED")
	r = e.patchMe(tok, `{"courseId":1}`)
	if r.status != http.StatusOK || r.json(t)["user"].(map[string]any)["status"] != "pending" {
		t.Fatalf("docente: %d %s", r.status, r.body)
	}

	// rejected e admin: nessuna transizione né obbligo.
	for _, email := range []string{"rejected@test.local", "admin@test.local"} {
		r := e.patchMe(e.token(email), `{"matricola":null,"courseId":null}`)
		if r.status != http.StatusOK {
			t.Errorf("%s: %d %s", email, r.status, r.body)
		}
	}
	if u := e.user("rejected"); u.Status != "rejected" {
		t.Errorf("rejected → %s", u.Status)
	}
}

// Completamento del profilo dopo il primo accesso con Google o Microsoft:
// l'account nasce studente pending; chi si dichiara docente lo diventa e
// resta pending. Nessun altro cambio di ruolo passa da qui.
func TestIntegrazionePatchMeStudentePendingDiventaDocente(t *testing.T) {
	e := newEnv(t, Config{})

	// Docente senza matricola: niente MATRICOLA_REQUIRED, il corso resta obbligatorio.
	tok := e.token("pending@test.local")
	expectError(t, e.patchMe(tok, `{"role":"docente","matricola":null}`), http.StatusBadRequest, "COURSE_REQUIRED")
	if u := e.user("pending"); u.Role != "studente" {
		t.Fatalf("ruolo salvato nonostante l'errore: %s", u.Role)
	}
	r := e.patchMe(tok, `{"role":"docente","matricola":null,"courseId":1}`)
	if r.status != http.StatusOK {
		t.Fatalf("%d %s", r.status, r.body)
	}
	if got := r.json(t)["user"].(map[string]any); got["role"] != "docente" || got["status"] != "pending" {
		t.Fatalf("risposta: role=%v status=%v", got["role"], got["status"])
	}
	if u := e.user("pending"); u.Role != "docente" || u.Status != "pending" {
		t.Fatalf("utente: role=%s status=%s", u.Role, u.Status)
	}

	// Docente pending che si dichiara studente: il ruolo non cambia e non si approva.
	r = e.patchMe(e.token("pendingdoc@test.local"), `{"role":"studente","matricola":"X9","courseId":1}`)
	if r.status != http.StatusOK {
		t.Fatalf("%d %s", r.status, r.body)
	}
	if u := e.user("pendingDoc"); u.Role != "docente" || u.Status != "pending" {
		t.Errorf("pendingdoc: role=%s status=%s", u.Role, u.Status)
	}

	// Studente già approvato: la richiesta di ruolo è ignorata.
	r = e.patchMe(e.token("studente@test.local"), `{"role":"docente"}`)
	if r.status != http.StatusOK {
		t.Fatalf("%d %s", r.status, r.body)
	}
	if u := e.user("studente"); u.Role != "studente" {
		t.Errorf("studente approvato → %s", u.Role)
	}
}

// --- logout ---------------------------------------------------------------------

func TestIntegrazioneLogout(t *testing.T) {
	e := newEnv(t, Config{})
	tok := e.token("admin@test.local")
	other := e.token("admin@test.local") // un altro dispositivo
	e.exec(`UPDATE users SET "twoFaChallenge" = '{"hash":"x"}' WHERE id = $1`, e.ids["admin"])
	r := e.do(http.MethodPost, "/api/auth/logout", tok, "", "")
	if r.status != http.StatusOK || string(r.body) != `{"message":"Logout effettuato"}` {
		t.Fatalf("%d %s", r.status, r.body)
	}
	u := e.user("admin")
	if u.TokenVersion != 1 || u.TwoFaChallenge != nil {
		t.Errorf("tokenVersion=%d sfida=%s", u.TokenVersion, u.TwoFaChallenge)
	}
	// Tutti i token precedenti sono revocati.
	for _, tk := range []string{tok, other} {
		expectError(t, e.do(http.MethodPost, "/api/auth/logout", tk, "", ""), http.StatusUnauthorized, "TOKEN_REVOKED")
		expectError(t, e.do(http.MethodGet, "/api/auth/me", tk, "", ""), http.StatusUnauthorized, "TOKEN_REVOKED")
	}
	// Il nuovo login firma con la nuova tokenVersion.
	claims, err := e.auth.Verify(e.token("admin@test.local"))
	if err != nil || claims.TokenVersion != 1 {
		t.Errorf("nuovo token: %+v %v", claims, err)
	}
}

// Senza RequireAuth le rotte usano l'identità messa a monte; se nel frattempo
// la sessione è stata revocata, il logout risponde TOKEN_REVOKED come
// mutateUser della 1.x.
func TestIntegrazioneIdentitaDalContesto(t *testing.T) {
	pool := testpg.TenantDB(t)
	svc, err := auth.New(auth.Config{Secret: []byte("s")})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	Register(mux, Deps{Auth: svc})
	var id int32
	if err := pool.QueryRow(context.Background(), `INSERT INTO users (email, "firstName", "lastName", "tokenVersion", "createdAt", "updatedAt")
		VALUES ('ctx@test.local', 'C', 'X', 5, now(), now()) RETURNING id`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	call := func(method, path string, ident *auth.Identity) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, nil)
		ctx := reqctx.WithTenantDB(req.Context(), pool)
		if ident != nil {
			ctx = auth.ContextWithIdentity(ctx, *ident)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req.WithContext(ctx))
		return rec
	}
	if rec := call(http.MethodGet, "/api/auth/me", nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("senza identità: %d", rec.Code)
	}
	stale := &auth.Identity{User: auth.User{ID: int64(id), TokenVersion: 4, IsActive: true}}
	if rec := call(http.MethodPost, "/api/auth/logout", stale); rec.Code != http.StatusUnauthorized ||
		!strings.Contains(rec.Body.String(), `"TOKEN_REVOKED"`) {
		t.Errorf("tokenVersion vecchia: %d %s", rec.Code, rec.Body)
	}
	fresh := &auth.Identity{User: auth.User{ID: int64(id), TokenVersion: 5, IsActive: true}}
	if rec := call(http.MethodGet, "/api/auth/me", fresh); rec.Code != http.StatusOK {
		t.Errorf("me: %d %s", rec.Code, rec.Body)
	}
	if rec := call(http.MethodPost, "/api/auth/logout", fresh); rec.Code != http.StatusOK {
		t.Errorf("logout: %d %s", rec.Code, rec.Body)
	}
	// Senza database nel contesto: 500 generico, nessun dettaglio.
	req := httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader(`{}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusInternalServerError || strings.Contains(rec.Body.String(), "authapi") {
		t.Errorf("senza DB: %d %s", rec.Code, rec.Body)
	}
}

// --- /permissions (solo 2.0, ADR-001) ---------------------------------------

func TestIntegrazionePermessi(t *testing.T) {
	e := newEnv(t, Config{})
	expectError(t, e.do(http.MethodGet, "/api/auth/permissions", "", "", ""), http.StatusUnauthorized, "")

	r := e.do(http.MethodGet, "/api/auth/permissions", e.token("studente@test.local"), "", "")
	if r.status != http.StatusOK {
		t.Fatalf("studente: %d %s", r.status, r.body)
	}
	if m := r.json(t); len(m["permissions"].([]any)) != 0 || m["twoFaRequired"] != false {
		t.Errorf("studente: %s", r.body)
	}

	r = e.do(http.MethodGet, "/api/auth/permissions", e.token("admin@test.local"), "", "")
	m := r.json(t)
	if r.status != http.StatusOK || len(m["permissions"].([]any)) < 10 || m["twoFaRequired"] != true {
		t.Errorf("admin: %d %s", r.status, r.body)
	}

	// Un ruolo configurabile assegnato allo studente compare subito.
	e.exec(`INSERT INTO access_user_roles ("userId", "roleId") SELECT $1, id FROM access_roles WHERE key = 'segreteria'`, e.ids["studente"])
	m = e.do(http.MethodGet, "/api/auth/permissions", e.token("studente@test.local"), "", "").json(t)
	got := map[string]bool{}
	for _, p := range m["permissions"].([]any) {
		got[p.(string)] = true
	}
	if !got["users.manage"] || !got["bookings.manage"] || got["settings.system"] || m["twoFaRequired"] != true {
		t.Errorf("con il ruolo segreteria: %v", m)
	}
}
