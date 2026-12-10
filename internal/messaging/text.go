package messaging

import (
	"strings"
	"time"
	"unicode/utf16"
)

// Testo delle risposte come services/messaging/telegramText.js della 1.x:
// Markdown legacy di Telegram, troncamento, giorni e orari in italiano nel
// fuso dell'istituto. Le lunghezze sono in unità UTF-16, come String.length
// di JavaScript.

// isJSSpace dice se r è uno spazio per \s e trim() di JavaScript.
func isJSSpace(r rune) bool {
	switch r {
	case '\t', '\n', '\v', '\f', '\r', ' ', 0x00a0, 0x1680, 0x2028, 0x2029, 0x202f, 0x205f, 0x3000, 0xfeff:
		return true
	}
	return r >= 0x2000 && r <= 0x200a
}

// jsSpaceClass è \s di JavaScript in una classe di caratteri RE2.
const jsSpaceClass = `\t\n\x0B\f\r \x{00a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}\x{feff}`

// jsTrim è String.prototype.trim.
func jsTrim(s string) string { return strings.TrimFunc(s, isJSSpace) }

// collapseSpaces è replace(/\s+/g, ' ').
func collapseSpaces(s string) string {
	var b strings.Builder
	inSpace := false
	for _, r := range s {
		if isJSSpace(r) {
			if !inSpace {
				b.WriteByte(' ')
			}
			inSpace = true
			continue
		}
		inSpace = false
		b.WriteRune(r)
	}
	return b.String()
}

// splitJSSpaces è s.split(/\s+/) su una stringa già senza spazi ai lati.
func splitJSSpaces(s string) []string {
	return strings.FieldsFunc(s, isJSSpace)
}

// mdSafe è mdSafe della 1.x: toglie i caratteri speciali del Markdown legacy
// di Telegram (* _ ` [ ]), comprime gli spazi e li toglie ai lati. Con
// entità non bilanciate Telegram rifiuta il messaggio (400) e l'utente non
// riceve nulla.
func mdSafe(s string) string {
	s = strings.Map(func(r rune) rune {
		switch r {
		case '*', '_', '`', '[', ']':
			return ' '
		}
		return r
	}, s)
	return jsTrim(collapseSpaces(s))
}

// utf16Len è String.length.
func utf16Len(s string) int {
	n := 0
	for _, r := range s {
		if r >= 0x10000 {
			n += 2
		} else {
			n++
		}
	}
	return n
}

// sliceUTF16 è s.slice(0, n) in unità UTF-16.
func sliceUTF16(s string, n int) string {
	u := utf16.Encode([]rune(s))
	if n >= len(u) {
		return s
	}
	if n < 0 {
		n = 0
	}
	return string(utf16.Decode(u[:n]))
}

// truncateForTelegram è la funzione omonima della 1.x: oltre maxLen unità
// taglia all'ultimo a capo utile (per non spezzare un'entità Markdown) e
// aggiunge suffix.
func truncateForTelegram(text, suffix string, maxLen int) string {
	u := utf16.Encode([]rune(text))
	if len(u) <= maxLen {
		return text
	}
	sliceEnd := max(0, maxLen-utf16Len(suffix))
	newlineIdx := -1
	for i := min(sliceEnd, len(u)-1); i >= 0; i-- {
		if u[i] == '\n' {
			newlineIdx = i
			break
		}
	}
	cut := sliceEnd
	if newlineIdx > sliceEnd-400 && newlineIdx > 0 {
		cut = newlineIdx
	}
	return string(utf16.Decode(u[:cut])) + suffix
}

// Nomi italiani di dayjs (locale it).
var (
	weekdaysIT      = [...]string{"domenica", "lunedì", "martedì", "mercoledì", "giovedì", "venerdì", "sabato"}
	weekdaysShortIT = [...]string{"dom", "lun", "mar", "mer", "gio", "ven", "sab"}
	monthsIT        = [...]string{"gennaio", "febbraio", "marzo", "aprile", "maggio", "giugno", "luglio", "agosto", "settembre", "ottobre", "novembre", "dicembre"}
	monthsShortIT   = [...]string{"gen", "feb", "mar", "apr", "mag", "giu", "lug", "ago", "set", "ott", "nov", "dic"}
)

// dayLabelISO è dayLabelIso della 1.x: 'ddd D MMM' (long=false) o
// 'dddd D MMMM' (long=true) di una data "YYYY-MM-DD".
func dayLabelISO(iso string, long bool) string {
	d, err := time.Parse(dateLayout, iso)
	if err != nil {
		return "Invalid Date"
	}
	wd, mo := weekdaysShortIT[d.Weekday()], monthsShortIT[d.Month()-1]
	if long {
		wd, mo = weekdaysIT[d.Weekday()], monthsIT[d.Month()-1]
	}
	return wd + " " + itoa(d.Day()) + " " + mo
}

func itoa(n int) string {
	if n < 0 {
		return "-" + itoa(-n)
	}
	if n < 10 {
		return string(rune('0' + n))
	}
	return itoa(n/10) + string(rune('0'+n%10))
}

// formatSlot è formatSlot della 1.x: "ven 1 mag 14:00–15:00".
func (c Clock) formatSlot(start, end time.Time) string {
	return dayLabelISO(c.todayISO(start), false) + " " + c.hhmm(start) + "–" + c.hhmm(end)
}

// formatTimeSpan è formatTimeSpan della 1.x: "14:00–15:00".
func (c Clock) formatTimeSpan(start, end time.Time) string {
	return c.hhmm(start) + "–" + c.hhmm(end)
}
