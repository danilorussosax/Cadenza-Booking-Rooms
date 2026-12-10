-- Monte Ore: proposte, pattern settimanali, slot della griglia, variazioni,
-- impostazioni dell'anno e sospensioni (internal/monteore, servizi
-- monteOre*.js della 1.x). Tutte girano nella connessione o transazione del
-- chiamante.
--
-- Dove la 1.x fa findAll/findOne senza ORDER BY l'ordine delle righe decide
-- quale errore o violazione esce per primo e l'ordine degli snapshot:
--   - slot e pattern di una proposta: la 1.x li legge con un indice
--     (("proposalId", date) e ("proposalId", "dayOfWeek")), il cui ordine a
--     parità di chiave segue gli aggiornamenti HOT e non coincide con ctid.
--     Qui la query è la stessa e senza ORDER BY, così PostgreSQL sceglie lo
--     stesso piano e restituisce lo stesso ordine;
--   - il resto (tabelle senza un indice utile alla 1.x): posizione fisica,
--     ctid, ordinata come punto (blocco, riga) perché sqlc non conosce le
--     colonne di sistema.

-- Le tabelle monte_ore_* non sono paranoid; users, contract_types, rooms,
-- buildings e bookings sì: le righe con "deletedAt" non esistono.

-- name: MoProposalByID :one
SELECT * FROM monte_ore_proposals WHERE id = $1;

-- name: MoProposalByIDForUpdate :one
SELECT * FROM monte_ore_proposals WHERE id = $1 FOR UPDATE;

-- name: MoProposalByUserYear :one
SELECT * FROM monte_ore_proposals
WHERE "userId" = sqlc.arg('user_id') AND "academicYear" = sqlc.arg('academic_year');

-- name: MoProposalByUserYearForUpdate :one
SELECT * FROM monte_ore_proposals
WHERE "userId" = sqlc.arg('user_id') AND "academicYear" = sqlc.arg('academic_year')
FOR UPDATE;

-- name: MoInsertDraftProposal :one
-- findCreateFind di GET /me: la bozza dell'anno. Su conflitto (richiesta
-- concorrente) nessuna riga: il chiamante rilegge.
INSERT INTO monte_ore_proposals (
  "userId", "academicYear", "validFrom", "validTo", status, "createdAt", "updatedAt"
) VALUES (
  sqlc.arg('user_id'), sqlc.arg('academic_year'), sqlc.arg('valid_from'), sqlc.arg('valid_to'),
  'draft', sqlc.arg('now'), sqlc.arg('now')
)
ON CONFLICT ("userId", "academicYear") DO NOTHING
RETURNING *;

-- name: MoSaveProposal :one
-- proposal.update(...): riscrive i campi modificabili.
UPDATE monte_ore_proposals SET
  "validFrom" = sqlc.arg('valid_from'),
  "validTo" = sqlc.arg('valid_to'),
  "totalHoursRequested" = sqlc.arg('total_hours_requested'),
  notes = sqlc.narg('notes'),
  status = sqlc.arg('status')::enum_monte_ore_proposals_status,
  "submittedAt" = sqlc.narg('submitted_at'),
  "approvedAt" = sqlc.narg('approved_at'),
  "rejectedAt" = sqlc.narg('rejected_at'),
  "generatedAt" = sqlc.narg('generated_at'),
  "approverId" = sqlc.narg('approver_id'),
  "rejectionReason" = sqlc.narg('rejection_reason'),
  "coordinatorNotes" = sqlc.narg('coordinator_notes'),
  "generationSummary" = sqlc.narg('generation_summary'),
  "workingDaysCount" = sqlc.narg('working_days_count'),
  "minRequiredHoursSnapshot" = sqlc.narg('min_required_hours_snapshot'),
  "totalHoursPlanned" = sqlc.arg('total_hours_planned'),
  "contractSnapshot" = sqlc.narg('contract_snapshot'),
  revision = sqlc.arg('revision'),
  "requiresRevalidation" = sqlc.arg('requires_revalidation'),
  "revalidationReason" = sqlc.narg('revalidation_reason'),
  "updatedAt" = sqlc.arg('now')
WHERE id = sqlc.arg('id')
RETURNING *;

-- name: MoSetProposalTotalPlanned :exec
-- recomputeTotals.
UPDATE monte_ore_proposals SET "totalHoursPlanned" = sqlc.arg('total'), "updatedAt" = sqlc.arg('now')
WHERE id = sqlc.arg('id');

-- name: MoIncrementRequestCount :execrows
-- Budget annuale delle richieste del docente: incremento atomico solo sotto
-- il massimo.
UPDATE monte_ore_proposals SET "requestCount" = "requestCount" + 1, "updatedAt" = sqlc.arg('now')
WHERE id = sqlc.arg('id') AND "requestCount" < sqlc.arg('maximum');

-- name: MoFlagRevalidation :exec
-- flagChangedPlans di teacherContractService.js.
UPDATE monte_ore_proposals SET
  "requiresRevalidation" = true,
  "revalidationReason" = sqlc.arg('reason'),
  "updatedAt" = sqlc.arg('now')
WHERE "userId" = sqlc.arg('user_id')
  AND status IN ('submitted', 'approved', 'generated');

-- name: MoListProposals :many
-- GET /api/admin/monte-ore: INNER JOIN con l'utente non cancellato, più
-- recenti prima.
SELECT p.* FROM monte_ore_proposals p
JOIN users u ON u.id = p."userId" AND u."deletedAt" IS NULL
WHERE (sqlc.narg('status')::text IS NULL OR p.status::text = sqlc.narg('status')::text)
  AND (sqlc.narg('academic_year')::text IS NULL OR p."academicYear" = sqlc.narg('academic_year')::text)
  AND (sqlc.narg('user_id')::int IS NULL OR p."userId" = sqlc.narg('user_id')::int)
ORDER BY p."updatedAt" DESC, p.id DESC
LIMIT sqlc.arg('lim') OFFSET sqlc.arg('off');

-- name: MoCountProposals :one
SELECT count(*) FROM monte_ore_proposals p
JOIN users u ON u.id = p."userId" AND u."deletedAt" IS NULL
WHERE (sqlc.narg('status')::text IS NULL OR p.status::text = sqlc.narg('status')::text)
  AND (sqlc.narg('academic_year')::text IS NULL OR p."academicYear" = sqlc.narg('academic_year')::text)
  AND (sqlc.narg('user_id')::int IS NULL OR p."userId" = sqlc.narg('user_id')::int);

-- name: MoSchedules :many
-- MonteOreSchedule.findAll({ where: { proposalId } }) e l'include
-- "schedules" della rigenerazione.
SELECT * FROM monte_ore_schedules WHERE "proposalId" = $1;

-- name: MoSchedulesSorted :many
-- Include "schedules" della lista admin (una query per tutte le proposte):
-- per giorno, ora d'inizio e posizione fisica.
SELECT * FROM monte_ore_schedules WHERE "proposalId" = ANY(sqlc.arg('proposal_ids')::int[])
ORDER BY "proposalId", "dayOfWeek", "startTime", (ctid::text::point)[0], (ctid::text::point)[1];

-- name: MoScheduleOfProposal :one
SELECT * FROM monte_ore_schedules WHERE id = sqlc.arg('id') AND "proposalId" = sqlc.arg('proposal_id');

-- name: MoInsertSchedule :one
INSERT INTO monte_ore_schedules (
  "proposalId", "roomId", "dayOfWeek", "startTime", "endTime", "bookingType", purpose, notes,
  "excludeDates", "generatedBookingIds", "createdAt", "updatedAt"
) VALUES (
  sqlc.arg('proposal_id'), sqlc.narg('room_id'), sqlc.arg('day_of_week'), sqlc.arg('start_time'),
  sqlc.arg('end_time'), sqlc.arg('booking_type')::"enum_monte_ore_schedules_bookingType",
  sqlc.narg('purpose'), sqlc.narg('notes'), sqlc.arg('exclude_dates'), '[]', sqlc.arg('now'), sqlc.arg('now')
)
RETURNING *;

-- name: MoSaveSchedule :one
UPDATE monte_ore_schedules SET
  "roomId" = sqlc.narg('room_id'),
  "dayOfWeek" = sqlc.arg('day_of_week'),
  "startTime" = sqlc.arg('start_time'),
  "endTime" = sqlc.arg('end_time'),
  "bookingType" = sqlc.arg('booking_type')::"enum_monte_ore_schedules_bookingType",
  purpose = sqlc.narg('purpose'),
  notes = sqlc.narg('notes'),
  "excludeDates" = sqlc.arg('exclude_dates'),
  "generatedBookingIds" = sqlc.arg('generated_booking_ids'),
  "updatedAt" = sqlc.arg('now')
WHERE id = sqlc.arg('id')
RETURNING *;

-- name: MoDeleteSchedule :exec
DELETE FROM monte_ore_schedules WHERE id = $1;

-- name: MoSlots :many
-- MonteOreSlot.findAll({ where: { proposalId } }).
SELECT * FROM monte_ore_slots WHERE "proposalId" = $1;

-- name: MoSlotsSorted :many
-- GET /me/slots: per data e ora d'inizio.
SELECT * FROM monte_ore_slots WHERE "proposalId" = $1 ORDER BY date, "startTime", id;

-- name: MoSlotByID :one
SELECT * FROM monte_ore_slots WHERE id = $1;

-- name: MoCountActiveSlotsOfSchedule :one
SELECT count(*) FROM monte_ore_slots WHERE "scheduleId" = $1 AND "isActive" = true;

-- name: MoInsertSlot :one
INSERT INTO monte_ore_slots (
  "proposalId", "scheduleId", date, "dayOfWeek", "startTime", "endTime", "isActive", "isLocked",
  "lockReason", "originalActive", "bookingId", "roomId", "bookingType", purpose, "createdAt", "updatedAt"
) VALUES (
  sqlc.arg('proposal_id'), sqlc.narg('schedule_id'), sqlc.arg('date'), sqlc.arg('day_of_week'),
  sqlc.arg('start_time'), sqlc.arg('end_time'), sqlc.arg('is_active'), sqlc.arg('is_locked'),
  sqlc.narg('lock_reason'), sqlc.arg('original_active'), sqlc.narg('booking_id'), sqlc.narg('room_id'),
  sqlc.narg('booking_type'), sqlc.narg('purpose'), sqlc.arg('now'), sqlc.arg('now')
)
RETURNING *;

-- name: MoSaveSlot :exec
-- MonteOreSlot.update(slot, { where: { id } }): tutti i campi dello slot.
UPDATE monte_ore_slots SET
  "scheduleId" = sqlc.narg('schedule_id'),
  date = sqlc.arg('date'),
  "dayOfWeek" = sqlc.arg('day_of_week'),
  "startTime" = sqlc.arg('start_time'),
  "endTime" = sqlc.arg('end_time'),
  "isActive" = sqlc.arg('is_active'),
  "isLocked" = sqlc.arg('is_locked'),
  "lockReason" = sqlc.narg('lock_reason'),
  "originalActive" = sqlc.arg('original_active'),
  "bookingId" = sqlc.narg('booking_id'),
  "roomId" = sqlc.narg('room_id'),
  "bookingType" = sqlc.narg('booking_type'),
  purpose = sqlc.narg('purpose'),
  "updatedAt" = sqlc.arg('now')
WHERE id = sqlc.arg('id');

-- name: MoDeleteSlots :exec
DELETE FROM monte_ore_slots WHERE id = ANY(sqlc.arg('ids')::int[]);

-- name: MoSetSlotRoom :exec
-- Assegnazione dell'aula in approvazione.
UPDATE monte_ore_slots SET "roomId" = sqlc.arg('room_id'), "updatedAt" = sqlc.arg('now')
WHERE id = sqlc.arg('id') AND "proposalId" = sqlc.arg('proposal_id');

-- name: MoMarkOriginalActive :exec
UPDATE monte_ore_slots SET "originalActive" = true, "updatedAt" = sqlc.arg('now')
WHERE "proposalId" = sqlc.arg('proposal_id') AND "isActive" = true;

-- name: MoClearSlotBookings :exec
UPDATE monte_ore_slots SET "bookingId" = NULL, "updatedAt" = sqlc.arg('now')
WHERE id = ANY(sqlc.arg('ids')::int[]);

-- name: MoSettingsByYear :one
-- MonteOreSettings.findOne({ where: { academicYear } }).
SELECT * FROM monte_ore_settings WHERE "academicYear" = $1 ORDER BY (ctid::text::point)[0], (ctid::text::point)[1] LIMIT 1;

-- name: MoActiveSettings :one
-- Anno attivato dall'admin per i docenti.
SELECT * FROM monte_ore_settings WHERE "isActiveForTeachers" = true AND status = 'published'
ORDER BY (ctid::text::point)[0], (ctid::text::point)[1] LIMIT 1;

-- name: MoSuspensionsByYear :many
SELECT * FROM monte_ore_suspensions WHERE "academicYear" = $1 ORDER BY (ctid::text::point)[0], (ctid::text::point)[1];

-- name: MoSuspensionsByYearInstitute :many
SELECT * FROM monte_ore_suspensions
WHERE "academicYear" = sqlc.arg('academic_year') AND "instituteId" = sqlc.arg('institute_id')
ORDER BY (ctid::text::point)[0], (ctid::text::point)[1];

-- name: MoUserByID :one
SELECT * FROM users WHERE id = $1 AND "deletedAt" IS NULL;

-- name: MoUsersByIDs :many
SELECT * FROM users WHERE id = ANY(sqlc.arg('ids')::int[]) AND "deletedAt" IS NULL;

-- name: MoContractTypeByCode :one
-- ContractType.findOne({ where: { code } }): attivo o no, primo per
-- posizione fisica.
SELECT * FROM contract_types WHERE code = $1 AND "deletedAt" IS NULL ORDER BY (ctid::text::point)[0], (ctid::text::point)[1] LIMIT 1;

-- name: MoRoomsByIDs :many
SELECT * FROM rooms WHERE id = ANY(sqlc.arg('ids')::int[]) AND "deletedAt" IS NULL;

-- name: MoBuildingsByIDs :many
SELECT * FROM buildings WHERE id = ANY(sqlc.arg('ids')::int[]) AND "deletedAt" IS NULL;

-- name: MoAmendmentByKey :one
SELECT * FROM monte_ore_amendments WHERE "idempotencyKey" = $1;

-- name: MoAmendmentForUpdate :one
SELECT * FROM monte_ore_amendments
WHERE id = sqlc.arg('id') AND "proposalId" = sqlc.arg('proposal_id')
FOR UPDATE;

-- name: MoPendingAmendments :many
SELECT * FROM monte_ore_amendments
WHERE "proposalId" = $1 AND status = 'pending'
ORDER BY (ctid::text::point)[0], (ctid::text::point)[1];

-- name: MoAmendmentsOfProposal :many
-- GET /:id/amendments: più recenti prima.
SELECT * FROM monte_ore_amendments WHERE "proposalId" = $1 ORDER BY "createdAt" DESC, id DESC;

-- name: MoInsertAmendment :one
INSERT INTO monte_ore_amendments (
  "proposalId", "requesterId", "slotId", kind, "beforeSnapshot", "afterSnapshot", operations,
  "finalOperations", "baseRevision", "decisionNotes", "idempotencyKey", payload, status,
  "requestNotes", "rejectionReason", "decidedAt", "decidedBy", "createdAt", "updatedAt"
) VALUES (
  sqlc.arg('proposal_id'), sqlc.arg('requester_id'), sqlc.narg('slot_id'),
  sqlc.arg('kind')::enum_monte_ore_amendments_kind, sqlc.narg('before_snapshot'),
  sqlc.narg('after_snapshot'), sqlc.narg('operations'), sqlc.narg('final_operations'),
  sqlc.narg('base_revision'), sqlc.narg('decision_notes'), sqlc.narg('idempotency_key'),
  sqlc.arg('payload'), sqlc.arg('status')::enum_monte_ore_amendments_status,
  sqlc.narg('request_notes'), sqlc.narg('rejection_reason'), sqlc.narg('decided_at'),
  sqlc.narg('decided_by'), sqlc.arg('now'), sqlc.arg('now')
)
RETURNING *;

-- name: MoSaveAmendment :one
UPDATE monte_ore_amendments SET
  status = sqlc.arg('status')::enum_monte_ore_amendments_status,
  "beforeSnapshot" = sqlc.narg('before_snapshot'),
  "afterSnapshot" = sqlc.narg('after_snapshot'),
  "finalOperations" = sqlc.narg('final_operations'),
  "decisionNotes" = sqlc.narg('decision_notes'),
  "rejectionReason" = sqlc.narg('rejection_reason'),
  "decidedAt" = sqlc.narg('decided_at'),
  "decidedBy" = sqlc.narg('decided_by'),
  "updatedAt" = sqlc.arg('now')
WHERE id = sqlc.arg('id')
RETURNING *;

-- name: MoMailStatusByKeys :many
-- serializeAmendments: stato della mail di decisione di ogni variazione.
SELECT "idempotencyKey", status FROM mail_outbox
WHERE "idempotencyKey" = ANY(sqlc.arg('keys')::text[]);

-- name: MoBookingByID :one
-- Booking.findByPk del generatore.
SELECT * FROM bookings WHERE id = $1 AND "deletedAt" IS NULL;

-- name: MoTeacherOverlap :one
-- checkSlot: il docente ha già una lezione confermata in questa fascia?
SELECT id FROM bookings
WHERE "userId" = sqlc.arg('user_id') AND status = 'confirmed' AND "deletedAt" IS NULL
  AND "startTime" < sqlc.arg('end_time') AND "endTime" > sqlc.arg('start_time')
  AND (sqlc.narg('exclude_id')::int IS NULL OR id <> sqlc.narg('exclude_id')::int)
ORDER BY (ctid::text::point)[0], (ctid::text::point)[1]
LIMIT 1;

-- name: MoBookingsToRelease :many
-- releasePlan: prenotazioni future, confermate e senza check-in.
SELECT id FROM bookings
WHERE id = ANY(sqlc.arg('ids')::int[]) AND status = 'confirmed' AND "checkedInAt" IS NULL
  AND "startTime" > sqlc.arg('now') AND "deletedAt" IS NULL
ORDER BY (ctid::text::point)[0], (ctid::text::point)[1];

-- name: MoConfirmedBookingIDs :many
SELECT id FROM bookings
WHERE id = ANY(sqlc.arg('ids')::int[]) AND status = 'confirmed' AND "deletedAt" IS NULL;

-- name: MoRoomNames :many
-- Room.findAll di enqueueDecision: nomi delle aule nelle mail.
SELECT id, name FROM rooms WHERE "deletedAt" IS NULL;

-- name: MoAmendmentOfProposal :one
-- MonteOreAmendment.findOne({ where: { id, proposalId } }) senza lock.
SELECT * FROM monte_ore_amendments WHERE id = sqlc.arg('id') AND "proposalId" = sqlc.arg('proposal_id');
