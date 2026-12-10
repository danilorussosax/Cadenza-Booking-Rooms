package structureapi_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
)

// jwtSecret1x è il segreto della 1.x avviata dal confronto: i token si
// firmano in Go (auth.Tokens, identici a jsonwebtoken) senza passare dal login.
const jwtSecret1x = "confronto-1x-scritture-segreto-lungo-32+"

// TestIntegrazioneConfronto1xScritture confronta le scritture della 1.x e
// della 2.0 partendo dallo stesso stato: due database tenant PostgreSQL con
// lo schema della 1.x e lo stesso seed (seedScritture), uno servito dall'app
// Express vera (testdata/server1x.js), l'altro dal Go. Ogni caso manda la
// stessa richiesta alle due versioni e confronta stato HTTP, Content-Type,
// corpo JSON, stato delle tabelle dopo la richiesta e file caricati.
//
//	CADENZA_CONFRONTO_1X=1 CADENZA_TEST_DATABASE_URL=… go test ./internal/api/structureapi -run Confronto1xScritture
func TestIntegrazioneConfronto1xScritture(t *testing.T) {
	if os.Getenv(EnvConfronto1x) != "1" {
		t.Skipf("%s non impostata: confronto con la 1.x saltato", EnvConfronto1x)
	}
	env := newWriteEnv(t, seedScritture) // salta se manca il Postgres dei test
	node := startNode1xPG(t)

	tokens := map[string]string{}
	signer, err := auth.NewTokens([]byte(jwtSecret1x), time.Hour, nil)
	if err != nil {
		t.Fatal(err)
	}
	for id, role := range map[int64]string{1: auth.RoleAdmin, 2: auth.RoleStudente, 3: auth.RoleDocente} {
		if tokens[role], err = signer.Sign(auth.User{ID: id, Email: role + "@test.local", Role: role}); err != nil {
			t.Fatal(err)
		}
	}

	A, S := auth.RoleAdmin, auth.RoleStudente
	png := multipartFile("file", "Logo Nuovo.PNG", "image/png", []byte("\x89PNG\r\n\x1a\nfinto"))
	type caso struct {
		name, method, path, who string
		body                    any
	}
	// eccezione è un caso in cui la 2.0 differisce di proposito.
	type eccezione struct {
		// voluta: differenza voluta della 2.0 (vedi write.go); si controlla
		// che la 2.0 risponda goStatus, oltre a database e file.
		voluta   string
		goStatus int
		// orfano: la 1.x lascia un file orfano nei caricamenti (difetto):
		// la cartella non si confronta.
		orfano bool
	}
	eccezioni := map[string]eccezione{
		"edificio: modifica id non numerico":  {voluta: "id non intero: 404 come un id inesistente (la 1.x 500 dal cast di PostgreSQL)", goStatus: 404},
		"JSON malformato":                     {voluta: "messaggio italiano fisso invece di quello del parser di body-parser", goStatus: 400},
		"istituto: testo da numero":           {voluta: "la 1.x risponde col valore del corpo (numero, booleano), la 2.0 col testo salvato", goStatus: 200},
		"logo: formato non ammesso":           {voluta: "400 invece del 500 della 1.x (errore di multer senza stato)", goStatus: 400},
		"logo: istituto inesistente con file": {orfano: true},
	}
	casi := []caso{
		// Permessi.
		{"anonimo", "POST", "/api/structure/buildings", "", map[string]any{"instituteId": 1, "name": "X"}},
		{"studente", "POST", "/api/structure/buildings", S, map[string]any{"instituteId": 1, "name": "X"}},
		{"studente su un corso", "DELETE", "/api/courses/1", S, nil},
		{"studente sulle impostazioni", "PUT", "/api/structure/module-settings", S, map[string]any{"moduleMonteOreEnabled": false}},

		// Edifici.
		{"edificio: validazione", "POST", "/api/structure/buildings", A, map[string]any{"instituteId": "uno", "name": "  ", "floors": "Terra"}},
		{"edificio: campi mancanti", "POST", "/api/structure/buildings", A, map[string]any{}},
		{"edificio: name non stringa", "POST", "/api/structure/buildings", A, map[string]any{"instituteId": 1, "name": []any{}}},
		{"edificio: istituto inesistente", "POST", "/api/structure/buildings", A, map[string]any{"instituteId": 99, "name": "X"}},
		{"edificio: fuori intervallo", "POST", "/api/structure/buildings", A, map[string]any{"instituteId": 1, "name": "X", "displayIntervalSec": 2}},
		{"edificio: enum", "POST", "/api/structure/buildings", A, map[string]any{"instituteId": 1, "name": "X", "displayViewMode": "mensile"}},
		{"edificio: crea minimo", "POST", "/api/structure/buildings", A, map[string]any{"instituteId": "1", "name": "  Edificio C  "}}, // id 5
		{"edificio: crea completo", "POST", "/api/structure/buildings", A, map[string]any{
			"instituteId": 1, "name": strings.Repeat("N", 120), "code": "D", "address": "Via Roma 1",
			"floors": []any{"Terra", map[string]any{"b": 1, "a": 2.50, "b ": "x"}}, "description": "desc",
			"displayEnabled": "false", "displayIntervalSec": "60", "displayConcertsDays": 0, "displayConcertsEnabled": false,
			"displayConcertsCount": 3, "displayConcertsIntervalSec": 20, "displayBookingsEnabled": false,
			"displayAnnouncementsEnabled": false, "displayAnnouncementsCount": 0, "displayAnnouncementsIntervalSec": 30,
			"displayAnnouncementsPinnedOnly": true, "displayViewMode": "daily", "checkInDefault": true,
			"id": 77, "createdAt": "2020-01-01T00:00:00Z", "ignoto": 1,
		}}, // id 6
		{"edificio: modifica", "PUT", "/api/structure/buildings/1", A, map[string]any{"name": "Edificio A1", "code": nil, "floors": []any{"Terra"}, "instituteId": nil}},
		{"edificio: modifica senza cambi", "PUT", "/api/structure/buildings/2", A, map[string]any{"name": "Edificio B", "floors": []any{"Terra"}}},
		{"edificio: modifica tipo errato", "PUT", "/api/structure/buildings/2", A, map[string]any{"checkInDefault": "si"}},
		{"edificio: modifica inesistente", "PUT", "/api/structure/buildings/999", A, map[string]any{"name": "X"}},
		{"edificio: modifica cancellato", "PUT", "/api/structure/buildings/4", A, map[string]any{"name": "X"}},
		{"edificio: modifica id non numerico", "PUT", "/api/structure/buildings/abc", A, map[string]any{"name": "X"}},
		{"JSON malformato", "PUT", "/api/structure/buildings/1", A, rawBody{"application/json", []byte(`{"name":`)}},
		{"check-in edificio: non booleano", "PATCH", "/api/structure/buildings/2/checkin-default", A, map[string]any{"enabled": "true"}},
		{"check-in edificio", "PATCH", "/api/structure/buildings/2/checkin-default", A, map[string]any{"enabled": false}},
		{"check-in edificio: inesistente", "PATCH", "/api/structure/buildings/999/checkin-default", A, map[string]any{"enabled": true}},

		// Aule.
		{"aula: validazione", "POST", "/api/structure/rooms", A, map[string]any{"buildingId": 1.5, "name": "", "floor": nil}},
		{"aula: tipo non ammesso", "POST", "/api/structure/rooms", A, map[string]any{"buildingId": 1, "name": "X", "floor": "T", "type": "concerto"}},
		{"aula: capacity non intera", "POST", "/api/structure/rooms", A, map[string]any{"buildingId": 1, "name": "X", "floor": "T", "capacity": "tanti"}},
		{"aula: edificio inesistente", "POST", "/api/structure/rooms", A, map[string]any{"buildingId": 999, "name": "X", "floor": "T"}},
		{"aula: crea", "POST", "/api/structure/rooms", A, map[string]any{
			"buildingId": "1", "name": " Aula 102 ", "floor": " Primo piano ", "code": "102", "capacity": "",
			"type": "classe", "allowedRoles": []any{"docente"}, "allowedCourseIds": []any{1, 2},
			"isBookable": "false", "requireCheckIn": nil, "requiresApproval": true, "notes": "note",
			"photoUrl": "/storage/x.webp", "qrToken": "segreto",
		}}, // id 8
		{"aula: crea minima", "POST", "/api/structure/rooms", A, map[string]any{"buildingId": 2, "name": "Aula B3", "floor": "Terra"}}, // id 9
		{"aula: modifica", "PUT", "/api/structure/rooms/1", A, map[string]any{"name": "Aula 101 bis", "requireCheckIn": nil, "capacity": 7, "qrToken": "x", "photoUrl": "y"}},
		{"aula: modifica floor null", "PUT", "/api/structure/rooms/1", A, map[string]any{"floor": nil}},
		{"aula: modifica senza cambi", "PUT", "/api/structure/rooms/3", A, map[string]any{"name": "Aula B1", "allowedRoles": []any{"admin", "docente", "studente"}}},
		{"aula: modifica inesistente", "PUT", "/api/structure/rooms/5", A, map[string]any{"name": "X"}},
		{"aula: rigenera QR", "POST", "/api/structure/rooms/1/qr/regenerate", A, nil},
		{"aula: rigenera QR inesistente", "POST", "/api/structure/rooms/999/qr/regenerate", A, nil},
		{"aula: rigenera tutti i QR", "POST", "/api/structure/rooms/qr/bulk-regenerate", A, nil},
		{"aula: rimuovi foto", "DELETE", "/api/structure/rooms/2/photo", A, nil},
		{"aula: rimuovi foto assente", "DELETE", "/api/structure/rooms/2/photo", A, nil},
		{"aula: rimuovi foto inesistente", "DELETE", "/api/structure/rooms/999/photo", A, nil},
		{"aula: elimina", "DELETE", "/api/structure/rooms/3", A, nil},
		{"aula: elimina di nuovo", "DELETE", "/api/structure/rooms/3", A, nil},
		{"aule: bulk senza id", "POST", "/api/structure/rooms/bulk-delete", A, map[string]any{"ids": []any{0, "x", nil}}},
		{"aule: bulk non array", "POST", "/api/structure/rooms/bulk-delete", A, map[string]any{"ids": "1,2"}},
		{"aule: bulk con id non interi", "POST", "/api/structure/rooms/bulk-delete", A, map[string]any{"ids": []any{1.5}}},
		{"aule: bulk", "POST", "/api/structure/rooms/bulk-delete", A, map[string]any{"ids": []any{"4", 5, 999, 9}}},

		// Attrezzature.
		{"attrezzatura: validazione", "POST", "/api/structure/equipment", A, map[string]any{"name": "X"}},
		{"attrezzatura: crea", "POST", "/api/structure/equipment", A, map[string]any{"roomId": 2, "name": " Mixer ", "type": "mixer", "quantity": "3", "isWorking": "true"}}, // id 3
		{"attrezzatura: crea minima", "POST", "/api/structure/equipment", A, map[string]any{"roomId": 2, "name": "Sedia"}},                                                   // id 4
		{"attrezzatura: aula inesistente", "POST", "/api/structure/equipment", A, map[string]any{"roomId": 999, "name": "X"}},
		{"attrezzatura: modifica", "PUT", "/api/structure/equipment/1", A, map[string]any{"brand": nil, "quantity": 2, "notes": "accordato"}},
		{"attrezzatura: modifica roomId null", "PUT", "/api/structure/equipment/1", A, map[string]any{"roomId": nil}},
		{"attrezzatura: modifica quantità fuori intervallo", "PUT", "/api/structure/equipment/1", A, map[string]any{"quantity": -1}},
		{"attrezzatura: tipo fuori ENUM", "PUT", "/api/structure/equipment/1", A, map[string]any{"type": "violino"}},
		{"attrezzatura: elimina", "DELETE", "/api/structure/equipment/2", A, nil},
		{"attrezzatura: elimina di nuovo", "DELETE", "/api/structure/equipment/2", A, nil},

		// Dotazioni.
		{"dotazione: validazione", "POST", "/api/structure/equipment-templates", A, map[string]any{"name": " "}},
		{"dotazione: crea", "POST", "/api/structure/equipment-templates", A, map[string]any{"name": " Organo ", "type": "organo"}},   // id 4
		{"dotazione: crea senza tipo", "POST", "/api/structure/equipment-templates", A, map[string]any{"name": "Varie", "type": ""}}, // id 5
		{"dotazione: duplicata", "POST", "/api/structure/equipment-templates", A, map[string]any{"name": "Mixer"}},
		{"dotazione: tipo fuori ENUM", "POST", "/api/structure/equipment-templates", A, map[string]any{"name": "Arpa", "type": "arpa"}},
		{"dotazione: nome array", "POST", "/api/structure/equipment-templates", A, map[string]any{"name": []any{"a"}}},
		{"dotazione: nome numerico", "POST", "/api/structure/equipment-templates", A, map[string]any{"name": 42}},
		{"dotazione: modifica", "PUT", "/api/structure/equipment-templates/1", A, map[string]any{"name": " Pianoforte verticale ", "type": ""}},
		{"dotazione: modifica duplicata", "PUT", "/api/structure/equipment-templates/1", A, map[string]any{"name": "Leggio"}},
		{"dotazione: elimina", "DELETE", "/api/structure/equipment-templates/2", A, nil},
		{"dotazione: elimina inesistente", "DELETE", "/api/structure/equipment-templates/2", A, nil},
		{"dotazioni: bulk", "POST", "/api/structure/equipment-templates/bulk-delete", A, map[string]any{"ids": []any{3, 4, 99}}},

		// Corsi.
		{"corso: validazione", "POST", "/api/courses", A, map[string]any{"code": "", "levels": "triennio"}},
		{"corso: crea", "POST", "/api/courses", A, map[string]any{"code": " VIO ", "name": " Violino ", "department": "Archi", "levels": []any{" biennio ", "", 3, "master"}, "isActive": "false"}}, // id 5
		{"corso: crea senza livelli", "POST", "/api/courses", A, map[string]any{"code": "FLA", "name": "Flauto"}},                                                                                   // id 6
		{"corso: codice duplicato", "POST", "/api/courses", A, map[string]any{"code": "PIA", "name": "Doppione"}},
		{"corso: codice di un cancellato", "POST", "/api/courses", A, map[string]any{"code": "ZZZ", "name": "Doppione"}},
		{"corso: modifica", "PUT", "/api/courses/1", A, map[string]any{"name": "Pianoforte principale", "levels": `["master"," triennio "]`, "isActive": nil, "id": 50}},
		{"corso: modifica name null", "PUT", "/api/courses/1", A, map[string]any{"name": nil, "department": []any{}}},
		{"corso: modifica livelli non validi", "PUT", "/api/courses/2", A, map[string]any{"levels": "non json"}},
		{"corso: modifica livelli non array", "PUT", "/api/courses/2", A, map[string]any{"levels": `"triennio"`}},
		{"corso: modifica booleano non valido", "PUT", "/api/courses/2", A, map[string]any{"isActive": "forse"}},
		{"corso: crea nome troppo lungo", "POST", "/api/courses", A, map[string]any{"code": "LUN", "name": strings.Repeat("x", 251)}},
		{"corso: crea codice array", "POST", "/api/courses", A, map[string]any{"code": []any{"A"}, "name": "X"}},
		{"corso: modifica codice duplicato", "PUT", "/api/courses/2", A, map[string]any{"code": "PIA"}},
		{"corso: modifica senza cambi", "PUT", "/api/courses/3", A, map[string]any{"code": "CHI"}},
		{"corso: elimina", "DELETE", "/api/courses/1", A, nil},
		{"corso: elimina cancellato", "DELETE", "/api/courses/4", A, nil},
		{"corsi: bulk", "POST", "/api/courses/bulk-delete", A, map[string]any{"ids": []any{2, 3, 4}}},

		// Livelli.
		{"livello: validazione", "POST", "/api/course-levels", A, map[string]any{"name": "Senza codice"}},
		{"livello: crea", "POST", "/api/course-levels", A, map[string]any{"code": " PROPedeutico ", "name": " Propedeutico ", "sortOrder": "5"}}, // id 4
		{"livello: duplicato", "POST", "/api/course-levels", A, map[string]any{"code": "MASTER", "name": "Master"}},
		{"livello: sortOrder non intero", "POST", "/api/course-levels", A, map[string]any{"code": "x", "name": "X", "sortOrder": 1.5}},
		{"livello: codice numerico", "POST", "/api/course-levels", A, map[string]any{"code": 7, "name": []any{"a", "b"}}},
		{"livello: modifica", "PUT", "/api/course-levels/1", A, map[string]any{"code": "", "name": " Triennio I ", "sortOrder": 9}},
		{"livello: modifica senza cambi", "PUT", "/api/course-levels/2", A, map[string]any{"sortOrder": "3"}},
		{"livello: elimina", "DELETE", "/api/course-levels/3", A, nil},
		{"livello: elimina inesistente", "DELETE", "/api/course-levels/3", A, nil},
		{"livelli: bulk", "POST", "/api/course-levels/bulk-delete", A, map[string]any{"ids": []any{1, 2, 3}}},

		// Impostazioni.
		{"moduli: nessun flag", "PUT", "/api/structure/module-settings", A, map[string]any{"moduleMonteOreEnabled": "false", "altro": true}},
		{"moduli", "PUT", "/api/structure/module-settings", A, map[string]any{"moduleMonteOreEnabled": false}},
		{"moduli senza cambi", "PUT", "/api/structure/module-settings", A, map[string]any{"moduleInstrumentLoansEnabled": true}},
		{"check-in: toggle non booleano", "PUT", "/api/structure/checkin-settings", A, map[string]any{"checkInRequireInstituteNetwork": 1, "instituteNetworkCidrs": []any{}}},
		{"check-in: lista non array", "PUT", "/api/structure/checkin-settings", A, map[string]any{"checkInRequireInstituteNetwork": true}},
		{"check-in: CIDR non validi", "PUT", "/api/structure/checkin-settings", A, map[string]any{
			"checkInRequireInstituteNetwork": true,
			"instituteNetworkCidrs":          []any{"10.0.0.0/8", "192.168.1.300/24", 5, "10.0.0.0", "::1/129", nil},
		}},
		{"check-in: CIDR normalizzati", "PUT", "/api/structure/checkin-settings", A, map[string]any{
			"checkInRequireInstituteNetwork": true,
			"instituteNetworkCidrs": []any{
				" 192.168.001.0/24 ", "2001:DB8::/32", "::ffff:10.1.2.3/128", "0xC0A80001/32", "10.1/16",
				"fe80::1%eth0/64", "::/0", "1.2.3/24", "010.0.0.1/8",
			},
		}},
		{"check-in: lista vuota", "PUT", "/api/structure/checkin-settings", A, map[string]any{"checkInRequireInstituteNetwork": true, "instituteNetworkCidrs": []any{}}},
		{"check-in: disattiva", "PUT", "/api/structure/checkin-settings", A, map[string]any{"checkInRequireInstituteNetwork": false, "instituteNetworkCidrs": []any{"10.0.0.0/8"}}},

		// Istituti.
		{"istituto: validazione", "POST", "/api/structure/institutes", A, map[string]any{"name": ""}},
		{"istituto: crea", "POST", "/api/structure/institutes", A, map[string]any{
			"name": " Nuovo ", "code": "NEW", "city": "Bari", "subProcessors": []any{map[string]any{"name": "SMTP"}},
			"moduleMonteOreEnabled": "false", "checkInRequireInstituteNetwork": 1, "initialSetupLinkTtlDays": 3, "id": 50,
		}}, // id 3
		{"istituto: codice duplicato", "POST", "/api/structure/institutes", A, map[string]any{"name": "Doppio", "code": "CE2E"}},
		{"istituto: campi non stringa", "POST", "/api/structure/institutes", A, map[string]any{"name": "X", "city": []any{"a"}, "copyright": map[string]any{}}},
		{"istituto: modifica", "PUT", "/api/structure/institutes/1", A, map[string]any{
			"name": "Conservatorio", "timezone": "Europe/Rome", "dpoEmail": "dpo@test.local", "subProcessors": nil,
			"instituteNetworkCidrs": []any{"10.0.0.0/8"}, "moduleInstrumentLoansEnabled": false, "initialSetupLinkTtlDays": 99,
		}},
		{"istituto: modifica name null", "PUT", "/api/structure/institutes/1", A, map[string]any{"name": nil, "checkInRequireInstituteNetwork": nil}},
		{"istituto: modifica inesistente", "PUT", "/api/structure/institutes/999", A, map[string]any{"name": "X"}},
		{"istituto: modifica codice duplicato", "PUT", "/api/structure/institutes/2", A, map[string]any{"code": "NEW"}},
		{"istituto: booleano non valido", "PUT", "/api/structure/institutes/2", A, map[string]any{"moduleMonteOreEnabled": "boh"}},
		{"istituto: testo da numero", "PUT", "/api/structure/institutes/2", A, map[string]any{"vatNumber": 12345678901.0, "copyright": true}},
		{"logo: nessun file", "POST", "/api/structure/institutes/1/logo", A, map[string]any{}},
		{"logo: istituto inesistente", "DELETE", "/api/structure/institutes/999/logo", A, nil},
		{"logo: carica", "POST", "/api/structure/institutes/1/logo", A, png},
		{"logo: formato non ammesso", "POST", "/api/structure/institutes/1/logo", A, multipartFile("file", "logo.gif", "image/gif", []byte("GIF89a"))},
		{"logo: rimuovi", "DELETE", "/api/structure/institutes/1/logo", A, nil},
		{"logo: rimuovi assente", "DELETE", "/api/structure/institutes/1/logo", A, nil},

		// Cascate.
		{"edificio: elimina", "DELETE", "/api/structure/buildings/2", A, nil},
		{"edificio: elimina cancellato", "DELETE", "/api/structure/buildings/2", A, nil},
		{"edifici: bulk", "POST", "/api/structure/buildings/bulk-delete", A, map[string]any{"ids": []any{1, 4, "6"}}},
		{"istituto: elimina", "DELETE", "/api/structure/institutes/2", A, nil},
		{"istituto: elimina di nuovo", "DELETE", "/api/structure/institutes/2", A, nil},
		{"moduli dopo", "PUT", "/api/structure/module-settings", A, map[string]any{"moduleMonteOreEnabled": true}},
		{"logo: istituto inesistente con file", "POST", "/api/structure/institutes/999/logo", A, png},
	}
	// I casi sono in sequenza sugli stessi due database: alla prima
	// differenza di stato anche i successivi possono divergere, quindi va
	// guardata la prima.
	for _, c := range casi {
		t.Run(c.name, func(t *testing.T) {
			ecc := eccezioni[c.name]
			want := doRequest(t, node.client, node.base, c.method, c.path, tokens[c.who], c.body)
			got := env.do(t, c.method, c.path, c.who, c.body)
			if os.Getenv("CADENZA_CONFRONTO_DUMP") != "" {
				t.Logf("1.x %d %s\n2.0 %d %s", want.status, want.body, got.status, got.body)
			}
			if ecc.voluta != "" {
				t.Logf("differenza voluta: %s (1.x %d)", ecc.voluta, want.status)
				if got.status != ecc.goStatus {
					t.Errorf("stato 2.0 %d, atteso %d\n%s", got.status, ecc.goStatus, got.body)
				}
			} else if got.status != want.status {
				t.Fatalf("stato: 1.x %d, 2.0 %d\n1.x %s\n2.0 %s", want.status, got.status, want.body, got.body)
			}
			if a, b := mediaType(want.header), mediaType(got.header); a != b {
				t.Errorf("Content-Type: 1.x %q, 2.0 %q", a, b)
			}
			// I 500 della 1.x in NODE_ENV=test portano messaggio e stack:
			// basta lo stato.
			if ecc.voluta == "" && (want.status < 500 || isRouteError(want.body)) {
				wantJSON := adattaScrittura1x(normalizeBody(t, "1.x", want.body))
				gotJSON := normalizeBody(t, "2.0", got.body)
				if diffs := jsonDiff("", wantJSON, gotJSON); len(diffs) > 0 {
					t.Errorf("%d differenze nel corpo (1.x → 2.0):\n%s\n1.x %s\n2.0 %s", len(diffs), strings.Join(diffs, "\n"), want.body, got.body)
				}
			}
			wantDB, gotDB := snapshot(t, node.pool), snapshot(t, env.pool)
			if diffs := jsonDiff("db", wantDB, gotDB); len(diffs) > 0 {
				t.Errorf("%d differenze nel database (1.x → 2.0):\n%s", len(diffs), strings.Join(diffs, "\n"))
			}
			if a, b := uploadsListing(t, node.uploads), uploadsListing(t, env.uploads); !ecc.orfano && !reflect.DeepEqual(a, b) {
				t.Errorf("file caricati: 1.x %v, 2.0 %v", a, b)
			} else if ecc.orfano {
				// Difetto della 1.x: multer scrive il file prima del 404.
				t.Logf("file caricati dopo il 404: 1.x %v, 2.0 %v", a, b)
				if len(a) != len(b)+1 {
					t.Errorf("atteso un file orfano nella sola 1.x: 1.x %v, 2.0 %v", a, b)
				}
			}
		})
	}
}

// isRouteError dice se un 500 della 1.x è un errore della rotta (corpo
// {"error": …} senza stack) e non un errore inatteso.
func isRouteError(body []byte) bool {
	var m map[string]any
	if json.Unmarshal(body, &m) != nil {
		return false
	}
	_, hasStack := m["stack"]
	return !hasStack
}

// normalizeBody decodifica un corpo JSON e normalizza istanti, token e nomi
// di file (normalizeValues).
func normalizeBody(t *testing.T, who string, body []byte) any {
	t.Helper()
	var v any
	if err := json.Unmarshal(body, &v); err != nil {
		t.Fatalf("%s: corpo non JSON: %v\n%s", who, err, body)
	}
	return normalizeValues(v)
}

// adattaScrittura1x applica le differenze volute alla risposta della 1.x:
// qrToken non esce mai dalla 2.0 (la 1.x lo restituisce null alla creazione
// di un'aula).
func adattaScrittura1x(v any) any {
	return dropKey(v, "qrToken")
}

// ---------------------------------------------------------------------------
// 1.x su PostgreSQL
// ---------------------------------------------------------------------------

// node1xPG è la 1.x avviata sul suo database PostgreSQL.
type node1xPG struct {
	base    string
	client  *http.Client
	pool    *pgxpool.Pool
	uploads string
}

// startNode1xPG crea il database della 1.x (stesso schema e stesso seed della
// 2.0), la cartella dei caricamenti e avvia testdata/server1x.js su una
// porta libera; lo spegne a fine test.
func startNode1xPG(t *testing.T) *node1xPG {
	t.Helper()
	root := moduleRoot(t)
	nodeBin, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node non trovato: confronto con la 1.x saltato")
	}
	if _, err := os.Stat(filepath.Join(root, "backend", "node_modules")); err != nil {
		t.Skip("backend/node_modules assente (npm ci in backend/): confronto con la 1.x saltato")
	}
	db := newWriteEnv(t, seedScritture) // stesso schema, seed e file della 2.0
	db.srv.Close()
	cc := db.pool.Config().ConnConfig
	port := freePort(t)

	ctx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(ctx, nodeBin, filepath.Join(root, "internal", "api", "structureapi", "testdata", "server1x.js"), root)
	cmd.Dir = root
	cmd.Env = append(os.Environ(),
		"NODE_ENV=test", "PORT="+strconv.Itoa(port), "UPLOADS_DIR="+db.uploads,
		"DB_DIALECT=postgres", "DB_LOGGING=false", "DB_SYNC_MODE=none",
		"DB_HOST="+cc.Host, "DB_PORT="+strconv.Itoa(int(cc.Port)),
		"DB_NAME="+cc.Database, "DB_USER="+cc.User, "DB_PASSWORD="+cc.Password,
		"JWT_SECRET="+jwtSecret1x, "SESSION_SECRET=confronto", "BCRYPT_COST=4",
		"DISABLE_RATE_LIMIT=true", "TZ=UTC",
	)
	logFile, err := os.Create(filepath.Join(t.TempDir(), "node1x.log"))
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stdout, cmd.Stderr = logFile, logFile
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = 5 * time.Second
	if err := cmd.Start(); err != nil {
		cancel()
		t.Fatalf("avvio node: %v", err)
	}
	t.Cleanup(func() {
		cancel()
		_ = cmd.Wait()
		_ = logFile.Close()
		if t.Failed() {
			if out, err := os.ReadFile(logFile.Name()); err == nil {
				t.Logf("log della 1.x:\n%s", tail(string(out), 4000))
			}
		}
	})

	n := &node1xPG{
		base:    fmt.Sprintf("http://127.0.0.1:%d", port),
		client:  &http.Client{Timeout: 30 * time.Second},
		pool:    db.pool,
		uploads: db.uploads,
	}
	deadline := time.Now().Add(90 * time.Second)
	for {
		res, err := n.client.Get(n.base + "/api/health")
		if err == nil {
			_ = res.Body.Close()
			if res.StatusCode == http.StatusOK {
				return n
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("la 1.x non risponde su %s: %v", n.base, err)
		}
		time.Sleep(300 * time.Millisecond)
	}
}
