-- Bacheca avvisi (internal/api/announcementsapi e il kiosk di publicapi),
-- come backend/routes/announcements*.js e services/announcementEmail.js della
-- 1.x. announcements è paranoid: le righe con "deletedAt" sono escluse.

-- name: AnnActiveFeed :many
-- Avvisi attivi e pubblicati, non scaduti; @pinned_only = solo i fissati.
-- La 1.x legge il doppio del limite e filtra poi l'audience.
SELECT id, title, body, "publishedAt", "expiresAt", audience, "isPinned"
FROM announcements
WHERE "isActive" = true
  AND "publishedAt" <= @now
  AND ("expiresAt" IS NULL OR "expiresAt" > @now)
  AND (NOT @pinned_only::boolean OR "isPinned" = true)
  AND "deletedAt" IS NULL
ORDER BY "isPinned" DESC, "publishedAt" DESC
LIMIT @lim;

-- name: AnnList :many
-- GET /api/admin/announcements: con l'autore; @is_active NULL = tutti.
SELECT
  a.id, a.title, a.body, a."publishedAt", a."expiresAt", a.audience,
  a."isPinned", a."isActive", a."emailSentAt", a."createdBy",
  a."createdAt", a."updatedAt", a."deletedAt",
  u.id AS author_id, u."firstName" AS author_first_name,
  u."lastName" AS author_last_name, u.email AS author_email
FROM announcements a
LEFT JOIN users u ON u.id = a."createdBy" AND u."deletedAt" IS NULL
WHERE a."deletedAt" IS NULL
  AND (sqlc.narg(is_active)::boolean IS NULL OR a."isActive" = sqlc.narg(is_active))
ORDER BY a."publishedAt" DESC;

-- name: AnnGet :one
-- Announcement.findByPk.
SELECT * FROM announcements WHERE id = @id AND "deletedAt" IS NULL;

-- name: AnnInsert :one
-- Announcement.create.
INSERT INTO announcements (
  title, body, "publishedAt", "expiresAt", audience, "isPinned", "isActive",
  "createdBy", "createdAt", "updatedAt"
) VALUES (
  @title, @body, @published_at, @expires_at, @audience, @is_pinned, @is_active,
  @created_by, @now, @now
)
RETURNING *;

-- name: AnnUpdate :one
-- ann.update(payload) con almeno un campo cambiato.
UPDATE announcements SET
  title = @title, body = @body, "publishedAt" = @published_at,
  "expiresAt" = @expires_at, audience = @audience, "isPinned" = @is_pinned,
  "isActive" = @is_active, "createdBy" = @created_by, "updatedAt" = @now
WHERE id = @id AND "deletedAt" IS NULL
RETURNING *;

-- name: AnnSoftDelete :execrows
-- ann.destroy() di un modello paranoid.
UPDATE announcements SET "deletedAt" = @now, "updatedAt" = @now
WHERE id = @id AND "deletedAt" IS NULL;

-- name: AnnHardDelete :execrows
-- ann.destroy({ force: true }).
DELETE FROM announcements WHERE id = @id;

-- name: AnnSetEmailSentAt :exec
-- ann.update({ emailSentAt }).
UPDATE announcements SET "emailSentAt" = sqlc.narg(email_sent_at), "updatedAt" = @now
WHERE id = @id;

-- name: AnnCourseExists :one
SELECT EXISTS (SELECT 1 FROM courses WHERE id = @id AND "deletedAt" IS NULL) AS ok;

-- name: AnnBuildingExists :one
SELECT EXISTS (SELECT 1 FROM buildings WHERE id = @id AND "deletedAt" IS NULL) AS ok;

-- name: AnnRecipients :many
-- Destinatari del broadcast (sendAnnouncementBroadcast): utenti attivi e
-- approvati che non hanno spento le email o gli avvisi (NULL non passa: è
-- il `!= false` di Sequelize), filtrati per ruolo o corso dell'audience.
SELECT id, email, "firstName", "lastName"
FROM users
WHERE "isActive" = true AND status = 'approved'
  AND "emailNotifications" <> false AND "notifyOnAnnouncements" <> false
  AND email IS NOT NULL AND "deletedAt" IS NULL
  AND (sqlc.narg(role)::enum_users_role IS NULL OR role = sqlc.narg(role))
  AND (sqlc.narg(course_id)::int IS NULL OR "courseId" = sqlc.narg(course_id))
ORDER BY id ASC;
