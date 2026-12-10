-- Struttura: le rotte di /api/structure/* aggiunte dopo le prime letture e
-- scritture (internal/api/structureapi, reads_extra.go e csv.go):
-- dettaglio e ricerca delle aule, panoramica dei QR, impostazioni di
-- check-in e dei moduli in lettura, attrezzature e dotazioni in lettura,
-- istituti con la struttura annidata, import ed export CSV.
--
-- Come in structure.sql: tutte le tabelle tranne equipment_templates e
-- course_levels sono paranoid nella 1.x, anche dentro gli include.

-- name: ExtraGetRoom :one
-- Aula per id (qrToken non esce mai nel JSON: newRoom non lo copia).
SELECT * FROM rooms WHERE id = $1 AND "deletedAt" IS NULL;

-- name: ExtraSearchRooms :many
-- GET /api/structure/rooms/search: aule prenotabili con l'edificio non
-- cancellato (INNER JOIN). type si confronta come testo: un valore fuori
-- dall'ENUM non trova nulla (la 1.x risponde 500 per l'errore di cast).
SELECT sqlc.embed(r), sqlc.embed(b)
FROM rooms r
JOIN buildings b ON b.id = r."buildingId" AND b."deletedAt" IS NULL
WHERE r."deletedAt" IS NULL
  AND r."isBookable" = true
  AND (sqlc.narg('building_id')::int IS NULL OR r."buildingId" = sqlc.narg('building_id')::int)
  AND (sqlc.narg('room_type')::text IS NULL OR r.type::text = sqlc.narg('room_type')::text)
  AND (sqlc.arg('min_capacity')::float8 <= 0 OR r.capacity >= sqlc.arg('min_capacity')::float8)
ORDER BY r.name ASC, r.id ASC;

-- name: ExtraBusyRoomIDs :many
-- Aule con almeno una prenotazione confermata sovrapposta a [from, to).
SELECT DISTINCT "roomId" FROM bookings
WHERE "roomId" = ANY(sqlc.arg('room_ids')::int[])
  AND status = 'confirmed'
  AND "deletedAt" IS NULL
  AND "startTime" < sqlc.arg('range_to')
  AND "endTime" > sqlc.arg('range_from');

-- name: ExtraQrOverview :many
-- GET /api/structure/rooms/qr-overview: aule con l'edificio (LEFT JOIN: null
-- se cancellato), per nome dell'edificio (NULL in fondo) e dell'aula.
SELECT r.id, r.name, r.code, r."requireCheckIn", r."qrToken", r."updatedAt",
       b.id AS building_id, b.name AS building_name, b."checkInDefault" AS building_check_in_default
FROM rooms r
LEFT JOIN buildings b ON b.id = r."buildingId" AND b."deletedAt" IS NULL
WHERE r."deletedAt" IS NULL
ORDER BY b.name ASC, r.name ASC, r.id ASC;

-- name: ExtraBuildingsCheckIn :many
-- GET /api/structure/buildings/checkin-defaults: edifici con il numero di
-- aule e di aule con un valore proprio di requireCheckIn (non NULL).
SELECT b.id, b.name, b.code, b."checkInDefault",
       count(r.id)::int AS rooms_total,
       count(r."requireCheckIn")::int AS rooms_with_override
FROM buildings b
LEFT JOIN rooms r ON r."buildingId" = b.id AND r."deletedAt" IS NULL
WHERE b."deletedAt" IS NULL
GROUP BY b.id
ORDER BY b.name ASC, b.id ASC;

-- name: ExtraFirstInstitute :one
-- Il "singleton" della 1.x: il primo istituto per id.
SELECT * FROM institutes WHERE "deletedAt" IS NULL ORDER BY id ASC LIMIT 1;

-- name: ExtraGetInstitute :one
SELECT * FROM institutes WHERE id = $1 AND "deletedAt" IS NULL;

-- name: ExtraListInstitutes :many
SELECT * FROM institutes WHERE "deletedAt" IS NULL ORDER BY name ASC, id ASC;

-- name: ExtraBuildingsByInstituteIDs :many
-- Edifici (include "buildings") degli istituti indicati, per nome.
SELECT * FROM buildings
WHERE "instituteId" = ANY(sqlc.arg('institute_ids')::int[]) AND "deletedAt" IS NULL
ORDER BY "instituteId", name ASC, id ASC;

-- name: ExtraListEquipment :many
-- GET /api/structure/equipment. room_ids NULL = nessun filtro.
SELECT * FROM equipment
WHERE "deletedAt" IS NULL
  AND (sqlc.narg('room_ids')::int[] IS NULL OR "roomId" = ANY(sqlc.narg('room_ids')::int[]))
ORDER BY name ASC, id ASC;

-- name: ExtraRoomsByIDs :many
-- Aule (include "room" di un'attrezzatura).
SELECT * FROM rooms WHERE id = ANY(sqlc.arg('ids')::int[]) AND "deletedAt" IS NULL;

-- name: ExtraListEquipmentTemplates :many
SELECT * FROM equipment_templates ORDER BY name ASC, id ASC;

-- name: ExtraTemplateByName :one
SELECT * FROM equipment_templates WHERE name = $1 LIMIT 1;

-- name: ExtraFindBuildingByName :one
-- findOrCreate dell'import: stesso istituto e stesso nome (esatto).
SELECT * FROM buildings
WHERE "instituteId" = sqlc.arg('institute_id') AND name = sqlc.arg('name') AND "deletedAt" IS NULL
ORDER BY id
LIMIT 1;

-- name: ExtraFindRoomByName :one
SELECT * FROM rooms
WHERE "buildingId" = sqlc.arg('building_id') AND name = sqlc.arg('name') AND "deletedAt" IS NULL
ORDER BY id
LIMIT 1;

-- name: ExtraFindEquipmentByName :one
SELECT * FROM equipment
WHERE "roomId" = sqlc.arg('room_id') AND name = sqlc.arg('name') AND "deletedAt" IS NULL
ORDER BY id
LIMIT 1;
