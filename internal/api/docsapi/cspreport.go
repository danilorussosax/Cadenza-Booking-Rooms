package docsapi

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"strings"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
)

// Limiti dei parser della 1.x: express.json globale (2 MB, solo
// application/json) e quello della rotta (default di body-parser, 100 KB)
// per application/csp-report e application/reports+json.
const (
	maxJSONBody      = 2 << 20
	maxCSPReportBody = 100 << 10
)

// msgMalformed è il messaggio degli altri pacchetti della 2.0 per un JSON
// non valido (la 1.x dà il testo dell'eccezione di JSON.parse).
const msgMalformed = "Corpo della richiesta non valido: JSON malformato"

type cspReport struct {
	log *slog.Logger
}

// handle è POST /api/csp-report: registra le violazioni nel log e risponde
// sempre 204 (il browser ignora il corpo). Sintassi legacy
// {"csp-report": {...}} (application/csp-report) e Reporting API moderna,
// un array di {type, body} (application/reports+json).
func (c *cspReport) handle(w http.ResponseWriter, r *http.Request) error {
	payload, err := readReport(w, r)
	if err != nil {
		return err
	}
	for _, v := range violations(payload) {
		c.log.WarnContext(r.Context(), "CSP violation", summary(v, r.Header.Get("User-Agent"))...)
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// readReport legge il corpo come i due parser della 1.x: per i tipi JSON
// ammessi un oggetto o un array (strict), {} per corpo vuoto e per ogni
// altro tipo (req.body di default).
func readReport(w http.ResponseWriter, r *http.Request) (any, error) {
	empty := map[string]any{}
	mt, params, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	var limit int64
	switch mt {
	case "application/json":
		limit = maxJSONBody
	case "application/csp-report", "application/reports+json":
		limit = maxCSPReportBody
	default:
		return empty, nil
	}
	if cs := strings.ToLower(params["charset"]); cs != "" && !strings.HasPrefix(cs, "utf-") {
		return nil, apierror.HTTP(http.StatusUnsupportedMediaType, `unsupported charset "`+strings.ToUpper(cs)+`"`)
	}
	if r.Body == nil {
		return empty, nil
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
	if err != nil {
		return nil, err // *http.MaxBytesError → 413
	}
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	if len(data) == 0 {
		return empty, nil
	}
	// strict di body-parser: il primo carattere non bianco è { o [.
	trimmed := bytes.TrimLeft(data, " \t\n\r")
	if len(trimmed) == 0 || (trimmed[0] != '{' && trimmed[0] != '[') || !json.Valid(data) {
		return nil, apierror.HTTP(http.StatusBadRequest, msgMalformed)
	}
	var v any
	if err := json.Unmarshal(data, &v); err != nil {
		return nil, apierror.HTTP(http.StatusBadRequest, msgMalformed)
	}
	return v, nil
}

// violations normalizza il report come la 1.x: array → gli elementi con
// type "csp-violation" o con body (il body, se c'è); {"csp-report": x} con x
// "vero" → [x]; altro oggetto → [oggetto].
func violations(payload any) []any {
	switch p := payload.(type) {
	case []any:
		var out []any
		for _, it := range p {
			if !truthy(it) {
				continue
			}
			typ, body := field(it, "type"), field(it, "body")
			if typ != "csp-violation" && !truthy(body) {
				continue
			}
			if truthy(body) {
				out = append(out, body)
			} else {
				out = append(out, it)
			}
		}
		return out
	case map[string]any:
		if rep, ok := p["csp-report"]; ok && truthy(rep) {
			return []any{rep}
		}
		return []any{p}
	}
	return nil
}

// summary sono i campi registrati per una violazione: per ognuno il primo
// valore "vero" fra la chiave legacy e quella moderna, altrimenti null.
func summary(v any, userAgent string) []any {
	pick := func(keys ...string) any {
		for _, k := range keys {
			if x := field(v, k); truthy(x) {
				return x
			}
		}
		return nil
	}
	disposition := pick("disposition")
	if disposition == nil {
		disposition = "enforce"
	}
	var ua any
	if userAgent != "" {
		ua = userAgent
	}
	return []any{
		"documentURI", pick("document-uri", "documentURL"),
		"violatedDirective", pick("violated-directive", "effectiveDirective"),
		"blockedURI", pick("blocked-uri", "blockedURL"),
		"sourceFile", pick("source-file", "sourceFile"),
		"lineNumber", pick("line-number", "lineNumber"),
		"disposition", disposition,
		"userAgent", ua,
	}
}

// field è v[k] di JavaScript su un valore JSON decodificato: undefined (nil)
// se v non è un oggetto.
func field(v any, k string) any {
	if m, ok := v.(map[string]any); ok {
		return m[k]
	}
	return nil
}

// truthy è la conversione a booleano di JavaScript per un valore JSON.
func truthy(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case float64:
		return x != 0
	case string:
		return x != ""
	}
	return true // oggetti e array, anche vuoti
}
