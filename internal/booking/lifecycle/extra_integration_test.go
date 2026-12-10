package lifecycle_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/booking"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/booking/checkin"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/booking/lifecycle"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

func TestIntegrazioneMarkCheckedInConcorrente(t *testing.T) {
	e := newEnv(t, nil, lifecycle.RetryPolicy{})
	start, end := slot(1, 9)
	b := e.book(t, auth.RoleStudente, 1, start, end)

	const n = 16
	var ok atomic.Int32
	var wg sync.WaitGroup
	for range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			done, err := lifecycle.MarkCheckedIn(context.Background(), e.pool, int64(b.ID), time.Now())
			if err != nil {
				t.Error(err)
				return
			}
			if done {
				ok.Add(1)
			}
		}()
	}
	wg.Wait()
	if ok.Load() != 1 {
		t.Fatalf("check-in riusciti %d, atteso 1", ok.Load())
	}
	if again, _ := lifecycle.MarkCheckedIn(context.Background(), e.pool, int64(b.ID), time.Now()); again {
		t.Fatal("un secondo check-in è passato")
	}
}

func TestIntegrazioneSwap(t *testing.T) {
	e := newEnv(t, nil, lifecycle.RetryPolicy{})
	ctx := context.Background()
	s1, e1 := slot(2, 9)
	s2, e2 := slot(3, 14)
	a := e.book(t, auth.RoleStudente, 1, s1, e1)
	b := e.book(t, auth.RoleDocente, 2, s2, e2.Add(time.Hour))

	na, nb, err := e.svc.Swap(ctx, e.pool, int64(a.ID), int64(b.ID))
	if err != nil {
		t.Fatal(err)
	}
	if na.RoomId != 2 || !na.StartTime.Equal(s2) || nb.RoomId != 1 || !nb.StartTime.Equal(s1) {
		t.Fatalf("scambio sbagliato: a=%+v b=%+v", na, nb)
	}
	if *na.Status != tenantdb.EnumBookingsStatusConfirmed || na.UserId != a.UserId {
		t.Fatalf("a dopo lo scambio: %+v", na)
	}

	var le *lifecycle.Error
	if _, _, err := e.svc.Swap(ctx, e.pool, int64(a.ID), 999); !errors.As(err, &le) || le.Status != 404 {
		t.Fatalf("inesistente: %v", err)
	}
	if _, err := e.pool.Exec(ctx, `UPDATE bookings SET "checkedInAt" = now() WHERE id = $1`, b.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.svc.Swap(ctx, e.pool, int64(a.ID), int64(b.ID)); !errors.As(err, &le) || le.Code != "CHECKED_IN" {
		t.Fatalf("con check-in: %v", err)
	}
}

// Scambi incrociati concorrenti sulle stesse due prenotazioni: i lock e i
// retry li serializzano, nessuno resta a metà (A mai lasciata "cancelled").
func TestIntegrazioneSwapConcorrente(t *testing.T) {
	e := newEnv(t, nil, lifecycle.DefaultRetry)
	ctx := context.Background()
	s1, e1 := slot(2, 9)
	s2, e2 := slot(2, 11)
	a := e.book(t, auth.RoleStudente, 1, s1, e1)
	b := e.book(t, auth.RoleDocente, 1, s2, e2)
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			x, y := int64(a.ID), int64(b.ID)
			if i%2 == 1 {
				x, y = y, x
			}
			if _, _, err := e.svc.Swap(ctx, e.pool, x, y); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if n := e.count(t, `SELECT count(*) FROM bookings WHERE status = 'confirmed'`); n != 2 {
		t.Fatalf("confermate %d, attese 2", n)
	}
}

func TestIntegrazioneBulkCancel(t *testing.T) {
	e := newEnv(t, nil, lifecycle.RetryPolicy{})
	ctx := context.Background()
	s1, e1 := slot(2, 9)
	s2, e2 := slot(2, 11)
	a := e.book(t, auth.RoleStudente, 1, s1, e1)
	b := e.book(t, auth.RoleStudente, 3, s2, e2) // aula con approvazione: in attesa
	done, err := e.svc.BulkCancel(ctx, e.pool, []int64{int64(a.ID), int64(b.ID), 999}, "Chiusura", booking.MailCancellation)
	if err != nil {
		t.Fatal(err)
	}
	if len(done) != 1 || done[0].ID != a.ID || *done[0].CancelReason != "Chiusura" {
		t.Fatalf("annullate: %+v", done)
	}
	if n := e.count(t, `SELECT count(*) FROM bookings WHERE id = $1 AND status = 'pending_approval'`, b.ID); n != 1 {
		t.Fatal("la richiesta in attesa è stata annullata")
	}
}

func TestIntegrazioneSerie(t *testing.T) {
	e := newEnv(t, nil, lifecycle.RetryPolicy{})
	ctx := context.Background()
	var occ []lifecycle.Occurrence
	for i := range 3 {
		s, en := slot(7*(i+1), 10)
		occ = append(occ, lifecycle.Occurrence{Start: s, End: en})
	}
	// La seconda occorrenza è occupata nel frattempo: viene saltata.
	e.book(t, auth.RoleDocente, 1, occ[1].Start, occ[1].End)
	mailsBefore := e.count(t, `SELECT count(*) FROM mail_outbox`)
	checks, err := e.svc.CheckOccurrences(ctx, e.pool, user(auth.RoleStudente), 1, "", occ)
	if err != nil {
		t.Fatal(err)
	}
	if !checks[0].Valid || checks[1].Valid || checks[1].Code != "BOOKING_CONFLICT" {
		t.Fatalf("prevalidazione: %+v", checks)
	}
	res, err := e.svc.BookSeries(ctx, e.pool, lifecycle.SeriesInput{
		Actor: user(auth.RoleStudente), RoomID: 1, Occurrences: occ,
		Rule: lifecycle.SeriesRule{Frequency: "weekly", Interval: 1, ByWeekday: []byte(`["MO"]`),
			StartDate: occ[0].Start, EndDate: occ[2].Start, ExcludeDates: []byte(`[]`)},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Created) != 2 || res.Status != lifecycle.StatusConfirmed {
		t.Fatalf("serie: %+v", res)
	}
	if n := e.count(t, `SELECT count(*) FROM mail_outbox`); n != mailsBefore {
		t.Fatalf("una serie confermata non manda mail, trovate %d in più", n-mailsBefore)
	}
	n, err := e.svc.CancelSeries(ctx, e.pool, res.Series.ID)
	if err != nil || n != 2 {
		t.Fatalf("CancelSeries: %d %v", n, err)
	}
	if c := e.count(t, `SELECT count(*) FROM booking_recurrences`); c != 0 {
		t.Fatal("serie non eliminata")
	}
	if c := e.count(t, `SELECT count(*) FROM bookings WHERE "cancelReason" = 'Cancellazione serie ricorrente' AND "recurrenceId" IS NULL`); c != 2 {
		t.Fatalf("occorrenze annullate %d", c)
	}

	// Aula con approvazione: una sola notifica agli admin per la serie.
	res, err = e.svc.BookSeries(ctx, e.pool, lifecycle.SeriesInput{
		Actor: user(auth.RoleStudente), RoomID: 3, Occurrences: occ,
		Rule: lifecycle.SeriesRule{Frequency: "weekly", Interval: 1, StartDate: occ[0].Start, EndDate: occ[2].Start, ExcludeDates: []byte(`[]`)},
	})
	if err != nil || res.Status != lifecycle.StatusPendingApproval || len(res.Created) != 3 {
		t.Fatalf("serie in attesa: %+v %v", res, err)
	}
	if n := e.count(t, `SELECT count(*) FROM mail_outbox`); n != mailsBefore+1 {
		t.Fatalf("notifiche agli admin %d, attesa 1", n-mailsBefore)
	}
}

func TestIntegrazioneSweepGhosts(t *testing.T) {
	e := newEnv(t, nil, lifecycle.RetryPolicy{})
	ctx := context.Background()
	// Aula 1 con check-in, aula 2 senza: solo la prima prenotazione scaduta
	// senza check-in viene annullata.
	if _, err := e.pool.Exec(ctx, `
		INSERT INTO bookings ("userId", "roomId", "startTime", "endTime", status, origin, "checkedInAt", "createdAt", "updatedAt") VALUES
		  (2, 1, now() - interval '30 minutes', now() - interval '10 minutes', 'confirmed', 'manual', NULL, now(), now()),
		  (2, 2, now() - interval '30 minutes', now() + interval '30 minutes', 'confirmed', 'manual', NULL, now(), now()),
		  (3, 1, now() - interval '3 hours', now() - interval '2 hours', 'confirmed', 'manual', now(), now(), now()),
		  (3, 1, now() - interval '5 minutes', now() + interval '1 hour', 'confirmed', 'manual', NULL, now(), now())`); err != nil {
		t.Fatal(err)
	}
	n, err := e.svc.SweepGhosts(ctx, e.pool, lifecycle.SweepGhostsInput{Thresholds: checkin.Default, MailEnabled: true})
	if err != nil || n != 1 {
		t.Fatalf("SweepGhosts: %d %v", n, err)
	}
	if c := e.count(t, `SELECT count(*) FROM bookings WHERE status = 'cancelled' AND "cancelReason" = $1 AND "autoCancelledAt" IS NOT NULL AND "roomId" = 1`, lifecycle.GhostReason); c != 1 {
		t.Fatalf("annullate %d", c)
	}
	if e.mailer.Calls() != 1 {
		t.Fatalf("mail %d, attesa 1", e.mailer.Calls())
	}
	if n, _ := e.svc.SweepGhosts(ctx, e.pool, lifecycle.SweepGhostsInput{Thresholds: checkin.Default}); n != 0 {
		t.Fatalf("secondo giro: %d", n)
	}
}

type fakeReminder struct{ ids []int64 }

func (f *fakeReminder) Reminder(ctx context.Context, db tenantdb.DBTX, id int64) error {
	f.ids = append(f.ids, id)
	_, err := db.Exec(ctx, `INSERT INTO mail_outbox (id, kind, "to", subject, "bodyHtml", status, attempts, "nextAttemptAt", "createdAt", "updatedAt")
		VALUES (gen_random_uuid(), 'reminder', 'x@test.local', 's', 'h', 'pending', 0, now(), now(), now())`)
	return err
}

func TestIntegrazioneSendReminders(t *testing.T) {
	e := newEnv(t, nil, lifecycle.RetryPolicy{})
	ctx := context.Background()
	if _, err := e.pool.Exec(ctx, `
		UPDATE users SET "notifyOnReminder" = false WHERE id = 3;
		INSERT INTO bookings ("userId", "roomId", "startTime", "endTime", status, origin, "createdAt", "updatedAt") VALUES
		  (2, 1, now() + interval '60 minutes', now() + interval '120 minutes', 'confirmed', 'manual', now(), now()),
		  (3, 2, now() + interval '60 minutes', now() + interval '120 minutes', 'confirmed', 'manual', now(), now()),
		  (2, 2, now() + interval '3 hours', now() + interval '4 hours', 'confirmed', 'manual', now(), now())`); err != nil {
		t.Fatal(err)
	}
	f := &fakeReminder{}
	n, err := e.svc.SendReminders(ctx, e.pool, f)
	if err != nil || n != 1 || len(f.ids) != 1 {
		t.Fatalf("SendReminders: %d %v %v", n, err, f.ids)
	}
	if c := e.count(t, `SELECT count(*) FROM bookings WHERE "reminderSentAt" IS NOT NULL`); c != 2 {
		t.Fatalf("marcate %d, attese 2 (anche chi non vuole il promemoria)", c)
	}
	if n, _ := e.svc.SendReminders(ctx, e.pool, f); n != 0 {
		t.Fatalf("promemoria ripetuti: %d", n)
	}
}
