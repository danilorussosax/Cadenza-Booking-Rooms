package icalapi_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/bookingjson/bjtest"
)

// TestIntegrazioneIcal: token iCal e JWT danno lo stesso calendario, con le
// intestazioni della 1.x; un token revocato (tokenVersion cambiata) no.
func TestIntegrazioneIcal(t *testing.T) {
	g := bjtest.NewEnv(t, register, bjtest.Seed()+seedIcal())
	byToken := g.Do(t, "GET", "/api/bookings/ical?token="+bjtest.IcalToken, "", nil)
	byJWT := g.Do(t, "GET", "/api/bookings/ical", "studente", nil)
	if byToken.Status != http.StatusOK || byJWT.Status != http.StatusOK {
		t.Fatalf("stati %d, %d", byToken.Status, byJWT.Status)
	}
	if ct := byToken.Header.Get("Content-Type"); ct != "text/calendar; charset=utf-8" {
		t.Fatalf("Content-Type %q", ct)
	}
	if cd := byToken.Header.Get("Content-Disposition"); cd != `inline; filename="cadenza.ics"` {
		t.Fatalf("Content-Disposition %q", cd)
	}
	body := string(byToken.Body)
	if strings.Count(body, "BEGIN:VEVENT") != 6 || !strings.Contains(body, "RRULE:FREQ=WEEKLY;COUNT=3;INTERVAL=1") {
		t.Fatalf("calendario:\n%s", body)
	}
	if strings.Contains(body, "booking-16@") || strings.Contains(body, "booking-17@") || strings.Contains(body, "booking-18@") {
		t.Fatalf("prenotazioni escluse presenti:\n%s", body)
	}

	// ETag e If-None-Match come res.send di Express.
	etag := byToken.Header.Get("ETag")
	req, _ := http.NewRequest("GET", g.Srv.URL+"/api/bookings/ical?token="+bjtest.IcalToken, nil)
	req.Header.Set("If-None-Match", etag)
	res, err := g.Srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if etag == "" || res.StatusCode != http.StatusNotModified {
		t.Fatalf("ETag %q, stato con If-None-Match %d", etag, res.StatusCode)
	}

	bjtest.Exec(t, `UPDATE users SET "tokenVersion" = 1 WHERE id = 2`, g.Pool)
	if s := g.Do(t, "GET", "/api/bookings/ical", "studente", nil).Status; s != http.StatusUnauthorized {
		t.Fatalf("JWT revocato: stato %d", s)
	}
	if s := g.Do(t, "GET", "/api/bookings/ical?token="+bjtest.IcalToken, "", nil).Status; s != http.StatusOK {
		t.Fatalf("token iCal dopo la revoca del JWT: stato %d", s)
	}
}
