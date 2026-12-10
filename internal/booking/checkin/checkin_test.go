package checkin

import (
	"testing"
	"time"
)

func TestFinestra(t *testing.T) {
	start := time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC)
	thr := Default
	cases := []struct {
		now  time.Time
		want Phase
	}{
		{start.Add(-5*time.Minute - time.Millisecond), TooEarly},
		{start.Add(-5 * time.Minute), Open},
		{start, Open},
		{start.Add(15 * time.Minute), Open},
		{start.Add(15*time.Minute + time.Millisecond), TooLate},
	}
	for _, c := range cases {
		if got := thr.PhaseAt(start, c.now); got != c.want {
			t.Errorf("PhaseAt(%v) = %s, atteso %s", c.now.Sub(start), got, c.want)
		}
	}
	from, to := thr.CandidateRange(start)
	if !from.Equal(start.Add(-15*time.Minute)) || !to.Equal(start.Add(24*time.Hour)) {
		t.Errorf("CandidateRange = %v, %v", from, to)
	}
}

func TestRequired(t *testing.T) {
	tr, fa := true, false
	cases := []struct {
		room, building *bool
		want           bool
	}{
		{&tr, &fa, true},
		{&fa, &tr, false},
		{nil, &tr, true},
		{nil, &fa, false},
		{nil, nil, false},
	}
	for _, c := range cases {
		if got := Required(c.room, c.building); got != c.want {
			t.Errorf("Required(%v, %v) = %v", c.room, c.building, got)
		}
	}
}

func TestIsGhost(t *testing.T) {
	start := time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC)
	now := start.Add(20 * time.Minute)
	tr := true
	b := Booking{Status: "confirmed", Start: start, RoomRequire: &tr}
	if !Default.IsGhost(b, now) {
		t.Fatal("dovrebbe essere fantasma")
	}
	for _, mod := range []func(*Booking){
		func(b *Booking) { b.CheckedIn = true },
		func(b *Booking) { b.AutoCancelled = true },
		func(b *Booking) { b.Status = "cancelled" },
		func(b *Booking) { b.RoomRequire = nil },
	} {
		c := b
		mod(&c)
		if Default.IsGhost(c, now) {
			t.Errorf("non dovrebbe essere fantasma: %+v", c)
		}
	}
	if Default.IsGhost(b, start.Add(10*time.Minute)) {
		t.Error("finestra ancora aperta")
	}
}

func TestRete(t *testing.T) {
	cidrs := []string{"10.0.0.0/8", " 192.168.1.0/24 ", "non-valido", "2001:db8::/32"}
	cases := []struct {
		ip   string
		want bool
	}{
		{"10.1.2.3", true},
		{"::ffff:192.168.1.7", true},
		{"192.168.2.1", false},
		{"2001:db8::1", true},
		{"::1", false},
		{"", false},
		{"boh", false},
	}
	for _, c := range cases {
		if got := IPInCIDRList(c.ip, cidrs); got != c.want {
			t.Errorf("IPInCIDRList(%q) = %v", c.ip, got)
		}
	}
	if IPInCIDRList("10.0.0.1", nil) {
		t.Error("lista vuota")
	}
	for in, want := range map[string]string{
		"::ffff:192.168.1.234":    "192.168.1.234",
		"0:0:0:0:0:0:0:1":         "::1",
		"127.0.0.1":               "127.0.0.1",
		"":                        "",
		"non-un-ip":               "non-un-ip",
		"2001:0db8:0000:0000::01": "2001:db8::1",
	} {
		if got := NormalizeIP(in); got != want {
			t.Errorf("NormalizeIP(%q) = %q, atteso %q", in, got, want)
		}
	}
}
