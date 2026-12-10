// Package service raccoglie il ciclo di vita comune ai processi di Cadenza 2.0
// (core, worker, processor, gateway, control-plane): logger strutturato,
// arresto ordinato su SIGINT/SIGTERM e server HTTP con shutdown graduale.
//
// Ogni cmd/<ruolo>/main.go chiama Run con il proprio nome e la propria logica:
// la configurazione d'istituto non vive mai qui, ma nel contesto per richiesta
// (vedi internal/tenancy).
package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

// ShutdownTimeout è il tempo concesso alle richieste in corso prima di chiudere.
const ShutdownTimeout = 15 * time.Second

// Main avvia un processo: crea il logger, intercetta i segnali di arresto ed
// esegue run. Esce con codice 1 se run restituisce un errore.
func Main(name string, run func(ctx context.Context, log *slog.Logger) error) {
	log := NewLogger(name)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	log.Info("avvio")
	if err := run(ctx, log); err != nil {
		log.Error("arresto per errore", "err", err)
		stop()
		os.Exit(1)
	}
	log.Info("arrestato")
}

// NewLogger restituisce un logger JSON su stdout con il ruolo del processo.
// LOG_LEVEL accetta debug, info, warn, error (default info).
func NewLogger(name string) *slog.Logger {
	level := slog.LevelInfo
	if v := os.Getenv("LOG_LEVEL"); v != "" {
		_ = level.UnmarshalText([]byte(v))
	}
	h := slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: level})
	return slog.New(h).With("service", name)
}

// Addr legge l'indirizzo di ascolto dalla variabile env indicata, con default.
func Addr(envKey, fallback string) string {
	if v := os.Getenv(envKey); v != "" {
		return v
	}
	return fallback
}

// ServeHTTP ascolta su addr finché ctx non viene annullato, poi chiude in modo
// ordinato. ready, se non nil, riceve l'indirizzo effettivo appena in ascolto
// (utile con ":0" nei test).
func ServeHTTP(ctx context.Context, log *slog.Logger, addr string, h http.Handler, ready chan<- string) error {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("ascolto su %s: %w", addr, err)
	}
	srv := &http.Server{
		Handler:           h,
		ReadHeaderTimeout: 10 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return ctx },
		ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelWarn),
	}
	log.Info("in ascolto", "addr", ln.Addr().String())
	if ready != nil {
		ready <- ln.Addr().String()
	}

	errc := make(chan error, 1)
	go func() { errc <- srv.Serve(ln) }()

	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}

	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), ShutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("shutdown: %w", err)
	}
	if err := <-errc; err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
