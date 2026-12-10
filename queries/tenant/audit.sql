-- Registro di audit (audit_log): scrittura con catena di hash e letture
-- dell'API admin. Replicano backend/middleware/audit.js, models/AuditLog.js,
-- services/auditIntegrity.js e routes/auditLog.js della 1.x. Prefisso
-- "Audit" per non collidere con le query delle altre aree.

-- name: AuditChainLock :exec
-- Serializza gli accodamenti alla catena nel database dell'istituto: la 1.x
-- legge l'ultima riga e inserisce senza lock, e due scritture concorrenti
-- possono agganciarsi allo stesso prevHash (chain_gap alla verifica). Il
-- lock vale fino alla fine della transazione.
SELECT pg_advisory_xact_lock(@lock_key::bigint);

-- name: AuditChainTail :one
-- L'ultima riga della catena nell'ordine della verifica ("createdAt", id),
-- come il beforeCreate di AuditLog.
SELECT "rowHash", "createdAt" FROM audit_log
ORDER BY "createdAt" DESC, id DESC
LIMIT 1;

-- name: AuditInsert :one
-- Una riga con createdAt = updatedAt, come Sequelize.
INSERT INTO audit_log (
  "actorId", action, "targetType", "targetId", path, "statusCode",
  payload, response, ip, "userAgent", "rowHash", "prevHash", "createdAt", "updatedAt"
) VALUES (
  @actor_id, @action, @target_type, @target_id, @path, @status_code,
  @payload, @response, @ip, @user_agent, @row_hash, @prev_hash, @created_at, @created_at
)
RETURNING id;

-- name: AuditListEntries :many
-- GET /api/admin/audit-log: filtri facoltativi (NULL = assente), ordine
-- createdAt DESC, id DESC, con l'autore (include "actor" della 1.x: LEFT
-- JOIN, gli utenti soft-deleted non compaiono). q è già un pattern ILIKE.
SELECT
  a.id, a."actorId", a.action, a."targetType", a."targetId", a.path, a."statusCode",
  a.payload, a.response, a.ip, a."userAgent", a."rowHash", a."prevHash",
  a."createdAt", a."updatedAt",
  u.id AS actor_user_id, u."firstName" AS actor_first_name, u."lastName" AS actor_last_name,
  u.email AS actor_email, u.role AS actor_role
FROM audit_log a
LEFT JOIN users u ON u.id = a."actorId" AND u."deletedAt" IS NULL
WHERE (sqlc.narg('actor_id')::bigint IS NULL OR a."actorId" = sqlc.narg('actor_id')::bigint)
  AND (sqlc.narg('action')::text IS NULL OR a.action = sqlc.narg('action')::text)
  AND (sqlc.narg('target_type')::text IS NULL OR a."targetType" = sqlc.narg('target_type')::text)
  AND (sqlc.narg('target_id')::bigint IS NULL OR a."targetId" = sqlc.narg('target_id')::bigint)
  AND (sqlc.narg('date_from')::timestamptz IS NULL OR a."createdAt" >= sqlc.narg('date_from')::timestamptz)
  AND (sqlc.narg('date_to')::timestamptz IS NULL OR a."createdAt" <= sqlc.narg('date_to')::timestamptz)
  AND (sqlc.narg('q')::text IS NULL OR a.path ILIKE sqlc.narg('q')::text)
ORDER BY a."createdAt" DESC, a.id DESC
LIMIT @lim::bigint OFFSET @off::bigint;

-- name: AuditCountEntries :one
-- Il totale per la paginazione, con gli stessi filtri di AuditListEntries.
SELECT count(*) FROM audit_log a
WHERE (sqlc.narg('actor_id')::bigint IS NULL OR a."actorId" = sqlc.narg('actor_id')::bigint)
  AND (sqlc.narg('action')::text IS NULL OR a.action = sqlc.narg('action')::text)
  AND (sqlc.narg('target_type')::text IS NULL OR a."targetType" = sqlc.narg('target_type')::text)
  AND (sqlc.narg('target_id')::bigint IS NULL OR a."targetId" = sqlc.narg('target_id')::bigint)
  AND (sqlc.narg('date_from')::timestamptz IS NULL OR a."createdAt" >= sqlc.narg('date_from')::timestamptz)
  AND (sqlc.narg('date_to')::timestamptz IS NULL OR a."createdAt" <= sqlc.narg('date_to')::timestamptz)
  AND (sqlc.narg('q')::text IS NULL OR a.path ILIKE sqlc.narg('q')::text);

-- name: AuditTargetTypes :many
-- GET /api/admin/audit-log/target-types: valori distinti in ordine.
SELECT DISTINCT "targetType" FROM audit_log ORDER BY "targetType" ASC;

-- name: AuditVerifyPage :many
-- Una pagina della verifica della catena, in ordine ("createdAt", id). La
-- 1.x pagina con OFFSET; qui la paginazione è per chiave (dopo l'ultima riga
-- vista), con lo stesso risultato su una tabella ferma e senza rileggere le
-- pagine precedenti.
SELECT id, "actorId", action, "targetType", "targetId", path, "statusCode",
  payload, response, ip, "userAgent", "rowHash", "prevHash", "createdAt"
FROM audit_log
WHERE sqlc.narg('after_created_at')::timestamptz IS NULL
   OR ("createdAt", id) > (sqlc.narg('after_created_at')::timestamptz, sqlc.narg('after_id')::integer)
ORDER BY "createdAt" ASC, id ASC
LIMIT @lim;
