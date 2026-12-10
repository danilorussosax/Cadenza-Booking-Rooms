package structureapi_test

import (
	"net/http"
	"reflect"
	"regexp"
	"slices"
	"testing"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/structureapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
)

var isoInstant = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}\.\d{3}Z$`)

// Chiavi dei modelli della 1.x, nell'ordine di Sequelize.
var (
	roomKeys = []string{"id", "buildingId", "name", "code", "floor", "capacity", "type",
		"allowedRoles", "allowedCourseIds", "isBookable", "requireCheckIn", "requiresApproval",
		"notes", "photoUrl", "qrToken", "createdAt", "updatedAt", "deletedAt"}
	buildingKeys = []string{"id", "instituteId", "name", "code", "address", "floors", "description",
		"displayEnabled", "displayIntervalSec", "displayConcertsDays", "displayConcertsEnabled",
		"displayConcertsCount", "displayConcertsIntervalSec", "displayBookingsEnabled",
		"displayAnnouncementsEnabled", "displayAnnouncementsCount", "displayAnnouncementsIntervalSec",
		"displayAnnouncementsPinnedOnly", "displayViewMode", "checkInDefault",
		"createdAt", "updatedAt", "deletedAt"}
	instituteKeys = []string{"id", "name", "code", "address", "city", "country", "timezone",
		"description", "logoUrl", "appIconUrl", "copyright", "legalName", "vatNumber", "fiscalCode",
		"pecEmail", "contactEmail", "dpoName", "dpoEmail", "jurisdictionCity", "subProcessors",
		"checkInRequireInstituteNetwork", "instituteNetworkCidrs", "moduleMonteOreEnabled",
		"moduleInstrumentLoansEnabled", "initialSetupLinkTtlDays", "createdAt", "updatedAt", "deletedAt"}
	equipmentKeys = []string{"id", "roomId", "name", "type", "brand", "model", "quantity",
		"serialNumber", "notes", "isWorking", "createdAt", "updatedAt", "deletedAt"}
	courseKeys      = []string{"levels", "id", "code", "name", "department", "description", "isActive", "createdAt", "updatedAt", "deletedAt"}
	courseLevelKeys = []string{"id", "code", "name", "sortOrder", "createdAt", "updatedAt"}
)

// expectExactKeys verifica che obj abbia esattamente le chiavi indicate.
func expectExactKeys(t *testing.T, what string, obj map[string]any, keys ...[]string) {
	t.Helper()
	var want []string
	for _, k := range keys {
		want = append(want, k...)
	}
	got := make([]string, 0, len(obj))
	for k := range obj {
		got = append(got, k)
	}
	slices.Sort(got)
	want = slices.Clone(want)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("%s: chiavi %v\nattese %v", what, got, want)
	}
	for _, k := range []string{"createdAt", "updatedAt"} {
		if v, ok := obj[k]; ok {
			if s, _ := v.(string); !isoInstant.MatchString(s) {
				t.Errorf("%s.%s = %v, atteso formato toISOString", what, k, v)
			}
		}
	}
}

func without(keys []string, drop string) []string {
	return slices.DeleteFunc(slices.Clone(keys), func(k string) bool { return k == drop })
}

func asMap(t *testing.T, v any) map[string]any {
	t.Helper()
	m, ok := v.(map[string]any)
	if !ok {
		t.Fatalf("atteso un oggetto, trovato %T %v", v, v)
	}
	return m
}

func TestIntegrazioneRooms(t *testing.T) {
	env := newEnv(t, seedE2E)

	t.Run("lista con building, institute ed equipment annidati", func(t *testing.T) {
		before := env.db.n.Load()
		body := env.getJSON(t, "/api/structure/rooms", auth.RoleAdmin, http.StatusOK)
		// 3 query fisse (aule+edifici, istituti, attrezzature): niente N+1.
		if n := env.db.n.Load() - before; n != 3 {
			t.Errorf("query eseguite: %d, attese 3", n)
		}
		rooms := list(t, body, "rooms")
		// Ordine per nome; esclusa l'aula cancellata logicamente.
		if got, want := names(rooms), []string{"Aula 101", "Aula B1", "Aula docenti", "Sala concerti"}; !slices.Equal(got, want) {
			t.Fatalf("aule %v, attese %v", got, want)
		}
		r := rooms[0]
		expectExactKeys(t, "room", r, roomKeys, []string{"building", "equipment"})
		b := asMap(t, r["building"])
		expectExactKeys(t, "room.building", b, buildingKeys, []string{"institute"})
		expectExactKeys(t, "room.building.institute", asMap(t, b["institute"]), instituteKeys)
		eq := list(t, r, "equipment")
		if got := names(eq); !slices.Equal(got, []string{"Leggio", "Steinway"}) {
			t.Errorf("equipment %v", got)
		}
		expectExactKeys(t, "room.equipment[0]", eq[0], equipmentKeys)
		if r["qrToken"] != "e2e-room-101-qr-fixed-token-12345" {
			t.Errorf("admin: qrToken = %v", r["qrToken"])
		}
		if !reflect.DeepEqual(r["allowedRoles"], []any{"admin", "docente", "studente"}) {
			t.Errorf("allowedRoles = %v (default della colonna)", r["allowedRoles"])
		}
		if !reflect.DeepEqual(b["floors"], []any{"Piano terra", "Primo piano"}) {
			t.Errorf("floors = %v", b["floors"])
		}
		if r["deletedAt"] != nil {
			t.Errorf("deletedAt = %v", r["deletedAt"])
		}
		// Un'aula senza attrezzature ha [] e non manca la chiave.
		if eq := list(t, rooms[1], "equipment"); len(eq) != 0 {
			t.Errorf("Aula B1: equipment %v", eq)
		}
		docenti := rooms[2]
		if docenti["isBookable"] != false || !reflect.DeepEqual(docenti["allowedCourseIds"], []any{1.0}) || docenti["requireCheckIn"] != nil {
			t.Errorf("Aula docenti: %v", docenti)
		}
	})

	t.Run("nessun filtro per ruolo, qrToken solo agli admin", func(t *testing.T) {
		for _, role := range []string{auth.RoleStudente, auth.RoleDocente} {
			rooms := list(t, env.getJSON(t, "/api/structure/rooms", role, http.StatusOK), "rooms")
			// Come nella 1.x anche le aule non prenotabili o riservate ad
			// altri ruoli sono in lista.
			if len(rooms) != 4 {
				t.Errorf("%s: %d aule, attese 4", role, len(rooms))
			}
			for _, r := range rooms {
				if _, ok := r["qrToken"]; ok {
					t.Errorf("%s: qrToken esposto in %v", role, r["name"])
				}
				expectExactKeys(t, role+" room", r, without(roomKeys, "qrToken"), []string{"building", "equipment"})
			}
		}
		rooms := list(t, env.getJSON(t, "/api/structure/rooms", auth.RoleAdmin, http.StatusOK), "rooms")
		if v, ok := rooms[3]["qrToken"]; !ok || v != nil {
			t.Errorf("admin: qrToken nullo deve essere null, trovato %v (presente %v)", v, ok)
		}
	})

	t.Run("filtri", func(t *testing.T) {
		cases := []struct {
			query string
			want  []string
		}{
			{"?bookable=true", []string{"Aula 101", "Aula B1", "Sala concerti"}},
			{"?bookable=1", []string{"Aula 101", "Aula B1", "Aula docenti", "Sala concerti"}},
			{"?bookable=true&bookable=true", []string{"Aula 101", "Aula B1", "Aula docenti", "Sala concerti"}},
			{"?buildingId=2", []string{"Aula B1"}},
			{"?buildingId=1&bookable=true", []string{"Aula 101", "Sala concerti"}},
			{"?buildingId=1&buildingId=2&bookable=true", []string{"Aula 101", "Aula B1", "Sala concerti"}},
			{"?buildingId=", []string{"Aula 101", "Aula B1", "Aula docenti", "Sala concerti"}},
			{"?buildingId=abc", []string{}},
			{"?buildingId=99999999999", []string{}},
			{"?buildingId=999", []string{}},
		}
		for _, tc := range cases {
			rooms := list(t, env.getJSON(t, "/api/structure/rooms"+tc.query, auth.RoleStudente, http.StatusOK), "rooms")
			if got := names(rooms); !slices.Equal(got, tc.want) {
				t.Errorf("%s: %v, attese %v", tc.query, got, tc.want)
			}
		}
	})
}

func TestIntegrazioneRoomsCancellazioniLogiche(t *testing.T) {
	env := newEnv(t, seedE2E, `
		-- Edificio cancellato con un'aula rimasta viva (orfana): fuori lista.
		INSERT INTO buildings (id, "instituteId", name, "createdAt", "updatedAt", "deletedAt")
		VALUES (3, 1, 'Edificio cancellato', now(), now(), now());
		INSERT INTO rooms (id, "buildingId", name, floor, "createdAt", "updatedAt")
		VALUES (6, 3, 'Aula orfana', 'Terra', now(), now());
		-- Attrezzatura cancellata: fuori dall'include.
		INSERT INTO equipment (id, "roomId", name, "createdAt", "updatedAt", "deletedAt")
		VALUES (3, 1, 'Vecchio mixer', now(), now(), now());
		-- Istituto cancellato: l'include vale null, l'edificio resta.
		INSERT INTO institutes (id, name, "createdAt", "updatedAt", "deletedAt")
		VALUES (2, 'Istituto cancellato', now(), now(), now());
		INSERT INTO buildings (id, "instituteId", name, "createdAt", "updatedAt")
		VALUES (4, 2, 'Edificio senza istituto', now(), now());
		INSERT INTO rooms (id, "buildingId", name, floor, "createdAt", "updatedAt")
		VALUES (7, 4, 'Aula zeta', 'Terra', now(), now());
	`)

	rooms := list(t, env.getJSON(t, "/api/structure/rooms", auth.RoleAdmin, http.StatusOK), "rooms")
	if got, want := names(rooms), []string{"Aula 101", "Aula B1", "Aula docenti", "Aula zeta", "Sala concerti"}; !slices.Equal(got, want) {
		t.Fatalf("aule %v, attese %v", got, want)
	}
	if got := names(list(t, rooms[0], "equipment")); !slices.Equal(got, []string{"Leggio", "Steinway"}) {
		t.Errorf("equipment %v", got)
	}
	z := asMap(t, rooms[3]["building"])
	if v, ok := z["institute"]; !ok || v != nil {
		t.Errorf("istituto cancellato: institute = %v (presente %v), atteso null", v, ok)
	}

	buildings := list(t, env.getJSON(t, "/api/structure/buildings", auth.RoleAdmin, http.StatusOK), "buildings")
	if got, want := names(buildings), []string{"Edificio A", "Edificio B", "Edificio senza istituto"}; !slices.Equal(got, want) {
		t.Errorf("edifici %v, attesi %v", got, want)
	}
	env.getJSON(t, "/api/structure/buildings/3", auth.RoleAdmin, http.StatusNotFound)
}

func TestIntegrazioneBuildings(t *testing.T) {
	env := newEnv(t, seedE2E)

	t.Run("lista con institute e rooms (senza equipment)", func(t *testing.T) {
		before := env.db.n.Load()
		body := env.getJSON(t, "/api/structure/buildings", auth.RoleStudente, http.StatusOK)
		if n := env.db.n.Load() - before; n != 3 {
			t.Errorf("query eseguite: %d, attese 3", n)
		}
		buildings := list(t, body, "buildings")
		if got := names(buildings); !slices.Equal(got, []string{"Edificio A", "Edificio B"}) {
			t.Fatalf("edifici %v", got)
		}
		a := buildings[0]
		expectExactKeys(t, "building", a, buildingKeys, []string{"institute", "rooms"})
		expectExactKeys(t, "building.institute", asMap(t, a["institute"]), instituteKeys)
		rooms := list(t, a, "rooms")
		// Ordine per nome; esclusa l'aula cancellata.
		if got := names(rooms); !slices.Equal(got, []string{"Aula 101", "Aula docenti", "Sala concerti"}) {
			t.Errorf("rooms %v", got)
		}
		expectExactKeys(t, "building.rooms[0] (studente)", rooms[0], without(roomKeys, "qrToken"))
		if b := buildings[1]; b["displayViewMode"] != "daily" || b["checkInDefault"] != true || b["code"] != "B" {
			t.Errorf("Edificio B: %v", b)
		}
	})

	t.Run("filtro instituteId", func(t *testing.T) {
		for query, want := range map[string]int{"?instituteId=1": 2, "?instituteId=2": 0, "?instituteId=x": 0, "?instituteId=": 2} {
			if got := len(list(t, env.getJSON(t, "/api/structure/buildings"+query, auth.RoleDocente, http.StatusOK), "buildings")); got != want {
				t.Errorf("%s: %d edifici, attesi %d", query, got, want)
			}
		}
	})

	t.Run("dettaglio con rooms ed equipment", func(t *testing.T) {
		before := env.db.n.Load()
		body := env.getJSON(t, "/api/structure/buildings/1", auth.RoleAdmin, http.StatusOK)
		if n := env.db.n.Load() - before; n != 4 {
			t.Errorf("query eseguite: %d, attese 4", n)
		}
		b := asMap(t, body["building"])
		expectExactKeys(t, "building", b, buildingKeys, []string{"institute", "rooms"})
		rooms := list(t, b, "rooms")
		if got := names(rooms); !slices.Equal(got, []string{"Aula 101", "Aula docenti", "Sala concerti"}) {
			t.Errorf("rooms %v", got)
		}
		expectExactKeys(t, "building.rooms[0]", rooms[0], roomKeys, []string{"equipment"})
		if got := names(list(t, rooms[0], "equipment")); !slices.Equal(got, []string{"Leggio", "Steinway"}) {
			t.Errorf("equipment %v", got)
		}
		if eq := list(t, rooms[2], "equipment"); len(eq) != 0 {
			t.Errorf("Sala concerti: equipment %v", eq)
		}
	})

	t.Run("id inesistenti o non validi", func(t *testing.T) {
		for _, id := range []string{"999", "0", "-1", "abc", "1.5", "99999999999"} {
			body := env.getJSON(t, "/api/structure/buildings/"+id, auth.RoleStudente, http.StatusNotFound)
			if !reflect.DeepEqual(body, map[string]any{"error": "Edificio non trovato"}) {
				t.Errorf("id %s: %v", id, body)
			}
		}
		// Spazi e zeri iniziali valgono come per il cast di PostgreSQL.
		env.getJSON(t, "/api/structure/buildings/01", auth.RoleStudente, http.StatusOK)
	})
}

func TestIntegrazioneRotteRiservate(t *testing.T) {
	env := newEnv(t, seedE2E)
	for _, path := range []string{"/api/structure/rooms", "/api/structure/buildings", "/api/structure/buildings/1"} {
		if res := env.get(t, path, ""); res.status != http.StatusUnauthorized {
			t.Errorf("%s anonimo: stato %d, atteso 401", path, res.status)
		}
	}
	// Le rotte pubbliche non passano dal middleware di autenticazione.
	for _, path := range []string{"/api/structure/institutes/public", "/api/public/institute", "/api/courses", "/api/courses/1", "/api/course-levels"} {
		env.getJSON(t, path, "", http.StatusOK)
	}
}

func TestIntegrazioneInstitutePubblico(t *testing.T) {
	env := newEnv(t, seedE2E)

	body := env.getJSON(t, "/api/public/institute", "", http.StatusOK)
	want := map[string]any{"id": 1.0, "name": "Conservatorio E2E", "code": "CE2E", "city": "Roma",
		"logoUrl": "/storage/logo-e2e.png", "copyright": "© Conservatorio E2E"}
	if !reflect.DeepEqual(body["institute"], want) {
		t.Errorf("public/institute = %v\natteso %v", body["institute"], want)
	}

	info := asMap(t, env.getJSON(t, "/api/structure/institutes/public", "", http.StatusOK)["institute"])
	expectExactKeys(t, "institutes/public", info, []string{"id", "name", "code", "logoUrl", "appIconUrl",
		"address", "city", "country", "copyright", "legalName", "vatNumber", "fiscalCode", "pecEmail",
		"contactEmail", "dpoName", "dpoEmail", "jurisdictionCity", "subProcessors",
		"moduleMonteOreEnabled", "moduleInstrumentLoansEnabled"})
	if !reflect.DeepEqual(info["subProcessors"], []any{map[string]any{"name": "Hosting", "purpose": "server", "country": "IT"}}) {
		t.Errorf("subProcessors = %v", info["subProcessors"])
	}

	// Il primo istituto non cancellato per id; nessuno → null.
	if _, err := env.pool.Exec(t.Context(), `UPDATE institutes SET "deletedAt" = now()`); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/api/public/institute", "/api/structure/institutes/public"} {
		if body := env.getJSON(t, path, "", http.StatusOK); !reflect.DeepEqual(body, map[string]any{"institute": nil}) {
			t.Errorf("%s senza istituti: %v", path, body)
		}
	}
}

func TestIntegrazioneCourses(t *testing.T) {
	env := newEnv(t, seedE2E, `
		-- levels è TEXT: vuoto, NULL o JSON non valido → default del getter della 1.x.
		INSERT INTO courses (id, code, name, levels, "isActive", "createdAt", "updatedAt") VALUES
			(10, 'V1', 'Vuoto', '', true, now(), now()),
			(11, 'V2', 'Nullo', NULL, true, now(), now()),
			(12, 'V3', 'Rotto', '[triennio', true, now(), now()),
			(13, 'V4', 'Attivo nullo', '["master"]', NULL, now(), now());
	`)

	courses := list(t, env.getJSON(t, "/api/courses", "", http.StatusOK), "courses")
	codes := make([]string, len(courses))
	for i, c := range courses {
		codes[i], _ = c["code"].(string)
		expectExactKeys(t, "course", c, courseKeys)
	}
	if want := []string{"PIA", "V1", "V2", "V3"}; !slices.Equal(codes, want) {
		t.Errorf("corsi attivi %v, attesi %v", codes, want)
	}
	for _, c := range courses[1:] {
		if !reflect.DeepEqual(c["levels"], []any{"triennio", "biennio"}) {
			t.Errorf("%v: levels %v, atteso il default", c["code"], c["levels"])
		}
	}

	all := list(t, env.getJSON(t, "/api/courses?active=false", "", http.StatusOK), "courses")
	if len(all) != 6 || all[0]["code"] != "ARC" || !reflect.DeepEqual(all[0]["levels"], []any{"biennio"}) {
		t.Errorf("active=false: %v", all)
	}
	if got := len(list(t, env.getJSON(t, "/api/courses?active=no", "", http.StatusOK), "courses")); got != 4 {
		t.Errorf("active=no: %d corsi, attesi 4 (solo active=false toglie il filtro)", got)
	}

	// Stessi campi con e senza login: la rotta della 1.x è pubblica.
	anon := env.get(t, "/api/courses/1", "")
	logged := env.get(t, "/api/courses/1", auth.RoleStudente)
	if anon.status != http.StatusOK || string(anon.body) != string(logged.body) {
		t.Errorf("anonimo %d %s\nstudente %d %s", anon.status, anon.body, logged.status, logged.body)
	}
	expectExactKeys(t, "course", asMap(t, env.getJSON(t, "/api/courses/2", "", http.StatusOK)["course"]), courseKeys)

	for _, id := range []string{"3", "999", "abc"} {
		body := env.getJSON(t, "/api/courses/"+id, "", http.StatusNotFound)
		if !reflect.DeepEqual(body, map[string]any{"error": "Corso non trovato"}) {
			t.Errorf("corso %s: %v", id, body)
		}
	}
}

func TestIntegrazioneCourseLevels(t *testing.T) {
	env := newEnv(t, seedE2E)
	levels := list(t, env.getJSON(t, "/api/course-levels", "", http.StatusOK), "levels")
	codes := make([]string, len(levels))
	for i, l := range levels {
		codes[i], _ = l["code"].(string)
		expectExactKeys(t, "level", l, courseLevelKeys)
	}
	// sortOrder e poi nome.
	if want := []string{"triennio", "biennio", "master"}; !slices.Equal(codes, want) {
		t.Errorf("livelli %v, attesi %v", codes, want)
	}

	empty := newEnv(t)
	if body := empty.getJSON(t, "/api/course-levels", "", http.StatusOK); !reflect.DeepEqual(body, map[string]any{"levels": []any{}}) {
		t.Errorf("senza livelli: %v", body)
	}
	if body := empty.getJSON(t, "/api/structure/rooms", auth.RoleAdmin, http.StatusOK); !reflect.DeepEqual(body, map[string]any{"rooms": []any{}}) {
		t.Errorf("senza aule: %v", body)
	}
	if body := empty.getJSON(t, "/api/structure/buildings", auth.RoleAdmin, http.StatusOK); !reflect.DeepEqual(body, map[string]any{"buildings": []any{}}) {
		t.Errorf("senza edifici: %v", body)
	}
}

func TestRegisterSenzaAuthenticate(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("Register senza Authenticate deve andare in panic")
		}
	}()
	structureapi.Register(http.NewServeMux(), structureapi.Deps{})
}
