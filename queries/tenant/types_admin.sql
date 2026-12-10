-- Tipi di prenotazione e tipi di contratto (internal/api/typesapi):
-- backend/routes/bookingTypes.js e backend/routes/contractTypes.js della
-- 1.x. booking_type_catalog, contract_types, users e institutes sono
-- paranoid; monte_ore_proposals no.

-- ---------------------------------------------------------------------------
-- Tipi di prenotazione
-- ---------------------------------------------------------------------------

-- name: TypesAdminActiveBookingTypes :many
-- GET /api/booking-types: tipi attivi per ordine e etichetta, poi id.
SELECT * FROM booking_type_catalog
WHERE "isActive" AND "deletedAt" IS NULL
ORDER BY "sortOrder" ASC, label ASC, id ASC;

-- name: TypesAdminBookingTypes :many
-- GET /api/admin/booking-types: tutti, per ordine e codice.
SELECT * FROM booking_type_catalog
WHERE "deletedAt" IS NULL
ORDER BY "sortOrder" ASC, code ASC, id ASC;

-- name: TypesAdminBookingTypeForUpdate :one
SELECT * FROM booking_type_catalog WHERE code = $1 AND "deletedAt" IS NULL FOR UPDATE;

-- name: TypesAdminCountActiveBookingTypes :one
SELECT count(*)::bigint FROM booking_type_catalog WHERE "isActive" AND "deletedAt" IS NULL;

-- name: TypesAdminSaveBookingType :one
UPDATE booking_type_catalog SET
  label = sqlc.arg('label')::text,
  color = sqlc.arg('color')::text,
  icon = sqlc.arg('icon')::text,
  "sortOrder" = sqlc.arg('sort_order')::bigint::int,
  "isActive" = sqlc.arg('is_active')::bool,
  "defaultDurationMinutes" = sqlc.narg('default_duration_minutes')::bigint::int,
  description = sqlc.narg('description')::text,
  "updatedAt" = sqlc.arg('now')::pg_catalog.timestamptz
WHERE id = sqlc.arg('id')
RETURNING *;

-- ---------------------------------------------------------------------------
-- Tipi di contratto
-- ---------------------------------------------------------------------------

-- name: TypesAdminContractTypes :many
-- GET /api/contract-types: attivi (o tutti con all = true), per ordine e id.
SELECT * FROM contract_types
WHERE "deletedAt" IS NULL AND (sqlc.arg('all')::bool OR "isActive")
ORDER BY "sortOrder" ASC, id ASC;

-- name: TypesAdminContractTypeByID :one
SELECT * FROM contract_types WHERE id = $1 AND "deletedAt" IS NULL;

-- name: TypesAdminContractTypeForUpdate :one
SELECT * FROM contract_types WHERE id = $1 AND "deletedAt" IS NULL FOR UPDATE;

-- name: TypesAdminContractTypeByCode :one
-- Codice già usato nell'istituto (findOne paranoid della 1.x).
SELECT EXISTS (
  SELECT 1 FROM contract_types
  WHERE "instituteId" = sqlc.arg('institute_id') AND code = sqlc.arg('code')::text AND "deletedAt" IS NULL
)::bool;

-- name: TypesAdminFirstInstitute :one
-- getDefaultInstituteId della 1.x: il primo istituto non cancellato.
SELECT id FROM institutes WHERE "deletedAt" IS NULL ORDER BY id ASC LIMIT 1;

-- name: TypesAdminImpactUsers :many
-- Docenti senza deroga individuale che usano il codice (per cognome e nome,
-- poi id: la 1.x non fissa l'ordine a parità di nome).
SELECT id, "firstName", "lastName", email FROM users
WHERE "contractType" = sqlc.arg('code')::text AND role = 'docente'
  AND "monteOreAnnualHoursOverride" IS NULL AND "deletedAt" IS NULL
ORDER BY "lastName" ASC, "firstName" ASC, id ASC;

-- name: TypesAdminCountImpactUsers :one
SELECT count(*)::bigint FROM users
WHERE "contractType" = sqlc.arg('code')::text AND role = 'docente'
  AND "monteOreAnnualHoursOverride" IS NULL AND "deletedAt" IS NULL;

-- name: TypesAdminCountOverrideUsers :one
SELECT count(*)::bigint FROM users
WHERE "contractType" = sqlc.arg('code')::text AND role = 'docente'
  AND "monteOreAnnualHoursOverride" IS NOT NULL AND "deletedAt" IS NULL;

-- name: TypesAdminCountUsersWithContract :one
-- DELETE: utenti (di ogni ruolo, non cancellati) con il codice.
SELECT count(*)::bigint FROM users
WHERE "contractType" = sqlc.arg('code')::text AND "deletedAt" IS NULL;

-- name: TypesAdminCountDraftProposals :one
SELECT count(*)::bigint FROM monte_ore_proposals
WHERE "userId" = ANY(sqlc.arg('user_ids')::int[]) AND status = 'draft';

-- name: TypesAdminInsertContractType :one
INSERT INTO contract_types (
  "instituteId", code, label, "hoursMode", "requiresIndividualHours", "defaultHours",
  "bypassDayConstraintDefault", "isSystem", "isActive", "sortOrder", notes, "createdAt", "updatedAt"
) VALUES (
  sqlc.arg('institute_id'), sqlc.arg('code')::text, sqlc.arg('label')::text,
  sqlc.arg('hours_mode')::text, sqlc.arg('requires_individual_hours')::bool,
  sqlc.narg('default_hours')::float8, sqlc.arg('bypass_day_constraint_default')::bool,
  false, sqlc.arg('is_active')::bool, sqlc.arg('sort_order')::text::int,
  sqlc.narg('notes')::text, sqlc.arg('now')::pg_catalog.timestamptz, sqlc.arg('now')::pg_catalog.timestamptz
)
RETURNING *;

-- name: TypesAdminSaveContractType :one
UPDATE contract_types SET
  label = sqlc.arg('label')::text,
  "hoursMode" = sqlc.arg('hours_mode')::text,
  "requiresIndividualHours" = sqlc.arg('requires_individual_hours')::bool,
  "defaultHours" = sqlc.narg('default_hours')::float8,
  "bypassDayConstraintDefault" = sqlc.arg('bypass_day_constraint_default')::bool,
  "isActive" = sqlc.arg('is_active')::bool,
  "sortOrder" = sqlc.arg('sort_order')::text::int,
  notes = sqlc.narg('notes')::text,
  "updatedAt" = sqlc.arg('now')::pg_catalog.timestamptz
WHERE id = sqlc.arg('id')
RETURNING *;

-- name: TypesAdminSoftDeleteContractType :exec
-- destroy() di un'istanza paranoid: "deletedAt" e "updatedAt".
UPDATE contract_types SET "deletedAt" = sqlc.arg('now')::pg_catalog.timestamptz, "updatedAt" = sqlc.arg('now')::pg_catalog.timestamptz
WHERE id = sqlc.arg('id');
