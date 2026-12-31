#import "../stile.typ": *
#import "../diagrammi.typ": *
#import "../metadati.typ": progetto, link-commit

#set par(leading: 5pt, spacing: 9pt)

#capitolo([10 / Evoluzione], [Redis, file e repliche], [Il ramo usa cache del registro locale e rate limiting PostgreSQL. Il ramo integra archivio dei file e job per istituto. Redis/Valkey, SSE, storage a oggetti e River restano opzioni evolutive.], in-indice: true)

#matrice(denso: true, 
  (105pt, 170pt, 1fr), ([Capacità], [Stato nel commit], [Passo da valutare]),
  ([Cache], [Registro in memoria per processo. Cache del validatore nel flusso applicativo.], [Cache-aside Redis/Valkey per letture costose, con chiave per tenant e invalidazione dopo il commit.]),
  ([Rate limit], [Contatori nel PostgreSQL dell’istituto.], [Spostare i contatori solo dopo aver verificato equivalenza, partizionamento e fallback.]),
  ([Eventi live], [Package realtime documentale.], [SSE con Pub/Sub per segnalare aggiornamenti. Il client recupera lo stato dopo la riconnessione.]),
  ([File], [Archivio file per istituto, foto e cartelli QR. Anteprime e XLSX usano il filesystem.], [Storage privato per tenant. URL firmati brevi e regole di accesso per le risorse protette.]),
  ([Job], [Outbox email, export periodico e job pianificati per istituto con lease PostgreSQL.], [Valutare River per job durevoli transazionali, con retry, idempotenza e dispatch equo.]),
  compatta: true,
)

#punto(denso: true, [Condizioni per servire più repliche],
  [Un upload in anteprima e la conferma successiva possono arrivare a nodi diversi. Prima del bilanciamento serve rendere il file disponibile a entrambi o garantire affinità temporanea. Core e Processor possono scrivere il medesimo export. Il lock del singolo Exporter è locale al processo: coordinare scritture manuali e periodiche tra istanze.],
  "file",
)

#riquadro(denso: true, [Regola di coerenza],
  [L’assegnazione definitiva di un’aula e i dati ufficiali restano transazionali in PostgreSQL. Un calendario in cache è una vista. La conferma torna sempre alle regole del Core e al vincolo del database.],
  tono: "verde",
)

#riquadro(denso: true, [Backup completo e ripristino],
  [Il backup per istituto comprende di norma database e file caricati. Il ripristino non parte dal pannello: in self-hosted la CLI sospende temporaneamente l’istituto e salva uno snapshot prima di ripristinare.],
  tono: "ambra",
)

#fonti(
  ([Piano · stack e ruoli previsti], "docs/v2/PIANO_V2.md#decisione-di-partenza"),
  ([Filesystem temporaneo per le anteprime], "internal/importer/tempstore.go"),
  ([Export · coordinamento locale e scrittura del file], "internal/importer/excelexport.go"),
)
