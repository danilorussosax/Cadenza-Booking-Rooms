package structureapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/structureapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/reqctx"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/testpg"
)

// seedExtra si aggiunge a seedScritture per le rotte di reads_extra.go e
// csv.go: un admin in attesa, attrezzature per la ricerca (a quantità zero,
// senza stato di funzionamento, cancellate, di aule cancellate o orfane) e
// il controllo di rete del check-in attivo.
const seedExtra = `
SET TIME ZONE 'UTC';
INSERT INTO users (id, email, "firstName", "lastName", role, status, "isActive", "twoFaEnabled", "createdAt", "updatedAt") VALUES
  (6, 'pending@test.local', 'Admin', 'Pending', 'admin', 'pending', true, true, '2026-01-01', '2026-01-01');
SELECT setval('users_id_seq', 6);
INSERT INTO equipment (id, "roomId", name, type, brand, model, quantity, "isWorking", "createdAt", "updatedAt", "deletedAt") VALUES
  (3, 3, 'Mixer', 'mixer', 'Yamaha', 'MG10', 0, true, '2026-01-01', '2026-01-01', NULL),
  (4, 3, 'Pianoforte verticale', 'pianoforte', NULL, NULL, 1, NULL, '2026-01-01', '2026-01-01', NULL),
  (5, 6, 'Pianoforte', 'pianoforte', NULL, NULL, 1, true, '2026-01-01', '2026-01-01', NULL),
  (6, 1, 'Leggio cancellato', 'leggio', NULL, NULL, 1, true, '2026-01-01', '2026-01-01', '2026-01-01'),
  (7, 7, 'Attrezzatura aula orfana', 'altro', NULL, NULL, 1, true, '2026-01-01', '2026-01-01', NULL),
  (8, 5, 'Attrezzatura aula cancellata', 'altro', NULL, NULL, 1, true, '2026-01-01', '2026-01-01', NULL),
  (9, 2, 'Mixer', 'mixer', NULL, NULL, 2, true, '2026-01-01', '2026-01-01', NULL);
SELECT setval('equipment_id_seq', 9);
UPDATE institutes SET "checkInRequireInstituteNetwork" = true WHERE id = 1;
`

// extraUsers sono gli utenti dei confronti: id del seed, ruolo e stato.
var extraUsers = map[string]auth.User{
	"admin":    {ID: 1, Email: "admin@test.local", Role: auth.RoleAdmin, Status: auth.StatusApproved, IsActive: true},
	"studente": {ID: 2, Email: "studente@test.local", Role: auth.RoleStudente, Status: auth.StatusApproved, IsActive: true},
	"docente":  {ID: 3, Email: "docente@test.local", Role: auth.RoleDocente, Status: auth.StatusApproved, IsActive: true},
	"pending":  {ID: 6, Email: "pending@test.local", Role: auth.RoleAdmin, Status: auth.StatusPending, IsActive: true},
}

func extraAuthenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		who, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		user, ok := extraUsers[who]
		if !ok {
			apierror.Write(w, apierror.HTTP(http.StatusUnauthorized, "Token mancante"))
			return
		}
		next.ServeHTTP(w, r.WithContext(auth.ContextWithIdentity(r.Context(), auth.Identity{User: user})))
	})
}

// newExtraEnv è newWriteEnv con gli utenti di extraUsers (anche l'admin in
// attesa) e senza file caricati.
func newExtraEnv(t *testing.T, seed ...string) *writeEnv {
	t.Helper()
	pool := testpg.TenantDB(t)
	for _, s := range seed {
		if _, err := pool.Exec(context.Background(), s); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	uploads := t.TempDir()
	mux := http.NewServeMux()
	structureapi.Register(mux, structureapi.Deps{Authenticate: extraAuthenticate, UploadsDir: uploads})
	handler := apierror.JSONFallback(mux)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := pool.Acquire(r.Context())
		if err != nil {
			apierror.Write(w, err)
			return
		}
		defer conn.Release()
		handler.ServeHTTP(w, r.WithContext(reqctx.WithTenantDB(testpg.WithEntitledTenant(r.Context()), conn)))
	}))
	t.Cleanup(srv.Close)
	return &writeEnv{pool: pool, srv: srv, uploads: uploads}
}

// csvStruttura è l'import di prova: edificio esistente scritto con un'altra
// grafia, campi vuoti da completare, piani nuovi, aula esistente e nuova,
// attrezzatura esistente da aggiornare, tipi non validi, capienza non
// numerica, righe senza edificio o senza piano, un campo con il ";" tra
// virgolette e un edificio senza aule.
var csvStruttura = string(rune(0xFEFF)) + "Edificio;Codice edificio;Indirizzo edificio;Piano;Aula;Codice aula;Capienza;Tipo aula;Prenotabile;Attrezzatura;Tipo attrezzatura;Marca;Modello;Quantità\r\n" +
	"Edificio A;A2;Via Roma 1;Piano terra;Aula 101;;;;;Steinway;;;D-274;3\r\n" +
	"edificio a;;;Secondo piano;Aula 102;102;12;Classe;no;Leggio;leggio;;;\r\n" +
	"Edificio Nuovo;EN;\"Via Bari; 5\";Terra;Aula N1;N1;abc;boh;si;Arpa celtica;arpa;Salvi;;0\r\n" +
	"Edificio Nuovo;;;;Aula senza piano;;;;;;;;;\r\n" +
	";;;Terra;Aula senza edificio;;;;;;;;;\r\n" +
	"\r\n" +
	"Edificio Nuovo;;;Terra;aula n1;;;;;Leggio;leggio;;;2\r\n" +
	"Edificio Nuovo;;;Terra;Aula N1;;;;;Leggio;;Wenger;;5\r\n" +
	"Edificio A;;;Piano terra;Aula 101;;;;;Mixer;mixer;Behringer;;\r\n" +
	"Edificio Solo;;;;;;;;;;;;;\r\n"

// TestIntegrazioneConfronto1xStrutturaExtra confronta con la 1.x le rotte
// di reads_extra.go e csv.go: stesso seed sulle due versioni, stessa
// richiesta, poi stato, Content-Type, corpo (JSON normalizzato, CSV byte per
// byte) e tabelle.
//
//	CADENZA_CONFRONTO_1X=1 CADENZA_TEST_DATABASE_URL=… go test ./internal/api/structureapi -run Confronto1xStrutturaExtra
func TestIntegrazioneConfronto1xStrutturaExtra(t *testing.T) {
	if os.Getenv(EnvConfronto1x) != "1" {
		t.Skipf("%s non impostata: confronto con la 1.x saltato", EnvConfronto1x)
	}
	env := newExtraEnv(t, seedScritture, seedExtra) // salta se manca il Postgres dei test
	node := startNode1xPG(t)
	if _, err := node.pool.Exec(context.Background(), seedExtra); err != nil {
		t.Fatalf("seed 1.x: %v", err)
	}
	tokens := map[string]string{}
	signer, err := auth.NewTokens([]byte(jwtSecret1x), time.Hour, nil)
	if err != nil {
		t.Fatal(err)
	}
	for who, u := range extraUsers {
		if tokens[who], err = signer.Sign(u); err != nil {
			t.Fatal(err)
		}
	}

	type caso struct {
		name, method, path, who string
		body                    any
	}
	// volute: differenze volute della 2.0 (stato atteso; corpo non confrontato).
	volute := map[string]int{
		"aula: id non numerico":           404, // la 1.x 500 dal cast di PostgreSQL
		"istituto: id non numerico":       404, // idem
		"ricerca: tipo fuori ENUM":        200, // la 1.x 500 per l'ENUM; la 2.0 non trova nulla
		"attrezzature: roomId non intero": 200, // la 1.x 500 dal cast; la 2.0 lista vuota
	}
	S, D, A, P := "studente", "docente", "admin", "pending"
	tooLong := strings.Repeat("x", 201)
	casi := []caso{
		// Aula.
		{"aula: anonimo", "GET", "/api/structure/rooms/1", "", nil},
		{"aula: studente", "GET", "/api/structure/rooms/1", S, nil},
		{"aula: docente", "GET", "/api/structure/rooms/2", D, nil},
		{"aula: admin", "GET", "/api/structure/rooms/1", A, nil},
		{"aula: admin in attesa", "GET", "/api/structure/rooms/3", P, nil},
		{"aula: cancellata", "GET", "/api/structure/rooms/5", S, nil},
		{"aula: edificio cancellato", "GET", "/api/structure/rooms/7", S, nil},
		{"aula: inesistente", "GET", "/api/structure/rooms/999", S, nil},
		{"aula: id non numerico", "GET", "/api/structure/rooms/abc", S, nil},

		// Ricerca.
		{"ricerca: anonimo", "GET", "/api/structure/rooms/search", "", nil},
		{"ricerca: senza filtri", "GET", "/api/structure/rooms/search", S, nil},
		{"ricerca: attrezzatura", "GET", "/api/structure/rooms/search?equipmentType=pianoforte_a_coda", S, nil},
		{"ricerca: attrezzatura guasta", "GET", "/api/structure/rooms/search?equipmentType=leggio", S, nil},
		{"ricerca: quantità zero", "GET", "/api/structure/rooms/search?equipmentType=mixer", D, nil},
		{"ricerca: stato sconosciuto", "GET", "/api/structure/rooms/search?equipmentType=pianoforte", D, nil},
		{"ricerca: più attrezzature CSV", "GET", "/api/structure/rooms/search?equipmentType=pianoforte_a_coda,%20leggio%20,", A, nil},
		{"ricerca: più attrezzature ripetute", "GET", "/api/structure/rooms/search?equipmentType=pianoforte&equipmentType=mixer,x", A, nil},
		{"ricerca: capienza", "GET", "/api/structure/rooms/search?minCapacity=10", S, nil},
		{"ricerca: capienza decimale", "GET", "/api/structure/rooms/search?minCapacity=%208.5%20", S, nil},
		{"ricerca: capienza esadecimale", "GET", "/api/structure/rooms/search?minCapacity=0x14", S, nil},
		{"ricerca: capienza non numerica", "GET", "/api/structure/rooms/search?minCapacity=tanti", S, nil},
		{"ricerca: capienza negativa", "GET", "/api/structure/rooms/search?minCapacity=-5", S, nil},
		{"ricerca: capienza ripetuta", "GET", "/api/structure/rooms/search?minCapacity=10&minCapacity=20", S, nil},
		{"ricerca: edificio", "GET", "/api/structure/rooms/search?building=2", S, nil},
		{"ricerca: edificio decimale", "GET", "/api/structure/rooms/search?building=1.5", S, nil},
		{"ricerca: edificio non numerico", "GET", "/api/structure/rooms/search?building=abc", S, nil},
		{"ricerca: edificio cancellato", "GET", "/api/structure/rooms/search?building=4", S, nil},
		{"ricerca: tipo", "GET", "/api/structure/rooms/search?type=%20studio%20", S, nil},
		{"ricerca: tipo ripetuto", "GET", "/api/structure/rooms/search?type=studio&type=classe", S, nil},
		{"ricerca: tipo fuori ENUM", "GET", "/api/structure/rooms/search?type=palestra", S, nil},
		{"ricerca: disponibilità", "GET", "/api/structure/rooms/search?from=2026-02-01T09:00:00Z&to=2026-02-01T10:30:00.000Z", S, nil},
		{"ricerca: disponibilità a contatto", "GET", "/api/structure/rooms/search?from=2026-02-01T11:00:00Z&to=2026-02-01T12:00:00Z", S, nil},
		{"ricerca: disponibilità con offset", "GET", "/api/structure/rooms/search?from=2026-02-01T11:30:00%2B02:00&to=2026-02-01T13:00:00%2B02:00", S, nil},
		{"ricerca: solo date", "GET", "/api/structure/rooms/search?from=2026-02-01&to=2026-02-02", S, nil},
		{"ricerca: solo from", "GET", "/api/structure/rooms/search?from=2026-02-01T10:00:00Z", S, nil},
		{"ricerca: from non valido", "GET", "/api/structure/rooms/search?from=ieri&to=2026-02-01T10:00:00Z", S, nil},
		{"ricerca: to non valido", "GET", "/api/structure/rooms/search?to=2026-13-01", S, nil},
		{"ricerca: intervallo rovesciato", "GET", "/api/structure/rooms/search?from=2026-02-02T00:00:00Z&to=2026-02-01T00:00:00Z", S, nil},
		{"ricerca: intervallo vuoto", "GET", "/api/structure/rooms/search?from=2026-02-01T00:00:00Z&to=2026-02-01T00:00:00Z", S, nil},
		{"ricerca: tutto insieme", "GET", "/api/structure/rooms/search?equipmentType=pianoforte&minCapacity=5&building=3&type=studio&from=2026-02-01T09:00:00Z&to=2026-02-01T09:30:00Z", S, nil},

		// Panoramica dei QR e check-in.
		{"QR: studente", "GET", "/api/structure/rooms/qr-overview", S, nil},
		{"QR: admin in attesa", "GET", "/api/structure/rooms/qr-overview", P, nil},
		{"QR: admin", "GET", "/api/structure/rooms/qr-overview", A, nil},
		{"check-in edifici: docente", "GET", "/api/structure/buildings/checkin-defaults", D, nil},
		{"check-in edifici: admin", "GET", "/api/structure/buildings/checkin-defaults", A, nil},
		{"impostazioni check-in: studente", "GET", "/api/structure/checkin-settings", S, nil},
		{"impostazioni check-in: admin", "GET", "/api/structure/checkin-settings", A, nil},
		{"moduli: docente", "GET", "/api/structure/module-settings", D, nil},
		{"moduli: admin in attesa", "GET", "/api/structure/module-settings", P, nil},
		{"moduli: admin", "GET", "/api/structure/module-settings", A, nil},
		{"registry: anonimo", "GET", "/api/structure/module-settings/registry", "", nil},
		{"registry: admin", "GET", "/api/structure/module-settings/registry", A, nil},

		// Attrezzature e dotazioni.
		{"attrezzature: anonimo", "GET", "/api/structure/equipment", "", nil},
		{"attrezzature: studente", "GET", "/api/structure/equipment", S, nil},
		{"attrezzature: aula", "GET", "/api/structure/equipment?roomId=3", D, nil},
		{"attrezzature: più aule", "GET", "/api/structure/equipment?roomId=1&roomId=2", D, nil},
		{"attrezzature: aula vuota", "GET", "/api/structure/equipment?roomId=", D, nil},
		{"attrezzature: roomId non intero", "GET", "/api/structure/equipment?roomId=abc", D, nil},
		{"dotazioni: anonimo", "GET", "/api/structure/equipment-templates", "", nil},
		{"dotazioni: studente", "GET", "/api/structure/equipment-templates", S, nil},
		{"dotazioni CSV: docente", "GET", "/api/structure/equipment-templates/export.csv", D, nil},
		{"dotazioni CSV: admin", "GET", "/api/structure/equipment-templates/export.csv", A, nil},
		{"dotazioni import: studente", "POST", "/api/structure/equipment-templates/import", S, map[string]any{"csv": "Arpa"}},
		{"dotazioni import: senza csv", "POST", "/api/structure/equipment-templates/import", A, map[string]any{}},
		{"dotazioni import: csv non stringa", "POST", "/api/structure/equipment-templates/import", A, map[string]any{"csv": 5}},
		{"dotazioni import: csv vuoto", "POST", "/api/structure/equipment-templates/import", A, map[string]any{"csv": " \n\t"}},
		{"dotazioni import", "POST", "/api/structure/equipment-templates/import", A, map[string]any{
			"csv": "\"Dotazione\"\r\nPianoforte\nArpa\n  \"Violino\"  \n\"\"\n\n\"\nArpa\nleggio\n" + tooLong + "\n\"Viola \"da gamba\"\"",
		}},
		{"dotazioni import: senza intestazione", "POST", "/api/structure/equipment-templates/import", A, map[string]any{"csv": "Tamburo\nNome"}},
		{"dotazioni import: solo intestazione", "POST", "/api/structure/equipment-templates/import", A, map[string]any{"csv": "NOME"}},
		{"dotazioni: dopo l'import", "GET", "/api/structure/equipment-templates", S, nil},
		{"dotazioni CSV: dopo l'import", "GET", "/api/structure/equipment-templates/export.csv", A, nil},

		// Istituti.
		{"istituti: anonimo", "GET", "/api/structure/institutes", "", nil},
		{"istituti: studente", "GET", "/api/structure/institutes", S, nil},
		{"istituti: completi", "GET", "/api/structure/institutes?full=true", D, nil},
		{"istituti: full ripetuto", "GET", "/api/structure/institutes?full=true&full=true", D, nil},
		{"istituto", "GET", "/api/structure/institutes/1", S, nil},
		{"istituto: senza edifici attivi", "GET", "/api/structure/institutes/2", A, nil},
		{"istituto: inesistente", "GET", "/api/structure/institutes/999", A, nil},
		{"istituto: id non numerico", "GET", "/api/structure/institutes/abc", A, nil},
		{"istituto pubblico", "GET", "/api/structure/institutes/public", "", nil},

		// Export e import della struttura.
		{"export: docente", "GET", "/api/structure/export.csv?instituteId=1", D, nil},
		{"export: admin in attesa", "GET", "/api/structure/export.csv?instituteId=1", P, nil},
		{"export: senza istituto", "GET", "/api/structure/export.csv", A, nil},
		{"export: istituto zero", "GET", "/api/structure/export.csv?instituteId=0", A, nil},
		{"export: istituto non numerico", "GET", "/api/structure/export.csv?instituteId=abc", A, nil},
		{"export: istituto inesistente", "GET", "/api/structure/export.csv?instituteId=999", A, nil},
		{"export: istituto fuori intervallo", "GET", "/api/structure/export.csv?instituteId=99999999999", A, nil},
		{"export", "GET", "/api/structure/export.csv?instituteId=%201abc", A, nil},
		{"export: istituto 2", "GET", "/api/structure/export.csv?instituteId=2", A, nil},
		{"import: studente", "POST", "/api/structure/import", S, map[string]any{"instituteId": 1, "csv": csvStruttura}},
		{"import: senza istituto", "POST", "/api/structure/import", A, map[string]any{"csv": csvStruttura}},
		{"import: istituto booleano", "POST", "/api/structure/import", A, map[string]any{"instituteId": true, "csv": csvStruttura}},
		{"import: csv vuoto", "POST", "/api/structure/import", A, map[string]any{"instituteId": 1, "csv": "  "}},
		{"import: csv non stringa", "POST", "/api/structure/import", A, map[string]any{"instituteId": 1, "csv": []any{"a"}}},
		{"import: istituto inesistente", "POST", "/api/structure/import", A, map[string]any{"instituteId": "999", "csv": csvStruttura}},
		{"import: istituto cancellato", "POST", "/api/structure/import", A, map[string]any{"instituteId": 2.9, "csv": "a\n"}},
		{"import: solo intestazione", "POST", "/api/structure/import", A, map[string]any{"instituteId": 1, "csv": "Edificio;Aula\n;\n"}},
		{"import", "POST", "/api/structure/import", A, map[string]any{"instituteId": []any{1}, "csv": csvStruttura}},
		{"import: di nuovo", "POST", "/api/structure/import", A, map[string]any{"instituteId": "1", "csv": csvStruttura}},
		{"import: virgole", "POST", "/api/structure/import", A, map[string]any{"instituteId": 2, "csv": "Nome edificio,Nome aula,Floor,Capacity,Room type,Bookable,Equipment,Qty\nSede 2,Aula Sede 2,Primo,30,SALA_PROVE,off,Batteria,2\nSede 2,Aula Nuova,Terra,7,altro,x,,\n"}},
		{"import: tabulazioni", "POST", "/api/structure/import", A, map[string]any{"instituteId": 2, "csv": "edificio\taula\tpiano\nSede 2\t\"Aula\tTab\"\tTerra\n"}},
		{"import: aula troppo lunga", "POST", "/api/structure/import", A, map[string]any{"instituteId": 1, "csv": "Edificio;Aula;Piano\nEdificio Z;" + strings.Repeat("a", 201) + ";Terra\n"}},
		{"export: dopo l'import", "GET", "/api/structure/export.csv?instituteId=1", A, nil},
		{"istituto: dopo l'import", "GET", "/api/structure/institutes/1", A, nil},
	}

	for _, c := range casi {
		t.Run(c.name, func(t *testing.T) {
			want := doRequest(t, node.client, node.base, c.method, c.path, tokens[c.who], c.body)
			got := doRequest(t, env.srv.Client(), env.srv.URL, c.method, c.path, c.who, c.body)
			if os.Getenv("CADENZA_CONFRONTO_DUMP") != "" {
				t.Logf("1.x %d %s\n2.0 %d %s", want.status, want.body, got.status, got.body)
			}
			if c.name == "registry: admin" {
				got.body = dropAvailable(t, got.body)
			}
			if st, ok := volute[c.name]; ok {
				t.Logf("differenza voluta (1.x %d %s)", want.status, clipBody(want.body))
				if got.status != st {
					t.Errorf("stato 2.0 %d, atteso %d\n%s", got.status, st, got.body)
				}
			} else {
				compareExtra(t, want, got)
			}
			wantDB, gotDB := snapshot(t, node.pool), snapshot(t, env.pool)
			if diffs := jsonDiff("db", wantDB, gotDB); len(diffs) > 0 {
				t.Errorf("%d differenze nel database (1.x → 2.0):\n%s", len(diffs), strings.Join(diffs, "\n"))
			}
		})
	}
}

// dropAvailable toglie dal registry dei moduli il campo "available", che è
// solo della 2.0 (entitlement del registro: la 1.x non vende i moduli), dopo
// aver verificato che con tutto il catalogo acquistato valga true; il resto
// del corpo si confronta con la 1.x.
func dropAvailable(t *testing.T, body []byte) []byte {
	t.Helper()
	var v struct {
		Modules []map[string]any `json:"modules"`
	}
	if err := json.Unmarshal(body, &v); err != nil {
		t.Fatalf("registry: %v", err)
	}
	for _, m := range v.Modules {
		if m["available"] != true {
			t.Errorf("registry: modulo %v con available=%v, atteso true", m["key"], m["available"])
		}
		delete(m, "available")
	}
	out, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// compareExtra confronta stato, Content-Type e corpo: i CSV byte per byte
// (con il Content-Disposition), i JSON normalizzati con le liste annidate
// ordinate per id. I 500 inattesi della 1.x (con lo stack) solo per stato.
func compareExtra(t *testing.T, want, got response) {
	t.Helper()
	if got.status != want.status {
		t.Fatalf("stato: 1.x %d, 2.0 %d\n1.x %s\n2.0 %s", want.status, got.status, clipBody(want.body), clipBody(got.body))
	}
	if a, b := mediaType(want.header), mediaType(got.header); a != b {
		t.Errorf("Content-Type: 1.x %q, 2.0 %q", a, b)
	}
	if mediaType(want.header) == "text/csv" {
		if a, b := want.header.Get("Content-Type"), got.header.Get("Content-Type"); a != b {
			t.Errorf("Content-Type: 1.x %q, 2.0 %q", a, b)
		}
		if a, b := want.header.Get("Content-Disposition"), got.header.Get("Content-Disposition"); a != b {
			t.Errorf("Content-Disposition: 1.x %q, 2.0 %q", a, b)
		}
		if string(want.body) != string(got.body) {
			t.Errorf("CSV diverso:\n1.x %q\n2.0 %q", want.body, got.body)
		}
		return
	}
	if want.status >= 500 && !isRouteError(want.body) {
		return
	}
	wantJSON := sortNested(dropKey(normalizeBody(t, "1.x", want.body), "qrToken"))
	gotJSON := sortNested(normalizeBody(t, "2.0", got.body))
	if diffs := jsonDiff("", wantJSON, gotJSON); len(diffs) > 0 {
		t.Errorf("%d differenze nel corpo (1.x → 2.0):\n%s\n1.x %s\n2.0 %s", len(diffs), strings.Join(diffs, "\n"), clipBody(want.body), clipBody(got.body))
	}
}

// sortNested ordina per id le liste degli include annidati, che la 1.x non
// ordina ("rooms", "equipment", "buildings" dentro un oggetto); le liste di
// primo livello hanno un ORDER BY e si confrontano così come sono.
func sortNested(v any) any {
	root, ok := v.(map[string]any)
	if !ok {
		return v
	}
	fn := func(key string, val any) any {
		switch key {
		case "rooms", "equipment", "buildings":
			return sortByID(val)
		}
		return val
	}
	out := make(map[string]any, len(root))
	for k, val := range root {
		out[k] = walk(val, fn)
	}
	return out
}

func clipBody(b []byte) string {
	if len(b) > 600 {
		return string(b[:600]) + "…"
	}
	return string(b)
}
