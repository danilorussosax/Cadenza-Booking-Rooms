-- Monitoraggio dell'istituto (internal/api/opsapi): services/opsSnapshot.js
-- della 1.x. Tutte le letture sono sul database dell'istituto della
-- richiesta. Le letture di pg_stat_activity, pg_stat_user_tables e
-- pg_stat_statements sono in opsapi/postgres.go: sqlc non conosce le viste
-- di statistica.

-- name: OpsDatabaseSize :one
SELECT pg_database_size(current_database())::bigint AS bytes;

-- name: OpsMailOutbox :one
-- Code delle mail dell'istituto: conteggi per stato.
SELECT
  (COUNT(*) FILTER (WHERE status = 'pending'))::int AS pending,
  (COUNT(*) FILTER (WHERE status = 'sent'))::int AS sent,
  (COUNT(*) FILTER (WHERE status = 'dead'))::int AS dead
FROM mail_outbox;

-- name: OpsOldestPendingMail :one
-- La mail in attesa più vecchia (nessuna riga se la coda è vuota).
SELECT "createdAt" FROM mail_outbox WHERE status = 'pending' ORDER BY "createdAt" ASC LIMIT 1;

-- name: OpsSchedulerLeases :many
-- Turni dei job pianificati del worker (cmd/worker, righe "worker:<job>"),
-- per gli scheduler interni dello snapshot in self-hosted.
SELECT name, "holderId", "acquiredAt", "renewedAt", "leaseUntil", "lastReleaseReason"
FROM scheduler_leases
WHERE name LIKE 'worker:%'
ORDER BY name;
