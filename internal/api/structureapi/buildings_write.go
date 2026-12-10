package structureapi

import (
	"context"
	"net/http"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// buildingAllowed è BUILDING_ALLOWED di routes/structure/buildings.js.
var buildingAllowed = []fieldSpec{
	{name: "instituteId", typ: ftInteger, min: bound(1)},
	{name: "name", typ: ftString, maxLength: 100},
	{name: "code", typ: ftString, maxLength: 50, nullable: true},
	{name: "address", typ: ftString, maxLength: 255, nullable: true},
	{name: "floors", typ: ftJSON},
	{name: "description", typ: ftString, nullable: true},
	{name: "displayEnabled", typ: ftBoolean},
	{name: "displayIntervalSec", typ: ftInteger, min: bound(5), max: bound(600)},
	{name: "displayConcertsDays", typ: ftInteger, min: bound(0), max: bound(365)},
	{name: "displayConcertsEnabled", typ: ftBoolean},
	{name: "displayConcertsCount", typ: ftInteger, min: bound(0), max: bound(100)},
	{name: "displayConcertsIntervalSec", typ: ftInteger, min: bound(1), max: bound(600)},
	{name: "displayBookingsEnabled", typ: ftBoolean},
	{name: "displayAnnouncementsEnabled", typ: ftBoolean},
	{name: "displayAnnouncementsCount", typ: ftInteger, min: bound(0), max: bound(100)},
	{name: "displayAnnouncementsIntervalSec", typ: ftInteger, min: bound(1), max: bound(600)},
	{name: "displayAnnouncementsPinnedOnly", typ: ftBoolean},
	{name: "displayViewMode", typ: ftEnum, values: []string{"weekly", "daily"}},
	{name: "checkInDefault", typ: ftBoolean},
}

// buildingDefaults sono i defaultValue del modello Building.
func buildingDefaults() tenantdb.Building {
	return tenantdb.Building{
		Floors:                          []byte(`["Piano Terra"]`),
		DisplayEnabled:                  true,
		DisplayIntervalSec:              30,
		DisplayConcertsDays:             30,
		DisplayConcertsEnabled:          true,
		DisplayConcertsCount:            0,
		DisplayConcertsIntervalSec:      15,
		DisplayBookingsEnabled:          true,
		DisplayAnnouncementsEnabled:     true,
		DisplayAnnouncementsCount:       5,
		DisplayAnnouncementsIntervalSec: 12,
		DisplayAnnouncementsPinnedOnly:  false,
		DisplayViewMode:                 tenantdb.EnumBuildingsDisplayViewModeWeekly,
		CheckInDefault:                  false,
	}
}

// applyBuilding scrive su b i campi scelti.
func applyBuilding(p pickedFields, b *tenantdb.Building) error {
	if err := p.setInt32("instituteId", &b.InstituteId); err != nil {
		return err
	}
	p.setString("name", &b.Name)
	p.setStringNull("code", &b.Code)
	p.setStringNull("address", &b.Address)
	p.setJSON("floors", &b.Floors)
	p.setStringNull("description", &b.Description)
	p.setBool("displayEnabled", &b.DisplayEnabled)
	for _, f := range []struct {
		name string
		dst  *int32
	}{
		{"displayIntervalSec", &b.DisplayIntervalSec},
		{"displayConcertsDays", &b.DisplayConcertsDays},
		{"displayConcertsCount", &b.DisplayConcertsCount},
		{"displayConcertsIntervalSec", &b.DisplayConcertsIntervalSec},
		{"displayAnnouncementsCount", &b.DisplayAnnouncementsCount},
		{"displayAnnouncementsIntervalSec", &b.DisplayAnnouncementsIntervalSec},
	} {
		if err := p.setInt32(f.name, f.dst); err != nil {
			return err
		}
	}
	p.setBool("displayConcertsEnabled", &b.DisplayConcertsEnabled)
	p.setBool("displayBookingsEnabled", &b.DisplayBookingsEnabled)
	p.setBool("displayAnnouncementsEnabled", &b.DisplayAnnouncementsEnabled)
	p.setBool("displayAnnouncementsPinnedOnly", &b.DisplayAnnouncementsPinnedOnly)
	if v, ok := p["displayViewMode"]; ok {
		b.DisplayViewMode = tenantdb.EnumBuildingsDisplayViewMode(v.str)
	}
	p.setBool("checkInDefault", &b.CheckInDefault)
	return nil
}

// buildingChanged dice se una colonna modificabile è cambiata (changed() di
// Sequelize: i JSON si confrontano per valore).
func buildingChanged(a, b tenantdb.Building) bool {
	if !jsonEqual(a.Floors, b.Floors) {
		return true
	}
	a.Floors, b.Floors = nil, nil
	return !equalRows(a, b)
}

// createBuilding è POST /api/structure/buildings.
func (wr *writer) createBuilding(w http.ResponseWriter, r *http.Request) error {
	b, err := readBody(w, r)
	if err != nil {
		return err
	}
	v := validation{b: b}
	v.isInt("instituteId")
	v.notEmptyTrim("name")
	v.optionalIsArray("floors")
	if err := v.err(); err != nil {
		return err
	}
	p, err := pickAllowed(b, buildingAllowed)
	if err != nil {
		return err
	}
	row := buildingDefaults()
	if err := applyBuilding(p, &row); err != nil {
		return err
	}
	var created tenantdb.Building
	err = inTx(r.Context(), func(q *tenantdb.Queries) error {
		var err error
		created, err = q.InsertBuilding(r.Context(), tenantdb.InsertBuildingParams{
			InstituteID: row.InstituteId, Name: row.Name, Code: row.Code, Address: row.Address,
			Floors: row.Floors, Description: row.Description, DisplayEnabled: row.DisplayEnabled,
			DisplayIntervalSec: row.DisplayIntervalSec, DisplayConcertsDays: row.DisplayConcertsDays,
			DisplayConcertsEnabled: row.DisplayConcertsEnabled, DisplayConcertsCount: row.DisplayConcertsCount,
			DisplayConcertsIntervalSec: row.DisplayConcertsIntervalSec, DisplayBookingsEnabled: row.DisplayBookingsEnabled,
			DisplayAnnouncementsEnabled: row.DisplayAnnouncementsEnabled, DisplayAnnouncementsCount: row.DisplayAnnouncementsCount,
			DisplayAnnouncementsIntervalSec: row.DisplayAnnouncementsIntervalSec,
			DisplayAnnouncementsPinnedOnly:  row.DisplayAnnouncementsPinnedOnly,
			DisplayViewMode:                 row.DisplayViewMode, CheckInDefault: row.CheckInDefault, Now: now(),
		})
		return err
	})
	if err != nil {
		return err
	}
	return writeStatusJSON(w, http.StatusCreated, map[string]any{"building": newPlainBuilding(created)})
}

// saveBuilding riscrive l'edificio se è cambiato.
func saveBuilding(ctx context.Context, q *tenantdb.Queries, old, row tenantdb.Building) (tenantdb.Building, error) {
	if !buildingChanged(old, row) {
		return old, nil
	}
	return q.UpdateBuilding(ctx, tenantdb.UpdateBuildingParams{
		ID: row.ID, InstituteID: row.InstituteId, Name: row.Name, Code: row.Code, Address: row.Address,
		Floors: row.Floors, Description: row.Description, DisplayEnabled: row.DisplayEnabled,
		DisplayIntervalSec: row.DisplayIntervalSec, DisplayConcertsDays: row.DisplayConcertsDays,
		DisplayConcertsEnabled: row.DisplayConcertsEnabled, DisplayConcertsCount: row.DisplayConcertsCount,
		DisplayConcertsIntervalSec: row.DisplayConcertsIntervalSec, DisplayBookingsEnabled: row.DisplayBookingsEnabled,
		DisplayAnnouncementsEnabled: row.DisplayAnnouncementsEnabled, DisplayAnnouncementsCount: row.DisplayAnnouncementsCount,
		DisplayAnnouncementsIntervalSec: row.DisplayAnnouncementsIntervalSec,
		DisplayAnnouncementsPinnedOnly:  row.DisplayAnnouncementsPinnedOnly,
		DisplayViewMode:                 row.DisplayViewMode, CheckInDefault: row.CheckInDefault, Now: now(),
	})
}

// updateBuilding è PUT /api/structure/buildings/{id}.
func (wr *writer) updateBuilding(w http.ResponseWriter, r *http.Request) error {
	errNotFound := apierror.HTTP(http.StatusNotFound, msgBuildingNotFound)
	id, err := pathID(r, errNotFound)
	if err != nil {
		return err
	}
	b, err := readBody(w, r)
	if err != nil {
		return err
	}
	var saved tenantdb.Building
	err = inTx(r.Context(), func(q *tenantdb.Queries) error {
		old, err := q.LockBuilding(r.Context(), id)
		if err != nil {
			return notFound(err, errNotFound)
		}
		p, err := pickAllowed(b, buildingAllowed)
		if err != nil {
			return err
		}
		row := old
		if err := applyBuilding(p, &row); err != nil {
			return err
		}
		saved, err = saveBuilding(r.Context(), q, old, row)
		return err
	})
	if err != nil {
		return err
	}
	return writeJSON(w, map[string]any{"building": newPlainBuilding(saved)})
}

// setBuildingCheckInDefault è PATCH /api/structure/buildings/{id}/checkin-default.
func (wr *writer) setBuildingCheckInDefault(w http.ResponseWriter, r *http.Request) error {
	errNotFound := apierror.New(apierror.CodeNotFound, msgBuildingNotFound, apierror.WithStatus(http.StatusNotFound))
	id, err := pathID(r, errNotFound)
	if err != nil {
		return err
	}
	b, err := readBody(w, r)
	if err != nil {
		return err
	}
	var out checkInDefaultJSON
	err = inTx(r.Context(), func(q *tenantdb.Queries) error {
		old, err := q.LockBuilding(r.Context(), id)
		if err != nil {
			return notFound(err, errNotFound)
		}
		enabled, ok := boolOf(b["enabled"])
		if !ok {
			return apierror.New(apierror.CodeValidationFailed, `Campo "enabled" deve essere boolean`)
		}
		row := old
		row.CheckInDefault = enabled
		saved, err := saveBuilding(r.Context(), q, old, row)
		if err != nil {
			return err
		}
		counts, err := q.CountBuildingRoomsCheckIn(r.Context(), saved.ID)
		if err != nil {
			return err
		}
		out = checkInDefaultJSON{
			ID: saved.ID, Name: saved.Name, Code: saved.Code, CheckInDefault: saved.CheckInDefault,
			RoomsTotal: counts.RoomsTotal, RoomsWithOverride: counts.RoomsWithOverride,
		}
		return nil
	})
	if err != nil {
		return err
	}
	return writeJSON(w, map[string]any{"building": out})
}

// deleteBuilding è DELETE /api/structure/buildings/{id}: cascata su aule e
// prenotazioni (removeBuildings con politica 'purge').
func (wr *writer) deleteBuilding(w http.ResponseWriter, r *http.Request) error {
	errNotFound := apierror.HTTP(http.StatusNotFound, msgBuildingNotFound)
	id, err := pathID(r, errNotFound)
	if err != nil {
		return err
	}
	var res removalResult
	err = inTx(r.Context(), func(q *tenantdb.Queries) error {
		if _, err := q.LockBuilding(r.Context(), id); err != nil {
			return notFound(err, errNotFound)
		}
		res, err = removeBuildings(r.Context(), q, []int32{id})
		return err
	})
	if err != nil {
		return remapFK(err)
	}
	wr.cleanupFiles(r.Context(), res.files)
	return writeJSON(w, map[string]any{"message": "Edificio eliminato", "removedBookings": res.removedBookings})
}

// bulkDeleteBuildings è POST /api/structure/buildings/bulk-delete.
func (wr *writer) bulkDeleteBuildings(w http.ResponseWriter, r *http.Request) error {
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
		res, err = removeBuildings(r.Context(), q, ids)
		return err
	})
	if err != nil {
		return remapFK(err)
	}
	wr.cleanupFiles(r.Context(), res.files)
	return writeJSON(w, map[string]any{
		"deleted": res.deleted, "removedRooms": res.removedRooms, "removedBookings": res.removedBookings,
	})
}
