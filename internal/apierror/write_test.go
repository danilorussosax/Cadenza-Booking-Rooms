package apierror

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
)

// decode legge il corpo JSON come mappa generica, per confrontare la forma
// esatta della busta (campi presenti e assenti).
func decode(t *testing.T, body []byte) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(body, &m); err != nil {
		t.Fatalf("corpo non JSON: %v (%q)", err, body)
	}
	return m
}

func TestWriteBusta(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		err    error
		status int
		want   map[string]any
	}{
		{
			name:   "codice con stato predefinito 400",
			err:    New(CodeBookingConflict, "Aula già occupata"),
			status: 400,
			want:   map[string]any{"error": "Aula già occupata", "code": "BOOKING_CONFLICT"},
		},
		{
			name:   "stato esplicito",
			err:    New(CodeForbidden, "Non autorizzato", WithStatus(403)),
			status: 403,
			want:   map[string]any{"error": "Non autorizzato", "code": "FORBIDDEN"},
		},
		{
			name: "details, fields e params",
			err: New(CodeUniqueViolation, "Duplicato", WithStatus(409),
				WithDetails([]map[string]string{{"field": "email", "message": "già usata"}}),
				WithFields("email"),
				WithParams(map[string]any{"hours": 162})),
			status: 409,
			want: map[string]any{
				"error":   "Duplicato",
				"code":    "UNIQUE_VIOLATION",
				"details": []any{map[string]any{"field": "email", "message": "già usata"}},
				"fields":  []any{"email"},
				"params":  map[string]any{"hours": float64(162)},
			},
		},
		{
			name:   "campi vuoti omessi",
			err:    New(CodeNotFound, "Non trovato", WithStatus(404), WithFields(), WithParams(map[string]any{})),
			status: 404,
			want:   map[string]any{"error": "Non trovato", "code": "NOT_FOUND"},
		},
		{
			name:   "details vuoto ma presente resta (come [] in JS)",
			err:    New(CodeValidationFailed, "Validazione fallita", WithDetails([]any{})),
			status: 400,
			want:   map[string]any{"error": "Validazione fallita", "code": "VALIDATION_FAILED", "details": []any{}},
		},
		{
			name: "extra al primo livello, null compreso",
			err: New(CodeInvalidType, "Campo \"x\" deve essere intero",
				WithExtra("field", nil), WithExtra("retryAfter", 30)),
			status: 400,
			want: map[string]any{
				"error": "Campo \"x\" deve essere intero", "code": "INVALID_TYPE",
				"field": nil, "retryAfter": float64(30),
			},
		},
		{
			name: "extra non sovrascrive i campi standard né espone stack",
			err: New(CodeForbidden, "Vero messaggio", WithStatus(403),
				WithExtra("error", "falso"), WithExtra("code", "ALTRO"), WithExtra("stack", "x")),
			status: 403,
			want:   map[string]any{"error": "Vero messaggio", "code": "FORBIDDEN"},
		},
		{
			name:   "HTTP senza codice",
			err:    HTTP(403, "Accesso negato"),
			status: 403,
			want:   map[string]any{"error": "Accesso negato"},
		},
		{
			name:   "HTTP: WithStatus non cambia lo stato dichiarato",
			err:    HTTP(429, "", WithStatus(400), WithExtra("retryAfter", 60)),
			status: 429,
			want:   map[string]any{"error": "Troppe richieste, riprova più tardi", "retryAfter": float64(60)},
		},
		{
			name:   "messaggio vuoto: testo di riserva",
			err:    New(CodeNotFound, "", WithStatus(404)),
			status: 404,
			want:   map[string]any{"error": "Risorsa non trovata", "code": "NOT_FOUND"},
		},
		{
			name:   "errore avvolto con %w",
			err:    fmt.Errorf("prenotazione 42: %w", New(CodeBookingConflict, "Conflitto", WithStatus(409))),
			status: 409,
			want:   map[string]any{"error": "Conflitto", "code": "BOOKING_CONFLICT"},
		},
		{
			name:   "la causa non finisce nella risposta",
			err:    New(CodeFKViolation, "Record referenziato", WithStatus(409), WithCause(errors.New("pq: violates fk users_id"))),
			status: 409,
			want:   map[string]any{"error": "Record referenziato", "code": "FK_VIOLATION"},
		},
		{
			name:   "stato fuori intervallo diventa 500",
			err:    New(CodeInternal, "Ops", WithStatus(200)),
			status: 500,
			want:   map[string]any{"error": "Ops", "code": "INTERNAL"},
		},
		{
			name:   "corpo oltre il limite: 413 senza codice",
			err:    fmt.Errorf("decodifica: %w", &http.MaxBytesError{Limit: 10}),
			status: 413,
			want:   map[string]any{"error": "Richiesta troppo grande"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			rec := httptest.NewRecorder()
			Write(rec, tc.err)
			if rec.Code != tc.status {
				t.Errorf("stato = %d, atteso %d", rec.Code, tc.status)
			}
			if ct := rec.Header().Get("Content-Type"); ct != "application/json; charset=utf-8" {
				t.Errorf("Content-Type = %q", ct)
			}
			if got := decode(t, rec.Body.Bytes()); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("corpo = %#v\natteso  %#v", got, tc.want)
			}
		})
	}
}

func TestWriteOrdineCampi(t *testing.T) {
	t.Parallel()
	rec := httptest.NewRecorder()
	Write(rec, New(CodeBookingConflict, "Conflitto", WithStatus(409),
		WithFields("roomId"), WithExtra("zeta", 1), WithExtra("alfa", true)))
	want := `{"error":"Conflitto","code":"BOOKING_CONFLICT","fields":["roomId"],"alfa":true,"zeta":1}` + "\n"
	if got := rec.Body.String(); got != want {
		t.Errorf("corpo = %s, atteso %s", got, want)
	}
}

func TestWriteNilNonScrive(t *testing.T) {
	t.Parallel()
	rec := httptest.NewRecorder()
	Write(rec, nil)
	if rec.Body.Len() != 0 || len(rec.Header()) != 0 {
		t.Errorf("con err nil non doveva scrivere: %q %v", rec.Body.String(), rec.Header())
	}
}

// logMu serializza i test che sostituiscono il logger predefinito di slog.
var logMu sync.Mutex

// captureLog sostituisce slog.Default per la durata del test.
func captureLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	logMu.Lock()
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() {
		slog.SetDefault(prev)
		logMu.Unlock()
	})
	return &buf
}

func TestWriteErroreSconosciuto(t *testing.T) {
	logs := captureLog(t)
	secret := errors.New("dial tcp 10.0.0.5:5432: password authentication failed for user cadenza")
	cases := []struct {
		name string
		err  error
	}{
		{"errore semplice", secret},
		{"errore avvolto", fmt.Errorf("query prenotazioni: %w", secret)},
		{"details non serializzabili", New(CodeValidationFailed, "x", WithDetails(make(chan int)))},
		{"extra non serializzabile", New(CodeValidationFailed, "x", WithExtra("f", func() {}))},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			logs.Reset()
			rec := httptest.NewRecorder()
			Write(rec, tc.err)
			if rec.Code != 500 {
				t.Errorf("stato = %d, atteso 500", rec.Code)
			}
			want := map[string]any{"error": "Errore interno del server", "code": "INTERNAL"}
			if got := decode(t, rec.Body.Bytes()); !reflect.DeepEqual(got, want) {
				t.Errorf("corpo = %#v", got)
			}
			if strings.Contains(rec.Body.String(), "password") {
				t.Error("dettagli interni esposti nella risposta")
			}
			if !strings.Contains(logs.String(), "errore non gestito") {
				t.Errorf("errore non registrato nel log: %q", logs.String())
			}
		})
	}
}

func TestWriteLogSolo5xx(t *testing.T) {
	logs := captureLog(t)
	Write(httptest.NewRecorder(), New(CodeBookingConflict, "Conflitto"))
	if logs.Len() != 0 {
		t.Errorf("un 4xx non va registrato: %q", logs.String())
	}
	Write(httptest.NewRecorder(), New(CodeInternal, "Backup fallito", WithStatus(503)))
	if !strings.Contains(logs.String(), "errore di dominio 5xx") {
		t.Errorf("un 5xx di dominio va registrato: %q", logs.String())
	}
}

func TestHandler(t *testing.T) {
	logs := captureLog(t)
	cases := []struct {
		name    string
		fn      func(w http.ResponseWriter, r *http.Request) error
		status  int
		body    string
		wantLog string
	}{
		{
			name: "nessun errore: risposta dell'handler",
			fn: func(w http.ResponseWriter, _ *http.Request) error {
				w.WriteHeader(http.StatusCreated)
				_, _ = io.WriteString(w, "ok")
				return nil
			},
			status: 201,
			body:   "ok",
		},
		{
			name: "errore di dominio",
			fn: func(http.ResponseWriter, *http.Request) error {
				return New(CodeRoomNotFound, "Aula non trovata", WithStatus(404))
			},
			status: 404,
			body:   `{"error":"Aula non trovata","code":"ROOM_NOT_FOUND"}` + "\n",
		},
		{
			name: "errore sconosciuto: 500 generico con metodo e percorso nel log",
			fn: func(http.ResponseWriter, *http.Request) error {
				return errors.New("segreto interno")
			},
			status:  500,
			body:    `{"error":"Errore interno del server","code":"INTERNAL"}` + "\n",
			wantLog: "path=/api/prova",
		},
		{
			name: "errore dopo l'inizio della risposta: solo log",
			fn: func(w http.ResponseWriter, _ *http.Request) error {
				_, _ = io.WriteString(w, "parziale")
				return New(CodeInternal, "stream interrotto", WithStatus(500))
			},
			status:  200,
			body:    "parziale",
			wantLog: "errore dopo l'inizio della risposta",
		},
		{
			name: "flush avvia la risposta",
			fn: func(w http.ResponseWriter, _ *http.Request) error {
				w.(http.Flusher).Flush()
				return New(CodeInternal, "x", WithStatus(500))
			},
			status:  200,
			body:    "",
			wantLog: "errore dopo l'inizio della risposta",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			logs.Reset()
			rec := httptest.NewRecorder()
			Handler(tc.fn).ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/prova", nil))
			if rec.Code != tc.status {
				t.Errorf("stato = %d, atteso %d", rec.Code, tc.status)
			}
			if got := rec.Body.String(); got != tc.body {
				t.Errorf("corpo = %q, atteso %q", got, tc.body)
			}
			if tc.wantLog != "" && !strings.Contains(logs.String(), tc.wantLog) {
				t.Errorf("log senza %q: %q", tc.wantLog, logs.String())
			}
		})
	}
}

func TestHandlerResponseController(t *testing.T) {
	t.Parallel()
	// http.ResponseController deve raggiungere il writer originale tramite Unwrap.
	h := Handler(func(w http.ResponseWriter, _ *http.Request) error {
		return http.NewResponseController(w).Flush()
	})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if !rec.Flushed {
		t.Error("Flush non è arrivato al writer originale")
	}
}

func TestJSONFallback(t *testing.T) {
	t.Parallel()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/rooms/{id}", func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "aula "+r.PathValue("id"))
	})
	mux.HandleFunc("POST /api/rooms/{id}", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	mux.Handle("GET /api/bookings/{id}", Handler(func(http.ResponseWriter, *http.Request) error {
		return New(CodeNotFound, "Prenotazione non trovata", WithStatus(404))
	}))
	mux.HandleFunc("GET /api/legacy/", func(w http.ResponseWriter, _ *http.Request) {
		http.NotFound(w, nil)
	})
	srv := JSONFallback(mux)

	cases := []struct {
		name      string
		method    string
		path      string
		status    int
		body      string
		allow     []string
		jsonCheck bool
	}{
		{
			name: "rotta esistente con path value", method: "GET", path: "/api/rooms/7",
			status: 200, body: "aula 7",
		},
		{
			name: "percorso sconosciuto", method: "GET", path: "/api/inesistente",
			status: 404, body: `{"error":"Risorsa non trovata","code":"NOT_FOUND"}` + "\n", jsonCheck: true,
		},
		{
			name: "metodo non ammesso", method: "DELETE", path: "/api/rooms/7",
			status: 405, body: `{"error":"Metodo non consentito","code":"METHOD_NOT_ALLOWED"}` + "\n",
			allow: []string{"GET, HEAD, POST"}, jsonCheck: true,
		},
		{
			name: "404 di dominio dell'handler resta suo", method: "GET", path: "/api/bookings/9",
			status: 404, body: `{"error":"Prenotazione non trovata","code":"NOT_FOUND"}` + "\n", jsonCheck: true,
		},
		{
			name: "404 testuale di un handler trovato non viene toccato", method: "GET", path: "/api/legacy/x",
			status: 404, body: "404 page not found\n",
		},
		{
			name: "redirect di normalizzazione passa", method: "GET", path: "/api/rooms/../rooms/7",
			status: http.StatusTemporaryRedirect,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(tc.method, "http://example.test"+tc.path, nil)
			srv.ServeHTTP(rec, req)
			if rec.Code != tc.status {
				t.Fatalf("stato = %d, atteso %d (corpo %q)", rec.Code, tc.status, rec.Body.String())
			}
			if tc.body != "" && rec.Body.String() != tc.body {
				t.Errorf("corpo = %q, atteso %q", rec.Body.String(), tc.body)
			}
			if tc.jsonCheck && rec.Header().Get("Content-Type") != "application/json; charset=utf-8" {
				t.Errorf("Content-Type = %q", rec.Header().Get("Content-Type"))
			}
			if tc.allow != nil && !reflect.DeepEqual(rec.Header().Values("Allow"), tc.allow) {
				t.Errorf("Allow = %v, atteso %v", rec.Header().Values("Allow"), tc.allow)
			}
		})
	}
}
