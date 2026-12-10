package mailadminapi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/mail"
)

// Nomi italiani di dayjs/locale/it.
var (
	weekdaysIT    = [...]string{"domenica", "lunedì", "martedì", "mercoledì", "giovedì", "venerdì", "sabato"}
	monthsIT      = [...]string{"gennaio", "febbraio", "marzo", "aprile", "maggio", "giugno", "luglio", "agosto", "settembre", "ottobre", "novembre", "dicembre"}
	monthsShortIT = [...]string{"gen", "feb", "mar", "apr", "mag", "giu", "lug", "ago", "set", "ott", "nov", "dic"}
)

// formatLong è 'dddd D MMMM YYYY'.
func formatLong(t time.Time) string {
	return fmt.Sprintf("%s %d %s %d", weekdaysIT[t.Weekday()], t.Day(), monthsIT[t.Month()-1], t.Year())
}

// formatNotification è 'DD MMM YYYY · HH:mm' (con secondi: ':ss').
func formatNotification(t time.Time, seconds bool) string {
	layout := "15:04"
	if seconds {
		layout = "15:04:05"
	}
	return fmt.Sprintf("%02d %s %d · %s", t.Day(), monthsShortIT[t.Month()-1], t.Year(), t.Format(layout))
}

// field è una coppia chiave/valore di un oggetto JSON ordinato.
type field struct {
	key string
	val any // string, int o fields
}

// fields è un oggetto JSON con le chiavi nell'ordine della 1.x.
type fields []field

// MarshalJSON implementa json.Marshaler mantenendo l'ordine.
func (f fields) MarshalJSON() ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteByte('{')
	for i, kv := range f {
		if i > 0 {
			buf.WriteByte(',')
		}
		k, _ := json.Marshal(kv.key)
		buf.Write(k)
		buf.WriteByte(':')
		var enc bytes.Buffer
		e := json.NewEncoder(&enc)
		e.SetEscapeHTML(false)
		if err := e.Encode(kv.val); err != nil {
			return nil, err
		}
		buf.Write(bytes.TrimSuffix(enc.Bytes(), []byte("\n")))
	}
	buf.WriteByte('}')
	return buf.Bytes(), nil
}

// context è il contesto dei modelli per il renderer.
func (f fields) context() mail.Context {
	out := mail.Context{}
	for _, kv := range f {
		if sub, ok := kv.val.(fields); ok {
			out[kv.key] = sub.context()
		} else {
			out[kv.key] = kv.val
		}
	}
	return out
}

// variables è availableVariables della 1.x: "radice.foglia" in ordine.
func (f fields) variables() []string {
	var out []string
	for _, root := range f {
		for _, leaf := range root.val.(fields) {
			out = append(out, root.key+"."+leaf.key)
		}
	}
	return out
}

// sampleContext è sampleContext di routes/mailTemplates.js: dati d'esempio
// per tutte le famiglie di modelli, con le date relative ad adesso (now nel
// fuso del processo della 1.x).
func sampleContext(now time.Time) fields {
	start := now.AddDate(0, 0, 2)
	start = time.Date(start.Year(), start.Month(), start.Day(), 15, 0, 0, start.Nanosecond(), start.Location())
	end := start.Add(90 * time.Minute)
	loanFrom, loanTo := now.AddDate(0, 0, 1), now.AddDate(0, 0, 15)
	return fields{
		{"user", fields{
			{"firstName", "Mario"}, {"lastName", "Rossi"},
			{"email", "mario.rossi@example.com"}, {"matricola", "STU-1234"},
		}},
		{"booking", fields{
			{"type", "Studio individuale"}, {"purpose", "Studio Bach · Suite I"}, {"cancelReason", "Imprevisto"},
			{"dateLong", formatLong(start)}, {"dateShort", start.Format("02/01/2006")},
			{"timeRange", start.Format("15:04") + " – " + end.Format("15:04")},
			{"startTime", start.Format("15:04")}, {"endTime", end.Format("15:04")}, {"duration", "1h 30m"},
		}},
		{"room", fields{{"name", "Aula Verdi"}, {"floor", "Primo Piano"}, {"capacity", 25}}},
		{"building", fields{{"name", "SEDE CENTRALE"}}},
		{"instrument", fields{
			{"name", "Violino Stradivari"}, {"code", "STR-001"}, {"brand", "Stradivari"},
			{"model", "1715"}, {"serialNumber", "SN-19384"},
		}},
		{"loan", fields{
			{"fromDateLong", formatLong(loanFrom)}, {"toDateLong", formatLong(loanTo)},
			{"fromDateShort", loanFrom.Format("02/01/2006")}, {"toDateShort", loanTo.Format("02/01/2006")},
			{"durationLabel", "15 giorni"}, {"daysToReturn", 14},
			{"notes", "Per concerto saggio di fine anno"}, {"status", "active"},
		}},
		{"announcement", fields{
			{"title", "Sospensione attività didattica"},
			{"body", "Il giorno 8 dicembre il Conservatorio rimarrà chiuso per festività."},
			{"publishedAtLong", formatLong(now)}, {"expiresAtLong", formatLong(now.AddDate(0, 0, 7))},
		}},
		{"institute", fields{
			{"name", `Conservatorio di Musica "Nino Rota"`},
			{"copyright", "Copyright © 2026 by Danilo Russo"},
		}},
		{"now", fields{{"dateTime", formatNotification(now, false)}}},
		{"extra", fields{
			{"claimUrl", "https://cadenza.example.it/booking/claim/abc123"},
			{"expiresAt", formatNotification(now.Add(15*time.Minute), false)},
		}},
	}
}
