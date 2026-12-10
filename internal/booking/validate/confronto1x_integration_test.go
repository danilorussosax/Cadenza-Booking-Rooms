package validate

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/booking"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/testpg"
)

// EnvConfronto1x attiva il confronto con la 1.x: sullo stesso database tenant
// il test esegue la validateBooking e la findAlternatives vere della 1.x
// (testdata/confronto1x.js, con node e backend/node_modules) e il Validator e
// il Suggester Go, e confronta messaggi, codici e alternative caso per caso.
//
//	CADENZA_CONFRONTO_1X=1 CADENZA_TEST_DATABASE_URL=… go test ./internal/booking/validate -run Confronto1x
const EnvConfronto1x = "CADENZA_CONFRONTO_1X"

// caso1x è un caso nel formato dello script Node.
type caso1x struct {
	Now             time.Time `json:"now"`
	User            user1x    `json:"user"`
	RoomID          int64     `json:"roomId"`
	Start           time.Time `json:"start"`
	End             time.Time `json:"end"`
	Type            *string   `json:"type"`
	IgnoreBookingID *int64    `json:"ignoreBookingId"`
	BypassQuotas    bool      `json:"bypassQuotas"`
	BypassAdvance   bool      `json:"bypassAdvance"`
	BypassPastDates bool      `json:"bypassPastDates"`
	BypassDuration  bool      `json:"bypassDuration"`
	label           string    // descrizione per i messaggi di errore
}

type user1x struct {
	ID       int64  `json:"id"`
	Role     string `json:"role"`
	CourseID *int64 `json:"courseId"`
}

type lotto1x struct {
	Cache bool     `json:"cache"`
	Cases []caso1x `json:"cases"`
}

type esito1x struct {
	Issues []struct {
		Message string  `json:"message"`
		Code    *string `json:"code"`
	} `json:"issues"`
	Suggestions []struct {
		RoomID    int64  `json:"roomId"`
		StartTime string `json:"startTime"`
		EndTime   string `json:"endTime"`
		Reason    string `json:"reason"`
	} `json:"suggestions"`
	Error string `json:"error"`
}

func (c caso1x) request() booking.Request {
	r := booking.Request{
		User:   auth.User{ID: c.User.ID, Role: c.User.Role, CourseID: c.User.CourseID},
		RoomID: c.RoomID, Start: c.Start, End: c.End, IgnoreBookingID: c.IgnoreBookingID,
		BypassQuotas: c.BypassQuotas, BypassAdvance: c.BypassAdvance,
		BypassPastDates: c.BypassPastDates, BypassDuration: c.BypassDuration,
	}
	if c.Type != nil {
		r.Type = *c.Type
	}
	return r
}

func (c caso1x) String() string {
	b, _ := json.Marshal(c)
	return c.label + " " + string(b)
}

// requireConfronto1x salta il test se il confronto non è richiesto o se
// mancano node e i moduli della 1.x; restituisce la radice del repository.
func requireConfronto1x(t *testing.T) (root, nodeBin string) {
	t.Helper()
	if os.Getenv(EnvConfronto1x) == "" {
		t.Skipf("%s non impostata: confronto con la 1.x saltato", EnvConfronto1x)
	}
	if os.Getenv(testpg.EnvURL) == "" {
		t.Skipf("%s non impostata: test PostgreSQL saltato", testpg.EnvURL)
	}
	nodeBin, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node non trovato: confronto con la 1.x saltato")
	}
	root, err = filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "backend", "node_modules")); err != nil {
		t.Skip("backend/node_modules assente (npm ci in backend/): confronto con la 1.x saltato")
	}
	return root, nodeBin
}

// run1x esegue lo script Node sui lotti con il fuso dell'istituto instTZ e il
// fuso del processo procTZ.
func run1x(t *testing.T, root, nodeBin string, pool *pgxpool.Pool, mode, instTZ, procTZ string, lotti []lotto1x) [][]esito1x {
	t.Helper()
	in, err := json.Marshal(map[string]any{"mode": mode, "batches": lotti})
	if err != nil {
		t.Fatal(err)
	}
	cc := pool.Config().ConnConfig
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, nodeBin, filepath.Join("testdata", "confronto1x.js"), root)
	cmd.Env = append(os.Environ(),
		"NODE_ENV=test", "DB_DIALECT=postgres", "DB_LOGGING=false",
		"DB_HOST="+cc.Host, "DB_PORT="+strconv.Itoa(int(cc.Port)),
		"DB_NAME="+cc.Database, "DB_USER="+cc.User, "DB_PASSWORD="+cc.Password,
		"INSTITUTION_TZ="+instTZ, "TZ="+procTZ,
	)
	cmd.Stdin = bytes.NewReader(in)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("node %s: %v\n%s", mode, err, stderr.String())
	}
	var out [][]esito1x
	if err := json.Unmarshal(stdout.Bytes(), &out); err != nil {
		t.Fatalf("uscita di node: %v\n%.2000s", err, stdout.String())
	}
	return out
}

// generaCasi produce i casi di validazione: una tabella di casi ai bordi e
// n casi casuali con seme fisso.
func generaCasi(seed uint64, n int, seeded []seedBooking) []caso1x {
	rng := rand.New(rand.NewPCG(seed, 7))
	users := append([]auth.User{}, seedUsers...)
	users = append(users, auth.User{ID: 99, Role: auth.RoleStudente, CourseID: ptr[int64](1)}) // non esiste: la 1.x non lo verifica
	at := func(base time.Time, days, h, m int) time.Time {
		l := base.In(romeLoc)
		return wallTime(l.Year(), l.Month(), l.Day()+days, h, m, 0, 0, romeLoc)
	}
	mk := func(label string, now time.Time, u auth.User, room int64, s, e time.Time, typ string) caso1x {
		c := caso1x{Now: now, User: user1x{ID: u.ID, Role: u.Role, CourseID: u.CourseID}, RoomID: room, Start: s, End: e, label: label}
		if typ != "" {
			c.Type = ptr(typ)
		}
		return c
	}
	stud, doc, adm := seedUsers[2], seedUsers[1], seedUsers[0]
	var casi []caso1x
	// ---- Tabella: bordi ----
	for _, u := range []auth.User{stud, doc, adm, seedUsers[3], seedUsers[5]} {
		for _, room := range []int64{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 999} {
			casi = append(casi,
				mk("base", nowSpring, u, room, at(nowSpring, 1, 10, 0), at(nowSpring, 1, 11, 0), "lezione"),
				mk("fine a mezzanotte", nowSpring, u, room, at(nowSpring, 2, 22, 30), at(nowSpring, 3, 0, 0), ""),
				mk("notte ora legale", nowSpring, u, room, time.Date(2027, 3, 28, 0, 30, 0, 0, time.UTC), time.Date(2027, 3, 28, 1, 30, 0, 0, time.UTC), "prova"),
				mk("notte ora solare", nowAutumn, u, room, time.Date(2027, 10, 31, 0, 30, 0, 0, time.UTC), time.Date(2027, 10, 31, 2, 0, 0, 0, time.UTC), "prova"),
				mk("domenica ora solare", nowAutumn, u, room, at(nowAutumn, 4, 9, 0), at(nowAutumn, 4, 11, 0), "studio_individuale"),
			)
		}
		casi = append(casi,
			mk("inizio = adesso", nowSpring, u, 1, nowSpring, nowSpring.Add(time.Hour), ""),
			mk("1 ms nel passato", nowSpring, u, 1, nowSpring.Add(-time.Millisecond), nowSpring.Add(time.Hour), ""),
			mk("anticipo minimo esatto", nowSpring, u, 2, nowSpring.Add(time.Hour), nowSpring.Add(2*time.Hour), ""),
			mk("anticipo massimo 14 giorni", nowSpring, u, 2, at(nowSpring, 14, 21, 0), at(nowSpring, 14, 22, 0), ""),
			mk("anticipo 15 giorni", nowSpring, u, 2, at(nowSpring, 15, 8, 0), at(nowSpring, 15, 9, 0), ""),
			mk("08:00 esatte", nowSpring, u, 2, at(nowSpring, 3, 8, 0), at(nowSpring, 3, 9, 0), ""),
			mk("07:59", nowSpring, u, 2, at(nowSpring, 3, 7, 59), at(nowSpring, 3, 9, 0), ""),
			mk("22:00 esatte", nowSpring, u, 2, at(nowSpring, 3, 21, 0), at(nowSpring, 3, 22, 0), ""),
			mk("22:01", nowSpring, u, 2, at(nowSpring, 3, 21, 0), at(nowSpring, 3, 22, 1), ""),
			mk("a cavallo di mezzanotte", nowSpring, u, 2, at(nowSpring, 3, 23, 0), at(nowSpring, 4, 1, 0), ""),
			mk("fine = inizio", nowSpring, u, 2, at(nowSpring, 3, 10, 0), at(nowSpring, 3, 10, 0), ""),
			mk("fine prima dell'inizio", nowSpring, u, 2, at(nowSpring, 3, 10, 0), at(nowSpring, 3, 9, 0), "studio_individuale"),
			mk("29 minuti", nowSpring, u, 2, at(nowSpring, 3, 10, 0), at(nowSpring, 3, 10, 29), ""),
			mk("59 minuti studio", nowSpring, u, 2, at(nowSpring, 3, 10, 0), at(nowSpring, 3, 10, 59), "studio_individuale"),
			mk("durata 30s in più", nowSpring, u, 2, at(nowSpring, 3, 10, 0), at(nowSpring, 3, 11, 0).Add(30*time.Second), ""),
			mk("10 ore", nowSpring, u, 7, at(nowSpring, 3, 8, 0), at(nowSpring, 3, 18, 0), ""),
			mk("venerdì santo", nowSpring, u, 2, at(nowSpring, 2, 10, 0), at(nowSpring, 2, 11, 0), ""),
			mk("sabato pausa", nowSpring, u, 2, at(nowSpring, 3, 13, 30), at(nowSpring, 3, 14, 30), ""),
			mk("sabato a zero", nowSpring, u, 7, at(nowSpring, 10, 10, 0), at(nowSpring, 10, 11, 0), ""),
			mk("studio 1 sera", nowSpring, u, 1, at(nowSpring, 5, 19, 0), at(nowSpring, 5, 21, 0), ""),
			mk("manutenzione", nowSpring, u, 4, at(nowSpring, 6, 10, 0), at(nowSpring, 6, 11, 0), ""),
			mk("cambio ora", nowAutumn, u, 2, at(nowAutumn, 4, 11, 0), at(nowAutumn, 4, 12, 0), ""),
		)
	}
	// ---- Casi casuali ----
	durations := []int{-30, 0, 1, 15, 29, 30, 45, 59, 60, 61, 90, 120, 150, 180, 181, 240, 241, 600}
	hours := []int{0, 1, 2, 3, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20, 21, 22, 23}
	minutes := []int{0, 15, 30, 45, 7, 59}
	types := []string{"", "studio_individuale", "lezione", "prova", "concerto", "altro"}
	for i := 0; i < n; i++ {
		now := nowSpring
		if rng.IntN(3) == 0 {
			now = nowAutumn
		}
		u := users[rng.IntN(len(users))]
		room := int64(1 + rng.IntN(13))
		if rng.IntN(25) == 0 {
			room = 999
		}
		var s time.Time
		if rng.IntN(4) == 0 && len(seeded) > 0 {
			// Vicino a una prenotazione esistente: conflitti, intervallo minimo.
			b := seeded[rng.IntN(len(seeded))]
			s = b.start.Add(time.Duration(rng.IntN(13)-6) * 15 * time.Minute)
			if rng.IntN(2) == 0 {
				room = int64(b.roomID)
			}
			if rng.IntN(2) == 0 {
				for _, su := range users {
					if su.ID == int64(b.userID) {
						u = su
					}
				}
			}
		} else {
			s = at(now, rng.IntN(22)-2, hours[rng.IntN(len(hours))], minutes[rng.IntN(len(minutes))])
		}
		if rng.IntN(20) == 0 {
			s = s.Add(time.Duration(rng.IntN(60)) * time.Second)
		}
		e := s.Add(time.Duration(durations[rng.IntN(len(durations))]) * time.Minute)
		c := mk(fmt.Sprintf("casuale %d", i), now, u, room, s, e, types[rng.IntN(len(types))])
		c.BypassQuotas = rng.IntN(8) == 0
		c.BypassAdvance = rng.IntN(8) == 0
		c.BypassPastDates = rng.IntN(10) == 0
		c.BypassDuration = rng.IntN(10) == 0
		if rng.IntN(8) == 0 && len(seeded) > 0 {
			id := int64(seeded[rng.IntN(len(seeded))].id)
			if rng.IntN(6) == 0 {
				id = 0
			}
			c.IgnoreBookingID = &id
		}
		casi = append(casi, c)
	}
	return casi
}

// inLotti divide i casi in lotti di dimensione size, uno sì e uno no con la
// cache condivisa (ricorrenze).
func inLotti(casi []caso1x, size int) []lotto1x {
	var out []lotto1x
	for i := 0; i < len(casi); i += size {
		out = append(out, lotto1x{Cache: len(out)%2 == 1, Cases: casi[i:min(i+size, len(casi))]})
	}
	return out
}

// confrontaValidazioni esegue i lotti sui due lati e riporta le differenze.
func confrontaValidazioni(t *testing.T, root, nodeBin string, pool *pgxpool.Pool, instTZ, procTZ string, lotti []lotto1x) int {
	t.Helper()
	loc, err := time.LoadLocation(instTZ)
	if err != nil {
		t.Fatal(err)
	}
	want := run1x(t, root, nodeBin, pool, "validate", instTZ, procTZ, lotti)
	ctx := context.Background()
	casi, diff, valide := 0, 0, 0
	motivi := map[string]bool{}
	for li, l := range lotti {
		var now time.Time
		base := New(WithLocation(loc), WithClock(func() time.Time { return now }))
		var v booking.Validator = base
		if l.Cache {
			v = base.Batch()
		}
		for ci, c := range l.Cases {
			now = c.Now
			casi++
			w := want[li][ci]
			got, err := v.Validate(ctx, pool, c.request())
			if w.Error != "" || err != nil {
				if (w.Error == "") != (err == nil) {
					diff++
					t.Errorf("%s\n  errore 1.x: %q\n  errore Go:  %v", c, w.Error, err)
				}
				continue
			}
			if len(w.Issues) == 0 {
				valide++
			}
			var wm, wc []string
			for _, is := range w.Issues {
				motivi[strings.Map(func(r rune) rune {
					if r >= '0' && r <= '9' {
						return -1
					}
					return r
				}, is.Message)] = true
				wm = append(wm, is.Message)
				code := ""
				if is.Code != nil {
					code = *is.Code
				}
				wc = append(wc, code)
			}
			gm, gc := got.Messages(), got.Codes()
			if strings.Join(wm, "\n") != strings.Join(gm, "\n") || strings.Join(wc, ",") != strings.Join(gc, ",") {
				diff++
				if diff <= 30 {
					t.Errorf("%s\n  1.x: %q %q\n  Go:  %q %q", c, wm, wc, gm, gc)
				}
			}
		}
	}
	if diff > 30 {
		t.Errorf("… %d differenze in tutto", diff)
	}
	t.Logf("validazione (fuso istituto %s, processo Node %s): %d casi (%d validi, %d motivi di rifiuto distinti), %d differenze",
		instTZ, procTZ, casi, valide, len(motivi), diff)
	return casi
}

func TestIntegrazioneConfronto1xValidazione(t *testing.T) {
	root, nodeBin := requireConfronto1x(t)
	pool := testpg.TenantDB(t)
	seeded := seedData(t, pool)
	casi := generaCasi(1, 2500, seeded)
	conta := 0

	// Fase 1: dati del seed. Il fuso del processo Node non deve contare.
	for _, procTZ := range []string{"Europe/Rome", "UTC"} {
		conta += confrontaValidazioni(t, root, nodeBin, pool, "Europe/Rome", procTZ, inLotti(casi, 25))
	}

	// Fase 2: regole con valori nulli o malformati, regola mancante,
	// eccezioni e quote modificate.
	ctx := context.Background()
	for _, sql := range []string{
		`UPDATE booking_rules SET "maxActiveBookings" = NULL, "allowedStartTime" = '8:5', "allowedEndTime" = '22',
			"minIntervalBetweenBookingsMinutes" = 45, "maxHoursPerDay" = NULL WHERE role = 'studente'`,
		`UPDATE booking_rules SET "maxAdvanceDays" = NULL, "minAdvanceHours" = NULL, "allowedEndTime" = '',
			"minIntervalBetweenBookingsMinutes" = 15, "maxBookingDurationMinutes" = NULL WHERE role = 'docente'`,
		`DELETE FROM booking_rules WHERE role = 'admin'`,
		`UPDATE booking_rule_exceptions SET "startTime" = 'xx:yy' WHERE id = 3`,
		`UPDATE booking_rule_exceptions SET "maxHoursInWindow" = 0.25 WHERE id = 4`,
		`UPDATE booking_quotas SET "timeFrom" = '0x9:0', "timeTo" = ' 12:0' WHERE id = 5`,
		`UPDATE booking_quotas SET "daysOfWeek" = '"[1,2]"' WHERE id = 4`,
		`ANALYZE`,
	} {
		if _, err := pool.Exec(ctx, sql); err != nil {
			t.Fatalf("fase 2: %v\n%s", err, sql)
		}
	}
	casi2 := generaCasi(2, 1000, seeded)
	conta += confrontaValidazioni(t, root, nodeBin, pool, "Europe/Rome", "Europe/Rome", inLotti(casi2, 25))
	t.Logf("confronto validazione: %d casi in tutto", conta)
}

// TestIntegrazioneConfronto1xFusoIstituto ripete il confronto con un istituto
// in un altro fuso (orari locali diversi da quelli del database).
func TestIntegrazioneConfronto1xFusoIstituto(t *testing.T) {
	root, nodeBin := requireConfronto1x(t)
	pool := testpg.TenantDB(t)
	seeded := seedData(t, pool)
	casi := generaCasi(3, 800, seeded)
	confrontaValidazioni(t, root, nodeBin, pool, "America/New_York", "America/New_York", inLotti(casi, 40))
	confrontaValidazioni(t, root, nodeBin, pool, "Asia/Tokyo", "UTC", inLotti(casi, 40))
}

func TestIntegrazioneConfronto1xAlternative(t *testing.T) {
	root, nodeBin := requireConfronto1x(t)
	pool := testpg.TenantDB(t)
	seeded := seedData(t, pool)

	// Richieste in conflitto (stessa aula e orario di una prenotazione
	// confermata, o spostate di poco) più una parte di richieste casuali.
	rng := rand.New(rand.NewPCG(4, 4))
	var casi []caso1x
	users := append([]auth.User{}, seedUsers...)
	for i, c := range generaCasi(5, 500, seeded) {
		if i%3 == 0 {
			casi = append(casi, c)
		}
	}
	for i := 0; i < 450; i++ {
		b := seeded[rng.IntN(len(seeded))]
		u := users[rng.IntN(len(users))]
		now := nowSpring
		if b.start.After(nowAutumn.Add(-60 * 24 * time.Hour)) {
			now = nowAutumn
		}
		shift := time.Duration(rng.IntN(5)-2) * 15 * time.Minute
		dur := time.Duration([]int{30, 60, 90, 120, 180}[rng.IntN(5)]) * time.Minute
		s := b.start.Add(shift)
		c := caso1x{
			Now: now, User: user1x{ID: u.ID, Role: u.Role, CourseID: u.CourseID}, RoomID: int64(b.roomID),
			Start: s, End: s.Add(dur), label: fmt.Sprintf("conflitto %d", i),
		}
		if t := []string{"", "studio_individuale", "lezione"}[rng.IntN(3)]; t != "" {
			c.Type = ptr(t)
		}
		casi = append(casi, c)
	}
	lotti := []lotto1x{{Cases: casi}}

	ctx := context.Background()
	for _, procTZ := range []string{"Europe/Rome", "UTC"} {
		want := run1x(t, root, nodeBin, pool, "suggest", "Europe/Rome", procTZ, lotti)
		diff, nonVuote, totale, esclusi := 0, 0, 0, 0
		for i, c := range casi {
			// Differenza voluta: con il processo in UTC la 1.x calcola "+1
			// giorno" come +24 h, e a cavallo del cambio dell'ora l'alternativa
			// C cade un'ora prima o dopo; la 2.0 tiene l'ora locale, come la
			// 1.x con il processo nel fuso dell'istituto.
			if procTZ == "UTC" && crossesDST(c.Start, romeLoc) {
				esclusi++
				continue
			}
			now := c.Now
			s := NewSuggester(WithLocation(romeLoc), WithClock(func() time.Time { return now }))
			got, err := s.Alternatives(ctx, pool, c.request())
			w := want[0][i]
			if w.Error != "" || err != nil {
				if (w.Error == "") != (err == nil) {
					diff++
					t.Errorf("%s\n  errore 1.x: %q\n  errore Go:  %v", c, w.Error, err)
				}
				continue
			}
			var ws, gs []string
			for _, x := range w.Suggestions {
				ws = append(ws, fmt.Sprintf("%d %s %s %s", x.RoomID, x.StartTime, x.EndTime, x.Reason))
			}
			for _, x := range got {
				gs = append(gs, fmt.Sprintf("%d %s %s %s", x.RoomID,
					x.Start.UTC().Format("2006-01-02T15:04:05.000Z"), x.End.UTC().Format("2006-01-02T15:04:05.000Z"), x.Reason))
			}
			if len(ws) > 0 {
				nonVuote++
			}
			totale += len(ws)
			if strings.Join(ws, "\n") != strings.Join(gs, "\n") {
				diff++
				if diff <= 20 {
					t.Errorf("%s\n  1.x: %q\n  Go:  %q", c, ws, gs)
				}
			}
		}
		t.Logf("alternative (processo Node %s): %d casi (%d a cavallo del cambio d'ora esclusi), %d con alternative, %d alternative, %d differenze",
			procTZ, len(casi), esclusi, nonVuote, totale, diff)
	}
}

// crossesDST dice se fra t e due giorni dopo cambia lo scarto da UTC in loc.
func crossesDST(t time.Time, loc *time.Location) bool {
	_, a := t.In(loc).Zone()
	_, b := t.Add(49 * time.Hour).In(loc).Zone()
	return a != b
}
