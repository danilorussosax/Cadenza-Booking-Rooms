package messaging

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"golang.org/x/crypto/bcrypt"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/audit"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/authstore"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/booking/lifecycle"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// Conn è la connessione al database dell'istituto su cui il bot lavora:
// query, transazioni semplici (audit) e SERIALIZABLE (prenotazioni). Deve
// essere una sola connessione (*pgxpool.Conn, quella della richiesta), non
// un pool: il lock della chat è un advisory lock di sessione.
type Conn interface {
	tenantdb.DBTX
	Begin(ctx context.Context) (pgx.Tx, error)
	BeginTx(ctx context.Context, opts pgx.TxOptions) (pgx.Tx, error)
}

// Bookings è il ciclo di vita delle prenotazioni usato dal bot: lo
// soddisfa *lifecycle.Service, così regole, quote, approvazioni, mail e lista
// d'attesa sono quelle di POST e DELETE /api/bookings.
type Bookings interface {
	Book(ctx context.Context, db lifecycle.TxBeginner, in lifecycle.BookInput) (tenantdb.Booking, error)
	Cancel(ctx context.Context, db lifecycle.TxBeginner, in lifecycle.CancelInput) (lifecycle.CancelResult, error)
}

// BotConfig configura il Bot. Gli zeri valgono i default della 1.x.
type BotConfig struct {
	// Bookings è obbligatorio.
	Bookings Bookings
	// RateLimit sono i limiti per chat (MESSAGING_RATE_*).
	RateLimit RateLimitConfig
	// SessionTTL è la scadenza del wizard (MESSAGING_SESSION_TTL_MIN, 15 min).
	SessionTTL time.Duration
	// OTPScanCap è il massimo di sfide di collegamento esaminate
	// (MESSAGING_OTP_SCAN_CAP, 100).
	OTPScanCap int
	// LockAttempts e LockRetry regolano l'attesa del lock della chat su
	// PostgreSQL (100 tentativi ogni 50 ms nella 1.x).
	LockAttempts int
	LockRetry    time.Duration
	// Now è l'orologio; nil → time.Now.
	Now func() time.Time
	// Logger; nil → slog.Default().
	Logger *slog.Logger
}

// Bot è il bot conversazionale (services/messaging/index.js della 1.x):
// collegamento della chat con il codice OTP, limiti per chat, audit dei
// messaggi, comandi e wizard. È sicuro per l'uso concorrente.
type Bot struct {
	bookings     Bookings
	ttl          time.Duration
	otpCap       int
	lockAttempts int
	lockRetry    time.Duration
	now          func() time.Time
	log          *slog.Logger
	limiter      *rateLimiter
	locks        keyedMutex
}

// NewBot crea il bot.
func NewBot(cfg BotConfig) (*Bot, error) {
	if cfg.Bookings == nil {
		return nil, errors.New("messaging: Bookings obbligatorio")
	}
	b := &Bot{
		bookings: cfg.Bookings, ttl: cfg.SessionTTL, otpCap: cfg.OTPScanCap,
		lockAttempts: cfg.LockAttempts, lockRetry: cfg.LockRetry, now: cfg.Now, log: cfg.Logger,
	}
	if b.ttl <= 0 {
		b.ttl = 15 * time.Minute
	}
	if b.otpCap <= 0 {
		b.otpCap = 100
	}
	if b.lockAttempts <= 0 {
		b.lockAttempts = 100
	}
	if b.lockRetry <= 0 {
		b.lockRetry = 50 * time.Millisecond
	}
	if b.now == nil {
		b.now = time.Now
	}
	if b.log == nil {
		b.log = slog.Default()
	}
	b.limiter = newRateLimiter(cfg.RateLimit, b.now)
	return b, nil
}

// clock è l'istante corrente al millisecondo, come le Date della 1.x.
func (b *Bot) clock() time.Time { return b.now().UTC().Truncate(time.Millisecond) }

func rateKey(tenant, channel, externalID string) string {
	return tenant + "|" + channel + ":" + externalID
}

// ResetRateLimit dimentica i contatori di una chat (revoca del collegamento).
func (b *Bot) ResetRateLimit(tenant, channel, externalID string) {
	b.limiter.reset(rateKey(tenant, channel, externalID))
}

// Messaggi del bot fuori dai comandi.
const (
	msgBusy     = "Richiesta precedente ancora in corso. Riprova tra qualche istante."
	msgNotBound = "Numero non riconosciuto. Per usare questo bot devi avere un account su Cadenza con il tuo numero registrato. Contatta la segreteria per assistenza.\n\nSe sei già registrato: Cadenza → Profilo → Bot messaging → Genera codice → invialo qui (bind XXXXXX)."
	msgBadOTP   = "Codice non valido o scaduto. Genera un nuovo codice da Cadenza → Profilo → Bot messaging."
)

// errNoUser: l'utente collegato non esiste più.
var errNoUser = errors.New("messaging: utente del collegamento non trovato")

// Request è un messaggio da elaborare per un istituto.
type Request struct {
	// Tenant identifica l'istituto (chiave dei limiti e dei lock in memoria).
	Tenant string
	// Loc è il fuso dell'istituto.
	Loc *time.Location
	Incoming
}

// Handle elabora un messaggio ricevuto e restituisce la risposta da mandare
// ("" = nessuna), come handleIncoming della 1.x. I messaggi della stessa
// chat sono elaborati uno alla volta: nel processo con un mutex, fra i
// processi con un advisory lock di sessione su PostgreSQL (la stessa chiave
// della 1.x, così le due versioni si escludono a vicenda). Gli errori
// interni sono registrati e non producono risposta.
func (b *Bot) Handle(ctx context.Context, db Conn, req Request) string {
	if req.Text == "" {
		return ""
	}
	unlock := b.locks.lock(rateKey(req.Tenant, req.Channel, req.ExternalID))
	defer unlock()

	key := "cadenza-chat:" + req.Channel + ":" + req.ExternalID
	locked := false
	for attempt := 0; attempt < b.lockAttempts; attempt++ {
		if err := db.QueryRow(ctx, "SELECT pg_try_advisory_lock(hashtext($1))", key).Scan(&locked); err != nil {
			b.log.ErrorContext(ctx, "messaging: lock della chat", "canale", req.Channel, "err", err)
			return ""
		}
		if locked {
			break
		}
		t := time.NewTimer(b.lockRetry)
		select {
		case <-ctx.Done():
			t.Stop()
			return ""
		case <-t.C:
		}
	}
	if !locked {
		return msgBusy
	}
	defer func() {
		if _, err := db.Exec(context.WithoutCancel(ctx), "SELECT pg_advisory_unlock(hashtext($1))", key); err != nil {
			b.log.ErrorContext(ctx, "messaging: rilascio del lock della chat", "err", err)
		}
	}()
	reply, err := b.handleLocked(ctx, db, req)
	if err != nil {
		b.log.ErrorContext(ctx, "messaging: elaborazione del messaggio", "canale", req.Channel, "err", err)
		return ""
	}
	return reply
}

// audit registra un messaggio in entrata o in uscita nella catena di
// audit_log, come auditChatMessage della 1.x. Un errore non ferma il bot.
func (b *Bot) audit(ctx context.Context, db Conn, channel string, out bool, actor *int64, payload audit.Value) {
	action, dir := "POST", "in"
	if out {
		action, dir = "PUT", "out"
	}
	ua := "bot/" + channel
	_, _, err := audit.Append(ctx, db, audit.Entry{Record: audit.Record{
		ActorID: actor, Action: action, TargetType: "ChatMessage",
		Path: "/api/messaging/" + channel + "/" + dir, StatusCode: 200,
		Payload: payload, UserAgent: &ua,
	}}, b.clock())
	if err != nil {
		b.log.ErrorContext(ctx, "messaging: audit del messaggio", "err", err)
	}
}

func textPayload(text string, extra ...string) audit.Value {
	members := []audit.Member{{Key: "text", Val: audit.StringValue(text)}}
	for i := 0; i+1 < len(extra); i += 2 {
		if extra[i+1] != "" {
			members = append(members, audit.Member{Key: extra[i], Val: audit.StringValue(extra[i+1])})
		}
	}
	return audit.ObjectValue(members...)
}

func (b *Bot) handleLocked(ctx context.Context, db Conn, req Request) (string, error) {
	channel, externalID := req.Channel, req.ExternalID
	// bot_bindings e chat_sessions hanno externalId VARCHAR(190).
	if n := utf16Len(externalID); n == 0 || n > 190 {
		b.log.WarnContext(ctx, "messaging: externalId non valido, messaggio scartato", "canale", channel, "lunghezza", n)
		return "", nil
	}
	if ok, msg := b.limiter.check(rateKey(req.Tenant, channel, externalID)); !ok {
		return msg, nil
	}
	b.audit(ctx, db, channel, false, nil, textPayload(req.Text))

	q := tenantdb.New(db)
	binding, err := q.MessagingBindingByChat(ctx, tenantdb.MessagingBindingByChatParams{Channel: channel, ExternalId: externalID})
	if errors.Is(err, pgx.ErrNoRows) {
		return b.bind(ctx, db, q, req)
	}
	if err != nil {
		return "", err
	}
	now := b.clock()
	if err := q.MessagingTouchBinding(ctx, tenantdb.MessagingTouchBindingParams{Now: now, ID: binding.ID}); err != nil {
		b.log.WarnContext(ctx, "messaging: aggiornamento di lastSeenAt", "err", err)
	}
	session, err := loadSession(ctx, q, channel, externalID, binding.UserId, now)
	if err != nil {
		return "", err
	}
	var user *chatUser
	if u, err := q.GetUserByID(ctx, binding.UserId); err == nil {
		user = &chatUser{ID: int64(u.ID), FirstName: u.FirstName}
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return "", err
	}

	clock := Clock{Loc: req.Loc, Now: b.clock}
	cat := dbCatalog{q: q}
	w := wizard{cat: cat, clock: clock, finalize: b.finalizer(db, clock, session.userID)}
	c := commands{q: q, cat: cat, clock: clock, cancel: b.canceller(db)}
	res, err := handle(ctx, req.Text, user, session.state, session.currentSlots(), w, c)
	if err != nil {
		return "", err
	}
	if res.Session != nil {
		if err := session.persist(ctx, q, res.Session, b.ttl, b.clock()); err != nil {
			return "", err
		}
	}
	if res.Reply != "" {
		actor := int64(binding.UserId)
		b.audit(ctx, db, channel, true, &actor, textPayload(res.Reply, "intent", res.Intent))
	}
	return res.Reply, nil
}

// bindOTPRE è parseBindingOtp della 1.x: "bind XXXXXX" o "/bind XXXXXX".
var bindOTPRE = jsRE(`^/?bind\s+([A-Za-z0-9]{6,16})\s*$`)

// bind gestisce una chat non collegata: l'unico comando ammesso è il codice
// generato dal profilo (POST /api/users/me/bot-bindings/init).
func (b *Bot) bind(ctx context.Context, db Conn, q *tenantdb.Queries, req Request) (string, error) {
	m := bindOTPRE.FindStringSubmatch(jsTrim(req.Text))
	if m == nil {
		b.audit(ctx, db, req.Channel, true, nil, textPayload(msgNotBound, "reason", "not_bound"))
		return msgNotBound, nil
	}
	userID, ok, err := b.consumeOTP(ctx, q, strings.ToUpper(m[1]))
	if err != nil {
		return "", err
	}
	if !ok {
		b.audit(ctx, db, req.Channel, true, nil, textPayload(msgBadOTP, "reason", "bad_otp"))
		return msgBadOTP, nil
	}
	now := b.clock()
	binding, err := q.MessagingBindingInsert(ctx, tenantdb.MessagingBindingInsertParams{
		Channel: req.Channel, ExternalID: req.ExternalID, UserID: userID, Now: now,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		// Collegamento creato nel frattempo: si riallinea al nuovo utente.
		binding, err = q.MessagingBindingByChat(ctx, tenantdb.MessagingBindingByChatParams{Channel: req.Channel, ExternalId: req.ExternalID})
		if err == nil && binding.UserId != userID {
			err = q.MessagingBindingRebind(ctx, tenantdb.MessagingBindingRebindParams{UserID: userID, Now: now, ID: binding.ID})
		}
	}
	if err != nil {
		return "", err
	}
	name := ""
	if u, err := q.GetUserByID(ctx, userID); err == nil {
		name = mdSafe(u.FirstName)
	}
	reply := "✅ Collegamento completato! Ciao " + name + ".\n\nComandi disponibili:\n• /book — prenota un'aula\n• /list — le mie prenotazioni\n• /cancel — annulla\n• /help — guida completa"
	actor := int64(userID)
	b.audit(ctx, db, req.Channel, true, &actor, textPayload(reply, "reason", "bound"))
	return reply, nil
}

// consumeOTP è consumeBindingOtp della 1.x: cerca fra le sfide non scadute
// quella che corrisponde al codice e la consuma. Il consumo è condizionato
// alla sfida verificata, quindi un codice vale per una sola chat anche con
// messaggi concorrenti.
func (b *Bot) consumeOTP(ctx context.Context, q *tenantdb.Queries, otp string) (int32, bool, error) {
	rows, err := q.MessagingChallengeCandidates(ctx, int32(b.otpCap))
	if err != nil {
		return 0, false, err
	}
	now := b.now()
	for _, r := range rows {
		v, err := audit.ParseJSON(r.BotBindingChallenge)
		if err != nil {
			continue
		}
		exp, hash := get(v, "expiresAt"), get(v, "tokenHash")
		if !truthy(exp) || hash.Kind != audit.String {
			continue
		}
		t, err := time.Parse(time.RFC3339Nano, jsString(exp))
		if err != nil || t.Before(now) {
			continue
		}
		if bcrypt.CompareHashAndPassword([]byte(hash.Str), []byte(otp)) != nil {
			continue
		}
		n, err := q.MessagingConsumeChallenge(ctx, tenantdb.MessagingConsumeChallengeParams{Now: b.clock(), ID: r.ID, TokenHash: hash.Str})
		if err != nil {
			return 0, false, err
		}
		if n == 1 {
			return r.ID, true, nil
		}
	}
	return 0, false, nil
}

// Errori del controllo nella transazione della prenotazione (before della
// 1.x): il testo finisce nella risposta.
var (
	errAccountUnavailable = errors.New("Account non disponibile")
	errRoomUnavailable    = errors.New("Aula non disponibile")
)

// checkedBeginner apre le transazioni del ciclo di vita e vi esegue subito
// check: è il "before" della 1.x, che ricarica utente e aula dentro la
// transazione della prenotazione (a ogni tentativo).
type checkedBeginner struct {
	db    lifecycle.TxBeginner
	check func(ctx context.Context, tx pgx.Tx) error
}

func (c checkedBeginner) BeginTx(ctx context.Context, opts pgx.TxOptions) (pgx.Tx, error) {
	tx, err := c.db.BeginTx(ctx, opts)
	if err != nil {
		return nil, err
	}
	if err := c.check(ctx, tx); err != nil {
		_ = tx.Rollback(context.WithoutCancel(ctx))
		return nil, err
	}
	return tx, nil
}

// finalizer è finalizeBook della 1.x: prenota con le regole dell'utente
// della sessione, senza mail di conferma (risponde in chat) ma con l'avviso
// agli admin se la richiesta va approvata.
func (b *Bot) finalizer(db Conn, clock Clock, sessionUser *int32) finalizeFunc {
	return func(ctx context.Context, s Slots) (result, error) {
		reset := func(reply string) (result, error) { return result{Reply: reply, Session: resetPatch}, nil }
		if sessionUser == nil {
			return reset("❌ Utente non trovato.")
		}
		q := tenantdb.New(db)
		u, err := q.GetUserByID(ctx, *sessionUser)
		if errors.Is(err, pgx.ErrNoRows) {
			return reset("❌ Utente non trovato.")
		}
		if err != nil {
			return result{}, err
		}
		actor := authstore.ToAuthUser(u)
		check := func(ctx context.Context, tx pgx.Tx) error {
			tq := tenantdb.New(tx)
			fresh, err := tq.GetUserByID(ctx, u.ID)
			if errors.Is(err, pgx.ErrNoRows) {
				return errAccountUnavailable
			}
			if err != nil {
				return err
			}
			fu := authstore.ToAuthUser(fresh)
			if !fu.IsActive || (!fu.IsAdmin() && fu.Status != auth.StatusApproved) {
				return errAccountUnavailable
			}
			r, err := tq.MessagingRoomForBooking(ctx, int32(s.RoomID))
			if errors.Is(err, pgx.ErrNoRows) {
				return errRoomUnavailable
			}
			if err != nil {
				return err
			}
			if r.IsBookable == nil || !*r.IsBookable || !r.HasBuilding {
				return errRoomUnavailable
			}
			return nil
		}
		typ := s.Type
		if typ == "" {
			typ = "studio_individuale"
		}
		purpose := "Prenotazione via bot"
		bk, err := b.bookings.Book(ctx, checkedBeginner{db: db, check: check}, lifecycle.BookInput{
			Actor: actor, RoomID: s.RoomID, Start: parseISO(s.StartTime), End: parseISO(s.EndTime),
			Type: typ, Purpose: &purpose, SilenceOwner: true,
		})
		if err != nil {
			var le *lifecycle.Error
			var detail string
			switch {
			case errors.As(err, &le) && len(le.Issues) > 0:
				detail = strings.Join(le.Issues, "; ")
			case errors.As(err, &le):
				detail = le.Message
			case errors.Is(err, errAccountUnavailable), errors.Is(err, errRoomUnavailable):
				detail = err.Error()
			default:
				return result{}, fmt.Errorf("prenotazione dal bot: %w", err)
			}
			return reset("❌ Prenotazione non valida: " + mdSafe(detail) + ".")
		}
		label := s.TypeLabel
		if label == "" {
			label = s.Type
		}
		summary := "• 🏛 " + mdSafe(s.BuildingName) + "\n" +
			"• 🚪 *" + mdSafe(s.RoomName) + "*\n" +
			"• 📅 " + clock.slotLabel(s.StartTime, s.EndTime) + "\n" +
			"• 🎯 " + mdSafe(label)
		id := fmt.Sprint(bk.ID)
		reply := "✅ Prenotazione confermata (#" + id + ")!\n\n" + summary
		if bk.Status != nil && *bk.Status == tenantdb.EnumBookingsStatusPendingApproval {
			reply = "⏳ Richiesta inviata (#" + id + "). La direzione approva entro 24h, riceverai un messaggio.\n\n" + summary
		}
		return result{Reply: reply, Intent: "book_room", Session: resetPatch}, nil
	}
}

// canceller annulla dal bot (handleCancel della 1.x): annullo condizionato
// allo stato, senza mail all'utente, con la promozione della lista d'attesa.
func (b *Bot) canceller(db Conn) cancelFunc {
	return func(ctx context.Context, id int64, reason string) (bool, error) {
		res, err := b.bookings.Cancel(ctx, db, lifecycle.CancelInput{
			BookingID:      id,
			Reason:         &reason,
			ExpectStatuses: []string{lifecycle.StatusConfirmed, lifecycle.StatusPendingApproval},
		})
		if err != nil {
			var le *lifecycle.Error
			if errors.As(err, &le) && le.Status == 404 {
				return false, nil
			}
			return false, err
		}
		return res.Cancelled, nil
	}
}
