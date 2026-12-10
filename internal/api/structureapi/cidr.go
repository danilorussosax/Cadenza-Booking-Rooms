package structureapi

import (
	"errors"
	"math"
	"regexp"
	"strconv"
	"strings"
)

// validateCidr replica validateCidr di lib/network.js (ipaddr.js 2.x): una
// stringa "ip/prefisso" IPv4 o IPv6, normalizzata come toNormalizedString
// (IPv4 decimale puntato, IPv6 con gli 8 gruppi esadecimali senza zeri
// iniziali né compressione, zona "%…" conservata). Accetta le stesse forme
// di ipaddr.js, comprese quelle IPv4 storiche (a.b, a.b.c, intero unico,
// esadecimale e ottale).
func validateCidr(value string, isString bool) (normalized, errMsg string) {
	if !isString || !strings.Contains(value, "/") {
		return "", "Formato CIDR non valido (atteso \"ip/prefisso\")"
	}
	trimmed := jsTrim(value)
	if s, ok := parseCIDR6(trimmed); ok {
		return s, ""
	}
	if s, ok := parseCIDR4(trimmed); ok {
		return s, ""
	}
	return "", "ipaddr: the address has neither IPv6 nor IPv4 CIDR format"
}

// cidrRe è /^(.+)\/(\d+)$/ di parseCIDR (. non comprende i fine riga).
var cidrRe = regexp.MustCompile(`^([^\n\r\x{2028}\x{2029}]+)/(\d+)$`)

func splitCIDR(s string, maxBits int) (addr string, bits int, ok bool) {
	m := cidrRe.FindStringSubmatch(s)
	if m == nil {
		return "", 0, false
	}
	n, err := strconv.Atoi(m[2])
	if err != nil || n < 0 || n > maxBits {
		return "", 0, false
	}
	return m[1], n, true
}

func parseCIDR4(s string) (string, bool) {
	addr, bits, ok := splitCIDR(s, 32)
	if !ok {
		return "", false
	}
	octets, ok := parseIPv4(addr)
	if !ok {
		return "", false
	}
	parts := make([]string, 4)
	for i, o := range octets {
		parts[i] = strconv.FormatInt(o, 10)
	}
	return strings.Join(parts, ".") + "/" + strconv.Itoa(bits), true
}

func parseCIDR6(s string) (string, bool) {
	addr, bits, ok := splitCIDR(s, 128)
	if !ok {
		return "", false
	}
	parts, zone, ok := parseIPv6(addr)
	if !ok {
		return "", false
	}
	groups := make([]string, 8)
	for i, p := range parts {
		groups[i] = strconv.FormatInt(p, 16)
	}
	out := strings.Join(groups, ":")
	if zone != "" {
		out += "%" + zone
	}
	return out + "/" + strconv.Itoa(bits), true
}

const ipv4Part = `(0?\d+|0x[a-f0-9]+)`

var (
	ipv4FourOctet  = regexp.MustCompile(`(?i)^` + ipv4Part + `\.` + ipv4Part + `\.` + ipv4Part + `\.` + ipv4Part + `$`)
	ipv4ThreeOctet = regexp.MustCompile(`(?i)^` + ipv4Part + `\.` + ipv4Part + `\.` + ipv4Part + `$`)
	ipv4TwoOctet   = regexp.MustCompile(`(?i)^` + ipv4Part + `\.` + ipv4Part + `$`)
	ipv4LongValue  = regexp.MustCompile(`(?i)^` + ipv4Part + `$`)
	octalRe        = regexp.MustCompile(`(?i)^0[0-7]+$`)
	hexRe          = regexp.MustCompile(`(?i)^0x[a-f0-9]+$`)
)

var errIPv4 = errors.New("ipv4 non valido")

// parseIntAuto è parseIntAuto di ipaddr.js: esadecimale con 0x, ottale con
// lo zero iniziale (solo cifre 0-7), altrimenti decimale. I valori enormi
// diventano +Inf e falliscono poi i controlli d'intervallo.
func parseIntAuto(s string) (float64, error) {
	parse := func(digits string, base int) float64 {
		n, err := strconv.ParseUint(digits, base, 64)
		if err != nil {
			return math.Inf(1)
		}
		return float64(n)
	}
	if hexRe.MatchString(s) {
		return parse(s[2:], 16), nil
	}
	if len(s) > 1 && s[0] == '0' && s[1] >= '0' && s[1] <= '9' {
		if octalRe.MatchString(s) {
			return parse(s[1:], 8), nil
		}
		return 0, errIPv4
	}
	return parse(s, 10), nil
}

// parseIPv4 è IPv4.parse di ipaddr.js.
func parseIPv4(s string) ([]int64, bool) {
	var vals []float64
	conv := func(parts []string) bool {
		for _, p := range parts {
			v, err := parseIntAuto(p)
			if err != nil {
				return false
			}
			vals = append(vals, v)
		}
		return true
	}
	var octets []float64
	switch {
	case ipv4FourOctet.MatchString(s):
		if !conv(ipv4FourOctet.FindStringSubmatch(s)[1:]) {
			return nil, false
		}
		octets = vals
	case ipv4LongValue.MatchString(s):
		if !conv(ipv4LongValue.FindStringSubmatch(s)[1:]) {
			return nil, false
		}
		v := vals[0]
		if v > 0xffffffff || v < 0 {
			return nil, false
		}
		u := uint32(v)
		octets = []float64{float64(u >> 24), float64(u >> 16 & 0xff), float64(u >> 8 & 0xff), float64(u & 0xff)}
	case ipv4TwoOctet.MatchString(s):
		if !conv(ipv4TwoOctet.FindStringSubmatch(s)[1:]) {
			return nil, false
		}
		v := vals[1]
		if v > 0xffffff || v < 0 {
			return nil, false
		}
		u := uint32(v)
		octets = []float64{vals[0], float64(u >> 16 & 0xff), float64(u >> 8 & 0xff), float64(u & 0xff)}
	case ipv4ThreeOctet.MatchString(s):
		if !conv(ipv4ThreeOctet.FindStringSubmatch(s)[1:]) {
			return nil, false
		}
		v := vals[2]
		if v > 0xffff || v < 0 {
			return nil, false
		}
		u := uint32(v)
		octets = []float64{vals[0], vals[1], float64(u >> 8 & 0xff), float64(u & 0xff)}
	default:
		return nil, false
	}
	out := make([]int64, 4)
	for i, o := range octets {
		if o < 0 || o > 255 {
			return nil, false
		}
		out[i] = int64(o)
	}
	return out, true
}

const (
	ipv6Part  = `(?:[0-9a-f]+::?)+`
	zoneIndex = `%[0-9a-z]{1,}`
)

var (
	zoneIndexRe              = regexp.MustCompile(`(?i)` + zoneIndex)
	ipv6Native               = regexp.MustCompile(`(?i)^(::)?(` + ipv6Part + `)?([0-9a-f]+)?(::)?(` + zoneIndex + `)?$`)
	ipv6DeprecatedTransition = regexp.MustCompile(`(?i)^(?:::)(` + ipv4Part + `\.` + ipv4Part + `\.` + ipv4Part + `\.` + ipv4Part + `(` + zoneIndex + `)?)$`)
	ipv6Transitional         = regexp.MustCompile(`(?i)^((?:` + ipv6Part + `)|(?:::)(?:` + ipv6Part + `)?)` + ipv4Part + `\.` + ipv4Part + `\.` + ipv4Part + `\.` + ipv4Part + `(` + zoneIndex + `)?$`)
	zoneSuffixRe             = regexp.MustCompile(`%.+$`)
)

// parseIPv6 è IPv6.parse di ipaddr.js: 8 gruppi da 16 bit e zona facoltativa.
func parseIPv6(s string) ([]int64, string, bool) {
	parts, zone, ok := ipv6Parser(s)
	if !ok || len(parts) != 8 {
		return nil, "", false
	}
	for _, p := range parts {
		if p < 0 || p > 0xffff {
			return nil, "", false
		}
	}
	return parts, zone, true
}

func ipv6Parser(s string) ([]int64, string, bool) {
	if m := ipv6DeprecatedTransition.FindStringSubmatch(s); m != nil {
		return ipv6Parser("::ffff:" + m[1])
	}
	if ipv6Native.MatchString(s) {
		return expandIPv6(s, 8)
	}
	if m := ipv6Transitional.FindStringSubmatch(s); m != nil {
		zone := m[6]
		addr := m[1]
		if !strings.HasSuffix(addr, "::") {
			addr = addr[:len(addr)-1]
		}
		parts, z, ok := expandIPv6(addr+zone, 6)
		if !ok {
			return nil, "", false
		}
		var octets [4]int64
		for i := range 4 {
			v, ok := jsParseIntNoRadix(m[2+i])
			if !ok || v < 0 || v > 255 {
				return nil, "", false
			}
			octets[i] = v
		}
		parts = append(parts, octets[0]<<8|octets[1], octets[2]<<8|octets[3])
		return parts, z, true
	}
	return nil, "", false
}

// jsParseIntNoRadix è parseInt(s) senza radice su una parte già validata
// dalla regex: 0x… esadecimale, il resto decimale.
func jsParseIntNoRadix(s string) (int64, bool) {
	base := 10
	if len(s) > 1 && (s[:2] == "0x" || s[:2] == "0X") {
		base, s = 16, s[2:]
	}
	n, err := strconv.ParseInt(s, base, 64)
	if err != nil {
		return math.MaxInt32, true // fuori dall'intervallo degli ottetti
	}
	return n, true
}

// expandIPv6 è expandIPv6 di ipaddr.js.
func expandIPv6(s string, parts int) ([]int64, string, bool) {
	if strings.Index(s, "::") != strings.LastIndex(s, "::") {
		return nil, "", false
	}
	zone := zoneIndexRe.FindString(s)
	if zone != "" {
		zone = zone[1:]
		s = zoneSuffixRe.ReplaceAllString(s, "")
	}
	colons := strings.Count(s, ":")
	if strings.HasPrefix(s, "::") {
		colons--
	}
	if strings.HasSuffix(s, "::") {
		colons--
	}
	if colons >= parts {
		return nil, "", false
	}
	replacement := ":" + strings.Repeat("0:", parts-colons)
	s = strings.Replace(s, "::", replacement, 1)
	s = strings.TrimPrefix(s, ":")
	s = strings.TrimSuffix(s, ":")
	fields := strings.Split(s, ":")
	out := make([]int64, len(fields))
	for i, f := range fields {
		if len(f) > 4 {
			return nil, "", false // NaN in ipaddr.js: il costruttore lo rifiuta
		}
		n, err := strconv.ParseInt(f, 16, 64)
		if err != nil {
			// parseInt("", 16) è NaN: rifiutato dal costruttore.
			return nil, "", false
		}
		out[i] = n
	}
	return out, zone, true
}
