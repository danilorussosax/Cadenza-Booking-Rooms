#import "../stile.typ": *
#import "../diagrammi.typ": *
#import "../metadati.typ": progetto, link-commit

#capitolo([01 / Sintesi], [Il punto della riscrittura], [Cadenza 2.0 porta il dominio in Go e organizza il servizio per istituto. La stessa interfaccia React consente di verificare la parità con la linea 1.x.], in-indice: false)

#punto([Due modalità, un solo codice],
  [In self-hosted un istituto usa un host e uno stack Docker Compose. In modalità SaaS più istituti possono usare la stessa piattaforma tramite sottodomini. Core, Worker e Processor restano processi distinti.],
  "code",
)

#punto([Un database PostgreSQL per istituto],
  [Il registro centrale risolve l’host e conserva i metadati operativi. Prenotazioni, utenti e dati di dominio vivono nel database del tenant. Gli istituti possono condividere il server database fisico.],
  "db",
)

#punto([La compatibilità è parte dell’architettura],
  [Il ramo conserva il backend Node/Express come riferimento. Schema, risposte HTTP, fixture e confronti di comportamento permettono di verificare il passaggio al Core Go mantenendo il frontend già in uso.],
  "branch",
)

#punto([Una beta in rodaggio],
  [Il repository documenta la beta 2.0.0-beta.1 in produzione self-hosted dall’11 dicembre 2026 con dati migrati dalla 1.x. Questo non dimostra capacità sotto carico né un rilascio del SaaS.],
  "chart",
)

#indice()

#fonti(
  ([Piano V2 e criteri di successo], "docs/v2/PIANO_V2.md"),
)
