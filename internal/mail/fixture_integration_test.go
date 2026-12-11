package mail_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/testpg"
)

// fixture è il database di un istituto popolato per i test: id per nome di
// utenti, aule e prenotazioni.
type fixture struct {
	pool     *pgxpool.Pool
	users    map[string]int64
	rooms    map[string]int64
	bookings map[string]int64
	series   []string // prenotazioni della stessa serie, in ordine
}

// Valori con caratteri da sottoporre a escape, per verificare l'HTML.
const (
	nomeIstituto = `Conservatorio "Arrigo Boito" <Parma> & Co`
	edificioA    = `Sede "Centrale" & Uffici`
	cognomeMario = `D'Rossi <b>`
)

func mustExec(t testing.TB, db tenantdb.DBTX, sql string, args ...any) {
	t.Helper()
	if _, err := db.Exec(context.Background(), sql, args...); err != nil {
		t.Fatalf("%v\n%s", err, sql)
	}
}

func mustID(t testing.TB, db *pgxpool.Pool, sql string, args ...any) int64 {
	t.Helper()
	var id int64
	if err := db.QueryRow(context.Background(), sql, args...).Scan(&id); err != nil {
		t.Fatalf("%v\n%s", err, sql)
	}
	return id
}

// newFixture crea il database (testpg.TenantDB: salta senza
// CADENZA_TEST_DATABASE_URL) e lo popola.
func newFixture(t testing.TB) *fixture {
	t.Helper()
	pool := testpg.TenantDB(t)
	f := &fixture{pool: pool, users: map[string]int64{}, rooms: map[string]int64{}, bookings: map[string]int64{}}
	ts := "now()"

	inst := mustID(t, pool, `INSERT INTO institutes (name, timezone, "createdAt", "updatedAt") VALUES ($1, 'Europe/Rome', `+ts+`, `+ts+`) RETURNING id`, nomeIstituto)
	bA := mustID(t, pool, `INSERT INTO buildings ("instituteId", name, "checkInDefault", "createdAt", "updatedAt") VALUES ($1, $2, true, `+ts+`, `+ts+`) RETURNING id`, inst, edificioA)
	bB := mustID(t, pool, `INSERT INTO buildings ("instituteId", name, "checkInDefault", "createdAt", "updatedAt") VALUES ($1, 'Succursale', false, `+ts+`, `+ts+`) RETURNING id`, inst)
	bDel := mustID(t, pool, `INSERT INTO buildings ("instituteId", name, "checkInDefault", "createdAt", "updatedAt", "deletedAt") VALUES ($1, 'Demolito', true, `+ts+`, `+ts+`, `+ts+`) RETURNING id`, inst)

	room := func(name string, building int64, floor string, capacity *int, requireCheckIn *bool, deleted bool) {
		var del any
		if deleted {
			del = time.Now()
		}
		f.rooms[name] = mustID(t, pool, `INSERT INTO rooms ("buildingId", name, floor, capacity, "requireCheckIn", "createdAt", "updatedAt", "deletedAt") VALUES ($1, $2, $3, $4, $5, now(), now(), $6) RETURNING id`,
			building, name, floor, capacity, requireCheckIn, del)
	}
	vero, falso := true, false
	dodici, zero := 12, 0
	room("Aula <1>", bA, "Primo piano", &dodici, nil, false) // eredita il check-in (sì)
	room("Aula 2", bB, "", &zero, nil, false)                // eredita (no), capienza 0
	room("Aula 3", bA, "Terra", nil, &falso, false)          // esplicita: no
	room("Aula 4", bB, "Secondo", &dodici, &vero, false)     // esplicita: sì
	room("Aula cancellata", bA, "Terra", &dodici, nil, true) // soft-deleted
	room("Aula orfana", bDel, "Terra", &dodici, nil, false)  // edificio soft-deleted

	type u struct {
		key, email, first, last, role string
		active, notif, conf, canc     *bool
		bounced, deleted              bool
		matricola                     string
	}
	users := []u{
		{key: "mario", email: "mario@test.local", first: "Mario", last: cognomeMario, role: "studente", matricola: "M123"},
		{key: "noConferme", email: "noconf@test.local", first: "Nora", last: "Conf", role: "studente", conf: &falso},
		{key: "noAnnulli", email: "noann@test.local", first: "Nino", last: "Ann", role: "docente", canc: &falso},
		{key: "noEmail", email: "noemail@test.local", first: "Nadia", last: "Mail", role: "studente", notif: &falso},
		{key: "nullPref", email: "nullpref@test.local", first: "Nullo", last: "Pref", role: "studente"},
		{key: "cancellato", email: "cancellato@test.local", first: "Carlo", last: "Canc", role: "studente", deleted: true},
		{key: "rimbalzato", email: "bounce@test.local", first: "Rita", last: "Bounce", role: "studente", bounced: true},
		{key: "admin1", email: "admin1@test.local", first: "Anna", last: "Admin", role: "admin"},
		{key: "admin2", email: "admin2@test.local", first: "Bruno", last: "Admin", role: "admin"},
		{key: "adminInattivo", email: "inattivo@test.local", first: "Ivo", last: "Admin", role: "admin", active: &falso},
		{key: "adminSenzaNotifiche", email: "silenzio@test.local", first: "Silvia", last: "Admin", role: "admin", notif: &falso},
		{key: "adminCancellato", email: "admincanc@test.local", first: "Dario", last: "Admin", role: "admin", deleted: true},
	}
	for _, x := range users {
		def := func(p *bool) bool {
			if p == nil {
				return true
			}
			return *p
		}
		var bounced, deleted any
		if x.bounced {
			bounced = time.Now()
		}
		if x.deleted {
			deleted = time.Now()
		}
		f.users[x.key] = mustID(t, pool, `INSERT INTO users (email, "firstName", "lastName", role, status, matricola, "isActive", "emailNotifications", "notifyOnConfirmation", "notifyOnCancellation", "emailBouncedAt", "deletedAt", "createdAt", "updatedAt")
			VALUES ($1, $2, $3, $4, 'approved', NULLIF($5, ''), $6, $7, $8, $9, $10, $11, now(), now()) RETURNING id`,
			x.email, x.first, x.last, x.role, x.matricola, def(x.active), def(x.notif), def(x.conf), def(x.canc), bounced, deleted)
	}
	// Preferenze NULL (mai impostate): valgono come attive.
	mustExec(t, pool, `UPDATE users SET "emailNotifications" = NULL, "notifyOnConfirmation" = NULL, "notifyOnCancellation" = NULL WHERE id = $1`, f.users["nullPref"])

	// Prenotazioni: una al giorno a partire da lunedì 2 marzo 2026 08:00 UTC,
	// così non si sovrappongono mai (vincolo bookings_no_overlap).
	base := time.Date(2026, 3, 2, 8, 0, 0, 0, time.UTC)
	n := 0
	bk := func(key, user, room string, typ, purpose, reason *string, minutes int, deleted bool, recurrence *int64) {
		start := base.Add(time.Duration(n) * 24 * time.Hour)
		n++
		var del any
		if deleted {
			del = time.Now()
		}
		f.bookings[key] = mustID(t, pool, `INSERT INTO bookings ("userId", "roomId", "startTime", "endTime", type, purpose, "cancelReason", status, "recurrenceId", "deletedAt", "createdAt", "updatedAt")
			VALUES ($1, $2, $3, $4, $5::enum_bookings_type, $6, $7, 'confirmed', $8, $9, now(), now()) RETURNING id`,
			f.users[user], f.rooms[room], start, start.Add(time.Duration(minutes)*time.Minute), typ, purpose, reason, recurrence, del)
	}
	s := func(v string) *string { return &v }
	lezione, concerto := s("lezione"), s("concerto")
	bk("base", "mario", "Aula <1>", lezione, s(`Scale & arpeggi <op. 10> "veloci"`), nil, 90, false, nil)
	bk("annullata", "mario", "Aula <1>", s("prova"), nil, s(`Malattia 'improvvisa' & <altro>`), 45, false, nil)
	bk("noConferme", "noConferme", "Aula 2", lezione, nil, s("motivo"), 60, false, nil)
	bk("noAnnulli", "noAnnulli", "Aula 2", lezione, nil, s("motivo"), 60, false, nil)
	bk("noEmail", "noEmail", "Aula 2", lezione, nil, nil, 60, false, nil)
	bk("nullPref", "nullPref", "Aula 2", nil, s("   "), nil, 60, false, nil) // tipo NULL, titolo di soli spazi
	bk("utenteCancellato", "cancellato", "Aula 2", lezione, nil, nil, 60, false, nil)
	bk("prenotazioneCancellata", "mario", "Aula 2", lezione, nil, nil, 60, true, nil)
	bk("rimbalzato", "rimbalzato", "Aula 2", lezione, nil, nil, 60, false, nil)
	bk("ghostEredita", "mario", "Aula <1>", lezione, nil, nil, 60, false, nil)
	bk("ghostEreditaNo", "mario", "Aula 2", lezione, nil, nil, 60, false, nil)
	bk("ghostEsplicitoNo", "mario", "Aula 3", lezione, nil, nil, 60, false, nil)
	bk("ghostEsplicitoSi", "mario", "Aula 4", concerto, nil, nil, 125, false, nil)
	bk("aulaCancellata", "mario", "Aula cancellata", lezione, nil, nil, 60, false, nil)
	bk("aulaOrfana", "mario", "Aula orfana", lezione, nil, nil, 60, false, nil)
	bk("lunga", "mario", "Aula 4", s("altro"), s("Saggio"), nil, 600, false, nil)
	bk("pendente", "mario", "Aula 4", lezione, s("Richiesta <urgente>"), nil, 60, false, nil)
	bk("pendenteSenzaUtente", "cancellato", "Aula 4", lezione, nil, nil, 60, false, nil)

	rec := mustID(t, pool, `INSERT INTO booking_recurrences ("userId", "roomId", frequency, "startDate", "endDate", "createdAt", "updatedAt") VALUES ($1, $2, 'weekly', '2026-03-02', '2026-04-30', now(), now()) RETURNING id`,
		f.users["noAnnulli"], f.rooms["Aula 4"])
	for _, k := range []string{"serie1", "serie2", "serie3"} {
		bk(k, "noAnnulli", "Aula 4", lezione, s("Corso"), nil, 60, false, &rec)
		f.series = append(f.series, k)
	}
	mustExec(t, pool, `UPDATE bookings SET status = 'pending_approval' WHERE id = ANY($1)`,
		[]int64{f.bookings["pendente"], f.bookings["pendenteSenzaUtente"], f.bookings["serie1"], f.bookings["serie2"], f.bookings["serie3"]})
	return f
}

// resetMutable riporta allo stato iniziale le tabelle che i casi modificano.
func (f *fixture) resetMutable(t testing.TB) {
	t.Helper()
	mustExec(t, f.pool, `DELETE FROM mail_outbox`)
	mustExec(t, f.pool, `DELETE FROM mail_templates`)
	mustExec(t, f.pool, `DELETE FROM mail_settings`)
	mustExec(t, f.pool, `UPDATE institutes SET timezone = 'Europe/Rome', copyright = NULL, name = $1, "deletedAt" = NULL`, nomeIstituto)
	mustExec(t, f.pool, `UPDATE users SET "emailBouncedAt" = NULL, "emailNotifications" = true WHERE email IN ('admin1@test.local', 'admin2@test.local')`)
	mustExec(t, f.pool, `UPDATE users SET "notifyOnReminder" = true`)
}

// outboxRow sono le colonne di mail_outbox confrontate (tutte tranne id e
// timestamp, di cui si controlla solo la presenza).
type outboxRow struct {
	ID             string
	Kind           string
	To             string
	Subject        string
	BodyHTML       string
	ReplyTo        *string
	Priority       int16
	IdempotencyKey *string
	Status         string
	Attempts       int32
	MaxAttempts    int32
	LastError      *string
	SentAt         *time.Time
	NextAttemptAt  time.Time
}

func (f *fixture) outbox(t testing.TB) []outboxRow {
	t.Helper()
	rows, err := f.pool.Query(context.Background(), `SELECT id::text, kind, "to", subject, "bodyHtml", "replyTo", priority, "idempotencyKey",
		status::text, attempts, "maxAttempts", "lastError", "sentAt", "nextAttemptAt"
		FROM mail_outbox WHERE "createdAt" IS NOT NULL AND "updatedAt" IS NOT NULL`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []outboxRow
	for rows.Next() {
		var r outboxRow
		if err := rows.Scan(&r.ID, &r.Kind, &r.To, &r.Subject, &r.BodyHTML, &r.ReplyTo, &r.Priority, &r.IdempotencyKey,
			&r.Status, &r.Attempts, &r.MaxAttempts, &r.LastError, &r.SentAt, &r.NextAttemptAt); err != nil {
			t.Fatal(err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	slices.SortFunc(out, func(a, b outboxRow) int {
		return strings.Compare(a.Kind+"\x00"+a.To+"\x00"+deref(a.IdempotencyKey), b.Kind+"\x00"+b.To+"\x00"+deref(b.IdempotencyKey))
	})
	return out
}

func deref(p *string) string {
	if p == nil {
		return "<nil>"
	}
	return *p
}
