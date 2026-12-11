-- +goose Up
-- Gruppi Google Workspace per il ruolo: la chiave JSON dell'account di
-- servizio (cifrata come i client secret) e, se si usa la delega a livello
-- di dominio, l'email dell'amministratore da impersonare.
ALTER TABLE oauth_settings ADD COLUMN "googleGroupsKeyEncrypted" text;
ALTER TABLE oauth_settings ADD COLUMN "googleGroupsAdminEmail" character varying(320);

-- +goose Down
ALTER TABLE oauth_settings DROP COLUMN "googleGroupsAdminEmail";
ALTER TABLE oauth_settings DROP COLUMN "googleGroupsKeyEncrypted";
