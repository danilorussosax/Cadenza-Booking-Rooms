package oauthadminapi

import (
	"math"
	"net"
	"net/url"
	"strconv"
	"strings"
)

// parseWHATWG dice se new URL(s) di JavaScript (parser WHATWG, senza base)
// accetta s e con quale schema (in minuscolo). È una replica ridotta, quanto
// basta a validateCallbackUrl: schema, e per gli schemi speciali di rete
// (http, https, ws, wss, ftp) autorità con host non vuoto, porta valida,
// nessun carattere vietato nell'host e indirizzo IPv4 valido quando l'host
// finisce con un numero. Gli altri schemi sono accettati (percorso opaco):
// validateCallbackUrl li rifiuta comunque perché non sono http/https.
func parseWHATWG(s string) (string, bool) {
	// Tab e a capo spariscono ovunque; C0 e spazi ai lati si tolgono.
	s = strings.Map(func(r rune) rune {
		if r == '\t' || r == '\n' || r == '\r' {
			return -1
		}
		return r
	}, s)
	s = strings.TrimFunc(s, func(r rune) bool { return r <= 0x20 })
	colon := strings.IndexByte(s, ':')
	if colon <= 0 || !isAlpha(s[0]) {
		return "", false
	}
	for i := 1; i < colon; i++ {
		c := s[i]
		if !isAlpha(c) && !(c >= '0' && c <= '9') && c != '+' && c != '-' && c != '.' {
			return "", false
		}
	}
	scheme := strings.ToLower(s[:colon])
	switch scheme {
	case "http", "https", "ws", "wss", "ftp":
	default:
		return scheme, true
	}
	rest := strings.TrimLeft(s[colon+1:], `/\`)
	end := strings.IndexAny(rest, `/\?#`)
	if end < 0 {
		end = len(rest)
	}
	authority := rest[:end]
	if at := strings.LastIndexByte(authority, '@'); at >= 0 {
		authority = authority[at+1:]
	}
	host, port := authority, ""
	if strings.HasPrefix(host, "[") {
		close := strings.IndexByte(host, ']')
		if close < 0 {
			return "", false
		}
		ip := net.ParseIP(host[1:close])
		if ip == nil || !strings.Contains(host[1:close], ":") {
			return "", false
		}
		after := host[close+1:]
		if after != "" {
			if after[0] != ':' {
				return "", false
			}
			port = after[1:]
		}
		host = "[ipv6]"
	} else if i := strings.IndexByte(host, ':'); i >= 0 {
		host, port = host[:i], host[i+1:]
	}
	if port != "" {
		for i := 0; i < len(port); i++ {
			if port[i] < '0' || port[i] > '9' {
				return "", false
			}
		}
		if n, err := strconv.ParseUint(port, 10, 64); err != nil || n > 65535 {
			// Molte cifre di zero restano valide (0000080).
			if strings.Trim(port, "0") != "" && (err != nil || n > 65535) {
				return "", false
			}
		}
	}
	if host == "" {
		return "", false
	}
	if host == "[ipv6]" {
		return scheme, true
	}
	if dec, err := url.PathUnescape(host); err == nil {
		host = dec
	}
	for _, r := range host {
		if r <= 0x20 || r == 0x7f || strings.ContainsRune("#%/:<>?@[\\]^|", r) {
			return "", false
		}
	}
	host = strings.ToLower(host)
	if endsInNumber(host) {
		return scheme, validIPv4(host)
	}
	return scheme, true
}

func isAlpha(c byte) bool { return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') }

// endsInNumber è "ends in a number" del parser WHATWG.
func endsInNumber(host string) bool {
	parts := strings.Split(host, ".")
	if parts[len(parts)-1] == "" {
		if len(parts) == 1 {
			return false
		}
		parts = parts[:len(parts)-1]
	}
	last := parts[len(parts)-1]
	if last != "" && strings.Trim(last, "0123456789") == "" {
		return true
	}
	_, ok := ipv4Number(last)
	return ok && (strings.HasPrefix(last, "0x") || strings.HasPrefix(last, "0X"))
}

// ipv4Number interpreta una parte di un IPv4 (decimale, 0x esadecimale, 0
// iniziale ottale).
func ipv4Number(s string) (float64, bool) {
	if s == "" {
		return 0, false
	}
	base := 10
	switch {
	case len(s) >= 2 && (s[:2] == "0x" || s[:2] == "0X"):
		s, base = s[2:], 16
		if s == "" {
			return 0, true
		}
	case len(s) >= 2 && s[0] == '0':
		s, base = s[1:], 8
	}
	f := 0.0
	for _, c := range s {
		d, err := strconv.ParseUint(string(c), base, 8)
		if err != nil {
			return 0, false
		}
		f = f*float64(base) + float64(d)
	}
	return f, true
}

// validIPv4 è l'IPv4 parser del WHATWG: al più 4 parti, tutte numeriche, le
// prime minori di 256 e l'ultima entro lo spazio rimasto.
func validIPv4(host string) bool {
	parts := strings.Split(host, ".")
	if parts[len(parts)-1] == "" && len(parts) > 1 {
		parts = parts[:len(parts)-1]
	}
	if len(parts) > 4 {
		return false
	}
	nums := make([]float64, len(parts))
	for i, p := range parts {
		n, ok := ipv4Number(p)
		if !ok {
			return false
		}
		nums[i] = n
	}
	for _, n := range nums[:len(nums)-1] {
		if n > 255 {
			return false
		}
	}
	return nums[len(nums)-1] < math.Pow(256, float64(5-len(nums)))
}
