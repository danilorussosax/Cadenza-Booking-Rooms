package backup

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// criticalTables sono CRITICAL_TABLES di backupVerifyScheduler.js.
var criticalTables = []string{"users", "bookings", "rooms", "buildings"}

// Check è una verifica con il suo esito.
type Check struct {
	Name   string `json:"name"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail,omitempty"`
}

// Report è l'esito della verifica d'integrità di un backup.
type Report struct {
	OK     bool    `json:"ok"`
	Reason string  `json:"reason,omitempty"`
	File   string  `json:"file,omitempty"`
	Checks []Check `json:"checks"`
}

// VerifyOptions sono le soglie della verifica.
type VerifyOptions struct {
	// MinSQLBytes è la dimensione minima del dump.
	MinSQLBytes int
	// LiveTables è il numero di tabelle del database vivo (-1 = non
	// confrontare); Tolerance la differenza ammessa col dump.
	LiveTables int
	Tolerance  int
}

// VerifyArchive controlla un backup come verify() di backupVerifyScheduler.js
// (dimensione, struttura sicura, manifest, dimensione del dump, tabelle
// critiche, presenza di dati, numero di tabelle allineato col database), con
// in più l'assenza di meta-comandi di psql. Non restituisce errori: ogni
// problema è una verifica fallita.
func VerifyArchive(path string, opt VerifyOptions) Report {
	var r Report
	push := func(name string, ok bool, detail string) { r.Checks = append(r.Checks, Check{name, ok, detail}) }
	fail := func(reason string) Report { r.OK, r.Reason = false, reason; return r }

	info, err := os.Stat(path)
	if err != nil {
		push("latest_backup_exists", false, err.Error())
		return fail("no_backups")
	}
	push("latest_backup_exists", true, info.Name())
	r.File = info.Name()
	if info.Size() <= 1024 {
		push("archive_size_ok", false, fmt.Sprintf("%dB", info.Size()))
		return fail("archive_too_small")
	}
	push("archive_size_ok", true, fmt.Sprintf("%dB", info.Size()))

	staging, err := os.MkdirTemp("", "cadenza-verify-")
	if err != nil {
		push("extract_relevant_entries", false, err.Error())
		return fail("extract_failed")
	}
	defer func() { _ = os.RemoveAll(staging) }()
	ex, err := Extract(path, staging)
	switch {
	case errors.Is(err, ErrUnsafeSymlink), errors.Is(err, ErrUnsafeHardlink), errors.Is(err, ErrUnsafePath):
		push("tarball_safe", false, err.Error())
		return fail("unsafe_tarball")
	case errors.Is(err, ErrUnsafeSQL):
		push("tarball_safe", true, "")
		push("sql_safe", false, err.Error())
		return fail("unsafe_sql")
	case err != nil:
		push("tarball_safe", true, "")
		push("extract_relevant_entries", false, err.Error())
		return fail("extract_failed")
	}
	push("tarball_safe", true, "")
	push("extract_relevant_entries", true, "")
	push("manifest_valid", true, fmt.Sprintf("version=%d", ex.Manifest.Version))

	// File caricati: la parte uploads/ dichiarata dal manifest della 2.0 deve
	// esserci e tornare nel conteggio e nella dimensione. La 1.x scriveva
	// "uploads" in contents anche senza la cartella e non contava i file:
	// lì si riporta solo quello che c'è.
	if m := ex.Manifest.Uploads; m != nil || ex.HasUploads {
		detail := fmt.Sprintf("%d file, %d byte", ex.Uploads.Files, ex.Uploads.Bytes)
		if ex.UploadsSkipped > 0 {
			detail += fmt.Sprintf(", %d voci non ripristinabili", ex.UploadsSkipped)
		}
		switch {
		case m != nil && !ex.HasUploads:
			push("uploads_consistent", false, "uploads/ assente, il manifest la dichiara")
			return fail("uploads_missing")
		case m != nil && *m != ex.Uploads:
			push("uploads_consistent", false, detail+fmt.Sprintf(" vs manifest %d file, %d byte", m.Files, m.Bytes))
			return fail("uploads_mismatch")
		}
		push("uploads_consistent", true, detail)
	}

	if ex.SQLSize < int64(opt.MinSQLBytes) {
		push("sql_size_ok", false, fmt.Sprintf("%dB vs %dB min", ex.SQLSize, opt.MinSQLBytes))
		return fail("sql_too_small")
	}
	push("sql_size_ok", true, fmt.Sprintf("%dB vs %dB min", ex.SQLSize, opt.MinSQLBytes))

	var missing []string
	for _, t := range criticalTables {
		if !ex.SQL.Tables[t] {
			missing = append(missing, t)
		}
	}
	if len(missing) > 0 {
		push("critical_tables_present", false, "mancanti: "+strings.Join(missing, ", "))
		return fail("critical_tables_missing")
	}
	push("critical_tables_present", true, "tutte presenti")

	if !ex.SQL.HasData {
		push("has_data_section", false, "nessun dato")
		return fail("no_data_section")
	}
	push("has_data_section", true, "COPY/INSERT trovati")

	if opt.LiveTables >= 0 {
		diff := ex.SQL.CreateTables - opt.LiveTables
		if diff < 0 {
			diff = -diff
		}
		detail := fmt.Sprintf("dump=%d prod=%d diff=%d (max %d)", ex.SQL.CreateTables, opt.LiveTables, diff, opt.Tolerance)
		if diff > opt.Tolerance {
			push("table_count_aligned", false, detail)
			return fail("schema_drift")
		}
		push("table_count_aligned", true, detail)
	}
	r.OK = true
	return r
}

// Verify controlla il backup file dell'istituto confrontandolo con il suo
// database (db).
func (s *Service) Verify(ctx context.Context, db tenantdb.DBTX, t Tenant, file string) (Report, error) {
	p, _, err := Path(s.Dir(t), file)
	if err != nil {
		return Report{}, err
	}
	n, err := tenantdb.New(db).BkCountTables(ctx)
	if err != nil {
		return Report{}, err
	}
	return VerifyArchive(p, VerifyOptions{
		MinSQLBytes: s.Config.MinSQLBytes, LiveTables: int(n), Tolerance: s.Config.TableTolerance,
	}), nil
}
