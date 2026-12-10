-- Prenotazioni in sola lettura (internal/api/bookingsreadapi): lista con
-- filtri e paginazione, dettaglio, disponibilità di un'aula in un giorno e
-- consumo delle ore dell'utente (usage/me).
--
-- Come in structure.sql, gli include di Sequelize (user, room → building →
-- institute, equipment, concertInfo) si ricostruiscono in Go con una query
-- per lotto ("= ANY($1)" sugli id della pagina): il numero di query non
-- dipende dal numero di prenotazioni.
--
-- bookings, users, rooms, buildings, equipment, concert_info e
-- booking_quotas sono paranoid nella 1.x: le righe con "deletedAt"
-- valorizzato non esistono, nemmeno dentro gli include (l'include diventa
-- null). booking_rules non è paranoid.
--
-- Le colonne di bookings sono elencate una per una: "checkInToken" è una
-- colonna morta della 1.x (fuori dal modello) e non deve uscire.

-- name: CountBookings :one
-- X-Total-Count di GET /api/bookings: stessi filtri di ListBookings. Ogni
-- filtro NULL non si applica. status è confrontato come testo: un valore
-- fuori dall'ENUM non trova nulla invece di far fallire la query.
SELECT count(*)
FROM bookings b
WHERE b."deletedAt" IS NULL
  AND (sqlc.narg('from')::timestamptz IS NULL OR b."startTime" >= sqlc.narg('from')::timestamptz)
  AND (sqlc.narg('to')::timestamptz IS NULL OR b."endTime" <= sqlc.narg('to')::timestamptz)
  AND (sqlc.narg('room_id')::bigint IS NULL OR b."roomId" = sqlc.narg('room_id')::bigint)
  AND (sqlc.narg('status')::text IS NULL OR b.status::text = sqlc.narg('status')::text)
  AND (sqlc.narg('user_id')::bigint IS NULL OR b."userId" = sqlc.narg('user_id')::bigint);

-- name: ListBookings :many
-- GET /api/bookings: una pagina in ordine di inizio. La 1.x ordina solo per
-- "startTime"; l'id come secondo criterio rende stabile la paginazione fra
-- prenotazioni che iniziano insieme.
SELECT b.id, b."userId", b."roomId", b."startTime", b."endTime", b.purpose, b.type,
       b.status, b.notes, b."cancelledAt", b."cancelReason", b."reminderSentAt",
       b."checkedInAt", b."autoCancelledAt", b."recurrenceId", b.origin,
       b."createdAt", b."updatedAt", b."deletedAt"
FROM bookings b
WHERE b."deletedAt" IS NULL
  AND (sqlc.narg('from')::timestamptz IS NULL OR b."startTime" >= sqlc.narg('from')::timestamptz)
  AND (sqlc.narg('to')::timestamptz IS NULL OR b."endTime" <= sqlc.narg('to')::timestamptz)
  AND (sqlc.narg('room_id')::bigint IS NULL OR b."roomId" = sqlc.narg('room_id')::bigint)
  AND (sqlc.narg('status')::text IS NULL OR b.status::text = sqlc.narg('status')::text)
  AND (sqlc.narg('user_id')::bigint IS NULL OR b."userId" = sqlc.narg('user_id')::bigint)
ORDER BY b."startTime" ASC, b.id ASC
LIMIT sqlc.arg('lim')::int OFFSET sqlc.arg('off')::int;

-- name: GetBooking :one
-- GET /api/bookings/{id}.
SELECT b.id, b."userId", b."roomId", b."startTime", b."endTime", b.purpose, b.type,
       b.status, b.notes, b."cancelledAt", b."cancelReason", b."reminderSentAt",
       b."checkedInAt", b."autoCancelledAt", b."recurrenceId", b.origin,
       b."createdAt", b."updatedAt", b."deletedAt"
FROM bookings b
WHERE b.id = $1 AND b."deletedAt" IS NULL;

-- name: ListConfirmedBookingsForRoomDay :many
-- GET /api/bookings/availability/{roomId}: le prenotazioni confermate
-- dell'aula che iniziano nel giorno istituzionale [day_start, day_end].
SELECT b.id, b."userId", b."roomId", b."startTime", b."endTime", b.purpose, b.type,
       b.status, b.notes, b."cancelledAt", b."cancelReason", b."reminderSentAt",
       b."checkedInAt", b."autoCancelledAt", b."recurrenceId", b.origin,
       b."createdAt", b."updatedAt", b."deletedAt"
FROM bookings b
WHERE b."deletedAt" IS NULL
  AND b."roomId" = sqlc.arg('room_id')::bigint
  AND b.status = 'confirmed'
  AND b."startTime" >= sqlc.arg('day_start')::timestamptz
  AND b."startTime" <= sqlc.arg('day_end')::timestamptz
ORDER BY b."startTime" ASC, b.id ASC;

-- name: ListUsersForBookings :many
-- Include "user" delle prenotazioni: solo le colonne che la 1.x espone
-- (il chiamante sceglie quali serializzare).
SELECT id, "firstName", "lastName", email, role, matricola
FROM users
WHERE id = ANY(sqlc.arg('ids')::int[]) AND "deletedAt" IS NULL;

-- name: ListRoomsByIDs :many
-- Include "room" delle prenotazioni.
SELECT * FROM rooms
WHERE id = ANY(sqlc.arg('ids')::int[]) AND "deletedAt" IS NULL;

-- name: ListBuildingsByIDs :many
-- Include "building" delle aule.
SELECT * FROM buildings
WHERE id = ANY(sqlc.arg('ids')::int[]) AND "deletedAt" IS NULL;

-- name: ListConcertTitlesByBookingIDs :many
-- Include "concertInfo" (solo il titolo) di GET /api/bookings. "bookingId" è
-- UNIQUE: al più una riga per prenotazione.
SELECT "bookingId", title
FROM concert_info
WHERE "bookingId" = ANY(sqlc.arg('booking_ids')::int[]) AND "deletedAt" IS NULL;

-- name: GetBookingRuleForRole :one
-- usage/me: la regola del ruolo (BookingRule.findOne, senza ordine nella 1.x:
-- qui la prima per id).
SELECT * FROM booking_rules
WHERE role::text = sqlc.arg('role')::text
ORDER BY id ASC
LIMIT 1;

-- name: ListQuotaBookingsInRange :many
-- usage/me: prenotazioni confermate dell'utente che iniziano in
-- [from, to] e contano per le quote (origin diverso da 'monte_ore', come
-- COUNTS_TOWARD_QUOTAS della 1.x).
SELECT b.id, b."roomId", b."startTime", b."endTime"
FROM bookings b
WHERE b."deletedAt" IS NULL
  AND b."userId" = sqlc.arg('user_id')::bigint
  AND b.status = 'confirmed'
  AND b.origin <> 'monte_ore'
  AND b."startTime" >= sqlc.arg('from')::timestamptz
  AND b."startTime" <= sqlc.arg('to')::timestamptz
ORDER BY b."startTime" ASC, b.id ASC;

-- name: ListActiveQuotasForRole :many
-- usage/me: quote attive del ruolo (la 1.x non le ordina: qui per id).
SELECT * FROM booking_quotas
WHERE role::text = sqlc.arg('role')::text AND "isActive" = true AND "deletedAt" IS NULL
ORDER BY id ASC;

-- name: ListRoomTypesByIDs :many
-- usage/me: tipo delle aule toccate dalle prenotazioni.
SELECT id, type FROM rooms
WHERE id = ANY(sqlc.arg('ids')::int[]) AND "deletedAt" IS NULL;

-- name: ListEquipmentTypesByRoomIDs :many
-- usage/me: tipi di attrezzatura delle aule toccate dalle prenotazioni.
SELECT "roomId", type FROM equipment
WHERE "roomId" = ANY(sqlc.arg('room_ids')::int[]) AND "deletedAt" IS NULL
ORDER BY "roomId", id;
