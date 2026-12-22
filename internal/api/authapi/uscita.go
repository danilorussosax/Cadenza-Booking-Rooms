package authapi

import (
	"net/http"
)

// portalExitURL è la tappa del portale dei servizi (consrota.it) che
// prosegue l'uscita completa dalle altre applicazioni.
const portalExitURL = "https://consrota.it/accesso/uscita-app"

// La sessione di Cadenza vive nel localStorage: la può chiudere solo una
// pagina di questo dominio. Sta sotto /api/ perché il service worker non la
// sostituisca con il frontend in cache, che può essere di una versione vecchia.
const uscitaPage = `<!DOCTYPE html>
<html lang="it"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>Uscita da Cadenza</title><script src="/api/auth/uscita.js" defer></script></head>
<body style="margin:0;min-height:100vh;display:grid;place-items:center;font-family:system-ui,sans-serif;background:#0b1428;color:#e6ecf7">
<p role="status">Uscita da Cadenza in corso…</p>
<noscript><p>Per uscire da Cadenza serve JavaScript: apri Cadenza e premi «Esci».</p></noscript></body></html>
`

const uscitaScript = `(async () => {
  const token = localStorage.getItem('conservatory_token');
  for (const k of ['conservatory_token', 'conservatory_user', 'conservatory_login_google']) localStorage.removeItem(k);
  if (token) {
    try {
      await fetch('/api/auth/logout', {
        method: 'POST',
        headers: { Authorization: 'Bearer ' + token },
        signal: AbortSignal.timeout(4000),
      });
    } catch {
      // La sessione di questo browser è comunque chiusa.
    }
  }
  window.location.replace('` + portalExitURL + `');
})();
`

// uscita è GET /api/auth/uscita: chiude la sessione di questo browser e torna
// al portale. Un sito estraneo non può usarla per far uscire l'utente.
func uscita(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Header.Get("Sec-Fetch-Site") == "cross-site" {
		http.Redirect(w, r, "https://consrota.it/", http.StatusSeeOther)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(uscitaPage))
}

// uscitaJS è GET /api/auth/uscita.js (la CSP non ammette script nella pagina).
func uscitaJS(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	_, _ = w.Write([]byte(uscitaScript))
}
