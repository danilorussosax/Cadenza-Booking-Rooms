package monteoreadminapi_test

import (
	"context"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/authapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/authstore"
)

// Integrazione su PostgreSQL senza la 1.x: le differenze volute (admin
// approvato, guardia del modulo senza cache, riattivazione dell'anno) e il
// contratto «area coordinatore» di e2e/contract/monte-ore.spec.ts.

func newEnv(t *testing.T) (*goServer, years) {
	t.Helper()
	y := newYears()
	pool := newSeededDB(t, y, passwordHash(t))
	return newGoServer(t, pool, nil), y
}

func exec1(t *testing.T, g *goServer, sql string) {
	t.Helper()
	if _, err := g.pool.Exec(context.Background(), sql); err != nil {
		t.Fatal(err)
	}
}

func TestIntegrazioneGuardiaDelModulo(t *testing.T) {
	g, _ := newEnv(t)
	if res := g.do(t, "GET", "/api/admin/monte-ore", "admin", nil); res.status != http.StatusOK {
		t.Fatalf("modulo attivo: %d %s", res.status, res.body)
	}
	exec1(t, g, `UPDATE institutes SET "moduleMonteOreEnabled" = false`)
	for _, who := range []string{"", "studente", "admin"} {
		res := g.do(t, "GET", "/api/admin/monte-ore/settings", who, nil)
		body := res.json(t)
		if res.status != http.StatusNotFound || body["code"] != "MODULE_DISABLED" || body["module"] != "monteOre" ||
			body["error"] != "Modulo non attivo per questa installazione" {
			t.Fatalf("modulo spento (%q): %d %s", who, res.status, res.body)
		}
	}
	// Senza istituti i moduli sono attivi.
	exec1(t, g, `UPDATE institutes SET "deletedAt" = now()`)
	if res := g.do(t, "GET", "/api/admin/monte-ore/amendments/pending/count", "admin", nil); res.status != http.StatusOK {
		t.Fatalf("senza istituti: %d %s", res.status, res.body)
	}
}

func TestIntegrazioneAdminApprovato(t *testing.T) {
	g, _ := newEnv(t)
	res := g.do(t, "GET", "/api/admin/monte-ore", "adminattesa", nil)
	if body := res.json(t); res.status != http.StatusForbidden || body["code"] != auth.CodeAccountPending {
		t.Fatalf("admin in attesa: %d %s", res.status, res.body)
	}
	exec1(t, g, `UPDATE users SET status = 'rejected' WHERE id = 5`)
	res = g.do(t, "POST", "/api/admin/monte-ore/1/approve", "adminattesa", map[string]any{})
	if body := res.json(t); res.status != http.StatusForbidden || body["code"] != auth.CodeAccountRejected {
		t.Fatalf("admin rifiutato: %d %s", res.status, res.body)
	}
	var status string
	if err := g.pool.QueryRow(context.Background(), `SELECT status::text FROM monte_ore_proposals WHERE id = 1`).Scan(&status); err != nil || status != "submitted" {
		t.Fatalf("la proposta non doveva cambiare: %s %v", status, err)
	}
}

func TestIntegrazioneRiattivazioneAnno(t *testing.T) {
	g, y := newEnv(t)
	path := "/api/admin/monte-ore/academic-years/" + url.PathEscape(y.A) + "/activate-for-teachers"
	for i, want := range []float64{0, 1} {
		res := g.do(t, "POST", path, "admin", map[string]any{})
		body := res.json(t)
		act, _ := body["activated"].(map[string]any)
		if res.status != http.StatusOK || act["isActiveForTeachers"] != true || body["deactivated"] != want {
			t.Fatalf("attivazione %d: %d %s", i+1, res.status, res.body)
		}
	}
	var active bool
	if err := g.pool.QueryRow(context.Background(), `SELECT "isActiveForTeachers" FROM monte_ore_settings WHERE id = 3`).Scan(&active); err != nil || !active {
		t.Fatalf("l'anno riattivato deve restare attivo: %v %v", active, err)
	}
}

func TestIntegrazioneCalendarioAtomico(t *testing.T) {
	g, y := newEnv(t)
	// Piano approvato e generato, poi una lezione già svolta: la sospensione
	// che la tocca fallisce (PAST_SLOT) e non lascia nulla.
	if res := g.do(t, "PATCH", "/api/admin/monte-ore/1/schedules/1", "admin", map[string]any{}); res.status != http.StatusOK {
		t.Fatalf("pattern: %d %s", res.status, res.body)
	}
	exec1(t, g, `UPDATE monte_ore_slots SET "isActive" = true WHERE "proposalId" = 1 AND "isLocked" = false`)
	res := g.do(t, "POST", "/api/admin/monte-ore/1/approve", "admin", map[string]any{
		"assignments": []any{map[string]any{"slotId": 4, "roomId": 2}},
	})
	if res.status != http.StatusOK {
		t.Fatalf("approvazione: %d %s", res.status, res.body)
	}
	exec1(t, g, `UPDATE bookings SET "checkedInAt" = now() WHERE origin = 'monte_ore' AND "startTime" = (SELECT min("startTime") FROM bookings WHERE origin = 'monte_ore')`)
	mon1 := ds(y.AStart)
	res = g.do(t, "POST", "/api/admin/monte-ore/suspensions", "admin", map[string]any{
		"academicYear": y.A, "name": "Chiusura", "dateFrom": mon1, "dateTo": mon1, "confirmImpact": true, "applyToAllBookings": true,
	})
	if body := res.json(t); res.status != http.StatusBadRequest || body["code"] != "PAST_SLOT" {
		t.Fatalf("sospensione di una lezione svolta: %d %s", res.status, res.body)
	}
	var n int
	if err := g.pool.QueryRow(context.Background(), `SELECT (SELECT count(*) FROM monte_ore_suspensions WHERE name = 'Chiusura')
		+ (SELECT count(*) FROM booking_rule_exceptions) + (SELECT count(*) FROM mail_outbox)
		+ (SELECT count(*) FROM monte_ore_amendments)`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("righe rimaste dopo il fallimento: %d %v", n, err)
	}
}

// TestIntegrazioneContrattoAreaCoordinatore riproduce le asserzioni del
// contratto «area coordinatore» e, con CADENZA_CONFRONTO_1X=1, npx e
// e2e/node_modules, esegue lo spec Playwright vero contro le rotte Go (con
// il login di authapi).
func TestIntegrazioneContrattoAreaCoordinatore(t *testing.T) {
	y := newYears()
	pool := newSeededDB(t, y, passwordHash(t))
	if _, err := pool.Exec(context.Background(), `UPDATE users SET "twoFaEnabled" = false, "createdAt" = now() WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	g := newGoServer(t, pool, func(mux *http.ServeMux, svc *auth.Service) {
		authapi.Register(mux, authapi.Deps{Auth: svc, RequireAuth: svc.Authenticate(authstore.Store{})})
	})
	res := g.do(t, "GET", "/api/admin/monte-ore", "admin", nil)
	if list, ok := res.json(t)["proposals"].([]any); res.status != http.StatusOK || !ok {
		t.Fatalf("admin: %d %s", res.status, res.body)
	} else if len(list) == 0 {
		t.Fatal("admin: nessuna proposta")
	}
	res = g.do(t, "GET", "/api/admin/monte-ore", "docente", nil)
	if body := res.json(t); res.status != http.StatusForbidden || body["error"] == "" {
		t.Fatalf("docente: %d %s", res.status, res.body)
	}

	if os.Getenv(EnvConfronto1x) != "1" {
		return
	}
	root := moduleRoot(t)
	npx, err := exec.LookPath("npx")
	if err != nil {
		t.Skip("npx non trovato: spec Playwright saltato")
	}
	if _, err := os.Stat(filepath.Join(root, "e2e", "node_modules", "@playwright")); err != nil {
		t.Skip("e2e/node_modules assente: spec Playwright saltato")
	}
	cmd := exec.Command(npx, "playwright", "test", "--project=contract", "contract/monte-ore.spec.ts", "--grep", "area coordinatore")
	cmd.Dir = filepath.Join(root, "e2e")
	cmd.Env = append(os.Environ(), "CONTRACT_BASE_URL="+g.srv.URL, "CI=")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("contratto Playwright: %v\n%s", err, out)
	}
	t.Logf("contratto Playwright:\n%s", out)
}
