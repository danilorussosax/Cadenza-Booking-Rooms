package messaging

import (
	"context"
	"regexp"
	"strings"
	"time"
)

// Wizard di /book (services/messaging/bookWizard.js della 1.x): macchina a
// stati in cinque passi, con lo stato e gli slot salvati in chat_sessions.
//
//	book_room.building  sede (saltata con una sola sede)
//	book_room.room      aula della sede
//	book_room.when      giorno e fascia oraria
//	book_room.type      tipo di attività (saltato con un solo tipo)
//	book_room.confirm   conferma si/no
//
// "/book <codice> ven 14-15 lezione" precompila gli slot e salta i passi già
// coperti.

// Stati del wizard.
const (
	StateBuilding = "book_room.building"
	StateRoom     = "book_room.room"
	StateWhen     = "book_room.when"
	StateType     = "book_room.type"
	StateConfirm  = "book_room.confirm"
)

func isWizardState(s string) bool {
	switch s {
	case StateBuilding, StateRoom, StateWhen, StateType, StateConfirm:
		return true
	}
	return false
}

// Slots sono gli slot del wizard, con i nomi JSON della 1.x (la colonna
// chat_sessions.slots è condivisa con la 1.x). Un campo vuoto è assente,
// come undefined in JavaScript.
type Slots struct {
	BuildingQuery string `json:"buildingQuery,omitempty"`
	RoomQuery     string `json:"roomQuery,omitempty"`
	DayQuery      string `json:"dayQuery,omitempty"`
	TimeQuery     string `json:"timeQuery,omitempty"`
	TypeQuery     string `json:"typeQuery,omitempty"`
	BuildingID    int64  `json:"buildingId,omitempty"`
	BuildingName  string `json:"buildingName,omitempty"`
	RoomID        int64  `json:"roomId,omitempty"`
	RoomName      string `json:"roomName,omitempty"`
	StartTime     string `json:"startTime,omitempty"`
	EndTime       string `json:"endTime,omitempty"`
	Type          string `json:"type,omitempty"`
	TypeLabel     string `json:"typeLabel,omitempty"`
}

// sessionPatch è il nuovo stato della sessione: State "" e Slots nil sono
// null (RESET della 1.x).
type sessionPatch struct {
	State string
	Slots *Slots
}

var resetPatch = &sessionPatch{}

// result è l'esito di un comando: risposta ("" = nessuna), intent per il
// registro di audit ("" = assente) e nuovo stato della sessione (nil =
// invariato).
type result struct {
	Reply   string
	Intent  string
	Session *sessionPatch
}

// finalizeFunc crea la prenotazione dagli slot confermati.
type finalizeFunc func(ctx context.Context, slots Slots) (result, error)

type wizard struct {
	cat      Catalog
	clock    Clock
	finalize finalizeFunc
}

func withSlots(state string, s Slots) *sessionPatch { return &sessionPatch{State: state, Slots: &s} }

// start è start della 1.x: "/book [aula] [giorno] [ora] [tipo…]".
func (w wizard) start(ctx context.Context, args, state string) (result, error) {
	var s Slots
	if args != "" {
		tokens := splitJSSpaces(args)
		if len(tokens) >= 1 {
			s.RoomQuery = tokens[0]
		}
		if len(tokens) >= 2 {
			s.DayQuery = tokens[1]
		}
		if len(tokens) >= 3 {
			s.TimeQuery = tokens[2]
		}
		if len(tokens) >= 4 {
			s.TypeQuery = strings.Join(tokens[3:], " ")
		}
	}
	return w.advance(ctx, state, s)
}

var (
	confirmYesRE = regexp.MustCompile(`(?i)^(s[iì]|yes|conferma|ok)$`)
	confirmNoRE  = regexp.MustCompile(`(?i)^(no|n|annulla)$`)
)

// step è step della 1.x: la risposta dell'utente nello stato corrente.
func (w wizard) step(ctx context.Context, text, state string, s Slots) (result, error) {
	trimmed := jsTrim(text)
	switch state {
	case StateBuilding:
		s.BuildingQuery = trimmed
	case StateRoom:
		s.RoomQuery = trimmed
	case StateWhen:
		tokens := splitJSSpaces(trimmed)
		if len(tokens) < 2 {
			return result{Reply: "Formato non valido. Esempio: `venerdì 14-15` oppure `2026-04-30 09:00-10:30`."}, nil
		}
		s.DayQuery = tokens[0]
		s.TimeQuery = strings.Join(tokens[1:], " ")
	case StateType:
		s.TypeQuery = trimmed
	case StateConfirm:
		if confirmYesRE.MatchString(trimmed) {
			return w.finalize(ctx, s)
		}
		if confirmNoRE.MatchString(trimmed) {
			return result{Reply: "↩️ Prenotazione annullata.", Session: resetPatch}, nil
		}
		return result{Reply: "Rispondi *si* per confermare oppure *no* per annullare."}, nil
	}
	return w.advance(ctx, state, s)
}

// advance è advance della 1.x: porta il wizard al primo passo incompleto,
// o alla prenotazione.
func (w wizard) advance(ctx context.Context, state string, s Slots) (result, error) {
	// Passo 1: sede.
	if s.BuildingID == 0 {
		buildings, err := w.cat.ActiveBuildings(ctx)
		if err != nil {
			return result{}, err
		}
		switch {
		case len(buildings) == 0:
			return result{Reply: "❌ Nessuna sede configurata. Contatta la segreteria.", Session: resetPatch}, nil
		case len(buildings) == 1:
			s.BuildingID, s.BuildingName = buildings[0].ID, buildings[0].Name
		case s.BuildingQuery != "":
			match := matchBuilding(buildings, s.BuildingQuery)
			if match == nil {
				reply := "❌ Sede \"" + mdSafe(s.BuildingQuery) + "\" non riconosciuta.\n\n" + renderBuildings(buildings)
				s.BuildingQuery = ""
				return result{Reply: reply, Session: withSlots(StateBuilding, s)}, nil
			}
			s.BuildingID, s.BuildingName = match.ID, match.Name
		default:
			return result{
				Reply:   "🏛 *Quale sede?* Scegli scrivendo il numero o il nome:\n\n" + renderBuildings(buildings),
				Session: withSlots(StateBuilding, s),
			}, nil
		}
	}

	// Passo 2: aula della sede scelta.
	if s.RoomID == 0 {
		if s.RoomQuery == "" {
			return result{
				Reply:   "🚪 Quale aula in *" + mdSafe(s.BuildingName) + "*? Scrivi il *codice* o il *nome*.",
				Session: withSlots(StateRoom, s),
			}, nil
		}
		bid := s.BuildingID
		r, err := w.cat.FindRoom(ctx, s.RoomQuery, &bid)
		if err != nil {
			return result{}, err
		}
		if r == nil {
			reply := "❌ Aula \"" + mdSafe(s.RoomQuery) + "\" non trovata in *" + mdSafe(s.BuildingName) + "*. Riprova con un altro nome o codice."
			s.RoomQuery = ""
			return result{Reply: reply, Session: withSlots(StateRoom, s)}, nil
		}
		s.RoomID, s.RoomName = r.ID, r.Name
	}

	// Passo 3: giorno e fascia oraria (ora dell'istituto).
	if s.StartTime == "" || s.EndTime == "" {
		if s.DayQuery == "" || s.TimeQuery == "" {
			return result{
				Reply:   "📅 Quando? Indica *giorno + orario*.\nEs: `venerdì 14-15`, `2026-04-30 09:00-10:30`.",
				Session: withSlots(StateWhen, s),
			}, nil
		}
		day := w.clock.parseDayQuery(s.DayQuery)
		rng, ok := parseTimeRange(s.TimeQuery)
		if day == "" || !ok {
			s.DayQuery, s.TimeQuery = "", ""
			return result{
				Reply:   "❌ Data/ora non riconosciuti. Es: `venerdì 14-15` oppure `2026-04-30 09:00-10:30`.",
				Session: withSlots(StateWhen, s),
			}, nil
		}
		start, end := w.clock.instants(day, rng)
		s.StartTime, s.EndTime = isoMillis(start), isoMillis(end)
	}

	// Passo 4: tipo di attività.
	if s.Type == "" {
		types, err := w.cat.ActiveBookingTypes(ctx)
		if err != nil {
			return result{}, err
		}
		switch {
		case len(types) == 0:
			s.Type, s.TypeLabel = "studio_individuale", "Studio individuale"
		case len(types) == 1:
			s.Type, s.TypeLabel = types[0].Code, types[0].Label
		case s.TypeQuery != "":
			match := matchBookingType(types, s.TypeQuery)
			if match == nil {
				reply := "❌ Tipo \"" + mdSafe(s.TypeQuery) + "\" non riconosciuto.\n\n" + renderBookingTypes(types)
				s.TypeQuery = ""
				return result{Reply: reply, Session: withSlots(StateType, s)}, nil
			}
			s.Type, s.TypeLabel = match.Code, match.Label
		default:
			return result{
				Reply:   "🎯 *Tipo di attività?* Scegli scrivendo il numero o il nome:\n\n" + renderBookingTypes(types),
				Session: withSlots(StateType, s),
			}, nil
		}
	}

	// Passo 5: conferma.
	if state != StateConfirm {
		return result{
			Reply: "✅ *Confermi la prenotazione?*\n\n" +
				"• 🏛 *Sede:* " + mdSafe(s.BuildingName) + "\n" +
				"• 🚪 *Aula:* " + mdSafe(s.RoomName) + "\n" +
				"• 📅 *Quando:* " + w.clock.slotLabel(s.StartTime, s.EndTime) + "\n" +
				"• 🎯 *Tipo:* " + mdSafe(s.TypeLabel) + "\n\n" +
				"Rispondi *si* o *no*.",
			Session: withSlots(StateConfirm, s),
		}, nil
	}
	return w.finalize(ctx, s)
}

// slotLabel è formatSlot sugli istanti ISO salvati negli slot.
func (c Clock) slotLabel(start, end string) string {
	return c.formatSlot(parseISO(start), parseISO(end))
}

func parseISO(s string) time.Time {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return time.Time{}
	}
	return t
}
