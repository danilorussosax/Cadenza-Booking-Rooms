// Package checkin è la politica di check-in e delle prenotazioni "fantasma"
// della 2.0, identica a backend/lib/checkInPolicy.js della 1.x (modulo
// profondo, docs/ARCHITECTURE.md § «Moduli profondi»): unico punto che
// possiede soglie, finestra temporale e cascata aula → edificio. Funzioni
// pure, con l'istante "adesso" sempre passato dal chiamante.
//
// Contiene anche le utilità di rete della restrizione del check-in alla rete
// d'istituto (lib/network.js): IPInCIDRList e NormalizeIP.
package checkin

import "time"

// Soglie predefinite della 1.x (CHECKIN_EARLY_MINUTES e GHOST_GRACE_MINUTES
// di lib/config.js).
const (
	DefaultEarlyMinutes = 5
	DefaultGraceMinutes = 15
)

// candidateLookahead è CANDIDATE_LOOKAHEAD_MS: le prenotazioni proposte per
// il check-in arrivano fino a 24 ore avanti.
const candidateLookahead = 24 * time.Hour

// Thresholds sono le soglie di check-in in minuti.
type Thresholds struct {
	// EarlyMinutes: quanto prima dell'inizio si apre il check-in (0–60).
	EarlyMinutes int
	// GraceMinutes: quanto dopo l'inizio si chiude e scatta l'annullo
	// automatico (1–120).
	GraceMinutes int
}

// Default sono le soglie predefinite della 1.x.
var Default = Thresholds{EarlyMinutes: DefaultEarlyMinutes, GraceMinutes: DefaultGraceMinutes}

// Phase è la fase del check-in rispetto alla finestra (phaseFor).
type Phase string

// Fasi della 1.x.
const (
	TooEarly Phase = "too_early"
	Open     Phase = "open"
	TooLate  Phase = "too_late"
)

// Window è windowFor: il check-in apre EarlyMinutes prima dell'inizio e
// chiude GraceMinutes dopo.
func (t Thresholds) Window(start time.Time) (opensAt, closesAt time.Time) {
	return start.Add(-time.Duration(t.EarlyMinutes) * time.Minute),
		start.Add(time.Duration(t.GraceMinutes) * time.Minute)
}

// PhaseAt è phaseFor: gli estremi della finestra sono compresi. Il confronto
// è al millisecondo, come le Date di JavaScript.
func (t Thresholds) PhaseAt(start, now time.Time) Phase {
	opens, closes := t.Window(start)
	ms := now.UnixMilli()
	switch {
	case ms < opens.UnixMilli():
		return TooEarly
	case ms > closes.UnixMilli():
		return TooLate
	}
	return Open
}

// GhostCutoff è ghostCutoff: una prenotazione con inizio precedente ha la
// finestra di check-in chiusa.
func (t Thresholds) GhostCutoff(now time.Time) time.Time {
	return now.Add(-time.Duration(t.GraceMinutes) * time.Minute)
}

// CandidateRange è candidateRange: l'intervallo degli inizi delle
// prenotazioni proposte per il check-in (da GhostCutoff a 24 ore avanti).
func (t Thresholds) CandidateRange(now time.Time) (from, to time.Time) {
	return t.GhostCutoff(now), now.Add(candidateLookahead)
}

// Required è isCheckInRequired: l'impostazione esplicita dell'aula
// (requireCheckIn true/false) vince; NULL eredita checkInDefault
// dell'edificio; senza edificio il check-in non è richiesto.
func Required(roomRequireCheckIn, buildingCheckInDefault *bool) bool {
	if roomRequireCheckIn != nil {
		return *roomRequireCheckIn
	}
	return buildingCheckInDefault != nil && *buildingCheckInDefault
}

// Booking è ciò che serve a IsGhost di una prenotazione.
type Booking struct {
	Status          string
	Start           time.Time
	CheckedIn       bool
	AutoCancelled   bool
	RoomRequire     *bool // requireCheckIn dell'aula
	BuildingDefault *bool // checkInDefault dell'edificio
}

// IsGhost è isGhost: confermata, mai fatto il check-in, non già annullata
// in automatico, finestra chiusa e aula con check-in richiesto.
func (t Thresholds) IsGhost(b Booking, now time.Time) bool {
	if b.Status != "confirmed" || b.CheckedIn || b.AutoCancelled {
		return false
	}
	if t.PhaseAt(b.Start, now) != TooLate {
		return false
	}
	return Required(b.RoomRequire, b.BuildingDefault)
}
