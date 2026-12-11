package main

// Retention del job "retention" (services/retentionScheduler.js della 1.x):
// contatori del rate limit scaduti e registro di audit oltre
// GDPR_AUDIT_LOG_RETENTION_DAYS, archiviato e firmato prima della
// cancellazione.

import (
	"compress/gzip"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/audit"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// auditChunk è CHUNK di archiveAuditLog: righe lette per blocco.
const auditChunk = 500

// auditRetention archivia e cancella il registro di audit di un istituto.
type auditRetention struct {
	// Dir è la cartella degli archivi; ogni istituto ha la sua
	// sottocartella <Dir>/<id istituto>.
	Dir string
	// Days è GDPR_AUDIT_LOG_RETENTION_DAYS.
	Days int
	// HMACKey firma gli archivi (getAuditArchiveHmacKey della 1.x).
	HMACKey []byte
	Now     func() time.Time
}

// auditArchive è l'esito di un archivio (null nella 1.x se non c'era nulla).
type auditArchive struct {
	Count    int
	Path     string
	HMACPath string
	MaxID    int32
}

// prune è pruneAuditLog della 1.x: cutoff = adesso meno Days giorni nel fuso
// dell'istituto; prima l'archivio firmato, poi la cancellazione delle sole
// righe archiviate. Se l'archivio fallisce non si cancella nulla.
func (a auditRetention) prune(ctx context.Context, db tenantdb.DBTX, tenantID string, loc *time.Location) (removed int64, arch *auditArchive, err error) {
	if loc == nil {
		loc = time.UTC
	}
	now := a.Now()
	cutoff := now.In(loc).AddDate(0, 0, -a.Days).Truncate(time.Millisecond)
	arch, err = a.archive(ctx, db, filepath.Join(a.Dir, tenantID), cutoff, now)
	if err != nil || arch == nil {
		return 0, arch, err
	}
	removed, err = tenantdb.New(db).JobsAuditPrune(ctx, tenantdb.JobsAuditPruneParams{Cutoff: cutoff, MaxID: arch.MaxID})
	return removed, arch, err
}

// sidecar è il file .hmac di archiveAuditLog, campi nello stesso ordine.
type sidecar struct {
	Archive       string  `json:"archive"`
	ArchivedCount int     `json:"archivedCount"`
	ArchiveBytes  int64   `json:"archiveBytes"`
	FromDate      *string `json:"fromDate"`
	ToDate        *string `json:"toDate"`
	Cutoff        string  `json:"cutoff"`
	GeneratedAt   string  `json:"generatedAt"`
	HMACAlgo      string  `json:"hmacAlgo"`
	HMAC          string  `json:"hmac"`
}

// archive è archiveAuditLog della 1.x: le righe con createdAt < cutoff, per
// id, una per riga come JSON.stringify della riga raw di Sequelize, in un
// .jsonl.gz e con il .hmac accanto (HMAC-SHA256 delle righe non compresse).
// nil, nil se non c'è nulla da archiviare.
func (a auditRetention) archive(ctx context.Context, db tenantdb.DBTX, dir string, cutoff, now time.Time) (*auditArchive, error) {
	q := tenantdb.New(db)
	batch, err := q.JobsAuditArchiveBatch(ctx, tenantdb.JobsAuditArchiveBatchParams{Cutoff: cutoff, AfterID: 0, Batch: auditChunk})
	if err != nil || len(batch) == 0 {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, err
	}
	ts := strings.NewReplacer(":", "-", ".", "-").Replace(jsISO(now))
	base := filepath.Join(dir, "audit-"+ts+".jsonl.gz")
	for n := 1; ; n++ {
		if _, err := os.Stat(base); os.IsNotExist(err) {
			break
		}
		base = filepath.Join(dir, fmt.Sprintf("audit-%s-%d.jsonl.gz", ts, n))
	}
	f, err := os.OpenFile(base, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o640)
	if err != nil {
		return nil, err
	}
	ok := false
	defer func() {
		if !ok {
			_ = f.Close()
			_ = os.Remove(base)
		}
	}()
	gz, err := gzip.NewWriterLevel(f, gzip.BestCompression)
	if err != nil {
		return nil, err
	}
	mac := hmac.New(sha256.New, a.HMACKey)
	w := io.MultiWriter(gz, mac)
	res := &auditArchive{Path: base, HMACPath: base + ".hmac"}
	var oldest, newest time.Time
	for len(batch) > 0 {
		for _, row := range batch {
			if _, err := io.WriteString(w, auditLine(row)+"\n"); err != nil {
				return nil, err
			}
			res.Count++
			if oldest.IsZero() || row.CreatedAt.Before(oldest) {
				oldest = row.CreatedAt
			}
			if newest.IsZero() || row.CreatedAt.After(newest) {
				newest = row.CreatedAt
			}
			res.MaxID = row.ID
		}
		if len(batch) < auditChunk {
			break
		}
		if batch, err = q.JobsAuditArchiveBatch(ctx, tenantdb.JobsAuditArchiveBatchParams{
			Cutoff: cutoff, AfterID: res.MaxID, Batch: auditChunk,
		}); err != nil {
			return nil, err
		}
	}
	if err := gz.Close(); err != nil {
		return nil, err
	}
	if err := f.Sync(); err != nil {
		return nil, err
	}
	if err := f.Close(); err != nil {
		return nil, err
	}
	st, err := os.Stat(base)
	if err != nil {
		return nil, err
	}
	sc := sidecar{
		Archive: filepath.Base(base), ArchivedCount: res.Count, ArchiveBytes: st.Size(),
		Cutoff: jsISO(cutoff), GeneratedAt: jsISO(a.Now()), HMACAlgo: "HMAC-SHA256",
		HMAC: hex.EncodeToString(mac.Sum(nil)),
	}
	if !oldest.IsZero() {
		from, to := jsISO(oldest), jsISO(newest)
		sc.FromDate, sc.ToDate = &from, &to
	}
	out, err := json.MarshalIndent(sc, "", "  ")
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(res.HMACPath, out, 0o640); err != nil {
		return nil, err
	}
	ok = true
	return res, nil
}

// auditLine è JSON.stringify della riga AuditLog letta con raw: true: le
// colonne nell'ordine del modello, i JSON come oggetti, le date ISO al
// millisecondo.
func auditLine(r tenantdb.AuditLog) string {
	num := func(p *int32) audit.Value {
		if p == nil {
			return audit.NullValue()
		}
		return audit.NumberValue(float64(*p))
	}
	str := func(p *string) audit.Value {
		if p == nil {
			return audit.NullValue()
		}
		return audit.StringValue(*p)
	}
	js := func(raw []byte) audit.Value {
		if raw == nil {
			return audit.NullValue()
		}
		v, err := audit.ParseJSON(raw)
		if err != nil {
			return audit.StringValue(string(raw))
		}
		return v
	}
	m := func(k string, v audit.Value) audit.Member { return audit.Member{Key: k, Val: v} }
	return audit.Stringify(audit.ObjectValue(
		m("id", audit.NumberValue(float64(r.ID))),
		m("actorId", num(r.ActorId)),
		m("action", audit.StringValue(r.Action)),
		m("targetType", audit.StringValue(r.TargetType)),
		m("targetId", num(r.TargetId)),
		m("path", audit.StringValue(r.Path)),
		m("statusCode", audit.NumberValue(float64(r.StatusCode))),
		m("payload", js(r.Payload)),
		m("response", js(r.Response)),
		m("ip", str(r.Ip)),
		m("userAgent", str(r.UserAgent)),
		m("rowHash", str(r.RowHash)),
		m("prevHash", str(r.PrevHash)),
		m("createdAt", audit.StringValue(jsISO(r.CreatedAt))),
		m("updatedAt", audit.StringValue(jsISO(r.UpdatedAt))),
	))
}

// jsISO è Date.prototype.toISOString: UTC al millisecondo (troncato).
func jsISO(t time.Time) string {
	return t.UTC().Truncate(time.Millisecond).Format("2006-01-02T15:04:05.000Z")
}
