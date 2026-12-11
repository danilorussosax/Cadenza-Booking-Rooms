package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// execRole sostituisce il processo con il binario del ruolo
// (cadenza-<ruolo>, nella stessa cartella di cadenza), così Docker gli
// manda direttamente i segnali (SIGTERM per l'arresto ordinato).
func execRole(role string, args []string) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	if real, err := filepath.EvalSymlinks(self); err == nil {
		self = real
	}
	bin := filepath.Join(filepath.Dir(self), "cadenza-"+role)
	if _, err := os.Stat(bin); err != nil {
		return fmt.Errorf("%s non trovato accanto a cadenza: %w", filepath.Base(bin), err)
	}
	return syscall.Exec(bin, append([]string{bin}, args...), os.Environ())
}

// runHealthcheck interroga /api/health del core sulla porta di CORE_ADDR
// (default 3100): l'immagine non contiene curl né wget.
func runHealthcheck(ctx context.Context, getenv func(string) string) error {
	addr := getenv("CORE_ADDR")
	if addr == "" {
		addr = ":3100"
	}
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("CORE_ADDR %q non valido", addr)
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://127.0.0.1:"+port+"/api/health", nil)
	if err != nil {
		return err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return errors.New("stato " + res.Status)
	}
	return nil
}
