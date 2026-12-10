-- Schema di base del database di un istituto (cadenza_<id>), identico a quello
-- che la 1.x crea su PostgreSQL: Sequelize sync + lib/preSyncMigrations.js
-- (vincolo EXCLUDE bookings_no_overlap, colonne e indici aggiunti a mano).
--
-- Generato da scripts/v2/schema-tenant-da-1x.sh su 0154c5e: due avvii del
-- backend Node su un database vuoto (il primo crea le tabelle, il secondo
-- applica le pre-sync), poi pg_dump --schema-only --no-owner --no-privileges.
-- Un terzo avvio non cambia lo schema. Non modificare a mano.
--
-- Per un database 1.x esistente (cutover) questa migrazione NON va eseguita:
-- si registra come già applicata nella tabella di Goose dopo aver verificato
-- che lo schema coincida.

-- +goose Up
--
--

--
-- Name: btree_gist; Type: EXTENSION; Schema: -; Owner: -
--

CREATE EXTENSION IF NOT EXISTS btree_gist WITH SCHEMA public;

--
-- Name: EXTENSION btree_gist; Type: COMMENT; Schema: -; Owner: -
--

COMMENT ON EXTENSION btree_gist IS 'support for indexing common datatypes in GiST';

--
-- Name: enum_booking_quotas_role; Type: TYPE; Schema: public; Owner: -
--

CREATE TYPE public.enum_booking_quotas_role AS ENUM (
    'admin',
    'docente',
    'studente'
);

--
-- Name: enum_booking_quotas_scopeKind; Type: TYPE; Schema: public; Owner: -
--

CREATE TYPE public."enum_booking_quotas_scopeKind" AS ENUM (
    'roomType',
    'equipmentType',
    'room',
    'building',
    'global'
);

--
-- Name: enum_booking_recurrences_frequency; Type: TYPE; Schema: public; Owner: -
--

CREATE TYPE public.enum_booking_recurrences_frequency AS ENUM (
    'daily',
    'weekly'
);

--
-- Name: enum_booking_rule_exceptions_kind; Type: TYPE; Schema: public; Owner: -
--

CREATE TYPE public.enum_booking_rule_exceptions_kind AS ENUM (
    'block',
    'time_window'
);

--
-- Name: enum_booking_rule_exceptions_role; Type: TYPE; Schema: public; Owner: -
--

CREATE TYPE public.enum_booking_rule_exceptions_role AS ENUM (
    'admin',
    'docente',
    'studente',
    'all'
);

--
-- Name: enum_booking_rules_role; Type: TYPE; Schema: public; Owner: -
--

CREATE TYPE public.enum_booking_rules_role AS ENUM (
    'admin',
    'docente',
    'studente'
);

--
-- Name: enum_booking_templates_type; Type: TYPE; Schema: public; Owner: -
--

CREATE TYPE public.enum_booking_templates_type AS ENUM (
    'studio_individuale',
    'lezione',
    'prova',
    'concerto',
    'altro'
);

--
-- Name: enum_booking_waitlist_type; Type: TYPE; Schema: public; Owner: -
--

CREATE TYPE public.enum_booking_waitlist_type AS ENUM (
    'studio_individuale',
    'lezione',
    'prova',
    'concerto',
    'altro'
);

--
-- Name: enum_bookings_status; Type: TYPE; Schema: public; Owner: -
--

CREATE TYPE public.enum_bookings_status AS ENUM (
    'confirmed',
    'cancelled',
    'completed',
    'no_show',
    'pending_approval'
);

--
-- Name: enum_bookings_type; Type: TYPE; Schema: public; Owner: -
--

CREATE TYPE public.enum_bookings_type AS ENUM (
    'studio_individuale',
    'lezione',
    'prova',
    'concerto',
    'altro'
);

--
-- Name: enum_buildings_displayViewMode; Type: TYPE; Schema: public; Owner: -
--

CREATE TYPE public."enum_buildings_displayViewMode" AS ENUM (
    'weekly',
    'daily'
);

--
-- Name: enum_equipment_templates_type; Type: TYPE; Schema: public; Owner: -
--

CREATE TYPE public.enum_equipment_templates_type AS ENUM (
    'pianoforte',
    'pianoforte_a_coda',
    'organo',
    'clavicembalo',
    'leggio',
    'amplificatore',
    'mixer',
    'microfono',
    'computer',
    'proiettore',
    'lavagna',
    'sedia',
    'altro'
);

--
-- Name: enum_equipment_type; Type: TYPE; Schema: public; Owner: -
--

CREATE TYPE public.enum_equipment_type AS ENUM (
    'pianoforte',
    'pianoforte_a_coda',
    'organo',
    'clavicembalo',
    'leggio',
    'amplificatore',
    'mixer',
    'microfono',
    'computer',
    'proiettore',
    'lavagna',
    'sedia',
    'altro'
);

--
-- Name: enum_group_role_maps_role; Type: TYPE; Schema: public; Owner: -
--

CREATE TYPE public.enum_group_role_maps_role AS ENUM (
    'admin',
    'docente',
    'studente'
);

--
-- Name: enum_instrument_loan_quotas_role; Type: TYPE; Schema: public; Owner: -
--

CREATE TYPE public.enum_instrument_loan_quotas_role AS ENUM (
    'admin',
    'docente',
    'studente'
);

--
-- Name: enum_instrument_loan_quotas_scopeKind; Type: TYPE; Schema: public; Owner: -
--

CREATE TYPE public."enum_instrument_loan_quotas_scopeKind" AS ENUM (
    'family',
    'instrument',
    'global'
);

--
-- Name: enum_instrument_loan_rules_family; Type: TYPE; Schema: public; Owner: -
--

CREATE TYPE public.enum_instrument_loan_rules_family AS ENUM (
    'archi',
    'fiati_legni',
    'fiati_ottoni',
    'tastiere',
    'percussioni',
    'corde',
    'voce',
    'elettronica',
    'altro'
);

--
-- Name: enum_instrument_loans_status; Type: TYPE; Schema: public; Owner: -
--

CREATE TYPE public.enum_instrument_loans_status AS ENUM (
    'requested',
    'active',
    'returned',
    'overdue',
    'rejected'
);

--
-- Name: enum_instruments_condition; Type: TYPE; Schema: public; Owner: -
--

CREATE TYPE public.enum_instruments_condition AS ENUM (
    'ottimo',
    'buono',
    'discreto',
    'da_riparare',
    'fuori_uso'
);

--
-- Name: enum_instruments_family; Type: TYPE; Schema: public; Owner: -
--

CREATE TYPE public.enum_instruments_family AS ENUM (
    'archi',
    'fiati_legni',
    'fiati_ottoni',
    'tastiere',
    'percussioni',
    'corde',
    'voce',
    'elettronica',
    'altro'
);

--
-- Name: enum_mail_outbox_status; Type: TYPE; Schema: public; Owner: -
--

CREATE TYPE public.enum_mail_outbox_status AS ENUM (
    'pending',
    'sent',
    'dead'
);

--
-- Name: enum_monte_ore_amendments_kind; Type: TYPE; Schema: public; Owner: -
--

CREATE TYPE public.enum_monte_ore_amendments_kind AS ENUM (
    'toggle_off',
    'toggle_on',
    'change_time',
    'add_new_day',
    'change_room',
    'move_to'
);

--
-- Name: enum_monte_ore_amendments_status; Type: TYPE; Schema: public; Owner: -
--

CREATE TYPE public.enum_monte_ore_amendments_status AS ENUM (
    'pending',
    'auto_approved',
    'approved',
    'rejected'
);

--
-- Name: enum_monte_ore_proposals_source; Type: TYPE; Schema: public; Owner: -
--

CREATE TYPE public.enum_monte_ore_proposals_source AS ENUM (
    'user',
    'admin_import'
);

--
-- Name: enum_monte_ore_proposals_status; Type: TYPE; Schema: public; Owner: -
--

CREATE TYPE public.enum_monte_ore_proposals_status AS ENUM (
    'draft',
    'submitted',
    'approved',
    'rejected',
    'generated'
);

--
-- Name: enum_monte_ore_schedules_bookingType; Type: TYPE; Schema: public; Owner: -
--

CREATE TYPE public."enum_monte_ore_schedules_bookingType" AS ENUM (
    'studio_individuale',
    'lezione',
    'prova',
    'concerto',
    'altro'
);

--
-- Name: enum_monte_ore_suspensions_category; Type: TYPE; Schema: public; Owner: -
--

CREATE TYPE public.enum_monte_ore_suspensions_category AS ENUM (
    'exam_session',
    'holiday',
    'custom'
);

--
-- Name: enum_monte_ore_suspensions_kind; Type: TYPE; Schema: public; Owner: -
--

CREATE TYPE public.enum_monte_ore_suspensions_kind AS ENUM (
    'full_week',
    'partial'
);

--
-- Name: enum_rooms_type; Type: TYPE; Schema: public; Owner: -
--

CREATE TYPE public.enum_rooms_type AS ENUM (
    'studio',
    'sala_prove',
    'aula_concerti',
    'classe',
    'aula_didattica',
    'altro'
);

--
-- Name: enum_user_consents_consentType; Type: TYPE; Schema: public; Owner: -
--

CREATE TYPE public."enum_user_consents_consentType" AS ENUM (
    'privacy_policy',
    'terms',
    'marketing'
);

--
-- Name: enum_users_role; Type: TYPE; Schema: public; Owner: -
--

CREATE TYPE public.enum_users_role AS ENUM (
    'admin',
    'docente',
    'studente'
);

--
-- Name: enum_users_status; Type: TYPE; Schema: public; Owner: -
--

CREATE TYPE public.enum_users_status AS ENUM (
    'pending',
    'approved',
    'rejected'
);

--
-- Name: announcements; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.announcements (
    id integer NOT NULL,
    title character varying(200) NOT NULL,
    body text NOT NULL,
    "publishedAt" timestamp with time zone NOT NULL,
    "expiresAt" timestamp with time zone,
    audience json DEFAULT '{"kind":"all"}'::json NOT NULL,
    "isPinned" boolean DEFAULT false NOT NULL,
    "isActive" boolean DEFAULT true NOT NULL,
    "emailSentAt" timestamp with time zone,
    "createdBy" integer,
    "createdAt" timestamp with time zone NOT NULL,
    "updatedAt" timestamp with time zone NOT NULL,
    "deletedAt" timestamp with time zone
);

--
-- Name: announcements_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

CREATE SEQUENCE public.announcements_id_seq
    AS integer
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

--
-- Name: announcements_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -
--

ALTER SEQUENCE public.announcements_id_seq OWNED BY public.announcements.id;

--
-- Name: audit_log; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.audit_log (
    id integer NOT NULL,
    "actorId" integer,
    action character varying(16) NOT NULL,
    "targetType" character varying(48) NOT NULL,
    "targetId" integer,
    path character varying(255) NOT NULL,
    "statusCode" integer NOT NULL,
    payload json,
    response json,
    ip character varying(64),
    "userAgent" character varying(255),
    "rowHash" character varying(64),
    "prevHash" character varying(64),
    "createdAt" timestamp with time zone NOT NULL,
    "updatedAt" timestamp with time zone NOT NULL
);

--
-- Name: audit_log_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

CREATE SEQUENCE public.audit_log_id_seq
    AS integer
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

--
-- Name: audit_log_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -
--

ALTER SEQUENCE public.audit_log_id_seq OWNED BY public.audit_log.id;

--
-- Name: backup_settings; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.backup_settings (
    id integer NOT NULL,
    "autoEnabled" boolean DEFAULT true,
    "scheduledHour" integer DEFAULT 2,
    "scheduledMinute" integer DEFAULT 30,
    "keepDaily" integer DEFAULT 30,
    "keepWeekly" integer DEFAULT 12,
    "keepMonthly" integer DEFAULT 12,
    "autoRestartEnabled" boolean DEFAULT false,
    "createdAt" timestamp with time zone NOT NULL,
    "updatedAt" timestamp with time zone NOT NULL
);

--
-- Name: backup_settings_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

CREATE SEQUENCE public.backup_settings_id_seq
    AS integer
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

--
-- Name: backup_settings_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -
--

ALTER SEQUENCE public.backup_settings_id_seq OWNED BY public.backup_settings.id;

--
-- Name: booking_quotas; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.booking_quotas (
    id integer NOT NULL,
    role public.enum_booking_quotas_role NOT NULL,
    "scopeKind" public."enum_booking_quotas_scopeKind" NOT NULL,
    "scopeValue" character varying(80) DEFAULT '*'::character varying NOT NULL,
    "maxHoursPerWeek" integer DEFAULT 0 NOT NULL,
    "maxHoursPerDay" integer DEFAULT 0 NOT NULL,
    "maxHoursPerMonth" integer DEFAULT 0 NOT NULL,
    "maxBookings" integer DEFAULT 0 NOT NULL,
    "daysOfWeek" json DEFAULT '[]'::json NOT NULL,
    "timeFrom" character varying(5),
    "timeTo" character varying(5),
    "isActive" boolean DEFAULT true NOT NULL,
    "createdAt" timestamp with time zone NOT NULL,
    "updatedAt" timestamp with time zone NOT NULL,
    "deletedAt" timestamp with time zone
);

--
-- Name: booking_quotas_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

CREATE SEQUENCE public.booking_quotas_id_seq
    AS integer
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

--
-- Name: booking_quotas_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -
--

ALTER SEQUENCE public.booking_quotas_id_seq OWNED BY public.booking_quotas.id;

--
-- Name: booking_recurrences; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.booking_recurrences (
    id integer NOT NULL,
    "userId" integer NOT NULL,
    "roomId" integer NOT NULL,
    frequency public.enum_booking_recurrences_frequency NOT NULL,
    "interval" integer DEFAULT 1 NOT NULL,
    "byWeekday" json,
    "startDate" date NOT NULL,
    "endDate" date NOT NULL,
    "excludeDates" json DEFAULT '[]'::json NOT NULL,
    "createdAt" timestamp with time zone NOT NULL,
    "updatedAt" timestamp with time zone NOT NULL
);

--
-- Name: booking_recurrences_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

CREATE SEQUENCE public.booking_recurrences_id_seq
    AS integer
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

--
-- Name: booking_recurrences_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -
--

ALTER SEQUENCE public.booking_recurrences_id_seq OWNED BY public.booking_recurrences.id;

--
-- Name: booking_rule_exceptions; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.booking_rule_exceptions (
    id integer NOT NULL,
    role public.enum_booking_rule_exceptions_role DEFAULT 'all'::public.enum_booking_rule_exceptions_role NOT NULL,
    "roomId" integer,
    name character varying(150) NOT NULL,
    kind public.enum_booking_rule_exceptions_kind NOT NULL,
    "daysOfWeek" json,
    "dateFrom" date,
    "dateTo" date,
    "startTime" character varying(5),
    "endTime" character varying(5),
    "maxHoursInWindow" double precision,
    "isActive" boolean DEFAULT true,
    notes text,
    "createdAt" timestamp with time zone NOT NULL,
    "updatedAt" timestamp with time zone NOT NULL
);

--
-- Name: booking_rule_exceptions_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

CREATE SEQUENCE public.booking_rule_exceptions_id_seq
    AS integer
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

--
-- Name: booking_rule_exceptions_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -
--

ALTER SEQUENCE public.booking_rule_exceptions_id_seq OWNED BY public.booking_rule_exceptions.id;

--
-- Name: booking_rules; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.booking_rules (
    id integer NOT NULL,
    role public.enum_booking_rules_role NOT NULL,
    "maxActiveBookings" integer DEFAULT 5,
    "maxHoursPerWeek" integer DEFAULT 10,
    "maxHoursPerDay" integer DEFAULT 4,
    "maxBookingDurationMinutes" integer DEFAULT 120,
    "minBookingDurationMinutes" integer DEFAULT 30,
    "maxAdvanceDays" integer DEFAULT 14,
    "minAdvanceHours" integer DEFAULT 0,
    "cancellationDeadlineHours" integer DEFAULT 2,
    "minIntervalBetweenBookingsMinutes" integer DEFAULT 0,
    "allowRecurring" boolean DEFAULT false,
    "allowNightHours" boolean DEFAULT false,
    "allowedStartTime" character varying(5) DEFAULT '08:00'::character varying,
    "allowedEndTime" character varying(5) DEFAULT '22:00'::character varying,
    "createdAt" timestamp with time zone NOT NULL,
    "updatedAt" timestamp with time zone NOT NULL
);

--
-- Name: booking_rules_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

CREATE SEQUENCE public.booking_rules_id_seq
    AS integer
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

--
-- Name: booking_rules_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -
--

ALTER SEQUENCE public.booking_rules_id_seq OWNED BY public.booking_rules.id;

--
-- Name: booking_templates; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.booking_templates (
    id integer NOT NULL,
    "userId" integer NOT NULL,
    name character varying(100) NOT NULL,
    "roomId" integer NOT NULL,
    "dayOfWeek" integer NOT NULL,
    "startMinutes" integer NOT NULL,
    "durationMinutes" integer NOT NULL,
    type public.enum_booking_templates_type DEFAULT 'studio_individuale'::public.enum_booking_templates_type,
    purpose character varying(255),
    "isFavorite" boolean DEFAULT false,
    "createdAt" timestamp with time zone NOT NULL,
    "updatedAt" timestamp with time zone NOT NULL
);

--
-- Name: booking_templates_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

CREATE SEQUENCE public.booking_templates_id_seq
    AS integer
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

--
-- Name: booking_templates_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -
--

ALTER SEQUENCE public.booking_templates_id_seq OWNED BY public.booking_templates.id;

--
-- Name: booking_type_catalog; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.booking_type_catalog (
    id integer NOT NULL,
    code character varying(40) NOT NULL,
    label character varying(100) NOT NULL,
    color character varying(7) DEFAULT '#3b82f6'::character varying NOT NULL,
    icon character varying(40) DEFAULT 'Calendar'::character varying NOT NULL,
    "sortOrder" integer DEFAULT 0 NOT NULL,
    "isActive" boolean DEFAULT true NOT NULL,
    "isSystem" boolean DEFAULT false NOT NULL,
    "defaultDurationMinutes" integer,
    description character varying(500),
    "createdAt" timestamp with time zone NOT NULL,
    "updatedAt" timestamp with time zone NOT NULL,
    "deletedAt" timestamp with time zone
);

--
-- Name: booking_type_catalog_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

CREATE SEQUENCE public.booking_type_catalog_id_seq
    AS integer
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

--
-- Name: booking_type_catalog_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -
--

ALTER SEQUENCE public.booking_type_catalog_id_seq OWNED BY public.booking_type_catalog.id;

--
-- Name: booking_waitlist; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.booking_waitlist (
    id integer NOT NULL,
    "userId" integer NOT NULL,
    "roomId" integer NOT NULL,
    "startTime" timestamp with time zone NOT NULL,
    "endTime" timestamp with time zone NOT NULL,
    "position" integer DEFAULT 0 NOT NULL,
    type public.enum_booking_waitlist_type DEFAULT 'studio_individuale'::public.enum_booking_waitlist_type,
    purpose character varying(255),
    "notifiedAt" timestamp with time zone,
    "expiresAt" timestamp with time zone,
    "claimedAt" timestamp with time zone,
    "cancelledAt" timestamp with time zone,
    "cancelReason" character varying(255),
    "createdAt" timestamp with time zone NOT NULL,
    "updatedAt" timestamp with time zone NOT NULL,
    "deletedAt" timestamp with time zone
);

--
-- Name: booking_waitlist_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

CREATE SEQUENCE public.booking_waitlist_id_seq
    AS integer
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

--
-- Name: booking_waitlist_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -
--

ALTER SEQUENCE public.booking_waitlist_id_seq OWNED BY public.booking_waitlist.id;

--
-- Name: bookings; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.bookings (
    id integer NOT NULL,
    "userId" integer NOT NULL,
    "roomId" integer NOT NULL,
    "startTime" timestamp with time zone NOT NULL,
    "endTime" timestamp with time zone NOT NULL,
    purpose character varying(255),
    type public.enum_bookings_type DEFAULT 'studio_individuale'::public.enum_bookings_type,
    status public.enum_bookings_status DEFAULT 'confirmed'::public.enum_bookings_status,
    notes text,
    "cancelledAt" timestamp with time zone,
    "cancelReason" character varying(255),
    "reminderSentAt" timestamp with time zone,
    "checkedInAt" timestamp with time zone,
    "autoCancelledAt" timestamp with time zone,
    "recurrenceId" integer,
    origin character varying(16) DEFAULT 'manual'::character varying NOT NULL,
    "createdAt" timestamp with time zone NOT NULL,
    "updatedAt" timestamp with time zone NOT NULL,
    "deletedAt" timestamp with time zone,
    "checkInToken" character varying(64)
);

--
-- Name: bookings_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

CREATE SEQUENCE public.bookings_id_seq
    AS integer
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

--
-- Name: bookings_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -
--

ALTER SEQUENCE public.bookings_id_seq OWNED BY public.bookings.id;

--
-- Name: bot_bindings; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.bot_bindings (
    id integer NOT NULL,
    channel character varying(20) NOT NULL,
    "externalId" character varying(190) NOT NULL,
    "userId" integer NOT NULL,
    "boundAt" timestamp with time zone NOT NULL,
    "lastSeenAt" timestamp with time zone,
    "createdAt" timestamp with time zone NOT NULL,
    "updatedAt" timestamp with time zone NOT NULL
);

--
-- Name: bot_bindings_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

CREATE SEQUENCE public.bot_bindings_id_seq
    AS integer
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

--
-- Name: bot_bindings_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -
--

ALTER SEQUENCE public.bot_bindings_id_seq OWNED BY public.bot_bindings.id;

--
-- Name: buildings; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.buildings (
    id integer NOT NULL,
    "instituteId" integer NOT NULL,
    name character varying(200) NOT NULL,
    code character varying(50),
    address character varying(300),
    floors json DEFAULT '["Piano Terra"]'::json NOT NULL,
    description text,
    "displayEnabled" boolean DEFAULT true NOT NULL,
    "displayIntervalSec" integer DEFAULT 30 NOT NULL,
    "displayConcertsDays" integer DEFAULT 30 NOT NULL,
    "displayConcertsEnabled" boolean DEFAULT true NOT NULL,
    "displayConcertsCount" integer DEFAULT 0 NOT NULL,
    "displayConcertsIntervalSec" integer DEFAULT 15 NOT NULL,
    "displayBookingsEnabled" boolean DEFAULT true NOT NULL,
    "displayAnnouncementsEnabled" boolean DEFAULT true NOT NULL,
    "displayAnnouncementsCount" integer DEFAULT 5 NOT NULL,
    "displayAnnouncementsIntervalSec" integer DEFAULT 12 NOT NULL,
    "displayAnnouncementsPinnedOnly" boolean DEFAULT false NOT NULL,
    "displayViewMode" public."enum_buildings_displayViewMode" DEFAULT 'weekly'::public."enum_buildings_displayViewMode" NOT NULL,
    "checkInDefault" boolean DEFAULT false NOT NULL,
    "createdAt" timestamp with time zone NOT NULL,
    "updatedAt" timestamp with time zone NOT NULL,
    "deletedAt" timestamp with time zone
);

--
-- Name: buildings_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

CREATE SEQUENCE public.buildings_id_seq
    AS integer
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

--
-- Name: buildings_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -
--

ALTER SEQUENCE public.buildings_id_seq OWNED BY public.buildings.id;

--
-- Name: chat_sessions; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.chat_sessions (
    id integer NOT NULL,
    channel character varying(20) NOT NULL,
    "externalId" character varying(190) NOT NULL,
    "userId" integer,
    state character varying(40),
    slots json,
    "expiresAt" timestamp with time zone,
    "createdAt" timestamp with time zone NOT NULL,
    "updatedAt" timestamp with time zone NOT NULL,
    "deletedAt" timestamp with time zone
);

--
-- Name: chat_sessions_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

CREATE SEQUENCE public.chat_sessions_id_seq
    AS integer
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

--
-- Name: chat_sessions_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -
--

ALTER SEQUENCE public.chat_sessions_id_seq OWNED BY public.chat_sessions.id;

--
-- Name: concert_info; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.concert_info (
    id integer NOT NULL,
    "bookingId" integer NOT NULL,
    title character varying(255) NOT NULL,
    performers text,
    program text,
    "posterUrl" character varying(500),
    "eventType" character varying(40),
    description character varying(500),
    language character varying(2),
    "createdAt" timestamp with time zone NOT NULL,
    "updatedAt" timestamp with time zone NOT NULL,
    "deletedAt" timestamp with time zone
);

--
-- Name: concert_info_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

CREATE SEQUENCE public.concert_info_id_seq
    AS integer
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

--
-- Name: concert_info_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -
--

ALTER SEQUENCE public.concert_info_id_seq OWNED BY public.concert_info.id;

--
-- Name: contract_types; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.contract_types (
    id integer NOT NULL,
    "instituteId" integer NOT NULL,
    code character varying(40) NOT NULL,
    label character varying(80) NOT NULL,
    "hoursMode" character varying(12) DEFAULT 'minimum'::character varying NOT NULL,
    "requiresIndividualHours" boolean DEFAULT false NOT NULL,
    "defaultHours" double precision,
    "bypassDayConstraintDefault" boolean DEFAULT false NOT NULL,
    "isSystem" boolean DEFAULT false NOT NULL,
    "isActive" boolean DEFAULT true NOT NULL,
    "sortOrder" integer DEFAULT 0 NOT NULL,
    notes character varying(500),
    "createdAt" timestamp with time zone NOT NULL,
    "updatedAt" timestamp with time zone NOT NULL,
    "deletedAt" timestamp with time zone
);

--
-- Name: contract_types_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

CREATE SEQUENCE public.contract_types_id_seq
    AS integer
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

--
-- Name: contract_types_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -
--

ALTER SEQUENCE public.contract_types_id_seq OWNED BY public.contract_types.id;

--
-- Name: course_levels; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.course_levels (
    id integer NOT NULL,
    code character varying(50) NOT NULL,
    name character varying(150) NOT NULL,
    "sortOrder" integer DEFAULT 0,
    "createdAt" timestamp with time zone NOT NULL,
    "updatedAt" timestamp with time zone NOT NULL
);

--
-- Name: course_levels_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

CREATE SEQUENCE public.course_levels_id_seq
    AS integer
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

--
-- Name: course_levels_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -
--

ALTER SEQUENCE public.course_levels_id_seq OWNED BY public.course_levels.id;

--
-- Name: courses; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.courses (
    id integer NOT NULL,
    code character varying(20) NOT NULL,
    name character varying(250) NOT NULL,
    department character varying(150),
    levels text DEFAULT '["triennio","biennio"]'::text,
    description text,
    "isActive" boolean DEFAULT true,
    "createdAt" timestamp with time zone NOT NULL,
    "updatedAt" timestamp with time zone NOT NULL,
    "deletedAt" timestamp with time zone
);

--
-- Name: courses_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

CREATE SEQUENCE public.courses_id_seq
    AS integer
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

--
-- Name: courses_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -
--

ALTER SEQUENCE public.courses_id_seq OWNED BY public.courses.id;

--
-- Name: equipment; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.equipment (
    id integer NOT NULL,
    "roomId" integer NOT NULL,
    name character varying(200) NOT NULL,
    type public.enum_equipment_type DEFAULT 'altro'::public.enum_equipment_type,
    brand character varying(100),
    model character varying(100),
    quantity integer DEFAULT 1,
    "serialNumber" character varying(100),
    notes text,
    "isWorking" boolean DEFAULT true,
    "createdAt" timestamp with time zone NOT NULL,
    "updatedAt" timestamp with time zone NOT NULL,
    "deletedAt" timestamp with time zone
);

--
-- Name: equipment_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

CREATE SEQUENCE public.equipment_id_seq
    AS integer
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

--
-- Name: equipment_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -
--

ALTER SEQUENCE public.equipment_id_seq OWNED BY public.equipment.id;

--
-- Name: equipment_templates; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.equipment_templates (
    id integer NOT NULL,
    name character varying(200) NOT NULL,
    type public.enum_equipment_templates_type DEFAULT 'altro'::public.enum_equipment_templates_type,
    "createdAt" timestamp with time zone NOT NULL,
    "updatedAt" timestamp with time zone NOT NULL
);

--
-- Name: equipment_templates_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

CREATE SEQUENCE public.equipment_templates_id_seq
    AS integer
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

--
-- Name: equipment_templates_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -
--

ALTER SEQUENCE public.equipment_templates_id_seq OWNED BY public.equipment_templates.id;

--
-- Name: group_role_maps; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.group_role_maps (
    id integer NOT NULL,
    "groupId" character varying(200),
    "groupDisplayName" character varying(200) NOT NULL,
    role public.enum_group_role_maps_role NOT NULL,
    priority integer DEFAULT 100 NOT NULL,
    "createdAt" timestamp with time zone NOT NULL,
    "updatedAt" timestamp with time zone NOT NULL
);

--
-- Name: group_role_maps_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

CREATE SEQUENCE public.group_role_maps_id_seq
    AS integer
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

--
-- Name: group_role_maps_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -
--

ALTER SEQUENCE public.group_role_maps_id_seq OWNED BY public.group_role_maps.id;

--
-- Name: institutes; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.institutes (
    id integer NOT NULL,
    name character varying(200) NOT NULL,
    code character varying(50),
    address character varying(300),
    city character varying(100),
    country character varying(100) DEFAULT 'Italia'::character varying,
    timezone character varying(60) DEFAULT 'Europe/Rome'::character varying,
    description text,
    "logoUrl" text,
    "appIconUrl" text,
    copyright character varying(255),
    "legalName" character varying(255),
    "vatNumber" character varying(32),
    "fiscalCode" character varying(32),
    "pecEmail" character varying(255),
    "contactEmail" character varying(255),
    "dpoName" character varying(255),
    "dpoEmail" character varying(255),
    "jurisdictionCity" character varying(100),
    "subProcessors" json,
    "checkInRequireInstituteNetwork" boolean DEFAULT false NOT NULL,
    "instituteNetworkCidrs" json DEFAULT '[]'::json NOT NULL,
    "moduleMonteOreEnabled" boolean DEFAULT true NOT NULL,
    "moduleInstrumentLoansEnabled" boolean DEFAULT true NOT NULL,
    "initialSetupLinkTtlDays" integer DEFAULT 14 NOT NULL,
    "createdAt" timestamp with time zone NOT NULL,
    "updatedAt" timestamp with time zone NOT NULL,
    "deletedAt" timestamp with time zone
);

--
-- Name: institutes_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

CREATE SEQUENCE public.institutes_id_seq
    AS integer
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

--
-- Name: institutes_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -
--

ALTER SEQUENCE public.institutes_id_seq OWNED BY public.institutes.id;

--
-- Name: instrument_loan_quotas; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.instrument_loan_quotas (
    id integer NOT NULL,
    role public.enum_instrument_loan_quotas_role NOT NULL,
    "scopeKind" public."enum_instrument_loan_quotas_scopeKind" NOT NULL,
    "scopeValue" character varying(80) DEFAULT '*'::character varying NOT NULL,
    "maxConcurrent" integer DEFAULT 0 NOT NULL,
    "maxDaysPerYear" integer DEFAULT 0 NOT NULL,
    "isActive" boolean DEFAULT true NOT NULL,
    "createdAt" timestamp with time zone NOT NULL,
    "updatedAt" timestamp with time zone NOT NULL,
    "deletedAt" timestamp with time zone
);

--
-- Name: instrument_loan_quotas_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

CREATE SEQUENCE public.instrument_loan_quotas_id_seq
    AS integer
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

--
-- Name: instrument_loan_quotas_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -
--

ALTER SEQUENCE public.instrument_loan_quotas_id_seq OWNED BY public.instrument_loan_quotas.id;

--
-- Name: instrument_loan_rules; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.instrument_loan_rules (
    family public.enum_instrument_loan_rules_family NOT NULL,
    "allowedCourseIds" json DEFAULT '[]'::json NOT NULL,
    notes text,
    "createdAt" timestamp with time zone NOT NULL,
    "updatedAt" timestamp with time zone NOT NULL
);

--
-- Name: instrument_loans; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.instrument_loans (
    id integer NOT NULL,
    "instrumentId" integer NOT NULL,
    "userId" integer NOT NULL,
    "fromDate" date NOT NULL,
    "toDate" date NOT NULL,
    "returnedAt" timestamp with time zone,
    status public.enum_instrument_loans_status DEFAULT 'requested'::public.enum_instrument_loans_status NOT NULL,
    notes text,
    "approvedBy" integer,
    "approvedAt" timestamp with time zone,
    "reminderSentAt" timestamp with time zone,
    "overdueNotifiedAt" timestamp with time zone,
    "createdAt" timestamp with time zone NOT NULL,
    "updatedAt" timestamp with time zone NOT NULL,
    "deletedAt" timestamp with time zone
);

--
-- Name: instrument_loans_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

CREATE SEQUENCE public.instrument_loans_id_seq
    AS integer
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

--
-- Name: instrument_loans_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -
--

ALTER SEQUENCE public.instrument_loans_id_seq OWNED BY public.instrument_loans.id;

--
-- Name: instruments; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.instruments (
    id integer NOT NULL,
    code character varying(50),
    name character varying(200) NOT NULL,
    family public.enum_instruments_family DEFAULT 'altro'::public.enum_instruments_family NOT NULL,
    brand character varying(120),
    model character varying(120),
    "serialNumber" character varying(120),
    condition public.enum_instruments_condition DEFAULT 'buono'::public.enum_instruments_condition NOT NULL,
    "isLoanable" boolean DEFAULT true NOT NULL,
    "allowedCourseIds" json DEFAULT '[]'::json NOT NULL,
    notes text,
    "photoUrl" character varying(500),
    "createdAt" timestamp with time zone NOT NULL,
    "updatedAt" timestamp with time zone NOT NULL,
    "deletedAt" timestamp with time zone
);

--
-- Name: instruments_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

CREATE SEQUENCE public.instruments_id_seq
    AS integer
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

--
-- Name: instruments_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -
--

ALTER SEQUENCE public.instruments_id_seq OWNED BY public.instruments.id;

--
-- Name: integration_configs; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.integration_configs (
    id integer NOT NULL,
    "instituteId" integer NOT NULL,
    provider character varying(32) NOT NULL,
    "isEnabled" boolean DEFAULT true NOT NULL,
    "credentialsEncrypted" text,
    "fieldMappingOverrides" json,
    "syncSchedule" character varying(64),
    "lastRunAt" timestamp with time zone,
    "lastRunStatus" character varying(16),
    "lastRunSummary" json,
    "lastErrorMessage" text,
    "createdAt" timestamp with time zone NOT NULL,
    "updatedAt" timestamp with time zone NOT NULL
);

--
-- Name: integration_configs_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

CREATE SEQUENCE public.integration_configs_id_seq
    AS integer
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

--
-- Name: integration_configs_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -
--

ALTER SEQUENCE public.integration_configs_id_seq OWNED BY public.integration_configs.id;

--
-- Name: integration_sync_runs; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.integration_sync_runs (
    id integer NOT NULL,
    "configId" integer,
    "instituteId" integer,
    provider character varying(32) NOT NULL,
    "actorId" integer,
    "startedAt" timestamp with time zone NOT NULL,
    "finishedAt" timestamp with time zone,
    "triggeredBy" character varying(16) DEFAULT 'manual'::character varying NOT NULL,
    status character varying(16) DEFAULT 'preview'::character varying NOT NULL,
    fetched integer DEFAULT 0 NOT NULL,
    created integer DEFAULT 0 NOT NULL,
    updated integer DEFAULT 0 NOT NULL,
    skipped integer DEFAULT 0 NOT NULL,
    orphaned integer DEFAULT 0 NOT NULL,
    errors integer DEFAULT 0 NOT NULL,
    "errorPayload" json,
    "diffSnapshot" json,
    "createdAt" timestamp with time zone NOT NULL,
    "updatedAt" timestamp with time zone NOT NULL
);

--
-- Name: integration_sync_runs_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

CREATE SEQUENCE public.integration_sync_runs_id_seq
    AS integer
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

--
-- Name: integration_sync_runs_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -
--

ALTER SEQUENCE public.integration_sync_runs_id_seq OWNED BY public.integration_sync_runs.id;

--
-- Name: mail_outbox; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.mail_outbox (
    id uuid NOT NULL,
    kind character varying(40) NOT NULL,
    "to" character varying(320) NOT NULL,
    subject character varying(500) NOT NULL,
    "bodyHtml" text NOT NULL,
    "replyTo" character varying(320),
    priority smallint DEFAULT 5 NOT NULL,
    "idempotencyKey" character varying(120),
    status public.enum_mail_outbox_status DEFAULT 'pending'::public.enum_mail_outbox_status NOT NULL,
    attempts integer DEFAULT 0 NOT NULL,
    "maxAttempts" integer DEFAULT 5 NOT NULL,
    "nextAttemptAt" timestamp with time zone NOT NULL,
    "lastError" text,
    "sentAt" timestamp with time zone,
    "createdAt" timestamp with time zone NOT NULL,
    "updatedAt" timestamp with time zone NOT NULL
);

--
-- Name: mail_settings; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.mail_settings (
    id integer NOT NULL,
    "isEnabled" boolean DEFAULT false,
    host character varying(200),
    port integer DEFAULT 587,
    secure boolean DEFAULT false,
    username character varying(200),
    "passwordEncrypted" text,
    "fromAddress" character varying(200),
    "fromName" character varying(200),
    "replyTo" character varying(200),
    "throttlePerRecipientPerHour" integer DEFAULT 0 NOT NULL,
    "createdAt" timestamp with time zone NOT NULL,
    "updatedAt" timestamp with time zone NOT NULL
);

--
-- Name: mail_settings_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

CREATE SEQUENCE public.mail_settings_id_seq
    AS integer
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

--
-- Name: mail_settings_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -
--

ALTER SEQUENCE public.mail_settings_id_seq OWNED BY public.mail_settings.id;

--
-- Name: mail_templates; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.mail_templates (
    id integer NOT NULL,
    kind character varying(40) NOT NULL,
    subject character varying(255) NOT NULL,
    "bodyHtml" text NOT NULL,
    "isEnabled" boolean DEFAULT true,
    "createdAt" timestamp with time zone NOT NULL,
    "updatedAt" timestamp with time zone NOT NULL
);

--
-- Name: mail_templates_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

CREATE SEQUENCE public.mail_templates_id_seq
    AS integer
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

--
-- Name: mail_templates_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -
--

ALTER SEQUENCE public.mail_templates_id_seq OWNED BY public.mail_templates.id;

--
-- Name: messaging_settings; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.messaging_settings (
    id integer NOT NULL,
    channel character varying(20) NOT NULL,
    "isEnabled" boolean DEFAULT false NOT NULL,
    settings json,
    "credentialsEncrypted" text,
    "createdAt" timestamp with time zone NOT NULL,
    "updatedAt" timestamp with time zone NOT NULL
);

--
-- Name: messaging_settings_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

CREATE SEQUENCE public.messaging_settings_id_seq
    AS integer
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

--
-- Name: messaging_settings_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -
--

ALTER SEQUENCE public.messaging_settings_id_seq OWNED BY public.messaging_settings.id;

--
-- Name: monte_ore_amendments; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.monte_ore_amendments (
    id integer NOT NULL,
    "proposalId" integer NOT NULL,
    "requesterId" integer NOT NULL,
    "slotId" integer,
    kind public.enum_monte_ore_amendments_kind NOT NULL,
    "beforeSnapshot" json,
    "afterSnapshot" json,
    operations json,
    "finalOperations" json,
    "baseRevision" integer,
    "decisionNotes" text,
    "idempotencyKey" character varying(100),
    payload json DEFAULT '{}'::json NOT NULL,
    status public.enum_monte_ore_amendments_status DEFAULT 'pending'::public.enum_monte_ore_amendments_status NOT NULL,
    "requestNotes" text,
    "rejectionReason" text,
    "decidedAt" timestamp with time zone,
    "decidedBy" integer,
    "createdAt" timestamp with time zone NOT NULL,
    "updatedAt" timestamp with time zone NOT NULL
);

--
-- Name: monte_ore_amendments_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

CREATE SEQUENCE public.monte_ore_amendments_id_seq
    AS integer
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

--
-- Name: monte_ore_amendments_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -
--

ALTER SEQUENCE public.monte_ore_amendments_id_seq OWNED BY public.monte_ore_amendments.id;

--
-- Name: monte_ore_proposals; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.monte_ore_proposals (
    id integer NOT NULL,
    "userId" integer NOT NULL,
    "academicYear" character varying(16) NOT NULL,
    "validFrom" date NOT NULL,
    "validTo" date NOT NULL,
    "totalHoursRequested" double precision DEFAULT '0'::double precision NOT NULL,
    notes text,
    status public.enum_monte_ore_proposals_status DEFAULT 'draft'::public.enum_monte_ore_proposals_status NOT NULL,
    "submittedAt" timestamp with time zone,
    "approvedAt" timestamp with time zone,
    "rejectedAt" timestamp with time zone,
    "generatedAt" timestamp with time zone,
    "approverId" integer,
    "rejectionReason" text,
    "coordinatorNotes" text,
    "generationSummary" json,
    "workingDaysCount" integer,
    "minRequiredHoursSnapshot" double precision,
    "totalHoursPlanned" double precision DEFAULT '0'::double precision NOT NULL,
    "contractSnapshot" json,
    revision integer DEFAULT 0 NOT NULL,
    "requestCount" integer DEFAULT 0 NOT NULL,
    "amendmentCount" integer DEFAULT 0 NOT NULL,
    "requiresRevalidation" boolean DEFAULT false NOT NULL,
    "revalidationReason" character varying(500),
    source public.enum_monte_ore_proposals_source DEFAULT 'user'::public.enum_monte_ore_proposals_source NOT NULL,
    "importedAt" timestamp with time zone,
    "importedById" integer,
    "importSourceRef" character varying(255),
    "createdAt" timestamp with time zone NOT NULL,
    "updatedAt" timestamp with time zone NOT NULL
);

--
-- Name: monte_ore_proposals_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

CREATE SEQUENCE public.monte_ore_proposals_id_seq
    AS integer
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

--
-- Name: monte_ore_proposals_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -
--

ALTER SEQUENCE public.monte_ore_proposals_id_seq OWNED BY public.monte_ore_proposals.id;

--
-- Name: monte_ore_schedules; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.monte_ore_schedules (
    id integer NOT NULL,
    "proposalId" integer NOT NULL,
    "roomId" integer,
    "dayOfWeek" integer NOT NULL,
    "startTime" character varying(5) NOT NULL,
    "endTime" character varying(5) NOT NULL,
    "bookingType" public."enum_monte_ore_schedules_bookingType" DEFAULT 'lezione'::public."enum_monte_ore_schedules_bookingType" NOT NULL,
    purpose character varying(255),
    notes text,
    "excludeDates" json DEFAULT '[]'::json NOT NULL,
    "generatedBookingIds" json DEFAULT '[]'::json NOT NULL,
    "createdAt" timestamp with time zone NOT NULL,
    "updatedAt" timestamp with time zone NOT NULL
);

--
-- Name: monte_ore_schedules_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

CREATE SEQUENCE public.monte_ore_schedules_id_seq
    AS integer
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

--
-- Name: monte_ore_schedules_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -
--

ALTER SEQUENCE public.monte_ore_schedules_id_seq OWNED BY public.monte_ore_schedules.id;

--
-- Name: monte_ore_settings; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.monte_ore_settings (
    id integer NOT NULL,
    "instituteId" integer NOT NULL,
    "academicYear" character varying(16) NOT NULL,
    status character varying(16) DEFAULT 'published'::character varying NOT NULL,
    "academicYearStart" date NOT NULL,
    "academicYearEnd" date NOT NULL,
    "lessonsStartDate" date NOT NULL,
    "lessonsEndDate" date NOT NULL,
    "submissionWindowStart" date NOT NULL,
    "submissionWindowEnd" date NOT NULL,
    "minRequiredHours" double precision DEFAULT '324'::double precision NOT NULL,
    "maxAmendmentsPerYear" integer DEFAULT 3 NOT NULL,
    "isActiveForTeachers" boolean DEFAULT false NOT NULL,
    "maxHoursPerDay" double precision,
    "dailyBreakAfterHours" double precision,
    "dailyBreakMinutes" integer,
    "createdAt" timestamp with time zone NOT NULL,
    "updatedAt" timestamp with time zone NOT NULL
);

--
-- Name: monte_ore_settings_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

CREATE SEQUENCE public.monte_ore_settings_id_seq
    AS integer
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

--
-- Name: monte_ore_settings_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -
--

ALTER SEQUENCE public.monte_ore_settings_id_seq OWNED BY public.monte_ore_settings.id;

--
-- Name: monte_ore_slots; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.monte_ore_slots (
    id integer NOT NULL,
    "proposalId" integer NOT NULL,
    "scheduleId" integer,
    date date NOT NULL,
    "dayOfWeek" integer NOT NULL,
    "startTime" character varying(5) NOT NULL,
    "endTime" character varying(5) NOT NULL,
    "isActive" boolean DEFAULT true NOT NULL,
    "isLocked" boolean DEFAULT false NOT NULL,
    "lockReason" character varying(120),
    "originalActive" boolean DEFAULT true NOT NULL,
    "bookingId" integer,
    "roomId" integer,
    "bookingType" character varying(40),
    purpose character varying(255),
    "createdAt" timestamp with time zone NOT NULL,
    "updatedAt" timestamp with time zone NOT NULL
);

--
-- Name: monte_ore_slots_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

CREATE SEQUENCE public.monte_ore_slots_id_seq
    AS integer
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

--
-- Name: monte_ore_slots_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -
--

ALTER SEQUENCE public.monte_ore_slots_id_seq OWNED BY public.monte_ore_slots.id;

--
-- Name: monte_ore_suspensions; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.monte_ore_suspensions (
    id integer NOT NULL,
    "instituteId" integer NOT NULL,
    "academicYear" character varying(16) NOT NULL,
    name character varying(120) NOT NULL,
    "dateFrom" date NOT NULL,
    "dateTo" date NOT NULL,
    kind public.enum_monte_ore_suspensions_kind DEFAULT 'partial'::public.enum_monte_ore_suspensions_kind NOT NULL,
    category public.enum_monte_ore_suspensions_category DEFAULT 'custom'::public.enum_monte_ore_suspensions_category NOT NULL,
    notes text,
    "bookingRuleExceptionId" integer,
    "createdAt" timestamp with time zone NOT NULL,
    "updatedAt" timestamp with time zone NOT NULL
);

--
-- Name: monte_ore_suspensions_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

CREATE SEQUENCE public.monte_ore_suspensions_id_seq
    AS integer
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

--
-- Name: monte_ore_suspensions_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -
--

ALTER SEQUENCE public.monte_ore_suspensions_id_seq OWNED BY public.monte_ore_suspensions.id;

--
-- Name: oauth_settings; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.oauth_settings (
    id integer NOT NULL,
    "googleEnabled" boolean DEFAULT false,
    "googleClientId" character varying(500),
    "googleClientSecretEncrypted" text,
    "googleCallbackUrl" character varying(500),
    "microsoftEnabled" boolean DEFAULT false,
    "microsoftClientId" character varying(500),
    "microsoftClientSecretEncrypted" text,
    "microsoftCallbackUrl" character varying(500),
    "microsoftTenant" character varying(200) DEFAULT 'common'::character varying,
    "allowedEmailDomains" character varying(1000),
    "groupGateEnabled" boolean DEFAULT false,
    "groupStudenti" character varying(200) DEFAULT 'Studenti'::character varying,
    "groupDocenti" character varying(200) DEFAULT 'Docenti'::character varying,
    "groupAmministrazione" character varying(200) DEFAULT 'Amministrazione'::character varying,
    "groupDirezione" character varying(200) DEFAULT 'Direzione'::character varying,
    "createdAt" timestamp with time zone NOT NULL,
    "updatedAt" timestamp with time zone NOT NULL
);

--
-- Name: oauth_settings_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

CREATE SEQUENCE public.oauth_settings_id_seq
    AS integer
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

--
-- Name: oauth_settings_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -
--

ALTER SEQUENCE public.oauth_settings_id_seq OWNED BY public.oauth_settings.id;

--
-- Name: password_reset_tokens; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.password_reset_tokens (
    id integer NOT NULL,
    "userId" integer NOT NULL,
    "tokenHash" character varying(64) NOT NULL,
    "expiresAt" timestamp with time zone NOT NULL,
    "usedAt" timestamp with time zone,
    "requestIp" character varying(64),
    "requestUserAgent" character varying(512),
    purpose character varying(20) DEFAULT 'reset'::character varying NOT NULL,
    "createdAt" timestamp with time zone NOT NULL
);

--
-- Name: password_reset_tokens_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

CREATE SEQUENCE public.password_reset_tokens_id_seq
    AS integer
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

--
-- Name: password_reset_tokens_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -
--

ALTER SEQUENCE public.password_reset_tokens_id_seq OWNED BY public.password_reset_tokens.id;

--
-- Name: rate_limit_buckets; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.rate_limit_buckets (
    key character varying(64) NOT NULL,
    hits integer NOT NULL,
    "resetAt" timestamp with time zone NOT NULL
);

--
-- Name: rooms; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.rooms (
    id integer NOT NULL,
    "buildingId" integer NOT NULL,
    name character varying(200) NOT NULL,
    code character varying(50),
    floor character varying(100) NOT NULL,
    capacity integer DEFAULT 1,
    type public.enum_rooms_type DEFAULT 'studio'::public.enum_rooms_type,
    "allowedRoles" json DEFAULT '["admin","docente","studente"]'::json,
    "allowedCourseIds" json DEFAULT '[]'::json,
    "isBookable" boolean DEFAULT true,
    "requireCheckIn" boolean,
    "requiresApproval" boolean DEFAULT false NOT NULL,
    notes text,
    "photoUrl" character varying(500),
    "qrToken" character varying(64),
    "createdAt" timestamp with time zone NOT NULL,
    "updatedAt" timestamp with time zone NOT NULL,
    "deletedAt" timestamp with time zone
);

--
-- Name: rooms_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

CREATE SEQUENCE public.rooms_id_seq
    AS integer
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

--
-- Name: rooms_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -
--

ALTER SEQUENCE public.rooms_id_seq OWNED BY public.rooms.id;

--
-- Name: scheduler_leases; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.scheduler_leases (
    name character varying(64) NOT NULL,
    "holderId" character varying(128) DEFAULT ''::character varying NOT NULL,
    "acquiredAt" timestamp with time zone,
    "renewedAt" timestamp with time zone,
    "leaseUntil" timestamp with time zone,
    "lastReleaseReason" character varying(64)
);

--
-- Name: user_consents; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.user_consents (
    id integer NOT NULL,
    "userId" integer NOT NULL,
    "consentType" public."enum_user_consents_consentType" NOT NULL,
    granted boolean DEFAULT true NOT NULL,
    "policyVersion" character varying(40) NOT NULL,
    ip character varying(64),
    "userAgent" character varying(500),
    "createdAt" timestamp with time zone NOT NULL,
    "updatedAt" timestamp with time zone NOT NULL
);

--
-- Name: user_consents_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

CREATE SEQUENCE public.user_consents_id_seq
    AS integer
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

--
-- Name: user_consents_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -
--

ALTER SEQUENCE public.user_consents_id_seq OWNED BY public.user_consents.id;

--
-- Name: users; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.users (
    id integer NOT NULL,
    email character varying(190) NOT NULL,
    "passwordHash" character varying(255),
    "firstName" character varying(100) NOT NULL,
    "lastName" character varying(100) NOT NULL,
    role public.enum_users_role DEFAULT 'studente'::public.enum_users_role NOT NULL,
    status public.enum_users_status DEFAULT 'pending'::public.enum_users_status NOT NULL,
    matricola character varying(50),
    "courseId" integer,
    "googleId" character varying(255),
    "microsoftId" character varying(255),
    "m365Groups" json DEFAULT '[]'::json NOT NULL,
    "isActive" boolean DEFAULT true,
    "emailNotifications" boolean DEFAULT true,
    "notifyOnConfirmation" boolean DEFAULT true,
    "notifyOnReminder" boolean DEFAULT true,
    "notifyOnCancellation" boolean DEFAULT true,
    "notifyOnAnnouncements" boolean DEFAULT true,
    "emailBouncedAt" timestamp with time zone,
    "emailBouncedReason" character varying(500),
    "profilePhotoUrl" character varying(255),
    "icalTokenHash" character varying(64),
    "lastLogin" timestamp with time zone,
    "failedLoginAttempts" integer DEFAULT 0 NOT NULL,
    "lockedUntil" timestamp with time zone,
    "tokenVersion" integer DEFAULT 0 NOT NULL,
    "twoFaEnabled" boolean DEFAULT false NOT NULL,
    "twoFaChallenge" json,
    "twoFaSecretEncrypted" text,
    "twoFaRecoveryCodes" json,
    "twoFaActivatedAt" timestamp with time zone,
    "botBindingChallenge" json,
    "externalSource" character varying(32),
    "externalId" character varying(64),
    "externalStatusNote" text,
    "lastExternalSyncAt" timestamp with time zone,
    "contractType" character varying(40),
    "monteOreAnnualHoursOverride" double precision,
    "monteOreBypassDayConstraint" boolean DEFAULT false NOT NULL,
    "monteOreOverrideReason" character varying(500),
    "monteOreOverrideSetAt" timestamp with time zone,
    "monteOreOverrideSetBy" integer,
    "monteOreSubmissionAllowedUntil" date,
    "createdAt" timestamp with time zone NOT NULL,
    "updatedAt" timestamp with time zone NOT NULL,
    "deletedAt" timestamp with time zone
);

--
-- Name: users_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

CREATE SEQUENCE public.users_id_seq
    AS integer
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

--
-- Name: users_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -
--

ALTER SEQUENCE public.users_id_seq OWNED BY public.users.id;

--
-- Name: announcements id; Type: DEFAULT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.announcements ALTER COLUMN id SET DEFAULT nextval('public.announcements_id_seq'::regclass);

--
-- Name: audit_log id; Type: DEFAULT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.audit_log ALTER COLUMN id SET DEFAULT nextval('public.audit_log_id_seq'::regclass);

--
-- Name: backup_settings id; Type: DEFAULT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.backup_settings ALTER COLUMN id SET DEFAULT nextval('public.backup_settings_id_seq'::regclass);

--
-- Name: booking_quotas id; Type: DEFAULT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.booking_quotas ALTER COLUMN id SET DEFAULT nextval('public.booking_quotas_id_seq'::regclass);

--
-- Name: booking_recurrences id; Type: DEFAULT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.booking_recurrences ALTER COLUMN id SET DEFAULT nextval('public.booking_recurrences_id_seq'::regclass);

--
-- Name: booking_rule_exceptions id; Type: DEFAULT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.booking_rule_exceptions ALTER COLUMN id SET DEFAULT nextval('public.booking_rule_exceptions_id_seq'::regclass);

--
-- Name: booking_rules id; Type: DEFAULT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.booking_rules ALTER COLUMN id SET DEFAULT nextval('public.booking_rules_id_seq'::regclass);

--
-- Name: booking_templates id; Type: DEFAULT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.booking_templates ALTER COLUMN id SET DEFAULT nextval('public.booking_templates_id_seq'::regclass);

--
-- Name: booking_type_catalog id; Type: DEFAULT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.booking_type_catalog ALTER COLUMN id SET DEFAULT nextval('public.booking_type_catalog_id_seq'::regclass);

--
-- Name: booking_waitlist id; Type: DEFAULT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.booking_waitlist ALTER COLUMN id SET DEFAULT nextval('public.booking_waitlist_id_seq'::regclass);

--
-- Name: bookings id; Type: DEFAULT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.bookings ALTER COLUMN id SET DEFAULT nextval('public.bookings_id_seq'::regclass);

--
-- Name: bot_bindings id; Type: DEFAULT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.bot_bindings ALTER COLUMN id SET DEFAULT nextval('public.bot_bindings_id_seq'::regclass);

--
-- Name: buildings id; Type: DEFAULT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.buildings ALTER COLUMN id SET DEFAULT nextval('public.buildings_id_seq'::regclass);

--
-- Name: chat_sessions id; Type: DEFAULT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.chat_sessions ALTER COLUMN id SET DEFAULT nextval('public.chat_sessions_id_seq'::regclass);

--
-- Name: concert_info id; Type: DEFAULT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.concert_info ALTER COLUMN id SET DEFAULT nextval('public.concert_info_id_seq'::regclass);

--
-- Name: contract_types id; Type: DEFAULT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.contract_types ALTER COLUMN id SET DEFAULT nextval('public.contract_types_id_seq'::regclass);

--
-- Name: course_levels id; Type: DEFAULT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.course_levels ALTER COLUMN id SET DEFAULT nextval('public.course_levels_id_seq'::regclass);

--
-- Name: courses id; Type: DEFAULT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.courses ALTER COLUMN id SET DEFAULT nextval('public.courses_id_seq'::regclass);

--
-- Name: equipment id; Type: DEFAULT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.equipment ALTER COLUMN id SET DEFAULT nextval('public.equipment_id_seq'::regclass);

--
-- Name: equipment_templates id; Type: DEFAULT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.equipment_templates ALTER COLUMN id SET DEFAULT nextval('public.equipment_templates_id_seq'::regclass);

--
-- Name: group_role_maps id; Type: DEFAULT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.group_role_maps ALTER COLUMN id SET DEFAULT nextval('public.group_role_maps_id_seq'::regclass);

--
-- Name: institutes id; Type: DEFAULT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.institutes ALTER COLUMN id SET DEFAULT nextval('public.institutes_id_seq'::regclass);

--
-- Name: instrument_loan_quotas id; Type: DEFAULT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.instrument_loan_quotas ALTER COLUMN id SET DEFAULT nextval('public.instrument_loan_quotas_id_seq'::regclass);

--
-- Name: instrument_loans id; Type: DEFAULT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.instrument_loans ALTER COLUMN id SET DEFAULT nextval('public.instrument_loans_id_seq'::regclass);

--
-- Name: instruments id; Type: DEFAULT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.instruments ALTER COLUMN id SET DEFAULT nextval('public.instruments_id_seq'::regclass);

--
-- Name: integration_configs id; Type: DEFAULT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.integration_configs ALTER COLUMN id SET DEFAULT nextval('public.integration_configs_id_seq'::regclass);

--
-- Name: integration_sync_runs id; Type: DEFAULT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.integration_sync_runs ALTER COLUMN id SET DEFAULT nextval('public.integration_sync_runs_id_seq'::regclass);

--
-- Name: mail_settings id; Type: DEFAULT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.mail_settings ALTER COLUMN id SET DEFAULT nextval('public.mail_settings_id_seq'::regclass);

--
-- Name: mail_templates id; Type: DEFAULT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.mail_templates ALTER COLUMN id SET DEFAULT nextval('public.mail_templates_id_seq'::regclass);

--
-- Name: messaging_settings id; Type: DEFAULT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.messaging_settings ALTER COLUMN id SET DEFAULT nextval('public.messaging_settings_id_seq'::regclass);

--
-- Name: monte_ore_amendments id; Type: DEFAULT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.monte_ore_amendments ALTER COLUMN id SET DEFAULT nextval('public.monte_ore_amendments_id_seq'::regclass);

--
-- Name: monte_ore_proposals id; Type: DEFAULT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.monte_ore_proposals ALTER COLUMN id SET DEFAULT nextval('public.monte_ore_proposals_id_seq'::regclass);

--
-- Name: monte_ore_schedules id; Type: DEFAULT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.monte_ore_schedules ALTER COLUMN id SET DEFAULT nextval('public.monte_ore_schedules_id_seq'::regclass);

--
-- Name: monte_ore_settings id; Type: DEFAULT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.monte_ore_settings ALTER COLUMN id SET DEFAULT nextval('public.monte_ore_settings_id_seq'::regclass);

--
-- Name: monte_ore_slots id; Type: DEFAULT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.monte_ore_slots ALTER COLUMN id SET DEFAULT nextval('public.monte_ore_slots_id_seq'::regclass);

--
-- Name: monte_ore_suspensions id; Type: DEFAULT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.monte_ore_suspensions ALTER COLUMN id SET DEFAULT nextval('public.monte_ore_suspensions_id_seq'::regclass);

--
-- Name: oauth_settings id; Type: DEFAULT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.oauth_settings ALTER COLUMN id SET DEFAULT nextval('public.oauth_settings_id_seq'::regclass);

--
-- Name: password_reset_tokens id; Type: DEFAULT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.password_reset_tokens ALTER COLUMN id SET DEFAULT nextval('public.password_reset_tokens_id_seq'::regclass);

--
-- Name: rooms id; Type: DEFAULT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.rooms ALTER COLUMN id SET DEFAULT nextval('public.rooms_id_seq'::regclass);

--
-- Name: user_consents id; Type: DEFAULT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_consents ALTER COLUMN id SET DEFAULT nextval('public.user_consents_id_seq'::regclass);

--
-- Name: users id; Type: DEFAULT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.users ALTER COLUMN id SET DEFAULT nextval('public.users_id_seq'::regclass);

--
-- Name: announcements announcements_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.announcements
    ADD CONSTRAINT announcements_pkey PRIMARY KEY (id);

--
-- Name: audit_log audit_log_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.audit_log
    ADD CONSTRAINT audit_log_pkey PRIMARY KEY (id);

--
-- Name: backup_settings backup_settings_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.backup_settings
    ADD CONSTRAINT backup_settings_pkey PRIMARY KEY (id);

--
-- Name: booking_quotas booking_quotas_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.booking_quotas
    ADD CONSTRAINT booking_quotas_pkey PRIMARY KEY (id);

--
-- Name: booking_recurrences booking_recurrences_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.booking_recurrences
    ADD CONSTRAINT booking_recurrences_pkey PRIMARY KEY (id);

--
-- Name: booking_rule_exceptions booking_rule_exceptions_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.booking_rule_exceptions
    ADD CONSTRAINT booking_rule_exceptions_pkey PRIMARY KEY (id);

--
-- Name: booking_rules booking_rules_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.booking_rules
    ADD CONSTRAINT booking_rules_pkey PRIMARY KEY (id);

--
-- Name: booking_rules booking_rules_role_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.booking_rules
    ADD CONSTRAINT booking_rules_role_key UNIQUE (role);

--
-- Name: booking_templates booking_templates_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.booking_templates
    ADD CONSTRAINT booking_templates_pkey PRIMARY KEY (id);

--
-- Name: booking_type_catalog booking_type_catalog_code_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.booking_type_catalog
    ADD CONSTRAINT booking_type_catalog_code_key UNIQUE (code);

--
-- Name: booking_type_catalog booking_type_catalog_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.booking_type_catalog
    ADD CONSTRAINT booking_type_catalog_pkey PRIMARY KEY (id);

--
-- Name: booking_waitlist booking_waitlist_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.booking_waitlist
    ADD CONSTRAINT booking_waitlist_pkey PRIMARY KEY (id);

--
-- Name: bookings bookings_no_overlap; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.bookings
    ADD CONSTRAINT bookings_no_overlap EXCLUDE USING gist ("roomId" WITH =, tstzrange("startTime", "endTime", '[)'::text) WITH &&) WHERE (((status = 'confirmed'::public.enum_bookings_status) AND ("deletedAt" IS NULL)));

--
-- Name: bookings bookings_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.bookings
    ADD CONSTRAINT bookings_pkey PRIMARY KEY (id);

--
-- Name: bot_bindings bot_bindings_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.bot_bindings
    ADD CONSTRAINT bot_bindings_pkey PRIMARY KEY (id);

--
-- Name: buildings buildings_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.buildings
    ADD CONSTRAINT buildings_pkey PRIMARY KEY (id);

--
-- Name: chat_sessions chat_sessions_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.chat_sessions
    ADD CONSTRAINT chat_sessions_pkey PRIMARY KEY (id);

--
-- Name: concert_info concert_info_bookingId_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.concert_info
    ADD CONSTRAINT "concert_info_bookingId_key" UNIQUE ("bookingId");

--
-- Name: concert_info concert_info_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.concert_info
    ADD CONSTRAINT concert_info_pkey PRIMARY KEY (id);

--
-- Name: contract_types contract_types_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.contract_types
    ADD CONSTRAINT contract_types_pkey PRIMARY KEY (id);

--
-- Name: course_levels course_levels_code_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.course_levels
    ADD CONSTRAINT course_levels_code_key UNIQUE (code);

--
-- Name: course_levels course_levels_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.course_levels
    ADD CONSTRAINT course_levels_pkey PRIMARY KEY (id);

--
-- Name: courses courses_code_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.courses
    ADD CONSTRAINT courses_code_key UNIQUE (code);

--
-- Name: courses courses_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.courses
    ADD CONSTRAINT courses_pkey PRIMARY KEY (id);

--
-- Name: equipment equipment_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.equipment
    ADD CONSTRAINT equipment_pkey PRIMARY KEY (id);

--
-- Name: equipment_templates equipment_templates_name_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.equipment_templates
    ADD CONSTRAINT equipment_templates_name_key UNIQUE (name);

--
-- Name: equipment_templates equipment_templates_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.equipment_templates
    ADD CONSTRAINT equipment_templates_pkey PRIMARY KEY (id);

--
-- Name: group_role_maps group_role_maps_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.group_role_maps
    ADD CONSTRAINT group_role_maps_pkey PRIMARY KEY (id);

--
-- Name: institutes institutes_code_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.institutes
    ADD CONSTRAINT institutes_code_key UNIQUE (code);

--
-- Name: institutes institutes_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.institutes
    ADD CONSTRAINT institutes_pkey PRIMARY KEY (id);

--
-- Name: instrument_loan_quotas instrument_loan_quotas_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.instrument_loan_quotas
    ADD CONSTRAINT instrument_loan_quotas_pkey PRIMARY KEY (id);

--
-- Name: instrument_loan_rules instrument_loan_rules_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.instrument_loan_rules
    ADD CONSTRAINT instrument_loan_rules_pkey PRIMARY KEY (family);

--
-- Name: instrument_loans instrument_loans_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.instrument_loans
    ADD CONSTRAINT instrument_loans_pkey PRIMARY KEY (id);

--
-- Name: instruments instruments_code_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.instruments
    ADD CONSTRAINT instruments_code_key UNIQUE (code);

--
-- Name: instruments instruments_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.instruments
    ADD CONSTRAINT instruments_pkey PRIMARY KEY (id);

--
-- Name: integration_configs integration_configs_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.integration_configs
    ADD CONSTRAINT integration_configs_pkey PRIMARY KEY (id);

--
-- Name: integration_sync_runs integration_sync_runs_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.integration_sync_runs
    ADD CONSTRAINT integration_sync_runs_pkey PRIMARY KEY (id);

--
-- Name: mail_outbox mail_outbox_idempotencyKey_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.mail_outbox
    ADD CONSTRAINT "mail_outbox_idempotencyKey_key" UNIQUE ("idempotencyKey");

--
-- Name: mail_outbox mail_outbox_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.mail_outbox
    ADD CONSTRAINT mail_outbox_pkey PRIMARY KEY (id);

--
-- Name: mail_settings mail_settings_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.mail_settings
    ADD CONSTRAINT mail_settings_pkey PRIMARY KEY (id);

--
-- Name: mail_templates mail_templates_kind_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.mail_templates
    ADD CONSTRAINT mail_templates_kind_key UNIQUE (kind);

--
-- Name: mail_templates mail_templates_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.mail_templates
    ADD CONSTRAINT mail_templates_pkey PRIMARY KEY (id);

--
-- Name: messaging_settings messaging_settings_channel_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.messaging_settings
    ADD CONSTRAINT messaging_settings_channel_key UNIQUE (channel);

--
-- Name: messaging_settings messaging_settings_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.messaging_settings
    ADD CONSTRAINT messaging_settings_pkey PRIMARY KEY (id);

--
-- Name: monte_ore_amendments monte_ore_amendments_idempotencyKey_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.monte_ore_amendments
    ADD CONSTRAINT "monte_ore_amendments_idempotencyKey_key" UNIQUE ("idempotencyKey");

--
-- Name: monte_ore_amendments monte_ore_amendments_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.monte_ore_amendments
    ADD CONSTRAINT monte_ore_amendments_pkey PRIMARY KEY (id);

--
-- Name: monte_ore_proposals monte_ore_proposals_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.monte_ore_proposals
    ADD CONSTRAINT monte_ore_proposals_pkey PRIMARY KEY (id);

--
-- Name: monte_ore_schedules monte_ore_schedules_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.monte_ore_schedules
    ADD CONSTRAINT monte_ore_schedules_pkey PRIMARY KEY (id);

--
-- Name: monte_ore_settings monte_ore_settings_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.monte_ore_settings
    ADD CONSTRAINT monte_ore_settings_pkey PRIMARY KEY (id);

--
-- Name: monte_ore_slots monte_ore_slots_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.monte_ore_slots
    ADD CONSTRAINT monte_ore_slots_pkey PRIMARY KEY (id);

--
-- Name: monte_ore_suspensions monte_ore_suspensions_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.monte_ore_suspensions
    ADD CONSTRAINT monte_ore_suspensions_pkey PRIMARY KEY (id);

--
-- Name: oauth_settings oauth_settings_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.oauth_settings
    ADD CONSTRAINT oauth_settings_pkey PRIMARY KEY (id);

--
-- Name: password_reset_tokens password_reset_tokens_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.password_reset_tokens
    ADD CONSTRAINT password_reset_tokens_pkey PRIMARY KEY (id);

--
-- Name: rate_limit_buckets rate_limit_buckets_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.rate_limit_buckets
    ADD CONSTRAINT rate_limit_buckets_pkey PRIMARY KEY (key);

--
-- Name: rooms rooms_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.rooms
    ADD CONSTRAINT rooms_pkey PRIMARY KEY (id);

--
-- Name: rooms rooms_qrToken_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.rooms
    ADD CONSTRAINT "rooms_qrToken_key" UNIQUE ("qrToken");

--
-- Name: scheduler_leases scheduler_leases_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.scheduler_leases
    ADD CONSTRAINT scheduler_leases_pkey PRIMARY KEY (name);

--
-- Name: user_consents user_consents_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_consents
    ADD CONSTRAINT user_consents_pkey PRIMARY KEY (id);

--
-- Name: users users_email_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.users
    ADD CONSTRAINT users_email_key UNIQUE (email);

--
-- Name: users users_googleId_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.users
    ADD CONSTRAINT "users_googleId_key" UNIQUE ("googleId");

--
-- Name: users users_icalTokenHash_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.users
    ADD CONSTRAINT "users_icalTokenHash_key" UNIQUE ("icalTokenHash");

--
-- Name: users users_matricola_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.users
    ADD CONSTRAINT users_matricola_key UNIQUE (matricola);

--
-- Name: users users_microsoftId_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.users
    ADD CONSTRAINT "users_microsoftId_key" UNIQUE ("microsoftId");

--
-- Name: users users_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.users
    ADD CONSTRAINT users_pkey PRIMARY KEY (id);

--
-- Name: announcements_active_feed_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX announcements_active_feed_idx ON public.announcements USING btree ("isActive", "publishedAt", "expiresAt");

--
-- Name: audit_log_action; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX audit_log_action ON public.audit_log USING btree (action);

--
-- Name: audit_log_actor_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX audit_log_actor_id ON public.audit_log USING btree ("actorId");

--
-- Name: audit_log_actor_id_created_at; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX audit_log_actor_id_created_at ON public.audit_log USING btree ("actorId", "createdAt");

--
-- Name: audit_log_created_at; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX audit_log_created_at ON public.audit_log USING btree ("createdAt");

--
-- Name: audit_log_target_type_target_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX audit_log_target_type_target_id ON public.audit_log USING btree ("targetType", "targetId");

--
-- Name: booking_quotas_role_is_active; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX booking_quotas_role_is_active ON public.booking_quotas USING btree (role, "isActive");

--
-- Name: booking_quotas_role_scope_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX booking_quotas_role_scope_unique ON public.booking_quotas USING btree (role, "scopeKind", "scopeValue");

--
-- Name: booking_quotas_scope_kind_scope_value; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX booking_quotas_scope_kind_scope_value ON public.booking_quotas USING btree ("scopeKind", "scopeValue");

--
-- Name: booking_recurrences_room_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX booking_recurrences_room_id ON public.booking_recurrences USING btree ("roomId");

--
-- Name: booking_recurrences_user_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX booking_recurrences_user_id ON public.booking_recurrences USING btree ("userId");

--
-- Name: booking_rule_exceptions_is_active; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX booking_rule_exceptions_is_active ON public.booking_rule_exceptions USING btree ("isActive");

--
-- Name: booking_rule_exceptions_role; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX booking_rule_exceptions_role ON public.booking_rule_exceptions USING btree (role);

--
-- Name: booking_rule_exceptions_role_room_id_is_active; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX booking_rule_exceptions_role_room_id_is_active ON public.booking_rule_exceptions USING btree (role, "roomId", "isActive");

--
-- Name: booking_rule_exceptions_room_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX booking_rule_exceptions_room_id ON public.booking_rule_exceptions USING btree ("roomId");

--
-- Name: booking_templates_user_fav; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX booking_templates_user_fav ON public.booking_templates USING btree ("userId", "isFavorite");

--
-- Name: booking_templates_user_name_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX booking_templates_user_name_unique ON public.booking_templates USING btree ("userId", name);

--
-- Name: booking_type_catalog_code; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX booking_type_catalog_code ON public.booking_type_catalog USING btree (code);

--
-- Name: booking_type_catalog_is_active; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX booking_type_catalog_is_active ON public.booking_type_catalog USING btree ("isActive");

--
-- Name: booking_type_catalog_sort_order; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX booking_type_catalog_sort_order ON public.booking_type_catalog USING btree ("sortOrder");

--
-- Name: booking_waitlist_expires_at_claimed_at_cancelled_at; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX booking_waitlist_expires_at_claimed_at_cancelled_at ON public.booking_waitlist USING btree ("expiresAt", "claimedAt", "cancelledAt");

--
-- Name: booking_waitlist_room_id_start_time_position; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX booking_waitlist_room_id_start_time_position ON public.booking_waitlist USING btree ("roomId", "startTime", "position");

--
-- Name: booking_waitlist_user_id_cancelled_at_claimed_at; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX booking_waitlist_user_id_cancelled_at_claimed_at ON public.booking_waitlist USING btree ("userId", "cancelledAt", "claimedAt");

--
-- Name: bookings_recurrence; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX bookings_recurrence ON public.bookings USING btree ("recurrenceId");

--
-- Name: bookings_room_status_time; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX bookings_room_status_time ON public.bookings USING btree ("roomId", status, "startTime", "endTime");

--
-- Name: bookings_status_check; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX bookings_status_check ON public.bookings USING btree (status, "checkedInAt", "autoCancelledAt");

--
-- Name: bookings_status_start; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX bookings_status_start ON public.bookings USING btree (status, "startTime");

--
-- Name: bookings_user_status_end; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX bookings_user_status_end ON public.bookings USING btree ("userId", status, "endTime");

--
-- Name: bot_bindings_channel_external_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX bot_bindings_channel_external_unique ON public.bot_bindings USING btree (channel, "externalId");

--
-- Name: bot_bindings_user_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX bot_bindings_user_id ON public.bot_bindings USING btree ("userId");

--
-- Name: chat_sessions_channel_external_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX chat_sessions_channel_external_unique ON public.chat_sessions USING btree (channel, "externalId");

--
-- Name: chat_sessions_user_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX chat_sessions_user_id ON public.chat_sessions USING btree ("userId");

--
-- Name: contract_types_inst_code_uq; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX contract_types_inst_code_uq ON public.contract_types USING btree ("instituteId", code);

--
-- Name: contract_types_institute_id_is_active; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX contract_types_institute_id_is_active ON public.contract_types USING btree ("instituteId", "isActive");

--
-- Name: instrument_loan_quotas_role_is_active; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX instrument_loan_quotas_role_is_active ON public.instrument_loan_quotas USING btree (role, "isActive");

--
-- Name: instrument_loan_quotas_role_scope_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX instrument_loan_quotas_role_scope_unique ON public.instrument_loan_quotas USING btree (role, "scopeKind", "scopeValue");

--
-- Name: instrument_loan_quotas_scope_kind_scope_value; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX instrument_loan_quotas_scope_kind_scope_value ON public.instrument_loan_quotas USING btree ("scopeKind", "scopeValue");

--
-- Name: instrument_loans_instrument_id_status; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX instrument_loans_instrument_id_status ON public.instrument_loans USING btree ("instrumentId", status);

--
-- Name: instrument_loans_status_to_date; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX instrument_loans_status_to_date ON public.instrument_loans USING btree (status, "toDate");

--
-- Name: instrument_loans_user_id_status; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX instrument_loans_user_id_status ON public.instrument_loans USING btree ("userId", status);

--
-- Name: instruments_family; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX instruments_family ON public.instruments USING btree (family);

--
-- Name: instruments_is_loanable; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX instruments_is_loanable ON public.instruments USING btree ("isLoanable");

--
-- Name: instruments_name; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX instruments_name ON public.instruments USING btree (name);

--
-- Name: integration_configs_inst_provider_uq; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX integration_configs_inst_provider_uq ON public.integration_configs USING btree ("instituteId", provider);

--
-- Name: integration_sync_runs_config_created_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX integration_sync_runs_config_created_idx ON public.integration_sync_runs USING btree ("configId", "createdAt");

--
-- Name: integration_sync_runs_institute_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX integration_sync_runs_institute_id ON public.integration_sync_runs USING btree ("instituteId");

--
-- Name: integration_sync_runs_provider_status_started_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX integration_sync_runs_provider_status_started_idx ON public.integration_sync_runs USING btree (provider, status, "startedAt");

--
-- Name: mail_outbox_priority; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX mail_outbox_priority ON public.mail_outbox USING btree (priority);

--
-- Name: mail_outbox_status_next_attempt_at; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX mail_outbox_status_next_attempt_at ON public.mail_outbox USING btree (status, "nextAttemptAt");

--
-- Name: messaging_settings_channel; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX messaging_settings_channel ON public.messaging_settings USING btree (channel);

--
-- Name: monte_ore_amendments_proposal_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX monte_ore_amendments_proposal_id ON public.monte_ore_amendments USING btree ("proposalId");

--
-- Name: monte_ore_amendments_request_key; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX monte_ore_amendments_request_key ON public.monte_ore_amendments USING btree ("idempotencyKey");

--
-- Name: monte_ore_amendments_requester_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX monte_ore_amendments_requester_id ON public.monte_ore_amendments USING btree ("requesterId");

--
-- Name: monte_ore_amendments_status; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX monte_ore_amendments_status ON public.monte_ore_amendments USING btree (status);

--
-- Name: monte_ore_proposals_academic_year; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX monte_ore_proposals_academic_year ON public.monte_ore_proposals USING btree ("academicYear");

--
-- Name: monte_ore_proposals_source_status; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX monte_ore_proposals_source_status ON public.monte_ore_proposals USING btree (source, status);

--
-- Name: monte_ore_proposals_status; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX monte_ore_proposals_status ON public.monte_ore_proposals USING btree (status);

--
-- Name: monte_ore_proposals_user_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX monte_ore_proposals_user_id ON public.monte_ore_proposals USING btree ("userId");

--
-- Name: monte_ore_proposals_user_year_uq; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX monte_ore_proposals_user_year_uq ON public.monte_ore_proposals USING btree ("userId", "academicYear");

--
-- Name: monte_ore_schedules_proposal_day_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX monte_ore_schedules_proposal_day_idx ON public.monte_ore_schedules USING btree ("proposalId", "dayOfWeek");

--
-- Name: monte_ore_schedules_room_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX monte_ore_schedules_room_id ON public.monte_ore_schedules USING btree ("roomId");

--
-- Name: monte_ore_settings_inst_year_uq; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX monte_ore_settings_inst_year_uq ON public.monte_ore_settings USING btree ("instituteId", "academicYear");

--
-- Name: monte_ore_slots_date; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX monte_ore_slots_date ON public.monte_ore_slots USING btree (date);

--
-- Name: monte_ore_slots_proposal_active_locked_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX monte_ore_slots_proposal_active_locked_idx ON public.monte_ore_slots USING btree ("proposalId", "isActive", "isLocked");

--
-- Name: monte_ore_slots_proposal_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX monte_ore_slots_proposal_id ON public.monte_ore_slots USING btree ("proposalId");

--
-- Name: monte_ore_slots_proposal_id_date; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX monte_ore_slots_proposal_id_date ON public.monte_ore_slots USING btree ("proposalId", date);

--
-- Name: monte_ore_slots_room_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX monte_ore_slots_room_id ON public.monte_ore_slots USING btree ("roomId");

--
-- Name: monte_ore_slots_schedule_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX monte_ore_slots_schedule_id ON public.monte_ore_slots USING btree ("scheduleId");

--
-- Name: monte_ore_suspensions_date_from_date_to; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX monte_ore_suspensions_date_from_date_to ON public.monte_ore_suspensions USING btree ("dateFrom", "dateTo");

--
-- Name: monte_ore_suspensions_inst_year_category; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX monte_ore_suspensions_inst_year_category ON public.monte_ore_suspensions USING btree ("instituteId", "academicYear", category);

--
-- Name: monte_ore_suspensions_institute_id_academic_year; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX monte_ore_suspensions_institute_id_academic_year ON public.monte_ore_suspensions USING btree ("instituteId", "academicYear");

--
-- Name: password_reset_tokens_token_hash; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX password_reset_tokens_token_hash ON public.password_reset_tokens USING btree ("tokenHash");

--
-- Name: password_reset_tokens_user_id_created_at; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX password_reset_tokens_user_id_created_at ON public.password_reset_tokens USING btree ("userId", "createdAt");

--
-- Name: rate_limit_buckets_reset_at; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX rate_limit_buckets_reset_at ON public.rate_limit_buckets USING btree ("resetAt");

--
-- Name: user_consents_user_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX user_consents_user_id ON public.user_consents USING btree ("userId");

--
-- Name: user_consents_user_id_consent_type_created_at; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX user_consents_user_id_consent_type_created_at ON public.user_consents USING btree ("userId", "consentType", "createdAt");

--
-- Name: users_email; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX users_email ON public.users USING btree (email);

--
-- Name: users_external_source_id_uq; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX users_external_source_id_uq ON public.users USING btree ("externalSource", "externalId");

--
-- Name: users_matricola; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX users_matricola ON public.users USING btree (matricola);

--
-- Name: users_role; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX users_role ON public.users USING btree (role);

--
-- Name: users_status; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX users_status ON public.users USING btree (status);

--
-- Name: announcements announcements_createdBy_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.announcements
    ADD CONSTRAINT "announcements_createdBy_fkey" FOREIGN KEY ("createdBy") REFERENCES public.users(id) ON UPDATE CASCADE ON DELETE SET NULL;

--
-- Name: audit_log audit_log_actorId_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.audit_log
    ADD CONSTRAINT "audit_log_actorId_fkey" FOREIGN KEY ("actorId") REFERENCES public.users(id) ON UPDATE CASCADE ON DELETE SET NULL;

--
-- Name: booking_recurrences booking_recurrences_roomId_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.booking_recurrences
    ADD CONSTRAINT "booking_recurrences_roomId_fkey" FOREIGN KEY ("roomId") REFERENCES public.rooms(id) ON UPDATE CASCADE ON DELETE CASCADE;

--
-- Name: booking_recurrences booking_recurrences_userId_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.booking_recurrences
    ADD CONSTRAINT "booking_recurrences_userId_fkey" FOREIGN KEY ("userId") REFERENCES public.users(id) ON UPDATE CASCADE ON DELETE CASCADE;

--
-- Name: booking_rule_exceptions booking_rule_exceptions_roomId_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.booking_rule_exceptions
    ADD CONSTRAINT "booking_rule_exceptions_roomId_fkey" FOREIGN KEY ("roomId") REFERENCES public.rooms(id) ON UPDATE CASCADE ON DELETE CASCADE;

--
-- Name: booking_templates booking_templates_roomId_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.booking_templates
    ADD CONSTRAINT "booking_templates_roomId_fkey" FOREIGN KEY ("roomId") REFERENCES public.rooms(id) ON UPDATE CASCADE ON DELETE CASCADE;

--
-- Name: booking_templates booking_templates_userId_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.booking_templates
    ADD CONSTRAINT "booking_templates_userId_fkey" FOREIGN KEY ("userId") REFERENCES public.users(id) ON UPDATE CASCADE ON DELETE CASCADE;

--
-- Name: booking_waitlist booking_waitlist_roomId_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.booking_waitlist
    ADD CONSTRAINT "booking_waitlist_roomId_fkey" FOREIGN KEY ("roomId") REFERENCES public.rooms(id) ON UPDATE CASCADE ON DELETE CASCADE;

--
-- Name: booking_waitlist booking_waitlist_userId_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.booking_waitlist
    ADD CONSTRAINT "booking_waitlist_userId_fkey" FOREIGN KEY ("userId") REFERENCES public.users(id) ON UPDATE CASCADE ON DELETE CASCADE;

--
-- Name: bookings bookings_recurrenceId_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.bookings
    ADD CONSTRAINT "bookings_recurrenceId_fkey" FOREIGN KEY ("recurrenceId") REFERENCES public.booking_recurrences(id) ON UPDATE CASCADE ON DELETE SET NULL;

--
-- Name: bookings bookings_roomId_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.bookings
    ADD CONSTRAINT "bookings_roomId_fkey" FOREIGN KEY ("roomId") REFERENCES public.rooms(id) ON UPDATE CASCADE ON DELETE CASCADE;

--
-- Name: bookings bookings_userId_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.bookings
    ADD CONSTRAINT "bookings_userId_fkey" FOREIGN KEY ("userId") REFERENCES public.users(id) ON UPDATE CASCADE ON DELETE CASCADE;

--
-- Name: bot_bindings bot_bindings_userId_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.bot_bindings
    ADD CONSTRAINT "bot_bindings_userId_fkey" FOREIGN KEY ("userId") REFERENCES public.users(id) ON UPDATE CASCADE;

--
-- Name: buildings buildings_instituteId_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.buildings
    ADD CONSTRAINT "buildings_instituteId_fkey" FOREIGN KEY ("instituteId") REFERENCES public.institutes(id) ON UPDATE CASCADE ON DELETE CASCADE;

--
-- Name: chat_sessions chat_sessions_userId_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.chat_sessions
    ADD CONSTRAINT "chat_sessions_userId_fkey" FOREIGN KEY ("userId") REFERENCES public.users(id) ON UPDATE CASCADE ON DELETE SET NULL;

--
-- Name: concert_info concert_info_bookingId_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.concert_info
    ADD CONSTRAINT "concert_info_bookingId_fkey" FOREIGN KEY ("bookingId") REFERENCES public.bookings(id) ON UPDATE CASCADE ON DELETE CASCADE;

--
-- Name: contract_types contract_types_instituteId_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.contract_types
    ADD CONSTRAINT "contract_types_instituteId_fkey" FOREIGN KEY ("instituteId") REFERENCES public.institutes(id) ON UPDATE CASCADE ON DELETE CASCADE;

--
-- Name: equipment equipment_roomId_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.equipment
    ADD CONSTRAINT "equipment_roomId_fkey" FOREIGN KEY ("roomId") REFERENCES public.rooms(id) ON UPDATE CASCADE ON DELETE CASCADE;

--
-- Name: instrument_loans instrument_loans_approvedBy_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.instrument_loans
    ADD CONSTRAINT "instrument_loans_approvedBy_fkey" FOREIGN KEY ("approvedBy") REFERENCES public.users(id) ON UPDATE CASCADE ON DELETE SET NULL;

--
-- Name: instrument_loans instrument_loans_instrumentId_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.instrument_loans
    ADD CONSTRAINT "instrument_loans_instrumentId_fkey" FOREIGN KEY ("instrumentId") REFERENCES public.instruments(id) ON UPDATE CASCADE ON DELETE CASCADE;

--
-- Name: instrument_loans instrument_loans_userId_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.instrument_loans
    ADD CONSTRAINT "instrument_loans_userId_fkey" FOREIGN KEY ("userId") REFERENCES public.users(id) ON UPDATE CASCADE ON DELETE CASCADE;

--
-- Name: integration_configs integration_configs_instituteId_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.integration_configs
    ADD CONSTRAINT "integration_configs_instituteId_fkey" FOREIGN KEY ("instituteId") REFERENCES public.institutes(id) ON UPDATE CASCADE ON DELETE CASCADE;

--
-- Name: integration_sync_runs integration_sync_runs_actorId_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.integration_sync_runs
    ADD CONSTRAINT "integration_sync_runs_actorId_fkey" FOREIGN KEY ("actorId") REFERENCES public.users(id) ON UPDATE CASCADE ON DELETE SET NULL;

--
-- Name: integration_sync_runs integration_sync_runs_configId_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.integration_sync_runs
    ADD CONSTRAINT "integration_sync_runs_configId_fkey" FOREIGN KEY ("configId") REFERENCES public.integration_configs(id) ON UPDATE CASCADE ON DELETE SET NULL;

--
-- Name: monte_ore_amendments monte_ore_amendments_proposalId_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.monte_ore_amendments
    ADD CONSTRAINT "monte_ore_amendments_proposalId_fkey" FOREIGN KEY ("proposalId") REFERENCES public.monte_ore_proposals(id) ON UPDATE CASCADE ON DELETE CASCADE;

--
-- Name: monte_ore_amendments monte_ore_amendments_requesterId_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.monte_ore_amendments
    ADD CONSTRAINT "monte_ore_amendments_requesterId_fkey" FOREIGN KEY ("requesterId") REFERENCES public.users(id) ON UPDATE CASCADE ON DELETE CASCADE;

--
-- Name: monte_ore_amendments monte_ore_amendments_slotId_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.monte_ore_amendments
    ADD CONSTRAINT "monte_ore_amendments_slotId_fkey" FOREIGN KEY ("slotId") REFERENCES public.monte_ore_slots(id) ON UPDATE CASCADE ON DELETE SET NULL;

--
-- Name: monte_ore_proposals monte_ore_proposals_approverId_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.monte_ore_proposals
    ADD CONSTRAINT "monte_ore_proposals_approverId_fkey" FOREIGN KEY ("approverId") REFERENCES public.users(id) ON UPDATE CASCADE ON DELETE SET NULL;

--
-- Name: monte_ore_proposals monte_ore_proposals_userId_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.monte_ore_proposals
    ADD CONSTRAINT "monte_ore_proposals_userId_fkey" FOREIGN KEY ("userId") REFERENCES public.users(id) ON UPDATE CASCADE ON DELETE CASCADE;

--
-- Name: monte_ore_schedules monte_ore_schedules_proposalId_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.monte_ore_schedules
    ADD CONSTRAINT "monte_ore_schedules_proposalId_fkey" FOREIGN KEY ("proposalId") REFERENCES public.monte_ore_proposals(id) ON UPDATE CASCADE ON DELETE CASCADE;

--
-- Name: monte_ore_schedules monte_ore_schedules_roomId_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.monte_ore_schedules
    ADD CONSTRAINT "monte_ore_schedules_roomId_fkey" FOREIGN KEY ("roomId") REFERENCES public.rooms(id) ON UPDATE CASCADE ON DELETE SET NULL;

--
-- Name: monte_ore_settings monte_ore_settings_instituteId_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.monte_ore_settings
    ADD CONSTRAINT "monte_ore_settings_instituteId_fkey" FOREIGN KEY ("instituteId") REFERENCES public.institutes(id) ON UPDATE CASCADE ON DELETE CASCADE;

--
-- Name: monte_ore_slots monte_ore_slots_bookingId_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.monte_ore_slots
    ADD CONSTRAINT "monte_ore_slots_bookingId_fkey" FOREIGN KEY ("bookingId") REFERENCES public.bookings(id) ON UPDATE CASCADE ON DELETE SET NULL;

--
-- Name: monte_ore_slots monte_ore_slots_proposalId_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.monte_ore_slots
    ADD CONSTRAINT "monte_ore_slots_proposalId_fkey" FOREIGN KEY ("proposalId") REFERENCES public.monte_ore_proposals(id) ON UPDATE CASCADE ON DELETE CASCADE;

--
-- Name: monte_ore_slots monte_ore_slots_roomId_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.monte_ore_slots
    ADD CONSTRAINT "monte_ore_slots_roomId_fkey" FOREIGN KEY ("roomId") REFERENCES public.rooms(id) ON UPDATE CASCADE ON DELETE SET NULL;

--
-- Name: monte_ore_slots monte_ore_slots_scheduleId_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.monte_ore_slots
    ADD CONSTRAINT "monte_ore_slots_scheduleId_fkey" FOREIGN KEY ("scheduleId") REFERENCES public.monte_ore_schedules(id) ON UPDATE CASCADE ON DELETE CASCADE;

--
-- Name: monte_ore_suspensions monte_ore_suspensions_instituteId_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.monte_ore_suspensions
    ADD CONSTRAINT "monte_ore_suspensions_instituteId_fkey" FOREIGN KEY ("instituteId") REFERENCES public.institutes(id) ON UPDATE CASCADE ON DELETE CASCADE;

--
-- Name: password_reset_tokens password_reset_tokens_userId_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.password_reset_tokens
    ADD CONSTRAINT "password_reset_tokens_userId_fkey" FOREIGN KEY ("userId") REFERENCES public.users(id) ON UPDATE CASCADE ON DELETE CASCADE;

--
-- Name: rooms rooms_buildingId_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.rooms
    ADD CONSTRAINT "rooms_buildingId_fkey" FOREIGN KEY ("buildingId") REFERENCES public.buildings(id) ON UPDATE CASCADE ON DELETE CASCADE;

--
-- Name: user_consents user_consents_userId_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_consents
    ADD CONSTRAINT "user_consents_userId_fkey" FOREIGN KEY ("userId") REFERENCES public.users(id) ON UPDATE CASCADE ON DELETE CASCADE;

--
-- Name: users users_courseId_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.users
    ADD CONSTRAINT "users_courseId_fkey" FOREIGN KEY ("courseId") REFERENCES public.courses(id) ON UPDATE CASCADE ON DELETE SET NULL;

--
--

-- +goose Down
-- Lo schema di base non si smonta: per tornare indietro si ricrea il database.
SELECT 1;
