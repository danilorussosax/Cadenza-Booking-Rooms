package apierror

import (
	"database/sql"
	"errors"
	"fmt"
	"reflect"
	"testing"
)

func TestNewEOpzioni(t *testing.T) {
	t.Parallel()
	cause := errors.New("causa")
	cases := []struct {
		name string
		got  *Error
		want *Error
	}{
		{
			name: "stato predefinito 400",
			got:  New(CodeBookingInvalid, "Prenotazione non valida"),
			want: &Error{Status: 400, Code: CodeBookingInvalid, Message: "Prenotazione non valida"},
		},
		{
			name: "tutte le opzioni",
			got: New(CodeAmendmentLimitReached, "Limite raggiunto",
				WithStatus(409), WithDetails([]string{"d"}), WithFields("a", "b"),
				WithParams(map[string]any{"max": 3}), WithExtra("k", "v"), WithCause(cause)),
			want: &Error{
				Status: 409, Code: CodeAmendmentLimitReached, Message: "Limite raggiunto",
				Details: []string{"d"}, Fields: []string{"a", "b"},
				Params: map[string]any{"max": 3}, Extra: map[string]any{"k": "v"}, Cause: cause,
			},
		},
		{
			name: "HTTP senza codice",
			got:  HTTP(401, "Token mancante"),
			want: &Error{Status: 401, Message: "Token mancante"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if !reflect.DeepEqual(tc.got, tc.want) {
				t.Errorf("got %#v\nwant %#v", tc.got, tc.want)
			}
		})
	}
}

func TestErrorString(t *testing.T) {
	t.Parallel()
	cases := []struct {
		err  *Error
		want string
	}{
		{New(CodeNotFound, "Non trovato"), "NOT_FOUND: Non trovato"},
		{HTTP(403, "Vietato"), "Vietato"},
		{New(CodeFKViolation, "Referenziato", WithCause(errors.New("pq: fk"))), "FK_VIOLATION: Referenziato: pq: fk"},
	}
	for _, tc := range cases {
		if got := tc.err.Error(); got != tc.want {
			t.Errorf("Error() = %q, atteso %q", got, tc.want)
		}
	}
}

func TestErrorsAsIsHasCode(t *testing.T) {
	t.Parallel()
	domain := New(CodeRoomNotFound, "Aula non trovata", WithStatus(404), WithCause(sql.ErrNoRows))
	wrapped := fmt.Errorf("carico aula: %w", domain)

	var e *Error
	if !errors.As(wrapped, &e) || e != domain {
		t.Fatal("errors.As non ritrova l'*Error avvolto")
	}
	if !errors.Is(wrapped, sql.ErrNoRows) {
		t.Error("errors.Is non raggiunge la causa")
	}
	cases := []struct {
		err  error
		code Code
		want bool
	}{
		{wrapped, CodeRoomNotFound, true},
		{wrapped, CodeNotFound, false},
		{errors.New("altro"), CodeRoomNotFound, false},
		{nil, CodeRoomNotFound, false},
		{HTTP(403, "x"), "", true},
	}
	for _, tc := range cases {
		if got := HasCode(tc.err, tc.code); got != tc.want {
			t.Errorf("HasCode(%v, %q) = %v, atteso %v", tc.err, tc.code, got, tc.want)
		}
	}
}
