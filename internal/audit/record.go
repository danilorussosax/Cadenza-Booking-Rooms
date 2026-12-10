package audit

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// ---------------------------------------------------------------------------
// Rotte registrate (matchAudit di backend/middleware/audit.js)
// ---------------------------------------------------------------------------

// auditedMethods sono i metodi che modificano: gli unici registrati.
var auditedMethods = map[string]bool{"POST": true, "PUT": true, "PATCH": true, "DELETE": true}

type pattern struct {
	re         *regexp.Regexp
	targetType string
	skip       bool
}

// patterns sono le regole della 1.x, nello stesso ordine e con le stesse
// espressioni: vince la prima che corrisponde, e il primo gruppo, se è tutto
// cifre, è targetId. Le espressioni non sono ancorate alla fine come
// nella 1.x, comprese le sue sviste: /api/structure/equipment-templates/…
// corrisponde già a "equipment" (vedi Difetti1x nel doc del pacchetto).
var patterns = []pattern{
	// Admin
	{re: regexp.MustCompile(`^/api/admin/monte-ore(?:/(\d+))?`), targetType: "monte_ore"},
	{re: regexp.MustCompile(`^/api/admin/quotas(?:/(\d+))?`), targetType: "quota"},
	{re: regexp.MustCompile(`^/api/admin/mail-templates/?([^?]+)?`), targetType: "mail_template"},
	{re: regexp.MustCompile(`^/api/admin/mail-settings`), targetType: "mail_settings"},
	{re: regexp.MustCompile(`^/api/admin/instrument-loan-rules/?([^?]+)?`), targetType: "instrument_loan_rule"},
	{re: regexp.MustCompile(`^/api/admin/instrument-loan-quotas(?:/(\d+))?`), targetType: "instrument_loan_quota"},
	{re: regexp.MustCompile(`^/api/admin/announcements(?:/(\d+))?(?:/resend)?`), targetType: "announcement"},
	{re: regexp.MustCompile(`^/api/admin/audit-log`), skip: true}, // mai registrare l'audit stesso

	// Utenti (solo le modifiche puntuali)
	{re: regexp.MustCompile(`^/api/users/(\d+)`), targetType: "user"},

	// Struttura
	{re: regexp.MustCompile(`^/api/structure/module-settings`), targetType: "module_settings"},
	{re: regexp.MustCompile(`^/api/structure/institutes(?:/(\d+))?(?:/(?:logo))?`), targetType: "institute"},
	{re: regexp.MustCompile(`^/api/structure/buildings(?:/(\d+))?`), targetType: "building"},
	{re: regexp.MustCompile(`^/api/structure/rooms(?:/(\d+))?(?:/(?:photo|qr))?`), targetType: "room"},
	{re: regexp.MustCompile(`^/api/structure/equipment(?:/(\d+))?`), targetType: "equipment"},
	{re: regexp.MustCompile(`^/api/structure/equipment-templates(?:/(\d+))?`), targetType: "equipment_template"},
	{re: regexp.MustCompile(`^/api/structure/import`), targetType: "structure_import"},

	// Corsi e regole
	{re: regexp.MustCompile(`^/api/courses(?:/(\d+))?`), targetType: "course"},
	{re: regexp.MustCompile(`^/api/course-levels(?:/(\d+))?`), targetType: "course_level"},
	{re: regexp.MustCompile(`^/api/rules(?:/exceptions)?(?:/(\d+))?`), targetType: "booking_rule"},

	// Strumenti
	{re: regexp.MustCompile(`^/api/instruments(?:/(\d+))?(?:/photo)?`), targetType: "instrument"},
}

// Target è l'entità toccata da una richiesta registrata.
type Target struct {
	Type string
	// ID è l'id numerico preso dall'URL; nil se assente. Raw conserva le
	// cifre quando non stanno in un INTEGER (la 1.x fallirebbe l'INSERT).
	ID  *int64
	Raw string
}

// Match dice se una richiesta va registrata, come matchAudit della 1.x.
// requestURI è l'URL originale (originalUrl: percorso grezzo più query).
func Match(method, requestURI string) (Target, bool) {
	if !auditedMethods[method] {
		return Target{}, false
	}
	path, _, _ := strings.Cut(requestURI, "?")
	for _, p := range patterns {
		m := p.re.FindStringSubmatch(path)
		if m == nil {
			continue
		}
		if p.skip {
			return Target{}, false
		}
		t := Target{Type: p.targetType}
		if len(m) > 1 && m[1] != "" && allDigits(m[1]) {
			t.Raw = m[1]
			if n, err := strconv.ParseInt(m[1], 10, 64); err == nil {
				t.ID = &n
			}
		}
		return t, true
	}
	return Target{}, false
}

func allDigits(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return s != ""
}

// ---------------------------------------------------------------------------
// Redazione del payload e riassunto della risposta
// ---------------------------------------------------------------------------

// redacted sono i campi mai scritti nel registro (PAYLOAD_BLACKLIST).
var redacted = map[string]bool{
	"password":              true,
	"passwordHash":          true,
	"currentPassword":       true,
	"newPassword":           true,
	"token":                 true,
	"refreshToken":          true,
	"googleClientSecret":    true,
	"microsoftClientSecret": true,
}

// Sanitize è sanitize della 1.x applicato al body della richiesta:
// profondità oltre 4 → "[truncated]", array ai primi 50 elementi, stringhe
// oltre 1000 unità UTF-16 tagliate con "…", campi sensibili "[REDACTED]" a
// qualunque livello.
//
// La chiave "__proto__" sparisce come in JavaScript, dove l'assegnazione
// out["__proto__"] = … cambia il prototipo invece di creare la proprietà.
func Sanitize(v Value) Value { return sanitize(v, 0) }

func sanitize(v Value, depth int) Value {
	if depth > 4 {
		return jsString("[truncated]")
	}
	switch v.Kind {
	case Array:
		n := min(len(v.Arr), 50)
		out := Value{Kind: Array, Arr: make([]Value, n)}
		for i := range n {
			out.Arr[i] = sanitize(v.Arr[i], depth+1)
		}
		return out
	case String:
		if UTF16Len(v.Str) > 1000 {
			return jsString(SliceUTF16(v.Str, 1000) + "…")
		}
		return v
	case Object:
		out := jsObject(make([]Member, 0, len(v.Obj)))
		for _, m := range orderedMembers(v.Obj, false) { // Object.entries
			switch {
			case m.Key == "__proto__":
				continue
			case redacted[m.Key]:
				out.set(m.Key, jsString("[REDACTED]"))
			default:
				out.set(m.Key, sanitize(m.Val, depth+1))
			}
		}
		return out
	}
	return v
}

// entityKeys sono le chiavi in cui summarizeResponse cerca l'id creato.
var entityKeys = []string{
	"user", "booking", "room", "building", "institute", "instrument", "loan",
	"course", "equipment", "quota", "rule", "exception", "template", "concertInfo",
}

// SummarizeResponse è summarizeResponse della 1.x: dal corpo JSON della
// risposta tiene l'id della prima entità nota (entityId, entityKey), message
// se breve, code e deleted. Restituisce null se non resta nulla.
func SummarizeResponse(body Value) Value {
	if body.Kind != Object {
		return jsNull() // anche gli array: body[k] è sempre undefined
	}
	out := jsObject(nil)
	for _, k := range entityKeys {
		e, ok := body.Get(k)
		if !ok || !e.truthy() || (e.Kind != Object && e.Kind != Array) {
			continue
		}
		if id, ok := e.Get("id"); ok && id.Kind != Null {
			out.set("entityId", id)
			out.set("entityKey", jsString(k))
			break
		}
	}
	if m, ok := body.Get("message"); ok && m.Kind == String && UTF16Len(m.Str) < 200 {
		out.set("message", m)
	}
	if c, ok := body.Get("code"); ok && c.truthy() {
		out.set("code", c)
	}
	if d, ok := body.Get("deleted"); ok && d.Kind == Number {
		out.set("deleted", d)
	}
	if len(out.Obj) == 0 {
		return jsNull()
	}
	return out
}

// ---------------------------------------------------------------------------
// Riga e catena di hash (models/AuditLog.js)
// ---------------------------------------------------------------------------

// Record sono i campi di una riga di audit_log che entrano nell'hash.
type Record struct {
	ActorID    *int64
	Action     string
	TargetType string
	TargetID   *int64
	Path       string
	StatusCode int
	Payload    Value // null se assente
	Response   Value // null se assente
	IP         *string
	UserAgent  *string
}

// CanonicalString è AuditLog.canonicalString: i campi semantici separati da
// "|", payload e response con stableStringify. id e createdAt non entrano.
func CanonicalString(r Record) string {
	optInt := func(p *int64) string {
		if p == nil {
			return ""
		}
		return strconv.FormatInt(*p, 10)
	}
	optStr := func(p *string) string {
		if p == nil {
			return ""
		}
		return *p
	}
	return strings.Join([]string{
		optInt(r.ActorID),
		r.Action,
		r.TargetType,
		optInt(r.TargetID),
		r.Path,
		strconv.Itoa(r.StatusCode),
		StableStringify(r.Payload),
		StableStringify(r.Response),
		optStr(r.IP),
		optStr(r.UserAgent),
	}, "|")
}

// RowHash è AuditLog.computeRowHash: SHA-256 esadecimale di
// canonicalString + "|" + prevHash ("" per la prima riga). Come
// hash.update(string) di Node, la stringa è codificata in UTF-8 con gli
// eventuali surrogati isolati sostituiti da U+FFFD.
func RowHash(r Record, prevHash string) string {
	sum := sha256.Sum256([]byte(wellFormed(CanonicalString(r) + "|" + prevHash)))
	return hex.EncodeToString(sum[:])
}

// wellFormed sostituisce i surrogati isolati (WTF-8) con U+FFFD.
func wellFormed(s string) string {
	if utf8.ValidString(s) { // in Go i surrogati codificati non sono UTF-8 valido
		return s
	}
	var b strings.Builder
	for len(s) > 0 {
		r, size := nextUnit(s)
		s = s[size:]
		if r >= 0xD800 && r <= 0xDFFF {
			r = utf8.RuneError
		}
		b.WriteRune(r)
	}
	return b.String()
}

// Latin1 converte i byte di un header HTTP in testo come fa Node, che li
// legge in latin1: ogni byte diventa il carattere U+00XX.
func Latin1(s string) string {
	for i := 0; i < len(s); i++ {
		if s[i] >= utf8.RuneSelf {
			var b strings.Builder
			for j := 0; j < len(s); j++ {
				b.WriteRune(rune(s[j]))
			}
			return b.String()
		}
	}
	return s
}
