#import "../stile.typ": *
#import "../diagrammi.typ": *
#import "../metadati.typ": progetto, link-commit

#capitolo([09 / Capacità], [Scalare senza saturare il DB], [Le repliche del Core aumentano la capacità HTTP. Il beneficio dipende dal budget PostgreSQL, dalle query critiche e dalla durata d’uso delle connessioni.], in-indice: true)

#valori-pool(
  ([40], [Prestiti simultanei #linebreak() per processo]),
  ([4], [Prestiti e connessioni max #linebreak() del pool per tenant]),
  ([5 s], [Attesa massima #linebreak() di default]),
)

Valori iniziali del Core. I semafori contano i prestiti attivi. PostgreSQL vede anche le connessioni inattive conservate nei pool, oltre a registro, strumenti operativi e altri processi.

#riquadro([Esempio · 2 Core e 10 tenant con pool aperti],
  [Tetto teorico per i pool tenant dei soli Core: 2 × 10 × 4 = 80 connessioni, se tutti raggiungono il massimo. Con i pool registro dei due Core (2 × 4) il subtotale è 88, prima di Worker, Processor e riserva DB. Il conteggio esprime il budget configurato.],
  tono: "blu",
)

#matrice(
  (132pt, 164pt, 1fr), ([Segnale], [Misura], [Intervento da provare]),
  ([Saturazione pool], [Attesa acquire, 503 e sessioni SQL], [Rivedere budget e durata delle richieste. Valutare PgBouncer e modalità compatibili.]),
  ([Slot molto conteso], [Retry di transazione e conflitti], [Separare picchi sullo stesso slot e scritture tra più aule.]),
  ([Calendario lento], [p95/p99, query per request e I/O], [Analizzare piani e indici con dataset realistico prima di inserire una cache.]),
  ([Interferenza tenant], [p95 e pool per istituto], [Simulare un tenant rumoroso. Valutare la distribuzione dei DB.]),
  ([Lavori periodici], [Età coda, SMTP e durata XLSX], [Tarare concorrenza e orari per proteggere l’API.]),
  compatta: true,
)

#v(2pt)

Il pool nasce su richiesta con minimo zero. I default prevedono 1 min per le connessioni inattive e 5 min per la chiusura del pool inutilizzato. Ogni replica applica i propri limiti.

#fonti(
  ([Gestione dei prestiti e delle connessioni inattive], "internal/platform/pools.go"),
  ([Configurazione Core · limiti iniziali], "internal/config/config.go"),
  ([Scenari di carico esistenti], "loadtest/README.md"),
)
