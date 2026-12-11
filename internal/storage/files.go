package storage

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"strconv"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/storage/imaging"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/tenancy"
)

// ErrImageFormat è imaging.ErrFormat: l'immagine caricata non è valida o
// il formato non è supportato (isImageFormatError della 1.x).
var ErrImageFormat = imaging.ErrFormat

// Files è il servizio dei file caricati usato dalle rotte: lavora sempre
// nello spazio dell'istituto della richiesta (tenancy.FromContext), quindi
// un istituto non può leggere, sostituire o cancellare i file di un altro
// nemmeno con un URL scritto a mano nel suo database.
type Files struct {
	store  Store
	now    func() time.Time
	tenant func(context.Context) (string, bool)
	sem    chan struct{}
}

// Options configura Files.
type Options struct {
	// Now è l'orologio dei nomi dei file (millisecondi, come Date.now());
	// nil → time.Now.
	Now func() time.Time
	// Tenant ricava l'istituto dal contesto; nil → tenancy.FromContext.
	// Serve solo ai test che non passano dal resolver.
	Tenant func(context.Context) (string, bool)
	// MaxConcurrent limita le elaborazioni di immagini simultanee (CPU e
	// memoria); 0 → runtime.NumCPU().
	MaxConcurrent int
}

// NewFiles crea il servizio sopra store.
func NewFiles(store Store, opts Options) *Files {
	if store == nil {
		panic("storage: NewFiles senza Store")
	}
	f := &Files{store: store, now: opts.Now, tenant: opts.Tenant}
	if f.now == nil {
		f.now = time.Now
	}
	if f.tenant == nil {
		f.tenant = func(ctx context.Context) (string, bool) {
			t, ok := tenancy.FromContext(ctx)
			return t.ID(), ok
		}
	}
	n := opts.MaxConcurrent
	if n <= 0 {
		n = runtime.NumCPU()
	}
	f.sem = make(chan struct{}, n)
	return f
}

// tenantID è l'istituto della richiesta.
func (f *Files) tenantID(ctx context.Context) (string, error) {
	id, ok := f.tenant(ctx)
	if !ok || id == "" {
		return "", ErrNoTenant
	}
	return id, nil
}

// Save salva data così com'è con il nome dato (foto del profilo e loghi,
// che la 1.x non elabora) e restituisce l'URL pubblico.
func (f *Files) Save(ctx context.Context, name string, data []byte) (string, error) {
	tenant, err := f.tenantID(ctx)
	if err != nil {
		return "", err
	}
	if !ValidName(name) {
		return "", fmt.Errorf("%w: %q", ErrInvalidName, name)
	}
	if err := f.store.Put(ctx, tenant, name, data); err != nil {
		return "", err
	}
	return URLFor(name), nil
}

// SaveImage elabora data con il profilo p (imaging.Process) e lo salva come
// <prefisso>-<id>-<millisecondi>.jpg (saveImage della 1.x, che salva .webp).
// Un'immagine non valida dà un errore che soddisfa errors.Is(err,
// ErrImageFormat).
func (f *Files) SaveImage(ctx context.Context, data []byte, p imaging.Profile, id int64) (string, error) {
	tenant, err := f.tenantID(ctx)
	if err != nil {
		return "", err
	}
	select {
	case f.sem <- struct{}{}:
	case <-ctx.Done():
		return "", ctx.Err()
	}
	processed, err := imaging.Process(data, p)
	<-f.sem
	if err != nil {
		return "", err
	}
	name := p.Prefix + "-" + strconv.FormatInt(id, 10) + "-" + strconv.FormatInt(f.now().UnixMilli(), 10) + imaging.Ext
	if err := f.store.Put(ctx, tenant, name, processed); err != nil {
		return "", err
	}
	return URLFor(name), nil
}

// ReplaceImage è replaceImage della 1.x: salva la nuova immagine e solo
// dopo rimuove la vecchia (se gestita e diversa). La rimozione è best
// effort: un errore non annulla il caricamento riuscito.
func (f *Files) ReplaceImage(ctx context.Context, oldURL string, data []byte, p imaging.Profile, id int64) (string, error) {
	url, err := f.SaveImage(ctx, data, p, id)
	if err != nil {
		return "", err
	}
	if oldURL != url {
		_ = f.Remove(ctx, oldURL)
	}
	return url, nil
}

// Remove è removeStored della 1.x: rimuove il file di un URL gestito. Un URL
// non gestito (esterno, vuoto) o un file già assente non sono errori.
func (f *Files) Remove(ctx context.Context, url string) error {
	name, ok := NameFromURL(url)
	if !ok {
		return nil
	}
	tenant, err := f.tenantID(ctx)
	if err != nil {
		return err
	}
	if err := f.store.Delete(ctx, tenant, name); err != nil && !errors.Is(err, ErrNotFound) {
		return err
	}
	return nil
}

// Open apre il file di un URL gestito dell'istituto della richiesta; un URL
// non gestito dà ErrNotFound.
func (f *Files) Open(ctx context.Context, url string) (*Object, error) {
	name, ok := NameFromURL(url)
	if !ok {
		return nil, ErrNotFound
	}
	return f.OpenName(ctx, name)
}

// OpenName apre il file name dell'istituto della richiesta.
func (f *Files) OpenName(ctx context.Context, name string) (*Object, error) {
	tenant, err := f.tenantID(ctx)
	if err != nil {
		return nil, err
	}
	return f.store.Open(ctx, tenant, name)
}
