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

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/storage"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/version"
)

// Nomi delle voci dell'archivio, come le scrive tar -C staging . nella 1.x.
const (
	entrySQL      = "database.sql"
	entryManifest = "manifest.json"
	entryUploads  = "uploads"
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
	// Uploads riassume i file caricati sotto uploads/ (nil se l'archivio
	// non li contiene, o è della 1.x, che non li conta).
	Uploads *UploadsStats `json:"uploads,omitempty"`
}

// UploadsStats sono conteggio e dimensione totale dei file caricati.
type UploadsStats struct {
	Files int   `json:"files"`
	Bytes int64 `json:"bytes"`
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

// writeArchive scrive in dst il tar.gz con il dump (sqlPath), i file
// caricati dell'istituto (uploads, se non nil) e il manifest, che riporta
// conteggio e dimensione dei file effettivamente scritti.
func writeArchive(dst string, m Manifest, sqlPath string, uploads *uploadsSource) error {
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
	if uploads != nil {
		st, err := uploads.write(tw, now)
		if err != nil {
			return fmt.Errorf("file caricati: %w", err)
		}
		m.Uploads = &st
		m.Contents = []string{"db", "uploads", "manifest"}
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
	// HasUploads: l'archivio contiene la cartella uploads/ (i file caricati
	// dell'istituto, 2.0 o 1.x).
	HasUploads bool
	// Uploads sono i file ripristinabili: file regolari direttamente in
	// uploads/ con un nome ammesso da storage.ValidName (lo storage è
	// piatto, nella 1.x come nella 2.0).
	Uploads UploadsStats
	// UploadsSkipped sono le altre voci di uploads/ (sottocartelle, nomi non
	// ammessi), che non si ripristinano; i file nascosti (.gitkeep) non
	// contano.
	UploadsSkipped int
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
// analizza il dump (ScanSQL). I file caricati (uploads/) si contano ma non
// si estraggono: li estrae ExtractUploads.
func Extract(archivePath, stagingDir string) (Extracted, error) {
	return extract(archivePath, stagingDir, "")
}

// ExtractUploads è Extract che estrae anche, in dst (cartella esistente e
// vuota), i file ripristinabili di uploads/. Il nome di destinazione è il
// nome della voce solo se storage.ValidName lo ammette: un solo segmento,
// nessun separatore né punto iniziale.
func ExtractUploads(archivePath, stagingDir, dst string) (Extracted, error) {
	if dst == "" {
		return Extracted{}, errors.New("backup: cartella di destinazione dei file caricati non indicata")
	}
	return extract(archivePath, stagingDir, dst)
}

func extract(archivePath, stagingDir, uploadsDst string) (Extracted, error) {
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
	seen := map[string]struct{}{} // file caricati già visti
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
			// Le sottocartelle di uploads/ non si ripristinano; si contano
			// i file che contengono, non le cartelle.
			if name == entryUploads || strings.HasPrefix(name, entryUploads+"/") {
				out.HasUploads = true
			}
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
			n, err := writeNew(out.SQLPath, tr, 0o600)
			if err != nil {
				return out, fmt.Errorf("%w: dump illeggibile", ErrBadManifest)
			}
			out.SQLSize = n
		case strings.HasPrefix(name, entryUploads+"/"):
			out.HasUploads = true
			file := strings.TrimPrefix(name, entryUploads+"/")
			if strings.Contains(file, "/") || !storage.ValidName(file) {
				out.UploadsSkipped += countSkipped(path.Base(file))
				continue
			}
			// Una voce ripetuta è un errore, non una sostituzione.
			if _, dup := seen[file]; dup {
				return out, fmt.Errorf("%w: file caricato duplicato (%s)", ErrBadManifest, file)
			}
			seen[file] = struct{}{}
			out.Uploads.Files++
			out.Uploads.Bytes += h.Size
			if uploadsDst == "" {
				continue
			}
			if _, err := writeNew(filepath.Join(uploadsDst, file), tr, uploadFilePerm); err != nil {
				return out, fmt.Errorf("file caricato %s: %w", file, err)
			}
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

// countSkipped vale 1 per una voce scartata, 0 per i file nascosti
// (.gitkeep della 1.x, temporanei), che non si segnalano.
func countSkipped(base string) int {
	if strings.HasPrefix(base, ".") {
		return 0
	}
	return 1
}

// writeNew crea p (che non deve esistere) con il contenuto di r.
func writeNew(p string, r io.Reader, perm os.FileMode) (int64, error) {
	dst, err := os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, perm)
	if err != nil {
		return 0, err
	}
	n, err := io.Copy(dst, r)
	if cerr := dst.Close(); err == nil {
		err = cerr
	}
	return n, err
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
