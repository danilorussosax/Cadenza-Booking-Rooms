package structureapi_test

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
)

// writeRoutes sono tutte le rotte di scrittura del pacchetto.
var writeRoutes = []struct{ method, path string }{
	{"POST", "/api/structure/buildings"},
	{"POST", "/api/structure/buildings/bulk-delete"},
	{"PUT", "/api/structure/buildings/1"},
	{"DELETE", "/api/structure/buildings/1"},
	{"PATCH", "/api/structure/buildings/1/checkin-default"},
	{"POST", "/api/structure/rooms"},
	{"POST", "/api/structure/rooms/bulk-delete"},
	{"PUT", "/api/structure/rooms/1"},
	{"DELETE", "/api/structure/rooms/1"},
	{"DELETE", "/api/structure/rooms/1/photo"},
	{"POST", "/api/structure/rooms/1/qr/regenerate"},
	{"POST", "/api/structure/rooms/qr/bulk-regenerate"},
	{"POST", "/api/structure/equipment"},
	{"PUT", "/api/structure/equipment/1"},
	{"DELETE", "/api/structure/equipment/1"},
	{"POST", "/api/structure/equipment-templates"},
	{"POST", "/api/structure/equipment-templates/bulk-delete"},
	{"PUT", "/api/structure/equipment-templates/1"},
	{"DELETE", "/api/structure/equipment-templates/1"},
	{"POST", "/api/structure/institutes"},
	{"PUT", "/api/structure/institutes/1"},
	{"DELETE", "/api/structure/institutes/1"},
	{"POST", "/api/structure/institutes/1/logo"},
	{"DELETE", "/api/structure/institutes/1/logo"},
	{"PUT", "/api/structure/module-settings"},
	{"PUT", "/api/structure/checkin-settings"},
	{"POST", "/api/courses"},
	{"POST", "/api/courses/bulk-delete"},
	{"PUT", "/api/courses/1"},
	{"DELETE", "/api/courses/1"},
	{"POST", "/api/course-levels"},
	{"POST", "/api/course-levels/bulk-delete"},
	{"PUT", "/api/course-levels/1"},
	{"DELETE", "/api/course-levels/1"},
}

// Le scritture sono solo per gli admin: 401 senza login, 403 per studenti e
// docenti, e nessuna riga cambia.
func TestIntegrazioneScrittureSoloAdmin(t *testing.T) {
	env := newWriteEnv(t, seedScritture)
	before := snapshot(t, env.pool)
	for _, r := range writeRoutes {
		if res := env.do(t, r.method, r.path, "", map[string]any{"ids": []int{1}}); res.status != http.StatusUnauthorized {
			t.Errorf("%s %s anonimo: %d %s", r.method, r.path, res.status, res.body)
		}
		for _, role := range []string{auth.RoleStudente, auth.RoleDocente} {
			res := env.do(t, r.method, r.path, role, map[string]any{"ids": []int{1}})
			if res.status != http.StatusForbidden || !strings.Contains(string(res.body), "permessi insufficienti") {
				t.Errorf("%s %s come %s: %d %s", r.method, r.path, role, res.status, res.body)
			}
		}
	}
	if diffs := jsonDiff("db", before, snapshot(t, env.pool)); len(diffs) > 0 {
		t.Errorf("il database è cambiato:\n%s", strings.Join(diffs, "\n"))
	}
}

// Validatori di express-validator (details) e pickAllowed (code, field).
func TestIntegrazioneScrittureValidazione(t *testing.T) {
	env := newWriteEnv(t, seedScritture)
	A := auth.RoleAdmin

	body := env.doJSON(t, "POST", "/api/structure/rooms", A, map[string]any{"buildingId": "x", "floor": "  "}, 400)
	details := list(t, body, "details")
	if body["error"] != "Validazione fallita" || len(details) != 2 ||
		details[0]["path"] != "buildingId" || details[0]["value"] != "x" || details[0]["msg"] != "Invalid value" ||
		details[1]["path"] != "name" || details[1]["location"] != "body" {
		t.Errorf("validazione aula: %v", body)
	}
	if _, has := details[1]["value"]; has {
		t.Errorf("campo assente: value non deve esserci: %v", details[1])
	}

	body = env.doJSON(t, "POST", "/api/structure/buildings", A, map[string]any{"instituteId": 1, "name": "X", "displayConcertsCount": 101}, 400)
	if body["code"] != "OUT_OF_RANGE" || body["field"] != "displayConcertsCount" || body["error"] != `Campo "displayConcertsCount" massimo 100` {
		t.Errorf("fuori intervallo: %v", body)
	}
	body = env.doJSON(t, "PUT", "/api/structure/rooms/1", A, map[string]any{"type": "palestra"}, 400)
	if body["code"] != "INVALID_ENUM" || !strings.HasPrefix(body["error"].(string), `Valore "palestra" non valido per "type". Ammessi: studio, sala_prove`) {
		t.Errorf("enum: %v", body)
	}
	body = env.doJSON(t, "PUT", "/api/structure/rooms/1", A, map[string]any{"floor": nil}, 400)
	if body["code"] != "VALIDATION_FAILED" || list(t, body, "details")[0]["message"] != "Room.floor cannot be null" {
		t.Errorf("floor null: %v", body)
	}
	body = env.doJSON(t, "POST", "/api/structure/buildings", A, map[string]any{"instituteId": 999, "name": "X"}, 409)
	if body["code"] != "FK_VIOLATION" {
		t.Errorf("istituto inesistente: %v", body)
	}
	body = env.doJSON(t, "PUT", "/api/structure/checkin-settings", A, map[string]any{
		"checkInRequireInstituteNetwork": true, "instituteNetworkCidrs": []any{"10.0.0.0/8", 5, "1.2.3.4/40"},
	}, 400)
	errs := list(t, body, "errors")
	if body["code"] != "INVALID_CIDR" || len(errs) != 2 || errs[0]["index"] != 1.0 || errs[0]["value"] != 5.0 ||
		errs[1]["error"] != "ipaddr: the address has neither IPv6 nor IPv4 CIDR format" {
		t.Errorf("CIDR: %v", body)
	}
	// Nessuna delle richieste rifiutate ha scritto.
	if n := countRows(t, env.pool, `SELECT count(*) FROM institutes WHERE "updatedAt" <> $1`, t0); n != 0 {
		t.Errorf("%d istituti modificati", n)
	}
}

// Una PUT senza cambi non scrive (updatedAt resta), una con cambi sì; il
// qrToken non esce mai e i campi gestiti da rotte dedicate non cambiano.
func TestIntegrazioneScrittureModificheEQrToken(t *testing.T) {
	env := newWriteEnv(t, seedScritture)
	A := auth.RoleAdmin

	room := env.doJSON(t, "PUT", "/api/structure/rooms/1", A, map[string]any{"name": "Aula 101", "allowedRoles": []any{"admin", "docente", "studente"}}, 200)["room"].(map[string]any)
	if room["updatedAt"] != "2026-01-01T00:00:00.000Z" {
		t.Errorf("PUT senza cambi ha scritto: %v", room["updatedAt"])
	}
	if _, has := room["qrToken"]; has {
		t.Error("qrToken nella risposta della PUT")
	}
	room = env.doJSON(t, "PUT", "/api/structure/rooms/1", A, map[string]any{"name": "Aula 1", "qrToken": "rubato", "photoUrl": "/storage/x"}, 200)["room"].(map[string]any)
	if room["name"] != "Aula 1" || room["updatedAt"] == "2026-01-01T00:00:00.000Z" || room["photoUrl"] != nil {
		t.Errorf("PUT: %v", room)
	}
	if n := countRows(t, env.pool, `SELECT count(*) FROM rooms WHERE id = 1 AND "qrToken" = 'e2e-room-101-qr-fixed-token-12345'`); n != 1 {
		t.Error("la PUT ha cambiato il qrToken")
	}

	created := env.doJSON(t, "POST", "/api/structure/rooms", A, map[string]any{"buildingId": 1, "name": "Nuova", "floor": "T"}, 201)["room"].(map[string]any)
	if _, has := created["qrToken"]; has {
		t.Error("qrToken nella risposta della POST")
	}
	if created["capacity"] != 1.0 || created["type"] != "studio" || created["requireCheckIn"] != nil {
		t.Errorf("default dell'aula: %v", created)
	}

	res := env.doJSON(t, "POST", "/api/structure/rooms/1/qr/regenerate", A, nil, 200)
	url, _ := res["url"].(string)
	var token string
	if err := env.pool.QueryRow(context.Background(), `SELECT "qrToken" FROM rooms WHERE id = 1`).Scan(&token); err != nil {
		t.Fatal(err)
	}
	if res["ok"] != true || res["roomId"] != 1.0 || len(token) != 32 || !strings.HasSuffix(url, "/check-in/room/1?t="+token) {
		t.Errorf("rigenerazione: %v (token %q)", res, token)
	}
	res = env.doJSON(t, "POST", "/api/structure/rooms/qr/bulk-regenerate", A, nil, 200)
	if res["updated"] != 7.0 || countRows(t, env.pool, `SELECT count(DISTINCT "qrToken") FROM rooms WHERE "deletedAt" IS NULL`) != 7 {
		t.Errorf("rigenerazione in blocco: %v", res)
	}
	if countRows(t, env.pool, `SELECT count(*) FROM rooms WHERE id = 5 AND "qrToken" IS NULL`) != 1 {
		t.Error("rigenerato il token di un'aula cancellata")
	}
}

// Eliminare un edificio cancella (soft) le sue aule e tutte le loro
// prenotazioni, rimuove le foto dal disco e lascia stare il resto.
func TestIntegrazioneScrittureCascataEdificio(t *testing.T) {
	env := newWriteEnv(t, seedScritture)
	res := env.doJSON(t, "DELETE", "/api/structure/buildings/2", auth.RoleAdmin, nil, 200)
	if res["message"] != "Edificio eliminato" || res["removedBookings"] != 3.0 {
		t.Errorf("risposta: %v", res)
	}
	checks := map[string]int{
		`SELECT count(*) FROM buildings WHERE id = 2 AND "deletedAt" IS NOT NULL AND "updatedAt" = '2026-01-01Z'`: 1,
		`SELECT count(*) FROM rooms WHERE id IN (3, 4) AND "deletedAt" IS NOT NULL`:                               2,
		// Anche la prenotazione annullata; quella già cancellata resta com'era.
		`SELECT count(*) FROM bookings WHERE id IN (1, 2, 3) AND "deletedAt" IS NOT NULL`: 3,
		`SELECT count(*) FROM bookings WHERE id = 4 AND "deletedAt" = '2026-01-01Z'`:      1,
		`SELECT count(*) FROM bookings WHERE "deletedAt" IS NULL`:                         3,
		`SELECT count(*) FROM rooms WHERE "deletedAt" IS NULL`:                            4,
	}
	for q, want := range checks {
		if got := countRows(t, env.pool, q); got != want {
			t.Errorf("%s: %d, attesi %d", q, got, want)
		}
	}
	if _, err := os.Stat(filepath.Join(env.uploads, "room-4-1700000000000.webp")); !os.IsNotExist(err) {
		t.Errorf("foto dell'aula ancora su disco: %v", err)
	}
	if _, err := os.Stat(filepath.Join(env.uploads, "room-2-1700000000000.webp")); err != nil {
		t.Errorf("foto di un'altra aula rimossa: %v", err)
	}
	env.doJSON(t, "DELETE", "/api/structure/buildings/2", auth.RoleAdmin, nil, 404)
	// Le letture non vedono più l'edificio e le sue aule.
	env.doJSON(t, "GET", "/api/structure/buildings/2", auth.RoleAdmin, nil, 404)
	rooms := list(t, env.doJSON(t, "GET", "/api/structure/rooms?buildingId=2", auth.RoleAdmin, nil, 200), "rooms")
	if len(rooms) != 0 {
		t.Errorf("aule ancora visibili: %v", names(rooms))
	}
}

// Eliminare un istituto cancella edifici, aule e prenotazioni e rimuove logo
// e foto; i bulk-delete contano solo le righe davvero cancellate.
func TestIntegrazioneScrittureCascataIstitutoEBulk(t *testing.T) {
	env := newWriteEnv(t, seedScritture)
	A := auth.RoleAdmin
	res := env.doJSON(t, "DELETE", "/api/structure/institutes/2", A, nil, 200)
	if res["removedBookings"] != 1.0 {
		t.Errorf("risposta: %v", res)
	}
	if countRows(t, env.pool, `SELECT count(*) FROM institutes WHERE id = 2 AND "deletedAt" IS NOT NULL AND "updatedAt" = "deletedAt"`) != 1 ||
		countRows(t, env.pool, `SELECT count(*) FROM buildings WHERE id = 3 AND "deletedAt" IS NOT NULL`) != 1 ||
		countRows(t, env.pool, `SELECT count(*) FROM rooms WHERE id = 6 AND "deletedAt" IS NOT NULL`) != 1 ||
		countRows(t, env.pool, `SELECT count(*) FROM bookings WHERE id = 5 AND "deletedAt" IS NOT NULL`) != 1 {
		t.Error("cascata dell'istituto incompleta")
	}
	if _, err := os.Stat(filepath.Join(env.uploads, "institute-2-1700000000000.png")); !os.IsNotExist(err) {
		t.Errorf("logo ancora su disco: %v", err)
	}

	// Aule: 5 è già cancellata (le sue prenotazioni si cancellano comunque,
	// come nella 1.x), 999 non esiste.
	res = env.doJSON(t, "POST", "/api/structure/rooms/bulk-delete", A, map[string]any{"ids": []any{"1", 5, 999}}, 200)
	if res["deleted"] != 1.0 || res["removedBookings"] != 2.0 {
		t.Errorf("bulk aule: %v", res)
	}
	res = env.doJSON(t, "POST", "/api/structure/buildings/bulk-delete", A, map[string]any{"ids": []any{1, 4}}, 200)
	// Edificio 4 già cancellato: non conta, ma la sua aula 7 rimasta orfana sì.
	if res["deleted"] != 1.0 || res["removedRooms"] != 2.0 || res["removedBookings"] != 0.0 {
		t.Errorf("bulk edifici: %v", res)
	}
	body := env.doJSON(t, "POST", "/api/structure/buildings/bulk-delete", A, map[string]any{"ids": []any{}}, 400)
	if body["error"] != "Nessun id fornito" {
		t.Errorf("bulk vuoto: %v", body)
	}
}

// Eliminare un corso svincola gli utenti attivi (non quelli cancellati) e lo
// cancella (soft); i livelli e le dotazioni si cancellano davvero.
func TestIntegrazioneScrittureCorsiELivelli(t *testing.T) {
	env := newWriteEnv(t, seedScritture)
	A := auth.RoleAdmin
	res := env.doJSON(t, "DELETE", "/api/courses/1", A, nil, 200)
	if res["message"] != "Corso eliminato" || res["detachedUsers"] != 1.0 {
		t.Errorf("risposta: %v", res)
	}
	if countRows(t, env.pool, `SELECT count(*) FROM users WHERE id = 2 AND "courseId" IS NULL AND "updatedAt" > '2026-01-01Z'`) != 1 ||
		countRows(t, env.pool, `SELECT count(*) FROM users WHERE id = 4 AND "courseId" = 1`) != 1 ||
		countRows(t, env.pool, `SELECT count(*) FROM courses WHERE id = 1 AND "deletedAt" IS NOT NULL`) != 1 {
		t.Error("cascata del corso sbagliata")
	}
	env.doJSON(t, "GET", "/api/courses/1", "", nil, 404)
	res = env.doJSON(t, "POST", "/api/courses/bulk-delete", A, map[string]any{"ids": []any{2, 3, 4}}, 200)
	if res["deleted"] != 2.0 || res["detachedUsers"] != 2.0 {
		t.Errorf("bulk corsi: %v", res)
	}
	body := env.doJSON(t, "POST", "/api/courses", A, map[string]any{"code": "ZZZ", "name": "Doppione"}, 409)
	if body["error"] != "Codice corso già esistente" {
		t.Errorf("codice di un corso cancellato: %v", body)
	}
	course := env.doJSON(t, "POST", "/api/courses", A, map[string]any{"code": " NEW ", "name": "Nuovo", "id": 1, "deletedAt": "2020-01-01T00:00:00Z"}, 201)["course"].(map[string]any)
	if course["id"] == 1.0 || course["deletedAt"] != nil || course["code"] != "NEW" {
		t.Errorf("mass assignment del corso: %v", course)
	}

	res = env.doJSON(t, "POST", "/api/course-levels/bulk-delete", A, map[string]any{"ids": []any{1, 2, 99}}, 200)
	if res["deleted"] != 2.0 || countRows(t, env.pool, `SELECT count(*) FROM course_levels`) != 1 {
		t.Errorf("bulk livelli: %v", res)
	}
	env.doJSON(t, "DELETE", "/api/structure/equipment-templates/1", A, nil, 200)
	if countRows(t, env.pool, `SELECT count(*) FROM equipment_templates WHERE id = 1`) != 0 {
		t.Error("dotazione non cancellata")
	}
	env.doJSON(t, "DELETE", "/api/structure/equipment/1", A, nil, 200)
	if countRows(t, env.pool, `SELECT count(*) FROM equipment WHERE id = 1 AND "deletedAt" IS NOT NULL`) != 1 {
		t.Error("attrezzatura non cancellata (soft)")
	}
}

// Logo: upload su disco, sostituzione del precedente, rimozione; il file non
// si scrive se l'istituto non esiste e i formati non ammessi sono rifiutati.
func TestIntegrazioneScrittureLogo(t *testing.T) {
	env := newWriteEnv(t, seedScritture)
	A := auth.RoleAdmin
	res := env.doJSON(t, "POST", "/api/structure/institutes/1/logo", A, multipartFile("file", "logo.SVG", "image/svg+xml", []byte("<svg/>")), 200)
	url, _ := res["logoUrl"].(string)
	if !uploadMsRe.MatchString(url) || !strings.HasSuffix(url, ".svg") || res["institute"].(map[string]any)["logoUrl"] != url {
		t.Fatalf("risposta: %v", res)
	}
	data, err := os.ReadFile(filepath.Join(env.uploads, strings.TrimPrefix(url, "/storage/")))
	if err != nil || string(data) != "<svg/>" {
		t.Errorf("file del logo: %q %v", data, err)
	}
	if _, err := os.Stat(filepath.Join(env.uploads, "institute-1-1700000000000.png")); !os.IsNotExist(err) {
		t.Errorf("il logo precedente è ancora su disco: %v", err)
	}
	env.doJSON(t, "POST", "/api/structure/institutes/999/logo", A, multipartFile("file", "x.png", "image/png", []byte("x")), 404)
	env.doJSON(t, "POST", "/api/structure/institutes/1/logo", A, multipartFile("file", "x.gif", "image/gif", []byte("x")), 400)
	env.doJSON(t, "POST", "/api/structure/institutes/1/logo", A, multipartFile("file", "x.png", "image/png", make([]byte, 2<<20+1)), 400)
	if got := len(uploadsListing(t, env.uploads)); got != 4 {
		t.Errorf("%d file nella cartella, attesi 4", got)
	}
	inst := env.doJSON(t, "DELETE", "/api/structure/institutes/1/logo", A, nil, 200)["institute"].(map[string]any)
	if inst["logoUrl"] != nil {
		t.Errorf("logo non rimosso: %v", inst)
	}
	if _, err := os.Stat(filepath.Join(env.uploads, strings.TrimPrefix(url, "/storage/"))); !os.IsNotExist(err) {
		t.Errorf("file del logo ancora su disco: %v", err)
	}
}

// Due PUT concorrenti sulla stessa riga non si perdono i campi: la riga è
// bloccata per tutta la lettura-modifica-scrittura.
func TestIntegrazioneScrittureConcorrenti(t *testing.T) {
	env := newWriteEnv(t, seedScritture)
	var wg sync.WaitGroup
	for i := range 10 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			body := map[string]any{"code": "C"}
			if i%2 == 0 {
				body = map[string]any{"notes": "N"}
			}
			if res := env.do(t, "PUT", "/api/structure/rooms/2", auth.RoleAdmin, body); res.status != 200 {
				t.Errorf("PUT: %d %s", res.status, res.body)
			}
		}()
	}
	wg.Wait()
	if countRows(t, env.pool, `SELECT count(*) FROM rooms WHERE id = 2 AND code = 'C' AND notes = 'N'`) != 1 {
		t.Error("un aggiornamento concorrente si è perso")
	}
}
