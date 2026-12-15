-- Ruoli e permessi configurabili (ADR-001). Il catalogo dei permessi è nel
-- codice (internal/access); qui si leggono e si scrivono ruoli e assegnazioni.

-- name: AccessPermsForUser :many
-- Permessi aggiuntivi di un utente: l'unione dei permessi dei suoi ruoli.
SELECT DISTINCT rp.perm
FROM access_user_roles ur
JOIN access_role_perms rp ON rp."roleId" = ur."roleId"
WHERE ur."userId" = $1
ORDER BY rp.perm;

-- name: AccessListRoles :many
SELECT r.id, r.key, r.name, r.description, r."isSystem" AS is_system,
       (SELECT count(*) FROM access_user_roles ur JOIN users u ON u.id = ur."userId" AND u."deletedAt" IS NULL
         WHERE ur."roleId" = r.id)::bigint AS members
FROM access_roles r
ORDER BY r."isSystem" DESC, r.name, r.id;

-- name: AccessListRolePerms :many
SELECT "roleId" AS role_id, perm FROM access_role_perms ORDER BY "roleId", perm;

-- name: AccessGetRole :one
SELECT id, key, name, description, "isSystem" AS is_system FROM access_roles WHERE id = $1;

-- name: AccessRoleKeyExists :one
SELECT EXISTS (SELECT 1 FROM access_roles WHERE key = $1);

-- name: AccessInsertRole :one
INSERT INTO access_roles (key, name, description, "isSystem")
VALUES ($1, $2, $3, false)
RETURNING id;

-- name: AccessUpdateRole :exec
UPDATE access_roles SET name = $2, description = $3, "updatedAt" = now() WHERE id = $1;

-- name: AccessDeleteRole :exec
DELETE FROM access_roles WHERE id = $1 AND NOT "isSystem";

-- name: AccessDeleteRolePerms :exec
DELETE FROM access_role_perms WHERE "roleId" = $1;

-- name: AccessInsertRolePerm :exec
INSERT INTO access_role_perms ("roleId", perm) VALUES ($1, $2) ON CONFLICT DO NOTHING;

-- name: AccessRolePerms :many
SELECT perm FROM access_role_perms WHERE "roleId" = $1 ORDER BY perm;

-- name: AccessUserRoleIDs :many
SELECT "roleId" AS role_id FROM access_user_roles WHERE "userId" = $1 ORDER BY "roleId";

-- name: AccessInsertUserRole :exec
INSERT INTO access_user_roles ("userId", "roleId", "assignedBy") VALUES ($1, $2, $3)
ON CONFLICT ("userId", "roleId") DO UPDATE SET source = 'manual', "assignedBy" = EXCLUDED."assignedBy";

-- name: AccessDeleteUserRole :exec
DELETE FROM access_user_roles WHERE "userId" = $1 AND "roleId" = $2;

-- name: AccessPermsSince :one
-- Da quando l'utente ha ruoli assegnati: il periodo di grazia del 2FA parte da
-- qui, non dalla creazione dell'account.
SELECT min("createdAt")::timestamptz AS since FROM access_user_roles WHERE "userId" = $1;

-- name: AccessUserRolesWithSource :many
SELECT ur."roleId" AS role_id, ur.source FROM access_user_roles ur WHERE ur."userId" = $1 ORDER BY ur."roleId";

-- name: AccessListGroupRoles :many
SELECT "groupName" AS group_name, "roleId" AS role_id FROM access_group_roles ORDER BY "groupName", "roleId";

-- name: AccessDeleteAllGroupRoles :exec
DELETE FROM access_group_roles;

-- name: AccessInsertGroupRole :exec
INSERT INTO access_group_roles ("groupName", "roleId") VALUES ($1, $2) ON CONFLICT DO NOTHING;

-- name: AccessRoleIDsForGroups :many
SELECT DISTINCT "roleId" AS role_id FROM access_group_roles WHERE "groupName" = ANY(@groups::text[]) ORDER BY 1;

-- name: AccessInsertSSOUserRole :exec
-- Ruolo dato dal gruppo: non toglie una assegnazione manuale già presente.
INSERT INTO access_user_roles ("userId", "roleId", source) VALUES ($1, $2, 'sso') ON CONFLICT DO NOTHING;

-- name: AccessDeleteSSOUserRoles :exec
-- Toglie i ruoli dati dai gruppi che l'utente non ha più (keep = quelli da tenere).
DELETE FROM access_user_roles WHERE "userId" = @user_id AND source = 'sso' AND NOT ("roleId" = ANY(@keep::int[]));
