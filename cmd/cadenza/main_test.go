package main

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func runArgs(t *testing.T, env map[string]string, args ...string) (int, string, string) {
	t.Helper()
	var out, errOut bytes.Buffer
	code := run(context.Background(), args, func(k string) string { return env[k] }, strings.NewReader(""), &out, &errOut)
	return code, out.String(), errOut.String()
}

func TestComandi(t *testing.T) {
	if code, out, _ := runArgs(t, nil, "version"); code != 0 || !strings.HasPrefix(out, "cadenza 2.") {
		t.Errorf("version: %d %q", code, out)
	}
	if code, out, _ := runArgs(t, nil, "help"); code != 0 || !strings.Contains(out, "import-1x") {
		t.Errorf("help: %d %q", code, out)
	}
	if code, _, errOut := runArgs(t, nil, "boh"); code != 1 || !strings.Contains(errOut, "sconosciuto") {
		t.Errorf("comando sconosciuto: %d %q", code, errOut)
	}
}

func TestSetupRifiutaSaaS(t *testing.T) {
	env := map[string]string{
		"PLATFORM_DATABASE_URL": "postgres://u@127.0.0.1:1/p",
		"TENANT_DSN_TEMPLATE":   "postgres://u@127.0.0.1:1/{db}",
	}
	if code, _, errOut := runArgs(t, env, "setup"); code != 1 || !strings.Contains(errOut, "selfhost") {
		t.Errorf("setup in saas: %d %q", code, errOut)
	}
	if code, _, errOut := runArgs(t, env, "import-1x", "backup.tar.gz"); code != 1 || !strings.Contains(errOut, "selfhost") {
		t.Errorf("import-1x in saas: %d %q", code, errOut)
	}
	// Configurazione mancante: errore prima di qualunque connessione.
	if code, _, errOut := runArgs(t, map[string]string{"CADENZA_MODE": "selfhost"}, "setup"); code != 1 || !strings.Contains(errOut, "PUBLIC_URL") {
		t.Errorf("setup senza configurazione: %d %q", code, errOut)
	}
}

func TestImport1xArgomenti(t *testing.T) {
	for _, args := range [][]string{
		{"import-1x"},
		{"import-1x", "a.tar.gz", "b.tar.gz"},
		{"import-1x", "-uploads"},
	} {
		if code, _, _ := runArgs(t, map[string]string{"CADENZA_MODE": "selfhost"}, args...); code != 1 {
			t.Errorf("%v: codice %d", args, code)
		}
	}
}

func TestHealthcheckSenzaCore(t *testing.T) {
	if code, _, _ := runArgs(t, map[string]string{"CORE_ADDR": "127.0.0.1:1"}, "healthcheck"); code != 1 {
		t.Errorf("healthcheck senza core: %d", code)
	}
	if code, _, _ := runArgs(t, map[string]string{"CORE_ADDR": "senza-porta"}, "healthcheck"); code != 1 {
		t.Errorf("CORE_ADDR non valido: %d", code)
	}
}
