package bookingsextraapi_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit/confronto"
)

// I test TestIntegrazioneConfronto1x* avviano la 1.x vera (backend/app.js su
// PostgreSQL, internal/api/configkit/confronto) sullo stesso seed della 2.0
// e confrontano, per ogni richiesta, stato, Content-Type, corpo JSON e stato
// delle tabelle (prenotazioni, schede concerto, serie, mail_outbox). Le
// prenotazioni sono confrontate per contenuto, non per id. Utenti: anonimo
// (""), studente, docente, docente2, admin e "pending" (admin in attesa).
//
//	CADENZA_CONFRONTO_1X=1 CADENZA_TEST_DATABASE_URL=… go test ./internal/api/bookingsextraapi -run Confronto1x

func startConfronto(t *testing.T) (fixture, *confronto.Node1x, *goServer) {
	t.Helper()
	if os.Getenv(confronto.Env) != "1" {
		t.Skipf("%s non impostata: confronto con la 1.x saltato", confronto.Env)
	}
	f := newFixture()
	seed := seedSQL(f)
	g := newGoServer(t, seed) // salta senza CADENZA_TEST_DATABASE_URL
	t.Setenv("FRONTEND_URL", frontendURL)
	node := confronto.StartNode1x(t, seed)
	return f, node, g
}

func TestIntegrazioneConfronto1xCheckIn(t *testing.T) {
	f, node, g := startConfronto(t)
	const rete = `UPDATE institutes SET "checkInRequireInstituteNetwork" = true, "instituteNetworkCidrs" = '["10.0.0.0/8"]'`
	qr := map[string]any{"qrToken": "qr-101"}
	// Prenotazioni in corso nella Sala prove (check-in esplicito, nessun QR
	// generato): 30 dell'admin approvato, 31 dell'admin non approvato.
	inSalaProve := `INSERT INTO bookings (id, "userId", "roomId", "startTime", "endTime", type, status, origin, "createdAt", "updatedAt") VALUES
	  (30, 1, 4, ` + f.rel(2*time.Minute) + `, ` + f.rel(30*time.Minute) + `, 'lezione', 'confirmed', 'manual', '2026-01-01', '2026-01-01'),
	  (31, 4, 4, ` + f.rel(-10*time.Minute) + `, ` + f.rel(time.Minute) + `, 'lezione', 'confirmed', 'manual', '2026-01-01', '2026-01-01')`
	runConfronto(t, node, g, []caso{
		{name: "anonimo", method: "POST", path: "/api/bookings/1/checkin"},
		{name: "prenotazione altrui (docente)", method: "POST", path: "/api/bookings/1/checkin", who: "docente"},
		{name: "prenotazione altrui (admin)", method: "POST", path: "/api/bookings/1/checkin", who: "admin"},
		{name: "inesistente", method: "POST", path: "/api/bookings/999/checkin", who: "studente"},
		{name: "in attesa", method: "POST", path: "/api/bookings/5/checkin", who: "studente"},
		{name: "già fatto", method: "POST", path: "/api/bookings/6/checkin", who: "studente"},
		{name: "aula senza check-in", method: "POST", path: "/api/bookings/2/checkin", who: "studente"},
		{name: "QR sbagliato", method: "POST", path: "/api/bookings/1/checkin", who: "studente", body: map[string]any{"qrToken": " vecchio "}},
		// Senza QR solo l'admin approvato conferma (b117b49 della 1.x).
		{name: "senza QR", method: "POST", path: "/api/bookings/1/checkin", who: "studente"},
		{name: "QR di soli spazi", method: "POST", path: "/api/bookings/1/checkin", who: "studente", body: map[string]any{"qrToken": "   "}},
		{name: "QR non stringa", method: "POST", path: "/api/bookings/1/checkin", who: "studente", body: map[string]any{"qrToken": 42}},
		{name: "fuori dalla rete", method: "POST", path: "/api/bookings/1/checkin", who: "studente", setup: rete, body: qr},
		{name: "rete con lista vuota", method: "POST", path: "/api/bookings/1/checkin", who: "studente",
			setup: `UPDATE institutes SET "instituteNetworkCidrs" = '[]'`, body: qr},
		{name: "troppo presto", method: "POST", path: "/api/bookings/3/checkin", who: "docente",
			setup: `UPDATE institutes SET "instituteNetworkCidrs" = '["127.0.0.0/8","::1/128"]'`, body: qr},
		{name: "troppo tardi", method: "POST", path: "/api/bookings/4/checkin", who: "docente", body: qr},
		{name: "admin non approvato senza QR", method: "POST", path: "/api/bookings/31/checkin", who: "pending", setup: inSalaProve},
		{name: "admin con QR in aula senza QR", method: "POST", path: "/api/bookings/30/checkin", who: "admin", body: qr},
		{name: "admin senza QR", method: "POST", path: "/api/bookings/30/checkin", who: "admin"},
		{name: "candidati senza aula", method: "GET", path: "/api/bookings/checkin-candidates", who: "studente"},
		{name: "candidati aula non numerica", method: "GET", path: "/api/bookings/checkin-candidates?roomId=abc", who: "studente"},
		{name: "candidati anonimo", method: "GET", path: "/api/bookings/checkin-candidates?roomId=1"},
		{name: "candidati studente", method: "GET", path: "/api/bookings/checkin-candidates?roomId=1", who: "studente"},
		{name: "candidati docente", method: "GET", path: "/api/bookings/checkin-candidates?roomId=%201", who: "docente"},
		{name: "candidati aula senza check-in", method: "GET", path: "/api/bookings/checkin-candidates?roomId=3", who: "studente"},
		{name: "candidati aula inesistente", method: "GET", path: "/api/bookings/checkin-candidates?roomId=999", who: "studente"},
		{name: "check-in con QR", method: "POST", path: "/api/bookings/1/checkin", who: "studente", body: map[string]any{"qrToken": " qr-101 "}},
		{name: "secondo check-in", method: "POST", path: "/api/bookings/1/checkin", who: "studente"},
		{name: "candidati dopo il check-in", method: "GET", path: "/api/bookings/checkin-candidates?roomId=1", who: "studente",
			setup: `UPDATE institutes SET "checkInRequireInstituteNetwork" = false`},
		{name: "check-in con QR non stringa", method: "POST", path: "/api/bookings/1/checkin", who: "studente",
			setup: `UPDATE bookings SET "checkedInAt" = NULL WHERE id = 1`, body: map[string]any{"qrToken": 42}},
		{name: "id non numerico", method: "POST", path: "/api/bookings/abc/checkin", who: "studente",
			voluta: "id non numerico: 404 come un id inesistente (la 1.x risponde 500)", goStatus: 404},
	})
}

func TestIntegrazioneConfronto1xApprovazioni(t *testing.T) {
	_, node, g := startConfronto(t)
	runConfronto(t, node, g, []caso{
		{name: "pending anonimo", method: "GET", path: "/api/bookings/pending"},
		{name: "pending studente", method: "GET", path: "/api/bookings/pending", who: "studente"},
		{name: "pending admin in attesa", method: "GET", path: "/api/bookings/pending", who: "pending"},
		{name: "pending admin", method: "GET", path: "/api/bookings/pending", who: "admin"},
		{name: "conteggio docente", method: "GET", path: "/api/bookings/pending/count", who: "docente"},
		{name: "conteggio admin", method: "GET", path: "/api/bookings/pending/count", who: "admin"},
		{name: "le mie in attesa (studente)", method: "GET", path: "/api/bookings/mine/pending", who: "studente"},
		{name: "le mie in attesa (docente2)", method: "GET", path: "/api/bookings/mine/pending", who: "docente2"},
		{name: "le mie in attesa (admin)", method: "GET", path: "/api/bookings/mine/pending", who: "admin"},
		{name: "le mie in attesa anonimo", method: "GET", path: "/api/bookings/mine/pending"},
		{name: "pending con utente cancellato", method: "GET", path: "/api/bookings/pending", who: "admin",
			setup: `UPDATE users SET "deletedAt" = '2026-01-01' WHERE id = 5; UPDATE rooms SET "deletedAt" = '2026-01-01' WHERE id = 4`},
	})
}

func TestIntegrazioneConfronto1xConcerti(t *testing.T) {
	_, node, g := startConfronto(t)
	scheda := map[string]any{
		"title": "  Saggio di Natale ", "performers": "Coro\nOrchestra", "program": nil,
		"eventType": "saggio", "description": "Ingresso libero", "language": "IT",
	}
	runConfronto(t, node, g, []caso{
		{name: "anonimo", method: "GET", path: "/api/bookings/7/concert"},
		{name: "proprietario", method: "GET", path: "/api/bookings/7/concert", who: "docente"},
		{name: "altro utente", method: "GET", path: "/api/bookings/7/concert", who: "studente"},
		{name: "admin", method: "GET", path: "/api/bookings/7/concert", who: "admin"},
		{name: "admin in attesa", method: "GET", path: "/api/bookings/7/concert", who: "pending"},
		{name: "non è un concerto", method: "GET", path: "/api/bookings/9/concert", who: "studente"},
		{name: "senza scheda", method: "GET", path: "/api/bookings/8/concert", who: "studente"},
		{name: "prenotazione inesistente", method: "GET", path: "/api/bookings/999/concert", who: "admin"},
		{name: "titolo mancante", method: "PUT", path: "/api/bookings/8/concert", who: "studente", body: map[string]any{}},
		{name: "titolo vuoto", method: "PUT", path: "/api/bookings/8/concert", who: "studente", body: map[string]any{"title": "   "}},
		{name: "tipo di evento non valido", method: "PUT", path: "/api/bookings/8/concert", who: "studente", body: map[string]any{"title": "X", "eventType": "festival"}},
		{name: "lingua non valida", method: "PUT", path: "/api/bookings/8/concert", who: "studente", body: map[string]any{"title": "X", "language": "ita"}},
		{name: "modifica altrui", method: "PUT", path: "/api/bookings/8/concert", who: "docente", body: scheda},
		{name: "crea", method: "PUT", path: "/api/bookings/8/concert", who: "studente", body: scheda},
		{name: "salva senza cambiamenti", method: "PUT", path: "/api/bookings/8/concert", who: "studente", body: scheda},
		{name: "aggiorna", method: "PUT", path: "/api/bookings/8/concert", who: "admin",
			body: map[string]any{"title": 2026, "performers": 7, "eventType": "", "language": nil, "description": ""}},
		{name: "togli locandina assente", method: "DELETE", path: "/api/bookings/8/concert/poster", who: "studente"},
		{name: "togli locandina", method: "DELETE", path: "/api/bookings/7/concert/poster", who: "docente"},
		{name: "togli locandina di nuovo", method: "DELETE", path: "/api/bookings/7/concert/poster", who: "docente"},
		{name: "cancella scheda altrui", method: "DELETE", path: "/api/bookings/8/concert", who: "docente"},
		{name: "cancella scheda", method: "DELETE", path: "/api/bookings/8/concert", who: "studente"},
		{name: "cancella scheda di nuovo", method: "DELETE", path: "/api/bookings/8/concert", who: "studente"},
		{name: "locandina senza scheda", method: "DELETE", path: "/api/bookings/8/concert/poster", who: "studente"},
		{name: "ricrea dopo la cancellazione", method: "PUT", path: "/api/bookings/8/concert", who: "studente", body: scheda,
			voluta: "la 1.x viola il vincolo UNIQUE su bookingId (500), la 2.0 riusa la riga", goStatus: 201},
	})
}

func TestIntegrazioneConfronto1xAzioniAdmin(t *testing.T) {
	_, node, g := startConfronto(t)
	runConfronto(t, node, g, []caso{
		{name: "annullo in blocco: anonimo", method: "POST", path: "/api/bookings/bulk-cancel", body: map[string]any{"ids": []int{11}}},
		{name: "annullo in blocco: studente", method: "POST", path: "/api/bookings/bulk-cancel", who: "studente", body: map[string]any{"ids": []int{11}}},
		{name: "annullo in blocco: admin in attesa", method: "POST", path: "/api/bookings/bulk-cancel", who: "pending", body: map[string]any{"ids": []int{11}}},
		{name: "annullo in blocco: senza id", method: "POST", path: "/api/bookings/bulk-cancel", who: "admin", body: map[string]any{}},
		{name: "annullo in blocco: id non validi", method: "POST", path: "/api/bookings/bulk-cancel", who: "admin", body: map[string]any{"ids": []any{"x", 0, nil}}},
		{name: "annullo in blocco: nessuna confermata", method: "POST", path: "/api/bookings/bulk-cancel", who: "admin", body: map[string]any{"ids": []any{5, "999"}}},
		{name: "annullo in blocco", method: "POST", path: "/api/bookings/bulk-cancel", who: "admin",
			body: map[string]any{"ids": []any{11, "12", 5, 999, 11, -1}, "reason": "  Chiusura straordinaria  "}},
		{name: "annullo in blocco: motivo vuoto", method: "POST", path: "/api/bookings/bulk-cancel", who: "admin",
			body: map[string]any{"ids": []any{9}, "reason": "   "}},
		{name: "scambio: studente", method: "POST", path: "/api/bookings/swap", who: "studente", body: map[string]any{"aId": 13, "bId": 3}},
		{name: "scambio: un id solo", method: "POST", path: "/api/bookings/swap", who: "admin", body: map[string]any{"aId": 13}},
		{name: "scambio: stesso id", method: "POST", path: "/api/bookings/swap", who: "admin", body: map[string]any{"aId": 13, "bId": "13"}},
		{name: "scambio: inesistente", method: "POST", path: "/api/bookings/swap", who: "admin", body: map[string]any{"aId": 13, "bId": 999}},
		{name: "scambio: in attesa", method: "POST", path: "/api/bookings/swap", who: "admin", body: map[string]any{"aId": 13, "bId": 5}},
		{name: "scambio: passata", method: "POST", path: "/api/bookings/swap", who: "admin", body: map[string]any{"aId": 13, "bId": 14}},
		{name: "scambio: con check-in", method: "POST", path: "/api/bookings/swap", who: "admin", body: map[string]any{"aId": 13, "bId": 6}},
		{name: "scambio", method: "POST", path: "/api/bookings/swap", who: "admin", body: map[string]any{"aId": "13", "bId": 3}},
		{name: "scambio: id non intero", method: "POST", path: "/api/bookings/swap", who: "admin", body: map[string]any{"aId": 1.5, "bId": 3},
			voluta: "id non intero: 404 (la 1.x risponde 500 per l'errore di PostgreSQL)", goStatus: 404},
	})
	// Le mail di annullo (prenotazioni 11, 12 e 9) sono state confrontate.
	mustCount(t, node.Pool, `SELECT count(*) FROM mail_outbox WHERE kind = 'cancellation'`, 3)
	mustCount(t, g.pool, `SELECT count(*) FROM mail_outbox WHERE kind = 'cancellation'`, 3)
}

func TestIntegrazioneConfronto1xRicorrenze(t *testing.T) {
	f, node, g := startConfronto(t)
	tpl := func(n, h int) map[string]any {
		return map[string]any{"startTime": iso(f.day(n, h)), "endTime": iso(f.day(n, h+1))}
	}
	with := func(m map[string]any, kv ...any) map[string]any {
		out := map[string]any{}
		for k, v := range m {
			out[k] = v
		}
		for i := 0; i < len(kv); i += 2 {
			out[kv[i].(string)] = kv[i+1]
		}
		return out
	}
	weekly := map[string]any{"frequency": "weekly", "byWeekday": []string{"MO", "WE", "MO"}, "startDate": f.date(30), "endDate": f.date(50),
		"excludeDates": []string{f.date(37), f.date(37) + "T08:00:00Z"}}
	daily := func(from, to int, extra ...any) map[string]any {
		m := map[string]any{"frequency": "daily", "startDate": f.date(from), "endDate": f.date(to)}
		for i := 0; i < len(extra); i += 2 {
			m[extra[i].(string)] = extra[i+1]
		}
		return m
	}
	runConfronto(t, node, g, []caso{
		{name: "dettaglio: anonimo", method: "GET", path: "/api/bookings/recurrences/1"},
		{name: "dettaglio: proprietario", method: "GET", path: "/api/bookings/recurrences/1", who: "studente"},
		{name: "dettaglio: altro utente", method: "GET", path: "/api/bookings/recurrences/1", who: "docente"},
		{name: "dettaglio: admin", method: "GET", path: "/api/bookings/recurrences/1", who: "admin"},
		{name: "dettaglio: inesistente", method: "GET", path: "/api/bookings/recurrences/999", who: "admin"},
		{name: "dettaglio: id non valido", method: "GET", path: "/api/bookings/recurrences/1.5", who: "admin"},
		{name: "crea: anonimo", method: "POST", path: "/api/bookings/recurring", body: map[string]any{}},
		{name: "crea: admin in attesa", method: "POST", path: "/api/bookings/recurring", who: "pending", body: map[string]any{}},
		{name: "crea: corpo vuoto", method: "POST", path: "/api/bookings/recurring", who: "studente", body: map[string]any{}},
		{name: "crea: campi non validi", method: "POST", path: "/api/bookings/recurring", who: "studente",
			body: map[string]any{"roomId": "x", "startTime": "domani", "endTime": 5, "type": "festa", "skipConflicts": "forse",
				"recurrence": map[string]any{"frequency": "monthly", "interval": 13, "byWeekday": "MO", "startDate": "x", "endDate": nil, "excludeDates": "y"}}},
		{name: "crea: settimane non valide", method: "POST", path: "/api/bookings/recurring", who: "studente",
			body: with(tpl(30, 11), "roomId", 3, "recurrence", map[string]any{"weeks": 1})},
		{name: "crea: giorno non valido", method: "POST", path: "/api/bookings/recurring", who: "docente",
			body: with(tpl(30, 11), "roomId", 3, "recurrence", with(weekly, "byWeekday", []string{"XX"}))},
		{name: "crea: fine prima dell'inizio", method: "POST", path: "/api/bookings/recurring", who: "docente",
			body: with(tpl(30, 11), "roomId", 3, "recurrence", daily(40, 30))},
		{name: "crea: intervallo troppo lungo", method: "POST", path: "/api/bookings/recurring", who: "docente",
			body: with(tpl(30, 11), "roomId", 3, "recurrence", daily(30, 400))},
		{name: "crea: data esclusa non valida", method: "POST", path: "/api/bookings/recurring", who: "docente",
			body: with(tpl(30, 11), "roomId", 3, "recurrence", daily(30, 32, "excludeDates", []any{nil}))},
		{name: "crea: ruolo senza ricorrenze", method: "POST", path: "/api/bookings/recurring", who: "studente",
			setup: `UPDATE booking_rules SET "allowRecurring" = false WHERE role = 'studente'`,
			body:  with(tpl(30, 11), "roomId", 3, "recurrence", daily(30, 32))},
		{name: "crea: orari invertiti", method: "POST", path: "/api/bookings/recurring", who: "studente",
			setup: `UPDATE booking_rules SET "allowRecurring" = true WHERE role = 'studente'`,
			body:  with(tpl(30, 11), "roomId", 3, "endTime", iso(f.day(30, 10)), "recurrence", daily(30, 32))},
		{name: "crea: nessuna occorrenza", method: "POST", path: "/api/bookings/recurring", who: "studente",
			body: with(tpl(30, 11), "roomId", 3, "recurrence", daily(30, 31, "excludeDates", []string{f.date(30), f.date(31)}))},
		{name: "crea: aula inesistente", method: "POST", path: "/api/bookings/recurring", who: "studente",
			body: with(tpl(30, 11), "roomId", 999, "recurrence", daily(30, 32))},
		{name: "crea: conflitti", method: "POST", path: "/api/bookings/recurring", who: "studente",
			body: with(tpl(15, 9), "roomId", 1, "recurrence", daily(15, 17))},
		{name: "crea: tutte in conflitto", method: "POST", path: "/api/bookings/recurring", who: "studente",
			body: with(tpl(16, 9), "roomId", 1, "skipConflicts", true, "recurrence", daily(16, 16))},
		{name: "crea saltando i conflitti", method: "POST", path: "/api/bookings/recurring", who: "studente",
			body: with(tpl(15, 9), "roomId", "1", "skipConflicts", "true", "purpose", "  Esercizi  ", "notes", "Note", "recurrence", daily(15, 17))},
		{name: "crea settimanale", method: "POST", path: "/api/bookings/recurring", who: "docente",
			body: with(tpl(30, 11), "roomId", 3, "type", "lezione", "recurrence", with(weekly, "interval", "2"))},
		{name: "crea con il formato legacy", method: "POST", path: "/api/bookings/recurring", who: "docente",
			body: with(tpl(60, 11), "roomId", 3, "recurrence", map[string]any{"weeks": 3})},
		{name: "crea in aula con approvazione", method: "POST", path: "/api/bookings/recurring", who: "studente",
			body: with(tpl(70, 9), "roomId", 4, "recurrence", daily(70, 71))},
		{name: "crea come admin in aula con approvazione", method: "POST", path: "/api/bookings/recurring", who: "admin",
			body: with(tpl(80, 9), "roomId", 4, "type", "altro", "recurrence", daily(80, 80))},
		{name: "annulla serie: altro utente", method: "DELETE", path: "/api/bookings/recurrences/1", who: "docente"},
		{name: "annulla serie: id non valido", method: "DELETE", path: "/api/bookings/recurrences/abc", who: "studente"},
		{name: "annulla serie: inesistente", method: "DELETE", path: "/api/bookings/recurrences/999", who: "studente"},
		{name: "annulla serie", method: "DELETE", path: "/api/bookings/recurrences/1", who: "studente"},
		{name: "dettaglio dopo l'annullo", method: "GET", path: "/api/bookings/recurrences/1", who: "studente"},
		{name: "dettaglio di una serie creata", method: "GET", path: "/api/bookings/recurrences/2", who: "admin"},
		{name: "annulla serie come admin", method: "DELETE", path: "/api/bookings/recurrences/3", who: "admin"},
		{name: "crea: roomId come array", method: "POST", path: "/api/bookings/recurring", who: "docente",
			body:   with(tpl(90, 11), "roomId", []int{3}, "recurrence", daily(90, 90)),
			voluta: "un array dove serve un valore: 400 (la 1.x lo valida elemento per elemento)", goStatus: 400},
	})
	// Una sola notifica per la serie in attesa, a ciascuno dei due admin con
	// email (anche quello in attesa di approvazione, come la 1.x).
	mustCount(t, node.Pool, `SELECT count(*) FROM mail_outbox WHERE kind = 'booking_pending_admin'`, 2)
	mustCount(t, g.pool, `SELECT count(*) FROM mail_outbox WHERE kind = 'booking_pending_admin'`, 2)
}

func mustCount(t *testing.T, pool *pgxpool.Pool, sql string, want int) {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(), sql).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != want {
		t.Errorf("%s: %d, atteso %d", sql, n, want)
	}
}
