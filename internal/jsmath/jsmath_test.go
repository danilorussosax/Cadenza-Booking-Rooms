package jsmath_test

import (
	"math"
	"testing"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/jsmath"
)

func TestRound(t *testing.T) {
	casi := []struct{ in, want float64 }{
		{0.5, 1}, {1.5, 2}, {2.5, 3}, {-0.5, 0}, {-1.5, -1}, {-2.5, -2},
		{0.49999999999999994, 0}, {2.4999, 2}, {-2.6, -3}, {1e16 + 1, 1e16 + 1},
	}
	for _, c := range casi {
		if got := jsmath.Round(c.in); got != c.want {
			t.Errorf("Round(%v) = %v, atteso %v", c.in, got, c.want)
		}
	}
	if !math.IsNaN(jsmath.Round(math.NaN())) || !math.IsInf(jsmath.Round(math.Inf(1)), 1) {
		t.Error("NaN e Inf devono passare invariati")
	}
}

// Il caso che su arm64 sbagliava: il prodotto del chiamante fuso con la
// sottrazione interna dopo l'inlining. Math.round((123/60)*10) = 21.
func TestRoundProdottoNonFuso(t *testing.T) {
	for m := 0.0; m <= 600; m++ {
		got := jsmath.Round((m / 60) * 10)
		want := math.Floor(float64((m/60)*10) + 0.5) // riferimento per i valori in gioco qui
		if v := float64((m / 60) * 10); v-math.Floor(v) == 0.5 {
			want = math.Floor(v) + 1
		}
		if got != want {
			t.Fatalf("m=%v: Round = %v, atteso %v", m, got, want)
		}
	}
	if got := jsmath.Round((123.0 / 60) * 10); got != 21 {
		t.Fatalf("Round((123/60)*10) = %v, atteso 21", got)
	}
}
