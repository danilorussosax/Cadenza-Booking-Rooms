#import "../stile.typ": *
#import "../diagrammi.typ": *
#import "../metadati.typ": progetto, link-commit

#capitolo([04 / Isolamento dei dati], [Dall’host al tenant], [Una richiesta seleziona l’istituto prima dell’autenticazione. L’identità, i permessi e la connessione applicativa vengono risolti nel contesto di quel tenant.], in-indice: true)

#passaggi(
  ([Host canonico], [Nel SaaS il Core risolve l’istituto dal sottodominio. In self-hosted accetta l’host di PUBLIC_URL per l’unico istituto. Host estranei e istituti non servibili vengono rifiutati.]),
  ([Registro e cache locale], [cadenza\_platform conserva UUID, slug, stato, moduli, piano, riferimento al segreto, shard e versione dello schema. Lookup contemporanei per lo stesso host sono accorpati. TTL predefiniti: 30 s per voci trovate, 5 s per host sconosciuti.]),
  ([Connessione al database del tenant], [Un pool pgx si apre al primo uso. Il middleware prende una connessione con timeout, la inserisce nella richiesta e la restituisce al termine, anche in caso di panic.]),
  ([Controlli e API], [Rate limiting su PostgreSQL, verifica dell’origine e audit si collocano nella catena applicativa. Le rotte protette caricano l’utente dal database del tenant e applicano i controlli previsti.]),
)

#riquadro([Provisioning e stato],
  [Solo lo stato active è servibile. Nel SaaS il registro tiene gli stati e i checkpoint di provisioning; le API del Control Plane gestiscono anche le abilitazioni dei moduli. In self-hosted cadenza setup prepara registro e database su PostgreSQL; non serve il Control Plane e tutti i moduli sono disponibili.],
  tono: "verde",
)

#riquadro([Confine operativo],
  [Un database per istituto semplifica l’isolamento logico, il backup selettivo e l’eventuale spostamento. Server e storage condivisi mantengono dipendenze comuni. Lo shard nel registro è un metadato da collegare a una strategia di distribuzione reale.],
  tono: "blu",
)

#fonti(
  ([Risoluzione e cache · internal/tenancy], "internal/tenancy/cache.go"),
  ([Contesto HTTP e connessione · internal/httpx], "internal/httpx/stack.go"),
  ([Registro, eventi e checkpoint · migrazione SQL], "migrations/platform/00001_registro_istituti.sql"),
  ([Configurazione self-hosted], "docs/selfhost/README.md"),
)
