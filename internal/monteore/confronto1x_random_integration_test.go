package monteore_test

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"testing"
	"time"
)

// Scenari casuali con seme fisso: due docenti (uno per anno) e una sequenza
// di operazioni di docente e coordinatore, anche malformate, sugli stessi id
// nei due database. Gli orologi sono prima delle lezioni o a lezioni in
// corso, mai prima dell'ora reale (vedi seedFor); lo sblocco gira prima
// delle lezioni perché la 1.x confronta le prenotazioni con new Date().
func randomSteps(y years, seed uint64) []step {
	rng := rand.New(rand.NewPCG(seed, 23))
	// Docenti con soglie raggiungibili dal piano iniziale (per l'anno A
	// anche 8, che ha un massimo di 5 ore e quindi viene rifiutato).
	teachersA := []int64{2, 7, 8, 9, 10, 12, 13}
	teachersB := []int64{2, 7, 9, 10, 12, 13}
	tA := teachersA[rng.IntN(len(teachersA))]
	tB := teachersB[rng.IntN(len(teachersB))]
	for tB == tA {
		tB = teachersB[rng.IntN(len(teachersB))]
	}
	beforeA := at(time.Date(y.Y, 10, 15, 0, 0, 0, 0, time.UTC), 10, 0)
	beforeB := at(time.Date(y.Y+1, 10, 15, 0, 0, 0, 0, time.UTC), 10, 0)
	clock := func(year string) time.Time {
		switch {
		case year == y.A && rng.IntN(2) == 0:
			return beforeA
		case year == y.A:
			return at(y.AStart.AddDate(0, 0, rng.IntN(40)), 7+rng.IntN(14), 0)
		case rng.IntN(2) == 0:
			return beforeB
		}
		return at(y.BStart.AddDate(0, 0, rng.IntN(26)), 7+rng.IntN(14), 0)
	}
	pick := func() (int64, string) {
		if rng.IntN(3) > 0 {
			return tA, y.A
		}
		return tB, y.B
	}
	hhmm := func() string { return fmt.Sprintf("%02d:%02d", 7+rng.IntN(14), []int{0, 30}[rng.IntN(2)]) }
	room := func() any {
		return []any{1, 1, 2, 2, 3, 4, 5, 6, nil, "2", 99}[rng.IntN(11)]
	}
	keys := []string{"chiave-0001", "chiave-0002", "chiave-0003", "chiave-0004", "chiave-0005", "x"}
	var steps []step
	add := func(now time.Time, label string, st step) {
		st.Now, st.label = now, label
		steps = append(steps, st)
	}
	// Bozze e pattern iniziali, così le operazioni successive hanno materiale.
	add(beforeA, "bozza A", step{Op: "me", UserID: tA, Year: y.A})
	add(beforeB, "bozza B", step{Op: "me", UserID: tB, Year: y.B})
	// Piano iniziale valido per entrambi: due pattern, griglia, tutte le
	// date selezionabili, invio e approvazione (slot 1–10 dell'anno A,
	// 11–18 dell'anno B).
	pat := func(dow int, from, to string, room int) json.RawMessage {
		return raw(map[string]any{"dayOfWeek": dow, "startTime": from, "endTime": to, "roomId": room})
	}
	add(beforeA, "A: lunedì", step{Op: "createSchedule", UserID: tA, Year: y.A, Body: pat(1, "11:00", "13:00", 2)})
	add(beforeA, "A: mercoledì", step{Op: "createSchedule", UserID: tA, Year: y.A, Body: pat(3, "14:00", "16:00", 2)})
	add(beforeA, "A: griglia", step{Op: "regenerate", UserID: tA, Year: y.A})
	for id := int64(1); id <= 10; id++ {
		add(beforeA, "A: seleziona", step{Op: "toggle", UserID: tA, SlotID: id})
	}
	add(beforeB, "B: martedì", step{Op: "createSchedule", UserID: tB, Year: y.B, Body: pat(2, "10:00", "12:00", 1)})
	add(beforeB, "B: giovedì", step{Op: "createSchedule", UserID: tB, Year: y.B, Body: pat(4, "10:00", "12:00", 3)})
	add(beforeB, "B: griglia", step{Op: "regenerate", UserID: tB, Year: y.B})
	for id := int64(11); id <= 18; id++ {
		add(beforeB, "B: seleziona", step{Op: "toggle", UserID: tB, SlotID: id})
	}
	add(beforeA, "A: invio", step{Op: "submit", UserID: tA, Year: y.A})
	add(beforeB, "B: invio", step{Op: "submit", UserID: tB, Year: y.B})
	add(beforeA, "A: approva", step{Op: "approve", ID: 1, ActorID: 1})
	add(beforeA, "B: approva", step{Op: "approve", ID: 2, ActorID: 1})
	for i := 0; i < 200; i++ {
		uid, year := pick()
		now := clock(year)
		switch r := rng.IntN(100); {
		case r < 8:
			add(now, "bozza", step{Op: "me", UserID: uid, Year: year})
		case r < 18:
			body := map[string]any{"dayOfWeek": []any{1, 2, 3, 4, 5, 6, 0, 7}[rng.IntN(8)], "startTime": hhmm(), "endTime": hhmm(), "roomId": room()}
			if rng.IntN(4) == 0 {
				body["bookingType"] = []string{"prova", "lezione", "altro", "concerto"}[rng.IntN(4)]
			}
			if rng.IntN(3) == 0 {
				body["purpose"] = "Musica da camera"
			}
			add(beforeA, "pattern", step{Op: "createSchedule", UserID: uid, Year: year, Body: raw(body)})
		case r < 22:
			add(beforeA, "modifica pattern", step{Op: "updateSchedule", UserID: uid, Year: year, ScheduleID: int64(1 + rng.IntN(12)),
				Body: raw(map[string]any{"startTime": hhmm(), "roomId": room()})})
		case r < 25:
			add(beforeA, "elimina pattern", step{Op: "deleteSchedule", UserID: uid, Year: year, ScheduleID: int64(1 + rng.IntN(12)), ConfirmRemoval: rng.IntN(2) == 0})
		case r < 33:
			add(beforeA, "griglia", step{Op: "regenerate", UserID: uid, Year: year, ConfirmRemoval: rng.IntN(3) > 0})
		case r < 50:
			add(beforeA, "seleziona", step{Op: "toggle", UserID: uid, SlotID: int64(1 + rng.IntN(20)), RequestKey: keys[rng.IntN(len(keys))]})
		case r < 55:
			add(beforeA, "invio", step{Op: "submit", UserID: uid, Year: year})
		case r < 57:
			add(beforeA, "note", step{Op: "putMe", UserID: uid, Year: year, Body: raw(map[string]any{"notes": []any{"Nota", nil, 3}[rng.IntN(3)]})})
		case r < 63:
			var as []any
			for j := 0; j < rng.IntN(3); j++ {
				as = append(as, map[string]any{"slotId": 1 + rng.IntN(60), "roomId": []any{1, 2, 3, "1"}[rng.IntN(4)]})
			}
			add(beforeA, "approva", step{Op: "approve", ID: int64(1 + rng.IntN(2)), ActorID: 1, Assignments: raw(as)})
		case r < 65:
			add(beforeA, "rifiuta", step{Op: "reject", ID: int64(1 + rng.IntN(2)), ActorID: 1, Reason: raw([]any{"Rivedere", nil, ""}[rng.IntN(3)])})
		case r < 67:
			add(beforeA, "in bozza", step{Op: "revert", ID: int64(1 + rng.IntN(2)), Reason: raw("Correggi")})
		case r < 69:
			add(beforeA, "sblocca", step{Op: "unlock", ID: int64(1 + rng.IntN(2))})
		case r < 78:
			var ops []string
			for j := 0; j < 1+rng.IntN(2); j++ {
				ops = append(ops, randomOp(rng, y, 18))
			}
			add(now, "variazione", step{Op: "requestAmendment", ProposalID: int64(1 + rng.IntN(2)), UserID: uid,
				RequestKey: keys[rng.IntN(len(keys))], Operations: rawStr("[" + join(ops) + "]"), Notes: raw("Motivo")})
		case r < 84:
			body := map[string]any{}
			switch rng.IntN(3) {
			case 0:
				body["roomId"] = 2
			case 1:
				body["operations"] = json.RawMessage("[" + randomOp(rng, y, 18) + "]")
				body["reason"] = "Modificata"
			}
			add(now, "approva variazione", step{Op: "approveAmendment", ID: int64(1 + rng.IntN(2)), AID: int64(1 + rng.IntN(6)), ActorID: 1, Body: raw(body)})
		case r < 87:
			add(now, "rifiuta variazione", step{Op: "rejectAmendment", ID: int64(1 + rng.IntN(2)), AID: int64(1 + rng.IntN(6)), ActorID: 1, Reason: raw("No")})
		case r < 90:
			add(now, "rivalida", step{Op: "revalidate", ID: int64(1 + rng.IntN(2)), ActorID: 1, Reason: raw("Rettifica"),
				Operations: rawStr("[" + randomOp(rng, y, 18) + "]")})
		case r < 93:
			add(now, "anteprima", step{Op: "preview", ID: int64(1 + rng.IntN(2))})
		case r < 96:
			add(now, "dettaglio", step{Op: "adminGet", ID: int64(1 + rng.IntN(2))})
		default:
			add(now, "workflow", step{Op: "describe", ID: int64(1 + rng.IntN(2)), WindowOpen: ptrBool(rng.IntN(2) == 0)})
		}
	}
	return steps
}

func TestIntegrazioneConfronto1xCasuale(t *testing.T) {
	requireConfronto1x(t)
	y := newYears()
	total, diffs := 0, 0
	for i := 0; i < 12; i++ {
		tz := tzConfigs[i%2]
		n, d := runBoth(t, fmt.Sprintf("casuale %d %s/%s", i, tz.inst, tz.proc), tz.inst, tz.proc, seedFor(y), randomSteps(y, uint64(1000+i)))
		total, diffs = total+n, diffs+d
	}
	t.Logf("scenari casuali: %d casi, %d differenze", total, diffs)
}
