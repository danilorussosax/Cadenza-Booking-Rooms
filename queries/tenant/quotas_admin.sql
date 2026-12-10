-- Quote di prenotazione (internal/api/quotasapi): backend/routes/quotas.js
-- della 1.x. booking_quotas è paranoid: le righe con "deletedAt" non
-- esistono per l'applicazione (ma restano nel vincolo UNIQUE).

-- name: QuotasAdminList :many
-- GET /api/admin/quotas: filtri facoltativi (NULL = nessun filtro); ordine
-- per ruolo e tipo d'ambito (ordine degli ENUM), valore, poi id.
SELECT * FROM booking_quotas
WHERE "deletedAt" IS NULL
  AND (sqlc.narg('role')::text IS NULL OR role::text = sqlc.narg('role')::text)
  AND (sqlc.narg('scope_kind')::text IS NULL OR "scopeKind"::text = sqlc.narg('scope_kind')::text)
  AND (sqlc.narg('is_active')::bool IS NULL OR "isActive" = sqlc.narg('is_active')::bool)
ORDER BY role ASC, "scopeKind" ASC, "scopeValue" ASC, id ASC;

-- name: QuotasAdminForUpdate :one
SELECT * FROM booking_quotas WHERE id = $1 AND "deletedAt" IS NULL FOR UPDATE;

-- name: QuotasAdminInsert :one
INSERT INTO booking_quotas (
  role, "scopeKind", "scopeValue", "maxHoursPerWeek", "maxHoursPerDay",
  "maxHoursPerMonth", "maxBookings", "daysOfWeek", "timeFrom", "timeTo",
  "isActive", "createdAt", "updatedAt"
) VALUES (
  sqlc.arg('role')::text::enum_booking_quotas_role,
  sqlc.arg('scope_kind')::text::"enum_booking_quotas_scopeKind",
  sqlc.arg('scope_value')::text,
  sqlc.arg('max_hours_per_week')::float8::int,
  sqlc.arg('max_hours_per_day')::float8::int,
  sqlc.arg('max_hours_per_month')::float8::int,
  sqlc.arg('max_bookings')::float8::int,
  sqlc.arg('days_of_week')::json,
  sqlc.narg('time_from')::text,
  sqlc.narg('time_to')::text,
  sqlc.arg('is_active')::bool,
  sqlc.arg('now')::pg_catalog.timestamptz,
  sqlc.arg('now')::pg_catalog.timestamptz
)
RETURNING *;

-- name: QuotasAdminUpdate :one
UPDATE booking_quotas SET
  role = sqlc.arg('role')::text::enum_booking_quotas_role,
  "scopeKind" = sqlc.arg('scope_kind')::text::"enum_booking_quotas_scopeKind",
  "scopeValue" = sqlc.arg('scope_value')::text,
  "maxHoursPerWeek" = sqlc.arg('max_hours_per_week')::float8::int,
  "maxHoursPerDay" = sqlc.arg('max_hours_per_day')::float8::int,
  "maxHoursPerMonth" = sqlc.arg('max_hours_per_month')::float8::int,
  "maxBookings" = sqlc.arg('max_bookings')::float8::int,
  "daysOfWeek" = sqlc.arg('days_of_week')::json,
  "timeFrom" = sqlc.narg('time_from')::text,
  "timeTo" = sqlc.narg('time_to')::text,
  "isActive" = sqlc.arg('is_active')::bool,
  "updatedAt" = sqlc.arg('now')::pg_catalog.timestamptz
WHERE id = sqlc.arg('id')
RETURNING *;

-- name: QuotasAdminSoftDelete :exec
-- destroy() di un'istanza paranoid: "deletedAt" e "updatedAt".
UPDATE booking_quotas SET "deletedAt" = sqlc.arg('now')::pg_catalog.timestamptz, "updatedAt" = sqlc.arg('now')::pg_catalog.timestamptz
WHERE id = sqlc.arg('id');

-- name: QuotasAdminHardDelete :exec
-- destroy({ force: true }).
DELETE FROM booking_quotas WHERE id = $1;
