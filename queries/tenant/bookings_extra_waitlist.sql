-- Rotte della lista d'attesa (internal/api/waitlistapi, routes/waitlist.js e
-- closeEntry di services/waitlistService.js della 1.x). booking_waitlist,
-- rooms e buildings sono paranoid nella 1.x.

-- name: WlApiListMine :many
-- BookingWaitlist.findAll: le code aperte dell'utente, per inizio.
SELECT * FROM booking_waitlist
WHERE "userId" = $1 AND "claimedAt" IS NULL AND "cancelledAt" IS NULL AND "deletedAt" IS NULL
ORDER BY "startTime" ASC, id ASC;

-- name: WlApiRoomsByIDs :many
-- Include "room" (senza qrToken, escluso da chi serializza).
SELECT * FROM rooms WHERE id = ANY(sqlc.arg('ids')::int[]) AND "deletedAt" IS NULL;

-- name: WlApiBuildingsByIDs :many
-- Include "building" dell'aula.
SELECT * FROM buildings WHERE id = ANY(sqlc.arg('ids')::int[]) AND "deletedAt" IS NULL;

-- name: WlApiFindOpen :one
-- Idempotenza dell'iscrizione: stessa coppia utente/aula/slot ancora aperta.
SELECT * FROM booking_waitlist
WHERE "userId" = sqlc.arg('user_id') AND "roomId" = sqlc.arg('room_id')
  AND "startTime" = sqlc.arg('start_time') AND "endTime" = sqlc.arg('end_time')
  AND "cancelledAt" IS NULL AND "claimedAt" IS NULL AND "deletedAt" IS NULL
ORDER BY id
LIMIT 1;

-- name: WlApiNextPosition :one
-- BookingWaitlist.max('position') + 1 sulle voci aperte dell'aula (0 se
-- nessuna).
SELECT COALESCE(max(position) + 1, 0)::int AS next_position FROM booking_waitlist
WHERE "roomId" = $1 AND "cancelledAt" IS NULL AND "claimedAt" IS NULL AND "deletedAt" IS NULL;

-- name: WlApiInsert :one
-- BookingWaitlist.create: createdAt/updatedAt dall'orologio dell'applicazione.
INSERT INTO booking_waitlist (
  "userId", "roomId", "startTime", "endTime", position, type, purpose, "createdAt", "updatedAt"
) VALUES (
  sqlc.arg('user_id'), sqlc.arg('room_id'), sqlc.arg('start_time'), sqlc.arg('end_time'),
  sqlc.arg('position'), sqlc.arg('type')::enum_booking_waitlist_type, sqlc.narg('purpose'),
  sqlc.arg('now'), sqlc.arg('now')
)
RETURNING *;

-- name: WlApiByID :one
-- BookingWaitlist.findByPk.
SELECT * FROM booking_waitlist WHERE id = $1 AND "deletedAt" IS NULL;

-- name: WlApiByIDForUpdate :one
-- findByPk / reload con lock UPDATE dentro la transazione.
SELECT * FROM booking_waitlist WHERE id = $1 AND "deletedAt" IS NULL FOR UPDATE;

-- name: WlApiMarkClaimed :exec
-- entry.update({ claimedAt }).
UPDATE booking_waitlist SET "claimedAt" = sqlc.arg('now')::pg_catalog.timestamptz, "updatedAt" = sqlc.arg('now')::pg_catalog.timestamptz
WHERE id = sqlc.arg('id');

-- name: WlApiClose :exec
-- closeEntry: cancelledAt e motivo.
UPDATE booking_waitlist
SET "cancelledAt" = sqlc.arg('now')::pg_catalog.timestamptz, "cancelReason" = sqlc.arg('reason')::text,
  "updatedAt" = sqlc.arg('now')::pg_catalog.timestamptz
WHERE id = sqlc.arg('id');

-- name: WlApiShiftPositions :exec
-- BookingWaitlist.decrement('position'): le voci aperte dopo quella uscita
-- dalla coda salgono di un posto. Come Sequelize, decrement aggiorna anche
-- updatedAt.
UPDATE booking_waitlist
SET position = position - 1, "updatedAt" = sqlc.arg('now')
WHERE "roomId" = sqlc.arg('room_id') AND position > sqlc.arg('position')
  AND "cancelledAt" IS NULL AND "claimedAt" IS NULL AND "deletedAt" IS NULL;

-- name: WlApiExpiredOpen :many
-- cleanupExpired: avvisati, non riscattati né annullati, con la finestra
-- scaduta; al più 50 per giro, i più vecchi prima.
SELECT id FROM booking_waitlist
WHERE "notifiedAt" IS NOT NULL AND "claimedAt" IS NULL AND "cancelledAt" IS NULL
  AND "expiresAt" < sqlc.arg('now')::pg_catalog.timestamptz AND "deletedAt" IS NULL
ORDER BY "expiresAt" ASC, id ASC
LIMIT 50;

-- name: WlApiClaimUser :one
-- Utente avvisato dalla lista d'attesa (include "user" di notifyNextOnSlot):
-- indirizzo, matricola e preferenze di notifica.
SELECT id, email, "firstName", "lastName", matricola, "emailNotifications", "notifyOnConfirmation"
FROM users WHERE id = $1 AND "deletedAt" IS NULL;

-- name: WlApiClaimRoom :one
-- Aula ed edificio della voce avvisata, per il contesto della mail.
SELECT r.name, r.floor, r.capacity, b.id AS building_id, b.name AS building_name
FROM rooms r
LEFT JOIN buildings b ON b.id = r."buildingId" AND b."deletedAt" IS NULL
WHERE r.id = $1 AND r."deletedAt" IS NULL;
