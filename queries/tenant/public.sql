-- API pubbliche del kiosk /display e della landing dell'istituto
-- (internal/api/publicapi), come backend/routes/public.js della 1.x.
--
-- Le tabelle paranoid della 1.x (bookings, users, rooms, buildings,
-- institutes, concert_info) escludono le righe con "deletedAt" valorizzato,
-- anche dentro gli include facoltativi (filtro nella clausola ON).

-- name: PublicDisplayBuildings :many
-- GET /api/public/display-config: edifici con il display attivo, per nome.
SELECT id, code, name, "displayIntervalSec", "displayBookingsEnabled",
  "displayConcertsDays", "displayConcertsEnabled", "displayConcertsCount",
  "displayConcertsIntervalSec", "displayAnnouncementsEnabled",
  "displayAnnouncementsCount", "displayAnnouncementsIntervalSec",
  "displayAnnouncementsPinnedOnly", "displayViewMode"
FROM buildings
WHERE "displayEnabled" = true AND "deletedAt" IS NULL
ORDER BY name ASC;

-- name: PublicConcerts :many
-- GET /api/public/concerts: concerti confermati con scheda (include
-- obbligatorio) che non sono finiti e iniziano entro l'orizzonte.
SELECT
  b.id, b."startTime", b."endTime",
  ci.title, ci.performers, ci.program, ci."posterUrl", ci."eventType",
  ci.description, ci.language,
  r.id AS room_id, r.name AS room_name, r.floor AS room_floor,
  bd.id AS building_id, bd.name AS building_name
FROM bookings b
JOIN concert_info ci ON ci."bookingId" = b.id AND ci."deletedAt" IS NULL
LEFT JOIN rooms r ON r.id = b."roomId" AND r."deletedAt" IS NULL
LEFT JOIN buildings bd ON bd.id = r."buildingId" AND bd."deletedAt" IS NULL
WHERE b.type = 'concerto' AND b.status = 'confirmed'
  AND b."endTime" > @now AND b."startTime" <= @horizon
  AND b."deletedAt" IS NULL
ORDER BY b."startTime" ASC, b.id ASC;

-- name: PublicAgendaBuildings :many
-- GET /api/public/agenda: tutti gli edifici, per nome, con l'istituto.
SELECT
  bd.id, bd.code, bd.name, bd.floors, bd."displayViewMode",
  i.id AS institute_id, i.name AS institute_name
FROM buildings bd
LEFT JOIN institutes i ON i.id = bd."instituteId" AND i."deletedAt" IS NULL
WHERE bd."deletedAt" IS NULL
ORDER BY bd.name ASC, bd.id ASC;

-- name: PublicAgendaRooms :many
-- GET /api/public/agenda: aule prenotabili degli edifici, per nome.
SELECT r.id, r."buildingId", r.name, r.code, r.floor, r.type, r.capacity
FROM rooms r
JOIN buildings bd ON bd.id = r."buildingId" AND bd."deletedAt" IS NULL
WHERE r."isBookable" = true AND r."deletedAt" IS NULL
ORDER BY r.name ASC, r.id ASC;

-- name: PublicAgendaBookings :many
-- GET /api/public/agenda: prenotazioni confermate che toccano l'intervallo,
-- con il prenotante (solo nome e ruolo) e il titolo del concerto.
SELECT
  b.id, b."roomId", b."startTime", b."endTime", b.type, b.purpose,
  u.id AS user_id, u."firstName" AS user_first_name, u."lastName" AS user_last_name,
  u.role AS user_role,
  ci.id AS concert_id, ci.title AS concert_title
FROM bookings b
LEFT JOIN users u ON u.id = b."userId" AND u."deletedAt" IS NULL
LEFT JOIN concert_info ci ON ci."bookingId" = b.id AND ci."deletedAt" IS NULL
WHERE b.status = 'confirmed'
  AND b."startTime" < @range_end AND b."endTime" > @range_start
  AND b."deletedAt" IS NULL
ORDER BY b."startTime" ASC, b.id ASC;

-- name: PublicStatsRoomsTotal :one
-- GET /api/public/stats: aule prenotabili con edificio e istituto esistenti.
SELECT count(DISTINCT r.id)::int AS n
FROM rooms r
JOIN buildings bd ON bd.id = r."buildingId" AND bd."deletedAt" IS NULL
JOIN institutes i ON i.id = bd."instituteId" AND i."deletedAt" IS NULL
WHERE r."isBookable" = true AND r."deletedAt" IS NULL;

-- name: PublicStatsBookings :many
-- GET /api/public/stats: prenotazioni confermate che toccano l'intervallo,
-- con aula ed edificio. La 1.x non ordina: qui l'ordine fisico delle righe
-- (ctid), quello di una scansione sequenziale, da cui dipendono i pari merito
-- di topRooms e byType.
SELECT
  b.id, b."roomId", b."startTime", b."endTime", b.type, b.purpose,
  r.id AS room_id, r.name AS room_name,
  bd.id AS building_id, bd.name AS building_name
FROM bookings b
LEFT JOIN rooms r ON r.id = b."roomId" AND r."deletedAt" IS NULL
LEFT JOIN buildings bd ON bd.id = r."buildingId" AND bd."deletedAt" IS NULL
WHERE b.status = 'confirmed'
  AND b."startTime" < @range_end AND b."endTime" > @range_start
  AND b."deletedAt" IS NULL
ORDER BY (b.ctid::text::point)[0], (b.ctid::text::point)[1];
