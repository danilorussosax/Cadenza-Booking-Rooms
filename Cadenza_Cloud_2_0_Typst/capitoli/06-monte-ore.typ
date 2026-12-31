#import "../stile.typ": *
#import "../diagrammi.typ": *
#import "../metadati.typ": progetto, link-commit

#capitolo([06 / Dominio], [Monte Ore e moduli], [Il Monte Ore collega obblighi didattici, disponibilità delle aule e approvazioni. Le decisioni sul workflow vivono nel Core.], in-indice: true)

#passaggi(
  ([Configura l’anno e i vincoli], [Calendario accademico, sospensioni, sessioni d’esame, contratti e soglie determinano quali proposte sono ammissibili.]),
  ([Calcola lo stato del piano], [Il server restituisce ready, blockers e actions. L’interfaccia usa questo esito per spiegare i blocchi e rendere disponibili le azioni previste per chi propone e per chi ha il permesso di decidere.]),
  ([Rivalida e genera], [Quando il flusso genera prenotazioni, il modulo passa tramite bookingadapter. Il riuso del ciclo di vita e dei savepoint nella transazione evita una seconda implementazione delle regole delle aule.]),
  ([Gestisce le variazioni], [La Segreteria non decide il Monte Ore. Delegato e amministratore decidono i piani altrui: nessuno può approvare, rifiutare o rettificare il proprio. Le variazioni rispettano il fuso dell’istituto.]),
)

#v(14pt)

#matrice(
  (139pt, 1fr), ([Area del Core], [Funzioni visibili nel codice]),
  ([Aule e calendario], [Disponibilità, ricorrenze, concerti, template, check-in, iCal e lista d’attesa.]),
  ([Amministrazione], [Utenti, sedi, edifici, corsi, tipi, quote, regole, dotazioni e audit.]),
  ([Prestiti e servizi], [Inventario degli strumenti, prestiti, annunci, messaggistica e operazioni GDPR.]),
)

#fonti(
  ([Monte Ore · servizio di dominio], "internal/monteore/service.go"),
  ([Monte Ore · adattatore di prenotazione], "internal/monteore/bookingadapter/adapter.go"),
  ([Core · registrazione delle API], "cmd/core/main.go#L302"),
)
