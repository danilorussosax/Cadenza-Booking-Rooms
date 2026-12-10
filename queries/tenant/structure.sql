-- Struttura in sola lettura: istituti, edifici, aule, attrezzature, corsi e
-- livelli (internal/api/structureapi).
--
-- Gli include annidati di Sequelize si ricostruiscono in Go a partire da
-- query separate, sempre in numero costante (niente N+1):
--   - le relazioni 1:1 obbligatorie (aula → edificio) sono una JOIN con
--     sqlc.embed;
--   - le collezioni (edificio → aule, aula → attrezzature) e le relazioni
--     facoltative (edificio → istituto) sono una seconda query per lotto,
--     "= ANY($1)" sugli id della prima: una JOIN moltiplicherebbe le righe
--     del padre per ogni figlio.
--
-- Tutte le tabelle tranne course_levels sono paranoid nella 1.x: le righe con
-- "deletedAt" valorizzato non esistono per l'applicazione, nemmeno dentro gli
-- include (Sequelize aggiunge il filtro anche nella clausola ON).

-- name: ListRoomsWithBuilding :many
-- GET /api/structure/rooms. L'INNER JOIN sull'edificio non cancellato esclude
-- le aule rimaste orfane di un edificio soft-deleted (required: true nella
-- 1.x). building_ids NULL = nessun filtro; un array vuoto non trova nulla.
SELECT sqlc.embed(r), sqlc.embed(b)
FROM rooms r
JOIN buildings b ON b.id = r."buildingId" AND b."deletedAt" IS NULL
WHERE r."deletedAt" IS NULL
  AND (sqlc.narg('building_ids')::int[] IS NULL OR r."buildingId" = ANY(sqlc.narg('building_ids')::int[]))
  AND (NOT sqlc.arg('only_bookable')::bool OR r."isBookable" = true)
ORDER BY r.name ASC, r.id ASC;

-- name: ListRoomsByBuildingIDs :many
-- Aule (include "rooms") degli edifici indicati, raggruppate per edificio.
-- La 1.x non ordina gli include (ordine del piano di esecuzione): qui per
-- nome, come risponde il server E2E della 1.x.
SELECT * FROM rooms
WHERE "buildingId" = ANY(sqlc.arg('building_ids')::int[]) AND "deletedAt" IS NULL
ORDER BY "buildingId", name, id;

-- name: ListEquipmentByRoomIDs :many
-- Attrezzature (include "equipment") delle aule indicate, raggruppate per
-- aula e ordinate per nome (vedi ListRoomsByBuildingIDs).
SELECT * FROM equipment
WHERE "roomId" = ANY(sqlc.arg('room_ids')::int[]) AND "deletedAt" IS NULL
ORDER BY "roomId", name, id;

-- name: ListBuildings :many
-- GET /api/structure/buildings. institute_ids NULL = nessun filtro.
SELECT * FROM buildings
WHERE "deletedAt" IS NULL
  AND (sqlc.narg('institute_ids')::int[] IS NULL OR "instituteId" = ANY(sqlc.narg('institute_ids')::int[]))
ORDER BY name ASC, id ASC;

-- name: GetBuilding :one
SELECT * FROM buildings WHERE id = $1 AND "deletedAt" IS NULL;

-- name: ListInstitutesByIDs :many
-- Istituti (include "institute") degli edifici indicati.
SELECT * FROM institutes
WHERE id = ANY(sqlc.arg('ids')::int[]) AND "deletedAt" IS NULL;

-- name: GetPublicInstituteInfo :one
-- GET /api/structure/institutes/public: anagrafica e dati legali del primo
-- istituto, per login, privacy policy e termini. Solo le colonne esposte.
SELECT id, name, code, "logoUrl", "appIconUrl", address, city, country,
       copyright, "legalName", "vatNumber", "fiscalCode", "pecEmail",
       "contactEmail", "dpoName", "dpoEmail", "jurisdictionCity",
       "subProcessors", "moduleMonteOreEnabled", "moduleInstrumentLoansEnabled"
FROM institutes
WHERE "deletedAt" IS NULL
ORDER BY id ASC
LIMIT 1;

-- name: GetPublicInstituteSummary :one
-- GET /api/public/institute: i soli dati minimi del primo istituto.
SELECT id, name, code, city, "logoUrl", copyright
FROM institutes
WHERE "deletedAt" IS NULL
ORDER BY id ASC
LIMIT 1;

-- name: ListCourses :many
-- GET /api/courses: solo i corsi attivi salvo only_active = false.
SELECT * FROM courses
WHERE "deletedAt" IS NULL
  AND (NOT sqlc.arg('only_active')::bool OR "isActive" = true)
ORDER BY code ASC, id ASC;

-- name: GetCourse :one
SELECT * FROM courses WHERE id = $1 AND "deletedAt" IS NULL;

-- name: ListCourseLevels :many
-- GET /api/course-levels. course_levels non è paranoid nella 1.x.
SELECT * FROM course_levels ORDER BY "sortOrder" ASC, name ASC, id ASC;
