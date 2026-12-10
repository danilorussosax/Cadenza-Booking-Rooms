package outbox

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/config"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// Mittente predefinito della 1.x ("Cadenza <noreply@cadenza.local>").
const (
	defaultFromName    = "Cadenza"
	defaultFromAddress = "noreply@cadenza.local"
)

// settingsResult è l'esito di resolveSMTP.
type settingsResult struct {
	cfg *SMTPConfig // nil = SMTP non configurato: la coda resta in attesa
	// source dice da dove viene la configurazione: "mail_settings", "env" o "".
	source string
	// badPassword segnala una password cifrata non decifrabile (chiave
	// diversa da quella della 1.x?): si prosegue senza password, come la 1.x.
	badPassword bool
}

// resolveSMTP è readConfig di services/emailService.js: mail_settings (riga 1)
// se abilitata e con un host; altrimenti il ripiego SMTP_* se c'è un host;
// altrimenti nessun invio.
func resolveSMTP(ctx context.Context, q *tenantdb.Queries, key []byte, env *config.SMTPEnv) (settingsResult, error) {
	row, err := q.OutboxMailSettings(ctx)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		// nessuna riga: si passa al ripiego
	case err != nil:
		// La 1.x tratta l'errore come «nessuna riga» e ricade sull'ambiente;
		// qui si salta il giro: con il database irraggiungibile neppure il
		// prelievo riuscirebbe, e si eviterebbe di inviare con il server
		// sbagliato.
		return settingsResult{}, fmt.Errorf("lettura di mail_settings: %w", err)
	default:
		if deref(row.IsEnabled) && deref(row.Host) != "" {
			return fromSettings(row, key), nil
		}
	}
	if env != nil && env.Host != "" {
		return settingsResult{source: "env", cfg: &SMTPConfig{
			Host:        env.Host,
			Port:        env.Port,
			Secure:      env.Secure,
			User:        env.User,
			Password:    env.Password,
			FromName:    env.FromName,
			FromAddress: env.FromAddress,
		}}, nil
	}
	return settingsResult{}, nil
}

func fromSettings(row tenantdb.OutboxMailSettingsRow, key []byte) settingsResult {
	res := settingsResult{source: "mail_settings"}
	c := &SMTPConfig{
		Host:    deref(row.Host),
		Port:    587, // row.port || 587
		Secure:  deref(row.Secure),
		User:    deref(row.Username),
		ReplyTo: deref(row.ReplyTo),
	}
	if p := deref(row.Port); p != 0 {
		c.Port = int(p)
	}
	if enc := deref(row.PasswordEncrypted); enc != "" {
		if plain, ok := Decrypt(enc, key); ok {
			c.Password = plain
		} else {
			res.badPassword = true
		}
	}
	// fromAddr = fromAddress || username; from = fromName ? "Nome <addr>" : addr;
	// senza indirizzo, il mittente predefinito.
	addr := deref(row.FromAddress)
	if addr == "" {
		addr = c.User
	}
	if addr != "" {
		c.FromAddress = addr
		c.FromName = deref(row.FromName)
		if c.FromName == "" {
			// fromAddress può già essere "Nome <indirizzo>", come accetta nodemailer.
			if a, err := config.ParseMailFrom(addr); err == nil {
				c.FromName, c.FromAddress = a.Name, a.Address
			}
		}
	} else {
		c.FromName, c.FromAddress = defaultFromName, defaultFromAddress
	}
	c.FromAddress = strings.TrimSpace(c.FromAddress)
	res.cfg = c
	return res
}

func deref[T any](p *T) T {
	var zero T
	if p == nil {
		return zero
	}
	return *p
}
