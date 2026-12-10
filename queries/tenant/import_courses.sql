-- Import CSV dei corsi (POST /api/courses/import di routes/courses.js della
-- 1.x) e risoluzione dei corsi negli import di Isidata/ESSE3
-- (services/integrations/importWorkflow.js). courses è paranoid: dove la
-- 1.x non passa paranoid:false le righe con "deletedAt" non esistono.

-- name: ImpCourseByCodeAny :one
-- Course.findOne({ where: { code }, paranoid: false }).
SELECT * FROM courses WHERE code = $1
ORDER BY (ctid::text::point)[0], (ctid::text::point)[1]
LIMIT 1;

-- name: ImpCourseByCode :one
-- Course.findOne({ where: { code } }).
SELECT * FROM courses WHERE code = $1 AND "deletedAt" IS NULL
ORDER BY (ctid::text::point)[0], (ctid::text::point)[1]
LIMIT 1;

-- name: ImpCourseByName :one
-- Course.findOne({ where: { name } }).
SELECT * FROM courses WHERE name = $1 AND "deletedAt" IS NULL
ORDER BY (ctid::text::point)[0], (ctid::text::point)[1]
LIMIT 1;

-- name: ImpActiveCourseCodes :many
-- loadCourseCodeToIdMap: i corsi attivi (l'ultimo con lo stesso codice
-- vince nella Map, come nella 1.x).
SELECT id, code FROM courses WHERE "isActive" = true AND "deletedAt" IS NULL
ORDER BY (ctid::text::point)[0], (ctid::text::point)[1];

-- name: ImpRestoreCourse :exec
-- existing.restore() seguito da existing.update({ name, isActive: true }).
UPDATE courses SET "deletedAt" = NULL, name = sqlc.arg('name'), "isActive" = true,
  "updatedAt" = sqlc.arg('now')
WHERE id = sqlc.arg('id');

-- name: ImpUpdateCourse :exec
UPDATE courses SET name = sqlc.arg('name'), "isActive" = true, "updatedAt" = sqlc.arg('now')
WHERE id = sqlc.arg('id');

-- name: ImpInsertCourse :one
-- Course.create({ code, name, isActive: true, levels: [] }).
INSERT INTO courses (code, name, levels, "isActive", "createdAt", "updatedAt")
VALUES (sqlc.arg('code'), sqlc.arg('name'), '[]', true, sqlc.arg('now'), sqlc.arg('now'))
RETURNING id;
