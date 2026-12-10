package auth

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// InsecureDefaultSecret è il segreto di ripiego della 1.x in sviluppo
// (backend/lib/secrets.js): in produzione è vietato.
const InsecureDefaultSecret = "dev-secret-change-me"

// DefaultTTL è la durata predefinita dei JWT di sessione (JWT_EXPIRES_IN="2h").
const DefaultTTL = 2 * time.Hour

// ErrInsecureSecret segnala JWT_SECRET assente o uguale al valore di default
// in produzione.
var ErrInsecureSecret = errors.New("auth: JWT_SECRET non sicuro")

// ResolveSecret replica getJwtSecret della 1.x: in produzione JWT_SECRET deve
// essere impostato e diverso da InsecureDefaultSecret, altrimenti errore
// (l'app non deve partire); fuori produzione il valore mancante ricade su
// InsecureDefaultSecret. Il segreto è usato come byte UTF-8 della stringa,
// come Buffer.from(secret) in Node.
func ResolveSecret(value string, production bool) ([]byte, error) {
	if value == "" || value == InsecureDefaultSecret {
		if production {
			reason := "è il valore di default insicuro"
			if value == "" {
				reason = "non impostato"
			}
			return nil, fmt.Errorf("%w: JWT_SECRET %s in produzione. Imposta una stringa segreta forte (es. openssl rand -hex 64) nelle env del processo", ErrInsecureSecret, reason)
		}
		return []byte(InsecureDefaultSecret), nil
	}
	return []byte(value), nil
}

// durationRE è DURATION_RE di backend/lib/config.js: numero + unità opzionale
// nel formato della libreria `ms` usata da jsonwebtoken.
var durationRE = regexp.MustCompile(`(?i)^(\d+(?:\.\d+)?)\s*(milliseconds?|msecs?|ms|seconds?|secs?|s|minutes?|mins?|m|hours?|hrs?|h|days?|d|weeks?|w|years?|yrs?|y)?$`)

// ParseExpiresIn interpreta JWT_EXPIRES_IN come la 1.x: vuoto → DefaultTTL;
// altrimenti numero + unità nel formato `ms` ("30m", "2h", "1d", "1.5h").
//
// Attenzione, stesso comportamento della 1.x: un numero SENZA unità è in
// millisecondi ("7200" dura 7,2 secondi), perché jsonwebtoken passa le
// stringhe a `ms`. L'anno vale 365,25 giorni. Una durata nulla è rifiutata.
func ParseExpiresIn(s string) (time.Duration, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return DefaultTTL, nil
	}
	m := durationRE.FindStringSubmatch(s)
	if m == nil {
		return 0, fmt.Errorf("auth: JWT_EXPIRES_IN=%q non è una durata valida (es. \"2h\", \"30m\", \"1d\")", s)
	}
	n, err := strconv.ParseFloat(m[1], 64)
	if err != nil {
		return 0, fmt.Errorf("auth: JWT_EXPIRES_IN=%q: %w", s, err)
	}
	const (
		sec  = 1000.0
		min  = 60 * sec
		hour = 60 * min
		day  = 24 * hour
	)
	unitMs := 1.0
	switch strings.ToLower(m[2]) {
	case "", "milliseconds", "millisecond", "msecs", "msec", "ms":
		unitMs = 1
	case "seconds", "second", "secs", "sec", "s":
		unitMs = sec
	case "minutes", "minute", "mins", "min", "m":
		unitMs = min
	case "hours", "hour", "hrs", "hr", "h":
		unitMs = hour
	case "days", "day", "d":
		unitMs = day
	case "weeks", "week", "w":
		unitMs = 7 * day
	case "years", "year", "yrs", "yr", "y":
		unitMs = 365.25 * day
	}
	ms := n * unitMs
	if ms <= 0 {
		return 0, fmt.Errorf("auth: JWT_EXPIRES_IN=%q: la durata deve essere positiva", s)
	}
	if ms*float64(time.Millisecond) >= math.MaxInt64 {
		return 0, fmt.Errorf("auth: JWT_EXPIRES_IN=%q: durata troppo grande", s)
	}
	return time.Duration(ms * float64(time.Millisecond)), nil
}
