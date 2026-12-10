package monteore

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// Valori attesi verificati con la 1.x (Node) dove non sono ovvi.

var romeLoc = func() *time.Location {
	l, err := time.LoadLocation("Europe/Rome")
	if err != nil {
		panic(err)
	}
	return l
}()

func TestAcademicYear(t *testing.T) {
	it := InstTime{Loc: romeLoc}
	cases := []struct {
		at        time.Time
		cur, next string
	}{
		{time.Date(2027, 10, 31, 22, 59, 0, 0, time.UTC), "2026/2027", "2027/2028"},
		{time.Date(2027, 10, 31, 23, 0, 0, 0, time.UTC), "2027/2028", "2028/2029"}, // 1 novembre a Roma
		{time.Date(2027, 1, 15, 12, 0, 0, 0, time.UTC), "2026/2027", "2027/2028"},
	}
	for _, c := range cases {
		if got := it.CurrentAcademicYear(c.at); got != c.cur {
			t.Errorf("CurrentAcademicYear(%v) = %s, want %s", c.at, got, c.cur)
		}
		if got := it.NextAcademicYear(c.at); got != c.next {
			t.Errorf("NextAcademicYear(%v) = %s, want %s", c.at, got, c.next)
		}
	}
	if p := AcademicYearPhase("2028/2029", "2027/2028"); p != "next" {
		t.Errorf("fase = %s", p)
	}
	if p := AcademicYearPhase("abcd", "2027/2028"); p != "future" {
		t.Errorf("fase con anno malformato = %s (NaN: nessun confronto vero)", p)
	}
}

func TestAtLocalDST(t *testing.T) {
	winter := func() time.Time { return time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC) }
	it := InstTime{Loc: romeLoc, Now: winter}
	cases := []struct{ date, hhmm, want string }{
		{"2028-03-26", "01:30", "2028-03-26T00:30:00Z"},
		{"2028-03-26", "02:30", "2028-03-26T01:30:00Z"}, // ora saltata: slitta alle 03:30
		{"2028-03-26", "03:30", "2028-03-26T01:30:00Z"},
		{"2027-10-31", "02:30", "2027-10-31T01:30:00Z"}, // ora ripetuta con lo scarto invernale
		{"2028-03-27", "09:00", "2028-03-27T07:00:00Z"},
	}
	for _, c := range cases {
		if got := it.AtLocal(c.date, c.hhmm).UTC().Format(time.RFC3339); got != c.want {
			t.Errorf("AtLocal(%s %s) = %s, want %s", c.date, c.hhmm, got, c.want)
		}
	}
}

func TestComputeWeeks(t *testing.T) {
	s := &Settings{LessonsStartDate: "2027-11-03", LessonsEndDate: "2027-11-27"}
	weeks, err := ComputeWeeks(s, []Suspension{
		{Name: "Ponte", DateFrom: "2027-11-10", DateTo: "2027-11-10"},
		{Name: "Pausa", DateFrom: "2027-11-15", DateTo: "2027-11-20"}, // settimana intera
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(weeks) != 3 || weeks[0].WeekStart != "2027-11-01" || weeks[2].WeekIndex != 4 {
		t.Fatalf("settimane = %+v", weeks)
	}
	if weeks[0].WeekLabel != "01 nov – 06 nov" {
		t.Errorf("etichetta = %q", weeks[0].WeekLabel)
	}
	if d := weeks[0].Days[0]; !d.IsLocked || *d.LockReason != "Prima dell'inizio lezioni" {
		t.Errorf("lunedì prima dell'inizio: %+v", d)
	}
	if d := weeks[1].Days[2]; !d.IsLocked || *d.LockReason != "Ponte" {
		t.Errorf("ponte: %+v", d)
	}
	if _, err := ComputeWeeks(nil, nil); err != ErrSettingsIncomplete {
		t.Errorf("senza impostazioni: %v", err)
	}
}

func TestDailyConstraints(t *testing.T) {
	limits := DailyLimits{MaxHoursPerDay: ptr(6.0), DailyBreakAfterHours: ptr(4.0), DailyBreakMinutes: ptr(30.0)}
	v := ValidateDailyConstraints([]DailyItem{
		{DayOfWeek: 2, StartTime: "08:00", EndTime: "12:30"},
		{DayOfWeek: 2, StartTime: "12:45", EndTime: "15:00"},
	}, limits)
	if len(v) != 2 || v[0].Code != CodeDailyHoursExceeded || v[0].TotalHours != 6.8 || v[1].Code != CodeBreakRequired || v[1].ConsecutiveHours != 7 {
		t.Fatalf("violazioni = %+v", v)
	}
	msg := FormatDailyViolation(v[0], len(v))
	if msg != "Martedì: 6.8h totali superano il massimo di 6h giornaliere (e altre 1 violazioni)" {
		t.Errorf("messaggio = %q", msg)
	}
	if v := ValidateDailyConstraints([]DailyItem{{DayOfWeek: 1, StartTime: "08:00", EndTime: "20:00"}}, DailyLimits{}); len(v) != 0 {
		t.Errorf("vincoli spenti: %+v", v)
	}
}

func TestCheckHours(t *testing.T) {
	rule := func(s string) Rule {
		r, ok := ruleFromSnapshot([]byte(s))
		if !ok {
			t.Fatalf("snapshot %s", s)
		}
		return r
	}
	cases := []struct {
		total int
		rule  string
		code  string
		msg   string
	}{
		{599, `{"mode":"minimum","minHours":10,"source":"user_override"}`, CodeHoursBelowThreshold, "Il piano deve contenere almeno 10 ore annuali: soglia personalizzata"},
		{600, `{"mode":"minimum","minHours":10}`, "", ""},
		{0, `{"mode":"maximum","minHours":5}`, CodeEmptyPlan, "Seleziona almeno una data di didattica"},
		{20, `{"mode":"exact","minHours":0.3333333333333333}`, "", ""},
		{750, `{"mode":"exact","minHours":12}`, CodeHoursNotMatchingContract, "Il piano deve contenere esattamente 12 ore annuali (attuali: 12.50)"},
		{5, `{"mode":"minimum"}`, "", ""}, // minHours assente: NaN, nessun controllo vero
		{0, `{"mode":"exact"}`, CodeHoursNotMatchingContract, "Il piano deve contenere esattamente undefined ore annuali (attuali: 0.00)"},
	}
	for _, c := range cases {
		err := checkHours(c.total, rule(c.rule))
		e, _ := AsError(err)
		switch {
		case c.code == "" && err != nil:
			t.Errorf("%d %s: errore inatteso %v", c.total, c.rule, err)
		case c.code != "" && (e == nil || e.Code != c.code || e.Message != c.msg):
			t.Errorf("%d %s: %v, want %s %q", c.total, c.rule, err, c.code, c.msg)
		}
	}
}

func TestJSONLikeJavaScript(t *testing.T) {
	v, err := ParseJS([]byte(`{"b":1,"2":true,"a":[1.50,"x "],"1":null,"b":2}`))
	if err != nil {
		t.Fatal(err)
	}
	if got := StringifyJS(v); got != "{\"1\":null,\"2\":true,\"b\":2,\"a\":[1.5,\"x \"]}" {
		t.Errorf("stringify = %s", got)
	}
	// Il double di 12.345 vale 12.34500000000000063…: JavaScript dà "12.35".
	if got := jsToFixed(12.345, 2); got != "12.35" {
		t.Errorf("toFixed = %s", got)
	}
	if got := jsToFixed(0.125, 2); got != "0.13" {
		t.Errorf("toFixed a metà = %s", got)
	}
	if got := jsSlice("aé😀b", 3); got != "aé�" {
		t.Errorf("slice UTF-16 = %q", got)
	}
	if got := jsNumString(1e21); got != "1e+21" {
		t.Errorf("String(1e21) = %s", got)
	}
}

func TestApplyOperations(t *testing.T) {
	plan := &Plan{Settings: &Settings{LessonsStartDate: "2027-11-01", LessonsEndDate: "2027-12-11", Status: YearPublished}}
	plan.Proposal.ValidFrom, _ = time.Parse(dateLayout, "2027-11-01")
	plan.Proposal.ValidTo, _ = time.Parse(dateLayout, "2027-12-11")
	slots := []*Slot{
		{ID: 1, Date: "2027-11-08", DayOfWeek: 1, StartTime: "09:00", EndTime: "11:00", IsActive: true, stored: true},
		{ID: 2, Date: "2027-11-15", DayOfWeek: 1, StartTime: "09:00", EndTime: "11:00", stored: true},
	}
	it := InstTime{Loc: romeLoc, Now: func() time.Time { return time.Date(2027, 11, 1, 8, 0, 0, 0, time.UTC) }}
	parse := func(s string) any {
		v, err := ParseJS([]byte(s))
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	out, changed, err := applyOperations(plan, slots, parse(`[{"kind":"move_to","slotId":1,"payload":{"targetSlotId":2}},
		{"kind":"add_new_day","payload":{"date":"2027-11-12","startTime":"10:00","endTime":"12:00","roomId":3}}]`), true, it)
	if err != nil {
		t.Fatal(err)
	}
	if out[0].IsActive || !out[1].IsActive || len(out) != 3 || !changed[1] || !changed[2] || !changed[-2] {
		t.Fatalf("risultato %+v %v", out, changed)
	}
	if slots[0].IsActive != true {
		t.Error("gli slot originali non devono cambiare")
	}
	b, _ := json.Marshal(out[2])
	if !strings.HasPrefix(string(b), `{"id":-2,"scheduleId":null,"isActive":true`) {
		t.Errorf("slot nuovo = %s", b)
	}
	_, _, err = applyOperations(plan, slots, parse(`[{"kind":"toggle_off","slotId":1}]`), true,
		InstTime{Loc: romeLoc, Now: func() time.Time { return time.Date(2027, 11, 9, 0, 0, 0, 0, time.UTC) }})
	if e, _ := AsError(err); e == nil || e.Code != CodePastSlot {
		t.Errorf("data passata: %v", err)
	}
}

func TestDescribePlan(t *testing.T) {
	plan := &Plan{}
	plan.Proposal.Status = "draft"
	w, err := describePlan(plan, false, func() (Rule, error) { return Rule{}, nil })
	if err != nil {
		t.Fatal(err)
	}
	if w.Ready || len(w.Blockers) != 2 || w.Blockers[0].Code != CodeOutsideSubmissionWindow || w.Blockers[1].Code != CodeEmptyPattern {
		t.Fatalf("workflow = %+v", w)
	}
	plan.Proposal.Status = "generated"
	plan.Proposal.RequiresRevalidation = true
	w, _ = describePlan(plan, true, nil)
	if !w.Actions.Admin.Revalidate || w.Actions.Teacher.RequestAmendment || !w.Actions.Teacher.ViewAmendments || w.Actions.Admin.EditSchedules {
		t.Errorf("azioni = %+v", w.Actions)
	}
}
