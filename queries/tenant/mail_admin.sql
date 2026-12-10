-- Amministrazione della posta (internal/api/mailadminapi): outbox, modelli e
-- impostazioni SMTP, cioè backend/routes/mailOutbox.js, mailTemplates.js e
-- mailSettings.js della 1.x. Nessuna di queste tabelle è paranoid.

-- ---------------------------------------------------------------------------
-- Outbox
-- ---------------------------------------------------------------------------

-- name: MailAdminOutboxList :many
-- GET /api/admin/mail-outbox: filtri facoltativi (NULL = nessun filtro;
-- statuses è la lista di ?status, come Sequelize con un array), q cerca in
-- "to" e subject con LIKE (come Op.like: % e _ restano jolly). Ordine per
-- priorità e creazione decrescente, poi id (la 1.x non lo fissa).
SELECT * FROM mail_outbox
WHERE (sqlc.narg('statuses')::text[] IS NULL OR status::text = ANY(sqlc.narg('statuses')::text[]))
  AND (sqlc.narg('kind')::text IS NULL OR kind = sqlc.narg('kind')::text)
  AND (sqlc.narg('to_addr')::text IS NULL OR "to" = sqlc.narg('to_addr')::text)
  AND (sqlc.narg('q')::text IS NULL OR "to" LIKE '%' || sqlc.narg('q')::text || '%' OR subject LIKE '%' || sqlc.narg('q')::text || '%')
ORDER BY priority ASC, "createdAt" DESC, id ASC
LIMIT sqlc.arg('lim')::bigint OFFSET sqlc.arg('off')::bigint;

-- name: MailAdminOutboxCount :one
-- Totale di MailAdminOutboxList, stessi filtri.
SELECT count(*)::bigint AS n FROM mail_outbox
WHERE (sqlc.narg('statuses')::text[] IS NULL OR status::text = ANY(sqlc.narg('statuses')::text[]))
  AND (sqlc.narg('kind')::text IS NULL OR kind = sqlc.narg('kind')::text)
  AND (sqlc.narg('to_addr')::text IS NULL OR "to" = sqlc.narg('to_addr')::text)
  AND (sqlc.narg('q')::text IS NULL OR "to" LIKE '%' || sqlc.narg('q')::text || '%' OR subject LIKE '%' || sqlc.narg('q')::text || '%');

-- name: MailAdminOutboxCounts :one
-- GET /counts e /health: righe per stato.
SELECT count(*) FILTER (WHERE status = 'pending')::bigint AS pending,
       count(*) FILTER (WHERE status = 'sent')::bigint AS sent,
       count(*) FILTER (WHERE status = 'dead')::bigint AS dead
FROM mail_outbox;

-- name: MailAdminOutboxForUpdate :one
SELECT * FROM mail_outbox WHERE id = $1 FOR UPDATE;

-- name: MailAdminOutboxRetry :one
-- POST /:id/retry: dead → pending, tentativi azzerati, subito in coda.
UPDATE mail_outbox SET status = 'pending', attempts = 0, "nextAttemptAt" = sqlc.arg('now')::pg_catalog.timestamptz,
  "lastError" = NULL, "updatedAt" = sqlc.arg('now')::pg_catalog.timestamptz
WHERE id = sqlc.arg('id')
RETURNING *;

-- name: MailAdminOutboxDelete :execrows
DELETE FROM mail_outbox WHERE id = $1;

-- ---------------------------------------------------------------------------
-- Modelli
-- ---------------------------------------------------------------------------

-- name: MailAdminTemplateByKind :one
SELECT * FROM mail_templates WHERE kind = $1;

-- name: MailAdminTemplateForUpdate :one
SELECT * FROM mail_templates WHERE kind = $1 FOR UPDATE;

-- name: MailAdminSeedTemplate :exec
-- loadOrSeed della 1.x: crea il modello predefinito se manca. ON CONFLICT
-- rende sicure due richieste concorrenti (nella 1.x la seconda fallisce
-- con UNIQUE_VIOLATION).
INSERT INTO mail_templates (kind, subject, "bodyHtml", "isEnabled", "createdAt", "updatedAt")
VALUES (sqlc.arg('kind')::text, sqlc.arg('subject')::text, sqlc.arg('body_html')::text, true,
        sqlc.arg('now')::pg_catalog.timestamptz, sqlc.arg('now')::pg_catalog.timestamptz)
ON CONFLICT (kind) DO NOTHING;

-- name: MailAdminSaveTemplate :one
UPDATE mail_templates SET subject = sqlc.arg('subject')::text, "bodyHtml" = sqlc.arg('body_html')::text,
  "isEnabled" = sqlc.narg('is_enabled')::bool, "updatedAt" = sqlc.arg('now')::pg_catalog.timestamptz
WHERE id = sqlc.arg('id')
RETURNING *;

-- ---------------------------------------------------------------------------
-- Impostazioni SMTP (riga singola id = 1)
-- ---------------------------------------------------------------------------

-- name: MailAdminSettings :one
SELECT * FROM mail_settings WHERE id = 1;

-- name: MailAdminSettingsForUpdate :one
SELECT * FROM mail_settings WHERE id = 1 FOR UPDATE;

-- name: MailAdminCreateSettings :one
-- MailSettings.create({ id: 1 }) con i default del modello.
INSERT INTO mail_settings (id, "isEnabled", port, secure, "throttlePerRecipientPerHour", "createdAt", "updatedAt")
VALUES (1, false, 587, false, 0, sqlc.arg('now')::pg_catalog.timestamptz, sqlc.arg('now')::pg_catalog.timestamptz)
ON CONFLICT (id) DO NOTHING
RETURNING *;

-- name: MailAdminSaveSettings :one
UPDATE mail_settings SET
  "isEnabled" = sqlc.narg('is_enabled')::bool,
  host = sqlc.narg('host')::text,
  port = sqlc.narg('port')::bigint::int,
  secure = sqlc.narg('secure')::bool,
  username = sqlc.narg('username')::text,
  "passwordEncrypted" = sqlc.narg('password_encrypted')::text,
  "fromAddress" = sqlc.narg('from_address')::text,
  "fromName" = sqlc.narg('from_name')::text,
  "replyTo" = sqlc.narg('reply_to')::text,
  "throttlePerRecipientPerHour" = sqlc.arg('throttle')::bigint::int,
  "updatedAt" = sqlc.arg('now')::pg_catalog.timestamptz
WHERE id = 1
RETURNING *;
