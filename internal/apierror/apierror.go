// Package apierror definisce gli errori dell'API e la loro busta JSON, la
// stessa della 1.x (backend/lib/domainError.js e il gestore centrale in
// backend/app.js):
//
//	{ "error": "...", "code": "...", "details": ..., "fields": [...], "params": {...} }
//
// "error" c'è sempre; gli altri campi solo se valorizzati. Il frontend traduce
// il messaggio a partire da "code" (chiave errors.code.<CODE> nei file di
// traduzione) e ricade su "error" quando la chiave manca, quindi i codici del
// catalogo (codes.go) sono un contratto stabile.
//
// Gli handler restituiscono un *Error (New, HTTP) e lasciano a Write, o
// all'adattatore Handler, la scrittura della risposta. Qualsiasi altro errore
// diventa un 500 generico, senza dettagli interni, e finisce nel log.
package apierror

import (
	"errors"
	"net/http"
)

// Code è un codice d'errore stabile in UPPER_SNAKE_CASE (vedi codes.go).
type Code string

// Error è un errore di dominio con stato HTTP e codice stabile: l'equivalente
// del DomainError della 1.x. Si costruisce con New o HTTP e attraversa i
// livelli come un normale error (errors.As lo ritrova anche se avvolto).
type Error struct {
	// Status è lo stato HTTP della risposta (400 se non indicato).
	Status int
	// Code è il codice stabile; vuoto solo per gli errori costruiti con HTTP.
	Code Code
	// Message è il testo italiano di riserva, mostrato quando il frontend non
	// ha la traduzione del codice.
	Message string
	// Details sono dettagli strutturati per il client, di solito la lista
	// degli errori di validazione [{field, message}].
	Details any
	// Fields sono i campi coinvolti (es. le colonne di un vincolo UNIQUE).
	Fields []string
	// Params sono i parametri di interpolazione ({{var}}) della frase
	// tradotta errors.code.<CODE>.
	Params map[string]any
	// Extra sono campi non standard fusi al primo livello del corpo
	// (es. field, retryAfter, suggestions). Non sovrascrivono mai i campi
	// standard della busta.
	Extra map[string]any
	// Cause è l'errore originale, solo per log e errors.Is/As: non finisce
	// mai nella risposta.
	Cause error
}

// Option personalizza un *Error in costruzione.
type Option func(*Error)

// New crea un errore di dominio con codice stabile. Lo stato predefinito è
// 400, come nella 1.x; si cambia con WithStatus.
func New(code Code, msg string, opts ...Option) *Error {
	e := &Error{Status: http.StatusBadRequest, Code: code, Message: msg}
	for _, opt := range opts {
		opt(e)
	}
	return e
}

// HTTP crea un errore senza codice, come httpError della 1.x: la risposta
// contiene solo "error" (più eventuali details/extra). Da usare solo per
// compatibilità; i nuovi errori passano da New con un codice del catalogo.
func HTTP(status int, msg string, opts ...Option) *Error {
	e := &Error{Status: status, Message: msg}
	for _, opt := range opts {
		opt(e)
	}
	e.Status = status
	return e
}

// WithStatus imposta lo stato HTTP.
func WithStatus(status int) Option {
	return func(e *Error) { e.Status = status }
}

// WithDetails imposta i dettagli strutturati (campo "details").
func WithDetails(details any) Option {
	return func(e *Error) { e.Details = details }
}

// WithFields imposta i campi coinvolti (campo "fields").
func WithFields(fields ...string) Option {
	return func(e *Error) { e.Fields = fields }
}

// WithParams imposta i parametri di interpolazione (campo "params").
func WithParams(params map[string]any) Option {
	return func(e *Error) { e.Params = params }
}

// WithExtra aggiunge un campo non standard al primo livello del corpo.
// Un valore nil viene reso come null, come fa la 1.x con { field: null }.
func WithExtra(key string, value any) Option {
	return func(e *Error) {
		if e.Extra == nil {
			e.Extra = make(map[string]any)
		}
		e.Extra[key] = value
	}
}

// WithCause conserva l'errore originale per il log e per errors.Is/As.
func WithCause(err error) Option {
	return func(e *Error) { e.Cause = err }
}

// Error restituisce "CODICE: messaggio" (o il solo messaggio se manca il
// codice), seguito dalla causa se presente.
func (e *Error) Error() string {
	s := e.Message
	if e.Code != "" {
		s = string(e.Code) + ": " + s
	}
	if e.Cause != nil {
		s += ": " + e.Cause.Error()
	}
	return s
}

// Unwrap espone la causa a errors.Is ed errors.As.
func (e *Error) Unwrap() error { return e.Cause }

// HasCode dice se nella catena di err c'è un *Error con il codice indicato.
func HasCode(err error, code Code) bool {
	var e *Error
	return errors.As(err, &e) && e.Code == code
}
