package analyticsapi_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/simplepdf"
)

func decode(t *testing.T, body []byte) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(body, &m); err != nil {
		t.Fatalf("JSON non valido: %v\n%s", err, body)
	}
	return m
}

func jsonOf(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// TestIntegrazionePermessi: solo un admin approvato.
func TestIntegrazionePermessi(t *testing.T) {
	env := newGoEnv(t, mustLoc(t, "Europe/Rome"), seedSQL(time.Now()))
	for _, path := range []string{"/api/admin/analytics", "/api/admin/analytics/export.csv", "/api/admin/analytics/export.pdf"} {
		for who, want := range map[string]int{"": 401, "studente": 403, "docente": 403, "pending": 403, "admin": 200} {
			if res := env.Do(t, "GET", path, who, nil); res.Status != want {
				t.Errorf("%s come %q: stato %d, atteso %d (%s)", path, who, res.Status, want, res.Body)
			}
		}
	}
	res := env.Do(t, "GET", "/api/admin/analytics", "pending", nil)
	if m := decode(t, res.Body); m["code"] != "ACCOUNT_PENDING" {
		t.Errorf("admin in attesa: %s", res.Body)
	}
}

// TestIntegrazioneStatisticheRoma: le cifre di marzo 2026 a Roma, calcolate
// a mano dai dati di seedSQL.
func TestIntegrazioneStatisticheRoma(t *testing.T) {
	env := newGoEnv(t, mustLoc(t, "Europe/Rome"), seedSQL(time.Now()))
	res := env.Do(t, "GET", "/api/admin/analytics?dateFrom=2026-03-01&dateTo=2026-03-31", "admin", nil)
	if res.Status != 200 {
		t.Fatalf("stato %d: %s", res.Status, res.Body)
	}
	m := decode(t, res.Body)
	checks := map[string]string{
		"range":   `{"from":"2026-02-28T23:00:00.000Z","to":"2026-03-31T21:59:59.999Z"}`,
		"summary": `{"confirmedBookings":9,"ghostedBookings":2,"noShowRatePct":16.7,"totalCreated":12}`,
		"topRooms": `[{"count":1,"hours":3.3,"roomId":4},` +
			`{"building":"Sede Centrale","count":3,"floor":"Primo","hours":2.6,"name":"Aula, \"Grande\"","roomId":2},` +
			`{"building":"Sede Centrale","count":2,"floor":"Piano Terra","hours":2.5,"name":"Aula 1","roomId":1},` +
			`{"count":1,"floor":"Terra","hours":1.3,"name":"Aula Vecchia","roomId":3},` +
			`{"building":"Sede Centrale","count":2,"floor":"Terra","hours":0.9,"name":"Sala Concerti","roomId":5}]`,
		"topUsers": `[{"count":1,"hours":3.3,"userId":6},` +
			`{"count":3,"email":"docente2@test.local","firstName":"Doc","hours":2.3,"lastName":"Due","matricola":null,"role":"docente","userId":5},` +
			`{"count":2,"email":"docente@test.local","firstName":"Doc","hours":2,"lastName":"Ente","matricola":"DOC,01","role":"docente","userId":3},` +
			`{"count":2,"email":"studente@test.local","firstName":"Stud","hours":1.8,"lastName":"Ente","matricola":"STU001","role":"studente","userId":2},` +
			`{"count":1,"email":"senza@test.local","firstName":"Senza","hours":1.3,"lastName":"Matricola","matricola":null,"role":"docente","userId":7}]`,
	}
	for k, want := range checks {
		if got := jsonOf(t, m[k]); got != want {
			t.Errorf("%s:\n got %s\nwant %s", k, got, want)
		}
	}
	// L'aula 4 è cancellata (niente nome, piano, edificio), l'edificio
	// dell'aula 3 pure (niente edificio); l'utente 6 è cancellato.
	heat := m["heatmap"].([]any)
	cell := func(d, h int) string { return jsonOf(t, heat[d].([]any)[h]) }
	for _, c := range []struct {
		d, h int
		want string
	}{
		{0, 0, `{"count":1,"hours":0.8}`},  // lunedì 00:30 (domenica sera UTC)
		{0, 9, `{"count":1,"hours":1}`},    // lunedì 09:00
		{0, 10, `{"count":1,"hours":1.5}`}, // lunedì 10:30
		{6, 0, `{"count":1,"hours":0.5}`},  // 1° marzo 00:15
		{6, 1, `{"count":1,"hours":0.8}`},  // 29 marzo 01:30 (ora solare)
		{6, 3, `{"count":1,"hours":0.4}`},  // 29 marzo 03:30 (ora legale), 25,5 minuti
		{5, 11, `{"count":2,"hours":2.3}`}, // due sabati alle 11
		{4, 11, `{"count":1,"hours":3.3}`},
		{2, 15, `{"count":0,"hours":0}`},
	} {
		if got := cell(c.d, c.h); got != c.want {
			t.Errorf("heatmap[%d][%d] = %s, atteso %s", c.d, c.h, got, c.want)
		}
	}
	if trend := m["trend"].([]any); len(trend) < 8 {
		t.Errorf("trend: %d settimane, attese almeno 8: %s", len(trend), jsonOf(t, trend))
	}
}

// TestIntegrazioneFusoNewYork: stesso periodo in un istituto a New York.
func TestIntegrazioneFusoNewYork(t *testing.T) {
	env := newGoEnv(t, mustLoc(t, "America/New_York"), seedSQL(time.Now()))
	m := decode(t, env.Do(t, "GET", "/api/admin/analytics?dateFrom=2026-03-01&dateTo=2026-03-31", "admin", nil).Body)
	if got, want := jsonOf(t, m["range"]), `{"from":"2026-03-01T05:00:00.000Z","to":"2026-04-01T03:59:59.999Z"}`; got != want {
		t.Errorf("range %s, atteso %s", got, want)
	}
	// 11 (28 febbraio a New York) fuori, 12 (31 marzo a New York) dentro.
	if got, want := jsonOf(t, m["summary"]), `{"confirmedBookings":9,"ghostedBookings":2,"noShowRatePct":16.7,"totalCreated":12}`; got != want {
		t.Errorf("summary %s, atteso %s", got, want)
	}
	heat := m["heatmap"].([]any)
	// 3: domenica 8 marzo 19:30 a New York.
	if got := jsonOf(t, heat[6].([]any)[19]); got != `{"count":1,"hours":0.8}` {
		t.Errorf("heatmap domenica 19: %s", got)
	}
}

// TestIntegrazionePeriodo: default, limite di 366 giorni, errori.
func TestIntegrazionePeriodo(t *testing.T) {
	env := newGoEnv(t, mustLoc(t, "Europe/Rome"), seedSQL(time.Now()))
	for _, c := range []struct {
		query string
		code  int
		from  string
	}{
		{"?dateFrom=2025-01-01&dateTo=2026-03-31", 200, "2025-03-29T23:00:00.000Z"},
		{"?dateFrom=2026-03-31&dateTo=2026-03-31", 200, "2026-03-30T22:00:00.000Z"},
		{"?dateFrom=2026-03-31T23:00&dateTo=2026-03-31", 200, "2026-03-30T22:00:00.000Z"},
		{"?dateFrom=2026-04-01&dateTo=2026-03-31", 400, ""},
		{"?dateFrom=ieri", 400, ""},
		{"?dateTo=31/03/2026", 400, ""},
		{"?dateTo=2026-03-01&dateTo=2026-03-02", 400, ""},
		{"?dateFrom=2026-03-01T10:00:00Z&dateTo=2026-03-02", 200, "2026-02-28T23:00:00.000Z"},
		{"?dateFrom=&dateTo=2026-03-31", 200, "2026-02-28T23:00:00.000Z"},
	} {
		res := env.Do(t, "GET", "/api/admin/analytics"+c.query, "admin", nil)
		if res.Status != c.code {
			t.Errorf("%s: stato %d, atteso %d (%s)", c.query, res.Status, c.code, res.Body)
			continue
		}
		m := decode(t, res.Body)
		if c.code == 400 {
			if m["code"] != "VALIDATION_FAILED" || m["error"] != "Range date non valido" {
				t.Errorf("%s: %s", c.query, res.Body)
			}
			continue
		}
		if got := m["range"].(map[string]any)["from"]; got != c.from {
			t.Errorf("%s: from %v, atteso %s", c.query, got, c.from)
		}
	}
	// Default: ultimi 30 giorni fino a oggi.
	m := decode(t, env.Do(t, "GET", "/api/admin/analytics", "admin", nil).Body)
	if s := m["summary"].(map[string]any); s["confirmedBookings"].(float64) < 5 {
		t.Errorf("periodo di default: %v", s)
	}
}

// TestIntegrazioneCSV: righe, virgolette, BOM, nome del file.
func TestIntegrazioneCSV(t *testing.T) {
	env := newGoEnv(t, mustLoc(t, "Europe/Rome"), seedSQL(time.Now()))
	res := env.Do(t, "GET", "/api/admin/analytics/export.csv?dateFrom=2026-03-01&dateTo=2026-03-31", "admin", nil)
	if res.Status != 200 || res.Header.Get("Content-Type") != "text/csv; charset=utf-8" {
		t.Fatalf("stato %d, %q", res.Status, res.Header.Get("Content-Type"))
	}
	if got := res.Header.Get("Content-Disposition"); got != `attachment; filename="analytics-20260301-20260331.csv"` {
		t.Errorf("Content-Disposition %q", got)
	}
	body := string(res.Body)
	if !strings.HasPrefix(body, "\ufeffid,start,end,durationHours,status,ghosted,building,room,user,email,matricola,role\n") {
		t.Errorf("intestazione: %q", body[:min(len(body), 120)])
	}
	lines := strings.Split(strings.TrimSuffix(body, "\n"), "\n")
	if len(lines) != 13 {
		t.Fatalf("%d righe, attese 13:\n%s", len(lines), body)
	}
	for _, want := range []string{
		"11,2026-03-01 00:15,2026-03-01 00:45,0.5,confirmed,no,Sede Centrale,Sala Concerti,Doc Ente,docente@test.local,\"DOC,01\",docente",
		"3,2026-03-09 00:30,2026-03-09 01:15,0.8,confirmed,no,Sede Centrale,\"Aula, \"\"Grande\"\"\",Stud Ente,studente@test.local,STU001,studente",
		"5,2026-03-29 03:30,2026-03-29 03:55,0.4,confirmed,no,Sede Centrale,Sala Concerti,Doc Due,docente2@test.local,,docente",
		"7,2026-03-11 15:00,2026-03-11 16:00,1,cancelled,yes,Sede Centrale,Aula 1,Stud Ente,studente@test.local,STU001,studente",
		"9,2026-03-13 11:00,2026-03-13 14:20,3.3,confirmed,no,,,,,,",
		"10,2026-03-14 11:00,2026-03-14 12:15,1.3,confirmed,no,,Aula Vecchia,Senza Matricola,senza@test.local,,docente",
	} {
		found := false
		for _, l := range lines {
			found = found || l == want
		}
		if !found {
			t.Errorf("riga mancante:\n%s\nCSV:\n%s", want, body)
		}
	}
}

// TestIntegrazionePDF: un PDF con le sezioni e le cifre del periodo.
func TestIntegrazionePDF(t *testing.T) {
	env := newGoEnv(t, mustLoc(t, "Europe/Rome"), seedSQL(time.Now()))
	res := env.Do(t, "GET", "/api/admin/analytics/export.pdf?dateFrom=2026-03-01&dateTo=2026-03-31", "admin", nil)
	if res.Status != http.StatusOK || res.Header.Get("Content-Type") != "application/pdf" {
		t.Fatalf("stato %d, %q", res.Status, res.Header.Get("Content-Type"))
	}
	if got := res.Header.Get("Content-Disposition"); got != `attachment; filename="analytics-20260301-20260331.pdf"` {
		t.Errorf("Content-Disposition %q", got)
	}
	for _, want := range []string{"%PDF-1.4", "Statistiche di utilizzo", "01 mar 2026 – 31 mar 2026", "CONFERMATE", "AUTO-CANCELLATE",
		"16.7%", "Heatmap occupazione (giorni × ore)", "Lun", "Dom", "Trend ultime 8 settimane", "Top 10 aule", "Aula, \"Grande\"",
		"2.6 h", "Top 10 utenti", "Due Doc", "DOC,01 · docente", "Documento generato automaticamente da Cadenza — uso interno.", "%%EOF"} {
		if !bytes.Contains(res.Body, []byte(simplepdf.Escape(want))) {
			t.Errorf("PDF senza %q", want)
		}
	}
}
