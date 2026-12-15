package usersapi_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
)

// Regola 1 dell'ADR-001: con users.manage anche la Segreteria gestisce gli
// utenti, ma non oltre il proprio livello.

func init() {
	seedUsers["segreteria"] = auth.User{ID: 20, Email: "segreteria@test.local", Role: auth.RoleDocente}
	seedUsers["delegato"] = auth.User{ID: 21, Email: "delegato@test.local", Role: auth.RoleDocente}
}

// seedStaff aggiunge una segreteria (id 20) e un delegato (id 21), docenti di
// base con i ruoli di sistema assegnati.
func seedStaff(t *testing.T, g *goServer) {
	t.Helper()
	ctx := context.Background()
	if _, err := g.pool.Exec(ctx, `INSERT INTO users (id, email, "firstName", "lastName", role, status, "isActive", "createdAt", "updatedAt")
		VALUES (20, 'segreteria@test.local', 'Sara', 'Segreteria', 'docente', 'approved', true, now(), now()),
		       (21, 'delegato@test.local', 'Dino', 'Delegato', 'docente', 'approved', true, now(), now())`); err != nil {
		t.Fatal(err)
	}
	if _, err := g.pool.Exec(ctx, `INSERT INTO access_user_roles ("userId", "roleId")
		SELECT 20, id FROM access_roles WHERE key = 'segreteria'
		UNION ALL SELECT 21, id FROM access_roles WHERE key = 'delegato'`); err != nil {
		t.Fatal(err)
	}
}

func TestIntegrazioneSegreteriaGestisceUtentiEntroIlSuoLivello(t *testing.T) {
	pool := newSeededDB(t, passwordHash(t))
	g := newGoServer(t, pool)
	seedStaff(t, g)

	casi := []struct {
		nome   string
		who    string
		method string
		path   string
		body   any
		want   int
	}{
		{"elenco", "segreteria", "GET", "/api/users", nil, http.StatusOK},
		{"modifica uno studente", "segreteria", "PUT", "/api/users/2", map[string]any{"firstName": "Nuovo"}, http.StatusOK},
		{"modifica un docente", "segreteria", "PUT", "/api/users/3", map[string]any{"lastName": "Cambiato"}, http.StatusOK},
		{"approva un docente in attesa", "segreteria", "POST", "/api/users/4/approve", nil, http.StatusOK},

		{"modifica un admin", "segreteria", "PUT", "/api/users/1", map[string]any{"firstName": "X"}, http.StatusForbidden},
		{"cambia la password a un admin", "segreteria", "PUT", "/api/users/5", map[string]any{"newPassword": "Password9!"}, http.StatusForbidden},
		{"approva/rifiuta un admin", "segreteria", "POST", "/api/users/11/approve", nil, http.StatusForbidden},
		{"elimina un admin", "segreteria", "DELETE", "/api/users/1", nil, http.StatusForbidden},
		{"promuove uno studente ad admin", "segreteria", "PUT", "/api/users/2", map[string]any{"role": "admin"}, http.StatusForbidden},
		{"crea un admin", "segreteria", "POST", "/api/users", map[string]any{
			"firstName": "A", "lastName": "B", "email": "nuovo.admin@test.local", "password": "Password1!", "role": "admin"}, http.StatusForbidden},
		{"approvazione in blocco con un admin", "segreteria", "POST", "/api/users/bulk-approve", map[string]any{"ids": []int{2, 11}, "action": "approve"}, http.StatusForbidden},
		{"eliminazione in blocco con un admin", "segreteria", "POST", "/api/users/bulk-delete", map[string]any{"ids": []int{8, 1}}, http.StatusForbidden},
		{"cambia la password al delegato", "segreteria", "PUT", "/api/users/21", map[string]any{"newPassword": "Password9!"}, http.StatusForbidden},
		{"riallinea i ruoli dai gruppi SSO", "segreteria", "POST", "/api/admin/users-overview/realign", map[string]any{"email": "docente@test.local"}, http.StatusForbidden},

		{"il delegato modifica la segreteria", "delegato", "PUT", "/api/users/20", map[string]any{"firstName": "Sandra"}, http.StatusOK},
		{"il delegato non tocca un admin", "delegato", "PUT", "/api/users/1", map[string]any{"firstName": "X"}, http.StatusForbidden},

		{"l'admin gestisce il delegato", "admin", "PUT", "/api/users/21", map[string]any{"firstName": "Dario"}, http.StatusOK},
	}
	for _, c := range casi {
		t.Run(c.nome, func(t *testing.T) {
			res := g.do(t, c.method, c.path, c.who, c.body)
			if res.status != c.want {
				t.Fatalf("%s %s come %s: stato %d, voglio %d: %s", c.method, c.path, c.who, res.status, c.want, res.body)
			}
		})
	}
}

// TestIntegrazioneLivelloNonScalfitoAlleRifiutate: un rifiuto non modifica i
// dati.
func TestIntegrazioneLivelloNonModificaIDati(t *testing.T) {
	pool := newSeededDB(t, passwordHash(t))
	g := newGoServer(t, pool)
	seedStaff(t, g)
	ctx := context.Background()

	var hashPrima string
	if err := pool.QueryRow(ctx, `SELECT "passwordHash" FROM users WHERE id = 5`).Scan(&hashPrima); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ method, path string }{{"PUT", "/api/users/5"}, {"DELETE", "/api/users/5"}} {
		g.do(t, c.method, c.path, "segreteria", map[string]any{"newPassword": "Password9!", "role": "studente"})
	}
	var hashDopo, role string
	var deleted *string
	if err := pool.QueryRow(ctx, `SELECT "passwordHash", role::text, "deletedAt"::text FROM users WHERE id = 5`).Scan(&hashDopo, &role, &deleted); err != nil {
		t.Fatal(err)
	}
	if hashDopo != hashPrima || role != "admin" || deleted != nil {
		t.Errorf("l'admin è stato toccato: password cambiata=%v ruolo=%s eliminato=%v", hashDopo != hashPrima, role, deleted != nil)
	}
}

// TestIntegrazioneRevocaDelRuoloVale: tolto il ruolo, la richiesta
// successiva è rifiutata (i permessi non stanno nel token).
func TestIntegrazioneRevocaDelRuoloVale(t *testing.T) {
	pool := newSeededDB(t, passwordHash(t))
	g := newGoServer(t, pool)
	seedStaff(t, g)

	if s := g.do(t, "GET", "/api/users", "segreteria", nil).status; s != http.StatusOK {
		t.Fatalf("prima della revoca: stato %d", s)
	}
	if _, err := pool.Exec(context.Background(), `DELETE FROM access_user_roles WHERE "userId" = 20`); err != nil {
		t.Fatal(err)
	}
	if s := g.do(t, "GET", "/api/users", "segreteria", nil).status; s != http.StatusForbidden {
		t.Fatalf("dopo la revoca: stato %d, voglio 403", s)
	}
}
