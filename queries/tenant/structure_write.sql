-- Scritture della struttura e dei corsi (internal/api/structureapi): edifici,
-- aule, attrezzature, dotazioni, istituti, impostazioni dei moduli e del
-- check-in, corsi e livelli, con le cancellazioni a cascata di
-- services/removal.js della 1.x.
--
-- Le modifiche sono "leggi, cambia in Go, riscrivi": la riga si legge con
-- FOR UPDATE nella transazione della richiesta e si riscrive per intero solo
-- se un campo è cambiato (save() di Sequelize non scrive nulla altrimenti).
-- Gli istanti arrivano dal chiamante (orologio dell'applicazione, al
-- millisecondo come Sequelize).
--
-- Soft delete come la 1.x:
--   - destroy() su un'istanza (DELETE di un singolo istituto, attrezzatura o
--     corso) imposta "deletedAt" e "updatedAt";
--   - Model.destroy({ where }) in blocco (edifici, aule, prenotazioni, bulk
--     dei corsi) imposta solo "deletedAt" e non tocca le righe già cancellate;
--   - equipment_templates e course_levels non sono paranoid: DELETE vero.

-- ---------------------------------------------------------------------------
-- Edifici
-- ---------------------------------------------------------------------------

-- name: LockBuilding :one
SELECT * FROM buildings WHERE id = $1 AND "deletedAt" IS NULL FOR UPDATE;

-- name: InsertBuilding :one
INSERT INTO buildings (
  "instituteId", name, code, address, floors, description, "displayEnabled",
  "displayIntervalSec", "displayConcertsDays", "displayConcertsEnabled",
  "displayConcertsCount", "displayConcertsIntervalSec", "displayBookingsEnabled",
  "displayAnnouncementsEnabled", "displayAnnouncementsCount",
  "displayAnnouncementsIntervalSec", "displayAnnouncementsPinnedOnly",
  "displayViewMode", "checkInDefault", "createdAt", "updatedAt"
) VALUES (
  sqlc.arg('institute_id'), sqlc.arg('name'), sqlc.narg('code'), sqlc.narg('address'),
  sqlc.arg('floors'), sqlc.narg('description'), sqlc.arg('display_enabled'),
  sqlc.arg('display_interval_sec'), sqlc.arg('display_concerts_days'),
  sqlc.arg('display_concerts_enabled'), sqlc.arg('display_concerts_count'),
  sqlc.arg('display_concerts_interval_sec'), sqlc.arg('display_bookings_enabled'),
  sqlc.arg('display_announcements_enabled'), sqlc.arg('display_announcements_count'),
  sqlc.arg('display_announcements_interval_sec'), sqlc.arg('display_announcements_pinned_only'),
  sqlc.arg('display_view_mode')::"enum_buildings_displayViewMode", sqlc.arg('check_in_default'),
  sqlc.arg('now'), sqlc.arg('now')
)
RETURNING *;

-- name: UpdateBuilding :one
UPDATE buildings SET
  "instituteId" = sqlc.arg('institute_id'),
  name = sqlc.arg('name'),
  code = sqlc.narg('code'),
  address = sqlc.narg('address'),
  floors = sqlc.arg('floors'),
  description = sqlc.narg('description'),
  "displayEnabled" = sqlc.arg('display_enabled'),
  "displayIntervalSec" = sqlc.arg('display_interval_sec'),
  "displayConcertsDays" = sqlc.arg('display_concerts_days'),
  "displayConcertsEnabled" = sqlc.arg('display_concerts_enabled'),
  "displayConcertsCount" = sqlc.arg('display_concerts_count'),
  "displayConcertsIntervalSec" = sqlc.arg('display_concerts_interval_sec'),
  "displayBookingsEnabled" = sqlc.arg('display_bookings_enabled'),
  "displayAnnouncementsEnabled" = sqlc.arg('display_announcements_enabled'),
  "displayAnnouncementsCount" = sqlc.arg('display_announcements_count'),
  "displayAnnouncementsIntervalSec" = sqlc.arg('display_announcements_interval_sec'),
  "displayAnnouncementsPinnedOnly" = sqlc.arg('display_announcements_pinned_only'),
  "displayViewMode" = sqlc.arg('display_view_mode')::"enum_buildings_displayViewMode",
  "checkInDefault" = sqlc.arg('check_in_default'),
  "updatedAt" = sqlc.arg('now')
WHERE id = sqlc.arg('id')
RETURNING *;

-- name: CountBuildingRoomsCheckIn :one
-- Aule dell'edificio e quante hanno un override di requireCheckIn
-- (PATCH /buildings/:id/checkin-default).
SELECT count(*)::int AS rooms_total,
       count(*) FILTER (WHERE "requireCheckIn" IS NOT NULL)::int AS rooms_with_override
FROM rooms
WHERE "buildingId" = $1 AND "deletedAt" IS NULL;

-- name: ListBuildingIDsByInstitute :many
SELECT id FROM buildings
WHERE "instituteId" = $1 AND "deletedAt" IS NULL
ORDER BY id;

-- name: SoftDeleteBuildings :execrows
UPDATE buildings SET "deletedAt" = sqlc.arg('now')::pg_catalog.timestamptz
WHERE id = ANY(sqlc.arg('ids')::int[]) AND "deletedAt" IS NULL;

-- ---------------------------------------------------------------------------
-- Aule
-- ---------------------------------------------------------------------------

-- name: LockRoom :one
SELECT * FROM rooms WHERE id = $1 AND "deletedAt" IS NULL FOR UPDATE;

-- name: InsertRoom :one
INSERT INTO rooms (
  "buildingId", name, code, floor, capacity, type, "allowedRoles",
  "allowedCourseIds", "isBookable", "requireCheckIn", "requiresApproval",
  notes, "createdAt", "updatedAt"
) VALUES (
  sqlc.arg('building_id'), sqlc.arg('name'), sqlc.narg('code'), sqlc.arg('floor'),
  sqlc.narg('capacity'), sqlc.narg('type')::enum_rooms_type, sqlc.narg('allowed_roles'),
  sqlc.narg('allowed_course_ids'), sqlc.narg('is_bookable'), sqlc.narg('require_check_in'),
  sqlc.arg('requires_approval'), sqlc.narg('notes'), sqlc.arg('now'), sqlc.arg('now')
)
RETURNING *;

-- name: UpdateRoom :one
-- photoUrl e qrToken hanno rotte dedicate e qui non cambiano.
UPDATE rooms SET
  "buildingId" = sqlc.arg('building_id'),
  name = sqlc.arg('name'),
  code = sqlc.narg('code'),
  floor = sqlc.arg('floor'),
  capacity = sqlc.narg('capacity'),
  type = sqlc.narg('type')::enum_rooms_type,
  "allowedRoles" = sqlc.narg('allowed_roles'),
  "allowedCourseIds" = sqlc.narg('allowed_course_ids'),
  "isBookable" = sqlc.narg('is_bookable'),
  "requireCheckIn" = sqlc.narg('require_check_in'),
  "requiresApproval" = sqlc.arg('requires_approval'),
  notes = sqlc.narg('notes'),
  "updatedAt" = sqlc.arg('now')
WHERE id = sqlc.arg('id')
RETURNING *;

-- name: SetRoomPhoto :one
UPDATE rooms SET "photoUrl" = sqlc.narg('photo_url'), "updatedAt" = sqlc.arg('now')
WHERE id = sqlc.arg('id')
RETURNING *;

-- name: SetRoomQrToken :one
UPDATE rooms SET "qrToken" = sqlc.arg('qr_token'), "updatedAt" = sqlc.arg('now')
WHERE id = sqlc.arg('id') AND "deletedAt" IS NULL
RETURNING id, "updatedAt";

-- name: ListRoomIDs :many
-- Tutte le aule non cancellate (rigenerazione in blocco dei QR).
SELECT id FROM rooms WHERE "deletedAt" IS NULL ORDER BY id FOR UPDATE;

-- name: SetRoomQrTokens :execrows
-- Un token per aula: ids[i] riceve tokens[i].
UPDATE rooms SET "qrToken" = t.token, "updatedAt" = sqlc.arg('now')
FROM (SELECT unnest(sqlc.arg('ids')::int[]) AS id, unnest(sqlc.arg('tokens')::text[]) AS token) AS t
WHERE rooms.id = t.id AND rooms."deletedAt" IS NULL;

-- name: ListRoomsForRemovalByIDs :many
-- Aule da rimuovere e le loro foto (da cancellare dal disco dopo il commit).
SELECT id, "photoUrl" FROM rooms
WHERE id = ANY(sqlc.arg('ids')::int[]) AND "deletedAt" IS NULL
ORDER BY id;

-- name: ListRoomsForRemovalByBuildings :many
SELECT id, "photoUrl" FROM rooms
WHERE "buildingId" = ANY(sqlc.arg('building_ids')::int[]) AND "deletedAt" IS NULL
ORDER BY id;

-- name: SoftDeleteRooms :execrows
UPDATE rooms SET "deletedAt" = sqlc.arg('now')::pg_catalog.timestamptz
WHERE id = ANY(sqlc.arg('ids')::int[]) AND "deletedAt" IS NULL;

-- name: SoftDeleteBookingsOfRooms :execrows
-- Politica 'purge' di removal.js: Booking.destroy in blocco (soft delete,
-- nessuna mail, nessuna lista d'attesa), qualunque sia lo stato.
UPDATE bookings SET "deletedAt" = sqlc.arg('now')::pg_catalog.timestamptz
WHERE "roomId" = ANY(sqlc.arg('room_ids')::int[]) AND "deletedAt" IS NULL;

-- ---------------------------------------------------------------------------
-- Attrezzature e dotazioni
-- ---------------------------------------------------------------------------

-- name: LockEquipment :one
SELECT * FROM equipment WHERE id = $1 AND "deletedAt" IS NULL FOR UPDATE;

-- name: InsertEquipment :one
INSERT INTO equipment (
  "roomId", name, type, brand, model, quantity, "serialNumber", notes,
  "isWorking", "createdAt", "updatedAt"
) VALUES (
  sqlc.arg('room_id'), sqlc.arg('name'), sqlc.narg('type')::enum_equipment_type,
  sqlc.narg('brand'), sqlc.narg('model'), sqlc.narg('quantity'),
  sqlc.narg('serial_number'), sqlc.narg('notes'), sqlc.narg('is_working'),
  sqlc.arg('now'), sqlc.arg('now')
)
RETURNING *;

-- name: UpdateEquipment :one
UPDATE equipment SET
  "roomId" = sqlc.arg('room_id'),
  name = sqlc.arg('name'),
  type = sqlc.narg('type')::enum_equipment_type,
  brand = sqlc.narg('brand'),
  model = sqlc.narg('model'),
  quantity = sqlc.narg('quantity'),
  "serialNumber" = sqlc.narg('serial_number'),
  notes = sqlc.narg('notes'),
  "isWorking" = sqlc.narg('is_working'),
  "updatedAt" = sqlc.arg('now')
WHERE id = sqlc.arg('id')
RETURNING *;

-- name: SoftDeleteEquipment :exec
UPDATE equipment SET "deletedAt" = sqlc.arg('now')::pg_catalog.timestamptz, "updatedAt" = sqlc.arg('now')
WHERE id = sqlc.arg('id');

-- name: LockEquipmentTemplate :one
SELECT * FROM equipment_templates WHERE id = $1 FOR UPDATE;

-- name: InsertEquipmentTemplate :one
INSERT INTO equipment_templates (name, type, "createdAt", "updatedAt")
VALUES (sqlc.arg('name'), sqlc.arg('type')::enum_equipment_templates_type, sqlc.arg('now'), sqlc.arg('now'))
RETURNING *;

-- name: UpdateEquipmentTemplate :one
UPDATE equipment_templates SET
  name = sqlc.arg('name'),
  type = sqlc.narg('type')::enum_equipment_templates_type,
  "updatedAt" = sqlc.arg('now')
WHERE id = sqlc.arg('id')
RETURNING *;

-- name: DeleteEquipmentTemplate :exec
DELETE FROM equipment_templates WHERE id = $1;

-- name: DeleteEquipmentTemplates :execrows
DELETE FROM equipment_templates WHERE id = ANY(sqlc.arg('ids')::int[]);

-- ---------------------------------------------------------------------------
-- Istituti e impostazioni
-- ---------------------------------------------------------------------------

-- name: LockInstitute :one
SELECT * FROM institutes WHERE id = $1 AND "deletedAt" IS NULL FOR UPDATE;

-- name: LockFirstInstitute :one
-- Il "singleton" delle impostazioni: Institute.findOne({ order: [['id','ASC']] }).
SELECT * FROM institutes WHERE "deletedAt" IS NULL ORDER BY id ASC LIMIT 1 FOR UPDATE;

-- name: InsertInstitute :one
INSERT INTO institutes (
  name, code, address, city, country, timezone, description, "logoUrl",
  "appIconUrl", copyright, "legalName", "vatNumber", "fiscalCode", "pecEmail",
  "contactEmail", "dpoName", "dpoEmail", "jurisdictionCity", "subProcessors",
  "checkInRequireInstituteNetwork", "instituteNetworkCidrs",
  "moduleMonteOreEnabled", "moduleInstrumentLoansEnabled",
  "initialSetupLinkTtlDays", "createdAt", "updatedAt"
) VALUES (
  sqlc.arg('name'), sqlc.narg('code'), sqlc.narg('address'), sqlc.narg('city'),
  sqlc.narg('country'), sqlc.narg('timezone'), sqlc.narg('description'),
  sqlc.narg('logo_url'), sqlc.narg('app_icon_url'), sqlc.narg('copyright'),
  sqlc.narg('legal_name'), sqlc.narg('vat_number'), sqlc.narg('fiscal_code'),
  sqlc.narg('pec_email'), sqlc.narg('contact_email'), sqlc.narg('dpo_name'),
  sqlc.narg('dpo_email'), sqlc.narg('jurisdiction_city'), sqlc.narg('sub_processors'),
  sqlc.arg('check_in_require_institute_network'), sqlc.arg('institute_network_cidrs'),
  sqlc.arg('module_monte_ore_enabled'), sqlc.arg('module_instrument_loans_enabled'),
  sqlc.arg('initial_setup_link_ttl_days'), sqlc.arg('now'), sqlc.arg('now')
)
RETURNING *;

-- name: UpdateInstitute :one
UPDATE institutes SET
  name = sqlc.arg('name'),
  code = sqlc.narg('code'),
  address = sqlc.narg('address'),
  city = sqlc.narg('city'),
  country = sqlc.narg('country'),
  timezone = sqlc.narg('timezone'),
  description = sqlc.narg('description'),
  "logoUrl" = sqlc.narg('logo_url'),
  "appIconUrl" = sqlc.narg('app_icon_url'),
  copyright = sqlc.narg('copyright'),
  "legalName" = sqlc.narg('legal_name'),
  "vatNumber" = sqlc.narg('vat_number'),
  "fiscalCode" = sqlc.narg('fiscal_code'),
  "pecEmail" = sqlc.narg('pec_email'),
  "contactEmail" = sqlc.narg('contact_email'),
  "dpoName" = sqlc.narg('dpo_name'),
  "dpoEmail" = sqlc.narg('dpo_email'),
  "jurisdictionCity" = sqlc.narg('jurisdiction_city'),
  "subProcessors" = sqlc.narg('sub_processors'),
  "checkInRequireInstituteNetwork" = sqlc.arg('check_in_require_institute_network'),
  "instituteNetworkCidrs" = sqlc.arg('institute_network_cidrs'),
  "moduleMonteOreEnabled" = sqlc.arg('module_monte_ore_enabled'),
  "moduleInstrumentLoansEnabled" = sqlc.arg('module_instrument_loans_enabled'),
  "updatedAt" = sqlc.arg('now')
WHERE id = sqlc.arg('id')
RETURNING *;

-- name: SoftDeleteInstitute :exec
UPDATE institutes SET "deletedAt" = sqlc.arg('now')::pg_catalog.timestamptz, "updatedAt" = sqlc.arg('now')
WHERE id = sqlc.arg('id');

-- ---------------------------------------------------------------------------
-- Corsi e livelli
-- ---------------------------------------------------------------------------

-- name: LockCourse :one
SELECT * FROM courses WHERE id = $1 AND "deletedAt" IS NULL FOR UPDATE;

-- name: InsertCourse :one
INSERT INTO courses (
  code, name, department, levels, description, "isActive", "createdAt", "updatedAt"
) VALUES (
  sqlc.arg('code'), sqlc.arg('name'), sqlc.narg('department'), sqlc.narg('levels'),
  sqlc.narg('description'), sqlc.narg('is_active'), sqlc.arg('now'), sqlc.arg('now')
)
RETURNING *;

-- name: UpdateCourse :one
UPDATE courses SET
  code = sqlc.arg('code'),
  name = sqlc.arg('name'),
  department = sqlc.narg('department'),
  levels = sqlc.narg('levels'),
  description = sqlc.narg('description'),
  "isActive" = sqlc.narg('is_active'),
  "updatedAt" = sqlc.arg('now')
WHERE id = sqlc.arg('id')
RETURNING *;

-- name: DetachUsersFromCourses :execrows
-- User.update({ courseId: null }) in blocco: solo gli utenti non cancellati,
-- con "updatedAt".
UPDATE users SET "courseId" = NULL, "updatedAt" = sqlc.arg('now')
WHERE "courseId" = ANY(sqlc.arg('course_ids')::int[]) AND "deletedAt" IS NULL;

-- name: SoftDeleteCourse :exec
UPDATE courses SET "deletedAt" = sqlc.arg('now')::pg_catalog.timestamptz, "updatedAt" = sqlc.arg('now')
WHERE id = sqlc.arg('id');

-- name: SoftDeleteCourses :execrows
UPDATE courses SET "deletedAt" = sqlc.arg('now')::pg_catalog.timestamptz
WHERE id = ANY(sqlc.arg('ids')::int[]) AND "deletedAt" IS NULL;

-- name: LockCourseLevel :one
SELECT * FROM course_levels WHERE id = $1 FOR UPDATE;

-- name: InsertCourseLevel :one
INSERT INTO course_levels (code, name, "sortOrder", "createdAt", "updatedAt")
VALUES (sqlc.arg('code'), sqlc.arg('name'), sqlc.narg('sort_order'), sqlc.arg('now'), sqlc.arg('now'))
RETURNING *;

-- name: UpdateCourseLevel :one
UPDATE course_levels SET
  code = sqlc.arg('code'),
  name = sqlc.arg('name'),
  "sortOrder" = sqlc.narg('sort_order'),
  "updatedAt" = sqlc.arg('now')
WHERE id = sqlc.arg('id')
RETURNING *;

-- name: DeleteCourseLevel :exec
DELETE FROM course_levels WHERE id = $1;

-- name: DeleteCourseLevels :execrows
DELETE FROM course_levels WHERE id = ANY(sqlc.arg('ids')::int[]);
