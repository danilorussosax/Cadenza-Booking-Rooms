-- Import anagrafico da Isidata ed ESSE3 (/api/admin/integrations/*:
-- routes/integrations.js e services/integrations/importWorkflow.js della
-- 1.x). users è paranoid; integration_configs e integration_sync_runs no.

-- name: ImpMatchingUsers :many
-- loadMatchingLocalUsers: utenti già legati al provider più quelli con
-- matricola, email o externalId presenti nel file (confronto esatto, come
-- l'Op.in della 1.x). Senza ORDER BY nella 1.x: posizione fisica.
SELECT * FROM users
WHERE "deletedAt" IS NULL AND (
  "externalSource" = sqlc.arg('source')::text
  OR matricola = ANY(sqlc.arg('matricole')::text[])
  OR email = ANY(sqlc.arg('emails')::text[])
  OR ("externalSource" = sqlc.arg('source')::text AND "externalId" = ANY(sqlc.arg('external_ids')::text[]))
)
ORDER BY (ctid::text::point)[0], (ctid::text::point)[1];

-- name: ImpCountActiveExternal :one
-- User.count({ where: { externalSource: source, isActive: true } }).
SELECT count(*) FROM users
WHERE "deletedAt" IS NULL AND "externalSource" = $1 AND "isActive" = true;

-- name: ImpInsertExternalUser :one
-- User.create(createData) di applyDiffInTransaction, con i default del
-- modello User.
INSERT INTO users (
  email, "firstName", "lastName", role, status, matricola, "courseId", "m365Groups", "isActive",
  "emailNotifications", "notifyOnConfirmation", "notifyOnReminder", "notifyOnCancellation",
  "notifyOnAnnouncements", "failedLoginAttempts", "tokenVersion", "twoFaEnabled",
  "externalSource", "externalId", "lastExternalSyncAt", "contractType",
  "monteOreBypassDayConstraint", "createdAt", "updatedAt"
) VALUES (
  sqlc.arg('email'), sqlc.arg('first_name'), sqlc.arg('last_name'), sqlc.arg('role')::enum_users_role,
  'pending', sqlc.narg('matricola'), sqlc.narg('course_id'), '[]', sqlc.arg('is_active'),
  true, true, true, true, true, 0, 0, false,
  sqlc.arg('external_source'), sqlc.narg('external_id'), sqlc.arg('now'), sqlc.narg('contract_type'),
  false, sqlc.arg('now'), sqlc.arg('now')
)
RETURNING id;

-- name: ImpUpdateExternalUser :exec
-- u.update(updates): legame al provider sempre, i campi del profilo solo
-- se cambiati; un'email diversa azzera il rimbalzo (beforeUpdate di User).
UPDATE users SET
  "externalSource" = sqlc.arg('external_source'),
  "externalId" = sqlc.narg('external_id'),
  "lastExternalSyncAt" = sqlc.arg('now'),
  email = sqlc.arg('email')::text,
  "firstName" = sqlc.arg('first_name'),
  "lastName" = sqlc.arg('last_name'),
  role = sqlc.arg('role')::enum_users_role,
  matricola = sqlc.narg('matricola'),
  "isActive" = sqlc.narg('is_active'),
  "contractType" = sqlc.narg('contract_type'),
  "courseId" = sqlc.narg('course_id'),
  "emailBouncedAt" = CASE WHEN email IS DISTINCT FROM sqlc.arg('email')::text THEN NULL ELSE "emailBouncedAt" END,
  "emailBouncedReason" = CASE WHEN email IS DISTINCT FROM sqlc.arg('email')::text THEN NULL ELSE "emailBouncedReason" END,
  "updatedAt" = sqlc.arg('now')
WHERE id = sqlc.arg('id');

-- name: ImpOrphanUser :exec
-- Orfano: mai cancellato, solo disattivato con una nota.
UPDATE users SET "isActive" = false, "externalStatusNote" = sqlc.arg('note'),
  "lastExternalSyncAt" = sqlc.arg('now'), "updatedAt" = sqlc.arg('now')
WHERE id = sqlc.arg('id');

-- name: ImpInsertCourseOnDemand :one
-- resolveCourse: Course.create({ code, name, levels: [], isActive: true }).
INSERT INTO courses (code, name, levels, "isActive", "createdAt", "updatedAt")
VALUES (sqlc.arg('code'), sqlc.arg('name'), '[]', true, sqlc.arg('now'), sqlc.arg('now'))
RETURNING id;

-- name: ImpConfigByProvider :one
-- IntegrationConfig.findOne({ where: { provider }, order: [['id', 'ASC']] }).
SELECT * FROM integration_configs WHERE provider = $1 ORDER BY id LIMIT 1;

-- name: ImpUpdateConfigLastRun :exec
UPDATE integration_configs SET
  "lastRunAt" = sqlc.arg('now'),
  "lastRunStatus" = sqlc.arg('status'),
  "lastRunSummary" = sqlc.arg('summary'),
  "lastErrorMessage" = sqlc.narg('last_error_message'),
  "updatedAt" = sqlc.arg('now')
WHERE id = sqlc.arg('id');

-- name: ImpInsertRun :one
-- IntegrationSyncRun.create({ ..., status: 'in_progress' }).
INSERT INTO integration_sync_runs (
  "configId", "instituteId", provider, "actorId", "startedAt", "triggeredBy", status, fetched,
  created, updated, skipped, orphaned, errors, "createdAt", "updatedAt"
) VALUES (
  sqlc.narg('config_id'), sqlc.narg('institute_id'), sqlc.arg('provider'), sqlc.arg('actor_id'),
  sqlc.arg('now'), 'manual', 'in_progress', sqlc.arg('fetched'), 0, 0, 0, 0, 0, sqlc.arg('now'), sqlc.arg('now')
)
RETURNING id;

-- name: ImpFinishRun :exec
UPDATE integration_sync_runs SET
  "finishedAt" = sqlc.arg('now'),
  status = sqlc.arg('status'),
  created = sqlc.arg('created'),
  updated = sqlc.arg('updated'),
  skipped = 0,
  orphaned = sqlc.arg('orphaned'),
  errors = sqlc.arg('errors'),
  "errorPayload" = sqlc.narg('error_payload'),
  "diffSnapshot" = sqlc.narg('diff_snapshot'),
  "updatedAt" = sqlc.arg('now')
WHERE id = sqlc.arg('id');

-- name: ImpFailRun :exec
UPDATE integration_sync_runs SET
  "finishedAt" = sqlc.arg('now'),
  status = 'failed',
  "errorPayload" = sqlc.arg('error_payload'),
  "updatedAt" = sqlc.arg('now')
WHERE id = sqlc.arg('id');

-- name: ImpListRuns :many
-- GET /runs: ultimi run (filtri facoltativi), con l'autore.
SELECT sqlc.embed(r), a.id AS actor_id, a."firstName" AS actor_first_name,
  a."lastName" AS actor_last_name, a.email AS actor_email
FROM integration_sync_runs r
LEFT JOIN users a ON a.id = r."actorId" AND a."deletedAt" IS NULL
WHERE (sqlc.narg('provider')::text IS NULL OR r.provider = sqlc.narg('provider')::text)
  AND (sqlc.narg('config_id')::int IS NULL OR r."configId" = sqlc.narg('config_id')::int)
ORDER BY r."createdAt" DESC, (r.ctid::text::point)[0], (r.ctid::text::point)[1]
LIMIT sqlc.arg('lim');

-- name: ImpRunByID :one
SELECT * FROM integration_sync_runs WHERE id = $1;

-- name: ImpPreviousSuccessRun :one
-- Il run "success" precedente dello stesso provider (id minore), il più
-- recente per startedAt.
SELECT * FROM integration_sync_runs
WHERE provider = sqlc.arg('provider') AND status = 'success' AND id < sqlc.arg('id')
ORDER BY "startedAt" DESC, (ctid::text::point)[0], (ctid::text::point)[1]
LIMIT 1;
