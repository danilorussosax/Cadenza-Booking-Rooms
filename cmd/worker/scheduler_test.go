package main

import (
	"context"
	"testing"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/config"
)

func TestNewJobsSchedulerConfigurazioneDiSviluppo(t *testing.T) {
	getenv := func(string) string { return "" }
	jobs, err := config.LoadJobs(getenv)
	if err != nil {
		t.Fatal(err)
	}
	u, err := config.LoadTenantURL(getenv)
	if err != nil {
		t.Fatal(err)
	}
	s, err := NewJobsScheduler(JobsWiring{Jobs: jobs, TenantURL: u, Registry: &fakeLister{n: 2}, Logger: quietLog})
	if err != nil {
		t.Fatal(err)
	}
	if got := s.o.Origins.ForSlug("monopoli"); got != "http://monopoli.localhost:5173" {
		t.Errorf("origine di sviluppo %q", got)
	}
	if len(s.o.Jobs) != 2 || s.o.Jobs[0].Name != JobReminder || s.o.Jobs[1].Name != JobRetention {
		t.Errorf("job %+v", s.o.Jobs)
	}
	list, err := s.o.Tenants.ActiveInstitutes(context.Background())
	if err != nil || len(list) != 2 || list[0].Info.Slug() != "ist-00000" {
		t.Errorf("istituti %+v, %v", list, err)
	}
}

func TestDailyOrarioDaMuro(t *testing.T) {
	d := Daily{Hour: 3}
	for _, c := range []struct {
		from, want string // ora di Roma
	}{
		{"2026-12-10T02:59:00+01:00", "2026-12-10T03:00:00+01:00"},
		{"2026-12-10T03:00:00+01:00", "2026-12-11T03:00:00+01:00"}, // strettamente dopo
		{"2026-03-28T04:00:00+01:00", "2026-03-29T03:00:00+02:00"}, // ora legale: 03:00 CEST
		{"2026-10-24T04:00:00+02:00", "2026-10-25T03:00:00+01:00"}, // ora solare: 03:00 CET
		{"2026-12-31T23:30:00+01:00", "2027-01-01T03:00:00+01:00"},
	} {
		from, _ := time.Parse(time.RFC3339, c.from)
		want, _ := time.Parse(time.RFC3339, c.want)
		if got := d.First(from, rome); !got.Equal(want) {
			t.Errorf("da %s: %s, atteso %s", c.from, got.In(rome), c.want)
		}
		if got := d.Next(from.Add(-time.Hour), from, rome); !got.Equal(want) {
			t.Errorf("Next da %s: %s, atteso %s", c.from, got.In(rome), c.want)
		}
	}
}

func TestEvery(t *testing.T) {
	e := Every(5 * time.Minute)
	now := time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC)
	if got := e.First(now, nil); !got.Equal(now) {
		t.Errorf("First = %s: il primo giro è subito", got)
	}
	if got := e.Next(now, now.Add(time.Minute), nil); !got.Equal(now.Add(5 * time.Minute)) {
		t.Errorf("Next = %s: dall'inizio del giro precedente", got)
	}
}

func TestNewSchedulerRifiutaJobIncompleti(t *testing.T) {
	ok := Job{Name: "x", Schedule: Every(time.Minute), Run: nil}
	if _, err := NewScheduler(SchedulerOptions{Conns: mapJobConns{}, Jobs: []Job{ok}}); err == nil {
		t.Error("job senza Run accettato")
	}
	if _, err := NewScheduler(SchedulerOptions{Jobs: nil}); err == nil {
		t.Error("scheduler senza Conns accettato")
	}
}
