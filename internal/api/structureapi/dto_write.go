package structureapi

import (
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/jsonx"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// DTO delle risposte di scrittura: le istanze di Sequelize senza include
// (create, update) e le forme ad hoc della 1.x.

// plainBuildingJSON è un Building senza include: il campo Institute, meno
// profondo di quello di buildingJSON, lo nasconde ed è sempre nil, quindi la
// chiave "institute" non esce.
type plainBuildingJSON struct {
	*buildingJSON
	Institute *struct{} `json:"institute,omitempty"`
}

func newPlainBuilding(b tenantdb.Building) plainBuildingJSON {
	return plainBuildingJSON{buildingJSON: newBuilding(b, nil)}
}

// checkInDefaultJSON è l'edificio di PATCH /buildings/:id/checkin-default.
type checkInDefaultJSON struct {
	ID                int32   `json:"id"`
	Name              string  `json:"name"`
	Code              *string `json:"code"`
	CheckInDefault    bool    `json:"checkInDefault"`
	RoomsTotal        int32   `json:"roomsTotal"`
	RoomsWithOverride int32   `json:"roomsWithOverride"`
}

// templateJSON è un EquipmentTemplate (non paranoid: niente deletedAt).
type templateJSON struct {
	ID        int32                                `json:"id"`
	Name      string                               `json:"name"`
	Type      *tenantdb.EnumEquipmentTemplatesType `json:"type"`
	CreatedAt jsonx.Time                           `json:"createdAt"`
	UpdatedAt jsonx.Time                           `json:"updatedAt"`
}

func newTemplate(t tenantdb.EquipmentTemplate) templateJSON {
	return templateJSON{
		ID:        t.ID,
		Name:      t.Name,
		Type:      t.Type,
		CreatedAt: jsonx.NewTime(t.CreatedAt),
		UpdatedAt: jsonx.NewTime(t.UpdatedAt),
	}
}
