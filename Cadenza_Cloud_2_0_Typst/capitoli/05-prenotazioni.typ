#import "../stile.typ": *
#import "../diagrammi.typ": *
#import "../metadati.typ": progetto, link-commit

#capitolo([05 / Integrità], [Due richieste, un’aula], [La disponibilità vista sul calendario può cambiare prima del salvataggio. Il Core rivalida nel database e PostgreSQL protegge la scrittura concorrente.], in-indice: true)

#esempio-concorrenza()

#punto([Validazione nel dominio],
  [Le regole applicative coprono disponibilità, quote ed eccezioni. Il ciclo di vita usa SERIALIZABLE e ritenta errori di serializzazione e deadlock con backoff e jitter.],
  "clock",
)

#punto([Garanzia nel database],
  [Il vincolo GiST bookings\_no\_overlap riguarda le prenotazioni confermate e non eliminate. Gli intervalli \[inizio, fine) consentono la contiguità: 10:00–11:00 e 11:00–12:00 possono coesistere. La prima violazione EXCLUDE può innescare una nuova lettura per restituire il conflitto di dominio.],
  "db",
)

#punto([Effetti collaterali e commit],
  [Mail e promozione da lista d’attesa, dove previste, passano da savepoint best effort. Se un effetto secondario fallisce, può essere annullato lasciando proseguire la scrittura principale. Gli errori ritentabili o l’annullamento del contesto risalgono.],
  "mail",
)

#fonti(
  ([Transazioni, retry e savepoint], "internal/booking/lifecycle/tx.go"),
  ([Vincolo EXCLUDE · schema PostgreSQL], "migrations/tenant/00001_schema_v1.sql#L2425"),
  ([Casi di confronto e test concorrenti], "docs/v2/PIANO_V2.md#fase-3--prenotazioni-e-monte-ore"),
)
