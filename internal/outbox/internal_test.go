package outbox

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestBackoffCome1x(t *testing.T) {
	// backoffMs della 1.x: 2^attempts × 30s, al massimo 1 ora.
	casi := map[int]time.Duration{
		0: 30 * time.Second, 1: time.Minute, 2: 2 * time.Minute, 3: 4 * time.Minute,
		4: 8 * time.Minute, 5: 16 * time.Minute, 6: 32 * time.Minute, 7: time.Hour, 50: time.Hour,
	}
	for att, want := range casi {
		if got := Backoff(att, time.Hour); got != want {
			t.Errorf("Backoff(%d) = %s, atteso %s", att, got, want)
		}
	}
}

func TestSMTPCodeEHardBounce(t *testing.T) {
	casi := []struct {
		err  error
		code int
		hard bool
	}{
		{&SMTPError{Code: 550, Msg: "utente sconosciuto"}, 550, true},
		{fmt.Errorf("avvolto: %w", &SMTPError{Code: 551}), 551, true},
		{&SMTPError{Code: 553}, 553, true},
		{&SMTPError{Code: 511}, 511, true},
		{&SMTPError{Code: 521}, 521, true},
		{&SMTPError{Code: 552}, 552, false},
		{&SMTPError{Code: 554}, 554, false},
		{&SMTPError{Code: 421}, 421, false},
		{&SMTPError{Code: 451}, 451, false},
		// Senza codice strutturato: le tre cifre all'inizio del messaggio.
		{errors.New("550 5.1.1 user unknown"), 550, true},
		{errors.New("  553 indirizzo non valido"), 553, true},
		{errors.New("errore 550 in mezzo"), 0, false},
		{errors.New("5500 troppe cifre"), 0, false},
		{errors.New("Connection timeout"), 0, false},
		{nil, 0, false},
	}
	for _, c := range casi {
		code, hard := isHardBounce(c.err)
		if code != c.code || hard != c.hard {
			t.Errorf("%v: codice %d hard %t, attesi %d %t", c.err, code, hard, c.code, c.hard)
		}
	}
}

func TestJSSlice(t *testing.T) {
	if got := jsSlice("abc", 10); got != "abc" {
		t.Fatal(got)
	}
	if got := jsSlice(strings.Repeat("x", 1200), 1000); len(got) != 1000 {
		t.Fatal(len(got))
	}
	// "à" è un'unità UTF-16 (2 byte UTF-8); "😀" sono due unità.
	if got := jsSlice("àààà", 2); got != "àà" {
		t.Fatal(got)
	}
	if got := jsSlice("a😀b", 2); got != "a" {
		t.Fatalf("coppia surrogata tagliata: %q", got)
	}
	if got := jsSlice("a😀b", 3); got != "a😀" {
		t.Fatal(got)
	}
}
