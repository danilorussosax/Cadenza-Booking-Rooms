package validate

import (
	"context"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/booking"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/tenancy"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/testpg"
)

// countingDB conta i round trip verso il database.
type countingDB struct {
	tenantdb.DBTX
	n atomic.Int64
}

func (c *countingDB) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	c.n.Add(1)
	return c.DBTX.Exec(ctx, sql, args...)
}

func (c *countingDB) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	c.n.Add(1)
	return c.DBTX.Query(ctx, sql, args...)
}

func (c *countingDB) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	c.n.Add(1)
	return c.DBTX.QueryRow(ctx, sql, args...)
}

func insertBooking(t *testing.T, pool *pgxpool.Pool, id, user, room int, s, e time.Time, origin string) {
	t.Helper()
	_, err := pool.Exec(context.Background(), `INSERT INTO bookings (id, "userId", "roomId", "startTime", "endTime", status, origin, "createdAt", "updatedAt")
		VALUES ($1, $2, $3, $4, $5, 'confirmed', $6, now(), now())`, id, user, room, s, e, origin)
	if err != nil {
		t.Fatal(err)
	}
}

func user(id int64) auth.User {
	for _, u := range seedUsers {
		if u.ID == id {
			return u
		}
	}
	panic("utente sconosciuto")
}

func TestIntegrazioneValidazione(t *testing.T) {
	pool := testpg.TenantDB(t)
	seedBase(t, pool)
	ctx := context.Background()
	// Giovedì 25/3 e lunedì 29/3 (dopo il passaggio all'ora legale).
	gio := func(h, m int) time.Time { return local(2027, 3, 25, h, m) }
	lun := func(h, m int) time.Time { return local(2027, 3, 29, h, m) }
	insertBooking(t, pool, 1, 4, 2, gio(10, 0), gio(11, 0), "manual")     // aula 2 occupata
	insertBooking(t, pool, 2, 3, 1, gio(10, 30), gio(11, 30), "manual")   // utente 3 in aula 1
	insertBooking(t, pool, 3, 3, 12, lun(9, 0), lun(10, 0), "manual")     // intervallo minimo
	insertBooking(t, pool, 4, 3, 12, lun(16, 0), lun(17, 0), "monte_ore") // non conta per le quote
	insertBooking(t, pool, 5, 3, 7, lun(14, 0), lun(15, 30), "manual")    // fascia pomeridiana

	v := New(WithClock(func() time.Time { return nowSpring }))
	casi := []struct {
		nome  string
		req   booking.Request
		msgs  []string
		codes []string
	}{
		{
			nome: "valida",
			req:  booking.Request{User: user(3), RoomID: 2, Start: gio(14, 0), End: gio(15, 0), Type: booking.TypeLezione},
		},
		{
			nome: "aula inesistente: solo quel motivo",
			req:  booking.Request{User: user(3), RoomID: 999, Start: gio(10, 0), End: gio(9, 0)},
			msgs: []string{"Aula non trovata"}, codes: []string{""},
		},
		{
			nome: "aula cancellata",
			req:  booking.Request{User: user(3), RoomID: 9, Start: gio(16, 0), End: gio(17, 0)},
			msgs: []string{"Aula non trovata"}, codes: []string{""},
		},
		{
			nome: "date mancanti",
			req:  booking.Request{User: user(3), RoomID: 2},
			msgs: []string{"Date non valide"}, codes: []string{""},
		},
		{
			nome: "ordine dei motivi",
			req: booking.Request{User: user(6), RoomID: 5, Start: nowSpring.Add(-time.Hour), End: nowSpring.Add(-time.Hour + 20*time.Minute),
				Type: booking.TypeStudioIndividuale},
			msgs: []string{
				"Non puoi prenotare nel passato",
				"Il tuo corso non è abilitato a prenotare questa aula",
				"Durata minima prenotazione: 30 minuti",
				"Durata minima per lo studio individuale: 60 minuti",
				"Devi prenotare almeno 1 ore prima dell'inizio",
			},
			codes: []string{"", "", "", "", ""},
		},
		{
			nome: "conflitti",
			req:  booking.Request{User: user(3), RoomID: 2, Start: gio(10, 0), End: gio(11, 0)},
			msgs: []string{
				"Aula già prenotata in questa fascia oraria",
				"Hai già una prenotazione in un'altra aula in questa fascia oraria",
			},
			codes: []string{CodeBookingConflict, CodeUserLogicalConflict},
		},
		{
			nome:  "conflitti con bypassQuotas",
			req:   booking.Request{User: user(3), RoomID: 2, Start: gio(10, 0), End: gio(11, 0), BypassQuotas: true},
			msgs:  []string{"Aula già prenotata in questa fascia oraria"},
			codes: []string{CodeBookingConflict},
		},
		{
			nome: "modifica della propria prenotazione",
			req:  booking.Request{User: user(3), RoomID: 1, Start: gio(10, 30), End: gio(11, 30), IgnoreBookingID: ptr[int64](2)},
		},
		{
			// Lunedì: 1 h in aula 12 (pianoforte a coda), 1,5 h in aula 7, la
			// prenotazione del monte ore non conta.
			nome: "intervallo minimo e quote",
			req:  booking.Request{User: user(3), RoomID: 1, Start: lun(10, 10), End: lun(11, 40)},
			msgs: []string{
				"Devono passare almeno 30 minuti tra una prenotazione e l'altra (gap attuale: 10 min)",
				"Quota giornaliero superata per globale: max 3h, già usate 2.5h",
				`Quota giornaliero superata per strumentazione "pianoforte_a_coda": max 2h, già usate 1.0h`,
			},
			codes: []string{CodeMinIntervalViolated, CodeQuotaExceededGlobal, CodeQuotaExceededEquipment},
		},
		{
			nome: "fascia pomeridiana",
			req:  booking.Request{User: user(3), RoomID: 2, Start: lun(15, 0), End: lun(16, 30)},
			msgs: []string{
				"Hai già una prenotazione in un'altra aula in questa fascia oraria",
				"Quota giornaliero superata per globale: max 3h, già usate 2.5h",
				"Fascia pomeridiana (14:00-18:00): max 1.5h, già prenotate 1.5h",
			},
			codes: []string{CodeUserLogicalConflict, CodeQuotaExceededGlobal, ""},
		},
		{
			nome: "admin: niente limiti quantitativi",
			req:  booking.Request{User: user(1), RoomID: 12, Start: lun(9, 0), End: lun(19, 0)},
			msgs: []string{"Aula già prenotata in questa fascia oraria"}, codes: []string{CodeBookingConflict},
		},
		{
			nome: "ruolo non ammesso",
			req:  booking.Request{User: user(3), RoomID: 3, Start: gio(16, 0), End: gio(17, 0)},
			msgs: []string{"Il tuo ruolo (studente) non può prenotare questa aula"}, codes: []string{""},
		},
		{
			nome: "venerdì santo",
			req:  booking.Request{User: user(2), RoomID: 2, Start: local(2027, 3, 26, 10, 0), End: local(2027, 3, 26, 11, 0)},
			msgs: []string{"Prenotazione non consentita: Venerdì santo"}, codes: []string{""},
		},
	}
	for _, c := range casi {
		t.Run(c.nome, func(t *testing.T) {
			res, err := v.Validate(ctx, pool, c.req)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(res.Messages(), nonNil(c.msgs)) || !reflect.DeepEqual(res.Codes(), nonNil(c.codes)) {
				t.Errorf("\n got  %q %q\n want %q %q", res.Messages(), res.Codes(), c.msgs, c.codes)
			}
			if res.Valid() != (len(c.msgs) == 0) {
				t.Errorf("Valid() = %v", res.Valid())
			}
		})
	}

	t.Run("regola mancante", func(t *testing.T) {
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(ctx) }()
		if _, err := tx.Exec(ctx, `DELETE FROM booking_rules WHERE role = 'docente'`); err != nil {
			t.Fatal(err)
		}
		res, err := v.Validate(ctx, tx, booking.Request{User: user(2), RoomID: 2, Start: gio(9, 0), End: gio(8, 0)})
		if err != nil {
			t.Fatal(err)
		}
		if want := []string{"Nessuna regola configurata per il ruolo docente"}; !reflect.DeepEqual(res.Messages(), want) {
			t.Errorf("%q, atteso %q", res.Messages(), want)
		}
	})

	t.Run("fuso dal tenant", func(t *testing.T) {
		// Le 07:30 di Roma sono le 15:30 a Tokyo: fuori fascia a Roma, dentro a Tokyo.
		req := booking.Request{User: user(2), RoomID: 2, Start: gio(7, 0), End: gio(8, 0)}
		res, err := v.Validate(ctx, pool, req)
		if err != nil || res.Valid() {
			t.Fatalf("Roma: %v %q", err, res.Messages())
		}
		tn, err := tenancy.New(tenancy.Spec{ID: "00000000-0000-4000-8000-000000000001", Slug: "tokyo",
			Status: tenancy.StatusActive, TimeZone: "Asia/Tokyo"})
		if err != nil {
			t.Fatal(err)
		}
		res, err = v.Validate(tenancy.NewContext(ctx, tn), pool, req)
		if err != nil || !res.Valid() {
			t.Fatalf("Tokyo: %v %q", err, res.Messages())
		}
	})
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// TestIntegrazioneBatch verifica che il lotto dia gli stessi esiti delle
// validazioni singole con meno round trip (niente N+1 sulle ricorrenze).
func TestIntegrazioneBatch(t *testing.T) {
	pool := testpg.TenantDB(t)
	seedData(t, pool)
	ctx := context.Background()
	v := New(WithClock(func() time.Time { return nowSpring }))

	// Una ricorrenza settimanale di 8 occorrenze con quote per attrezzatura,
	// tipo aula ed edificio.
	var reqs []booking.Request
	for i := range 8 {
		s := local(2027, 3, 25+7*i, 16, 0)
		reqs = append(reqs, booking.Request{User: user(3), RoomID: 1, Start: s, End: s.Add(90 * time.Minute)})
	}
	single := &countingDB{DBTX: pool}
	var want []booking.Result
	for _, r := range reqs {
		res, err := v.Validate(ctx, single, r)
		if err != nil {
			t.Fatal(err)
		}
		want = append(want, res)
	}
	batched := &countingDB{DBTX: pool}
	b := v.Batch()
	for i, r := range reqs {
		res, err := b.Validate(ctx, batched, r)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(res, want[i]) {
			t.Errorf("occorrenza %d: lotto %q, singola %q", i, res.Messages(), want[i].Messages())
		}
	}
	// Dopo la prima: controlli, prenotazioni del periodo, prenotazioni vicine.
	perCall := (batched.n.Load() - (single.n.Load() / int64(len(reqs)))) / int64(len(reqs)-1)
	t.Logf("round trip: %d singole, %d in lotto (~%d per occorrenza dopo la prima)", single.n.Load(), batched.n.Load(), perCall)
	if perCall > 3 {
		t.Errorf("troppi round trip per occorrenza nel lotto: %d", perCall)
	}
	if single.n.Load()/int64(len(reqs)) > 10 {
		t.Errorf("troppi round trip per validazione singola: %d", single.n.Load()/int64(len(reqs)))
	}

	// Il lotto è sicuro per l'uso concorrente (go test -race).
	var wg sync.WaitGroup
	b2 := v.Batch()
	for _, r := range reqs {
		wg.Go(func() {
			if _, err := b2.Validate(ctx, pool, r); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
}

func TestIntegrazioneAlternative(t *testing.T) {
	pool := testpg.TenantDB(t)
	seedBase(t, pool)
	ctx := context.Background()
	gio := func(h, m int) time.Time { return local(2027, 3, 25, h, m) }
	insertBooking(t, pool, 1, 4, 2, gio(10, 0), gio(11, 0), "manual")

	s := NewSuggester(WithClock(func() time.Time { return nowSpring }))
	got, err := s.Alternatives(ctx, pool, booking.Request{User: user(3), RoomID: 2, Start: gio(10, 0), End: gio(11, 0)})
	if err != nil {
		t.Fatal(err)
	}
	// A: tre spostamenti; B: aula 12 (stessa capienza e tipo; la 3 non ammette
	// studenti, le altre sono di tipo diverso o senza capienza); C: il giorno
	// dopo è venerdì santo e il secondo non serve (già 3 alternative).
	want := []booking.Suggestion{
		{RoomID: 2, Start: gio(11, 30), End: gio(12, 30), Reason: ReasonShifted30After},
		{RoomID: 2, Start: gio(8, 30), End: gio(9, 30), Reason: ReasonShifted30Before},
		{RoomID: 2, Start: gio(12, 0), End: gio(13, 0), Reason: ReasonShifted60After},
		{RoomID: 12, Start: gio(10, 0), End: gio(11, 0), Reason: ReasonSimilarRoom},
	}
	if len(got) != len(want) {
		t.Fatalf("%d alternative, attese %d: %+v", len(got), len(want), got)
	}
	for i := range want {
		if got[i].RoomID != want[i].RoomID || !got[i].Start.Equal(want[i].Start) || !got[i].End.Equal(want[i].End) || got[i].Reason != want[i].Reason {
			t.Errorf("alternativa %d: %+v, attesa %+v", i, got[i], want[i])
		}
	}

	for _, c := range []booking.Request{
		{User: user(3), RoomID: 999, Start: gio(10, 0), End: gio(11, 0)},
		{User: user(3), RoomID: 2, Start: gio(10, 0), End: gio(10, 0)},
		{User: user(3), RoomID: 2},
	} {
		got, err := s.Alternatives(ctx, pool, c)
		if err != nil || got == nil || len(got) != 0 {
			t.Errorf("%+v: %v %v, attesa lista vuota", c, got, err)
		}
	}
}
