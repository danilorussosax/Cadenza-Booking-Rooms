---
title: 'Cadenza · Manuale Studente'
subtitle: 'Guida pratica per studenti del Conservatorio'
author: 'Danilo Russo, docente del Conservatorio'
date: '11 dicembre 2026'
lang: it
---

# Cadenza · Manuale Studente

> **Versione**: 2.0 · **Data**: 11 dicembre 2026 · **Lingua**: italiano · **Formato stampa**: A4
> **Destinatari**: studenti iscritti al Conservatorio (corsi accademici e pre-accademici)
> **Prerequisiti**: account su una installazione Cadenza già attiva (te lo crea la Segreteria oppure ti registri al primo accesso)

---

## Cosa cambia nelle ultime release

- **Portale dei servizi** (dicembre 2026): nel caso di Monopoli, da consrota.it entri una volta sola con l'account del Conservatorio e apri Cadenza. Vedi §2.1 e §10.
- **Cadenza 2.0** (11 dicembre 2026): nuovo motore, più veloce; schermate e funzioni sono quelle di prima. Se entri con Google o Microsoft, il tuo ruolo può venire dai gruppi del tuo account istituzionale.
- **Prenotazioni in attesa di approvazione** (dicembre 2026): ora le trovi in «Le mie prenotazioni», scheda «Future», con lo stato «In attesa di approvazione». Prima non comparivano in nessuna scheda. Vedi §5.
- **Verifica in due passaggi anche con Google e Microsoft** (dicembre 2026): se l'hai attivata, dopo l'accesso con Google o Microsoft ti chiediamo anche il codice che ricevi via email. Vedi §2.1.
- **Messaggi in 5 lingue** (v1.23): conferme, errori e finestre di conferma sono tradotti nella lingua che hai scelto. Vedi §13.
- **Check-in con il QR** (v1.22 e v1.23.1): la Dashboard mostra gli orari reali di apertura e chiusura del check-in; i QR già appesi fuori dalle aule restano validi. Vedi §6.
- **Ore e giorni contati sull'orario del Conservatorio** (v1.22): le ore al giorno e alla settimana e i promemoria seguono il fuso orario dell'istituto, anche per le prenotazioni vicine alla mezzanotte. Vedi §4.4.
- **Lista d'attesa** (v1.20): il link nell'email apre la pagina dove confermi lo slot che si è liberato. Vedi §4.7.
- **Bacheca avvisi** (v1.20): ha una sua voce nel menu, «Bacheca avvisi». Vedi §9.
- **Link del calendario** (v1.16): il link per collegare le tue prenotazioni al calendario del telefono si vede una sola volta; per rivederlo lo rigeneri. Vedi §5.5.

---

## Indice

- [§1. In due minuti](#1-in-due-minuti)
- [§2. Primo accesso](#2-primo-accesso)
- [§3. Dashboard e calendario](#3-dashboard-e-calendario)
- [§4. Prenotare un'aula](#4-prenotare-unaula)
- [§5. Le tue prenotazioni](#5-le-tue-prenotazioni)
- [§6. Check-in con QR code](#6-check-in-con-qr-code)
- [§7. Aule e dotazioni](#7-aule-e-dotazioni)
- [§8. Prestiti strumenti](#8-prestiti-strumenti)
- [§9. Avvisi e bacheca](#9-avvisi-e-bacheca)
- [§10. Profilo, notifiche e sicurezza](#10-profilo-notifiche-e-sicurezza)
- [§11. App sul telefono (PWA)](#11-app-sul-telefono-pwa)
- [§12. Bot di messaggistica (opzionale)](#12-bot-di-messaggistica-opzionale)
- [§13. Lingue dell'interfaccia](#13-lingue-dellinterfaccia)
- [§14. Cose che NON puoi fare (e perché)](#14-cose-che-non-puoi-fare-e-perché)
- [§15. Domande ricorrenti](#15-domande-ricorrenti)

---

## 1. In due minuti

Cadenza è la piattaforma del Conservatorio per **prenotare le aule di studio** e gestire le tue attività dentro l'istituto. Da un'unica interfaccia puoi:

- Prenotare uno **studio**, una **sala prove** o un'altra aula prenotabile.
- Vedere il **calendario** delle aule e i tuoi prossimi impegni.
- Metterti in **lista d'attesa** se l'aula che vuoi è già occupata.
- Confermare la tua presenza in aula con il **check-in** dal QR code.
- Richiedere il **prestito** di uno strumento dall'inventario del Conservatorio.
- Leggere gli **avvisi** della Direzione rivolti a te.
- Ricevere **promemoria via email** circa un'ora prima di ogni prenotazione.
- Installare l'app **sul telefono** (Android e iPhone).

Cadenza è in italiano, inglese, spagnolo, tedesco e francese: scegli la lingua dal menu con il globo, in alto.

Il menu a sinistra (sul telefono: il pulsante con le tre righe) contiene: «Dashboard», «Prenota», «Le mie prenotazioni», «Bacheca avvisi», «Aule», «Strumenti», «I miei prestiti» e «Manuale», dove trovi questa guida.

> **Nota importante**: alcune funzioni (Monte Ore, gestione delle approvazioni) sono riservate a docenti e amministratori. Come studente non le vedi e non ti servono.

---

## 2. Primo accesso

### 2.1 Login

**Dal portale (consigliato).** Se il tuo istituto ha attivato il **portale dei servizi**, puoi entrare da lì. L’esempio illustrato è Monopoli, `https://consrota.it`: accedi una volta sola con Google e apri i servizi disponibili. Se il portale non è configurato, accedi direttamente da Cadenza.

![Portale dei servizi: accesso con la casella «Sto usando un computer condiviso»](screenshots/portale-accesso.png)

1. Se il computer non è solo tuo (aula, segreteria, biblioteca), spunta **«Sto usando un computer condiviso»**. La scelta resta memorizzata su quel computer.
2. Premi **«Accedi con l'account del Conservatorio»** e scegli il tuo account istituzionale.
3. Si apre la tua pagina personale: premi **Cadenza**.

![Pagina personale del portale con i servizi disponibili](screenshots/portale-studente.png)

**Direttamente da Cadenza.** URL: `https://cadenza.tuoconservatorio.it/login` (l'URL esatto dipende dall'istituto: chiedilo alla Segreteria).

Se nessun provider istituzionale è configurato, email e registrazione restano le opzioni principali.

Nella pagina «Accesso richiesto» hai due modi per entrare:

| Metodo                                       | Quando usarlo                                                                                                                                                                                                                                                          |
| -------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **«Accedi con l'account del Conservatorio»** | Il pulsante blu in evidenza, se il Conservatorio ha attivato l'accesso con Google o Microsoft: entri con l'email istituzionale che ti ha dato il Conservatorio. Se sono attivi entrambi, il pulsante dice quale: «Account del Conservatorio (Google)» o «(Microsoft)». |
| **«Accedi con email»**                       | Account creato dalla Segreteria, oppure account che ti sei registrato da te. Con l'accesso istituzionale attivo lo trovi sotto, dopo «Non hai un account istituzionale?», accanto a «Registrati».                                                                      |

«Accedi con email» apre il modulo con email e password:

![Modulo email e password](screenshots/login-email.png)

**Verifica in due passaggi.** Se l'hai attivata dal profilo (vedi §10.3), dopo la password Cadenza ti manda un codice di 6 cifre via email. Lo stesso succede dopo l'accesso con Google o Microsoft: torni alla pagina di login, che ti chiede il codice. Nella schermata «Verifica in due passaggi»:

1. Apri l'email e copia il codice (vale per il numero di minuti indicato sulla pagina).
2. Inseriscilo in «Codice ricevuto via email» e premi **«Verifica e accedi»**.
3. Se l'email non arriva, premi «Non hai ricevuto l'email? Invia un nuovo codice».
4. Se non puoi leggere la tua email, premi «Usa un recovery code» e inserisci uno dei codici di emergenza che hai salvato quando hai attivato la verifica.

La verifica in due passaggi per gli studenti **non è obbligatoria**: la attivi solo se vuoi.

> **Troppi tentativi sbagliati**: dopo molti tentativi di accesso falliti di fila l'account si blocca per un po' di tempo (con le impostazioni iniziali, 10 tentativi e 30 minuti). Aspetta e riprova, oppure usa «Password dimenticata?».

### 2.2 Cosa fare se non hai una password

Se la Segreteria ti ha creato l'account, ricevi un'email con il link per scegliere la password. Se non la trovi:

1. Apri «Accedi con email», scrivi la tua email e una password qualsiasi e premi «Accedi».
2. Se Cadenza risponde che devi impostare la password dal link ricevuto, premi **«Rinvia il link di benvenuto»**: ti arriva una nuova email.

Se invece non hai ancora un account, premi **«Registrati»** nella pagina di login e compila:

- nome, cognome ed **email istituzionale**;
- una password (almeno 10 caratteri, con almeno una lettera maiuscola e un numero);
- **Ruolo**: «Studente»;
- **matricola** e **corso di studio** (puoi inserirli anche dopo);
- le due conferme obbligatorie: informativa privacy e termini di servizio.

Se hai inserito matricola e corso, il tuo account di studente è **subito attivo** e arrivi alla Dashboard. Altrimenti Cadenza ti chiede di completarli al primo accesso (vedi §2.4). Gli account studente non devono aspettare l'approvazione della Segreteria: l'attesa riguarda solo i docenti.

### 2.3 Password dimenticata

Se hai la password ma non te la ricordi più, non serve scrivere alla Segreteria: risolvi da solo in un minuto.

1. Apri la pagina di login e scegli «Accedi con email».
2. Sotto il pulsante «Accedi», clicca su **«Password dimenticata?»**.
3. Inserisci la tua email e clicca **«Invia link di reset»**.
4. Riceverai un'email con il link per reimpostare la password. Il link vale **1 ora** e si usa **una sola volta**.
5. Scegli la nuova password (minimo 10 caratteri, almeno una maiuscola e un numero) e confermala con **«Reimposta password»**.
6. Accedi con la nuova password.

> **Sicurezza:** dopo il cambio password **tutte le sessioni attive vengono chiuse**, anche su altri dispositivi: dovrai rifare il login ovunque. Se l'email non arriva entro qualche minuto, controlla lo spam.

### 2.4 Completamento del profilo (solo al primo accesso)

Se al primo accesso mancano dei dati (succede spesso dopo l'accesso con Google o Microsoft), Cadenza apre la pagina **«Completa il profilo»**: alla domanda «Sei uno studente o un docente?» scegli «Studente», poi inserisci la **matricola** (obbligatoria per gli studenti) e il **corso di studio**, e premi «Salva e continua». Senza matricola e corso non puoi prenotare: sono i dati che il sistema usa per applicare le regole giuste.

![Pagina «Completa il profilo»](screenshots/complete-profile.png)

Al primo accesso Cadenza può anche chiederti di accettare l'informativa privacy e i termini di servizio. Fatto questo, arrivi alla **Dashboard**.

---

## 3. Dashboard e calendario

La Dashboard è la tua "home" dentro Cadenza. In alto trovi il saluto e il pulsante **«Nuova prenotazione»**. Sotto, quando servono, compaiono dei riquadri:

- **«Sei in coda d'attesa»**: le tue iscrizioni alla lista d'attesa (vedi §4.7).
- **«Quick book»**: le prenotazioni rapide che hai salvato (vedi §4.8).
- **«Prenotazioni in attesa di approvazione»**: le richieste per aule che devono essere approvate (vedi §4.5).
- **«Check-in richiesto»**: le prenotazioni che stanno per iniziare e aspettano il check-in (vedi §6).

Poi trovi i numeri principali: «Prenotazioni attive», «Aule disponibili», «Ore residue settimanali», «Prossima sessione» e, se hai prestiti, «Prestiti attivi».

### 3.1 Calendario aule (vista 1 giorno)

![Dashboard con il calendario delle aule](screenshots/dashboard-overview.png)

Nel riquadro «Calendario aule (giornaliero)» la prima colonna elenca le aule e le colonne a destra sono le fasce da 30 minuti (08:00–20:00). Se l'istituto ha più sedi, sopra il calendario c'è una scheda per ogni edificio.

- Il colore di una prenotazione indica il **tipo di attività** (studio individuale, lezione, prova, concerto, altro).
- Le **tue** prenotazioni hanno un bordo dorato.
- Una linea rossa verticale segna l'ora attuale.

Cosa puoi fare:

- **Clic su una fascia libera**: si apre la nuova prenotazione con aula e orario già compilati (un clic propone un'ora; trascinando scegli tu la durata).
- **Clic su una tua prenotazione**: puoi annullarla.
- **Clic sulla prenotazione di un altro**: vedi chi l'ha fatta e per cosa, senza poterla modificare.

Con le frecce passi al giorno precedente o successivo, con «Oggi» torni a oggi. «Esporta PDF Settimanale» apre la stampa del calendario della settimana: scegli «Salva come PDF» nella finestra di stampa del browser.

### 3.2 Vista 3 giorni

In alto a destra nel calendario c'è il selettore «1 giorno · 3 giorni». Con «3 giorni» vedi tre giorni affiancati, comodo per cercare un'aula libera nei giorni successivi. Cadenza ricorda la tua scelta per la prossima volta.

![Dashboard: calendario con la vista «3 giorni»](screenshots/dashboard-calendario-3giorni.png)

### 3.3 Sul telefono

Sul telefono la griglia sarebbe troppo stretta: al suo posto trovi l'elenco delle aule e delle prenotazioni del giorno, con le frecce per cambiare giorno. In cima compare la tua **«Prossima sessione»**. In basso c'è una barra fissa con «Dashboard», «Prenota», «Le mie prenotazioni» e «Profilo».

---

## 4. Prenotare un'aula

### 4.1 Le tre vie alla prenotazione

Puoi prenotare in tre modi:

1. **Clic su una fascia libera** nel calendario della Dashboard: la via più veloce, aula e orario sono già compilati.
2. **Menu → «Prenota»**: scegli l'aula e la data, guarda le fasce libere della giornata e clicca su quella che ti interessa. Con le frecce e «Oggi» cambi giorno.
3. Il pulsante **«Nuova prenotazione»** (in Dashboard, in «Prenota» e in «Le mie prenotazioni»): parti dal modulo vuoto.

Anche dalla pagina «Aule» (§7) il pulsante «Prenota» su ogni aula ti porta alla prenotazione.

![Pagina «Prenota un'aula»: scelta dell'aula e della data](screenshots/booking-page.png)

### 4.2 Cosa compilare

In cima al modulo «Nuova prenotazione» un riquadro **«Limiti del tuo ruolo»** riassume le regole che valgono per te: durata minima e massima, anticipo, fascia oraria, numero massimo di prenotazioni e di ore, termine per annullare. Leggilo prima di scegliere l'orario.

| Campo                  | Note                                                                                           |
| ---------------------- | ---------------------------------------------------------------------------------------------- |
| **Aula**               | L'elenco mostra solo le aule prenotabili, con edificio e piano.                                |
| **Inizio** e **Fine**  | Data e ora. La fine deve essere dopo l'inizio.                                                 |
| **Tipo di attività**   | Per esempio «Studio individuale», «Prova», «Lezione». Lo studio individuale dura almeno 1 ora. |
| **Titolo (opzionale)** | Una breve descrizione, per esempio "Studio repertorio Bach".                                   |
| **Note (opzionale)**   | Eventuali richieste o annotazioni.                                                             |

Quando premi **«Prenota»**, Cadenza:

1. Controlla che l'aula sia ancora libera (qualcun altro potrebbe averla presa).
2. Controlla che tu non abbia già un'altra prenotazione nello stesso orario.
3. Verifica le regole e le quote del tuo ruolo (vedi §4.4) e che l'aula sia aperta al tuo ruolo e al tuo corso.
4. Crea la prenotazione e ti manda un'email di conferma (se non l'hai disattivata, vedi §10.4). Se l'aula richiede l'approvazione, la prenotazione resta in attesa (vedi §4.5).

Se qualcosa non va, il messaggio d'errore compare in alto nel modulo e ti dice quale regola non è rispettata.

### 4.3 Tipi di aula

Le aule del Conservatorio sono classificate in tipi: **Studio**, **Sala prove**, **Aula didattica**, **Classe**, **Aula concerti**, **Altro**. Il tipo lo vedi nella pagina «Aule» e nel riquadro dell'aula in «Prenota». Il Conservatorio può riservare un'aula ad alcuni ruoli o ad alcuni corsi: se provi a prenotarla e non sei abilitato, Cadenza te lo dice.

### 4.4 Quote e limiti

Il Conservatorio definisce delle **quote** per evitare che pochi studenti occupino tutte le aule:

- **Ore al giorno** e **ore alla settimana** (la settimana va da lunedì a domenica).
- **Prenotazioni attive**: quante prenotazioni confermate future puoi avere insieme.
- **Durata** minima e massima di una prenotazione.
- **Anticipo**: quanto prima puoi prenotare (per esempio non meno di 2 ore prima, non oltre 14 giorni).
- **Fascia oraria** in cui si può prenotare.
- A volte, una **pausa minima** fra due prenotazioni o limiti per un certo tipo di aula.

Giorni e settimane si contano sull'orario del Conservatorio. I valori esatti per te li vedi nel riquadro «Limiti del tuo ruolo» del modulo di prenotazione. Le ore che ti restano nella settimana le vedi nella Dashboard, in «Ore residue settimanali». Se sfori un limite, Cadenza blocca la prenotazione con un messaggio chiaro, per esempio "Limite giornaliero superato: max 4h al giorno".

### 4.5 Aule con approvazione

Alcune aule (per esempio la sala concerti) richiedono l'approvazione di un amministratore. In quel caso la prenotazione viene creata con lo stato **«In attesa di approvazione»**: non è ancora confermata.

Dove la ritrovi:

- in **«Le mie prenotazioni»**, scheda «Future», con l'etichetta gialla «In attesa di approvazione»;
- nella Dashboard, nel riquadro «Prenotazioni in attesa di approvazione»: il pulsante «Vedi tutte» ti porta a «Le mie prenotazioni».

![«Le mie prenotazioni»: una prenotazione in attesa di approvazione e una confermata](screenshots/booking-pending.png)

Quando un amministratore decide, ricevi un'email: se approva, la prenotazione diventa «Confermata»; se rifiuta, passa fra le «Annullate». Se l'orario passa senza una decisione, la ritrovi fra le «Passate».

> Suggerimento: per le aule con approvazione prenota con qualche giorno di anticipo, così la Direzione ha il tempo di valutare la richiesta.

### 4.6 Se l'orario è occupato: alternative

Se l'aula è già occupata nell'orario che hai scelto, Cadenza può proporti nel modulo delle **«Alternative disponibili»**: la stessa aula mezz'ora o un'ora prima o dopo, un'aula simile alla stessa ora, la stessa aula il giorno dopo. Clicca su un'alternativa: il modulo si aggiorna e tu confermi con «Prenota». Puoi anche cambiare a mano aula e orario.

### 4.7 Lista d'attesa

Se l'orario è occupato e Cadenza non trova alternative vicine, si apre la finestra **«Aula già prenotata»**. Premi **«Sì, mettimi in coda»** per entrare nella lista d'attesa di quello slot: Cadenza ti dice in che posizione sei.

Come funziona:

1. Le tue iscrizioni compaiono in Dashboard nel riquadro **«Sei in coda d'attesa»**, con la tua posizione.
2. Se chi ha prenotato annulla, il primo in coda riceve un'email e in Dashboard compare **«È il tuo turno»**, con il tempo che resta (con le impostazioni iniziali, **30 minuti**).
3. Il link nell'email apre la pagina con lo slot liberato: premi **«Conferma»** per prenderlo. Cadenza ricontrolla le regole (quote, orari) prima di confermare.
4. Se non confermi in tempo, lo slot passa al prossimo in coda.

Se l'aula richiede l'approvazione, confermando lo slot invii una richiesta che resta «In attesa di approvazione».

Non ti interessa più? Premi **«Esci dalla coda»**.

![Lista d'attesa: «È il tuo turno», con «Conferma» e «Esci dalla coda»](screenshots/waitlist-offer.png)

### 4.8 Prenotazioni rapide (Quick book)

Se prenoti spesso la stessa aula allo stesso orario, nel modulo di prenotazione premi **«Salva come template»**: dai un nome (per esempio "Studio violino lun mattina") e spunta «Mostra nel "Quick book" del Dashboard». In Dashboard compare il riquadro **«Quick book»**: un clic prenota la prossima occorrenza di quel giorno e orario. Puoi avere al massimo 3 template nel Quick book.

---

## 5. Le tue prenotazioni

Dalla voce di menu **«Le mie prenotazioni»** vedi tutte le tue prenotazioni, divise in tre schede:

| Scheda        | Cosa contiene                                                                                 |
| ------------- | --------------------------------------------------------------------------------------------- |
| **Future**    | Le prenotazioni confermate e quelle **in attesa di approvazione** che non sono ancora finite. |
| **Passate**   | Le prenotazioni concluse, comprese quelle mai approvate il cui orario è passato.              |
| **Annullate** | Quelle annullate da te, dall'amministrazione, rifiutate o annullate per check-in mancato.     |

Accanto al nome di ogni scheda c'è il numero di prenotazioni che contiene.

### 5.1 Cosa puoi fare

| Azione        | Quando                                                                                  |
| ------------- | --------------------------------------------------------------------------------------- |
| **«Annulla»** | Sulle prenotazioni confermate, entro il termine previsto dalle regole (vedi §5.3).      |
| **«Duplica»** | Su tutte le prenotazioni non annullate: crea una nuova prenotazione uguale (vedi §5.4). |

Una prenotazione in attesa di approvazione non ha il pulsante «Annulla»: compare quando viene confermata.

### 5.2 Stato delle prenotazioni

| Stato                         | Significato                                                                  |
| ----------------------------- | ---------------------------------------------------------------------------- |
| **Confermata**                | È attiva. Vai in aula all'orario previsto.                                   |
| **In attesa di approvazione** | Un amministratore deve ancora approvarla (vedi §4.5).                        |
| **Annullata**                 | Annullata da te o dall'amministrazione, rifiutata o annullata in automatico. |
| **Completata**                | Conclusa.                                                                    |
| **Assente**                   | Segnata come assenza.                                                        |

L'etichetta arancione **«Senza check-in»** indica che, in un'aula con check-in obbligatorio, la presenza non è stata confermata (vedi §6).

### 5.3 Annullare una prenotazione

Premi «Annulla» sulla prenotazione (oppure cliccala nel calendario). Nella finestra «Annullare la prenotazione?» puoi scrivere una «Motivazione (opzionale)», poi premi **«Annulla prenotazione»**; «Mantieni» chiude senza annullare. L'aula torna disponibile e, se qualcuno era in lista d'attesa, viene avvisato.

Puoi annullare solo fino a un certo numero di ore prima dell'inizio: il termine lo vedi nel riquadro «Limiti del tuo ruolo» (per esempio "Cancellazione: almeno 4h prima dell'inizio"). Se annulli due volte per sbaglio, non succede nulla di più: ricevi una sola email di annullamento.

### 5.4 Duplicare una prenotazione

«Duplica» apre il modulo «Duplica prenotazione» con aula, tipo, titolo e note già compilati e la data spostata di **7 giorni**. Controlla data e orario, poi premi «Prenota». È il modo più rapido per ripetere la stessa prenotazione la settimana dopo, o per "cambiare aula": annulli quella vecchia e duplichi cambiando l'aula.

### 5.5 Le prenotazioni nel tuo calendario

Nella stessa pagina trovi due strumenti:

- **«Esporta iCal»** (su computer): scarica un file `.ics` con le prenotazioni dei prossimi 90 giorni, da importare una volta nel tuo calendario.
- **«Sottoscrivi calendario»**: un link che collega Cadenza al calendario del telefono o del computer (Google Calendar, Apple Calendar, Outlook). Il calendario si aggiorna da solo con le prenotazioni dei prossimi 90 giorni.

Per collegare il calendario:

1. Copia il «Link sottoscrizione (webcal://)» e aprilo sul dispositivo dove hai il calendario: ti verrà chiesto di aggiungerlo.
2. Su Google Calendar usa invece «Altri calendari → Da URL» e incolla il «Link diretto (https://)».

Il link si vede **una sola volta**, quando viene creato. Le volte successive Cadenza mostra solo un avviso: i calendari già collegati continuano a funzionare. Per avere di nuovo un link premi **«Rigenera token»**.

> **Sicurezza**: il link contiene un codice segreto personale. Non condividerlo: chi lo possiede vede le tue prenotazioni. Se pensi che qualcuno l'abbia visto, premi «Rigenera token»: il vecchio link smette subito di funzionare e devi ricollegare il calendario con quello nuovo.

---

## 6. Check-in con QR code

Per evitare che un'aula resti "prenotata ma vuota", il Conservatorio può chiedere il **check-in**: quando arrivi in aula confermi la tua presenza dal telefono. Fuori dalle aule con check-in è appeso un cartello con il QR code, il nome dell'aula, l'edificio e il tempo massimo per il check-in.

![Cartello con il QR code dell'aula](screenshots/qr-code-aula.png)

### 6.1 Come si fa

1. Inquadra il QR fuori dall'aula con la fotocamera del telefono e apri il link. Se non sei collegato, Cadenza ti chiede prima di accedere.
2. Si apre la pagina **«Check-in presenza»**, con l'aula e le tue prenotazioni lì nelle prossime ore.
3. Quando il check-in è aperto, premi **«Conferma presenza»**. Compare «Check-in registrato».

La presenza si conferma **solo inquadrando il QR** fuori dall'aula: il riquadro **«Check-in richiesto»** della Dashboard ti ricorda quali prenotazioni aspettano il check-in e in quali aule, ma non permette di confermare. Se apri la pagina di check-in senza passare dal QR, leggi che devi inquadrare il QR code affisso fuori dall'aula.

![Pagina «Check-in presenza» sul telefono](screenshots/checkin-page.png)

### 6.2 Quando si può fare

La pagina ti dice esattamente quando: "Il check-in apre 5 minuti prima e si chiude 15 minuti dopo l'inizio" (questi sono i valori iniziali; il tuo Conservatorio può averli cambiati).

- Se sei in anticipo, vedi «Il check-in apre alle …» e il pulsante resta grigio.
- Se è troppo tardi, vedi «Il check-in si è chiuso alle …».
- Se hai già confermato, vedi «Confermato alle …».

Se il Conservatorio lo ha deciso, il check-in funziona solo collegandosi alla rete Wi-Fi dell'istituto: in quel caso, fuori da quella rete, vedi «Check-in consentito solo dalla rete dell'istituto».

### 6.3 Cosa succede se non fai check-in

Se la finestra si chiude senza check-in, Cadenza:

1. Annulla la prenotazione: la trovi fra le «Annullate», con l'etichetta «Senza check-in».
2. Libera l'aula per gli altri e avvisa il primo in lista d'attesa.
3. Ti manda un'email per avvisarti (se non hai disattivato le notifiche di cancellazione).

### 6.4 Aule che NON richiedono check-in

Non tutte le aule lo richiedono: dipende da come il Conservatorio ha impostato l'aula o l'edificio. Se apri la pagina di un'aula senza check-in, leggi: "Per questa aula il check-in non è richiesto: la prenotazione resta valida anche senza scansione del QR." Se in Dashboard non compare il riquadro «Check-in richiesto», per le tue prossime prenotazioni non serve.

> **QR non valido?** Se leggi "QR code non valido o scaduto", il cartello è vecchio: avvisa l'amministrazione, che stampa quello aggiornato.

---

## 7. Aule e dotazioni

La voce di menu **«Aule»** apre «Aule del Conservatorio», il catalogo degli spazi.

![Pagina «Aule del Conservatorio»: ricerca, edificio e «Filtri avanzati»](screenshots/rooms-grouped.png)

Per ogni aula vedi:

- **Foto** (se caricata).
- **Nome**, **edificio** e **piano**.
- **Posti** (capienza).
- **Tipo** (studio, sala prove, ecc.) e se è prenotabile.
- **Strumentazione**: pianoforte, impianto audio, leggii, ecc.
- Il pulsante **«Prenota»**.

Per cercare:

- La barra **«Cerca per nome, edificio, attrezzatura…»**.
- Il menu degli edifici, se l'istituto ha più sedi.
- **«Filtri avanzati»**: «Tipo aula», «Capacità minima», «Strumentazione richiesta» (l'aula deve averle tutte) e «Disponibilità» (mostra solo le aule libere in un certo intervallo; «Adesso (+2h)» lo imposta in un clic). Premi «Applica» per filtrare, «Reset filtri» per tornare all'elenco completo.

---

## 8. Prestiti strumenti

Il Conservatorio può prestare strumenti del suo inventario. Vai a **«Strumenti»** dal menu: si apre «Strumenti del Conservatorio».

![Catalogo «Strumenti del Conservatorio»](screenshots/instruments-catalog.png)

Ogni strumento mostra nome, famiglia, codice, marca, stato di conservazione e la disponibilità: «Disponibile», «In prestito fino al …» oppure «Non prestabile». Puoi cercare per nome, codice, marca o modello, filtrare per famiglia e attivare «Solo prestabili».

### 8.1 Richiedere un prestito

1. Trova lo strumento nel catalogo.
2. Premi **«Richiedi prestito»**.
3. Inserisci «Data inizio» e «Data restituzione» e, se vuoi, una nota (per esempio l'uso per un concerto).
4. Premi **«Invia richiesta»**.

La richiesta arriva all'amministrazione, che la approva o la rifiuta. Non puoi chiedere date passate o un periodo in cui lo strumento è già impegnato.

Se lo strumento mostra «Il tuo corso non è abilitato», quella famiglia di strumenti è riservata ad altri corsi: per informazioni contatta la Segreteria.

### 8.2 «I miei prestiti»

La pagina **«I miei prestiti»** ha tre schede:

| Scheda        | Cosa contiene                                                          | Azioni                                            |
| ------------- | ---------------------------------------------------------------------- | ------------------------------------------------- |
| **In corso**  | I prestiti approvati, compresi quelli scaduti e non ancora restituiti. | «Modulo consegna», «Segna come restituito»        |
| **In attesa** | Le richieste che aspettano la decisione.                               | «Annulla richiesta»                               |
| **Storico**   | I prestiti restituiti e le richieste rifiutate.                        | «Modulo restituzione» (per i prestiti restituiti) |

Se hai prestiti in corso, li vedi anche in Dashboard.

### 8.3 Restituzione

Riporta lo strumento entro la data di restituzione. Quando lo riconsegni, il prestito viene segnato come «Restituito»: lo fa l'amministrazione, oppure puoi farlo tu con **«Segna come restituito»**. I moduli di consegna e di restituzione si scaricano in PDF dalla scheda del prestito.

> **Ritardi**: circa 2 giorni prima della data di restituzione ricevi un promemoria via email. Se la data passa senza restituzione, il prestito diventa **«Scaduto»** e ricevi un'altra email. Finché non lo restituisci, lo strumento risulta ancora in prestito a te.

### 8.4 Quote e regole

Il Conservatorio può fissare dei limiti, per tutti gli strumenti, per famiglia o per singolo strumento:

- **Quanti prestiti puoi avere insieme** (contano anche le richieste ancora in attesa).
- **Quanti giorni di prestito all'anno** puoi usare.
- **Quali corsi** possono chiedere una certa famiglia di strumenti.

Se una richiesta supera un limite, Cadenza la blocca e ti dice quale.

---

## 9. Avvisi e bacheca

Le comunicazioni della Direzione sono nella voce di menu **«Bacheca avvisi»**. Vedi solo quelle rivolte a te: a tutti, al tuo ruolo (studenti) o al tuo corso.

![«Bacheca avvisi»](screenshots/announcements.png)

- Gli avvisi **«In evidenza»** stanno in cima, con l'etichetta blu.
- Sotto ogni avviso trovi data e ora di pubblicazione ed eventualmente la data di scadenza («Scade il …»): dopo quella data l'avviso sparisce.
- Se la Direzione lo decide, un avviso ti arriva anche via email.

---

## 10. Profilo, notifiche e sicurezza

Apri il menu in alto a destra (il tuo nome e le tue iniziali) e scegli **«Profilo»**. Dallo stesso menu esci con «Esci»: dopo un accesso Google torni al portale, se configurato; negli altri casi torni alla pagina di login Cadenza. Questo pulsante chiude solo Cadenza: portale e Google restano aperti.

**Hai finito, o il computer non è tuo?** Se usi il portale di Monopoli, premi «Esci» anche lì:

| Casella «computer condiviso» | Cosa chiude «Esci» nel portale                                                   |
| ---------------------------- | -------------------------------------------------------------------------------- |
| Vuota                        | Portale, Cadenza e Fermata. Google resta aperto.                                 |
| Spuntata                     | Portale, Cadenza, Fermata e **tutti** gli account Google aperti in quel browser. |

Se avevi dimenticato la casella, dopo l'uscita il portale avvisa che Google è ancora aperto e offre il link per chiuderlo.

![Pagina «Profilo»](screenshots/profile-page.png)

### 10.1 Dati personali

In cima alla pagina puoi caricare una **foto** («Carica foto» o «Cambia»; PNG, JPG o WEBP, al massimo 2 MB).

Nella sezione **«Informazioni personali»** puoi modificare nome, cognome, matricola e corso di studio, poi premi «Salva modifiche» («Reimposta» annulla le modifiche non salvate). Se cambi corso, ti si applicano le regole del nuovo corso: se hai dubbi, parlane prima con la Segreteria.

L'email **non è modificabile** da te: per cambiarla contatta un amministratore.

La sezione **«Informazioni account»** riassume ruolo, matricola, corso, ultimo accesso e gli eventuali account Google o Microsoft collegati.

### 10.2 Cambio password

Nella sezione **«Sicurezza · Cambio password»** scrivi la password attuale, la nuova password (almeno 10 caratteri, con una maiuscola e un numero) e la conferma, poi premi «Aggiorna password». Le sessioni aperte sugli altri dispositivi vengono chiuse; su quello che stai usando resti collegato.

Se entri con Google o Microsoft e non hai mai impostato una password, lascia vuota la password attuale: così potrai entrare anche con email e password.

### 10.3 Verifica in due passaggi

Nella sezione **«Sicurezza · Verifica in due passaggi (email)»** puoi aggiungere un secondo controllo alla password: a ogni accesso, anche con Google o Microsoft, ricevi via email un codice di 6 cifre.

Per attivarla:

1. Accendi l'interruttore della sezione: ricevi un codice via email.
2. Inseriscilo in «Codice ricevuto via email» e premi «Conferma e attiva».
3. Cadenza ti mostra **10 recovery codes**: sono codici di emergenza, ognuno vale una volta sola e li vedi **solo ora**. Copiali («Copia tutti») o stampali («Stampa»), conservali in un posto sicuro e premi «Ho salvato i codici».

Dalla stessa sezione puoi rigenerare i recovery codes o disattivare la verifica: in entrambi i casi Cadenza ti chiede un nuovo codice via email.

### 10.4 Notifiche email

Nella sezione **«Notifiche email»** scegli quali email automatiche ricevere:

- **«Ricevi email per le tue prenotazioni»**: l'interruttore generale. Se lo spegni non ricevi nessuna email automatica.
- **«Conferma alla creazione»**: quando crei una prenotazione. Regola anche le email di approvazione e quella della lista d'attesa.
- **«Promemoria 1 ora prima»**: circa un'ora prima dell'inizio.
- **«Notifica di cancellazione»**: quando una tua prenotazione viene annullata, rifiutata o annullata per check-in mancato.

### 10.5 Privacy e dati personali

Nella sezione **«Privacy e dati personali»**:

- apri l'informativa privacy e i termini di servizio e vedi i consensi che hai dato;
- attivi o disattivi le «Comunicazioni promozionali»;
- premi **«Scarica i miei dati (JSON)»** per avere una copia dei tuoi dati;
- con **«Elimina il mio account»** chiedi la cancellazione: per confermare devi scrivere la tua email. L'operazione è irreversibile: i tuoi dati vengono resi anonimi e le prenotazioni future annullate.

---

## 11. App sul telefono (PWA)

Cadenza è una **Progressive Web App**: si installa sul telefono dal browser, senza passare per App Store o Play Store. Spesso è Cadenza stessa a proporlo con il riquadro «Installa Cadenza».

### 11.1 Android (Chrome)

1. Apri Cadenza in Chrome.
2. Premi «Installa» nel riquadro «Installa Cadenza», oppure apri il menu di Chrome (tre puntini in alto a destra) e scegli l'installazione dell'app.
3. Conferma. L'icona di Cadenza appare nella home come una vera app.

### 11.2 iPhone / iPad (Safari)

1. Apri Cadenza in Safari.
2. Tocca il pulsante «Condividi» (il quadrato con la freccia).
3. Scorri e tocca **«Aggiungi alla schermata Home»**.

Senza connessione Cadenza mostra in alto l'avviso «Sei offline». Per prenotare, annullare o fare check-in serve la rete.

---

## 12. Bot di messaggistica (opzionale)

Se il Conservatorio ha attivato un bot (Telegram, WhatsApp, Signal o email), puoi consultare e prenotare le aule scrivendo dei comandi in chat.

Per collegare il tuo account:

1. Vai in Profilo → sezione **«Bot messaging»** e premi **«Genera codice»**.
2. Apri la chat del bot e invia esattamente il messaggio che Cadenza ti mostra (`bind` seguito dal codice). Il codice vale 10 minuti.
3. Il bot risponde con la conferma. Il collegamento compare nella sezione «Bot messaging», da dove puoi anche revocarlo.

Alcuni comandi del bot:

| Comando                       | A cosa serve                                                 |
| ----------------------------- | ------------------------------------------------------------ |
| `/help`                       | La guida completa dei comandi.                               |
| `/aule`                       | L'elenco delle aule prenotabili, con il loro codice.         |
| `/oggi`, `/domani`, `/agenda` | Le prenotazioni del giorno.                                  |
| `/libere ven 14-15`           | Le aule libere in un giorno e una fascia oraria.             |
| `/book`                       | Prenota passo per passo: sede, aula, quando, tipo, conferma. |
| `/list`                       | Le tue prenotazioni future.                                  |
| `/cancel 142`                 | Annulla la prenotazione con quel numero.                     |

Il bot applica le stesse regole del sito. I promemoria e le conferme continuano ad arrivare via email.

---

## 13. Lingue dell'interfaccia

Cadenza è disponibile in 5 lingue:

- 🇮🇹 Italiano
- 🇬🇧 English
- 🇪🇸 Español
- 🇩🇪 Deutsch
- 🇫🇷 Français

Cambia lingua dal menu con il globo, in alto (mostra la sigla della lingua attiva, per esempio «IT»). La scelta resta memorizzata in quel browser. Pagine, messaggi di conferma ed errori compaiono nella lingua scelta.

---

## 14. Cose che NON puoi fare (e perché)

Alcune funzioni di Cadenza sono **riservate a docenti o amministratori**: se non le vedi è normale, non è un errore.

| Funzione                                  | Riservata a        | Perché                                                                                                                                  |
| ----------------------------------------- | ------------------ | --------------------------------------------------------------------------------------------------------------------------------------- |
| **Monte Ore annuale**                     | Docenti            | Le ore di lezione vengono pianificate dal docente, non dallo studente.                                                                  |
| **Prenotazioni ricorrenti**               | Docenti (di norma) | Le regole iniziali non le consentono agli studenti; se provi, ricevi "Le prenotazioni ricorrenti non sono consentite per il tuo ruolo". |
| **Modificare una prenotazione già fatta** | Amministratori     | Tu la annulli e ne crei una nuova, anche con «Duplica».                                                                                 |
| **Approvazione prenotazioni e prestiti**  | Amministratori     | Le richieste per aule con approvazione e per gli strumenti le valuta la Direzione.                                                      |
| **Gestione utenti**                       | Amministratori     | Le modifiche all'email e agli account si fanno in Segreteria.                                                                           |
| **Import da Isidata**                     | Amministratori     | È un'operazione di massa, riservata all'amministrazione.                                                                                |
| **Leggere il manuale Docente / Admin**    | Docenti / Admin    | Contiene informazioni che a te non servono e potrebbero confondere.                                                                     |

---

## 15. Domande ricorrenti

**Posso prenotare un'aula per un mio compagno?**
No. Le prenotazioni sono nominative. Se dovete studiare insieme, ognuno prenota per sé oppure uno di voi prenota una sala prove a suo nome.

**Posso cambiare aula o orario a una prenotazione già fatta?**
Non direttamente. Annulla la prenotazione e creane una nuova: con «Duplica» hai già i dati compilati e cambi solo aula o orario.

**Quanto tempo prima posso prenotare?**
Dipende dalle regole del tuo Conservatorio: le trovi nel riquadro «Limiti del tuo ruolo», alla voce «Anticipo». Se provi a prenotare fuori da quel periodo, Cadenza te lo dice.

**Ho prenotato un'aula con approvazione: dove la vedo?**
In «Le mie prenotazioni», scheda «Future», con lo stato «In attesa di approvazione», e nel riquadro in Dashboard. Ricevi un'email quando viene approvata o rifiutata.

**Il Wi-Fi del Conservatorio non funziona e devo fare check-in.**
Il check-in funziona anche con la rete dati del telefono, a meno che il Conservatorio non abbia deciso di consentirlo solo dalla sua rete: in quel caso vedi «Check-in consentito solo dalla rete dell'istituto» e devi avvisare l'amministrazione.

**Mi è arrivata un'email di prenotazione annullata ma non ho annullato niente.**
Se avevi prenotato un'aula con check-in obbligatorio, probabilmente il check-in non è stato fatto in tempo: la prenotazione è fra le «Annullate» con l'etichetta «Senza check-in». La prossima volta scansiona il QR appena arrivi. In alternativa può averla annullata o rifiutata l'amministrazione.

**Ero in lista d'attesa ma lo slot non è più disponibile.**
Il tempo per confermare (di norma 30 minuti) è scaduto e lo slot è passato al prossimo in coda, oppure qualcuno lo ha prenotato nel frattempo.

**Posso prenotare aule di un altro edificio del mio Conservatorio?**
Sì, se l'istituto ha più sedi puoi prenotare in qualsiasi sede, salvo aule riservate ad alcuni ruoli o corsi.

**Ho cambiato corso di studio: cosa devo fare?**
Aggiorna il corso dal Profilo (§10.1) e avvisa la Segreteria. Da quel momento ti si applicano le regole del nuovo corso.

**Non vedo «Strumenti» e «I miei prestiti» nel menu: dove sono?**
Il modulo dei prestiti potrebbe non essere attivo nel tuo Conservatorio. Chiedi alla Segreteria.

**Non ricevo più le email di Cadenza.**
Controlla in Profilo → «Notifiche email» che l'interruttore «Ricevi email per le tue prenotazioni» sia acceso, e guarda nello spam.

**Posso usare Cadenza senza creare un account?**
No. Tutto in Cadenza richiede di essere registrati: è una piattaforma interna del Conservatorio.

---

> Per problemi tecnici (login, password, errori imprevisti) scrivi alla Segreteria. Per dubbi sul **regolamento** delle prenotazioni e dei prestiti riferisciti alla Direzione del tuo Conservatorio: Cadenza applica le regole ma non le decide.
