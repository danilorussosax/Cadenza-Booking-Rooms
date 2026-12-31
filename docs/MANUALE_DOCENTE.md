---
title: 'Cadenza · Manuale Docente'
subtitle: 'Guida pratica per docenti, collaboratori e contrattisti del Conservatorio'
author: 'Danilo Russo, docente del Conservatorio'
date: '11 dicembre 2026'
lang: it
---

# Cadenza · Manuale Docente

> **Versione**: 2.0 · **Data**: 11 dicembre 2026 · **Lingua**: italiano · **Formato stampa**: A4
> **Destinatari**: docenti titolari, supplenti, contrattisti, collaboratori e accompagnatori del Conservatorio
> **Prerequisiti**: account su una installazione Cadenza già attiva (te lo crea la Segreteria o ti registri al primo accesso)

---

## ⭐ Cosa cambia nelle ultime release (giugno – dicembre 2026)

- ⭐ **Portale dei servizi (dicembre 2026)**: nel caso di Monopoli, da consrota.it entri una volta sola con l'account del Conservatorio e apri Cadenza e Fermata (§2.1, §3).
- ⭐ **Cadenza 2.0 (11 dicembre 2026)**: Cadenza è stata riscritta con un nuovo motore, più veloce. Schermate e funzioni sono quelle di prima: non devi cambiare nulla. Se usi Google o Microsoft per entrare, il tuo ruolo può ora venire dai gruppi del tuo account istituzionale.
- ⭐ **Correzioni dopo la 1.23.2 (dicembre 2026)**: se hai attivato la verifica in due passaggi, Cadenza ti chiede il codice anche quando entri con Google o Microsoft (§2.1). Le prenotazioni **in attesa di approvazione** tornano visibili in **Le mie prenotazioni**, nella scheda **Future** (§5).
- **v1.23.2 — Sicurezza**: correzioni interne su password e account amministratore. Per te non cambia nulla.
- **v1.23.1 — Check-in e avvisi**: il codice segreto del QR di ogni aula non è più leggibile dall'app; i cartelli già stampati restano validi. Una prenotazione da approvare ora avvisa tutti gli amministratori, con il tuo nome. Se annulli due volte la stessa prenotazione (doppio clic) ricevi una sola email. Altri 25 messaggi d'errore sono tradotti nelle 5 lingue.
- **v1.23.0 — Messaggi tradotti**: i messaggi di conferma e di errore e le finestre di conferma compaiono nella lingua che hai scelto.
- **v1.22 — Fuso orario e Monte Ore**: promemoria, quote e statistiche seguono il fuso orario dell'istituto. Le lezioni create dal Monte Ore **non consumano le quote** delle prenotazioni libere (§8.9). Quando il piano è da rivalidare la griglia si blocca e restano consultabili solo i dati e lo storico (§9.6). La Dashboard mostra la finestra di check-in reale.
- **v1.21 — Anni accademici**: la Direzione prepara ogni anno in bozza e poi lo pubblica. Puoi compilare il piano solo per un anno **pubblicato** (§8.1).
- **v1.20 — Lista d'attesa e bacheca**: la lista d'attesa funziona anche dal link dell'email (§4.6); la **Bacheca avvisi** torna nella barra laterale; se la Direzione riapre date sospese, le lezioni cancellate non si riattivano da sole (§9.6).
- **v1.17 / v1.18 — Monte Ore con revisione e nuovi cartelli QR**: il piano annuale va approvato dal revisore, che assegna le aule e crea subito le prenotazioni. Ogni variazione successiva richiede una decisione del revisore e conta nel limite annuale (§8, §9). I cartelli QR delle aule mostrano sede, aula, codice e il termine del check-in (§6).
- **v1.16 — Calendario personale**: il link di sottoscrizione al calendario compare una sola volta, quando lo generi. Per ricopiarlo devi rigenerarlo (§12.4).

---

## Indice

- [§1. In due minuti](#1-in-due-minuti)
- [§2. Primo accesso](#2-primo-accesso)
- [§3. Dashboard e calendario](#3-dashboard-e-calendario)
- [§4. Prenotare un'aula](#4-prenotare-unaula)
- [§5. Le tue prenotazioni](#5-le-tue-prenotazioni)
- [§6. Check-in con QR code](#6-check-in-con-qr-code)
- [§7. Aule e dotazioni](#7-aule-e-dotazioni)
- [§8. Monte Ore — il piano annuale](#8-monte-ore--il-piano-annuale)
- [§9. Variazioni dopo l'approvazione](#9-variazioni-dopo-lapprovazione)
- [§10. Prestiti strumenti](#10-prestiti-strumenti)
- [§11. Avvisi e bacheca](#11-avvisi-e-bacheca)
- [§12. Profilo, notifiche e calendario personale](#12-profilo-notifiche-e-calendario-personale)
- [§13. App sul telefono (PWA)](#13-app-sul-telefono-pwa)
- [§14. Bot Telegram (opzionale)](#14-bot-telegram-opzionale)
- [§15. Lingue dell'interfaccia](#15-lingue-dellinterfaccia)
- [§16. Domande ricorrenti](#16-domande-ricorrenti)

---

## 1. In due minuti

Cadenza è la piattaforma del Conservatorio per **prenotare le aule** e gestire il **Monte Ore annuale**. Da un'unica interfaccia puoi:

- Prenotare studio, sala prove, sala concerti, aula didattica o ufficio.
- Metterti in **lista d'attesa** se l'aula che ti serve è occupata.
- Compilare e inviare il tuo **piano Monte Ore** per l'anno accademico.
- Chiedere **variazioni** (cambio orario, cambio aula, spostamento, cancellazione, nuova data) sulle lezioni già approvate.
- Richiedere **prestiti strumenti** dall'inventario dell'istituto.
- Leggere gli **avvisi** della Direzione filtrati per il tuo ruolo.
- Ricevere **promemoria via email** prima di ogni prenotazione.
- Installare l'app **sul telefono** (Android e iPhone).

Cadenza è in italiano, inglese, spagnolo, tedesco e francese; cambia lingua dal menu in alto.

---

## 2. Primo accesso

### 2.1 Login

**Dal portale (consigliato).** Se il tuo istituto ha attivato il **portale dei servizi**, puoi entrare da lì. L’esempio illustrato è Monopoli, `https://consrota.it`: accedi una volta sola con Google e apri i servizi disponibili. Se il portale non è configurato, accedi direttamente da Cadenza.

![Portale dei servizi: accesso con la casella «Sto usando un computer condiviso»](screenshots/portale-accesso.png)

1. Se il computer non è solo tuo (aula, segreteria, biblioteca), spunta **«Sto usando un computer condiviso»**. La scelta resta memorizzata su quel computer.
2. Premi **«Accedi con l'account del Conservatorio»** e scegli il tuo account istituzionale.
3. Si apre la tua pagina personale: premi **Cadenza** per le aule o **Fermata** per la modulistica.

![Pagina personale del portale con i servizi disponibili](screenshots/portale-servizi.png)

**Direttamente da Cadenza.** URL: `https://cadenza.tuoconservatorio.it/login` (l'URL esatto dipende dall'istituto — chiedilo alla Segreteria).

Se è attivo Google o Microsoft, il pulsante blu «Accedi con l'account del Conservatorio» è in evidenza. Con entrambi i provider attivi, il nome Google o Microsoft distingue i pulsanti. «Accedi con email» e «Registrati» sono sotto «Non hai un account istituzionale?». Se nessun provider è attivo, email e registrazione restano le opzioni principali.

Hai tre modi per entrare:

| Metodo                       | Quando usarlo                                                                 |
| ---------------------------- | ----------------------------------------------------------------------------- |
| **Email + password**         | Account creato dalla Segreteria; password ricevuta via email al primo invito. |
| **Google**                   | Se il Conservatorio ha attivato il login Google Workspace.                    |
| **Microsoft 365 / Entra ID** | Se il Conservatorio ha attivato il login Microsoft (account istituzionale).   |

«Accedi con email» apre il modulo classico:

![Form email + password](screenshots/login-email.png)

> **Verifica in due passaggi**: è facoltativa per i docenti e la attivi tu dal Profilo (§12.5). Quando è attiva, dopo la password Cadenza ti manda via email un codice di 6 cifre: lo inserisci nella schermata **Verifica in due passaggi** e clicchi **Verifica e accedi**. Il codice vale 10 minuti. Il codice ti viene chiesto **anche quando entri con Google o Microsoft**. Se non ricevi l'email, clicca **Non hai ricevuto l'email? Invia un nuovo codice**; se non hai accesso alla posta, usa **Usa un recovery code**.

> **Accesso con Microsoft**: se l'istituto ammette account Microsoft di più organizzazioni, entri con Microsoft solo se il tuo account Cadenza è già collegato al tuo account Microsoft. Altrimenti vedi il messaggio «Questo account non può essere collegato in modo sicuro…»: entra con email e password oppure contatta l'amministrazione.

### 2.2 Cosa fare se non hai una password

Se non hai mai ricevuto la password:

1. Chiedi alla Segreteria di invitarti (ti arriverà via email un link).
2. In alternativa scegli «Registrati» nella pagina di login: compila i tuoi dati e attendi che la Segreteria approvi il tuo account.

### 2.2-bis Password dimenticata

Se hai la password ma non te la ricordi più, non serve la Segreteria — risolvi da solo in 1 minuto:

1. Apri la pagina di login.
2. Sotto il bottone "Accedi", clicca su **"Password dimenticata?"**.
3. Inserisci la tua email e clicca **"Invia link di reset"**.
4. Riceverai entro pochi secondi un'email con un bottone "**Reimposta password**". Cliccalo (link valido **1 ora**, utilizzabile **una sola volta**).
5. Scegli la nuova password (minimo 10 caratteri, almeno una maiuscola e un numero) e confermala.
6. Vieni reindirizzato al login: accedi con la nuova password.

> **Sicurezza:** dopo il cambio password, **tutte le sessioni attive vengono disconnesse** (anche su altri dispositivi). Dovrai rifare il login ovunque. Se l'email non arriva entro qualche minuto, controlla lo spam o riprova dopo un po' (per evitare flood l'invio è limitato).
>
> **Privacy:** se l'email che inserisci non corrisponde ad alcun account, il sistema ti mostra comunque "abbiamo inviato il link" — è una scelta voluta per impedire a malintenzionati di scoprire quali email sono registrate.

### 2.3 Completamento del profilo (solo al primo accesso)

Se al primo accesso compare «Completa il profilo», scegli «Docente», indica il corso di studio (obbligatorio in questa schermata) e salva. Non serve la matricola. Un profilo già associato al ruolo docente può non richiedere questo passaggio.

![Pagina di completamento profilo](screenshots/complete-profile.png)

Se il profilo è ancora in attesa, la Segreteria deve approvarlo prima che tu possa accedere alla **Dashboard**.

---

## 3. Dashboard e calendario

La Dashboard è la tua "home" dentro Cadenza. Mostra:

- Il calendario delle aule del **giorno selezionato** (oppure di 3 giorni affiancati, vedi sotto).
- La tua **prossima prenotazione**.
- I **template di prenotazione rapida** ("Quick book") se ne hai salvato qualcuno.
- Le card che ti chiedono un'azione, quando servono: **Check-in richiesto** (§6), **Sei in coda d'attesa** (§4.6), **Prenotazioni in attesa di approvazione** (§4.3).

### 3.1 Vista 1 giorno (default)

![Dashboard — vista calendario "1 giorno" (default)](screenshots/dashboard-overview.png)

Le aule sono in colonna, le ore in riga (slot da 30 min). Colori:

- 🟦 **Blu**: prenotazione tua;
- 🟪 **Viola**: prenotazione di un altro utente (non disponibile);
- 🟩 **Verde tenue**: slot libero.

Click su uno slot libero ti porta direttamente al form di prenotazione, con orario e aula pre-compilati.

### 3.2 Vista 3 giorni

In alto a destra c'è un toggle "1 giorno · 3 giorni". Cambiandolo vedi tre colonne giorno affiancate, utile per pianificare la settimana o cercare aule libere.

![Dashboard — vista calendario "3 giorni" affiancati](screenshots/dashboard-calendario-3giorni.png)

> La preferenza tra "1 giorno" e "3 giorni" viene **ricordata sul tuo browser**: la prossima volta che apri Cadenza ritrovi la stessa vista.

### 3.3 Frecce di navigazione

Le frecce `‹` `›` accanto al titolo del giorno si comportano coerentemente con la vista attiva: in modalità "1 giorno" spostano di un giorno, in modalità "3 giorni" spostano di tre. Il bottone "Oggi" riporta al giorno corrente.

### 3.4 Sidebar

A sinistra trovi la sidebar con le aree principali:

- 🏠 **Dashboard** (la home)
- 📅 **Prenota** — apre il calendario di prenotazione
- 📋 **Le mie prenotazioni** — future, passate e annullate
- 📢 **Bacheca avvisi** — le comunicazioni della Direzione
- ⏱ **Monte ore** — il tuo piano annuale
- 🎵 **Aule** — la directory degli spazi
- 🎻 **Strumenti** — l'inventario per i prestiti (se attivo)
- 📦 **I miei prestiti** — le tue richieste e i prestiti in corso
- 📖 **Manuale** — questa guida, dentro l'app

Il **Profilo** (anagrafica, password, notifiche, verifica in due passaggi) si apre dal menu con il tuo nome, in alto a destra. Dallo stesso menu scegli «Esci»: dopo un accesso Google torni al portale, se configurato; negli altri casi torni alla pagina di login Cadenza. Questo pulsante chiude solo Cadenza: portale e Google restano aperti.

**Per chiudere tutto**, soprattutto su un computer condiviso, se usi il portale di Monopoli, premi «Esci» anche lì:

| Casella «computer condiviso» | Cosa chiude «Esci» nel portale                                                   |
| ---------------------------- | -------------------------------------------------------------------------------- |
| Vuota                        | Portale, Cadenza e Fermata. Google resta aperto.                                 |
| Spuntata                     | Portale, Cadenza, Fermata e **tutti** gli account Google aperti in quel browser. |

Se avevi dimenticato la casella, dopo l'uscita il portale avvisa che Google è ancora aperto e offre il link per chiuderlo.

---

## 4. Prenotare un'aula

URL: `/booking` (o click sulla cella libera nel calendario, oppure "Prenota" nella sidebar).

![Pagina di prenotazione — selezione aula + slot 30 min](screenshots/booking-page.png)

### 4.1 Il form

| Campo                  | Cosa fa                                                                                                      |
| ---------------------- | ------------------------------------------------------------------------------------------------------------ |
| **Aula**               | Scegli dal menu raggruppato per edificio. Le aule "non prenotabili" o "non per il tuo ruolo" sono nascoste.  |
| **Data**               | Date picker. Massimo l'anticipo concesso dalla regola del tuo ruolo (default 60 giorni per i docenti).       |
| **Inizio / Fine**      | Slot a 30 minuti. Durata fra il minimo e il massimo previsti per il tuo ruolo (default 30–240 min).          |
| **Tipo di attività**   | Lezione · Studio individuale · Prova · Concerto. Influenza alcune quote (es. concerti sono limitati di più). |
| **Titolo (opzionale)** | Testo libero. Es. "Lezione pianoforte 3°".                                                                   |
| **Note (opzionale)**   | Eventuali requisiti o annotazioni.                                                                           |

Con **Ripeti settimanalmente** crei una serie (es. ogni lunedì fino a una data): Cadenza ti mostra quante prenotazioni creerà e può saltare in automatico le date in conflitto.

### 4.2 Quando una prenotazione viene rifiutata

Cadenza controlla, in ordine:

1. **Tu sei attivo e approvato** (lo sei se sei loggato).
2. L'**aula è prenotabile** (non disattivata).
3. **Non c'è già un'altra prenotazione** sull'aula in quella fascia oraria.
4. **Tu non hai già un'altra prenotazione** in un'altra aula nella stessa fascia (un docente non può essere in due posti).
5. **Le regole** per il ruolo "docente" (max ore/settimana, durata massima, finestra oraria, cooldown) sono rispettate.
6. **Le quote** specifiche (per tipo aula, stanza, edificio) sono rispettate.
7. Nessuna **eccezione attiva** copre quella fascia (es. aula in ristrutturazione, festa patronale, sessione esami).

Se uno dei controlli fallisce, vedi un messaggio leggibile in cima al form, tipo:

> _Hai superato le ore settimanali consentite (30/30). Riprova la prossima settimana._

Se l'aula è già occupata, Cadenza ti propone le **Alternative disponibili** (stessa aula poco prima o poco dopo, aula simile, giorno successivo): clicca un'alternativa e conferma. Se non ci sono alternative, ti propone la lista d'attesa (§4.6).

### 4.3 Aule che richiedono approvazione

Alcune aule (sala concerti, auditorium, sale di rappresentanza) richiedono l'approvazione dell'amministrazione. Quando le prenoti:

1. La tua richiesta entra in stato **"In attesa di approvazione"**.
2. Tutti gli amministratori ricevono un'email con il tuo nome e la tua email.
3. Tu ricevi un'email quando la richiesta viene **approvata** o **rifiutata**.
4. Solo dopo l'approvazione la prenotazione è definitiva.

Finché aspetti, la richiesta compare in **Le mie prenotazioni**, scheda **Future**, con l'etichetta **In attesa di approvazione**. In Dashboard trovi anche la card **Prenotazioni in attesa di approvazione** con il pulsante **Vedi tutte**.

![Le mie prenotazioni — una richiesta «In attesa di approvazione» fra le future](screenshots/booking-pending.png)

### 4.4 Quick book (template)

Se prenoti regolarmente la stessa aula nello stesso orario (es. lezione lunedì 14-16 in Aula 12), puoi salvare un **template**. Nel form di prenotazione, dopo aver scelto aula e orario, clicca **Salva come template**, dagli un nome (es. "Lezione lunedì") e spunta **Mostra nel "Quick book" del Dashboard** (al massimo 3 template). Dalla card **Quick book** della Dashboard un click prenota la prossima occorrenza del giorno scelto.

> **Differenza con il Monte Ore**: il Quick book è per prenotazioni occasionali ricorrenti. Per le **lezioni annuali** che ripeti ogni settimana per tutto l'anno accademico, usa il **Monte Ore** (§8): è pensato apposta.

### 4.5 ⭐ Scheda concerto (per prenotazioni di tipo `concerto`)

Quando hai una prenotazione di tipo **"Concerto"**, nella sua riga in **Le mie prenotazioni** trovi il pulsante **Scheda concerto**. Apre un piccolo form per dare un nome all'evento e farlo apparire sull'Infopoint del Conservatorio (gli schermi di corridoi, ingresso, atrio).

Campi disponibili:

| Campo                     | Obbligatorio            | A cosa serve                                                                                                       |
| ------------------------- | ----------------------- | ------------------------------------------------------------------------------------------------------------------ |
| **Titolo**                | Sì                      | Comparirà in grande sulla slide dell'Infopoint                                                                     |
| **Tipologia evento**      | Sì (default `Concerto`) | Determina il colore del badge: Concerto · Saggio · Masterclass · Conferenza · Lezione aperta                       |
| **Descrizione breve**     | No                      | Sottotitolo sotto al titolo principale (max 500 caratteri). Es. _"Musiche di Bach e Schumann per pianoforte solo"_ |
| **Lingua**                | No                      | Bandierina opzionale, utile per masterclass internazionali (IT · EN · FR · DE · ES)                                |
| **Esecutori e strumenti** | No                      | Una riga per esecutore — appaiono come elenco sulla slide                                                          |
| **Autori e programma**    | No                      | Una riga per brano — idem                                                                                          |
| **Locandina**             | No                      | PNG, JPG o WEBP verticale. Si carica dopo aver salvato la scheda. Se assente, viene usata una locandina di default |

> **Consiglio operativo**: compila almeno **titolo + tipologia + locandina** appena hai prenotato la sala: prima la compili, prima la comunità del Conservatorio sa cosa sta arrivando.

### 4.6 Lista d'attesa

Se l'aula che vuoi è già prenotata e Cadenza non trova alternative, si apre la finestra **Aula già prenotata**. Clicca **Sì, mettimi in coda**: ricevi la conferma con la tua posizione in coda.

Se chi ha prenotato annulla:

1. Il primo in coda riceve un'email con il link per confermare.
2. Hai **30 minuti** per confermare (il tempo può essere diverso nel tuo istituto). Il conto alla rovescia compare nella card **Sei in coda d'attesa** della Dashboard: «È il tuo turno · scade tra N minuti».
3. Clicca **Conferma**: la prenotazione diventa tua. Se l'aula richiede approvazione, la richiesta passa in **In attesa di approvazione**.
4. Se non confermi in tempo, il turno passa al successivo in coda.

Il link dell'email apre la stessa card, anche dal telefono. Per rinunciare clicca **Esci dalla coda**.

![Dashboard — card «Sei in coda d'attesa» con il turno da confermare](screenshots/waitlist-offer.png)

---

## 5. Le tue prenotazioni

URL: `/my-bookings`

![Le mie prenotazioni — tab future, passate, annullate](screenshots/my-bookings.png)

Tre schede, ognuna con il numero di prenotazioni:

| Scheda        | Cosa contiene                                                                                                                               |
| ------------- | ------------------------------------------------------------------------------------------------------------------------------------------- |
| **Future**    | Prenotazioni confermate e richieste **in attesa di approvazione** non ancora concluse, dalla più vicina. Comprese le lezioni del Monte Ore. |
| **Passate**   | Prenotazioni concluse, comprese le richieste mai approvate ormai trascorse. Utile per verificare le ore svolte.                             |
| **Annullate** | Prenotazioni che hai annullato tu, che ha annullato la Direzione o che sono state annullate per mancato check-in.                           |

In alto trovi **Nuova prenotazione** ed **Esporta iCal**, che scarica un file `.ics` con le prenotazioni dei prossimi 90 giorni da importare in Google Calendar, Outlook o Apple Calendar.

### 5.1 Azioni per ogni prenotazione

| Azione              | Quando disponibile                                                                                                                                   |
| ------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------- |
| **Annulla**         | Sulle prenotazioni confermate. Puoi indicare una motivazione facoltativa. Va fatto entro il termine del tuo ruolo (default 2 ore prima dell'inizio). |
| **Duplica**         | Crea una nuova prenotazione con stessa aula, tipo e dettagli, spostata di 7 giorni: correggi la data se serve.                                       |
| **Scheda concerto** | Solo per le prenotazioni di tipo Concerto (§4.5).                                                                                                    |

Non puoi modificare una prenotazione esistente: annullala e creane una nuova (o usa **Duplica**). Lo stesso vale dalla pagina **Prenota**: cliccando su una tua prenotazione puoi annullarla; cliccando su quella di un altro vedi i dettagli in sola lettura.

### 5.2 Mancato check-in

Se l'aula richiede il check-in e non lo fai entro la tolleranza (default 15 minuti dall'inizio, vedi §6), la prenotazione viene **annullata automaticamente**, l'aula torna libera e ricevi un'email. La prenotazione finisce fra le **Annullate** con l'etichetta **Senza check-in**.

---

## 6. Check-in con QR code

> **Cos'è**: una "presentazione all'aula" che conferma che ci sei davvero. Il sistema lo richiede per evitare il fenomeno del "ghost booking" (aule prenotate ma vuote, mentre altri non trovano posto).

### 6.1 Come funziona

In ogni aula con check-in c'è un **cartello** vicino alla porta. Riporta il nome del Conservatorio, il QR code, la sede, il nome dell'aula, il codice aula e un avviso con il termine per fare il check-in.

![Cartello QR dell'aula, pronto per la stampa](screenshots/qr-code-aula.png)

1. Arrivi in aula all'orario della prenotazione.
2. Apri la fotocamera del telefono e inquadri il QR.
3. Si apre la pagina **Check-in presenza** con le tue prenotazioni in quell'aula.
4. Clicca **Conferma presenza**. Compare «Check-in registrato».

![Pagina «Check-in presenza» dopo la scansione del QR](screenshots/checkin-page.png)

> Devi essere **loggato** in Cadenza sul telefono. Se non lo sei, Cadenza ti chiede di accedere e poi ti riporta alla pagina del check-in.

Quando una tua prenotazione aspetta il check-in, in Dashboard compare anche la card **Check-in richiesto** con il nome dell'aula. La card è solo un promemoria: la presenza si conferma **solo inquadrando il QR** fuori dall'aula, quindi non si può fare il check-in da casa.

### 6.2 Finestra di check-in e annullamento automatico

- Il check-in apre **5 minuti prima** dell'inizio.
- Si chiude **15 minuti dopo** l'inizio.
- Oltre, la prenotazione viene **annullata automaticamente** e ti arriva un'email di notifica.

I minuti esatti li decide l'istituto: la pagina di check-in e il cartello riportano sempre i valori in uso. Il check-in vale anche per le **lezioni create dal Monte Ore**, se l'aula lo richiede.

> La Direzione può limitare il check-in alla rete del Conservatorio: in quel caso da casa o dalla rete mobile vedi il messaggio «Check-in consentito solo dalla rete d'istituto».

### 6.3 Aule senza check-in obbligatorio

Alcune aule (uffici, sale di rappresentanza, sale prove "fidate") possono avere il check-in **disattivato** dalla Direzione. In quel caso non c'è nessun cartello QR e nessun annullamento automatico: il fatto stesso di aver prenotato basta. Se apri la pagina di check-in di una di queste aule, Cadenza ti avvisa che il check-in non è richiesto.

---

## 7. Aule e dotazioni

URL: `/rooms`

![Pagina Aule — sezioni espandibili per edificio](screenshots/rooms-grouped.png)

Directory degli spazi del Conservatorio, **raggruppata per edificio**:

- Ogni edificio è una **sezione espandibile** con il proprio colore distintivo.
- Per ogni aula vedi: nome + codice, capienza, tipologia, dotazioni principali (pianoforte, leggii, mixer, …), foto e bottone "Prenota".
- Lo stato espanso/collassato di ogni gruppo viene ricordato per la sessione.

Usa questa pagina quando:

- Vuoi vedere **quali aule hanno il pianoforte a coda** (filtra per dotazione).
- Stai cercando un'aula con una **capienza specifica** (es. masterclass per 30 persone).
- Vuoi controllare la **foto** di un'aula che non hai mai usato.

> **Differenza con la Dashboard**: la Dashboard mostra **chi sta usando** le aule **adesso**. La pagina Aule mostra **com'è fatta** ogni aula a prescindere dall'occupazione.

---

## 8. Monte Ore — il piano annuale

URL: `/monte-ore` (voce **Monte ore** della sidebar, riservata a docenti e amministratori)

> **Cos'è il Monte Ore**: è il **piano annuale di insegnamento**. Lo prepari tu, lo invii al coordinatore della didattica e, dopo l'approvazione, Cadenza crea da solo tutte le prenotazioni delle tue lezioni.

Nella 2.0 il revisore può essere un amministratore o un Delegato della direzione con il permesso di decidere sul Monte Ore. Se anche tu hai quel permesso, un altro revisore deve decidere sul tuo piano. Il pulsante **Invia al coordinatore** resta lo stesso.

Le ore dipendono dal tuo contratto:

| Contratto                         | Ore annuali                                                                  |
| --------------------------------- | ---------------------------------------------------------------------------- |
| **Cattedra intera (titolare)**    | Esattamente 324                                                              |
| **Tempo definito**                | Più di zero, fino a 162 (o fino al valore più basso fissato dalla Direzione) |
| **Collaborazione**                | Esattamente le ore fissate dalla Direzione nella tua utenza                  |
| **Altri contratti dell'istituto** | Le ore e la regola (esatte, al massimo o almeno) scelte dalla Direzione      |

Le lezioni vanno distribuite su **2–4 giorni a settimana**, salvo esenzione (§8.5).

### 8.1 Anno accademico e finestra di invio

Cadenza sceglie da solo l'anno accademico su cui lavori, in quest'ordine:

1. **Anno avviato dall'amministrazione**, se la Direzione ne ha avviato uno.
2. **Anno prossimo**, se la sua finestra di invio è aperta (es. il 20 settembre 2026 vedi `2026/2027`, non `2025/2026`).
3. **Anno in corso**, negli altri casi.

Quando non lavori sull'anno in corso, o quando l'anno è stato avviato dalla Direzione, in cima alla pagina compare un banner:

```
[ i ] Stai compilando il monte ore per l'AA 2026/2027 (prossimo)
      La finestra di inserimento è attualmente aperta.
```

Se l'anno è stato avviato dalla Direzione, il banner dice **(attivato dall'amministrazione)**.

Puoi lavorare solo su un anno **pubblicato**. Se la Direzione lo sta ancora preparando, vedi: «L'anno accademico non è ancora disponibile per la compilazione. Attendi la pubblicazione da parte dell'amministrazione.» Se manca il calendario didattico, al posto della griglia vedi un avviso: torna quando la Direzione lo avrà pubblicato.

**Finestra di invio.** La Direzione fissa un periodo (es. 15 settembre – 15 ottobre) in cui puoi inviare il piano. Puoi preparare pattern e griglia anche prima, ma il pulsante di invio funziona solo dentro la finestra. Fuori dalla finestra vedi il blocco «Sei fuori dalla finestra di inserimento del monte ore».

**Deroga individuale (subentro tardivo).** Se entri in servizio a finestra chiusa (nomina di novembre, supplenza a stagione iniziata), chiedi alla Direzione una **deroga**: fissa una data limite, giorno compreso, entro cui puoi inviare. La deroga vale solo per te.

### 8.2 Com'è fatta la pagina

Dall'alto in basso trovi:

1. **Intestazione** con lo stato del piano (§8.7) e il pulsante **Invia al coordinatore** (o **Reinvia** dopo un rifiuto).
2. **Banner** informativi: anno accademico, soglia personalizzata, piano da rivalidare, cosa manca per l'invio.
3. **Anno accademico**: **Inizio validità** e **Fine validità** del piano, **Ore totali (calcolate)** rispetto al tuo contratto, **Note al coordinatore (opzionale)**.
4. **Pianificazione settimanale** (Sezione A): la tua settimana tipo.
5. **Griglia annuale** (Sezione B): tutte le settimane dell'anno, con le date che selezioni.

Le ore totali sono **verdi** con la scritta «✓ Piano conforme al contratto» quando rispettano il contratto, **ambra** con l'obiettivo da raggiungere negli altri casi.

### 8.3 La settimana tipo (Sezione A)

Nella card **Pianificazione settimanale** clicca **Aggiungi fascia**. Si apre **Nuova fascia oraria**:

| Campo                          | Cosa metti                                                                           |
| ------------------------------ | ------------------------------------------------------------------------------------ |
| **Giorno**                     | Da lunedì a sabato (la domenica non è un giorno di didattica e non entra in griglia) |
| **Inizio / Fine**              | Orario della fascia                                                                  |
| **Aula preferita (opzionale)** | Un'aula, oppure "— qualunque —": il coordinatore conferma o riassegna l'aula         |
| **Tipo attività**              | Lezione · Studio individuale · Prova · Concerto                                      |
| **Etichetta (opzionale)**      | Testo libero (es. "Pianoforte 3°", "Solfeggio biennio")                              |

Aggiungi tutte le fasce della tua settimana. Le vedi in tabella:

```
  Giorno     Orario       Aula preferita       Tipo       Attività
  ───────    ──────────   ──────────────────   ────────   ─────────────
  Lunedì     14:00–17:00  Aula 12 · Storico    Lezione    Pianoforte 3°
  Mercoledì  14:00–17:00  Aula 12 · Storico    Lezione    Pianoforte 3°
  Venerdì    09:00–12:00  Aula 5 · Storico     Lezione    Pianoforte 1°
```

Con la matita modifichi una fascia, con il cestino la elimini. Se la fascia ha date selezionate in griglia, Cadenza non la elimina: prima deselezionale.

Regole del pattern:

- Da **2 a 4 giorni diversi** della settimana (salvo esenzione, §8.5).
- Nello stesso giorno le fasce non devono sovrapporsi.
- Se la Direzione li ha configurati, valgono i **vincoli giornalieri**: un massimo di ore di lezione al giorno (es. 9 ore) e una pausa obbligatoria dopo un certo numero di ore consecutive (es. 30 minuti dopo 7 ore). Due fasce separate da una pausa più breve contano come un unico blocco.

### 8.4 La griglia annuale (Sezione B)

Quando il pattern è pronto, clicca **Rigenera dalla Sezione A**. Cadenza riporta il pattern su tutte le settimane del calendario didattico. Se cambi di nuovo il pattern, clicca ancora **Rigenera dalla Sezione A**: le date già selezionate restano selezionate. Se la modifica toglie date che avevi selezionato, Cadenza ti chiede conferma.

La griglia ha una riga per settimana, le colonne da lunedì a sabato e il totale ore della settimana:

- 🟦 **Blu**: data selezionata (la conti nel piano).
- ⬜ **Tratteggiata**: data disponibile ma non selezionata.
- 🟥 **Rossa**: data bloccata, con il motivo (festività, vacanze, sessione d'esame, sospensione della didattica, prima dell'inizio o dopo la fine delle lezioni).

Le settimane interamente sospese (es. vacanze di Natale) non compaiono.

Dopo la rigenerazione le date nuove sono **non selezionate**. Le selezioni puoi farle in due modi:

- **Una alla volta**: clicca una cella per selezionarla o deselezionarla. Il totale in alto si aggiorna subito.
- **Per periodo**: imposta **Inizio** e **Fine**, scegli un giorno della settimana (o **Tutti i giorni**) e clicca **Seleziona date** o **Deseleziona date**.

Così puoi saltare intere settimane (trasferte, masterclass, scambi Erasmus) e arrivare alle ore esatte del contratto.

> Se dopo l'invio o l'approvazione la Direzione blocca nuove date (per esempio una sessione d'esame), quelle celle diventano rosse. Cosa succede al tuo piano è spiegato in §9.6.

### 8.5 Soglia personalizzata ed esenzioni

La Direzione può impostarti ore individuali (contratto orario, collaborazione, altri contratti) e può esentarti dal vincolo dei 2–4 giorni. In quel caso in cima alla pagina vedi un banner:

![Banner soglia Monte Ore personalizzata](screenshots/monteore-docente-banner.png)

Il banner riporta la soglia («Soglia Monte Ore personalizzata: 60 ore/anno»), il tipo di contratto e se il vincolo 2-4 giorni/settimana è **applicato** o **NON applicato**. Esempi:

| Esempio                      | Ore   | Vincolo 2–4 giorni                                 |
| ---------------------------- | ----- | -------------------------------------------------- |
| Contratto orario 60 h        | 60 h  | Non applicato (puoi concentrare tutto in 1 giorno) |
| Laboratorio musica d'insieme | 120 h | Applicato                                          |
| Accompagnatore concertistico | 30 h  | Non applicato                                      |

> Non puoi cambiare tu la soglia: contatta la Direzione. Per la cattedra intera le ore restano sempre 324; per il tempo definito non possono superare 162.

### 8.6 Inviare il piano

Quando hai compilato pattern e griglia, clicca **Invia al coordinatore**. Il pulsante è attivo solo se il piano è pronto. Se manca qualcosa, sopra il riepilogo compare il riquadro **Per inviare la proposta al coordinatore:** con i problemi da risolvere. Passando il mouse sul pulsante disattivato vedi il primo.

Messaggi tipici:

- «Sei fuori dalla finestra di inserimento del monte ore» (§8.1).
- «Imposta il pattern settimanale prima di inviare».
- «Rigenera la griglia dopo aver modificato il pattern».
- «Il piano richiede da 2 a 4 giorni settimanali».
- «Il piano deve contenere esattamente 324 ore annuali (attuali: …)», «Il contratto consente al massimo 162 ore annuali», «Seleziona almeno una data di didattica».
- Vincoli giornalieri, per esempio «Lunedì: 10h totali superano il massimo di 9h giornaliere» oppure «Mercoledì: 8h consecutive richiedono una pausa di almeno 30 minuti dopo 7h».
- «Fasce sovrapposte il …».

Correggi un problema alla volta: il riquadro si aggiorna e mostra il successivo. Quando sparisce, il pulsante si attiva.

Dopo l'invio compare «Proposta inviata al coordinatore» e il piano passa in **In attesa di approvazione**. Da quel momento non puoi più cambiare pattern e griglia.

### 8.7 Stati del piano

| Stato (etichetta)             | Cosa significa per te                                                                                                                         |
| ----------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------- |
| **Bozza**                     | Stai compilando. Puoi modificare quante volte vuoi.                                                                                           |
| **In attesa di approvazione** | L'hai inviato. Aspetti la decisione del coordinatore. Non puoi modificarlo.                                                                   |
| **Rifiutata**                 | Il coordinatore l'ha rifiutato con un motivo. Correggi e clicca **Reinvia** (§8.8).                                                           |
| **Prenotazioni create**       | Il piano è operativo: le prenotazioni delle lezioni sono create e le trovi in **Le mie prenotazioni**. Si cambia solo con le variazioni (§9). |
| **Approvata**                 | Riguarda solo i piani approvati in passato senza prenotazioni: l'amministrazione li rende operativi.                                          |

> **Approvazione e prenotazioni**: quando il coordinatore approva, assegna le aule definitive e crea tutte le prenotazioni nella stessa operazione. Il piano passa direttamente a **Prenotazioni create**. Se un'aula è in conflitto, non viene creata nessuna prenotazione e il piano resta in attesa finché il coordinatore non risolve.

### 8.8 Piano rifiutato o riportato in bozza

- **Rifiutato**: vedi il riquadro rosso «Proposta rifiutata.» con il motivo. Le tue fasce e le tue date restano. Quando modifichi qualcosa il piano torna in bozza; poi clicca **Reinvia**.
- **Riportato in bozza dal coordinatore**: invece di rifiutare, il coordinatore può restituirti il piano per una correzione mirata. Il piano torna in **Bozza** e vedi il banner rosso **Proposta da rivalidare** con la sua motivazione, per esempio:

```
[!] Proposta da rivalidare
    L'aula 12 il martedì è già occupata: scegli un'altra aula.
```

Fai le modifiche e clicca di nuovo **Invia al coordinatore**.

> Se dopo l'invio ti accorgi di un errore, non puoi correggerlo da solo: parla con il coordinatore. Può rifiutare il piano o riportarlo in bozza; in entrambi i casi il tuo lavoro resta.

### 8.9 Dopo l'approvazione: le lezioni in calendario

Con lo stato **Prenotazioni create** vedi il messaggio «Prenotazioni create automaticamente in base alla tua proposta — le trovi nella pagina Le mie prenotazioni.», con il numero di prenotazioni create.

- Le lezioni del piano compaiono fra le **Future** di **Le mie prenotazioni**.
- Cadenza le crea e le annulla **senza mandarti un'email per ogni lezione**.
- Occupano aula e orario come ogni prenotazione, ma **non consumano le quote** delle tue prenotazioni libere (ore settimanali, prenotazioni attive).
- Se l'aula richiede il check-in, fallo anche per le lezioni del piano (§6).

Per cambiare una lezione da qui in poi usa le variazioni (§9).

---

## 9. Variazioni dopo l'approvazione

Dopo l'approvazione ogni cambiamento è una **richiesta di variazione**, che il revisore deve decidere. Il piano e le prenotazioni restano invariati fino alla decisione.

### 9.1 Il limite annuale di richieste

Sopra la griglia trovi il riquadro con **Richieste inviate: X/N · Disponibili: Y**.

- Il limite lo fissa la Direzione per ogni anno accademico (di norma 3; può essere anche zero).
- **Ogni richiesta inviata consuma una unità**, anche se poi viene rifiutata.
- Una richiesta con più modifiche conta **una sola volta**: raggruppa le modifiche.
- Quando le richieste disponibili sono finite, il pulsante **Richiedi variazione** si disattiva.

Per i piani approvati prima del nuovo sistema il contatore parte dall'attivazione del nuovo sistema; lo storico precedente resta consultabile.

### 9.2 Richiedere una variazione

1. Clicca **Richiedi variazione** (oppure **Richiedi nuovo giorno**, o una cella della griglia): si apre la finestra **Richiedi variazione**.
2. In **Modifica** scegli il tipo:
   - **Cambia orario** — nuovo orario per una lezione;
   - **Cambia aula** — un'altra aula per una lezione;
   - **Sposta lezione** — da una data a una data libera della griglia;
   - **Cancella lezione** — toglie una lezione;
   - **Aggiungi lezione nel calendario** — riattiva una data della griglia non selezionata;
   - **Nuova data** — una lezione in una data o un orario fuori dal pattern, con aula preferita facoltativa.
3. In **Lezione da modificare** scegli la data (per **Nuova data** inserisci data, inizio, fine e aula).
4. Con **Aggiungi modifica** inserisci altre operazioni nella stessa richiesta.
5. Controlla la riga **Ore annuali risultanti (anteprima)**.
6. Scrivi la **Motivazione** (obbligatoria) e clicca **Invia richiesta**.

> **Contratti con ore esatte** (cattedra intera, collaborazione): se cancelli una lezione devi recuperarla **nella stessa richiesta** (per esempio **Cancella lezione** + **Nuova data**), altrimenti il totale non torna e la richiesta viene rifiutata dal sistema.

### 9.3 Spostare una singola lezione

Sulle celle blu della griglia c'è il pulsante **⋮** (Opzioni spostamento). Apre la finestra **Spostamento lezione** con tre schede:

| Scheda            | Cosa fa                                                                                                   |
| ----------------- | --------------------------------------------------------------------------------------------------------- |
| **Cambia orario** | Nuovo inizio e nuova fine solo per quella data. Pulsante **Salva nuovo orario**.                          |
| **Cambia aula**   | Un'altra aula solo per quella data; le altre settimane restano uguali. Pulsante **Richiedi cambio aula**. |
| **Sposta a…**     | Sposta la lezione su una cella libera della griglia. Pulsante **Sposta**.                                 |

Puoi aggiungere **Note al coordinatore (opzionale)**. Anche queste sono richieste di variazione: vanno approvate e consumano una unità del limite.

### 9.4 Regole delle variazioni

Il sistema verifica la richiesta prima di inviarla. Non puoi:

- modificare lezioni già passate o spostare su date già passate;
- usare date bloccate (festività, vacanze, sessioni d'esame, sospensioni), la domenica o date fuori dal calendario didattico;
- coinvolgere una lezione che fa già parte di una richiesta in attesa («Esiste già una richiesta in attesa per questa data»);
- creare sovrapposizioni nello stesso giorno o violare i vincoli giornalieri;
- uscire dalle ore del contratto (§8);
- inviare richieste quando il piano è da rivalidare (§9.6).

Se il revisore ha già cambiato il piano dopo il tuo invio, la tua richiesta non è più applicabile: il revisore la rifiuta e tu ne invii una nuova.

### 9.5 Esiti, storico ed email

Il revisore può **approvare**, **rifiutare** o **modificare e approvare** la tua richiesta, sempre con una motivazione quando cambia o rifiuta.

In fondo alla griglia apri **Storico variazioni** per vedere ogni richiesta: il tipo, le date, lo stato (**In attesa**, **Approvata**, **Rifiutata**), la soluzione finale e la motivazione del revisore. Lo stato dell'email dice se il messaggio è **accodata** (in attesa di invio), **inviata al server SMTP** (accettata dal server di posta) o se l'invio è fallito. Le voci **Auto-approvata** riguardano solo lo storico precedente.

Per ogni decisione ricevi un'email «Monte ore AA: variazione approvata / rifiutata / modificata e approvata», con la motivazione, le lezioni **prima** e **dopo**, le ore annuali risultanti, le richieste residue e il link alla richiesta.

### 9.6 Piano da rivalidare e sospensioni del calendario

Il banner rosso **Proposta da rivalidare** compare quando cambiano i presupposti del piano:

- **È cambiato il tuo contratto** (tipo, ore o esenzione): «Il contratto del docente è cambiato: il revisore deve rivalidare il piano.»
- **È cambiato il calendario didattico** dopo l'approvazione, per esempio una nuova sospensione o una sessione d'esame. Il revisore vede prima quali lezioni sono coinvolte e conferma. Le lezioni che cadono nelle date sospese vengono cancellate; le altre restano attive. Ricevi l'email «Monte ore AA: calendario aggiornato» con le date sospese. Questa modifica **non consuma** il tuo limite di richieste.

Finché il piano è da rivalidare:

- la griglia è bloccata: niente clic sulle celle, niente spostamenti, niente richieste;
- lo storico delle variazioni resta consultabile;
- il revisore esegue una **rivalidazione amministrativa** motivata, che non consuma il tuo limite. Contattalo se ti servono recuperi o modifiche.

Se la Direzione riapre date prima sospese, quelle celle tornano disponibili ma le lezioni cancellate **non si riattivano da sole**: per recuperarle serve una variazione.

Se il piano è in **Bozza** quando compare il banner, correggilo e invialo di nuovo.

---

## 10. Prestiti strumenti

URL: `/instruments` (se il modulo è abilitato dalla Direzione)

![Inventario strumenti — vista catalogo](screenshots/instruments-overview.png)

Cadenza ti permette di richiedere in prestito strumenti dell'inventario del Conservatorio (violini, fiati, percussioni, attrezzature elettroniche, ecc.).

### 10.1 Richiedere un prestito

1. Apri `/instruments`, filtra per **famiglia** (archi · fiati · tastiere · …) e per **condizione** (ottimo · buono · …).
2. Clicca sullo strumento che ti serve.
3. Compila il form prestito: periodo (dal / al), motivo (lezione, prova, evento esterno), note.
4. Conferma. La richiesta entra in stato **In attesa**.
5. La Direzione approva (o rifiuta con motivo).
6. Vai in **I miei prestiti** (`/my-loans`) per vedere lo stato.

Uno strumento con un prestito scaduto e non ancora restituito risulta **in prestito** nel catalogo.

### 10.2 Quote di prestito

A seconda del tuo ruolo e della famiglia dello strumento, ci sono **quote**: numero massimo di prestiti contemporanei e/o giorni cumulati all'anno. Nel numero dei prestiti contemporanei contano anche le richieste ancora **In attesa**. Se chiedi un prestito oltre quota, vedi un messaggio chiaro.

### 10.3 I miei prestiti e moduli PDF

La pagina **I miei prestiti** ha tre schede: **In corso**, **In attesa**, **Storico**.

| Azione                    | Quando disponibile                                             |
| ------------------------- | -------------------------------------------------------------- |
| **Annulla richiesta**     | Su una richiesta ancora in attesa.                             |
| **Modulo consegna**       | Su un prestito in corso: PDF da stampare e firmare al ritiro.  |
| **Segna come restituito** | Su un prestito in corso, quando hai riconsegnato lo strumento. |
| **Modulo restituzione**   | Su un prestito restituito: PDF della riconsegna.               |

### 10.4 Promemoria e ritardi

- **2 giorni prima** della data di restituzione ricevi un'email di promemoria.
- Se non restituisci entro la data prevista, il prestito passa in stato **Scaduto** e ricevi un'email di avviso.

---

## 11. Avvisi e bacheca

URL: `/announcements` (voce **Bacheca avvisi** della sidebar)

![Bacheca avvisi — griglia di card con badge audience](screenshots/announcements-overview.png)

Gli avvisi sono pubblicati dalla Direzione, filtrati per **destinatari**:

- A tutti
- Per ruolo (solo docenti)
- Per corso (es. solo Pianoforte)

Vedi solo gli avvisi che riguardano te. Ogni card mostra titolo, testo, data di pubblicazione, scadenza («Scade il …») e il badge **In evidenza** se importante. Gli avvisi destinati a un solo edificio compaiono solo sugli schermi Infopoint di quell'edificio.

---

## 12. Profilo, notifiche e calendario personale

URL: `/profile` (dal menu con il tuo nome, in alto a destra)

![Pagina Profilo — anagrafica e preferenze](screenshots/profile-page.png)

### 12.1 Dati personali e foto

Nella sezione **Dati personali** aggiorni nome, cognome, matricola e corso (se applicabile), poi clicchi **Salva modifiche**. Dalla scheda in alto puoi caricare o rimuovere la **foto profilo**. L'email non si cambia direttamente: contatta la Segreteria.

### 12.2 Password

Cambia la password. La nuova deve avere **almeno 10 caratteri**, una **maiuscola** e una **cifra** (linee guida AGID 2024).

### 12.3 Notifiche email

Nella sezione **Notifiche email**:

| Interruttore                             | Cosa fa                                                                                            |
| ---------------------------------------- | -------------------------------------------------------------------------------------------------- |
| **Ricevi email per le tue prenotazioni** | Interruttore generale: se lo spegni non ricevi alcuna email automatica.                            |
| **Conferma alla creazione**              | Email immediata quando crei una prenotazione.                                                      |
| **Promemoria 1 ora prima**               | Email circa un'ora prima dell'inizio della prenotazione.                                           |
| **Notifica di cancellazione**            | Email quando una tua prenotazione viene annullata (da te, dalla Direzione o per mancato check-in). |

Default: tutti attivi. Disattivali se preferisci notifiche minimali.

### 12.4 Calendario personale (sottoscrizione)

La sezione **Sottoscrivi calendario** si trova in fondo a **Le mie prenotazioni**. Ti dà un link che il tuo calendario (Google Calendar, Apple Calendar, Outlook) legge da solo, con le prenotazioni dei prossimi 90 giorni:

1. Copia il **Link sottoscrizione (webcal://)** e aprilo sul dispositivo con il calendario, oppure copia il **Link diretto (https://)**. Su Google Calendar usa "Altri calendari → Da URL" e incolla il link https://.
2. Da quel momento ogni nuova prenotazione o cancellazione compare da sola nel calendario.

> Per sicurezza il link è visibile **solo quando lo generi**. Se riapri la sezione più tardi non lo rivedi, ma i calendari già collegati continuano a funzionare. Per avere di nuovo il link clicca **Rigenera token**: il link precedente smette di funzionare e devi aggiornarlo nel calendario.
>
> Il link contiene un token segreto: non condividerlo.

### 12.5 Verifica in due passaggi

Nella sezione **Sicurezza · Verifica in due passaggi (email)** attivi l'interruttore: Cadenza ti manda un codice via email, lo inserisci e clicchi **Conferma e attiva**. Subito dopo vedi i **10 recovery codes**: sono mostrati una sola volta, salvali (copia o stampa) e clicca **Ho salvato i codici**. Ogni codice si usa una volta, quando non hai accesso alla posta.

Da quel momento a ogni accesso, con password, Google o Microsoft, ti viene chiesto il codice (§2.1). Puoi rigenerare i recovery codes o disattivare la verifica: in entrambi i casi Cadenza ti chiede un codice via email.

### 12.6 Bot messaging

La sezione **Bot messaging** collega il tuo account a un bot (vedi §14).

### 12.7 Privacy e dati personali (GDPR)

Nella sezione privacy, sotto **Diritti GDPR**:

- **Scarica i miei dati (JSON)**: scarichi un file con i dati personali che Cadenza ha su di te: profilo, prenotazioni, prestiti strumenti, consensi e le tue ultime azioni registrate (fino a 500). Il file non comprende i piani Monte Ore. Puoi richiedere l'export al massimo 3 volte ogni 24 ore.
- **Elimina il mio account**: per confermare digiti la tua email e clicchi **Elimina definitivamente**. L'operazione è irreversibile: i dati anagrafici vengono anonimizzati, le prenotazioni future cancellate e la sessione chiusa. Lo storico resta conservato in forma non riconducibile a te per i tempi di legge.

Nella stessa sezione trovi i documenti (privacy, termini) e i tuoi consensi, fra cui quello per le **Comunicazioni promozionali**.

---

## 13. App sul telefono (PWA)

Cadenza è una **PWA** (Progressive Web App): puoi installarla sul telefono come fosse un'app nativa, **senza passare da Google Play o App Store**.

![Profilo — card "Aggiungi a Home" (PWA)](screenshots/profile-app-icon.png)

### 13.1 Installazione su Android

1. Apri Cadenza in Chrome.
2. In alto a destra (tre puntini) → "Aggiungi a schermata Home" oppure usa il banner che compare automaticamente.
3. L'icona Cadenza appare sulla home come un'app vera. Aprila: parte a tutto schermo, senza la barra del browser.

### 13.2 Installazione su iPhone (Safari)

1. Apri Cadenza in Safari.
2. Tocca il pulsante "Condividi" (rettangolo con freccia in su).
3. Scorri e tocca "Aggiungi a Home".
4. Conferma. L'icona appare in home.

### 13.3 Offline-soft

Quando il telefono perde rete, Cadenza non ti lascia "appeso":

- Vedi un **banner giallo** in alto: "Connessione persa — modalità offline".
- Le **pagine già visitate** restano leggibili (dashboard, le tue prenotazioni, profilo).
- Le **azioni che richiedono rete** (nuove prenotazioni, check-in, ecc.) sono temporaneamente disabilitate.
- Appena torna la rete il banner sparisce e tutto torna normale.

> La modalità offline è soft: i dati sono cached, non scritti. Tutte le modifiche vere passano per il server.

---

## 14. Bot Telegram (opzionale)

> **Cos'è**: un bot di Telegram con cui puoi prenotare, vedere le tue prenotazioni e cercare aule libere **direttamente dalla chat**. Utile se hai sempre Telegram aperto e vuoi evitare il browser.

Disponibile solo se la Direzione ha attivato l'integrazione.

### 14.1 Setup (una volta sola)

1. In **Profilo**, scorri fino alla sezione **Bot messaging**.
2. Clicca **Genera codice**: compare il comando da inviare, valido per pochi minuti.
3. Cerca il bot del tuo Conservatorio su Telegram (la Direzione ti dice il nome).
4. Nella chat del bot invia esattamente il comando mostrato (`bind` seguito dal codice).
5. Il bot conferma il collegamento. In Profilo vedi il collegamento attivo e puoi revocarlo.

### 14.2 Comandi disponibili

| Comando                        | Cosa fa                                                                  |
| ------------------------------ | ------------------------------------------------------------------------ |
| `/aule`                        | Elenco aule prenotabili (nome + codice)                                  |
| `/agenda [data]`               | Chi prenota cosa nel giorno (default: oggi)                              |
| `/oggi` · `/domani`            | Scorciatoie per `/agenda`                                                |
| `/libere [@sede] [data] [ora]` | Cerca aule libere                                                        |
| `/book`                        | Prenota un'aula, passo per passo: sede → aula → quando → tipo → conferma |
| `/list`                        | Le tue prenotazioni future                                               |
| `/cancel <id>`                 | Annulla la prenotazione con quell'ID                                     |
| `/check <aula> <data>`         | Slot liberi di una specifica aula in un giorno                           |
| `/help`                        | Riepilogo comandi                                                        |

### 14.3 Rate-limit

Il bot ha un limite di **30 messaggi/minuto** e **200 messaggi/giorno** per utente. Sufficiente per uso normale, ti protegge da incidenti.

---

## 15. Lingue dell'interfaccia

Cadenza è disponibile in **5 lingue**:

- 🇮🇹 Italiano (default)
- 🇬🇧 English
- 🇪🇸 Español
- 🇩🇪 Deutsch
- 🇫🇷 Français

Cambia lingua dal menu in alto a destra. La preferenza viene memorizzata sul browser: la prossima volta ritrovi la lingua scelta. Anche i messaggi di conferma e di errore seguono la lingua scelta.

---

## 16. Domande ricorrenti

**Posso prenotare per un altro docente / per uno studente?**
No, ogni prenotazione è legata al tuo account. Se devi farlo per ragioni operative (sostituzione, masterclass), parlane con il coordinatore: l'amministrazione può prenotare a nome di un altro utente.

**Quante prenotazioni attive posso avere insieme?**
Con le regole predefinite un docente può avere **20** prenotazioni future contemporanee. La Direzione può cambiare il limite. Le lezioni create dal Monte Ore non contano.

**Ho dimenticato di fare check-in e la prenotazione è stata annullata. Posso recuperare?**
Sì: vai in **Prenota** e ricrea la prenotazione per lo stesso slot. Se l'aula nel frattempo è stata presa da qualcun altro, scegli un'alternativa o mettiti in lista d'attesa.

**Posso modificare una prenotazione?**
No: annullala (entro il termine, di norma 2 ore prima) e creane una nuova, oppure usa **Duplica**. Le lezioni del Monte Ore si cambiano con le variazioni (§9).

**Il coordinatore ha rifiutato il mio piano Monte Ore. Devo rifare tutto?**
No, fasce e date restano. Leggi il motivo nel riquadro rosso, correggi e clicca **Reinvia**.

**Perché non riesco più a cliccare le celle della griglia?**
Il piano è in attesa di approvazione, oppure è da rivalidare (§9.6). Nel primo caso aspetta la decisione; nel secondo contatta il revisore.

**Ho 12 variazioni da fare in un anno ma il limite è 3. Cosa faccio?**
Ogni **richiesta inviata** consuma una unità del limite annuale, anche se rifiutata; una richiesta con più modifiche, per esempio una cancellazione e il relativo recupero, conta una volta sola. Raggruppa quindi le modifiche in poche richieste (§9.2). Se ti servono comunque più richieste del limite, parlane con la Direzione: può intervenire con una rettifica amministrativa, che non consuma il tuo limite.

**Posso vedere le prenotazioni dei miei colleghi?**
Sì, sulla Dashboard e nella pagina **Prenota** vedi tutti gli slot occupati. Cliccando su una prenotazione altrui vedi i dettagli in sola lettura, compreso chi l'ha fatta.

**Cadenza funziona se la rete del Conservatorio è giù?**
Cadenza non dipende dalla rete interna: da casa o dal cellulare funziona. L'unica eccezione è il **check-in QR**, che la Direzione può aver ristretto alla rete del Conservatorio (§6.2).

**Chi vede i miei dati personali?**
Solo tu, gli admin e — limitatamente — il coordinatore della didattica. Nessun dato è venduto/condiviso con terzi. Per il dettaglio leggi la pagina **Privacy** in fondo al sito.

---

<div align="center">

**Cadenza · La musica merita il software migliore**

_© 2026 Danilo Russo · Manuale Docente v2.0 · 11 dicembre 2026_

</div>
