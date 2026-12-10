package monteore_test

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"testing"
	"time"
)

// configurazioni di fuso: istituto e processo Node.
var tzConfigs = []struct{ inst, proc string }{
	{"Europe/Rome", "Europe/Rome"},
	{"Europe/Rome", "UTC"},
	{"America/New_York", "Asia/Tokyo"},
}

// ---------------------------------------------------------------------------
// Funzioni pure
// ---------------------------------------------------------------------------

func pureStep(now time.Time, label, fn string, args ...any) step {
	st := step{Now: now, Op: "pure", Fn: fn, label: label}
	for _, a := range args {
		if r, ok := a.(json.RawMessage); ok {
			st.Args = append(st.Args, r)
		} else {
			st.Args = append(st.Args, raw(a))
		}
	}
	return st
}

func pureSteps(y years, seed uint64) []step {
	rng := rand.New(rand.NewPCG(seed, 11))
	winter := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC) // scarto invernale, come l'ora reale di oggi
	var steps []step
	// Anno accademico ai bordi (1 novembre, fusi, cambi d'ora) e a caso.
	var instants []time.Time
	for _, yr := range []int{y.Y - 1, y.Y, y.Y + 1, 2030} {
		for _, h := range []int{-14, -2, -1, 0, 1, 2, 5, 13, 23} {
			instants = append(instants, time.Date(yr, 11, 1, 0, 0, 0, 0, time.UTC).Add(time.Duration(h)*time.Hour))
		}
		instants = append(instants, time.Date(yr, 10, 31, 23, 30, 0, 0, time.UTC), time.Date(yr, 3, 28, 1, 30, 0, 0, time.UTC))
	}
	for i := 0; i < 60; i++ {
		instants = append(instants, time.Date(2026+rng.IntN(5), time.Month(1+rng.IntN(12)), 1+rng.IntN(28), rng.IntN(24), rng.IntN(60), 0, 0, time.UTC))
	}
	for _, t := range instants {
		steps = append(steps, pureStep(t, "anno corrente", "currentAcademicYear", t), pureStep(t, "anno prossimo", "nextAcademicYear", t))
	}
	for _, p := range [][2]string{{y.A, y.A}, {y.A, y.B}, {y.B, y.A}, {y.Arch, y.A}, {"abcd", y.A}, {"", ""}, {"2027", "2026/2027"}} {
		steps = append(steps, pureStep(winter, "fase", "academicYearPhase", p[0], p[1]))
	}
	for _, yr := range []int{1900, 1954, 2000, 2024, 2025, 2026, 2027, 2028, 2030, 2038, 2049, 2100} {
		steps = append(steps, pureStep(winter, "pasqua", "computeEaster", yr))
	}
	for _, s := range []string{y.A, "2026/2027", "1899/1900", "2026/2028", "2026-2027", "abcd/efgh", "9998/9999", ""} {
		steps = append(steps, pureStep(winter, "default", "defaultSettingsFor", s))
	}
	// Impostazioni: valide e alterate un campo alla volta.
	base := map[string]any{"academicYear": y.A, "academicYearStart": fmt.Sprintf("%d-11-01", y.Y),
		"academicYearEnd": fmt.Sprintf("%d-10-31", y.Y+1), "lessonsStartDate": ds(y.AStart), "lessonsEndDate": ds(y.AEnd),
		"submissionWindowStart": fmt.Sprintf("%d-09-01", y.Y), "submissionWindowEnd": fmt.Sprintf("%d-10-31", y.Y),
		"minRequiredHours": 324.0}
	steps = append(steps, pureStep(winter, "impostazioni valide", "validateSettings", base))
	mut := []struct {
		k string
		v any
	}{
		{"academicYearStart", fmt.Sprintf("%d-11-02", y.Y)}, {"lessonsStartDate", fmt.Sprintf("%d-02-30", y.Y+1)},
		{"lessonsEndDate", ds(y.AStart.AddDate(0, 0, -1))}, {"submissionWindowEnd", fmt.Sprintf("%d-08-01", y.Y)},
		{"minRequiredHours", -1.0}, {"academicYear", "2026/2026"}, {"lessonsStartDate", "0050-01-01"},
		{"lessonsEndDate", fmt.Sprintf("%d-11-01", y.Y+1)}, {"submissionWindowStart", 5.0},
	}
	for _, m := range mut {
		c := map[string]any{}
		for k, v := range base {
			c[k] = v
		}
		c[m.k] = m.v
		steps = append(steps, pureStep(winter, "impostazioni "+m.k, "validateSettings", c))
	}
	// Settimane didattiche a caso.
	randDate := func() time.Time {
		return time.Date(y.Y+rng.IntN(2), time.Month(1+rng.IntN(12)), 1+rng.IntN(28), 0, 0, 0, 0, time.UTC)
	}
	for i := 0; i < 80; i++ {
		start := randDate()
		end := start.AddDate(0, 0, rng.IntN(70)-5)
		var susp []map[string]any
		for j := 0; j < rng.IntN(5); j++ {
			f := start.AddDate(0, 0, rng.IntN(60)-3)
			susp = append(susp, map[string]any{"name": fmt.Sprintf("S%d", j), "dateFrom": ds(f), "dateTo": ds(f.AddDate(0, 0, rng.IntN(16)-1))})
		}
		if susp == nil {
			susp = []map[string]any{}
		}
		steps = append(steps, pureStep(winter, "settimane", "computeWeeks",
			map[string]any{"lessonsStartDate": ds(start), "lessonsEndDate": ds(end)}, susp))
	}
	// Finestra, anno bersaglio e contesto.
	statuses := []string{"published", "draft", "archived", ""}
	randSettings := func(year string) any {
		if rng.IntN(5) == 0 {
			return nil
		}
		ws := time.Date(y.Y, time.Month(8+rng.IntN(4)), 1+rng.IntN(28), 0, 0, 0, 0, time.UTC)
		return map[string]any{"academicYear": year, "status": statuses[rng.IntN(len(statuses))],
			"isActiveForTeachers": rng.IntN(2) == 0, "submissionWindowStart": ds(ws),
			"submissionWindowEnd": ds(ws.AddDate(0, 0, rng.IntN(60)-5))}
	}
	for i := 0; i < 80; i++ {
		now := time.Date(y.Y, time.Month(8+rng.IntN(5)), 1+rng.IntN(28), rng.IntN(24), 0, 0, 0, time.UTC)
		s := randSettings(y.A)
		var u any
		if rng.IntN(2) == 0 {
			u = map[string]any{"monteOreSubmissionAllowedUntil": ds(now.AddDate(0, 0, rng.IntN(20)-10))}
		}
		steps = append(steps,
			pureStep(now, "finestra", "isSubmissionWindowOpen", s, now),
			pureStep(now, "anno bersaglio", "resolveTarget", now, randSettings(y.B), randSettings(y.A)),
			pureStep(now, "contesto", "buildContext", y.A, s, u, now))
	}
	// Vincoli giornalieri a caso.
	hhmm := func() string { return fmt.Sprintf("%02d:%02d", 7+rng.IntN(15), []int{0, 15, 30, 45}[rng.IntN(4)]) }
	for i := 0; i < 150; i++ {
		var items []map[string]any
		for j := 0; j < 1+rng.IntN(6); j++ {
			s := hhmm()
			e := hhmm()
			if rng.IntN(8) == 0 {
				e = []string{"", "25:00", "aa:bb", "10", "10:30:00"}[rng.IntN(5)]
			}
			items = append(items, map[string]any{"dayOfWeek": rng.IntN(7), "startTime": s, "endTime": e})
		}
		lim := map[string]any{}
		if rng.IntN(3) > 0 {
			lim["maxHoursPerDay"] = []float64{2, 4, 6, 6.5, 8}[rng.IntN(5)]
		}
		if rng.IntN(3) > 0 {
			lim["dailyBreakAfterHours"] = []float64{1.5, 3, 4}[rng.IntN(3)]
			lim["dailyBreakMinutes"] = []int{15, 30, 60}[rng.IntN(3)]
		}
		steps = append(steps, pureStep(winter, "vincoli giornalieri", "validateDaily", items, lim))
	}
	// Soglie a caso.
	modes := []any{"minimum", "exact", "maximum", nil, "", 1.0}
	for i := 0; i < 150; i++ {
		rule := map[string]any{"mode": modes[rng.IntN(len(modes))], "minHours": []any{0.0, 10.0, 12.5, 324.0, 162.0, 1.0 / 3, nil, "10"}[rng.IntN(8)],
			"source": []string{"user_override", "default", "institute_settings"}[rng.IntN(3)]}
		total := []int{0, 1, 599, 600, 601, 750, 19440, 9720, 20}[rng.IntN(9)]
		steps = append(steps, pureStep(winter, "ore", "checkHours", total, rule))
	}
	// Ora locale → istante nelle notti del cambio d'ora.
	for _, d := range []time.Time{y.BDST, y.BDST.AddDate(0, 0, -1), y.BDST.AddDate(0, 0, 1),
		time.Date(y.Y+1, 10, 31, 0, 0, 0, 0, time.UTC), time.Date(y.Y+2, 3, 12, 0, 0, 0, 0, time.UTC),
		time.Date(y.Y+1, 11, 7, 0, 0, 0, 0, time.UTC), time.Date(y.Y+1, 3, 26, 0, 0, 0, 0, time.UTC)} {
		for h := 0; h < 24; h++ {
			for _, m := range []int{0, 30} {
				steps = append(steps, pureStep(winter, "ora locale", "atLocal", ds(d), fmt.Sprintf("%02d:%02d", h, m)))
			}
		}
	}
	return append(steps, applySteps(y, rng)...)
}

// applySteps sono applyOperations + validatePlan su piani costruiti a mano.
func applySteps(y years, rng *rand.Rand) []step {
	var steps []step
	for i := 0; i < 400; i++ {
		now := at(y.AStart.AddDate(0, 0, -1), 8, 0)
		if rng.IntN(4) == 0 {
			now = at(y.AStart.AddDate(0, 0, 10), 8, 0)
		}
		plan := map[string]any{}
		mode, minH := "minimum", float64(rng.IntN(3))
		if rng.IntN(4) == 0 {
			mode, minH = []string{"maximum", "exact"}[rng.IntN(2)], float64(rng.IntN(60))
		}
		snap := map[string]any{"mode": mode, "minHours": minH,
			"bypassDayConstraint": rng.IntN(2) == 0, "contractType": nil, "contractTypeLabel": nil, "reason": nil, "source": "default"}
		plan["proposal"] = map[string]any{"validFrom": ds(y.AStart), "validTo": ds(y.AEnd.AddDate(0, 0, -rng.IntN(10)*rng.IntN(2)*rng.IntN(2))),
			"contractSnapshot": snap, "requiresRevalidation": false}
		if rng.IntN(6) > 0 {
			st := map[string]any{"lessonsStartDate": ds(y.AStart), "lessonsEndDate": ds(y.AEnd)}
			if rng.IntN(2) == 0 {
				st["maxHoursPerDay"] = 5.0
				st["dailyBreakAfterHours"] = 3.0
				st["dailyBreakMinutes"] = 30
			}
			plan["settings"] = st
		} else {
			plan["settings"] = nil
		}
		plan["suspensions"] = []map[string]any{{"name": "Ponte", "dateFrom": ds(y.APonte), "dateTo": ds(y.APonte)}}
		type sched struct {
			id, dow, room int
			s, e          string
		}
		scheds := []sched{{1, 1, 1, "09:00", "11:00"}, {2, 3, 2, "14:00", "16:30"}, {3, 5, 0, "10:00", "12:00"}}
		if rng.IntN(4) == 0 {
			scheds = scheds[:1]
		}
		var ss []map[string]any
		for _, s := range scheds {
			var room any
			if s.room > 0 {
				room = s.room
			}
			ss = append(ss, map[string]any{"id": s.id, "roomId": room, "dayOfWeek": s.dow, "startTime": s.s, "endTime": s.e,
				"bookingType": "lezione", "purpose": nil})
		}
		plan["schedules"] = ss
		var slots []string
		id := 1
		for w := 0; w < 6; w++ {
			for _, s := range scheds {
				d := y.AStart.AddDate(0, 0, 7*w+s.dow-1)
				locked := ds(d) == ds(y.APonte) || (rng.IntN(20) == 0)
				active := !locked && rng.IntN(3) > 0
				slots = append(slots, fmt.Sprintf(`{"id":%d,"proposalId":1,"scheduleId":%d,"date":%q,"dayOfWeek":%d,"startTime":%q,"endTime":%q,"isActive":%t,"isLocked":%t,"lockReason":null,"originalActive":%t,"bookingId":null,"roomId":%s,"bookingType":null,"purpose":null,"createdAt":"2026-12-01T10:00:00.000Z","updatedAt":"2026-12-01T10:00:00.000Z"}`,
					id, s.id, ds(d), int(d.Weekday()), s.s, s.e, active, locked, active, []string{"null", "null", "3"}[rng.IntN(3)]))
				id++
			}
		}
		planJSON := `{"proposal":` + string(raw(plan["proposal"])) + `,"settings":` + string(raw(plan["settings"])) +
			`,"suspensions":` + string(raw(plan["suspensions"])) + `,"schedules":` + string(raw(plan["schedules"])) +
			`,"slots":[` + join(slots) + `]}`
		var ops []string
		for j := 0; j < 1+rng.IntN(3); j++ {
			ops = append(ops, randomOp(rng, y, id-1))
		}
		if rng.IntN(15) == 0 {
			ops = nil
		}
		steps = append(steps, pureStep(now, "variazioni", "applyAndValidate", rawStr(planJSON), rawStr("["+join(ops)+"]"), rng.IntN(2) == 0))
	}
	return steps
}

func join(parts []string) string {
	out := ""
	for i, p := range parts {
		if i > 0 {
			out += ","
		}
		out += p
	}
	return out
}

// randomOp genera un'operazione di variazione, anche malformata.
func randomOp(rng *rand.Rand, y years, maxSlot int) string {
	slot := 1 + rng.IntN(maxSlot+2)
	d := y.AStart.AddDate(0, 0, rng.IntN(45))
	switch rng.IntN(16) {
	case 0:
		return fmt.Sprintf(`{"kind":"toggle_off","slotId":%d,"payload":{}}`, slot)
	case 1:
		return fmt.Sprintf(`{"kind":"toggle_on","slotId":%d}`, slot)
	case 2:
		return fmt.Sprintf(`{"kind":"change_time","slotId":%d,"payload":{"startTime":%q,"endTime":%q}}`, slot,
			[]string{"08:00", "13:00", "9:00", "10:30"}[rng.IntN(4)], []string{"10:00", "12:00", "24:00", "11:15"}[rng.IntN(4)])
	case 3:
		return fmt.Sprintf(`{"kind":"change_room","slotId":%d,"payload":{"roomId":%s}}`, slot, []string{"2", "0", "\"2\"", "2.5", "-1"}[rng.IntN(5)])
	case 4:
		return fmt.Sprintf(`{"kind":"move_to","slotId":%d,"payload":{"targetSlotId":%d}}`, slot, 1+rng.IntN(maxSlot+1))
	case 5:
		return fmt.Sprintf(`{"kind":"add_new_day","payload":{"date":%q,"startTime":%q,"endTime":"18:00","roomId":%s,"purpose":"Extra","bookingType":%s}}`,
			ds(d), []string{"16:00", "17:00", "18:30"}[rng.IntN(3)], []string{"1", "null", "\"x\"", "7"}[rng.IntN(4)], []string{"\"prova\"", "null", "5"}[rng.IntN(3)])
	case 6:
		return fmt.Sprintf(`{"kind":"add_new_day","payload":{"date":%q,"startTime":"09:00","endTime":"10:00"}}`,
			[]string{ds(d), "2027-02-30", "", "x"}[rng.IntN(4)])
	case 7:
		if rng.IntN(3) > 0 {
			return fmt.Sprintf(`{"kind":"toggle_on","slotId":%d,"payload":{}}`, slot)
		}
		return []string{`null`, `[]`, `{"slotId":1}`, `{"kind":5}`, `{"kind":"toggle_off","slotId":1,"payload":[]}`,
			`{"kind":"boh","slotId":1}`, `{"kind":"toggle_off","slotId":"1"}`, `{"kind":"toggle_off","slotId":0}`}[rng.IntN(8)]
	case 8:
		return fmt.Sprintf(`{"kind":"change_time","slotId":%d,"payload":{"startTime":null,"endTime":%s}}`, slot, []string{"\"12:00\"", "1200", "null"}[rng.IntN(3)])
	default:
		return fmt.Sprintf(`{"kind":"toggle_on","slotId":%d,"payload":null}`, slot)
	}
}

func TestIntegrazioneConfronto1xFunzioniPure(t *testing.T) {
	requireConfronto1x(t)
	y := newYears()
	total, diffs := 0, 0
	for i, tz := range tzConfigs {
		steps := pureSteps(y, uint64(100+i))
		n, d := runBoth(t, "pure "+tz.inst+"/"+tz.proc, tz.inst, tz.proc, seedFor(y), steps)
		total, diffs = total+n, diffs+d
	}
	t.Logf("funzioni pure: %d casi, %d differenze", total, diffs)
}
