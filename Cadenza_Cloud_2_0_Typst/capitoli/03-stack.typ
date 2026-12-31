#import "../stile.typ": *
#import "../diagrammi.typ": *
#import "../metadati.typ": progetto, link-commit

#capitolo([03 / Stack], [Linguaggi e strumenti], [Go governa il backend V2, TypeScript il browser e SQL i dati e i vincoli. JavaScript resta nel backend 1.x e negli strumenti di confronto.], in-indice: true)

#matrice(
  (99pt, 172pt, 1fr), ([Area], [Tecnologie], [Responsabilità]),
  ([Backend V2], [Go 1.27, net/http, slog], [Binari dei processi, routing con ServeMux, log JSON e arresto ordinato.]),
  ([Accesso ai dati], [PostgreSQL, pgx v5, sqlc], [SQL esplicito, accesso tipizzato generato e pool. La CI Go usa PostgreSQL 18, allineato alla versione di produzione.]),
  ([Schema], [SQL + Goose v3], [Migrazioni separate per registro e tenant, incorporate nei binari.]),
  ([Frontend], [React 19, TypeScript 6, Vite 8], [SPA/PWA, routing, TanStack Query, Workbox e traduzioni i18next.]),
  ([Identità], [bcrypt, JWT, OAuth2 / OIDC], [Hash compatibili con la 1.x; accesso Google e Microsoft, ruoli configurabili per istituto e verifica in due passaggi per i permessi sensibili.]),
  ([Integrazioni], [Excelize v2, go-mail], [Import, template ed export XLSX. Trasporto SMTP nel Worker.]),
  ([Linea 1.x], [Node.js, Express, Sequelize], [Backend conservato nel monorepo. Riferimento per fixture e test di parità.]),
  ([Qualità], [Go test, Playwright, k6], [Test di concorrenza, contratti HTTP, integrazione PostgreSQL e strumenti di carico.]),
)

#riquadro([Il contratto passa anche dai test],
  [Il ramo documenta 323 endpoint della 1.x serviti da Go e 33 test di contratto superati su 33. Questi risultati non equivalgono a una validazione del rilascio pilota.],
  tono: "blu",
)

#fonti(
  ([Backend · go.mod], "go.mod"),
  ([Frontend · package.json], "frontend/package.json"),
  ([SQL tipizzato · sqlc.yaml], "sqlc.yaml"),
)
