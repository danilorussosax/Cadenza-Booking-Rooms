-- Promemoria e scadenze dei prestiti (tickLoans di
-- services/reminderScheduler.js della 1.x), eseguiti dal worker.

-- name: LoanJobsReminderDue :many
-- Prestiti attivi che scadono fra domani e dopodomani e non hanno ancora il
-- promemoria; has_user è l'include dell'utente (paranoid).
SELECT l.id, (u.id IS NOT NULL)::boolean AS has_user
FROM instrument_loans l
LEFT JOIN users u ON u.id = l."userId" AND u."deletedAt" IS NULL
WHERE l.status = 'active' AND l."reminderSentAt" IS NULL
  AND l."toDate" BETWEEN @from_date AND @to_date
  AND l."deletedAt" IS NULL
ORDER BY l.id;

-- name: LoanJobsMarkReminderSent :execrows
UPDATE instrument_loans SET "reminderSentAt" = @at, "updatedAt" = @at
WHERE id = @id AND status = 'active' AND "reminderSentAt" IS NULL AND "deletedAt" IS NULL;

-- name: LoanJobsOverdueDue :many
-- Prestiti attivi oltre la data di fine e mai segnalati.
SELECT l.id, (u.id IS NOT NULL)::boolean AS has_user
FROM instrument_loans l
LEFT JOIN users u ON u.id = l."userId" AND u."deletedAt" IS NULL
WHERE l.status = 'active' AND l."overdueNotifiedAt" IS NULL
  AND l."toDate" < @today
  AND l."deletedAt" IS NULL
ORDER BY l.id;

-- name: LoanJobsMarkOverdue :execrows
UPDATE instrument_loans SET status = 'overdue', "overdueNotifiedAt" = @at, "updatedAt" = @at
WHERE id = @id AND status = 'active' AND "overdueNotifiedAt" IS NULL AND "deletedAt" IS NULL;
