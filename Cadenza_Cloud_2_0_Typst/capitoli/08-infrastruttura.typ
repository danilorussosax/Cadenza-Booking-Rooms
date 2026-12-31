#import "../stile.typ": *
#import "../diagrammi.typ": *
#import "../metadati.typ": progetto, link-commit

#set par(leading: 5pt, spacing: 9pt)

#capitolo([08 / Infrastruttura], [Sicurezza e operatività], [La beta in rodaggio usa Docker Compose. Il dimensionamento proposto dal piano per il pilota SaaS (4 vCPU, 8 GB, 200 GB) resta da verificare sul carico reale.], in-indice: true)

#matrice(denso: true, 
  (109pt, 171pt, 1fr), ([Livello], [Soluzione], [Nota operativa]),
  ([Ingresso], [TLS e frontend React/PWA], [In self-hosted il Core serve API e frontend. Caddy è facoltativo.]),
  ([Processi], [Core + Worker + Processor opzionale], [Supervisione separata. Il Processor va attivato esplicitamente.]),
  ([PostgreSQL], [PostgreSQL 18], [Registro e database dell’istituto. Misurare spazio per dati, WAL, backup ed export.]),
  ([Sonde], [/api/health e /api/ready], [Liveness del Core e readiness del registro. Il DB del singolo tenant richiede un controllo dedicato.]),
  ([Osservabilità], [slog JSON e shutdown su SIGTERM], [Pannello consigliato per latenze, 503, pool, età outbox e stato export.]),
)

#punto(denso: true, [Identità e controlli trasversali],
  [JWT HS256 e bcrypt compatibili con la 1.x. I permessi aggiuntivi sono letti dal database dell’istituto, non dal token. I ruoli manuali si aggiornano alla richiesta successiva; le regole SSO per gruppi e unità organizzative Google si applicano al login. Una lettura incompleta non modifica i ruoli. La scelta docente nel profilo iniziale in attesa richiede corso e approvazione amministrativa. Il 2FA è obbligatorio per amministratori e titolari di permessi sensibili. Restano i controlli su versione del token, origine, CSP e audit a catena di hash. La chiave impostazioni protegge le credenziali SMTP e OAuth; inoltrare l’host solo da proxy fidati. In self-hosted, `PORTAL_URL` configura facoltativamente l’origine del portale: rientro e uscita coordinata; senza portale si torna al login.],
  "shield",
)

#punto(denso: true, [Migrazioni e dati],
  [In self-hosted il comando cadenza setup inizializza il sistema e il Core applica le migrazioni mancanti. Goose usa un lock di sessione: tenerne conto se si introduce un pooler.],
  "db",
)

#riquadro(denso: true, [Immagine e procedura operativa],
  [L’immagine beta è pubblicata su GHCR come pacchetto privato per amd64 e arm64. La CLI comprende setup, import-1x e restore. Verificare su un ambiente di prova il recupero di registro, dati, file e configurazione.],
  tono: "ambra",
)

#fonti(
  ([Core · avvio e readiness], "cmd/core/main.go"),
  ([Guida e procedure self-hosted], "docs/selfhost/README.md"),
  ([Piano · dimensionamento pilota], "docs/v2/PIANO_V2.md#decisioni-aperte"),
  ([ADR-001 · ruoli e permessi], "docs/v2/ADR-001-permessi.md"),
)
