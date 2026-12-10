package bookingsextraapi

// Copia di parseISO di bookingsapi (non esportato): stesso controllo
// isISO8601 e stessa lettura delle date delle altre rotte di scrittura.

import (
	"strconv"
	"time"
)

// parseISO interpreta una data ISO 8601 di calendario, estesa (2026-12-10,
// 2026-12-10T08:30:00.000Z) o compatta (20261210T083000Z), con ora
// facoltativa (ore, minuti, secondi, frazioni; separatore T o spazio) e fuso
// facoltativo (Z, ±hh, ±hh:mm, ±hhmm). Senza fuso l'ora è locale a loc, come
// dayjs e Sequelize della 1.x che usano il fuso del processo.
//
// ok=false se la stringa non ha questa forma: è il controllo isISO8601 della
// 1.x, tranne le date per settimana (2026-W50) e ordinali (2026-344), che la
// 1.x accetta e qui non sono supportate (nessun client le usa). Le date fuori
// calendario (31 febbraio) slittano al giorno valido successivo, come dayjs.
func parseISO(s string, loc *time.Location) (time.Time, bool) {
	p := isoParser{s: s}
	t, ok := p.parse(loc)
	return t, ok && p.i == len(p.s)
}

type isoParser struct {
	s string
	i int
}

func (p *isoParser) digits(n int) (int, bool) {
	if p.i+n > len(p.s) {
		return 0, false
	}
	v := 0
	for _, c := range p.s[p.i : p.i+n] {
		if c < '0' || c > '9' {
			return 0, false
		}
		v = v*10 + int(c-'0')
	}
	p.i += n
	return v, true
}

func (p *isoParser) peek() byte {
	if p.i < len(p.s) {
		return p.s[p.i]
	}
	return 0
}

func (p *isoParser) accept(c byte) bool {
	if p.peek() == c {
		p.i++
		return true
	}
	return false
}

func (p *isoParser) parse(loc *time.Location) (time.Time, bool) {
	sign := 1
	if p.accept('-') {
		sign = -1
	} else {
		p.accept('+')
	}
	year, ok := p.digits(4)
	if !ok {
		return time.Time{}, false
	}
	year *= sign
	month, day := 1, 1
	if p.i < len(p.s) && p.peek() != 'T' && p.peek() != ' ' {
		ext := p.accept('-')
		if month, ok = p.digits(2); !ok || month < 1 || month > 12 {
			return time.Time{}, false
		}
		// Forma compatta: YYYYMM da solo non è ISO (si confonde con hhmmss).
		if p.i < len(p.s) && p.peek() != 'T' && p.peek() != ' ' {
			if ext && !p.accept('-') {
				return time.Time{}, false
			}
			if day, ok = p.digits(2); !ok || day < 1 || day > 31 {
				return time.Time{}, false
			}
		} else if !ext {
			return time.Time{}, false
		}
	}
	if p.i == len(p.s) {
		return time.Date(year, time.Month(month), day, 0, 0, 0, 0, loc), true
	}
	if !p.accept('T') && !p.accept(' ') {
		return time.Time{}, false
	}
	hour, ok := p.digits(2)
	if !ok || hour > 24 {
		return time.Time{}, false
	}
	minute, sec, nsec := 0, 0, 0
	colon := false
	if c := p.peek(); c == ':' || (c >= '0' && c <= '9') {
		colon = p.accept(':')
		if minute, ok = p.digits(2); !ok || minute > 59 {
			return time.Time{}, false
		}
		if c := p.peek(); (colon && c == ':') || (!colon && c >= '0' && c <= '9') {
			if colon {
				p.i++
			}
			if sec, ok = p.digits(2); !ok || sec > 59 {
				return time.Time{}, false
			}
		}
	}
	if hour == 24 && (minute != 0 || sec != 0) {
		return time.Time{}, false
	}
	if c := p.peek(); c == '.' || c == ',' {
		p.i++
		start := p.i
		for p.i < len(p.s) && p.s[p.i] >= '0' && p.s[p.i] <= '9' {
			p.i++
		}
		frac := p.s[start:p.i]
		if frac == "" {
			return time.Time{}, false
		}
		for len(frac) < 9 {
			frac += "0"
		}
		nsec, _ = strconv.Atoi(frac[:9])
	}
	zone := loc
	switch c := p.peek(); {
	case c == 'Z' || c == 'z':
		p.i++
		zone = time.UTC
	case c == '+' || c == '-':
		p.i++
		zh, ok := p.digits(2)
		if !ok || zh > 23 {
			return time.Time{}, false
		}
		zm := 0
		if p.i < len(p.s) {
			p.accept(':')
			if zm, ok = p.digits(2); !ok || zm > 59 {
				return time.Time{}, false
			}
		}
		off := zh*3600 + zm*60
		if c == '-' {
			off = -off
		}
		zone = time.FixedZone("", off)
	}
	return time.Date(year, time.Month(month), day, hour, minute, sec, nsec, zone), true
}
