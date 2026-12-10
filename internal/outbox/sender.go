package outbox

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
)

// SMTPConfig è il server SMTP di un istituto: da mail_settings o, in
// mancanza, dalle variabili SMTP_* (vedi resolveSMTP).
type SMTPConfig struct {
	Host     string
	Port     int
	Secure   bool // TLS implicito (porta 465); false = STARTTLS se il server lo offre
	User     string
	Password string // segreto: mai nei log
	// FromName e FromAddress compongono il mittente "Nome <indirizzo>".
	FromName    string
	FromAddress string
	// ReplyTo è la risposta predefinita (mail_settings.replyTo), usata se la
	// riga non ne ha una.
	ReplyTo string
}

// Message è una mail pronta all'invio: oggetto e HTML sono quelli della riga
// di mail_outbox, già composti da chi l'ha accodata.
type Message struct {
	FromName    string
	FromAddress string
	To          string
	ReplyTo     string // vuoto = nessun Reply-To
	Subject     string
	HTML        string
}

// Sender apre sessioni di invio verso un server SMTP. Il worker usa
// GoMailSender; i test un finto.
type Sender interface {
	// Dial apre una sessione. Un errore di connessione va avvolto in
	// ErrDial, così il worker non ritenta la connessione per ogni riga.
	Dial(ctx context.Context, cfg SMTPConfig) (Session, error)
}

// Session invia più messaggi sulla stessa connessione.
type Session interface {
	// Send invia un messaggio. Un rifiuto del server va restituito come
	// *SMTPError (con il codice di risposta); se la connessione è caduta e
	// non si riapre, l'errore avvolge ErrDial.
	Send(ctx context.Context, m Message) error
	Close() error
}

// ErrDial segnala che il server SMTP non è raggiungibile (connessione,
// TLS, autenticazione): le righe restanti del batch falliscono con lo stesso
// errore, senza ritentare la connessione per ciascuna.
var ErrDial = errors.New("connessione SMTP fallita")

// SMTPError è un rifiuto del server con il codice di risposta SMTP.
type SMTPError struct {
	Code int    // 550, 451, …; 0 se sconosciuto
	Msg  string // testo della risposta o dell'errore
}

func (e *SMTPError) Error() string {
	if e.Msg != "" {
		return e.Msg
	}
	return fmt.Sprintf("SMTP %d", e.Code)
}

// hardBounceCodes è HARD_BOUNCE_CODES di mailOutboxScheduler.js: il
// destinatario è irraggiungibile per sempre. 421/45x (temporanei), 552
// (casella piena, spesso transitorio) e 554 (ambiguo) restano errori
// temporanei.
var hardBounceCodes = map[int]bool{550: true, 551: true, 553: true, 511: true, 521: true}

var leadingCode = regexp.MustCompile(`^\s*(\d{3})\b`)

// smtpCode è extractSmtpCode della 1.x: il codice di un *SMTPError o, in
// mancanza, le tre cifre all'inizio del messaggio; 0 se assente.
func smtpCode(err error) int {
	if err == nil {
		return 0
	}
	var se *SMTPError
	if errors.As(err, &se) && se.Code != 0 {
		return se.Code
	}
	if m := leadingCode.FindStringSubmatch(err.Error()); m != nil {
		n, _ := strconv.Atoi(m[1])
		return n
	}
	return 0
}

// isHardBounce è isHardBounce della 1.x.
func isHardBounce(err error) (code int, ok bool) {
	code = smtpCode(err)
	return code, hardBounceCodes[code]
}
