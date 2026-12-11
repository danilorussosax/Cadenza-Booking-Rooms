// Package oauthadminapi espone agli admin la configurazione del login OAuth
// dell'istituto, con le stesse risposte della 1.x:
//
//	GET/PUT /api/admin/oauth-settings    backend/routes/oauthSettings.js
//	GET/PUT /api/admin/group-role-map    backend/routes/groupRoleMap.js
//
// I dati sono quelli che legge il login OAuth della 2.0
// (internal/api/authapi/oauth.go): la riga singleton id=1 di
// oauth_settings (client id, client secret cifrati con settingscrypt, URL di
// callback, tenant Microsoft, whitelist dei domini, gate e nomi dei gruppi
// M365) e le regole di group_role_maps (gruppo → ruolo, vince la priority
// più bassa; tabella vuota → regole predefinite dai nomi dei gruppi). I
// client secret non escono mai: la risposta dice solo se sono impostati.
//
// Permessi: solo admin approvati (configkit.Routes.Admin).
//
// Differenze volute rispetto alla 1.x:
//
//   - Un errore nel salvataggio delle regole risponde 500 con il solo
//     messaggio fisso: la 1.x aggiungeva "detail" con il messaggio interno
//     dell'errore (testo del database).
//   - Il PUT delle impostazioni blocca la riga (FOR UPDATE): due PUT
//     concorrenti non si perdono i campi a vicenda.
//   - L'elenco dei gruppi del tenant segue @odata.nextLink solo se resta
//     sull'host di Graph: il token app-only non va mai altrove.
//   - "restartRequired" resta quello della 1.x per il frontend, ma nella
//     2.0 il login rilegge oauth_settings a ogni accesso: nessun riavvio è
//     davvero necessario.
package oauthadminapi

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/oauth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/settingscrypt"
)

// Deps sono le dipendenze delle rotte.
type Deps struct {
	// Authenticate è authenticate della 1.x. Obbligatorio.
	Authenticate func(http.Handler) http.Handler
	// SettingsKey cifra e decifra i client secret (SETTINGS_ENCRYPTION_KEY,
	// la stessa chiave del login OAuth: settingscrypt.DeriveKey). Obbligatoria.
	SettingsKey settingscrypt.Key
	// TenantGroups elenca i gruppi del tenant Microsoft per la tendina delle
	// regole. Nil → HTTPTenantGroups con gli URL di produzione.
	TenantGroups TenantGroups
	// GoogleGroups legge i gruppi Google Workspace per la prova della
	// chiave. Nil → HTTPGoogleGroups con gli URL di produzione.
	GoogleGroups oauth.GoogleGroups
	// Logger; nil → slog.Default().
	Logger *slog.Logger
	// Now è l'orologio; nil → time.Now.
	Now func() time.Time
}

type handlers struct {
	key    settingscrypt.Key
	groups TenantGroups
	gg     oauth.GoogleGroups
	log    *slog.Logger
	now    func() time.Time
}

// Register monta le rotte su mux (*http.ServeMux nei test, il Registrar di
// httpx.Router.Tenant nel core).
func Register(mux configkit.Mux, deps Deps) {
	rt := configkit.NewRoutes("oauthadminapi", mux, deps.Authenticate)
	if !deps.SettingsKey.Valid() {
		panic("oauthadminapi: Deps.SettingsKey obbligatoria")
	}
	h := &handlers{key: deps.SettingsKey, groups: deps.TenantGroups, gg: deps.GoogleGroups, log: deps.Logger, now: deps.Now}
	if h.groups == nil {
		h.groups = HTTPTenantGroups{}
	}
	if h.gg == nil {
		h.gg = oauth.HTTPGoogleGroups{}
	}
	if h.log == nil {
		h.log = slog.Default()
	}
	if h.now == nil {
		h.now = time.Now
	}
	rt.Admin("GET /api/admin/oauth-settings", h.getSettings)
	rt.Admin("PUT /api/admin/oauth-settings", h.putSettings)
	rt.Admin("POST /api/admin/oauth-settings/google-groups-check", h.checkGoogleGroups)
	rt.Admin("GET /api/admin/group-role-map", h.getGroupRoleMap)
	rt.Admin("PUT /api/admin/group-role-map", h.putGroupRoleMap)
}
