// Package monteore è il nucleo del dominio Monte Ore della 2.0: il piano
// annuale delle ore di lezione dei docenti (proposta, pattern settimanale,
// griglia delle date, approvazione del coordinatore, generazione delle
// prenotazioni, variazioni). È un porting fedele dei servizi della 1.x
// (backend/services/monteOre*.js, academicYear*.js, teacherContractService.js,
// la parte del Monte Ore di lib/institutionTime.js e la serializzazione di
// routes/monteOre/shared.js), senza HTTP: le rotte lo useranno come handler
// sottili.
//
// Struttura:
//
//   - calendar.go: anno accademico (1 novembre – 31 ottobre) nel fuso
//     dell'istituto, settimane didattiche con sospensioni, finestra di
//     compilazione e contesto dell'anno (InstTime, ComputeWeeks,
//     BuildYearContext, DefaultSettingsFor, ValidateSettings);
//   - rules.go: regole pure del piano (stati, minuti attivi, soglia,
//     vincoli giornalieri Z2/Z3, validazione, variazioni, workflow con
//     ready/blockers/actions);
//   - threshold.go: soglia del contratto con deroga per utente
//     (ResolveThreshold);
//   - teacher.go, admin.go, amend.go: le operazioni di docente e
//     coordinatore sul Service, in transazioni SERIALIZABLE con retry;
//   - admin_calendar.go, admin_years.go, admin_suspensions.go,
//     admin_proposals.go: il resto del lato coordinatore (aggiornamento del
//     calendario con conferma d'impatto, impostazioni e anni accademici,
//     sospensioni e sessioni d'esame, pattern modificati dall'admin,
//     generazione degli anni senza calendario, inbox delle variazioni); le
//     mail del calendario passano da CalendarNotifier;
//   - generator.go: il generatore slot → prenotazioni, che chiede al dominio
//     delle prenotazioni solo l'interfaccia Bookings (implementata da
//     bookingadapter sopra booking/validate e booking/lifecycle);
//   - serialize.go: le risposte JSON con le chiavi e l'annidamento della 1.x;
//   - js.go: le semantiche JavaScript da cui dipendono esiti e messaggi
//     (JSON.stringify con l'ordine delle chiavi, String, Number, toFixed,
//     slice sulle unità UTF-16) per i valori che arrivano dal corpo delle
//     richieste o dalle colonne JSON.
//
// La parità con la 1.x è verificata da TestIntegrazioneConfronto1x*, che
// eseguono i servizi Node veri e il Service Go sugli stessi passi, su due
// database con lo stesso seed, e confrontano esiti e tabelle.
//
// Differenze volute rispetto alla 1.x:
//
//   - l'ora ripetuta al ritorno dell'ora solare si risolve con lo scarto
//     in vigore secondo l'orologio dell'istituto, non l'ora reale del
//     processo (dayjs.tz usa Date.now());
//   - le prenotazioni svolte o future del generatore e dello sblocco si
//     confrontano con l'orologio dell'istituto invece di new Date();
//   - PUT /me accetta solo date "YYYY-MM-DD" valide (la 1.x accetta le
//     forme tollerate da dayjs e PostgreSQL e risponde 500 a "2027-02-30");
//   - le mail delle decisioni passano dall'interfaccia Notifier, nella
//     stessa transazione.
package monteore
