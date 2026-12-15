package auth

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Ruoli e stati di approvazione della 1.x (models/User.js).
const (
	RoleAdmin    = "admin"
	RoleDocente  = "docente"
	RoleStudente = "studente"

	StatusPending  = "pending"
	StatusApproved = "approved"
	StatusRejected = "rejected"
)

// Messaggi e codici d'errore: testi identici a backend/middleware/auth.js.
const (
	msgTokenMissing     = "Token mancante"
	msgTokenInvalid     = "Token non valido o scaduto"
	msgUserInvalid      = "Utente non valido o disabilitato"
	msgTokenRevoked     = "Sessione invalidata, effettua nuovamente il login"
	msgNotAuthenticated = "Non autenticato"
	msgForbiddenRole    = "Accesso negato: permessi insufficienti"
	msgAccountRejected  = "Il tuo account è stato rifiutato dall'amministratore"
	msgAccountPending   = "Account in attesa di approvazione"
	msgNeedMatricola    = "Profilo incompleto: imposta la matricola prima di proseguire"
	msgNeedCourse       = "Profilo incompleto: seleziona il corso prima di proseguire"
	msgTwoFADisabled    = "2FA disattivato: gli admin devono mantenere il 2FA attivo. Riattiva da Profilo → Sicurezza."
	msgTwoFAGraceOver   = "Periodo di grazia scaduto: attiva il 2FA da Profilo → Sicurezza."
	msgInternal         = "Errore interno del server"

	CodeTokenRevoked          = "TOKEN_REVOKED"
	CodeAccountRejected       = "ACCOUNT_REJECTED"
	CodeAccountPending        = "ACCOUNT_PENDING"
	CodeIncompleteProfile     = "INCOMPLETE_PROFILE"
	CodeTwoFARequiredForAdmin = "TWO_FA_REQUIRED_FOR_ADMIN"
)

// HeaderTwoFAGraceDaysLeft indica all'UI quanti giorni restano a un admin
// senza 2FA prima del blocco.
const HeaderTwoFAGraceDaysLeft = "X-TwoFa-Grace-Days-Left"

// DefaultTwoFAGraceDays è il default di TWO_FA_GRACE_DAYS nella 1.x.
const DefaultTwoFAGraceDays = 7

// ErrUserNotFound: l'utente non esiste o è soft-deleted (paranoid nella 1.x).
var ErrUserNotFound = errors.New("auth: utente non trovato")

// User è la vista dell'utente che serve all'autenticazione e ai controlli di
// accesso. Lo produce lo UserStore.
type User struct {
	ID           int64
	Email        string
	Role         string // RoleAdmin, RoleDocente, RoleStudente
	Status       string // StatusPending, StatusApproved, StatusRejected
	IsActive     bool   // NULL nel DB va mappato a false, come !user.isActive in Node
	TokenVersion int64
	Matricola    string // "" se assente
	CourseID     *int64 // nil se assente
	TwoFAEnabled bool
	// TwoFAActivatedAt è la prima attivazione della 2FA (nil se mai attivata).
	TwoFAActivatedAt *time.Time
	// CreatedAt serve al periodo di grazia 2FA degli admin; zero → adesso.
	CreatedAt time.Time
	// Perms sono i permessi aggiuntivi dei ruoli configurabili assegnati
	// all'utente (ADR-001), oltre a quelli del ruolo base. Li carica lo
	// UserStore; nil per chi non ha ruoli aggiuntivi. Li interpreta il
	// pacchetto access: qui sono solo dati.
	Perms []string
	// PermsSince è da quando l'utente ha ruoli configurabili (zero se non ne
	// ha): il periodo di grazia del 2FA di chi non è admin parte da qui.
	PermsSince time.Time
}

// IsAdmin replica isAdmin di lib/access.js: ruolo admin e account approvato.
// Un admin in attesa o rifiutato non ha i poteri di admin (1.23.2, decisione
// del 10/12/2026).
func (u User) IsAdmin() bool { return u.Role == RoleAdmin && u.Status == StatusApproved }

// UserStore carica l'utente per id. Deve restituire ErrUserNotFound (o nil,
// nil) se l'utente non esiste o è stato cancellato (soft-delete); ogni altro
// errore è un guasto e diventa 500.
type UserStore interface {
	UserByID(ctx context.Context, id int64) (*User, error)
}

// UserStoreFunc adatta una funzione a UserStore.
type UserStoreFunc func(ctx context.Context, id int64) (*User, error)

// UserByID implementa UserStore.
func (f UserStoreFunc) UserByID(ctx context.Context, id int64) (*User, error) { return f(ctx, id) }

// Identity è l'utente autenticato della richiesta, caricato una sola volta
// da Authenticate, con i claim del token che l'ha autenticato.
type Identity struct {
	User   User
	Claims Claims
}

type identityKey struct{}

// ContextWithIdentity restituisce un contesto che porta id (anche per i test
// degli handler a valle).
func ContextWithIdentity(ctx context.Context, id Identity) context.Context {
	return context.WithValue(ctx, identityKey{}, id)
}

// IdentityFromContext restituisce l'identità messa da Authenticate.
func IdentityFromContext(ctx context.Context) (Identity, bool) {
	id, ok := ctx.Value(identityKey{}).(Identity)
	return id, ok
}

// Config configura Service.
type Config struct {
	// Secret è JWT_SECRET (vedi ResolveSecret). Obbligatorio.
	Secret []byte
	// TTL è JWT_EXPIRES_IN (vedi ParseExpiresIn); 0 → DefaultTTL.
	TTL time.Duration
	// TwoFAGraceDays è TWO_FA_GRACE_DAYS (0–90): giorni concessi a un admin
	// che non ha mai attivato la 2FA. 0 = nessuna grazia; il default della
	// 1.x è DefaultTwoFAGraceDays e va passato esplicitamente.
	TwoFAGraceDays int
	// Now è l'orologio; nil → time.Now.
	Now func() time.Time
	// TwoFABypass dice quali richieste un admin senza 2FA può fare comunque;
	// nil → DefaultTwoFABypass.
	TwoFABypass func(*http.Request) bool
	// TwoFARequired dice a chi si applica l'obbligo del 2FA; nil → solo agli
	// admin approvati (1.x). La 2.0 lo estende a chi ha permessi sensibili
	// (access.RequiresTwoFA).
	TwoFARequired func(User) bool
	// OnError gestisce i guasti dello UserStore; nil → 500 JSON generico.
	OnError func(w http.ResponseWriter, r *http.Request, err error)
}

// Service riunisce token e middleware. È sicuro per l'uso concorrente.
type Service struct {
	*Tokens
	graceDays float64
	now       func() time.Time
	bypass    func(*http.Request) bool
	required  func(User) bool
	onError   func(http.ResponseWriter, *http.Request, error)
}

// New crea il servizio di autenticazione.
func New(cfg Config) (*Service, error) {
	if cfg.TwoFAGraceDays < 0 || cfg.TwoFAGraceDays > 90 {
		return nil, fmt.Errorf("auth: TwoFAGraceDays=%d fuori da [0, 90]", cfg.TwoFAGraceDays)
	}
	now := cfg.Now
	if now == nil {
		now = time.Now
	}
	tokens, err := NewTokens(cfg.Secret, cfg.TTL, now)
	if err != nil {
		return nil, err
	}
	s := &Service{
		Tokens:    tokens,
		graceDays: float64(cfg.TwoFAGraceDays),
		now:       now,
		bypass:    cfg.TwoFABypass,
		onError:   cfg.OnError,
	}
	s.required = cfg.TwoFARequired
	if s.required == nil {
		s.required = User.IsAdmin
	}
	if s.bypass == nil {
		s.bypass = DefaultTwoFABypass
	}
	if s.onError == nil {
		s.onError = func(w http.ResponseWriter, _ *http.Request, _ error) {
			writeError(w, http.StatusInternalServerError, msgInternal, "")
		}
	}
	return s, nil
}

// DefaultTwoFABypass lascia passare un admin senza 2FA solo sulle rotte che
// servono ad attivarla: /api/auth/2fa/*, /api/auth/me, /api/auth/logout,
// /api/auth/change-password.
//
// Nella 1.x il confronto avviene su req.path relativo al router, quindi
// passano anche /api/waitlist/me e /api/monte-ore/me: qui il percorso è
// assoluto e quella falla non c'è.
func DefaultTwoFABypass(r *http.Request) bool {
	p := r.URL.Path
	return strings.HasPrefix(p, "/api/auth/2fa/") ||
		p == "/api/auth/me" ||
		p == "/api/auth/permissions" ||
		p == "/api/auth/logout" ||
		p == "/api/auth/change-password"
}

// Authenticate replica authenticate della 1.x:
//
//  1. header "Authorization: Bearer <token>" (prefisso esatto, maiuscola
//     compresa), altrimenti 401 "Token mancante";
//  2. JWT HS256 valido e non scaduto, altrimenti 401 "Token non valido o
//     scaduto"; anche i token temporanei pre-2FA sono rifiutati qui;
//  3. utente caricato UNA volta dallo store: assente o disattivato → 401
//     "Utente non valido o disabilitato";
//  4. tokenVersion del token diversa da quella dell'utente (o assente) →
//     401 TOKEN_REVOKED;
//  5. admin senza 2FA fuori dalle rotte di bypass → 403
//     TWO_FA_REQUIRED_FOR_ADMIN dopo il periodo di grazia;
//
// poi mette l'identità nel contesto (IdentityFromContext).
func (s *Service) Authenticate(store UserStore) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
			if !ok || token == "" {
				writeError(w, http.StatusUnauthorized, msgTokenMissing, "")
				return
			}
			claims, err := s.Verify(token)
			// Il token pre-2FA ha la stessa firma di quello di sessione: la 1.x
			// lo accetta come sessione piena e così salta il secondo fattore.
			if err != nil || claims.IsPre2FA() {
				writeError(w, http.StatusUnauthorized, msgTokenInvalid, "")
				return
			}
			if claims.UserID <= 0 {
				writeError(w, http.StatusUnauthorized, msgUserInvalid, "")
				return
			}
			user, err := store.UserByID(r.Context(), claims.UserID)
			if errors.Is(err, ErrUserNotFound) {
				user, err = nil, nil
			}
			if err != nil {
				s.onError(w, r, err)
				return
			}
			if user == nil || !user.IsActive {
				writeError(w, http.StatusUnauthorized, msgUserInvalid, "")
				return
			}
			if claims.TokenVersion != user.TokenVersion {
				writeError(w, http.StatusUnauthorized, msgTokenRevoked, CodeTokenRevoked)
				return
			}
			if s.required(*user) && !user.TwoFAEnabled && !s.bypass(r) && s.enforceAdminTwoFA(w, *user) {
				return
			}
			ctx := ContextWithIdentity(r.Context(), Identity{User: *user, Claims: claims})
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// Require2FAForAdmin replica require2FAForAdmin della 1.x: per gli admin
// applica il blocco 2FA anche sulle rotte di bypass. Va dopo Authenticate.
func (s *Service) Require2FAForAdmin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, ok := IdentityFromContext(r.Context())
		if !ok {
			writeError(w, http.StatusUnauthorized, msgNotAuthenticated, "")
			return
		}
		if s.required(id.User) && s.enforceAdminTwoFA(w, id.User) {
			return
		}
		next.ServeHTTP(w, r)
	})
}

// enforceAdminTwoFA replica enforceAdminTwoFa: true se ha risposto 403.
func (s *Service) enforceAdminTwoFA(w http.ResponseWriter, u User) bool {
	if u.TwoFAEnabled {
		return false
	}
	if u.TwoFAActivatedAt != nil {
		writeError(w, http.StatusForbidden, msgTwoFADisabled, CodeTwoFARequiredForAdmin)
		return true
	}
	now := s.now()
	created := u.CreatedAt
	if u.PermsSince.After(created) {
		// Chi riceve i permessi più tardi dell'account (non admin) ha la sua
		// grazia dal giorno dell'assegnazione.
		created = u.PermsSince
	}
	if created.IsZero() {
		created = now
	}
	ageDays := float64(now.Sub(created).Milliseconds()) / 86_400_000
	if ageDays > s.graceDays {
		writeError(w, http.StatusForbidden, msgTwoFAGraceOver, CodeTwoFARequiredForAdmin)
		return true
	}
	left := max(0, int(math.Ceil(s.graceDays-ageDays)))
	w.Header().Set(HeaderTwoFAGraceDaysLeft, strconv.Itoa(left))
	return false
}

// RequireRole lascia passare solo i ruoli dati (requireRole della 1.x):
// senza identità 401 "Non autenticato", ruolo non ammesso 403. Va dopo
// Authenticate.
func RequireRole(roles ...string) func(http.Handler) http.Handler {
	allowed := slices.Clone(roles)
	return RequireCheck(func(u User) bool { return slices.Contains(allowed, u.Role) },
		slices.Contains(allowed, RoleAdmin))
}

// RequireCheck è RequireRole con la decisione data da chi chiama (il pacchetto
// access, che la prende dal permesso richiesto). allow decide se l'utente
// passa; adminGate dice se la porta è anche degli admin: in quel caso un admin
// non approvato non passa e riceve il 403 con il codice dello stato
// (requireRole della 1.23.2, decisione del 10/12/2026). Senza identità 401.
func RequireCheck(allow func(User) bool, adminGate bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			id, ok := IdentityFromContext(r.Context())
			if !ok {
				writeError(w, http.StatusUnauthorized, msgNotAuthenticated, "")
				return
			}
			if id.User.Role == RoleAdmin && adminGate && !id.User.IsAdmin() {
				if id.User.Status == StatusRejected {
					writeError(w, http.StatusForbidden, msgAccountRejected, CodeAccountRejected)
				} else {
					writeError(w, http.StatusForbidden, msgAccountPending, CodeAccountPending)
				}
				return
			}
			if !allow(id.User) {
				writeError(w, http.StatusForbidden, msgForbiddenRole, "")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// RequireApproved richiede status "approved" (requireApproved della 1.x); gli
// admin passano sempre. Va dopo Authenticate.
func RequireApproved(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, ok := IdentityFromContext(r.Context())
		if !ok {
			writeError(w, http.StatusUnauthorized, msgNotAuthenticated, "")
			return
		}
		u := id.User
		if u.IsAdmin() || u.Status == StatusApproved {
			next.ServeHTTP(w, r)
			return
		}
		if u.Status == StatusRejected {
			writeError(w, http.StatusForbidden, msgAccountRejected, CodeAccountRejected)
			return
		}
		writeError(w, http.StatusForbidden, msgAccountPending, CodeAccountPending)
	})
}

// RequireCompleteProfile richiede matricola (solo studenti) e corso
// (requireCompleteProfile della 1.x); gli admin passano sempre. Va dopo
// Authenticate.
func RequireCompleteProfile(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, ok := IdentityFromContext(r.Context())
		if !ok {
			writeError(w, http.StatusUnauthorized, msgNotAuthenticated, "")
			return
		}
		u := id.User
		if u.IsAdmin() {
			next.ServeHTTP(w, r)
			return
		}
		if u.Role == RoleStudente && u.Matricola == "" {
			writeError(w, http.StatusForbidden, msgNeedMatricola, CodeIncompleteProfile)
			return
		}
		// !req.user.courseId in Node: anche 0 conta come assente.
		if u.CourseID == nil || *u.CourseID == 0 {
			writeError(w, http.StatusForbidden, msgNeedCourse, CodeIncompleteProfile)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// errorBody è la forma degli errori della 1.x: {"error": …, "code"?: …}.
type errorBody struct {
	Error string `json:"error"`
	Code  string `json:"code,omitempty"`
}

// writeError scrive l'errore come res.status(n).json(...) di Express: stesso
// Content-Type, nessun escape HTML, nessun a capo finale.
func writeError(w http.ResponseWriter, status int, msg, code string) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(errorBody{Error: msg, Code: code})
	body := bytes.TrimSuffix(buf.Bytes(), []byte("\n"))
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	w.WriteHeader(status)
	_, _ = w.Write(body)
}
