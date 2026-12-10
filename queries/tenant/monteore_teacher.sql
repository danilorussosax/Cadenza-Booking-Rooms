-- Monte Ore, rotte del docente (internal/api/monteoreapi e
-- internal/monteore/teacher_routes.go): guardia del modulo, elenco degli anni
-- accademici e selezione di un periodo della griglia.

-- name: MoModuleEnabled :one
-- requireModuleEnabled('monteOre') della 1.x: il flag del primo istituto
-- (Institute.findOne ordinato per id, paranoid). Nessuna riga → modulo attivo.
SELECT "moduleMonteOreEnabled" FROM institutes
WHERE "deletedAt" IS NULL
ORDER BY id
LIMIT 1;

-- name: MoAllSettingsDesc :many
-- GET /academic-years (admin): MonteOreSettings.findAll ordinati per anno
-- decrescente.
SELECT * FROM monte_ore_settings ORDER BY "academicYear" DESC, id;

-- name: MoSelectSlots :exec
-- POST /me/slots/select: MonteOreSlot.update({ isActive }) sulle celle non
-- bloccate del periodo, eventualmente di un solo giorno della settimana.
-- Le date arrivano come testo (già nel formato AAAA-MM-GG) e le converte
-- PostgreSQL, come nella 1.x: una data impossibile è un errore del database.
UPDATE monte_ore_slots
SET "isActive" = sqlc.arg('is_active'), "updatedAt" = sqlc.arg('now')
WHERE "proposalId" = sqlc.arg('proposal_id')
  AND "isLocked" = false
  AND date BETWEEN CAST(sqlc.arg('date_from') AS text)::date AND CAST(sqlc.arg('date_to') AS text)::date
  AND (sqlc.narg('day_of_week')::int IS NULL OR "dayOfWeek" = sqlc.narg('day_of_week')::int);
