package monteoreapi_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/monteoreapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
)

// expect controlla stato e, se indicato, il codice d'errore.
func expect(t *testing.T, res response, status int, code string) map[string]any {
	t.Helper()
	if res.status != status {
		t.Fatalf("stato %d, atteso %d: %s", res.status, status, res.body)
	}
	body := res.json(t)
	if code != "" && body["code"] != code {
		t.Fatalf("codice %v, atteso %s: %s", body["code"], code, res.body)
	}
	return body
}

// TestIntegrazioneAdminNonApprovato: un admin pending o rejected non è admin
// (decisione del 10/12): sulle rotte /me* riceve il 403 dello stato del suo
// account e GET /academic-years gli mostra la vista del docente. La 1.x lo
// lascia passare come admin.
func TestIntegrazioneAdminNonApprovato(t *testing.T) {
	c := newCalendario()
	pool := newSeededDB(t, c)
	g := newGoServer(t, pool)

	for _, r := range rotte {
		if strings.HasSuffix(r[1], "/academic-years") {
			continue
		}
		var body any
		if r[0] != "GET" {
			body = map[string]any{}
		}
		expect(t, g.do(t, r[0], r[1], "adminattesa", body), http.StatusForbidden, auth.CodeAccountPending)
	}
	anni := expect(t, g.do(t, "GET", mo+"/academic-years", "adminattesa", nil), http.StatusOK, "")
	if items := anni["items"].([]any); len(items) != 1 || items[0].(map[string]any)["academicYear"] != c.Cur {
		t.Fatalf("vista del docente attesa: %v", anni)
	}

	if _, err := pool.Exec(context.Background(), `UPDATE users SET status = 'rejected' WHERE id = 6`); err != nil {
		t.Fatal(err)
	}
	expect(t, g.do(t, "GET", mo+"/me", "adminattesa", nil), http.StatusForbidden, auth.CodeAccountRejected)

	// Nessuna proposta creata per l'admin non approvato.
	var n int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM monte_ore_proposals WHERE "userId" = 6`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("%d proposte per l'admin non approvato", n)
	}

	// L'admin approvato vede tutti gli anni.
	admin := expect(t, g.do(t, "GET", mo+"/academic-years", "admin", nil), http.StatusOK, "")
	if items := admin["items"].([]any); len(items) < 3 {
		t.Fatalf("vista dell'admin attesa: %v", admin)
	}
}

// TestIntegrazioneModuloSpento: con il flag dell'istituto spento ogni rotta
// risponde 404 MODULE_DISABLED, anche senza login; senza istituto il modulo
// è attivo. Il flag si legge a ogni richiesta.
func TestIntegrazioneModuloSpento(t *testing.T) {
	pool := newSeededDB(t, newCalendario())
	g := newGoServer(t, pool)
	ctx := context.Background()

	if _, err := pool.Exec(ctx, `UPDATE institutes SET "moduleMonteOreEnabled" = false`); err != nil {
		t.Fatal(err)
	}
	for _, r := range rotte {
		for _, who := range []string{"", "docente"} {
			res := g.do(t, r[0], r[1], who, nil)
			body := expect(t, res, http.StatusNotFound, "MODULE_DISABLED")
			if body["module"] != "monteOre" || body["error"] != "Modulo non attivo per questa installazione" {
				t.Fatalf("%s %s: %s", r[0], r[1], res.body)
			}
		}
	}
	// Istituto cancellato: nessun istituto attivo, modulo attivo come nella 1.x.
	if _, err := pool.Exec(ctx, `UPDATE institutes SET "deletedAt" = now()`); err != nil {
		t.Fatal(err)
	}
	expect(t, g.do(t, "GET", mo+"/me", "docente", nil), http.StatusOK, "")
}

// TestIntegrazioneFlussoDocente: bozza, griglia, invio e variazioni sul
// piano approvato, con i codici della 1.x.
func TestIntegrazioneFlussoDocente(t *testing.T) {
	c := newCalendario()
	pool := newSeededDB(t, c)
	g := newGoServer(t, pool)
	ctx := context.Background()

	expect(t, g.do(t, "GET", mo+"/me", "studente", nil), http.StatusForbidden, "")
	expect(t, g.do(t, "GET", mo+"/me", "", nil), http.StatusUnauthorized, "")

	me := expect(t, g.do(t, "GET", mo+"/me", "vera", nil), http.StatusOK, "")
	wf := me["proposal"].(map[string]any)["workflow"].(map[string]any)
	if wf["ready"] != false || !strings.Contains(fmt.Sprint(wf["blockers"]), "EMPTY_PATTERN") {
		t.Fatalf("workflow della bozza vuota: %v", wf)
	}
	expect(t, g.do(t, "POST", mo+"/me/submit", "vera", map[string]any{}), http.StatusBadRequest, "EMPTY_PATTERN")

	for _, day := range []int{1, 3} {
		sc := expect(t, g.do(t, "POST", mo+"/me/schedules", "vera", map[string]any{
			"dayOfWeek": day, "startTime": "10:00", "endTime": "12:00", "roomId": 1}), http.StatusCreated, "")
		if sc["schedule"].(map[string]any)["bookingType"] != "lezione" {
			t.Fatalf("tipo predefinito atteso: %v", sc)
		}
	}
	res := expect(t, g.do(t, "POST", mo+"/me/regenerate-slots", "vera", map[string]any{}), http.StatusOK, "")
	if res["result"].(map[string]any)["total"].(float64) == 0 {
		t.Fatalf("griglia vuota: %v", res)
	}
	expect(t, g.do(t, "POST", mo+"/me/slots/select", "vera", map[string]any{
		"dateFrom": ds(c.Start), "dateTo": ds(c.End), "isActive": true}), http.StatusOK, "")
	sub := expect(t, g.do(t, "POST", mo+"/me/submit", "vera", map[string]any{}), http.StatusOK, "")
	if sub["proposal"].(map[string]any)["status"] != "submitted" {
		t.Fatalf("invio: %v", sub)
	}

	if _, err := pool.Exec(ctx, `UPDATE monte_ore_proposals SET status = 'approved' WHERE "userId" = 7`); err != nil {
		t.Fatal(err)
	}
	var slotID int64
	if err := pool.QueryRow(ctx, `SELECT s.id FROM monte_ore_slots s JOIN monte_ore_proposals p ON p.id = s."proposalId"
		WHERE p."userId" = 7 AND s."isActive" AND NOT s."isLocked" ORDER BY s.date LIMIT 1`).Scan(&slotID); err != nil {
		t.Fatal(err)
	}
	path := fmt.Sprintf("%s/me/slots/%d/change-time", mo, slotID)
	body := map[string]any{"startTime": "10:30", "requestKey": "orario-0001"}
	first := g.do(t, "POST", path, "vera", body)
	a := expect(t, first, http.StatusCreated, "")["amendment"].(map[string]any)
	if a["kind"] != "change_time" || a["status"] != "pending" || a["idempotencyKey"] != fmt.Sprintf("%v:orario-0001", a["proposalId"]) {
		t.Fatalf("variazione: %v", a)
	}
	// Chiavi nell'ordine di create; la ripetizione restituisce la stessa
	// variazione nell'ordine delle colonne.
	if !strings.HasPrefix(string(first.body), `{"amendment":{"id":`) || !strings.Contains(string(first.body), `"kind":"change_time","payload":`) {
		t.Fatalf("ordine delle chiavi di una variazione creata: %s", first.body)
	}
	again := g.do(t, "POST", path, "vera", body)
	if expect(t, again, http.StatusCreated, "")["amendment"].(map[string]any)["id"] != a["id"] ||
		!strings.Contains(string(again.body), `"kind":"change_time","beforeSnapshot":`) {
		t.Fatalf("richiesta ripetuta: %s", again.body)
	}
	expect(t, g.do(t, "POST", path, "vera", map[string]any{"startTime": "10:45", "requestKey": "orario-0001"}),
		http.StatusConflict, "REQUEST_KEY_REUSED")

	list := expect(t, g.do(t, "GET", mo+"/me/amendments", "vera", nil), http.StatusOK, "")
	budget := list["budget"].(map[string]any)
	if budget["used"] != 1.0 || budget["maximum"] != 3.0 || budget["remaining"] != 2.0 {
		t.Fatalf("budget: %v", budget)
	}
	if am := list["amendments"].([]any); len(am) != 1 || am[0].(map[string]any)["emailStatus"] != "sent" {
		t.Fatalf("variazioni: %v", list["amendments"])
	}
}

// TestIntegrazioneIDNonNumerico: un id che PostgreSQL non legge come INTEGER
// risponde come un id inesistente (la 1.x risponde 500).
func TestIntegrazioneIDNonNumerico(t *testing.T) {
	pool := newSeededDB(t, newCalendario())
	g := newGoServer(t, pool)
	expect(t, g.do(t, "GET", mo+"/me", "docente", nil), http.StatusOK, "")
	expect(t, g.do(t, "PATCH", mo+"/me/schedules/abc", "docente", map[string]any{}), http.StatusNotFound, "NOT_FOUND")
	expect(t, g.do(t, "POST", mo+"/me/slots/9999999999/toggle", "docente", map[string]any{}), http.StatusNotFound, "")
	expect(t, g.do(t, "POST", mo+"/me/slots/x/change-time", "docente", map[string]any{"startTime": "10:00"}), http.StatusNotFound, "")
}

func TestRegisterDipendenzeObbligatorie(t *testing.T) {
	for name, deps := range map[string]monteoreapi.Deps{
		"senza Authenticate": {},
		"senza Service":      {Authenticate: func(h http.Handler) http.Handler { return h }},
	} {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Fatal("panic atteso")
				}
			}()
			monteoreapi.Register(http.NewServeMux(), deps)
		})
	}
}
