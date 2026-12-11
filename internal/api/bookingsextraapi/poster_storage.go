package bookingsextraapi

import (
	"context"
	"errors"
	"log/slog"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/storage"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/storage/imaging"
)

// NewPosterStore è il PosterStore delle locandine sull'archivio dei file
// dell'istituto della richiesta: al massimo 1200×1600 senza ingrandire,
// come la 1.x (imaging.Poster), salvate in JPEG come
// /storage/concert-<id prenotazione>-<ms>.jpg (la 1.x salva in WEBP).
func NewPosterStore(files *storage.Files, log *slog.Logger) PosterStore {
	if files == nil {
		panic("bookingsextraapi: NewPosterStore senza archivio")
	}
	if log == nil {
		log = slog.Default()
	}
	return filePosters{files: files, log: log}
}

type filePosters struct {
	files *storage.Files
	log   *slog.Logger
}

func (p filePosters) Replace(ctx context.Context, oldURL *string, data []byte, bookingID int64) (string, error) {
	old := ""
	if oldURL != nil {
		old = *oldURL
	}
	return p.files.ReplaceImage(ctx, old, data, imaging.Poster, bookingID)
}

func (p filePosters) Remove(ctx context.Context, url *string) {
	if url == nil || *url == "" {
		return
	}
	if err := p.files.Remove(ctx, *url); err != nil {
		p.log.WarnContext(ctx, "bookingsextraapi: locandina non rimossa", "url", *url, "err", err)
	}
}

func (filePosters) IsFormatError(err error) bool { return errors.Is(err, storage.ErrImageFormat) }

func (filePosters) MaxBytes() int64 { return imaging.Poster.MaxBytes }
