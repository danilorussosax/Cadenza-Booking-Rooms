package main

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/tenancy"
)

// fakeClock è l'orologio controllato dei test dei job.
type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *fakeClock) Set(t time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = t
}

// mapJobConns presta le connessioni da un pool per istituto.
type mapJobConns map[uuid.UUID]*pgxpool.Pool

func (m mapJobConns) Acquire(ctx context.Context, id uuid.UUID) (TenantDB, func(), error) {
	p, ok := m[id]
	if !ok {
		return nil, nil, fmt.Errorf("istituto %s sconosciuto", id)
	}
	c, err := p.Acquire(ctx)
	if err != nil {
		return nil, nil, err
	}
	return c, c.Release, nil
}

type staticInstitutes []JobTenant

func (s staticInstitutes) ActiveInstitutes(context.Context) ([]JobTenant, error) { return s, nil }

func mustTenant(t testing.TB, slug string) JobTenant {
	t.Helper()
	id := uuid.NewV4()
	info, err := tenancy.New(tenancy.Spec{ID: id.String(), Slug: slug, Status: tenancy.StatusActive, TimeZone: "Europe/Rome"})
	if err != nil {
		t.Fatal(err)
	}
	return JobTenant{ID: id, Info: info}
}

func mustExec(t testing.TB, pool *pgxpool.Pool, sql string, args ...any) {
	t.Helper()
	if _, err := pool.Exec(context.Background(), sql, args...); err != nil {
		t.Fatalf("%v\n%s", err, sql)
	}
}

func scalarID(t testing.TB, pool *pgxpool.Pool, sql string, args ...any) int64 {
	t.Helper()
	var id int64
	if err := pool.QueryRow(context.Background(), sql, args...).Scan(&id); err != nil {
		t.Fatalf("%v\n%s", err, sql)
	}
	return id
}

// jobsSeed è lo stato iniziale dei job: dati identici (id compresi) in ogni
// database su cui si applica, relativi all'istante now nel fuso di Roma.
type jobsSeed struct {
	bookings map[string]int64
	loans    map[string]int64
	waitlist map[string]int64
}

var rome = func() *time.Location {
	l, err := time.LoadLocation("Europe/Rome")
	if err != nil {
		panic(err)
	}
	return l
}()

// seedJobs popola un database di istituto con un caso per ogni ramo dei job.
func seedJobs(t testing.TB, pool *pgxpool.Pool, now time.Time, name string) jobsSeed {
	t.Helper()
	s := jobsSeed{bookings: map[string]int64{}, loans: map[string]int64{}, waitlist: map[string]int64{}}
	ts := now.Add(-48 * time.Hour) // createdAt/updatedAt dei dati iniziali

	mustExec(t, pool, `INSERT INTO institutes (id, name, timezone, "createdAt", "updatedAt") VALUES (1, $1, 'Europe/Rome', $2, $2)`, name, ts)
	// Posta attiva (SMTP del database): nessun invio vero, solo righe in coda.
	mustExec(t, pool, `INSERT INTO mail_settings (id, "isEnabled", host, port, "createdAt", "updatedAt") VALUES (1, true, '127.0.0.1', 1, $1, $1)`, ts)
	bld := scalarID(t, pool, `INSERT INTO buildings ("instituteId", name, "checkInDefault", "createdAt", "updatedAt") VALUES (1, 'Sede', true, $1, $1) RETURNING id`, ts)
	rooms := map[string]int64{}
	for _, r := range []struct {
		name    string
		require *bool
	}{{"A1", nil}, {"A2", new(false)}, {"A3", new(true)}, {"A4", nil}} {
		rooms[r.name] = scalarID(t, pool, `INSERT INTO rooms ("buildingId", name, floor, capacity, "requireCheckIn", "createdAt", "updatedAt") VALUES ($1, $2, 'Terra', 10, $3, $4, $4) RETURNING id`,
			bld, r.name, r.require, ts)
	}
	users := map[string]int64{}
	for _, u := range []struct {
		key, email string
		notif, rem *bool
		deleted    bool
	}{
		{"mario", "mario@test.local", nil, nil, false},
		{"noRem", "norem@test.local", nil, new(false), false},
		{"noMail", "nomail@test.local", new(false), nil, false},
		{"canc", "canc@test.local", nil, nil, true},
		{"w1", "w1@test.local", nil, nil, false},
		{"w2", "w2@test.local", nil, nil, false},
	} {
		def := func(p *bool) bool { return p == nil || *p }
		var del any
		if u.deleted {
			del = ts
		}
		users[u.key] = scalarID(t, pool, `INSERT INTO users (email, "firstName", "lastName", role, status, matricola, "isActive", "emailNotifications", "notifyOnReminder", "deletedAt", "createdAt", "updatedAt")
			VALUES ($1, initcap($2), 'Rossi', 'studente', 'approved', upper($2), true, $3, $4, $5, $6, $6) RETURNING id`,
			u.email, u.key, def(u.notif), def(u.rem), del, ts)
	}

	bk := func(key, user, room string, start time.Time, minutes int, extra string) {
		s.bookings[key] = scalarID(t, pool, `INSERT INTO bookings ("userId", "roomId", "startTime", "endTime", type, purpose, status, "createdAt", "updatedAt")
			VALUES ($1, $2, $3, $4, 'lezione', $5, 'confirmed', $6, $6) RETURNING id`,
			users[user], rooms[room], start, start.Add(time.Duration(minutes)*time.Minute), "Prova "+key, ts)
		if extra != "" {
			mustExec(t, pool, `UPDATE bookings SET `+extra+` WHERE id = $1`, s.bookings[key])
		}
	}
	// Promemoria: finestra 55–65 minuti.
	bk("promemoria", "mario", "A1", now.Add(60*time.Minute), 60, "")
	bk("noPromemoria", "noRem", "A2", now.Add(56*time.Minute), 4, "")
	bk("noEmail", "noMail", "A3", now.Add(64*time.Minute), 30, "")
	bk("utenteCancellato", "canc", "A4", now.Add(58*time.Minute), 30, "")
	bk("lontana", "mario", "A1", now.Add(3*time.Hour), 30, "")
	bk("giàAvvisata", "mario", "A2", now.Add(61*time.Minute+30*time.Second), 20, `"reminderSentAt" = "createdAt"`)
	// Check-in mancati (tolleranza 15 minuti).
	bk("fantasma", "mario", "A1", now.Add(-30*time.Minute), 25, "")
	bk("fantasmaSenzaUtente", "canc", "A3", now.Add(-40*time.Minute), 30, "")
	bk("senzaCheckIn", "mario", "A2", now.Add(-40*time.Minute), 30, "")
	bk("conCheckIn", "mario", "A4", now.Add(-35*time.Minute), 30, `"checkedInAt" = "startTime"`)
	bk("inTolleranza", "mario", "A3", now.Add(-10*time.Minute), 9, "")

	// Lista d'attesa: una voce avvisata e scaduta, il successivo in coda.
	slotStart := now.Add(5 * time.Hour)
	wl := func(key, user string, pos int, extra string) {
		s.waitlist[key] = scalarID(t, pool, `INSERT INTO booking_waitlist ("userId", "roomId", "startTime", "endTime", "position", type, purpose, "createdAt", "updatedAt")
			VALUES ($1, $2, $3, $4, $5, 'studio_individuale', 'Studio', $6, $6) RETURNING id`,
			users[user], rooms["A1"], slotStart, slotStart.Add(time.Hour), pos, ts)
		if extra != "" {
			mustExec(t, pool, `UPDATE booking_waitlist SET `+extra+` WHERE id = $1`, s.waitlist[key])
		}
	}
	wl("scaduta", "w1", 1, fmt.Sprintf(`"notifiedAt" = '%s', "expiresAt" = '%s'`,
		now.Add(-40*time.Minute).Format(time.RFC3339Nano), now.Add(-10*time.Minute).Format(time.RFC3339Nano)))
	wl("successiva", "w2", 2, "")

	// Prestiti: "oggi" nel fuso dell'istituto.
	today := now.In(rome)
	day := func(d int) string {
		return time.Date(today.Year(), today.Month(), today.Day()+d, 0, 0, 0, 0, time.UTC).Format("2006-01-02")
	}
	loanN := 0
	ln := func(key, user string, from, to int, status string) {
		loanN++
		instr := scalarID(t, pool, `INSERT INTO instruments (name, code, "createdAt", "updatedAt") VALUES ($1, $2, $3, $3) RETURNING id`,
			"Violino "+key, fmt.Sprintf("V%02d", loanN), ts)
		s.loans[key] = scalarID(t, pool, `INSERT INTO instrument_loans ("instrumentId", "userId", "fromDate", "toDate", status, "createdAt", "updatedAt")
			VALUES ($1, $2, $3, $4, $5, $6, $6) RETURNING id`, instr, users[user], day(from), day(to), status, ts)
	}
	ln("scadeDomani", "mario", -5, 1, "active")
	ln("scadeDopodomani", "mario", -5, 2, "active")
	ln("scadeFra3", "mario", -5, 3, "active")
	ln("promemoriaSenzaUtente", "canc", -5, 2, "active")
	ln("scaduto", "mario", -10, -1, "active")
	ln("scadutoSenzaUtente", "canc", -10, -2, "active")
	ln("scadeOggi", "mario", -3, 0, "active")
	ln("richiesto", "mario", 1, 2, "requested")

	// Registro di audit: righe oltre i 730 giorni e una recente.
	for i, age := range []int{800, 760, 731, 10} {
		at := now.AddDate(0, 0, -age).Add(time.Duration(i) * time.Second)
		mustExec(t, pool, `INSERT INTO audit_log ("actorId", action, "targetType", "targetId", path, "statusCode", payload, response, ip, "userAgent", "rowHash", "prevHash", "createdAt", "updatedAt")
			VALUES ($1, 'POST', 'booking', $2::int, $3, 201, $4, $5, '127.0.0.1', 'Mozilla <5.0> & "x"', 'h' || $2::int, NULL, $6, $6)`,
			users["mario"], i+1, fmt.Sprintf("/api/bookings/%d", i), fmt.Sprintf(`{"roomId":%d,"note":"è <b>","list":[1,2.5,1e21]}`, i), `{"ok":true}`, at)
	}
	mustExec(t, pool, `INSERT INTO rate_limit_buckets (key, hits, "resetAt") VALUES ('vecchio', 3, $1), ('attivo', 1, $2)`, now.Add(-time.Minute), now.Add(time.Minute))
	// Una mail inviata 40 giorni fa e una 10 giorni fa (pulizia della coda).
	mustExec(t, pool, `INSERT INTO mail_outbox (id, kind, "to", subject, "bodyHtml", status, "sentAt", "nextAttemptAt", "createdAt", "updatedAt") VALUES
		('00000000-0000-4000-8000-000000000001', 'test', 'a@test.local', 's', 'b', 'sent', $1, $1, $1, $1),
		('00000000-0000-4000-8000-000000000002', 'test', 'b@test.local', 's', 'b', 'sent', $2, $2, $2, $2)`,
		now.AddDate(0, 0, -40), now.AddDate(0, 0, -10))
	return s
}

// dumpTables restituisce il contenuto delle tabelle toccate dai job, riga per
// riga in JSON (mail_outbox senza id e in ordine di chiave).
func dumpTables(t testing.TB, pool *pgxpool.Pool) map[string][]map[string]any {
	t.Helper()
	out := map[string][]map[string]any{}
	for table, order := range map[string]string{
		"bookings":           "id",
		"booking_waitlist":   "id",
		"instrument_loans":   "id",
		"mail_outbox":        `"idempotencyKey" NULLS FIRST, "to", subject`,
		"audit_log":          "id",
		"rate_limit_buckets": "key",
	} {
		var raw []byte
		if err := pool.QueryRow(context.Background(),
			`SELECT coalesce(jsonb_agg(to_jsonb(x) - 'id' ORDER BY `+order+`), '[]') FROM `+table+` x`).Scan(&raw); err != nil {
			t.Fatal(err)
		}
		var rows []map[string]any
		if err := json.Unmarshal(raw, &rows); err != nil {
			t.Fatal(err)
		}
		if table != "mail_outbox" {
			// L'id resta per le tabelle con id seriale (uguale nei due database).
			var ids []int64
			if err := pool.QueryRow(context.Background(), `SELECT coalesce(array_agg(id ORDER BY `+order+`), '{}') FROM `+table).Scan(&ids); err == nil {
				for i := range rows {
					rows[i]["id"] = ids[i]
				}
			}
		}
		out[table] = rows
	}
	return out
}
