package service

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"testing"
	"time"
)

// Una richiesta in corso quando arriva l'arresto deve completare, e
// ServeHTTP deve tornare senza errore.
func TestServeHTTPDrainsInFlightRequests(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	started := make(chan struct{})
	h := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		close(started)
		time.Sleep(200 * time.Millisecond)
		_, _ = io.WriteString(w, "fatto")
	})

	ready := make(chan string, 1)
	done := make(chan error, 1)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	go func() { done <- ServeHTTP(ctx, log, "127.0.0.1:0", h, ready) }()
	addr := <-ready

	type result struct {
		body string
		err  error
	}
	resc := make(chan result, 1)
	go func() {
		resp, err := http.Get("http://" + addr + "/")
		if err != nil {
			resc <- result{err: err}
			return
		}
		defer resp.Body.Close()
		b, err := io.ReadAll(resp.Body)
		resc <- result{string(b), err}
	}()

	<-started
	cancel()

	if r := <-resc; r.err != nil || r.body != "fatto" {
		t.Fatalf("richiesta in corso: body=%q err=%v", r.body, r.err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("ServeHTTP: %v", err)
		}
	case <-time.After(ShutdownTimeout):
		t.Fatal("ServeHTTP non si è arrestato")
	}
}

func TestServeHTTPReportsListenError(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	if err := ServeHTTP(context.Background(), log, "indirizzo-non-valido", http.NotFoundHandler(), nil); err == nil {
		t.Fatal("atteso errore per indirizzo non valido")
	}
}
