package loan

import "time"

// IsISO8601 è il controllo isISO8601 di express-validator sulle date del
// prestito, limitato alle date di calendario: anno (2026), anno e mese
// (2026-12), data estesa (2026-12-10) o compatta (20261210), seguita
// facoltativamente da "T" o spazio, ora (10, 10:30, 1030, 10:30:00, 24:00,
// con frazioni) e fuso (Z, ±hh, ±hh:mm, ±hhmm). Le date per settimana
// (2026-W50-1) e ordinali (2026-344), che la 1.x accetta e poi non sa
// interpretare (LOAN_INVALID_DATE o una data sbagliata), qui non passano.
func IsISO8601(s string) bool {
	_, ok := parseISO(s)
	return ok
}

// ParseDate interpreta la data come dayjs nella 1.x: senza fuso è l'ora
// locale dell'istituto (loc), con "Z" o uno scarto è l'istante indicato.
// Le date fuori calendario slittano come new Date (31 febbraio → 3 marzo).
func ParseDate(s string, loc *time.Location) (time.Time, bool) {
	p, ok := parseISO(s)
	if !ok {
		return time.Time{}, false
	}
	if p.zone {
		return time.Date(p.year, time.Month(p.month), p.day, p.hour, p.min, p.sec, 0, time.UTC).
			Add(-time.Duration(p.offset) * time.Minute), true
	}
	return time.Date(p.year, time.Month(p.month), p.day, p.hour, p.min, p.sec, 0, loc), true
}

type isoDate struct {
	year, month, day, hour, min, sec int
	zone                             bool
	offset                           int // minuti a est di UTC
}

type scanner struct {
	s string
	i int
}

func (sc *scanner) eof() bool { return sc.i >= len(sc.s) }

func (sc *scanner) peek() byte {
	if sc.eof() {
		return 0
	}
	return sc.s[sc.i]
}

func (sc *scanner) accept(c byte) bool {
	if sc.peek() == c {
		sc.i++
		return true
	}
	return false
}

func (sc *scanner) digits(n int) (int, bool) {
	if sc.i+n > len(sc.s) {
		return 0, false
	}
	v := 0
	for _, c := range []byte(sc.s[sc.i : sc.i+n]) {
		if c < '0' || c > '9' {
			return 0, false
		}
		v = v*10 + int(c-'0')
	}
	sc.i += n
	return v, true
}

func (sc *scanner) isDigit() bool { c := sc.peek(); return c >= '0' && c <= '9' }

func parseISO(s string) (isoDate, bool) {
	sc := &scanner{s: s}
	d := isoDate{month: 1, day: 1}
	var ok bool
	if d.year, ok = sc.digits(4); !ok {
		return d, false
	}
	if sc.eof() {
		return d, true
	}
	ext := sc.accept('-')
	if !sc.isDigit() {
		return d, false
	}
	if d.month, ok = sc.digits(2); !ok || d.month < 1 || d.month > 12 {
		return d, false
	}
	hasDay := false
	if ext {
		if sc.accept('-') {
			hasDay = true
		}
	} else {
		hasDay = true // compatta: YYYYMMDD (YYYYMM non è ammesso)
	}
	if hasDay {
		if d.day, ok = sc.digits(2); !ok || d.day < 1 || d.day > 31 {
			return d, false
		}
	}
	if sc.eof() {
		return d, true
	}
	if c := sc.peek(); c != 'T' && c != ' ' {
		return d, false
	}
	sc.i++
	if sc.eof() {
		return d, true
	}
	if sc.isDigit() {
		if d.hour, ok = sc.digits(2); !ok || d.hour > 24 {
			return d, false
		}
		sep := sc.accept(':')
		if sc.isDigit() {
			if d.min, ok = sc.digits(2); !ok || d.min > 59 {
				return d, false
			}
		} else if sep {
			return d, false
		}
		if d.hour == 24 && d.min != 0 {
			return d, false
		}
		if sc.peek() == '.' || sc.peek() == ',' {
			if !fraction(sc) {
				return d, false
			}
		} else if (sep && sc.accept(':')) || (!sep && sc.isDigit()) {
			if d.sec, ok = sc.digits(2); !ok || d.sec > 59 {
				return d, false
			}
			if (sc.peek() == '.' || sc.peek() == ',') && !fraction(sc) {
				return d, false
			}
		}
	}
	if sc.eof() {
		return d, true
	}
	switch c := sc.peek(); c {
	case 'Z', 'z':
		sc.i++
		d.zone = true
	case '+', '-':
		sc.i++
		h, ok := sc.digits(2)
		if !ok || h > 23 {
			return d, false
		}
		m := 0
		colon := sc.accept(':')
		if sc.isDigit() {
			if m, ok = sc.digits(2); !ok || m > 59 {
				return d, false
			}
		} else if colon {
			return d, false
		}
		d.zone, d.offset = true, h*60+m
		if c == '-' {
			d.offset = -d.offset
		}
	default:
		return d, false
	}
	return d, sc.eof()
}

func fraction(sc *scanner) bool {
	sc.i++
	if !sc.isDigit() {
		return false
	}
	for sc.isDigit() {
		sc.i++
	}
	return true
}
