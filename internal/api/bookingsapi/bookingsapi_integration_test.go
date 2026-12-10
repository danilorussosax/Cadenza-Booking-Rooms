package bookingsapi_test

import (
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/booking"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/booking/lifecycle/lifecycletest"
)

func TestIntegrazioneCrea(t *testing.T) {
	e := newEnv(t, envOptions{})
	s := slotBody(21, 10)
	res := e.do(t, "POST", "/api/bookings", auth.RoleStudente, with(s, "roomId", 1, "type", "studio_individuale", "purpose", "  ripasso  "))
	if res.status != http.StatusCreated {
		t.Fatalf("stato %d: %s", res.status, res.body)
	}
	b := res.json(t)["booking"].(map[string]any)
	for _, k := range []string{"id", "userId", "roomId", "startTime", "endTime", "type", "status", "purpose", "notes",
		"cancelledAt", "cancelReason", "reminderSentAt", "checkedInAt", "autoCancelledAt", "recurrenceId", "origin",
		"createdAt", "updatedAt", "deletedAt", "user", "room"} {
		if _, ok := b[k]; !ok {
			t.Errorf("manca %q", k)
		}
	}
	if _, ok := b["checkInToken"]; ok {
		t.Error("checkInToken non fa parte del modello della 1.x")
	}
	if b["status"] != "confirmed" || b["origin"] != "manual" || b["purpose"] != "ripasso" || b["userId"] != float64(2) ||
		b["startTime"] != s["startTime"] || b["endTime"] != s["endTime"] {
		t.Fatalf("prenotazione: %v", b)
	}
	user := b["user"].(map[string]any)
	if len(user) != 8 || user["firstName"] != "Stud" || user["notifyOnCancellation"] != true {
		t.Fatalf("user: %v", user)
	}
	room := b["room"].(map[string]any)
	if _, ok := room["qrToken"]; ok {
		t.Fatal("il qrToken dell'aula non deve uscire")
	}
	if room["building"].(map[string]any)["name"] != "Edificio A" {
		t.Fatalf("room: %v", room)
	}
	if res.header.Get("Content-Type") != "application/json; charset=utf-8" {
		t.Fatalf("Content-Type %q", res.header.Get("Content-Type"))
	}

	// Aula con approvazione: pending per i non-admin.
	res = e.do(t, "POST", "/api/bookings", auth.RoleDocente, with(slotBody(21, 12), "roomId", 3))
	if res.status != 201 || res.json(t)["booking"].(map[string]any)["status"] != "pending_approval" {
		t.Fatalf("aula con approvazione: %d %s", res.status, res.body)
	}
}

func TestIntegrazioneValidazioneCorpo(t *testing.T) {
	e := newEnv(t, envOptions{})
	cases := []struct {
		name string
		body any
		want string
	}{
		{"vuoto", map[string]any{},
			`{"error":"Validazione fallita","details":[` +
				`{"type":"field","msg":"Invalid value","path":"roomId","location":"body"},` +
				`{"type":"field","msg":"Invalid value","path":"startTime","location":"body"},` +
				`{"type":"field","msg":"Invalid value","path":"endTime","location":"body"}]}`},
		{"tipo e onBehalfOf", with(slotBody(25, 10), "roomId", "1", "type", "studio", "onBehalfOfUserId", 1.5),
			`{"error":"Validazione fallita","details":[` +
				`{"type":"field","value":"studio","msg":"Invalid value","path":"type","location":"body"},` +
				`{"type":"field","value":1.5,"msg":"Invalid value","path":"onBehalfOfUserId","location":"body"}]}`},
		{"date non ISO", map[string]any{"roomId": 1, "startTime": "domani", "endTime": 12},
			`{"error":"Validazione fallita","details":[` +
				`{"type":"field","value":"domani","msg":"Invalid value","path":"startTime","location":"body"},` +
				`{"type":"field","value":12,"msg":"Invalid value","path":"endTime","location":"body"}]}`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			res := e.do(t, "POST", "/api/bookings", auth.RoleStudente, c.body)
			if res.status != 400 || string(res.body) != c.want+"\n" {
				t.Fatalf("%d\n got %s\nwant %s", res.status, res.body, c.want)
			}
		})
	}
	// Fine prima dell'inizio: il validatore risponde BOOKING_INVALID con issues.
	s := slotBody(23, 12)
	res := e.do(t, "POST", "/api/bookings", auth.RoleStudente, map[string]any{"roomId": 1, "startTime": s["endTime"], "endTime": s["startTime"]})
	body := res.json(t)
	if res.status != 400 || body["code"] != "BOOKING_INVALID" || len(body["issues"].([]any)) != 1 {
		t.Fatalf("%d %s", res.status, res.body)
	}
	if _, ok := body["suggestions"]; ok {
		t.Fatal("suggestions solo per BOOKING_CONFLICT")
	}
	// JSON malformato: 400 senza codice.
	req, _ := http.NewRequest("POST", e.srv.URL+"/api/bookings", strings.NewReader(`{"roomId":`))
	req.Header.Set("Authorization", "Bearer studente")
	req.Header.Set("Content-Type", "application/json")
	if r, err := e.srv.Client().Do(req); err != nil || r.StatusCode != 400 {
		t.Fatalf("JSON malformato: %v %v", err, r)
	} else {
		_ = r.Body.Close()
	}
	if r := e.do(t, "POST", "/api/bookings", "", map[string]any{}); r.status != 401 {
		t.Fatalf("senza token: %d", r.status)
	}
}

func TestIntegrazioneAccesso(t *testing.T) {
	e := newEnv(t, envOptions{})
	for who, want := range map[string]string{
		"pending":    `{"error":"Account in attesa di approvazione","code":"ACCOUNT_PENDING"}`,
		"senzacorso": `{"error":"Profilo incompleto: seleziona il corso prima di proseguire","code":"INCOMPLETE_PROFILE"}`,
	} {
		for _, req := range [][2]string{{"POST", "/api/bookings"}, {"PUT", "/api/bookings/1"}} {
			res := e.do(t, req[0], req[1], who, with(slotBody(21, 10), "roomId", 1))
			if res.status != 403 || string(res.body) != want {
				t.Errorf("%s %s come %s: %d %s", req[0], req[1], who, res.status, res.body)
			}
		}
	}
	for _, path := range []string{"/api/bookings/1/approve", "/api/bookings/1/reject"} {
		res := e.do(t, "POST", path, auth.RoleDocente, nil)
		if res.status != 403 || string(res.body) != `{"error":"Accesso negato: permessi insufficienti"}` {
			t.Errorf("%s come docente: %d %s", path, res.status, res.body)
		}
	}
}

func TestIntegrazioneConflitto(t *testing.T) {
	sug := &lifecycletest.Suggester{Fixed: []booking.Suggestion{{
		RoomID: 2, Start: time.Date(2027, 1, 2, 10, 0, 0, 0, time.UTC), End: time.Date(2027, 1, 2, 11, 0, 0, 0, time.UTC), Reason: "similar_room_same_time",
	}}}
	e := newEnv(t, envOptions{suggester: sug})
	s := slotBody(22, 11)
	first := e.do(t, "POST", "/api/bookings", auth.RoleStudente, with(s, "roomId", 1))
	if first.status != 201 {
		t.Fatalf("%d %s", first.status, first.body)
	}
	id := first.json(t)["booking"].(map[string]any)["id"]

	want := fmt.Sprintf(`{"error":"Aula già prenotata in questa fascia oraria","code":"BOOKING_CONFLICT",`+
		`"conflictsWith":{"bookingId":%v,"ownerLabel":%%s},"issues":["Aula già prenotata in questa fascia oraria"],`+
		`"suggestions":[{"roomId":2,"startTime":"2027-01-02T10:00:00.000Z","endTime":"2027-01-02T11:00:00.000Z","reason":"similar_room_same_time"}]}`, id)
	// Il docente vede il nome del proprietario, lo studente no.
	for who, label := range map[string]string{auth.RoleDocente: `"Stud Ente"`, auth.RoleAdmin: `"Stud Ente"`} {
		res := e.do(t, "POST", "/api/bookings", who, with(s, "roomId", 1, "type", "lezione"))
		if res.status != 400 || string(res.body) != fmt.Sprintf(want, label)+"\n" {
			t.Fatalf("%s: %d\n got %s\nwant %s", who, res.status, res.body, fmt.Sprintf(want, label))
		}
	}
	other := slotBody(22, 14)
	if r := e.do(t, "POST", "/api/bookings", auth.RoleDocente, with(other, "roomId", 1)); r.status != 201 {
		t.Fatal(r.status)
	}
	res := e.do(t, "POST", "/api/bookings", auth.RoleStudente, with(other, "roomId", 1))
	if cw := res.json(t)["conflictsWith"].(map[string]any); res.status != 400 || cw["ownerLabel"] != nil {
		t.Fatalf("studente: %d %s", res.status, res.body)
	}
}

func TestIntegrazioneSuggesterLento(t *testing.T) {
	// Il Suggester impiega 2 s: la risposta parte entro il tempo massimo con
	// suggestions vuote, e la connessione resta valida per le richieste dopo.
	sug := &lifecycletest.Suggester{Delay: 2 * time.Second}
	e := newEnv(t, envOptions{suggester: sug, suggestTimeout: 100 * time.Millisecond})
	s := slotBody(22, 9)
	if r := e.do(t, "POST", "/api/bookings", auth.RoleStudente, with(s, "roomId", 1)); r.status != 201 {
		t.Fatal(r.status)
	}
	begin := time.Now()
	res := e.do(t, "POST", "/api/bookings", auth.RoleDocente, with(s, "roomId", 1))
	elapsed := time.Since(begin)
	body := res.json(t)
	if res.status != 400 || body["code"] != "BOOKING_CONFLICT" || len(body["suggestions"].([]any)) != 0 || body["conflictsWith"] == nil {
		t.Fatalf("%d %s", res.status, res.body)
	}
	if elapsed > time.Second {
		t.Fatalf("risposta dopo %v: il tempo massimo del Suggester non è stato rispettato", elapsed)
	}
	if r := e.do(t, "POST", "/api/bookings", auth.RoleDocente, with(slotBody(22, 15), "roomId", 1)); r.status != 201 {
		t.Fatalf("richiesta successiva: %d %s", r.status, r.body)
	}
}

func TestIntegrazioneConcorrenzaHTTP(t *testing.T) {
	for _, mode := range []struct {
		name   string
		check  bool
		status int
	}{{"validatore", true, 400}, {"vincolo EXCLUDE", false, 409}} {
		t.Run(mode.name, func(t *testing.T) {
			e := newEnv(t, envOptions{validator: &lifecycletest.Validator{CheckConflicts: mode.check}})
			s := slotBody(27, 9)
			who := []string{auth.RoleStudente, auth.RoleDocente, auth.RoleAdmin}
			const n = 12
			results := make([]response, n)
			var wg sync.WaitGroup
			gate := make(chan struct{})
			for i := range n {
				wg.Go(func() {
					<-gate
					results[i] = e.do(t, "POST", "/api/bookings", who[i%3], with(s, "roomId", 2, "type", "prova"))
				})
			}
			close(gate)
			wg.Wait()
			created := 0
			for _, r := range results {
				switch r.status {
				case 201:
					created++
				case mode.status:
					if body := r.json(t); body["code"] != "BOOKING_CONFLICT" || body["suggestions"] == nil {
						t.Errorf("perdente: %s", r.body)
					}
				default:
					t.Errorf("stato inatteso %d: %s", r.status, r.body)
				}
			}
			if created != 1 {
				t.Fatalf("201: %d, attesa esattamente 1", created)
			}
		})
	}
}

func TestIntegrazioneAnnullo(t *testing.T) {
	e := newEnv(t, envOptions{})
	s := slotBody(26, 15)
	created := e.do(t, "POST", "/api/bookings", auth.RoleStudente, with(s, "roomId", 1))
	id := int(created.json(t)["booking"].(map[string]any)["id"].(float64))
	path := fmt.Sprintf("/api/bookings/%d", id)

	// Altrui: 403 senza code, come la 1.x.
	if r := e.do(t, "DELETE", path, auth.RoleDocente, nil); r.status != 403 ||
		string(r.body) != `{"error":"Non sei il proprietario della prenotazione"}`+"\n" {
		t.Fatalf("altrui: %d %s", r.status, r.body)
	}
	for _, p := range []string{"/api/bookings/999999", "/api/bookings/abc"} {
		if r := e.do(t, "DELETE", p, auth.RoleStudente, nil); r.status != 404 || string(r.body) != `{"error":"Prenotazione non trovata"}`+"\n" {
			t.Fatalf("%s: %d %s", p, r.status, r.body)
		}
	}
	first := e.do(t, "DELETE", path, auth.RoleStudente, map[string]any{"reason": "malato"})
	fb := first.json(t)
	b := fb["booking"].(map[string]any)
	if first.status != 200 || fb["message"] != "Prenotazione cancellata" || b["status"] != "cancelled" || b["cancelReason"] != "malato" || b["cancelledAt"] == nil {
		t.Fatalf("annullo: %d %s", first.status, first.body)
	}
	if _, ok := b["user"]; ok {
		t.Fatal("la risposta dell'annullo non ha include")
	}
	again := e.do(t, "DELETE", path, auth.RoleStudente, nil)
	if again.status != 200 || again.json(t)["booking"].(map[string]any)["cancelledAt"] != b["cancelledAt"] {
		t.Fatalf("secondo annullo: %d %s", again.status, again.body)
	}
	if e.mailer.Calls() != 2 { // conferma + un solo annullo
		t.Fatalf("mail: %d", e.mailer.Calls())
	}
	if r := e.do(t, "POST", "/api/bookings", auth.RoleDocente, with(s, "roomId", 1)); r.status != 201 {
		t.Fatalf("slot liberato: %d %s", r.status, r.body)
	}
}

func TestIntegrazioneModifica(t *testing.T) {
	e := newEnv(t, envOptions{})
	created := e.do(t, "POST", "/api/bookings", auth.RoleStudente, with(slotBody(28, 10), "roomId", 1, "purpose", "a"))
	id := int(created.json(t)["booking"].(map[string]any)["id"].(float64))
	path := fmt.Sprintf("/api/bookings/%d", id)

	s := slotBody(28, 16)
	res := e.do(t, "PUT", path, auth.RoleStudente, with(s, "notes", "nuove note", "purpose", nil))
	b := res.json(t)["booking"].(map[string]any)
	if res.status != 200 || b["startTime"] != s["startTime"] || b["notes"] != "nuove note" || b["purpose"] != "a" {
		t.Fatalf("modifica: %d %s", res.status, res.body)
	}
	for _, c := range []struct {
		who, path string
		body      any
		status    int
		want      string
	}{
		{auth.RoleDocente, path, map[string]any{}, 403, `{"error":"Non autorizzato"}`},
		{auth.RoleStudente, "/api/bookings/999999", map[string]any{}, 404, `{"error":"Prenotazione non trovata"}`},
		{auth.RoleStudente, path, map[string]any{"startTime": "ieri"}, 400,
			`{"error":"Date non valide","code":"BOOKING_INVALID","issues":["Date non valide"]}`},
		{auth.RoleAdmin, path, map[string]any{"userId": 999}, 400, `{"error":"Utente target non trovato","code":"USER_NOT_FOUND"}`},
		{auth.RoleStudente, path, map[string]any{"type": "studio"}, 400,
			`{"error":"Validazione fallita","code":"VALIDATION_FAILED","details":[{"field":"type","message":"Tipo di prenotazione non valido"}]}`},
	} {
		r := e.do(t, "PUT", c.path, c.who, c.body)
		if r.status != c.status || string(r.body) != c.want+"\n" {
			t.Errorf("PUT %s come %s: %d %s, atteso %d %s", c.path, c.who, r.status, r.body, c.status, c.want)
		}
	}
}

func TestIntegrazioneApprovaRifiuta(t *testing.T) {
	e := newEnv(t, envOptions{})
	s := slotBody(29, 10)
	p1 := e.do(t, "POST", "/api/bookings", auth.RoleStudente, with(s, "roomId", 3))
	p2 := e.do(t, "POST", "/api/bookings", auth.RoleDocente, with(s, "roomId", 3))
	id1 := int(p1.json(t)["booking"].(map[string]any)["id"].(float64))
	id2 := int(p2.json(t)["booking"].(map[string]any)["id"].(float64))

	res := e.do(t, "POST", fmt.Sprintf("/api/bookings/%d/approve", id1), auth.RoleAdmin, nil)
	b := res.json(t)["booking"].(map[string]any)
	if res.status != 200 || b["status"] != "confirmed" || b["user"] == nil || b["room"] == nil {
		t.Fatalf("approve: %d %s", res.status, res.body)
	}
	for _, c := range []struct{ path, want string }{
		{fmt.Sprintf("/api/bookings/%d/approve", id1), `{"error":"La prenotazione non è in attesa di approvazione","code":"BOOKING_INVALID_STATE"}`},
		{fmt.Sprintf("/api/bookings/%d/approve", id2), `{"error":"Slot non più disponibile: nel frattempo è stata confermata un'altra prenotazione","code":"BOOKING_CONFLICT"}`},
		{"/api/bookings/999999/approve", `{"error":"Prenotazione non trovata","code":"NOT_FOUND"}`},
		{"/api/bookings/999999/reject", `{"error":"Prenotazione non trovata","code":"NOT_FOUND"}`},
	} {
		if r := e.do(t, "POST", c.path, auth.RoleAdmin, nil); string(r.body) != c.want+"\n" {
			t.Errorf("%s: %d %s", c.path, r.status, r.body)
		}
	}
	res = e.do(t, "POST", fmt.Sprintf("/api/bookings/%d/reject", id2), auth.RoleAdmin, map[string]any{"reason": "  sala occupata  "})
	b = res.json(t)["booking"].(map[string]any)
	if res.status != 200 || b["status"] != "cancelled" || b["cancelReason"] != "sala occupata" || b["user"] == nil {
		t.Fatalf("reject: %d %s", res.status, res.body)
	}
}

func TestIntegrazionePerContoDi(t *testing.T) {
	e := newEnv(t, envOptions{})
	res := e.do(t, "POST", "/api/bookings", auth.RoleAdmin, with(slotBody(30, 10), "roomId", 3, "onBehalfOfUserId", 2))
	b := res.json(t)["booking"].(map[string]any)
	// Per conto di altri: proprietario lo studente, confermata perché a
	// prenotare è un admin.
	if res.status != 201 || b["userId"] != float64(2) || b["status"] != "confirmed" {
		t.Fatalf("%d %s", res.status, res.body)
	}
	for id, want := range map[any]string{
		999:   `{"error":"Utente target non trovato","code":"USER_NOT_FOUND"}`,
		"4":   `{"error":"Utente target non approvato o non attivo","code":"USER_NOT_AVAILABLE"}`,
		nil:   "", // null: ignorato, prenota per sé
		"+1":  "", // se stesso
		"007": "VALID_FAIL",
	} {
		r := e.do(t, "POST", "/api/bookings", auth.RoleAdmin, with(slotBody(30, 12), "roomId", 1, "onBehalfOfUserId", id))
		switch want {
		case "":
			if r.status != 201 || r.json(t)["booking"].(map[string]any)["userId"] != float64(1) {
				t.Errorf("%v: %d %s", id, r.status, r.body)
			}
			e.do(t, "DELETE", fmt.Sprintf("/api/bookings/%v", r.json(t)["booking"].(map[string]any)["id"]), auth.RoleAdmin, nil)
		case "VALID_FAIL":
			if r.status != 400 || r.json(t)["error"] != "Validazione fallita" {
				t.Errorf("%v: %d %s", id, r.status, r.body)
			}
		default:
			if r.status != 400 || string(r.body) != want+"\n" {
				t.Errorf("%v: %d %s", id, r.status, r.body)
			}
		}
	}
	// Un non-admin: il campo è ignorato.
	r := e.do(t, "POST", "/api/bookings", auth.RoleDocente, with(slotBody(30, 15), "roomId", 1, "onBehalfOfUserId", 2))
	if r.status != 201 || r.json(t)["booking"].(map[string]any)["userId"] != float64(3) {
		t.Fatalf("docente: %d %s", r.status, r.body)
	}
}
