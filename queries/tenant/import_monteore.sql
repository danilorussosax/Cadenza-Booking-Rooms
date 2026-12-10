-- Import Excel del Monte Ore (internal/monteore/admin_import.go,
-- internal/importer, routes/monteOre/imports.js e importPlanAsSubmitted di
-- monteOreWorkflowService.js della 1.x).

-- name: ImpMoUserByEmailAny :one
-- User.findOne({ where: { email }, paranoid: false }): anche gli utenti
-- cancellati (subentro a fine anno).
SELECT * FROM users WHERE email = $1
ORDER BY (ctid::text::point)[0], (ctid::text::point)[1]
LIMIT 1;

-- name: ImpMoSuspensionsSorted :many
-- Sospensioni dell'anno per il modello Excel: order [['dateFrom', 'ASC']].
SELECT * FROM monte_ore_suspensions WHERE "academicYear" = $1
ORDER BY "dateFrom", (ctid::text::point)[0], (ctid::text::point)[1];

-- name: ImpMoInsertProposal :one
-- findOrCreate: la proposta nuova, già inviata e marcata come importata.
INSERT INTO monte_ore_proposals (
  "userId", "academicYear", "validFrom", "validTo", "totalHoursRequested", status, source,
  "importedAt", "importedById", "importSourceRef", "submittedAt", "coordinatorNotes",
  "createdAt", "updatedAt"
) VALUES (
  sqlc.arg('user_id'), sqlc.arg('academic_year'), sqlc.arg('valid_from'), sqlc.arg('valid_to'),
  sqlc.arg('total_hours_requested'), 'submitted', 'admin_import', sqlc.arg('now'),
  sqlc.arg('imported_by_id'), sqlc.arg('import_source_ref'), sqlc.arg('now'),
  sqlc.narg('coordinator_notes'), sqlc.arg('now'), sqlc.arg('now')
)
RETURNING *;

-- name: ImpMoReimportProposal :exec
-- proposal.update({ ...importFields, rejectedAt: null, rejectionReason: null }).
UPDATE monte_ore_proposals SET
  status = 'submitted',
  source = 'admin_import',
  "importedAt" = sqlc.arg('now'),
  "importedById" = sqlc.arg('imported_by_id'),
  "importSourceRef" = sqlc.arg('import_source_ref'),
  "submittedAt" = sqlc.arg('now'),
  "coordinatorNotes" = sqlc.narg('coordinator_notes'),
  "totalHoursRequested" = sqlc.arg('total_hours_requested'),
  "rejectedAt" = NULL,
  "rejectionReason" = NULL,
  "updatedAt" = sqlc.arg('now')
WHERE id = sqlc.arg('id');

-- name: ImpMoDeleteSchedules :exec
-- MonteOreSchedule.destroy({ where: { proposalId } }): gli slot dei pattern
-- se ne vanno con ON DELETE CASCADE.
DELETE FROM monte_ore_schedules WHERE "proposalId" = $1;

-- name: ImpMoActivateUnlockedSlots :exec
-- MonteOreSlot.update({ isActive: true }, { where: { proposalId, isLocked: false } }).
UPDATE monte_ore_slots SET "isActive" = true, "updatedAt" = sqlc.arg('now')
WHERE "proposalId" = sqlc.arg('proposal_id') AND "isLocked" = false;

-- name: ImpMoSaveSubmission :one
-- proposal.update(submissionFields(plan, validated)).
UPDATE monte_ore_proposals SET
  "workingDaysCount" = sqlc.narg('working_days_count'),
  "totalHoursRequested" = sqlc.arg('total_hours_requested'),
  "totalHoursPlanned" = sqlc.arg('total_hours_planned'),
  "minRequiredHoursSnapshot" = sqlc.narg('min_required_hours_snapshot'),
  "contractSnapshot" = sqlc.narg('contract_snapshot'),
  "requiresRevalidation" = false,
  "revalidationReason" = NULL,
  "updatedAt" = sqlc.arg('now')
WHERE id = sqlc.arg('id')
RETURNING *;

-- name: ImpMoSchedulesByID :many
-- Include "schedules" della risposta: in ordine di inserimento.
SELECT * FROM monte_ore_schedules WHERE "proposalId" = $1 ORDER BY id;
