package usersapi_test

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"mime"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// EnvConfronto1x attiva il confronto con la 1.x: il test prepara due
// database PostgreSQL con lo stesso schema e gli stessi dati (seedSQL), avvia
// l'app Express della 1.x sul primo (testdata/server1x.js) e le rotte Go sul
// secondo, poi esegue sulle due versioni la stessa sequenza di richieste e
// confronta, caso per caso, stato HTTP, corpo JSON (ordine delle chiavi
// compreso) e il contenuto delle tabelle toccate. Richiede node e
// backend/node_modules.
//
//	CADENZA_CONFRONTO_1X=1 CADENZA_TEST_DATABASE_URL=… go test ./internal/api/usersapi -run Confronto1x
const EnvConfronto1x = "CADENZA_CONFRONTO_1X"

type caso struct {
	name, method, path, who string
	body                    any
	// adatta, se c'è, applica alla risposta della 1.x una differenza voluta.
	adatta func(any) any
	// sql, se c'è, gira sui due database prima della richiesta.
	sql string
}

// rotte sono tutte le rotte del pacchetto, per il controllo dei permessi.
var rotte = [][2]string{
	{"GET", "/api/users"},
	{"POST", "/api/users"},
	{"GET", "/api/users/export.csv"},
	{"POST", "/api/users/import"},
	{"GET", "/api/users/pending/count"},
	{"POST", "/api/users/bulk-approve"},
	{"POST", "/api/users/bulk-delete"},
	{"POST", "/api/users/send-setup-links-bulk"},
	{"GET", "/api/users/2"},
	{"PUT", "/api/users/2"},
	{"DELETE", "/api/users/2"},
	{"POST", "/api/users/2/approve"},
	{"POST", "/api/users/2/reject"},
	{"POST", "/api/users/2/reset-bounce"},
	{"PUT", "/api/users/3/monte-ore-override"},
	{"POST", "/api/users/6/send-setup-link"},
	{"GET", "/api/admin/users-overview"},
	{"POST", "/api/admin/users-overview/realign"},
}

func casiConfronto() []caso {
	var casi []caso
	add := func(name, method, path, who string, body any) {
		casi = append(casi, caso{name: name, method: method, path: path, who: who, body: body})
	}
	// Permessi: anonimo 401, studente e docente 403 su tutte le rotte.
	for _, r := range rotte {
		for _, who := range []string{"", "studente", "docente"} {
			add(fmt.Sprintf("permessi %s %s %s", who, r[0], r[1]), r[0], r[1], who, map[string]any{})
		}
	}

	// Letture.
	add("lista", "GET", "/api/users", "admin", nil)
	add("lista docenti", "GET", "/api/users?role=docente", "admin", nil)
	add("lista inattivi", "GET", "/api/users?active=false", "admin", nil)
	add("lista attivi", "GET", "/api/users?active=true&limit=3", "admin", nil)
	add("lista docenti in attesa", "GET", "/api/users?status=pending&role=docente", "admin", nil)
	add("lista paginata", "GET", "/api/users?limit=2&offset=1", "admin", nil)
	add("paginazione non valida", "GET", "/api/users?limit=abc&offset=-3", "admin", nil)
	add("limite oltre il massimo", "GET", "/api/users?limit=1000&offset=5", "admin", nil)
	add("limite decimale", "GET", "/api/users?limit=2.9&offset=1.7", "admin", nil)
	add("ruoli ripetuti", "GET", "/api/users?role=docente&role=studente", "admin", nil)
	add("filtri vuoti", "GET", "/api/users?role=&status=&active=", "admin", nil)
	add("dettaglio", "GET", "/api/users/2", "admin", nil)
	add("dettaglio con corso cancellato", "GET", "/api/users/10", "admin", nil)
	add("dettaglio docente", "GET", "/api/users/3", "admin", nil)
	add("dettaglio cancellato", "GET", "/api/users/8", "admin", nil)
	add("dettaglio inesistente", "GET", "/api/users/999", "admin", nil)
	add("in attesa", "GET", "/api/users/pending/count", "admin", nil)
	add("esportazione", "GET", "/api/users/export.csv", "admin", nil)
	add("panoramica", "GET", "/api/admin/users-overview", "admin", nil)

	// Creazione.
	base := func(kv ...any) map[string]any {
		m := map[string]any{"firstName": "Nina", "lastName": "Nuova", "email": "nina.nuova@test.local", "password": "Password123"}
		for i := 0; i+1 < len(kv); i += 2 {
			m[kv[i].(string)] = kv[i+1]
		}
		return m
	}
	add("crea senza campi", "POST", "/api/users", "admin", map[string]any{})
	add("crea con cognome vuoto", "POST", "/api/users", "admin", base("lastName", "   "))
	add("crea con password debole", "POST", "/api/users", "admin", base("password", "debole"))
	add("crea con password senza cifre", "POST", "/api/users", "admin", base("password", "PasswordLunga"))
	add("crea con email esistente", "POST", "/api/users", "admin", base("email", "  ADMIN@test.local "))
	add("crea con matricola esistente", "POST", "/api/users", "admin", base("matricola", " STU001 "))
	add("crea con email non valida", "POST", "/api/users", "admin", base("email", "non-una-email"))
	add("crea con email di un cancellato", "POST", "/api/users", "admin", base("email", "cancellato@test.local"))
	add("crea con corso inesistente", "POST", "/api/users", "admin", base("courseId", 99))
	add("crea studente", "POST", "/api/users", "admin", base(
		"firstName", " Nina ", "lastName", " Nuova ", "email", " Nina.Nuova@Test.Local ",
		"matricola", " NN001 ", "courseId", "1abc", "role", "studente", "status", "rejected"))
	add("crea docente senza ore", "POST", "/api/users", "admin", base("email", "d1@test.local", "role", "docente", "contractType", "collaborazione"))
	add("crea docente con contratto ignoto", "POST", "/api/users", "admin", base("email", "d1@test.local", "role", "docente", "contractType", "inesistente"))
	add("crea docente", "POST", "/api/users", "admin", base(
		"firstName", "Dario", "lastName", "Docenti", "email", "dario@test.local", "role", "docente",
		"contractType", "collaborazione", "monteOreAnnualHoursOverride", "90",
		"monteOreBypassDayConstraint", 1, "monteOreOverrideReason", "accordo", "isActive", false, "courseId", 2))
	add("crea docente tempo definito", "POST", "/api/users", "admin", base(
		"firstName", "Tea", "lastName", "Tempo", "email", "tea@test.local", "role", "docente",
		"contractType", "tempo_definito", "monteOreAnnualHoursOverride", 100, "isActive", "no"))
	// Disattivato: non conta fra gli admin attivi dei casi "ultimo admin".
	add("crea admin", "POST", "/api/users", "admin", base("firstName", "Aldo", "lastName", "Admin", "email", "aldo@test.local", "role", "admin", "isActive", false))
	add("lista dopo le creazioni", "GET", "/api/users", "admin", nil)

	// Modifica.
	add("modifica inesistente", "PUT", "/api/users/999", "admin", map[string]any{})
	add("nome non stringa", "PUT", "/api/users/2", "admin", map[string]any{"firstName": 5})
	add("ruolo non valido", "PUT", "/api/users/2", "admin", map[string]any{"role": "boss"})
	add("ruolo numerico", "PUT", "/api/users/2", "admin", map[string]any{"role": 7})
	add("corso negativo", "PUT", "/api/users/2", "admin", map[string]any{"courseId": -1})
	add("corso non numerico", "PUT", "/api/users/2", "admin", map[string]any{"courseId": "abc"})
	add("attivo non booleano", "PUT", "/api/users/2", "admin", map[string]any{"isActive": "forse"})
	add("stato non valido", "PUT", "/api/users/2", "admin", map[string]any{"status": "boh"})
	add("nuova password debole", "PUT", "/api/users/2", "admin", map[string]any{"newPassword": "debole"})
	add("modifica studente", "PUT", "/api/users/2", "admin", map[string]any{
		"firstName": "Studentessa", "lastName": strings.Repeat("x", 120), "matricola": nil, "courseId": "2",
		"isActive": "true", "status": "approved", "foo": "bar", "passwordHash": "hack", "tokenVersion": 99})
	add("modifica senza cambiamenti", "PUT", "/api/users/2", "admin", map[string]any{"firstName": "Studentessa"})
	add("matricola già usata", "PUT", "/api/users/2", "admin", map[string]any{"matricola": "OA006"})
	add("corso inesistente", "PUT", "/api/users/2", "admin", map[string]any{"courseId": 77})
	add("cambio del proprio ruolo", "PUT", "/api/users/1", "admin", map[string]any{"role": "docente"})
	add("auto-disattivazione", "PUT", "/api/users/1", "admin", map[string]any{"isActive": false})
	add("auto-rifiuto", "PUT", "/api/users/1", "admin", map[string]any{"status": "rejected"})
	add("modifica di sé", "PUT", "/api/users/1", "admin", map[string]any{"role": "admin", "firstName": "Amministratore"})
	add("reset della password", "PUT", "/api/users/4", "admin", map[string]any{"newPassword": "NuovaPassword9"})
	add("tempo definito oltre il limite", "PUT", "/api/users/3", "admin", map[string]any{"contractType": "tempo_definito", "monteOreAnnualHoursOverride": 200})
	add("titolare con ore sbagliate", "PUT", "/api/users/3", "admin", map[string]any{"monteOreAnnualHoursOverride": 300})
	add("collaborazione senza ore", "PUT", "/api/users/3", "admin", map[string]any{"contractType": "collaborazione"})
	add("ore non numeriche", "PUT", "/api/users/3", "admin", map[string]any{"monteOreAnnualHoursOverride": "abc"})
	add("ore non a minuti", "PUT", "/api/users/3", "admin", map[string]any{"contractType": "collaborazione", "monteOreAnnualHoursOverride": 10.0001})
	// Differenza voluta: un testo mandato come numero esce come testo, com'è
	// salvato (la 1.x risponde con il numero del corpo).
	casi = append(casi, caso{name: "contratto cambiato", method: "PUT", path: "/api/users/3", who: "admin",
		body: map[string]any{"contractType": "collaborazione", "monteOreAnnualHoursOverride": 120.5, "monteOreOverrideReason": 12},
		adatta: func(v any) any {
			v.(*object).vals["user"].(*object).vals["monteOreOverrideReason"] = "12"
			return v
		}})
	add("studente diventa docente", "PUT", "/api/users/2", "admin", map[string]any{"role": "docente"})
	add("admin diventa docente", "PUT", "/api/users/5", "admin", map[string]any{"role": "docente"})
	// Dalla 1.23.2 un admin in attesa non ha i poteri di admin: 403.
	add("ultimo admin: ruolo", "PUT", "/api/users/1", "adminattesa", map[string]any{"role": "studente"})
	add("ultimo admin: disattivazione", "PUT", "/api/users/1", "adminattesa", map[string]any{"isActive": false})
	add("ultimo admin: rifiuto", "PUT", "/api/users/1", "adminattesa", map[string]any{"status": "rejected"})
	add("ultimo admin: cancellazione", "DELETE", "/api/users/1", "adminattesa", nil)
	add("ultimo admin: cancellazione in blocco", "POST", "/api/users/bulk-delete", "adminattesa", map[string]any{"ids": []any{1, 12}})
	// L'unico admin approvato prova a togliersi i poteri da solo.
	add("ultimo admin da sé: ruolo", "PUT", "/api/users/1", "admin", map[string]any{"role": "studente"})
	add("ultimo admin da sé: disattivazione", "PUT", "/api/users/1", "admin", map[string]any{"isActive": false})
	add("ultimo admin da sé: rifiuto", "PUT", "/api/users/1", "admin", map[string]any{"status": "rejected"})
	add("ultimo admin da sé: cancellazione", "DELETE", "/api/users/1", "admin", nil)
	add("ultimo admin da sé: cancellazione in blocco", "POST", "/api/users/bulk-delete", "admin", map[string]any{"ids": []any{1, 12}})

	// Deroghe Monte Ore.
	add("override non docente", "PUT", "/api/users/10/monte-ore-override", "admin", map[string]any{})
	add("override inesistente", "PUT", "/api/users/999/monte-ore-override", "admin", map[string]any{})
	add("override formato contratto", "PUT", "/api/users/12/monte-ore-override", "admin", map[string]any{"contractType": "Non Valido!"})
	add("override contratto ignoto", "PUT", "/api/users/12/monte-ore-override", "admin", map[string]any{"contractType": "sconosciuto"})
	add("override contratto cancellato", "PUT", "/api/users/12/monte-ore-override", "admin", map[string]any{"contractType": "vecchio"})
	add("override ore fuori intervallo", "PUT", "/api/users/12/monte-ore-override", "admin", map[string]any{"monteOreAnnualHoursOverride": 2000})
	add("override senza motivazione", "PUT", "/api/users/12/monte-ore-override", "admin", map[string]any{"monteOreBypassDayConstraint": true, "monteOreOverrideReason": "   "})
	add("override data non valida", "PUT", "/api/users/12/monte-ore-override", "admin", map[string]any{"monteOreSubmissionAllowedUntil": "31/12/2026"})
	add("override ore zero", "PUT", "/api/users/12/monte-ore-override", "admin", map[string]any{"monteOreAnnualHoursOverride": 0, "monteOreOverrideReason": "zero"})
	add("override", "PUT", "/api/users/12/monte-ore-override", "admin", map[string]any{
		"contractType": "collaborazione", "monteOreAnnualHoursOverride": "150", "monteOreBypassDayConstraint": "true",
		"monteOreOverrideReason": "  Contratto prot. 2026/1  ", "monteOreSubmissionAllowedUntil": "2027-03-31T00:00:00Z"})
	add("override revocato", "PUT", "/api/users/12/monte-ore-override", "admin", map[string]any{
		"contractType": "titolare", "monteOreAnnualHoursOverride": nil, "monteOreBypassDayConstraint": false,
		"monteOreSubmissionAllowedUntil": ""})

	// Approvazioni in blocco, poi singole.
	add("in blocco senza id", "POST", "/api/users/bulk-approve", "admin", map[string]any{})
	add("in blocco azione non valida", "POST", "/api/users/bulk-approve", "admin", map[string]any{"ids": []any{4}, "action": "boh"})
	add("approvazione in blocco", "POST", "/api/users/bulk-approve", "admin", map[string]any{"ids": []any{4, "9", 0, "x", 2, 2.5, nil}, "action": "approve"})
	add("rifiuto in blocco", "POST", "/api/users/bulk-approve", "admin", map[string]any{"ids": []any{11}, "action": "reject"})
	add("in attesa dopo", "GET", "/api/users/pending/count", "admin", nil)
	add("approva già approvato", "POST", "/api/users/4/approve", "admin", nil)
	add("rifiuta", "POST", "/api/users/4/reject", "admin", nil)
	add("approva", "POST", "/api/users/4/approve", "admin", nil)
	add("approva inesistente", "POST", "/api/users/999/approve", "admin", nil)
	add("rifiuta cancellato", "POST", "/api/users/8/reject", "admin", nil)
	add("azzera bounce", "POST", "/api/users/7/reset-bounce", "admin", nil)
	add("azzera bounce di nuovo", "POST", "/api/users/7/reset-bounce", "admin", map[string]any{})

	// Link di primo accesso.
	add("link: id non valido", "POST", "/api/users/abc/send-setup-link", "admin", nil)
	add("link: ttl non valido", "POST", "/api/users/6/send-setup-link", "admin", map[string]any{"ttlDays": 0})
	add("link: ttl oltre il massimo", "POST", "/api/users/6/send-setup-link", "admin", map[string]any{"ttlDays": "91"})
	add("link: utente con password", "POST", "/api/users/2/send-setup-link", "admin", nil)
	add("link: inesistente", "POST", "/api/users/999/send-setup-link", "admin", nil)
	add("link: cancellato", "POST", "/api/users/8/send-setup-link", "admin", nil)
	add("link", "POST", "/api/users/6/send-setup-link", "admin", nil)
	add("link di nuovo, 3 giorni", "POST", "/api/users/6abc/send-setup-link", "admin", map[string]any{"ttlDays": "3.4"})
	casi = append(casi, caso{name: "link con modello personalizzato e durata dell'istituto", method: "POST",
		path: "/api/users/9/send-setup-link", who: "admin", body: map[string]any{"ttlDays": nil},
		sql: `INSERT INTO mail_templates (kind, subject, "bodyHtml", "isEnabled", "createdAt", "updatedAt")
		      VALUES ('initial_setup', 'Accesso {{user.firstName}} <{{institute.name}}> {{manca}}',
		              '<p>{{user.firstName}} & {{user.lastName}} {{reset.url}} {{reset.expiresAtLong}} {{baseUrl}} {{institute.copyright}} {{now.date}} {{now.time}} {{now.dateTime}}</p>{{#if user.email}}<i>{{user.email}}</i>{{/if}}',
		              true, now(), now());
		      UPDATE institutes SET "initialSetupLinkTtlDays" = 30, name = 'Conservatorio "Rossi" & C.'`})
	casi = append(casi, caso{name: "link con modello disattivato e durata fuori intervallo", method: "POST",
		path: "/api/users/9/send-setup-link", who: "admin",
		sql: `UPDATE mail_templates SET "isEnabled" = false; UPDATE institutes SET "initialSetupLinkTtlDays" = 500`})
	add("link in blocco: vuoto", "POST", "/api/users/send-setup-links-bulk", "admin", map[string]any{})
	add("link in blocco: troppi", "POST", "/api/users/send-setup-links-bulk", "admin", map[string]any{"userIds": make([]int, 1001)})
	add("link in blocco: id non validi", "POST", "/api/users/send-setup-links-bulk", "admin", map[string]any{"userIds": []any{"x", -1, 1.5}})
	add("link in blocco: ttl non valido", "POST", "/api/users/send-setup-links-bulk", "admin", map[string]any{"userIds": []any{9}, "ttlDays": 100})
	add("link in blocco", "POST", "/api/users/send-setup-links-bulk", "admin", map[string]any{"userIds": []any{9, 6, 2, 999, 999, "8"}, "ttlDays": 2})
	add("link in blocco anche con password", "POST", "/api/users/send-setup-links-bulk", "admin", map[string]any{"userIds": []any{7}, "onlyMissingPassword": false})

	// Panoramica e riallineamento.
	add("riallinea senza email", "POST", "/api/admin/users-overview/realign", "admin", map[string]any{})
	add("riallinea inesistente", "POST", "/api/admin/users-overview/realign", "admin", map[string]any{"email": "nessuno@test.local"})
	add("riallinea senza gruppi", "POST", "/api/admin/users-overview/realign", "admin", map[string]any{"email": "admin@test.local"})
	add("riallinea già allineato", "POST", "/api/admin/users-overview/realign", "admin", map[string]any{"email": "oauth@test.local"})
	add("riallinea", "POST", "/api/admin/users-overview/realign", "admin", map[string]any{"email": "  SENZAPW@test.local "})
	add("riallinea docente", "POST", "/api/admin/users-overview/realign", "admin", map[string]any{"email": "admin2@test.local"})
	add("panoramica dopo", "GET", "/api/admin/users-overview", "admin", nil)
	// Priority coerenti con il ruolo (più alto = numero più basso): la 2.0
	// fa vincere il ruolo più alto, la 1.x la priority più bassa, e qui le
	// due regole danno lo stesso esito.
	casi = append(casi, caso{name: "panoramica con regole personalizzate", method: "GET", path: "/api/admin/users-overview", who: "admin",
		sql: `INSERT INTO group_role_maps ("groupDisplayName", role, priority, "createdAt", "updatedAt")
		      VALUES (' docenti ', 'studente', 3, now(), now()), ('Direzione', 'admin', 2, now(), now()),
		             ('   ', 'admin', 1, now(), now()), ('Studenti', 'docente', 3, now(), now())`})
	add("riallinea con regole personalizzate", "POST", "/api/admin/users-overview/realign", "admin", map[string]any{"email": "docente@test.local"})
	casi = append(casi, caso{name: "panoramica con gruppi strani", method: "GET", path: "/api/admin/users-overview", who: "admin",
		sql: `UPDATE users SET "m365Groups" = '[" ", null, 5, {"a":1}, "STUDENTI"]' WHERE id = 7;
		      UPDATE users SET "m365Groups" = '{"non":"array"}' WHERE id = 4`})

	// Cancellazione.
	add("cancella sé", "DELETE", "/api/users/1", "admin", nil)
	add("cancella inesistente", "DELETE", "/api/users/999", "admin", nil)
	add("cancella studente con prenotazioni", "DELETE", "/api/users/2", "admin", nil)
	add("cancella di nuovo", "DELETE", "/api/users/2", "admin", nil)
	add("cancella docente con proposte", "DELETE", "/api/users/3", "admin", nil)
	add("in blocco senza id", "POST", "/api/users/bulk-delete", "admin", map[string]any{"ids": "1"})
	add("in blocco con sé", "POST", "/api/users/bulk-delete", "admin", map[string]any{"ids": []any{"1", 10}})
	add("cancellazione in blocco", "POST", "/api/users/bulk-delete", "admin", map[string]any{"ids": []any{10, 8, "21", 999, 1.5}})

	// Import.
	add("import senza file", "POST", "/api/users/import", "admin", map[string]any{})
	add("import solo intestazione", "POST", "/api/users/import", "admin", upload{"file", "utenti.csv", "text/csv", []byte("Email;Cognome;Nome\n")})
	add("import file vuoto", "POST", "/api/users/import", "admin", upload{"file", "utenti.csv", "text/csv", nil})
	add("import CSV", "POST", "/api/users/import", "admin", upload{"file", "utenti.csv", "text/csv", []byte(importCSV)})
	add("import CSV con virgole e Latin-1", "POST", "/api/users/import", "admin", upload{"file", "export.txt", "application/octet-stream", importLatin1})
	add("import XLSX", "POST", "/api/users/import", "admin", upload{"file", "utenti.xlsx", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", buildXLSX()})
	add("lista finale", "GET", "/api/users?limit=500", "admin", nil)
	add("esportazione finale", "GET", "/api/users/export.csv", "admin", nil)
	add("panoramica finale", "GET", "/api/admin/users-overview", "admin", nil)
	return casi
}

// importCSV: nuovo utente, ripristino di un cancellato, aggiornamento di un
// utente cancellato nel frattempo, righe scartate, corso ignoto, vincolo
// UNIQUE, campi fra virgolette.
const importCSV = "\ufeffEmail;Cognome;Nome;Ruolo;Matricola;CodiceCorso;Stato;Attivo\r\n" +
	"nuovo.import@test.local;Importati;Ivo;Docente;IMP001;pia;;si\r\n" +
	"CANCELLATO@test.local;Cancellato;Carlo;studente;;;pending;no\r\n" +
	"docente@test.local;Approved;Doc;professore;;ARC;;\r\n" +
	";Senza;Email;;;;;\r\n" +
	"senza.nome@test.local;;;;;;;\r\n" +
	"email-non-valida;Errata;Ema;;;;;\r\n" +
	"altro@test.local;Altro;Al;Amministratore;OA006;XXX;rifiutato;0\r\n" +
	"\"virgolette@test.local\";\"Cognome; con \"\"punto e virgola\"\"\";Vi;;;;;\r\n" +
	";;;;;;;\r\n" +
	"oauth@test.local;Auth;Olga;studente;;PIA;approved;si"

// importLatin1 è un CSV separato da virgole in Latin-1 (è = 0xE8), con
// intestazioni accentate e in maiuscolo.
var importLatin1 = []byte("E-MAIL,COGNOME,Nome,Qualifica,Matrícola,Attivo\n" +
	"latino@test.local,Perch\xe8,Ren\xe8,Docente,LAT001,no\n")

// buildXLSX compone un XLSX minimo: stringhe condivise e in linea, numeri,
// booleani, una colonna saltata.
func buildXLSX() []byte {
	files := map[string]string{
		"[Content_Types].xml": `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/><Override PartName="/xl/worksheets/sheet1.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/><Override PartName="/xl/sharedStrings.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sharedStrings+xml"/></Types>`,
		"_rels/.rels": `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/></Relationships>`,
		"xl/workbook.xml": `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="Utenti" sheetId="1" r:id="rId1"/></sheets></workbook>`,
		"xl/_rels/workbook.xml.rels": `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/><Relationship Id="rId2" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/sharedStrings" Target="sharedStrings.xml"/></Relationships>`,
		"xl/sharedStrings.xml": `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<sst xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" count="6" uniqueCount="6"><si><t>Email</t></si><si><t>Cognome</t></si><si><t>Nome</t></si><si><t>Matricola</t></si><si><r><t>excel</t></r><r><t>@test.local</t></r></si><si><t>Foglio</t></si></sst>`,
		"xl/worksheets/sheet1.xml": `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData>` +
			`<row r="1"><c r="A1" t="s"><v>0</v></c><c r="B1" t="s"><v>1</v></c><c r="C1" t="s"><v>2</v></c><c r="E1" t="s"><v>3</v></c><c r="F1" t="inlineStr"><is><t>Attivo</t></is></c></row>` +
			`<row r="3"><c r="A3" t="s"><v>4</v></c><c r="B3" t="s"><v>5</v></c><c r="C3" t="inlineStr"><is><t>Ezio</t></is></c><c r="E3"><v>12345</v></c><c r="F3" t="b"><v>0</v></c></row>` +
			`<row r="4"><c r="A4" t="inlineStr"><is><t>numeri@test.local</t></is></c><c r="B4"><v>2.5</v></c><c r="C4" t="str"><v>Nino</v></c><c r="E4"><v>0.1</v></c></row>` +
			`</sheetData></worksheet>`,
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, name := range []string{"[Content_Types].xml", "_rels/.rels", "xl/workbook.xml", "xl/_rels/workbook.xml.rels", "xl/sharedStrings.xml", "xl/worksheets/sheet1.xml"} {
		w, _ := zw.Create(name)
		_, _ = w.Write([]byte(files[name]))
	}
	_ = zw.Close()
	return buf.Bytes()
}

// confrontaRisposta confronta stato, Content-Type, header di paginazione e
// corpo (JSON con l'ordine delle chiavi, altrimenti byte per byte). I casi
// scelti non comprendono le differenze volute (i 500 della 1.x).
func confrontaRisposta(t *testing.T, n normalizer, want, got response, adatta func(any) any) {
	t.Helper()
	if got.status != want.status {
		t.Fatalf("stato: 1.x %d, 2.0 %d\n1.x %s\n2.0 %s", want.status, got.status, want.body, got.body)
	}
	wantMT, _, _ := mime.ParseMediaType(want.header.Get("Content-Type"))
	gotMT, _, _ := mime.ParseMediaType(got.header.Get("Content-Type"))
	if wantMT != gotMT {
		t.Errorf("Content-Type: 1.x %q, 2.0 %q", want.header.Get("Content-Type"), got.header.Get("Content-Type"))
	}
	for _, h := range []string{"X-Total-Count", "X-Limit", "X-Offset", "Access-Control-Expose-Headers", "Content-Disposition"} {
		if a, b := want.header.Get(h), got.header.Get(h); a != b {
			t.Errorf("header %s: 1.x %q, 2.0 %q", h, a, b)
		}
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
	a = n.value(a)
	if adatta != nil {
		a = adatta(a)
	}
	if d := diffJSON("", a, n.value(b)); len(d) > 0 {
		t.Errorf("%d differenze nel corpo (1.x → 2.0):\n%s\n1.x %s\n2.0 %s", len(d), strings.Join(d, "\n"), want.body, got.body)
	}
}

func TestIntegrazioneConfronto1xUtenti(t *testing.T) {
	if os.Getenv(EnvConfronto1x) != "1" {
		t.Skipf("%s non impostata: confronto con la 1.x saltato", EnvConfronto1x)
	}
	hash := passwordHash(t)
	nodeDB := newSeededDB(t, hash) // salta senza CADENZA_TEST_DATABASE_URL
	goDB := newSeededDB(t, hash)
	node := startNode1x(t, nodeDB)
	g := newGoServer(t, goDB)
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
			want := doRequest(t, node.client, node.base, c.method, c.path, g.token(t, c.who), c.body)
			got := g.do(t, c.method, c.path, c.who, c.body)
			confrontaRisposta(t, n, want, got, c.adatta)
			if d := diffDB(dumpDB(t, nodeDB, n), dumpDB(t, goDB, n)); len(d) > 0 {
				t.Errorf("database diversi dopo la richiesta:\n%s", strings.Join(d, "\n"))
			}
		})
		if ok {
			identici++
		}
	}
	t.Logf("confronto con la 1.x: %d/%d casi identici", identici, len(casi))
}

// diffDB confronta i dump tabella per tabella.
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

// ---------------------------------------------------------------------------
// Server Node della 1.x
// ---------------------------------------------------------------------------

type node1x struct {
	base   string
	client *http.Client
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
	cmd := exec.CommandContext(ctx, nodeBin, filepath.Join(root, "internal", "api", "usersapi", "testdata", "server1x.js"),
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
		"SESSION_SECRET=confronto-usersapi",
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
