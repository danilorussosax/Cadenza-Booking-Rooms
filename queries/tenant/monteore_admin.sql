-- Monte Ore lato coordinatore (internal/monteore, file admin_*.go): anni
-- accademici, impostazioni, sospensioni e sessioni d'esame, aggiornamento
-- del calendario con conferma d'impatto, inbox delle variazioni, pattern
-- modificati dall'admin e generazione per gli anni senza calendario
-- (routes/monteOre/{settings,suspensions,examSessions,adminAcademicYears,
-- amendmentInbox,adminProposals}.js e i servizi academicYearBootstrap.js,
-- monteOreCalendarUpdateService.js, monteOreBookingGenerator.js della 1.x).
--
-- Come in monteore.sql: dove la 1.x non ordina, l'ordine è la posizione
-- fisica (ctid); institutes è paranoid, le tabelle monte_ore_* no.

-- name: MoAdmFirstInstituteID :one
-- resolveDefaultInstituteId: Institute.findOne({ order: [['id', 'ASC']] }).
SELECT id FROM institutes WHERE "deletedAt" IS NULL ORDER BY id ASC LIMIT 1;

-- name: MoAdmLockInstitute :many
-- Institute.findByPk(id, { lock: UPDATE }): serializza creazione e cambi di
-- stato degli anni dello stesso istituto. :many perché l'istituto può non
-- esserci (findByPk restituisce null senza errore).
SELECT id FROM institutes WHERE id = $1 AND "deletedAt" IS NULL FOR UPDATE;

-- name: MoAdmSettingsList :many
-- GET /settings/list: per anno decrescente.
SELECT * FROM monte_ore_settings
WHERE (sqlc.narg('academic_year')::text IS NULL OR "academicYear" = sqlc.narg('academic_year')::text)
ORDER BY "academicYear" DESC, (ctid::text::point)[0], (ctid::text::point)[1];

-- name: MoAdmSettingsOf :one
-- MonteOreSettings.findOne({ where: { academicYear, instituteId } }).
SELECT * FROM monte_ore_settings
WHERE "academicYear" = sqlc.arg('academic_year') AND "instituteId" = sqlc.arg('institute_id')
ORDER BY (ctid::text::point)[0], (ctid::text::point)[1] LIMIT 1;

-- name: MoAdmSettingsOfForUpdate :one
SELECT * FROM monte_ore_settings
WHERE "academicYear" = sqlc.arg('academic_year') AND "instituteId" = sqlc.arg('institute_id')
ORDER BY (ctid::text::point)[0], (ctid::text::point)[1] LIMIT 1
FOR UPDATE;

-- name: MoAdmSettingsByID :one
SELECT * FROM monte_ore_settings WHERE id = $1;

-- name: MoAdmInsertSettings :one
INSERT INTO monte_ore_settings (
  "instituteId", "academicYear", status, "academicYearStart", "academicYearEnd",
  "lessonsStartDate", "lessonsEndDate", "submissionWindowStart", "submissionWindowEnd",
  "minRequiredHours", "maxAmendmentsPerYear", "isActiveForTeachers", "maxHoursPerDay",
  "dailyBreakAfterHours", "dailyBreakMinutes", "createdAt", "updatedAt"
) VALUES (
  sqlc.arg('institute_id'), sqlc.arg('academic_year'), sqlc.arg('status'),
  sqlc.arg('academic_year_start'), sqlc.arg('academic_year_end'),
  sqlc.arg('lessons_start_date'), sqlc.arg('lessons_end_date'),
  sqlc.arg('submission_window_start'), sqlc.arg('submission_window_end'),
  sqlc.arg('min_required_hours'), sqlc.arg('max_amendments_per_year'), false,
  sqlc.narg('max_hours_per_day'), sqlc.narg('daily_break_after_hours'),
  sqlc.narg('daily_break_minutes'), sqlc.arg('now'), sqlc.arg('now')
)
RETURNING *;

-- name: MoAdmSaveSettings :one
-- settings.update(values): riscrive i campi modificabili.
UPDATE monte_ore_settings SET
  "academicYearStart" = sqlc.arg('academic_year_start'),
  "academicYearEnd" = sqlc.arg('academic_year_end'),
  "lessonsStartDate" = sqlc.arg('lessons_start_date'),
  "lessonsEndDate" = sqlc.arg('lessons_end_date'),
  "submissionWindowStart" = sqlc.arg('submission_window_start'),
  "submissionWindowEnd" = sqlc.arg('submission_window_end'),
  "minRequiredHours" = sqlc.arg('min_required_hours'),
  "maxAmendmentsPerYear" = sqlc.arg('max_amendments_per_year'),
  "maxHoursPerDay" = sqlc.narg('max_hours_per_day'),
  "dailyBreakAfterHours" = sqlc.narg('daily_break_after_hours'),
  "dailyBreakMinutes" = sqlc.narg('daily_break_minutes'),
  status = sqlc.arg('status'),
  "isActiveForTeachers" = sqlc.arg('is_active_for_teachers'),
  "updatedAt" = sqlc.arg('now')
WHERE id = sqlc.arg('id')
RETURNING *;

-- name: MoAdmDeactivateForTeachers :execrows
-- MonteOreSettings.update({ isActiveForTeachers: false }, { where }) di
-- activate-for-teachers: tutti gli anni attivi dell'istituto o solo uno.
UPDATE monte_ore_settings SET "isActiveForTeachers" = false, "updatedAt" = sqlc.arg('now')
WHERE "instituteId" = sqlc.arg('institute_id') AND "isActiveForTeachers" = true
  AND (sqlc.narg('only_id')::int IS NULL OR id = sqlc.narg('only_id')::int);

-- name: MoAdmProposalsOfYearForUpdate :many
-- updateCalendar: MonteOreProposal.findAll({ where: { academicYear }, lock }).
SELECT * FROM monte_ore_proposals WHERE "academicYear" = $1
ORDER BY (ctid::text::point)[0], (ctid::text::point)[1]
FOR UPDATE;

-- name: MoAdmSetSlotLock :exec
-- slot.update({ isLocked, lockReason }) degli slot non selezionati.
UPDATE monte_ore_slots SET "isLocked" = sqlc.arg('is_locked'), "lockReason" = sqlc.narg('lock_reason'),
  "updatedAt" = sqlc.arg('now')
WHERE id = sqlc.arg('id');

-- name: MoAdmSuspendSlot :one
-- slot.update({ isActive: false, isLocked: true, lockReason }) delle lezioni
-- sospese dal calendario.
UPDATE monte_ore_slots SET "isActive" = false, "isLocked" = true, "lockReason" = sqlc.arg('lock_reason'),
  "updatedAt" = sqlc.arg('now')
WHERE id = sqlc.arg('id')
RETURNING *;

-- name: MoAdmClearSlotBooking :one
-- slot.update({ bookingId: null }) di cancelForSlots.
UPDATE monte_ore_slots SET "bookingId" = NULL, "updatedAt" = sqlc.arg('now')
WHERE id = sqlc.arg('id')
RETURNING *;

-- name: MoAdmFlagCalendarRevalidation :exec
-- proposal.update(...) dopo la sospensione di lezioni dal calendario.
UPDATE monte_ore_proposals SET
  "requiresRevalidation" = true,
  "revalidationReason" = sqlc.arg('reason'),
  revision = sqlc.arg('revision'),
  "totalHoursRequested" = sqlc.arg('total'),
  "updatedAt" = sqlc.arg('now')
WHERE id = sqlc.arg('id');

-- name: MoAdmSetProposalRevision :exec
-- plan.proposal.update({ revision }) dopo una modifica admin dei pattern.
UPDATE monte_ore_proposals SET revision = sqlc.arg('revision'), "updatedAt" = sqlc.arg('now')
WHERE id = sqlc.arg('id');

-- name: MoAdmSuspensionsOfYear :many
-- GET /suspensions: MonteOreSuspension.findAll({ where: { academicYear },
-- order: [['dateFrom', 'ASC']] }).
SELECT * FROM monte_ore_suspensions WHERE "academicYear" = $1
ORDER BY "dateFrom" ASC, (ctid::text::point)[0], (ctid::text::point)[1];

-- name: MoAdmExamSessions :many
-- GET /exam-sessions: categoria exam_session, dell'istituto delle
-- impostazioni se ci sono.
SELECT * FROM monte_ore_suspensions
WHERE "academicYear" = sqlc.arg('academic_year') AND category = 'exam_session'
  AND (sqlc.narg('institute_id')::int IS NULL OR "instituteId" = sqlc.narg('institute_id')::int)
ORDER BY "dateFrom" ASC, (ctid::text::point)[0], (ctid::text::point)[1];

-- name: MoAdmSuspensionsOfInstitute :many
-- Sospensioni di un anno dell'istituto (bootstrap e anno sorgente), in
-- posizione fisica.
SELECT * FROM monte_ore_suspensions
WHERE "instituteId" = sqlc.arg('institute_id') AND "academicYear" = sqlc.arg('academic_year')
ORDER BY (ctid::text::point)[0], (ctid::text::point)[1];

-- name: MoAdmCountSuspensions :one
SELECT count(*) FROM monte_ore_suspensions
WHERE "instituteId" = sqlc.arg('institute_id') AND "academicYear" = sqlc.arg('academic_year');

-- name: MoAdmSuspensionByID :one
SELECT * FROM monte_ore_suspensions WHERE id = $1;

-- name: MoAdmDuplicateSuspension :one
-- findExistingSuspension: stesso istituto, anno, date e nome (minuscolo,
-- senza spazi ai lati).
SELECT * FROM monte_ore_suspensions
WHERE "instituteId" = sqlc.arg('institute_id') AND "academicYear" = sqlc.arg('academic_year')
  AND "dateFrom" = sqlc.arg('date_from') AND "dateTo" = sqlc.arg('date_to')
  AND LOWER(name) = LOWER(sqlc.arg('name')::text)
ORDER BY (ctid::text::point)[0], (ctid::text::point)[1] LIMIT 1;

-- name: MoAdmInsertSuspension :one
INSERT INTO monte_ore_suspensions (
  "instituteId", "academicYear", name, "dateFrom", "dateTo", kind, category, notes,
  "bookingRuleExceptionId", "createdAt", "updatedAt"
) VALUES (
  sqlc.arg('institute_id'), sqlc.arg('academic_year'), sqlc.arg('name'), sqlc.arg('date_from'),
  sqlc.arg('date_to'), sqlc.arg('kind')::enum_monte_ore_suspensions_kind,
  sqlc.arg('category')::enum_monte_ore_suspensions_category, sqlc.narg('notes'),
  sqlc.narg('booking_rule_exception_id'), sqlc.arg('now'), sqlc.arg('now')
)
RETURNING *;

-- name: MoAdmSaveSuspension :one
UPDATE monte_ore_suspensions SET
  name = sqlc.arg('name'),
  "dateFrom" = sqlc.arg('date_from'),
  "dateTo" = sqlc.arg('date_to'),
  kind = sqlc.arg('kind')::enum_monte_ore_suspensions_kind,
  category = sqlc.arg('category')::enum_monte_ore_suspensions_category,
  notes = sqlc.narg('notes'),
  "updatedAt" = sqlc.arg('now')
WHERE id = sqlc.arg('id')
RETURNING *;

-- name: MoAdmDeleteSuspension :exec
DELETE FROM monte_ore_suspensions WHERE id = $1;

-- name: MoAdmInsertRuleException :one
-- BookingRuleException.create della sospensione applicata a tutte le
-- prenotazioni (blocco per tutti i ruoli).
INSERT INTO booking_rule_exceptions (
  role, name, kind, "dateFrom", "dateTo", "isActive", notes, "createdAt", "updatedAt"
) VALUES (
  'all', sqlc.arg('name'), 'block', sqlc.arg('date_from'), sqlc.arg('date_to'), true,
  sqlc.arg('notes'), sqlc.arg('now'), sqlc.arg('now')
)
RETURNING id;

-- name: MoAdmUpdateRuleException :exec
-- BookingRuleException.update(linked, { where: { id } }): solo i campi
-- presenti (narg NULL = invariato; nome e date non sono mai NULL).
UPDATE booking_rule_exceptions SET
  name = COALESCE(sqlc.narg('name')::text, name),
  "dateFrom" = COALESCE(sqlc.narg('date_from')::date, "dateFrom"),
  "dateTo" = COALESCE(sqlc.narg('date_to')::date, "dateTo"),
  "updatedAt" = sqlc.arg('now')
WHERE id = sqlc.arg('id');

-- name: MoAdmDeleteRuleException :exec
DELETE FROM booking_rule_exceptions WHERE id = $1;

-- name: MoAdmAmendmentsInbox :many
-- GET /amendments: tutte le variazioni, più recenti prima.
SELECT * FROM monte_ore_amendments
WHERE (sqlc.narg('status')::text IS NULL OR status::text = sqlc.narg('status')::text)
  AND (sqlc.narg('proposal_id')::int IS NULL OR "proposalId" = sqlc.narg('proposal_id')::int)
ORDER BY "createdAt" DESC, id DESC;

-- name: MoAdmPendingAmendmentsCount :one
SELECT count(*) FROM monte_ore_amendments WHERE status = 'pending';

-- name: MoAdmProposalsByIDs :many
SELECT * FROM monte_ore_proposals WHERE id = ANY(sqlc.arg('ids')::int[]);

-- name: MoAdmSlotsByIDs :many
SELECT * FROM monte_ore_slots WHERE id = ANY(sqlc.arg('ids')::int[]);

-- name: MoAdmUsersByIDs :many
-- Include "requester" dell'inbox: i richiedenti cancellati non compaiono.
SELECT * FROM users WHERE id = ANY(sqlc.arg('ids')::int[]) AND "deletedAt" IS NULL;

-- name: MoAdmActiveUnlockedSlots :many
-- generateFromPatterns: MonteOreSlot.findAll({ where: { proposalId,
-- isActive: true, isLocked: false } }).
SELECT * FROM monte_ore_slots WHERE "proposalId" = $1 AND "isActive" = true AND "isLocked" = false;

-- name: MoAdmCountSlots :one
SELECT count(*) FROM monte_ore_slots WHERE "proposalId" = $1;

-- name: MoAdmModuleEnabled :one
-- requireModuleEnabled('monteOre'): il flag del primo istituto (senza
-- istituti il modulo è attivo).
SELECT "moduleMonteOreEnabled" FROM institutes WHERE "deletedAt" IS NULL ORDER BY id ASC LIMIT 1;
