-- Quote e regole del prestito strumenti (internal/api/loanconfigapi):
-- backend/routes/{loanQuotas,instrumentLoanRules}.js della 1.x.
-- instrument_loan_quotas è paranoid (le righe cancellate restano nel vincolo
-- UNIQUE); instrument_loan_rules no.

-- name: LoanQuotasAdminList :many
-- GET /api/admin/instrument-loan-quotas: filtri facoltativi (NULL = nessun
-- filtro); ordine per ruolo e tipo d'ambito (ordine degli ENUM), valore.
SELECT * FROM instrument_loan_quotas
WHERE "deletedAt" IS NULL
  AND (sqlc.narg('role')::text IS NULL OR role::text = sqlc.narg('role')::text)
  AND (sqlc.narg('scope_kind')::text IS NULL OR "scopeKind"::text = sqlc.narg('scope_kind')::text)
  AND (sqlc.narg('is_active')::bool IS NULL OR "isActive" = sqlc.narg('is_active')::bool)
ORDER BY role ASC, "scopeKind" ASC, "scopeValue" ASC, id ASC;

-- name: LoanQuotasAdminForUpdate :one
SELECT * FROM instrument_loan_quotas WHERE id = $1 AND "deletedAt" IS NULL FOR UPDATE;

-- name: LoanQuotasAdminInsert :one
INSERT INTO instrument_loan_quotas (
  role, "scopeKind", "scopeValue", "maxConcurrent", "maxDaysPerYear", "isActive", "createdAt", "updatedAt"
) VALUES (
  sqlc.arg('role')::text::enum_instrument_loan_quotas_role,
  sqlc.arg('scope_kind')::text::"enum_instrument_loan_quotas_scopeKind",
  sqlc.arg('scope_value')::text,
  sqlc.arg('max_concurrent')::float8::int,
  sqlc.arg('max_days_per_year')::float8::int,
  sqlc.arg('is_active')::bool,
  sqlc.arg('now')::pg_catalog.timestamptz,
  sqlc.arg('now')::pg_catalog.timestamptz
)
RETURNING *;

-- name: LoanQuotasAdminUpdate :one
UPDATE instrument_loan_quotas SET
  role = sqlc.arg('role')::text::enum_instrument_loan_quotas_role,
  "scopeKind" = sqlc.arg('scope_kind')::text::"enum_instrument_loan_quotas_scopeKind",
  "scopeValue" = sqlc.arg('scope_value')::text,
  "maxConcurrent" = sqlc.arg('max_concurrent')::float8::int,
  "maxDaysPerYear" = sqlc.arg('max_days_per_year')::float8::int,
  "isActive" = sqlc.arg('is_active')::bool,
  "updatedAt" = sqlc.arg('now')::pg_catalog.timestamptz
WHERE id = sqlc.arg('id')
RETURNING *;

-- name: LoanQuotasAdminSoftDelete :exec
-- quota.destroy() paranoid sull'istanza: anche updatedAt.
UPDATE instrument_loan_quotas SET "deletedAt" = sqlc.arg('now')::pg_catalog.timestamptz, "updatedAt" = sqlc.arg('now')::pg_catalog.timestamptz WHERE id = @id;

-- name: LoanQuotasAdminHardDelete :exec
DELETE FROM instrument_loan_quotas WHERE id = $1;

-- name: LoanRulesAll :many
SELECT * FROM instrument_loan_rules;

-- name: LoanRulesExistingCourses :many
-- Course.findAll({ where: { id: ids } }) (paranoid): gli id che esistono,
-- nell'ordine fisico delle righe come la 1.x (nessun ORDER BY).
SELECT id FROM courses WHERE id = ANY(@ids::int[]) AND "deletedAt" IS NULL
ORDER BY (ctid::text::point)[0], (ctid::text::point)[1];

-- name: LoanRulesUpsert :one
-- InstrumentLoanRule.upsert: createdAt solo alla creazione.
INSERT INTO instrument_loan_rules (family, "allowedCourseIds", notes, "createdAt", "updatedAt")
VALUES (
  sqlc.arg('family')::text::enum_instrument_loan_rules_family, sqlc.arg('allowed_course_ids')::json,
  sqlc.narg('notes')::text, sqlc.arg('now')::pg_catalog.timestamptz, sqlc.arg('now')::pg_catalog.timestamptz
)
ON CONFLICT (family) DO UPDATE SET
  "allowedCourseIds" = EXCLUDED."allowedCourseIds",
  notes = EXCLUDED.notes,
  "updatedAt" = EXCLUDED."updatedAt"
RETURNING *;

-- name: LoanRulesDelete :exec
DELETE FROM instrument_loan_rules WHERE family::text = @family::text;
