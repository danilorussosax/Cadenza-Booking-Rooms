package validate

import (
	"context"
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
)

// Dati di prova condivisi dai test d'integrazione e dal confronto con la 1.x.
// Gli istanti di riferimento cadono attorno ai due cambi dell'ora del 2027 in
// Europa (28 marzo e 31 ottobre), così settimane, giorni e mesi attraversano
// l'ora legale.

var (
	romeLoc   = mustLoadLocation("Europe/Rome")
	nowSpring = time.Date(2027, 3, 24, 9, 17, 23, 456_000_000, time.UTC) // mercoledì
	nowAutumn = time.Date(2027, 10, 27, 7, 45, 0, 0, time.UTC)           // mercoledì
)

// Utenti del seed: id → (ruolo, corso).
var seedUsers = []auth.User{
	{ID: 1, Role: auth.RoleAdmin},
	{ID: 2, Role: auth.RoleDocente},
	{ID: 3, Role: auth.RoleStudente, CourseID: ptr[int64](1)},
	{ID: 4, Role: auth.RoleStudente, CourseID: ptr[int64](2)},
	{ID: 5, Role: auth.RoleDocente, CourseID: ptr[int64](1)},
	{ID: 6, Role: auth.RoleStudente},
}

func ptr[T any](v T) *T { return &v }

// seedBooking è una prenotazione inserita dal seed.
type seedBooking struct {
	id, userID, roomID int
	start, end         time.Time
	status, origin     string
	deleted            bool
}

// seedData popola il database tenant con seedBase e seedBookings e
// restituisce le prenotazioni create.
func seedData(t testing.TB, pool *pgxpool.Pool) []seedBooking {
	t.Helper()
	seedBase(t, pool)
	return seedBookings(t, pool)
}

// seedBase inserisce istituto, corsi, utenti, edifici, aule, attrezzature,
// regole, eccezioni e quote, senza prenotazioni.
func seedBase(t testing.TB, pool *pgxpool.Pool) {
	t.Helper()
	ctx := context.Background()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("seed: %v\n%s", err, sql)
		}
	}
	exec(`INSERT INTO institutes (id, name, "createdAt", "updatedAt") VALUES (1, 'Conservatorio', now(), now())`)
	exec(`INSERT INTO courses (id, code, name, "createdAt", "updatedAt") VALUES
		(1, 'PIA', 'Pianoforte', now(), now()), (2, 'VIO', 'Violino', now(), now())`)
	for _, u := range seedUsers {
		exec(`INSERT INTO users (id, email, "firstName", "lastName", role, status, "courseId", "createdAt", "updatedAt")
			VALUES ($1, $2, 'Nome', 'Cognome', $3, 'approved', $4, now(), now())`,
			u.ID, fmt.Sprintf("u%d@test.local", u.ID), u.Role, u.CourseID)
	}
	exec(`INSERT INTO buildings (id, "instituteId", name, "createdAt", "updatedAt") VALUES
		(1, 1, 'Sede', now(), now()), (2, 1, 'Succursale', now(), now())`)
	// Aule: tipi, capienze, ruoli e corsi ammessi, campi JSON anomali, aula
	// non prenotabile, cancellata, con capienza e tipo nulli.
	exec(`INSERT INTO rooms (id, "buildingId", name, floor, capacity, type, "allowedRoles", "allowedCourseIds", "isBookable", "deletedAt", "createdAt", "updatedAt") VALUES
		(1, 1, 'Studio 1', 'T', 1, 'studio', '["admin","docente","studente"]', '[]', true, NULL, now(), now()),
		(2, 1, 'Studio 2', 'T', 2, 'studio', '["admin","docente","studente"]', '[]', true, NULL, now(), now()),
		(3, 1, 'Studio 3', 'T', 2, 'studio', '["docente","admin"]', '[]', true, NULL, now(), now()),
		(4, 1, 'Sala prove', '1', 6, 'sala_prove', '["admin","docente","studente"]', '[]', true, NULL, now(), now()),
		(5, 1, 'Aula concerti', '1', 50, 'aula_concerti', '["admin","docente","studente"]', '[1]', true, NULL, now(), now()),
		(6, 1, 'Studio chiuso', 'T', 3, 'studio', '["admin","docente","studente"]', '[]', false, NULL, now(), now()),
		(7, 2, 'Classe B', 'T', 10, 'classe', NULL, '[]', true, NULL, now(), now()),
		(8, 2, 'Studio B', 'T', 1, 'studio', '"studente"', '["1"]', true, NULL, now(), now()),
		(9, 1, 'Studio cancellato', 'T', 1, 'studio', '["admin","docente","studente"]', '[]', true, now(), now(), now()),
		(10, 1, 'Aula senza tipo', 'T', NULL, NULL, '[]', '[1, 2]', true, NULL, now(), now()),
		(11, 2, 'Studio incerto', 'T', 2, 'studio', '["admin","docente","studente"]', '[]', NULL, NULL, now(), now()),
		(12, 1, 'Studio 4', 'T', 2, 'studio', '["admin","docente","studente"]', '[]', true, NULL, now(), now()),
		(13, 1, 'Sala prove 2', '1', 8, 'sala_prove', '["admin","docente","studente"]', '[]', true, NULL, now(), now())`)
	exec(`INSERT INTO equipment (id, "roomId", name, type, "deletedAt", "createdAt", "updatedAt") VALUES
		(1, 1, 'Steinway', 'pianoforte_a_coda', NULL, now(), now()),
		(2, 4, 'Yamaha', 'pianoforte_a_coda', now(), now(), now()),
		(3, 2, 'Verticale', 'pianoforte', NULL, now(), now()),
		(4, 4, 'Ampli', 'amplificatore', NULL, now(), now()),
		(5, 9, 'Bechstein', 'pianoforte_a_coda', NULL, now(), now()),
		(6, 10, 'Leggio', 'leggio', NULL, now(), now()),
		(7, 12, 'Fazioli', 'pianoforte_a_coda', NULL, now(), now()),
		(8, 13, 'Ampli 2', 'amplificatore', NULL, now(), now())`)
	exec(`INSERT INTO booking_rules (role, "maxActiveBookings", "maxHoursPerWeek", "maxHoursPerDay",
		"maxBookingDurationMinutes", "minBookingDurationMinutes", "maxAdvanceDays", "minAdvanceHours",
		"minIntervalBetweenBookingsMinutes", "allowedStartTime", "allowedEndTime", "createdAt", "updatedAt") VALUES
		('admin', 100, 100, 24, 600, 15, 365, 0, 0, NULL, NULL, now(), now()),
		('docente', 10, 20, 8, 240, 30, 30, 0, 0, '07:30', '23:00', now(), now()),
		('studente', 6, 10, 4, 180, 30, 14, 1, 30, '08:00', '22:00', now(), now())`)
	exec(`INSERT INTO booking_rule_exceptions (id, role, "roomId", name, kind, "daysOfWeek", "dateFrom", "dateTo",
		"startTime", "endTime", "maxHoursInWindow", "isActive", "createdAt", "updatedAt") VALUES
		(1, 'all', NULL, 'Venerdì santo', 'block', NULL, '2027-03-26', '2027-03-26', NULL, NULL, NULL, true, now(), now()),
		(2, 'studente', NULL, 'Pausa del sabato', 'block', '[6]', NULL, NULL, '13:00', '14:00', NULL, true, now(), now()),
		(3, 'studente', NULL, 'Fascia pomeridiana', 'time_window', NULL, NULL, NULL, '14:00', '18:00', 1.5, true, now(), now()),
		(4, 'all', 1, 'Studio 1 sera', 'time_window', '[1,2,3,4,5]', NULL, NULL, '19:00', '22:00', 1, true, now(), now()),
		(5, 'docente', 4, 'Manutenzione sala', 'block', NULL, '2027-03-30', '2027-03-31', '09:00', '12:00', NULL, true, now(), now()),
		(6, 'all', NULL, 'Disattivata', 'block', NULL, NULL, NULL, NULL, NULL, NULL, false, now(), now()),
		(7, 'studente', NULL, 'Domenica come stringa', 'block', '["0"]', NULL, NULL, NULL, NULL, NULL, true, now(), now()),
		(8, 'all', NULL, 'Cambio ora', 'block', '[]', '2027-10-31', '2027-10-31', '10:00', NULL, NULL, true, now(), now()),
		(9, 'studente', NULL, 'Sabato a zero', 'time_window', NULL, '2027-04-03', '2027-04-03', NULL, NULL, NULL, true, now(), now()),
		(10, 'docente', NULL, 'Sera docenti', 'time_window', NULL, NULL, NULL, '20:00', '23:00', 0.75, true, now(), now()),
		(11, 'all', 2, 'Studio 2 mattina', 'time_window', NULL, '2027-10-25', '2027-11-07', '08:00', '10:30', 1.25, true, now(), now())`)
	exec(`INSERT INTO booking_quotas (id, role, "scopeKind", "scopeValue", "maxHoursPerWeek", "maxHoursPerDay",
		"maxHoursPerMonth", "maxBookings", "daysOfWeek", "timeFrom", "timeTo", "isActive", "deletedAt", "createdAt", "updatedAt") VALUES
		(1, 'studente', 'global', '*', 8, 3, 0, 0, '[]', NULL, NULL, true, NULL, now(), now()),
		(2, 'studente', 'roomType', 'sala_prove', 2, 0, 0, 1, '[]', NULL, NULL, true, NULL, now(), now()),
		(3, 'studente', 'equipmentType', 'pianoforte_a_coda', 0, 2, 6, 0, '[]', NULL, NULL, true, NULL, now(), now()),
		(4, 'studente', 'room', '2', 3, 0, 0, 0, '[1,2,3,4,5]', NULL, NULL, true, NULL, now(), now()),
		(5, 'studente', 'building', '2', 0, 0, 5, 0, '[]', '08:00', '12:00', true, NULL, now(), now()),
		(6, 'studente', 'global', 'disattivata', 1, 1, 1, 1, '[]', NULL, NULL, false, NULL, now(), now()),
		(7, 'studente', 'roomType', 'studio', 1, 0, 0, 0, '[]', NULL, NULL, true, now(), now(), now()),
		(8, 'docente', 'building', ' 1', 15, 0, 0, 4, '[]', NULL, NULL, true, NULL, now(), now()),
		(9, 'docente', 'equipmentType', 'amplificatore', 1, 0, 0, 0, '[]', NULL, NULL, true, NULL, now(), now()),
		(10, 'docente', 'roomType', 'studio', 0, 1, 0, 0, '["1"]', NULL, NULL, true, NULL, now(), now()),
		(11, 'studente', 'roomType', 'classe', 0, 1, 0, 2, '[]', '17:00', '19:00', true, NULL, now(), now())`)
}

// seedBookings inserisce prenotazioni pseudo-casuali (seme fisso) attorno ai
// due istanti di riferimento, rispettando il vincolo EXCLUDE della 1.x
// (nessuna sovrapposizione confermata nella stessa aula).
func seedBookings(t testing.TB, pool *pgxpool.Pool) []seedBooking {
	t.Helper()
	rng := rand.New(rand.NewPCG(20270324, 1))
	var out []seedBooking
	occupied := func(room int, s, e time.Time) bool {
		for _, b := range out {
			if b.roomID == room && b.status == "confirmed" && !b.deleted && b.start.Before(e) && b.end.After(s) {
				return true
			}
		}
		return false
	}
	rooms := []int{1, 2, 3, 4, 5, 7, 8, 10, 11, 12, 13}
	users := []int{1, 2, 3, 3, 4, 5, 6}
	durations := []int{30, 45, 60, 60, 90, 120, 150, 180}
	for _, base := range []time.Time{nowSpring, nowAutumn} {
		day0 := time.Date(base.In(romeLoc).Year(), base.In(romeLoc).Month(), base.In(romeLoc).Day(), 0, 0, 0, 0, romeLoc)
		for countAround(out, base) < 150 {
			d := rng.IntN(22) - 6
			h := 7 + rng.IntN(16)
			m := []int{0, 15, 30, 45, 10}[rng.IntN(5)]
			s := wallTime(day0.Year(), day0.Month(), day0.Day()+d, h, m, 0, 0, romeLoc)
			if rng.IntN(15) == 0 {
				s = s.Add(30 * time.Second) // durate non multiple del minuto
			}
			e := s.Add(time.Duration(durations[rng.IntN(len(durations))]) * time.Minute)
			b := seedBooking{
				id: len(out) + 1, userID: users[rng.IntN(len(users))], roomID: rooms[rng.IntN(len(rooms))],
				start: s, end: e, status: "confirmed", origin: "manual",
			}
			switch r := rng.IntN(20); {
			case r < 2:
				b.status = "cancelled"
			case r == 2:
				b.status = "pending_approval"
			case r == 3:
				b.deleted = true
			case r < 6:
				b.origin = "monte_ore"
			}
			if b.status == "confirmed" && !b.deleted && occupied(b.roomID, s, e) {
				continue
			}
			out = append(out, b)
		}
	}
	// Notte del cambio dell'ora legale: 01:30-03:30 locali (un'ora reale).
	out = append(out, seedBooking{id: len(out) + 1, userID: 3, roomID: 2,
		start: time.Date(2027, 3, 28, 0, 30, 0, 0, time.UTC), end: time.Date(2027, 3, 28, 1, 30, 0, 0, time.UTC),
		status: "confirmed", origin: "manual"})

	var sb strings.Builder
	sb.WriteString(`INSERT INTO bookings (id, "userId", "roomId", "startTime", "endTime", status, origin, "deletedAt", "createdAt", "updatedAt") VALUES `)
	args := []any{}
	for i, b := range out {
		if i > 0 {
			sb.WriteString(",")
		}
		n := len(args)
		fmt.Fprintf(&sb, "($%d,$%d,$%d,$%d,$%d,$%d,$%d,$%d,now(),now())", n+1, n+2, n+3, n+4, n+5, n+6, n+7, n+8)
		var deleted *time.Time
		if b.deleted {
			deleted = ptr(nowSpring)
		}
		args = append(args, b.id, b.userID, b.roomID, b.start, b.end, b.status, b.origin, deleted)
	}
	if _, err := pool.Exec(context.Background(), sb.String(), args...); err != nil {
		t.Fatalf("seed prenotazioni: %v", err)
	}
	// Statistiche aggiornate come in esercizio (autovacuum): il planner sceglie
	// gli stessi piani, e quindi lo stesso ordine di lettura, che vede la 1.x.
	if _, err := pool.Exec(context.Background(), "ANALYZE"); err != nil {
		t.Fatalf("seed: analyze: %v", err)
	}
	return out
}

func countAround(list []seedBooking, base time.Time) int {
	n := 0
	for _, b := range list {
		if b.start.Sub(base).Abs() < 30*24*time.Hour {
			n++
		}
	}
	return n
}
