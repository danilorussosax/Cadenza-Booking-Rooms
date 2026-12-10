package auth

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const testSecret = "cadenza-fixture-secret"

// t0 è l'istante "adesso" dei test.
var t0 = time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)

func ptr[T any](v T) *T { return &v }

// fakeStore conta le letture per verificare che l'utente sia caricato una
// sola volta per richiesta.
type fakeStore struct {
	users map[int64]User
	err   error
	calls atomic.Int64
}

func (s *fakeStore) UserByID(_ context.Context, id int64) (*User, error) {
	s.calls.Add(1)
	if s.err != nil {
		return nil, s.err
	}
	u, ok := s.users[id]
	if !ok {
		return nil, ErrUserNotFound
	}
	return &u, nil
}

func newTestService(t *testing.T, mut ...func(*Config)) *Service {
	t.Helper()
	cfg := Config{
		Secret:         []byte(testSecret),
		TTL:            2 * time.Hour,
		TwoFAGraceDays: DefaultTwoFAGraceDays,
		Now:            func() time.Time { return t0 },
	}
	for _, m := range mut {
		m(&cfg)
	}
	s, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func testUsers() map[int64]User {
	return map[int64]User{
		1:  {ID: 1, Email: "admin@test.local", Role: RoleAdmin, Status: StatusApproved, IsActive: true, TokenVersion: 4, TwoFAEnabled: true, CreatedAt: t0.AddDate(-1, 0, 0)},
		2:  {ID: 2, Email: "admin-nuovo@test.local", Role: RoleAdmin, Status: StatusApproved, IsActive: true, CreatedAt: t0.Add(-36 * time.Hour)},
		3:  {ID: 3, Email: "admin-vecchio@test.local", Role: RoleAdmin, Status: StatusApproved, IsActive: true, CreatedAt: t0.AddDate(0, 0, -30)},
		4:  {ID: 4, Email: "admin-ex2fa@test.local", Role: RoleAdmin, Status: StatusApproved, IsActive: true, TwoFAActivatedAt: ptr(t0.AddDate(0, -1, 0)), CreatedAt: t0.Add(-time.Hour)},
		42: {ID: 42, Email: "docente@test.local", Role: RoleDocente, Status: StatusApproved, IsActive: true, TokenVersion: 3, CourseID: ptr(int64(5))},
		43: {ID: 43, Email: "disattivo@test.local", Role: RoleDocente, Status: StatusApproved, IsActive: false},
		50: {ID: 50, Email: "studente@test.local", Role: RoleStudente, Status: StatusPending, IsActive: true},
	}
}

func sign(t *testing.T, s *Service, u User) string {
	t.Helper()
	tok, err := s.Sign(u)
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

// okHandler risponde 200 con l'email dell'identità nel contesto.
var okHandler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
	id, ok := IdentityFromContext(r.Context())
	if !ok {
		http.Error(w, "identità assente", http.StatusTeapot)
		return
	}
	_, _ = w.Write([]byte(id.User.Email))
})

func do(h http.Handler, method, path, authz string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, nil)
	if authz != "" {
		req.Header.Set("Authorization", authz)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestAuthenticate(t *testing.T) {
	s := newTestService(t)
	users := testUsers()
	docente := users[42]

	other := newTestService(t, func(c *Config) { c.Secret = []byte("altro") })
	expired := newTestService(t, func(c *Config) { c.Now = func() time.Time { return t0.Add(-3 * time.Hour) } })
	pre2fa, err := s.SignPre2FA(42, 3)
	if err != nil {
		t.Fatal(err)
	}
	legacy := func() string {
		// Token della 1.x precedente a tokenVersion (stesso segreto, nessun claim).
		tok, err := s.sign(struct {
			ID    int64  `json:"id"`
			Email string `json:"email"`
			Role  string `json:"role"`
			Iat   int64  `json:"iat"`
			Exp   int64  `json:"exp"`
		}{42, docente.Email, docente.Role, t0.Unix(), t0.Unix() + 3600})
		if err != nil {
			t.Fatal(err)
		}
		return tok
	}()
	noID := func() string {
		tok, _ := s.sign(struct {
			TokenVersion int64 `json:"tokenVersion"`
			Exp          int64 `json:"exp"`
		}{0, t0.Unix() + 60})
		return tok
	}()

	const (
		bodyMissing  = `{"error":"Token mancante"}`
		bodyInvalid  = `{"error":"Token non valido o scaduto"}`
		bodyUser     = `{"error":"Utente non valido o disabilitato"}`
		bodyRevoked  = `{"error":"Sessione invalidata, effettua nuovamente il login","code":"TOKEN_REVOKED"}`
		bodyTwoFAOff = `{"error":"2FA disattivato: gli admin devono mantenere il 2FA attivo. Riattiva da Profilo → Sicurezza.","code":"TWO_FA_REQUIRED_FOR_ADMIN"}`
		bodyGrace    = `{"error":"Periodo di grazia scaduto: attiva il 2FA da Profilo → Sicurezza.","code":"TWO_FA_REQUIRED_FOR_ADMIN"}`
	)

	tests := []struct {
		name      string
		path      string
		authz     string
		storeErr  error
		status    int
		body      string
		graceLeft string
		loads     int64
	}{
		{name: "senza header", status: 401, body: bodyMissing},
		{name: "Bearer vuoto", authz: "Bearer ", status: 401, body: bodyMissing},
		{name: "bearer minuscolo", authz: "bearer " + sign(t, s, docente), status: 401, body: bodyMissing},
		{name: "schema Basic", authz: "Basic dXNlcjpwYXNz", status: 401, body: bodyMissing},
		{name: "token malformato", authz: "Bearer non-un-jwt", status: 401, body: bodyInvalid},
		{name: "doppio spazio", authz: "Bearer  " + sign(t, s, docente), status: 401, body: bodyInvalid},
		{name: "segreto diverso", authz: "Bearer " + sign(t, other, docente), status: 401, body: bodyInvalid},
		{name: "scaduto", authz: "Bearer " + sign(t, expired, docente), status: 401, body: bodyInvalid},
		{name: "token pre-2FA rifiutato come sessione", authz: "Bearer " + pre2fa, status: 401, body: bodyInvalid},
		{name: "senza id", authz: "Bearer " + noID, status: 401, body: bodyUser},
		{name: "utente inesistente", authz: "Bearer " + sign(t, s, User{ID: 999, TokenVersion: 0}), status: 401, body: bodyUser, loads: 1},
		{name: "utente disattivato", authz: "Bearer " + sign(t, s, users[43]), status: 401, body: bodyUser, loads: 1},
		{name: "tokenVersion vecchia", authz: "Bearer " + sign(t, s, User{ID: 42, Email: docente.Email, Role: docente.Role, TokenVersion: 2}), status: 401, body: bodyRevoked, loads: 1},
		{name: "token legacy senza tokenVersion", authz: "Bearer " + legacy, status: 401, body: bodyRevoked, loads: 1},
		{name: "guasto dello store", authz: "Bearer " + sign(t, s, docente), storeErr: errors.New("db giù"), status: 500, body: `{"error":"Errore interno del server"}`, loads: 1},
		{name: "docente valido", authz: "Bearer " + sign(t, s, docente), status: 200, body: docente.Email, loads: 1},
		{name: "admin con 2FA", authz: "Bearer " + sign(t, s, users[1]), status: 200, body: users[1].Email, loads: 1},
		{name: "admin in periodo di grazia", authz: "Bearer " + sign(t, s, users[2]), status: 200, body: users[2].Email, graceLeft: "6", loads: 1},
		{name: "admin con grazia scaduta", authz: "Bearer " + sign(t, s, users[3]), status: 403, body: bodyGrace, loads: 1},
		{name: "admin che ha disattivato la 2FA", authz: "Bearer " + sign(t, s, users[4]), status: 403, body: bodyTwoFAOff, loads: 1},
		{name: "admin senza 2FA su /api/auth/me", path: "/api/auth/me", authz: "Bearer " + sign(t, s, users[3]), status: 200, body: users[3].Email, loads: 1},
		{name: "admin senza 2FA su /api/auth/2fa/setup", path: "/api/auth/2fa/setup", authz: "Bearer " + sign(t, s, users[4]), status: 200, body: users[4].Email, loads: 1},
		{name: "admin senza 2FA su /api/auth/logout", path: "/api/auth/logout", authz: "Bearer " + sign(t, s, users[3]), status: 200, body: users[3].Email, loads: 1},
		{name: "admin senza 2FA su /api/auth/change-password", path: "/api/auth/change-password", authz: "Bearer " + sign(t, s, users[3]), status: 200, body: users[3].Email, loads: 1},
		// Nella 1.x passerebbe (req.path relativo == '/me'): qui no.
		{name: "admin senza 2FA su /api/waitlist/me", path: "/api/waitlist/me", authz: "Bearer " + sign(t, s, users[3]), status: 403, body: bodyGrace, loads: 1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			store := &fakeStore{users: users, err: tc.storeErr}
			h := s.Authenticate(store)(okHandler)
			path := tc.path
			if path == "" {
				path = "/api/bookings"
			}
			rec := do(h, http.MethodGet, path, tc.authz)
			if rec.Code != tc.status || rec.Body.String() != tc.body {
				t.Fatalf("got %d %s, atteso %d %s", rec.Code, rec.Body.String(), tc.status, tc.body)
			}
			if tc.status != 200 {
				if ct := rec.Header().Get("Content-Type"); ct != "application/json; charset=utf-8" {
					t.Errorf("Content-Type %q", ct)
				}
			}
			if got := rec.Header().Get(HeaderTwoFAGraceDaysLeft); got != tc.graceLeft {
				t.Errorf("%s=%q, atteso %q", HeaderTwoFAGraceDaysLeft, got, tc.graceLeft)
			}
			if got := store.calls.Load(); got != tc.loads {
				t.Errorf("utente caricato %d volte, atteso %d", got, tc.loads)
			}
		})
	}
}

func TestAuthenticateStoreNilNil(t *testing.T) {
	s := newTestService(t)
	h := s.Authenticate(UserStoreFunc(func(context.Context, int64) (*User, error) { return nil, nil }))(okHandler)
	rec := do(h, http.MethodGet, "/api/x", "Bearer "+sign(t, s, User{ID: 5}))
	if rec.Code != 401 || !strings.Contains(rec.Body.String(), "Utente non valido") {
		t.Fatalf("got %d %s", rec.Code, rec.Body.String())
	}
}

func TestAuthenticateIdentity(t *testing.T) {
	s := newTestService(t)
	users := testUsers()
	var got Identity
	h := s.Authenticate(&fakeStore{users: users})(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		got, _ = IdentityFromContext(r.Context())
	}))
	do(h, http.MethodGet, "/api/x", "Bearer "+sign(t, s, users[42]))
	if got.User.ID != 42 || got.User.Role != RoleDocente || got.Claims.UserID != 42 ||
		got.Claims.TokenVersion != 3 || !got.Claims.ExpiresAt.Equal(t0.Add(2*time.Hour)) {
		t.Fatalf("identità %+v", got)
	}
}

func TestAuthenticateOnError(t *testing.T) {
	var seen error
	s := newTestService(t, func(c *Config) {
		c.OnError = func(w http.ResponseWriter, _ *http.Request, err error) {
			seen = err
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	})
	boom := errors.New("pool esaurito")
	h := s.Authenticate(&fakeStore{err: boom})(okHandler)
	rec := do(h, http.MethodGet, "/api/x", "Bearer "+sign(t, s, User{ID: 42, TokenVersion: 3}))
	if rec.Code != http.StatusServiceUnavailable || !errors.Is(seen, boom) {
		t.Fatalf("got %d, err %v", rec.Code, seen)
	}
}

func TestTwoFAGraceDaysLeft(t *testing.T) {
	tests := []struct {
		name    string
		grace   int
		age     time.Duration
		status  int
		daysHdr string
	}{
		{"appena creato", 7, 0, 200, "7"},
		{"mezza giornata", 7, 12 * time.Hour, 200, "7"},
		{"un giorno esatto", 7, 24 * time.Hour, 200, "6"},
		{"al limite", 7, 7 * 24 * time.Hour, 200, "0"},
		{"oltre il limite", 7, 7*24*time.Hour + time.Millisecond, 403, ""},
		{"grazia zero, appena creato", 0, 0, 200, "0"},
		{"grazia zero, un secondo dopo", 0, time.Second, 403, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s := newTestService(t, func(c *Config) { c.TwoFAGraceDays = tc.grace })
			u := User{ID: 2, Role: RoleAdmin, Status: StatusApproved, IsActive: true, CreatedAt: t0.Add(-tc.age)}
			h := s.Authenticate(&fakeStore{users: map[int64]User{2: u}})(okHandler)
			rec := do(h, http.MethodGet, "/api/rooms", "Bearer "+sign(t, s, u))
			if rec.Code != tc.status || rec.Header().Get(HeaderTwoFAGraceDaysLeft) != tc.daysHdr {
				t.Fatalf("got %d header %q, atteso %d %q", rec.Code, rec.Header().Get(HeaderTwoFAGraceDaysLeft), tc.status, tc.daysHdr)
			}
		})
	}
}

// withIdentity monta h con l'identità già nel contesto (nil = nessuna).
func withIdentity(u *User, h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u != nil {
			r = r.WithContext(ContextWithIdentity(r.Context(), Identity{User: *u}))
		}
		h.ServeHTTP(w, r)
	})
}

var pass = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })

func TestGuards(t *testing.T) {
	s := newTestService(t)
	const (
		unauth     = `{"error":"Non autenticato"}`
		forbidden  = `{"error":"Accesso negato: permessi insufficienti"}`
		pending    = `{"error":"Account in attesa di approvazione","code":"ACCOUNT_PENDING"}`
		rejected   = `{"error":"Il tuo account è stato rifiutato dall'amministratore","code":"ACCOUNT_REJECTED"}`
		matricola  = `{"error":"Profilo incompleto: imposta la matricola prima di proseguire","code":"INCOMPLETE_PROFILE"}`
		corso      = `{"error":"Profilo incompleto: seleziona il corso prima di proseguire","code":"INCOMPLETE_PROFILE"}`
		graceOver  = `{"error":"Periodo di grazia scaduto: attiva il 2FA da Profilo → Sicurezza.","code":"TWO_FA_REQUIRED_FOR_ADMIN"}`
		noBodyPass = ""
	)
	admin := &User{Role: RoleAdmin, Status: StatusApproved, TwoFAEnabled: true}
	adminPending := &User{Role: RoleAdmin, Status: StatusPending, TwoFAEnabled: true}
	adminRejected := &User{Role: RoleAdmin, Status: StatusRejected, TwoFAEnabled: true}
	adminNo2FA := &User{Role: RoleAdmin, Status: StatusApproved, CreatedAt: t0.AddDate(0, 0, -30)}
	docente := &User{Role: RoleDocente, Status: StatusApproved, CourseID: ptr(int64(3))}
	docenteNoCorso := &User{Role: RoleDocente, Status: StatusApproved, CourseID: ptr(int64(0))}
	studente := &User{Role: RoleStudente, Status: StatusApproved, CourseID: ptr(int64(3))}
	studenteNoMatr := &User{Role: RoleStudente, Status: StatusPending}
	studenteOK := &User{Role: RoleStudente, Status: StatusApproved, Matricola: "M123", CourseID: ptr(int64(3))}
	rifiutato := &User{Role: RoleDocente, Status: StatusRejected}

	tests := []struct {
		name   string
		mw     func(http.Handler) http.Handler
		user   *User
		status int
		body   string
	}{
		{"role: senza identità", RequireRole(RoleAdmin), nil, 401, unauth},
		{"role: admin ammesso", RequireRole(RoleAdmin), admin, 204, noBodyPass},
		{"role: docente escluso", RequireRole(RoleAdmin), docente, 403, forbidden},
		{"role: più ruoli", RequireRole(RoleAdmin, RoleDocente), docente, 204, noBodyPass},
		{"role: nessun ruolo", RequireRole(), admin, 403, forbidden},
		{"role: admin in attesa", RequireRole(RoleAdmin), adminPending, 403, pending},
		{"role: admin rifiutato", RequireRole(RoleAdmin, RoleDocente), adminRejected, 403, rejected},
		{"role: admin in attesa, rotta non admin", RequireRole(RoleDocente), adminPending, 403, forbidden},
		{"approved: senza identità", RequireApproved, nil, 401, unauth},
		{"approved: admin approvato passa", RequireApproved, admin, 204, noBodyPass},
		{"approved: admin in attesa", RequireApproved, adminPending, 403, pending},
		{"approved: approvato", RequireApproved, docente, 204, noBodyPass},
		{"approved: in attesa", RequireApproved, studenteNoMatr, 403, pending},
		{"approved: rifiutato", RequireApproved, rifiutato, 403, rejected},
		{"approved: stato vuoto", RequireApproved, &User{Role: RoleDocente}, 403, pending},
		{"profilo: senza identità", RequireCompleteProfile, nil, 401, unauth},
		{"profilo: admin passa", RequireCompleteProfile, admin, 204, noBodyPass},
		{"profilo: studente senza matricola", RequireCompleteProfile, studente, 403, matricola},
		{"profilo: studente senza matricola né corso", RequireCompleteProfile, studenteNoMatr, 403, matricola},
		{"profilo: studente completo", RequireCompleteProfile, studenteOK, 204, noBodyPass},
		{"profilo: docente con corso", RequireCompleteProfile, docente, 204, noBodyPass},
		{"profilo: docente corso 0", RequireCompleteProfile, docenteNoCorso, 403, corso},
		{"profilo: docente senza corso", RequireCompleteProfile, rifiutato, 403, corso},
		{"2fa admin: senza identità", s.Require2FAForAdmin, nil, 401, unauth},
		{"2fa admin: non admin passa", s.Require2FAForAdmin, docente, 204, noBodyPass},
		{"2fa admin: admin con 2FA", s.Require2FAForAdmin, admin, 204, noBodyPass},
		{"2fa admin: admin senza 2FA", s.Require2FAForAdmin, adminNo2FA, 403, graceOver},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rec := do(withIdentity(tc.user, tc.mw(pass)), http.MethodGet, "/api/auth/me", "")
			if rec.Code != tc.status || rec.Body.String() != tc.body {
				t.Fatalf("got %d %s, atteso %d %s", rec.Code, rec.Body.String(), tc.status, tc.body)
			}
		})
	}
}

// TestAuthenticateConcurrent esercita il middleware in parallelo (go test -race).
func TestAuthenticateConcurrent(t *testing.T) {
	s := newTestService(t)
	users := testUsers()
	store := &fakeStore{users: users}
	h := s.Authenticate(store)(RequireRole(RoleDocente)(okHandler))
	tokens := []string{sign(t, s, users[42]), sign(t, s, users[43]), "non-un-jwt"}
	var wg sync.WaitGroup
	for i := range 64 {
		wg.Go(func() {
			tok := tokens[i%len(tokens)]
			rec := do(h, http.MethodGet, "/api/x", "Bearer "+tok)
			want := []int{200, 401, 401}[i%len(tokens)]
			if rec.Code != want {
				t.Errorf("richiesta %d: %d, atteso %d", i, rec.Code, want)
			}
		})
	}
	wg.Wait()
}

func TestNewValidation(t *testing.T) {
	tests := []struct {
		name string
		cfg  Config
	}{
		{"segreto vuoto", Config{}},
		{"grazia negativa", Config{Secret: []byte("x"), TwoFAGraceDays: -1}},
		{"grazia oltre 90", Config{Secret: []byte("x"), TwoFAGraceDays: 91}},
		{"ttl negativo", Config{Secret: []byte("x"), TTL: -time.Second}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := New(tc.cfg); err == nil {
				t.Fatal("atteso errore")
			}
		})
	}
	s, err := New(Config{Secret: []byte("x")})
	if err != nil || s.TTL() != DefaultTTL {
		t.Fatalf("default: %v %v", s, err)
	}
}
