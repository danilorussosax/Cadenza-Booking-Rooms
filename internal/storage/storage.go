// Package storage conserva i file caricati dagli utenti (foto del profilo,
// delle aule e degli strumenti, locandine dei concerti, loghi) in uno spazio
// separato per istituto e li serve come /storage/<nome>, lo stesso URL della
// 1.x (services/storage.js), che resta quello salvato nel database.
//
// Livelli:
//
//   - Store è l'archivio grezzo, con chiavi piatte dentro lo spazio di un
//     istituto. FS (fs.go) è l'implementazione predefinita su filesystem,
//     <dir>/<tenant-id>/<nome>, confinata con os.Root. L'interfaccia è
//     abbastanza stretta da ammettere più avanti un archivio compatibile S3
//     (chiave "<tenant-id>/<nome>" in un bucket privato).
//   - Files (files.go) è il servizio usato dalle rotte: ricava l'istituto dal
//     contesto della richiesta (tenancy), elabora le immagini (imaging) con i
//     profili della 1.x, costruisce e interpreta gli URL /storage/<nome>.
//   - Files.Handler (serve.go) serve i file all'host dell'istituto con gli
//     header di express.static della 1.x.
//
// Nessuna rotta riceve mai un percorso dal client: i nomi li decide il
// server (prefisso-id-millisecondi.estensione) e ValidName rifiuta tutto ciò
// che non è un solo segmento di caratteri sicuri.
package storage

import (
	"context"
	"errors"
	"io"
	"strings"
	"time"
)

// URLPrefix è il prefisso degli URL dei file gestiti, come nella 1.x.
const URLPrefix = "/storage/"

// Errori dell'archivio.
var (
	// ErrNotFound: il file non esiste nello spazio dell'istituto.
	ErrNotFound = errors.New("storage: file inesistente")
	// ErrInvalidName: nome di file o di istituto non ammesso (separatori,
	// "..", file nascosti, caratteri fuori da [A-Za-z0-9._-]).
	ErrInvalidName = errors.New("storage: nome non valido")
	// ErrNoTenant: nel contesto non c'è l'istituto della richiesta (errore
	// di composizione: le rotte vanno montate dietro tenancy.Resolve).
	ErrNoTenant = errors.New("storage: nessun istituto nel contesto")
)

// Store è l'archivio dei file, diviso per istituto. tenant è l'ID canonico
// dell'istituto (UUID in minuscolo), name un solo segmento (ValidName).
// Le implementazioni sono sicure per l'uso concorrente.
type Store interface {
	// Put scrive (o sostituisce) il file per intero: chi legge vede il file
	// vecchio o quello nuovo, mai uno a metà.
	Put(ctx context.Context, tenant, name string, data []byte) error
	// Open apre il file in lettura; il chiamante chiude Object.Body.
	// Un file inesistente dà ErrNotFound.
	Open(ctx context.Context, tenant, name string) (*Object, error)
	// Delete rimuove il file; un file inesistente dà ErrNotFound.
	Delete(ctx context.Context, tenant, name string) error
}

// Object è un file aperto.
type Object struct {
	// Body è il contenuto. Se implementa io.Seeker, il servizio HTTP
	// risponde anche alle richieste Range.
	Body    io.ReadCloser
	Size    int64
	ModTime time.Time
}

// ValidName dice se name è un nome di file ammesso: un solo segmento che
// comincia con una lettera o una cifra, poi lettere, cifre, '.', '_' o '-',
// al massimo 200 caratteri. È più stretto di resolveStoredPath della 1.x
// (che accetta qualunque basename) ma copre tutti i nomi che la 1.x genera.
func ValidName(name string) bool {
	if name == "" || len(name) > 200 || !alnum(name[0]) {
		return false
	}
	for i := 1; i < len(name); i++ {
		c := name[i]
		if !alnum(c) && c != '.' && c != '_' && c != '-' {
			return false
		}
	}
	return true
}

func alnum(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
}

// validTenant dice se tenant è un UUID canonico in minuscolo (la forma di
// tenancy.Tenant.ID): diventa il nome della cartella o il prefisso della
// chiave, quindi non deve poter contenere altro.
func validTenant(tenant string) bool {
	if len(tenant) != 36 {
		return false
	}
	for i := 0; i < len(tenant); i++ {
		c := tenant[i]
		switch i {
		case 8, 13, 18, 23:
			if c != '-' {
				return false
			}
		default:
			if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
				return false
			}
		}
	}
	return true
}

// NameFromURL è resolveStoredPath della 1.x: il nome del file di un URL
// gestito ("/storage/<nome>", un solo segmento valido); false per ogni altro
// URL (esterno, vuoto, data URL, percorsi annidati).
func NameFromURL(url string) (string, bool) {
	name, ok := strings.CutPrefix(url, URLPrefix)
	if !ok || !ValidName(name) {
		return "", false
	}
	return name, true
}

// URLFor è l'URL pubblico del file name.
func URLFor(name string) string { return URLPrefix + name }
