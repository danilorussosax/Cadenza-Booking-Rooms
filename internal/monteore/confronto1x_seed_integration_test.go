package monteore_test

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Dati di prova del confronto. Gli anni accademici partono dal prossimo
// rispetto all'ora reale: la 1.x confronta alcune prenotazioni con
// l'orologio di sistema (new Date()), quindi tutte le lezioni devono stare
// nel futuro reale, e gli orologi dei passi non prima di adesso.

var rome = mustLoc("Europe/Rome")

func mustLoc(name string) *time.Location {
	l, err := time.LoadLocation(name)
	if err != nil {
		panic(err)
	}
	return l
}

// years sono gli anni accademici del seed.
type years struct {
	Y                         int
	A, B, Draft, Arch, Legacy string
	// Inizio e fine delle lezioni dell'anno A e dell'anno B (B attraversa
	// l'inizio dell'ora legale).
	AStart, AEnd, BStart, BEnd time.Time
	// Giorno della settimana bianca (sospensione completa) e del ponte
	// (sospensione parziale) dell'anno A.
	APonte, ABiancaFrom, ABiancaTo time.Time
	BDST                           time.Time // domenica del cambio d'ora nell'anno B
}

func newYears() years {
	n := time.Now().In(rome)
	y := n.Year()
	if n.Month() < time.November {
		y--
	}
	y++ // il prossimo anno accademico: lezioni tutte nel futuro reale
	ay := func(a int) string { return fmt.Sprintf("%d/%d", a, a+1) }
	v := years{Y: y, A: ay(y), B: ay(y + 1), Draft: ay(y + 2), Arch: ay(y + 3), Legacy: ay(y + 4)}
	d := time.Date(y, 11, 1, 0, 0, 0, 0, time.UTC)
	for d.Weekday() != time.Monday {
		d = d.AddDate(0, 0, 1)
	}
	v.AStart, v.AEnd = d, d.AddDate(0, 0, 40) // sei settimane, fino al sabato
	v.APonte = d.AddDate(0, 0, 9)             // mercoledì della seconda settimana
	v.ABiancaFrom, v.ABiancaTo = d.AddDate(0, 0, 14), d.AddDate(0, 0, 19)
	dst := time.Date(y+2, 3, 31, 0, 0, 0, 0, time.UTC)
	for dst.Weekday() != time.Sunday {
		dst = dst.AddDate(0, 0, -1)
	}
	v.BDST = dst
	v.BStart, v.BEnd = dst.AddDate(0, 0, -13), dst.AddDate(0, 0, 13)
	return v
}

func ds(t time.Time) string { return t.Format("2006-01-02") }

// at è l'istante di un'ora locale di Roma in una data.
func at(d time.Time, h, m int) time.Time {
	return time.Date(d.Year(), d.Month(), d.Day(), h, m, 0, 0, rome)
}

// seedFor restituisce la funzione di seed per gli anni indicati.
func seedFor(y years) func(*testing.T, *pgxpool.Pool) {
	return func(t *testing.T, pool *pgxpool.Pool) {
		t.Helper()
		ctx := context.Background()
		exec := func(sql string, args ...any) {
			t.Helper()
			if _, err := pool.Exec(ctx, sql, args...); err != nil {
				t.Fatalf("seed: %v\n%s", err, sql)
			}
		}
		exec(`INSERT INTO institutes (id, name, "createdAt", "updatedAt") VALUES (1, 'Conservatorio', now(), now())`)
		type user struct {
			id             int
			role, contract string
			override       any
			bypass         bool
			reason, grant  any
			deleted        bool
			first          string
		}
		users := []user{
			{id: 1, role: "admin", first: "Ada"},
			{id: 2, role: "docente", first: "Bruno"},
			{id: 3, role: "docente", contract: "titolare", first: "Carla"},
			{id: 4, role: "docente", contract: "tempo_definito", override: 100.0, first: "Dario"},
			{id: 5, role: "docente", contract: "collaborazione", first: "Elena"},
			{id: 6, role: "docente", contract: "collaborazione", override: 4.0, first: "Fabio"},
			{id: 7, role: "docente", contract: "custom_min", first: "Gina"},
			{id: 8, role: "docente", contract: "custom_max", first: "Ivo"},
			{id: 9, role: "docente", contract: "custom_req", override: 2.5, first: "Luca"},
			{id: 10, role: "docente", override: 3.0, bypass: true, reason: "Part-time", first: "Marta"},
			{id: 11, role: "studente", first: "Nico"},
			{id: 12, role: "docente", grant: ds(y.AStart.AddDate(0, 0, 3)), first: "Olga"},
			{id: 13, role: "docente", contract: "contratto_orario", first: "Paolo"},
			{id: 14, role: "docente", contract: "gone", first: "Rita"},
			{id: 15, role: "docente", contract: "tempo_definito", first: "Sara"},
			{id: 16, role: "docente", deleted: true, first: "Ugo"},
		}
		for _, u := range users {
			var contract any
			if u.contract != "" {
				contract = u.contract
			}
			var deleted any
			if u.deleted {
				deleted = time.Now()
			}
			exec(`INSERT INTO users (id, email, "firstName", "lastName", role, status, "contractType",
				"monteOreAnnualHoursOverride", "monteOreBypassDayConstraint", "monteOreOverrideReason",
				"monteOreSubmissionAllowedUntil", "deletedAt", "createdAt", "updatedAt")
				VALUES ($1, $2, $3, 'Rossi', $4, 'approved', $5, $6, $7, $8, $9::date, $10, now(), now())`,
				u.id, fmt.Sprintf("u%d@test.local", u.id), u.first, u.role, contract, u.override, u.bypass, u.reason, u.grant, deleted)
		}
		exec(`SELECT setval('users_id_seq', 100)`)
		exec(`INSERT INTO contract_types (id, "instituteId", code, label, "hoursMode", "requiresIndividualHours",
			"defaultHours", "bypassDayConstraintDefault", "isActive", "deletedAt", "createdAt", "updatedAt") VALUES
			(1, 1, 'custom_min', 'Minimo', 'minimum', false, 3, true, true, NULL, now(), now()),
			(2, 1, 'custom_max', 'Massimo', 'maximum', false, 5, false, true, NULL, now(), now()),
			(3, 1, 'custom_req', 'Individuale', 'minimum', true, NULL, false, false, NULL, now(), now()),
			(4, 1, 'gone', 'Cancellato', 'exact', false, 7, false, true, now(), now(), now()),
			(5, 1, 'titolare', 'Cattedra', 'exact', false, 300, false, true, NULL, now(), now())`)
		exec(`INSERT INTO buildings (id, "instituteId", name, "deletedAt", "createdAt", "updatedAt") VALUES
			(1, 1, 'Sede', NULL, now(), now()), (2, 1, 'Chiusa', now(), now(), now())`)
		exec(`INSERT INTO rooms (id, "buildingId", name, floor, capacity, type, "allowedRoles", "allowedCourseIds",
			"isBookable", "requiresApproval", "deletedAt", "createdAt", "updatedAt") VALUES
			(1, 1, 'Aula 1', 'T', 10, 'classe', '["admin","docente","studente"]', '[]', true, false, NULL, now(), now()),
			(2, 1, 'Aula 2', 'T', 10, 'classe', '["admin","docente"]', '[]', true, false, NULL, now(), now()),
			(3, 1, 'Aula con approvazione', '1', 4, 'studio', '["admin","docente"]', '[]', true, true, NULL, now(), now()),
			(4, 1, 'Aula cancellata', '1', 4, 'studio', '["admin","docente"]', '[]', true, false, now(), now(), now()),
			(5, 2, 'Aula in sede chiusa', '1', 4, 'studio', '["admin","docente"]', '[]', true, false, NULL, now(), now()),
			(6, 1, 'Aula studenti', '1', 4, 'studio', '["studente"]', '[]', true, false, NULL, now(), now())`)
		exec(`SELECT setval('rooms_id_seq', 100)`)
		exec(`INSERT INTO booking_rules (role, "maxActiveBookings", "maxHoursPerWeek", "maxHoursPerDay",
			"maxBookingDurationMinutes", "minBookingDurationMinutes", "maxAdvanceDays", "minAdvanceHours",
			"minIntervalBetweenBookingsMinutes", "allowedStartTime", "allowedEndTime", "createdAt", "updatedAt") VALUES
			('admin', 1000, 1000, 24, 600, 15, 999, 0, 0, NULL, NULL, now(), now()),
			('docente', 1000, 1000, 24, 600, 15, 999, 0, 0, '07:30', '22:00', now(), now()),
			('studente', 6, 10, 4, 180, 30, 14, 1, 30, '08:00', '22:00', now(), now())`)
		exec(`INSERT INTO booking_rule_exceptions (id, role, "roomId", name, kind, "daysOfWeek", "dateFrom", "dateTo",
			"startTime", "endTime", "maxHoursInWindow", "isActive", "createdAt", "updatedAt") VALUES
			(1, 'docente', NULL, 'Chiusura straordinaria', 'block', NULL, $1::date, $1::date, '10:00', '12:00', NULL, true, now(), now())`,
			ds(y.AStart.AddDate(0, 0, 2)))
		// Prenotazioni esistenti: una di uno studente in Aula 1 il lunedì della
		// seconda settimana (conflitto d'aula) e una del docente 2 in Aula 3 il
		// lunedì della quinta (sovrapposizione del docente).
		exec(`INSERT INTO bookings (id, "userId", "roomId", "startTime", "endTime", status, type, origin, "createdAt", "updatedAt") VALUES
			(1, 11, 1, $1, $2, 'confirmed', 'studio_individuale', 'manual', now(), now()),
			(2, 2, 3, $3, $4, 'confirmed', 'lezione', 'manual', now(), now()),
			(3, 11, 1, $5, $6, 'cancelled', 'studio_individuale', 'manual', now(), now())`,
			at(y.AStart.AddDate(0, 0, 7), 9, 0), at(y.AStart.AddDate(0, 0, 7), 10, 0),
			at(y.AStart.AddDate(0, 0, 28), 9, 30), at(y.AStart.AddDate(0, 0, 28), 10, 30),
			at(y.AStart, 9, 0), at(y.AStart, 10, 0))
		exec(`SELECT setval('bookings_id_seq', 100)`)
		settings := func(id int, year string, start int, status string, lessonsFrom, lessonsTo time.Time,
			min float64, maxAm int, maxDay, breakAfter, breakMin any, active bool) {
			exec(`INSERT INTO monte_ore_settings (id, "instituteId", "academicYear", status, "academicYearStart",
				"academicYearEnd", "lessonsStartDate", "lessonsEndDate", "submissionWindowStart", "submissionWindowEnd",
				"minRequiredHours", "maxAmendmentsPerYear", "isActiveForTeachers", "maxHoursPerDay",
				"dailyBreakAfterHours", "dailyBreakMinutes", "createdAt", "updatedAt")
				VALUES ($1, 1, $2, $3, $4::date, $5::date, $6::date, $7::date, $8::date, $9::date, $10, $11, $12, $13, $14, $15, now(), now())`,
				id, year, status, fmt.Sprintf("%d-11-01", start), fmt.Sprintf("%d-10-31", start+1),
				ds(lessonsFrom), ds(lessonsTo), fmt.Sprintf("%d-09-01", start), fmt.Sprintf("%d-10-31", start),
				min, maxAm, active, maxDay, breakAfter, breakMin)
		}
		settings(1, y.A, y.Y, "published", y.AStart, y.AEnd, 10, 2, 6.0, 4.0, 30, false)
		settings(2, y.B, y.Y+1, "published", y.BStart, y.BEnd, 6, 3, nil, nil, nil, false)
		settings(3, y.Draft, y.Y+2, "draft", time.Date(y.Y+2, 11, 6, 0, 0, 0, 0, time.UTC), time.Date(y.Y+3, 5, 30, 0, 0, 0, 0, time.UTC), 324, 3, nil, nil, nil, false)
		settings(4, y.Arch, y.Y+3, "archived", time.Date(y.Y+3, 11, 6, 0, 0, 0, 0, time.UTC), time.Date(y.Y+4, 5, 30, 0, 0, 0, 0, time.UTC), 324, 3, nil, nil, nil, false)
		exec(`SELECT setval('monte_ore_settings_id_seq', 100)`)
		exec(`INSERT INTO monte_ore_suspensions (id, "instituteId", "academicYear", name, "dateFrom", "dateTo", kind, category, "createdAt", "updatedAt") VALUES
			(1, 1, $1, 'Ponte', $2::date, $2::date, 'partial', 'holiday', now(), now()),
			(2, 1, $1, 'Settimana bianca', $3::date, $4::date, 'full_week', 'holiday', now(), now()),
			(3, 1, $5, 'Esami', $6::date, $7::date, 'partial', 'exam_session', now(), now())`,
			y.A, ds(y.APonte), ds(y.ABiancaFrom), ds(y.ABiancaTo), y.B, ds(y.BDST.AddDate(0, 0, 4)), ds(y.BDST.AddDate(0, 0, 5)))
		exec(`SELECT setval('monte_ore_suspensions_id_seq', 100)`)
		// Una proposta di un anno archiviato (per rejectArchivedYear).
		exec(`INSERT INTO monte_ore_proposals (id, "userId", "academicYear", "validFrom", "validTo", status, "createdAt", "updatedAt")
			VALUES (1000, 2, $1, $2::date, $3::date, 'submitted', now(), now())`,
			y.Arch, fmt.Sprintf("%d-11-06", y.Y+3), fmt.Sprintf("%d-05-30", y.Y+4))
	}
}

// raw è un JSON letterale.
func raw(v any) json.RawMessage {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}

// rawStr è un JSON scritto a mano (ordine delle chiavi conservato).
func rawStr(s string) json.RawMessage { return json.RawMessage(s) }

func ptrBool(b bool) *bool { return &b }
