package httpx

import (
	"log/slog"
	"net/http"
	"runtime/debug"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
)

// Recover trasforma un panic di un handler in 500 JSON {"code":"INTERNAL"}
// (se la risposta non è già iniziata) e lo registra con lo stack. I defer
// degli handler, come il rilascio della connessione del tenant, sono già
// stati eseguiti quando Recover riprende il controllo.
//
// http.ErrAbortHandler passa oltre: è il modo previsto per interrompere una
// risposta e net/http lo gestisce senza log.
func Recover(log *slog.Logger) Middleware {
	if log == nil {
		log = slog.Default()
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			tw := &startedWriter{ResponseWriter: w}
			defer func() {
				v := recover()
				if v == nil {
					return
				}
				if v == http.ErrAbortHandler { //nolint:errorlint // confronto voluto con la sentinella
					panic(v)
				}
				log.ErrorContext(r.Context(), "panic nell'handler",
					"panic", v, "method", r.Method, "path", r.URL.Path, "stack", string(debug.Stack()))
				if tw.started {
					// Risposta già iniziata: si può solo troncare.
					panic(http.ErrAbortHandler)
				}
				apierror.Write(w, apierror.New(apierror.CodeInternal, "",
					apierror.WithStatus(http.StatusInternalServerError)))
			}()
			next.ServeHTTP(tw, r)
		})
	}
}

// startedWriter ricorda se la risposta è iniziata.
type startedWriter struct {
	http.ResponseWriter
	started bool
}

func (s *startedWriter) WriteHeader(code int) {
	s.started = true
	s.ResponseWriter.WriteHeader(code)
}

func (s *startedWriter) Write(b []byte) (int, error) {
	s.started = true
	return s.ResponseWriter.Write(b)
}

// Flush inoltra a un writer che supporta il flush (SSE).
func (s *startedWriter) Flush() {
	if f, ok := s.ResponseWriter.(http.Flusher); ok {
		s.started = true
		f.Flush()
	}
}

// Unwrap permette a http.ResponseController di raggiungere il writer vero.
func (s *startedWriter) Unwrap() http.ResponseWriter { return s.ResponseWriter }
