#import "../stile.typ": *
#import "../diagrammi.typ": *
#import "../metadati.typ": progetto, link-commit

#capitolo([07 / Lavoro asincrono], [Email, import ed export], [L’outbox PostgreSQL separa la risposta HTTP dall’invio email. Il Processor separa la produzione dei file periodici dalle richieste interattive.], in-indice: true)

#flusso-email()

#punto([Worker · invio resiliente],
  [FOR UPDATE SKIP LOCKED esclude i claim simultanei sulla stessa riga. Il lease rende nuovamente processabili gli elementi scaduti. *Valori iniziali:* polling 15 s, batch 20, lease 5 min, concorrenza 4 tra istituti. Un arresto dopo l’accettazione SMTP e prima del salvataggio dell’esito può produrre una consegna duplicata.],
  "mail",
)

#punto([Processor · copia operativa delle prenotazioni],
  [Se abilitato, avvia l’export dopo 30 s e poi ogni 10 minuti per impostazione iniziale, con orizzonte di 30 giorni. Legge gli istituti attivi, usa il loro fuso e pubblica il file XLSX tramite file temporaneo e rename. La rotta manuale del Core usa lo stesso percorso configurato.],
  "clock",
)

#punto([Core · import con risposta sincrona],
  [Gli import di Monte Ore, corsi e integrazioni Isidata/ESSE3 restano nel Core per rispettare il contratto con il frontend. Le anteprime su file temporaneo hanno una durata di 10 minuti. La connessione del tenant resta associata alla richiesta durante l’elaborazione.],
  "file",
)

#riquadro([Job e comunicazioni per istituto],
  [Il Worker coordina i job pianificati per istituto con lease PostgreSQL. Link e promemoria usano il contesto dell’istituto. Le prove SMTP dal pannello usano il trasporto del Worker e la configurazione dell’istituto; verificare la connessione non invia email.],
  tono: "verde",
)

#riquadro([Esportazione operativa e ripristino],
  [Il foglio periodico serve alla continuità operativa. Per il recupero dei dati e dei file caricati si usa invece l’archivio di backup dell’istituto.],
  tono: "blu",
)

#fonti(
  ([Query PostgreSQL dell’outbox], "queries/tenant/outbox.sql"),
  ([Worker e defaults di invio], "internal/config/worker.go"),
  ([Processor · job periodico], "cmd/processor/main.go"),
  ([Import API e file temporanei], "internal/api/importapi/importapi.go"),
)
