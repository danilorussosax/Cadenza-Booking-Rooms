package backup

import (
	"archive/tar"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/storage"
)

// File caricati nei backup: la cartella dell'istituto dello storage su
// filesystem (storage.FS, <UPLOADS_DIR>/<id istituto>/, senza
// sottocartelle) finisce nell'archivio sotto uploads/<nome>, come la 1.x
// (tar della cartella uploads/), quindi un backup della 2.0 resta leggibile
// anche dagli strumenti della 1.x.

// Permessi dei file e della cartella ripristinati: quelli di storage.FS.
const (
	uploadDirPerm  = 0o755
	uploadFilePerm = 0o644
)

// uploadsSource legge i file caricati di un istituto per l'archivio.
type uploadsSource struct {
	// dir è <UPLOADS_DIR>/<id istituto>; può non esistere (nessun file).
	dir string
}

// write aggiunge a tw la cartella uploads/ e i file dell'istituto.
//
// Coerenza: storage.FS non modifica mai un file sul posto (Put scrive un
// temporaneo e lo rinomina, Delete lo rimuove), quindi un file aperto
// resta quello letto anche se nel frattempo viene sostituito o cancellato.
// La dimensione è quella del file aperto (fstat) e si copiano esattamente
// quei byte. Un file sparito fra l'elenco e l'apertura si salta: è stato
// cancellato durante il backup, come se il backup fosse partito un attimo
// dopo. Un file troncato sul posto da altri (fuori da Cadenza) fa fallire
// il backup invece di produrre un archivio incoerente. I temporanei di Put
// (.tmp-*) e ogni nome non ammesso da storage.ValidName non si copiano.
//
// Il dump del database precede la copia dei file: una foto sostituita fra
// i due momenti può mancare (riferimento a un file già cancellato) o
// essere in più (file non ancora referenziato); lo stesso limite della
// 1.x, che copiava uploads/ dopo pg_dump.
func (u *uploadsSource) write(tw *tar.Writer, now time.Time) (UploadsStats, error) {
	var st UploadsStats
	if err := tw.WriteHeader(&tar.Header{Typeflag: tar.TypeDir, Name: "./" + entryUploads + "/", Mode: 0o700, ModTime: now}); err != nil {
		return st, err
	}
	root, err := os.OpenRoot(u.dir)
	if errors.Is(err, fs.ErrNotExist) {
		return st, nil // istituto senza file caricati
	}
	if err != nil {
		return st, err
	}
	defer func() { _ = root.Close() }()
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return st, err
	}
	for _, e := range entries {
		name := e.Name()
		if !e.Type().IsRegular() || !storage.ValidName(name) {
			continue
		}
		n, err := copyUpload(tw, root, name)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return st, fmt.Errorf("%s: %w", name, err)
		}
		st.Files++
		st.Bytes += n
	}
	return st, nil
}

// copyUpload scrive in tw il file name della radice root.
func copyUpload(tw *tar.Writer, root *os.Root, name string) (int64, error) {
	f, err := root.Open(name)
	if err != nil {
		return 0, err
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return 0, err
	}
	if !info.Mode().IsRegular() {
		return 0, fs.ErrNotExist // sostituito da qualcos'altro: si salta
	}
	h := &tar.Header{
		Typeflag: tar.TypeReg, Name: "./" + entryUploads + "/" + name,
		Mode: 0o600, Size: info.Size(), ModTime: info.ModTime(),
	}
	if err := tw.WriteHeader(h); err != nil {
		return 0, err
	}
	n, err := io.CopyN(tw, f, info.Size())
	if err != nil {
		return n, fmt.Errorf("file cambiato durante la copia: %w", err)
	}
	return n, nil
}

// uploadsDir è la cartella dei file caricati dell'istituto ("" se lo
// storage non è configurato).
func (s *Service) uploadsDir(t Tenant) string {
	if s.Config.UploadsDir == "" {
		return ""
	}
	return filepath.Join(s.Config.UploadsDir, TenantID(t.ID))
}

// uploadsStage è una cartella di ripristino dei file caricati, accanto a
// quella dell'istituto (stesso filesystem: la sostituzione è un rename).
type uploadsStage struct {
	// Dir è la cartella temporanea con i file estratti.
	Dir string
	// target è la cartella dell'istituto.
	target string
}

// newUploadsStage crea la cartella temporanea per l'istituto t, nascosta
// (il punto iniziale non è un id di istituto: storage.FS non la vede).
func (s *Service) newUploadsStage(t Tenant) (*uploadsStage, error) {
	base := s.Config.UploadsDir
	if err := os.MkdirAll(base, uploadDirPerm); err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp(base, ".ripristino-"+TenantID(t.ID)+"-")
	if err != nil {
		return nil, err
	}
	return &uploadsStage{Dir: dir, target: s.uploadsDir(t)}, nil
}

// discard rimuove la cartella temporanea (se non è già stata usata).
func (u *uploadsStage) discard() {
	if u != nil && u.Dir != "" {
		_ = os.RemoveAll(u.Dir)
	}
}

// swap sostituisce la cartella dell'istituto con quella temporanea: la
// cartella attuale (se c'è) si sposta da parte con un rename, la nuova
// prende il suo nome con un secondo rename, poi la vecchia si cancella. Un
// errore nel secondo rename rimette a posto la vecchia. I file precedenti
// restano nello snapshot pre-ripristino (archivio con uploads/), se fatto.
// leftover è la vecchia cartella se non si è potuta cancellare (il
// ripristino è comunque riuscito).
func (u *uploadsStage) swap() (leftover string, err error) {
	if err := os.Chmod(u.Dir, uploadDirPerm); err != nil {
		return "", err
	}
	var rnd [6]byte
	_, _ = rand.Read(rnd[:])
	old := filepath.Join(filepath.Dir(u.target), ".precedente-"+filepath.Base(u.target)+"-"+hex.EncodeToString(rnd[:]))
	moved := false
	// Lstat: se la cartella fosse un link, si sposta il link, non la
	// cartella a cui punta.
	if _, err := os.Lstat(u.target); err == nil {
		if err := os.Rename(u.target, old); err != nil {
			return "", err
		}
		moved = true
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	if err := os.Rename(u.Dir, u.target); err != nil {
		if moved {
			_ = os.Rename(old, u.target)
		}
		return "", err
	}
	u.Dir = ""
	if moved {
		if err := os.RemoveAll(old); err != nil {
			return old, nil
		}
	}
	return "", nil
}
