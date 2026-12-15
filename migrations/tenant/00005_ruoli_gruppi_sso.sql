-- +goose Up
-- Ruoli configurabili assegnati dai gruppi SSO (ADR-001, fase 3): un gruppo
-- Google o Microsoft può dare, oltre al ruolo base, uno o più ruoli di
-- access_roles. Le assegnazioni che vengono dal gruppo portano source = 'sso'
-- e si riallineano a ogni accesso; quelle dell'amministratore restano 'manual'
-- e il gruppo non le toglie.
-- IF NOT EXISTS: il ripristino di un backup della 1.x rilancia le migrazioni
-- dalla 2 anche su un dump che ha già queste tabelle.
ALTER TABLE access_user_roles ADD COLUMN IF NOT EXISTS source character varying(10) NOT NULL DEFAULT 'manual';

CREATE TABLE IF NOT EXISTS access_group_roles (
    "groupName" character varying(255) NOT NULL,
    "roleId" integer NOT NULL REFERENCES access_roles (id) ON DELETE CASCADE,
    PRIMARY KEY ("groupName", "roleId")
);

-- +goose Down
DROP TABLE IF EXISTS access_group_roles;
ALTER TABLE access_user_roles DROP COLUMN IF EXISTS source;
