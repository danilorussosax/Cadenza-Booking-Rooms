package outbox

import (
	"context"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/config"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// MailEnabled è emailEnabled() della 1.x per un istituto: c'è un SMTP da
// usare, quello di mail_settings (abilitato e con un host) o il ripiego
// SMTP_*. I job del worker lo consultano prima di accodare promemoria e
// scadenze, come reminderScheduler.js.
func MailEnabled(ctx context.Context, db tenantdb.DBTX, env *config.SMTPEnv) (bool, error) {
	// La chiave serve solo a decifrare la password, qui irrilevante.
	r, err := resolveSMTP(ctx, tenantdb.New(db), nil, env)
	if err != nil {
		return false, err
	}
	return r.cfg != nil, nil
}
