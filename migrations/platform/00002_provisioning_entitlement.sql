-- Fase 5: lock ed esito del provisioning, entitlement dei moduli.
--
-- Compatibilità con i dati esistenti:
-- - Fino a questa versione institutes.modules non veniva letto da nessuna
--   guardia: ogni istituto aveva di fatto tutti i moduli (nella 1.x nascono
--   tutti attivi). Gli istituti già registrati ricevono quindi l'intero
--   catalogo (monte_ore, prestiti), così l'entitlement non spegne nulla a chi
--   già lo usa. Il Down non lo annulla: non si sa quali chiavi c'erano prima.
-- - Le tabelle nuove partono vuote: un istituto senza riga in
--   provisioning_runs non ha mai avuto un provisioning con lock.

-- +goose Up

UPDATE institutes
SET modules = ARRAY(SELECT DISTINCT m FROM unnest(modules || ARRAY['monte_ore', 'prestiti']) AS m ORDER BY m),
    updated_at = now()
WHERE NOT (modules @> ARRAY['monte_ore', 'prestiti']);

-- Un istituto creato a mano con psql riceve lo stesso default del Go
-- (platform.NewInstitute con Modules nil).
ALTER TABLE institutes ALTER COLUMN modules SET DEFAULT ARRAY['monte_ore', 'prestiti'];

-- Esecuzioni del provisioning: una riga per istituto, che fa da lock (lease)
-- fra processi e conserva l'esito dell'ultima esecuzione.
--
-- - state = 'running': holder tiene il lease fino a lease_expires_at e lo
--   rinnova mentre lavora. Un altro processo può subentrare solo dopo la
--   scadenza (processo morto senza rilasciare).
-- - state = 'failed': l'ultima esecuzione si è fermata su failed_step con
--   last_error; l'istituto resta nello stato raggiunto e si può riprovare.
-- - state = 'succeeded': istituto attivo.
-- - state = 'aborted': provisioning abbandonato (istituto archiviato).
CREATE TABLE provisioning_runs (
    institute_id     uuid        PRIMARY KEY REFERENCES institutes (id) ON DELETE RESTRICT,
    state            text        NOT NULL,
    holder           text,
    lease_expires_at timestamptz,
    runs             integer     NOT NULL DEFAULT 1,
    failed_step      text,
    last_error       text,
    started_at       timestamptz NOT NULL DEFAULT now(),
    finished_at      timestamptz,
    updated_at       timestamptz NOT NULL DEFAULT now(),

    CONSTRAINT provisioning_runs_state_check
        CHECK (state IN ('running', 'failed', 'succeeded', 'aborted')),
    -- Il lease esiste se e solo se l'esecuzione è in corso.
    CONSTRAINT provisioning_runs_lease_check
        CHECK ((state = 'running') = (holder IS NOT NULL AND lease_expires_at IS NOT NULL)),
    CONSTRAINT provisioning_runs_holder_check
        CHECK (holder IS NULL OR char_length(holder) BETWEEN 1 AND 200),
    -- La causa si registra se e solo se l'esecuzione è fallita.
    CONSTRAINT provisioning_runs_error_check
        CHECK ((state = 'failed') = (last_error IS NOT NULL)),
    CONSTRAINT provisioning_runs_failed_step_check
        CHECK (failed_step IS NULL OR failed_step IN ('create_role', 'create_database',
               'configure_database', 'migrate_schema', 'verify')),
    CONSTRAINT provisioning_runs_runs_check
        CHECK (runs >= 1)
);

-- Storico append-only delle modifiche ai moduli acquistati.
CREATE TABLE institute_module_events (
    id             bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    institute_id   uuid        NOT NULL REFERENCES institutes (id) ON DELETE RESTRICT,
    modules_before text[]      NOT NULL,
    modules_after  text[]      NOT NULL,
    reason         text        NOT NULL DEFAULT '',
    created_at     timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX institute_module_events_institute_idx
    ON institute_module_events (institute_id, created_at);

-- +goose Down

DROP TABLE institute_module_events;
DROP TABLE provisioning_runs;
ALTER TABLE institutes ALTER COLUMN modules SET DEFAULT '{}';
