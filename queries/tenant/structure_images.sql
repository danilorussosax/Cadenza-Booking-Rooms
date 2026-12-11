-- Foto delle aule e cartelli QR (internal/api/structureapi, images*.go).
--
-- Le aule del cartello hanno l'edificio e il suo istituto come include
-- facoltativi della 1.x (LEFT JOIN con il filtro paranoid nella ON): un
-- edificio o un istituto cancellati danno NULL e il cartello usa "Sede" e
-- "Conservatorio".

-- name: ImgRoomForQr :one
SELECT r.id, r.name, r.code, r."qrToken",
  b.name AS building_name,
  i.name AS institute_name, i."legalName" AS institute_legal_name, i."logoUrl" AS institute_logo_url
FROM rooms r
LEFT JOIN buildings b ON b.id = r."buildingId" AND b."deletedAt" IS NULL
LEFT JOIN institutes i ON i.id = b."instituteId" AND i."deletedAt" IS NULL
WHERE r.id = $1 AND r."deletedAt" IS NULL;

-- name: ImgRoomsForQr :many
-- GET /rooms/qr/download-all: ordine per nome dell'edificio e dell'aula
-- (NULL in fondo, come ORDER BY ASC di PostgreSQL nella 1.x); l'id rende
-- stabile l'ordine dei nomi uguali, che la 1.x lascia al piano di
-- esecuzione.
SELECT r.id, r.name, r.code, r."qrToken",
  b.name AS building_name,
  i.name AS institute_name, i."legalName" AS institute_legal_name, i."logoUrl" AS institute_logo_url
FROM rooms r
LEFT JOIN buildings b ON b.id = r."buildingId" AND b."deletedAt" IS NULL
LEFT JOIN institutes i ON i.id = b."instituteId" AND i."deletedAt" IS NULL
WHERE r."deletedAt" IS NULL
ORDER BY b.name ASC, r.name ASC, r.id ASC;

-- name: ImgSetMissingQrTokens :many
-- ensureRoomQrToken della 1.x per un lotto di aule: ids[i] riceve
-- tokens[i] solo se non ha già un token di almeno 16 caratteri (una
-- richiesta concorrente che l'ha appena creato vince). Restituisce i token
-- effettivi delle aule indicate.
WITH t AS (
  SELECT unnest(sqlc.arg('ids')::int[]) AS id, unnest(sqlc.arg('tokens')::text[]) AS token
), upd AS (
  UPDATE rooms SET "qrToken" = t.token, "updatedAt" = sqlc.arg('now')
  FROM t
  WHERE rooms.id = t.id AND rooms."deletedAt" IS NULL
    AND (rooms."qrToken" IS NULL OR length(rooms."qrToken") < 16)
  RETURNING rooms.id, rooms."qrToken"
)
SELECT upd.id, upd."qrToken" AS qr_token FROM upd
UNION ALL
SELECT r.id, r."qrToken" AS qr_token FROM rooms r
WHERE r.id = ANY(sqlc.arg('ids')::int[]) AND r.id NOT IN (SELECT upd.id FROM upd);

-- name: ImgRoomForPhoto :one
-- POST /rooms/:id/photo: l'aula (findByPk, paranoid).
SELECT * FROM rooms WHERE id = $1 AND "deletedAt" IS NULL;
