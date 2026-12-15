-- +goose Up
-- Ruoli e permessi configurabili (ADR-001, docs/v2/ADR-001-permessi.md).
-- Il catalogo dei permessi è nel codice (internal/access): qui stanno solo i
-- ruoli composti dall'amministratore e le loro assegnazioni. users.role resta
-- il ruolo base (admin, docente, studente) e i permessi dei ruoli si sommano.
-- IF NOT EXISTS: il ripristino di un backup della 1.x rilancia le migrazioni
-- dalla 2 anche su un dump che ha già queste tabelle.
CREATE TABLE IF NOT EXISTS access_roles (
    id serial PRIMARY KEY,
    key character varying(60) NOT NULL UNIQUE,
    name character varying(120) NOT NULL,
    description text,
    "isSystem" boolean NOT NULL DEFAULT false,
    "createdAt" timestamp with time zone NOT NULL DEFAULT now(),
    "updatedAt" timestamp with time zone NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS access_role_perms (
    "roleId" integer NOT NULL REFERENCES access_roles (id) ON DELETE CASCADE,
    perm character varying(60) NOT NULL,
    PRIMARY KEY ("roleId", perm)
);

CREATE TABLE IF NOT EXISTS access_user_roles (
    "userId" integer NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    "roleId" integer NOT NULL REFERENCES access_roles (id) ON DELETE CASCADE,
    "assignedBy" integer REFERENCES users (id) ON DELETE SET NULL,
    "createdAt" timestamp with time zone NOT NULL DEFAULT now(),
    PRIMARY KEY ("userId", "roleId")
);

CREATE INDEX IF NOT EXISTS access_user_roles_role_idx ON access_user_roles ("roleId");

-- Ruoli di sistema: non si eliminano, si possono modificare i permessi.
-- L'Amministratore piattaforma è il ruolo base `admin`, non una riga.
INSERT INTO access_roles (key, name, description, "isSystem") VALUES
    ('segreteria', 'Segreteria', 'Impiegati amministrativi: prenotazioni, prestiti e utenti, senza Monte Ore né impostazioni di sistema.', true),
    ('delegato', 'Delegato della direzione', 'Autorizza il Monte Ore e gestisce utenti, prenotazioni e prestiti.', true)
ON CONFLICT (key) DO NOTHING;

INSERT INTO access_role_perms ("roleId", perm)
SELECT r.id, p.perm FROM access_roles r
JOIN (VALUES
    ('segreteria', 'bookings.manage'),
    ('segreteria', 'loans.manage'),
    ('segreteria', 'users.manage'),
    ('delegato', 'bookings.manage'),
    ('delegato', 'loans.manage'),
    ('delegato', 'users.manage'),
    ('delegato', 'monteore.approve'),
    ('delegato', 'roles.assign'),
    ('delegato', 'audit.view')
) AS p (key, perm) ON p.key = r.key
ON CONFLICT DO NOTHING;

-- +goose Down
DROP TABLE IF EXISTS access_user_roles;
DROP TABLE IF EXISTS access_role_perms;
DROP TABLE IF EXISTS access_roles;
