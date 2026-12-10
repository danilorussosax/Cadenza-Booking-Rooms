package icalapi

import (
	"strings"
	"testing"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

func TestFoldLine(t *testing.T) {
	line := "DESCRIPTION:" + strings.Repeat("à", 200)
	got := foldLine(line)
	parts := strings.Split(got, "\r\n\t")
	if len(parts) != 3 || len([]rune(parts[0])) != 75 || len([]rune(parts[1])) != 74 {
		t.Fatalf("piegatura: %d parti %q", len(parts), got)
	}
	if strings.Join(parts, "") != line {
		t.Fatal("la piegatura perde caratteri")
	}
}

func TestSerieAttraversoIlCambioDellOra(t *testing.T) {
	rome, _ := time.LoadLocation("Europe/Rome")
	tipo := tenantdb.EnumBookingsTypeLezione
	row := func(id int32, d time.Time) tenantdb.IcalBookingsRow {
		return tenantdb.IcalBookingsRow{ID: id, RoomId: 1, StartTime: d, EndTime: d.Add(time.Hour), Type: &tipo}
	}
	// Lunedì 22 e 29 marzo 2027 alle 10 (il 28 cambia l'ora): 7 giorni di
	// calendario, 167 ore.
	rows := []tenantdb.IcalBookingsRow{
		row(1, time.Date(2027, 3, 22, 10, 0, 0, 0, rome)),
		row(2, time.Date(2027, 3, 29, 10, 0, 0, 0, rome)),
	}
	ics := BuildICS(rows, rome, time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC))
	if !strings.Contains(ics, "RRULE:FREQ=WEEKLY;COUNT=2;INTERVAL=1\r\n") || strings.Count(ics, "BEGIN:VEVENT") != 1 {
		t.Fatalf("serie non riconosciuta:\n%s", ics)
	}
	if !strings.Contains(ics, "DTSTART:20270322T090000Z\r\n") || !strings.Contains(ics, "SUMMARY:Aula · Lezione\r\n") {
		t.Fatalf("evento:\n%s", ics)
	}
	if BuildICS(nil, rome, time.Now()) != emptyCalendar {
		t.Fatal("calendario vuoto diverso")
	}
}
