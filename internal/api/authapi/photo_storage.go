package authapi

import (
	"context"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/storage"
)

// NewPhotoStore è il PhotoStore delle foto del profilo sull'archivio dei
// file dell'istituto della richiesta: la foto si salva così com'è (profilo
// "profile" della 1.x, senza elaborazione) ed è servita da /storage/ con
// Cache-Control: no-store (nomi user-*).
func NewPhotoStore(files *storage.Files) PhotoStore {
	if files == nil {
		panic("authapi: NewPhotoStore senza archivio")
	}
	return filePhotos{files}
}

type filePhotos struct{ files *storage.Files }

func (p filePhotos) Save(ctx context.Context, name string, data []byte) (string, error) {
	return p.files.Save(ctx, name, data)
}

func (p filePhotos) Remove(ctx context.Context, url string) error {
	return p.files.Remove(ctx, url)
}
