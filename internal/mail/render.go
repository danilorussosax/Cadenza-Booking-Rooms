package mail

import (
	"regexp"
	"strconv"
	"strings"
)

// Context è il contesto dei modelli: mappe annidate di stringhe, come
// l'oggetto JavaScript che la 1.x passa a services/templateRenderer.js.
// Valori ammessi: string, Context (o map[string]any), nil.
type Context = map[string]any

// jsSpace è la classe \s delle espressioni regolari JavaScript (WhiteSpace e
// LineTerminator di ECMAScript), più ampia di \s di RE2.
const jsSpace = `[\t\n\v\f\r \x{a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}\x{feff}]`

// Le tre espressioni di render() della 1.x, nello stesso ordine. [\w.] senza
// flag "u" in JavaScript è ASCII come \w di RE2; [\s\S] è (?s:.). Go sceglie
// la corrispondenza più a sinistra come un motore a backtracking, quindi il
// quantificatore lazy del blocco #if si comporta come in JavaScript.
var (
	reIf  = regexp.MustCompile(`\{\{` + jsSpace + `*#if` + jsSpace + `+([\w.]+)` + jsSpace + `*\}\}((?s:.)*?)\{\{` + jsSpace + `*/if` + jsSpace + `*\}\}`)
	reRaw = regexp.MustCompile(`\{\{` + jsSpace + `*!([\w.]+)` + jsSpace + `*\}\}`)
	reVar = regexp.MustCompile(`\{\{` + jsSpace + `*([\w.]+)` + jsSpace + `*\}\}`)
)

// RenderHTML replica render() di services/templateRenderer.js: blocchi
// {{#if a.b}}…{{/if}} (non annidati), variabili raw {{!a.b}} e variabili
// {{a.b}} con escape HTML di & < > " '. Un segnaposto senza valore diventa "".
func RenderHTML(tpl string, ctx Context) string { return render(tpl, ctx, true) }

// RenderText replica renderText() della 1.x (oggetto della mail): come
// RenderHTML ma senza escape.
func RenderText(tpl string, ctx Context) string { return render(tpl, ctx, false) }

func render(tpl string, ctx Context, escape bool) string {
	if tpl == "" {
		return ""
	}
	out := replaceSubmatch(reIf, tpl, func(g []string) string {
		if isTruthy(lookup(ctx, g[1])) {
			return g[2]
		}
		return ""
	})
	out = replaceSubmatch(reRaw, out, func(g []string) string {
		v, ok := toString(lookup(ctx, g[1]))
		if !ok {
			return ""
		}
		return v
	})
	return replaceSubmatch(reVar, out, func(g []string) string {
		v, ok := toString(lookup(ctx, g[1]))
		if !ok {
			return ""
		}
		if escape {
			return escapeHTML(v)
		}
		return v
	})
}

// replaceSubmatch è String.prototype.replace con regex globale e funzione:
// il testo restituito è inserito alla lettera.
func replaceSubmatch(re *regexp.Regexp, s string, fn func(groups []string) string) string {
	matches := re.FindAllStringSubmatchIndex(s, -1)
	if matches == nil {
		return s
	}
	var b strings.Builder
	last := 0
	for _, m := range matches {
		b.WriteString(s[last:m[0]])
		groups := make([]string, len(m)/2)
		for i := range groups {
			if m[2*i] >= 0 {
				groups[i] = s[m[2*i]:m[2*i+1]]
			}
		}
		b.WriteString(fn(groups))
		last = m[1]
	}
	b.WriteString(s[last:])
	return b.String()
}

// escapeHTML è escapeHtml di templateRenderer.js (anche l'apostrofo, a
// differenza di quello di emailService.js e twoFaFlow.js).
var htmlEscaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&#39;")

func escapeHTML(s string) string { return htmlEscaper.Replace(s) }

// lookup replica lookup() della 1.x: percorso puntato, undefined (nil) appena
// un passo manca. Solo le chiavi del contesto: le proprietà ereditate degli
// oggetti JavaScript (length delle stringhe, toString…) non sono replicate.
func lookup(ctx Context, path string) any {
	var cur any = ctx
	for _, k := range strings.Split(path, ".") {
		m, ok := asMap(cur)
		if !ok {
			return nil
		}
		v, ok := m[k]
		if !ok {
			return nil
		}
		cur = v
	}
	return cur
}

func asMap(v any) (map[string]any, bool) {
	m, ok := v.(map[string]any)
	return m, ok && m != nil
}

// toString è String(v) di JavaScript per i valori del contesto; ok=false per
// null/undefined (segnaposto vuoto).
func toString(v any) (string, bool) {
	switch x := v.(type) {
	case nil:
		return "", false
	case string:
		return x, true
	case bool:
		return strconv.FormatBool(x), true
	case int:
		return strconv.Itoa(x), true
	case int64:
		return strconv.FormatInt(x, 10), true
	case map[string]any:
		if x == nil {
			return "", false
		}
		return "[object Object]", true
	default:
		return "", false
	}
}

// isTruthy replica isTruthy() della 1.x: stringhe vuote o di soli spazi
// (trim di JavaScript) sono false, gli oggetti sempre veri.
func isTruthy(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case string:
		return jsTrim(x) != ""
	case bool:
		return x
	case int:
		return x != 0
	case int64:
		return x != 0
	case map[string]any:
		return x != nil
	default:
		return false
	}
}

// jsTrim è String.prototype.trim: stesso insieme di spazi di jsSpace.
func jsTrim(s string) string {
	return strings.TrimFunc(s, isJSSpace)
}

func isJSSpace(r rune) bool {
	switch r {
	case '\t', '\n', '\v', '\f', '\r', ' ', 0xa0, 0x1680, 0x2028, 0x2029, 0x202f, 0x205f, 0x3000, 0xfeff:
		return true
	}
	return r >= 0x2000 && r <= 0x200a
}
