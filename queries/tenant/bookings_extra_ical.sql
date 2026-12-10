-- Esportazione iCal delle prenotazioni (internal/api/icalapi,
-- GET /api/bookings/ical di routes/bookings/read.js della 1.x). users,
-- bookings, rooms e buildings sono paranoid.

-- name: IcalUserByTokenHash :one
-- User.findOne({ where: { icalTokenHash } }).
SELECT id, "isActive" FROM users
WHERE "icalTokenHash" = $1 AND "deletedAt" IS NULL
ORDER BY id
LIMIT 1;

-- name: IcalUserByID :one
-- User.findByPk del JWT: attivo e tokenVersion.
SELECT id, "isActive", "tokenVersion" FROM users WHERE id = $1 AND "deletedAt" IS NULL;

-- name: IcalBookings :many
-- Prenotazioni confermate dell'utente con inizio in [from, to], con aula ed
-- edificio (null se cancellati logicamente), per inizio.
SELECT b.id, b."roomId", b."startTime", b."endTime", b.type, b.purpose, b.notes, b."recurrenceId",
  r.id AS room_id, r.name AS room_name, r.floor AS room_floor,
  bu.id AS building_id, bu.name AS building_name
FROM bookings b
LEFT JOIN rooms r ON r.id = b."roomId" AND r."deletedAt" IS NULL
LEFT JOIN buildings bu ON bu.id = r."buildingId" AND bu."deletedAt" IS NULL
WHERE b."userId" = sqlc.arg('user_id') AND b.status = 'confirmed' AND b."deletedAt" IS NULL
  AND b."startTime" >= sqlc.arg('from_time') AND b."startTime" <= sqlc.arg('to_time')
ORDER BY b."startTime" ASC, b.id ASC;
