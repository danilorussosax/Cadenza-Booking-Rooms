package auth

import (
	"net/http"
	"testing"
	"time"
)

// TestTwoFARequiredEsteso: con TwoFARequired la 2FA obbligatoria non vale
// solo per gli admin (ADR-001, regola 5). Il periodo di grazia di chi riceve
// i permessi parte dal giorno dell'assegnazione, non dalla creazione
// dell'account.
func TestTwoFARequiredEsteso(t *testing.T) {
	s := newTestService(t, func(c *Config) {
		c.TwoFARequired = func(u User) bool { return u.IsAdmin() || len(u.Perms) > 0 }
	})
	vecchio := t0.AddDate(-1, 0, 0)
	staff := func(id int64, since time.Time, tfa bool) User {
		return User{ID: id, Email: "staff@test.local", Role: RoleDocente, Status: StatusApproved, IsActive: true,
			CreatedAt: vecchio, Perms: []string{"users.manage"}, PermsSince: since, TwoFAEnabled: tfa}
	}
	casi := []struct {
		nome     string
		u        User
		path     string
		status   int
		graceHdr string
	}{
		{"ruolo assegnato ieri: in grazia", staff(10, t0.Add(-24*time.Hour), false), "/api/users", 200, "6"},
		{"ruolo assegnato un mese fa: bloccato", staff(11, t0.AddDate(0, 0, -30), false), "/api/users", 403, ""},
		{"ruolo vecchio ma 2FA attivo", staff(12, t0.AddDate(0, 0, -30), true), "/api/users", 200, ""},
		{"bloccato può leggere i permessi", staff(13, t0.AddDate(0, 0, -30), false), "/api/auth/permissions", 200, ""},
		{"bloccato può attivare il 2FA", staff(14, t0.AddDate(0, 0, -30), false), "/api/auth/2fa/setup", 200, ""},
		{"docente senza ruoli non è toccato", User{ID: 15, Email: "d@test.local", Role: RoleDocente, Status: StatusApproved, IsActive: true, CreatedAt: vecchio}, "/api/users", 200, ""},
	}
	for _, c := range casi {
		t.Run(c.nome, func(t *testing.T) {
			h := s.Authenticate(&fakeStore{users: map[int64]User{c.u.ID: c.u}})(okHandler)
			rec := do(h, http.MethodGet, c.path, "Bearer "+sign(t, s, c.u))
			if rec.Code != c.status || rec.Header().Get(HeaderTwoFAGraceDaysLeft) != c.graceHdr {
				t.Fatalf("stato %d, header %q; voglio %d, %q (%s)", rec.Code, rec.Header().Get(HeaderTwoFAGraceDaysLeft), c.status, c.graceHdr, rec.Body)
			}
		})
	}
}
