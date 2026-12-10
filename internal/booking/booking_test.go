package booking

import (
	"slices"
	"testing"
)

func TestResult(t *testing.T) {
	var ok Result
	if !ok.Valid() || len(ok.Messages()) != 0 {
		t.Fatal("risultato vuoto deve essere valido")
	}
	r := Result{Issues: []Issue{{"Aula già prenotata", "BOOKING_CONFLICT"}, {"Date non valide", ""}}}
	if r.Valid() {
		t.Fatal("con motivi non è valido")
	}
	if !slices.Equal(r.Messages(), []string{"Aula già prenotata", "Date non valide"}) ||
		!slices.Equal(r.Codes(), []string{"BOOKING_CONFLICT", ""}) {
		t.Fatalf("messaggi %v codici %v", r.Messages(), r.Codes())
	}
}
