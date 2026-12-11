-- Backup dell'istituto (internal/backup): impostazioni della pianificazione
-- (BackupSettings della 1.x, riga unica id = 1), lock di esecuzione e
-- conteggio delle tabelle per la verifica d'integrità.

-- name: BkGetSettings :one
SELECT id, "autoEnabled", "scheduledHour", "scheduledMinute", "keepDaily", "keepWeekly",
  "keepMonthly", "autoRestartEnabled", "createdAt", "updatedAt"
FROM backup_settings WHERE id = 1;

-- name: BkInsertSettings :exec
-- BackupSettings.create({ id: 1, ... }) della 1.x.
INSERT INTO backup_settings (id, "autoEnabled", "scheduledHour", "scheduledMinute", "keepDaily",
  "keepWeekly", "keepMonthly", "autoRestartEnabled", "createdAt", "updatedAt")
VALUES (1, sqlc.arg('auto_enabled'), sqlc.arg('scheduled_hour'), sqlc.arg('scheduled_minute'),
  sqlc.arg('keep_daily'), sqlc.arg('keep_weekly'), sqlc.arg('keep_monthly'),
  sqlc.arg('auto_restart_enabled'), sqlc.arg('now'), sqlc.arg('now'));

-- name: BkUpdateSettings :exec
UPDATE backup_settings SET "autoEnabled" = sqlc.arg('auto_enabled'),
  "scheduledHour" = sqlc.arg('scheduled_hour'), "scheduledMinute" = sqlc.arg('scheduled_minute'),
  "keepDaily" = sqlc.arg('keep_daily'), "keepWeekly" = sqlc.arg('keep_weekly'),
  "keepMonthly" = sqlc.arg('keep_monthly'), "autoRestartEnabled" = sqlc.arg('auto_restart_enabled'),
  "updatedAt" = sqlc.arg('now')
WHERE id = 1;

-- name: BkCountTables :one
-- Tabelle dello schema public (countProdTables di backupVerifyScheduler.js).
SELECT COUNT(*)::int AS n FROM information_schema.tables
WHERE table_schema = 'public' AND table_type = 'BASE TABLE';

-- name: BkTryLock :one
-- Lock di sessione del backup dell'istituto: uno alla volta fra core e
-- worker, anche su macchine diverse. Va rilasciato sulla stessa connessione.
SELECT pg_try_advisory_lock(sqlc.arg('class')::int, sqlc.arg('obj')::int) AS ok;

-- name: BkUnlock :one
SELECT pg_advisory_unlock(sqlc.arg('class')::int, sqlc.arg('obj')::int) AS ok;

-- name: BkLockHeld :one
-- Backup in corso: qualcuno tiene il lock su questo database.
SELECT EXISTS (
  SELECT 1 FROM pg_catalog.pg_locks
  WHERE locktype = 'advisory' AND granted
    AND database = (SELECT oid FROM pg_catalog.pg_database WHERE datname = current_database())
    AND classid = sqlc.arg('class')::int::oid AND objid = sqlc.arg('obj')::int::oid AND objsubid = 2
) AS held;
