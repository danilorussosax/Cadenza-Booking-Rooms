// Comando cadenza: punto d'ingresso dell'installazione self-hosted
// (immagine Docker, deploy/selfhost). Un solo eseguibile per l'amministratore
// del server; i processi di lunga durata restano i binari dei ruoli, che
// cadenza avvia al proprio posto (exec) con lo stesso ambiente:
//
//	cadenza core                  API e interfaccia web (cadenza-core)
//	cadenza worker                mail, job periodici, backup (cadenza-worker)
//	cadenza processor             export Excel pianificato (cadenza-processor, facoltativo)
//	cadenza setup [opzioni]       crea registro, database, istituto e primo amministratore
//	cadenza import-1x <backup.tar.gz> [-uploads <cartella>]
//	                              importa un backup della 1.x nell'istituto
//	cadenza restore <backup>      ripristina un backup (nome nella cartella dei backup o percorso)
//	cadenza healthcheck           sonda /api/health del core (HEALTHCHECK di Docker)
//	cadenza version               versione e commit
//
// Perché sottocomandi di un binario nuovo e non dei ruoli esistenti: core e
// worker sono gli stessi della modalità saas e non cambiano; setup e
// import-1x sono operazioni una tantum dell'amministratore, con il proprio
// ciclo di vita (escono a lavoro finito) e messaggi per una persona, non per
// i log.
//
// La configurazione è quella del core (internal/config) con
// CADENZA_MODE=selfhost: PUBLIC_URL, PLATFORM_DATABASE_URL, JWT_SECRET, …;
// setup e import-1x rifiutano la modalità saas (lì istituti e database li
// gestisce il control-plane).
package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/version"
)

const usage = `uso: cadenza <comando> [opzioni]

comandi:
  core           avvia API e interfaccia web
  worker         avvia mail, job periodici e backup
  processor      avvia l'export Excel pianificato (facoltativo)
  setup          crea o aggiorna registro, istituto e primo amministratore (idempotente)
  import-1x      importa un backup della 1.x: cadenza import-1x <backup.tar.gz> [-uploads <cartella>]
  restore        ripristina un backup: cadenza restore <backup-AAAA-MM-GG-HHmm.tar.gz>
  healthcheck    controlla /api/health del core in esecuzione
  version        mostra la versione

Configurazione dalle variabili d'ambiente: vedi deploy/selfhost/.env.example.`

func main() {
	args := os.Args[1:]
	if len(args) == 0 {
		args = []string{"core"}
	}
	switch args[0] {
	case "core", "worker", "processor":
		// Non ritorna se exec riesce.
		err := execRole(args[0], args[1:])
		fmt.Fprintln(os.Stderr, "cadenza:", err)
		os.Exit(1)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := run(ctx, args, os.Getenv, os.Stdin, os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}

// run esegue i comandi che terminano e restituisce il codice d'uscita.
func run(ctx context.Context, args []string, getenv func(string) string, in io.Reader, out, errOut io.Writer) int {
	log := slog.New(slog.NewTextHandler(errOut, &slog.HandlerOptions{Level: slog.LevelInfo}))
	var err error
	switch args[0] {
	case "setup":
		err = runSetup(ctx, args[1:], getenv, in, out, log)
	case "import-1x":
		err = runImport1x(ctx, args[1:], getenv, out, log, false)
	case "restore":
		err = runImport1x(ctx, args[1:], getenv, out, log, true)
	case "healthcheck":
		err = runHealthcheck(ctx, getenv)
	case "version", "-version", "--version":
		fmt.Fprintln(out, "cadenza", version.String())
	case "help", "-h", "-help", "--help":
		fmt.Fprintln(out, usage)
	default:
		err = fmt.Errorf("comando sconosciuto %q\n%s", args[0], usage)
	}
	if err != nil {
		fmt.Fprintln(errOut, "cadenza "+args[0]+":", err)
		return 1
	}
	return 0
}
