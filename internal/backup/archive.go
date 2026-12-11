package backup

import (
	"archive/tar"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/version"
)

// Nomi delle voci dell'archivio, come le scrive tar -C staging . nella 1.x.
const (
	entrySQL      = "database.sql"
	entryManifest = "manifest.json"
)

// AppVersion è la versione scritta nel manifest dei backup della 2.0
// (internal/version, iniettata al build).
var AppVersion = version.Version

// Manifest è manifest.json.
type Manifest struct {
	Version    int      `json:"version"`
	CreatedAt  string   `json:"createdAt"`
	Dialect    string   `json:"dialect"`
	Contents   []string `json:"contents"`
	AppVersion string   `json:"appVersion,omitempty"`
	// Campi della 2.0 (assenti negli archivi della 1.x).
	TenantID  string `json:"tenantId,omitempty"`
	Generator string `json:"generator,omitempty"`
}

// Errori di un archivio non accettabile. Il codice d'errore delle API è
// quello della 1.x (BACKUP_UNSAFE_*, BACKUP_BAD_MANIFEST).
var (
	ErrUnsafeSymlink  = errors.New("Tarball contiene symlink: rifiutato per sicurezza")
	ErrUnsafeHardlink = errors.New("Tarball contiene hardlink: rifiutato per sicurezza")
	ErrUnsafePath     = errors.New("Tarball contiene un percorso non sicuro")
	ErrBadManifest    = errors.New("manifest o dump mancanti o non validi")
	ErrUnsafeSQL      = errors.New("il dump contiene comandi psql non ammessi")
	// ErrInvalidArchive: archivio illeggibile (gzip o tar rotti, formato
	// estraneo), come BACKUP_INVALID_ARCHIVE della 1.x.
	ErrInvalidArchive = errors.New("archivio non valido o illeggibile")
)

// writeArchive scrive in dst il tar.gz con manifest e dump (sqlPath).
func writeArchive(dst string, m Manifest, sqlPath string) error {
	f, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	ok := false
	defer func() {
		if !ok {
			_ = f.Close()
			_ = os.Remove(dst)
		}
	}()
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	now := time.Now()
	if err := tw.WriteHeader(&tar.Header{Typeflag: tar.TypeDir, Name: "./", Mode: 0o700, ModTime: now}); err != nil {
		return err
	}
	sf, err := os.Open(sqlPath)
	if err != nil {
		return err
	}
	defer func() { _ = sf.Close() }()
	info, err := sf.Stat()
	if err != nil {
		return err
	}
	if err := tw.WriteHeader(&tar.Header{Typeflag: tar.TypeReg, Name: "./" + entrySQL, Mode: 0o600, Size: info.Size(), ModTime: now}); err != nil {
		return err
	}
	if _, err := io.Copy(tw, sf); err != nil {
		return err
	}
	mdata, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	if err := tw.WriteHeader(&tar.Header{Typeflag: tar.TypeReg, Name: "./" + entryManifest, Mode: 0o600, Size: int64(len(mdata)), ModTime: now}); err != nil {
		return err
	}
	if _, err := tw.Write(mdata); err != nil {
		return err
	}
	if err := tw.Close(); err != nil {
		return err
	}
	if err := gz.Close(); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	ok = true
	return nil
}

// Extracted è il contenuto utile di un archivio estratto.
type Extracted struct {
	Manifest Manifest
	// SQLPath è il dump estratto; SQLSize la sua dimensione.
	SQLPath string
	SQLSize int64
	// HasUploads: l'archivio (della 1.x) contiene anche uploads/.
	HasUploads bool
	// SQL sono le informazioni lette dal dump.
	SQL SQLInfo
}

// cleanEntry normalizza il nome di una voce e controlla che resti dentro
// la cartella (validateTarball della 1.x).
func cleanEntry(name string) (string, error) {
	if strings.HasPrefix(name, "/") || strings.HasPrefix(name, "~") || strings.Contains(name, `\`) {
		return "", fmt.Errorf("%w: %s", ErrUnsafePath, name)
	}
	c := path.Clean(name)
	if c == ".." || strings.HasPrefix(c, "../") {
		return "", fmt.Errorf("%w: %s", ErrUnsafePath, name)
	}
	return c, nil
}

// Extract controlla l'intero archivio (nessun link, percorso assoluto o
// traversal, solo file e cartelle) ed estrae in stagingDir soltanto
// manifest.json e database.sql, con nomi fissi: i nomi delle voci non
// diventano mai percorsi. Legge poi il manifest (dialect postgres) e
// analizza il dump (ScanSQL). Gli upload della 1.x non si estraggono.
func Extract(archivePath, stagingDir string) (Extracted, error) {
	var out Extracted
	f, err := os.Open(archivePath)
	if err != nil {
		return out, err
	}
	defer func() { _ = f.Close() }()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return out, fmt.Errorf("%w: gzip non valido", ErrBadManifest)
	}
	tr := tar.NewReader(gz)
	var manifest []byte
	gotSQL := false
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return out, fmt.Errorf("%w: tar non valido", ErrBadManifest)
		}
		name, err := cleanEntry(h.Name)
		if err != nil {
			return out, err
		}
		switch h.Typeflag {
		case tar.TypeSymlink:
			return out, ErrUnsafeSymlink
		case tar.TypeLink:
			return out, ErrUnsafeHardlink
		case tar.TypeDir:
			continue
		case tar.TypeReg:
		default:
			return out, fmt.Errorf("%w: tipo di voce non supportato (%s)", ErrUnsafePath, name)
		}
		switch {
		case name == entryManifest:
			if manifest != nil {
				return out, fmt.Errorf("%w: manifest duplicato", ErrBadManifest)
			}
			manifest, err = io.ReadAll(io.LimitReader(tr, 1<<20))
			if err != nil {
				return out, fmt.Errorf("%w: manifest illeggibile", ErrBadManifest)
			}
		case name == entrySQL:
			if gotSQL {
				return out, fmt.Errorf("%w: dump duplicato", ErrBadManifest)
			}
			gotSQL = true
			out.SQLPath = filepath.Join(stagingDir, entrySQL)
			dst, err := os.OpenFile(out.SQLPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
			if err != nil {
				return out, err
			}
			n, err := io.Copy(dst, tr)
			if cerr := dst.Close(); err == nil {
				err = cerr
			}
			if err != nil {
				return out, fmt.Errorf("%w: dump illeggibile", ErrBadManifest)
			}
			out.SQLSize = n
		case name == "uploads" || strings.HasPrefix(name, "uploads/"):
			out.HasUploads = true
		}
	}
	if manifest == nil || !gotSQL {
		return out, fmt.Errorf("%w: l'archivio deve contenere %s e %s", ErrBadManifest, entryManifest, entrySQL)
	}
	if err := json.Unmarshal(manifest, &out.Manifest); err != nil {
		return out, fmt.Errorf("%w: manifest.json non è JSON", ErrBadManifest)
	}
	if out.Manifest.Dialect != "postgres" {
		return out, fmt.Errorf("%w: dialect %q (serve un backup PostgreSQL)", ErrBadManifest, out.Manifest.Dialect)
	}
	sf, err := os.Open(out.SQLPath)
	if err != nil {
		return out, err
	}
	defer func() { _ = sf.Close() }()
	out.SQL, err = ScanSQL(sf)
	if err != nil {
		return out, err
	}
	return out, nil
}

// SQLInfo riassume un dump in SQL semplice.
type SQLInfo struct {
	// Tables sono le tabelle create (nome senza schema, minuscolo).
	Tables map[string]bool
	// CreateTables è il numero di CREATE TABLE.
	CreateTables int
	// HasData: c'è almeno un COPY … FROM stdin o un INSERT INTO.
	HasData bool
}

func clip(s string, n int) string {
	if len(s) > n {
		return s[:n] + "…"
	}
	return s
}
