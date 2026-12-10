package platform

import (
	"context"
	"errors"
	"testing"
	"uuid"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/tenancy"
)

type fakeLookup struct {
	inst Institute
	err  error
	host string
}

func (f *fakeLookup) LookupByHost(_ context.Context, host string) (Institute, error) {
	f.host = host
	return f.inst, f.err
}

func TestTenancyRegistry(t *testing.T) {
	inst := Institute{
		Slug:     "monopoli",
		Status:   StatusActive,
		Timezone: "Europe/Rome",
		Modules:  []string{"monteOre", "instrumentLoans"},
		Plan:     "professional",
	}
	inst.ID = uuid.MustParse("0190f1a2-b3c4-4d5e-8f9a-0b1c2d3e4f50")

	t.Run("istituto trovato → tenant con gli stessi dati", func(t *testing.T) {
		f := &fakeLookup{inst: inst}
		got, err := NewTenancyRegistry(f).LookupByHost(context.Background(), "monopoli.cadenza.it")
		if err != nil {
			t.Fatal(err)
		}
		if f.host != "monopoli.cadenza.it" {
			t.Errorf("host passato = %q", f.host)
		}
		if got.ID() != "0190f1a2-b3c4-4d5e-8f9a-0b1c2d3e4f50" || got.Slug() != "monopoli" ||
			got.Status() != tenancy.StatusActive || got.Plan() != "professional" ||
			!got.HasModule("monteOre") || got.TimeZone().String() != "Europe/Rome" {
			t.Errorf("tenant = %v", got)
		}
	})

	t.Run("stato non attivo restituito comunque (decide il middleware)", func(t *testing.T) {
		s := inst
		s.Status = StatusSuspended
		got, err := NewTenancyRegistry(&fakeLookup{inst: s}).LookupByHost(context.Background(), "x")
		if err != nil || got.Status() != tenancy.StatusSuspended {
			t.Fatalf("got %v, %v", got, err)
		}
	})

	t.Run("ErrNotFound → tenancy.ErrUnknownHost", func(t *testing.T) {
		_, err := NewTenancyRegistry(&fakeLookup{err: ErrNotFound}).LookupByHost(context.Background(), "x")
		if !errors.Is(err, tenancy.ErrUnknownHost) {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("guasto del DB → errore che NON è ErrUnknownHost", func(t *testing.T) {
		boom := errors.New("connessione persa")
		_, err := NewTenancyRegistry(&fakeLookup{err: boom}).LookupByHost(context.Background(), "x")
		if !errors.Is(err, boom) || errors.Is(err, tenancy.ErrUnknownHost) {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("stato sconosciuto → errore", func(t *testing.T) {
		s := inst
		s.Status = "boh"
		if _, err := NewTenancyRegistry(&fakeLookup{inst: s}).LookupByHost(context.Background(), "x"); err == nil {
			t.Fatal("atteso errore")
		}
	})
}
