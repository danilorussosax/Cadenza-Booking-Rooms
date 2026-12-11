-- Impostazioni OAuth e regole gruppo M365 → ruolo degli admin
-- (backend/routes/oauthSettings.js e routes/groupRoleMap.js della 1.x). Le
-- legge il login OAuth (auth_flows_oauth.sql). Prefisso "OAuthAdmin".

-- name: OAuthAdminSettings :one
-- OAuthSettings.findOne({ where: { id: 1 } }).
SELECT * FROM oauth_settings WHERE id = 1;

-- name: OAuthAdminCreateSettings :exec
-- getOrCreate: la riga singleton con i default del modello. Due richieste
-- concorrenti non vanno in conflitto (la seconda non inserisce nulla).
INSERT INTO oauth_settings (
  id, "googleEnabled", "microsoftEnabled", "microsoftTenant", "groupGateEnabled",
  "groupStudenti", "groupDocenti", "groupAmministrazione", "groupDirezione",
  "createdAt", "updatedAt"
) VALUES (1, false, false, 'common', false, 'Studenti', 'Docenti', 'Amministrazione', 'Direzione', @now, @now)
ON CONFLICT (id) DO NOTHING;

-- name: OAuthAdminLockSettings :one
-- La riga da aggiornare, bloccata: due PUT concorrenti non si perdono i
-- campi a vicenda.
SELECT * FROM oauth_settings WHERE id = 1 FOR UPDATE;

-- name: OAuthAdminUpdateSettings :one
-- settings.update(updates): tutti i campi (quelli non cambiati con il loro
-- valore attuale) e updatedAt.
UPDATE oauth_settings SET
  "googleEnabled" = @google_enabled,
  "googleClientId" = @google_client_id,
  "googleClientSecretEncrypted" = @google_client_secret_encrypted,
  "googleCallbackUrl" = @google_callback_url,
  "microsoftEnabled" = @microsoft_enabled,
  "microsoftClientId" = @microsoft_client_id,
  "microsoftClientSecretEncrypted" = @microsoft_client_secret_encrypted,
  "microsoftCallbackUrl" = @microsoft_callback_url,
  "microsoftTenant" = @microsoft_tenant,
  "allowedEmailDomains" = @allowed_email_domains,
  "groupGateEnabled" = @group_gate_enabled,
  "groupStudenti" = @group_studenti,
  "groupDocenti" = @group_docenti,
  "groupAmministrazione" = @group_amministrazione,
  "groupDirezione" = @group_direzione,
  "googleGroupsKeyEncrypted" = @google_groups_key_encrypted,
  "googleGroupsAdminEmail" = @google_groups_admin_email,
  "updatedAt" = @now
WHERE id = 1
RETURNING *;

-- name: OAuthAdminGroupRoleMaps :many
-- GroupRoleMap.findAll({ order: [['priority', 'ASC']] }): a parità di
-- priority l'ordine è quello di PostgreSQL, come nella 1.x.
SELECT * FROM group_role_maps ORDER BY priority ASC;

-- name: OAuthAdminDeleteGroupRoleMaps :exec
-- GroupRoleMap.destroy({ where: {} }): la tabella non è paranoid.
DELETE FROM group_role_maps;

-- name: OAuthAdminInsertGroupRoleMap :exec
-- Una riga di bulkCreate, createdAt = updatedAt.
INSERT INTO group_role_maps ("groupId", "groupDisplayName", role, priority, "createdAt", "updatedAt")
VALUES (@group_id, @group_display_name, sqlc.arg('role')::enum_group_role_maps_role, @priority, @now, @now);
