-- Registro centrale cadenza_platform: un record per istituto (tenant) più lo
-- storico delle transizioni di stato e i checkpoint del provisioning.
--
-- Scelte generali:
-- - Gli identificatori sono UUID generati dall'applicazione (uuid.NewV4 in Go):
--   da quell'UUID si ricavano anche il nome del database e del ruolo, così che
--   il DDL non interpoli mai testo scelto da un utente (lo slug).
-- - I vincoli CHECK replicano la validazione Go: il registro resta coerente
--   anche se qualcuno scrive a mano con psql.
-- - Nessuna cancellazione: un istituto si archivia (status = 'archived'). Un
--   trigger rifiuta DELETE sugli istituti e le chiavi esterne sono RESTRICT.
-- - Nessuna password nel registro: db_secret_ref è solo un riferimento al
--   segreto (es. percorso nel secret store), risolto a runtime.

-- +goose Up

CREATE TABLE institutes (
    id             uuid        PRIMARY KEY,

    -- Slug del sottodominio (<slug>.cadenza.it). Minuscole, cifre e trattini,
    -- inizia con una lettera, non termina con un trattino, 3-40 caratteri.
    slug           text        NOT NULL,

    -- Host canonico servito (FQDN minuscolo, senza porta né punto finale).
    -- Il tenant resolver cerca per questa colonna: deve essere univoca.
    canonical_host text        NOT NULL,

    -- Ciclo di vita, vedi internal/platform/state.go per le transizioni.
    status         text        NOT NULL DEFAULT 'pending',

    -- Fuso IANA dell'istituto (es. Europe/Rome). Il nome viene validato in Go
    -- con time.LoadLocation: in SQL si controlla solo la forma.
    timezone       text        NOT NULL DEFAULT 'Europe/Rome',

    -- Moduli acquistati (entitlement). text[] e non jsonb: è un insieme di
    -- chiavi piatte, si interroga con 'modulo' = ANY(modules) e non serve una
    -- struttura annidata. Un eventuale dettaglio per modulo andrà in una
    -- tabella dedicata, non qui.
    modules        text[]      NOT NULL DEFAULT '{}',

    -- Piano commerciale (chiave, non descrizione).
    plan           text        NOT NULL DEFAULT 'standard',

    -- Database del tenant: cadenza_<uuid senza trattini>. Derivato dall'id.
    db_name        text        NOT NULL,

    -- Riferimento al segreto con le credenziali del ruolo del tenant, MAI la
    -- password. NULL finché il provisioning non crea il ruolo.
    db_secret_ref  text,

    -- Cluster PostgreSQL che ospita il database del tenant.
    shard          text        NOT NULL DEFAULT 'default',

    -- Versione Goose applicata al database del tenant (0 = nessuna).
    schema_version bigint      NOT NULL DEFAULT 0,

    created_at     timestamptz NOT NULL DEFAULT now(),
    updated_at     timestamptz NOT NULL DEFAULT now(),

    CONSTRAINT institutes_slug_key UNIQUE (slug),
    CONSTRAINT institutes_canonical_host_key UNIQUE (canonical_host),
    CONSTRAINT institutes_db_name_key UNIQUE (db_name),

    CONSTRAINT institutes_slug_check
        CHECK (slug ~ '^[a-z][a-z0-9-]{1,38}[a-z0-9]$'),
    -- Etichette DNS da 1-63 caratteri, almeno due etichette, max 253 caratteri.
    CONSTRAINT institutes_canonical_host_check
        CHECK (char_length(canonical_host) <= 253
           AND canonical_host ~ '^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)+$'),
    CONSTRAINT institutes_status_check
        CHECK (status IN ('pending', 'provisioning', 'migrating', 'verifying',
                          'active', 'suspended', 'archived')),
    CONSTRAINT institutes_timezone_check
        CHECK (timezone ~ '^[A-Za-z][A-Za-z0-9_+/-]{0,63}$'),
    CONSTRAINT institutes_modules_check
        CHECK (array_position(modules, NULL) IS NULL
           AND array_to_string(modules, ',') ~ '^([a-z][a-z0-9_]{1,31}(,[a-z][a-z0-9_]{1,31})*)?$'),
    CONSTRAINT institutes_plan_check
        CHECK (plan ~ '^[a-z][a-z0-9_-]{0,31}$'),
    CONSTRAINT institutes_db_name_check
        CHECK (db_name = 'cadenza_' || replace(id::text, '-', '')),
    -- Un riferimento, non un segreto: niente spazi, lunghezza contenuta.
    CONSTRAINT institutes_db_secret_ref_check
        CHECK (db_secret_ref IS NULL
           OR (char_length(db_secret_ref) BETWEEN 1 AND 512 AND db_secret_ref !~ '\s')),
    CONSTRAINT institutes_shard_check
        CHECK (shard ~ '^[a-z][a-z0-9_-]{0,31}$'),
    CONSTRAINT institutes_schema_version_check
        CHECK (schema_version >= 0),
    -- Un tenant servibile (attivo o sospeso) ha per forza credenziali e schema.
    CONSTRAINT institutes_serviceable_check
        CHECK (status NOT IN ('active', 'suspended')
           OR (db_secret_ref IS NOT NULL AND schema_version > 0))
);

CREATE INDEX institutes_status_idx ON institutes (status);

COMMENT ON TABLE institutes IS 'Registro degli istituti (tenant) di Cadenza 2.0';
COMMENT ON COLUMN institutes.db_secret_ref IS 'Riferimento al segreto delle credenziali DB: mai la password';

-- Gli istituti non si cancellano: si archiviano. TRUNCATE resta possibile
-- (solo per test e ripristini manuali, non scatta per riga).
-- +goose StatementBegin
CREATE FUNCTION institutes_forbid_delete() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'gli istituti non si cancellano: usare status = archived'
        USING ERRCODE = 'restrict_violation';
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER institutes_forbid_delete
    BEFORE DELETE ON institutes
    FOR EACH ROW EXECUTE FUNCTION institutes_forbid_delete();

-- Storico append-only delle transizioni di stato (chi ha fatto cosa e perché).
CREATE TABLE institute_status_events (
    id           bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    institute_id uuid        NOT NULL REFERENCES institutes (id) ON DELETE RESTRICT,
    from_status  text        NOT NULL,
    to_status    text        NOT NULL,
    reason       text        NOT NULL DEFAULT '',
    created_at   timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX institute_status_events_institute_idx
    ON institute_status_events (institute_id, created_at);

-- Checkpoint del provisioning: una riga per (istituto, step). È la base
-- dell'idempotenza: un nuovo tentativo riparte dal primo step non riuscito e
-- non ripete quelli già 'succeeded'. Uno step 'running' rimasto tale indica un
-- processo interrotto: si riesegue (gli step devono essere idempotenti).
CREATE TABLE provisioning_checkpoints (
    institute_id uuid        NOT NULL REFERENCES institutes (id) ON DELETE RESTRICT,
    step         text        NOT NULL,
    state        text        NOT NULL,
    attempt      integer     NOT NULL DEFAULT 1,
    last_error   text,
    started_at   timestamptz NOT NULL DEFAULT now(),
    finished_at  timestamptz,
    updated_at   timestamptz NOT NULL DEFAULT now(),

    PRIMARY KEY (institute_id, step),

    CONSTRAINT provisioning_checkpoints_step_check
        CHECK (step IN ('create_role', 'create_database', 'configure_database',
                        'migrate_schema', 'verify')),
    CONSTRAINT provisioning_checkpoints_state_check
        CHECK (state IN ('running', 'succeeded', 'failed')),
    CONSTRAINT provisioning_checkpoints_attempt_check
        CHECK (attempt >= 1),
    -- L'errore ha senso solo su uno step fallito.
    CONSTRAINT provisioning_checkpoints_error_check
        CHECK ((state = 'failed') = (last_error IS NOT NULL))
);

-- +goose Down

DROP TABLE provisioning_checkpoints;
DROP TABLE institute_status_events;
DROP TRIGGER institutes_forbid_delete ON institutes;
DROP FUNCTION institutes_forbid_delete();
DROP TABLE institutes;
