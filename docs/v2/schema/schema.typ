// Cadenza 2.0 · schema del software: tecnologie e interazioni frontend ↔ backend.
// Compilazione (dalla radice del repository):
//   typst compile --font-path Cadenza_Cloud_2_0_Typst/fonts docs/v2/schema/schema.typ docs/v2/schema/Cadenza_2_0_Schema_software.pdf

#let commit = "f2e5117"
#let data = "28 dicembre 2026"

// Palette dello studio «Cadenza Cloud 2.0».
#let notte = rgb("#0b172d")
#let inchiostro = rgb("#12233c")
#let secondario = rgb("#506079")
#let verde = rgb("#007665")
#let salvia = rgb("#e5f5ef")
#let blu = rgb("#254d82")
#let cielo = rgb("#edf3fc")
#let ambra = rgb("#895019")
#let sabbia = rgb("#fcf1dd")
#let viola = rgb("#5b3f8c")
#let lilla = rgb("#f1ecfa")
#let bordo = rgb("#d9e3ea")
#let carta = rgb("#f8fafc")

#let toni = (
  client: (lilla, viola),
  ingresso: (sabbia, ambra),
  core: (salvia, verde),
  dati: (cielo, blu),
  esterno: (white, secondario),
)

#set document(title: "Cadenza 2.0 · Schema del software", author: "Danilo Russo")
#set page(
  paper: "a4",
  flipped: true,
  margin: (x: 14mm, top: 13mm, bottom: 12mm),
  fill: white,
  footer: context [
    #set text(size: 7.5pt, fill: secondario)
    #grid(columns: (1fr, auto),
      [Cadenza 2.0 · ramo `rewrite/go-v2` · commit #commit · #data],
      [#counter(page).display() / #counter(page).final().first()],
    )
  ],
)
#set text(font: "Inter", size: 9pt, fill: inchiostro, lang: "it")
#show raw: set text(font: "Menlo", size: 0.92em)

// ───────────────────────── primitive di disegno ─────────────────────────

#let posa(x, y, c) = place(top + left, dx: x * 1pt, dy: y * 1pt, c)

#let tratto(x1, y1, x2, y2, tinta, tratteggio: none, peso: 1.2pt) = place(top + left,
  line(start: (x1 * 1pt, y1 * 1pt), end: (x2 * 1pt, y2 * 1pt),
    stroke: (paint: tinta, thickness: peso, dash: tratteggio, cap: "round")))

#let punta(x, y, dx, dy, tinta) = {
  // Triangolo con la punta in (x, y) orientato lungo (dx, dy) ∈ {-1,0,1}².
  let l = 6.5
  let w = 3.6
  let bx = x - dx * l
  let by = y - dy * l
  place(top + left, polygon(fill: tinta,
    (x * 1pt, y * 1pt),
    ((bx + dy * w) * 1pt, (by - dx * w) * 1pt),
    ((bx - dy * w) * 1pt, (by + dx * w) * 1pt),
  ))
}

#let segno(v) = if v > 0 { 1 } else if v < 0 { -1 } else { 0 }

// Percorso ortogonale con freccia sull'ultimo tratto (e facoltativa sul primo).
#let freccia(..punti, tinta: secondario, tratteggio: none, doppia: false) = {
  let p = punti.pos()
  for i in range(p.len() - 1) {
    tratto(p.at(i).at(0), p.at(i).at(1), p.at(i + 1).at(0), p.at(i + 1).at(1), tinta, tratteggio: tratteggio)
  }
  let (a, b) = (p.at(-2), p.at(-1))
  punta(b.at(0), b.at(1), segno(b.at(0) - a.at(0)), segno(b.at(1) - a.at(1)), tinta)
  if doppia {
    let (c, d) = (p.at(1), p.at(0))
    punta(d.at(0), d.at(1), segno(d.at(0) - c.at(0)), segno(d.at(1) - c.at(1)), tinta)
  }
}

#let etichetta(x, y, testo, tinta: secondario) = posa(x, y,
  box(fill: white, inset: (x: 3pt, y: 1.5pt), radius: 2pt,
    text(size: 7pt, weight: "bold", fill: tinta, testo)))

#let nodo(titolo, corpo, tono: "core", larg: 150, alt: 50, sotto: none) = {
  let (fondo, tinta) = toni.at(tono)
  box(width: larg * 1pt, height: alt * 1pt, fill: fondo,
    stroke: (paint: tinta.lighten(55%), thickness: .8pt), radius: 6pt,
    inset: (x: 7pt, y: 6pt), clip: true)[
    #text(size: 9pt, weight: "bold", fill: tinta, titolo)
    #v(-3pt)
    #text(size: 7.4pt, fill: inchiostro, corpo)
    #if sotto != none { sotto }
  ]
}

#let tassello(testo, tono: "core", larg: auto) = {
  let (fondo, tinta) = toni.at(tono)
  box(width: larg, fill: white, stroke: .6pt + tinta.lighten(60%), radius: 3pt,
    inset: (x: 5pt, y: 3pt), text(size: 7.2pt, testo))
}

#let colonna(x, larg, titolo, tono) = {
  let (_, tinta) = toni.at(tono)
  posa(x, 49, text(size: 7.5pt, weight: "bold", fill: tinta, tracking: .6pt, upper(titolo)))
}

#let intestazione(numero, titolo, sottotitolo) = block(below: 10pt)[
  #grid(columns: (auto, 1fr), column-gutter: 10pt, align: horizon,
    box(fill: verde, radius: 4pt, inset: (x: 7pt, y: 4pt),
      text(size: 10pt, weight: "bold", fill: white, numero)),
    text(size: 17pt, weight: "bold", fill: notte, titolo),
  )
  #v(-4pt)
  #text(size: 9pt, fill: secondario, sottotitolo)
]

// ═════════════════════════ 1 · Mappa del sistema ═════════════════════════

#intestazione([01], [Cadenza 2.0 · mappa del sistema],
  [Processi, tecnologie e canali di comunicazione. Le frecce seguono il verso della richiesta; il tratteggio indica integrazioni facoltative o configurabili per istituto.])

#block(width: 100%, height: 452pt, breakable: false)[
  // Servizi esterni in alto
  #posa(0, 0, nodo([Sentry], [Errori e prestazioni del frontend], tono: "esterno", larg: 170, alt: 38))
  #posa(360, 0, nodo([Google], [OAuth2 / OIDC · Directory API (gruppi)], tono: "esterno", larg: 112, alt: 38))
  #posa(478, 0, nodo([Microsoft], [Entra ID · OAuth2 / OIDC], tono: "esterno", larg: 112, alt: 38))
  #posa(625, 0, nodo([Piattaforme di chat], [API Telegram · WhatsApp Cloud · Signal], tono: "esterno", larg: 137, alt: 38))

  #colonna(0, 170, [Client], "client")
  #colonna(205, 120, [Ingresso], "ingresso")
  #colonna(360, 230, [Backend Go], "core")
  #colonna(625, 137, [Dati], "dati")
  #for (x, l, t) in ((0, 170, "client"), (205, 120, "ingresso"), (360, 230, "core"), (625, 137, "dati")) {
    let (_, tinta) = toni.at(t)
    tratto(x, 62, x + l, 62, tinta.lighten(50%), peso: .8pt)
  }

  // Client
  #posa(0, 72, nodo([Browser · SPA / PWA], [
    React 19 · TypeScript 6 · Vite 8 \
    React Router 7 · TanStack Query 5 \
    Tailwind 4 · Radix UI · Recharts \
    react-hook-form + zod · i18next (5 lingue) \
    Service worker Workbox (installabile)
  ], tono: "client", larg: 170, alt: 100))
  #posa(0, 184, nodo([Display e check-in], [Stessa SPA: tabelloni delle aule, QR di check-in, rotte `/api/public`], tono: "client", larg: 170, alt: 56))
  #posa(0, 252, nodo([Calendari esterni], [Feed iCal personale con token (`/api/auth/ical-token`)], tono: "client", larg: 170, alt: 56))
  #posa(0, 320, nodo([Bot di messaggistica], [Messaggi degli utenti che arrivano come webhook al core], tono: "client", larg: 170, alt: 56))

  // Ingresso
  #posa(205, 72, nodo([Reverse proxy], [
    *Caddy 2* (self-hosted): HTTPS automatico Let's Encrypt, HTTP/3 \
    \
    *nginx* (VPS di produzione) \
    \
    TLS · compressione zstd/gzip · inoltro di Host e X-Forwarded-For \
    \
    tutto verso `core:3100`
  ], tono: "ingresso", larg: 120, alt: 304))

  // Core
  #posa(360, 72, nodo([Core · `cmd/core` · :3100], [Unico processo che scrive nei database degli istituti. Go 1.27 · `net/http` ServeMux · `slog`], tono: "core", larg: 230, alt: 228, sotto: [
    #v(2pt)
    #set par(spacing: 3pt)
    #tassello([① Header di sicurezza · limite del body], larg: 100%)
    #tassello([② `tenancy`: host → istituto (registro in cache)], larg: 100%)
    #tassello([③ Connessione dal pool `pgxpool` dell'istituto], larg: 100%)
    #tassello([④ Rate limit · origin guard · audit con catena di hash], larg: 100%)
    #tassello([⑤ JWT HS256 → utente · `access.Require(permesso)` · 2FA], larg: 100%)
    #tassello([⑥ Una trentina di moduli API (`internal/api/*`) → domini: prenotazioni, prestiti, Monte Ore, regole, utenti], larg: 100%)
    #tassello([⑦ Interfaccia web: `frontend/dist` con fallback SPA], larg: 100%)
  ]))
  #posa(360, 320, nodo([Worker], [Outbox mail (SMTP), job periodici, backup `pg_dump`], tono: "core", larg: 110, alt: 56))
  #posa(480, 320, nodo([Processor], [Export XLSX pianificato (profilo `excel`)], tono: "core", larg: 110, alt: 56))

  // Dati
  #posa(625, 72, nodo([PostgreSQL 18], [Driver `pgx v5` · query `sqlc` · migrazioni Goose incorporate], tono: "dati", larg: 137, alt: 176, sotto: [
    #v(3pt)
    #set par(spacing: 4pt)
    #tassello([*cadenza_platform* — registro: host, stato, DB, versione schema], tono: "dati", larg: 100%)
    #tassello([*DB dell'istituto* — dominio, `mail_outbox`, `audit_log`, job], tono: "dati", larg: 100%)
    #tassello([`EXCLUDE bookings_no_overlap`: nessuna sovrapposizione], tono: "dati", larg: 100%)
  ]))
  #posa(625, 264, nodo([Volumi Docker], [
    `uploads` loghi, foto, locandine \
    `backups` archivi per istituto \
    `exports` file XLSX \
    `audit` archivio del registro
  ], tono: "dati", larg: 137, alt: 112))

  // SMTP in basso
  #posa(360, 400, nodo([Server SMTP], [`go-mail` · configurazione per istituto], tono: "esterno", larg: 110, alt: 44))

  // ── Frecce ──
  #freccia((85, 72), (85, 38), tinta: viola, tratteggio: "dashed")
  #etichetta(90, 44, [errori JS], tinta: viola)

  #freccia((170, 116), (205, 116), tinta: viola)
  #etichetta(172, 101, [HTTPS], tinta: viola)
  #freccia((170, 212), (205, 212), tinta: viola)
  #freccia((170, 280), (205, 280), tinta: viola)
  #freccia((170, 348), (205, 348), tinta: viola)
  #etichetta(164, 333, [webhook], tinta: viola)
  #freccia((590, 96), (607, 96), (607, 19), (625, 19), tinta: verde, tratteggio: "dashed")
  #etichetta(594, 26, [risposte], tinta: verde)

  #freccia((325, 150), (360, 150), tinta: ambra)
  #etichetta(321, 135, [HTTP], tinta: ambra)

  #freccia((440, 72), (440, 38), tinta: verde, tratteggio: "dashed")
  #freccia((560, 72), (560, 38), tinta: verde, tratteggio: "dashed")
  #etichetta(470, 44, [OAuth2 · OIDC], tinta: verde)

  #freccia((590, 120), (625, 120), tinta: blu)
  #etichetta(586, 105, [SQL], tinta: blu)
  #freccia((590, 290), (625, 290), tinta: blu)
  #etichetta(586, 275, [file], tinta: blu)
  #freccia((590, 348), (625, 348), tinta: blu)
  #etichetta(586, 333, [xlsx], tinta: blu)
  #freccia((415, 376), (415, 400), tinta: verde)
  #etichetta(420, 382, [SMTP], tinta: verde)

  // Legenda e note
  #posa(0, 400, box(width: 345pt)[
    #set text(size: 7.4pt, fill: secondario)
    *Note.* Il core risponde a una richiesta HTTP alla volta del browser: niente WebSocket né SSE attivi. Worker e Processor leggono il registro per elencare gli istituti attivi e lavorano sui loro database; le mail di sicurezza (2FA, reset) partono subito dal core e, se l'invio fallisce, restano in outbox per il worker.
  ])
  #posa(482, 400, box(width: 280pt)[
    #set text(size: 7.4pt, fill: secondario)
    *Modalità.* Self-hosted: un istituto per server, Docker Compose con profili `postgres`, `caddy`, `excel`. SaaS: un database per istituto, istituto scelto dall'host; Gateway e Control Plane (provisioning) sono processi a parte.
  ])
]

#pagebreak()

// ═════════════════════════ 2 · Ciclo di una richiesta ═════════════════════════

#intestazione([02], [Ciclo di una richiesta: dal frontend al database e ritorno],
  [Esempio: un docente prenota un'aula. Lo stesso percorso vale per ogni chiamata `/api`; i numeri seguono l'ordine reale nel codice.])

#let corsia-x = (0, 216, 360, 628)
#let corsia-l = (196, 124, 248, 134)
#let passo = 31.5
#let riga-y(r) = 30 + r * passo
#let alt-passo = 25

#let passo-box(col, riga, n, testo, tono) = {
  let (fondo, tinta) = toni.at(tono)
  posa(corsia-x.at(col) + 6, riga-y(riga), box(width: (corsia-l.at(col) - 12) * 1pt, height: alt-passo * 1pt,
    fill: white, stroke: .7pt + tinta.lighten(45%), radius: 4pt, inset: (x: 5pt),
    align(horizon, grid(columns: (13pt, 1fr), column-gutter: 4pt, align: horizon,
      box(width: 13pt, height: 13pt, fill: tinta, radius: 50%,
        align(center + horizon, text(size: 6.6pt, weight: "bold", fill: white, str(n)))),
      text(size: 7.2pt, testo)))))
}

#let centro-y(riga) = riga-y(riga) + alt-passo / 2

#block(width: 100%, height: 472pt, breakable: false)[
  #for (i, (t, nome)) in (("client", [Frontend · browser]), ("ingresso", [Ingresso]), ("core", [Core Go]), ("dati", [PostgreSQL])).enumerate() {
    let (fondo, tinta) = toni.at(t)
    posa(corsia-x.at(i), 0, box(width: corsia-l.at(i) * 1pt, height: 472pt, fill: fondo.lighten(35%), radius: 6pt))
    posa(corsia-x.at(i), 8, box(width: corsia-l.at(i) * 1pt, align(center,
      text(size: 7.8pt, weight: "bold", fill: tinta, tracking: .5pt, upper(nome)))))
  }

  // Andata
  #passo-box(0, 0, 1, [Componente React: form con react-hook-form, validazione zod], "client")
  #passo-box(0, 1, 2, [`useMutation` (TanStack Query); chiavi solo da `qk`], "client")
  #passo-box(0, 2, 3, [`api.ts`: `fetch('/api/bookings')`, JSON, `Authorization: Bearer <JWT>`], "client")
  #passo-box(1, 2, 4, [TLS, compressione, inoltro a `core:3100`], "ingresso")
  #passo-box(2, 2, 5, [Header di sicurezza, limite del body], "core")
  #passo-box(2, 3, 6, [`tenancy.Resolve`: host → istituto attivo, altrimenti 404/503], "core")
  #passo-box(2, 4, 7, [Connessione dal pool dell'istituto nel contesto], "core")
  #passo-box(2, 5, 8, [Rate limit · origin guard · audit della richiesta], "core")
  #passo-box(2, 6, 9, [JWT HS256 verificato, utente letto dal DB dell'istituto], "core")
  #passo-box(2, 7, 10, [`access.Require(permesso)`: ruolo e 2FA dove richiesta], "core")
  #passo-box(2, 8, 11, [Handler HTTP sottile (`bookingsapi`): decodifica e valida], "core")
  #passo-box(2, 9, 12, [Modulo di dominio: ciclo di vita della prenotazione, regole, quote], "core")
  #passo-box(3, 9, 13, [Transazione `pgx`, query `sqlc`], "dati")
  #passo-box(3, 10, 14, [`EXCLUDE` anti-sovrapposizione; riga in `mail_outbox`], "dati")

  // Ritorno
  #passo-box(2, 11, 15, [Risposta JSON, oppure errore `{error, code, details, fields}`], "core")
  #passo-box(0, 11, 16, [2xx → `invalidation.ts` invalida le query → nuova lettura, interfaccia aggiornata], "client")
  #passo-box(0, 12, 17, [4xx → messaggio tradotto da `errors.code.<CODE>` (i18next)], "client")
  #passo-box(0, 13, 18, [401 → token rimosso, evento `auth:expired` → `/login`], "client")

  // Frecce fra le corsie
  #freccia((corsia-x.at(0) + 98, riga-y(0) + alt-passo), (corsia-x.at(0) + 98, riga-y(1)), tinta: viola)
  #freccia((corsia-x.at(0) + 98, riga-y(1) + alt-passo), (corsia-x.at(0) + 98, riga-y(2)), tinta: viola)
  #freccia((corsia-x.at(0) + 190, centro-y(2)), (corsia-x.at(1) + 6, centro-y(2)), tinta: viola)
  #etichetta(corsia-x.at(0) + 187, centro-y(2) - 16, [HTTPS], tinta: viola)
  #freccia((corsia-x.at(1) + 118, centro-y(2)), (corsia-x.at(2) + 6, centro-y(2)), tinta: ambra)
  #etichetta(corsia-x.at(1) + 112, centro-y(2) - 16, [HTTP], tinta: ambra)
  #for r in range(2, 9) {
    freccia((corsia-x.at(2) + 124, riga-y(r) + alt-passo), (corsia-x.at(2) + 124, riga-y(r + 1)), tinta: verde)
  }
  #freccia((corsia-x.at(2) + 242, centro-y(9)), (corsia-x.at(3) + 6, centro-y(9)), tinta: blu)
  #freccia((corsia-x.at(3) + 67, riga-y(9) + alt-passo), (corsia-x.at(3) + 67, riga-y(10)), tinta: blu)
  #freccia((corsia-x.at(3) + 6, centro-y(10)), (corsia-x.at(2) + 200, centro-y(10)), (corsia-x.at(2) + 200, riga-y(11)), tinta: blu)
  #freccia((corsia-x.at(2) + 6, centro-y(11)), (corsia-x.at(0) + 206, centro-y(11)), tinta: verde)
  #etichetta(corsia-x.at(1) + 30, centro-y(11) - 16, [risposta], tinta: verde)
  #tratto(corsia-x.at(0) + 206, centro-y(11), corsia-x.at(0) + 206, centro-y(13), verde)
  #for r in (11, 12, 13) {
    freccia((corsia-x.at(0) + 206, centro-y(r)), (corsia-x.at(0) + 190, centro-y(r)), tinta: verde)
  }

  // Riquadri di approfondimento nella corsia d'ingresso
  #posa(corsia-x.at(1) + 6, riga-y(4), box(width: 112pt, fill: white, stroke: .6pt + bordo, radius: 4pt, inset: 6pt)[
    #set text(size: 6.9pt, fill: secondario)
    #text(weight: "bold", fill: ambra)[Sviluppo locale] \
    Vite (:5173) fa da proxy di `/api` verso il backend; in produzione il core serve sia `/api` sia la SPA dallo stesso indirizzo, senza CORS.
  ])
  #posa(corsia-x.at(1) + 6, riga-y(8), box(width: 112pt, fill: white, stroke: .6pt + bordo, radius: 4pt, inset: 6pt)[
    #set text(size: 6.9pt, fill: secondario)
    #text(weight: "bold", fill: verde)[Contratto stabile] \
    Il server decide (es. `workflow` del Monte Ore con `ready`, `blockers`, `actions`); l'interfaccia abilita i pulsanti da lì e non ripete le regole.
  ])
  #posa(corsia-x.at(3) + 6, riga-y(1), box(width: 122pt, fill: white, stroke: .6pt + bordo, radius: 4pt, inset: 6pt)[
    #set text(size: 6.9pt, fill: secondario)
    #text(weight: "bold", fill: blu)[Due livelli di database] \
    Il registro `cadenza_platform` dice quale database serve l'host; il database dell'istituto contiene i dati. Ogni istituto ha il suo pool di connessioni.
  ])
  #posa(corsia-x.at(3) + 6, riga-y(12), box(width: 122pt, fill: white, stroke: .6pt + bordo, radius: 4pt, inset: 6pt)[
    #set text(size: 6.9pt, fill: secondario)
    #text(weight: "bold", fill: blu)[Dopo il commit] \
    Il worker preleva la mail con `FOR UPDATE SKIP LOCKED` e la spedisce via SMTP, con tentativi e backoff.
  ])
]

#pagebreak()

// ═════════════════════════ 3 · Flussi principali ═════════════════════════

#intestazione([03], [Flussi principali tra frontend, backend e servizi],
  [Ogni flusso in sequenza. Le rotte sono quelle del codice; ↪ indica un reindirizzamento del browser.])

#let catena(..passi) = {
  let p = passi.pos()
  let out = ()
  for (i, x) in p.enumerate() {
    out.push(x)
    if i < p.len() - 1 { out.push(text(fill: secondario, size: 8pt, sym.arrow.r)) }
  }
  par(leading: 7pt, out.map(x => box(x)).join(h(3pt)))
}

#let c(testo, tono: "core") = {
  let (fondo, tinta) = toni.at(tono)
  box(fill: fondo, stroke: .55pt + tinta.lighten(50%), radius: 3pt, inset: (x: 4pt, y: 2.5pt),
    text(size: 7.2pt, testo))
}

#let scheda(titolo, tono, corpo, nota) = {
  let (fondo, tinta) = toni.at(tono)
  block(width: 100%, height: 100%, fill: white, stroke: .7pt + bordo, radius: 7pt, inset: 9pt)[
    #box(width: 100%)[
      #box(width: 4pt, height: 10pt, fill: tinta, radius: 1pt) #h(3pt)
      #text(size: 10pt, weight: "bold", fill: notte, titolo)
    ]
    #v(2pt)
    #corpo
    #v(1fr)
    #text(size: 7pt, fill: secondario, nota)
  ]
}

#grid(columns: (1fr, 1fr, 1fr), rows: (218pt, 218pt), gutter: 10pt,
  scheda([Accesso con email e password], "client", [
    #catena(
      c([Pagina di login], tono: "client"),
      c([`POST /api/auth/login`]),
      c([bcrypt (compatibile 1.x)]),
      c([JWT HS256]),
      c([`localStorage`], tono: "client"),
      c([`Authorization: Bearer` su ogni chiamata], tono: "client"),
    )
    #v(4pt)
    #text(size: 7.4pt)[*Con 2FA:* il login restituisce un token temporaneo e invia il codice per mail #sym.arrow.r `POST /api/auth/2fa/verify` #sym.arrow.r JWT definitivo. Codici di recupero su `/api/auth/2fa/recovery`.]
  ], [Logout: `POST /api/auth/logout`. Un token revocato dal server dà 401 e l'interfaccia torna al login.]),

  scheda([Accesso con Google o Microsoft], "esterno", [
    #catena(
      c([Pulsante «Accedi con l'account del Conservatorio»], tono: "client"),
      c([`GET /api/auth/google`]),
      c([↪ consenso del provider], tono: "esterno"),
      c([↪ `/api/auth/google/callback`]),
      c([verifica OIDC (`go-oidc`)]),
      c([gruppi e UO (Directory API) → ruolo], tono: "esterno"),
      c([↪ `/oauth-callback.html#token=…`], tono: "client"),
    )
    #v(4pt)
    #text(size: 7.4pt)[Microsoft segue lo stesso schema con `/api/auth/microsoft`. Dal portale dei servizi (`?portale=1`) non si sceglie di nuovo l'account; l'uscita riporta al portale.]
  ], [Client ID e secret sono impostazioni dell'istituto, cifrate nel DB (`SETTINGS_ENCRYPTION_KEY`).]),

  scheda([Prenotazione e notifiche], "core", [
    #catena(
      c([Calendario / modulo], tono: "client"),
      c([`POST /api/bookings`]),
      c([ciclo di vita: regole, quote, approvazione]),
      c([`INSERT` prenotazione + `mail_outbox`], tono: "dati"),
      c([`COMMIT`], tono: "dati"),
      c([Worker: invio SMTP]),
    )
    #v(4pt)
    #text(size: 7.4pt)[Annullamenti, lista d'attesa e approvazioni passano dallo stesso modulo; il worker esegue anche promemoria, check-in mancati, prestiti e retention per ogni istituto attivo.]
  ], [Le sovrapposizioni sono bloccate due volte: dal modulo di dominio e dal vincolo `EXCLUDE` di PostgreSQL.]),

  scheda([Bot di messaggistica], "client", [
    #catena(
      c([Utente su Telegram / WhatsApp / Signal], tono: "client"),
      c([webhook firmato], tono: "esterno"),
      c([`POST /api/messaging/telegram/webhook`]),
      c([`messaging.Bot`: chat collegata all'utente con OTP]),
      c([comando `/book` (wizard)]),
      c([stesso ciclo di vita di `/api/bookings`]),
      c([risposta via API della piattaforma], tono: "esterno"),
    )
  ], [Ogni messaggio finisce nel registro di audit. Lo stato del wizard sta in `chat_sessions`.]),

  scheda([File, import ed export], "dati", [
    #catena(
      c([Caricamento XLSX / immagine], tono: "client"),
      c([`FormData` → `/api/...`]),
      c([import sincrono (Excelize): Monte Ore, corsi, Isidata/ESSE3]),
      c([esito nella stessa risposta], tono: "client"),
    )
    #v(4pt)
    #catena(
      c([Processor ogni N minuti]),
      c([XLSX in `exports/<istituto>`], tono: "dati"),
      c([download da `apiBlob`], tono: "client"),
    )
  ], [Immagini in `uploads/<istituto>`, servite come `/storage/<file>`. PDF e CSV delle statistiche generati dal core.]),

  scheda([Backup e operazioni], "dati", [
    #catena(
      c([Worker pianificato]),
      c([`pg_dump` del DB dell'istituto + file], tono: "dati"),
      c([`backups/`], tono: "dati"),
    )
    #v(4pt)
    #catena(
      c([Pannello admin], tono: "client"),
      c([`/api/admin/backups` (elenco, avvio, download, ripristino)]),
    )
    #v(4pt)
    #text(size: 7.4pt)[Sonde: `/api/health` (vivo) e `/api/ready` (registro raggiungibile), usate dall'healthcheck di Docker.]
  ], [Import dalla 1.x: `docker compose run --rm cli import-1x <backup>`.]),
)

#pagebreak()

// ═════════════════════════ 4 · Stack tecnologico ═════════════════════════

#intestazione([04], [Stack tecnologico per livello],
  [Versioni dai manifest del ramo (`go.mod`, `frontend/package.json`, `deploy/selfhost`).])

#let livello(nome, tono) = {
  let (fondo, tinta) = toni.at(tono)
  box(fill: fondo, radius: 3pt, inset: (x: 5pt, y: 3pt), text(size: 8pt, weight: "bold", fill: tinta, nome))
}

#set table(stroke: (x, y) => (bottom: .6pt + bordo), inset: (x: 6pt, y: 5.5pt))
#table(
  columns: (118pt, 245pt, 1fr),
  table.header(
    text(size: 7.5pt, weight: "bold", fill: secondario, upper[Livello]),
    text(size: 7.5pt, weight: "bold", fill: secondario, upper[Tecnologie]),
    text(size: 7.5pt, weight: "bold", fill: secondario, upper[Ruolo]),
  ),
  livello([Interfaccia], "client"),
  [React 19, TypeScript 6, Vite 8, React Router 7, Tailwind CSS 4, Radix UI, lucide-react, framer-motion, Recharts, sonner],
  [SPA a pagine, componenti accessibili, grafici delle statistiche, notifiche a comparsa.],

  livello([Dati nel browser], "client"),
  [TanStack Query 5, `fetch` (`lib/api.ts`), react-hook-form + zod, dayjs, i18next (it, en, es, de, fr)],
  [Cache delle risposte e invalidazione per evento; JWT in `localStorage`; traduzione dei codici d'errore.],

  livello([PWA e osservabilità], "client"),
  [vite-plugin-pwa (Workbox), manifest statico, Sentry React],
  [Installazione su telefono, cache degli asset; errori del frontend su Sentry.],

  livello([Ingresso], "ingresso"),
  [Caddy 2 (self-hosted, Let's Encrypt) · nginx (VPS di produzione)],
  [HTTPS, compressione, reverse proxy verso `core:3100`.],

  livello([Backend], "core"),
  [Go 1.27, `net/http` ServeMux, `log/slog`, `golang.org/x/sync`],
  [Processi `core`, `worker`, `processor`; per il SaaS anche `gateway` e `control-plane`. Arresto ordinato su SIGTERM.],

  livello([Identità e sicurezza], "core"),
  [`golang-jwt/jwt` v5, bcrypt (`x/crypto`), `x/oauth2`, `coreos/go-oidc` v3, `go-jose` v4],
  [JWT HS256 compatibili con la 1.x, OAuth2/OIDC Google e Microsoft, 2FA via mail, permessi `access.Require`, audit con catena di hash.],

  livello([Integrazioni], "core"),
  [Excelize v2, `wneessen/go-mail`, `skip2/go-qrcode`, `gozxing`, Bot API Telegram / WhatsApp Cloud / Signal],
  [Import ed export XLSX, invio SMTP, QR di check-in, bot conversazionale.],

  livello([Accesso ai dati], "dati"),
  [PostgreSQL 18, `jackc/pgx` v5 (`pgxpool`), `sqlc`, Goose v3],
  [SQL esplicito e tipizzato; migrazioni separate per registro e istituti, applicate dal core all'avvio.],

  livello([Distribuzione], "dati"),
  [Docker (build multi-stadio Node 22 + Go 1.27 → Alpine 3.24), Docker Compose, immagine `ghcr.io/danilorussosax/cadenza`],
  [Un'immagine per tutti i processi; volumi per uploads, backups, exports, audit; limiti di memoria per servizio.],

  livello([Qualità], "esterno"),
  [`go test` (anche su PostgreSQL reale), Vitest + Testing Library, Playwright, k6, ESLint, Prettier, gitleaks, GitHub Actions],
  [Test di contratto con la 1.x, test della politica delle rotte, E2E del browser, prove di carico.],
)

#v(8pt)
#block(width: 100%, fill: sabbia, radius: 6pt, inset: 9pt)[
  #text(size: 8.5pt, weight: "bold", fill: ambra)[Previsti ma non attivi in questo commit.]
  #text(size: 8pt)[ I pacchetti `internal/realtime` (aggiornamenti live via SSE) e `internal/cache` (Redis/Valkey come acceleratore) contengono solo la documentazione: oggi il frontend si aggiorna rileggendo le query e il core non usa cache esterne. Il Gateway è uno scheletro con la sola sonda di liveness.]
]
