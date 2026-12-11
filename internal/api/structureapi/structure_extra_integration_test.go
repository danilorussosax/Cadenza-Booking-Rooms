package structureapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/structureapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/reqctx"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/testpg"
)

// extraRoutes sono le rotte di reads_extra.go e csv.go con il permesso
// richiesto: "auth" = qualsiasi utente autenticato, "admin" = admin
// approvato.
var extraRoutes = []struct {
	method, path, perm string
}{
	{"GET", "/api/structure/rooms/1", "auth"},
	{"GET", "/api/structure/rooms/search", "auth"},
	{"GET", "/api/structure/rooms/qr-overview", "admin"},
	{"GET", "/api/structure/buildings/checkin-defaults", "admin"},
	{"GET", "/api/structure/checkin-settings", "admin"},
	{"GET", "/api/structure/module-settings", "admin"},
	{"GET", "/api/structure/module-settings/registry", "admin"},
	{"GET", "/api/structure/equipment", "auth"},
	{"GET", "/api/structure/equipment-templates", "auth"},
	{"GET", "/api/structure/equipment-templates/export.csv", "admin"},
	{"POST", "/api/structure/equipment-templates/import", "admin"},
	{"GET", "/api/structure/institutes", "auth"},
	{"GET", "/api/structure/institutes/1", "auth"},
	{"GET", "/api/structure/export.csv?instituteId=1", "admin"},
	{"POST", "/api/structure/import", "admin"},
}

func TestIntegrazioneStrutturaExtraPermessi(t *testing.T) {
	env := newExtraEnv(t, seedScritture, seedExtra)
	for _, r := range extraRoutes {
		for _, who := range []string{"", "studente", "docente", "pending", "admin"} {
			res := env.do(t, r.method, r.path, who, map[string]any{})
			want := http.StatusOK
			switch {
			case who == "":
				want = http.StatusUnauthorized
			case r.perm == "admin" && who != "admin":
				want = http.StatusForbidden
			case r.method == "POST":
				want = http.StatusBadRequest // corpo vuoto: csv mancante
			}
			if res.status != want {
				t.Errorf("%s %s (%q): stato %d, atteso %d\n%s", r.method, r.path, who, res.status, want, res.body)
			}
			if who == "pending" && r.perm == "admin" && !strings.Contains(string(res.body), "ACCOUNT_PENDING") {
				t.Errorf("%s %s: l'admin in attesa non riceve ACCOUNT_PENDING: %s", r.method, r.path, res.body)
			}
		}
	}
}

func TestIntegrazioneRicercaAule(t *testing.T) {
	env := newExtraEnv(t, seedScritture, seedExtra)
	search := func(query string) ([]string, map[string]any) {
		t.Helper()
		body := env.doJSON(t, "GET", "/api/structure/rooms/search"+query, "studente", nil, http.StatusOK)
		var names []string
		for _, r := range body["rooms"].([]any) {
			names = append(names, r.(map[string]any)["name"].(string))
		}
		if int(body["total"].(float64)) != len(names) {
			t.Errorf("%s: total %v con %d aule", query, body["total"], len(names))
		}
		return names, body["filters"].(map[string]any)
	}
	cases := []struct {
		query string
		want  string
	}{
		// Prenotabili, con edificio non cancellato, per nome.
		{"", "Aula 101,Aula B1,Aula Sede 2,Sala concerti"},
		{"?equipmentType=pianoforte_a_coda", "Aula 101"},
		{"?equipmentType=leggio", ""},                        // guasto
		{"?equipmentType=mixer", "Sala concerti"},            // in Aula B1 quantità 0
		{"?equipmentType=pianoforte", "Aula B1,Aula Sede 2"}, // isWorking NULL vale
		{"?equipmentType=pianoforte,mixer", ""},
		{"?minCapacity=20", "Aula B1,Sala concerti"},
		{"?minCapacity=Infinity", ""},
		{"?building=2", "Aula B1"},
		{"?building=1.5", ""},
		{"?type=studio", "Aula 101,Aula Sede 2"},
		{"?type=palestra", ""},
		{"?from=2026-02-01T10:30:00Z&to=2026-02-01T12:00:00Z", "Sala concerti"},
		{"?from=2026-02-01T11:00:00Z&to=2026-02-01T12:00:00Z", "Aula 101,Aula B1,Aula Sede 2,Sala concerti"},
	}
	for _, c := range cases {
		names, _ := search(c.query)
		if got := strings.Join(names, ","); got != c.want {
			t.Errorf("%q: %q, atteso %q", c.query, got, c.want)
		}
	}

	_, filters := search("?equipmentType=a,%20b%20,&minCapacity=1e1&building=0x2&type=%20classe%20&from=2026-02-01&to=2026-02-01T10:00:00%2B01:00")
	data, _ := json.Marshal(filters)
	want := `{"buildingId":2,"equipmentTypes":["a","b"],"from":"2026-02-01T00:00:00.000Z","minCapacity":10,"to":"2026-02-01T09:00:00.000Z","type":"classe"}`
	if string(data) != want {
		t.Errorf("filters %s, attesi %s", data, want)
	}
	for _, q := range []string{"?from=ieri", "?to=2026-02-30T25:00", "?from=2026-02-02&to=2026-02-01"} {
		res := env.do(t, "GET", "/api/structure/rooms/search"+q, "studente", nil)
		if res.status != http.StatusBadRequest || !strings.Contains(string(res.body), "VALIDATION_FAILED") {
			t.Errorf("%s: %d %s", q, res.status, res.body)
		}
	}
}

func TestIntegrazioneCheckInSettingsCallerIP(t *testing.T) {
	pool := testpg.TenantDB(t)
	if _, err := pool.Exec(context.Background(), seedScritture+seedExtra); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ ip, want string }{
		{"::ffff:10.1.2.3", `"10.1.2.3"`},
		{"2001:0db8:0000:0000:0000:0000:0000:0001", `"2001:db8::1"`},
		{"non-un-ip", `"non-un-ip"`},
		{"", "null"},
	} {
		mux := http.NewServeMux()
		ip := c.ip
		structureapi.Register(mux, structureapi.Deps{
			Authenticate: extraAuthenticate,
			ClientIP:     func(*http.Request) string { return ip },
		})
		req := httptest.NewRequest("GET", "/api/structure/checkin-settings", nil)
		req.Header.Set("Authorization", "Bearer admin")
		conn, err := pool.Acquire(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		rec := httptest.NewRecorder()
		apierror.JSONFallback(mux).ServeHTTP(rec, req.WithContext(reqctx.WithTenantDB(testpg.WithEntitledTenant(req.Context()), conn)))
		conn.Release()
		want := `{"checkInRequireInstituteNetwork":true,"instituteNetworkCidrs":["10.0.0.0/8"],"callerIp":` + c.want + `}`
		if rec.Code != http.StatusOK || rec.Body.String() != want {
			t.Errorf("IP %q: %d %s, atteso %s", c.ip, rec.Code, rec.Body, want)
		}
	}
}

func TestIntegrazioneImportStruttura(t *testing.T) {
	env := newExtraEnv(t, seedScritture, seedExtra)
	before := snapshot(t, env.pool)

	// Un errore del database a metà annulla tutto l'import.
	res := env.do(t, "POST", "/api/structure/import", "admin", map[string]any{
		"instituteId": 1,
		"csv":         "Edificio;Aula;Piano\nEdificio Z;Aula Z;Terra\nEdificio Z;" + strings.Repeat("a", 201) + ";Terra\n",
	})
	if res.status != http.StatusInternalServerError {
		t.Fatalf("import con un'aula troppo lunga: %d %s", res.status, res.body)
	}
	if diffs := jsonDiff("db", before, snapshot(t, env.pool)); len(diffs) > 0 {
		t.Fatalf("l'import fallito ha lasciato modifiche:\n%s", strings.Join(diffs, "\n"))
	}

	first := env.doJSON(t, "POST", "/api/structure/import", "admin", map[string]any{"instituteId": 1, "csv": csvStruttura}, http.StatusOK)
	second := env.doJSON(t, "POST", "/api/structure/import", "admin", map[string]any{"instituteId": 1, "csv": csvStruttura}, http.StatusOK)
	r1, _ := json.Marshal(first["result"])
	r2, _ := json.Marshal(second["result"])
	if want := `{"buildingsCreated":2,"buildingsUpdated":1,"equipmentCreated":4,"equipmentUpdated":2,`; !strings.HasPrefix(string(r1), want) {
		t.Errorf("primo import %s", r1)
	}
	// Idempotente: il secondo giro non crea nulla. Il Leggio di Aula N1 ha
	// due righe nel CSV (quantità 2, poi 5): a ogni giro passa da 5 a 2 e
	// torna a 5, quindi conta due aggiornamenti come nella 1.x.
	if want := `{"buildingsCreated":0,"buildingsUpdated":0,"equipmentCreated":0,"equipmentUpdated":2,`; !strings.HasPrefix(string(r2), want) {
		t.Errorf("secondo import %s", r2)
	}
	if n := countRows(t, env.pool, `SELECT count(*) FROM buildings WHERE name = 'Edificio Nuovo' AND floors::text = '["Terra"]'`); n != 1 {
		t.Errorf("Edificio Nuovo: %d righe con i piani attesi", n)
	}
	if n := countRows(t, env.pool, `SELECT count(*) FROM buildings WHERE id = 1 AND floors::text = '["Piano terra","Primo piano","Secondo piano"]' AND address = 'Via Roma 1' AND code = 'A'`); n != 1 {
		t.Errorf("Edificio A non completato come atteso")
	}
}

func TestIntegrazioneExportCSV(t *testing.T) {
	env := newExtraEnv(t, seedScritture, seedExtra)
	res := env.do(t, "GET", "/api/structure/export.csv?instituteId=1", "admin", nil)
	if res.status != http.StatusOK {
		t.Fatalf("%d %s", res.status, res.body)
	}
	if ct := res.header.Get("Content-Type"); ct != "text/csv; charset=utf-8" {
		t.Errorf("Content-Type %q", ct)
	}
	if cd := res.header.Get("Content-Disposition"); !strings.HasPrefix(cd, `attachment; filename="struttura-CE2E-`) {
		t.Errorf("Content-Disposition %q", cd)
	}
	body := string(res.body)
	if !strings.HasPrefix(body, "\uFEFF\"Edificio\";\"Codice edificio\";") || !strings.HasSuffix(body, "\n") {
		t.Errorf("CSV senza BOM o intestazione: %q", body)
	}
	// Capienza e quantità numeriche senza virgolette; valori nulli come "".
	if !strings.Contains(body, "\n\"Edificio A\";\"A\";\"\";\"Piano terra\";\"Aula 101\";\"101\";5;\"studio\";\"si\";\"Leggio\";\"leggio\";\"\";\"\";2\n") {
		t.Errorf("riga di Aula 101 inattesa:\n%s", body)
	}
	// Aula senza attrezzature: colonne vuote tra virgolette.
	if !strings.Contains(body, "\"Aula B2\";\"\";10;\"classe\";\"no\";\"\";\"\";\"\";\"\";\"\"\n") {
		t.Errorf("riga di Aula B2 inattesa:\n%s", body)
	}

	tpl := env.do(t, "GET", "/api/structure/equipment-templates/export.csv", "admin", nil)
	if string(tpl.body) != "\uFEFF\"Dotazione\"\n\"Leggio\"\n\"Mixer\"\n\"Pianoforte\"\n" {
		t.Errorf("export delle dotazioni %q", tpl.body)
	}
}
