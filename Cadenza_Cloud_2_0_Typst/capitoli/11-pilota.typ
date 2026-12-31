#import "../stile.typ": *
#import "../diagrammi.typ": *
#import "../metadati.typ": progetto, link-commit

#capitolo([11 / Verifiche], [Dal rodaggio al SaaS], [La 2.0.0-beta.1 è in rodaggio self-hosted secondo il repository. Il pilota SaaS e il rilascio stabile restano traguardi distinti.], in-indice: true)

#matrice(
  (109pt, 191pt, 1fr), ([Asse], [Evidenza disponibile], [Criterio per il pilota]),
  ([Compatibilità], [CI Go, confronti con Node e 33 contratti HTTP anche nel flusso di verifica self-hosted.], [Contratti critici ed E2E completi sullo stesso dataset e schema.]),
  ([Integrità], [Test concorrenti e vincolo EXCLUDE. Confronti Monte Ore e booking con la 1.x.], [Zero sovrapposizioni non consentite. Rollback atomico dei flussi previsti.]),
  ([Isolamento], [Resolver per host e DB per istituto, test per i componenti.], [Test negativi con almeno due tenant su API, file e job. Estendere a cache/SSE quando attivati.]),
  ([Performance], [Script k6 e obiettivi di progetto.], [p95 calendario ≤ 200 ms, p95 scritture ≤ 500 ms (batch esclusi), RSS backend −30% a pari carico.]),
  ([Resilienza], [Gestione retry SMTP e risorse a shutdown.], [Definire e provare RPO/RTO, restore, rollback applicativo e comportamento durante failover DB.]),
)

#passaggi(
  ([Confronto 1.x e Go sullo stesso ambiente], [Eseguire letture calendario, kiosk, login, scritture conflittuali e carico misto con email ed export. Registrare p95/p99, RSS, pool, I/O, errori inattesi e congestione.]),
  ([Migrazione da 1.x], [In self-hosted la CLI importa il backup 1.x, registra la baseline e applica le migrazioni successive. Per il SaaS va provata la migrazione di un istituto su dati rappresentativi.]),
  ([Passaggio definitivo e recupero], [Durante il rodaggio misurare gli errori e provare il recupero. Per il SaaS restano da validare console web, DNS e certificati, branding per host e gestione dei segreti.]),
)

#fonti(
  ([CI · job Cadenza 2.0], ".github/workflows/ci.yml"),
  ([Piano · criteri di successo e schema tenant], "docs/v2/PIANO_V2.md#criteri-di-successo"),
  ([k6 · soglie dei profili disponibili], "loadtest/lib/thresholds.js"),
)
