package storage

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// FS è lo Store su filesystem: un istituto ha la cartella <dir>/<tenant-id>
// e i suoi file stanno lì, senza sottocartelle. Ogni operazione passa da
// os.Root aperto sulla cartella dell'istituto: "..", percorsi assoluti e
// symlink che portano fuori (anche una cartella dell'istituto sostituita da
// un symlink verso un altro istituto) sono rifiutati dal kernel, non da un
// controllo sulle stringhe.
type FS struct {
	dir string
}

// Permessi dei file e delle cartelle creati (quelli di multer/fs della 1.x).
const (
	dirPerm  = 0o755
	filePerm = 0o644
)

// NewFS prepara l'archivio nella cartella dir (resa assoluta e creata se
// manca).
func NewFS(dir string) (*FS, error) {
	if dir == "" {
		return nil, errors.New("storage: cartella dei caricamenti non indicata")
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, fmt.Errorf("storage: cartella dei caricamenti: %w", err)
	}
	if err := os.MkdirAll(abs, dirPerm); err != nil {
		return nil, fmt.Errorf("storage: cartella dei caricamenti: %w", err)
	}
	return &FS{dir: abs}, nil
}

// Dir è la cartella radice dell'archivio.
func (s *FS) Dir() string { return s.dir }

// tenantRoot apre la cartella dell'istituto; create la crea se manca.
// Senza create una cartella assente è ErrNotFound.
func (s *FS) tenantRoot(tenant string, create bool) (*os.Root, error) {
	if !validTenant(tenant) {
		return nil, ErrInvalidName
	}
	base, err := os.OpenRoot(s.dir)
	if err != nil {
		return nil, err
	}
	defer base.Close()
	if create {
		if err := base.Mkdir(tenant, dirPerm); err != nil && !errors.Is(err, fs.ErrExist) {
			return nil, err
		}
	}
	root, err := base.OpenRoot(tenant)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrNotFound
	}
	return root, err
}

// Put scrive in un file temporaneo e lo rinomina: la sostituzione è
// atomica sullo stesso filesystem.
func (s *FS) Put(_ context.Context, tenant, name string, data []byte) error {
	if !ValidName(name) {
		return ErrInvalidName
	}
	root, err := s.tenantRoot(tenant, true)
	if err != nil {
		return err
	}
	defer root.Close()
	var rnd [8]byte
	_, _ = rand.Read(rnd[:])
	tmp := ".tmp-" + hex.EncodeToString(rnd[:]) // ValidName rifiuta i nomi con il punto iniziale
	f, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, filePerm)
	if err != nil {
		return err
	}
	_, werr := f.Write(data)
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr == nil {
		werr = root.Rename(tmp, name)
	}
	if werr != nil {
		_ = root.Remove(tmp)
	}
	return werr
}

// Open apre un file regolare dello spazio dell'istituto.
func (s *FS) Open(_ context.Context, tenant, name string) (*Object, error) {
	if !ValidName(name) {
		return nil, ErrInvalidName
	}
	root, err := s.tenantRoot(tenant, false)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	f, err := root.Open(name)
	if err != nil {
		return nil, notFound(err)
	}
	st, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	if !st.Mode().IsRegular() {
		_ = f.Close()
		return nil, ErrNotFound
	}
	return &Object{Body: f, Size: st.Size(), ModTime: st.ModTime()}, nil
}

// Delete rimuove un file dello spazio dell'istituto.
func (s *FS) Delete(_ context.Context, tenant, name string) error {
	if !ValidName(name) {
		return ErrInvalidName
	}
	root, err := s.tenantRoot(tenant, false)
	if err != nil {
		return err
	}
	defer root.Close()
	return notFound(root.Remove(name))
}

// notFound traduce "non esiste" in ErrNotFound. Anche un symlink che esce
// dalla cartella dell'istituto vale come file inesistente: per il chiamante
// non c'è.
func notFound(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, fs.ErrNotExist) || isEscape(err) {
		return ErrNotFound
	}
	return err
}

// isEscape riconosce l'errore di os.Root per un percorso che esce dalla
// radice ("path escapes from parent").
func isEscape(err error) bool {
	var pe *fs.PathError
	return errors.As(err, &pe) && pe.Err != nil && pe.Err.Error() == "path escapes from parent"
}
