package messaging

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"golang.org/x/crypto/bcrypt"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/audit"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/settingscrypt"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// Collegamento delle chat agli utenti (routes/botBindings.js della 1.x) e
// configurazione dei canali (loadChannelConfig di services/messaging).

// Parametri del codice di collegamento della 1.x.
const (
	OTPLength     = 6
	OTPTTLMinutes = 10
	// otpBcryptCost è il costo fisso della 1.x (bcrypt.hash(otp, 10)).
	otpBcryptCost = 10
	// otpAlphabet: niente 0, O, 1, I, L.
	otpAlphabet = "ABCDEFGHJKMNPQRSTUVWXYZ23456789"
)

// GenerateOTP è generateOtp della 1.x (byte casuali modulo l'alfabeto).
func GenerateOTP() (string, error) {
	buf := make([]byte, OTPLength)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	out := make([]byte, OTPLength)
	for i, c := range buf {
		out[i] = otpAlphabet[int(c)%len(otpAlphabet)]
	}
	return string(out), nil
}

// NewChallenge è la sfida salvata in users.botBindingChallenge:
// {"tokenHash": bcrypt(otp), "expiresAt": ISO}. cost 0 → 10, come la 1.x.
func NewChallenge(otp string, now time.Time, cost int) ([]byte, error) {
	if cost == 0 {
		cost = otpBcryptCost
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(otp), cost)
	if err != nil {
		return nil, err
	}
	// bcryptjs scrive il prefisso $2b$, Go $2a$: l'algoritmo è lo stesso e
	// le due versioni accettano entrambi.
	h := "$2b$" + strings.TrimPrefix(string(hash), "$2a$")
	return json.Marshal(struct {
		TokenHash string `json:"tokenHash"`
		ExpiresAt string `json:"expiresAt"`
	}{h, isoMillis(now.Add(OTPTTLMinutes * time.Minute))})
}

var (
	numericIDRE = regexp.MustCompile(`^-?\d+$`)
	phoneIDRE   = regexp.MustCompile(`^\+?\d{6,}$`)
)

// MaskExternalID è maskExternalId della 1.x: chat_id con le prime 3 e le
// ultime 2 cifre, numeri di telefono con prefisso e ultime 2 cifre, email
// con le prime 2 lettere e il dominio.
func MaskExternalID(eid string) string {
	if eid == "" {
		return ""
	}
	if numericIDRE.MatchString(eid) {
		if utf16Len(eid) <= 5 {
			return eid
		}
		return eid[:3] + "…" + eid[len(eid)-2:]
	}
	if phoneIDRE.MatchString(eid) {
		return eid[:4] + "…" + eid[len(eid)-2:]
	}
	if strings.Contains(eid, "@") {
		parts := strings.Split(eid, "@")
		return sliceUTF16(parts[0], 2) + "***@" + parts[1]
	}
	return eid
}

// DecryptCredentials decifra la colonna credentialsEncrypted: un oggetto
// JSON di stringhe. Un blob vuoto, non decifrabile o che non è un oggetto
// vale {} (la 1.x ricade su {} allo stesso modo).
func DecryptCredentials(key settingscrypt.Key, enc *string) audit.Value {
	if enc == nil || *enc == "" {
		return audit.ObjectValue()
	}
	plain, ok := key.Decrypt(*enc)
	if !ok {
		return audit.ObjectValue()
	}
	v, err := audit.ParseJSON([]byte(plain))
	if err != nil || v.Kind != audit.Object {
		return audit.ObjectValue()
	}
	return v
}

// credentialStrings porta le credenziali decifrate a stringhe (i valori sono
// sempre scritti come String(v)).
func credentialStrings(v audit.Value) map[string]string {
	out := map[string]string{}
	for _, m := range v.Obj {
		if m.Val.Kind == audit.String {
			out[m.Key] = m.Val.Str
		} else if m.Val.Kind != audit.Null {
			out[m.Key] = jsString(m.Val)
		}
	}
	return out
}

// SettingsValue legge la colonna settings (null o JSON non valido → null).
func SettingsValue(raw []byte) audit.Value {
	if len(raw) == 0 {
		return audit.Value{}
	}
	v, err := audit.ParseJSON(raw)
	if err != nil {
		return audit.Value{}
	}
	return v
}

// LoadConfig è loadChannelConfig della 1.x: la configurazione del canale se
// è supportato, esiste ed è abilitato; ok=false altrimenti.
func LoadConfig(ctx context.Context, db tenantdb.DBTX, key settingscrypt.Key, channel string) (Config, bool, error) {
	if !IsSupported(channel) {
		return Config{}, false, nil
	}
	row, err := tenantdb.New(db).MessagingSettingsByChannel(ctx, channel)
	if errors.Is(err, pgx.ErrNoRows) {
		return Config{}, false, nil
	}
	if err != nil {
		return Config{}, false, err
	}
	if !row.IsEnabled {
		return Config{}, false, nil
	}
	return Config{
		Channel:     channel,
		Settings:    SettingsValue(row.Settings),
		Credentials: credentialStrings(DecryptCredentials(key, row.CredentialsEncrypted)),
	}, true, nil
}
