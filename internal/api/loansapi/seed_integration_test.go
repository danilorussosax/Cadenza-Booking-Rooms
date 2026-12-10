package loansapi_test

import (
	"fmt"
	"strings"
	"time"
)

// rome è il fuso dell'istituto del seed (INSTITUTION_TZ della 1.x).
var rome = func() *time.Location {
	l, err := time.LoadLocation("Europe/Rome")
	if err != nil {
		panic(err)
	}
	return l
}()

// giorni sono le date del seed relative a oggi (ora di Roma): la 1.x
// confronta i prestiti con l'orologio reale.
type giorni struct{ oggi time.Time }

func newGiorni() giorni {
	n := time.Now().In(rome)
	return giorni{oggi: time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, time.UTC)}
}

// d è la data a n giorni da oggi, "YYYY-MM-DD".
func (g giorni) d(n int) string { return g.oggi.AddDate(0, 0, n).Format("2006-01-02") }

// seedSQL sono i dati di partenza, uguali per la 1.x e per il Go. Gli
// utenti sono quelli di confronto.Users (stessi id, così i token firmati
// dal confronto valgono su entrambe le versioni):
//
//	1 admin (2FA)                 4 admin in attesa
//	2 studente, corso 1           5 docente2, corso 2
//	3 docente senza corso         6 studente senza notifiche email
//
// Strumenti: 1 Violino (archi), 2 Viola (solo corso 2), 3 Flauto
// (fiati_legni), 4 Tromba da riparare, 5 Pianoforte non prestabile, 6
// Timpano cancellato, 7 Chitarra, 8 Clarinetto (fiati_legni), 9 Oboe
// (fiati_legni, senza prestiti).
func seedSQL(g giorni) string {
	ts := "'2026-01-01 00:00:00+00'"
	var b strings.Builder
	w := func(format string, args ...any) { fmt.Fprintf(&b, format+";\n", args...) }
	w(`SET TIME ZONE 'UTC'`)
	w(`INSERT INTO institutes (id, name, code, city, timezone, "moduleInstrumentLoansEnabled", "createdAt", "updatedAt")
	   VALUES (1, 'Conservatorio', 'CE2E', 'Monopoli', 'Europe/Rome', true, %s, %s)`, ts, ts)
	w(`SELECT setval('institutes_id_seq', 1)`)
	w(`INSERT INTO mail_settings (id, "isEnabled", host, port, "replyTo", "createdAt", "updatedAt")
	   VALUES (1, true, '127.0.0.1', 1, 'segreteria@example.it', %s, %s)`, ts, ts)
	w(`INSERT INTO courses (id, code, name, "isActive", "createdAt", "updatedAt") VALUES
	   (2, 'VIO', 'Violino', true, %s, %s),
	   (1, 'PIA', 'Pianoforte', true, %s, %s),
	   (3, 'OLD', 'Corso cancellato', true, %s, %s)`, ts, ts, ts, ts, ts, ts)
	w(`UPDATE courses SET "deletedAt" = %s WHERE id = 3`, ts)
	w(`SELECT setval('courses_id_seq', 10)`)
	w(`INSERT INTO users (id, email, "firstName", "lastName", role, status, "isActive", "twoFaEnabled", "courseId", matricola,
	   "emailNotifications", "createdAt", "updatedAt") VALUES
	   (1, 'admin@test.local', 'Admin', 'E2E', 'admin', 'approved', true, true, NULL, NULL, true, %s, %s),
	   (2, 'studente@test.local', 'Stud', 'Ente', 'studente', 'approved', true, false, 1, 'STU001', true, %s, %s),
	   (3, 'docente@test.local', 'Doc', 'Ente', 'docente', 'approved', true, false, NULL, NULL, true, %s, %s),
	   (4, 'pending@test.local', 'Admin', 'Pending', 'admin', 'pending', true, true, NULL, NULL, true, %s, %s),
	   (5, 'docente2@test.local', 'Doc', 'Due', 'docente', 'approved', true, false, 2, NULL, true, %s, %s),
	   (6, 'muto@test.local', 'Stu', 'Muto', 'studente', 'approved', true, false, 1, 'STU002', false, %s, %s)`,
		ts, ts, ts, ts, ts, ts, ts, ts, ts, ts, ts, ts)
	w(`SELECT setval('users_id_seq', 10)`)
	w(`INSERT INTO instruments (id, code, name, family, brand, model, "serialNumber", condition, "isLoanable",
	   "allowedCourseIds", notes, "photoUrl", "createdAt", "updatedAt", "deletedAt") VALUES
	   (1, 'VL-01', 'Violino 4/4', 'archi', 'Yamaha', 'V5', 'SN-1', 'buono', true, '[]', 'Con custodia', NULL, %s, %s, NULL),
	   (2, 'VA-01', 'Viola', 'archi', NULL, NULL, NULL, 'ottimo', true, '[2]', NULL, NULL, %s, %s, NULL),
	   (3, 'FL-01', 'Flauto traverso', 'fiati_legni', 'Pearl', NULL, NULL, 'buono', true, '[]', NULL, NULL, %s, %s, NULL),
	   (4, NULL, 'Tromba', 'fiati_ottoni', 'Bach', 'TR300', NULL, 'da_riparare', true, '[]', NULL, NULL, %s, %s, NULL),
	   (5, 'PF-01', 'Pianoforte digitale', 'tastiere', 'Roland', NULL, NULL, 'buono', false, '[]', NULL, NULL, %s, %s, NULL),
	   (6, 'TI-01', 'Timpano', 'percussioni', NULL, NULL, NULL, 'discreto', true, '[]', NULL, NULL, %s, %s, %s),
	   (7, 'CH-01', 'Chitarra', 'corde', NULL, NULL, NULL, 'buono', true, '[1, 2]', NULL, NULL, %s, %s, NULL),
	   (8, 'CL-01', 'Clarinetto', 'fiati_legni', 'Buffet', 'E11', 'SN-8', 'buono', true, '[]', 'Ance; "nuove"', NULL, %s, %s, NULL),
	   (9, 'OB-01', 'Oboe', 'fiati_legni', NULL, NULL, NULL, 'buono', true, '[]', NULL, NULL, %s, %s, NULL)`,
		ts, ts, ts, ts, ts, ts, ts, ts, ts, ts, ts, ts, ts, ts, ts, ts, ts, ts, ts)
	w(`SELECT setval('instruments_id_seq', 20)`)
	loans := []struct {
		id, instr, user int
		from, to        int
		status          string
		approved        bool
		returned        bool
		deleted         bool
		notes           string
	}{
		{1, 1, 2, -10, -2, "active", true, false, false, ""},
		{2, 3, 2, 5, 8, "requested", false, false, false, "Per il saggio"},
		{3, 7, 3, -1, 1, "active", true, false, false, ""},
		{4, 1, 3, -40, -30, "returned", true, true, false, ""},
		{5, 8, 5, 2, 3, "rejected", true, false, false, ""},
		{6, 3, 3, -20, -15, "overdue", true, false, false, ""},
		{7, 7, 2, 10, 12, "requested", false, false, false, ""},
		{8, 1, 5, 20, 22, "requested", false, false, false, ""},
		{9, 8, 2, 30, 31, "requested", false, false, true, ""},
		{10, 2, 5, -300, -290, "returned", true, true, false, ""},
		{11, 7, 5, 3, 3, "active", true, false, false, ""},
	}
	for _, l := range loans {
		approvedBy, approvedAt, returnedAt, deletedAt, notes := "NULL", "NULL", "NULL", "NULL", "NULL"
		if l.approved {
			approvedBy, approvedAt = "1", ts
		}
		if l.returned {
			returnedAt = ts
		}
		if l.deleted {
			deletedAt = ts
		}
		if l.notes != "" {
			notes = "'" + l.notes + "'"
		}
		w(`INSERT INTO instrument_loans (id, "instrumentId", "userId", "fromDate", "toDate", "returnedAt", status, notes,
		   "approvedBy", "approvedAt", "createdAt", "updatedAt", "deletedAt")
		   VALUES (%d, %d, %d, '%s', '%s', %s, '%s', %s, %s, %s, %s, %s, %s)`,
			l.id, l.instr, l.user, g.d(l.from), g.d(l.to), returnedAt, l.status, notes, approvedBy, approvedAt, ts, ts, deletedAt)
	}
	w(`SELECT setval('instrument_loans_id_seq', 100)`)
	w(`INSERT INTO instrument_loan_quotas (id, role, "scopeKind", "scopeValue", "maxConcurrent", "maxDaysPerYear", "isActive",
	   "createdAt", "updatedAt", "deletedAt") VALUES
	   (1, 'studente', 'global', '*', 3, 0, true, %s, %s, NULL),
	   (2, 'studente', 'family', 'fiati_legni', 1, 0, true, %s, %s, NULL),
	   (3, 'docente', 'instrument', '7', 0, 10, true, %s, %s, NULL),
	   (4, 'docente', 'global', '*', 0, 15, false, %s, %s, NULL),
	   (5, 'studente', 'family', 'archi', 1, 0, true, %s, %s, %s),
	   (6, 'docente', 'family', 'archi', 0, 25, true, %s, %s, NULL)`,
		ts, ts, ts, ts, ts, ts, ts, ts, ts, ts, ts, ts, ts)
	w(`SELECT setval('instrument_loan_quotas_id_seq', 20)`)
	w(`INSERT INTO instrument_loan_rules (family, "allowedCourseIds", notes, "createdAt", "updatedAt") VALUES
	   ('archi', '[1]', 'Solo pianisti', %s, %s),
	   ('voce', '[]', '', %s, %s)`, ts, ts, ts, ts)
	return b.String()
}
