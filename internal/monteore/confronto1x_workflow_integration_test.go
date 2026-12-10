package monteore_test

import (
	"encoding/json"
	"testing"
	"time"
)

// ---------------------------------------------------------------------------
// Soglie e anno del docente
// ---------------------------------------------------------------------------

func TestIntegrazioneConfronto1xSoglie(t *testing.T) {
	requireConfronto1x(t)
	y := newYears()
	var steps []step
	for _, now := range []time.Time{at(y.AStart.AddDate(0, 0, -20), 10, 0), at(time.Date(y.Y+1, 10, 15, 0, 0, 0, 0, time.UTC), 10, 0),
		time.Date(y.Y, 10, 31, 23, 30, 0, 0, time.UTC), time.Date(y.Y+1, 2, 1, 9, 0, 0, 0, time.UTC)} {
		steps = append(steps, step{Now: now, Op: "teacherYear", label: "anno del docente"},
			step{Now: now, Op: "teacherYear", Explicit: " " + y.B + " ", label: "anno esplicito"})
		for uid := int64(1); uid <= 17; uid++ {
			for _, yr := range []string{y.A, y.B, y.Draft, y.Legacy} {
				steps = append(steps, step{Now: now, Op: "threshold", UserID: uid, Year: yr, label: "soglia"})
			}
		}
	}
	n, d := runBoth(t, "soglie", "Europe/Rome", "Europe/Rome", seedFor(y), steps)
	t.Logf("soglie: %d casi, %d differenze", n, d)
}

// ---------------------------------------------------------------------------
// Workflow: scenario guidato
// ---------------------------------------------------------------------------

// workflowSteps è il ciclo completo di un piano: bozza, pattern, griglia,
// invio, rifiuto, approvazione con aule e prenotazioni, variazioni,
// rivalidazione, sblocco e ritorno in bozza; più i casi di contratto e
// l'anno B, che attraversa l'inizio dell'ora legale.
func workflowSteps(y years) []step {
	before := at(time.Date(y.Y, 10, 15, 0, 0, 0, 0, time.UTC), 10, 0) // finestra aperta, prima delle lezioni
	during := at(y.AStart.AddDate(0, 0, 18), 12, 0)                   // a lezioni iniziate
	var s []step
	add := func(now time.Time, label string, st step) {
		st.Now, st.label = now, label
		s = append(s, st)
	}
	sched := func(dow int, from, to string, room any) json.RawMessage {
		return raw(map[string]any{"dayOfWeek": dow, "startTime": from, "endTime": to, "roomId": room, "purpose": "Pianoforte", "notes": "Note docente"})
	}
	// Docente 2, anno A.
	add(before, "bozza", step{Op: "me", UserID: 2, Year: y.A})
	add(before, "workflow", step{Op: "describe", ID: 1, WindowOpen: ptrBool(true)})
	add(before, "invio vuoto", step{Op: "submit", UserID: 2, Year: y.A})
	add(before, "pattern lunedì", step{Op: "createSchedule", UserID: 2, Year: y.A, Body: sched(1, "09:00", "11:00", 1)})
	add(before, "pattern mercoledì", step{Op: "createSchedule", UserID: 2, Year: y.A, Body: sched(3, "14:00", "17:30", "2")})
	add(before, "pattern giorno 9", step{Op: "createSchedule", UserID: 2, Year: y.A, Body: raw(map[string]any{"dayOfWeek": 9, "startTime": "09:00", "endTime": "10:00"})})
	add(before, "pattern giorno NaN", step{Op: "createSchedule", UserID: 2, Year: y.A, Body: raw(map[string]any{"dayOfWeek": "x", "startTime": "09:00", "endTime": "10:00"})})
	add(before, "pattern senza fine", step{Op: "createSchedule", UserID: 2, Year: y.A, Body: raw(map[string]any{"dayOfWeek": 2, "startTime": "09:00"})})
	add(before, "pattern venerdì", step{Op: "createSchedule", UserID: 2, Year: y.A, Body: raw(map[string]any{"dayOfWeek": 5, "startTime": "08:00:00", "endTime": "09:00", "excludeDates": []any{"2027-01-01T00:00", 5, nil}, "bookingType": "prova"})})
	add(before, "modifica venerdì", step{Op: "updateSchedule", UserID: 2, Year: y.A, ScheduleID: 3, Body: raw(map[string]any{"startTime": "08:00", "purpose": "", "notes": 0})})
	add(before, "elimina venerdì", step{Op: "deleteSchedule", UserID: 2, Year: y.A, ScheduleID: 3})
	add(before, "elimina inesistente", step{Op: "deleteSchedule", UserID: 2, Year: y.A, ScheduleID: 99})
	add(before, "bozza con pattern", step{Op: "me", UserID: 2, Year: y.A})
	add(before, "griglia", step{Op: "regenerate", UserID: 2, Year: y.A})
	add(before, "slot", step{Op: "mySlots", UserID: 2, Year: y.A})
	add(before, "calendario", step{Op: "calendar", Year: y.A})
	add(before, "calendario assente", step{Op: "calendar", Year: y.Legacy})
	for id := int64(1); id <= 12; id++ {
		add(before, "seleziona", step{Op: "toggle", UserID: 2, SlotID: id})
	}
	add(before, "toggle altrui", step{Op: "toggle", UserID: 3, SlotID: 1})
	add(before, "toggle inesistente", step{Op: "toggle", UserID: 2, SlotID: 999})
	add(before, "pronta", step{Op: "me", UserID: 2, Year: y.A})
	add(before, "invio", step{Op: "submit", UserID: 2, Year: y.A})
	add(before, "toggle in attesa", step{Op: "toggle", UserID: 2, SlotID: 1})
	add(before, "dettaglio admin", step{Op: "adminGet", ID: 1})
	add(before, "dettaglio inesistente", step{Op: "adminGet", ID: 77})
	add(before, "rifiuto", step{Op: "reject", ID: 1, ActorID: 1, Reason: raw("Mancano le ore del venerdì")})
	add(before, "rifiuto ripetuto", step{Op: "reject", ID: 1, ActorID: 1})
	add(before, "respinta", step{Op: "me", UserID: 2, Year: y.A})
	add(before, "riapre", step{Op: "putMe", UserID: 2, Year: y.A, Body: raw(map[string]any{"notes": "Rivista"})})
	add(before, "periodo non valido", step{Op: "putMe", UserID: 2, Year: y.A, Body: raw(map[string]any{"validFrom": ds(y.AEnd), "validTo": ds(y.AStart)})})
	add(before, "orario cambiato", step{Op: "updateSchedule", UserID: 2, Year: y.A, ScheduleID: 2, Body: raw(map[string]any{"endTime": "16:00"})})
	add(before, "griglia vecchia", step{Op: "submit", UserID: 2, Year: y.A})
	add(before, "griglia aggiornata", step{Op: "regenerate", UserID: 2, Year: y.A})
	add(before, "nuovo invio", step{Op: "submit", UserID: 2, Year: y.A})
	add(before, "anteprima", step{Op: "preview", ID: 1})
	add(before, "approva con conflitto", step{Op: "approve", ID: 1, ActorID: 1})
	add(before, "approva assegnazione errata", step{Op: "approve", ID: 1, ActorID: 1, Assignments: raw([]any{map[string]any{"slotId": 2, "roomId": "2"}})})
	add(before, "anteprima con aula", step{Op: "preview", ID: 1, Assignments: raw([]any{map[string]any{"slotId": 2, "roomId": 2}})})
	add(before, "approva con sovrapposizione", step{Op: "approve", ID: 1, ActorID: 1, Assignments: raw([]any{map[string]any{"slotId": 2, "roomId": 2}})})
	add(before, "di nuovo in bozza", step{Op: "revert", ID: 1})
	add(before, "toglie il 29", step{Op: "toggle", UserID: 2, SlotID: 4})
	add(before, "reinvio", step{Op: "submit", UserID: 2, Year: y.A})
	add(before, "approva", step{Op: "approve", ID: 1, ActorID: 1, Assignments: raw([]any{map[string]any{"slotId": 2, "roomId": 2}})})
	add(before, "approva di nuovo", step{Op: "approve", ID: 1, ActorID: 1})
	add(before, "generata (admin)", step{Op: "adminGet", ID: 1})
	add(before, "generata (docente)", step{Op: "me", UserID: 2, Year: y.A})
	add(during, "variazione: spegni", step{Op: "requestAmendment", ProposalID: 1, UserID: 2, RequestKey: "richiesta-0001",
		Operations: rawStr(`[{"kind":"toggle_off","slotId":10,"payload":{}}]`), Notes: raw("Concerto")})
	add(during, "variazione: ripetuta", step{Op: "requestAmendment", ProposalID: 1, UserID: 2, RequestKey: "richiesta-0001",
		Operations: rawStr(`[{"kind":"toggle_off","slotId":10,"payload":{}}]`)})
	add(during, "variazione: chiave riusata", step{Op: "requestAmendment", ProposalID: 1, UserID: 2, RequestKey: "richiesta-0001",
		Operations: rawStr(`[{"kind":"toggle_off","slotId":9,"payload":{}}]`)})
	add(during, "variazione: chiave non valida", step{Op: "requestAmendment", ProposalID: 1, UserID: 2, RequestKey: "corta",
		Operations: rawStr(`[{"kind":"toggle_off","slotId":11}]`)})
	add(during, "variazione: in attesa", step{Op: "requestAmendment", ProposalID: 1, UserID: 2, RequestKey: "richiesta-0002",
		Operations: rawStr(`[{"kind":"change_time","slotId":10,"payload":{"startTime":"09:30"}}]`)})
	add(during, "variazione: passata", step{Op: "requestAmendment", ProposalID: 1, UserID: 2, RequestKey: "richiesta-0003",
		Operations: rawStr(`[{"kind":"toggle_off","slotId":1,"payload":{}}]`)})
	add(during, "variazione: altrui", step{Op: "requestAmendment", ProposalID: 1, UserID: 3, RequestKey: "richiesta-0004",
		Operations: rawStr(`[{"kind":"toggle_off","slotId":9,"payload":{}}]`)})
	add(during, "variazione: nuovo giorno", step{Op: "requestAmendment", ProposalID: 1, UserID: 2, RequestKey: "richiesta-0005",
		Operations: raw([]any{map[string]any{"kind": "add_new_day", "payload": map[string]any{"date": ds(y.AStart.AddDate(0, 0, 32)), "startTime": "10:00", "endTime": "12:00", "roomId": 1, "purpose": "Recupero"}}})})
	add(during, "variazione: limite", step{Op: "requestAmendment", ProposalID: 1, UserID: 2, RequestKey: "richiesta-0006",
		Operations: rawStr(`[{"kind":"toggle_off","slotId":8,"payload":{}}]`)})
	add(during, "toggle generata", step{Op: "toggle", UserID: 2, SlotID: 8, RequestKey: "toggle-00001"})
	add(during, "approva variazione 1", step{Op: "approveAmendment", ID: 1, AID: 1, ActorID: 1})
	add(during, "approva di nuovo", step{Op: "approveAmendment", ID: 1, AID: 1, ActorID: 1})
	add(during, "variazione vecchia", step{Op: "approveAmendment", ID: 1, AID: 2, ActorID: 1, Body: raw(map[string]any{"roomId": 2})})
	add(during, "rifiuta senza motivo", step{Op: "rejectAmendment", ID: 1, AID: 2, ActorID: 1})
	add(during, "rifiuta", step{Op: "rejectAmendment", ID: 1, AID: 2, ActorID: 1, Reason: raw("Data non disponibile")})
	add(during, "variazioni elencate", step{Op: "adminGet", ID: 1})
	add(during, "rivalida senza motivo", step{Op: "revalidate", ID: 1, ActorID: 1, Operations: rawStr(`[{"kind":"change_room","slotId":9,"payload":{"roomId":1}}]`)})
	add(during, "rivalida payload errato", step{Op: "revalidate", ID: 1, ActorID: 1, Reason: raw("Aula"), Operations: rawStr(`[{"kind":"change_room","slotId":9,"payload":{}}]`)})
	add(during, "rivalida", step{Op: "revalidate", ID: 1, ActorID: 1, Reason: raw("Aula definitiva"), Operations: rawStr(`[{"kind":"change_room","slotId":9,"payload":{"roomId":1}},{"kind":"change_time","slotId":8,"payload":{"endTime":"16:30"}}]`)})
	add(during, "rivalida con nuovo giorno", step{Op: "revalidate", ID: 1, ActorID: 1, Reason: raw("Recupero"),
		Operations: raw([]any{map[string]any{"kind": "add_new_day", "payload": map[string]any{"date": ds(y.AStart.AddDate(0, 0, 39)), "startTime": "18:00", "endTime": "19:00", "roomId": 2, "bookingType": "prova"}}})})
	add(during, "slot dopo rivalida", step{Op: "mySlots", UserID: 2, Year: y.A})
	add(during, "dopo rivalida", step{Op: "me", UserID: 2, Year: y.A})
	add(before, "sblocco", step{Op: "unlock", ID: 1})
	add(before, "sblocco ripetuto", step{Op: "unlock", ID: 1})
	add(before, "in bozza", step{Op: "revert", ID: 1, Reason: raw("  Rivedi il piano  ")})
	add(before, "in bozza ripetuto", step{Op: "revert", ID: 1})
	add(before, "dopo bozza", step{Op: "me", UserID: 2, Year: y.A})
	add(before, "anno archiviato", step{Op: "checkArchived", ID: 1000})
	add(before, "anno aperto", step{Op: "checkArchived", ID: 1})
	add(before, "anno in bozza", step{Op: "me", UserID: 2, Year: y.Draft})
	add(before, "anno senza calendario", step{Op: "me", UserID: 2, Year: y.Legacy})
	add(before, "anno malformato", step{Op: "me", UserID: 2, Year: "2027-2028"})
	// Contratti diversi, anno A: proposte 3..14 nell'ordine.
	for _, uid := range []int64{3, 4, 5, 6, 7, 8, 9, 10, 12, 13, 14, 15} {
		add(before, "bozza contratto", step{Op: "me", UserID: uid, Year: y.A})
	}
	add(before, "titolare: pattern", step{Op: "createSchedule", UserID: 3, Year: y.A, Body: sched(2, "09:00", "13:00", 1)})
	add(before, "titolare: pattern 2", step{Op: "createSchedule", UserID: 3, Year: y.A, Body: sched(4, "09:00", "13:00", 1)})
	add(before, "titolare: griglia", step{Op: "regenerate", UserID: 3, Year: y.A})
	for id := int64(11); id <= 21; id++ {
		add(before, "titolare: seleziona", step{Op: "toggle", UserID: 3, SlotID: id})
	}
	add(before, "titolare: invio", step{Op: "submit", UserID: 3, Year: y.A})
	add(before, "pausa: pattern", step{Op: "createSchedule", UserID: 7, Year: y.A, Body: sched(2, "08:00", "12:30", 1)})
	add(before, "pausa: pattern 2", step{Op: "createSchedule", UserID: 7, Year: y.A, Body: sched(2, "12:45", "15:00", 1)})
	add(before, "pausa: invio", step{Op: "submit", UserID: 7, Year: y.A})
	add(before, "pausa: workflow", step{Op: "me", UserID: 7, Year: y.A})
	add(before, "massimo: pattern", step{Op: "createSchedule", UserID: 4, Year: y.A, Body: sched(1, "15:00", "16:00", 1)})
	add(before, "massimo: workflow", step{Op: "me", UserID: 4, Year: y.A})
	add(before, "deroga: un giorno", step{Op: "createSchedule", UserID: 10, Year: y.A, Body: sched(6, "09:00", "12:00", 2)})
	add(before, "deroga: griglia", step{Op: "regenerate", UserID: 10, Year: y.A})
	add(before, "deroga: workflow", step{Op: "me", UserID: 10, Year: y.A})
	// Anno B attraverso il cambio dell'ora: docente 6 (collaborazione, 4 ore esatte).
	bNow := at(time.Date(y.Y+1, 10, 15, 0, 0, 0, 0, time.UTC), 10, 0)
	add(bNow, "B: anno del docente", step{Op: "teacherYear"})
	add(bNow, "B: bozza", step{Op: "me", UserID: 6, Year: y.B})
	add(bNow, "B: sabato sera", step{Op: "createSchedule", UserID: 6, Year: y.B, Body: sched(6, "20:00", "22:00", 1)})
	add(bNow, "B: lunedì", step{Op: "createSchedule", UserID: 6, Year: y.B, Body: sched(1, "07:30", "09:30", 2)})
	add(bNow, "B: griglia", step{Op: "regenerate", UserID: 6, Year: y.B})
	add(bNow, "B: slot", step{Op: "mySlots", UserID: 6, Year: y.B})
	return s
}

func TestIntegrazioneConfronto1xWorkflow(t *testing.T) {
	requireConfronto1x(t)
	y := newYears()
	total, diffs := 0, 0
	for _, tz := range tzConfigs[:2] {
		n, d := runBoth(t, "workflow "+tz.inst+"/"+tz.proc, tz.inst, tz.proc, seedFor(y), workflowSteps(y))
		total, diffs = total+n, diffs+d
	}
	t.Logf("workflow: %d casi, %d differenze", total, diffs)
}

// ---------------------------------------------------------------------------
// Contratto del docente
// ---------------------------------------------------------------------------

func TestIntegrazioneConfronto1xContratti(t *testing.T) {
	requireConfronto1x(t)
	y := newYears()
	now := at(time.Date(y.Y, 10, 15, 0, 0, 0, 0, time.UTC), 10, 0)
	bodies := []map[string]any{
		{}, {"contractType": "titolare"}, {"contractType": "titolare", "monteOreAnnualHoursOverride": 300},
		{"contractType": "titolare", "monteOreAnnualHoursOverride": "324"}, {"contractType": "tempo_definito", "monteOreAnnualHoursOverride": 170},
		{"contractType": "tempo_definito", "monteOreAnnualHoursOverride": 100.5}, {"contractType": "collaborazione"},
		{"contractType": "collaborazione", "monteOreAnnualHoursOverride": ""}, {"contractType": "collaborazione", "monteOreAnnualHoursOverride": 12.01},
		{"contractType": "custom_req"}, {"contractType": "custom_req", "monteOreAnnualHoursOverride": 8}, {"contractType": "gone"},
		{"contractType": "sconosciuto"}, {"contractType": ""}, {"contractType": nil, "monteOreAnnualHoursOverride": nil},
		{"monteOreAnnualHoursOverride": 0}, {"monteOreAnnualHoursOverride": 1501}, {"monteOreAnnualHoursOverride": "abc"},
		{"monteOreBypassDayConstraint": "si", "monteOreOverrideReason": "Motivo"}, {"monteOreBypassDayConstraint": 0, "monteOreOverrideReason": ""},
		{"contractType": "supplente", "monteOreAnnualHoursOverride": 18.25},
	}
	var steps []step
	for _, uid := range []int64{0, 2, 3, 4, 6, 9, 10} {
		for _, b := range bodies {
			steps = append(steps, step{Now: now, Op: "contractFields", UserID: uid, Body: raw(b), label: "campi del contratto"})
		}
	}
	// Piani in vari stati, poi modifiche del contratto che li fanno
	// rivalidare (o no, se nulla cambia).
	steps = append(steps, workflowSteps(y)[:60]...)
	for _, b := range []map[string]any{{}, {"monteOreOverrideReason": "Solo motivo"}, {"monteOreAnnualHoursOverride": 20},
		{"contractType": "collaborazione"}, {"monteOreBypassDayConstraint": true}} {
		steps = append(steps, step{Now: now, Op: "flagChanged", UserID: 2, Body: raw(b), label: "contratto cambiato"},
			step{Now: now, Op: "me", UserID: 2, Year: y.A, label: "dopo il cambio"})
	}
	n, d := runBoth(t, "contratti", "Europe/Rome", "Europe/Rome", seedFor(y), steps)
	t.Logf("contratti: %d casi, %d differenze", n, d)
}
