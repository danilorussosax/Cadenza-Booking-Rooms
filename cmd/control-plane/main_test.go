package main

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/provisioning/provisioningtest"
)

// Avvio completo del processo: configurazione, migrazioni del registro,
// server in ascolto con token, chiusura ordinata.
func TestIntegrazioneAvvioControlPlane(t *testing.T) {
	env := provisioningtest.New(t)
	template, err := provisioningtest.TemplateFrom(env.DSN)
	if err != nil {
		t.Fatal(err)
	}
	vars := map[string]string{
		"CONTROL_PLANE_TOKEN":   strings.Repeat("k", 40),
		"PLATFORM_DATABASE_URL": strings.Replace(template, "{db}", env.Registry.Config().ConnConfig.Database, 1),
		"TENANT_DSN_TEMPLATE":   template,
		"CONTROL_PLANE_ADDR":    "127.0.0.1:0",
		"TENANT_BASE_DOMAIN":    "cadenza.test",
	}
	ctx, cancel := context.WithCancel(t.Context())
	ready := make(chan string, 1)
	done := make(chan error, 1)
	go func() {
		done <- run(ctx, slog.New(slog.DiscardHandler), func(k string) string { return vars[k] }, ready)
	}()

	var addr string
	select {
	case addr = <-ready:
	case err := <-done:
		t.Fatalf("avvio fallito: %v", err)
	case <-time.After(20 * time.Second):
		t.Fatal("avvio troppo lento")
	}
	get := func(path, tok string) int {
		req, _ := http.NewRequestWithContext(t.Context(), "GET", "http://"+addr+path, nil)
		if tok != "" {
			req.Header.Set("Authorization", "Bearer "+tok)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		return res.StatusCode
	}
	if c := get("/api/health", ""); c != 200 {
		t.Fatalf("health %d", c)
	}
	if c := get("/api/control/institutes", "sbagliato"); c != 401 {
		t.Fatalf("token errato %d", c)
	}
	if c := get("/api/control/institutes", vars["CONTROL_PLANE_TOKEN"]); c != 200 {
		t.Fatalf("elenco %d", c)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("chiusura: %v", err)
	}
}

func TestAvvioSenzaToken(t *testing.T) {
	err := run(t.Context(), slog.New(slog.DiscardHandler), func(string) string { return "" }, nil)
	if err == nil || !strings.Contains(err.Error(), "CONTROL_PLANE_TOKEN") {
		t.Fatalf("errore atteso sul token: %v", err)
	}
}
