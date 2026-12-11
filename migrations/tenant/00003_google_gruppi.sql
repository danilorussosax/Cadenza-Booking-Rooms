-- +goose Up
-- IF NOT EXISTS: il ripristino di un backup della 1.x rilancia le migrazioni dalla 2
-- anche su un dump che ha già queste colonne.
-- Gruppi Google Workspace per il ruolo: la chiave JSON dell'account di
-- servizio (cifrata come i client secret) e, se si usa la delega a livello
-- di dominio, l'email dell'amministratore da impersonare.
ALTER TABLE oauth_settings ADD COLUMN IF NOT EXISTS "googleGroupsKeyEncrypted" text;
ALTER TABLE oauth_settings ADD COLUMN IF NOT EXISTS "googleGroupsAdminEmail" character varying(320);

-- +goose Down
ALTER TABLE oauth_settings DROP COLUMN IF EXISTS "googleGroupsAdminEmail";
ALTER TABLE oauth_settings DROP COLUMN IF EXISTS "googleGroupsKeyEncrypted";
