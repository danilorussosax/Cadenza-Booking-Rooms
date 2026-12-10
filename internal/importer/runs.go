package importer

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/jsonx"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// Storico degli import (GET /api/admin/integrations/runs e
// /runs/:id/compare-previous di routes/integrations.js della 1.x).

// RunActor è l'include "actor" di un run.
type RunActor struct {
	ID        int32  `json:"id"`
	FirstName string `json:"firstName"`
	LastName  string `json:"lastName"`
	Email     string `json:"email"`
}

// RunJSON è run.toJSON() con l'autore.
type RunJSON struct {
	ID           int32           `json:"id"`
	ConfigID     *int32          `json:"configId"`
	InstituteID  *int32          `json:"instituteId"`
	Provider     string          `json:"provider"`
	ActorID      *int32          `json:"actorId"`
	StartedAt    jsonx.Time      `json:"startedAt"`
	FinishedAt   *jsonx.Time     `json:"finishedAt"`
	TriggeredBy  string          `json:"triggeredBy"`
	Status       string          `json:"status"`
	Fetched      int32           `json:"fetched"`
	Created      int32           `json:"created"`
	Updated      int32           `json:"updated"`
	Skipped      int32           `json:"skipped"`
	Orphaned     int32           `json:"orphaned"`
	Errors       int32           `json:"errors"`
	ErrorPayload json.RawMessage `json:"errorPayload"`
	DiffSnapshot json.RawMessage `json:"diffSnapshot"`
	CreatedAt    jsonx.Time      `json:"createdAt"`
	UpdatedAt    jsonx.Time      `json:"updatedAt"`
	Actor        *RunActor       `json:"actor"`
}

// RunsFilter sono i filtri di GET /runs.
type RunsFilter struct {
	Provider *string
	ConfigID *int32
	Limit    int32
}

// ListRuns restituisce gli ultimi run, dal più recente.
func ListRuns(ctx context.Context, db tenantdb.DBTX, f RunsFilter) ([]RunJSON, error) {
	rows, err := tenantdb.New(db).ImpListRuns(ctx, tenantdb.ImpListRunsParams{
		Provider: f.Provider, ConfigID: f.ConfigID, Lim: f.Limit,
	})
	if err != nil {
		return nil, err
	}
	out := make([]RunJSON, len(rows))
	for i, r := range rows {
		out[i] = runJSON(r.IntegrationSyncRun)
		if r.ActorID != nil {
			out[i].Actor = &RunActor{ID: *r.ActorID, FirstName: deref(r.ActorFirstName),
				LastName: deref(r.ActorLastName), Email: deref(r.ActorEmail)}
		}
	}
	return out, nil
}

func runJSON(r tenantdb.IntegrationSyncRun) RunJSON {
	return RunJSON{
		ID: r.ID, ConfigID: r.ConfigId, InstituteID: r.InstituteId, Provider: r.Provider, ActorID: r.ActorId,
		StartedAt: jsonx.NewTime(r.StartedAt), FinishedAt: jsonx.TimePtr(r.FinishedAt), TriggeredBy: r.TriggeredBy,
		Status: r.Status, Fetched: r.Fetched, Created: r.Created, Updated: r.Updated, Skipped: r.Skipped,
		Orphaned: r.Orphaned, Errors: r.Errors, ErrorPayload: configkit.RawJSON(r.ErrorPayload),
		DiffSnapshot: configkit.RawJSON(r.DiffSnapshot), CreatedAt: jsonx.NewTime(r.CreatedAt),
		UpdatedAt: jsonx.NewTime(r.UpdatedAt),
	}
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// RunSummary è serializeRunSummary.
type RunSummary struct {
	ID               int32       `json:"id"`
	StartedAt        jsonx.Time  `json:"startedAt"`
	FinishedAt       *jsonx.Time `json:"finishedAt"`
	Status           string      `json:"status"`
	CreatedCount     int32       `json:"createdCount"`
	UpdatedCount     int32       `json:"updatedCount"`
	DeactivatedCount int32       `json:"deactivatedCount"`
}

func runSummary(r tenantdb.IntegrationSyncRun) RunSummary {
	return RunSummary{ID: r.ID, StartedAt: jsonx.NewTime(r.StartedAt), FinishedAt: jsonx.TimePtr(r.FinishedAt),
		Status: r.Status, CreatedCount: r.Created, UpdatedCount: r.Updated, DeactivatedCount: r.Orphaned}
}

// RunChanges sono le differenze fra un run e il precedente.
type RunChanges struct {
	Delta struct {
		Create     int32 `json:"create"`
		Update     int32 `json:"update"`
		Deactivate int32 `json:"deactivate"`
	} `json:"delta"`
	NewlyCreatedMatricole     []string `json:"newlyCreatedMatricole"`
	NewlyDeactivatedMatricole []string `json:"newlyDeactivatedMatricole"`
	RepeatUpdatesMatricole    []string `json:"repeatUpdatesMatricole"`
	RecoveredMatricole        []string `json:"recoveredMatricole"`
}

// CompareResponse è la risposta di compare-previous.
type CompareResponse struct {
	Previous    *RunSummary `json:"previous"`
	Current     RunSummary  `json:"current"`
	HasPrevious bool        `json:"hasPrevious"`
	Changes     *RunChanges `json:"changes"`
}

// ErrRunNotFound: nessun run con quell'id.
var ErrRunNotFound = errors.New("run non trovato")

// ComparePrevious confronta il run con il precedente run "success" dello
// stesso provider: matricole davvero nuove, disattivate, aggiornate di
// nuovo e rientrate.
func ComparePrevious(ctx context.Context, db tenantdb.DBTX, id int32) (*CompareResponse, error) {
	q := tenantdb.New(db)
	current, err := q.ImpRunByID(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrRunNotFound
	}
	if err != nil {
		return nil, err
	}
	previous, err := q.ImpPreviousSuccessRun(ctx, tenantdb.ImpPreviousSuccessRunParams{Provider: current.Provider, ID: current.ID})
	if errors.Is(err, pgx.ErrNoRows) {
		return &CompareResponse{Current: runSummary(current)}, nil
	}
	if err != nil {
		return nil, err
	}
	cur, prev := snapshotSections(current.DiffSnapshot), snapshotSections(previous.DiffSnapshot)
	ch := &RunChanges{}
	ch.Delta.Create = current.Created - previous.Created
	ch.Delta.Update = current.Updated - previous.Updated
	ch.Delta.Deactivate = current.Orphaned - previous.Orphaned
	ch.NewlyCreatedMatricole = cur.create.minus(prev.create)
	ch.NewlyDeactivatedMatricole = cur.deactivate.minus(prev.deactivate)
	ch.RepeatUpdatesMatricole = cur.update.intersect(prev.update)
	union := cur.create.union(cur.update)
	ch.RecoveredMatricole = prev.deactivate.intersect(union)
	ps := runSummary(previous)
	return &CompareResponse{Previous: &ps, Current: runSummary(current), HasPrevious: true, Changes: ch}, nil
}

// orderedSet è un Set di JavaScript: ordine d'inserimento.
type orderedSet struct {
	items []string
	has   map[string]bool
}

func newOrderedSet() *orderedSet { return &orderedSet{has: map[string]bool{}} }

func (s *orderedSet) add(v string) {
	if !s.has[v] {
		s.has[v] = true
		s.items = append(s.items, v)
	}
}

func (s *orderedSet) minus(o *orderedSet) []string {
	out := []string{}
	for _, v := range s.items {
		if !o.has[v] {
			out = append(out, v)
		}
	}
	return out
}

func (s *orderedSet) intersect(o *orderedSet) []string {
	out := []string{}
	for _, v := range s.items {
		if o.has[v] {
			out = append(out, v)
		}
	}
	return out
}

func (s *orderedSet) union(o *orderedSet) *orderedSet {
	u := newOrderedSet()
	for _, v := range s.items {
		u.add(v)
	}
	for _, v := range o.items {
		u.add(v)
	}
	return u
}

type sections struct{ create, update, deactivate *orderedSet }

// snapshotSections legge le matricole di toCreate, toUpdate e
// toDeactivate (o toOrphan, la forma storica) dello snapshot.
func snapshotSections(raw []byte) sections {
	var snap map[string]json.RawMessage
	if json.Unmarshal(raw, &snap) != nil {
		snap = nil
	}
	deact, ok := snap["toDeactivate"]
	if !ok || configkit.Nullish(deact) {
		deact = snap["toOrphan"]
	}
	return sections{extractMatricole(snap["toCreate"]), extractMatricole(snap["toUpdate"]), extractMatricole(deact)}
}

// extractMatricole è extractMatricoleSet: per ogni record il primo fra
// matricola, externalId, external.matricola/externalId,
// existing.matricola/externalId che non sia vuoto.
func extractMatricole(raw json.RawMessage) *orderedSet {
	out := newOrderedSet()
	items, ok := configkit.Items(raw)
	if !ok {
		return out
	}
	for _, it := range items {
		var rec map[string]json.RawMessage
		if configkit.KindOf(it) != configkit.KindObject || json.Unmarshal(it, &rec) != nil {
			continue
		}
		nested := func(obj, key string) json.RawMessage {
			var m map[string]json.RawMessage
			if json.Unmarshal(rec[obj], &m) != nil {
				return nil
			}
			return m[key]
		}
		for _, c := range []json.RawMessage{rec["matricola"], rec["externalId"], nested("external", "matricola"),
			nested("external", "externalId"), nested("existing", "matricola"), nested("existing", "externalId")} {
			if configkit.Nullish(c) {
				continue
			}
			if s := configkit.JSTrim(configkit.ToString(c)); s != "" {
				out.add(s)
				break
			}
		}
	}
	return out
}
