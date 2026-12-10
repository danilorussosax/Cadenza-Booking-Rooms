package structureapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// equipmentAllowed è EQUIPMENT_ALLOWED di routes/structure/equipment.js.
// type è una stringa libera: un valore fuori dall'ENUM della colonna è un
// errore del database (500), come nella 1.x.
var equipmentAllowed = []fieldSpec{
	{name: "roomId", typ: ftInteger, min: bound(1), nullable: true},
	{name: "name", typ: ftString, maxLength: 100},
	// ENUM nel database: fuori elenco è 400 INVALID_ENUM (1.23.2), non il 500
	// dell'errore di PostgreSQL.
	{name: "type", typ: ftEnum, values: enumStrings(tenantdb.AllEnumEquipmentTypeValues()), nullable: true},
	{name: "brand", typ: ftString, maxLength: 100, nullable: true},
	{name: "model", typ: ftString, maxLength: 100, nullable: true},
	{name: "quantity", typ: ftInteger, min: bound(0), max: bound(10000), nullable: true},
	{name: "serialNumber", typ: ftString, maxLength: 100, nullable: true},
	{name: "notes", typ: ftString, nullable: true},
	{name: "isWorking", typ: ftBoolean},
}

// applyEquipment scrive su row i campi scelti; roomIDNull dice se il corpo
// ha chiesto roomId = null (colonna NOT NULL).
func applyEquipment(p pickedFields, row *tenantdb.Equipment) (roomIDNull bool, err error) {
	if v, ok := p["roomId"]; ok {
		if v.null {
			roomIDNull = true
		} else if err := p.setInt32("roomId", &row.RoomId); err != nil {
			return false, err
		}
	}
	p.setString("name", &row.Name)
	if v, ok := p["type"]; ok {
		if v.null {
			row.Type = nil
		} else {
			row.Type = ptr(tenantdb.EnumEquipmentType(v.str))
		}
	}
	p.setStringNull("brand", &row.Brand)
	p.setStringNull("model", &row.Model)
	if err := p.setInt32Null("quantity", &row.Quantity); err != nil {
		return false, err
	}
	p.setStringNull("serialNumber", &row.SerialNumber)
	p.setStringNull("notes", &row.Notes)
	p.setBoolNull("isWorking", &row.IsWorking)
	return roomIDNull, nil
}

// createEquipment è POST /api/structure/equipment.
func (wr *writer) createEquipment(w http.ResponseWriter, r *http.Request) error {
	b, err := readBody(w, r)
	if err != nil {
		return err
	}
	v := validation{b: b}
	v.isInt("roomId")
	v.notEmptyTrim("name")
	if err := v.err(); err != nil {
		return err
	}
	p, err := pickAllowed(b, equipmentAllowed)
	if err != nil {
		return err
	}
	row := tenantdb.Equipment{Type: ptr(tenantdb.EnumEquipmentTypeAltro), Quantity: ptr(int32(1)), IsWorking: ptr(true)}
	if _, err := applyEquipment(p, &row); err != nil {
		return err
	}
	var created tenantdb.Equipment
	err = inTx(r.Context(), func(q *tenantdb.Queries) error {
		var err error
		created, err = q.InsertEquipment(r.Context(), tenantdb.InsertEquipmentParams{
			RoomID: row.RoomId, Name: row.Name, Type: row.Type, Brand: row.Brand, Model: row.Model,
			Quantity: row.Quantity, SerialNumber: row.SerialNumber, Notes: row.Notes,
			IsWorking: row.IsWorking, Now: now(),
		})
		return err
	})
	if err != nil {
		return err
	}
	return writeStatusJSON(w, http.StatusCreated, map[string]any{"equipment": newEquipment(created)})
}

// updateEquipment è PUT /api/structure/equipment/{id}.
func (wr *writer) updateEquipment(w http.ResponseWriter, r *http.Request) error {
	errNotFound := apierror.HTTP(http.StatusNotFound, msgEquipmentNotFound)
	id, err := pathID(r, errNotFound)
	if err != nil {
		return err
	}
	b, err := readBody(w, r)
	if err != nil {
		return err
	}
	var saved tenantdb.Equipment
	err = inTx(r.Context(), func(q *tenantdb.Queries) error {
		old, err := q.LockEquipment(r.Context(), id)
		if err != nil {
			return notFound(err, errNotFound)
		}
		p, err := pickAllowed(b, equipmentAllowed)
		if err != nil {
			return err
		}
		row := old
		roomIDNull, err := applyEquipment(p, &row)
		if err != nil {
			return err
		}
		if roomIDNull {
			var mv modelValidation
			mv.notNull("Equipment", "roomId")
			return mv.err()
		}
		if equalRows(old, row) {
			saved = old
			return nil
		}
		saved, err = q.UpdateEquipment(r.Context(), tenantdb.UpdateEquipmentParams{
			ID: id, RoomID: row.RoomId, Name: row.Name, Type: row.Type, Brand: row.Brand, Model: row.Model,
			Quantity: row.Quantity, SerialNumber: row.SerialNumber, Notes: row.Notes,
			IsWorking: row.IsWorking, Now: now(),
		})
		return err
	})
	if err != nil {
		return err
	}
	return writeJSON(w, map[string]any{"equipment": newEquipment(saved)})
}

// deleteEquipment è DELETE /api/structure/equipment/{id} (soft delete).
func (wr *writer) deleteEquipment(w http.ResponseWriter, r *http.Request) error {
	errNotFound := apierror.HTTP(http.StatusNotFound, msgEquipmentNotFound)
	id, err := pathID(r, errNotFound)
	if err != nil {
		return err
	}
	err = inTx(r.Context(), func(q *tenantdb.Queries) error {
		if _, err := q.LockEquipment(r.Context(), id); err != nil {
			return notFound(err, errNotFound)
		}
		return q.SoftDeleteEquipment(r.Context(), tenantdb.SoftDeleteEquipmentParams{ID: id, Now: now()})
	})
	if err != nil {
		return err
	}
	return writeJSON(w, map[string]any{"message": "Attrezzatura eliminata"})
}

// ---------------------------------------------------------------------------
// Catalogo dotazioni (EquipmentTemplate)
// ---------------------------------------------------------------------------

// templateType è `req.body.type || fallback` della 1.x: un valore vero (anche
// non stringa) passa così com'è al database.
func templateType(b body, fallback string) string {
	raw := b["type"]
	if !jsTruthy(raw) {
		return fallback
	}
	return jsToString(raw)
}

// createTemplate è POST /api/structure/equipment-templates. Ogni errore che
// non sia il nome duplicato è il 500 'Errore creazione dotazione' della 1.x.
func (wr *writer) createTemplate(w http.ResponseWriter, r *http.Request) error {
	b, err := readBody(w, r)
	if err != nil {
		return err
	}
	v := validation{b: b}
	v.notEmptyTrim("name")
	if err := v.err(); err != nil {
		return err
	}
	if err := assertTemplateType(b["type"]); err != nil {
		return err
	}
	name, isString := stringOf(b["name"])
	var created tenantdb.EquipmentTemplate
	err = inTx(r.Context(), func(q *tenantdb.Queries) error {
		if !isString {
			// req.body.name.trim() su un array: TypeError nella 1.x.
			return errInternalCreate
		}
		var err error
		created, err = q.InsertEquipmentTemplate(r.Context(), tenantdb.InsertEquipmentTemplateParams{
			Name: jsTrim(name), Type: tenantdb.EnumEquipmentTemplatesType(templateType(b, "altro")), Now: now(),
		})
		return err
	})
	if isUniqueViolation(err) {
		return apierror.HTTP(http.StatusConflict, "Dotazione già esistente", apierror.WithCause(err))
	}
	if err != nil {
		return apierror.HTTP(http.StatusInternalServerError, "Errore creazione dotazione", apierror.WithCause(err))
	}
	return writeStatusJSON(w, http.StatusCreated, map[string]any{"template": newTemplate(created)})
}

// enumStrings converte i valori di un enum sqlc, nell'ordine dello schema
// (lo stesso dei values del modello Sequelize).
func enumStrings[T ~string](vals []T) []string {
	out := make([]string, len(vals))
	for i, v := range vals {
		out[i] = string(v)
	}
	return out
}

// templateTypes sono i tipi ammessi per le dotazioni.
var templateTypes = enumStrings(tenantdb.AllEnumEquipmentTemplatesTypeValues())

// assertTemplateType replica assertTemplateType della 1.23.2: tipo assente,
// null o vuoto passa (vale il default); fuori elenco è 400 INVALID_ENUM.
func assertTemplateType(raw json.RawMessage) error {
	switch kindOf(raw) {
	case kindAbsent, kindNull:
		return nil
	}
	str, isString := stringOf(raw)
	if isString && (str == "" || slices.Contains(templateTypes, str)) {
		return nil
	}
	return sanitizeError(apierror.CodeInvalidEnum, "type",
		fmt.Sprintf("Valore \"%s\" non valido per \"type\". Ammessi: %s", jsToString(raw), strings.Join(templateTypes, ", ")))
}

// errInternalCreate segnala un errore interno della creazione (il TypeError
// della 1.x), da rendere con il 500 della rotta.
var errInternalCreate = apierror.HTTP(http.StatusInternalServerError, "errore interno della creazione")

// updateTemplate è PUT /api/structure/equipment-templates/{id}.
func (wr *writer) updateTemplate(w http.ResponseWriter, r *http.Request) error {
	errNotFound := apierror.HTTP(http.StatusNotFound, msgTemplateNotFound)
	id, err := pathID(r, errNotFound)
	if err != nil {
		return err
	}
	b, err := readBody(w, r)
	if err != nil {
		return err
	}
	var saved tenantdb.EquipmentTemplate
	err = inTx(r.Context(), func(q *tenantdb.Queries) error {
		old, err := q.LockEquipmentTemplate(r.Context(), id)
		if err != nil {
			return notFound(err, errNotFound)
		}
		if err := assertTemplateType(b["type"]); err != nil {
			return err
		}
		row := old
		if name, ok := stringOf(b["name"]); ok {
			row.Name = jsTrim(name)
		}
		if jsTruthy(b["type"]) {
			row.Type = ptr(tenantdb.EnumEquipmentTemplatesType(jsToString(b["type"])))
		}
		if equalRows(old, row) {
			saved = old
			return nil
		}
		saved, err = q.UpdateEquipmentTemplate(r.Context(), tenantdb.UpdateEquipmentTemplateParams{
			ID: id, Name: row.Name, Type: row.Type, Now: now(),
		})
		return err
	})
	if err != nil {
		return err
	}
	return writeJSON(w, map[string]any{"template": newTemplate(saved)})
}

// deleteTemplate è DELETE /api/structure/equipment-templates/{id} (il
// catalogo non è paranoid: DELETE vero).
func (wr *writer) deleteTemplate(w http.ResponseWriter, r *http.Request) error {
	errNotFound := apierror.HTTP(http.StatusNotFound, msgTemplateNotFound)
	id, err := pathID(r, errNotFound)
	if err != nil {
		return err
	}
	err = inTx(r.Context(), func(q *tenantdb.Queries) error {
		if _, err := q.LockEquipmentTemplate(r.Context(), id); err != nil {
			return notFound(err, errNotFound)
		}
		return q.DeleteEquipmentTemplate(r.Context(), id)
	})
	if err != nil {
		return err
	}
	return writeJSON(w, map[string]any{"message": "Dotazione eliminata"})
}

// bulkDeleteTemplates è POST /api/structure/equipment-templates/bulk-delete.
func (wr *writer) bulkDeleteTemplates(w http.ResponseWriter, r *http.Request) error {
	b, err := readBody(w, r)
	if err != nil {
		return err
	}
	ids, err := bulkIDs(b)
	if err != nil {
		return err
	}
	var deleted int64
	err = inTx(r.Context(), func(q *tenantdb.Queries) error {
		var err error
		deleted, err = q.DeleteEquipmentTemplates(r.Context(), ids)
		return err
	})
	if err != nil {
		return remapFK(err)
	}
	return writeJSON(w, map[string]any{"deleted": deleted})
}
