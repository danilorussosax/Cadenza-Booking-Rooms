package monteoreapi_test

import (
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
// compreso) e il contenuto delle tabelle del Monte Ore. Richiede node e
// backend/node_modules.
//
//	CADENZA_CONFRONTO_1X=1 CADENZA_TEST_DATABASE_URL=… go test ./internal/api/monteoreapi -run Confronto1x
const EnvConfronto1x = "CADENZA_CONFRONTO_1X"

type caso struct {
	name, method, path, who string
	body                    any
	// sql, se c'è, gira sui due database prima della richiesta.
	sql string
	// dyn, se c'è, calcola percorso e corpo dal database Go (uguale a quello
	// della 1.x) appena prima della richiesta: id di slot e pattern.
	dyn func(t *testing.T, db *pgxpool.Pool) (string, any)
}

// rotte sono tutte le rotte del pacchetto, per il controllo dei permessi.
var rotte = [][2]string{
	{"GET", "/api/monte-ore/me/threshold"},
	{"GET", "/api/monte-ore/me"},
	{"PUT", "/api/monte-ore/me"},
	{"POST", "/api/monte-ore/me/schedules"},
	{"PATCH", "/api/monte-ore/me/schedules/1"},
	{"DELETE", "/api/monte-ore/me/schedules/1"},
	{"POST", "/api/monte-ore/me/submit"},
	{"GET", "/api/monte-ore/me/calendar"},
	{"POST", "/api/monte-ore/me/regenerate-slots"},
	{"GET", "/api/monte-ore/me/slots"},
	{"POST", "/api/monte-ore/me/slots/1/toggle"},
	{"POST", "/api/monte-ore/me/amendments/add-new-day"},
	{"POST", "/api/monte-ore/me/slots/1/change-time"},
	{"POST", "/api/monte-ore/me/slots/1/change-room"},
	{"POST", "/api/monte-ore/me/slots/1/move-to"},
	{"POST", "/api/monte-ore/me/amendments"},
	{"POST", "/api/monte-ore/me/slots/select"},
	{"GET", "/api/monte-ore/me/amendments"},
	{"GET", "/api/monte-ore/academic-years"},
}

const mo = "/api/monte-ore"

func casiConfronto(c calendario) []caso {
	var casi []caso
	add := func(name, method, path, who string, body any) {
		casi = append(casi, caso{name: name, method: method, path: path, who: who, body: body})
	}
	addSQL := func(name, method, path, who string, body any, sql string) {
		casi = append(casi, caso{name: name, method: method, path: path, who: who, body: body, sql: sql})
	}
	addDyn := func(name, method, who string, dyn func(t *testing.T, db *pgxpool.Pool) (string, any)) {
		casi = append(casi, caso{name: name, method: method, who: who, dyn: dyn})
	}
	// slot è l'id dell'n-esimo slot (per data e ora) dell'utente nell'anno
	// corrente che soddisfa cond.
	slot := func(t *testing.T, db *pgxpool.Pool, user int, cond string, n int) int64 {
		t.Helper()
		return queryInt(t, db, fmt.Sprintf(`SELECT s.id FROM monte_ore_slots s
			JOIN monte_ore_proposals p ON p.id = s."proposalId"
			WHERE p."userId" = $1 AND p."academicYear" = $2 AND %s
			ORDER BY s.date, s."startTime", s.id OFFSET $3 LIMIT 1`, cond), user, c.Cur, n)
	}
	schedule := func(t *testing.T, db *pgxpool.Pool, user, day int, start string) int64 {
		t.Helper()
		return queryInt(t, db, `SELECT s.id FROM monte_ore_schedules s
			JOIN monte_ore_proposals p ON p.id = s."proposalId"
			WHERE p."userId" = $1 AND p."academicYear" = $2 AND s."dayOfWeek" = $3 AND s."startTime" = $4`,
			user, c.Cur, day, start)
	}
	slotPath := func(id int64, action string) string { return fmt.Sprintf("%s/me/slots/%d/%s", mo, id, action) }
	empty := map[string]any{}

	// Permessi: anonimo 401, studente 403, docente in attesa o rifiutato 403
	// con il codice dello stato. GET /academic-years chiede solo il login.
	for _, r := range rotte {
		whos := []string{"", "studente", "pending", "rifiutato"}
		if strings.HasSuffix(r[1], "/academic-years") {
			whos = []string{""}
		}
		for _, who := range whos {
			var body any
			if r[0] != "GET" {
				body = empty
			}
			add(fmt.Sprintf("permessi %s %s %s", cmpOr(who, "anonimo"), r[0], r[1]), r[0], r[1], who, body)
		}
	}

	// Letture.
	for _, who := range []string{"studente", "docente", "admin", "pending", "deroga"} {
		add("anni: "+who, "GET", mo+"/academic-years", who, nil)
	}
	add("anni: scope admin per un docente", "GET", mo+"/academic-years?scope=admin", "docente", nil)
	add("soglia", "GET", mo+"/me/threshold", "docente", nil)
	add("soglia: collaborazione senza ore", "GET", mo+"/me/threshold", "collab", nil)
	add("soglia: deroga", "GET", mo+"/me/threshold", "deroga", nil)
	add("soglia: anno senza impostazioni", "GET", mo+"/me/threshold?academicYear="+c.NoSettings, "docente", nil)
	add("calendario", "GET", mo+"/me/calendar", "docente", nil)
	add("calendario: anno in bozza", "GET", mo+"/me/calendar?academicYear="+c.Next, "docente", nil)
	add("calendario: anno senza impostazioni", "GET", mo+"/me/calendar?year="+c.NoSettings, "docente", nil)
	add("griglia senza proposta", "GET", mo+"/me/slots", "docente", nil)
	add("variazioni senza proposta", "GET", mo+"/me/amendments", "docente", nil)
	add("proposta: anno in bozza", "GET", mo+"/me?academicYear="+c.Next, "docente", nil)
	add("proposta: anno archiviato", "GET", mo+"/me?academicYear=%20"+c.Arch+"%20", "docente", nil)
	add("proposta", "GET", mo+"/me", "docente", nil)
	add("proposta di nuovo", "GET", mo+"/me", "docente", nil)
	add("proposta dell'admin", "GET", mo+"/me", "admin", nil)
	add("proposta: anno senza impostazioni", "GET", mo+"/me?academicYear="+c.NoSettings, "docente", nil)
	add("proposta: anno in year", "GET", mo+"/me?year="+c.Cur, "docente", nil)
	add("proposta: anno ripetuto", "GET", mo+"/me?academicYear="+c.Next+"&academicYear="+c.Arch, "docente", nil)
	add("variazioni della bozza", "GET", mo+"/me/amendments", "docente", nil)

	// Bozza del docente 3.
	add("invio senza pattern", "POST", mo+"/me/submit", "docente", empty)
	add("modifica vuota", "PUT", mo+"/me", "docente", empty)
	add("modifica di note e periodo", "PUT", mo+"/me", "docente", map[string]any{
		"notes": "Nota del docente", "validFrom": ds(c.Start), "validTo": ds(c.End)})
	add("note numeriche", "PUT", mo+"/me", "docente", map[string]any{"notes": 42})
	add("periodo rovesciato", "PUT", mo+"/me", "docente", map[string]any{"validFrom": ds(c.End), "validTo": ds(c.Start)})
	add("modifica con anno nel corpo", "PUT", mo+"/me", "docente", map[string]any{"academicYear": c.Next, "notes": "x"})
	add("pattern senza campi", "POST", mo+"/me/schedules", "docente", empty)
	add("pattern con giorno fuori intervallo", "POST", mo+"/me/schedules", "docente", map[string]any{
		"dayOfWeek": 7, "startTime": "09:00", "endTime": "10:00"})
	add("pattern del lunedì", "POST", mo+"/me/schedules", "docente", map[string]any{
		"dayOfWeek": 1, "startTime": "09:00", "endTime": "11:00", "roomId": 1, "purpose": "Pianoforte", "bookingType": "lezione"})
	add("pattern del mercoledì", "POST", mo+"/me/schedules", "docente", map[string]any{
		"dayOfWeek": "3", "startTime": "14:00:00", "endTime": "15:30", "roomId": "2", "notes": "",
		"excludeDates": []any{ds(c.End) + "T10:00:00Z", 5}})
	addDyn("modifica del pattern", "PATCH", "docente", func(t *testing.T, db *pgxpool.Pool) (string, any) {
		return fmt.Sprintf("%s/me/schedules/%d", mo, schedule(t, db, 3, 1, "09:00")),
			map[string]any{"purpose": nil, "notes": "aula grande"}
	})
	add("modifica di un pattern inesistente", "PATCH", mo+"/me/schedules/999", "docente", empty)
	add("rigenera la griglia", "POST", mo+"/me/regenerate-slots", "docente", empty)
	add("griglia", "GET", mo+"/me/slots", "docente", nil)
	add("proposta con la griglia", "GET", mo+"/me", "docente", nil)
	add("selezione non valida", "POST", mo+"/me/slots/select", "docente", empty)
	add("selezione con giorno non valido", "POST", mo+"/me/slots/select", "docente", map[string]any{
		"dateFrom": ds(c.Start), "dateTo": ds(c.End), "isActive": true, "dayOfWeek": 9})
	add("selezione con periodo rovesciato", "POST", mo+"/me/slots/select", "docente", map[string]any{
		"dateFrom": ds(c.End), "dateTo": ds(c.Start), "isActive": true})
	add("deseleziona i mercoledì", "POST", mo+"/me/slots/select", "docente", map[string]any{
		"dateFrom": ds(c.Start), "dateTo": ds(c.End), "isActive": false, "dayOfWeek": 3})
	add("riseleziona due settimane", "POST", mo+"/me/slots/select", "docente", map[string]any{
		"dateFrom": ds(c.Start), "dateTo": ds(c.Start.AddDate(0, 0, 14)), "isActive": true, "dayOfWeek": nil})
	addDyn("cella bloccata", "POST", "docente", func(t *testing.T, db *pgxpool.Pool) (string, any) {
		return slotPath(slot(t, db, 3, `s."isLocked"`, 0), "toggle"), empty
	})
	addDyn("cella", "POST", "docente", func(t *testing.T, db *pgxpool.Pool) (string, any) {
		return slotPath(slot(t, db, 3, `s."isActive" AND NOT s."isLocked"`, 0), "toggle"),
			map[string]any{"requestKey": 5, "notes": "ignorate in bozza"}
	})
	add("cella inesistente", "POST", mo+"/me/slots/999999/toggle", "docente", empty)
	addDyn("elimina un pattern con date", "DELETE", "docente", func(t *testing.T, db *pgxpool.Pool) (string, any) {
		return fmt.Sprintf("%s/me/schedules/%d", mo, schedule(t, db, 3, 1, "09:00")), empty
	})
	add("pattern oltre il limite giornaliero", "POST", mo+"/me/schedules", "docente", map[string]any{
		"dayOfWeek": 1, "startTime": "11:00", "endTime": "16:00", "roomId": 1})
	add("invio oltre il limite giornaliero", "POST", mo+"/me/submit", "docente", empty)
	addDyn("elimina il pattern di troppo", "DELETE", "docente", func(t *testing.T, db *pgxpool.Pool) (string, any) {
		return fmt.Sprintf("%s/me/schedules/%d", mo, schedule(t, db, 3, 1, "11:00")), map[string]any{"confirmRemoval": "no"}
	})
	addDyn("orario del pattern cambiato", "PATCH", "docente", func(t *testing.T, db *pgxpool.Pool) (string, any) {
		return fmt.Sprintf("%s/me/schedules/%d", mo, schedule(t, db, 3, 1, "09:00")), map[string]any{"startTime": "09:30"}
	})
	add("invio con la griglia da rigenerare", "POST", mo+"/me/submit", "docente", empty)
	addDyn("orario del pattern ripristinato", "PATCH", "docente", func(t *testing.T, db *pgxpool.Pool) (string, any) {
		return fmt.Sprintf("%s/me/schedules/%d", mo, schedule(t, db, 3, 1, "09:30")), map[string]any{"startTime": "09:00"}
	})
	add("rigenera senza conferma", "POST", mo+"/me/regenerate-slots", "docente", map[string]any{"confirmRemoval": "true"})
	add("invio", "POST", mo+"/me/submit", "docente", empty)
	add("modifica dopo l'invio", "PUT", mo+"/me", "docente", empty)
	addDyn("cella dopo l'invio", "POST", "docente", func(t *testing.T, db *pgxpool.Pool) (string, any) {
		return slotPath(slot(t, db, 3, `NOT s."isLocked"`, 0), "toggle"), empty
	})
	add("rigenera dopo l'invio", "POST", mo+"/me/regenerate-slots", "docente", empty)
	add("selezione dopo l'invio", "POST", mo+"/me/slots/select", "docente", map[string]any{
		"dateFrom": ds(c.Start), "dateTo": ds(c.End), "isActive": true})
	add("pattern dopo l'invio", "POST", mo+"/me/schedules", "docente", map[string]any{
		"dayOfWeek": 2, "startTime": "09:00", "endTime": "10:00"})
	add("proposta inviata", "GET", mo+"/me", "docente", nil)
	add("invio di nuovo", "POST", mo+"/me/submit", "docente", empty)

	// Piano della docente 7: compilato, inviato e approvato (via SQL: le
	// prenotazioni generate sono delle rotte admin), poi variazioni.
	add("proposta di Vera", "GET", mo+"/me", "vera", nil)
	add("pattern di Vera: lunedì", "POST", mo+"/me/schedules", "vera", map[string]any{
		"dayOfWeek": 1, "startTime": "10:00", "endTime": "12:00", "roomId": 2})
	add("pattern di Vera: mercoledì", "POST", mo+"/me/schedules", "vera", map[string]any{
		"dayOfWeek": 3, "startTime": "10:00", "endTime": "12:00", "roomId": 1, "bookingType": ""})
	add("griglia di Vera", "POST", mo+"/me/regenerate-slots", "vera", empty)
	add("Vera seleziona tutto", "POST", mo+"/me/slots/select", "vera", map[string]any{
		"dateFrom": ds(c.Start), "dateTo": ds(c.End), "isActive": true, "academicYear": c.Cur})
	addDyn("Vera toglie l'ultimo mercoledì", "POST", "vera", func(t *testing.T, db *pgxpool.Pool) (string, any) {
		return slotPath(queryInt(t, db, `SELECT s.id FROM monte_ore_slots s JOIN monte_ore_proposals p ON p.id = s."proposalId"
			WHERE p."userId" = 7 AND s."dayOfWeek" = 3 AND NOT s."isLocked" ORDER BY s.date DESC LIMIT 1`), "toggle"), empty
	})
	add("invio di Vera", "POST", mo+"/me/submit", "vera", empty)
	addSQL("piano di Vera approvato", "GET", mo+"/me", "vera", nil,
		`UPDATE monte_ore_proposals SET status = 'approved', "approvedAt" = '2026-01-20 10:00:00+00', "approverId" = 1 WHERE "userId" = 7`)
	add("variazioni di Vera prima", "GET", mo+"/me/amendments", "vera", nil)

	add("nuovo giorno senza campi", "POST", mo+"/me/amendments/add-new-day", "vera", empty)
	add("nuovo giorno: data non valida", "POST", mo+"/me/amendments/add-new-day", "vera", map[string]any{
		"date": "22/12/2027", "startTime": "10:00", "endTime": "11:00"})
	add("nuovo giorno: orario non valido", "POST", mo+"/me/amendments/add-new-day", "vera", map[string]any{
		"date": ds(c.Start.AddDate(0, 0, 1)), "startTime": "10", "endTime": "11:00"})
	add("nuovo giorno: orario rovesciato", "POST", mo+"/me/amendments/add-new-day", "vera", map[string]any{
		"date": ds(c.Start.AddDate(0, 0, 1)), "startTime": "11:00", "endTime": "10:00"})
	nuovoGiorno := map[string]any{
		"date": ds(c.Start.AddDate(0, 0, 1)) + "T00:00:00Z", "startTime": "10:00:00", "endTime": "11:30",
		"roomId": "1", "requestKey": "nuovo-giorno-1", "notes": "recupero", "purpose": ""}
	add("nuovo giorno", "POST", mo+"/me/amendments/add-new-day", "vera", nuovoGiorno)
	add("nuovo giorno ripetuto", "POST", mo+"/me/amendments/add-new-day", "vera", nuovoGiorno)
	add("nuovo giorno: chiave riusata", "POST", mo+"/me/amendments/add-new-day", "vera", map[string]any{
		"date": ds(c.Start.AddDate(0, 0, 2)), "startTime": "10:00", "endTime": "11:00", "requestKey": "nuovo-giorno-1"})
	add("nuovo giorno: piano inviato", "POST", mo+"/me/amendments/add-new-day", "docente", map[string]any{
		"date": ds(c.Start.AddDate(0, 0, 1)), "startTime": "10:00", "endTime": "11:00"})
	add("nuovo giorno: senza proposta", "POST", mo+"/me/amendments/add-new-day", "collab", empty)
	add("nuovo giorno: aula vuota e tipo", "POST", mo+"/me/amendments/add-new-day", "vera", map[string]any{
		"date": ds(c.Start.AddDate(0, 0, 4)), "startTime": "15:00", "endTime": "16:00", "roomId": "",
		"bookingType": "prova", "requestKey": 12345678})

	firstMonday := func(n int) func(t *testing.T, db *pgxpool.Pool) int64 {
		return func(t *testing.T, db *pgxpool.Pool) int64 {
			return slot(t, db, 7, `s."dayOfWeek" = 1 AND NOT s."isLocked"`, n)
		}
	}
	wednesday := func(n int) func(t *testing.T, db *pgxpool.Pool) int64 {
		return func(t *testing.T, db *pgxpool.Pool) int64 {
			return slot(t, db, 7, `s."dayOfWeek" = 3 AND NOT s."isLocked" AND s."isActive"`, n)
		}
	}
	inactiveWednesday := func(t *testing.T, db *pgxpool.Pool) int64 {
		return slot(t, db, 7, `s."dayOfWeek" = 3 AND NOT s."isLocked" AND NOT s."isActive"`, 0)
	}
	onSlot := func(name, action, who string, id func(*testing.T, *pgxpool.Pool) int64, body any) {
		addDyn(name, "POST", who, func(t *testing.T, db *pgxpool.Pool) (string, any) {
			return slotPath(id(t, db), action), body
		})
	}
	onSlotDyn := func(name, action, who string, id func(*testing.T, *pgxpool.Pool) int64, body func(*testing.T, *pgxpool.Pool) any) {
		addDyn(name, "POST", who, func(t *testing.T, db *pgxpool.Pool) (string, any) {
			return slotPath(id(t, db), action), body(t, db)
		})
	}
	locked := func(t *testing.T, db *pgxpool.Pool) int64 { return slot(t, db, 7, `s."isLocked"`, 0) }
	docenteSlot := func(t *testing.T, db *pgxpool.Pool) int64 { return slot(t, db, 3, `NOT s."isLocked"`, 0) }

	onSlot("orario senza campi", "change-time", "vera", firstMonday(0), empty)
	onSlot("orario non valido", "change-time", "vera", firstMonday(0), map[string]any{"startTime": "1030"})
	onSlot("orario rovesciato", "change-time", "vera", firstMonday(0), map[string]any{"startTime": "12:30"})
	onSlot("orario di una cella bloccata", "change-time", "vera", locked, map[string]any{"startTime": "10:30"})
	onSlot("orario di una cella altrui", "change-time", "vera", docenteSlot, map[string]any{"startTime": "10:30"})
	onSlot("orario su un piano inviato", "change-time", "docente", docenteSlot, map[string]any{"startTime": "10:30"})
	add("orario di una cella inesistente", "POST", mo+"/me/slots/999999/change-time", "vera", map[string]any{"startTime": "10:30"})
	onSlot("orario", "change-time", "vera", firstMonday(0), map[string]any{"startTime": "10:30", "notes": "visita medica"})
	onSlot("orario di nuovo sulla stessa cella", "change-time", "vera", firstMonday(0), map[string]any{"endTime": "11:30"})

	onSlot("aula non numerica", "change-room", "vera", firstMonday(1), map[string]any{"roomId": "abc"})
	onSlot("aula inesistente", "change-room", "vera", firstMonday(1), map[string]any{"roomId": 999})
	onSlot("aula cancellata", "change-room", "vera", firstMonday(1), map[string]any{"roomId": 3})
	onSlot("aula", "change-room", "vera", firstMonday(1), map[string]any{"roomId": "1", "requestKey": "cambio-aula-1"})

	onSlot("spostamento senza destinazione", "move-to", "vera", wednesday(0), empty)
	onSlotDyn("spostamento sulla stessa cella", "move-to", "vera", wednesday(0), func(t *testing.T, db *pgxpool.Pool) any {
		return map[string]any{"targetSlotId": wednesday(0)(t, db)}
	})
	onSlotDyn("spostamento su una cella altrui", "move-to", "vera", wednesday(0), func(t *testing.T, db *pgxpool.Pool) any {
		return map[string]any{"targetSlotId": docenteSlot(t, db)}
	})
	onSlotDyn("spostamento su una cella bloccata", "move-to", "vera", wednesday(0), func(t *testing.T, db *pgxpool.Pool) any {
		return map[string]any{"targetSlotId": locked(t, db)}
	})
	onSlotDyn("spostamento su una cella attiva", "move-to", "vera", wednesday(0), func(t *testing.T, db *pgxpool.Pool) any {
		return map[string]any{"targetSlotId": strconv.FormatInt(wednesday(1)(t, db), 10)}
	})
	onSlotDyn("spostamento da una cella spenta", "move-to", "vera", inactiveWednesday, func(t *testing.T, db *pgxpool.Pool) any {
		return map[string]any{"targetSlotId": wednesday(1)(t, db)}
	})
	onSlotDyn("spostamento oltre il budget", "move-to", "vera", wednesday(0), func(t *testing.T, db *pgxpool.Pool) any {
		return map[string]any{"targetSlotId": inactiveWednesday(t, db)}
	})
	onSlot("cella oltre il budget", "toggle", "vera", wednesday(1), empty)
	addDyn("variazione libera oltre il budget", "POST", "vera", func(t *testing.T, db *pgxpool.Pool) (string, any) {
		return mo + "/me/amendments", map[string]any{
			"operations": []any{map[string]any{"kind": "toggle_off", "slotId": wednesday(1)(t, db), "payload": map[string]any{}}},
			"requestKey": "libera-0001"}
	})
	add("variazione libera senza chiave", "POST", mo+"/me/amendments", "vera", empty)
	add("variazione libera con chiave numerica", "POST", mo+"/me/amendments", "vera", map[string]any{"requestKey": 12345678, "operations": []any{}})
	add("variazione libera senza proposta", "POST", mo+"/me/amendments", "collab", map[string]any{"requestKey": "libera-0009"})

	// Budget alzato: le richieste valide passano.
	casi = append(casi, caso{name: "spostamento", method: "POST", who: "vera",
		sql: `UPDATE monte_ore_settings SET "maxAmendmentsPerYear" = 10 WHERE id = 1`,
		dyn: func(t *testing.T, db *pgxpool.Pool) (string, any) {
			return slotPath(wednesday(0)(t, db), "move-to"), map[string]any{"targetSlotId": inactiveWednesday(t, db), "requestKey": "sposta-0001"}
		}})
	onSlot("cella del piano approvato", "toggle", "vera", wednesday(1), map[string]any{"notes": "malattia"})
	add("variazione libera con operazioni vuote", "POST", mo+"/me/amendments", "vera", map[string]any{"requestKey": "libera-0003", "operations": []any{}})
	addDyn("variazione libera", "POST", "vera", func(t *testing.T, db *pgxpool.Pool) (string, any) {
		return mo + "/me/amendments", map[string]any{
			"operations": []any{map[string]any{"kind": "change_time", "slotId": firstMonday(2)(t, db),
				"payload": map[string]any{"startTime": "10:00", "endTime": "11:00"}}},
			"notes": 5, "requestKey": "libera-0002"}
	})
	casi = append(casi, caso{name: "variazione da rivalidare", method: "POST", who: "vera",
		sql: `UPDATE monte_ore_proposals SET "requiresRevalidation" = true WHERE "userId" = 7`,
		dyn: func(t *testing.T, db *pgxpool.Pool) (string, any) {
			return slotPath(firstMonday(3)(t, db), "change-time"), map[string]any{"startTime": "10:15"}
		}})
	addSQL("variazioni di Vera", "GET", mo+"/me/amendments", "vera", nil,
		`UPDATE monte_ore_proposals SET "requiresRevalidation" = false WHERE "userId" = 7`)
	add("proposta di Vera con le variazioni", "GET", mo+"/me", "vera", nil)
	add("griglia di Vera", "GET", mo+"/me/slots", "vera", nil)
	add("selezione sul piano approvato", "POST", mo+"/me/slots/select", "vera", map[string]any{
		"dateFrom": ds(c.Start), "dateTo": ds(c.End), "isActive": true})
	add("rigenera sul piano approvato", "POST", mo+"/me/regenerate-slots", "vera", empty)
	add("soglia di Vera", "GET", mo+"/me/threshold", "vera", nil)

	// Modulo spento e riacceso dall'admin.
	add("modulo spento", "PUT", "/api/structure/module-settings", "admin", map[string]any{"moduleMonteOreEnabled": false})
	add("modulo spento: proposta", "GET", mo+"/me", "docente", nil)
	add("modulo spento: anonimo", "GET", mo+"/academic-years", "", nil)
	add("modulo spento: invio anonimo", "POST", mo+"/me/submit", "", empty)
	add("modulo riacceso", "PUT", "/api/structure/module-settings", "admin", map[string]any{"moduleMonteOreEnabled": true})
	add("modulo riacceso: proposta", "GET", mo+"/me", "docente", nil)
	add("anni: admin alla fine", "GET", mo+"/academic-years", "admin", nil)

	// Finestra di invio chiusa: deroga individuale, invio rifiutato.
	addSQL("finestra chiusa: anni del docente", "GET", mo+"/academic-years", "docente", nil,
		`UPDATE monte_ore_settings SET "submissionWindowStart" = '2026-09-01', "submissionWindowEnd" = '2026-09-30' WHERE id = 1`)
	add("finestra chiusa: anni con deroga", "GET", mo+"/academic-years", "deroga", nil)
	add("finestra chiusa: proposta", "GET", mo+"/me", "docente", nil)
	add("finestra chiusa: proposta con deroga", "GET", mo+"/me", "deroga", nil)
	add("finestra chiusa: invio", "POST", mo+"/me/submit", "docente", empty)
	add("finestra chiusa: invio con deroga", "POST", mo+"/me/submit", "deroga", empty)
	// Anno non più attivato per i docenti: l'anno bersaglio è quello del
	// calendario.
	addSQL("anno non attivato: anni del docente", "GET", mo+"/academic-years", "docente", nil,
		`UPDATE monte_ore_settings SET "isActiveForTeachers" = false WHERE id = 1`)
	add("anno non attivato: anni dell'admin", "GET", mo+"/academic-years", "admin", nil)
	add("anno non attivato: soglia", "GET", mo+"/me/threshold", "docente", nil)
	return casi
}

func cmpOr(a, b string) string {
	if a == "" {
		return b
	}
	return a
}

// confrontaRisposta confronta stato, Content-Type e corpo JSON (ordine delle
// chiavi compreso).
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

func TestIntegrazioneConfronto1xRotteDocente(t *testing.T) {
	if os.Getenv(EnvConfronto1x) != "1" {
		t.Skipf("%s non impostata: confronto con la 1.x saltato", EnvConfronto1x)
	}
	c := newCalendario()
	nodeDB := newSeededDB(t, c) // salta senza CADENZA_TEST_DATABASE_URL
	goDB := newSeededDB(t, c)
	node := startNode1x(t, nodeDB)
	g := newGoServer(t, goDB)
	n := normalizer{start: time.Now()}

	if d := diffDB(dumpDB(t, nodeDB, n), dumpDB(t, goDB, n)); len(d) > 0 {
		t.Fatalf("i due database non partono uguali:\n%s", strings.Join(d, "\n"))
	}
	identici := 0
	casi := casiConfronto(c)
	for _, cs := range casi {
		ok := t.Run(cs.name, func(t *testing.T) {
			if cs.sql != "" {
				for _, db := range []*pgxpool.Pool{nodeDB, goDB} {
					if _, err := db.Exec(context.Background(), cs.sql); err != nil {
						t.Fatalf("preparazione: %v", err)
					}
				}
			}
			path, body := cs.path, cs.body
			if cs.dyn != nil {
				path, body = cs.dyn(t, goDB)
			}
			want := doRequest(t, node.client, node.base, cs.method, path, g.token(t, cs.who), body)
			node.idle(t)
			got := g.do(t, cs.method, path, cs.who, body)
			t.Logf("%s %s → %d %.300s", cs.method, path, want.status, want.body)
			confrontaRisposta(t, n, want, got)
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

// ---------------------------------------------------------------------------
// Server Node della 1.x
// ---------------------------------------------------------------------------

type node1x struct {
	base   string
	client *http.Client
}

// idle attende la fine del lavoro che la 1.x fa dopo la risposta (audit,
// promozione della lista d'attesa dopo gli annulli: vedi idle1x.js), prima
// di leggere il database.
func (n *node1x) idle(t *testing.T) {
	t.Helper()
	res, err := n.client.Get(n.base + "/__confronto/idle")
	if err != nil {
		t.Fatalf("idle della 1.x: %v", err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("idle della 1.x: stato %d", res.StatusCode)
	}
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
	cmd := exec.CommandContext(ctx, nodeBin, filepath.Join(root, "internal", "api", "monteoreapi", "testdata", "server1x.js"),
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
		"SESSION_SECRET=confronto-monteoreapi",
		"BCRYPT_COST=4",
		"DISABLE_RATE_LIMIT=true",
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
