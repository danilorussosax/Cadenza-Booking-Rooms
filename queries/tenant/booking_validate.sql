-- Validazione delle prenotazioni e alternative in caso di conflitto
-- (internal/booking/validate), porting di services/bookingValidator.js e
-- services/bookingSuggestions.js della 1.x.
--
-- Rispetto alla 1.x i round trip sono meno a parità di risultato:
--   - i tre controlli su altre prenotazioni (aula occupata, utente già in
--     un'altra aula, prenotazioni attive) sono una sola query;
--   - le somme di ore per settimana, giorno, mese e finestre delle eccezioni,
--     che nella 1.x erano una query ciascuna (anche per ogni quota e ogni
--     eccezione), si calcolano in Go su un'unica lista delle prenotazioni
--     dell'utente nell'intervallo che le copre tutte;
--   - regola, quote, eccezioni, aula e liste di aule per ambito si possono
--     tenere in cache per una serie di validazioni (ricorrenze, alternative).
--
-- Bookings, rooms, equipment e booking_quotas sono paranoid nella 1.x: le
-- righe con "deletedAt" valorizzato non esistono. booking_rules e
-- booking_rule_exceptions non lo sono.
--
-- La 1.x legge quote, eccezioni e prenotazioni vicine (intervallo minimo)
-- senza ORDER BY, e l'ordine decide l'ordine dei messaggi e quale distacco
-- viene riportato. Qui l'ordine è esplicito e riproduce quello che la 1.x
-- ottiene dai suoi piani (scansione sequenziale delle tabelle piccole,
-- bitmap scan sulle prenotazioni): l'ordine fisico delle righe, ctid. Una
-- riga modificata passa in fondo, nella 1.x come qui. ctid si ordina come
-- punto (blocco, riga) perché sqlc non conosce le colonne di sistema e
-- rifiuta "ORDER BY ctid".

-- name: ValRoom :one
-- Room.findByPk della 1.x.
SELECT * FROM rooms WHERE id = $1 AND "deletedAt" IS NULL;

-- name: ValBookingRule :one
-- BookingRule.findOne({ where: { role } }): role è UNIQUE.
SELECT * FROM booking_rules WHERE role::text = sqlc.arg(role)::text LIMIT 1;

-- name: ValBookingChecks :one
-- In un solo round trip:
--   - room_conflict: prenotazione confermata nella stessa aula che si
--     sovrappone (BOOKING_CONFLICT);
--   - user_overlap: prenotazione confermata dello stesso utente in un'altra
--     aula che si sovrappone (USER_LOGICAL_CONFLICT);
--   - active_count: prenotazioni confermate dell'utente non ancora finite che
--     contano per le quote (origin <> 'monte_ore').
-- ignore_id NULL = nessuna prenotazione esclusa.
SELECT
  EXISTS (
    SELECT 1 FROM bookings b
    WHERE b."roomId" = sqlc.arg(room_id)::int
      AND b.status = 'confirmed'
      AND b."startTime" < sqlc.arg(end_time)
      AND b."endTime" > sqlc.arg(start_time)
      AND b."deletedAt" IS NULL
      AND (sqlc.narg(ignore_id)::int IS NULL OR b.id <> sqlc.narg(ignore_id)::int)
  ) AS room_conflict,
  EXISTS (
    SELECT 1 FROM bookings b
    WHERE b."userId" = sqlc.arg(user_id)::int
      AND b.status = 'confirmed'
      AND b."roomId" <> sqlc.arg(room_id)::int
      AND b."startTime" < sqlc.arg(end_time)
      AND b."endTime" > sqlc.arg(start_time)
      AND b."deletedAt" IS NULL
      AND (sqlc.narg(ignore_id)::int IS NULL OR b.id <> sqlc.narg(ignore_id)::int)
  ) AS user_overlap,
  (
    SELECT count(*) FROM bookings b
    WHERE b."userId" = sqlc.arg(user_id)::int
      AND b.status = 'confirmed'
      AND b.origin <> 'monte_ore'
      AND b."endTime" > sqlc.arg(now)
      AND b."deletedAt" IS NULL
      AND (sqlc.narg(ignore_id)::int IS NULL OR b.id <> sqlc.narg(ignore_id)::int)
  ) AS active_count;

-- name: ValRoomConflict :one
-- Controllo rapido di un'alternativa (isCandidateValid della 1.x): aula già
-- occupata da una prenotazione confermata.
SELECT EXISTS (
  SELECT 1 FROM bookings
  WHERE "roomId" = sqlc.arg(room_id)::int
    AND status = 'confirmed'
    AND "startTime" < sqlc.arg(end_time)
    AND "endTime" > sqlc.arg(start_time)
    AND "deletedAt" IS NULL
) AS conflict;

-- name: ValUserBookingsStartingIn :many
-- Prenotazioni confermate dell'utente che contano per le quote e iniziano in
-- [from_time, to_time] (estremi inclusi, come Op.gte/Op.lte nella 1.x). Il
-- chiamante filtra in memoria i sottointervalli (settimana, giorno, mese) e
-- le aule di ciascun ambito.
SELECT id, "roomId", "startTime", "endTime" FROM bookings
WHERE "userId" = sqlc.arg(user_id)::int
  AND status = 'confirmed'
  AND origin <> 'monte_ore'
  AND "startTime" >= sqlc.arg(from_time)
  AND "startTime" <= sqlc.arg(to_time)
  AND "deletedAt" IS NULL
  AND (sqlc.narg(ignore_id)::int IS NULL OR id <> sqlc.narg(ignore_id)::int)
ORDER BY id;

-- name: ValUserBookingsNear :many
-- Intervallo minimo fra prenotazioni: prenotazioni confermate dell'utente che
-- contano per le quote e toccano [window_start, window_end].
SELECT id, "startTime", "endTime" FROM bookings
WHERE "userId" = sqlc.arg(user_id)::int
  AND status = 'confirmed'
  AND origin <> 'monte_ore'
  AND "endTime" > sqlc.arg(window_start)
  AND "startTime" < sqlc.arg(window_end)
  AND "deletedAt" IS NULL
  AND (sqlc.narg(ignore_id)::int IS NULL OR id <> sqlc.narg(ignore_id)::int)
ORDER BY (ctid::text::point)[0], (ctid::text::point)[1];

-- name: ValActiveQuotas :many
-- BookingQuota attive del ruolo.
SELECT * FROM booking_quotas
WHERE role::text = sqlc.arg(role)::text
  AND "isActive" = true
  AND "deletedAt" IS NULL
ORDER BY (ctid::text::point)[0], (ctid::text::point)[1];

-- name: ValActiveExceptions :many
-- BookingRuleException attive del ruolo e di 'all', per tutte le aule: il
-- filtro per aula è in Go, così la cache serve aule diverse.
SELECT * FROM booking_rule_exceptions
WHERE "isActive" = true
  AND role::text IN (sqlc.arg(role)::text, 'all')
ORDER BY (ctid::text::point)[0], (ctid::text::point)[1];

-- name: ValRoomEquipmentTypes :many
-- Tipi di strumentazione presenti in un'aula.
SELECT type::text AS type FROM equipment
WHERE "roomId" = $1 AND "deletedAt" IS NULL AND type IS NOT NULL;

-- name: ValRoomIDsByType :many
SELECT id FROM rooms WHERE type::text = sqlc.arg(type)::text AND "deletedAt" IS NULL;

-- name: ValRoomIDsByBuilding :many
SELECT id FROM rooms WHERE "buildingId" = $1 AND "deletedAt" IS NULL;

-- name: ValRoomIDsByEquipmentType :many
-- Aule con almeno un'attrezzatura del tipo (anche aule cancellate, come la
-- 1.x che interroga solo equipment).
SELECT DISTINCT "roomId" FROM equipment
WHERE type::text = sqlc.arg(type)::text AND "deletedAt" IS NULL;

-- name: ValSimilarRooms :many
-- Strategia B1 delle alternative: aule prenotabili dello stesso edificio con
-- capienza almeno pari, dalla più piccola.
SELECT id, COALESCE(type::text, '')::text AS type FROM rooms
WHERE "buildingId" = sqlc.arg(building_id)::int
  AND "isBookable" = true
  AND capacity >= sqlc.arg(min_capacity)::int
  AND id <> sqlc.arg(exclude_id)::int
  AND "deletedAt" IS NULL
ORDER BY capacity ASC, id ASC;
