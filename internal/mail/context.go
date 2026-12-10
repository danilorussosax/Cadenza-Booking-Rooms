package mail

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Nomi italiani di dayjs/locale/it, minuscoli come nella 1.x.
var (
	weekdaysIT    = [...]string{"domenica", "lunedì", "martedì", "mercoledì", "giovedì", "venerdì", "sabato"}
	monthsIT      = [...]string{"gennaio", "febbraio", "marzo", "aprile", "maggio", "giugno", "luglio", "agosto", "settembre", "ottobre", "novembre", "dicembre"}
	monthsShortIT = [...]string{"gen", "feb", "mar", "apr", "mag", "giu", "lug", "ago", "set", "ott", "nov", "dic"}
)

// formatDateLong è il formato dayjs 'dddd D MMMM YYYY' in italiano.
func formatDateLong(t time.Time) string {
	return fmt.Sprintf("%s %d %s %d", weekdaysIT[t.Weekday()], t.Day(), monthsIT[t.Month()-1], t.Year())
}

// formatDateShort è 'DD/MM/YYYY'.
func formatDateShort(t time.Time) string { return t.Format("02/01/2006") }

// formatHHmm è 'HH:mm'.
func formatHHmm(t time.Time) string { return t.Format("15:04") }

// formatNotificationDateTime è 'DD MMM YYYY · HH:mm' in italiano
// (DT_NOTIFICATION di services/mailContext.js).
func formatNotificationDateTime(t time.Time) string {
	return fmt.Sprintf("%02d %s %d · %s", t.Day(), monthsShortIT[t.Month()-1], t.Year(), formatHHmm(t))
}

// formatDuration replica il campo booking.duration di buildBookingContext:
// minuti interi (troncati), "Xh Ym" da un'ora in su.
func formatDuration(start, end time.Time) string {
	minutes := max(0, int64(end.Sub(start)/time.Minute))
	if minutes >= 60 {
		return fmt.Sprintf("%dh %dm", minutes/60, minutes%60)
	}
	return fmt.Sprintf("%d min", minutes)
}

// typeLabels è TYPE_LABEL di services/emailService.js.
var typeLabels = map[string]string{
	"studio_individuale": "Studio individuale",
	"lezione":            "Lezione",
	"prova":              "Prova",
	"concerto":           "Concerto",
	"altro":              "Altro",
}

// DefaultCopyright è il piè di pagina delle notifiche quando l'istituto non
// ha un copyright (variante "notification", footerHint "email").
const DefaultCopyright = "Cadenza · Per disattivare le notifiche email vai sul tuo profilo."

// Recipient è l'utente a cui è intestata la mail ("user" nel contesto).
type Recipient struct {
	FirstName string
	LastName  string
	Email     string
	// Matricola è "" per le notifiche di prenotazione: loadFull della 1.x non
	// carica il campo.
	Matricola string
}

// BookingData sono i dati della prenotazione usati dai modelli. I campi
// facoltativi nil valgono null nella 1.x.
type BookingData struct {
	Start        time.Time
	End          time.Time
	Type         *string
	Purpose      *string
	CancelReason *string
	// Room nil: aula cancellata (include nullo nella 1.x).
	Room *RoomData
}

// RoomData è l'aula con il suo edificio (BuildingName nil: edificio
// cancellato).
type RoomData struct {
	Name         string
	Floor        string
	Capacity     *int32
	BuildingName *string
}

// InstituteData è la riga Institute letta da buildBookingContext; nil se
// l'istituto non c'è.
type InstituteData struct {
	Name      string
	Copyright *string
}

// BookingContext replica buildBookingContext di services/emailService.js con
// il contesto comune di mailContext.buildTemplateContext: tutte le date nel
// fuso loc, now è l'istante della composizione, baseURL è FRONTEND_URL senza
// "/" finale, extra il campo libero del kind (stringhe).
func BookingContext(user Recipient, b BookingData, inst *InstituteData, loc *time.Location, now time.Time, baseURL string, extra map[string]string) Context {
	start := b.Start.In(loc)
	end := b.End.In(loc)

	var bookingType any
	if b.Type != nil {
		if l, ok := typeLabels[*b.Type]; ok {
			bookingType = l
		} else if *b.Type != "" {
			bookingType = *b.Type
		}
	}

	room := Context{"name": "", "floor": "", "capacity": ""}
	building := Context{"name": ""}
	if r := b.Room; r != nil {
		room["name"] = r.Name
		room["floor"] = r.Floor
		if r.Capacity != nil && *r.Capacity != 0 {
			room["capacity"] = strconv.Itoa(int(*r.Capacity))
		}
		if r.BuildingName != nil {
			building["name"] = *r.BuildingName
		}
	}

	name := "Cadenza"
	copyright := DefaultCopyright
	if inst != nil {
		if inst.Name != "" {
			name = inst.Name
		}
		if inst.Copyright != nil && *inst.Copyright != "" {
			copyright = *inst.Copyright
		}
	}
	n := now.In(loc)

	ex := Context{}
	for k, v := range extra {
		ex[k] = v
	}

	return Context{
		"user": Context{
			"firstName": user.FirstName,
			"lastName":  user.LastName,
			"email":     user.Email,
			"matricola": user.Matricola,
		},
		"booking": Context{
			"type":         bookingType,
			"purpose":      orEmpty(b.Purpose),
			"cancelReason": orEmpty(b.CancelReason),
			"dateLong":     formatDateLong(start),
			"dateShort":    formatDateShort(start),
			"timeRange":    formatHHmm(start) + " – " + formatHHmm(end),
			"startTime":    formatHHmm(start),
			"endTime":      formatHHmm(end),
			"duration":     formatDuration(start, end),
		},
		"room":      room,
		"building":  building,
		"institute": Context{"name": name, "copyright": copyright},
		"now": Context{
			"dateTime": formatNotificationDateTime(n),
			"date":     formatDateShort(n),
			"time":     formatHHmm(n),
		},
		"baseUrl": strings.TrimSuffix(baseURL, "/"),
		"extra":   ex,
	}
}

func orEmpty(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}
