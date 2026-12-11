package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"strconv"
	"strings"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/authapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/config"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/selfhost"
)

// runSetup esegue «cadenza setup».
//
// Dati dell'istituto e dell'amministratore dalle variabili d'ambiente
// (INSTITUTE_NAME, INSTITUTE_TIMEZONE, ADMIN_EMAIL, ADMIN_PASSWORD,
// ADMIN_FIRST_NAME, ADMIN_LAST_NAME, SETUP_DEFAULT_DATA) o dalle opzioni;
// quelli che mancano si chiedono al terminale, se c'è (docker compose run
// --rm setup). La password non si scrive mai a video.
func runSetup(ctx context.Context, args []string, getenv func(string) string, in io.Reader, out io.Writer, log *slog.Logger) error {
	fs := flag.NewFlagSet("setup", flag.ContinueOnError)
	fs.SetOutput(out)
	name := fs.String("nome", getenv("INSTITUTE_NAME"), "nome dell'istituto (INSTITUTE_NAME)")
	tz := fs.String("fuso", getenv("INSTITUTE_TIMEZONE"), "fuso orario IANA (INSTITUTE_TIMEZONE, default Europe/Rome)")
	email := fs.String("email", getenv("ADMIN_EMAIL"), "email del primo amministratore (ADMIN_EMAIL)")
	reset := fs.Bool("reimposta-password", false, "reimposta la password dell'amministratore se esiste già (ADMIN_PASSWORD)")
	adminURL := fs.String("admin-url", getenv("POSTGRES_ADMIN_URL"),
		"DSN con il diritto di CREATE DATABASE (POSTGRES_ADMIN_URL; default: PLATFORM_DATABASE_URL sul database postgres)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("argomenti inattesi: %v", fs.Args())
	}
	cfg, err := config.Load(getenv)
	if err != nil {
		return err
	}
	if cfg.Mode != config.ModeSelfHost {
		return errors.New("setup è il comando della modalità selfhost (CADENZA_MODE=selfhost); in saas gli istituti li crea il control-plane")
	}
	defaults := true
	if v := strings.TrimSpace(getenv("SETUP_DEFAULT_DATA")); v != "" {
		if defaults, err = strconv.ParseBool(v); err != nil {
			return fmt.Errorf("SETUP_DEFAULT_DATA=%q: usare true o false", v)
		}
	}
	secrets, err := config.NewDSNTemplateStore(cfg.TenantDSNTemplate)
	if err != nil {
		return err
	}

	p := prompter{in: bufio.NewReader(in), out: out, tty: isTerminal(in)}
	if *name == "" {
		*name = p.ask("Nome dell'istituto (es. Conservatorio di Musica «N. Piccinni»)")
	}
	if *email == "" {
		*email = p.ask("Email del primo amministratore")
	}
	password := getenv("ADMIN_PASSWORD")
	if password == "" && p.tty {
		password, err = p.askPassword()
		if err != nil {
			return err
		}
	}

	res, err := selfhost.Setup(ctx, selfhost.SetupOptions{
		PlatformURL:        cfg.PlatformDatabaseURL,
		AdminURL:           *adminURL,
		SelfHost:           cfg.SelfHost,
		Secrets:            secrets,
		InstituteName:      *name,
		TimeZone:           *tz,
		Admin:              selfhost.AdminAccount{Email: *email, Password: password, FirstName: getenv("ADMIN_FIRST_NAME"), LastName: getenv("ADMIN_LAST_NAME")},
		ResetAdminPassword: *reset,
		DefaultData:        defaults,
		BcryptCost:         cfg.BcryptCost,
		Log:                log,
	})
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "\nCadenza è pronto su %s\n", cfg.SelfHost.PublicURL)
	fmt.Fprintf(out, "  istituto:      %s (database %s, schema %d)\n", res.InstituteID, res.DBName, res.SchemaVersion)
	switch {
	case res.AdminCreated:
		fmt.Fprintf(out, "  amministratore: %s (creato)\n", *email)
	case res.AdminReset:
		fmt.Fprintf(out, "  amministratore: %s (password reimpostata)\n", *email)
	default:
		fmt.Fprintf(out, "  amministratore: %s (già presente, non modificato)\n", *email)
	}
	if res.AdminCreated {
		fmt.Fprintln(out, "  Al primo accesso l'amministratore deve attivare l'autenticazione a due fattori.")
	}
	return nil
}

// prompter chiede i dati mancanti al terminale.
type prompter struct {
	in  *bufio.Reader
	out io.Writer
	tty bool
}

func (p prompter) ask(label string) string {
	if !p.tty {
		return ""
	}
	fmt.Fprintf(p.out, "%s: ", label)
	s, _ := p.in.ReadString('\n')
	return strings.TrimSpace(s)
}

// askPassword chiede la password due volte senza eco (stty -echo).
func (p prompter) askPassword() (string, error) {
	fmt.Fprintln(p.out, "Password dell'amministratore: "+authapi.PasswordPolicy+".")
	for range 3 {
		a := p.readHidden("Password: ")
		if !authapi.ValidPassword(a) {
			fmt.Fprintln(p.out, "La password non rispetta la regola, riprova.")
			continue
		}
		if b := p.readHidden("Ripeti la password: "); a != b {
			fmt.Fprintln(p.out, "Le due password non coincidono, riprova.")
			continue
		}
		return a, nil
	}
	return "", errors.New("password non impostata")
}

func (p prompter) readHidden(label string) string {
	fmt.Fprint(p.out, label)
	echoOff := exec.Command("stty", "-echo")
	echoOff.Stdin = os.Stdin
	hidden := echoOff.Run() == nil
	s, _ := p.in.ReadString('\n')
	if hidden {
		on := exec.Command("stty", "echo")
		on.Stdin = os.Stdin
		_ = on.Run()
		fmt.Fprintln(p.out)
	}
	return strings.TrimRight(s, "\r\n")
}

// isTerminal dice se r è un terminale interattivo.
func isTerminal(r io.Reader) bool {
	f, ok := r.(*os.File)
	if !ok {
		return false
	}
	info, err := f.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}
