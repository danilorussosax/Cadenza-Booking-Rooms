// Package jsonx serializza i valori in JSON esattamente come la 1.x (Node,
// Sequelize), così il frontend e i test di contratto non vedono differenze.
//
//   - Time: istante, come Date.prototype.toISOString() di JavaScript: sempre
//     UTC, millisecondi a 3 cifre, suffisso Z ("2026-12-10T08:13:47.092Z").
//     Le colonne timestamptz della 1.x (createdAt, startTime, …).
//   - Date: data senza ora, come DATEONLY di Sequelize ("2026-11-02").
//
// Per i campi nullable usare *Time / *Date: nil diventa null.
package jsonx

import (
	"encoding/json"
	"fmt"
	"time"
)

const (
	jsISO    = "2006-01-02T15:04:05.000Z"
	dateOnly = "2006-01-02"
)

// Time è un istante serializzato come toISOString() di JavaScript.
type Time time.Time

// NewTime converte un time.Time.
func NewTime(t time.Time) Time { return Time(t) }

// TimePtr converte un *time.Time nullable (nil resta nil).
func TimePtr(t *time.Time) *Time {
	if t == nil {
		return nil
	}
	v := Time(*t)
	return &v
}

// MarshalJSON implementa json.Marshaler.
func (t Time) MarshalJSON() ([]byte, error) {
	tt := time.Time(t).UTC().Truncate(time.Millisecond)
	if y := tt.Year(); y < 0 || y > 9999 {
		return nil, fmt.Errorf("jsonx: anno %d fuori dall'intervallo di toISOString", y)
	}
	return json.Marshal(tt.Format(jsISO))
}

// UnmarshalJSON accetta RFC 3339 (con o senza frazioni di secondo).
func (t *Time) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	v, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return fmt.Errorf("jsonx: istante non valido %q: %w", s, err)
	}
	*t = Time(v)
	return nil
}

// Date è una data senza ora, serializzata come "YYYY-MM-DD".
type Date time.Time

// NewDate converte un time.Time: conta solo anno, mese e giorno.
func NewDate(t time.Time) Date { return Date(t) }

// DatePtr converte un *time.Time nullable (nil resta nil).
func DatePtr(t *time.Time) *Date {
	if t == nil {
		return nil
	}
	v := Date(*t)
	return &v
}

// MarshalJSON implementa json.Marshaler.
func (d Date) MarshalJSON() ([]byte, error) {
	return json.Marshal(time.Time(d).Format(dateOnly))
}

// UnmarshalJSON accetta solo "YYYY-MM-DD".
func (d *Date) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	v, err := time.Parse(dateOnly, s)
	if err != nil {
		return fmt.Errorf("jsonx: data non valida %q: %w", s, err)
	}
	*d = Date(v)
	return nil
}
