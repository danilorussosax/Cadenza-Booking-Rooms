package backup

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"time"
	"uuid"
)

// Errori dei file di backup.
var (
	// ErrInvalidName: il nome non è backup-YYYY-MM-DD-HHmm.tar.gz.
	ErrInvalidName = errors.New("backup: nome file non valido")
	// ErrNotFound: il file non esiste (o non è un file regolare).
	ErrNotFound = errors.New("backup: file non trovato")
	// ErrExists: esiste già un file con quel nome.
	ErrExists = errors.New("backup: file già esistente")
	// ErrInvalidTenant: id dell'istituto non canonico.
	ErrInvalidTenant = errors.New("backup: id istituto non valido")
)

// nameRE è FILENAME_REGEX di scripts/backup.js.
var nameRE = regexp.MustCompile(`^backup-(\d{4})-(\d{2})-(\d{2})-(\d{2})(\d{2})\.tar\.gz$`)

// tenantRE è la forma canonica degli id (tenancy.Tenant.ID).
var tenantRE = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// ValidName dice se name è il nome di un backup.
func ValidName(name string) bool { return nameRE.MatchString(name) }

// FileName è il nome del backup creato all'istante t nel fuso loc.
func FileName(t time.Time, loc *time.Location) string {
	return "backup-" + t.In(loc).Format("2006-01-02-1504") + ".tar.gz"
}

// NameTime è l'istante scritto nel nome, letto nel fuso loc. La 1.x lo
// legge nel fuso del processo (new Date('YYYY-MM-DDTHH:mm:00')) anche se
// il nome è in ora italiana: su un server in UTC createdAt è sbagliato di
// una o due ore.
func NameTime(name string, loc *time.Location) (time.Time, bool) {
	m := nameRE.FindStringSubmatch(name)
	if m == nil {
		return time.Time{}, false
	}
	n := make([]int, 5)
	for i := range n {
		n[i], _ = strconv.Atoi(m[i+1])
	}
	// new Date('2026-13-45T…') della 1.x è Invalid Date: niente normalizzazione.
	if n[1] < 1 || n[1] > 12 || n[2] < 1 || n[2] > 31 || n[3] > 23 || n[4] > 59 {
		return time.Time{}, false
	}
	t := time.Date(n[0], time.Month(n[1]), n[2], n[3], n[4], 0, 0, loc)
	if t.Day() != n[2] {
		return time.Time{}, false
	}
	return t, true
}

// JSTime formatta un istante come Date.toISOString().
func JSTime(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000Z") }

// TenantDir è la cartella dei backup dell'istituto id sotto base.
func TenantDir(base, id string) (string, error) {
	if !tenantRE.MatchString(id) {
		return "", ErrInvalidTenant
	}
	return filepath.Join(base, id), nil
}

// TenantID converte un uuid nell'id della cartella.
func TenantID(id uuid.UUID) string { return id.String() }

// Item è un backup dell'elenco (listBackups della 1.x).
type Item struct {
	File       string `json:"file"`
	SizeBytes  int64  `json:"sizeBytes"`
	CreatedAt  string `json:"createdAt"`
	ModifiedAt string `json:"modifiedAt"`

	created time.Time
}

// List elenca i backup della cartella dir, dal più recente. Solo file
// regolari con un nome valido; una cartella assente è un elenco vuoto.
func List(dir string, loc *time.Location) ([]Item, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return []Item{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := []Item{}
	for _, e := range entries {
		if !ValidName(e.Name()) || !e.Type().IsRegular() {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue // rimosso nel frattempo
		}
		it := Item{File: e.Name(), SizeBytes: info.Size(), ModifiedAt: JSTime(info.ModTime())}
		if t, ok := NameTime(e.Name(), loc); ok {
			it.created = t
		} else {
			it.created = info.ModTime()
		}
		it.CreatedAt = JSTime(it.created)
		out = append(out, it)
	}
	// Ordine della 1.x: createdAt decrescente (a parità, l'ordine della
	// cartella, alfabetico).
	slices.SortStableFunc(out, func(a, b Item) int { return cmp.Compare(b.CreatedAt, a.CreatedAt) })
	return out, nil
}

// Path restituisce il percorso del backup name in dir, se è un file
// regolare.
func Path(dir, name string) (string, os.FileInfo, error) {
	if !ValidName(name) {
		return "", nil, ErrInvalidName
	}
	p := filepath.Join(dir, name)
	info, err := os.Lstat(p)
	if err != nil || !info.Mode().IsRegular() {
		return "", nil, ErrNotFound
	}
	return p, info, nil
}

// Delete elimina il backup name da dir (deleteBackup della 1.x).
func Delete(dir, name string) error {
	p, _, err := Path(dir, name)
	if err != nil {
		return err
	}
	if err := os.Remove(p); err != nil {
		return err
	}
	_ = os.Remove(uploadedMarker(dir, name))
	return nil
}

// Keep sono le soglie della rotazione.
type Keep struct{ Daily, Weekly, Monthly int }

// Rotate tiene un backup per giorno (gli ultimi Daily), uno per settimana
// ISO (Weekly) e uno per mese (Monthly), il più recente di ciascun gruppo, ed
// elimina gli altri (rotate della 1.x). Giorni, settimane e mesi sono quelli
// del fuso dell'istituto; la 1.x li calcola in UTC su una data letta nel
// fuso del processo.
func Rotate(dir string, loc *time.Location, keep Keep) (kept []string, deleted []string, err error) {
	items, err := List(dir, loc)
	if err != nil {
		return nil, nil, err
	}
	keepSet := map[string]bool{}
	group := func(key func(time.Time) string, max int) {
		seen := map[string]bool{}
		for _, it := range items {
			if len(seen) >= max {
				return
			}
			k := key(it.created.In(loc))
			if !seen[k] {
				seen[k] = true
				keepSet[it.File] = true
			}
		}
	}
	group(func(t time.Time) string { return t.Format("2006-01-02") }, keep.Daily)
	group(func(t time.Time) string { y, w := t.ISOWeek(); return fmt.Sprintf("%d-W%02d", y, w) }, keep.Weekly)
	group(func(t time.Time) string { return t.Format("2006-01") }, keep.Monthly)
	kept, deleted = []string{}, []string{}
	for _, it := range items {
		if keepSet[it.File] {
			kept = append(kept, it.File)
			continue
		}
		if err := os.Remove(filepath.Join(dir, it.File)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return kept, deleted, err
		}
		_ = os.Remove(uploadedMarker(dir, it.File))
		deleted = append(deleted, it.File)
	}
	return kept, deleted, nil
}

// ---------------------------------------------------------------------------
// Archivi caricati
// ---------------------------------------------------------------------------

// uploadedMarker è il file accanto a un archivio caricato da un admin: il
// ripristino lo tratta come contenuto non prodotto da Cadenza.
func uploadedMarker(dir, name string) string { return filepath.Join(dir, ".caricato-"+name) }

// Uploaded dice se il backup name di dir è stato caricato dall'esterno.
func Uploaded(dir, name string) bool {
	_, err := os.Lstat(uploadedMarker(dir, name))
	return err == nil
}

// ---------------------------------------------------------------------------
// Stato della pianificazione
// ---------------------------------------------------------------------------

// stateFile è lo stato del job del worker per l'istituto: ultimo backup
// pianificato e il suo esito, letti dal core per scheduler-status.
const stateFile = ".stato.json"

// State è lo stato salvato.
type State struct {
	// LastSlot è l'orario pianificato dell'ultimo backup tentato.
	LastSlot time.Time `json:"lastSlot"`
	// LastRun è l'esito dell'ultimo backup pianificato.
	LastRun *LastRun `json:"lastRun"`
}

// ReadState legge lo stato; assente → zero.
func ReadState(dir string) (State, error) {
	var s State
	data, err := os.ReadFile(filepath.Join(dir, stateFile))
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	if err := json.Unmarshal(data, &s); err != nil {
		return State{}, fmt.Errorf("backup: stato illeggibile: %w", err)
	}
	return s, nil
}

// WriteState scrive lo stato in modo atomico (file temporaneo e rename).
func WriteState(dir string, s State) error {
	data, err := json.Marshal(s)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".stato-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(f.Name()) }()
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), filepath.Join(dir, stateFile))
}

// LastRun è lastRun di backupScheduler.getStatus() della 1.x.
type LastRun struct {
	Status     string   `json:"status"` // ok | error
	File       string   `json:"file,omitempty"`
	SizeBytes  int64    `json:"sizeBytes,omitempty"`
	Kept       int      `json:"kept,omitempty"`
	Deleted    []string `json:"deleted,omitempty"`
	Error      string   `json:"error,omitempty"`
	DurationMs int64    `json:"durationMs"`
	FinishedAt string   `json:"finishedAt"`
	// Verify è l'esito della verifica d'integrità (solo 2.0: nella 1.x è un
	// job settimanale separato).
	Verify *Report `json:"verify,omitempty"`
}

// MarshalJSON scrive i campi come la 1.x: un esito ok ha sempre file,
// sizeBytes, kept e deleted (anche vuoto); un errore ha error.
func (l LastRun) MarshalJSON() ([]byte, error) {
	if l.Status == "ok" {
		deleted := l.Deleted
		if deleted == nil {
			deleted = []string{}
		}
		return json.Marshal(struct {
			Status     string   `json:"status"`
			File       string   `json:"file"`
			SizeBytes  int64    `json:"sizeBytes"`
			Kept       int      `json:"kept"`
			Deleted    []string `json:"deleted"`
			DurationMs int64    `json:"durationMs"`
			FinishedAt string   `json:"finishedAt"`
			Verify     *Report  `json:"verify,omitempty"`
		}{l.Status, l.File, l.SizeBytes, l.Kept, deleted, l.DurationMs, l.FinishedAt, l.Verify})
	}
	return json.Marshal(struct {
		Status     string  `json:"status"`
		Error      string  `json:"error"`
		DurationMs int64   `json:"durationMs"`
		FinishedAt string  `json:"finishedAt"`
		Verify     *Report `json:"verify,omitempty"`
	}{l.Status, l.Error, l.DurationMs, l.FinishedAt, l.Verify})
}

// UnmarshalJSON legge entrambe le forme.
func (l *LastRun) UnmarshalJSON(b []byte) error {
	type plain LastRun
	var p plain
	if err := json.Unmarshal(b, &p); err != nil {
		return err
	}
	*l = LastRun(p)
	return nil
}
