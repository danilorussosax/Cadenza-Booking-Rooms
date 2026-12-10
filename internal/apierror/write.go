package apierror

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"sort"
)

// Envelope è la busta d'errore JSON, campo per campo come nella 1.x. I campi
// opzionali compaiono solo se valorizzati. Serve anche ai test degli altri
// pacchetti per decodificare le risposte d'errore.
type Envelope struct {
	Error   string         `json:"error"`
	Code    Code           `json:"code,omitempty"`
	Details any            `json:"details,omitempty"`
	Fields  []string       `json:"fields,omitempty"`
	Params  map[string]any `json:"params,omitempty"`
}

// standardKeys sono le chiavi della busta che Extra non può sovrascrivere.
var standardKeys = map[string]bool{
	"error": true, "code": true, "details": true, "fields": true, "params": true,
	// La 1.x espone lo stack in dev/test: la 2.0 non lo espone mai.
	"stack": true,
}

// internalMessage è il testo dei 500 generici: non contiene mai dettagli
// dell'errore originale, che resta solo nel log.
const internalMessage = "Errore interno del server"

// Write scrive err come risposta JSON con la busta standard.
//
//   - *Error (anche avvolto): il suo stato e la sua busta.
//   - *http.MaxBytesError (corpo oltre il limite): 413 senza codice, come
//     il body parser della 1.x.
//   - qualsiasi altro errore: 500 {"error":"Errore interno del server",
//     "code":"INTERNAL"}, registrato con slog.
//
// Con err nil non scrive nulla.
func Write(w http.ResponseWriter, err error) {
	write(w, nil, err)
}

func write(w http.ResponseWriter, r *http.Request, err error) {
	if err == nil {
		return
	}
	status, body := render(err)
	if status >= http.StatusInternalServerError {
		logError(r, status, err)
	}
	h := w.Header()
	h.Set("Content-Type", "application/json; charset=utf-8")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Del("Content-Length")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

// render calcola stato e corpo JSON (terminato da newline) per err.
func render(err error) (int, []byte) {
	var e *Error
	if errors.As(err, &e) {
		status := e.Status
		if status < 400 || status > 599 {
			status = http.StatusInternalServerError
		}
		msg := e.Message
		if msg == "" {
			msg = defaultMessage(status)
		}
		body, mErr := encode(Envelope{
			Error:   msg,
			Code:    e.Code,
			Details: e.Details,
			Fields:  e.Fields,
			Params:  e.Params,
		}, e.Extra)
		if mErr == nil {
			return status, body
		}
		// Details/Params/Extra non serializzabili: è un bug del chiamante,
		// si risponde con il 500 generico.
		err = errors.Join(err, mErr)
	}
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		body, _ := encode(Envelope{Error: defaultMessage(http.StatusRequestEntityTooLarge)}, nil)
		return http.StatusRequestEntityTooLarge, body
	}
	body, _ := encode(Envelope{Error: internalMessage, Code: CodeInternal}, nil)
	return http.StatusInternalServerError, body
}

// encode serializza la busta e vi accoda i campi extra in ordine di chiave,
// saltando quelli che collidono con i campi standard.
func encode(env Envelope, extra map[string]any) ([]byte, error) {
	base, err := json.Marshal(env)
	if err != nil {
		return nil, err
	}
	keys := make([]string, 0, len(extra))
	for k := range extra {
		if !standardKeys[k] {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	var buf bytes.Buffer
	buf.Write(base[:len(base)-1]) // senza la "}" finale
	for _, k := range keys {
		v, err := json.Marshal(extra[k])
		if err != nil {
			return nil, err
		}
		kb, _ := json.Marshal(k)
		buf.WriteByte(',')
		buf.Write(kb)
		buf.WriteByte(':')
		buf.Write(v)
	}
	buf.WriteString("}\n")
	return buf.Bytes(), nil
}

// defaultMessage è il testo di riserva quando l'errore non ne ha uno: la
// busta della 1.x ha sempre un "error" non vuoto.
func defaultMessage(status int) string {
	switch status {
	case http.StatusBadRequest:
		return "Richiesta non valida"
	case http.StatusUnauthorized:
		return "Autenticazione richiesta"
	case http.StatusForbidden:
		return "Non autorizzato"
	case http.StatusNotFound:
		return "Risorsa non trovata"
	case http.StatusMethodNotAllowed:
		return "Metodo non consentito"
	case http.StatusConflict:
		return "Operazione in conflitto con lo stato attuale"
	case http.StatusRequestEntityTooLarge:
		return "Richiesta troppo grande"
	case http.StatusTooManyRequests:
		return "Troppe richieste, riprova più tardi"
	}
	if status >= http.StatusInternalServerError {
		return internalMessage
	}
	return "Errore"
}

func logError(r *http.Request, status int, err error) {
	attrs := []any{"status", status, "err", err}
	if r != nil {
		attrs = append(attrs, "method", r.Method, "path", r.URL.Path)
	}
	var e *Error
	if errors.As(err, &e) && e.Status >= 500 && e.Status <= 599 {
		slog.Default().Error("errore di dominio 5xx", attrs...)
		return
	}
	slog.Default().Error("errore non gestito", attrs...)
}

// HandlerFunc è un handler HTTP che può fallire: l'errore restituito diventa
// la risposta, tramite Write.
type HandlerFunc func(w http.ResponseWriter, r *http.Request) error

// ServeHTTP esegue l'handler e, se restituisce un errore prima di aver
// iniziato la risposta, la scrive con la busta standard. Se la risposta è
// già partita l'errore viene solo registrato: riscrivere l'intestazione
// corromperebbe il corpo.
func (f HandlerFunc) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	tw := &trackingWriter{ResponseWriter: w}
	err := f(tw, r)
	if err == nil {
		return
	}
	if tw.started {
		slog.Default().Error("errore dopo l'inizio della risposta",
			"err", err, "method", r.Method, "path", r.URL.Path)
		return
	}
	write(w, r, err)
}

// Handler adatta una funzione che restituisce errore a un http.Handler.
func Handler(fn func(w http.ResponseWriter, r *http.Request) error) http.Handler {
	return HandlerFunc(fn)
}

// trackingWriter ricorda se la risposta è già iniziata. Unwrap permette a
// http.ResponseController di raggiungere il writer originale.
type trackingWriter struct {
	http.ResponseWriter
	started bool
}

func (t *trackingWriter) WriteHeader(code int) {
	// Le risposte informative 1xx non avviano la risposta finale.
	if code >= 200 {
		t.started = true
	}
	t.ResponseWriter.WriteHeader(code)
}

func (t *trackingWriter) Write(b []byte) (int, error) {
	t.started = true
	return t.ResponseWriter.Write(b)
}

func (t *trackingWriter) Flush() {
	t.started = true
	_ = http.NewResponseController(t.ResponseWriter).Flush()
}

func (t *trackingWriter) Unwrap() http.ResponseWriter { return t.ResponseWriter }

// JSONFallback avvolge mux in modo che le sue risposte 404 e 405 (nessuna
// rotta per il percorso, o rotta presente ma per altri metodi) siano JSON
// con la busta standard invece del testo semplice di net/http:
//
//	404 {"error":"Risorsa non trovata","code":"NOT_FOUND"}
//	405 {"error":"Metodo non consentito","code":"METHOD_NOT_ALLOWED"} + Allow
//
// Le richieste che trovano una rotta passano invariate, compresi i 404 che
// l'handler stesso decide di restituire. Va montato sul mux dell'API (/api):
// la 1.x risponde qui con la pagina HTML di Express, la 2.0 con JSON.
func JSONFallback(mux *http.ServeMux) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h, pattern := mux.Handler(r)
		if pattern != "" {
			// Rotta trovata, oppure redirect di normalizzazione del percorso.
			mux.ServeHTTP(w, r)
			return
		}
		// Nessuna rotta: l'handler di ripiego di net/http dice se è un 405
		// (e con quale Allow) o un 404. Lo si esegue su un writer muto.
		probe := &probeWriter{header: make(http.Header)}
		h.ServeHTTP(probe, r)
		if probe.status == http.StatusMethodNotAllowed {
			if allow := probe.header.Values("Allow"); len(allow) > 0 {
				w.Header()["Allow"] = allow
			}
			write(w, r, New(CodeMethodNotAllowed, defaultMessage(http.StatusMethodNotAllowed),
				WithStatus(http.StatusMethodNotAllowed)))
			return
		}
		write(w, r, New(CodeNotFound, defaultMessage(http.StatusNotFound),
			WithStatus(http.StatusNotFound)))
	})
}

// probeWriter registra intestazioni e stato scartando il corpo.
type probeWriter struct {
	header http.Header
	status int
}

func (p *probeWriter) Header() http.Header { return p.header }

func (p *probeWriter) WriteHeader(code int) {
	if p.status == 0 {
		p.status = code
	}
}

func (p *probeWriter) Write(b []byte) (int, error) {
	if p.status == 0 {
		p.status = http.StatusOK
	}
	return len(b), nil
}
