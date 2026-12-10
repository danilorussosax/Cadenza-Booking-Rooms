package authapi_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/authapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/authstore"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/reqctx"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/testpg"
)

// EnvConfronto1x attiva il confronto con la 1.x: due database con lo stesso
// schema e gli stessi dati (seedSQL), l'app Express della 1.x sul primo
// (testdata/server1x.js) e le rotte Go sul secondo; la stessa sequenza di
// richieste sulle due versioni, con lo stesso orologio (scostamento
// comune) e gli stessi codici e byte casuali, e il confronto caso per caso
// di stato, corpo JSON (ordine delle chiavi compreso) e tabelle toccate
// (users, password_reset_tokens, mail_outbox). Richiede node e
// backend/node_modules.
//
//	CADENZA_CONFRONTO_1X=1 CADENZA_TEST_DATABASE_URL=… go test ./internal/api/authapi -run Confronto1x
const EnvConfronto1x = "CADENZA_CONFRONTO_1X"

const (
	jwtSecret   = "confronto-authapi-segreto-lungo-almeno-32-caratteri"
	frontendURL = "https://aule.example.it"
	userAgent   = "confronto-authapi/1"
	password    = "Password1!"
	// recoveryPlain è il codice di recupero del seed dell'utente 2FA.
	recoveryPlain = "AAAA-BBBB-CCCC-DDDD-EEEE"
)

// seedSQL: {{PW}} è l'hash bcrypt di password, {{REC}} l'array con quello di recoveryPlain.
//
//	1 admin (2FA)          5 solo OAuth (senza password)
//	2 studente             6 disattivato
//	3 docente              7 cancellato (DEL001)
//	4 docente con 2FA      8 studente in attesa
const seedSQL = `
INSERT INTO institutes (id, name, city, timezone, "createdAt", "updatedAt")
VALUES (1, 'Conservatorio "Rossi" & C.', 'Roma', 'Europe/Rome', '2026-01-15 10:00:00+00', '2026-01-15 10:00:00+00');

INSERT INTO courses (id, code, name, "isActive", "createdAt", "updatedAt", "deletedAt")
VALUES (1, 'PIA', 'Pianoforte', true, '2026-01-15 10:00:00+00', '2026-01-15 10:00:00+00', NULL),
       (2, 'OLD', 'Spento', false, '2026-01-15 10:00:00+00', '2026-01-15 10:00:00+00', NULL),
       (3, 'DEL', 'Cancellato', true, '2026-01-15 10:00:00+00', '2026-01-15 10:00:00+00', '2026-01-15 10:00:00+00');
SELECT setval('courses_id_seq', 10);

INSERT INTO mail_settings (id, "isEnabled", host, port, "replyTo", "createdAt", "updatedAt")
VALUES (1, true, '127.0.0.1', 1, 'segreteria@example.it', '2026-01-15 10:00:00+00', '2026-01-15 10:00:00+00');

INSERT INTO users (id, email, "passwordHash", "firstName", "lastName", role, status, "isActive", "courseId",
                   matricola, "twoFaEnabled", "twoFaRecoveryCodes", "twoFaActivatedAt", "googleId",
                   "createdAt", "updatedAt", "deletedAt")
VALUES
 (1, 'admin@test.local', {{PW}}, 'Admin', 'E2E', 'admin', 'approved', true, NULL, NULL, true, NULL, '2026-01-15 10:00:00+00', NULL, '2026-01-15 10:00:00+00', '2026-01-15 10:00:00+00', NULL),
 (2, 'studente@test.local', {{PW}}, 'Stud', 'Ente', 'studente', 'approved', true, 1, 'STU001', false, NULL, NULL, NULL, '2026-01-15 10:00:00+00', '2026-01-15 10:00:00+00', NULL),
 (3, 'docente@test.local', {{PW}}, 'Doc', 'Ente', 'docente', 'approved', true, 1, NULL, false, NULL, NULL, NULL, '2026-01-15 10:00:00+00', '2026-01-15 10:00:00+00', NULL),
 (4, 'mario.rossi@test.local', {{PW}}, 'Mario <b>', 'Rossi', 'docente', 'approved', true, 1, NULL, true, {{REC}}, '2026-01-15 10:00:00+00', NULL, '2026-01-15 10:00:00+00', '2026-01-15 10:00:00+00', NULL),
 (5, 'oauth@test.local', NULL, 'Olga', 'Auth', 'studente', 'approved', true, 1, 'OA005', false, NULL, NULL, 'g-5', '2026-01-15 10:00:00+00', '2026-01-15 10:00:00+00', NULL),
 (6, 'disattivato@test.local', {{PW}}, 'Dino', 'Disattivo', 'studente', 'approved', false, 1, 'DIS006', false, NULL, NULL, NULL, '2026-01-15 10:00:00+00', '2026-01-15 10:00:00+00', NULL),
 (7, 'cancellato@test.local', {{PW}}, 'Carlo', 'Cancellato', 'studente', 'approved', true, 1, 'DEL001', false, NULL, NULL, NULL, '2026-01-15 10:00:00+00', '2026-01-15 10:00:00+00', '2026-01-15 10:00:00+00'),
 (8, 'attesa@test.local', {{PW}}, 'Ada', 'Attesa', 'studente', 'pending', true, NULL, NULL, false, NULL, NULL, NULL, '2026-01-15 10:00:00+00', '2026-01-15 10:00:00+00', NULL);
SELECT setval('users_id_seq', 20);
`

// seedUsers sono gli utenti con cui il test firma i token.
var seedUsers = map[string]auth.User{
	"studente": {ID: 2, Email: "studente@test.local", Role: auth.RoleStudente},
	"docente":  {ID: 3, Email: "docente@test.local", Role: auth.RoleDocente},
	"twofa":    {ID: 4, Email: "mario.rossi@test.local", Role: auth.RoleDocente},
	"oauth":    {ID: 5, Email: "oauth@test.local", Role: auth.RoleStudente},
	"attesa":   {ID: 8, Email: "attesa@test.local", Role: auth.RoleStudente},
}

// caso è una richiesta da fare alle due versioni.
type caso struct {
	name, method, path, who string
	body                    any
	// temp, se c'è, mette nel corpo un tempToken pre-2FA dell'utente.
	temp string
	// codes e bytes (esadecimale) vanno in coda alla casualità delle due versioni.
	codes []string
	bytes []string
	// advance sposta in avanti l'orologio comune prima della richiesta.
	advance time.Duration
	// sql gira sui due database prima della richiesta.
	sql string
}

// hexBytes è un valore esadecimale di n byte uguali a b.
func hexBytes(b byte, n int) string { return hex.EncodeToString(bytes.Repeat([]byte{b}, n)) }

// recovery10 sono i 10 blocchi da 10 byte dei codici di recupero.
func recovery10(start byte) []string {
	out := make([]string, 10)
	for i := range out {
		out[i] = hexBytes(start+byte(i), 10)
	}
	return out
}

// recoveryCode è il codice di recupero generato da hexBytes(b, 10).
func recoveryCode(b byte) string {
	h := strings.ToUpper(hexBytes(b, 10))
	return h[0:4] + "-" + h[4:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20]
}

func casiConfronto() []caso {
	var casi []caso
	add := func(c caso) { casi = append(casi, c) }
	reg := func(name string, kv ...any) {
		m := map[string]any{"email": "nuovo@test.local", "password": "Password123", "firstName": "Nina", "lastName": "Nuova"}
		for i := 0; i+1 < len(kv); i += 2 {
			if kv[i+1] == "<assente>" {
				delete(m, kv[i].(string))
				continue
			}
			m[kv[i].(string)] = kv[i+1]
		}
		add(caso{name: "registrazione: " + name, method: "POST", path: "/api/auth/register", body: m})
	}

	// --- registrazione -------------------------------------------------------
	add(caso{name: "registrazione: vuota", method: "POST", path: "/api/auth/register", body: map[string]any{}})
	reg("password corta", "password", "Ab1")
	reg("password senza maiuscole", "password", "password123")
	reg("password numerica", "password", 12345678901)
	reg("ruolo admin", "role", "admin")
	reg("ruolo null", "role", nil)
	reg("nome vuoto", "firstName", "   ")
	reg("nome troppo lungo", "firstName", " "+strings.Repeat("é", 101)+" ")
	reg("cognome assente", "lastName", "<assente>")
	reg("matricola lunga", "matricola", strings.Repeat("9", 51))
	reg("corso non intero", "courseId", "1.5")
	reg("corso inesistente", "courseId", 99)
	reg("corso spento", "courseId", "2")
	reg("corso cancellato", "courseId", 3)
	reg("corso zero stringa", "courseId", "0")
	reg("email con spazi", "email", " a@test.local")
	reg("email non valida", "email", "non-una-email")
	reg("email già usata", "email", "STUDENTE@Test.Local")
	reg("email di un cancellato", "email", "cancellato@test.local")
	reg("matricola già usata", "email", "m1@test.local", "matricola", " STU001 ")
	reg("matricola di un cancellato", "email", "m2@test.local", "matricola", "DEL001")
	reg("email normalizzata a false", "email", "+solo@gmail.com")
	reg("studente completo", "email", "Nina.Nuova+x@GoogleMail.com", "firstName", " Nina ", "lastName", 7,
		"matricola", " NN001 ", "courseId", "1", "role", "studente")
	reg("docente", "email", "dario@test.local", "role", "docente", "courseId", 1, "matricola", nil)
	reg("studente senza corso", "email", "s0@test.local", "courseId", 0, "matricola", "S0")
	reg("studente con corso 007", "email", "s7@test.local", "courseId", "007", "matricola", "S7")

	// --- 2FA: attivazione -----------------------------------------------------
	add(caso{name: "2fa: verify senza sfida", method: "POST", path: "/api/auth/2fa/verify", who: "studente", body: map[string]any{"code": "123456"}})
	add(caso{name: "2fa: disable non attiva", method: "POST", path: "/api/auth/2fa/disable", who: "studente", body: map[string]any{"code": "123456"}})
	add(caso{name: "2fa: stato iniziale", method: "GET", path: "/api/auth/2fa/status", who: "studente"})
	add(caso{name: "2fa: setup", method: "POST", path: "/api/auth/2fa/setup", who: "studente", codes: []string{"012345"}})
	add(caso{name: "2fa: stato in attesa", method: "GET", path: "/api/auth/2fa/status", who: "studente"})
	add(caso{name: "2fa: resend con Bearer", method: "POST", path: "/api/auth/2fa/resend", who: "studente", body: map[string]any{"tempToken": ""}, codes: []string{"123123"}})
	add(caso{name: "2fa: conferma con il vecchio codice", method: "POST", path: "/api/auth/2fa/verify", who: "studente", body: map[string]any{"code": "012345"}})
	add(caso{name: "2fa: conferma formato errato", method: "POST", path: "/api/auth/2fa/verify", who: "studente", body: map[string]any{"code": "12a456"}})
	add(caso{name: "2fa: conferma con codice di recupero (ignorato)", method: "POST", path: "/api/auth/2fa/verify", who: "studente", body: map[string]any{"recoveryCode": recoveryPlain}})
	add(caso{name: "2fa: conferma", method: "POST", path: "/api/auth/2fa/verify", who: "studente", body: map[string]any{"code": " 123 123 "}, bytes: recovery10(0x10)})
	add(caso{name: "2fa: conferma ripetuta", method: "POST", path: "/api/auth/2fa/verify", who: "studente", body: map[string]any{"code": "123123"}})
	add(caso{name: "2fa: stato attiva", method: "GET", path: "/api/auth/2fa/status", who: "studente"})
	add(caso{name: "2fa: recovery senza codice", method: "POST", path: "/api/auth/2fa/recovery", who: "studente", body: map[string]any{"recoveryCode": recoveryCode(0x11)}})
	add(caso{name: "2fa: nuovo codice", method: "POST", path: "/api/auth/2fa/setup", who: "studente", codes: []string{"654321"}})
	add(caso{name: "2fa: recovery", method: "POST", path: "/api/auth/2fa/recovery", who: "studente", body: map[string]any{"code": 654321}, bytes: recovery10(0x40)})
	add(caso{name: "2fa: disable con codice vecchio", method: "POST", path: "/api/auth/2fa/disable", who: "studente", body: map[string]any{"recoveryCode": recoveryCode(0x12)}})
	add(caso{name: "2fa: disable", method: "POST", path: "/api/auth/2fa/disable", who: "studente", body: map[string]any{"code": "000000", "recoveryCode": " " + strings.ToLower(recoveryCode(0x43))}})
	add(caso{name: "2fa: stato disattivata", method: "GET", path: "/api/auth/2fa/status", who: "studente"})
	add(caso{name: "2fa: setup senza login", method: "POST", path: "/api/auth/2fa/setup"})
	add(caso{name: "2fa: verify senza login", method: "POST", path: "/api/auth/2fa/verify", body: map[string]any{"code": "1"}})

	// --- 2FA: login --------------------------------------------------------------
	add(caso{name: "login 2fa", method: "POST", path: "/api/auth/login", body: map[string]any{"email": "mario.rossi@test.local", "password": password}, codes: []string{"222222"}})
	add(caso{name: "2fa login: resend", method: "POST", path: "/api/auth/2fa/resend", temp: "twofa", codes: []string{"333333"}})
	add(caso{name: "2fa login: codice sostituito", method: "POST", path: "/api/auth/2fa/verify", temp: "twofa", body: map[string]any{"code": "222222"}})
	add(caso{name: "2fa login: verify", method: "POST", path: "/api/auth/2fa/verify", temp: "twofa", body: map[string]any{"code": "333333"}})
	add(caso{name: "2fa login: codice monouso", method: "POST", path: "/api/auth/2fa/verify", temp: "twofa", body: map[string]any{"code": "333333"}})
	add(caso{name: "2fa login: codice di recupero", method: "POST", path: "/api/auth/2fa/verify", temp: "twofa", body: map[string]any{"code": "", "recoveryCode": strings.ToLower(recoveryPlain)}})
	add(caso{name: "2fa login: recupero già usato", method: "POST", path: "/api/auth/2fa/verify", temp: "twofa", body: map[string]any{"recoveryCode": recoveryPlain}})
	add(caso{name: "2fa login: nuovo codice", method: "POST", path: "/api/auth/2fa/resend", temp: "twofa", codes: []string{"444444"}})
	for i := 1; i <= 5; i++ {
		add(caso{name: fmt.Sprintf("2fa login: errore %d", i), method: "POST", path: "/api/auth/2fa/verify", temp: "twofa", body: map[string]any{"code": "000000"}})
	}
	add(caso{name: "2fa login: dopo i tentativi", method: "POST", path: "/api/auth/2fa/verify", temp: "twofa", body: map[string]any{"code": "444444"}})
	add(caso{name: "2fa login: sfida per la scadenza", method: "POST", path: "/api/auth/2fa/resend", temp: "twofa", codes: []string{"555555"}})
	add(caso{name: "2fa login: codice scaduto", method: "POST", path: "/api/auth/2fa/verify", temp: "twofa", body: map[string]any{"code": "555555"},
		sql: `UPDATE users SET "twoFaChallenge" = json_build_object('hash', "twoFaChallenge"->>'hash', 'expiresAt', '2026-01-01T00:00:00.000Z', 'attempts', 0, 'purpose', 'login') WHERE id = 4`})
	add(caso{name: "2fa login: tempToken non valido", method: "POST", path: "/api/auth/2fa/verify", body: map[string]any{"tempToken": "abc", "code": "1"}})
	add(caso{name: "2fa login: tempToken numerico", method: "POST", path: "/api/auth/2fa/resend", body: map[string]any{"tempToken": 42}})
	add(caso{name: "2fa login: utente senza 2fa", method: "POST", path: "/api/auth/2fa/verify", temp: "docente", body: map[string]any{"code": "1"}})
	add(caso{name: "2fa login: resend senza 2fa", method: "POST", path: "/api/auth/2fa/resend", temp: "docente"})
	add(caso{name: "2fa login: sessione revocata", method: "POST", path: "/api/auth/2fa/verify", temp: "twofa", body: map[string]any{"code": "1"},
		sql: `UPDATE users SET "tokenVersion" = "tokenVersion" + 1 WHERE id = 4`})
	add(caso{name: "2fa login: stato dopo", method: "GET", path: "/api/auth/2fa/status", who: "twofa", advance: time.Minute})

	// --- cambio password ------------------------------------------------------------
	add(caso{name: "cambio: politica", method: "POST", path: "/api/auth/change-password", who: "docente", body: map[string]any{"newPassword": "corta"}})
	add(caso{name: "cambio: attuale errata", method: "POST", path: "/api/auth/change-password", who: "docente", body: map[string]any{"currentPassword": "Sbagliata1", "newPassword": "NuovaPassword1"}})
	add(caso{name: "cambio: attuale mancante", method: "POST", path: "/api/auth/change-password", who: "docente", body: map[string]any{"newPassword": "NuovaPassword1"}})
	add(caso{name: "cambio", method: "POST", path: "/api/auth/change-password", who: "docente", body: map[string]any{"currentPassword": password, "newPassword": "NuovaPassword1"}})
	add(caso{name: "cambio: utente solo OAuth", method: "POST", path: "/api/auth/change-password", who: "oauth", body: map[string]any{"newPassword": "PrimaPassword1"}})
	add(caso{name: "cambio: senza login", method: "POST", path: "/api/auth/change-password", body: map[string]any{"newPassword": "PrimaPassword1"}})

	// --- password dimenticata e reset -------------------------------------------------
	tok1, tok2, tok3 := hexBytes(0x5a, 32), hexBytes(0x6b, 32), hexBytes(0x7c, 32)
	add(caso{name: "forgot: email non valida", method: "POST", path: "/api/auth/forgot-password", body: map[string]any{"email": "non-valida"}})
	add(caso{name: "forgot: sconosciuta", method: "POST", path: "/api/auth/forgot-password", body: map[string]any{"email": "nessuno@test.local"}})
	add(caso{name: "forgot: cancellato", method: "POST", path: "/api/auth/forgot-password", body: map[string]any{"email": "cancellato@test.local"}})
	add(caso{name: "forgot", method: "POST", path: "/api/auth/forgot-password", body: map[string]any{"email": "Studente@Test.local"}, bytes: []string{tok1},
		sql: `UPDATE users SET "failedLoginAttempts" = 7, "lockedUntil" = '2030-01-01 00:00:00+00' WHERE id = 2`})
	add(caso{name: "forgot: disattivato", method: "POST", path: "/api/auth/forgot-password", body: map[string]any{"email": "disattivato@test.local"}, bytes: []string{tok2}})
	add(caso{name: "forgot: modello personalizzato", method: "POST", path: "/api/auth/forgot-password", body: map[string]any{"email": "attesa@test.local"}, bytes: []string{tok3},
		sql: `INSERT INTO mail_templates (kind, subject, "bodyHtml", "isEnabled", "createdAt", "updatedAt")
		      VALUES ('password_reset', 'Reset {{user.firstName}} <{{institute.name}}>', '<p>{{reset.url}} {{reset.expiresAtLong}} {{baseUrl}} {{institute.copyright}} {{now.date}} {{user.email}} {{manca}}</p>', true, now(), now())`})
	add(caso{name: "validate: formato", method: "GET", path: "/api/auth/reset-password/XYZ/validate"})
	add(caso{name: "validate: inesistente", method: "GET", path: "/api/auth/reset-password/" + strings.Repeat("0", 64) + "/validate"})
	add(caso{name: "validate", method: "GET", path: "/api/auth/reset-password/" + tok1 + "/validate"})
	add(caso{name: "reset: senza token", method: "POST", path: "/api/auth/reset-password", body: map[string]any{"newPassword": "x"}})
	add(caso{name: "reset: password corta", method: "POST", path: "/api/auth/reset-password", body: map[string]any{"token": tok1, "newPassword": "Corta1"}})
	add(caso{name: "reset: password senza cifre", method: "POST", path: "/api/auth/reset-password", body: map[string]any{"token": tok1, "newPassword": "PasswordLunga"}})
	add(caso{name: "reset: token inesistente", method: "POST", path: "/api/auth/reset-password", body: map[string]any{"token": strings.Repeat("0", 64), "newPassword": "NuovaPassword1"}})
	add(caso{name: "reset: utente disattivato", method: "POST", path: "/api/auth/reset-password", body: map[string]any{"token": tok2, "newPassword": "NuovaPassword1"}})
	add(caso{name: "reset", method: "POST", path: "/api/auth/reset-password", body: map[string]any{"token": tok1, "newPassword": "NuovaPassword1"}})
	add(caso{name: "reset: riuso", method: "POST", path: "/api/auth/reset-password", body: map[string]any{"token": tok1, "newPassword": "NuovaPassword1"}})
	add(caso{name: "validate: usato", method: "GET", path: "/api/auth/reset-password/" + tok1 + "/validate"})
	add(caso{name: "login con la nuova password", method: "POST", path: "/api/auth/login", body: map[string]any{"email": "studente@test.local", "password": "NuovaPassword1"}})
	add(caso{name: "validate: scaduto", method: "GET", path: "/api/auth/reset-password/" + tok3 + "/validate", advance: time.Hour + time.Minute})
	add(caso{name: "reset: scaduto", method: "POST", path: "/api/auth/reset-password", body: map[string]any{"token": tok3, "newPassword": "NuovaPassword1"}})
	for i := 1; i <= 4; i++ {
		add(caso{name: fmt.Sprintf("forgot: limite per utente %d", i), method: "POST", path: "/api/auth/forgot-password",
			body: map[string]any{"email": "docente@test.local"}, bytes: []string{hexBytes(byte(0x80+i), 32)}})
	}

	// --- iCal ----------------------------------------------------------------------------
	add(caso{name: "ical: senza login", method: "GET", path: "/api/auth/ical-token"})
	add(caso{name: "ical: primo GET", method: "GET", path: "/api/auth/ical-token", who: "attesa", bytes: []string{hexBytes(0x01, 32)}})
	add(caso{name: "ical: secondo GET", method: "GET", path: "/api/auth/ical-token", who: "attesa", bytes: []string{hexBytes(0x02, 32)}})
	add(caso{name: "ical: rigenera", method: "POST", path: "/api/auth/ical-token", who: "attesa", bytes: []string{hexBytes(0x03, 32)}})
	return casi
}

func TestIntegrazioneConfronto1xAuthFlussi(t *testing.T) {
	if os.Getenv(EnvConfronto1x) != "1" {
		t.Skipf("%s non impostata: confronto con la 1.x saltato", EnvConfronto1x)
	}
	pwHash, err := auth.HashPassword(password, 4)
	if err != nil {
		t.Fatal(err)
	}
	recHash, _ := auth.HashPassword(recoveryPlain, 4)
	nodeDB := newSeededDB(t, pwHash, recHash) // salta senza CADENZA_TEST_DATABASE_URL
	goDB := newSeededDB(t, pwHash, recHash)
	clock := &offsetClock{}
	node := startNode1x(t, nodeDB)
	g := newGoServer(t, goDB, clock)
	n := normalizer{start: time.Now()}

	if d := diffDB(dumpDB(t, nodeDB, n), dumpDB(t, goDB, n)); len(d) > 0 {
		t.Fatalf("i due database non partono uguali:\n%s", strings.Join(d, "\n"))
	}
	identici := 0
	casi := casiConfronto()
	for _, c := range casi {
		ok := t.Run(c.name, func(t *testing.T) {
			if c.sql != "" {
				for _, db := range []*pgxpool.Pool{nodeDB, goDB} {
					if _, err := db.Exec(context.Background(), c.sql); err != nil {
						t.Fatalf("preparazione: %v", err)
					}
				}
			}
			if c.advance > 0 {
				clock.advance(c.advance)
			}
			node.control(t, clock.offset(), c.codes, c.bytes)
			g.rnd.push(c.codes, c.bytes)
			body := c.body
			if c.temp != "" {
				m := map[string]any{}
				if b, ok := body.(map[string]any); ok {
					for k, v := range b {
						m[k] = v
					}
				}
				m["tempToken"] = g.tempToken(t, c.temp)
				body = m
			}
			token := g.token(t, c.who)
			want := doRequest(t, node.client, node.base, c.method, c.path, token, body)
			got := doRequest(t, g.srv.Client(), g.srv.URL, c.method, c.path, token, body)
			t.Logf("%s %s → 1.x %d, 2.0 %d", c.method, c.path, want.status, got.status)
			confrontaRisposta(t, n, want, got)
			if d := diffDB(dumpDB(t, nodeDB, n), dumpDB(t, goDB, n)); len(d) > 0 {
				t.Errorf("database diversi dopo la richiesta:\n%s", strings.Join(d, "\n"))
			}
			// Niente residui di casualità fra un caso e l'altro.
			g.rnd.reset()
			node.control(t, clock.offset(), nil, nil)
		})
		if ok {
			identici++
		}
	}
	t.Logf("confronto con la 1.x: %d/%d casi identici", identici, len(casi))
}

// ---------------------------------------------------------------------------
// Orologio e casualità comuni
// ---------------------------------------------------------------------------

type offsetClock struct {
	mu sync.Mutex
	d  time.Duration
}

func (c *offsetClock) Now() time.Time { return time.Now().Add(c.offset()).UTC() }
func (c *offsetClock) offset() time.Duration {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.d
}
func (c *offsetClock) advance(d time.Duration) { c.mu.Lock(); c.d += d; c.mu.Unlock() }

// queueRandom è authapi.Random con codici e byte in coda, come server1x.js.
type queueRandom struct {
	mu    sync.Mutex
	codes []string
	bytes [][]byte
}

func (q *queueRandom) push(codes, hexes []string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.codes = append(q.codes, codes...)
	for _, h := range hexes {
		b, _ := hex.DecodeString(h)
		q.bytes = append(q.bytes, b)
	}
}

func (q *queueRandom) reset() { q.mu.Lock(); q.codes, q.bytes = nil, nil; q.mu.Unlock() }

func (q *queueRandom) Code() (string, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.codes) > 0 {
		c := q.codes[0]
		q.codes = q.codes[1:]
		return c, nil
	}
	return authapi.CryptoRandom{}.Code()
}

func (q *queueRandom) Bytes(n int) ([]byte, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.bytes) > 0 && len(q.bytes[0]) == n {
		b := q.bytes[0]
		q.bytes = q.bytes[1:]
		return b, nil
	}
	return authapi.CryptoRandom{}.Bytes(n)
}

// ---------------------------------------------------------------------------
// Server Go
// ---------------------------------------------------------------------------

type goServer struct {
	srv  *httptest.Server
	auth *auth.Service
	pool *pgxpool.Pool
	rnd  *queueRandom
}

func newGoServer(t *testing.T, pool *pgxpool.Pool, clock *offsetClock) *goServer {
	t.Helper()
	svc, err := auth.New(auth.Config{Secret: []byte(jwtSecret), TwoFAGraceDays: auth.DefaultTwoFAGraceDays, Now: clock.Now})
	if err != nil {
		t.Fatal(err)
	}
	rome, err := time.LoadLocation("Europe/Rome")
	if err != nil {
		t.Fatal(err)
	}
	g := &goServer{auth: svc, pool: pool, rnd: &queueRandom{}}
	mux := http.NewServeMux()
	authapi.Register(mux, authapi.Deps{
		Auth:         svc,
		Now:          clock.Now,
		RequireAuth:  svc.Authenticate(authstore.Store{}),
		Config:       authapi.Config{BcryptCost: 4},
		Random:       g.rnd,
		PublicOrigin: func(*http.Request) string { return frontendURL },
		Location:     rome,
		Sleep:        func(context.Context, time.Duration) {},
	})
	handler := apierror.JSONFallback(mux)
	g.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := pool.Acquire(r.Context())
		if err != nil {
			apierror.Write(w, err)
			return
		}
		defer conn.Release()
		handler.ServeHTTP(w, r.WithContext(reqctx.WithTenantDB(r.Context(), conn)))
	}))
	t.Cleanup(g.srv.Close)
	return g
}

// currentUser è l'utente del seed con la tokenVersion attuale.
func (g *goServer) currentUser(t *testing.T, who string) auth.User {
	t.Helper()
	u, ok := seedUsers[who]
	if !ok {
		t.Fatalf("utente %q sconosciuto", who)
	}
	if err := g.pool.QueryRow(context.Background(), `SELECT "tokenVersion" FROM users WHERE id = $1`, u.ID).Scan(&u.TokenVersion); err != nil {
		t.Fatal(err)
	}
	return u
}

func (g *goServer) token(t *testing.T, who string) string {
	t.Helper()
	if who == "" {
		return ""
	}
	tok, err := g.auth.Sign(g.currentUser(t, who))
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

func (g *goServer) tempToken(t *testing.T, who string) string {
	t.Helper()
	u := g.currentUser(t, who)
	tok, err := g.auth.SignPre2FA(u.ID, u.TokenVersion)
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

func newSeededDB(t *testing.T, pwHash, recHash string) *pgxpool.Pool {
	t.Helper()
	pool := testpg.TenantDB(t)
	sql := strings.ReplaceAll(seedSQL, "{{PW}}", "'"+pwHash+"'")
	sql = strings.ReplaceAll(sql, "{{REC}}", `'["`+recHash+`"]'`)
	if _, err := pool.Exec(context.Background(), sql); err != nil {
		t.Fatalf("seed: %v", err)
	}
	return pool
}

// ---------------------------------------------------------------------------
// Server Node della 1.x
// ---------------------------------------------------------------------------

type node1x struct {
	base   string
	client *http.Client
}

func (n *node1x) control(t *testing.T, offset time.Duration, codes, hexes []string) {
	t.Helper()
	body, _ := json.Marshal(map[string]any{"offsetMs": offset.Milliseconds(), "codes": codes, "bytes": hexes})
	res, err := n.client.Post(n.base+"/__confronto", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
}

// startNode1x avvia testdata/server1x.js sul database db (porta libera, mai
// la 3199 di Playwright) e lo spegne a fine test.
func startNode1x(t *testing.T, db *pgxpool.Pool) *node1x {
	t.Helper()
	root := moduleRoot(t)
	nodeBin, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node non trovato: confronto con la 1.x saltato")
	}
	if _, err := os.Stat(filepath.Join(root, "backend", "node_modules")); err != nil {
		t.Skip("backend/node_modules assente (npm ci in backend/): confronto con la 1.x saltato")
	}
	port := freePort(t)
	cfg := db.Config().ConnConfig
	ctx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(ctx, nodeBin, filepath.Join(root, "internal", "api", "authapi", "testdata", "server1x.js"),
		filepath.Join(root, "backend"))
	cmd.Dir = root
	cmd.Env = append(os.Environ(),
		"NODE_ENV=test",
		"PORT="+strconv.Itoa(port),
		"DB_DIALECT=postgres",
		"DB_HOST="+cfg.Host,
		"DB_PORT="+strconv.Itoa(int(cfg.Port)),
		"DB_NAME="+cfg.Database,
		"DB_USER="+cfg.User,
		"DB_PASSWORD="+cfg.Password,
		"DB_LOGGING=false",
		"DB_SYNC_MODE=none",
		"JWT_SECRET="+jwtSecret,
		"SESSION_SECRET=confronto-authapi",
		"BCRYPT_COST=4",
		"DISABLE_RATE_LIMIT=true",
		"FRONTEND_URL="+frontendURL,
		"TZ=Europe/Rome",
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
				s := string(out)
				if len(s) > 6000 {
					s = s[len(s)-6000:]
				}
				t.Logf("log della 1.x:\n%s", s)
			}
		}
	})
	nd := &node1x{base: fmt.Sprintf("http://127.0.0.1:%d", port), client: &http.Client{Timeout: 30 * time.Second}}
	deadline := time.Now().Add(90 * time.Second)
	for {
		res, err := nd.client.Get(nd.base + "/api/health")
		if err == nil {
			_ = res.Body.Close()
			if res.StatusCode == http.StatusOK {
				return nd
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("la 1.x non risponde su %s: %v", nd.base, err)
		}
		time.Sleep(300 * time.Millisecond)
	}
}

func moduleRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("percorso del test non disponibile")
	}
	return filepath.Join(filepath.Dir(file), "..", "..", "..")
}

func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

// ---------------------------------------------------------------------------
// Richieste e confronto
// ---------------------------------------------------------------------------

type response struct {
	status int
	header http.Header
	body   []byte
}

func doRequest(t *testing.T, client *http.Client, base, method, path, token string, body any) response {
	t.Helper()
	var rd io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		rd = bytes.NewReader(data)
	}
	req, err := http.NewRequest(method, base+path, rd)
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("User-Agent", userAgent)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := client.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return response{status: res.StatusCode, header: res.Header, body: data}
}

func confrontaRisposta(t *testing.T, n normalizer, want, got response) {
	t.Helper()
	if got.status != want.status {
		t.Fatalf("stato: 1.x %d, 2.0 %d\n1.x %s\n2.0 %s", want.status, got.status, want.body, got.body)
	}
	wantMT, _, _ := mime.ParseMediaType(want.header.Get("Content-Type"))
	gotMT, _, _ := mime.ParseMediaType(got.header.Get("Content-Type"))
	if wantMT != gotMT {
		t.Errorf("Content-Type: 1.x %q, 2.0 %q", want.header.Get("Content-Type"), got.header.Get("Content-Type"))
	}
	if wantMT != "application/json" {
		if !bytes.Equal(want.body, got.body) {
			t.Errorf("corpo diverso\n1.x %q\n2.0 %q", want.body, got.body)
		}
		return
	}
	a, err := decodeOrdered(want.body)
	if err != nil {
		t.Fatalf("1.x: corpo non JSON: %v\n%s", err, want.body)
	}
	b, err := decodeOrdered(got.body)
	if err != nil {
		t.Fatalf("2.0: corpo non JSON: %v\n%s", err, got.body)
	}
	if d := diffJSON("", n.value(a), n.value(b)); len(d) > 0 {
		t.Errorf("%d differenze nel corpo (1.x → 2.0):\n%s\n1.x %s\n2.0 %s", len(d), strings.Join(d, "\n"), want.body, got.body)
	}
}

// object è un oggetto JSON che ricorda l'ordine delle chiavi.
type object struct {
	keys []string
	vals map[string]any
}

func decodeOrdered(data []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	v, err := decodeValue(dec)
	if err != nil {
		return nil, err
	}
	if dec.More() {
		return nil, fmt.Errorf("dati dopo il JSON")
	}
	return v, nil
}

func decodeValue(dec *json.Decoder) (any, error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	if d, ok := tok.(json.Delim); ok {
		switch d {
		case '{':
			o := &object{vals: map[string]any{}}
			for dec.More() {
				kt, err := dec.Token()
				if err != nil {
					return nil, err
				}
				k := kt.(string)
				v, err := decodeValue(dec)
				if err != nil {
					return nil, err
				}
				o.keys = append(o.keys, k)
				o.vals[k] = v
			}
			_, err := dec.Token()
			return o, err
		case '[':
			arr := []any{}
			for dec.More() {
				v, err := decodeValue(dec)
				if err != nil {
					return nil, err
				}
				arr = append(arr, v)
			}
			_, err := dec.Token()
			return arr, err
		}
	}
	return tok, nil
}

func diffJSON(path string, a, b any) []string {
	switch x := a.(type) {
	case *object:
		y, ok := b.(*object)
		if !ok {
			return []string{fmt.Sprintf("%s: 1.x oggetto, 2.0 %s", path, show(b))}
		}
		var out []string
		for _, k := range x.keys {
			if _, ok := y.vals[k]; !ok {
				out = append(out, fmt.Sprintf("%s.%s: manca nella 2.0 (1.x %s)", path, k, show(x.vals[k])))
				continue
			}
			out = append(out, diffJSON(path+"."+k, x.vals[k], y.vals[k])...)
		}
		for _, k := range y.keys {
			if _, ok := x.vals[k]; !ok {
				out = append(out, fmt.Sprintf("%s.%s: in più nella 2.0 (%s)", path, k, show(y.vals[k])))
			}
		}
		if len(out) == 0 && !slices.Equal(x.keys, y.keys) {
			out = append(out, fmt.Sprintf("%s: ordine delle chiavi\n  1.x %v\n  2.0 %v", path, x.keys, y.keys))
		}
		return out
	case []any:
		y, ok := b.([]any)
		if !ok {
			return []string{fmt.Sprintf("%s: 1.x array, 2.0 %s", path, show(b))}
		}
		if len(x) != len(y) {
			return []string{fmt.Sprintf("%s: lunghezza 1.x %d, 2.0 %d\n  1.x %s\n  2.0 %s", path, len(x), len(y), show(x), show(y))}
		}
		var out []string
		for i := range x {
			out = append(out, diffJSON(fmt.Sprintf("%s[%d]", path, i), x[i], y[i])...)
		}
		return out
	}
	if fmt.Sprint(a) != fmt.Sprint(b) || fmt.Sprintf("%T", a) != fmt.Sprintf("%T", b) {
		return []string{fmt.Sprintf("%s: 1.x %s, 2.0 %s", path, show(a), show(b))}
	}
	return nil
}

func show(v any) string {
	b, _ := json.Marshal(plain(v))
	s := string(b)
	if len(s) > 400 {
		s = s[:400] + "…"
	}
	return s
}

func plain(v any) any {
	switch x := v.(type) {
	case *object:
		m := map[string]any{}
		for k, val := range x.vals {
			m[k] = plain(val)
		}
		return m
	case []any:
		out := make([]any, len(x))
		for i, val := range x {
			out[i] = plain(val)
		}
		return out
	}
	return v
}

// ---------------------------------------------------------------------------
// Normalizzazione dei valori che dipendono dall'orologio o dal caso
// ---------------------------------------------------------------------------

var (
	bcryptRE   = regexp.MustCompile(`^\$2[aby]\$\d\d\$[./A-Za-z0-9]{53}$`)
	dateTimeRE = regexp.MustCompile(`\d{2}/\d{2}/\d{4}( \d{2}:\d{2})?`)
	uuidRE     = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	jwtRE      = regexp.MustCompile(`^eyJ[A-Za-z0-9_-]+\.(eyJ[A-Za-z0-9_-]+)\.[A-Za-z0-9_-]+$`)
)

// normalizer sostituisce gli istanti scritti durante il test (dopo start)
// con "<adesso+Ng>", gli hash bcrypt, gli UUID, le date-ora delle mail e i
// JWT (che restano confrontati sul payload senza iat/exp, più la durata).
type normalizer struct{ start time.Time }

func (n normalizer) value(v any) any {
	switch x := v.(type) {
	case *object:
		out := &object{keys: x.keys, vals: map[string]any{}}
		for k, val := range x.vals {
			out.vals[k] = n.value(val)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, val := range x {
			out[i] = n.value(val)
		}
		return out
	case string:
		return n.str(x)
	}
	return v
}

func (n normalizer) str(s string) string {
	if bcryptRE.MatchString(s) {
		return "<bcrypt>"
	}
	if uuidRE.MatchString(s) {
		return "<uuid>"
	}
	if m := jwtRE.FindStringSubmatch(s); m != nil {
		raw, err := base64.RawURLEncoding.DecodeString(m[1])
		if err == nil {
			var p map[string]any
			if json.Unmarshal(raw, &p) == nil {
				iat, _ := p["iat"].(float64)
				exp, _ := p["exp"].(float64)
				delete(p, "iat")
				delete(p, "exp")
				p["durata"] = exp - iat
				b, _ := json.Marshal(p)
				return "<jwt " + string(b) + ">"
			}
		}
	}
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05.999999-07:00", "2006-01-02T15:04:05.999999Z07:00"} {
		if ts, err := time.Parse(layout, s); err == nil {
			if d := ts.Sub(n.start); d >= -5*time.Second {
				return fmt.Sprintf("<adesso+%dg>", int((d+12*time.Hour)/(24*time.Hour)))
			}
			return s
		}
	}
	if dateTimeRE.MatchString(s) && strings.Contains(s, "<") {
		// Corpo HTML di una mail: le date dipendono dall'orologio.
		s = dateTimeRE.ReplaceAllString(s, "<data>")
	}
	return s
}

// ---------------------------------------------------------------------------
// Stato del database
// ---------------------------------------------------------------------------

var dumpTables = []struct{ name, order string }{
	{"users", "id"},
	{"password_reset_tokens", "id"},
	{"mail_outbox", `"to", subject, "createdAt"`},
}

func dumpDB(t *testing.T, pool *pgxpool.Pool, n normalizer) map[string][]any {
	t.Helper()
	out := map[string][]any{}
	for _, tb := range dumpTables {
		rows, err := pool.Query(context.Background(),
			fmt.Sprintf(`SELECT row_to_json(t)::text FROM %s t ORDER BY %s`, tb.name, tb.order))
		if err != nil {
			t.Fatal(err)
		}
		var list []any
		for rows.Next() {
			var s string
			if err := rows.Scan(&s); err != nil {
				t.Fatal(err)
			}
			v, err := decodeOrdered([]byte(s))
			if err != nil {
				t.Fatal(err)
			}
			list = append(list, n.value(v))
		}
		rows.Close()
		if tb.name == "mail_outbox" {
			sort.SliceStable(list, func(i, j int) bool { return show(list[i]) < show(list[j]) })
		}
		out[tb.name] = list
	}
	return out
}

func diffDB(a, b map[string][]any) []string {
	var out []string
	for _, tb := range dumpTables {
		x, y := a[tb.name], b[tb.name]
		if len(x) != len(y) {
			out = append(out, fmt.Sprintf("%s: righe 1.x %d, 2.0 %d", tb.name, len(x), len(y)))
			continue
		}
		for i := range x {
			out = append(out, diffJSON(fmt.Sprintf("%s[%d]", tb.name, i), x[i], y[i])...)
		}
	}
	return out
}
