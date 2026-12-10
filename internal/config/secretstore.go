package config

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
)

// SecretStore risolve il riferimento al segreto di un istituto
// (institutes.db_secret_ref nel registro) nella DSN del suo database.
//
// La DSN contiene credenziali: chi la riceve non deve mai registrarla nei log
// né metterla in un errore. Le implementazioni devono essere sicure per l'uso
// concorrente.
type SecretStore interface {
	// TenantDSN restituisce la DSN del database dbName (cadenza_<hex>) a
	// partire dal riferimento ref. Un riferimento vuoto, di un altro archivio
	// o che non corrisponde a dbName è un errore: nessun ripiego.
	TenantDSN(ctx context.Context, ref, dbName string) (string, error)
}

// SecretStoreDSNTemplate è l'archivio provvisorio basato su un modello di DSN.
const SecretStoreDSNTemplate = "dsn-template"

// dsnTemplatePrefix è il prefisso dei riferimenti gestiti da DSNTemplateStore.
const dsnTemplatePrefix = SecretStoreDSNTemplate + ":"

// Errori dell'archivio dei segreti.
var (
	// ErrSecretRef: riferimento assente, malformato o di un altro archivio.
	ErrSecretRef = errors.New("config: riferimento al segreto DB non valido")
)

// dbNameRe è il formato dei nomi dei database dei tenant (platform.DDLNamesFor):
// solo [a-z0-9_], quindi sicuro dentro una DSN in qualunque forma.
var dbNameRe = regexp.MustCompile(`^cadenza_[0-9a-f]{32}$`)

// sampleDBName serve a validare il modello all'avvio.
const sampleDBName = "cadenza_00000000000000000000000000000001"

// DSNTemplateRef restituisce il riferimento da salvare in db_secret_ref per
// un istituto servito da DSNTemplateStore.
func DSNTemplateRef(dbName string) string { return dsnTemplatePrefix + dbName }

// DSNTemplateStore è un SecretStore PROVVISORIO, adatto solo a sviluppo e
// pilota: tutti gli istituti condividono le credenziali scritte nel modello
// (TENANT_DSN_TEMPLATE) e cambia solo il nome del database, che sostituisce
// il segnaposto {db}. Non dà isolamento tra istituti a livello di ruolo
// PostgreSQL: va sostituito da un archivio con un ruolo per istituto (il passo
// create_role del provisioning) prima di servire più istituti in produzione.
//
// Accetta solo riferimenti della forma "dsn-template:<db_name>" in cui
// <db_name> coincide con il database dell'istituto.
type DSNTemplateStore struct {
	template string
}

var _ SecretStore = (*DSNTemplateStore)(nil)

// NewDSNTemplateStore costruisce l'archivio dal modello, già validato con
// ValidateDSNTemplate (lo rifà comunque).
func NewDSNTemplateStore(template string) (*DSNTemplateStore, error) {
	if err := ValidateDSNTemplate(template); err != nil {
		return nil, err
	}
	return &DSNTemplateStore{template: template}, nil
}

// TenantDSN implementa SecretStore.
func (s *DSNTemplateStore) TenantDSN(ctx context.Context, ref, dbName string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if !dbNameRe.MatchString(dbName) {
		return "", fmt.Errorf("%w: nome database %q non conforme", ErrSecretRef, dbName)
	}
	got, ok := strings.CutPrefix(ref, dsnTemplatePrefix)
	switch {
	case ref == "":
		return "", fmt.Errorf("%w: assente per %s", ErrSecretRef, dbName)
	case !ok:
		// Un riferimento di un altro archivio non si risolve con il modello:
		// sarebbe un ripiego silenzioso su credenziali sbagliate.
		return "", fmt.Errorf("%w: archivio diverso da %s per %s", ErrSecretRef, SecretStoreDSNTemplate, dbName)
	case got != dbName:
		return "", fmt.Errorf("%w: il riferimento non corrisponde a %s", ErrSecretRef, dbName)
	}
	return strings.ReplaceAll(s.template, "{db}", dbName), nil
}

// ValidateDSNTemplate controlla che il modello contenga {db}, che dopo la
// sostituzione sia una DSN valida e che {db} stia nella posizione del nome del
// database. I messaggi d'errore non riportano il modello (ha la password).
func ValidateDSNTemplate(template string) error {
	if !strings.Contains(template, "{db}") {
		return errors.New("manca il segnaposto {db}")
	}
	cfg, err := pgxpool.ParseConfig(strings.ReplaceAll(template, "{db}", sampleDBName))
	if err != nil {
		return errors.New("dopo la sostituzione di {db} non è una DSN valida")
	}
	if cfg.ConnConfig.Database != sampleDBName {
		return errors.New("{db} deve essere il nome del database (es. postgres://utente@host:5432/{db})")
	}
	return nil
}
