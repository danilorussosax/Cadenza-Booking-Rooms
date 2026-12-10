package loansapi_test

import (
	"net/http"
	"os"
	"testing"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit/confronto"
)

// TestIntegrazioneConfronto1xPrestiti confronta strumenti, prestiti, quote
// e regole con la 1.x vera (backend/app.js su PostgreSQL, stesso seed):
// anonimo, studente, docente e admin, letture e scritture, risposte
// (stato, Content-Type, header di paginazione, corpo JSON o CSV), stato
// del database e righe di mail_outbox dopo ogni richiesta.
//
//	CADENZA_CONFRONTO_1X=1 CADENZA_TEST_DATABASE_URL=… go test ./internal/api/loansapi -run Confronto1x
func TestIntegrazioneConfronto1xPrestiti(t *testing.T) {
	if os.Getenv(confronto.Env) != "1" {
		t.Skipf("%s non impostata: confronto con la 1.x saltato", confronto.Env)
	}
	g := newGiorni()
	seed := seedSQL(g)
	goSrv := newGoServer(t, newSeededDB(t, seed), nil)
	node := confronto.StartNode1x(t, seed)
	nodeV := &versione{name: "1.x", client: node.Client, base: node.Base, pool: node.Pool}
	goV := &versione{name: "2.0", client: goSrv.srv.Client(), base: goSrv.srv.URL, pool: goSrv.pool}

	A, S, D, D2, P := "admin", "studente", "docente", "docente2", "pending"
	loanReq := func(instr any, from, to int, extra ...any) map[string]any {
		b := map[string]any{"instrumentId": instr, "fromDate": g.d(from), "toDate": g.d(to)}
		for i := 0; i+1 < len(extra); i += 2 {
			b[extra[i].(string)] = extra[i+1]
		}
		return b
	}
	const importCSV = "\ufeffcodice;nome;famiglia;marca;prestabile;note\n" +
		"VL-01;Violino 4/4;ARCHI;Yamaha;si;Con custodia\n" +
		"NEW-1;Contrabbasso;archi;;no;\"Arco; e \"\"pece\"\"\"\n" +
		";;;;;\n" +
		";Senza codice;voce;Shure;;\n" +
		"XX-9;;archi;;;\n" +
		"TI-01;Timpano;percussioni;;;\n" +
		"FL-01;Flauto traverso;fiati_legni;Pearl;sì;\n"

	casi := []caso{
		// Accesso.
		{"anonimo: strumenti", "GET", "/api/instruments", "", nil},
		{"anonimo: prestiti", "GET", "/api/loans/mine", "", nil},
		{"anonimo: quote", "GET", "/api/admin/instrument-loan-quotas", "", nil},
		{"studente: lista prestiti admin", "GET", "/api/loans", S, nil},
		{"studente: quote", "GET", "/api/admin/instrument-loan-quotas", S, nil},
		{"studente: regole", "GET", "/api/admin/instrument-loan-rules", S, nil},
		{"studente: export", "GET", "/api/instruments/export", S, nil},
		{"docente: crea strumento", "POST", "/api/instruments", D, map[string]any{"name": "X"}},
		{"admin in attesa: prestiti", "GET", "/api/loans", P, nil},
		{"admin in attesa: richiesta", "POST", "/api/loans", P, loanReq(9, 1, 2)},

		// Strumenti: letture.
		{"lista studente", "GET", "/api/instruments", S, nil},
		{"lista docente2", "GET", "/api/instruments", D2, nil},
		{"lista admin", "GET", "/api/instruments", A, nil},
		{"lista famiglia", "GET", "/api/instruments?family=fiati_legni", S, nil},
		{"lista famiglie ripetute", "GET", "/api/instruments?family=archi&family=corde", S, nil},
		{"lista famiglia vuota", "GET", "/api/instruments?family=", S, nil},
		{"lista non prestabili", "GET", "/api/instruments?loanable=false", S, nil},
		{"lista prestabili", "GET", "/api/instruments?loanable=true", S, nil},
		{"lista ricerca", "GET", "/api/instruments?q=ino", S, nil},
		{"lista ricerca con spazi", "GET", "/api/instruments?q=%20%20VL%20", S, nil},
		{"lista ricerca marca", "GET", "/api/instruments?q=Buffet&loanable=true", S, nil},
		{"dettaglio", "GET", "/api/instruments/1", S, nil},
		{"dettaglio senza prestiti", "GET", "/api/instruments/9", D, nil},
		{"dettaglio cancellato", "GET", "/api/instruments/6", S, nil},
		{"dettaglio inesistente", "GET", "/api/instruments/999", S, nil},
		{"export", "GET", "/api/instruments/export", A, nil},

		// Prestiti: letture.
		{"miei studente", "GET", "/api/loans/mine", S, nil},
		{"miei docente", "GET", "/api/loans/mine", D, nil},
		{"miei admin", "GET", "/api/loans/mine", A, nil},
		{"tutti", "GET", "/api/loans", A, nil},
		{"tutti richiesti", "GET", "/api/loans?status=requested", A, nil},
		{"tutti overdue salvati", "GET", "/api/loans?status=overdue", A, nil},
		{"tutti per utente", "GET", "/api/loans?userId=2", A, nil},
		{"tutti per utente parseInt", "GET", "/api/loans?userId=5abc", A, nil},
		{"tutti per strumento", "GET", "/api/loans?instrumentId=7", A, nil},
		{"tutti paginati", "GET", "/api/loans?limit=2&offset=1", A, nil},
		{"tutti limit 0", "GET", "/api/loans?limit=0", A, nil},
		{"tutti limit non numerico", "GET", "/api/loans?limit=abc&offset=x", A, nil},
		{"tutti limit negativo", "GET", "/api/loans?limit=-5&offset=-1", A, nil},
		{"tutti limit oltre il massimo", "GET", "/api/loans?limit=1000", A, nil},
		{"tutti limit decimale", "GET", "/api/loans?limit=3.9", A, nil},
		{"scaduti", "GET", "/api/loans/overdue", A, nil},
		{"in scadenza", "GET", "/api/loans/expiring", A, nil},
		{"in scadenza 5 giorni", "GET", "/api/loans/expiring?days=5", A, nil},
		{"in scadenza 0", "GET", "/api/loans/expiring?days=0", A, nil},
		{"in scadenza oltre 30", "GET", "/api/loans/expiring?days=100", A, nil},
		{"in scadenza negativo", "GET", "/api/loans/expiring?days=-3", A, nil},

		// Richieste.
		{"richiesta: quota globale", "POST", "/api/loans", S, loanReq(9, 1, 2)},
		{"richiesta docente", "POST", "/api/loans", D, loanReq(7, 20, 21, "notes", "Per il concerto")},
		{"richiesta: conflitto", "POST", "/api/loans", D, loanReq(7, 21, 25)},
		{"richiesta: quota strumento", "POST", "/api/loans", D, loanReq(7, 30, 37)},
		{"richiesta docente2 viola", "POST", "/api/loans", D2, loanReq("2", 1, 2, "notes", "")},
		{"richiesta: corso non abilitato", "POST", "/api/loans", D, loanReq(2, 40, 41)},
		{"richiesta: da riparare", "POST", "/api/loans", S, loanReq(4, 1, 2)},
		{"richiesta: non prestabile", "POST", "/api/loans", S, loanReq(5, 1, 2)},
		{"richiesta: strumento cancellato", "POST", "/api/loans", S, loanReq(6, 1, 2)},
		{"richiesta: strumento inesistente", "POST", "/api/loans", S, loanReq(999, 1, 2)},
		{"richiesta: senza date", "POST", "/api/loans", S, map[string]any{"instrumentId": 9}},
		{"richiesta: data non ISO", "POST", "/api/loans", S, map[string]any{"instrumentId": "abc", "fromDate": "domani", "toDate": g.d(2), "notes": 5}},
		{"richiesta: fine prima dell'inizio", "POST", "/api/loans", S, loanReq(9, 5, 2)},
		{"richiesta: nel passato", "POST", "/api/loans", S, loanReq(9, -2, 2)},
		{"richiesta admin", "POST", "/api/loans", A, loanReq(9, 3, 4, "notes", "  ")},
		{"richiesta admin con ora", "POST", "/api/loans", A, map[string]any{"instrumentId": 9, "fromDate": g.d(10) + "T10:30:00", "toDate": g.d(12) + "T09:00"}},
		{"richiesta: senza corpo", "POST", "/api/loans", S, nil},

		// Transizioni.
		{"approva: studente", "POST", "/api/loans/2/approve", S, nil},
		{"approva", "POST", "/api/loans/2/approve", A, nil},
		{"approva di nuovo", "POST", "/api/loans/2/approve", A, nil},
		{"approva inesistente", "POST", "/api/loans/999/approve", A, nil},
		{"rifiuta", "POST", "/api/loans/7/reject", A, nil},
		{"rifiuta attivo", "POST", "/api/loans/3/reject", A, nil},
		{"restituisce il proprietario", "POST", "/api/loans/1/return", S, nil},
		{"restituisce di nuovo", "POST", "/api/loans/1/return", S, nil},
		{"restituisce: non proprietario", "POST", "/api/loans/3/return", S, nil},
		{"restituisce: richiesto", "POST", "/api/loans/8/return", A, nil},
		{"restituisce: inesistente", "POST", "/api/loans/999/return", A, nil},
		{"restituisce admin", "POST", "/api/loans/3/return", A, nil},
		{"cancella: non proprietario", "DELETE", "/api/loans/{nuovo}", D, nil},
		{"cancella: attivo del proprietario", "DELETE", "/api/loans/11", D2, nil},
		{"cancella richiesta del proprietario", "DELETE", "/api/loans/8", D2, nil},
		{"cancella admin scaduto", "DELETE", "/api/loans/6", A, nil},
		{"cancella di nuovo", "DELETE", "/api/loans/8", D2, nil},
		{"pdf consegna", "GET", "/api/loans/4/pdf", D, nil},
		{"pdf restituzione", "GET", "/api/loans/2/pdf?kind=return", A, nil},
		{"pdf: non proprietario", "GET", "/api/loans/4/pdf", S, nil},
		{"pdf: inesistente", "GET", "/api/loans/999/pdf", A, nil},
		{"miei dopo le transizioni", "GET", "/api/loans/mine", S, nil},
		{"dettaglio dopo le transizioni", "GET", "/api/instruments/7", S, nil},

		// Strumenti: scritture.
		{"crea", "POST", "/api/instruments", A, map[string]any{"name": "  Arpa  ", "family": "corde", "code": " AR-01 ", "brand": "Salvi", "isLoanable": "false", "allowedCourseIds": []any{1}, "notes": "Celtica"}},
		{"crea: codice usato", "POST", "/api/instruments", A, map[string]any{"name": "Arpa 2", "code": "AR-01"}},
		{"crea: codice di uno strumento cancellato", "POST", "/api/instruments", A, map[string]any{"name": "Timpano 2", "code": "TI-01"}},
		{"crea: senza nome", "POST", "/api/instruments", A, map[string]any{"family": "zzz", "isLoanable": "si"}},
		{"crea: nome vuoto", "POST", "/api/instruments", A, map[string]any{"name": ""}},
		{"crea minimo", "POST", "/api/instruments", A, map[string]any{"name": "Triangolo"}},
		{"crea: nome null", "POST", "/api/instruments", A, map[string]any{"name": nil}},
		{"crea: condizione non valida", "POST", "/api/instruments", A, map[string]any{"name": "Gong", "condition": "pessimo"}},
		{"modifica", "PUT", "/api/instruments/3", A, map[string]any{"notes": "Revisionato", "allowedCourseIds": []any{2, "1", 2, -1, 1.5}, "condition": "ottimo", "brand": nil}},
		{"modifica senza cambiamenti", "PUT", "/api/instruments/3", A, map[string]any{"name": "Flauto traverso", "isLoanable": true}},
		{"modifica isLoanable stringa", "PUT", "/api/instruments/9", A, map[string]any{"isLoanable": "false"}},
		{"modifica: nome null", "PUT", "/api/instruments/3", A, map[string]any{"name": nil}},
		{"modifica: codice usato", "PUT", "/api/instruments/3", A, map[string]any{"code": "VL-01"}},
		{"modifica: inesistente", "PUT", "/api/instruments/999", A, map[string]any{"name": "X"}},
		{"modifica: campi ignorati", "PUT", "/api/instruments/8", A, map[string]any{"id": 77, "photoUrl": "/x.webp", "serialNumber": "SN-88"}},
		{"modifica: famiglia non valida", "PUT", "/api/instruments/8", A, map[string]any{"family": "zzz"}},
		{"cancella strumento", "DELETE", "/api/instruments/9", A, nil},
		{"cancella strumento di nuovo", "DELETE", "/api/instruments/9", A, nil},
		{"prestabilità multipla", "POST", "/api/instruments/bulk-toggle-loanable", A, map[string]any{"ids": []any{1, "3", 0, nil, 999, 6}, "isLoanable": false}},
		{"prestabilità: senza valore", "POST", "/api/instruments/bulk-toggle-loanable", A, map[string]any{"ids": []any{1}, "isLoanable": "true"}},
		{"prestabilità: senza id", "POST", "/api/instruments/bulk-toggle-loanable", A, map[string]any{"ids": []any{}, "isLoanable": true}},
		{"cancellazione multipla", "POST", "/api/instruments/bulk-delete", A, map[string]any{"ids": []any{4, "5", 2.5}}},
		{"cancellazione multipla con prestiti", "POST", "/api/instruments/bulk-delete", A, map[string]any{"ids": []any{7}}},
		{"cancellazione multipla: senza id", "POST", "/api/instruments/bulk-delete", A, map[string]any{"ids": "1"}},
		{"import", "POST", "/api/instruments/import", A, map[string]any{"csv": importCSV}},
		{"import di nuovo", "POST", "/api/instruments/import", A, map[string]any{"csv": importCSV}},
		{"import con virgole", "POST", "/api/instruments/import", A, map[string]any{"csv": "name,family,condition,loanable\nViolino piccolo,archi,ottimo,no\n"}},
		{"import vuoto", "POST", "/api/instruments/import", A, map[string]any{"csv": "  "}},
		{"import solo intestazione", "POST", "/api/instruments/import", A, map[string]any{"csv": "nome;famiglia\n"}},
		{"import non stringa", "POST", "/api/instruments/import", A, map[string]any{"csv": 5}},
		{"export dopo le modifiche", "GET", "/api/instruments/export", A, nil},
		{"lista dopo le modifiche", "GET", "/api/instruments", D2, nil},

		// Quote.
		{"quote", "GET", "/api/admin/instrument-loan-quotas", A, nil},
		{"quote filtrate", "GET", "/api/admin/instrument-loan-quotas?role=docente&isActive=true", A, nil},
		{"quote filtri non validi", "GET", "/api/admin/instrument-loan-quotas?role=ospite&scopeKind=x", A, nil},
		{"quota: duplicato di una cancellata", "POST", "/api/admin/instrument-loan-quotas", A, map[string]any{"role": "studente", "scopeKind": "family", "scopeValue": "archi", "maxConcurrent": 1, "maxDaysPerYear": 0}},
		{"quota: strumento inesistente", "POST", "/api/admin/instrument-loan-quotas", A, map[string]any{"role": "studente", "scopeKind": "instrument", "scopeValue": "999", "maxConcurrent": 1, "maxDaysPerYear": 0}},
		{"quota strumento", "POST", "/api/admin/instrument-loan-quotas", A, map[string]any{"role": "studente", "scopeKind": "instrument", "scopeValue": " 8 ", "maxConcurrent": 1, "maxDaysPerYear": 0, "isActive": "no"}},
		{"quota: senza giorni", "POST", "/api/admin/instrument-loan-quotas", A, map[string]any{"role": "docente", "scopeKind": "global", "maxConcurrent": 2}},
		{"quota: tutto a zero", "POST", "/api/admin/instrument-loan-quotas", A, map[string]any{"role": "docente", "scopeKind": "family", "scopeValue": "voce", "maxConcurrent": 0, "maxDaysPerYear": null0()}},
		{"quota: famiglia non valida", "POST", "/api/admin/instrument-loan-quotas", A, map[string]any{"role": "docente", "scopeKind": "family", "scopeValue": "flauti", "maxConcurrent": 1, "maxDaysPerYear": 1}},
		{"quota: validatori", "POST", "/api/admin/instrument-loan-quotas", A, map[string]any{"role": "ospite", "scopeKind": "x", "maxConcurrent": -1, "maxDaysPerYear": "a"}},
		{"quota globale docente", "POST", "/api/admin/instrument-loan-quotas", A, map[string]any{"role": "docente", "scopeKind": "global", "scopeValue": "ignorato", "maxConcurrent": "2", "maxDaysPerYear": 30, "isActive": false}},
		{"modifica quota senza cambiamenti", "PUT", "/api/admin/instrument-loan-quotas/1", A, map[string]any{}},
		{"modifica quota", "PUT", "/api/admin/instrument-loan-quotas/1", A, map[string]any{"maxConcurrent": 5, "isActive": false, "role": nil}},
		{"modifica quota: duplicato", "PUT", "/api/admin/instrument-loan-quotas/6", A, map[string]any{"scopeKind": "instrument", "scopeValue": "7"}},
		{"modifica quota: non valida", "PUT", "/api/admin/instrument-loan-quotas/6", A, map[string]any{"role": "ospite", "maxDaysPerYear": 1.5}},
		{"modifica quota: inesistente", "PUT", "/api/admin/instrument-loan-quotas/999", A, map[string]any{}},
		{"modifica quota cancellata", "PUT", "/api/admin/instrument-loan-quotas/5", A, map[string]any{}},
		{"cancella quota", "DELETE", "/api/admin/instrument-loan-quotas/4", A, nil},
		{"cancella quota di nuovo", "DELETE", "/api/admin/instrument-loan-quotas/4", A, nil},
		{"cancella quota definitivamente", "DELETE", "/api/admin/instrument-loan-quotas/3?force=true", A, nil},
		{"quote dopo le modifiche", "GET", "/api/admin/instrument-loan-quotas", A, nil},

		// Regole.
		{"regole", "GET", "/api/admin/instrument-loan-rules", A, nil},
		{"regola archi", "PUT", "/api/admin/instrument-loan-rules/archi", A, map[string]any{"allowedCourseIds": []any{1, 2, "3", 2, 0, "x"}, "notes": "  Solo archi  "}},
		{"regola nuova", "PUT", "/api/admin/instrument-loan-rules/tastiere", A, map[string]any{"allowedCourseIds": []any{1}}},
		{"regola senza corsi", "PUT", "/api/admin/instrument-loan-rules/corde", A, map[string]any{"notes": 5}},
		{"regola: famiglia non valida", "PUT", "/api/admin/instrument-loan-rules/flauti", A, map[string]any{}},
		{"regola: corsi non lista", "PUT", "/api/admin/instrument-loan-rules/flauti", A, map[string]any{"allowedCourseIds": "1"}},
		{"cancella regola", "DELETE", "/api/admin/instrument-loan-rules/voce", A, nil},
		{"cancella regola assente", "DELETE", "/api/admin/instrument-loan-rules/altro", A, nil},
		{"cancella regola: famiglia non valida", "DELETE", "/api/admin/instrument-loan-rules/flauti", A, nil},
		{"regole dopo le modifiche", "GET", "/api/admin/instrument-loan-rules", A, nil},
	}
	volute := map[string]voluta{
		"crea: condizione non valida":   {"valore fuori dall'ENUM: 400 VALIDATION_FAILED (la 1.x 500 da PostgreSQL)", http.StatusBadRequest},
		"modifica: famiglia non valida": {"valore fuori dall'ENUM: 400 VALIDATION_FAILED (la 1.x 500 da PostgreSQL)", http.StatusBadRequest},
	}
	run(t, goSrv.auth, nodeV, goV, casi, volute)

	// Il confronto deve aver visto davvero le scritture: prestiti creati e
	// mail accodate (richiesta, approvazione, rifiuto, restituzioni).
	const nuovi = `SELECT count(*)::int FROM instrument_loans WHERE id > 100`
	if n, m := count(t, goSrv.pool, nuovi), count(t, node.Pool, nuovi); n < 3 || n != m {
		t.Errorf("prestiti creati: 2.0 %d, 1.x %d", n, m)
	}
	if n, m := mailCount(t, goSrv.pool), mailCount(t, node.Pool); n < 7 || n != m {
		t.Errorf("mail accodate: 2.0 %d, 1.x %d", n, m)
	}
}

// TestIntegrazioneConfronto1xPrestitiModuloSpento confronta le rotte con il
// modulo spento (404 MODULE_DISABLED prima dell'autenticazione). È un
// avvio a parte della 1.x: la sua guardia tiene il flag in cache per 30 s.
func TestIntegrazioneConfronto1xPrestitiModuloSpento(t *testing.T) {
	if os.Getenv(confronto.Env) != "1" {
		t.Skipf("%s non impostata: confronto con la 1.x saltato", confronto.Env)
	}
	g := newGiorni()
	seed := seedSQL(g) + `UPDATE institutes SET "moduleInstrumentLoansEnabled" = false;`
	goSrv := newGoServer(t, newSeededDB(t, seed), nil)
	node := confronto.StartNode1x(t, seed)
	nodeV := &versione{name: "1.x", client: node.Client, base: node.Base, pool: node.Pool}
	goV := &versione{name: "2.0", client: goSrv.srv.Client(), base: goSrv.srv.URL, pool: goSrv.pool}
	casi := []caso{
		{"anonimo", "GET", "/api/instruments", "", nil},
		{"studente: richiesta", "POST", "/api/loans", "studente", map[string]any{"instrumentId": 9, "fromDate": g.d(1), "toDate": g.d(2)}},
		{"studente: miei", "GET", "/api/loans/mine", "studente", nil},
		{"admin: export", "GET", "/api/instruments/export", "admin", nil},
		{"admin: approva", "POST", "/api/loans/2/approve", "admin", nil},
		{"admin: quote", "GET", "/api/admin/instrument-loan-quotas", "admin", nil},
		{"admin: regole", "PUT", "/api/admin/instrument-loan-rules/archi", "admin", map[string]any{}},
		{"anonimo: regole", "DELETE", "/api/admin/instrument-loan-rules/archi", "", nil},
	}
	run(t, goSrv.auth, nodeV, goV, casi, nil)
}

// null0 è un valore JSON null.
func null0() any { return nil }
