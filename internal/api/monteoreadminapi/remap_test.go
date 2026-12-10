package monteoreadminapi_test

import (
	"strings"
	"testing"
)

// La firma delle prenotazioni deve sostituire davvero gli id (numeri
// json.Number del decoder ordinato), altrimenti il confronto torna a
// dipendere dall'ordine di inserimento.
func TestRemapBookings(t *testing.T) {
	v, err := decodeOrdered([]byte(`{"slot":{"bookingId":7},"schedules":[{"generatedBookingIds":[7,9]}],"booking":{"id":9},"altro":7}`))
	if err != nil {
		t.Fatal(err)
	}
	refs := map[string]string{"7": "P7", "9": "P9"}
	got := show(remapBookings(v, refs))
	for _, want := range []string{`"bookingId":"P7"`, `"generatedBookingIds":["P7","P9"]`, `"booking":{"id":"P9"}`, `"altro":7`} {
		if !strings.Contains(got, want) {
			t.Errorf("manca %s in %s", want, got)
		}
	}
}
