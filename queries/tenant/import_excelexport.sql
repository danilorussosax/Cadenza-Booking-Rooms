-- Export Excel di continuità operativa (services/excelExporter.js della
-- 1.x): prenotazioni confermate della finestra e griglia del giorno per
-- edificio. bookings, rooms, buildings, users e concert_info sono paranoid:
-- negli include la 1.x mette "deletedAt" IS NULL nella condizione di join.

-- name: ExpBookingsWindow :many
-- Foglio "Prenotazioni": confermate con inizio nella finestra, per inizio.
SELECT b.id, b."startTime", b."endTime", b.type, b.status,
  r.name AS room_name, bu.name AS building_name,
  u.id AS user_id, u."firstName" AS user_first_name, u."lastName" AS user_last_name, u.role AS user_role
FROM bookings b
LEFT JOIN rooms r ON r.id = b."roomId" AND r."deletedAt" IS NULL
LEFT JOIN buildings bu ON bu.id = r."buildingId" AND bu."deletedAt" IS NULL
LEFT JOIN users u ON u.id = b."userId" AND u."deletedAt" IS NULL
WHERE b."deletedAt" IS NULL AND b.status = 'confirmed'
  AND b."startTime" BETWEEN sqlc.arg('from_time') AND sqlc.arg('to_time')
ORDER BY b."startTime", (b.ctid::text::point)[0], (b.ctid::text::point)[1];

-- name: ExpBuildings :many
SELECT id, name, floors FROM buildings WHERE "deletedAt" IS NULL
ORDER BY name, (ctid::text::point)[0], (ctid::text::point)[1];

-- name: ExpBookableRooms :many
SELECT id, "buildingId", name, floor FROM rooms
WHERE "deletedAt" IS NULL AND "isBookable" = true
ORDER BY name, (ctid::text::point)[0], (ctid::text::point)[1];

-- name: ExpDayBookings :many
-- Prenotazioni confermate che toccano il giorno, con autore e concerto.
SELECT b.id, b."roomId", b."startTime", b."endTime", b.type,
  u.id AS user_id, u."firstName" AS user_first_name, u."lastName" AS user_last_name, u.role AS user_role,
  c.title AS concert_title
FROM bookings b
LEFT JOIN users u ON u.id = b."userId" AND u."deletedAt" IS NULL
LEFT JOIN concert_info c ON c."bookingId" = b.id AND c."deletedAt" IS NULL
WHERE b."deletedAt" IS NULL AND b.status = 'confirmed'
  AND b."startTime" < sqlc.arg('day_end') AND b."endTime" > sqlc.arg('day_start')
ORDER BY b."startTime", (b.ctid::text::point)[0], (b.ctid::text::point)[1];
