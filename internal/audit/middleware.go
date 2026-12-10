package audit

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/reqctx"
)

// Limiti del middleware.
const (
	// MaxRequestBody è il body più grande letto per il payload: lo stesso
	// limite di express.json della 1.x (2 MB). Oltre, il payload è {}.
	MaxRequestBody = 2 << 20
	// maxResponseCapture è la risposta JSON più grande copiata per il
	// riassunto; oltre, response è null.
	maxResponseCapture = 4 << 20
	// writeTimeout limita la scrittura della riga, che non dipende più dal
	// client (la richiesta può essere già chiusa).
	writeTimeout = 5 * time.Second
)

// Options configura Middleware.
type Options struct {
	// ClientIP dà l'IP del client (req.ip della 1.x); nil → l'host di
	// RemoteAddr. Va passato lo stesso risolutore del rate limiting
	// (clientip.Resolver), che sa se fidarsi di X-Forwarded-For.
	ClientIP func(*http.Request) string
	// Logger riceve gli errori di scrittura; nil → slog.Default().
	Logger *slog.Logger
	// Now è l'orologio; nil → time.Now.
	Now func() time.Time
}

// recording raccoglie, durante la richiesta, l'autore che l'autenticazione
// scopre più in profondità nella catena (vedi CaptureActor).
type recording struct {
	actor   *int64
	payload *Value // sostituto del body, da SetPayload
}

type recordingKey struct{}

// CaptureActor annota l'utente autenticato per il middleware di audit. Va
// montato subito dopo l'autenticazione (httpx lo fa in Stack): l'identità
// vive nel contesto delle richieste a valle, che il middleware di audit, più
// esterno, non vede. Senza audit attivo non fa nulla.
func CaptureActor(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if rec, ok := r.Context().Value(recordingKey{}).(*recording); ok {
			if id, ok := auth.IdentityFromContext(r.Context()); ok {
				uid := id.User.ID
				rec.actor = &uid
			}
		}
		next.ServeHTTP(w, r)
	})
}

// SetPayload sostituisce il payload che il registro scriverà per la
// richiesta in corso con v (serializzato come JSON). Nella 1.x il registro
// legge req.body a risposta inviata, quindi DOPO la rotta: vede i campi già
// ripuliti dai validatori (trim, normalizeEmail, toInt di express-validator)
// e i campi di testo dei form multipart letti da multer. Le rotte portate
// che replicano quelle trasformazioni chiamano SetPayload con il body
// trasformato, così la riga coincide con quella della 1.x. Fuori da una
// richiesta registrata non fa nulla. v passa comunque da Sanitize.
func SetPayload(ctx context.Context, v any) error {
	rec, ok := ctx.Value(recordingKey{}).(*recording)
	if !ok {
		return nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	val, err := ParseJSON(b)
	if err != nil {
		return err
	}
	rec.payload = &val
	return nil
}

// Middleware registra in audit_log le richieste che modificano le rotte
// della 1.x (Match), come auditMiddleware:
//
//   - solo esiti < 400: gli errori sono tentativi, non azioni;
//   - payload = body della richiesta redatto (Sanitize), response = riassunto
//     del corpo JSON della risposta (SummarizeResponse);
//   - autore = utente autenticato (CaptureActor), IP del client, User-Agent
//     e percorso troncati a 255 caratteri;
//   - riga accodata alla catena di hash (Append) sul database dell'istituto
//     della richiesta (reqctx.TenantDB): il middleware va montato dentro la
//     catena del tenant, dopo la connessione al DB.
//
// Come nella 1.x la scrittura non cambia mai la risposta: un errore finisce
// solo nel log. A differenza della 1.x, che scrive dopo l'invio, la riga si
// scrive prima di restituire il controllo al server (pochi millisecondi):
// chi riceve la risposta trova già la riga nel registro.
func Middleware(opts Options) func(http.Handler) http.Handler {
	log := opts.Logger
	if log == nil {
		log = slog.Default()
	}
	log = log.With("component", "audit")
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	clientIP := opts.ClientIP
	if clientIP == nil {
		clientIP = remoteHost
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			uri := originalURL(r)
			target, ok := Match(r.Method, uri)
			if !ok {
				next.ServeHTTP(w, r)
				return
			}
			payload := requestPayload(r)
			rec := &recording{}
			cw := &captureWriter{ResponseWriter: w}
			next.ServeHTTP(cw, r.WithContext(context.WithValue(r.Context(), recordingKey{}, rec)))

			status := cw.statusCode()
			if status >= 400 {
				return
			}
			if rec.payload != nil {
				payload = *rec.payload
			}
			e := Entry{
				Record: Record{
					ActorID:    rec.actor,
					Action:     r.Method,
					TargetType: target.Type,
					TargetID:   target.ID,
					Path:       SliceUTF16(uri, 255),
					StatusCode: status,
					Payload:    Sanitize(payload),
					Response:   cw.summary(),
					IP:         optional(clientIP(r)),
					UserAgent:  optional(SliceUTF16(Latin1(r.Header.Get("User-Agent")), 255)),
				},
				TargetRaw: target.Raw,
			}
			ctx := r.Context()
			db, ok := reqctx.TenantDB(ctx)
			if !ok {
				log.ErrorContext(ctx, "audit senza database dell'istituto nel contesto (middleware montato fuori dalla catena del tenant?)",
					"path", e.Path)
				return
			}
			wctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), writeTimeout)
			defer cancel()
			if _, _, err := Append(wctx, db, e, now()); err != nil {
				log.ErrorContext(ctx, "audit log write failed", "err", err,
					"action", e.Action, "targetType", e.TargetType, "path", e.Path, "statusCode", e.StatusCode)
			}
		})
	}
}

// originalURL è req.originalUrl: la request-target così come è arrivata
// (percorso grezzo più query). Una request-target in forma assoluta
// ("http://host/api/…") è ridotta a percorso e query: nella 1.x le
// espressioni ancorate a ^/api non la riconoscono e la richiesta, servita
// comunque dalle rotte, sfugge al registro.
func originalURL(r *http.Request) string {
	if strings.HasPrefix(r.RequestURI, "/") {
		return r.RequestURI
	}
	return r.URL.RequestURI()
}

func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// remoteHost è l'IP di RemoteAddr senza porta.
func remoteHost(r *http.Request) string {
	if h, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		return h
	}
	return r.RemoteAddr
}

// requestPayload è req.body della 1.x per il registro: il JSON (oggetto o
// array, come express.json in modalità strict) o il form urlencoded; {} per
// tutto il resto (nessun body, altri tipi, JSON non valido, body oltre
// MaxRequestBody). Il body resta leggibile per l'handler.
//
// Il form è letto in forma piatta (chiave ripetuta → array): la sintassi a
// parentesi di qs (a[b]=1) resta una chiave letterale. Il frontend manda
// solo JSON.
func requestPayload(r *http.Request) Value {
	empty := jsObject(nil)
	if r.Body == nil || r.Body == http.NoBody {
		return empty
	}
	mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || (mt != "application/json" && mt != "application/x-www-form-urlencoded") {
		return empty
	}
	buf, err := io.ReadAll(io.LimitReader(r.Body, MaxRequestBody+1))
	// Il body torna intero all'handler: quanto letto più l'eventuale resto.
	r.Body = struct {
		io.Reader
		io.Closer
	}{io.MultiReader(bytes.NewReader(buf), r.Body), r.Body}
	if err != nil || len(buf) > MaxRequestBody {
		return empty
	}
	if mt == "application/x-www-form-urlencoded" {
		return formPayload(string(buf))
	}
	v, err := ParseJSON(buf)
	if err != nil || (v.Kind != Object && v.Kind != Array) {
		return empty
	}
	return v
}

func formPayload(s string) Value {
	out := jsObject(nil)
	vals, _ := url.ParseQuery(s) // le coppie malformate si scartano
	for k, vs := range orderedQuery(s, vals) {
		if len(vs) == 1 {
			out.set(k, jsString(vs[0]))
			continue
		}
		arr := Value{Kind: Array, Arr: make([]Value, len(vs))}
		for i, x := range vs {
			arr.Arr[i] = jsString(x)
		}
		out.set(k, arr)
	}
	return out
}

// orderedQuery restituisce le chiavi di vals nell'ordine di apparizione in s.
func orderedQuery(s string, vals url.Values) func(yield func(string, []string) bool) {
	return func(yield func(string, []string) bool) {
		seen := map[string]bool{}
		for len(s) > 0 {
			var pair string
			pair, s, _ = strings.Cut(s, "&")
			k, _, _ := strings.Cut(pair, "=")
			key, err := url.QueryUnescape(k)
			if err != nil || seen[key] {
				continue
			}
			seen[key] = true
			if vs, ok := vals[key]; ok && !yield(key, vs) {
				return
			}
		}
	}
}

// captureWriter registra lo stato e copia il corpo delle risposte JSON (il
// valore passato a res.json nella 1.x).
type captureWriter struct {
	http.ResponseWriter
	status   int
	buf      bytes.Buffer
	overflow bool
	isJSON   *bool
}

func (c *captureWriter) WriteHeader(code int) {
	if c.status == 0 && code >= 200 {
		c.status = code
	}
	c.ResponseWriter.WriteHeader(code)
}

func (c *captureWriter) Write(b []byte) (int, error) {
	if c.status == 0 {
		c.status = http.StatusOK
	}
	if c.isJSON == nil {
		mt, _, _ := mime.ParseMediaType(c.Header().Get("Content-Type"))
		j := mt == "application/json"
		c.isJSON = &j
	}
	if *c.isJSON && !c.overflow {
		if c.buf.Len()+len(b) > maxResponseCapture {
			c.overflow = true
			c.buf = bytes.Buffer{}
		} else {
			c.buf.Write(b)
		}
	}
	return c.ResponseWriter.Write(b)
}

// Flush inoltra il flush (SSE, streaming).
func (c *captureWriter) Flush() {
	if f, ok := c.ResponseWriter.(http.Flusher); ok {
		if c.status == 0 {
			c.status = http.StatusOK
		}
		f.Flush()
	}
}

// Unwrap permette a http.ResponseController di raggiungere il writer vero.
func (c *captureWriter) Unwrap() http.ResponseWriter { return c.ResponseWriter }

// statusCode è res.statusCode a fine richiesta: 200 se l'handler non ha
// scritto nulla (net/http risponde 200).
func (c *captureWriter) statusCode() int {
	if c.status == 0 {
		return http.StatusOK
	}
	return c.status
}

func (c *captureWriter) summary() Value {
	if c.overflow || c.buf.Len() == 0 {
		return jsNull()
	}
	v, err := ParseJSON(c.buf.Bytes())
	if err != nil {
		return jsNull()
	}
	return SummarizeResponse(v)
}
