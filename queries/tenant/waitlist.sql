-- Lista d'attesa: promozione del primo in coda quando uno slot si libera
-- (internal/booking/waitlist, notifyNextOnSlot di services/waitlistService.js
-- della 1.x). booking_waitlist, bookings, rooms e users sono paranoid.

-- name: WaitlistLockRoom :exec
-- Room.findByPk(roomId, { lock: UPDATE }): serializza le promozioni sulla
-- stessa aula.
SELECT id FROM rooms WHERE id = $1 AND "deletedAt" IS NULL FOR UPDATE;

-- name: WaitlistCandidates :many
-- In coda per l'aula, sovrapposti allo slot liberato, non ancora avvisati né
-- chiusi, con inizio nel futuro; nell'ordine della coda. user_active è NULL
-- se l'utente non esiste più (include "user" senza riga).
SELECT sqlc.embed(w), u."isActive" AS user_active
FROM booking_waitlist w
LEFT JOIN users u ON u.id = w."userId" AND u."deletedAt" IS NULL
WHERE w."roomId" = sqlc.arg('room_id')
  AND w."deletedAt" IS NULL
  AND w."notifiedAt" IS NULL
  AND w."claimedAt" IS NULL
  AND w."cancelledAt" IS NULL
  AND w."startTime" < sqlc.arg('end_time')
  AND w."startTime" > sqlc.arg('now')
  AND w."endTime" > sqlc.arg('start_time')
ORDER BY w.position ASC, w."createdAt" ASC;

-- name: WaitlistConfirmedOverlap :one
-- C'è già una prenotazione confermata sullo slot del candidato?
SELECT EXISTS (
  SELECT 1 FROM bookings
  WHERE "roomId" = sqlc.arg('room_id')
    AND status = 'confirmed'
    AND "deletedAt" IS NULL
    AND "startTime" < sqlc.arg('end_time')
    AND "endTime" > sqlc.arg('start_time')
);

-- name: WaitlistPendingClaimOverlap :one
-- Qualcun altro è già stato avvisato per uno slot sovrapposto e la sua
-- finestra per confermare non è scaduta?
SELECT EXISTS (
  SELECT 1 FROM booking_waitlist
  WHERE "roomId" = sqlc.arg('room_id')
    AND "deletedAt" IS NULL
    AND "notifiedAt" IS NOT NULL
    AND "claimedAt" IS NULL
    AND "cancelledAt" IS NULL
    AND "expiresAt" > sqlc.arg('now')::pg_catalog.timestamptz
    AND "startTime" < sqlc.arg('end_time')
    AND "endTime" > sqlc.arg('start_time')
);

-- name: WaitlistMarkNotified :one
-- Avvisa il candidato: da qui ha expires_at per confermare.
UPDATE booking_waitlist
SET "notifiedAt" = sqlc.arg('now')::pg_catalog.timestamptz, "expiresAt" = sqlc.arg('expires_at')::pg_catalog.timestamptz, "updatedAt" = sqlc.arg('now')::pg_catalog.timestamptz
WHERE id = sqlc.arg('id')
RETURNING *;
