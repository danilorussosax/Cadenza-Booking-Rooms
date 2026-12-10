package structureapi

import (
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/jsonx"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// roomAllowed è ROOM_ALLOWED di routes/structure/rooms.js. photoUrl e
// qrToken hanno rotte dedicate.
var roomAllowed = []fieldSpec{
	{name: "buildingId", typ: ftInteger, min: bound(1)},
	{name: "name", typ: ftString, maxLength: 100},
	{name: "code", typ: ftString, maxLength: 50, nullable: true},
	{name: "floor", typ: ftString, maxLength: 50, nullable: true},
	{name: "capacity", typ: ftInteger, min: bound(0), max: bound(10000), nullable: true},
	{name: "type", typ: ftEnum, values: []string{"studio", "sala_prove", "aula_concerti", "classe", "aula_didattica", "altro"}},
	{name: "allowedRoles", typ: ftJSON},
	{name: "allowedCourseIds", typ: ftJSON},
	{name: "isBookable", typ: ftBoolean},
	{name: "requireCheckIn", typ: ftBoolean, nullable: true},
	{name: "requiresApproval", typ: ftBoolean},
	{name: "notes", typ: ftString, nullable: true},
}

func ptr[T any](v T) *T { return &v }

// roomDefaults sono i defaultValue del modello Room.
func roomDefaults() tenantdb.Room {
	return tenantdb.Room{
		Capacity:         ptr(int32(1)),
		Type:             ptr(tenantdb.EnumRoomsTypeStudio),
		AllowedRoles:     []byte(`["admin","docente","studente"]`),
		AllowedCourseIds: []byte(`[]`),
		IsBookable:       ptr(true),
		RequiresApproval: false,
	}
}

// applyRoom scrive su row i campi scelti. floorNull dice se il corpo ha
// chiesto floor = null (colonna NOT NULL: errore del modello se cambia).
func applyRoom(p pickedFields, row *tenantdb.Room) (floorNull bool, err error) {
	if err := p.setInt32("buildingId", &row.BuildingId); err != nil {
		return false, err
	}
	p.setString("name", &row.Name)
	p.setStringNull("code", &row.Code)
	if v, ok := p["floor"]; ok {
		if v.null {
			floorNull = true
		} else {
			row.Floor = v.str
		}
	}
	if err := p.setInt32Null("capacity", &row.Capacity); err != nil {
		return false, err
	}
	if v, ok := p["type"]; ok {
		row.Type = ptr(tenantdb.EnumRoomsType(v.str))
	}
	p.setJSON("allowedRoles", &row.AllowedRoles)
	p.setJSON("allowedCourseIds", &row.AllowedCourseIds)
	p.setBoolNull("isBookable", &row.IsBookable)
	p.setBoolNull("requireCheckIn", &row.RequireCheckIn)
	p.setBool("requiresApproval", &row.RequiresApproval)
	p.setStringNull("notes", &row.Notes)
	return floorNull, nil
}

func roomChanged(a, b tenantdb.Room) bool {
	if !jsonEqual(a.AllowedRoles, b.AllowedRoles) || !jsonEqual(a.AllowedCourseIds, b.AllowedCourseIds) {
		return true
	}
	a.AllowedRoles, b.AllowedRoles = nil, nil
	a.AllowedCourseIds, b.AllowedCourseIds = nil, nil
	return !equalRows(a, b)
}

// createRoom è POST /api/structure/rooms.
func (wr *writer) createRoom(w http.ResponseWriter, r *http.Request) error {
	b, err := readBody(w, r)
	if err != nil {
		return err
	}
	v := validation{b: b}
	v.isInt("buildingId")
	v.notEmptyTrim("name")
	v.notEmptyTrim("floor")
	if err := v.err(); err != nil {
		return err
	}
	p, err := pickAllowed(b, roomAllowed)
	if err != nil {
		return err
	}
	row := roomDefaults()
	if _, err := applyRoom(p, &row); err != nil {
		return err
	}
	var created tenantdb.Room
	err = inTx(r.Context(), func(q *tenantdb.Queries) error {
		var err error
		created, err = q.InsertRoom(r.Context(), tenantdb.InsertRoomParams{
			BuildingID: row.BuildingId, Name: row.Name, Code: row.Code, Floor: row.Floor,
			Capacity: row.Capacity, Type: row.Type, AllowedRoles: row.AllowedRoles,
			AllowedCourseIds: row.AllowedCourseIds, IsBookable: row.IsBookable,
			RequireCheckIn: row.RequireCheckIn, RequiresApproval: row.RequiresApproval,
			Notes: row.Notes, Now: now(),
		})
		return err
	})
	if err != nil {
		return err
	}
	return writeStatusJSON(w, http.StatusCreated, map[string]any{"room": newRoom(created)})
}

// updateRoom è PUT /api/structure/rooms/{id}.
func (wr *writer) updateRoom(w http.ResponseWriter, r *http.Request) error {
	errNotFound := apierror.HTTP(http.StatusNotFound, msgRoomNotFound)
	id, err := pathID(r, errNotFound)
	if err != nil {
		return err
	}
	b, err := readBody(w, r)
	if err != nil {
		return err
	}
	var saved tenantdb.Room
	err = inTx(r.Context(), func(q *tenantdb.Queries) error {
		old, err := q.LockRoom(r.Context(), id)
		if err != nil {
			return notFound(err, errNotFound)
		}
		p, err := pickAllowed(b, roomAllowed)
		if err != nil {
			return err
		}
		row := old
		floorNull, err := applyRoom(p, &row)
		if err != nil {
			return err
		}
		if floorNull {
			var mv modelValidation
			mv.notNull("Room", "floor")
			return mv.err()
		}
		if !roomChanged(old, row) {
			saved = old
			return nil
		}
		saved, err = q.UpdateRoom(r.Context(), tenantdb.UpdateRoomParams{
			ID: row.ID, BuildingID: row.BuildingId, Name: row.Name, Code: row.Code, Floor: row.Floor,
			Capacity: row.Capacity, Type: row.Type, AllowedRoles: row.AllowedRoles,
			AllowedCourseIds: row.AllowedCourseIds, IsBookable: row.IsBookable,
			RequireCheckIn: row.RequireCheckIn, RequiresApproval: row.RequiresApproval,
			Notes: row.Notes, Now: now(),
		})
		return err
	})
	if err != nil {
		return err
	}
	return writeJSON(w, map[string]any{"room": newRoom(saved)})
}

// deleteRoom è DELETE /api/structure/rooms/{id}.
func (wr *writer) deleteRoom(w http.ResponseWriter, r *http.Request) error {
	errNotFound := apierror.HTTP(http.StatusNotFound, msgRoomNotFound)
	id, err := pathID(r, errNotFound)
	if err != nil {
		return err
	}
	var res removalResult
	err = inTx(r.Context(), func(q *tenantdb.Queries) error {
		if _, err := q.LockRoom(r.Context(), id); err != nil {
			return notFound(err, errNotFound)
		}
		res, err = removeRooms(r.Context(), q, []int32{id})
		return err
	})
	if err != nil {
		return remapFK(err)
	}
	wr.cleanupFiles(r.Context(), res.files)
	return writeJSON(w, map[string]any{"message": "Aula eliminata", "removedBookings": res.removedBookings})
}

// bulkDeleteRooms è POST /api/structure/rooms/bulk-delete.
func (wr *writer) bulkDeleteRooms(w http.ResponseWriter, r *http.Request) error {
	b, err := readBody(w, r)
	if err != nil {
		return err
	}
	ids, err := bulkIDs(b)
	if err != nil {
		return err
	}
	var res removalResult
	err = inTx(r.Context(), func(q *tenantdb.Queries) error {
		var err error
		res, err = removeRooms(r.Context(), q, ids)
		return err
	})
	if err != nil {
		return remapFK(err)
	}
	wr.cleanupFiles(r.Context(), res.files)
	return writeJSON(w, map[string]any{"deleted": res.deleted, "removedBookings": res.removedBookings})
}

// deleteRoomPhoto è DELETE /api/structure/rooms/{id}/photo: rimuove il file
// (se gestito) e azzera photoUrl. Come la 1.x il file si rimuove prima di
// aggiornare la riga.
func (wr *writer) deleteRoomPhoto(w http.ResponseWriter, r *http.Request) error {
	errNotFound := apierror.New(apierror.CodeNotFound, msgRoomNotFound, apierror.WithStatus(http.StatusNotFound))
	id, err := pathID(r, errNotFound)
	if err != nil {
		return err
	}
	var saved tenantdb.Room
	err = inTx(r.Context(), func(q *tenantdb.Queries) error {
		old, err := q.LockRoom(r.Context(), id)
		if err != nil {
			return notFound(err, errNotFound)
		}
		wr.removeStored(r.Context(), old.PhotoUrl)
		if old.PhotoUrl == nil {
			saved = old
			return nil
		}
		saved, err = q.SetRoomPhoto(r.Context(), tenantdb.SetRoomPhotoParams{ID: id, PhotoUrl: nil, Now: now()})
		return err
	})
	if err != nil {
		return err
	}
	return writeJSON(w, map[string]any{"room": newRoom(saved)})
}

// newQrToken è generateQrToken della 1.x: 16 byte casuali in esadecimale.
func newQrToken() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b) // crypto/rand.Read non fallisce
	return hex.EncodeToString(b)
}

// qrBaseURL è la base dell'URL stampato nel QR: Deps.PublicBaseURL se c'è,
// altrimenti protocollo e host della richiesta (FRONTEND_URL non impostato
// nella 1.x).
func (wr *writer) qrBaseURL(r *http.Request) string {
	if wr.baseURL != nil {
		if base := strings.TrimSuffix(wr.baseURL(r), "/"); base != "" {
			return base
		}
	}
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}

// regenerateRoomQr è POST /api/structure/rooms/{id}/qr/regenerate: nuovo
// token, i QR stampati prima non valgono più.
func (wr *writer) regenerateRoomQr(w http.ResponseWriter, r *http.Request) error {
	errNotFound := apierror.New(apierror.CodeNotFound, msgRoomNotFound, apierror.WithStatus(http.StatusNotFound))
	id, err := pathID(r, errNotFound)
	if err != nil {
		return err
	}
	token := newQrToken()
	var updatedAt time.Time
	err = inTx(r.Context(), func(q *tenantdb.Queries) error {
		row, err := q.SetRoomQrToken(r.Context(), tenantdb.SetRoomQrTokenParams{ID: id, QrToken: &token, Now: now()})
		if err != nil {
			return notFound(err, errNotFound)
		}
		updatedAt = row.UpdatedAt
		return nil
	})
	if err != nil {
		return err
	}
	return writeJSON(w, struct {
		OK               bool       `json:"ok"`
		RoomID           int32      `json:"roomId"`
		QrTokenUpdatedAt jsonx.Time `json:"qrTokenUpdatedAt"`
		URL              string     `json:"url"`
	}{true, id, jsonx.NewTime(updatedAt), wr.qrBaseURL(r) + "/check-in/room/" + strconv.Itoa(int(id)) + "?t=" + token})
}

// bulkRegenerateRoomQr è POST /api/structure/rooms/qr/bulk-regenerate: un
// token nuovo per ogni aula non cancellata.
func (wr *writer) bulkRegenerateRoomQr(w http.ResponseWriter, r *http.Request) error {
	var updated int64
	err := inTx(r.Context(), func(q *tenantdb.Queries) error {
		ids, err := q.ListRoomIDs(r.Context())
		if err != nil || len(ids) == 0 {
			return err
		}
		tokens := make([]string, len(ids))
		for i := range ids {
			tokens[i] = newQrToken()
		}
		updated, err = q.SetRoomQrTokens(r.Context(), tenantdb.SetRoomQrTokensParams{Ids: ids, Tokens: tokens, Now: now()})
		return err
	})
	if err != nil {
		return err
	}
	return writeJSON(w, map[string]any{"ok": true, "updated": updated})
}
