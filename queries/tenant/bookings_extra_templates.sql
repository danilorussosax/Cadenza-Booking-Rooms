-- Template di prenotazione rapida (internal/api/bookingtemplatesapi,
-- routes/bookingTemplates.js della 1.x). booking_templates non è paranoid
-- (DELETE vero); rooms e buildings sì: l'include "room" è null se l'aula è
-- cancellata logicamente, "building" null se lo è l'edificio.

-- name: TplListByUser :many
-- BookingTemplate.findAll({ where: { userId }, include: room → building,
-- order: isFavorite DESC, name ASC }). I nomi sono unici per utente.
SELECT sqlc.embed(t),
  r.id AS room_id, r.name AS room_name, r.code AS room_code, r.floor AS room_floor,
  b.id AS building_id, b.name AS building_name
FROM booking_templates t
LEFT JOIN rooms r ON r.id = t."roomId" AND r."deletedAt" IS NULL
LEFT JOIN buildings b ON b.id = r."buildingId" AND b."deletedAt" IS NULL
WHERE t."userId" = $1
ORDER BY t."isFavorite" DESC, t.name ASC, t.id ASC;

-- name: TplByID :one
-- BookingTemplate.findByPk con l'include room → building.
SELECT sqlc.embed(t),
  r.id AS room_id, r.name AS room_name, r.code AS room_code, r.floor AS room_floor,
  b.id AS building_id, b.name AS building_name
FROM booking_templates t
LEFT JOIN rooms r ON r.id = t."roomId" AND r."deletedAt" IS NULL
LEFT JOIN buildings b ON b.id = r."buildingId" AND b."deletedAt" IS NULL
WHERE t.id = $1;

-- name: TplRoomExists :one
-- Room.findByPk(roomId) prima della creazione (aule cancellate escluse).
SELECT EXISTS (SELECT 1 FROM rooms WHERE id = $1 AND "deletedAt" IS NULL);

-- name: TplFavoriteCount :one
-- BookingTemplate.count dei favoriti dell'utente, escluso il template
-- exclude_id (0 = nessuno).
SELECT count(*)::int FROM booking_templates
WHERE "userId" = sqlc.arg('user_id') AND "isFavorite" = true AND id <> sqlc.arg('exclude_id');

-- name: TplInsert :one
-- BookingTemplate.create: createdAt/updatedAt dall'orologio dell'applicazione.
INSERT INTO booking_templates (
  "userId", name, "roomId", "dayOfWeek", "startMinutes", "durationMinutes", type, purpose,
  "isFavorite", "createdAt", "updatedAt"
) VALUES (
  sqlc.arg('user_id'), sqlc.arg('name'), sqlc.arg('room_id'), sqlc.arg('day_of_week'),
  sqlc.arg('start_minutes'), sqlc.arg('duration_minutes'), sqlc.arg('type')::enum_booking_templates_type,
  sqlc.narg('purpose'), sqlc.arg('is_favorite'), sqlc.arg('now'), sqlc.arg('now')
)
RETURNING id;

-- name: TplUpdate :exec
-- tpl.update(...): come Sequelize, updatedAt cambia solo se cambia almeno un
-- campo (save() senza modifiche non scrive nulla).
UPDATE booking_templates SET
  name = sqlc.arg('name')::varchar,
  "roomId" = sqlc.arg('room_id')::int,
  "dayOfWeek" = sqlc.arg('day_of_week')::int,
  "startMinutes" = sqlc.arg('start_minutes')::int,
  "durationMinutes" = sqlc.arg('duration_minutes')::int,
  type = sqlc.arg('type')::enum_booking_templates_type,
  purpose = sqlc.narg('purpose')::varchar,
  "isFavorite" = sqlc.arg('is_favorite')::boolean,
  "updatedAt" = CASE WHEN
      name IS DISTINCT FROM sqlc.arg('name')::varchar
      OR "roomId" IS DISTINCT FROM sqlc.arg('room_id')::int
      OR "dayOfWeek" IS DISTINCT FROM sqlc.arg('day_of_week')::int
      OR "startMinutes" IS DISTINCT FROM sqlc.arg('start_minutes')::int
      OR "durationMinutes" IS DISTINCT FROM sqlc.arg('duration_minutes')::int
      OR type IS DISTINCT FROM sqlc.arg('type')::enum_booking_templates_type
      OR purpose IS DISTINCT FROM sqlc.narg('purpose')::varchar
      OR "isFavorite" IS DISTINCT FROM sqlc.arg('is_favorite')::boolean
    THEN sqlc.arg('now')::pg_catalog.timestamptz ELSE "updatedAt" END
WHERE id = sqlc.arg('id');

-- name: TplDelete :exec
-- tpl.destroy(): booking_templates non è paranoid.
DELETE FROM booking_templates WHERE id = $1;
