-- Ciclo di vita delle prenotazioni: creazione, modifica, annullo,
-- approvazione (internal/booking/lifecycle, services/bookingLifecycle.js
-- della 1.x). Tutte girano dentro la transazione SERIALIZABLE del chiamante.
--
-- bookings, rooms, buildings e users sono paranoid nella 1.x: le righe con
-- "deletedAt" valorizzato non esistono per l'applicazione.

-- name: LifecycleBookingByID :one
-- Booking.findByPk della 1.x.
SELECT * FROM bookings WHERE id = $1 AND "deletedAt" IS NULL;

-- name: LifecycleRoomByID :one
-- Room.findByPk: stato iniziale (requiresApproval) e include "room".
SELECT * FROM rooms WHERE id = $1 AND "deletedAt" IS NULL;

-- name: LifecycleBuildingByID :one
-- Include "building" dell'aula.
SELECT * FROM buildings WHERE id = $1 AND "deletedAt" IS NULL;

-- name: LifecycleCancellationDeadline :one
-- BookingRule.findOne({ where: { role } }) di canCancel: solo la scadenza di
-- cancellazione. Nessuna riga = nessuna scadenza.
SELECT "cancellationDeadlineHours" FROM booking_rules
WHERE role = sqlc.arg('role')::enum_booking_rules_role
ORDER BY id
LIMIT 1;

-- name: LifecycleInsertBooking :one
-- Booking.create di placeBooking. Gli istanti createdAt/updatedAt arrivano
-- dal chiamante (orologio dell'applicazione, come Sequelize).
INSERT INTO bookings (
  "userId", "roomId", "startTime", "endTime", purpose, type, notes, status,
  origin, "createdAt", "updatedAt"
) VALUES (
  sqlc.arg('user_id'), sqlc.arg('room_id'), sqlc.arg('start_time'), sqlc.arg('end_time'),
  sqlc.narg('purpose'), sqlc.arg('type')::enum_bookings_type, sqlc.narg('notes'),
  sqlc.arg('status')::enum_bookings_status, sqlc.arg('origin'), sqlc.arg('now'), sqlc.arg('now')
)
RETURNING *;

-- name: LifecycleMoveBooking :one
-- booking.update di move: orari, aula, proprietario, campi descrittivi e
-- stato ricalcolato.
UPDATE bookings SET
  status = sqlc.arg('status')::enum_bookings_status,
  "startTime" = sqlc.arg('start_time'),
  "endTime" = sqlc.arg('end_time'),
  "roomId" = sqlc.arg('room_id'),
  "userId" = sqlc.arg('user_id'),
  purpose = sqlc.narg('purpose'),
  type = sqlc.narg('type')::enum_bookings_type,
  notes = sqlc.narg('notes'),
  "updatedAt" = sqlc.arg('now')
WHERE id = sqlc.arg('id') AND "deletedAt" IS NULL
RETURNING *;

-- name: LifecycleCancelBooking :one
-- Annullo. expect_statuses NULL = incondizionato; altrimenti update
-- condizionale sullo stato (rifiuto: solo se ancora pending_approval):
-- nessuna riga = lo stato è cambiato nel frattempo. auto_cancelled_at
-- NULL lascia la colonna com'è.
UPDATE bookings SET
  status = 'cancelled',
  "cancelledAt" = sqlc.arg('now')::pg_catalog.timestamptz,
  "cancelReason" = sqlc.narg('reason'),
  "autoCancelledAt" = COALESCE(sqlc.narg('auto_cancelled_at'), "autoCancelledAt"),
  "updatedAt" = sqlc.arg('now')
WHERE id = sqlc.arg('id') AND "deletedAt" IS NULL
  AND (sqlc.narg('expect_statuses')::text[] IS NULL
       OR status::text = ANY(sqlc.narg('expect_statuses')::text[]))
RETURNING *;

-- name: LifecycleConfirmBooking :one
-- Approvazione: pending_approval → confirmed.
UPDATE bookings SET status = 'confirmed', "updatedAt" = sqlc.arg('now')
WHERE id = sqlc.arg('id') AND "deletedAt" IS NULL
RETURNING *;

-- name: LifecycleConfirmedOverlap :one
-- Prima prenotazione confermata della stessa aula che si sovrappone a
-- [start, end), esclusa exclude_id (0 = nessuna). Serve all'approvazione
-- (conflitto nato nel frattempo) e a conflictsWith della risposta di conflitto.
SELECT id, "userId" FROM bookings
WHERE "roomId" = sqlc.arg('room_id')
  AND status = 'confirmed'
  AND "deletedAt" IS NULL
  AND id <> sqlc.arg('exclude_id')
  AND "startTime" < sqlc.arg('end_time')
  AND "endTime" > sqlc.arg('start_time')
ORDER BY "startTime", id
LIMIT 1;

-- name: LifecycleUserNames :one
-- Nome e cognome del proprietario di una prenotazione in conflitto
-- (ownerLabel, visibile solo a docenti e admin).
SELECT "firstName", "lastName" FROM users WHERE id = $1 AND "deletedAt" IS NULL;

-- name: LifecycleBookingUser :one
-- Include "user" delle risposte: gli attributi scelti dalla 1.x (loadFull).
SELECT id, "firstName", "lastName", role, email, "emailNotifications",
       "notifyOnConfirmation", "notifyOnCancellation"
FROM users WHERE id = $1 AND "deletedAt" IS NULL;
