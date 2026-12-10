package importer

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// File temporanei fra anteprima e applicazione dell'import anagrafico
// (persistTempFile e readTempFile di importWorkflow.js): il file resta su
// disco 10 minuti, l'applicazione rilegge lo stesso contenuto e ne verifica
// l'hash SHA-256 confermato dall'admin (anti-TOCTOU).
//
// Differenze volute rispetto alla 1.x: una sottocartella per istituto
// (<Dir>/<id istituto>/), così un token non vale in un altro istituto anche
// con lo stesso id dell'admin; la pulizia dei file scaduti avviene a ogni
// anteprima invece che nel giro giornaliero della retention. Con più
// istanze del core Dir deve essere un volume condiviso.

// TempTTL è la durata di un file caricato in anteprima.
const TempTTL = 10 * time.Minute

// tokenRE è TOKEN_REGEX: "<admin>-<ms>-<16 hex>.<estensione>".
var tokenRE = regexp.MustCompile(`(?i)^\d+-\d+-[a-f0-9]{16}\.[a-z0-9]{1,8}$`)

var extCleanRE = regexp.MustCompile(`(?i)[^.a-z0-9]`)

// TempStore conserva i file dell'anteprima.
type TempStore struct {
	// Dir è la cartella base (default: <os.TempDir()>/cadenza-imports).
	Dir string
	// Now è l'orologio (nil → time.Now).
	Now func() time.Time
}

func (s TempStore) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s TempStore) dir(tenant string) string {
	base := s.Dir
	if base == "" {
		base = filepath.Join(os.TempDir(), "cadenza-imports")
	}
	if tenant == "" {
		tenant = "default"
	}
	return filepath.Join(base, filepath.Base(tenant))
}

// nodeExtname è path.extname di Node sul nome del file.
func nodeExtname(name string) string {
	if i := strings.LastIndexAny(name, `/`); i >= 0 {
		name = name[i+1:]
	}
	// ".bashrc" e ".." non hanno estensione.
	i := strings.LastIndexByte(name, '.')
	if i <= 0 || name == ".." {
		return ""
	}
	return name[i:]
}

// Persist salva il file e restituisce token e hash.
func (s TempStore) Persist(tenant string, adminID int32, data []byte, originalName string) (token, hash string, err error) {
	dir := s.dir(tenant)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", "", err
	}
	s.cleanup(dir)
	var rnd [8]byte
	if _, err := rand.Read(rnd[:]); err != nil {
		return "", "", err
	}
	ext := extCleanRE.ReplaceAllString(nodeExtname(originalName), "")
	if len(ext) > 8 {
		ext = ext[:8]
	}
	if ext == "" {
		ext = ".bin"
	}
	token = fmt.Sprintf("%d-%d-%s%s", adminID, s.now().UnixMilli(), hex.EncodeToString(rnd[:]), ext)
	if err := os.WriteFile(filepath.Join(dir, token), data, 0o600); err != nil {
		return "", "", err
	}
	sum := sha256.Sum256(data)
	return token, hex.EncodeToString(sum[:]), nil
}

// Read rilegge il file del token; nil se manca o è scaduto (e lo elimina).
func (s TempStore) Read(tenant, token string) []byte {
	base := filepath.Base(token)
	if base == "" || base == "." || base == ".." || base != token {
		return nil
	}
	full := filepath.Join(s.dir(tenant), base)
	st, err := os.Stat(full)
	if err != nil {
		return nil
	}
	if s.now().Sub(st.ModTime()) > TempTTL {
		_ = os.Remove(full)
		return nil
	}
	data, err := os.ReadFile(full)
	if err != nil {
		return nil
	}
	return data
}

// Remove elimina il file dopo un'applicazione riuscita.
func (s TempStore) Remove(tenant, token string) {
	_ = os.Remove(filepath.Join(s.dir(tenant), filepath.Base(token)))
}

// cleanup elimina i file più vecchi del doppio della durata
// (cleanupExpiredTmpFiles).
func (s TempStore) cleanup(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		info, err := e.Info()
		if err == nil && s.now().Sub(info.ModTime()) > 2*TempTTL {
			_ = os.Remove(filepath.Join(dir, e.Name()))
		}
	}
}
