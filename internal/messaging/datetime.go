package messaging

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Giorni e fasce orarie del bot come services/messaging/dateTimeParser.js e
// lib/institutionTime.js della 1.x. Le date sono stringhe "YYYY-MM-DD" del
// calendario dell'istituto; gli istanti passano sempre dal fuso
// dell'istituto, mai da quello del processo.

const dateLayout = "2006-01-02"

// Clock è il tempo dell'istituto: fuso e orologio.
type Clock struct {
	Loc *time.Location
	Now func() time.Time
}

func (c Clock) loc() *time.Location {
	if c.Loc == nil {
		return time.UTC
	}
	return c.Loc
}

func (c Clock) now() time.Time {
	if c.Now == nil {
		return time.Now()
	}
	return c.Now()
}

// todayISO è institutionTime.todayIso(at).
func (c Clock) todayISO(at time.Time) string { return at.In(c.loc()).Format(dateLayout) }

// hhmm è institutionTime.hhmmOf(at).
func (c Clock) hhmm(at time.Time) string { return at.In(c.loc()).Format("15:04") }

// atLocal è institutionTime.atLocal(date, "HH:MM") con l'algoritmo di
// dayjs.tz: l'ora locale (anche con minuti oltre 59, che riportano come
// Date.UTC) diventa un istante; un'ora saltata al cambio dell'ora legale
// slitta in avanti, per un'ora ripetuta decide lo scarto in vigore adesso.
func (c Clock) atLocal(dateISO string, h, m int) time.Time {
	d, err := time.Parse(dateLayout, dateISO)
	if err != nil {
		return time.Time{}
	}
	local := d.Add(time.Duration(h)*time.Hour + time.Duration(m)*time.Minute)
	loc := c.loc()
	offset := func(t time.Time) time.Duration {
		_, off := t.In(loc).Zone()
		return time.Duration(off) * time.Second
	}
	o0 := offset(c.now())
	guess := local.Add(-o0)
	o2 := offset(guess)
	if o0 == o2 {
		return guess
	}
	guess = guess.Add(-(o2 - o0))
	o3 := offset(guess)
	if o2 == o3 {
		return guess
	}
	return local.Add(-min(o2, o3))
}

// dayBounds è dayBounds della 1.x: [00:00, 23:59:59.999] del giorno.
func (c Clock) dayBounds(dateISO string) (time.Time, time.Time) {
	start := c.atLocal(dateISO, 0, 0)
	l := start.In(c.loc())
	end := time.Date(l.Year(), l.Month(), l.Day(), 23, 59, 59, 999_000_000, c.loc())
	return start, end
}

// timeRange è una fascia oraria "14-15", "14:00-15:30".
type timeRange struct{ startH, startM, endH, endM int }

// timeRangeRE è TIME_RANGE_RE della 1.x (non ancorata).
var timeRangeRE = regexp.MustCompile(`(\d{1,2})(?::(\d{2}))?[` + jsSpaceClass + `]*[-–][` + jsSpaceClass + `]*(\d{1,2})(?::(\d{2}))?`)

// parseTimeRange è parseTimeRange della 1.x: i minuti non sono controllati
// (come nella 1.x "14:75" vale 15:15).
func parseTimeRange(s string) (timeRange, bool) {
	m := timeRangeRE.FindStringSubmatch(s)
	if m == nil {
		return timeRange{}, false
	}
	num := func(x string) int {
		if x == "" {
			return 0
		}
		n, _ := strconv.Atoi(x)
		return n
	}
	r := timeRange{startH: num(m[1]), startM: num(m[2]), endH: num(m[3]), endM: num(m[4])}
	if r.startH > 23 || r.endH > 23 {
		return timeRange{}, false
	}
	if r.endH < r.startH || (r.endH == r.startH && r.endM <= r.startM) {
		return timeRange{}, false
	}
	return r, true
}

// label è "HH:MM–HH:MM" con i valori scritti dall'utente.
func (r timeRange) label() string {
	return fmt.Sprintf("%02d:%02d–%02d:%02d", r.startH, r.startM, r.endH, r.endM)
}

// instants è rangeToInstants della 1.x.
func (c Clock) instants(dateISO string, r timeRange) (time.Time, time.Time) {
	return c.atLocal(dateISO, r.startH, r.startM), c.atLocal(dateISO, r.endH, r.endM)
}

// dayNames sono i nomi dei giorni accettati (isoWeekday: 1 = lunedì).
var dayNames = map[string]int{
	"lun": 1, "lunedì": 1, "lunedi": 1,
	"mar": 2, "martedì": 2, "martedi": 2,
	"mer": 3, "mercoledì": 3, "mercoledi": 3,
	"gio": 4, "giovedì": 4, "giovedi": 4,
	"ven": 5, "venerdì": 5, "venerdi": 5,
	"sab": 6, "sabato": 6,
	"dom": 7, "domenica": 7,
}

// dateFormats sono DATE_FORMATS della 1.x: espressione e posizione dei
// gruppi anno, mese, giorno.
var dateFormats = []struct {
	re    *regexp.Regexp
	order [3]int
}{
	{regexp.MustCompile(`^(\d{4})-(\d{2})-(\d{2})$`), [3]int{1, 2, 3}},
	{regexp.MustCompile(`^(\d{2})/(\d{2})/(\d{4})$`), [3]int{3, 2, 1}},
	{regexp.MustCompile(`^(\d{2})-(\d{2})-(\d{4})$`), [3]int{3, 2, 1}},
	{regexp.MustCompile(`^(\d{1,2})/(\d{1,2})/(\d{4})$`), [3]int{3, 2, 1}},
	{regexp.MustCompile(`^(\d{1,2})-(\d{1,2})-(\d{4})$`), [3]int{3, 2, 1}},
}

// addDaysISO è addDaysIso della 1.x.
func addDaysISO(iso string, n int) string {
	d, err := time.Parse(dateLayout, iso)
	if err != nil {
		return iso
	}
	return d.AddDate(0, 0, n).Format(dateLayout)
}

func isoWeekday(iso string) int {
	d, _ := time.Parse(dateLayout, iso)
	if wd := int(d.Weekday()); wd != 0 {
		return wd
	}
	return 7
}

// parseDayQuery è parseDayQuery della 1.x: "oggi", "domani", il nome di un
// giorno (prossima occorrenza, oggi compreso) o una data in uno dei formati
// di dateFormats; "" se non riconosciuta.
//
// Nella 1.x i nomi dei giorni sono le chiavi di un oggetto JavaScript, che
// eredita quelle di Object.prototype: "constructor" e "__proto__" entrano
// in un ciclo che blocca il processo per secondi e finisce in eccezione
// (nessuna risposta). Qui sono date non valide.
func (c Clock) parseDayQuery(s string) string {
	term := strings.ToLower(jsTrim(s))
	if term == "" {
		return ""
	}
	today := c.todayISO(c.now())
	switch term {
	case "oggi":
		return today
	case "domani":
		return addDaysISO(today, 1)
	}
	if target, ok := dayNames[term]; ok {
		d := today
		for isoWeekday(d) != target {
			d = addDaysISO(d, 1)
		}
		return d
	}
	for _, f := range dateFormats {
		m := f.re.FindStringSubmatch(term)
		if m == nil {
			continue
		}
		y, _ := strconv.Atoi(m[f.order[0]])
		mo, _ := strconv.Atoi(m[f.order[1]])
		d, _ := strconv.Atoi(m[f.order[2]])
		iso := fmt.Sprintf("%04d-%02d-%02d", y, mo, d)
		// Date.UTC della 1.x porta gli anni 0–99 nel Novecento: la verifica
		// del calendario (addDaysIso(iso, 0) === iso) li rifiuta.
		if y < 100 || mo < 1 || mo > 12 || d < 1 {
			continue
		}
		if t, err := time.Parse(dateLayout, iso); err == nil && t.Format(dateLayout) == iso {
			return iso
		}
	}
	return ""
}

// isoMillis è Date.prototype.toISOString.
func isoMillis(t time.Time) string {
	return t.UTC().Format("2006-01-02T15:04:05.000Z")
}
