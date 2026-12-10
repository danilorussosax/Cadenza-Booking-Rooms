-- Accesso con Google e Microsoft (internal/api/authapi, oauth.go): le
-- impostazioni OAuth dell'istituto e il find-or-create dell'utente di
-- services/users/findOrCreate.js della 1.x.

-- name: AuthFlowOAuthSettings :one
-- OAuthSettings.findOne({ where: { id: 1 } }).
SELECT * FROM oauth_settings WHERE id = 1;

-- name: AuthFlowGroupRoleMaps :many
-- loadCadenzaRules: GroupRoleMap.findAll({ order: [['priority', 'ASC']] }).
-- A parità di priority l'ordine è quello di PostgreSQL, come nella 1.x.
SELECT "groupDisplayName", role::text AS role, priority
FROM group_role_maps
ORDER BY priority ASC;

-- name: AuthFlowUserByGoogleID :one
-- User.findOne({ where: { googleId } }).
SELECT * FROM users
WHERE "googleId" = @provider_id AND "deletedAt" IS NULL
LIMIT 1;

-- name: AuthFlowUserByMicrosoftID :one
-- User.findOne({ where: { microsoftId } }).
SELECT * FROM users
WHERE "microsoftId" = @provider_id AND "deletedAt" IS NULL
LIMIT 1;

-- name: AuthFlowCreateOAuthUser :one
-- Primo accesso OAuth: User.create senza password, con l'ID del provider,
-- il ruolo mappato dai gruppi (o studente) e lo stato conseguente.
INSERT INTO users (
  email, "firstName", "lastName", "googleId", "microsoftId", role, status,
  "m365Groups", "createdAt", "updatedAt"
) VALUES (
  @email, @first_name, @last_name, @google_id, @microsoft_id, @role, @status,
  @m365_groups::json, @now, @now
)
RETURNING *;

-- name: AuthFlowSyncOAuthUser :one
-- syncExistingOAuthUser: collega l'ID del provider, aggiorna l'istantanea
-- dei gruppi M365 e allinea ruolo e stato.
UPDATE users SET
  "googleId" = @google_id,
  "microsoftId" = @microsoft_id,
  "m365Groups" = @m365_groups::json,
  role = @role,
  status = @status,
  "updatedAt" = @now
WHERE id = @id AND "deletedAt" IS NULL
RETURNING *;
