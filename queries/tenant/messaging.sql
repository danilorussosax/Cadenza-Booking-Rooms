-- Bot e messaggistica (internal/messaging, internal/api/messagingapi):
-- backend/routes/messagingSettings.js, messagingWebhook.js, botBindings.js
-- e backend/services/messaging/* della 1.x.
--
-- messaging_settings e bot_bindings non sono paranoid; chat_sessions,
-- users, rooms, buildings, bookings e booking_type_catalog sì.

-- ---------------------------------------------------------------------------
-- Impostazioni dei canali (/api/admin/messaging-settings)
-- ---------------------------------------------------------------------------

-- name: MessagingSettingsAll :many
SELECT * FROM messaging_settings ORDER BY id;

-- name: MessagingSettingsByChannel :one
SELECT * FROM messaging_settings WHERE channel = $1;

-- name: MessagingSettingsForUpdate :one
SELECT * FROM messaging_settings WHERE channel = $1 FOR UPDATE;

-- name: MessagingSettingsInsert :one
-- MessagingSettings.create({ channel, isEnabled: false }) della 1.x. Con
-- una creazione concorrente non restituisce righe: il chiamante rilegge.
INSERT INTO messaging_settings (channel, "isEnabled", "createdAt", "updatedAt")
VALUES (sqlc.arg('channel'), false, sqlc.arg('now')::pg_catalog.timestamptz, sqlc.arg('now')::pg_catalog.timestamptz)
ON CONFLICT (channel) DO NOTHING
RETURNING *;

-- name: MessagingSettingsSave :one
UPDATE messaging_settings SET
  "isEnabled" = sqlc.arg('is_enabled')::bool,
  settings = sqlc.narg('settings')::json,
  "credentialsEncrypted" = sqlc.narg('credentials_encrypted')::text,
  "updatedAt" = sqlc.arg('now')::pg_catalog.timestamptz
WHERE id = sqlc.arg('id')
RETURNING *;

-- ---------------------------------------------------------------------------
-- Collegamenti degli utenti (/api/users/me/bot-bindings)
-- ---------------------------------------------------------------------------

-- name: MessagingBindingsByUser :many
-- La 1.x ordina solo per boundAt DESC; id DESC rende stabile la parità.
SELECT id, channel, "externalId", "boundAt", "lastSeenAt"
FROM bot_bindings
WHERE "userId" = $1
ORDER BY "boundAt" DESC, id DESC;

-- name: MessagingBindingByIDForUser :one
SELECT * FROM bot_bindings WHERE id = $1 AND "userId" = $2;

-- name: MessagingBindingDelete :exec
DELETE FROM bot_bindings WHERE id = $1;

-- name: MessagingSessionSoftDelete :exec
-- ChatSession.destroy({ where }) della 1.x: cancellazione logica in blocco,
-- solo deletedAt (Sequelize non tocca updatedAt).
UPDATE chat_sessions SET "deletedAt" = sqlc.arg('now')::pg_catalog.timestamptz
WHERE channel = sqlc.arg('channel') AND "externalId" = sqlc.arg('external_id') AND "deletedAt" IS NULL;

-- name: MessagingSetBindingChallenge :exec
UPDATE users SET
  "botBindingChallenge" = sqlc.narg('challenge')::json,
  "updatedAt" = sqlc.arg('now')::pg_catalog.timestamptz
WHERE id = sqlc.arg('id');

-- name: MessagingChallengeCandidates :many
-- Utenti con una sfida di collegamento in corso, le più recenti per prime,
-- al massimo cap (MESSAGING_OTP_SCAN_CAP della 1.x).
SELECT id, "botBindingChallenge" FROM users
WHERE "botBindingChallenge" IS NOT NULL AND "deletedAt" IS NULL
ORDER BY id DESC
LIMIT sqlc.arg('cap')::int;

-- name: MessagingConsumeChallenge :execrows
-- Consuma la sfida solo se è ancora quella verificata: due messaggi con lo
-- stesso codice non collegano due chat.
UPDATE users SET "botBindingChallenge" = NULL, "updatedAt" = sqlc.arg('now')::pg_catalog.timestamptz
WHERE id = sqlc.arg('id')
  AND "botBindingChallenge" IS NOT NULL
  AND ("botBindingChallenge"::jsonb ->> 'tokenHash') = sqlc.arg('token_hash')::text;

-- ---------------------------------------------------------------------------
-- Webhook: collegamento e sessione della chat
-- ---------------------------------------------------------------------------

-- name: MessagingBindingByChat :one
SELECT * FROM bot_bindings WHERE channel = $1 AND "externalId" = $2;

-- name: MessagingBindingInsert :one
INSERT INTO bot_bindings (channel, "externalId", "userId", "boundAt", "lastSeenAt", "createdAt", "updatedAt")
VALUES (
  sqlc.arg('channel'), sqlc.arg('external_id'), sqlc.arg('user_id'),
  sqlc.arg('now')::pg_catalog.timestamptz, sqlc.arg('now')::pg_catalog.timestamptz,
  sqlc.arg('now')::pg_catalog.timestamptz, sqlc.arg('now')::pg_catalog.timestamptz
)
ON CONFLICT (channel, "externalId") DO NOTHING
RETURNING *;

-- name: MessagingBindingRebind :exec
UPDATE bot_bindings SET
  "userId" = sqlc.arg('user_id'),
  "boundAt" = sqlc.arg('now')::pg_catalog.timestamptz,
  "updatedAt" = sqlc.arg('now')::pg_catalog.timestamptz
WHERE id = sqlc.arg('id');

-- name: MessagingTouchBinding :exec
-- BotBinding.update({ lastSeenAt }) della 1.x: anche updatedAt.
UPDATE bot_bindings SET
  "lastSeenAt" = sqlc.arg('now')::pg_catalog.timestamptz,
  "updatedAt" = sqlc.arg('now')::pg_catalog.timestamptz
WHERE id = sqlc.arg('id');

-- name: MessagingSessionByChat :one
-- Anche le righe cancellate logicamente (paranoid: false nella 1.x):
-- l'indice UNIQUE (channel, externalId) non le distingue.
SELECT * FROM chat_sessions WHERE channel = $1 AND "externalId" = $2;

-- name: MessagingSessionInsert :one
INSERT INTO chat_sessions (channel, "externalId", "userId", state, slots, "expiresAt", "createdAt", "updatedAt")
VALUES (
  sqlc.arg('channel'), sqlc.arg('external_id'), sqlc.narg('user_id'), NULL, NULL, NULL,
  sqlc.arg('now')::pg_catalog.timestamptz, sqlc.arg('now')::pg_catalog.timestamptz
)
RETURNING *;

-- name: MessagingSessionSave :exec
UPDATE chat_sessions SET
  "userId" = sqlc.narg('user_id'),
  state = sqlc.narg('state')::text,
  slots = sqlc.narg('slots')::json,
  "expiresAt" = sqlc.narg('expires_at')::pg_catalog.timestamptz,
  "deletedAt" = sqlc.narg('deleted_at')::pg_catalog.timestamptz,
  "updatedAt" = sqlc.arg('now')::pg_catalog.timestamptz
WHERE id = sqlc.arg('id');

-- ---------------------------------------------------------------------------
-- Catalogo del bot: sedi, aule, tipi di attività
-- ---------------------------------------------------------------------------

-- name: MessagingActiveBuildings :many
-- Sedi con almeno un'aula prenotabile, per nome (al massimo 25).
SELECT b.id, b.name FROM buildings b
WHERE b."deletedAt" IS NULL
  AND EXISTS (
    SELECT 1 FROM rooms r
    WHERE r."buildingId" = b.id AND r."isBookable" = true AND r."deletedAt" IS NULL
  )
ORDER BY b.name ASC, b.id ASC
LIMIT 25;

-- name: MessagingFindRoom :one
-- findRoomByQuery della 1.x: codice o nome, esatti o contenuti (LIKE come
-- Sequelize, senza escape). Un'uguaglianza vince su una corrispondenza
-- parziale; a parità, l'id più basso (la 1.x non ordina).
SELECT r.id, r.name FROM rooms r
WHERE r."isBookable" = true AND r."deletedAt" IS NULL
  AND (
    r.code = sqlc.arg('term')::text OR r.name = sqlc.arg('term')::text
    OR r.code LIKE '%' || sqlc.arg('term')::text || '%'
    OR r.name LIKE '%' || sqlc.arg('term')::text || '%'
  )
  AND (sqlc.narg('building_id')::int IS NULL OR r."buildingId" = sqlc.narg('building_id')::int)
ORDER BY
  CASE WHEN r.code = sqlc.arg('term')::text THEN 0 WHEN r.name = sqlc.arg('term')::text THEN 1 ELSE 2 END,
  r.id
LIMIT 1;

-- name: MessagingActiveBookingTypes :many
SELECT code, label FROM booking_type_catalog
WHERE "isActive" = true AND "deletedAt" IS NULL
ORDER BY "sortOrder" ASC, id ASC;

-- name: MessagingBookableRooms :many
-- Aule prenotabili con la sede (INNER JOIN: niente aule di sedi
-- cancellate), per sede e nome, al massimo 200.
SELECT r.id, r.name, r.code, r.type, r.capacity, bu.id AS building_id, bu.name AS building_name
FROM rooms r
JOIN buildings bu ON bu.id = r."buildingId" AND bu."deletedAt" IS NULL
WHERE r."isBookable" = true AND r."deletedAt" IS NULL
  AND (sqlc.narg('building_id')::int IS NULL OR r."buildingId" = sqlc.narg('building_id')::int)
ORDER BY bu.name ASC, r.name ASC, r.id ASC
LIMIT 200;

-- name: MessagingRoomForBooking :one
-- Controllo del wizard nella transazione della prenotazione: aula esistente,
-- prenotabile e con la sua sede.
SELECT r."isBookable", (bu.id IS NOT NULL)::bool AS has_building
FROM rooms r
LEFT JOIN buildings bu ON bu.id = r."buildingId" AND bu."deletedAt" IS NULL
WHERE r.id = $1 AND r."deletedAt" IS NULL;

-- ---------------------------------------------------------------------------
-- Comandi del bot: prenotazioni
-- ---------------------------------------------------------------------------

-- name: MessagingUpcomingBookings :many
-- /list: le prossime 5 prenotazioni attive dell'utente.
SELECT b.id, b.status, b."startTime", b."endTime", r.name AS room_name, bu.name AS building_name
FROM bookings b
LEFT JOIN rooms r ON r.id = b."roomId" AND r."deletedAt" IS NULL
LEFT JOIN buildings bu ON bu.id = r."buildingId" AND bu."deletedAt" IS NULL
WHERE b."userId" = sqlc.arg('user_id')
  AND b.status IN ('confirmed', 'pending_approval')
  AND b."endTime" > sqlc.arg('now')::pg_catalog.timestamptz
  AND b."deletedAt" IS NULL
ORDER BY b."startTime" ASC, b.id ASC
LIMIT 5;

-- name: MessagingBookingByID :one
SELECT id, "userId", status, "endTime" FROM bookings WHERE id = $1 AND "deletedAt" IS NULL;

-- name: MessagingRoomConfirmedBookings :many
-- /check: prenotazioni confermate dell'aula che toccano la finestra.
SELECT "startTime", "endTime" FROM bookings
WHERE "roomId" = sqlc.arg('room_id')
  AND status = 'confirmed'
  AND "startTime" < sqlc.arg('to')::pg_catalog.timestamptz
  AND "endTime" > sqlc.arg('from')::pg_catalog.timestamptz
  AND "deletedAt" IS NULL
ORDER BY "startTime" ASC, id ASC;

-- name: MessagingBusyBookings :many
-- /agenda e /libere: prenotazioni attive delle aule nella finestra.
SELECT "roomId", "startTime", "endTime", type, status FROM bookings
WHERE "roomId" = ANY(sqlc.arg('room_ids')::int[])
  AND status IN ('confirmed', 'pending_approval')
  AND "startTime" < sqlc.arg('to')::pg_catalog.timestamptz
  AND "endTime" > sqlc.arg('from')::pg_catalog.timestamptz
  AND "deletedAt" IS NULL
ORDER BY "startTime" ASC, id ASC;
