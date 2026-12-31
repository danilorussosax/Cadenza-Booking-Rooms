#import "../stile.typ": *
#import "../diagrammi.typ": *
#import "../metadati.typ": progetto, link-commit

#capitolo([12 / Riferimenti], [Fonti e perimetro], [Analisi del branch #progetto.branch;. I riferimenti nelle pagine aprono file GitHub fissati al commit analizzato.], in-indice: true)

#riquadro([Snapshot analizzato],
  [Commit #strong[#progetto.commit] #linebreak() Confrontato con il riferimento remoto e con la copia locale. Il ramo contiene sia il nuovo backend Go sia la linea 1.x usata per la transizione.],
  tono: "verde",
)

#text(size: 9.5pt, fill: blu, link(link-commit, [Apri il commit su GitHub]))

#matrice(
  (140pt, 1fr), ([Fonte], [Uso nello studio]),
  ([Entrypoint Go], [cmd/core, cmd/worker, cmd/processor, cmd/gateway e cmd/control-plane per lo stato effettivo dei processi.]),
  ([Runtime e dominio], [internal/platform, internal/tenancy, internal/httpx, internal/booking, internal/monteore, internal/outbox e internal/importer.]),
  ([Schema e query], [migrations/platform, migrations/tenant, queries/tenant e sqlc.yaml per modelli, vincoli e generazione Go.]),
  ([Frontend e verifica], [frontend/package.json, frontend/vite.config.ts, e2e/contract, loadtest e workflow CI.]),
  ([Progetto], [docs/v2/PIANO\_V2.md e inventario API. L’ADR-001 descrive i ruoli e i permessi implementati nel ramo, compresa la scheda Utenti → Ruoli e permessi.]),
)

#riquadro([Perimetro delle conclusioni],
  [I diagrammi rappresentano il codice e la configurazione osservati. Le soglie del piano sono criteri di accettazione. Il README attesta il rodaggio in self-hosted; lo studio non verifica direttamente la VPS. I test di contratto non misurano la capacità in produzione né certificano il pilota SaaS.],
  tono: "blu",
)

#fonti(
  ([Piano V2 · fonti progettuali del branch], "docs/v2/PIANO_V2.md"),
  ([Inventario del contratto HTTP 1.x], "docs/v2/inventario-api.md"),
  ([Sistema di build e test · GitHub Actions], ".github/workflows/ci.yml"),
  ([Guida self-hosted · installazione e recupero], "docs/selfhost/README.md"),
)
