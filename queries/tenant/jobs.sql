-- Job pianificati del worker (cmd/worker): turni dei job per istituto e
-- pulizie periodiche di services/retentionScheduler.js della 1.x.
--
-- Il turno di un job sta in scheduler_leases (tabella della 1.x, usata da
-- lib/leaderElection.js e da nessuno scheduler in produzione): una riga per
-- job nel database dell'istituto. "leaseUntil" vale due cose: per una riga
-- libera ("holderId" vuoto) è la prossima esecuzione dovuta, per una riga
-- presa è la scadenza del lease. In entrambi i casi nessuno la prende prima
-- di quell'istante; un worker caduto a metà lascia il lease scadere e un
-- altro riprende il job.

-- name: JobsLeaseInit :exec
-- Prima volta del job nell'istituto: riga libera con la prima scadenza.
INSERT INTO scheduler_leases (name, "holderId", "leaseUntil")
VALUES (@name, '', @first_due)
ON CONFLICT (name) DO NOTHING;

-- name: JobsLeaseClaim :one
-- Prende il turno se è dovuto (riga libera scaduta) o se il lease di un
-- altro worker è scaduto. Nessuna riga = turno non dovuto o già preso.
UPDATE scheduler_leases
SET "holderId" = @holder, "acquiredAt" = @now, "renewedAt" = @now,
  "leaseUntil" = @lease_until, "lastReleaseReason" = NULL
WHERE name = @name AND ("leaseUntil" IS NULL OR "leaseUntil" <= @now)
RETURNING "leaseUntil";

-- name: JobsLeaseState :one
-- Stato del turno, per sapere quando riprovare.
SELECT "holderId", "leaseUntil"
FROM scheduler_leases
WHERE name = @name;

-- name: JobsLeaseRenew :execrows
-- Rinnovo del lease durante un'esecuzione lunga.
UPDATE scheduler_leases
SET "renewedAt" = @now, "leaseUntil" = @lease_until
WHERE name = @name AND "holderId" = @holder;

-- name: JobsLeaseFinish :execrows
-- Fine dell'esecuzione: riga libera con la prossima scadenza.
UPDATE scheduler_leases
SET "holderId" = '', "renewedAt" = @now, "leaseUntil" = @next_due,
  "lastReleaseReason" = @reason
WHERE name = @name AND "holderId" = @holder;

-- name: JobsPruneRateLimit :execrows
-- RateLimitBucket.destroy({ where: { resetAt < now } }) di retention tick.
DELETE FROM rate_limit_buckets WHERE "resetAt" < @now;

-- name: JobsAuditArchiveBatch :many
-- archiveAuditLog della 1.x: righe da archiviare a blocchi per id, nelle
-- colonne e nell'ordine del modello AuditLog (raw: true).
SELECT id, "actorId", action, "targetType", "targetId", path, "statusCode",
  payload, response, ip, "userAgent", "rowHash", "prevHash", "createdAt", "updatedAt"
FROM audit_log
WHERE "createdAt" < @cutoff AND id > @after_id
ORDER BY id
LIMIT sqlc.arg(batch)::int;

-- name: JobsAuditPrune :execrows
-- Cancellazione dopo l'archivio: solo le righe archiviate (id ≤ max_id).
DELETE FROM audit_log WHERE "createdAt" < @cutoff AND id <= @max_id;
