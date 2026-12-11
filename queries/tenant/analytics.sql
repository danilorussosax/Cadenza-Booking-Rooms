-- Statistiche di utilizzo (internal/api/analyticsapi): backend/routes/
-- analytics.js e services/analyticsMetrics.js della 1.x.
--
-- «Prenotazione contabile» = status 'confirmed' e "deletedAt" IS NULL.
-- «Minuti prenotati» = EXTRACT(EPOCH FROM ("endTime" - "startTime")) / 60,
-- sommati come numeric e poi convertiti in float8: è il Number() che la 1.x
-- applica alla stringa numeric restituita da pg, quindi le stesse cifre.
-- Le aule, gli edifici e gli utenti sono paranoid: le include di Sequelize
-- li legano in LEFT JOIN con "deletedAt" IS NULL, e la riga resta anche se
-- l'aula o l'utente sono stati cancellati.

-- name: AnalyticsHeatmap :many
-- Heatmap 7×24: giorno della settimana (0 = domenica) e ora di inizio
-- nel fuso dell'istituto.
SELECT
  EXTRACT(DOW FROM "startTime" AT TIME ZONE sqlc.arg('tz')::text)::int AS dow,
  EXTRACT(HOUR FROM "startTime" AT TIME ZONE sqlc.arg('tz')::text)::int AS hour,
  COUNT(id)::bigint AS count,
  SUM(EXTRACT(EPOCH FROM ("endTime" - "startTime")) / 60)::float8 AS minutes
FROM bookings
WHERE status = 'confirmed' AND "deletedAt" IS NULL
  AND "startTime" BETWEEN sqlc.arg('from_time') AND sqlc.arg('to_time')
GROUP BY 1, 2;

-- name: AnalyticsTopRooms :many
-- Le 10 aule con più minuti prenotati. A parità di minuti la 1.x non
-- ordina: qui l'id dell'aula.
SELECT
  b."roomId" AS room_id,
  (r.id IS NOT NULL)::bool AS room_found,
  COALESCE(r.name, '')::text AS room_name,
  COALESCE(r.floor, '')::text AS room_floor,
  (bu.id IS NOT NULL)::bool AS building_found,
  COALESCE(bu.name, '')::text AS building_name,
  SUM(EXTRACT(EPOCH FROM (b."endTime" - b."startTime")) / 60)::float8 AS minutes,
  COUNT(b.id)::bigint AS count
FROM bookings b
LEFT JOIN rooms r ON r.id = b."roomId" AND r."deletedAt" IS NULL
LEFT JOIN buildings bu ON bu.id = r."buildingId" AND bu."deletedAt" IS NULL
WHERE b.status = 'confirmed' AND b."deletedAt" IS NULL
  AND b."startTime" BETWEEN sqlc.arg('from_time') AND sqlc.arg('to_time')
GROUP BY b."roomId", r.id, bu.id
ORDER BY SUM(EXTRACT(EPOCH FROM (b."endTime" - b."startTime")) / 60) DESC, b."roomId" ASC
LIMIT 10;

-- name: AnalyticsTopUsers :many
-- I 10 utenti con più minuti prenotati (a parità, l'id dell'utente).
SELECT
  b."userId" AS user_id,
  (u.id IS NOT NULL)::bool AS user_found,
  COALESCE(u."firstName", '')::text AS first_name,
  COALESCE(u."lastName", '')::text AS last_name,
  COALESCE(u.email, '')::text AS email,
  COALESCE(u.role::text, '')::text AS role,
  u.matricola,
  SUM(EXTRACT(EPOCH FROM (b."endTime" - b."startTime")) / 60)::float8 AS minutes,
  COUNT(b.id)::bigint AS count
FROM bookings b
LEFT JOIN users u ON u.id = b."userId" AND u."deletedAt" IS NULL
WHERE b.status = 'confirmed' AND b."deletedAt" IS NULL
  AND b."startTime" BETWEEN sqlc.arg('from_time') AND sqlc.arg('to_time')
GROUP BY b."userId", u.id
ORDER BY SUM(EXTRACT(EPOCH FROM (b."endTime" - b."startTime")) / 60) DESC, b."userId" ASC
LIMIT 10;

-- name: AnalyticsSummary :one
-- I tre conteggi del no-show rate: confermate, auto-cancellate (qualsiasi
-- stato con "autoCancelledAt"), tutte quelle non cancellate logicamente.
SELECT
  (COUNT(*) FILTER (WHERE status = 'confirmed'))::int AS confirmed,
  (COUNT(*) FILTER (WHERE "autoCancelledAt" IS NOT NULL))::int AS ghosted,
  COUNT(*)::int AS total_created
FROM bookings
WHERE "deletedAt" IS NULL
  AND "startTime" BETWEEN sqlc.arg('from_time') AND sqlc.arg('to_time');

-- name: AnalyticsTrend :many
-- Ore confermate per settimana (lunedì nel fuso dell'istituto) dalla data
-- since, indipendentemente dal periodo richiesto.
SELECT
  to_char(date_trunc('week', "startTime" AT TIME ZONE sqlc.arg('tz')::text), 'YYYY-MM-DD')::text AS week_start,
  COUNT(*)::int AS count,
  SUM(EXTRACT(EPOCH FROM ("endTime" - "startTime")) / 60)::float8 AS minutes
FROM bookings
WHERE status = 'confirmed' AND "deletedAt" IS NULL
  AND "startTime" >= sqlc.arg('since')
GROUP BY 1
ORDER BY 1 ASC;

-- name: AnalyticsExportRows :many
-- Righe dell'export CSV: tutte le prenotazioni non cancellate logicamente
-- del periodo, in qualsiasi stato, per ora di inizio (a parità, per id:
-- la 1.x non lo specifica).
SELECT
  b.id,
  b."startTime" AS start_time,
  b."endTime" AS end_time,
  COALESCE(b.status::text, '')::text AS status,
  (b."autoCancelledAt" IS NOT NULL)::bool AS ghosted,
  COALESCE(bu.name, '')::text AS building_name,
  COALESCE(r.name, '')::text AS room_name,
  COALESCE(u."firstName", '')::text AS first_name,
  COALESCE(u."lastName", '')::text AS last_name,
  COALESCE(u.email, '')::text AS email,
  COALESCE(u.matricola, '')::text AS matricola,
  COALESCE(u.role::text, '')::text AS role
FROM bookings b
LEFT JOIN users u ON u.id = b."userId" AND u."deletedAt" IS NULL
LEFT JOIN rooms r ON r.id = b."roomId" AND r."deletedAt" IS NULL
LEFT JOIN buildings bu ON bu.id = r."buildingId" AND bu."deletedAt" IS NULL
WHERE b."deletedAt" IS NULL
  AND b."startTime" BETWEEN sqlc.arg('from_time') AND sqlc.arg('to_time')
ORDER BY b."startTime" ASC, b.id ASC;
