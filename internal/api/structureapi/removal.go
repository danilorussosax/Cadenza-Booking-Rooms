package structureapi

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// Cancellazioni a cascata di services/removal.js della 1.x, con la politica
// 'purge' che usano tutte le rotte della struttura: le prenotazioni delle
// aule rimosse si cancellano in blocco (soft delete, nessuna mail, nessuna
// promozione della lista d'attesa), qualunque sia il loro stato. La
// politica 'cancel' (annullo delle sole prenotazioni future con mail, via
// lifecycle.CancelMany) serve solo alla rimozione degli utenti, che non è di
// questo pacchetto. Il soft delete di Sequelize non si propaga ai figli:
// aule ed edifici si cancellano qui esplicitamente; attrezzature, foto e
// altri dati collegati alle aule restano come nella 1.x.

// removalResult sono i conteggi della rimozione e i file da cancellare dal
// disco dopo il commit (foto delle aule, logo dell'istituto).
type removalResult struct {
	deleted         int64
	removedRooms    int64
	removedBookings int64
	files           []*string
}

// removeRoomsOfBuildings è removeRoomsWhere({ buildingId: ids }).
func removeRoomsOfBuildings(ctx context.Context, q *tenantdb.Queries, buildingIDs []int32, res *removalResult) error {
	rooms, err := q.ListRoomsForRemovalByBuildings(ctx, buildingIDs)
	if err != nil {
		return err
	}
	if len(rooms) == 0 {
		return nil
	}
	ids := make([]int32, len(rooms))
	for i, r := range rooms {
		ids[i] = r.ID
		res.files = append(res.files, r.PhotoUrl)
	}
	t := now()
	if res.removedBookings, err = q.SoftDeleteBookingsOfRooms(ctx, tenantdb.SoftDeleteBookingsOfRoomsParams{Now: t, RoomIds: ids}); err != nil {
		return err
	}
	res.removedRooms, err = q.SoftDeleteRooms(ctx, tenantdb.SoftDeleteRoomsParams{Now: t, Ids: ids})
	return err
}

// removeBuildings è removal.removeBuildings(ids, { bookings: 'purge' }).
func removeBuildings(ctx context.Context, q *tenantdb.Queries, ids []int32) (removalResult, error) {
	var res removalResult
	if err := removeRoomsOfBuildings(ctx, q, ids, &res); err != nil {
		return res, err
	}
	var err error
	res.deleted, err = q.SoftDeleteBuildings(ctx, tenantdb.SoftDeleteBuildingsParams{Now: now(), Ids: ids})
	return res, err
}

// removeRooms è removal.removeRooms(ids, { bookings: 'purge' }): le
// prenotazioni si cancellano per tutti gli id chiesti, anche di aule già
// cancellate, come nella 1.x.
func removeRooms(ctx context.Context, q *tenantdb.Queries, ids []int32) (removalResult, error) {
	var res removalResult
	rooms, err := q.ListRoomsForRemovalByIDs(ctx, ids)
	if err != nil {
		return res, err
	}
	for _, r := range rooms {
		res.files = append(res.files, r.PhotoUrl)
	}
	t := now()
	if res.removedBookings, err = q.SoftDeleteBookingsOfRooms(ctx, tenantdb.SoftDeleteBookingsOfRoomsParams{Now: t, RoomIds: ids}); err != nil {
		return res, err
	}
	res.deleted, err = q.SoftDeleteRooms(ctx, tenantdb.SoftDeleteRoomsParams{Now: t, Ids: ids})
	return res, err
}

// removeInstitute è removal.removeInstitute(id, { bookings: 'purge' }):
// edifici, aule e prenotazioni dell'istituto, poi l'istituto (destroy
// dell'istanza: deletedAt e updatedAt).
func removeInstitute(ctx context.Context, q *tenantdb.Queries, inst tenantdb.Institute) (removalResult, error) {
	var res removalResult
	buildingIDs, err := q.ListBuildingIDsByInstitute(ctx, inst.ID)
	if err != nil {
		return res, err
	}
	if len(buildingIDs) > 0 {
		if err := removeRoomsOfBuildings(ctx, q, buildingIDs, &res); err != nil {
			return res, err
		}
		if _, err := q.SoftDeleteBuildings(ctx, tenantdb.SoftDeleteBuildingsParams{Now: now(), Ids: buildingIDs}); err != nil {
			return res, err
		}
	}
	if err := q.SoftDeleteInstitute(ctx, tenantdb.SoftDeleteInstituteParams{Now: now(), ID: inst.ID}); err != nil {
		return res, err
	}
	res.files = append(res.files, inst.LogoUrl)
	return res, nil
}

// remapFK è la mappatura unica di removal.js: una chiave esterna che blocca
// la rimozione è 409 senza codice.
func remapFK(err error) error {
	if apierror.HasCode(err, apierror.CodeFKViolation) {
		return apierror.HTTP(http.StatusConflict, msgFKBlocked, apierror.WithCause(err))
	}
	return err
}

// ---------------------------------------------------------------------------
// File caricati (services/storage.js)
// ---------------------------------------------------------------------------

// storagePrefix è il prefisso degli URL dei file gestiti (/storage/<file>).
const storagePrefix = "/storage/"

// storedPath è resolveStoredPath di storage.js: il percorso del file di un URL
// gestito ("/storage/<nome>", un solo segmento), "" per ogni altro URL o se
// la cartella non è configurata.
func (wr *writer) storedPath(url *string) string {
	if wr.uploads == "" || url == nil || !strings.HasPrefix(*url, storagePrefix) {
		return ""
	}
	rest := strings.TrimPrefix(*url, storagePrefix)
	file := filepath.Base(rest)
	if file == "" || file == "." || file == ".." || file != rest || strings.ContainsAny(file, `\/`) {
		return ""
	}
	return filepath.Join(wr.uploads, file)
}

// removeStored è removeStored di storage.js: rimuove un file gestito, non
// fallisce mai (un errore diverso da "non esiste" finisce nel log).
func (wr *writer) removeStored(ctx context.Context, url *string) {
	if wr.files != nil {
		wr.removeFile(ctx, url) // images.go: archivio dell'istituto
		return
	}
	path := wr.storedPath(url)
	if path == "" {
		return
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		wr.log.WarnContext(ctx, "rimozione di un file caricato non riuscita", "url", *url, "err", err)
	}
}

// cleanupFiles rimuove i file dopo il commit (best effort, come la 1.x).
func (wr *writer) cleanupFiles(ctx context.Context, urls []*string) {
	for _, u := range urls {
		wr.removeStored(ctx, u)
	}
}

// equalRows confronta due righe campo per campo (i puntatori per valore).
func equalRows(a, b any) bool {
	return reflect.DeepEqual(a, b)
}
