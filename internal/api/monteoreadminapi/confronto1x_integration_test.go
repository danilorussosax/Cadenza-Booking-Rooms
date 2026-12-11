package monteoreadminapi_test

import (
	"context"
	"fmt"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// EnvConfronto1x attiva il confronto con la 1.x: il test prepara due
// database PostgreSQL con lo stesso schema e gli stessi dati, avvia l'app
// Express della 1.x sul primo (testdata/server1x.js) e le rotte Go sul
// secondo, poi esegue sulle due versioni la stessa sequenza di richieste e
// confronta, caso per caso, stato HTTP, corpo JSON e il contenuto delle
// tabelle toccate (mail_outbox compresa). Richiede node e
// backend/node_modules.
//
//	CADENZA_CONFRONTO_1X=1 CADENZA_TEST_DATABASE_URL=… go test ./internal/api/monteoreadminapi -run Confronto1x
const EnvConfronto1x = "CADENZA_CONFRONTO_1X"

type caso struct {
	name, method, path, who string
	body                    any
	// sql, se c'è, gira sui due database prima della richiesta.
	sql string
	// unordered: l'ordine delle chiavi degli oggetti della risposta non
	// conta (oggetti appena creati da Sequelize, il cui ordine segue i
	// default del modello).
	unordered bool
	// adatta, se c'è, applica alla risposta della 1.x una differenza voluta.
	adatta func(any) any
	// mails: righe di mail_outbox attese in più dopo il caso (solo per il
	// confronto delle mail; -1 = non controllare).
	mails int
}

// rotte sono tutte le rotte del pacchetto, per il controllo dei permessi.
func rotte(y years) [][2]string {
	ye := url.PathEscape(y.A)
	return [][2]string{
		{"GET", "/api/admin/monte-ore"}, {"GET", "/api/admin/monte-ore/1"},
		{"POST", "/api/admin/monte-ore/1/schedules"}, {"PATCH", "/api/admin/monte-ore/1/schedules/1"},
		{"DELETE", "/api/admin/monte-ore/1/schedules/1"}, {"GET", "/api/admin/monte-ore/1/preview"},
		{"POST", "/api/admin/monte-ore/1/preview"}, {"POST", "/api/admin/monte-ore/1/approve"},
		{"POST", "/api/admin/monte-ore/1/reject"}, {"POST", "/api/admin/monte-ore/1/generate"},
		{"POST", "/api/admin/monte-ore/1/unlock"}, {"POST", "/api/admin/monte-ore/1/revert-to-draft"},
		{"GET", "/api/admin/monte-ore/1/amendments"}, {"POST", "/api/admin/monte-ore/1/revalidate"},
		{"POST", "/api/admin/monte-ore/1/amendments/1/approve"}, {"POST", "/api/admin/monte-ore/1/amendments/1/reject"},
		{"GET", "/api/admin/monte-ore/amendments"}, {"GET", "/api/admin/monte-ore/amendments/pending/count"},
		{"GET", "/api/admin/monte-ore/settings/list"}, {"GET", "/api/admin/monte-ore/settings"},
		{"PUT", "/api/admin/monte-ore/settings"}, {"GET", "/api/admin/monte-ore/suspensions"},
		{"POST", "/api/admin/monte-ore/suspensions"}, {"PATCH", "/api/admin/monte-ore/suspensions/1"},
		{"DELETE", "/api/admin/monte-ore/suspensions/1"}, {"GET", "/api/admin/monte-ore/exam-sessions"},
		{"POST", "/api/admin/monte-ore/exam-sessions"}, {"PATCH", "/api/admin/monte-ore/exam-sessions/2"},
		{"DELETE", "/api/admin/monte-ore/exam-sessions/2"}, {"POST", "/api/admin/monte-ore/academic-years/preview"},
		{"POST", "/api/admin/monte-ore/academic-years"}, {"POST", "/api/admin/monte-ore/academic-years/" + ye + "/status"},
		{"POST", "/api/admin/monte-ore/academic-years/" + ye + "/activate-for-teachers"},
	}
}

type casiBuilder struct {
	list []caso
}

func (b *casiBuilder) add(name, method, path string, body any) *caso {
	b.list = append(b.list, caso{name: name, method: method, path: path, who: "admin", body: body, mails: -1})
	return &b.list[len(b.list)-1]
}

// casiFlusso è il flusso completo del coordinatore sull'anno A: pattern,
// anteprima, approvazione con conflitto e con aula riassegnata, rifiuto,
// variazioni (approvata, rifiutata con modello personalizzato, modificata,
// rettifica), calendario con conferma d'impatto (sospensioni, sessioni
// d'esame, impostazioni), anni accademici, sblocco e generazione degli anni
// senza calendario.
func casiFlusso(y years) []caso {
	b := &casiBuilder{}
	add := b.add
	a := url.QueryEscape(y.A)
	day := func(week, dow int) string { return ds(y.AStart.AddDate(0, 0, 7*(week-1)+dow-1)) }

	// Letture iniziali.
	add("lista", "GET", "/api/admin/monte-ore", nil)
	add("lista filtrata", "GET", "/api/admin/monte-ore?status=submitted&academicYear="+a, nil)
	add("lista per docente", "GET", "/api/admin/monte-ore?userId=4", nil)
	add("lista paginata", "GET", "/api/admin/monte-ore?limit=2&offset=1", nil)
	add("dettaglio", "GET", "/api/admin/monte-ore/1", nil)
	add("dettaglio inesistente", "GET", "/api/admin/monte-ore/999", nil)

	// Pattern: la modifica rigenera la griglia degli anni con calendario.
	add("pattern invariato", "PATCH", "/api/admin/monte-ore/1/schedules/1", map[string]any{})
	add("pattern modificato", "PATCH", "/api/admin/monte-ore/2/schedules/3", map[string]any{"purpose": "Musica da camera", "notes": ""})
	add("pattern inesistente", "PATCH", "/api/admin/monte-ore/1/schedules/99", map[string]any{})
	add("pattern di un'altra proposta", "PATCH", "/api/admin/monte-ore/1/schedules/3", map[string]any{})
	add("pattern senza orari", "POST", "/api/admin/monte-ore/2/schedules", map[string]any{"dayOfWeek": 5})
	add("pattern nuovo", "POST", "/api/admin/monte-ore/2/schedules", map[string]any{
		"dayOfWeek": 5, "startTime": "09:00:00", "endTime": "10:00", "roomId": 2, "excludeDates": []any{day(3, 5)},
	}).unordered = true
	add("pattern eliminato", "DELETE", "/api/admin/monte-ore/2/schedules/101", map[string]any{})
	add("pattern di una proposta inesistente", "POST", "/api/admin/monte-ore/999/schedules", map[string]any{})
	c := add("dettaglio dopo i pattern", "GET", "/api/admin/monte-ore/2", nil)
	// Il docente seleziona tutte le date libere (passo dei docenti, qui via SQL).
	c.sql = `UPDATE monte_ore_slots SET "isActive" = true, "originalActive" = true, "updatedAt" = '2026-01-20 10:00:00+00'
	         WHERE "proposalId" IN (1, 2) AND "isLocked" = false`

	// Anteprima e approvazione.
	add("anteprima", "GET", "/api/admin/monte-ore/1/preview", nil)
	add("anteprima con aule", "POST", "/api/admin/monte-ore/1/preview", map[string]any{"assignments": []any{map[string]any{"slotId": 4, "roomId": 2}}})
	add("anteprima con assegnazione non valida", "POST", "/api/admin/monte-ore/1/preview", map[string]any{"assignments": []any{map[string]any{"slotId": 999, "roomId": 1}}})
	add("approva con conflitto", "POST", "/api/admin/monte-ore/1/approve", map[string]any{})
	add("approva con aula riassegnata", "POST", "/api/admin/monte-ore/1/approve", map[string]any{"assignments": []any{map[string]any{"slotId": 4, "roomId": 2}}})
	add("approva senza aula", "POST", "/api/admin/monte-ore/2/approve", map[string]any{})
	add("approva già generata", "POST", "/api/admin/monte-ore/1/approve", map[string]any{})
	add("rifiuta", "POST", "/api/admin/monte-ore/2/reject", map[string]any{"reason": "Orari da rivedere"})
	add("rifiuta di nuovo", "POST", "/api/admin/monte-ore/2/reject", map[string]any{})
	add("bozza di una generata", "POST", "/api/admin/monte-ore/1/revert-to-draft", map[string]any{})
	add("bozza di una bozza", "POST", "/api/admin/monte-ore/3/revert-to-draft", map[string]any{"reason": "x"})
	add("pattern di una generata", "PATCH", "/api/admin/monte-ore/1/schedules/1", map[string]any{})
	add("dettaglio generata", "GET", "/api/admin/monte-ore/1", nil)

	// Variazioni del docente (inserite come le crea la rotta docente).
	c = add("inbox", "GET", "/api/admin/monte-ore/amendments", nil)
	c.sql = `INSERT INTO monte_ore_amendments (id, "proposalId", "requesterId", "slotId", kind, operations, payload, status,
	           "requestNotes", "createdAt", "updatedAt") VALUES
	         (1, 1, 3, 2, 'toggle_off', '[{"kind":"toggle_off","slotId":2,"payload":{}}]', '{}', 'pending', 'Concerto', '2026-01-21 10:00:00+00', '2026-01-21 10:00:00+00'),
	         (2, 1, 3, 3, 'toggle_off', '[{"kind":"toggle_off","slotId":3,"payload":{}}]', '{}', 'pending', NULL, '2026-01-22 10:00:00+00', '2026-01-22 10:00:00+00'),
	         (3, 1, 3, 5, 'toggle_off', '[{"kind":"toggle_off","slotId":5,"payload":{}}]', '{}', 'pending', NULL, '2026-01-23 10:00:00+00', '2026-01-23 10:00:00+00');
	         SELECT setval('monte_ore_amendments_id_seq', 100)`
	add("inbox in attesa", "GET", "/api/admin/monte-ore/amendments?status=pending&proposalId=1", nil)
	add("inbox di un'altra proposta", "GET", "/api/admin/monte-ore/amendments?proposalId=2", nil)
	add("in attesa", "GET", "/api/admin/monte-ore/amendments/pending/count", nil)
	add("variazioni della proposta", "GET", "/api/admin/monte-ore/1/amendments", nil)
	c = add("approva variazione", "POST", "/api/admin/monte-ore/1/amendments/1/approve", map[string]any{})
	c.mails = 1
	add("rifiuta variazione senza motivo", "POST", "/api/admin/monte-ore/1/amendments/2/reject", map[string]any{"reason": "   "})
	c = add("rifiuta variazione con modello personalizzato", "POST", "/api/admin/monte-ore/1/amendments/2/reject", map[string]any{"reason": `Non motivata <b>"davvero"</b>`})
	c.sql = `INSERT INTO mail_templates (kind, subject, "bodyHtml", "isEnabled", "createdAt", "updatedAt")
	         VALUES ('monte_ore_rejected', '{{institute.name}} · {{academicYear}} · {{outcome}} · {{firstName}}',
	                 '<p>{{firstName}}|{{reason}}|{{!reason}}|{{before}}|{{after}}|{{hours}}|{{remaining}}|{{url}}|{{baseUrl}}|{{institute.copyright}}|{{now.date}}|{{manca}}</p>{{#if reason}}<i>motivato</i>{{/if}}',
	                 true, now(), now()),
	                ('monte_ore_modified', 'mai', 'mai', false, now(), now())`
	c.mails = 1
	c = add("approva variazione modificata", "POST", "/api/admin/monte-ore/1/amendments/3/approve", map[string]any{
		"operations": []any{map[string]any{"kind": "toggle_off", "slotId": 6, "payload": map[string]any{}}},
		"reason":     "Meglio l'ultima settimana",
	})
	c.mails = 1
	add("variazione già decisa", "POST", "/api/admin/monte-ore/1/amendments/1/approve", map[string]any{})
	add("variazione inesistente", "POST", "/api/admin/monte-ore/1/amendments/99/reject", map[string]any{"reason": "x"})
	add("rettifica senza motivo", "POST", "/api/admin/monte-ore/1/revalidate", map[string]any{
		"operations": []any{map[string]any{"kind": "toggle_on", "slotId": 2, "payload": map[string]any{}}},
	})
	c = add("rettifica", "POST", "/api/admin/monte-ore/1/revalidate", map[string]any{
		"operations": []any{map[string]any{"kind": "toggle_on", "slotId": 2, "payload": map[string]any{}}},
		"reason":     "Recupero della lezione",
	})
	c.unordered, c.mails = true, 1
	add("inbox dopo le decisioni", "GET", "/api/admin/monte-ore/amendments", nil)
	add("variazioni dopo le decisioni", "GET", "/api/admin/monte-ore/1/amendments", nil)

	// Sospensioni con conferma d'impatto.
	mon5, tue5 := day(5, 1), day(5, 2)
	add("sospensioni", "GET", "/api/admin/monte-ore/suspensions?academicYear="+a, nil)
	add("sospensioni dell'anno corrente", "GET", "/api/admin/monte-ore/suspensions", nil)
	add("sospensione senza nome", "POST", "/api/admin/monte-ore/suspensions", map[string]any{"academicYear": y.A, "dateFrom": mon5, "dateTo": mon5})
	add("sospensione con impatto", "POST", "/api/admin/monte-ore/suspensions", map[string]any{
		"academicYear": y.A, "name": "Chiusura", "dateFrom": mon5, "dateTo": mon5, "kind": "boh",
	})
	c = add("sospensione confermata", "POST", "/api/admin/monte-ore/suspensions", map[string]any{
		"academicYear": y.A, "name": "Chiusura", "dateFrom": mon5, "dateTo": mon5, "kind": "full_week",
		"notes": 12, "confirmImpact": true, "applyToAllBookings": true,
	})
	c.unordered, c.mails = true, 1
	add("sospensione duplicata", "POST", "/api/admin/monte-ore/suspensions", map[string]any{
		"year": y.A, "name": "  chiusura ", "dateFrom": mon5, "dateTo": mon5,
	})
	add("modifica sospensione con impatto", "PATCH", "/api/admin/monte-ore/suspensions/102", map[string]any{
		"name": "Chiusura straordinaria", "dateTo": tue5,
	})
	c = add("modifica sospensione confermata", "PATCH", "/api/admin/monte-ore/suspensions/102", map[string]any{
		"name": "Chiusura straordinaria", "dateTo": tue5, "notes": "", "confirmImpact": true,
	})
	c.mails = 1
	add("modifica sospensione invariata", "PATCH", "/api/admin/monte-ore/suspensions/1", map[string]any{"name": "Ponte"})
	add("modifica sospensione inesistente", "PATCH", "/api/admin/monte-ore/suspensions/999", map[string]any{})
	add("elimina sospensione", "DELETE", "/api/admin/monte-ore/suspensions/102", map[string]any{})
	add("elimina sospensione inesistente", "DELETE", "/api/admin/monte-ore/suspensions/999", map[string]any{})
	add("dettaglio dopo il calendario", "GET", "/api/admin/monte-ore/1", nil)

	// Sessioni d'esame.
	sat3 := day(3, 6)
	add("sessioni", "GET", "/api/admin/monte-ore/exam-sessions?academicYear="+a, nil)
	add("sessione senza date", "POST", "/api/admin/monte-ore/exam-sessions", map[string]any{"academicYear": y.A, "name": "Esami"})
	add("sessione", "POST", "/api/admin/monte-ore/exam-sessions", map[string]any{
		"academicYear": y.A, "name": "Esami estivi", "dateFrom": sat3, "dateTo": sat3, "kind": "full_week", "notes": "Aula magna",
	}).unordered = true
	add("sessione duplicata", "POST", "/api/admin/monte-ore/exam-sessions", map[string]any{
		"academicYear": y.A, "name": "ESAMI ESTIVI", "dateFrom": sat3, "dateTo": sat3,
	})
	add("modifica sessione", "PATCH", "/api/admin/monte-ore/exam-sessions/103", map[string]any{"name": "Esami di luglio", "kind": "full_week", "notes": nil})
	add("modifica sessione non d'esame", "PATCH", "/api/admin/monte-ore/exam-sessions/1", map[string]any{})
	add("sessioni dopo", "GET", "/api/admin/monte-ore/exam-sessions?year="+a, nil)
	add("elimina sessione", "DELETE", "/api/admin/monte-ore/exam-sessions/103", map[string]any{})
	add("elimina sessione non d'esame", "DELETE", "/api/admin/monte-ore/exam-sessions/1", map[string]any{})

	// Impostazioni.
	add("impostazioni dell'anno corrente", "GET", "/api/admin/monte-ore/settings", nil)
	add("impostazioni di A", "GET", "/api/admin/monte-ore/settings?academicYear="+a, nil)
	add("impostazioni di un anno non valido", "GET", "/api/admin/monte-ore/settings?academicYear=2026-2027", nil)
	add("impostazioni di un anno mancante", "GET", "/api/admin/monte-ore/settings?academicYear="+url.QueryEscape(y.New), nil)
	add("elenco impostazioni", "GET", "/api/admin/monte-ore/settings/list", nil)
	add("elenco impostazioni di A", "GET", "/api/admin/monte-ore/settings/list?academicYear="+a, nil)
	add("soglia aggiornata", "PUT", "/api/admin/monte-ore/settings", map[string]any{"academicYear": y.A, "minRequiredHours": "12", "maxAmendmentsPerYear": 4})
	add("impostazioni invariate", "PUT", "/api/admin/monte-ore/settings", map[string]any{"academicYear": y.A, "minRequiredHours": 12})
	add("ore al giorno fuori intervallo", "PUT", "/api/admin/monte-ore/settings", map[string]any{"academicYear": y.A, "maxHoursPerDay": 30})
	add("pausa incompleta", "PUT", "/api/admin/monte-ore/settings", map[string]any{"academicYear": y.A, "dailyBreakAfterHours": 3})
	add("modifiche negative", "PUT", "/api/admin/monte-ore/settings", map[string]any{"academicYear": y.A, "maxAmendmentsPerYear": -1.5})
	add("data non valida", "PUT", "/api/admin/monte-ore/settings", map[string]any{"academicYear": y.A, "lessonsStartDate": "2027-13-01"})
	add("soglia non numerica", "PUT", "/api/admin/monte-ore/settings", map[string]any{"academicYear": y.A, "minRequiredHours": "tante"})
	add("impostazioni di un anno archiviato", "PUT", "/api/admin/monte-ore/settings", map[string]any{"academicYear": y.Arch, "minRequiredHours": 1})
	add("pausa completa", "PUT", "/api/admin/monte-ore/settings", map[string]any{
		"academicYear": y.A, "maxHoursPerDay": "8", "dailyBreakAfterHours": 4, "dailyBreakMinutes": "30.7",
	})
	end5 := ds(y.AStart.AddDate(0, 0, 33))
	add("lezioni accorciate con impatto", "PUT", "/api/admin/monte-ore/settings", map[string]any{"academicYear": y.A, "lessonsEndDate": end5})
	c = add("lezioni accorciate", "PUT", "/api/admin/monte-ore/settings", map[string]any{"academicYear": y.A, "lessonsEndDate": end5, "confirmImpact": true})
	c.mails = 2 // due piani toccati
	add("anno creato dalle impostazioni", "PUT", "/api/admin/monte-ore/settings?academicYear="+url.QueryEscape(y.New), map[string]any{
		"minRequiredHours": 200, "submissionWindowEnd": nil,
	})
	add("anno creato dalle impostazioni, date valide", "PUT", "/api/admin/monte-ore/settings?academicYear="+url.QueryEscape(y.New), map[string]any{
		"minRequiredHours": 200, "maxHoursPerDay": "",
	}).unordered = true

	// Anni accademici.
	yp := func(v string) string { return "/api/admin/monte-ore/academic-years/" + url.PathEscape(v) }
	add("anteprima anno", "POST", "/api/admin/monte-ore/academic-years/preview", map[string]any{"academicYear": y.New2})
	add("anteprima anno dal precedente", "POST", "/api/admin/monte-ore/academic-years/preview", map[string]any{
		"academicYear": y.New2, "mode": "from_previous", "previousYear": y.A, "copyRules": true, "copyCustom": true,
		"copyExamSessions": false, "settings": map[string]any{"maxAmendmentsPerYear": "5", "notAField": 1},
	})
	add("anteprima anno dal precedente senza copie", "POST", "/api/admin/monte-ore/academic-years/preview", map[string]any{
		"academicYear": y.New2, "mode": "from_previous", "previousYear": y.A, "copyRules": false, "copyCalendar": false,
		"copyCustom": false, "copyExamSessions": false,
	})
	add("anteprima anno non valido", "POST", "/api/admin/monte-ore/academic-years/preview", map[string]any{"academicYear": "2027/2029"})
	add("anteprima senza anno", "POST", "/api/admin/monte-ore/academic-years/preview", map[string]any{})
	add("anteprima origine non valida", "POST", "/api/admin/monte-ore/academic-years/preview", map[string]any{"academicYear": y.New2, "mode": "copia"})
	add("anteprima opzioni non booleane", "POST", "/api/admin/monte-ore/academic-years/preview", map[string]any{"academicYear": y.New2, "copyRules": "si"})
	add("anteprima impostazioni non valide", "POST", "/api/admin/monte-ore/academic-years/preview", map[string]any{"academicYear": y.New2, "settings": []any{}})
	add("anteprima sorgente successiva", "POST", "/api/admin/monte-ore/academic-years/preview", map[string]any{
		"academicYear": y.A, "mode": "from_previous", "previousYear": y.New2,
	})
	add("anteprima sorgente mancante", "POST", "/api/admin/monte-ore/academic-years/preview", map[string]any{
		"academicYear": y.New2, "mode": "from_previous", "previousYear": ay(y.c - 5),
	})
	add("anteprima date fuori anno", "POST", "/api/admin/monte-ore/academic-years/preview", map[string]any{
		"academicYear": y.New2, "settings": map[string]any{"lessonsStartDate": "2020-01-01"},
	})
	add("anteprima validatori del modello", "POST", "/api/admin/monte-ore/academic-years/preview", map[string]any{
		"academicYear": y.New2, "settings": map[string]any{"maxHoursPerDay": 30, "maxAmendmentsPerYear": "x", "dailyBreakMinutes": 0},
	})
	add("anteprima sospensione fuori anno", "POST", "/api/admin/monte-ore/academic-years/preview", map[string]any{
		"academicYear": y.New2, "mode": "from_previous", "previousYear": y.A,
		"settings": map[string]any{"submissionWindowStart": "2020-01-01"},
	})
	add("crea anno", "POST", "/api/admin/monte-ore/academic-years", map[string]any{
		"academicYear": y.New2, "publish": true, "mode": "from_previous", "previousYear": y.A, "copyExamSessions": true,
	}).unordered = true
	add("crea anno esistente", "POST", "/api/admin/monte-ore/academic-years", map[string]any{"academicYear": y.New2})
	add("riallinea anno", "POST", "/api/admin/monte-ore/academic-years", map[string]any{
		"academicYear": y.New2, "overwrite": true, "settings": map[string]any{"minRequiredHours": 100},
	})
	add("crea anno non valido", "POST", "/api/admin/monte-ore/academic-years", map[string]any{"academicYear": 2030})
	add("crea anno archiviato", "POST", "/api/admin/monte-ore/academic-years", map[string]any{"academicYear": y.Arch, "overwrite": true})
	add("stato non valido", "POST", yp(y.Draft)+"/status", map[string]any{"status": "draft"})
	add("stato di un anno non valido", "POST", yp("2030")+"/status", map[string]any{"status": "published"})
	add("stato di un anno mancante", "POST", yp(ay(y.c+9))+"/status", map[string]any{"status": "published"})
	add("pubblica", "POST", yp(y.Draft)+"/status", map[string]any{"status": "published"})
	add("pubblica di nuovo", "POST", yp(y.Draft)+"/status", map[string]any{"status": "published"})
	add("archivia un anno futuro", "POST", yp(y.A)+"/status", map[string]any{"status": "archived"})
	add("archivia", "POST", yp(y.Past)+"/status", map[string]any{"status": "archived"})
	add("attiva un anno non valido", "POST", yp("2030-2031")+"/activate-for-teachers", map[string]any{})
	add("attiva un anno mancante", "POST", yp(ay(y.c+9))+"/activate-for-teachers", map[string]any{})
	add("attiva un anno archiviato", "POST", yp(y.Arch)+"/activate-for-teachers", map[string]any{})
	add("attiva", "POST", yp(y.A)+"/activate-for-teachers", map[string]any{})
	// Riattivare l'anno già attivo: nella 1.x lo disattiva (difetto), nella
	// 2.0 resta attivo. Verificato in TestIntegrazioneRiattivazioneAnno.
	add("attiva un altro anno", "POST", yp(y.Cur)+"/activate-for-teachers", map[string]any{"active": "no"})
	add("disattiva", "POST", yp(y.Cur)+"/activate-for-teachers", map[string]any{"active": false})
	add("disattiva un anno non attivo", "POST", yp(y.A)+"/activate-for-teachers", map[string]any{"active": false})
	add("elenco impostazioni finale", "GET", "/api/admin/monte-ore/settings/list", nil)

	// Anno archiviato: rejectArchivedYear.
	add("approva in un anno archiviato", "POST", "/api/admin/monte-ore/1000/approve", map[string]any{})
	add("pattern in un anno archiviato", "PATCH", "/api/admin/monte-ore/1000/schedules/1", map[string]any{})
	add("anteprima in un anno archiviato", "GET", "/api/admin/monte-ore/1000/preview", nil)

	// Sblocco e generazione.
	add("sblocca", "POST", "/api/admin/monte-ore/1/unlock", map[string]any{})
	add("sblocca di nuovo", "POST", "/api/admin/monte-ore/1/unlock", map[string]any{})
	add("sblocca inesistente", "POST", "/api/admin/monte-ore/999/unlock", map[string]any{})
	add("genera da approvata", "POST", "/api/admin/monte-ore/1/generate", map[string]any{})
	add("genera di nuovo", "POST", "/api/admin/monte-ore/1/generate", map[string]any{})
	add("bozza", "POST", "/api/admin/monte-ore/3/reject", map[string]any{"reason": "x"})
	add("genera senza calendario", "POST", "/api/admin/monte-ore/2000/generate", map[string]any{})
	add("rigenera senza calendario", "POST", "/api/admin/monte-ore/2000/generate", map[string]any{"includePast": true})
	add("genera senza calendario non approvata", "POST", "/api/admin/monte-ore/2001/generate", map[string]any{})
	add("genera inesistente", "POST", "/api/admin/monte-ore/999/generate", map[string]any{})
	add("sblocca senza calendario", "POST", "/api/admin/monte-ore/2000/unlock", map[string]any{})
	add("riporta in bozza", "POST", "/api/admin/monte-ore/2000/revert-to-draft", map[string]any{"reason": "  Rivedere  "})
	add("lista finale", "GET", "/api/admin/monte-ore?limit=500", nil)
	add("inbox finale", "GET", "/api/admin/monte-ore/amendments", nil)
	add("in attesa finale", "GET", "/api/admin/monte-ore/amendments/pending/count", nil)
	return b.list
}

func casiConfronto(y years) []caso {
	var casi []caso
	for _, r := range rotte(y) {
		for _, who := range []string{"", "studente", "docente"} {
			var body any = map[string]any{}
			if r[0] == "GET" {
				body = nil
			}
			casi = append(casi, caso{name: fmt.Sprintf("permessi %s %s %s", who, r[0], r[1]), method: r[0], path: r[1], who: who, body: body, mails: -1})
		}
	}
	return append(casi, casiFlusso(y)...)
}

// confrontaRisposta confronta stato, Content-Type, header di paginazione e
// corpo JSON (ordine delle chiavi compreso, salvo unordered).
func confrontaRisposta(t *testing.T, n normalizer, c caso, want, got response, refsA, refsB map[string]string) {
	t.Helper()
	if got.status != want.status {
		t.Fatalf("stato: 1.x %d, 2.0 %d\n1.x %s\n2.0 %s", want.status, got.status, want.body, got.body)
	}
	wantMT, _, _ := mime.ParseMediaType(want.header.Get("Content-Type"))
	gotMT, _, _ := mime.ParseMediaType(got.header.Get("Content-Type"))
	if wantMT != gotMT {
		t.Errorf("Content-Type: 1.x %q, 2.0 %q", want.header.Get("Content-Type"), got.header.Get("Content-Type"))
	}
	for _, h := range []string{"X-Total-Count", "X-Limit", "X-Offset", "Access-Control-Expose-Headers"} {
		if a, b := want.header.Get(h), got.header.Get(h); a != b {
			t.Errorf("header %s: 1.x %q, 2.0 %q", h, a, b)
		}
	}
	a, err := decodeOrdered(want.body)
	if err != nil {
		t.Fatalf("1.x: corpo non JSON: %v\n%s", err, want.body)
	}
	b, err := decodeOrdered(got.body)
	if err != nil {
		t.Fatalf("2.0: corpo non JSON: %v\n%s", err, got.body)
	}
	a = sortSchedules(remapBookings(n.value(a), refsA))
	if os.Getenv("CADENZA_CONFRONTO_LOG") == "1" {
		t.Logf("%d %s", got.status, show(b))
	}
	b = sortSchedules(remapBookings(b, refsB))
	if c.adatta != nil {
		a = c.adatta(a)
	}
	if d := diffJSON("", a, n.value(b), !c.unordered); len(d) > 0 {
		t.Errorf("%d differenze nel corpo (1.x → 2.0):\n%s\n1.x %s\n2.0 %s", len(d), strings.Join(d, "\n"), want.body, got.body)
	}
}

// sortSchedules ordina per id i pattern e gli slot delle proposte: la 1.x
// li include senza ORDER BY, quindi nell'ordine fisico delle righe, che dopo
// gli UPDATE cambia da un'esecuzione all'altra; la 2.0 li ordina. Il frontend
// non dipende dall'ordine (ordina i pattern, raggruppa gli slot per data).
func sortSchedules(v any) any {
	switch x := v.(type) {
	case *object:
		for k, val := range x.vals {
			x.vals[k] = sortSchedules(val)
		}
		id := func(e any) string {
			if o, ok := e.(*object); ok {
				return fmt.Sprintf("%012v", o.vals["id"])
			}
			return ""
		}
		for _, key := range []string{"schedules", "slots"} {
			if list, ok := x.vals[key].([]any); ok {
				sort.SliceStable(list, func(i, j int) bool { return id(list[i]) < id(list[j]) })
			}
		}
	case []any:
		for i := range x {
			x[i] = sortSchedules(x[i])
		}
	}
	return v
}

// runConfronto esegue i casi sulle due versioni.
func runConfronto(t *testing.T, casi []caso, checkMails bool) {
	y := newYears()
	hash := passwordHash(t)
	nodeDB := newSeededDB(t, y, hash) // salta senza CADENZA_TEST_DATABASE_URL
	goDB := newSeededDB(t, y, hash)
	node := startNode1x(t, nodeDB)
	g := newGoServer(t, goDB, nil)
	n := normalizer{start: time.Now()}

	if d := diffDB(dumpDB(t, nodeDB, n), dumpDB(t, goDB, n)); len(d) > 0 {
		t.Fatalf("i due database non partono uguali:\n%s", strings.Join(d, "\n"))
	}
	identici, mails := 0, 0
	for _, c := range casi {
		ok := t.Run(c.name, func(t *testing.T) {
			if c.sql != "" {
				for _, db := range []*pgxpool.Pool{nodeDB, goDB} {
					if _, err := db.Exec(context.Background(), c.sql); err != nil {
						t.Fatalf("preparazione: %v", err)
					}
				}
			}
			before := len(mailRows(t, goDB, n))
			want := doRequest(t, node.client, node.base, c.method, c.path, g.token(t, c.who), c.body)
			node.idle(t)
			got := g.do(t, c.method, c.path, c.who, c.body)
			confrontaRisposta(t, n, c, want, got, bookingRefs(t, nodeDB), bookingRefs(t, goDB))
			nd, gd := dumpDB(t, nodeDB, n), dumpDB(t, goDB, n)
			if checkMails {
				if d := diffJSON("mail_outbox", nd["mail_outbox"], gd["mail_outbox"], true); len(d) > 0 {
					t.Errorf("mail_outbox diverse:\n%s", strings.Join(d, "\n"))
				}
				if added := len(gd["mail_outbox"]) - before; c.mails >= 0 && added != c.mails {
					t.Errorf("mail accodate: %d, attese %d", added, c.mails)
				}
				return
			}
			if d := diffDB(nd, gd); len(d) > 0 {
				t.Errorf("database diversi dopo la richiesta:\n%s", strings.Join(d, "\n"))
			}
		})
		if ok {
			identici++
		}
		if c.mails > 0 {
			mails += c.mails
		}
	}
	if checkMails {
		if os.Getenv("CADENZA_CONFRONTO_LOG") == "1" {
			for _, m := range mailRows(t, goDB, n) {
				t.Logf("mail: %s", show(m))
			}
		}
		t.Logf("confronto delle mail con la 1.x: %d/%d casi identici, %d mail del Monte Ore attese", identici, len(casi), mails)
		return
	}
	t.Logf("confronto con la 1.x: %d/%d casi identici", identici, len(casi))
}

func TestIntegrazioneConfronto1xRotteAdmin(t *testing.T) {
	if os.Getenv(EnvConfronto1x) != "1" {
		t.Skipf("%s non impostata: confronto con la 1.x saltato", EnvConfronto1x)
	}
	runConfronto(t, casiConfronto(newYears()), false)
}

// TestIntegrazioneConfronto1xMailMonteOre confronta le righe di mail_outbox
// scritte dalle due versioni nel flusso del coordinatore: decisioni sulle
// variazioni (modello predefinito, personalizzato, disabilitato), rettifica
// amministrativa e mail del calendario (sospensioni e impostazioni con
// conferma d'impatto).
func TestIntegrazioneConfronto1xMailMonteOre(t *testing.T) {
	if os.Getenv(EnvConfronto1x) != "1" {
		t.Skipf("%s non impostata: confronto con la 1.x saltato", EnvConfronto1x)
	}
	runConfronto(t, casiFlusso(newYears()), true)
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
	cmd := exec.CommandContext(ctx, nodeBin, filepath.Join(root, "internal", "api", "monteoreadminapi", "testdata", "server1x.js"),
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
		"SESSION_SECRET=confronto-monteoreadmin",
		"BCRYPT_COST=4",
		"DISABLE_RATE_LIMIT=true",
		"FRONTEND_URL="+frontendURL,
		"TZ=Europe/Rome",
		"INSTITUTION_TZ=Europe/Rome",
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

	nd := &node1x{base: fmt.Sprintf("http://127.0.0.1:%d", port), client: &http.Client{Timeout: 60 * time.Second}}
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
