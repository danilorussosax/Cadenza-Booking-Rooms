-- Regole di prenotazione ed eccezioni (internal/api/rulesapi):
-- backend/routes/rules.js e backend/services/exceptionOverlapService.js
-- della 1.x.
--
-- booking_rules e booking_rule_exceptions non sono paranoid; rooms,
-- buildings, users e bookings sì (le righe con "deletedAt" non esistono per
-- l'applicazione). Gli istanti arrivano dal chiamante (orologio
-- dell'applicazione, al millisecondo come Sequelize).

-- ---------------------------------------------------------------------------
-- Regole per ruolo
-- ---------------------------------------------------------------------------

-- name: RulesAdminList :many
-- GET /api/rules: ordine per ruolo (ordine dell'ENUM), come la 1.x.
SELECT * FROM booking_rules ORDER BY role ASC, id ASC;

-- name: RulesAdminByRole :one
SELECT * FROM booking_rules WHERE role = sqlc.arg('role')::text::enum_booking_rules_role
ORDER BY id LIMIT 1;

-- name: RulesAdminUpsert :one
-- PUT /api/rules/:role: BookingRule.upsert({ ...req.body, role }) della 1.x,
-- cioè INSERT … ON CONFLICT ("role") DO UPDATE dei soli campi presenti nel
-- corpo (set_* = true), più role e "updatedAt". I valori d'inserimento dei
-- campi assenti sono i default del modello, calcolati dal chiamante.
INSERT INTO booking_rules (
  role, "maxActiveBookings", "maxHoursPerWeek", "maxHoursPerDay",
  "maxBookingDurationMinutes", "minBookingDurationMinutes", "maxAdvanceDays",
  "minAdvanceHours", "cancellationDeadlineHours", "minIntervalBetweenBookingsMinutes",
  "allowRecurring", "allowNightHours", "allowedStartTime", "allowedEndTime",
  "createdAt", "updatedAt"
) VALUES (
  sqlc.arg('role')::text::enum_booking_rules_role,
  sqlc.arg('max_active_bookings')::bigint::int,
  sqlc.arg('max_hours_per_week')::bigint::int,
  sqlc.arg('max_hours_per_day')::bigint::int,
  sqlc.arg('max_booking_duration_minutes')::bigint::int,
  sqlc.arg('min_booking_duration_minutes')::bigint::int,
  sqlc.arg('max_advance_days')::bigint::int,
  sqlc.arg('min_advance_hours')::bigint::int,
  sqlc.arg('cancellation_deadline_hours')::bigint::int,
  sqlc.arg('min_interval_between_bookings_minutes')::bigint::int,
  sqlc.arg('allow_recurring')::bool,
  sqlc.arg('allow_night_hours')::bool,
  sqlc.arg('allowed_start_time')::text,
  sqlc.arg('allowed_end_time')::text,
  sqlc.arg('now')::pg_catalog.timestamptz,
  sqlc.arg('now')::pg_catalog.timestamptz
)
ON CONFLICT (role) DO UPDATE SET
  role = EXCLUDED.role,
  "maxActiveBookings" = CASE WHEN sqlc.arg('set_max_active_bookings')::bool THEN EXCLUDED."maxActiveBookings" ELSE booking_rules."maxActiveBookings" END,
  "maxHoursPerWeek" = CASE WHEN sqlc.arg('set_max_hours_per_week')::bool THEN EXCLUDED."maxHoursPerWeek" ELSE booking_rules."maxHoursPerWeek" END,
  "maxHoursPerDay" = CASE WHEN sqlc.arg('set_max_hours_per_day')::bool THEN EXCLUDED."maxHoursPerDay" ELSE booking_rules."maxHoursPerDay" END,
  "maxBookingDurationMinutes" = CASE WHEN sqlc.arg('set_max_booking_duration_minutes')::bool THEN EXCLUDED."maxBookingDurationMinutes" ELSE booking_rules."maxBookingDurationMinutes" END,
  "minBookingDurationMinutes" = CASE WHEN sqlc.arg('set_min_booking_duration_minutes')::bool THEN EXCLUDED."minBookingDurationMinutes" ELSE booking_rules."minBookingDurationMinutes" END,
  "maxAdvanceDays" = CASE WHEN sqlc.arg('set_max_advance_days')::bool THEN EXCLUDED."maxAdvanceDays" ELSE booking_rules."maxAdvanceDays" END,
  "minAdvanceHours" = CASE WHEN sqlc.arg('set_min_advance_hours')::bool THEN EXCLUDED."minAdvanceHours" ELSE booking_rules."minAdvanceHours" END,
  "cancellationDeadlineHours" = CASE WHEN sqlc.arg('set_cancellation_deadline_hours')::bool THEN EXCLUDED."cancellationDeadlineHours" ELSE booking_rules."cancellationDeadlineHours" END,
  "minIntervalBetweenBookingsMinutes" = CASE WHEN sqlc.arg('set_min_interval_between_bookings_minutes')::bool THEN EXCLUDED."minIntervalBetweenBookingsMinutes" ELSE booking_rules."minIntervalBetweenBookingsMinutes" END,
  "allowRecurring" = CASE WHEN sqlc.arg('set_allow_recurring')::bool THEN EXCLUDED."allowRecurring" ELSE booking_rules."allowRecurring" END,
  "allowNightHours" = CASE WHEN sqlc.arg('set_allow_night_hours')::bool THEN EXCLUDED."allowNightHours" ELSE booking_rules."allowNightHours" END,
  "allowedStartTime" = CASE WHEN sqlc.arg('set_allowed_start_time')::bool THEN EXCLUDED."allowedStartTime" ELSE booking_rules."allowedStartTime" END,
  "allowedEndTime" = CASE WHEN sqlc.arg('set_allowed_end_time')::bool THEN EXCLUDED."allowedEndTime" ELSE booking_rules."allowedEndTime" END,
  "updatedAt" = EXCLUDED."updatedAt"
RETURNING *;

-- ---------------------------------------------------------------------------
-- Eccezioni
-- ---------------------------------------------------------------------------

-- name: RulesAdminListExceptions :many
-- GET /api/rules/exceptions: ?role → il ruolo e 'all' (NULL = tutti),
-- ?roomId → le eccezioni globali e quelle dell'aula (NULL = tutte). L'aula
-- inclusa è solo quella non cancellata (include paranoid della 1.x). Ordine
-- per ruolo (ordine dell'ENUM) e nome, poi id (la 1.x non lo fissa).
SELECT e.*, r.id AS r_id, r.name AS r_name, r."buildingId" AS r_building_id
FROM booking_rule_exceptions e
LEFT JOIN rooms r ON r.id = e."roomId" AND r."deletedAt" IS NULL
WHERE (sqlc.narg('role')::text IS NULL OR e.role::text IN (sqlc.narg('role')::text, 'all'))
  AND (sqlc.narg('room_id')::bigint IS NULL OR e."roomId" IS NULL OR e."roomId" = sqlc.narg('room_id')::bigint)
ORDER BY e.role ASC, e.name ASC, e.id ASC;

-- name: RulesAdminExceptionByID :one
SELECT * FROM booking_rule_exceptions WHERE id = $1;

-- name: RulesAdminExceptionForUpdate :one
SELECT * FROM booking_rule_exceptions WHERE id = $1 FOR UPDATE;

-- name: RulesAdminRoomExists :one
-- assertRoomExists della 1.x: Room.findByPk (paranoid).
SELECT EXISTS (SELECT 1 FROM rooms WHERE id = sqlc.arg('id')::bigint AND "deletedAt" IS NULL)::bool;

-- name: RulesAdminInsertException :one
INSERT INTO booking_rule_exceptions (
  role, "roomId", name, kind, "daysOfWeek", "dateFrom", "dateTo", "startTime",
  "endTime", "maxHoursInWindow", "isActive", notes, "createdAt", "updatedAt"
) VALUES (
  sqlc.arg('role')::text::enum_booking_rule_exceptions_role,
  sqlc.narg('room_id')::bigint::int,
  sqlc.arg('name')::text,
  sqlc.arg('kind')::text::enum_booking_rule_exceptions_kind,
  sqlc.narg('days_of_week')::json,
  sqlc.narg('date_from')::date,
  sqlc.narg('date_to')::date,
  sqlc.narg('start_time')::text,
  sqlc.narg('end_time')::text,
  sqlc.narg('max_hours_in_window')::float8,
  sqlc.arg('is_active')::bool,
  sqlc.narg('notes')::text,
  sqlc.arg('now')::pg_catalog.timestamptz,
  sqlc.arg('now')::pg_catalog.timestamptz
)
RETURNING *;

-- name: RulesAdminUpdateException :one
UPDATE booking_rule_exceptions SET
  role = sqlc.arg('role')::text::enum_booking_rule_exceptions_role,
  "roomId" = sqlc.narg('room_id')::bigint::int,
  name = sqlc.arg('name')::text,
  kind = sqlc.arg('kind')::text::enum_booking_rule_exceptions_kind,
  "daysOfWeek" = sqlc.narg('days_of_week')::json,
  "dateFrom" = sqlc.narg('date_from')::date,
  "dateTo" = sqlc.narg('date_to')::date,
  "startTime" = sqlc.narg('start_time')::text,
  "endTime" = sqlc.narg('end_time')::text,
  "maxHoursInWindow" = sqlc.narg('max_hours_in_window')::float8,
  "isActive" = sqlc.arg('is_active')::bool,
  notes = sqlc.narg('notes')::text,
  "updatedAt" = sqlc.arg('now')::pg_catalog.timestamptz
WHERE id = sqlc.arg('id')
RETURNING *;

-- name: RulesAdminDeleteException :execrows
DELETE FROM booking_rule_exceptions WHERE id = $1;

-- ---------------------------------------------------------------------------
-- Prenotazioni che cadono in un blocco (exceptionOverlapService.js)
-- ---------------------------------------------------------------------------

-- name: RulesAdminOverlapCandidates :many
-- findOverlappingBookings della 1.x, parte SQL: prenotazioni confermate e
-- future (startTime > now) nell'intervallo di date dell'eccezione
-- (from_time/to_time NULL = nessun limite), dell'aula (NULL = tutte), di
-- utenti del ruolo (role 'all' = tutti tranne gli admin). Giorni della
-- settimana e fascia oraria si filtrano in Go nel fuso dell'istituto.
-- Ordine per inizio, poi id (la 1.x ordina solo per inizio).
SELECT b.id, b."startTime", b."endTime", b.purpose, b.type::text AS type, b."checkedInAt",
       u.id AS u_id, u."firstName" AS u_first_name, u."lastName" AS u_last_name,
       u.email AS u_email, u.role::text AS u_role,
       r.id AS r_id, r.name AS r_name,
       bu.id AS bu_id, bu.name AS bu_name
FROM bookings b
JOIN users u ON u.id = b."userId" AND u."deletedAt" IS NULL
LEFT JOIN rooms r ON r.id = b."roomId" AND r."deletedAt" IS NULL
LEFT JOIN buildings bu ON bu.id = r."buildingId" AND bu."deletedAt" IS NULL
WHERE b.status = 'confirmed'
  AND b."deletedAt" IS NULL
  AND b."startTime" > sqlc.arg('now')::pg_catalog.timestamptz
  AND (sqlc.narg('from_time')::pg_catalog.timestamptz IS NULL OR b."endTime" > sqlc.narg('from_time')::pg_catalog.timestamptz)
  AND (sqlc.narg('to_time')::pg_catalog.timestamptz IS NULL OR b."startTime" < sqlc.narg('to_time')::pg_catalog.timestamptz)
  AND (sqlc.narg('room_id')::bigint IS NULL OR b."roomId" = sqlc.narg('room_id')::bigint)
  AND CASE WHEN sqlc.arg('role')::text = 'all' THEN u.role::text <> 'admin'
           ELSE u.role::text = sqlc.arg('role')::text END
ORDER BY b."startTime" ASC, b.id ASC;

-- name: RulesAdminMonteOreBookingIDs :many
-- Prenotazioni generate dal Monte Ore (uno slot le punta).
SELECT DISTINCT "bookingId"::int AS booking_id FROM monte_ore_slots
WHERE "bookingId" = ANY(sqlc.arg('ids')::int[]);

-- name: RulesAdminCancelBookings :exec
-- cancelOverlappingBookings: Booking.update in blocco (anche "updatedAt"),
-- solo le prenotazioni ancora confermate e non cancellate.
UPDATE bookings SET status = 'cancelled', "cancelledAt" = sqlc.arg('now')::pg_catalog.timestamptz,
  "cancelReason" = sqlc.arg('reason')::text, "updatedAt" = sqlc.arg('now')::pg_catalog.timestamptz
WHERE id = ANY(sqlc.arg('ids')::int[]) AND status = 'confirmed' AND "deletedAt" IS NULL;

-- name: RulesAdminReleaseSlots :execrows
-- Gli slot del Monte Ore che puntavano alle prenotazioni annullate:
-- scollegati, disattivati e bloccati con la motivazione (slot.update per
-- istanza nella 1.x; monte_ore_slots non è paranoid).
UPDATE monte_ore_slots SET "bookingId" = NULL, "isActive" = false, "isLocked" = true,
  "lockReason" = sqlc.arg('lock_reason')::text, "updatedAt" = sqlc.arg('now')::pg_catalog.timestamptz
WHERE "bookingId" = ANY(sqlc.arg('ids')::int[]);
