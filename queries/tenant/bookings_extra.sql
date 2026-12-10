-- Prenotazioni: check-in, concerti, approvazioni, azioni admin, serie
-- ricorrenti (internal/api/bookingsextraapi, internal/booking/lifecycle).
-- Prefisso Bx. Le tabelle paranoid della 1.x (bookings, rooms, buildings,
-- users, institutes, concert_info) escludono sempre le righe con
-- "deletedAt", come gli include di Sequelize.

-- name: BxCheckInRoom :one
-- Room.scope('withQrToken') con l'edificio (solo id e checkInDefault).
SELECT r.id, r."qrToken", r."requireCheckIn", b."checkInDefault" AS building_check_in_default
FROM rooms r
LEFT JOIN buildings b ON b.id = r."buildingId" AND b."deletedAt" IS NULL
WHERE r.id = $1 AND r."deletedAt" IS NULL;

-- name: BxInstituteNetwork :one
-- Institute.findOne ordinato per id: restrizione del check-in alla rete.
SELECT "checkInRequireInstituteNetwork", "instituteNetworkCidrs"
FROM institutes
WHERE "deletedAt" IS NULL
ORDER BY id
LIMIT 1;

-- name: BxMarkCheckedIn :execrows
-- Booking.update atomico del check-in: due richieste concorrenti non passano
-- entrambe (la seconda trova checkedInAt già valorizzato).
UPDATE bookings SET "checkedInAt" = sqlc.arg('at'), "updatedAt" = sqlc.arg('at')
WHERE id = sqlc.arg('id') AND "checkedInAt" IS NULL AND status = 'confirmed' AND "deletedAt" IS NULL;

-- name: BxCheckInCandidates :many
SELECT * FROM bookings
WHERE "roomId" = sqlc.arg('room_id') AND "userId" = sqlc.arg('user_id') AND status = 'confirmed'
  AND "startTime" BETWEEN sqlc.arg('from_time') AND sqlc.arg('to_time') AND "deletedAt" IS NULL
ORDER BY "startTime", id;

-- name: BxRoomsByIDs :many
SELECT * FROM rooms WHERE id = ANY(sqlc.arg('ids')::int[]) AND "deletedAt" IS NULL;

-- name: BxBuildingsByIDs :many
SELECT * FROM buildings WHERE id = ANY(sqlc.arg('ids')::int[]) AND "deletedAt" IS NULL;

-- name: BxUsersByIDs :many
-- Attributi dell'include user di GET /pending.
SELECT id, "firstName", "lastName", email, role, matricola
FROM users WHERE id = ANY(sqlc.arg('ids')::int[]) AND "deletedAt" IS NULL;

-- name: BxPendingBookings :many
SELECT * FROM bookings
WHERE status = 'pending_approval' AND "deletedAt" IS NULL
ORDER BY "createdAt", id;

-- name: BxCountPending :one
SELECT count(*) FROM bookings WHERE status = 'pending_approval' AND "deletedAt" IS NULL;

-- name: BxMyPendingBookings :many
SELECT * FROM bookings
WHERE "userId" = $1 AND status = 'pending_approval' AND "deletedAt" IS NULL
ORDER BY "startTime", id;

-- name: BxConfirmedAmong :many
-- Le prenotazioni confermate fra quelle indicate (bulk-cancel).
SELECT id FROM bookings
WHERE id = ANY(sqlc.arg('ids')::int[]) AND status = 'confirmed' AND "deletedAt" IS NULL
ORDER BY id;

-- ---------------------------------------------------------------------------
-- Concerti
-- ---------------------------------------------------------------------------

-- name: BxConcertByBooking :one
SELECT * FROM concert_info WHERE "bookingId" = $1 AND "deletedAt" IS NULL;

-- name: BxConcertInsert :one
INSERT INTO concert_info (
  "bookingId", title, performers, program, "posterUrl", "eventType", description, language,
  "createdAt", "updatedAt"
) VALUES (
  sqlc.arg('booking_id'), sqlc.arg('title'), sqlc.narg('performers'), sqlc.narg('program'), NULL,
  sqlc.narg('event_type'), sqlc.narg('description'), sqlc.narg('language'), sqlc.arg('now'), sqlc.arg('now')
)
RETURNING *;

-- name: BxConcertRevive :one
-- Una scheda cancellata (logicamente) occupa ancora il vincolo UNIQUE su
-- bookingId: la nuova scheda riusa la riga, come una creazione.
UPDATE concert_info SET
  title = sqlc.arg('title'), performers = sqlc.narg('performers'), program = sqlc.narg('program'),
  "posterUrl" = NULL, "eventType" = sqlc.narg('event_type'), description = sqlc.narg('description'),
  language = sqlc.narg('language'), "createdAt" = sqlc.arg('now'), "updatedAt" = sqlc.arg('now'),
  "deletedAt" = NULL
WHERE "bookingId" = sqlc.arg('booking_id') AND "deletedAt" IS NOT NULL
RETURNING *;

-- name: BxConcertUpdate :one
UPDATE concert_info SET
  title = sqlc.arg('title'), performers = sqlc.narg('performers'), program = sqlc.narg('program'),
  "eventType" = sqlc.narg('event_type'), description = sqlc.narg('description'),
  language = sqlc.narg('language'), "updatedAt" = sqlc.arg('now')
WHERE id = sqlc.arg('id')
RETURNING *;

-- name: BxConcertSoftDelete :exec
UPDATE concert_info SET "deletedAt" = sqlc.arg('now'), "updatedAt" = sqlc.arg('now')
WHERE id = sqlc.arg('id') AND "deletedAt" IS NULL;

-- name: BxConcertSetPoster :one
UPDATE concert_info SET "posterUrl" = sqlc.narg('poster_url'), "updatedAt" = sqlc.arg('now')
WHERE id = sqlc.arg('id')
RETURNING *;

-- ---------------------------------------------------------------------------
-- Scambio (swap)
-- ---------------------------------------------------------------------------

-- name: BxLockBooking :one
SELECT * FROM bookings WHERE id = $1 AND "deletedAt" IS NULL FOR UPDATE;

-- name: BxSetBookingStatus :exec
UPDATE bookings SET status = sqlc.arg('status')::enum_bookings_status, "updatedAt" = sqlc.arg('now')
WHERE id = sqlc.arg('id');

-- name: BxSetBookingSlot :one
UPDATE bookings SET
  "roomId" = sqlc.arg('room_id'), "startTime" = sqlc.arg('start_time'), "endTime" = sqlc.arg('end_time'),
  status = sqlc.arg('status')::enum_bookings_status, "updatedAt" = sqlc.arg('now')
WHERE id = sqlc.arg('id')
RETURNING *;

-- ---------------------------------------------------------------------------
-- Serie ricorrenti
-- ---------------------------------------------------------------------------

-- name: BxRuleAllowRecurring :one
SELECT "allowRecurring" FROM booking_rules WHERE role = $1 LIMIT 1;

-- name: BxSeriesInsert :one
INSERT INTO booking_recurrences (
  "userId", "roomId", frequency, "interval", "byWeekday", "startDate", "endDate", "excludeDates",
  "createdAt", "updatedAt"
) VALUES (
  sqlc.arg('user_id'), sqlc.arg('room_id'), sqlc.arg('frequency')::enum_booking_recurrences_frequency,
  sqlc.arg('interval'), sqlc.narg('by_weekday')::json, sqlc.arg('start_date'), sqlc.arg('end_date'),
  sqlc.arg('exclude_dates')::json, sqlc.arg('now'), sqlc.arg('now')
)
RETURNING *;

-- name: BxInsertSeriesBooking :one
-- placeBooking di bookSeries: come LifecycleInsertBooking, con la serie.
INSERT INTO bookings (
  "userId", "roomId", "startTime", "endTime", purpose, type, notes, status,
  origin, "recurrenceId", "createdAt", "updatedAt"
) VALUES (
  sqlc.arg('user_id'), sqlc.arg('room_id'), sqlc.arg('start_time'), sqlc.arg('end_time'),
  sqlc.narg('purpose'), sqlc.arg('type')::enum_bookings_type, sqlc.narg('notes'),
  sqlc.arg('status')::enum_bookings_status, 'manual', sqlc.arg('recurrence_id'), sqlc.arg('now'), sqlc.arg('now')
)
RETURNING *;

-- name: BxSeriesByID :one
SELECT * FROM booking_recurrences WHERE id = $1;

-- name: BxSeriesDelete :exec
DELETE FROM booking_recurrences WHERE id = $1;

-- name: BxSeriesFutureBookings :many
SELECT * FROM bookings
WHERE "recurrenceId" = sqlc.arg('recurrence_id') AND "startTime" >= sqlc.arg('now') AND "deletedAt" IS NULL
ORDER BY id;

-- name: BxSeriesOccurrences :many
SELECT id, "startTime", "endTime", status, "cancelledAt" FROM bookings
WHERE "recurrenceId" = $1 AND "deletedAt" IS NULL
ORDER BY id;

-- ---------------------------------------------------------------------------
-- Job pianificati (worker): check-in mancati e promemoria
-- ---------------------------------------------------------------------------

-- name: BxGhostCandidates :many
-- Prenotazioni confermate senza check-in il cui inizio è prima del limite;
-- l'aula è obbligatoria (include required: true), l'edificio facoltativo.
SELECT bk.id, bk."startTime", r."requireCheckIn", bu."checkInDefault" AS building_check_in_default,
  (u.id IS NOT NULL)::boolean AS has_user
FROM bookings bk
JOIN rooms r ON r.id = bk."roomId" AND r."deletedAt" IS NULL
LEFT JOIN buildings bu ON bu.id = r."buildingId" AND bu."deletedAt" IS NULL
LEFT JOIN users u ON u.id = bk."userId" AND u."deletedAt" IS NULL
WHERE bk.status = 'confirmed' AND bk."checkedInAt" IS NULL AND bk."autoCancelledAt" IS NULL
  AND bk."startTime" < sqlc.arg('cutoff') AND bk."deletedAt" IS NULL
ORDER BY bk.id;

-- name: BxRemindersDue :many
-- Prenotazioni confermate che iniziano nella finestra del promemoria e non
-- l'hanno ancora ricevuto, con le preferenze del proprietario.
SELECT bk.id, (u.id IS NOT NULL)::boolean AS has_user, u."emailNotifications", u."notifyOnReminder"
FROM bookings bk
LEFT JOIN users u ON u.id = bk."userId" AND u."deletedAt" IS NULL
WHERE bk.status = 'confirmed' AND bk."reminderSentAt" IS NULL
  AND bk."startTime" >= sqlc.arg('from_time') AND bk."startTime" <= sqlc.arg('to_time')
  AND bk."deletedAt" IS NULL
ORDER BY bk.id;

-- name: BxMarkReminderSent :exec
UPDATE bookings SET "reminderSentAt" = sqlc.arg('at'), "updatedAt" = sqlc.arg('at')
WHERE id = sqlc.arg('id');
