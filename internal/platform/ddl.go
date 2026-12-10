package platform

import (
	"encoding/hex"
	"fmt"
	"strings"
	"uuid"

	"github.com/jackc/pgx/v5"
)

// DDLNames sono i nomi PostgreSQL del database e del ruolo di un tenant.
//
// Si derivano SOLO dall'UUID dell'istituto: lo slug è scelto da una persona e
// non entra mai in un'istruzione DDL. Il risultato contiene solo [a-z0-9_],
// resta sotto il limite di 63 byte degli identificatori e, per scrupolo, si
// usa comunque quotato (QuotedDatabase, QuotedRole) nelle istruzioni.
type DDLNames struct {
	// Database: cadenza_<32 cifre esadecimali>, 40 caratteri.
	Database string
	// Role: cadenza_<32 cifre esadecimali>_app, 44 caratteri.
	Role string
}

// Prefisso comune ai nomi DDL dei tenant.
const ddlPrefix = "cadenza_"

// DDLNamesFor ricava i nomi DDL da un UUID. Rifiuta l'UUID nullo e quello
// massimo, che non sono mai id validi di un istituto.
func DDLNamesFor(id uuid.UUID) (DDLNames, error) {
	if id == uuid.Nil() || id == uuid.Max() {
		return DDLNames{}, fmt.Errorf("%w: UUID %s non utilizzabile per i nomi DDL", ErrInvalidInput, id)
	}
	h := hex.EncodeToString(id[:]) // sempre 32 caratteri [0-9a-f]
	return DDLNames{Database: ddlPrefix + h, Role: ddlPrefix + h + "_app"}, nil
}

// ParseDDLNames è come DDLNamesFor ma parte da una stringa (es. un argomento
// da riga di comando). Accetta le forme di uuid.Parse; qualsiasi altro testo
// viene rifiutato, quindi nessun input ostile arriva al DDL.
func ParseDDLNames(s string) (DDLNames, error) {
	id, err := uuid.Parse(strings.TrimSpace(s))
	if err != nil {
		return DDLNames{}, fmt.Errorf("%w: UUID %q", ErrInvalidInput, s)
	}
	return DDLNamesFor(id)
}

// QuotedDatabase restituisce il nome del database quotato per il DDL.
func (n DDLNames) QuotedDatabase() string { return pgx.Identifier{n.Database}.Sanitize() }

// QuotedRole restituisce il nome del ruolo quotato per il DDL.
func (n DDLNames) QuotedRole() string { return pgx.Identifier{n.Role}.Sanitize() }
