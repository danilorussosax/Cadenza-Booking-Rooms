package loansapi

import (
	"context"
	"errors"
	"fmt"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/storage"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/storage/imaging"
)

// NewPhotoStore è il PhotoStore delle foto degli strumenti sull'archivio dei
// file dell'istituto della richiesta: ridimensionamento 1200×675 come la 1.x
// (imaging.Instrument), salvate in JPEG come /storage/instrument-<id>-<ms>.jpg
// (la 1.x salva in WEBP: vedi il pacchetto imaging).
func NewPhotoStore(files *storage.Files) PhotoStore {
	if files == nil {
		panic("loansapi: NewPhotoStore senza archivio")
	}
	return filePhotos{files}
}

type filePhotos struct{ files *storage.Files }

func (p filePhotos) Replace(ctx context.Context, oldURL string, data []byte, instrumentID int32) (string, error) {
	url, err := p.files.ReplaceImage(ctx, oldURL, data, imaging.Instrument, int64(instrumentID))
	if errors.Is(err, storage.ErrImageFormat) {
		return "", fmt.Errorf("%w: %w", ErrImageFormat, err)
	}
	return url, err
}

func (p filePhotos) Remove(ctx context.Context, url string) error {
	return p.files.Remove(ctx, url)
}
