package main

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
)

// Dati del seed: gli stessi di e2e/fixtures/seed-e2e.js, su cui contano i
// test di contratto (e2e/contract/_client.ts).
const (
	seedPassword = "Password1!"

	// Versioni delle policy: devono coincidere con
	// frontend/src/pages/legal/policyVersions.ts (vedi seed-e2e.js).
	privacyPolicyVersion = "2026-04-29"
	termsVersion         = "2026-04-27"

	room101QRToken = "e2e-room-101-qr-fixed-token-12345"
	instituteName  = "Conservatorio E2E"
	seedTimeZone   = "Europe/Rome"
)

// seedUser è un utente del seed.
type seedUser struct {
	Email, FirstName, LastName string
	Role, Status               string
	Course                     bool   // courseId = corso PIA
	Matricola                  string // "" = NULL
	ContractType               string // "" = NULL
	TwoFA                      bool
	AnnualHoursOverride        *float64
	BypassDayConstraint        bool
	Consents                   bool
}

func ptr[T any](v T) *T { return &v }

// seedUsers è nell'ordine di creazione di seed-e2e.js: su un database vuoto
// gli id coincidono con quelli della 1.x (admin 1, studente 2, …).
var seedUsers = []seedUser{
	{Email: "admin@test.local", FirstName: "Admin", LastName: "E2E", Role: "admin", Status: "approved"},
	{Email: "studente@test.local", FirstName: "Stud", LastName: "Ente", Role: "studente", Status: "approved",
		Course: true, Matricola: "STU001", Consents: true},
	{Email: "docente@test.local", FirstName: "Doc", LastName: "Approved", Role: "docente", Status: "approved",
		Course: true, ContractType: "titolare", Consents: true},
	{Email: "pending@test.local", FirstName: "Doc", LastName: "Pending", Role: "docente", Status: "pending",
		Consents: true},
	{Email: "admin2fa@test.local", FirstName: "Admin", LastName: "2FA", Role: "admin", Status: "approved",
		TwoFA: true},
	{Email: "monte@test.local", FirstName: "Monte", LastName: "Workflow", Role: "docente", Status: "approved",
		Course: true, ContractType: "collaborazione", AnnualHoursOverride: ptr(2.0),
		BypassDayConstraint: true, Consents: true},
}

// seedE2E carica il seed in una sola transazione. È idempotente: ogni riga
// si cerca per chiave naturale (email, codice, qrToken, nome) e si crea solo
// se manca; gli utenti vengono riportati allo stato del seed (password,
// ruolo, 2FA, blocchi), così un secondo bootstrap ripristina i login.
//
// Differenza voluta da seed-e2e.js: la "Sala concerti" ha type
// 'aula_concerti'. Il seed Node usa 'concerto', che SQLite accetta ma che non
// è un valore di enum_rooms_type: su PostgreSQL l'INSERT fallirebbe.
func seedE2E(ctx context.Context, pool *pgxpool.Pool, bcryptCost int, now time.Time) error {
	loc, err := time.LoadLocation(seedTimeZone)
	if err != nil {
		return err
	}
	// Hash calcolati fuori dalla transazione: bcrypt è lento.
	hashes, err := seedHashes(ctx, pool, bcryptCost)
	if err != nil {
		return err
	}
	err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		s := seeder{ctx: ctx, tx: tx}
		courseID := s.course()
		userIDs := map[string]int32{}
		instituteID := int32(0)
		for i, u := range seedUsers {
			// seed-e2e.js crea l'istituto, le impostazioni Monte Ore, le aule
			// e le regole prima dell'utente monte@: stesso ordine qui.
			if u.Email == "monte@test.local" {
				instituteID = s.structure(now, loc)
				s.booking(userIDs["docente@test.local"], now)
				s.contractType(instituteID)
			}
			userIDs[u.Email] = s.user(u, hashes[i], courseID, now)
			if u.Consents {
				s.consents(userIDs[u.Email])
			}
		}
		s.futureMonteOreSettings(instituteID)
		return s.err
	})
	if err != nil {
		return fmt.Errorf("seed: %w", err)
	}
	return nil
}

// seedHashes riusa l'hash esistente se verifica già la password del seed,
// altrimenti ne calcola uno nuovo.
func seedHashes(ctx context.Context, pool *pgxpool.Pool, cost int) ([]string, error) {
	out := make([]string, len(seedUsers))
	for i, u := range seedUsers {
		var current *string
		err := pool.QueryRow(ctx, `SELECT "passwordHash" FROM users WHERE email = $1`, u.Email).Scan(&current)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return nil, fmt.Errorf("seed: lettura utente %s: %w", u.Email, err)
		}
		if current != nil && auth.VerifyPassword(*current, seedPassword) {
			out[i] = *current
			continue
		}
		h, err := auth.HashPassword(seedPassword, cost)
		if err != nil {
			return nil, err
		}
		out[i] = h
	}
	return out, nil
}

// seeder esegue gli statement e ricorda il primo errore.
type seeder struct {
	ctx context.Context
	tx  pgx.Tx
	err error
}

func (s *seeder) exec(sql string, args ...any) {
	if s.err != nil {
		return
	}
	if _, err := s.tx.Exec(s.ctx, sql, args...); err != nil {
		s.err = err
	}
}

func (s *seeder) id(sql string, args ...any) int32 {
	if s.err != nil {
		return 0
	}
	var id int32
	if err := s.tx.QueryRow(s.ctx, sql, args...).Scan(&id); err != nil {
		s.err = err
	}
	return id
}

// course crea il corso Pianoforte.
func (s *seeder) course() int32 {
	s.exec(`INSERT INTO courses (code, name, "isActive", "createdAt", "updatedAt")
		VALUES ('PIA', 'Pianoforte', true, now(), now())
		ON CONFLICT (code) DO NOTHING`)
	return s.id(`SELECT id FROM courses WHERE code = 'PIA'`)
}

// user crea l'utente o lo riporta allo stato del seed. createdAt torna a
// now: il periodo di grazia 2FA dell'admin conta da lì, come su un seed
// nuovo della 1.x.
func (s *seeder) user(u seedUser, hash string, courseID int32, now time.Time) int32 {
	var course *int32
	if u.Course {
		course = &courseID
	}
	var twoFAAt *time.Time
	if u.TwoFA {
		twoFAAt = &now
	}
	return s.id(`INSERT INTO users (email, "passwordHash", "firstName", "lastName", role, status,
			"isActive", "courseId", matricola, "contractType", "twoFaEnabled", "twoFaActivatedAt",
			"monteOreAnnualHoursOverride", "monteOreBypassDayConstraint", "createdAt", "updatedAt")
		VALUES ($1, $2, $3, $4, $5, $6, true, $7, NULLIF($8, ''), NULLIF($9, ''), $10, $11, $12, $13, $14, $14)
		ON CONFLICT (email) DO UPDATE SET
			"passwordHash" = EXCLUDED."passwordHash",
			"firstName" = EXCLUDED."firstName",
			"lastName" = EXCLUDED."lastName",
			role = EXCLUDED.role,
			status = EXCLUDED.status,
			"isActive" = true,
			"courseId" = EXCLUDED."courseId",
			matricola = EXCLUDED.matricola,
			"contractType" = EXCLUDED."contractType",
			"twoFaEnabled" = EXCLUDED."twoFaEnabled",
			"twoFaActivatedAt" = EXCLUDED."twoFaActivatedAt",
			"twoFaChallenge" = NULL,
			"twoFaSecretEncrypted" = NULL,
			"twoFaRecoveryCodes" = NULL,
			"failedLoginAttempts" = 0,
			"lockedUntil" = NULL,
			"monteOreAnnualHoursOverride" = EXCLUDED."monteOreAnnualHoursOverride",
			"monteOreBypassDayConstraint" = EXCLUDED."monteOreBypassDayConstraint",
			"deletedAt" = NULL,
			"createdAt" = EXCLUDED."createdAt",
			"updatedAt" = EXCLUDED."updatedAt"
		RETURNING id`,
		u.Email, hash, u.FirstName, u.LastName, u.Role, u.Status,
		course, u.Matricola, u.ContractType, u.TwoFA, twoFAAt,
		u.AnnualHoursOverride, u.BypassDayConstraint, now)
}

// consents registra privacy e termini correnti (il ConsentGate del frontend
// altrimenti blocca i flussi dei non admin).
func (s *seeder) consents(userID int32) {
	for _, c := range []struct{ typ, version string }{
		{"privacy_policy", privacyPolicyVersion},
		{"terms", termsVersion},
	} {
		s.exec(`INSERT INTO user_consents ("userId", "consentType", granted, "policyVersion", "createdAt", "updatedAt")
			SELECT $1::integer, $2::"enum_user_consents_consentType", true, $3::varchar, now(), now()
			WHERE NOT EXISTS (
				SELECT 1 FROM user_consents
				WHERE "userId" = $1::integer AND "consentType" = $2::"enum_user_consents_consentType"
				  AND "policyVersion" = $3::varchar AND granted)`,
			userID, c.typ, c.version)
	}
}

// academicYear replica academicYearOf della 1.x: da novembre in poi
// "anno/anno+1", altrimenti "anno-1/anno", nel fuso dell'istituto.
func academicYear(t time.Time, loc *time.Location) (string, int) {
	d := t.In(loc)
	start := d.Year() - 1
	if d.Month() >= time.November {
		start = d.Year()
	}
	return fmt.Sprintf("%d/%d", start, start+1), start
}

// structure crea istituto, impostazioni Monte Ore dell'anno corrente,
// edificio, aule, strumento e regole; restituisce l'id dell'istituto.
func (s *seeder) structure(now time.Time, loc *time.Location) int32 {
	instituteID := s.id(`SELECT id FROM institutes WHERE name = $1 AND "deletedAt" IS NULL ORDER BY id LIMIT 1`, instituteName)
	if errors.Is(s.err, pgx.ErrNoRows) {
		s.err = nil
		instituteID = s.id(`INSERT INTO institutes (name, city, "moduleMonteOreEnabled", "createdAt", "updatedAt")
			VALUES ($1, 'Roma', true, now(), now()) RETURNING id`, instituteName)
	}

	year, start := academicYear(now, loc)
	s.exec(`INSERT INTO monte_ore_settings ("instituteId", "academicYear", "academicYearStart", "academicYearEnd",
			"lessonsStartDate", "lessonsEndDate", "submissionWindowStart", "submissionWindowEnd",
			"minRequiredHours", "maxAmendmentsPerYear", "isActiveForTeachers", "createdAt", "updatedAt")
		VALUES ($1, $2, $3::date, $4::date, $3::date, $5::date, $6::date, $4::date, 1, 3, true, now(), now())
		ON CONFLICT ("instituteId", "academicYear") DO NOTHING`,
		instituteID, year,
		fmt.Sprintf("%d-11-01", start), fmt.Sprintf("%d-10-31", start+1),
		fmt.Sprintf("%d-06-30", start+1), fmt.Sprintf("%d-09-01", start))

	buildingID := s.id(`SELECT id FROM buildings WHERE "instituteId" = $1 AND name = 'Edificio A' AND "deletedAt" IS NULL
		ORDER BY id LIMIT 1`, instituteID)
	if errors.Is(s.err, pgx.ErrNoRows) {
		s.err = nil
		buildingID = s.id(`INSERT INTO buildings ("instituteId", name, floors, "createdAt", "updatedAt")
			VALUES ($1, 'Edificio A', '["Piano terra","Primo piano"]'::json, now(), now()) RETURNING id`, instituteID)
	}

	s.exec(`INSERT INTO rooms ("buildingId", name, floor, capacity, type, "isBookable", "requireCheckIn", "qrToken",
			"createdAt", "updatedAt")
		VALUES ($1, 'Aula 101', 'Piano terra', 5, 'studio', true, true, $2, now(), now())
		ON CONFLICT ("qrToken") DO NOTHING`, buildingID, room101QRToken)
	s.exec(`INSERT INTO rooms ("buildingId", name, floor, capacity, type, "isBookable", "requireCheckIn",
			"createdAt", "updatedAt")
		SELECT $1::integer, 'Sala concerti', 'Primo piano', 100, 'aula_concerti', true, false, now(), now()
		WHERE NOT EXISTS (SELECT 1 FROM rooms WHERE "buildingId" = $1::integer AND name = 'Sala concerti')`,
		buildingID)

	s.exec(`INSERT INTO instruments (code, name, family, brand, condition, "isLoanable", "createdAt", "updatedAt")
		VALUES ('VL-001', 'Violino E2E', 'archi', 'Stradivari', 'ottimo', true, now(), now())
		ON CONFLICT (code) DO NOTHING`)

	// Regole permissive, admin compreso (vedi seed-e2e.js).
	for _, role := range []string{"admin", "studente", "docente"} {
		s.exec(`INSERT INTO booking_rules (role, "maxActiveBookings", "maxHoursPerWeek", "maxHoursPerDay",
				"maxBookingDurationMinutes", "minBookingDurationMinutes", "maxAdvanceDays", "minAdvanceHours",
				"cancellationDeadlineHours", "allowRecurring", "allowNightHours", "allowedStartTime",
				"allowedEndTime", "createdAt", "updatedAt")
			VALUES ($1, 50, 100, 12, 480, 15, 90, 0, 0, true, true, '00:00', '23:59', now(), now())
			ON CONFLICT (role) DO NOTHING`, role)
	}
	return instituteID
}

// booking crea la prenotazione del docente in Aula 101 che parte tra 2
// minuti e dura un'ora (checkin-qr.spec). Se il docente ne ha già una che
// copre quella fascia non fa nulla; un conflitto con prenotazioni altrui
// (vincolo EXCLUDE) viene ignorato invece di far fallire il seed.
func (s *seeder) booking(docenteID int32, now time.Time) {
	start := now.Add(2 * time.Minute)
	end := now.Add(62 * time.Minute)
	s.exec(`INSERT INTO bookings ("userId", "roomId", "startTime", "endTime", type, status, "createdAt", "updatedAt")
		SELECT $1::integer, r.id, $2::timestamptz, $3::timestamptz, 'lezione', 'confirmed', now(), now()
		FROM rooms r
		WHERE r."qrToken" = $4
		  AND NOT EXISTS (
			SELECT 1 FROM bookings b
			WHERE b."userId" = $1::integer AND b."roomId" = r.id AND b.status = 'confirmed'
			  AND b."deletedAt" IS NULL AND b."startTime" < $3::timestamptz AND b."endTime" > $2::timestamptz)
		ON CONFLICT DO NOTHING`,
		docenteID, start, end, room101QRToken)
}

// contractType crea il tipo di contratto "collaborazione" dell'istituto.
func (s *seeder) contractType(instituteID int32) {
	s.exec(`INSERT INTO contract_types ("instituteId", code, label, "hoursMode", "requiresIndividualHours",
			"createdAt", "updatedAt")
		VALUES ($1, 'collaborazione', 'Collaborazione', 'exact', true, now(), now())
		ON CONFLICT ("instituteId", code) DO NOTHING`, instituteID)
}

// futureMonteOreSettings crea le impostazioni dell'AA 2027/2028, non ancora
// attive per i docenti (monte-ore-workflow).
func (s *seeder) futureMonteOreSettings(instituteID int32) {
	s.exec(`INSERT INTO monte_ore_settings ("instituteId", "academicYear", "academicYearStart", "academicYearEnd",
			"lessonsStartDate", "lessonsEndDate", "submissionWindowStart", "submissionWindowEnd",
			"maxAmendmentsPerYear", "isActiveForTeachers", "createdAt", "updatedAt")
		VALUES ($1, '2027/2028', '2027-11-01', '2028-10-31', '2027-11-01', '2028-06-30', '2026-01-01',
			'2028-10-31', 3, false, now(), now())
		ON CONFLICT ("instituteId", "academicYear") DO NOTHING`, instituteID)
}
