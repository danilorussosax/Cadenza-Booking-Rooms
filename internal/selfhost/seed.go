package selfhost

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
)

// Dati iniziali di un'installazione nuova: gli stessi di
// backend/seeders/initial.js della 1.x, senza i dati di esempio (edificio,
// aule, catalogo dei corsi AFAM) che ogni conservatorio sostituisce con i
// propri. Ogni riga si crea solo se manca.

type courseLevel struct {
	code, name string
	sortOrder  int
}

var defaultCourseLevels = []courseLevel{
	{"propedeutico", "Propedeutico", 10},
	{"triennio", "Triennio", 20},
	{"biennio", "Biennio", 30},
	{"master", "Master", 40},
	{"altro", "Altro", 99},
}

type bookingRule struct {
	role                                                       string
	maxActive, maxWeek, maxDay, maxDuration, minDuration       int
	maxAdvanceDays, minAdvanceHours, cancellationDeadlineHours int
	allowRecurring, allowNight                                 bool
	start, end                                                 string
}

var defaultBookingRules = []bookingRule{
	{"admin", 999, 168, 24, 1440, 15, 365, 0, 0, true, true, "00:00", "23:59"},
	{"docente", 20, 30, 8, 240, 30, 60, 1, 2, true, false, "07:00", "23:00"},
	{"studente", 5, 12, 4, 120, 30, 14, 2, 4, false, false, "08:00", "22:00"},
}

type bookingType struct {
	code, label, color, icon string
	sortOrder                int
	defaultDuration          *int
	description              string
}

func minutes(n int) *int { return &n }

var defaultBookingTypes = []bookingType{
	{"lezione", "Lezione", "#10b981", "GraduationCap", 0, minutes(60), "Lezione individuale o di classe con docente."},
	{"studio_individuale", "Studio individuale", "#3b82f6", "BookOpen", 1, minutes(60), "Studio autonomo dello studente in aula."},
	{"prova", "Prova", "#f59e0b", "Mic", 2, minutes(90), "Prova di gruppo, ensemble, orchestra o coro."},
	{"concerto", "Concerto", "#a855f7", "Music", 3, minutes(120), "Concerto, saggio o esibizione pubblica."},
	{"altro", "Altro", "#64748b", "Calendar", 4, nil, "Altro impegno non riconducibile alle categorie standard."},
}

type contractType struct {
	code, label, hoursMode  string
	defaultHours            *float64
	requiresIndividualHours bool
	bypassDayDefault        bool
	sortOrder               int
}

func hours(n float64) *float64 { return &n }

var defaultContractTypes = []contractType{
	{"tempo_definito", "Tempo definito", "maximum", hours(162), false, false, 2},
	{"collaborazione", "Collaborazione", "exact", nil, true, false, 3},
	{"titolare", "Titolare di cattedra", "exact", hours(324), false, false, 1},
	{"contratto_orario", "Contratto orario", "minimum", nil, false, true, 2},
	{"supplente", "Supplente", "minimum", nil, false, false, 3},
	{"altro", "Altro", "minimum", nil, false, false, 4},
}

type seedResult struct {
	adminCreated, adminReset bool
}

// seedTenant scrive istituto, dati iniziali e amministratore in una sola
// transazione.
func seedTenant(ctx context.Context, pool *pgxpool.Pool, o SetupOptions) (seedResult, error) {
	var res seedResult
	// L'hash si calcola fuori dalla transazione (bcrypt è lento), e solo se
	// serve: account da creare o da reimpostare.
	var exists bool
	if err := pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM users WHERE email = $1)`, o.Admin.Email).Scan(&exists); err != nil {
		return res, fmt.Errorf("lettura amministratore: %w", err)
	}
	var hash string
	if !exists || o.ResetAdminPassword {
		if o.Admin.Password == "" {
			return res, errors.New("password dell'amministratore mancante (ADMIN_PASSWORD)")
		}
		h, err := auth.HashPassword(o.Admin.Password, o.BcryptCost)
		if err != nil {
			return res, err
		}
		hash = h
	}

	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		// Istituto: solo se il database non ne ha ancora uno (dopo un
		// import della 1.x c'è già quello importato).
		if _, err := tx.Exec(ctx, `INSERT INTO institutes (name, timezone, "createdAt", "updatedAt")
			SELECT $1::varchar, $2::varchar, now(), now()
			WHERE NOT EXISTS (SELECT 1 FROM institutes WHERE "deletedAt" IS NULL)`, o.InstituteName, o.TimeZone); err != nil {
			return fmt.Errorf("istituto: %w", err)
		}
		if o.DefaultData {
			if err := seedDefaults(ctx, tx); err != nil {
				return err
			}
		}
		switch {
		case !exists:
			_, err := tx.Exec(ctx, `INSERT INTO users (email, "passwordHash", "firstName", "lastName", role, status,
					"isActive", "createdAt", "updatedAt")
				VALUES ($1, $2, $3, $4, 'admin', 'approved', true, now(), now())`,
				o.Admin.Email, hash, o.Admin.FirstName, o.Admin.LastName)
			if err != nil {
				return fmt.Errorf("amministratore: %w", err)
			}
			res.adminCreated = true
		case o.ResetAdminPassword:
			// Come il reset della 1.x: nuove credenziali, sessioni invalidate,
			// blocco tolto; l'account torna admin attivo.
			_, err := tx.Exec(ctx, `UPDATE users SET "passwordHash" = $2, "tokenVersion" = "tokenVersion" + 1,
					"failedLoginAttempts" = 0, "lockedUntil" = NULL, role = 'admin', status = 'approved',
					"isActive" = true, "deletedAt" = NULL, "updatedAt" = now()
				WHERE email = $1`, o.Admin.Email, hash)
			if err != nil {
				return fmt.Errorf("amministratore: %w", err)
			}
			res.adminReset = true
		}
		return nil
	})
	if err != nil {
		return res, fmt.Errorf("dati dell'istituto: %w", err)
	}
	return res, nil
}

// seedDefaults carica livelli, regole, tipi di prenotazione e di contratto.
func seedDefaults(ctx context.Context, tx pgx.Tx) error {
	for _, l := range defaultCourseLevels {
		if _, err := tx.Exec(ctx, `INSERT INTO course_levels (code, name, "sortOrder", "createdAt", "updatedAt")
			VALUES ($1, $2, $3, now(), now()) ON CONFLICT (code) DO NOTHING`, l.code, l.name, l.sortOrder); err != nil {
			return fmt.Errorf("livelli dei corsi: %w", err)
		}
	}
	for _, r := range defaultBookingRules {
		if _, err := tx.Exec(ctx, `INSERT INTO booking_rules (role, "maxActiveBookings", "maxHoursPerWeek", "maxHoursPerDay",
				"maxBookingDurationMinutes", "minBookingDurationMinutes", "maxAdvanceDays", "minAdvanceHours",
				"cancellationDeadlineHours", "allowRecurring", "allowNightHours", "allowedStartTime", "allowedEndTime",
				"createdAt", "updatedAt")
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, now(), now())
			ON CONFLICT (role) DO NOTHING`,
			r.role, r.maxActive, r.maxWeek, r.maxDay, r.maxDuration, r.minDuration, r.maxAdvanceDays,
			r.minAdvanceHours, r.cancellationDeadlineHours, r.allowRecurring, r.allowNight, r.start, r.end); err != nil {
			return fmt.Errorf("regole di prenotazione: %w", err)
		}
	}
	for _, b := range defaultBookingTypes {
		if _, err := tx.Exec(ctx, `INSERT INTO booking_type_catalog (code, label, color, icon, "sortOrder",
				"defaultDurationMinutes", description, "isSystem", "isActive", "createdAt", "updatedAt")
			VALUES ($1, $2, $3, $4, $5, $6, $7, true, true, now(), now())
			ON CONFLICT (code) DO NOTHING`,
			b.code, b.label, b.color, b.icon, b.sortOrder, b.defaultDuration, b.description); err != nil {
			return fmt.Errorf("tipi di prenotazione: %w", err)
		}
	}
	for _, c := range defaultContractTypes {
		if _, err := tx.Exec(ctx, `INSERT INTO contract_types ("instituteId", code, label, "hoursMode", "defaultHours",
				"requiresIndividualHours", "bypassDayConstraintDefault", "sortOrder", "isSystem", "isActive",
				"createdAt", "updatedAt")
			SELECT i.id, $1, $2, $3, $4, $5, $6, $7, true, true, now(), now()
			FROM institutes i WHERE i."deletedAt" IS NULL
			ON CONFLICT ("instituteId", code) DO NOTHING`,
			c.code, c.label, c.hoursMode, c.defaultHours, c.requiresIndividualHours, c.bypassDayDefault, c.sortOrder); err != nil {
			return fmt.Errorf("tipi di contratto: %w", err)
		}
	}
	return nil
}
