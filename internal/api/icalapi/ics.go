package icalapi

import (
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// typeLabels è TYPE_LABEL di services/icalService.js.
var typeLabels = map[string]string{
	"studio_individuale": "Studio",
	"lezione":            "Lezione",
	"prova":              "Prova",
	"concerto":           "Concerto",
	"altro":              "Prenotazione",
}

const appDomain = "cadenza.local"

// emptyCalendar è l'ICS vuoto di buildIcs (senza VEVENT).
const emptyCalendar = "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//cadenza//IT\r\nX-WR-CALNAME:Cadenza\r\nMETHOD:PUBLISH\r\nEND:VCALENDAR\r\n"

// entry è un gruppo di groupRecurrences: una prenotazione singola o la prima
// di una serie settimanale riconosciuta dall'euristica.
type entry struct {
	master tenantdb.IcalBookingsRow
	count  int
}

// BuildICS è buildIcs della 1.x con la libreria ics 3.x: prenotazioni in
// ordine di inizio, serie settimanali riconosciute (RRULE con COUNT), le
// altre come eventi singoli. loc è il fuso in cui l'euristica legge gli
// orari; now è il DTSTAMP.
//
// Come nella 1.x le prenotazioni con recurrenceId restano eventi singoli:
// la rotta non carica la regola della serie (include "recurrence"), quindi
// il ramo con la regola esatta non scatta mai.
func BuildICS(rows []tenantdb.IcalBookingsRow, loc *time.Location, now time.Time) string {
	entries := group(rows, loc)
	if len(entries) == 0 {
		return emptyCalendar
	}
	var b strings.Builder
	b.WriteString("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nCALSCALE:GREGORIAN\r\n")
	b.WriteString(foldLine("PRODID:cadenza/ics") + "\r\n")
	b.WriteString(foldLine("METHOD:PUBLISH") + "\r\n")
	b.WriteString(foldLine("X-WR-CALNAME:Cadenza") + "\r\n")
	b.WriteString("X-PUBLISHED-TTL:PT1H\r\n")
	stamp := formatUTC(now)
	for _, e := range entries {
		m := e.master
		b.WriteString("BEGIN:VEVENT\r\n")
		b.WriteString(foldLine("UID:booking-"+strconv.Itoa(int(m.ID))+"@"+appDomain) + "\r\n")
		b.WriteString(foldLine("SUMMARY:"+formatText(summary(m))) + "\r\n")
		b.WriteString(foldLine("DTSTAMP:"+stamp) + "\r\n")
		b.WriteString(foldLine("DTSTART:"+formatUTC(m.StartTime.Truncate(time.Minute))) + "\r\n")
		b.WriteString(foldLine("DTEND:"+formatUTC(m.EndTime.Truncate(time.Minute))) + "\r\n")
		if d := description(m); d != "" {
			b.WriteString(foldLine("DESCRIPTION:"+formatText(d)) + "\r\n")
		}
		if l := location(m); l != "" {
			b.WriteString(foldLine("LOCATION:"+formatText(l)) + "\r\n")
		}
		b.WriteString(foldLine("STATUS:CONFIRMED") + "\r\n")
		if e.count > 1 {
			b.WriteString(foldLine(fmt.Sprintf("RRULE:FREQ=WEEKLY;COUNT=%d;INTERVAL=1", e.count)) + "\r\n")
		}
		b.WriteString("END:VEVENT\r\n")
	}
	b.WriteString("END:VCALENDAR\r\n")
	return b.String()
}

// group è groupRecurrencesByHeuristic: prenotazioni senza recurrenceId con
// stessa aula, tipo, titolo, ora di inizio e di fine e durata; se sono
// almeno due e tutte a 7 giorni l'una dall'altra diventano una serie. Prima
// le serie (nell'ordine delle chiavi), poi le singole nell'ordine di inizio.
func group(rows []tenantdb.IcalBookingsRow, loc *time.Location) []entry {
	type bucket struct {
		key  string
		rows []int
	}
	var buckets []*bucket
	index := map[string]*bucket{}
	for i, r := range rows {
		if r.RecurrenceId != nil && *r.RecurrenceId != 0 {
			continue
		}
		start, end := r.StartTime.In(loc), r.EndTime.In(loc)
		typ, purpose := "", ""
		if r.Type != nil {
			typ = string(*r.Type)
		}
		if r.Purpose != nil {
			purpose = *r.Purpose
		}
		key := strings.Join([]string{
			strconv.Itoa(int(r.RoomId)), typ, purpose,
			start.Format("15:04"), end.Format("15:04"),
			strconv.FormatInt(int64(r.EndTime.Sub(r.StartTime)/time.Minute), 10),
		}, "|")
		bk, ok := index[key]
		if !ok {
			bk = &bucket{key: key}
			index[key] = bk
			buckets = append(buckets, bk)
		}
		bk.rows = append(bk.rows, i)
	}
	consumed := make([]bool, len(rows))
	var out []entry
	for _, bk := range buckets {
		if len(bk.rows) < 2 {
			continue
		}
		weekly := true
		for j := 1; j < len(bk.rows); j++ {
			if dayDiff(rows[bk.rows[j]].StartTime, rows[bk.rows[j-1]].StartTime, loc) != 7 {
				weekly = false
				break
			}
		}
		if weekly {
			out = append(out, entry{master: rows[bk.rows[0]], count: len(bk.rows)})
			for _, i := range bk.rows {
				consumed[i] = true
			}
		}
	}
	for i, r := range rows {
		if !consumed[i] {
			out = append(out, entry{master: r, count: 1})
		}
	}
	return out
}

// dayDiff è dayjs(a).diff(dayjs(b), 'day') nel fuso loc: la differenza in
// millisecondi corretta per il cambio d'ora, troncata verso lo zero.
func dayDiff(a, b time.Time, loc *time.Location) int64 {
	_, offA := a.In(loc).Zone()
	_, offB := b.In(loc).Zone()
	ms := a.Sub(b).Milliseconds() + int64(offA-offB)*1000
	return ms / 86_400_000
}

func summary(r tenantdb.IcalBookingsRow) string {
	room := "Aula"
	if r.RoomName != nil && *r.RoomName != "" {
		room = *r.RoomName
	}
	typ := "Prenotazione"
	if r.Type != nil {
		if l, ok := typeLabels[string(*r.Type)]; ok {
			typ = l
		}
	}
	return room + " · " + typ
}

func location(r tenantdb.IcalBookingsRow) string {
	if r.RoomID == nil {
		return ""
	}
	var parts []string
	for _, p := range []*string{r.BuildingName, r.RoomFloor, r.RoomName} {
		if p != nil && *p != "" {
			parts = append(parts, *p)
		}
	}
	return strings.Join(parts, " - ")
}

func description(r tenantdb.IcalBookingsRow) string {
	var lines []string
	if r.Purpose != nil && *r.Purpose != "" {
		lines = append(lines, *r.Purpose)
	}
	if r.Notes != nil && *r.Notes != "" {
		lines = append(lines, *r.Notes)
	}
	return strings.Join(lines, "\n")
}

// formatText è formatText della libreria ics: \ ; , e gli a capo.
func formatText(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, "\r\n", `\n`)
	s = strings.ReplaceAll(s, "\n", `\n`)
	s = strings.ReplaceAll(s, ";", `\;`)
	return strings.ReplaceAll(s, ",", `\,`)
}

// formatUTC è formatDate della libreria ics in UTC: YYYYMMDDTHHMMSSZ.
func formatUTC(t time.Time) string {
	return t.UTC().Format("20060102T150405Z")
}

// foldLine è foldLine della libreria ics: righe di al più 75 caratteri, le
// successive di 74, unite da CRLF più tabulazione.
func foldLine(line string) string {
	var parts []string
	limit := 75
	for utf8.RuneCountInString(line) > limit {
		runes := []rune(line)
		parts = append(parts, string(runes[:limit]))
		line = string(runes[limit:])
		limit = 74
	}
	parts = append(parts, line)
	return strings.Join(parts, "\r\n\t")
}
