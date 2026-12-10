// Copia di internal/api/usersapi/email.go (stesso golden di validator.js in
// testdata/isemail_golden.json): i due pacchetti non condividono codice
// interno. Da spostare in un pacchetto comune quando servirà a un terzo.

package authapi

import (
	"strings"
	"unicode/utf16"
)

// isEmail replica validator.isEmail (validator.js, opzioni predefinite), il
// validatore { isEmail: true } del modello User della 1.x: parte locale di
// al più 64 byte, dominio FQDN con TLD alfabetico, nessun IP, nessun nome
// visualizzato. Le classi di caratteri delle espressioni regolari di
// validator.js lavorano su unità UTF-16, come qui.
func isEmail(s string) bool {
	if utf16Len(s) > 254 {
		return false
	}
	at := strings.LastIndex(s, "@")
	if at < 0 {
		return false
	}
	user, domain := s[:at], s[at+1:]
	if len(user) > 64 || len(domain) > 254 {
		return false
	}
	if !isFQDN(domain) {
		return false
	}
	u := utf16.Encode([]rune(user))
	if len(u) >= 2 && u[0] == '"' && u[len(u)-1] == '"' {
		return quotedUserOK(u[1 : len(u)-1])
	}
	for _, part := range strings.Split(user, ".") {
		pu := utf16.Encode([]rune(part))
		if len(pu) == 0 {
			return false
		}
		for _, c := range pu {
			if !isUserChar(c) {
				return false
			}
		}
	}
	return true
}

// utf8Ranges sono gli intervalli ¡-퟿豈-﷏ﷰ-￯.
func inUTF8Ranges(c uint16, from uint16) bool {
	return (c >= from && c <= 0xD7FF) || (c >= 0xF900 && c <= 0xFDCF) || (c >= 0xFDF0 && c <= 0xFFEF)
}

func isASCIIAlnum(c uint16) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
}

// isUserChar è la classe di emailUserUtf8Part.
func isUserChar(c uint16) bool {
	return isASCIIAlnum(c) || strings.ContainsRune("!#$%&'*+-/=?^_`{|}~", rune(c)) || inUTF8Ranges(c, 0x00A1)
}

// isJSWhitespace è \s delle espressioni regolari di JavaScript.
func isJSWhitespace(c uint16) bool {
	switch c {
	case 0x09, 0x0a, 0x0b, 0x0c, 0x0d, 0x20, 0xa0, 0x1680, 0x2028, 0x2029, 0x202f, 0x205f, 0x3000, 0xfeff:
		return true
	}
	return c >= 0x2000 && c <= 0x200a
}

// quotedUserOK è quotedEmailUserUtf8 sulla parte locale fra virgolette.
func quotedUserOK(u []uint16) bool {
	for i := 0; i < len(u); i++ {
		c := u[i]
		if c == '\\' {
			if i+1 >= len(u) {
				return false
			}
			n := u[i+1]
			if !(n >= 0x01 && n <= 0x09 || n == 0x0b || n == 0x0c || n >= 0x0d && n <= 0x7f || inUTF8Ranges(n, 0x00A0)) {
				return false
			}
			i++
			continue
		}
		if !(isJSWhitespace(c) || c >= 0x01 && c <= 0x08 || c == 0x0b || c == 0x0c || c >= 0x0e && c <= 0x1f ||
			c == 0x7f || c == 0x21 || c >= 0x23 && c <= 0x5b || c >= 0x5d && c <= 0x7e || inUTF8Ranges(c, 0x00A0)) {
			return false
		}
	}
	return true
}

// isFQDN è validator.isFQDN con require_tld, senza underscore, senza punto
// finale, senza TLD numerici.
func isFQDN(domain string) bool {
	parts := strings.Split(domain, ".")
	if len(parts) < 2 {
		return false
	}
	tld := utf16.Encode([]rune(parts[len(parts)-1]))
	if !tldOK(tld) {
		return false
	}
	for _, p := range parts {
		pu := utf16.Encode([]rune(p))
		if len(pu) == 0 || len(pu) > 63 {
			return false
		}
		for _, c := range pu {
			// [a-z_¡-￿0-9-], senza i caratteri a larghezza piena
			// (！-～) e senza underscore.
			if !(isASCIIAlnum(c) || c == '-' || c >= 0x00a1) || (c >= 0xff01 && c <= 0xff5e) || c == '_' {
				return false
			}
		}
		if pu[0] == '-' || pu[len(pu)-1] == '-' {
			return false
		}
	}
	return true
}

// tldOK: /^([a-z¡-¨ª-퟿豈-﷏ﷰ-￯]{2,}|xn[a-z0-9-]{2,})$/i,
// senza spazi e non solo cifre.
func tldOK(t []uint16) bool {
	if len(t) < 2 {
		return false
	}
	letters := true
	for _, c := range t {
		isLetter := c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' ||
			c >= 0x00A1 && c <= 0x00A8 || inUTF8Ranges(c, 0x00AA)
		if !isLetter {
			letters = false
			break
		}
	}
	if !letters {
		if len(t) < 4 || !(t[0] == 'x' || t[0] == 'X') || !(t[1] == 'n' || t[1] == 'N') {
			return false
		}
		for _, c := range t[2:] {
			if !(isASCIIAlnum(c) || c == '-') {
				return false
			}
		}
	}
	for _, c := range t {
		if isJSWhitespace(c) {
			return false
		}
	}
	return true
}
