package authapi

import (
	"bytes"
	"encoding/json"
	"math"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf16"
)

// Politica delle password della 1.x (routes/auth.js): almeno 10 caratteri,
// almeno una maiuscola e una cifra (raccomandazioni AGID 2024).
const passwordMinLen = 10

// Messaggi dei validatori della 1.x.
const (
	msgInvalidValue        = "Invalid value" // default di express-validator
	msgRegisterPwdLength   = "Password di almeno 10 caratteri"
	msgRegisterPwdPattern  = "La password deve contenere almeno una maiuscola e un numero"
	msgPasswordPolicy      = "Password di almeno 10 caratteri, con almeno una maiuscola e una cifra"
	msgResetTokenFormat    = "Token non valido"
	msgResetPwdLength      = "Password deve essere lunga almeno 10 caratteri"
	msgResetPwdPattern     = "Password deve contenere almeno una maiuscola e un numero"
	msgSequelizeEmailCheck = "Validation isEmail on email failed"
)

// fieldString converte un campo come toString di express-validator prima di
// validarlo o sanificarlo: assente e null → "", numeri e booleani come
// String(v), oggetti "[object Object]". ok=false per gli array, che
// express-validator valida elemento per elemento: qui sono sempre un errore
// di validazione (differenza voluta, nessun client li manda).
func fieldString(raw json.RawMessage) (s string, ok bool) {
	switch kindOf(raw) {
	case kindObject:
		if t := bytes.TrimSpace(raw); len(t) > 0 && t[0] == '[' {
			return "", false
		}
		return "[object Object]", true
	default:
		s, _ := jsString(raw)
		return s, true
	}
}

// jsTruthy è la verità di JavaScript di un valore JSON (if (x)).
func jsTruthy(raw json.RawMessage) bool {
	switch kindOf(raw) {
	case kindAbsent, kindNull:
		return false
	case kindString:
		s, _ := stringOf(raw)
		return s != ""
	case kindBool:
		return string(bytes.TrimSpace(raw)) == "true"
	case kindNumber:
		f, err := strconv.ParseFloat(string(bytes.TrimSpace(raw)), 64)
		return err == nil && f != 0 && !math.IsNaN(f)
	}
	return true // oggetti e array, anche vuoti
}

// jsStringValue è String(v) di JavaScript: gli array diventano gli elementi
// separati da virgole (null e undefined come stringa vuota), gli oggetti
// "[object Object]", null "null". Serve dove la 1.x converte senza
// express-validator (String(code ?? ”)).
func jsStringValue(raw json.RawMessage) string {
	switch kindOf(raw) {
	case kindAbsent:
		return "undefined"
	case kindNull:
		return "null"
	case kindObject:
		t := bytes.TrimSpace(raw)
		if t[0] != '[' {
			return "[object Object]"
		}
		var items []json.RawMessage
		_ = json.Unmarshal(t, &items)
		parts := make([]string, len(items))
		for i, it := range items {
			if k := kindOf(it); k != kindNull && k != kindAbsent {
				parts[i] = jsStringValue(it)
			}
		}
		return strings.Join(parts, ",")
	}
	s, _ := jsString(raw)
	return s
}

// utf16Len è la length di una stringa JavaScript (unità UTF-16).
func utf16Len(s string) int {
	n := 0
	for _, r := range s {
		if w := utf16.RuneLen(r); w > 0 {
			n += w
		} else {
			n++
		}
	}
	return n
}

// sliceUTF16 è s.slice(0, n): n unità UTF-16, senza spezzare una coppia
// surrogata (in Go la stringa resta UTF-8 valida).
func sliceUTF16(s string, n int) string {
	units := 0
	for i, r := range s {
		w := utf16.RuneLen(r)
		if w < 1 {
			w = 1
		}
		if units+w > n {
			return s[:i]
		}
		units += w
	}
	return s
}

// validatorLength è la lunghezza di validator.isLength: unità UTF-16 meno
// le coppie surrogate e le sequenze di presentazione (carattere seguito da
// U+FE0E/U+FE0F).
func validatorLength(s string) int {
	u := utf16.Encode([]rune(s))
	n := len(u)
	for i := 0; i+1 < len(u); i++ {
		if u[i] >= 0xD800 && u[i] <= 0xDBFF && u[i+1] >= 0xDC00 && u[i+1] <= 0xDFFF {
			n--
			i++ // la coppia è consumata, come nella regex globale
		}
	}
	for i := 0; i+1 < len(u); i++ {
		if u[i] != 0xFE0F && u[i] != 0xFE0E && (u[i+1] == 0xFE0F || u[i+1] == 0xFE0E) {
			n--
			i++
		}
	}
	return n
}

// passwordPattern è PASSWORD_REGEX /^(?=.*[A-Z])(?=.*\d).{10,}$/: il "."
// senza flag s non prende i terminatori di riga, quindi una password che ne
// contiene uno non passa mai; la lunghezza è in unità UTF-16.
func passwordPattern(s string) bool {
	if strings.ContainsAny(s, "\n\r  ") || utf16Len(s) < passwordMinLen {
		return false
	}
	upper := strings.ContainsFunc(s, func(r rune) bool { return r >= 'A' && r <= 'Z' })
	digit := strings.ContainsFunc(s, func(r rune) bool { return r >= '0' && r <= '9' })
	return upper && digit
}

// resetTokenRE è il formato dei token di reset: 64 cifre esadecimali minuscole.
var resetTokenRE = regexp.MustCompile(`^[a-f0-9]{64}$`)

// Domini dei provider che normalizeEmail di validator.js tratta a parte.
var (
	icloudDomains  = []string{"icloud.com", "me.com"}
	outlookDomains = []string{"hotmail.at", "hotmail.be", "hotmail.ca", "hotmail.cl", "hotmail.co.il", "hotmail.co.nz", "hotmail.co.th", "hotmail.co.uk", "hotmail.com", "hotmail.com.ar", "hotmail.com.au", "hotmail.com.br", "hotmail.com.gr", "hotmail.com.mx", "hotmail.com.pe", "hotmail.com.tr", "hotmail.com.vn", "hotmail.cz", "hotmail.de", "hotmail.dk", "hotmail.es", "hotmail.fr", "hotmail.hu", "hotmail.id", "hotmail.ie", "hotmail.in", "hotmail.it", "hotmail.jp", "hotmail.kr", "hotmail.lv", "hotmail.my", "hotmail.ph", "hotmail.pt", "hotmail.sa", "hotmail.sg", "hotmail.sk", "live.be", "live.co.uk", "live.com", "live.com.ar", "live.com.mx", "live.de", "live.es", "live.eu", "live.fr", "live.it", "live.nl", "msn.com", "outlook.at", "outlook.be", "outlook.cl", "outlook.co.il", "outlook.co.nz", "outlook.co.th", "outlook.com", "outlook.com.ar", "outlook.com.au", "outlook.com.br", "outlook.com.gr", "outlook.com.pe", "outlook.com.tr", "outlook.com.vn", "outlook.cz", "outlook.de", "outlook.dk", "outlook.es", "outlook.fr", "outlook.hu", "outlook.id", "outlook.ie", "outlook.in", "outlook.it", "outlook.jp", "outlook.kr", "outlook.lv", "outlook.my", "outlook.ph", "outlook.pt", "outlook.sa", "outlook.sg", "outlook.sk", "passport.com"}
	yahooDomains   = []string{"rocketmail.com", "yahoo.ca", "yahoo.co.uk", "yahoo.com", "yahoo.de", "yahoo.fr", "yahoo.in", "yahoo.it", "ymail.com"}
	yandexDomains  = []string{"yandex.ru", "yandex.ua", "yandex.kz", "yandex.com", "yandex.by", "ya.ru"}
)

func inList(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// gmailDotsRE sono le sequenze di punti: normalizeEmail toglie i punti
// singoli e lascia quelli consecutivi.
var gmailDotsRE = regexp.MustCompile(`\.+`)

// normalizeEmail replica normalizeEmail di validator.js 13 con le opzioni
// predefinite (il sanificatore .normalizeEmail() di express-validator):
// dominio in minuscolo; per Gmail via i punti singoli e il "+suffisso" e
// googlemail.com → gmail.com; per iCloud e Outlook via il "+suffisso"; per
// Yahoo via l'ultimo "-suffisso"; Yandex → yandex.ru; parte locale sempre in
// minuscolo. ok=false quando la parte locale resta vuota (la 1.x ottiene
// false e la creazione dell'utente fallisce la validazione del modello).
func normalizeEmail(email string) (string, bool) {
	raw := strings.Split(email, "@")
	domain := raw[len(raw)-1]
	user := strings.Join(raw[:len(raw)-1], "@")
	domain = strings.ToLower(domain)
	switch {
	case domain == "gmail.com" || domain == "googlemail.com":
		user = strings.Split(user, "+")[0]
		user = gmailDotsRE.ReplaceAllStringFunc(user, func(m string) string {
			if len(m) > 1 {
				return m
			}
			return ""
		})
		if user == "" {
			return "", false
		}
		user = strings.ToLower(user)
		domain = "gmail.com"
	case inList(icloudDomains, domain), inList(outlookDomains, domain):
		user = strings.Split(user, "+")[0]
		if user == "" {
			return "", false
		}
		user = strings.ToLower(user)
	case inList(yahooDomains, domain):
		if parts := strings.Split(user, "-"); len(parts) > 1 {
			user = strings.Join(parts[:len(parts)-1], "-")
		}
		if user == "" {
			return "", false
		}
		user = strings.ToLower(user)
	case inList(yandexDomains, domain):
		user = strings.ToLower(user)
		domain = "yandex.ru"
	default:
		user = strings.ToLower(user)
	}
	return user + "@" + domain, true
}
