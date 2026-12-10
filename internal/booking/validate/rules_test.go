package validate

import (
	"math"
	"reflect"
	"testing"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/booking"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

var rome = instTime{loc: mustLoadLocation("Europe/Rome")}

// local è un'ora locale di Roma.
func local(y int, mo time.Month, d, h, mi int) time.Time {
	return time.Date(y, mo, d, h, mi, 0, 0, rome.loc)
}

func messages(is []booking.Issue) []string {
	var out []string
	for _, i := range is {
		out = append(out, i.Message)
	}
	return out
}

func i32(v int32) *int32 { return &v }

func str(s string) *string { return &s }

func studentRule() *tenantdb.BookingRule {
	return &tenantdb.BookingRule{
		MaxActiveBookings: i32(6), MaxHoursPerWeek: i32(10), MaxHoursPerDay: i32(4),
		MaxBookingDurationMinutes: i32(180), MinBookingDurationMinutes: i32(30),
		MaxAdvanceDays: i32(14), MinAdvanceHours: i32(1),
		AllowedStartTime: str("08:00"), AllowedEndTime: str("22:00"),
	}
}

func TestInstTimeConfini(t *testing.T) {
	casi := []struct {
		at                                   time.Time
		dayStart, dayEnd, weekStart, weekEnd string
		monthStart, monthEnd, iso            string
		minutes                              float64
		dow                                  int
	}{
		{ // domenica del passaggio all'ora legale: giorno di 23 ore
			at:       time.Date(2027, 3, 28, 1, 30, 0, 0, time.UTC),
			dayStart: "2027-03-27T23:00:00Z", dayEnd: "2027-03-28T21:59:59.999Z",
			weekStart: "2027-03-21T23:00:00Z", weekEnd: "2027-03-28T21:59:59.999Z",
			monthStart: "2027-02-28T23:00:00Z", monthEnd: "2027-03-31T21:59:59.999Z",
			iso: "2027-03-28", minutes: 210, dow: 0,
		},
		{ // domenica del ritorno all'ora solare: giorno di 25 ore
			at:       time.Date(2027, 10, 31, 1, 30, 0, 0, time.UTC),
			dayStart: "2027-10-30T22:00:00Z", dayEnd: "2027-10-31T22:59:59.999Z",
			weekStart: "2027-10-24T22:00:00Z", weekEnd: "2027-10-31T22:59:59.999Z",
			monthStart: "2027-09-30T22:00:00Z", monthEnd: "2027-10-31T22:59:59.999Z",
			iso: "2027-10-31", minutes: 150, dow: 0,
		},
		{ // lunedì appena dopo mezzanotte locale (ancora domenica in UTC)
			at:       time.Date(2027, 11, 28, 23, 30, 0, 0, time.UTC),
			dayStart: "2027-11-28T23:00:00Z", dayEnd: "2027-11-29T22:59:59.999Z",
			weekStart: "2027-11-28T23:00:00Z", weekEnd: "2027-12-05T22:59:59.999Z",
			monthStart: "2027-10-31T23:00:00Z", monthEnd: "2027-11-30T22:59:59.999Z",
			iso: "2027-11-29", minutes: 30, dow: 1,
		},
	}
	f := func(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.999Z07:00") }
	for _, c := range casi {
		got := []string{f(rome.startOfDay(c.at)), f(rome.endOfDay(c.at)), f(rome.startOfIsoWeek(c.at)),
			f(rome.endOfIsoWeek(c.at)), f(rome.startOfMonth(c.at)), f(rome.endOfMonth(c.at)), rome.isoDate(c.at)}
		want := []string{c.dayStart, c.dayEnd, c.weekStart, c.weekEnd, c.monthStart, c.monthEnd, c.iso}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s:\n got  %q\n want %q", c.at, got, want)
		}
		if m := rome.minutesOfDay(c.at); m != c.minutes {
			t.Errorf("%s: minuti %v, attesi %v", c.at, m, c.minutes)
		}
		if d := rome.dayOfWeek(c.at); d != c.dow {
			t.Errorf("%s: giorno %d, atteso %d", c.at, d, c.dow)
		}
	}
	if d := rome.calendarDaysBetween(local(2027, 4, 7, 0, 5), local(2027, 3, 24, 23, 55)); d != 14 {
		t.Errorf("calendarDaysBetween = %d, atteso 14", d)
	}
}

func TestRegolePure(t *testing.T) {
	now := local(2027, 3, 24, 10, 17)
	rule := studentRule()
	nulls := &tenantdb.BookingRule{} // tutti i campi NULL
	casi := []struct {
		nome string
		got  []booking.Issue
		want []string
	}{
		{"fine dopo inizio", endAfterStartIssues(now, now.Add(time.Millisecond)), nil},
		{"fine = inizio", endAfterStartIssues(now, now), []string{"L'orario di fine deve essere successivo a quello di inizio"}},
		{"fine nel ms dell'inizio", endAfterStartIssues(now, now.Add(time.Microsecond)), []string{"L'orario di fine deve essere successivo a quello di inizio"}},
		{"passato", notInPastIssues(now.Add(-time.Millisecond), now, false), []string{"Non puoi prenotare nel passato"}},
		{"passato con bypass", notInPastIssues(now.Add(-time.Hour), now, true), nil},
		{"adesso", notInPastIssues(now, now, false), nil},
		{"durata ok", durationIssues(60, rule, booking.TypeStudioIndividuale, false), nil},
		{"durata corta e studio", durationIssues(29, rule, booking.TypeStudioIndividuale, false),
			[]string{"Durata minima prenotazione: 30 minuti", "Durata minima per lo studio individuale: 60 minuti"}},
		{"durata lunga", durationIssues(181, rule, booking.TypeLezione, false), []string{"Durata massima prenotazione: 180 minuti"}},
		{"durata con bypass", durationIssues(1, rule, booking.TypeStudioIndividuale, true), nil},
		{"durata con regola nulla", durationIssues(10, nulls, "", false), []string{"Durata massima prenotazione: null minuti"}},
		{"durata negativa con regola nulla", durationIssues(-5, nulls, "", false), []string{"Durata minima prenotazione: null minuti"}},
		{"anticipo 14 giorni", advanceIssues(rome, local(2027, 4, 7, 23, 0), now, rule, false), nil},
		{"anticipo 15 giorni", advanceIssues(rome, local(2027, 4, 8, 0, 0), now, rule, false),
			[]string{"Puoi prenotare al massimo con 14 giorni di anticipo"}},
		{"anticipo minimo", advanceIssues(rome, now.Add(59*time.Minute), now, rule, false),
			[]string{"Devi prenotare almeno 1 ore prima dell'inizio"}},
		{"anticipo minimo esatto", advanceIssues(rome, now.Add(time.Hour), now, rule, false), nil},
		{"anticipo con bypass", advanceIssues(rome, local(2028, 1, 1, 0, 0), now, rule, true), nil},
		{"anticipo con regola nulla", advanceIssues(rome, now.Add(25*time.Hour), now, nulls, false),
			[]string{"Puoi prenotare al massimo con null giorni di anticipo"}},
		{"fascia ok", allowedWindowIssues(rome, local(2027, 3, 25, 8, 0), local(2027, 3, 25, 22, 0), rule), nil},
		{"fascia: fine a mezzanotte", allowedWindowIssues(rome, local(2027, 3, 25, 21, 0), local(2027, 3, 26, 0, 0), rule), nil},
		{"fascia: inizio presto", allowedWindowIssues(rome, local(2027, 3, 25, 7, 59), local(2027, 3, 25, 9, 0), rule),
			[]string{"Le prenotazioni sono consentite solo dalle 08:00 alle 22:00"}},
		{"fascia: fine tardi", allowedWindowIssues(rome, local(2027, 3, 25, 21, 0), local(2027, 3, 25, 22, 1), rule),
			[]string{"Le prenotazioni sono consentite solo dalle 08:00 alle 22:00"}},
		{"fascia assente", allowedWindowIssues(rome, local(2027, 3, 25, 3, 0), local(2027, 3, 25, 4, 0), nulls), nil},
		{"fascia malformata", allowedWindowIssues(rome, local(2027, 3, 25, 3, 0), local(2027, 3, 25, 23, 0),
			&tenantdb.BookingRule{AllowedStartTime: str("8"), AllowedEndTime: str("22:00")}),
			[]string{"Le prenotazioni sono consentite solo dalle 8 alle 22:00"}}, // solo la fine: 8 → NaN
	}
	for _, c := range casi {
		if got := messages(c.got); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %q, atteso %q", c.nome, got, c.want)
		}
	}
}

func TestEccezioniEFinestre(t *testing.T) {
	sab := local(2027, 3, 27, 13, 30) // sabato
	casi := []struct {
		nome string
		exc  tenantdb.BookingRuleException
		want bool
	}{
		{"senza vincoli", tenantdb.BookingRuleException{}, true},
		{"sabato", tenantdb.BookingRuleException{DaysOfWeek: []byte(`[6]`)}, true},
		{"domenica", tenantdb.BookingRuleException{DaysOfWeek: []byte(`[0]`)}, false},
		{"giorni come stringhe", tenantdb.BookingRuleException{DaysOfWeek: []byte(`["6"]`)}, false},
		{"giorni vuoti", tenantdb.BookingRuleException{DaysOfWeek: []byte(`[]`)}, true},
		{"giorni non array", tenantdb.BookingRuleException{DaysOfWeek: []byte(`"6"`)}, true},
		{"dal giorno stesso", tenantdb.BookingRuleException{DateFrom: ptr(time.Date(2027, 3, 27, 0, 0, 0, 0, time.UTC))}, true},
		{"dal giorno dopo", tenantdb.BookingRuleException{DateFrom: ptr(time.Date(2027, 3, 28, 0, 0, 0, 0, time.UTC))}, false},
		{"fino al giorno prima", tenantdb.BookingRuleException{DateTo: ptr(time.Date(2027, 3, 26, 0, 0, 0, 0, time.UTC))}, false},
	}
	for _, c := range casi {
		if got := exceptionAppliesToDate(rome, &c.exc, sab); got != c.want {
			t.Errorf("%s: %v, atteso %v", c.nome, got, c.want)
		}
	}

	s, e := local(2027, 3, 27, 13, 30), local(2027, 3, 27, 15, 0)
	if !overlapsWindow(rome, s, e, str("14:00"), str("18:00")) || overlapsWindow(rome, s, e, str("15:00"), str("18:00")) {
		t.Error("overlapsWindow sui bordi")
	}
	if !overlapsWindow(rome, s, e, str("10:00"), nil) || !overlapsWindow(rome, s, e, str(""), str("11:00")) {
		t.Error("overlapsWindow con finestra incompleta deve coprire il giorno")
	}
	if overlapsWindow(rome, s, e, str("xx:yy"), str("18:00")) {
		t.Error("overlapsWindow con orario malformato deve essere falso (NaN)")
	}
	for _, c := range []struct {
		ws, we *string
		want   float64
	}{
		{str("14:00"), str("18:00"), 60},
		{nil, nil, 90},
		{str("15:00"), str("18:00"), 0},
		{str("13:00"), nil, 90},
	} {
		if got := minutesInsideWindow(rome, s, e, c.ws, c.we); got != c.want {
			t.Errorf("minutesInsideWindow(%v,%v) = %v, atteso %v", c.ws, c.we, got, c.want)
		}
	}
	if got := minutesInsideWindow(rome, s, e, str("xx"), nil); !math.IsNaN(got) {
		t.Errorf("minutesInsideWindow con orario malformato = %v, atteso NaN", got)
	}
	// A cavallo di mezzanotte la fine locale è minore dell'inizio: 0 minuti.
	if got := minutesInsideWindow(rome, local(2027, 3, 27, 23, 0), local(2027, 3, 28, 1, 0), nil, nil); got != 0 {
		t.Errorf("a cavallo di mezzanotte = %v, atteso 0", got)
	}
}

func TestFormatQuotaIssue(t *testing.T) {
	q := func(kind tenantdb.EnumBookingQuotasScopeKind, v string) *tenantdb.BookingQuota {
		return &tenantdb.BookingQuota{ScopeKind: kind, ScopeValue: v, MaxHoursPerWeek: 8, MaxHoursPerDay: 3, MaxHoursPerMonth: 20, MaxBookings: 2}
	}
	casi := []struct {
		quota     *tenantdb.BookingQuota
		kind      string
		already   int64
		msg, code string
	}{
		{q(tenantdb.EnumBookingQuotasScopeKindGlobal, "*"), "week", 465, "Quota settimanale superata per globale: max 8h, già usate 7.8h", CodeQuotaExceededGlobal},
		{q(tenantdb.EnumBookingQuotasScopeKindRoomType, "sala_prove"), "day", 15, `Quota giornaliero superata per tipo aula "sala_prove": max 3h, già usate 0.3h`, CodeQuotaExceededRoomType},
		{q(tenantdb.EnumBookingQuotasScopeKindRoom, "2"), "month", 0, "Quota mensile superata per aula #2: max 20h, già usate 0.0h", CodeQuotaExceededRoom},
		{q(tenantdb.EnumBookingQuotasScopeKindBuilding, " 1"), "count", 2, "Quota numerica superata per edificio # 1: max 2 prenotazioni/sett., già fatte 2", CodeQuotaExceededBuilding},
		{q(tenantdb.EnumBookingQuotasScopeKindEquipmentType, "leggio"), "week", 60, `Quota settimanale superata per strumentazione "leggio": max 8h, già usate 1.0h`, CodeQuotaExceededEquipment},
	}
	for _, c := range casi {
		got := formatQuotaIssue(c.quota, c.kind, c.already)
		if got.Message != c.msg || got.Code != c.code {
			t.Errorf("%+v\n got  %q %q\n want %q %q", c.quota, got.Message, got.Code, c.msg, c.code)
		}
	}
}
