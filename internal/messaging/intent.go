package messaging

import (
	"context"
	"regexp"
	"strings"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/audit"
)

// Smistamento dei messaggi (services/messaging/intent.js della 1.x).

// helpText è HELP_TEXT della 1.x.
const helpText = "🤖 *Cadenza — Bot*\n\n" +
	"📅 *Vista d'insieme*\n" +
	"• /aule — elenco delle aule prenotabili (nome + codice)\n" +
	"• /agenda [data] — chi prenota cosa nel giorno (default: oggi)\n" +
	"• /oggi · /domani — scorciatoie per /agenda\n" +
	"• /libere [@sede] [data] [ora] — cerca aule libere con filtri opzionali\n\n" +
	"📝 *Prenotazione*\n" +
	"• /book — prenota un'aula (wizard: sede → aula → quando → tipo → conferma)\n" +
	"• /list — le mie prenotazioni future\n" +
	"• /cancel <id> — annulla la prenotazione\n" +
	"• /check <aula>[@sede] <data> — slot liberi del giorno per una specifica aula\n\n" +
	"ℹ️ *Altro*\n" +
	"• /help — questa guida\n\n" +
	"📌 *Esempi*\n" +
	"  `/aule`\n" +
	"  `/agenda`                            (oggi)\n" +
	"  `/agenda venerdì`\n" +
	"  `/libere ven 14-15`                   (libere venerdì 14-15, ovunque)\n" +
	"  `/libere @Storica ven 14-15`          (filtro sede)\n" +
	"  `/libere ven`                          (libere tutto il giorno)\n" +
	"  `/book`                                (wizard guidato)\n" +
	"  `/book <codice> ven 14-15`             (shortcut: aula + quando)\n" +
	"  `/book <codice> ven 14-15 lezione`     (con tipo attività)\n" +
	"  `/check <codice> venerdì`\n" +
	"  `/check <codice>@Storica venerdì`      (disambigua aule omonime)\n" +
	"  `/cancel 142`\n\n" +
	"Per qualsiasi dubbio: contatta la segreteria."

// jsRE compila un'espressione scritta con la sintassi di JavaScript per
// \s, \S e . (che in JavaScript comprendono gli spazi Unicode e non i
// terminatori di riga), con il flag i.
func jsRE(expr string) *regexp.Regexp {
	r := strings.NewReplacer(
		`\s`, `[`+jsSpaceClass+`]`,
		`\S`, `[^`+jsSpaceClass+`]`,
		`.`, `[^\n\r\x{2028}\x{2029}]`,
	)
	return regexp.MustCompile(`(?i)` + r.Replace(expr))
}

var (
	resetRE  = jsRE(`^/?(annulla|reset|cancel-wizard)$`)
	helpRE   = jsRE(`^/?(help|aiuto|guida)\b|^\?\s*$`)
	listRE   = jsRE(`^/?(list|elenco|mie\s+prenotazioni)\b`)
	roomsRE  = jsRE(`^/?(aule|rooms|aula)\b\s*$`)
	agendaRE = jsRE(`^/?agenda(?:\s+(.+))?$`)
	todayRE  = jsRE(`^/?oggi\b\s*$`)
	tomorRE  = jsRE(`^/?domani\b\s*$`)
	cancelRE = jsRE(`^/?cancel\s+(\d+)(?:\s+(.+))?$`)
	freeRE   = jsRE(`^/?(libere|free)\b\s*(.*)$`)
	checkRE  = jsRE(`^/?check\s+(.+)\s+(\S+)\s*$`)
	bookRE   = jsRE(`^/?(book|prenota)\b`)
	bookCut  = jsRE(`^/?(book|prenota)\s*`)
)

// chatUser è l'utente collegato alla chat; nil se non esiste più.
type chatUser struct {
	ID        int64
	FirstName string
}

// handle è handle della 1.x: dato il testo e lo stato della sessione decide
// il comando. user nil (utente cancellato) fa fallire i comandi che lo usano,
// come nella 1.x, dove la pipeline va in errore e non risponde.
func handle(ctx context.Context, text string, user *chatUser, state string, slots Slots, w wizard, c commands) (result, error) {
	cmd := jsTrim(text)
	if cmd == "" {
		return result{}, nil
	}
	if resetRE.MatchString(cmd) {
		return result{Reply: "↩️ Operazione annullata.", Session: resetPatch}, nil
	}
	if isWizardState(state) {
		return w.step(ctx, cmd, state, slots)
	}
	if helpRE.MatchString(cmd) {
		return result{Intent: "help", Reply: helpText}, nil
	}
	if listRE.MatchString(cmd) {
		if user == nil {
			return result{}, errNoUser
		}
		return c.listMy(ctx, user.ID)
	}
	if roomsRE.MatchString(cmd) {
		return c.listRooms(ctx)
	}
	if m := agendaRE.FindStringSubmatch(cmd); m != nil {
		day := jsTrim(m[1])
		if day == "" {
			day = "oggi"
		}
		return c.agenda(ctx, day)
	}
	if todayRE.MatchString(cmd) {
		return c.agenda(ctx, "oggi")
	}
	if tomorRE.MatchString(cmd) {
		return c.agenda(ctx, "domani")
	}
	if m := cancelRE.FindStringSubmatch(cmd); m != nil {
		if user == nil {
			return result{}, errNoUser
		}
		return c.cancelBooking(ctx, user.ID, m[1], m[2])
	}
	if m := freeRE.FindStringSubmatch(cmd); m != nil {
		return c.freeRooms(ctx, m[2])
	}
	if m := checkRE.FindStringSubmatch(cmd); m != nil {
		return c.check(ctx, jsTrim(m[1]), jsTrim(m[2]))
	}
	if bookRE.MatchString(cmd) {
		args := jsTrim(bookCut.ReplaceAllString(cmd, ""))
		return w.start(ctx, args, state)
	}
	return result{Reply: "🤔 Non ho capito. Scrivi *help* o */help* per la guida."}, nil
}

// jsNumberToString è String(numero) di JavaScript.
func jsNumberToString(f float64) string { return audit.NumberToString(f) }
