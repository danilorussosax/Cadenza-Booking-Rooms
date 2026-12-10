package audit

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// ChainLockKey è la chiave dell'advisory lock che serializza le scritture
// della catena in un database d'istituto ("cadenzaA" in ASCII). Ogni
// istituto ha il suo database, quindi il lock non crea contesa fra istituti.
const ChainLockKey int64 = 0x63_61_64_65_6e_7a_61_41

// Entry è una riga da accodare: i campi dell'hash con payload e response già
// redatti e riassunti.
type Entry struct {
	Record
	// TargetRaw sono le cifre dell'id nell'URL quando non stanno in un
	// INTEGER: la 1.x tenterebbe l'INSERT e fallirebbe, qui non si scrive.
	TargetRaw string
}

// ErrOutOfRange: un id non sta in una colonna INTEGER; la riga non si scrive
// (nella 1.x l'INSERT fallisce e la riga va persa allo stesso modo).
var ErrOutOfRange = errors.New("audit: id fuori dall'intervallo di INTEGER")

// txBeginner apre una transazione: *pgxpool.Conn, *pgxpool.Pool, *pgx.Conn e
// pgx.Tx (con un savepoint) lo soddisfano.
type txBeginner interface {
	Begin(ctx context.Context) (pgx.Tx, error)
}

// Append accoda e alla catena di audit_log del database db, in una
// transazione: advisory lock, lettura dell'ultima riga nell'ordine della
// verifica ("createdAt", id), hash, INSERT. createdAt è now al millisecondo
// (come Sequelize), mai prima dell'ultima riga: così l'ordine della verifica
// coincide con quello di scrittura anche con orologi un po' sfasati fra i
// processi. Restituisce id e rowHash della riga scritta.
func Append(ctx context.Context, db tenantdb.DBTX, e Entry, now time.Time) (int32, string, error) {
	params, err := insertParams(e)
	if err != nil {
		return 0, "", err
	}
	b, ok := db.(txBeginner)
	if !ok {
		return 0, "", fmt.Errorf("audit: la connessione %T non apre transazioni", db)
	}
	tx, err := b.Begin(ctx)
	if err != nil {
		return 0, "", fmt.Errorf("audit: inizio transazione: %w", err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()

	q := tenantdb.New(tx)
	if err := q.AuditChainLock(ctx, ChainLockKey); err != nil {
		return 0, "", fmt.Errorf("audit: lock della catena: %w", err)
	}
	createdAt := now.UTC().Truncate(time.Millisecond)
	var prev string
	tail, err := q.AuditChainTail(ctx)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
	case err != nil:
		return 0, "", fmt.Errorf("audit: ultima riga della catena: %w", err)
	default:
		if tail.RowHash != nil {
			prev = *tail.RowHash
		}
		if tail.CreatedAt.After(createdAt) {
			createdAt = tail.CreatedAt
		}
	}
	hash := RowHash(e.Record, prev)
	params.RowHash = &hash
	if prev != "" {
		params.PrevHash = &prev
	}
	params.CreatedAt = createdAt
	id, err := q.AuditInsert(ctx, params)
	if err != nil {
		return 0, "", fmt.Errorf("audit: inserimento: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, "", fmt.Errorf("audit: commit: %w", err)
	}
	return id, hash, nil
}

func insertParams(e Entry) (tenantdb.AuditInsertParams, error) {
	if e.TargetRaw != "" && e.TargetID == nil {
		return tenantdb.AuditInsertParams{}, ErrOutOfRange
	}
	actor, err := int32Ptr(e.ActorID)
	if err != nil {
		return tenantdb.AuditInsertParams{}, err
	}
	target, err := int32Ptr(e.TargetID)
	if err != nil {
		return tenantdb.AuditInsertParams{}, err
	}
	return tenantdb.AuditInsertParams{
		ActorID:    actor,
		Action:     e.Action,
		TargetType: e.TargetType,
		TargetID:   target,
		Path:       e.Path,
		StatusCode: int32(e.StatusCode),
		Payload:    jsonColumn(e.Payload),
		Response:   jsonColumn(e.Response),
		Ip:         e.IP,
		UserAgent:  e.UserAgent,
	}, nil
}

func int32Ptr(p *int64) (*int32, error) {
	if p == nil {
		return nil, nil
	}
	if *p < math.MinInt32 || *p > math.MaxInt32 {
		return nil, ErrOutOfRange
	}
	v := int32(*p)
	return &v, nil
}

// jsonColumn è il testo che Sequelize scrive in una colonna JSON:
// JSON.stringify(valore), NULL per null.
func jsonColumn(v Value) []byte {
	if v.Kind == Null {
		return nil
	}
	return []byte(Stringify(v))
}

// ---------------------------------------------------------------------------
// Verifica della catena (services/auditIntegrity.js)
// ---------------------------------------------------------------------------

// Tipi di anomalia, come la 1.x.
const (
	IssueLegacy       = "legacy"        // riga senza rowHash (prima della catena): informativa
	IssueHashMismatch = "hash_mismatch" // riga modificata dopo l'inserimento
	IssueChainGap     = "chain_gap"     // prevHash non punta alla riga precedente
)

// Messaggi della 1.x.
const (
	msgLegacy       = "Riga pre-migration: nessun rowHash persistito"
	msgHashMismatch = "rowHash ricalcolato non corrisponde — campi modificati dopo l’insert"
	msgChainGap     = "prevHash non punta alla riga precedente — possibile cancellazione/riordino"
)

// Issue è un'anomalia della catena.
type Issue struct {
	Type      string
	ID        int32
	CreatedAt time.Time
	Message   string
	// hash_mismatch
	Expected, Got string
	// chain_gap
	ExpectedPrev, GotPrev *string
}

// Report è l'esito di Verify, come verifyAuditIntegrity.
type Report struct {
	OK             bool
	Scanned        int
	IssuesCount    int
	TamperingCount int
	Issues         []Issue // al massimo MaxReportedIssues
}

// MaxReportedIssues è il tetto delle anomalie restituite (la 1.x: 100).
const MaxReportedIssues = 100

// verifyPage è la dimensione delle pagine lette (PAGE della 1.x).
const verifyPage = 500

// Verify ricalcola la catena di audit_log in ordine ("createdAt", id) come
// verifyAuditIntegrity della 1.x: le righe senza rowHash sono "legacy" e
// azzerano il collegamento; per le altre si ricalcola rowHash e si controlla
// che prevHash sia il rowHash della riga precedente. limit > 0 ferma la
// scansione dopo limit righe.
func Verify(ctx context.Context, db tenantdb.DBTX, limit int) (Report, error) {
	q := tenantdb.New(db)
	var (
		rep          Report
		issues       []Issue
		prevHash     *string
		prevIsLegacy = true
		after        tenantdb.AuditVerifyPageParams
	)
	add := func(i Issue) {
		rep.IssuesCount++
		if i.Type != IssueLegacy {
			rep.TamperingCount++
		}
		if len(issues) < MaxReportedIssues {
			issues = append(issues, i)
		}
	}
	finish := func() Report {
		rep.OK = rep.TamperingCount == 0
		rep.Issues = issues
		if rep.Issues == nil {
			rep.Issues = []Issue{}
		}
		return rep
	}
	for {
		after.Lim = verifyPage
		rows, err := q.AuditVerifyPage(ctx, after)
		if err != nil {
			return Report{}, fmt.Errorf("audit: lettura della catena: %w", err)
		}
		for _, row := range rows {
			rep.Scanned++
			if row.RowHash == nil || *row.RowHash == "" {
				add(Issue{Type: IssueLegacy, ID: row.ID, CreatedAt: row.CreatedAt, Message: msgLegacy})
				prevHash, prevIsLegacy = nil, true
			} else {
				rec, err := recordFromRow(row)
				if err != nil {
					return Report{}, fmt.Errorf("audit: riga %d: %w", row.ID, err)
				}
				prev := ""
				if row.PrevHash != nil {
					prev = *row.PrevHash
				}
				if expected := RowHash(rec, prev); expected != *row.RowHash {
					add(Issue{Type: IssueHashMismatch, ID: row.ID, CreatedAt: row.CreatedAt,
						Expected: expected, Got: *row.RowHash, Message: msgHashMismatch})
				}
				if !prevIsLegacy && !sameHash(row.PrevHash, prevHash) {
					add(Issue{Type: IssueChainGap, ID: row.ID, CreatedAt: row.CreatedAt,
						ExpectedPrev: prevHash, GotPrev: row.PrevHash, Message: msgChainGap})
				}
				prevHash, prevIsLegacy = row.RowHash, false
			}
			if limit > 0 && rep.Scanned >= limit {
				return finish(), nil
			}
		}
		if len(rows) < verifyPage {
			return finish(), nil
		}
		last := rows[len(rows)-1]
		after.AfterCreatedAt = pgtype.Timestamptz{Time: last.CreatedAt, Valid: true}
		after.AfterID = &last.ID
	}
}

// sameHash confronta due prevHash come !== in JavaScript (null ≠ stringa).
func sameHash(a, b *string) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

// recordFromRow ricostruisce i campi dell'hash da una riga letta dal DB, come
// row.toJSON() di Sequelize (le colonne JSON tornano oggetti).
func recordFromRow(row tenantdb.AuditVerifyPageRow) (Record, error) {
	payload, err := parseColumn(row.Payload)
	if err != nil {
		return Record{}, err
	}
	response, err := parseColumn(row.Response)
	if err != nil {
		return Record{}, err
	}
	return Record{
		ActorID:    int64Ptr(row.ActorId),
		Action:     row.Action,
		TargetType: row.TargetType,
		TargetID:   int64Ptr(row.TargetId),
		Path:       row.Path,
		StatusCode: int(row.StatusCode),
		Payload:    payload,
		Response:   response,
		IP:         row.Ip,
		UserAgent:  row.UserAgent,
	}, nil
}

// parseColumn legge una colonna JSON (NULL → null).
func parseColumn(b []byte) (Value, error) {
	if b == nil {
		return jsNull(), nil
	}
	return ParseJSON(b)
}

func int64Ptr(p *int32) *int64 {
	if p == nil {
		return nil
	}
	v := int64(*p)
	return &v
}
