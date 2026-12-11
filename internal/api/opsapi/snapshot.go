package opsapi

import (
	"context"
	"errors"
	"net/http"
	"runtime"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/jsonx"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// Snapshot è la risposta di GET /api/admin/ops/snapshot (buildSnapshot
// della 1.x), con i campi nello stesso ordine.
type Snapshot struct {
	CapturedAt jsonx.Time `json:"capturedAt"`
	VPS        VPS        `json:"vps"`
	Postgres   Postgres   `json:"postgres"`
	MailOutbox any        `json:"mailOutbox"`
	Backups    any        `json:"backups"`
	Schedulers []any      `json:"schedulers"`
}

// VPS è la sezione della macchina (gatherVps della 1.x).
type VPS struct {
	Hostname         string     `json:"hostname"`
	Platform         string     `json:"platform"`
	Arch             string     `json:"arch"`
	CPUCount         int        `json:"cpuCount"`
	LoadAvg          [3]float64 `json:"loadAvg"`
	Memory           Memory     `json:"memory"`
	UptimeSec        int64      `json:"uptimeSec"`
	ProcessUptimeSec int64      `json:"processUptimeSec"`
	NodeVersion      string     `json:"nodeVersion"`
	Disk             *Disk      `json:"disk"`
}

// Memory è la memoria della macchina in byte.
type Memory struct {
	TotalBytes  uint64 `json:"totalBytes"`
	FreeBytes   uint64 `json:"freeBytes"`
	UsedBytes   uint64 `json:"usedBytes"`
	UsedPercent *int64 `json:"usedPercent"`
}

// Disk è il filesystem radice in byte.
type Disk struct {
	TotalBytes  uint64 `json:"totalBytes"`
	UsedBytes   uint64 `json:"usedBytes"`
	AvailBytes  uint64 `json:"availBytes"`
	UsedPercent *int64 `json:"usedPercent"`
}

// Postgres è la sezione del database dell'istituto (gatherPostgres).
type Postgres struct {
	Dialect          string       `json:"dialect"`
	Available        bool         `json:"available"`
	Connections      *Connections `json:"connections,omitempty"`
	ConnectionsError string       `json:"connectionsError,omitempty"`
	DBSizeBytes      *int64       `json:"dbSizeBytes,omitempty"`
	DBSizeError      string       `json:"dbSizeError,omitempty"`
	TopTables        *[]TopTable  `json:"topTables,omitempty"`
	TopTablesError   string       `json:"topTablesError,omitempty"`
}

// Connections sono le connessioni al database dell'istituto per stato.
type Connections struct {
	Total    int32 `json:"total"`
	Active   int32 `json:"active"`
	Idle     int32 `json:"idle"`
	IdleInTx int32 `json:"idle_in_tx"`
}

// TopTable è una delle tabelle più grandi del database dell'istituto.
type TopTable struct {
	Table           string      `json:"table"`
	LiveTuples      int64       `json:"liveTuples"`
	LastAutovacuum  *jsonx.Time `json:"lastAutovacuum"`
	LastAutoanalyze *jsonx.Time `json:"lastAutoanalyze"`
}

// MailOutbox è la coda delle mail dell'istituto (gatherMailOutbox).
type MailOutbox struct {
	Pending             int32       `json:"pending"`
	Sent                int32       `json:"sent"`
	Dead                int32       `json:"dead"`
	Total               int32       `json:"total"`
	OldestPendingAt     *jsonx.Time `json:"oldestPendingAt"`
	OldestPendingAgeSec *int64      `json:"oldestPendingAgeSec"`
}

type sectionError struct {
	Error string `json:"error"`
}

// build compone lo snapshot dell'istituto della richiesta. Come nella 1.x
// ogni sezione è isolata: un errore finisce nella sezione e non fa cadere
// lo snapshot.
func (h *handlers) build(ctx context.Context, r *http.Request) (Snapshot, error) {
	db, err := configkit.DB(r)
	if err != nil {
		return Snapshot{}, err
	}
	now := h.now()
	snap := Snapshot{
		CapturedAt: jsonx.NewTime(now),
		VPS:        h.vps(ctx, now),
		Postgres:   gatherPostgres(ctx, db),
		MailOutbox: gatherMailOutbox(ctx, tenantdb.New(db), now),
		Schedulers: []any{},
	}
	if h.deps.Backups != nil {
		snap.Backups = h.deps.Backups(ctx, db)
	} else {
		snap.Backups = sectionError{Error: msgBackups}
	}
	if h.deps.Schedulers != nil {
		if s := h.deps.Schedulers(ctx, db); s != nil {
			snap.Schedulers = s
		}
	}
	return snap, nil
}

func percent(used, total uint64) *int64 {
	if total == 0 {
		return nil
	}
	v := int64(jsRound(float64(used) / float64(total) * 100))
	return &v
}

func (h *handlers) vps(ctx context.Context, now time.Time) VPS {
	var hs HostStats
	if h.deps.Host != nil {
		hs = h.deps.Host(ctx)
	}
	used := hs.MemTotal - min(hs.MemFree, hs.MemTotal)
	out := VPS{
		Hostname: hs.Hostname,
		Platform: runtime.GOOS,
		Arch:     nodeArch(),
		CPUCount: runtime.NumCPU(),
		LoadAvg:  hs.LoadAvg,
		Memory: Memory{
			TotalBytes: hs.MemTotal, FreeBytes: hs.MemFree, UsedBytes: used,
			UsedPercent: percent(used, hs.MemTotal),
		},
		UptimeSec:        int64(jsRound(hs.UptimeSec)),
		ProcessUptimeSec: int64(jsRound(now.Sub(h.started).Seconds())),
		NodeVersion:      runtime.Version(),
	}
	if d := hs.Disk; d != nil {
		usedDisk := d.Total - min(d.Avail, d.Total)
		out.Disk = &Disk{TotalBytes: d.Total, UsedBytes: usedDisk, AvailBytes: d.Avail, UsedPercent: percent(usedDisk, d.Total)}
	}
	return out
}

func gatherPostgres(ctx context.Context, db tenantdb.DBTX) Postgres {
	out := Postgres{Dialect: "postgres", Available: true}
	var c Connections
	err := db.QueryRow(ctx, `SELECT
	    COUNT(*)::int,
	    (COUNT(*) FILTER (WHERE state = 'active'))::int,
	    (COUNT(*) FILTER (WHERE state = 'idle'))::int,
	    (COUNT(*) FILTER (WHERE state = 'idle in transaction'))::int
	  FROM pg_stat_activity
	  WHERE datname = current_database()`).Scan(&c.Total, &c.Active, &c.Idle, &c.IdleInTx)
	if err != nil {
		out.ConnectionsError = shortMsg(err)
	} else {
		out.Connections = &c
	}

	if size, err := tenantdb.New(db).OpsDatabaseSize(ctx); err != nil {
		out.DBSizeError = shortMsg(err)
	} else {
		out.DBSizeBytes = &size
	}

	if tables, err := topTables(ctx, db); err != nil {
		out.TopTablesError = shortMsg(err)
	} else {
		out.TopTables = &tables
	}
	return out
}

// topTables sono le 5 tabelle con più righe vive del database a cui si è
// collegati (pg_stat_user_tables non vede gli altri database).
func topTables(ctx context.Context, db tenantdb.DBTX) ([]TopTable, error) {
	rows, err := db.Query(ctx, `SELECT relname::text, COALESCE(n_live_tup, 0)::bigint, last_autovacuum, last_autoanalyze
	  FROM pg_stat_user_tables
	  ORDER BY COALESCE(n_live_tup, 0) DESC, relname ASC
	  LIMIT 5`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []TopTable{}
	for rows.Next() {
		var t TopTable
		var vac, an *time.Time
		if err := rows.Scan(&t.Table, &t.LiveTuples, &vac, &an); err != nil {
			return nil, err
		}
		t.LastAutovacuum, t.LastAutoanalyze = jsonx.TimePtr(vac), jsonx.TimePtr(an)
		out = append(out, t)
	}
	return out, rows.Err()
}

func gatherMailOutbox(ctx context.Context, q *tenantdb.Queries, now time.Time) any {
	counts, err := q.OpsMailOutbox(ctx)
	if err != nil {
		return sectionError{Error: shortMsg(err)}
	}
	out := MailOutbox{Pending: counts.Pending, Sent: counts.Sent, Dead: counts.Dead,
		Total: counts.Pending + counts.Sent + counts.Dead}
	oldest, err := q.OpsOldestPendingMail(ctx)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
	case err != nil:
		return sectionError{Error: shortMsg(err)}
	default:
		out.OldestPendingAt = jsonx.TimePtr(&oldest)
		age := int64(jsRound(float64(now.Sub(oldest).Milliseconds()) / 1000))
		out.OldestPendingAgeSec = &age
	}
	return out
}
