---
title: 'Cadenza · Manuale Amministratore'
subtitle: 'Guida per Direzione, DSGA e coordinatori didattici del Conservatorio'
author: 'Danilo Russo, docente del Conservatorio'
date: '11 dicembre 2026'
lang: it
---

# Cadenza · Manuale Amministratore

> **Versione**: 2.0 · **Data**: 11 dicembre 2026 · **Lingua**: italiano · **Formato stampa**: A4
> **Destinatari**: Direttori, DSGA e coordinatori didattici dei Conservatori
> **Prerequisiti**: account con ruolo `admin` su una installazione Cadenza già attiva

---

## Cosa c'è di nuovo (dalla 1.16 alla 2.0)

> Riepilogo per l'amministratore delle release uscite da giugno a dicembre 2026, dalla più recente. Le voci rimandano al capitolo che descrive la funzione.

### 2.0 — 11 dicembre 2026

- **Portale dei servizi** (§2.1, §3.6): nel caso di Monopoli, da consrota.it si entra una volta sola con Google e si aprono Cadenza e Fermata. «Esci» nel portale chiude anche le due app.
- **Nuovo motore**: Cadenza 2.0 è stata riscritta (server in Go, database PostgreSQL) mantenendo schermate, funzioni e dati della 1.x. Gli utenti non devono cambiare abitudini; le sezioni che sono cambiate sono segnalate qui sotto.
- **Accesso esterno riorganizzato** (§3.6, §3.6bis): in Utenti → **Accesso esterno** si accendono Google e Microsoft separatamente, ciascuno con la sua configurazione e l'indirizzo di reindirizzamento da copiare. Il pulsante compare nel login solo per i provider attivi.
- **Ruolo dai gruppi anche con Google Workspace** (§3.6bis): oltre ai gruppi Microsoft 365, il ruolo può venire dai gruppi Google, letti con un account di servizio. Fra più gruppi vince **il ruolo più alto**.
- **Ruolo dalle unità organizzative Google** (§3.6bis): una regola come `/Docenti` dà il ruolo a chi sta in quell'unità organizzativa e in quelle che contiene.
- **Importazioni**: Isidata ed Esse3 hanno una scheda **Importa anagrafica** nella pagina Utenti (§3.1).
- **Ruoli e permessi per il personale** (§3.10): Segreteria e Delegato della direzione gestiscono parti del sistema senza essere amministratori. Il ruolo si assegna dalla pagina Utenti e può venire anche dai gruppi Google e Microsoft.
- **Ripristino dei backup** (§12.4): nella 2.0 self-hosted lo esegue il personale tecnico da riga di comando, senza fermare il servizio; durante il ripristino l’istituto è sospeso.
- **Posta** (§12.1–12.2): il test di invio usa la configurazione SMTP dell’istituto; verificare la connessione dalla Coda email non spedisce messaggi.
- **Export Excel** (§12.4bis): resta facoltativo e si attiva sul server con il profilo dedicato.
- Se aggiorni da una 1.x, i dati si portano con il backup della 1.x: lo fa il personale tecnico.

### 1.23.2 — 10 dicembre 2026

- **Solo un amministratore approvato è amministratore**: un account con ruolo admin ma ancora «In attesa» o «Rifiutato» non può usare le funzioni di amministrazione finché un altro admin non lo approva (§3.9).
- **L'ultimo amministratore è sempre protetto**: disattivazione, cambio di ruolo, cancellazione e riallineamento dai gruppi Microsoft 365 non possono lasciare l'istituto senza un admin attivo, anche se due operazioni arrivano nello stesso momento (§3.6bis, §3.9).
- Le password vengono sempre cifrate e il Registro Log resta coerente anche con molte scritture contemporanee.
- Logo dell'istituto in un formato non ammesso o troppo grande, tipo di dotazione non valido: ora compare un messaggio chiaro invece di un errore generico.
- Il link di primo accesso non resta valido se la mail che lo contiene non è partita.

### 1.23.1 — 10 dicembre 2026

- **Verifica in due passaggi più rigorosa**: la sola password non apre più la sessione, nemmeno per pochi minuti. Un amministratore che deve ancora attivare la verifica può aprire solo profilo, cambio password e attivazione (§3.8bis).
- **QR del check-in**: il codice segreto del cartello non arriva più agli utenti; i cartelli già stampati restano validi (§12.6).
- **Prenotazioni da approvare**: l'email di avviso arriva a tutti gli amministratori, con nome ed email di chi ha prenotato (§7.1).
- Annullare due volte la stessa prenotazione non manda più una seconda email.
- Le pagine personali del Monte Ore sono riservate a docenti e amministratori.
- Altri messaggi d'errore tradotti nelle 5 lingue.

### 1.23.0 — 21 novembre 2026

- Messaggi di conferma e di errore e finestre di conferma tradotti in italiano, inglese, spagnolo, tedesco e francese. Le traduzioni vanno riviste da un madrelingua prima di usarle fuori dall'Italia.
- Infopoint: la rotazione delle slide parte anche se la configurazione è ancora vuota (§12.7).

### 1.22 — 20 novembre 2026

- **Fuso orario dell'istituto ovunque**: giorni, settimane e mesi di quote, statistiche, promemoria, bot e email seguono l'ora dell'istituto e non quella del server. Una prenotazione alle 00:30 conta sul giorno giusto.
- **Monte Ore**: le prenotazioni create dal piano non consumano le quote delle prenotazioni libere, ma occupano comunque aula e tempo del docente. Etichette «Passato», «In corso», «Prossimo» e pulsante **Avvia** per ogni anno accademico (§8.5). Il sistema crea e annulla le lezioni del piano senza mandare un'email per ciascuna.
- **Monte Ore**: con un piano da rivalidare il docente non vede più azioni che verrebbero rifiutate (spostamenti, variazioni, nuovi giorni).
- **Cartelli QR**: **Scarica tutti (ZIP)** scarica in un solo file i cartelli di tutte le aule (§12.6).
- **Statistiche**: il tasso di no-show non conta più le prenotazioni cancellate (§10.3).
- Export, backup, PDF e CSV: se la sessione è scaduta torni al login invece di vedere un errore.
- Inventario: uno strumento con un prestito scaduto e non restituito risulta «in prestito».
- Aggiornamenti di sicurezza delle librerie usate dal server (1.22.2).

### 1.21 — 11 ottobre 2026

- **Anni accademici più semplici da preparare**: procedura guidata con anteprima, copia selettiva da un anno precedente e stati **Bozza**, **Pubblicato** e **Archiviato** (§8.4).

### 1.20 — 10 ottobre 2026

- **Bacheca avvisi**: la voce **Annunci** torna nel menu di tutti gli utenti (§11).
- **Approvazioni**: se un utente modifica una prenotazione su un'aula che richiede approvazione, o accetta un posto dalla lista d'attesa su quell'aula, la richiesta torna in approvazione (§7.1).
- **Backup**: il ripristino non si fa più dal pannello, ma a servizio fermo, dal personale tecnico (§12.4).
- **Monte Ore**: le sospensioni restano allineate alle eccezioni delle regole di prenotazione; riaprire delle date non riattiva da sole le lezioni cancellate (§8.7).
- **Quote prestiti**: il massimo di prestiti contemporanei conta tutte le richieste aperte (§6.2bis).

### 1.17 e 1.18 — 10 ottobre 2026

- **Monte Ore obbligatorio con revisione del piano** (§8): contratti con ore definite (titolare di cattedra 324 ore esatte, tempo definito fino a 162, collaborazione con ore individuali), approvazione con assegnazione delle aule e creazione di tutte le prenotazioni in un solo passo, richieste di variazione con un limite annuale e revisione obbligatoria, conferma esplicita quando una modifica al calendario tocca lezioni già pianificate.
- **Cartelli QR pronti per la stampa**: PNG ad alta risoluzione con logo, sede, aula, codice e avviso sul check-in (§12.6).

### 1.16 e aggiornamenti di giugno 2026

- **Sicurezza**: password di almeno 10 caratteri, con una maiuscola e una cifra, anche quando la reimposta un admin; il reset fatto dall'admin chiude le sessioni aperte dell'utente. Il link personale del calendario si vede una sola volta: per copiarlo di nuovo l'utente lo rigenera.
- **Bot Telegram**: configurazione guidata in pochi passi (§12.3).

---

## Indice

- [§1. Introduzione e ruoli](#1-introduzione-e-ruoli)
- [§2. Accesso all'area Amministrazione](#2-accesso-allarea-amministrazione)
- [§3. Utenti](#3-utenti)
- [§4. Corsi e Livelli](#4-corsi-e-livelli)
- [§5. Struttura: Istituti, Edifici, Aule, Dotazioni](#5-struttura-istituti-edifici-aule-dotazioni)
- [§6. Regole prenotazione](#6-regole-prenotazione)
- [§6bis. ⭐ Gestione prenotazioni (macro pagina)](#6bis-gestione-prenotazioni-macro-pagina)
- [§7. Approvazioni · Registro attività · Bookings](#7-approvazioni--registro-attività--bookings)
- [§8. Monte Ore](#8-monte-ore)
- [§9. Inventario strumenti](#9-inventario-strumenti)
- [§10. Statistiche / Analytics](#10-statistiche--analytics)
- [§11. Annunci](#11-annunci)
- [§12. Impostazioni Server](#12-impostazioni-server)
- [§12bis. Stato sistema](#12bis-stato-sistema)
- [§13. Integrazioni Isidata](#13-integrazioni-isidata)
- [§14. Operazioni periodiche e best practice](#14-operazioni-periodiche-e-best-practice)
- [§15. Troubleshooting](#15-troubleshooting)

---

## 1. Introduzione e ruoli

Cadenza è la piattaforma del Conservatorio per gestire **prenotazioni di aule e sale prove**, l'**inventario strumenti**, il **Monte Ore didattico annuale**, gli **avvisi** e l'**Infopoint**, il display pubblico che gli studenti vedono nei corridoi.

Esistono tre ruoli base:

| Ruolo      | Cosa può fare                                                                                         |
| ---------- | ----------------------------------------------------------------------------------------------------- |
| `studente` | Prenota aule a sé, consulta il calendario pubblico, riceve avvisi, richiede prestiti strumenti        |
| `docente`  | Tutto di studente + propone il proprio Monte Ore annuale, approva richieste di classe se coordinatore |
| `admin`    | Tutto + gestione anagrafica, regole, monte ore, approvazioni, statistiche, configurazione del server  |

Un utente ha sempre **un solo ruolo base** alla volta. Il cambio di ruolo (es. promozione studente → docente) si fa dalla pagina **Utenti** ed è registrato nello storico delle attività. Nella 2.0 al ruolo base si possono aggiungere **ruoli per il personale** (Segreteria, Delegato della direzione…): vedi §3.10.

Un account `admin` ha i poteri di amministrazione solo se è anche **approvato**. Un admin «In attesa» o «Rifiutato» non può usare le funzioni di amministrazione finché un altro admin non lo approva (vedi §3.9).

> **Sicurezza di base**: gli amministratori devono attivare la **verifica in due passaggi** (codice via email) entro 7 giorni dalla creazione dell'account (vedi §3.8bis). Al primo login viene chiesto il consenso GDPR (informativa privacy + termini di servizio); il consenso resta tracciato e non revocabile retroattivamente.

---

## 2. Accesso all'area Amministrazione

### 2.1 Login

![Schermata di login — scelta del provider o email + password](screenshots/login.png)

**Dal portale (consigliato).** Se il tuo istituto ha attivato il **portale dei servizi**, puoi entrare da lì. L’esempio illustrato è Monopoli, `https://consrota.it`: accedi una volta sola con Google e apri i servizi disponibili. Se il portale non è configurato, accedi direttamente da Cadenza.

![Portale dei servizi: accesso con la casella «Sto usando un computer condiviso»](screenshots/portale-accesso.png)

1. Se il computer non è solo tuo (aula, segreteria, biblioteca), spunta **«Sto usando un computer condiviso»**. La scelta resta memorizzata su quel computer.
2. Premi **«Accedi con l'account del Conservatorio»** e scegli il tuo account istituzionale.
3. Si apre la tua pagina personale: premi **Cadenza**.

![Pagina personale del portale con i servizi disponibili](screenshots/portale-servizi.png)

**Direttamente da Cadenza:**

1. Vai a `https://<dominio-conservatorio>/login`.
2. Click su **"Accedi con email"** → inserisci email e password. In alternativa usa Google o Microsoft, se sono attivi (§3.6).
3. Se la verifica in due passaggi è attiva, inserisci il codice di 6 cifre ricevuto via mail (validità 10 minuti). Il codice serve anche dopo l'accesso con Google o Microsoft.

![Schermata di login con il form email + password aperto](screenshots/login-email.png)

> **Primo accesso?** Dopo aver creato l'account, la pagina ti chiede di completare il profilo (matricola, corso, ecc.) prima di poter usare il sistema.

![Pagina di completamento profilo al primo accesso](screenshots/complete-profile.png)

### 2.2 Sidebar Amministrazione

Una volta loggato come admin, la sidebar a sinistra mostra in basso la sezione **"AMMINISTRAZIONE"** con queste voci:

```
AMMINISTRAZIONE
├─ Utenti                   ← §3
├─ Corsi                    ← §4
├─ Gestione Monte Ore       ← §8
├─ Gestione prenotazioni    ← §6bis   (Regole · Tipi prenotazione · Approvazioni, con contatore)
├─ Registro attività        ← §7.2    (cancellazioni in blocco + scambio aula)
├─ Struttura                ← §5
├─ Inventario strumenti     ← §9
├─ Statistiche              ← §10
├─ Annunci                  ← §11
├─ Stato sistema            ← §12bis
└─ Impostazioni Server      ← §12
```

Regole, Tipi prenotazione e Approvazioni stanno in un'unica pagina, **Gestione prenotazioni**, con 3 schede (§6bis). I vecchi indirizzi `/admin/rules`, `/admin/booking-types` e `/admin/approvals` portano alla scheda corrispondente, quindi i segnalibri continuano a funzionare.

Le voci **Gestione Monte Ore** e **Inventario strumenti** spariscono se disattivi il modulo da _Impostazioni Server → Moduli_ (vedi §12.9). **Gestione Monte Ore** (e **Monte ore**) compaiono solo su schermi larghi, come quelli di un computer: su smartphone le tabelle del piano non sono utilizzabili.

### 2.3 Dashboard utente

La dashboard è la **prima pagina** che vedi dopo il login. Riassume in un colpo d'occhio: prossime prenotazioni, calendario aule, eventuali notifiche.

![Dashboard utente — vista 1 giorno (default)](screenshots/dashboard-overview.png)

### 2.4 Vista del calendario in dashboard (1 / 3 giorni)

Sulla dashboard la card del calendario ha un toggle in alto a destra: **`1 giorno · 3 giorni`**. Quando è attiva la modalità "3 giorni" vedi affiancati il giorno corrente e i due successivi. La preferenza viene ricordata sul tuo browser, e le frecce di navigazione avanzano in passi coerenti (1 oppure 3 giorni).

![Dashboard — vista calendario "3 giorni" affiancati](screenshots/dashboard-calendario-3giorni.png)

### 2.5 Pagine principali per l'utente

Tutti gli utenti (studente / docente / admin) hanno accesso alle stesse pagine "operative". L'admin in più ha la sezione AMMINISTRAZIONE descritta sopra.

- **Annunci** (`/announcements`) — la bacheca con gli avvisi destinati all'utente (vedi §11).
- **Manuale** (`/help`) — questo manuale e quelli per docenti e studenti.

- **Prenota** (`/booking`) — cerchi l'aula, scegli giorno e orario, prenoti.
  ![Pagina di prenotazione — selezione aula + slot 30 min](screenshots/booking-page.png)
- **Le mie prenotazioni** (`/my-bookings`) — riepilogo con tab future / passate / annullate.
  ![Le mie prenotazioni — tab future, passate, annullate](screenshots/my-bookings.png)
- **Aule** (`/rooms`) — directory raggruppata per edificio con foto e dotazioni.
  ![Pagina Aule — sezioni espandibili per edificio](screenshots/rooms-grouped.png)
- **Profilo** (`/profile`) — anagrafica, password, preferenze notifiche, link iCal personale.
  ![Pagina Profilo — anagrafica e preferenze](screenshots/profile-page.png)
  ![Pagina Profilo — card "Aggiungi a Home" (PWA, icona dell'app)](screenshots/profile-app-icon.png)

> **Differenza tra le voci operative e "Impostazioni Server"**: le voci della sezione AMMINISTRAZIONE servono alle **attività quotidiane**. _Impostazioni Server_ raggruppa invece la **configurazione del sistema** (mail, QR, Infopoint, registro, backup, moduli) ed è la voce che apri raramente.

---

## 3. Utenti

URL: `/admin/users`

![Pagina Utenti — toolbar, filtri, tabella e barra azioni in blocco](screenshots/users-overview.png)

### 3.1 Cosa puoi fare in questa pagina

La pagina ha tre schede in alto:

- **Utenti** — lista, ruoli, approvazioni, import ed export CSV.
- **Accesso esterno** — accesso con Google e Microsoft, domini consentiti, ruolo dai gruppi Microsoft 365.
- **Importa anagrafica** — studenti e docenti da Isidata o ESSE3 (vedi §13).

Dalla scheda **Utenti** puoi:

- Vedere e cercare tutti gli utenti del Conservatorio.
- Approvare o rifiutare nuove registrazioni.
- Modificare anagrafica e ruolo di un utente esistente.
- Disattivare o cancellare account.
- Operare in blocco su più utenti contemporaneamente.
- Esportare o importare gli utenti in CSV (**Esporta CSV**, **Importa CSV**).

### 3.2 Toolbar e filtri

In testa alla pagina trovi:

- **Ricerca testuale**: cerca su nome, email, matricola e corso.
- **Ruolo**: tutti i ruoli / Admin / Docente / Studente.
- **Approvazione**: tutte le approvazioni / In attesa / Approvati / Rifiutati.
- **Stato**: tutti gli stati / Attivi / Disattivati.

I filtri sono immediati: scrivi e la lista si aggiorna senza ricaricare la pagina.

### 3.3 Tabella utenti

Le colonne sono: **Utente** (avatar, nome ed email), **Ruolo**, **Matricola**, **Corso**, **Approvazione**, **Stato** e **Azioni** (✓ approva, ✗ rifiuta, ✎ modifica, 🗑 elimina). Sulla tua riga, segnata «tu», alcune azioni sono disabilitate per evitare di disattivarti o eliminarti per sbaglio.

### 3.4 Bulk action bar (azioni in blocco)

Selezionando una o più righe (checkbox a sinistra) compare una barra con il conteggio dei selezionati (e di quanti sono in attesa) e i bottoni:

- **Deseleziona** — annulla la selezione
- **Approva selezionati** / **Rifiuta selezionati** — agiscono solo sugli utenti in attesa; gli altri vengono saltati
- **Invia link primo accesso** — manda a ciascun utente un'email con un link per impostare la password. Chi ha già una password viene saltato. Utile dopo un import da Isidata o da CSV
- **Elimina selezionati** — chiede conferma e rimuove anche le prenotazioni associate

Al termine compare un riepilogo, per esempio «12 utenti approvati (3 ignorati)».

> La selezione non può contenere il tuo account, né lasciare l'istituto senza amministratori (vedi §3.9).

### 3.5 Form Utente

Si apre con **Nuovo utente** o cliccando l'icona ✎ su una riga.

Campi essenziali:

| Campo           | Descrizione                                                                                                 |
| --------------- | ----------------------------------------------------------------------------------------------------------- |
| Nome / Cognome  | Dati anagrafici di base                                                                                     |
| Email           | Sarà anche l'username per l'accesso                                                                         |
| Ruolo           | Admin · Docente · Studente                                                                                  |
| Matricola       | Numero matricola istituzionale (facoltativo)                                                                |
| Corso di studio | Scelta dal catalogo dei corsi (facoltativo per docenti/admin)                                               |
| Password        | **Password iniziale** in creazione; in modifica **Nuova password**, da lasciare vuota se non vuoi cambiarla |
| Account attivo  | Spegnendolo, l'utente non può più accedere, senza essere cancellato                                         |

La password deve avere almeno 10 caratteri, con una maiuscola e una cifra (§3.8). Se reimposti la password di un utente, le sue sessioni aperte vengono chiuse.

**Sezione «Monte Ore — Tipo contratto e override individuale» — visibile solo per i docenti** (vedi §3.7 e §8.3):

- **Tipo contratto**: le tipologie della scheda **Tipologie docenti** del Monte Ore, con le ore annue di default (es. «Titolare di cattedra · default 324h»). Le tipologie disattivate restano visibili ma non selezionabili.
- **Override Monte Ore individuale** (interruttore) — sostituisce, solo per questo docente, le ore del tipo di contratto
- **Ore annue**: la soglia personalizzata (da 0 a 1500 ore, es. 60)
- **Esente dal vincolo 2-4 giorni/settimana**: per contratti brevi che concentrano le lezioni in pochi giorni
- **Motivazione**: obbligatoria quando l'override o l'esenzione sono attivi (es. "Contratto orario 60h - prot. 2026/123 del 15/09/2026")

Per la **Collaborazione** le ore individuali sono obbligatorie: scegliendo questo contratto l'override si attiva da solo. Contratto e ore vengono salvati insieme all'utenza. Se cambi contratto, ore o esenzione di un docente che ha già un piano inviato o operativo, il piano viene segnato **da rivalidare** (§8.13).

### Banner sul form utente

- **Email rimbalzata** (giallo): se l'indirizzo dell'utente ha rimbalzato definitivamente, compare l'avviso "Email rimbalzata — notifiche disattivate" con il bottone **Riattiva**, da usare una volta corretto il problema.
- **Errore di salvataggio** (rosso): mostra il messaggio specifico restituito dal sistema.

### 3.6 Accesso con Google e Microsoft

Nella scheda **Accesso esterno** della pagina Utenti la card **Metodi di accesso** ha un interruttore per **Google Workspace** e uno per **Microsoft 365**. L'accesso con email e password resta sempre disponibile.

![Accesso esterno — metodi di accesso e configurazione del provider](screenshots/users-oauth-providers.png)

Accendendo un interruttore compare la configurazione di quel provider, e solo di quello. Accanto a ogni interruttore uno stato dice a che punto sei:

- **Spento** — il pulsante non compare nella pagina di login.
- **Da completare** — acceso, ma mancano le credenziali: il pulsante non compare ancora.
- **Attivo** — acceso e configurato: nella pagina di login e di registrazione compare il pulsante in evidenza «Accedi con l'account del Conservatorio» (con entrambi i provider attivi: «Account del Conservatorio (Google)» e «(Microsoft)»); email e registrazione passano sotto, come link secondari.

Nella card del provider trovi:

1. **Come ottenere le credenziali** — i passaggi da fare nella Google Cloud Console o nel portale Azure.
2. **URI di reindirizzamento** — l'indirizzo calcolato da Cadenza in base al sito. Premi **Copia** e incollalo nella console del provider: deve coincidere esattamente. Se in passato era stato salvato un indirizzo diverso (per esempio di un dominio precedente), compare un avviso con il pulsante **Usa l'indirizzo di questo sito**.
3. **Client ID** e **Client secret** (per Microsoft: **ID applicazione (client)**). Il secret è salvato **cifrato**: dopo il salvataggio nessuno, neppure l'admin, lo vede in chiaro. Lascia il campo vuoto per non cambiarlo.
4. Solo per Microsoft, **ID directory (tenant)**: l'ID o il dominio del vostro tenant, per esempio `conservatorio.onmicrosoft.com`.

Premi **Salva**. Le modifiche valgono dal login successivo, **senza riavvii**.

**Domini email consentiti** (compare quando almeno un provider è acceso): limita l'accesso con Google e Microsoft alle email dei domini indicati, separati da virgola o spazio. Lascia vuoto per accettare qualunque account. Premi **Salva domini**.

**Primo accesso senza ruolo assegnato**: se Cadenza ha creato un profilo studente ancora in attesa, nella schermata «Completa il profilo» l'utente può scegliere Docente e indicare il corso, senza matricola. Il profilo resta in attesa: un amministratore deve approvarlo. Non è possibile cambiare autonomamente il ruolo di un account già approvato.

**Uscita da Cadenza**: quando il portale è configurato, il collegamento «Torna al portale dei servizi» lo apre e chi ha effettuato l’accesso con Google vi torna scegliendo «Esci». Con Microsoft, email e password, o in assenza di portale, l’uscita riporta alla pagina di login Cadenza. Questa uscita chiude solo la sessione Cadenza: portale e Google restano aperti.

**Configurazione self-hosted**: `PORTAL_URL` è facoltativo e distinto da `PUBLIC_URL`. Indica la sola origine del portale (es. `https://consrota.it`), senza percorso, query o frammento. Se è vuoto, il collegamento non compare e il reindirizzamento torna al login. Il portale deve implementare separatamente il proprio accesso e l’uscita coordinata.

**Uscita dal portale di Monopoli**: «Esci» su consrota.it chiude insieme portale, Cadenza e Fermata. Google si chiude solo se l'utente, entrando, ha spuntato «Sto usando un computer condiviso»:

| Casella «computer condiviso» | Cosa chiude «Esci» nel portale                                                   |
| ---------------------------- | -------------------------------------------------------------------------------- |
| Vuota                        | Portale, Cadenza e Fermata. Google resta aperto.                                 |
| Spuntata                     | Portale, Cadenza, Fermata e **tutti** gli account Google aperti in quel browser. |

Se avevi dimenticato la casella, dopo l'uscita il portale avvisa che Google è ancora aperto e offre il link per chiuderlo. Sui computer di aule e segreteria conviene spuntare la casella al primo accesso: il browser la ricorda, salvo che i suoi cookie vengano cancellati.

**Chi vede cosa nel portale**: gli studenti vedono solo Cadenza, il personale vede Cadenza e Fermata. Dipende dall'unità organizzativa Google dell'utente, non dal ruolo in Cadenza.

Regole di sicurezza del login con provider:

- Chi ha attivato la verifica in due passaggi deve inserire il codice via email anche dopo Google o Microsoft.
- Con Microsoft configurato come multi-tenant (`common`, `organizations`, `consumers`) entrano solo gli account già collegati: Cadenza non collega né crea account partendo dalla sola email.
- Con Google, un'email che il provider dichiara non verificata non collega né crea account.
- Passando da Microsoft a Google (o viceversa) con gli stessi indirizzi email, al primo accesso con il nuovo provider l'utente ritrova il proprio account Cadenza, con prenotazioni e storico.

### 3.6bis ⭐ Ruolo dai gruppi Microsoft 365

**Scopo**: assegnare automaticamente il ruolo Cadenza (amministratore, docente, studente) in base ai **gruppi Microsoft 365** dell'utente, al momento dell'accesso con Microsoft. I permessi restano dove li gestisce già la segreteria, su Entra ID / Microsoft 365, e Cadenza si limita ad applicarli.

**Dove si trova**: Amministrazione → Utenti → scheda **Accesso esterno**, card **Ruolo dai gruppi Microsoft 365**. Compare solo quando l'accesso con Microsoft è acceso.

![Ruolo dai gruppi (Microsoft 365 e Google Workspace)](screenshots/users-m365-group-gate.png)

**Come si usa**:

1. Attiva **Assegna il ruolo in base ai gruppi**. Da quel momento, all'accesso Cadenza chiede a Microsoft anche il permesso di leggere i gruppi dell'utente (`GroupMember.Read.All`): può servire un **consenso amministratore** sull'app in Entra ID. Non serve nessun riavvio.
2. Nella tabella collega ogni **gruppo Microsoft 365** a un **ruolo in Cadenza**. Se l'elenco dei gruppi è disponibile scegli il gruppo dal menu, altrimenti scrivi il nome esatto. Per avere il menu, concedi all'app il permesso `Group.Read.All` di tipo applicazione nel portale Azure.
3. Premi **Salva gruppi**: vale dal prossimo accesso dell'utente.

**Con Google Workspace** (card **Gruppi Google Workspace**, dentro la stessa scheda): Google non manda i gruppi all'accesso, quindi Cadenza li legge con un **account di servizio**. Serve un Super Admin di Workspace:

1. Nella Google Cloud Console, nello stesso progetto dell'accesso, abilita **Admin SDK API**, crea un account di servizio e aggiungi una chiave **JSON**.
2. In admin.google.com → **Account → Ruoli di amministratore** assegna il ruolo **Lettore gruppi** all'email dell'account di servizio.
3. Incolla il contenuto del file JSON nella card e salva (la chiave resta cifrata, non è più visibile). Con la delega a livello di dominio, indica anche l'amministratore da impersonare.
4. Prova con l'email di un utente: la card mostra i gruppi trovati.

Nelle regole puoi scrivere il **nome** o l'**email** del gruppo Google. Se la lettura dei gruppi fallisce, l'utente accede comunque e tiene il ruolo che ha. Il gruppo vale per chi accede con Google o con Microsoft.

**Unità organizzative Google** (pulsante **Aggiungi unità organizzativa** nella tabella): una regola che inizia con `/` è un'unità organizzativa (UO) di Workspace, per esempio `/Docenti` → docente. All'accesso con Google Cadenza legge l'UO dell'utente e **eredita le regole delle UO che la contengono**: chi sta in `/Docenti/Fiati` riceve il ruolo di `/Docenti`. La regola `/` vale per tutto il dominio, per esempio come studente di base. UO e gruppi si possono usare insieme, e vince sempre il ruolo più alto. Anche i **Ruoli dai gruppi SSO** (§3.10) accettano un'UO al posto del gruppo.

Per leggere le UO l'account di servizio ha bisogno di un permesso in più:

1. In admin.google.com → **Account → Ruoli di amministratore** crea un ruolo personalizzato con il privilegio Admin API **Utenti → Lettura** e assegnalo all'email dell'account di servizio.
2. Con la delega a livello di dominio, autorizza anche l'ambito `https://www.googleapis.com/auth/admin.directory.user.readonly`.
3. Prova con l'email di un utente: la card mostra anche l'unità organizzativa.

Se non esiste più una regola valida per il ruolo base, Cadenza non lo revoca automaticamente: verifica il ruolo attuale e, se necessario, modificalo dalla pagina Utenti. Cadenza legge l'UO solo se almeno una regola ne nomina una. Se la lettura di gruppi o UO fallisce, l'utente accede comunque e **nessun ruolo cambia**: con metà dei dati si rischierebbe di togliere un ruolo per errore.

Se un utente appartiene a più gruppi, **vale il ruolo più alto**: amministratore, poi docente, poi studente. Un docente che è anche in _Direzione_ diventa quindi amministratore.

**Verifica sugli utenti** — colonne **Utente**, **Gruppi**, **Ruolo attuale**, **Ruolo dai gruppi**, **Stato**:

- **Ruolo dai gruppi** è il ruolo che darebbero i gruppi letti all'ultimo accesso con Microsoft.
- **Stato**: _Allineato_, _Diverso_ o _Nessun gruppo_.
- Sulle righe _Diverso_ il pulsante **Applica il ruolo dai gruppi** aggiorna subito il ruolo, senza aspettare il login. Se l'utente era in attesa, viene anche approvato.
- Il riallineamento non può togliere il ruolo all'ultimo amministratore attivo: in quel caso viene bloccato con un messaggio (vedi §3.9).

**Comportamento**:

- **Microsoft 365 decide**: il ruolo viene **riallineato a ogni accesso** con Microsoft. Se l'utente era in attesa, viene approvato.
- **Primo accesso**: chi entra per la prima volta ed è in un gruppo della tabella nasce già con il ruolo giusto e approvato; chi non è in nessun gruppo nasce studente, in attesa di approvazione.
- **Nessun declassamento accidentale**: se l'utente non è in nessun gruppo della tabella, il ruolo in Cadenza non viene toccato.
- Le **credenziali email e password** restano invariate: la regola vale solo per l'accesso con Microsoft.
- La funzione è **spenta di default**.

### 3.7 Deroga Monte Ore per docenti a contratto orario

Il dettaglio dei contratti è in §8.3. Dal form _Modifica utente_ di un docente, la sezione **Monte Ore — Tipo contratto e override individuale** permette di assegnare il contratto e, se serve, una soglia annua personale. È indispensabile per le collaborazioni e per i contratti orari, che hanno un monte ore concordato individualmente, diverso dalle 324 ore del titolare di cattedra.

![Form deroga Monte Ore — sezione visibile solo per docenti](screenshots/users-form-monteore-override.png)

### 3.8 Politiche di password e sicurezza

Cadenza richiede password di **almeno 10 caratteri**, con almeno una **lettera maiuscola** e almeno una **cifra**, anche quando la password la imposta un admin. È la policy raccomandata dalle linee guida AGID 2024 per la PA italiana. Le password storiche più corte continuano a funzionare per il login, ma alla prossima richiesta di cambio dovranno rispettare le nuove soglie.

I tentativi di login, registrazione, invio del codice di sicurezza e generazione di prenotazioni ricorrenti sono **limitati**: dopo un certo numero di tentativi l'utente riceve un blocco temporaneo, per proteggere il sistema da tentativi a forza bruta e spam. L'utente vede un messaggio chiaro tipo "Troppi tentativi, riprova tra X secondi".

**Password dimenticata**: gli utenti non hanno bisogno di un admin. Dalla pagina di login cliccano "Password dimenticata?", inseriscono l'email, ricevono un link valido 1 ora e utilizzabile una volta sola, e impostano una nuova password. La risposta è sempre la stessa, che l'email esista o no, così nessuno può scoprire quali indirizzi sono registrati. Il cambio password chiude tutte le sessioni aperte e sblocca un eventuale blocco dell'account.

### 3.8bis Verifica in due passaggi per gli amministratori

La verifica in due passaggi si attiva da **Profilo → Sicurezza · Verifica in due passaggi (email)**: a ogni accesso Cadenza manda un codice di 6 cifre all'email dell'utente, valido 10 minuti. All'attivazione ricevi **10 codici di recupero**, mostrati una sola volta: salvali, servono se perdi l'accesso alla casella email.

Nella 2.0 è **obbligatoria** anche per chi riceve un ruolo con permessi sensibili: gestione utenti, decisioni sul Monte Ore, gestione o assegnazione dei ruoli e impostazioni di sistema (vedi §3.10).

- Il periodo predefinito è di **7 giorni**: per un nuovo amministratore parte dalla creazione dell’account; per chi riceve permessi sensibili tramite un ruolo, dall’assegnazione.
- Scaduto il periodo, o se chi è soggetto all’obbligo la disattiva dopo averla attivata, Cadenza blocca le funzioni e chiede di attivare o riattivare la verifica. Restano disponibili solo profilo, cambio password, uscita e attivazione della verifica.
- Il codice temporaneo emesso dopo la password vale solo per completare la verifica: la sola password non apre mai la sessione.

> Il numero di giorni di tolleranza lo stabilisce il personale tecnico nella configurazione del server; il valore predefinito è 7.

### 3.9 Anti-blocco amministratore

Cadenza non ti permette azioni che lascerebbero il sistema senza nessun amministratore attivo e approvato:

- Non puoi cambiare il tuo ruolo, disattivarti, rifiutarti o eliminarti: serve un altro amministratore.
- Non puoi disattivare, declassare, rifiutare o cancellare l'**ultimo admin attivo** dell'istituto, né includerlo in una cancellazione in blocco.
- Il **Forza riallineamento** dai gruppi Microsoft 365 (§3.6bis) rispetta la stessa regola.
- Il controllo vale anche quando due amministratori fanno operazioni nello stesso momento.

Il messaggio è «Operazione bloccata: questo è l'ultimo amministratore attivo. Promuovi prima un altro utente ad admin.». Per dismettere un admin servono quindi almeno **due** admin attivi.

**Admin non approvati**: un utente con ruolo admin ma in stato «In attesa» o «Rifiutato» non ha i poteri di amministrazione. Le funzioni di amministrazione gli rispondono «Account in attesa di approvazione» (o «rifiutato»). Un altro admin deve approvarlo dalla pagina Utenti. Prima del rilascio della 1.23.2 è stato verificato che tutti gli admin in uso fossero approvati.

---

### 3.10 ⭐ Ruoli e permessi del personale

I tre ruoli base (`studente`, `docente`, `admin`) restano. Per il personale che non è amministratore, ma deve gestire una parte del sistema, si danno uno o più **ruoli aggiuntivi**: i loro permessi si **sommano** a quelli del ruolo base. Un docente con il ruolo «Segreteria» resta un docente (con le sue quote e regole di prenotazione) e in più gestisce prenotazioni, prestiti e utenti.

**Ruoli di sistema**, pronti all'uso (si possono modificare nei permessi, non eliminare):

| Ruolo                        | Cosa può fare                                                                                            |
| ---------------------------- | -------------------------------------------------------------------------------------------------------- |
| **Segreteria**               | Prenotazioni e prestiti di tutti, anagrafica di docenti e studenti. Non il Monte Ore né le impostazioni. |
| **Delegato della direzione** | Come la Segreteria, più approvazione del Monte Ore, assegnazione dei ruoli (solo Segreteria) e audit.    |
| **Amministratore**           | È il ruolo base `admin`: tutto, compresa la creazione dei ruoli.                                         |

**Dove si gestisce**

- **Ruoli e permessi** (prima scheda della pagina **Utenti**, `/admin/users?tab=roles`): elenco dei ruoli con permessi e numero di utenti. Solo l'amministratore crea, modifica ed elimina i ruoli; chi può assegnare li vede in sola lettura.
- **Assegnare un ruolo**: in **Utenti**, pulsante con la chiave su ogni riga. Scegli i ruoli e salva. Vale dalla richiesta successiva dell'utente, senza che debba riaccedere.
- **Ruoli dai gruppi SSO**: nella stessa pagina l'amministratore collega un gruppo Google o Microsoft (oppure un'unità organizzativa Google, come `/Segreteria`) a uno o più ruoli. All'accesso gli utenti del gruppo li ricevono; se escono dal gruppo li perdono all'accesso successivo. I ruoli dati a mano non si toccano.

**Regole che il sistema fa rispettare**

- **Nessuno agisce oltre il proprio livello.** La Segreteria non modifica, disattiva né reimposta la password di un amministratore o di un Delegato, e non può creare amministratori. Il Delegato assegna solo ruoli più ristretti del suo (la Segreteria, non un altro Delegato).
- **Nessuno cambia i propri ruoli.** Serve un'altra persona con il permesso.
- **Nessuno approva il proprio Monte Ore.** Vale anche per un amministratore che insegna: il piano lo decide un altro responsabile.
- **Le lezioni del Monte Ore sono protette.** La Segreteria le vede nel calendario ma non le sposta né le annulla; si cambiano con la richiesta di variazione del Monte Ore, che approva il Delegato o l'amministratore.
- **Verifica in due passaggi obbligatoria** per chi ha permessi sensibili (gestione utenti, ruoli, Monte Ore o impostazioni), come per gli amministratori (§3.8bis). Il periodo di tolleranza parte dal giorno in cui gli dai il ruolo.
- Un account **in attesa o rifiutato** non ha i permessi dei ruoli.

> I permessi servono anche al manuale: chi ha un permesso di amministrazione può leggere questo manuale dal menu **Manuale**.

---

## 4. Corsi e Livelli

URL: `/admin/courses` (con scheda `?tab=corsi|livelli`)

### 4.1 Layout

La pagina ha due **macro-tab** in alto:

- **Corsi** (catalogo SAD del Conservatorio)
- **Livelli** (propedeutico, triennio, biennio, master, ecc.)

### 4.2 Tab "Corsi"

![Tab Corsi — toolbar import/export, filtri e tabella corsi](screenshots/courses-overview.png)

La toolbar offre:

- **Esporta CSV** — scarica l'elenco corsi (`corsi-AAAA-MM-GG.csv`)
- **Importa CSV** — carica un CSV per creare/aggiornare in massa
- **+ Nuovo corso** — apre il form di creazione

I filtri permettono di restringere per **codice/nome**, **livelli** o **stato** (attivo/disattivato). Selezionando più righe compare la barra di azione bulk con i bottoni **Deseleziona** e **Elimina selezionati**.

#### Form Corso

| Campo              | Descrizione                                                     |
| ------------------ | --------------------------------------------------------------- |
| Codice             | Codice ufficiale (es. `DCPL34`)                                 |
| Denominazione      | Nome del corso (es. `Pianoforte`)                               |
| Dipartimento       | Es. `Strumenti a tastiera` (facoltativo)                        |
| Livelli supportati | Spunta i livelli applicabili (Propedeutico, Triennio, ecc.)     |
| Descrizione        | Testo libero (facoltativo)                                      |
| Corso attivo       | Disattivando, il corso non è più selezionabile dai nuovi utenti |

Se non hai ancora configurato livelli, compare un avviso "Nessun livello configurato. Aggiungili dalla scheda Livelli".

### 4.3 Tab "Livelli"

![Tab Livelli — anagrafica dei livelli di studio (propedeutico, triennio, ecc.)](screenshots/courses-livelli.png)

Il catalogo dei livelli di studio (es. `propedeutico`, `triennio`, `biennio`, `master`). Una volta creato un livello lo riusi su tutti i corsi che lo supportano. Ogni livello ha codice, etichetta visualizzata, ordine in lista e stato attivo/disattivato.

---

## 5. Struttura: Istituti, Edifici, Aule, Dotazioni

URL: `/admin/structure` (con scheda `?tab=sedi|dotazioni`)

### 5.1 Layout

![Tab Sedi — Istituto > Edificio > Aula con card espandibili e bottoni inline](screenshots/structure-sedi.png)

Macro-tab selector in alto: **Sedi** e **Dotazioni**.

La gerarchia è: **Istituto → Edificio → Aula → Equipment** (dotazione strumentale dell'aula). Ogni livello è una card espandibile/collassabile con anagrafica e i bottoni **+ Crea figlio**, **✎ Modifica**, **🗑 Elimina**.

Le **dotazioni di una stanza** appaiono come "chip" cliccabili sotto la riga dell'aula (per modificare o cancellare al volo) con un bottone tratteggiato **+ Aggiungi**.

### 5.2 Form Istituto

Il form Istituto raccoglie l'anagrafica e i **dati legali** che servono alla pagina Privacy Policy / Termini.

**Anagrafica**: Nome, Codice, Città, Indirizzo, Descrizione, Logo (PNG/JPG/WEBP/SVG).

**Dati legali** (per la sezione "Titolare del trattamento" della privacy):

- Denominazione legale ("Conservatorio di Musica Statale ...")
- P. IVA, Codice fiscale
- Email contatto, PEC
- Nome e email del DPO (Data Protection Officer)
- Foro competente (default: città dell'istituto)
- Sub-processor: lista dei fornitori esterni (es. SMTP provider, hosting), uno per riga, formato `Nome | Finalità | Localizzazione | URL DPA`

### 5.3 Form Edificio

Nome, Codice, Indirizzo, Piani (lista separata da virgole, es. `Piano Terra, 1º, 2º`).

### 5.4 Form Aula

| Campo                  | Descrizione                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                       |
| ---------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Nome                   | Es. `Aula 12`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                     |
| Codice                 | Es. `A.101` (facoltativo)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                         |
| Piano                  | Da scegliere fra i piani definiti per l'edificio                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                  |
| Capienza               | Numero di persone                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                 |
| Tipologia              | `studio`, `aula`, `concerto`, `ufficio`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                           |
| Ruoli ammessi          | Quali ruoli possono prenotarla                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                    |
| Corsi autorizzati      | Se vuoi limitare l'accesso a specifici corsi (vuoto = tutti)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                      |
| Foto aula              | Immagine 16:9 (facoltativa)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                       |
| Aula prenotabile       | Disattiva temporaneamente l'aula da tutto il sistema                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                              |
| Richiedi check-in (QR) | Campo a **3 stati** (Select): **Eredita dall'edificio** (default), **Forza ON**, **Forza OFF**. La label ricorda il default dell'edificio fra parentesi. La cascata building → room è valutata centralmente (vedi §12.6 → "Check-in per edificio"). Quando il valore effettivo è OFF: niente auto-cancellazione dopo i 15 min di tolleranza, niente email "Prenotazione annullata: nessun check-in", niente badge "Senza check-in" su MyBookings, il bottone "Stampa QR aula" sparisce e la pagina `/check-in/room/:id` mostra il banner "Check-in non richiesto" |
| Richiede approvazione  | Per le sale concerti / auditorium: ogni prenotazione passa per §7.1                                                                                                                                                                                                                                                                                                                                                                                                                                                                                               |
| QR check-in (PNG)      | Bottone per scaricare il cartello PNG da stampare e affiggere in aula                                                                                                                                                                                                                                                                                                                                                                                                                                                                                             |

### 5.5 Form Dotazione (Equipment)

Permette di descrivere lo strumentario di una specifica aula: nome, tipologia, quantità, marca/modello, in funzione (sì/no). Puoi pre-compilare nome e tipo scegliendo dal **catalogo dotazioni** (vedi §5.7).

### 5.6 Bulk action floating bar

Selezionando edifici o aule (checkbox), in basso compare una card fissa con i conteggi degli elementi selezionati e i bottoni **Deseleziona** ed **Elimina**. La cancellazione di un edificio rimuove a cascata anche le sue aule, le dotazioni e le prenotazioni; lo stesso vale per la cancellazione di un'aula. Cadenza ti riporta i conteggi finali nel toast (es. "5 aule eliminate, 12 prenotazioni rimosse").

### 5.7 Tab "Dotazioni"

![Tab Dotazioni — catalogo template riusabili da assegnare alle aule](screenshots/structure-dotazioni.png)

Il catalogo riusabile delle dotazioni (template). Una volta creato il template "Pianoforte verticale", lo riusi assegnandolo a tutte le aule che lo posseggono in due click. Cambiare il template aggiorna automaticamente tutte le aule che lo usano.

### 5.8 Vista pubblica `/rooms`

La pagina `/rooms` (visibile a tutti gli utenti loggati) mostra le aule **raggruppate per edificio**, con sezioni espandibili e un colore identificativo per ogni edificio. Riduce lo scroll su istituti con più sedi e rende immediato distinguere "Aula 12 — Storico" da "Aula 12 — Succursale". Lo stato espanso/collassato di ogni gruppo viene ricordato durante la sessione.

---

## 6. ⭐ Regole prenotazione

URL: `/admin/rules`

Questa è la sezione che governa **chi può prenotare cosa, quando e per quanto tempo**. Le regole sono lo strato di policy che Cadenza applica a ogni nuova prenotazione: la prenotazione passa solo se **tutte** le regole applicabili la consentono.

![Pagina Regole prenotazioni — vista d'insieme con 4 tab](screenshots/rules-overview.png)

La pagina ha **quattro macro-tab** in alto:

```
Regole prenotazioni
├─ Per ruolo            (limiti base per studenti / docenti / admin)
├─ Quote                (limiti per stanza / edificio / tipo aula)
├─ Quote prestiti       (analogo per inventario strumenti)
└─ Eccezioni            (override temporanei per ruolo, aula e finestra)
```

### 6.0 Come Cadenza valuta una prenotazione (in sintesi)

Quando un utente prova a prenotare, Cadenza verifica in ordine:

1. L'utente è **attivo e approvato**.
2. L'aula è **prenotabile** (non disattivata, non cestinata).
3. Non c'è già **un'altra prenotazione** confermata sull'aula nella stessa fascia oraria.
4. L'utente non ha **un'altra prenotazione confermata in un'altra aula** nella stessa fascia (un docente non può fisicamente essere in due posti).
5. La regola **per ruolo** (max ore/settimana, durata massima, finestra oraria, cooldown, ecc.) è rispettata.
6. Le **quote** specifiche (per tipo aula, stanza, edificio) sono rispettate.
7. Nessuna **eccezione `block`** copre quella fascia oraria/aula/ruolo.
8. Se l'aula richiede approvazione, la prenotazione viene salvata in stato `pending_approval` (vedi §7.1).

Se uno dei controlli fallisce, l'utente vede un messaggio leggibile nella propria interfaccia che spiega esattamente cosa non torna (es. "Hai superato le ore settimanali consentite").

Giorni, settimane e mesi si contano secondo il fuso orario dell'istituto: una prenotazione alle 00:30 conta sul giorno in cui inizia.

> **Prenotazioni del Monte Ore**: quelle create dal piano didattico (§8) non consumano le ore e le quote delle prenotazioni libere e non seguono durata massima e anticipo. Occupano però l'aula e il tempo del docente, quindi nessun altro può prenotare la stessa aula in quella fascia.

### 6.1 Tab "Per ruolo"

![Tab Per ruolo — limiti base per studenti, docenti e admin](screenshots/rules-per-ruolo.png)

Tre toggle in alto per scegliere il ruolo (Studenti · Docenti · Admin). Sotto, un form con i parametri che valgono per quel ruolo:

| Campo                                     | Default                     | Significato                                                                                                                                                                                   |
| ----------------------------------------- | --------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **Max prenotazioni attive contemporanee** | 5                           | Numero massimo di prenotazioni future contemporanee.                                                                                                                                          |
| **Max ore / settimana**                   | 10 (studente), 20 (docente) | Tetto orario settimanale (lun–dom).                                                                                                                                                           |
| **Max ore / giorno**                      | 4                           | Tetto giornaliero.                                                                                                                                                                            |
| **Durata massima prenotazione**           | 120 minuti                  | Una prenotazione di 3h va spezzata in più slot.                                                                                                                                               |
| **Durata minima prenotazione**            | 30 minuti                   | Slot minimo (allineato al granularità del calendario).                                                                                                                                        |
| **Anticipo massimo (giorni)**             | 14                          | Quanto in anticipo si può prenotare. Studente=14, docente=30 tipici.                                                                                                                          |
| **Anticipo minimo (minuti)**              | 0                           | Per evitare prenotazioni "fra 5 minuti" su aule libere. Docente=0, studente=15 tipici.                                                                                                        |
| **Cancellation cutoff (ore)**             | 2                           | Sotto questa soglia, cancellare conta come no-show (e va a impattare le statistiche).                                                                                                         |
| **Richiede approvazione**                 | falso                       | Se vero, **tutte** le prenotazioni di quel ruolo passano per la coda di approvazione (utile per il primo periodo dei nuovi studenti).                                                         |
| **Allow same-day**                        | vero                        | Permettere prenotazioni in giornata.                                                                                                                                                          |
| **Orario apertura / chiusura**            | 08:00 / 22:00               | Fuori finestra le prenotazioni vengono rifiutate.                                                                                                                                             |
| **Cooldown tra prenotazioni** (minuti)    | 0                           | Minuti minimi tra la fine di una prenotazione e l'inizio della successiva dello stesso utente. Utile per evitare il "trucco" di concatenare due slot da 2h per fare di fatto un blocco da 4h. |

#### Configurazione consigliata per la prima messa in opera

```
ruolo studente:
  max attivi=5, max settimanali=10h, max giornaliere=4h
  durata max=120 min, durata min=30 min
  anticipo max=14 gg, anticipo min=15 min, cutoff=2h
  no approvazione, no same-day=falso, 08:00–22:00

ruolo docente:
  max attivi=20, max settimanali=40h, max giornaliere=8h
  durata max=240 min, durata min=30 min
  anticipo max=60 gg, anticipo min=0, cutoff=2h
  no approvazione, allow same-day=vero, 07:00–23:00

ruolo admin:
  illimitato (lascia 0 o vuoto per "nessun limite")
  altro come docente
```

> I campi a `0` significano "nessun limite". Non confonderli con "campo non valorizzato".

### 6.1bis Scenari guidati per la configurazione "Per ruolo"

Per aiutarti a partire, ecco tre profili di Conservatorio reali e i parametri consigliati. Adattali poi alla tua realtà locale.

#### Scenario A — Conservatorio piccolo / medio (≤ 200 studenti, 1 sede)

| Parametro                 | Studente | Docente | Razionale                                                           |
| ------------------------- | -------- | ------- | ------------------------------------------------------------------- |
| Max prenotazioni attive   | 5        | 15      | Lo studente non deve "occupare" il calendario settimane in anticipo |
| Max ore / settimana       | 12       | 30      | 2h al giorno × 6 giorni per lo studente è generoso                  |
| Max ore / giorno          | 4        | 8       | Studente non studia per 8h, docente sì                              |
| Durata max prenotazione   | 120      | 240     | Lo studente fa lezione + studio personale                           |
| Anticipo max (gg)         | 14       | 60      | Il docente programma il semestre, lo studente vede 2 settimane      |
| Anticipo min (min)        | 15       | 0       | Lo studente deve "decidersi" 15 min prima                           |
| Cancel cutoff (h)         | 2        | 2       | Sotto le 2h conta come no-show                                      |
| Orario apertura/chiusura  | 08-22    | 07-23   | Il docente inizia presto e chiude più tardi                         |
| Cooldown tra prenotazioni | 30 min   | 0       | Anti-aggiramento del cap giornaliero per gli studenti               |

#### Scenario B — Conservatorio grande (> 400 studenti, 2-3 sedi, sala concerti)

Stessi parametri di A, con queste differenze:

- **Max ore / settimana studente: 8** (più persone in coda → ognuno ne usa di meno)
- **Max ore / giorno studente: 3**
- **Anticipo max studente: 7 gg** (rotazione più rapida)
- Aggiungi una **quota dedicata** sulle aule "premium" (vedi §6.2 esempio Q3)
- Considera il **cooldown 60 min** per gli studenti se vedi che concatenano sistematicamente

#### Scenario C — Sessione esami / saggi (modalità intensiva, 2-3 settimane all'anno)

Non cambiare le regole base. Crea invece **eccezioni temporanee** (vedi §6.3) per:

- Sospendere quota weekend (`time_window` con `daysOfWeek=sab+dom`, `Ore max=999`)
- Aprire l'orario serale fino alle 24 per i docenti (eccezione su ruolo docente)
- Limitare l'aula concerti a "solo prenotazioni dell'esame" (eccezione `block` con scope aula)

Le eccezioni scadono in automatico alla data finale: niente da ricordare di ripristinare a posteriori.

### 6.2 Tab "Quote"

![Tab Quote — limiti granulari per stanza, edificio, tipo aula](screenshots/rules-quote.png)

Una **quota** è un sotto-limite più stringente per uno specifico target. Cadenza applica **prima** la regola per ruolo e **poi** tutte le quote che corrispondono al target della prenotazione, prendendo il limite più basso.

> **In una frase**: "_la regola di ruolo dice quanto vale per tutto il sistema; la quota dice quanto vale per una specifica risorsa_". Se per uno studente il ruolo dice 12 h/sett ma esiste una quota "Aula 12: max 2h/sett per studente", quello studente farà al massimo 2h in Aula 12 + altre 10h sparse altrove.

#### Tipi di scope

| Scope           | Esempio                        | Uso tipico                                                     |
| --------------- | ------------------------------ | -------------------------------------------------------------- |
| `roomType`      | studio · aula · concerto       | "Studenti possono prenotare la sala concerti max 4h/settimana" |
| `equipmentType` | pianoforte_coda · contrabbasso | "Solo pianisti possono prenotare aule con pianoforte a coda"   |
| `room`          | aula 101                       | Limite specifico su una stanza (es. la più richiesta)          |
| `building`      | edificio_centrale              | Limite per edificio (utile se uno è in ristrutturazione)       |
| `global`        | \*                             | Limite globale (oltre quello di ruolo)                         |

#### Tetti che puoi mettere su una quota

Ogni quota può combinare uno o più di questi tetti — Cadenza applica il **più stringente** che trova:

| Tetto                  | Significato                                 |
| ---------------------- | ------------------------------------------- |
| Max ore / giorno       | Tetto giornaliero su quel target            |
| Max ore / settimana    | Tetto settimanale (lun–dom)                 |
| Max ore / mese         | Tetto del mese solare                       |
| Max prenotazioni       | Numero massimo di prenotazioni nel periodo  |
| Giorni della settimana | Lista giorni cui si applica (vuoto = tutti) |
| Fascia oraria          | Inizio – Fine entro cui la quota agisce     |

> Almeno **un tetto** > 0 deve essere presente: una quota "0 ore in tutto" significa "blocca completamente quel target per quel ruolo" e ha un nome dedicato (eccezione `block`, vedi §6.3).

#### Esempi pratici di quote

| #   | Ruolo    | Scope           | Scope value                 | Tetto                 | Giorni  | Orario      | Note                                                   |
| --- | -------- | --------------- | --------------------------- | --------------------- | ------- | ----------- | ------------------------------------------------------ |
| Q1  | studente | `roomType`      | concerto                    | 0                     | tutti   | —           | Studenti non possono prenotare sale concerti           |
| Q2  | docente  | `roomType`      | concerto                    | 4 h/mese              | tutti   | —           | Docenti: sala concerti solo per prove serie            |
| Q3  | studente | `room`          | "Aula 12 — Pianoforte coda" | 2 h/sett              | tutti   | —           | Aula contesa: massimo 2h/settimana per studente        |
| Q4  | studente | `global`        | \*                          | 6 h totali            | sab-dom | —           | Limite weekend: 6h totali sab + dom                    |
| Q5  | studente | `building`      | "Sede succursale"           | 0                     | tutti   | —           | Edificio in ristrutturazione                           |
| Q6  | studente | `equipmentType` | pianoforte_coda             | 4 h/sett              | tutti   | —           | Solo se studente di pianoforte può prenotare il "coda" |
| Q7  | docente  | `roomType`      | concerto                    | 8 h/sett              | tutti   | 18:00–22:00 | Concerto disponibile solo la sera per i docenti        |
| Q8  | studente | `room`          | "Sala 3 — Sala prove"       | 3 h/giorno · 9 h/sett | tutti   | 09:00–22:00 | Limite giornaliero + settimanale combinati             |

#### Sequenza di applicazione (cosa succede passo-passo)

Quando uno studente prova a prenotare 2h in Aula 12 (pianoforte coda) il martedì dalle 14 alle 16, Cadenza fa così:

1. Verifica la regola di ruolo (es. studente: max 12 h/sett · max 4 h/giorno) → OK ammesso ne ha già fatte 8 nella settimana e 0 nella giornata.
2. Cerca le quote che riguardano questa prenotazione:
   - Q3 `room` "Aula 12" — max 2 h/sett → contiamo le ore già prenotate in Aula 12 questa settimana
   - Q6 `equipmentType` pianoforte_coda — max 4 h/sett → contiamo le ore in qualunque aula con questa dotazione
3. **Limite più stretto vince**. Se Q3 dice ne ha già 1h e Q6 dice 2h:
   - Q3 ammette ancora 1h
   - Q6 ammette ancora 2h
   - **Cadenza accetta solo 1h** (il minimo dei due) → l'utente vede "Hai raggiunto il limite per Aula 12".
4. Se nulla blocca, la prenotazione viene salvata (oppure va in approvazione se l'aula lo richiede).

> **Quote vs eccezioni**: la quota è **strutturale e permanente** ("Aula 12 vale così tutto l'anno"). L'eccezione è **temporanea** ("dal 1 al 30 giugno cambiamo le regole"). Vedi §6.3 per le eccezioni.

### 6.2bis Tab "Quote prestiti"

![Tab Quote prestiti — limiti per famiglia, strumento e globali sull'inventario](screenshots/rules-quote-prestiti.png)

Stesso schema delle quote aule, ma applicato all'**inventario strumenti**:

| Campo           | Significato                                                                                                 |
| --------------- | ----------------------------------------------------------------------------------------------------------- |
| Ruolo           | Admin · Docente · Studente                                                                                  |
| Scope           | `family` (archi, fiati, ecc.) · `instrument` · `global`                                                     |
| Max simultanei  | Quanti prestiti aperti contemporaneamente. Contano tutte le richieste aperte, anche con date future diverse |
| Max giorni anno | Quanti giorni cumulati in un anno solare                                                                    |
| Attivo          | Disabilita la quota senza eliminarla                                                                        |

### 6.3 Tab "Eccezioni"

![Tab Eccezioni — override temporanei per utenti o aule specifiche](screenshots/rules-eccezioni.png)

Le eccezioni sono **regole temporanee** che entrano in gioco al posto (o in aggiunta) di quelle normali. La differenza con le quote di §6.2 è la **scadenza**: una quota vale finché non la cancelli; un'eccezione ha una data di inizio e una di fine.

Le eccezioni **sospendono o sostituiscono** una regola/quota per:

- una **finestra temporale** specifica (es. "durante la sessione esami sospendi la quota weekend")
- uno **specifico ruolo** (es. "tutti gli studenti dal 1 al 15 giugno")
- una **specifica aula** (es. "Aula 5: max 2h/giorno per gli studenti dal 1 al 30 giugno")
- una combinazione delle precedenti (ruolo + aula + finestra)

L'eccezione ha priorità sulla regola/quota originaria. Ogni modifica viene tracciata nel registro attività.

#### Due tipi di eccezione

Cadenza supporta due tipi di eccezione, da scegliere al momento della creazione:

| Tipo          | Cosa fa                                                                                                                                                                                         | Caso d'uso tipico                                                                                                                  |
| ------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------- |
| `block`       | **Chiusura totale** del target nella finestra. Nessuna prenotazione passa.                                                                                                                      | Aula in ristrutturazione, sciopero, festa patronale, evento istituzionale che occupa l'intera struttura                            |
| `time_window` | **Cambia il limite di ore** nella finestra. La prenotazione passa solo se sotto il nuovo tetto. Può **rilassare** (più ore del solito) o **stringere** (meno ore) rispetto alla regola normale. | Sessione esami: "lo studente può fare 999h/sett (di fatto illimitato)" oppure "Aula 5 a numero chiuso: max 2h/giorno per studente" |

#### Lista eccezioni — toolbar e filtri

In alto sopra la tabella:

- **Filtro Ruolo**: tutti i ruoli · studenti · docenti · admin.
- **Filtro Aula**: tutte le aule · oppure scegli una specifica aula. Le aule sono ordinate `Sede · Aula` (es. "Conservatorio Storico · Aula 12") per non confondersi quando ci sono numeri ripetuti tra edifici diversi.

> Le aule la cui Sede è stata cestinata da `/admin/structure` non compaiono nei due Select.

Ogni riga della lista mostra: nome dell'eccezione + tipo (`block` viola scuro · `time_window` ambra), il badge ruolo, il badge viola **"Aula X"** se è scoped, la finestra date e l'icona attiva/non attiva.

#### Form Eccezione

![Dialog Nuova Eccezione — campi del form, incluso il Select Aula](screenshots/rules-eccezione-dialog.png)

| Campo                  | Descrizione                                                                 |
| ---------------------- | --------------------------------------------------------------------------- |
| Nome                   | Etichetta libera (es. "Saggi sessione estiva")                              |
| Tipo                   | `block` (chiusura totale) oppure `time_window` (limite ore in una finestra) |
| Si applica a           | Tutti · solo studenti · solo docenti · solo admin                           |
| **Aula**               | Tutte le aule (default) oppure una specifica aula                           |
| Ore max nella finestra | Solo se `time_window` (es. 2 ore)                                           |
| Giorni della settimana | 7 bottoni Lun–Dom; vuoto = ogni giorno                                      |
| Data singola / range   | Toggle: data unica oppure dal–al                                            |
| Fascia oraria          | Inizio – Fine (facoltativa)                                                 |
| Note                   | Testo libero                                                                |
| Attivo                 | Spegni per disabilitarla senza eliminarla                                   |

> **Pre-popolamento aula**: se apri il dialog mentre il filtro lista "Aula" è valorizzato, il Select del form parte già su quella aula.

> **Semantica scope aula**:
>
> - `block` con aula scoped → blocca solo prenotazioni su quell'aula (es. ristrutturazione di una singola aula); le altre aule restano libere.
> - `time_window` con aula scoped → "max X ore **in quell'aula**". Esempio: "Aula 12: max 2h/giorno per studente, dal 1 al 30 giugno" non impedisce di fare altre 2h nell'Aula 5 lo stesso giorno.
> - Aula = "Tutte" → la regola vale **per tutte le aule** (eccezione globale).

> **Nudge visivo**: se la data finale è nel passato, un banner azzurro avvisa che l'eccezione ignorerà comunque le nuove prenotazioni.

#### Scenari guidati per le eccezioni

I 6 casi più frequenti, con i parametri esatti da inserire nel form:

##### Scenario 1 — Aula in ristrutturazione (1 settimana)

> _"L'Aula 7 viene tinteggiata dal 12 al 18 maggio. Nessuno deve prenotarla."_

| Campo        | Valore                          |
| ------------ | ------------------------------- |
| Nome         | "Aula 7 — tinteggiatura"        |
| Tipo         | `block`                         |
| Si applica a | Tutti                           |
| Aula         | "Sede Storica · Aula 7"         |
| Dal · Al     | 2026-05-12 · 2026-05-18         |
| Note         | "Riapertura prevista lunedì 19" |

> Al salvataggio Cadenza ti chiede se ci sono già prenotazioni in quel range. Vedi più sotto **"Sovrapposizioni storiche"**.

##### Scenario 2 — Sessione esami: weekend illimitato per docenti (2 settimane)

> _"Dal 10 al 25 giugno i docenti possono prenotare anche sabato/domenica senza il tetto weekend di 6h."_

| Campo                  | Valore                                  |
| ---------------------- | --------------------------------------- |
| Nome                   | "Esami giugno — weekend libero docenti" |
| Tipo                   | `time_window`                           |
| Si applica a           | Solo docenti                            |
| Aula                   | Tutte le aule                           |
| Ore max nella finestra | 999 (di fatto illimitato)               |
| Giorni                 | sab + dom                               |
| Dal · Al               | 2026-06-10 · 2026-06-25                 |

##### Scenario 3 — Sala concerti riservata per saggio finale (1 giorno)

> _"Il 15 giugno la sala concerti è prenotabile SOLO da chi ha l'esame, dalle 18 alle 23."_

Combo di due eccezioni:

1. `block` su sala concerti per tutti dalle 00 alle 18 + dalle 23 alle 24 → la sala è chiusa fuori orario.
2. Prenoti tu (admin) la sala concerti per il candidato — la prenotazione passa perché un admin può sempre forzare se serve.

In alternativa, più rapida: una singola eccezione `block` su tutte le aule **eccetto** chi ha già la prenotazione manuale fatta dall'admin (Cadenza non blocca le prenotazioni create prima dell'eccezione).

##### Scenario 4 — Aula contesa: numero chiuso temporaneo (1 mese)

> _"L'Aula 12 (con il pianoforte coda) è troppo richiesta a maggio. Limitiamola a max 2h/giorno per studente, dal 1 al 31 maggio."_

| Campo                  | Valore                           |
| ---------------------- | -------------------------------- |
| Nome                   | "Aula 12 — numero chiuso maggio" |
| Tipo                   | `time_window`                    |
| Si applica a           | Solo studenti                    |
| Aula                   | "Sede Storica · Aula 12"         |
| Ore max nella finestra | 2 (= max 2h/giorno)              |
| Giorni                 | tutti                            |
| Dal · Al               | 2026-05-01 · 2026-05-31          |

> Importante: la finestra "ore max" qui è interpretata come **massimo per giorno** (la finestra giornaliera). Per cambiarla in settimanale, usa una quota in §6.2 invece di un'eccezione.

##### Scenario 5 — Vacanze di Natale: chiusura totale (2 settimane)

> _"Dal 24 dicembre al 6 gennaio nessuno deve poter prenotare niente."_

| Campo        | Valore                  |
| ------------ | ----------------------- |
| Nome         | "Chiusura natalizia"    |
| Tipo         | `block`                 |
| Si applica a | Tutti                   |
| Aula         | Tutte le aule           |
| Dal · Al     | 2026-12-24 · 2027-01-06 |

> In alternativa puoi usare **Calendario didattico → Sospensioni / festività** del Monte Ore (§8.7): oltre a bloccare le prenotazioni, sospende le lezioni del Monte Ore già pianificate in quelle date.

##### Scenario 6 — Sciopero / festa patronale (1 giorno)

> _"Il 16 ottobre è la festa di Santa Cecilia, patrona dei musicisti. Conservatorio chiuso."_

| Campo        | Valore               |
| ------------ | -------------------- |
| Nome         | "Santa Cecilia 2026" |
| Tipo         | `block`              |
| Si applica a | Tutti                |
| Aula         | Tutte le aule        |
| Dal · Al     | 2026-10-16 (singola) |

#### Combinazione di più eccezioni

Le eccezioni sono **additive**: tutte quelle che corrispondono al target della prenotazione vengono valutate. Se due eccezioni si toccano:

- Due `block` → l'utente vede comunque "aula chiusa".
- Un `block` + un `time_window` → vince il `block` (il blocco totale è più stringente).
- Due `time_window` → vince il limite più basso.

Esempio: hai un'eccezione "Aula 12 max 2h/giorno per maggio" (Scenario 4) e ne crei una seconda "Esami giugno — weekend libero" (Scenario 2). Per uno studente che prova a prenotare l'Aula 12 il sabato 1 giugno, vale solo la prima (la seconda è per docenti).

#### Sovrapposizioni storiche al setup di chiusure

Quando crei un'eccezione di tipo **`block`** (chiusura aula/edificio per ristrutturazione, sciopero, festa patronale), Cadenza ti chiede subito **"ci sono prenotazioni già confermate che cadono in questo blocco?"**:

1. Salvi l'eccezione.
2. Si apre un dialog di follow-up con l'elenco delle prenotazioni in conflitto. Quelle collegate al piano didattico (Monte Ore) hanno il badge **"Monte Ore"**.
3. Bottone **"Cancella tutte ($N)"** → batch cancel in transazione: le prenotazioni cancellate ricevono il motivo (testo obbligatorio) ed email automatica all'utente. Per le prenotazioni Monte Ore, lo slot collegato viene "lockato" così che la rigenerazione non le ricrei.

Anche se chiudi senza cancellare nulla, l'eccezione `block` resta attiva: blocca le **prenotazioni future** dal momento della creazione in poi (l'anteprima serve solo a smaltire lo storico).

### 6.4 Granularità slot

Il "minimo comune multiplo" temporale del sistema è **30 minuti**. Tutte le quote/regole agiscono su questa griglia. È configurabile a livello globale ma sconsigliato cambiarlo dopo il go-live perché potrebbe confondere chi ha già preso l'abitudine.

### 6.5 Errori comuni di configurazione

| Sintomo                                                                   | Causa probabile                                                              | Cosa fare                                                                                                                        |
| ------------------------------------------------------------------------- | ---------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------- |
| Studenti non riescono a prenotare aule libere                             | Quota globale impostata a `0` (= bloccato) anziché vuota                     | Lascia il campo VUOTO per "nessun limite" — `0` significa zero ore                                                               |
| Errore "fuori orario" per docenti dopo le 22                              | Orario chiusura troppo restrittivo per il ruolo                              | Aumenta l'orario di chiusura nel tab "Per ruolo" per quel ruolo                                                                  |
| Quota mensile non scatta                                                  | Ore = 0 interpretato come "nessun limite"                                    | Imposta un valore intero positivo                                                                                                |
| Eccezione non applicata                                                   | Date invertite (`Dal > Al`), oppure interruttore "Attivo" disattivato        | Controlla nella tab Eccezioni l'icona verde/grigia e le date                                                                     |
| Errore "intervallo minimo violato" su prenotazioni back-to-back legittime | Cooldown troppo alto sul ruolo docente                                       | Rivedi il cooldown in §6.1, valuta se metterlo solo su studente                                                                  |
| Errore "conflitto logico utente" durante generazione Monte Ore            | Pattern Monte Ore con slot concentrici legittimi (es. masterclass in 2 aule) | Il generator di Monte Ore lo bypassa correttamente; se il blocco persiste leggi la nota nello "Stato generazione" della proposta |

---

## 6bis. ⭐ Gestione prenotazioni (macro pagina)

URL: `/admin/bookings-management` — voce di sidebar **Gestione prenotazioni**.

Una sola pagina concentra tutto ciò che riguarda le _regole e l'amministrazione delle prenotazioni quotidiane_: sostituisce le vecchie voci separate _Regole prenotazioni_, _Tipi prenotazione_ e _Approvazioni_.

<!-- TODO screenshot: pagina /admin/bookings-management con i 3 tab visibili in alto a card grandi -->

### 6bis.1 Layout

La pagina ha la stessa larghezza delle altre pagine admin (`max-w-6xl`) e ospita **3 tab** stilizzati come card grandi, ciascuno con icona colorata, titolo e sottotitolo. La card del tab attivo è evidenziata.

| Tab                   | Icona / Colore         | Cosa contiene                                                                                                  | Vecchio URL            |
| --------------------- | ---------------------- | -------------------------------------------------------------------------------------------------------------- | ---------------------- |
| **Regole**            | ⚖️ Scale, ambra        | Policy di prenotazione, finestre orarie consentite, quote per ruolo / corso / utente, eccezioni (vedi §6)      | `/admin/rules`         |
| **Tipi prenotazione** | 🏷️ Tag, verde          | Catalogo dei tipi (`lezione`, `prova`, `concerto`, `studio_individuale`, `altro`, ...) con label e colore card | `/admin/booking-types` |
| **Approvazioni**      | 📋 ClipboardCheck, blu | Coda richieste in attesa (`pending_approval`), con **badge counter `N`** quando ci sono richieste in sospeso   | `/admin/approvals`     |

> **Backward compatibility**: i tre vecchi URL (`/admin/rules`, `/admin/booking-types`, `/admin/approvals`) sono **redirect 301** al tab corrispondente della macro pagina. I bookmark salvati dagli admin continuano quindi a funzionare senza intervento.

### 6bis.2 Tab "Regole"

Contenuto identico a quanto descritto in §6 (Regole per ruolo, Quote, Eccezioni). Quando entri nella macro pagina da `/admin/bookings-management` senza specificare il tab nell'URL (`?tab=`), parte di default su questo.

### 6bis.3 Tab "Tipi prenotazione"

Catalogo dei tipi che lo studente / docente vede nel dropdown "Tipo prenotazione" del form `BookingFormDialog`. Per ciascun tipo:

- **Codice tecnico** (immutabile dopo creazione, usato in API e nelle relazioni — es. `studio_individuale`, `lezione`).
- **Etichetta italiana** (visibile nel dropdown — es. "Studio individuale", "Lezione").
- **Colore card** (riprodotto sul calendario, sull'Infopoint e nell'export Excel — vedi §12.4bis per la mappatura cromatica).
- **Ruoli abilitati** (chi può scegliere questo tipo: studente / docente / admin).

> **Attenzione**: spegnere un tipo prenotazione lo rende invisibile nei form futuri, ma **non** modifica le prenotazioni storiche già taggate con quel tipo, che restano nel DB con il loro `bookingType` originale.

### 6bis.4 Tab "Approvazioni"

Contenuto identico a §7.1 (coda `pending_approval`). Il contatore sul tab si aggiorna da solo ogni minuto — comodo per la prima cosa al lunedì mattina.

### 6bis.5 Perché una macro pagina

Dal feedback raccolto da 4 Conservatori pilota, le tre voci separate generavano confusione (gli admin pensavano che "Approvazioni" fosse un'altra cosa rispetto alle prenotazioni). Il raggruppamento aiuta a:

1. **Ridurre il rumore in sidebar** — meno voci, meno tempo a cercare.
2. **Spostare il focus dalla "funzione" alla "macroarea di gestione"** — un admin che apre _Gestione prenotazioni_ trova in 1 click tutto ciò che serve per amministrare le prenotazioni.
3. **Mantenere il flusso lunedì-mattina senza change-context** — badge counter ben visibile sul tab Approvazioni, click, processi, torni al tab Regole se serve cambiare una quota.

---

## 7. Approvazioni · Registro attività · Bookings

Tre pagine distinte ma correlate:

- **§7.1 Approvazioni** (`/admin/approvals`) — coda dei nuovi `pending_approval` da approvare/rifiutare.
- **§7.2 Registro attività** (`/admin/activity-log`) — operazioni sulle **prenotazioni confermate future** (filtri, cancellazione in blocco, scambio aula).
- **§7.3 Bookings** (`/admin/bookings`) — alias di `/admin/activity-log`, mantenuto per i bookmark vecchi.

### 7.1 Approvazioni

URL: `/admin/approvals`

![Pagina Approvazioni — coda richieste pending + card "Variazioni Monte Ore" con badge](screenshots/approvals-overview.png)

Qui finiscono:

- prenotazioni su aule che richiedono approvazione (sale concerti, auditorium)
- prenotazioni di utenti il cui ruolo richiede approvazione (es. studenti in periodo di prova)
- prenotazioni modificate da un utente su un'aula che richiede approvazione: la modifica torna in coda
- posti della lista d'attesa accettati su un'aula che richiede approvazione

Le richieste degli amministratori non passano dalla coda.

Per ogni richiesta vedi: utente, ruolo, aula, edificio, data/ora, durata, motivo. I bottoni sono **✓ Approva** (la prenotazione diventa confermata e va nel calendario) e **✗ Rifiuta** (apre un dialog con la textarea "Motivo del rifiuto" — il messaggio arriva via email all'utente).

**Avviso via email**: per ogni nuova richiesta in attesa **tutti gli amministratori** ricevono un'email con il nome e l'email di chi ha prenotato. Vale anche per le prenotazioni rapide create da un modello.

In testa alla pagina compare anche una card-link a **"Variazioni Monte Ore"** con un contatore delle richieste in sospeso: ti porta a **Gestione Monte Ore**, dove apri la scheda **Richieste variazioni** (§8.12). Si aggiorna automaticamente ogni 60 secondi.

### 7.2 Registro attività ⭐

URL: `/admin/activity-log`

![Registro attività — tabella prenotazioni future con bulk-cancel e scambio aula](screenshots/activity-log-overview.png)

> Questa è la pagina che usi quando devi **intervenire su prenotazioni già confermate**: cancellarne molte d'un colpo (chiusura last-minute) o **scambiare** aula/orario fra due prenotazioni.

Mostra solo le prenotazioni **confermate e future**. La barra di ricerca cerca su nome, cognome, email, aula, edificio e motivo.

Le colonne sono: utente, aula, quando (data + orario), tipo. Spuntando una o più righe compare la barra di selezione con il riepilogo "N prenotazioni · M utenti distinti" + i bottoni:

- **⇄ Scambia** — visibile **solo** se hai selezionato esattamente 2 prenotazioni
- **✗ Cancella selezionate** — sempre visibile se la selezione è > 0

#### Cancellazione in blocco con motivo broadcast

1. Seleziona più prenotazioni (checkbox).
2. Click **Cancella selezionate** → dialog con textarea **"Motivo della cancellazione"** (almeno 10 caratteri).
3. Conferma → cancellazione in blocco + email broadcast a tutti gli utenti coinvolti, motivo incluso (senza esporre i nomi degli altri utenti).
4. Per le prenotazioni Monte Ore lo slot collegato viene riportato attivo, salvo che cada in un'eccezione `block` attiva (vedi §6.3).

Casi tipici: aula in ristrutturazione last-minute, sciopero, evento istituzionale.

#### Scambio aula tra due prenotazioni

Selezionando **esattamente 2** prenotazioni future, il bottone **"Scambia"** inverte aula e orario tra le due:

| Prima                           | Dopo                            |
| ------------------------------- | ------------------------------- |
| Booking A: Aula 5 · 10:00–12:00 | Booking A: Aula 8 · 14:00–15:00 |
| Booking B: Aula 8 · 14:00–15:00 | Booking B: Aula 5 · 10:00–12:00 |

Lo scambio avviene in modo **atomico** (o riesce su entrambe o non tocca nulla). Se nel frattempo qualcun altro è "entrato in mezzo" prenotando una delle aule, l'operazione viene annullata e ritenti.

### 7.3 Bookings page

URL: `/admin/bookings` — vecchio indirizzo che ora apre direttamente il **Registro attività**. Resta solo per i segnalibri esistenti.

![Pagina Bookings (alias) — stessa tabella del Registro attività](screenshots/bookings-overview.png)

### 7.4 Scheda concerto

Le prenotazioni di tipo **`concerto`** possono avere una **scheda informativa** dedicata che viene mostrata in rotazione sull'Infopoint (vedi §12.7) e nei feed pubblici. La scheda è gestita dal proprietario della prenotazione (docente) o dall'admin.

#### Come aprirla

Da **Le mie prenotazioni** individua una prenotazione di tipo `concerto` e scegli **Scheda concerto**. Se la scheda non esiste ancora, il form parte vuoto e il primo salvataggio la crea. La locandina si carica dopo aver salvato la scheda.

#### Campi della scheda

| Campo                     | Obbligatorio            | Note                                                                                                                                         |
| ------------------------- | ----------------------- | -------------------------------------------------------------------------------------------------------------------------------------------- |
| **Titolo**                | Sì                      | Es. "Concerto di primavera" — max 255 caratteri                                                                                              |
| **Tipologia evento**      | Sì (default `concerto`) | 5 opzioni: Concerto · Saggio · Masterclass · Conferenza · Lezione aperta                                                                     |
| **Descrizione breve**     | No                      | Sub-headline mostrata sotto al titolo sul kiosk (max 500 caratteri)                                                                          |
| **Lingua**                | No                      | Bandierina sul kiosk: IT · EN · FR · DE · ES o "Nessuna"                                                                                     |
| **Esecutori e strumenti** | No                      | Una riga per ciascun esecutore — vengono renderizzati come elenco sul kiosk (max 6 visibili)                                                 |
| **Autori e programma**    | No                      | Una riga per brano/autore — idem                                                                                                             |
| **Locandina**             | No                      | PNG, JPG, WEBP o HEIC, verticale 3:4. Ridotta automaticamente al massimo a 1200×1600. Se assente, il kiosk usa l'immagine di default sfocata |

#### Come appare sul kiosk

La slide concerto (in rotazione sull'Infopoint dopo le griglie aule) mostra:

- **Chip colorato in alto a sinistra** con la tipologia dell'evento, in 5 colori distinti:

| Tipologia        | Colore chip                |
| ---------------- | -------------------------- |
| `concerto`       | 🟡 ambra (default storico) |
| `saggio`         | 🔵 cyan                    |
| `masterclass`    | 🟣 fucsia                  |
| `conferenza`     | ⚪ grigio chiaro           |
| `lezione_aperta` | 🟢 smeraldo                |

- **Riga data + venue + 🇮🇹 lingua** (la bandierina compare solo se hai valorizzato il campo)
- **Titolo grande**
- **Sub-headline (descrizione)** sotto al titolo, se valorizzata
- **Esecutori** (colonna sinistra) e **Programma** (colonna destra)
- Background: la locandina caricata (nitida) oppure l'immagine default blurata

> Le schede concerto create prima della 1.15 appaiono come `concerto` (chip ambra): non serve aggiornarle a mano.

#### Quando aggiornare la scheda

- **Subito dopo aver prenotato la sala**, anche se mancano dettagli — almeno il titolo. Il kiosk inizia a mostrarla al pubblico nelle giornate precedenti il concerto (i giorni di anticipo si impostano nella card **Concerti** dell'Infopoint, §12.7).
- **Aggiungi la locandina** appena disponibile — il kiosk diventa molto più attrattivo.
- **Imposta la tipologia corretta** se non è un concerto in senso stretto — il chip cyan/fucsia/grigio/smeraldo cattura l'attenzione e comunica subito di che evento si tratta.

---

## 8. Monte Ore

URL: `/admin/monte-ore` — voce di sidebar **Gestione Monte Ore**, visibile solo su schermi larghi e solo se il modulo Monte Ore è attivo (§12.9).

### 8.1 Come funziona

Ogni docente compila ogni anno il proprio **piano Monte Ore**: le fasce settimanali di lezione e le date effettive in cui si tengono. Tu lo verifichi, assegni le aule e, approvandolo, Cadenza crea tutte le prenotazioni. Dopo l'approvazione il piano si cambia solo con **richieste di variazione**, che decidi tu.

Gli stati di un piano sono:

| Stato                   | Significato                                                                                                                                                    |
| ----------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **Bozza**               | Il docente lo sta compilando, oppure gli hai chiesto una modifica (§8.10)                                                                                      |
| **In attesa**           | Inviato dal docente o importato da Excel: aspetta la tua revisione                                                                                             |
| **Rifiutata**           | Rifiutato con motivazione: il docente può correggerlo e inviarlo di nuovo                                                                                      |
| **Prenotazioni create** | Approvato e operativo: le prenotazioni sono nel calendario                                                                                                     |
| **Approvata**           | Piano approvato ma ancora senza prenotazioni (per esempio dopo **Annulla generazione**): usa **Crea prenotazioni dal monte ore** per renderlo operativo (§8.9) |

Il ciclo di un anno, in breve:

1. Prepari e pubblichi l'anno accademico (§8.4) e ne controlli il calendario didattico (§8.6–§8.8).
2. I docenti compilano e inviano il piano entro la finestra di invio.
3. Verifichi aule e conflitti e approvi: le prenotazioni vengono create tutte insieme (§8.9).
4. Durante l'anno decidi le richieste di variazione (§8.12) e rivalidi i piani toccati da cambi di calendario o di contratto (§8.13).

### 8.2 Layout della pagina

In alto, la card con il selettore **Anno accademico** e il pulsante **Importa Excel** (§8.11). In header, il pulsante **Calendario didattico** porta alla pagina di configurazione dell'anno (§8.6).

Sotto, **3 schede**:

- **Proposte** — i piani dei docenti, con filtro per stato: In attesa (predefinito), Approvata, Prenotazioni create, Rifiutata, Bozza, Tutte. Ogni riga mostra docente, contratto se diverso da titolare, badge «importata», numero di fasce, ore pianificate rispetto alla soglia (verde se rispettata, ambra se no), stato e data di invio. **Apri** mostra il dettaglio.
- **Richieste variazioni** — le richieste dei docenti sui piani già operativi, con il contatore di quelle in attesa (§8.12).
- **Tipologie docenti** — i tipi di contratto e le loro ore (§8.3).

### 8.3 Contratti e tipologie docenti

Assegni il contratto dal form dell'utente docente (§3.5). Le tre tipologie di sistema sono:

| Tipologia                | Ore annuali                              |
| ------------------------ | ---------------------------------------- |
| **Titolare di cattedra** | 324 ore esatte                           |
| **Tempo definito**       | fino a 162 ore                           |
| **Collaborazione**       | ore individuali obbligatorie nell'utenza |

Il piano del docente deve rispettare la regola del suo contratto: per i titolari e le collaborazioni il totale deve coincidere con le ore previste, per il tempo definito non deve superarle.

![Tab Tipologie docenti — anagrafica contratti con soglia ore di default](screenshots/admin-monteore-contract-types.png)

Nella scheda **Tipologie docenti** (card **Tipologie contrattuali docenti**) la tabella mostra **Codice**, **Etichetta**, **Ore default**, **Vincolo giorni**, **Stato** e **Azioni**. Con **Nuova tipologia** crei un contratto personalizzato:

- **Etichetta** e **Codice** (il codice nasce dall'etichetta e non si cambia più)
- **Regola ore annuali**: Obiettivo esatto, Massimo o Minimo
- **Ore individuali obbligatorie nell'utenza docente**
- **Soglia di ore predefinita**: se vuota, vale la soglia dell'anno accademico
- **Esente dal vincolo 2-4 giorni/settimana**
- **Ordine in lista** e **Note interne (opzionale)**

Le tre tipologie di sistema mantengono la loro regola e si possono solo disattivare, non eliminare. Le tipologie precedenti o personalizzate restano disponibili e non vengono convertite in automatico. Se modifichi una tipologia già assegnata, Cadenza ti mostra quanti docenti sono coinvolti prima di salvare.

### 8.4 Anni accademici

Il selettore **Anno accademico** elenca gli anni dell'istituto con la fase («Passato», «In corso», «Prossimo», «Futuro»). Accanto all'anno scelto compaiono i badge della fase, della finestra di invio («Invio aperto» / «Invio chiuso») e dello stato. La scelta viene ricordata dal browser.

#### Stati dell'anno: bozza, pubblicato, archiviato

| Stato          | Significato                                                                                                                                                                    |
| -------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| **Bozza**      | Preparazione riservata all'amministrazione. I docenti non possono compilare né inviare piani per questo anno; il pulsante **Pubblica anno** lo rende utilizzabile              |
| **Pubblicato** | Anno operativo: i docenti compilano, tu approvi e gestisci le variazioni                                                                                                       |
| **Archiviato** | Anno concluso: **Archivia anno** compare solo per gli anni passati. Calendario e piani restano in sola lettura finché non usi **Ripubblica anno**. Nessun dato viene eliminato |

All'avvio del server Cadenza prepara in automatico, se mancano, l'anno corrente e il successivo con la configurazione standard. Questi anni nascono in **Bozza**: controllali e pubblicali. Gli anni già configurati non vengono toccati, comprese le festività che hai spostato o eliminato.

#### Creazione di un nuovo anno

Dal selettore scegli la voce finale **Crea nuovo anno accademico…**: si apre un dialog in due passi.

1. **Dati di partenza.** Indica l'anno (`AAAA/AAAA`, il secondo numero è il primo + 1; un anno già esistente si modifica dal calendario, non si ricrea) e l'**Origine dati**: _Configurazione standard_ oppure _Copia da un anno precedente_. In quest'ultimo caso scegli l'anno sorgente e le parti da copiare: regole (soglia ore, massimo variazioni, vincoli giornalieri), periodo lezioni e finestra di invio, sospensioni personalizzate, sessioni d'esame.
2. **Anteprima.** Controlla le date, la soglia, il massimo di variazioni, le sospensioni previste e il numero di giorni disponibili dal lunedì al sabato (non verifica le aule). Date e soglie si possono correggere qui, ma ogni modifica richiede di **aggiornare l'anteprima** prima di salvare.

Infine **Salva bozza** oppure **Pubblica anno**. Le sei sospensioni standard vengono sempre ricalcolate; le altre si copiano solo se lo scegli. I piani dei docenti e le prenotazioni non vengono mai copiati. Un anno copiato conserva giorno e mese delle date (il 29 febbraio diventa 28 febbraio quando serve): il giorno della settimana può cambiare, quindi controlla ponti e sessioni.

Le sei festività standard sono:

| Nome                    | Date                                |
| ----------------------- | ----------------------------------- |
| Immacolata              | 8 dicembre                          |
| Vacanze di Natale       | 24 dicembre → 6 gennaio             |
| Vacanze di Pasqua       | Venerdì Santo → Martedì dopo Pasqua |
| Festa della Liberazione | 25 aprile                           |
| Festa dei Lavoratori    | 1 maggio                            |
| Festa della Repubblica  | 2 giugno                            |

Sono modificabili ed eliminabili come qualsiasi altra sospensione (§8.7). Tutti i Santi e Ferragosto non sono inclusi: aggiungili a mano se servono.

### 8.5 Avvia: quale anno vedono i docenti

Normalmente Cadenza decide da sola quale anno mostrare ai docenti in base al calendario e alla finestra di invio. Accanto al selettore, per un anno **pubblicato**, c'è il pulsante:

- **Avvia** — dopo la conferma l'anno diventa «In corso» ed è quello che i docenti vedono; i precedenti diventano «Passato», il successivo «Prossimo». La finestra di conferma mostra come cambia la fase di ogni anno.
- **Ripristina automatico** — compare quando l'anno è già avviato: torna alla scelta automatica.

Può essere avviato un solo anno alla volta. Un anno in bozza o archiviato non si può avviare. Avviare un anno non apre la compilazione: l'invio dei piani segue sempre le date del calendario. Il docente vede in cima alla sua pagina che l'anno è stato attivato dall'amministrazione.

> **Quando usarlo**: a inizio settembre vuoi che i docenti vedano già il nuovo anno; oppure a fine giugno vuoi che continuino a vedere l'anno in corso per chiudere le ultime variazioni, mentre tu prepari il successivo.

### 8.6 Calendario didattico

URL diretto: `/admin/monte-ore/settings` — pulsante **Calendario didattico** nella pagina del Monte Ore. In alto trovi il selettore dell'anno e **Scarica template Excel** (§8.11).

![Calendario didattico Monte Ore — periodo lezioni, finestra di invio e soglie](screenshots/monteore-settings.png)

Card **Periodo lezioni e finestra inserimento**:

| Campo                                                   | Valore proposto per un nuovo anno        | Note                                                              |
| ------------------------------------------------------- | ---------------------------------------- | ----------------------------------------------------------------- |
| **Inizio / Fine anno accademico**                       | 1 novembre / 31 ottobre                  | Fissi, in sola lettura                                            |
| **Inizio lezioni** / **Fine lezioni**                   | primo lunedì dal 1 novembre / 31 ottobre | I docenti pianificano lezioni solo dentro questo periodo          |
| **Apertura invio docenti** / **Chiusura invio docenti** | 1 settembre / 31 ottobre                 | Periodo in cui i docenti possono inviare il piano                 |
| **Soglia minima ore**                                   | 324                                      | Vale per i docenti senza tipologia o override con ore proprie     |
| **Max richieste variazione / anno**                     | 3                                        | Può essere zero. Conta ogni richiesta inviata, anche se rifiutata |

Una richiesta di variazione con più modifiche conta una sola volta. Il conteggio è ripartito da zero con il flusso introdotto nella 1.17.

Un anno archiviato è in sola lettura: «Anno archiviato. Ripubblicalo per modificarlo.»

#### Vincoli giornalieri (opzionali)

Tre campi facoltativi applicano l'Art. 2 del Regolamento per l'espletamento del Monte Ore (es. Delibera C.A. 163/2019 del Conservatorio Tchaikovsky). Vuoto = nessun limite.

- **Max ore consecutive in un giorno** — in pratica è il totale delle ore di lezione nello stesso giorno della settimana.
- **Pausa obbligatoria dopo (ore)** + **Durata pausa (minuti)** — oltre quel numero di ore di lezione consecutive serve una pausa di almeno quei minuti. Due lezioni separate da meno minuti contano come un unico blocco.

I due campi della pausa vanno compilati entrambi o lasciati entrambi vuoti; altrimenti il salvataggio è bloccato con il messaggio «Compila entrambi i campi della pausa (ore + minuti), oppure lasciali entrambi vuoti.»

Quando un docente supera i limiti, vede un avviso con i giorni da correggere (es. «Lunedì: 10h totali (massimo: 9h)») e non può inviare il piano finché non li risolve.

> I limiti di **2-4 giorni diversi a settimana** non sono un campo del calendario: valgono per tutti i piani, salvo i docenti esentati nel form utente (§3.5) o con una tipologia esente (§8.3).

#### Modifiche che toccano lezioni già pianificate

Se cambi periodo lezioni, sospensioni o sessioni d'esame e la modifica coinvolge date già scelte nei piani, Cadenza ti mostra quanti piani e quali date sono toccati e chiede conferma. Confermando:

- le lezioni future coinvolte vengono sospese e le loro prenotazioni cancellate;
- i piani vengono segnati **da rivalidare** (§8.13) e il docente riceve un'email.

Le date già svolte non vengono riscritte. Riaprire delle date non riattiva da sola le lezioni cancellate: per ripristinarle serve una scelta esplicita.

### 8.7 Sospensioni / festività

Nella pagina del calendario, la card **Sospensioni / festività** elenca le chiusure dell'anno con **Nome**, date, **Tipo** e **Azioni** (✎ **Modifica sospensione**, 🗑 **Elimina sospensione**, con conferma). Le sessioni d'esame hanno una card propria (§8.8).

Il **Tipo** decide come appare la chiusura nella griglia dei docenti:

- **Parziale (giorni rossi)** — i giorni inclusi diventano celle rosse non cliccabili.
- **Settimana intera (riga nascosta)** — la settimana sparisce dalla griglia.

Con **Aggiungi** compili **Nome**, **Dal**, **Al** e **Tipo**. Solo per una nuova sospensione **Parziale** puoi spuntare **Applica anche alle prenotazioni regolari di tutti gli utenti**: Cadenza crea un'eccezione di blocco nelle regole di prenotazione (§6.3) per le stesse date. Se poi modifichi la sospensione, l'eccezione si aggiorna; se la elimini, sparisce anche l'eccezione.

Se esiste già una sospensione con lo stesso nome e le stesse date, Cadenza non ne crea un doppione.

Sospensioni tipiche da verificare all'inizio dell'anno (le sei festività standard ci sono già):

- Ferie istituzionali e ponti (es. 1–7 settembre)
- Eventi straordinari (es. saggi pubblici dell'istituto)
- Festività locali (es. il Santo patrono)

### 8.8 Sessioni d'esame

Sotto le sospensioni, la card **Sessioni d'esame** elenca i periodi di esame con **Nome**, **Dal**, **Al**, **Note** e **Azioni**. Con **Aggiungi sessione** apri il dialog **Nuova sessione d'esame** (Nome, Dal, Al, Note facoltative).

Le giornate coperte da una sessione d'esame non accettano lezioni del Monte Ore e compaiono in rosso, con la scritta «Esame», nel template Excel (§8.11).

### 8.9 Revisione e approvazione

Nella scheda **Proposte** apri un piano con **Apri**. Il dettaglio mostra:

- **Ore proposte / soglia annua**, con l'**Origine soglia** (soglia fissata all'invio, deroga individuale o soglia standard) e quante ore mancano;
- le **Note del docente**, l'**Origine** se il piano è stato importato da Excel, il **Motivo del rifiuto** se è stato rifiutato;
- la tabella **Fasce orarie** (Giorno, Orario, Aula, Tipo, Attività). Finché il piano non è operativo puoi aggiungere, modificare o togliere fasce.

I pulsanti in fondo dipendono dallo stato:

| Pulsante                                 | Quando compare                                    |
| ---------------------------------------- | ------------------------------------------------- |
| **Verifica aule e approva**              | Piano In attesa                                   |
| **Crea prenotazioni dal monte ore**      | Piano Approvata, con un'aula su ogni fascia       |
| **Rifiuta**                              | Piano In attesa (motivazione visibile al docente) |
| **Richiedi modifica**                    | Piano In attesa o Approvata (§8.10)               |
| **Annulla generazione**                  | Piano Prenotazioni create                         |
| **Rivalida piano e comunica al docente** | Piano Prenotazioni create da rivalidare (§8.13)   |

**Verifica aule e approva** apre la finestra **Verifica piano e aule**, con le ore totali e il numero di lezioni:

1. Assegna l'aula definitiva a **tutte le lezioni** con il primo menu, oppure data per data.
2. Premi **Verifica piano e aule**: Cadenza controlla ore, date, calendario e disponibilità delle aule e mostra i conflitti. Se non ce ne sono vedi «Nessun conflitto: piano pronto per l'approvazione».
3. Premi **Approva e crea prenotazioni**.

La conferma ricontrolla tutto: se nel frattempo è nato un conflitto, l'operazione si annulla per intero e non viene creata nessuna prenotazione. Se va a buon fine, il piano passa a **Prenotazioni create**. Le correzioni chieste prima dell'approvazione non consumano le richieste di variazione del docente.

**Annulla generazione** cancella le prenotazioni create e riporta il piano ad **Approvata**: serve, per esempio, prima di chiedere una modifica al docente o di sostituire il piano con un import.

### 8.10 Richiedi modifica

Quando il piano è quasi corretto ma manca un dettaglio, invece di rifiutarlo usa **Richiedi modifica** (piano In attesa o Approvata). Si apre il dialog **Richiedi modifica al docente**: scrivi la motivazione (massimo 500 caratteri) e premi **Riporta in bozza**.

| Stato di partenza       | Effetto                                                                                   |
| ----------------------- | ----------------------------------------------------------------------------------------- |
| **In attesa**           | Torna in Bozza. Il docente vede un banner con la motivazione, corregge e invia di nuovo   |
| **Approvata**           | Torna in Bozza: l'approvazione viene annullata e il piano va inviato e approvato di nuovo |
| **Prenotazioni create** | Non disponibile: usa prima **Annulla generazione**                                        |

**Differenza con «Rifiuta»**: il rifiuto è una decisione sul piano, che non è compatibile con i vincoli. «Richiedi modifica» chiede una correzione mirata.

Esempi di motivazione:

- "Mancano 12 ore alla soglia di 324: aggiungi una fascia di 4 ore per 3 settimane."
- "L'Aula 12 non è più disponibile il martedì pomeriggio: scegli un altro orario."
- "Hai messo 5 giorni a settimana: concentra le lezioni in massimo 4 giorni."

### 8.11 Import Excel

Puoi caricare il piano **al posto del docente**, per esempio quando lo ha consegnato su carta.

#### Template

Nella pagina del calendario, **Scarica template Excel** genera un file per l'anno scelto con 5 fogli:

| Foglio            | Contenuto                                                                                                               |
| ----------------- | ----------------------------------------------------------------------------------------------------------------------- |
| **Istruzioni**    | Legenda dei colori e regole di compilazione                                                                             |
| **Anagrafica**    | Dati del docente. **L'email è la chiave** con cui Cadenza trova il docente                                              |
| **Orario**        | Griglia settimana × giorno per tutto l'anno. Festività e sessioni d'esame in rosso; fuori dal periodo lezioni in grigio |
| **Sospensioni**   | Elenco delle chiusure segnate in rosso, con date e categoria                                                            |
| **Tipi attività** | I tipi di attività utilizzabili                                                                                         |

Le festività a cavallo di due settimane (come Pasqua) sono segnate in rosso cella per cella, con la scritta «Festa» o «Esame»; le settimane interamente chiuse sono una riga unica «SOSPENSIONE».

#### Compilazione

Nel foglio **Orario** ogni cella libera accetta un orario nel formato `HH:MM-HH:MM`. Più fasce nello stesso giorno si separano con il punto e virgola: `09:00-12:00; 14:00-17:00`. Tra parentesi puoi suggerire l'aula: `09:00-12:00 (Aula 12)`. È solo un suggerimento: l'aula definitiva la assegni tu in approvazione. Le celle nelle chiusure vengono ignorate; gli orari scritti male producono avvisi che non bloccano l'import.

#### Caricamento

Nella pagina del Monte Ore premi **Importa Excel**: si apre **Importa monte ore da Excel**. Trascina il file `.xlsx` (massimo 5 MB).

- **Sovrascrivi proposta esistente** (attivo di default): se il docente ha già un piano in Bozza, In attesa o Rifiutata per quell'anno, viene sostituito.
- Se il piano è già Approvata, compare l'avviso «Proposta in stato non sovrascrivibile» con l'opzione **Forza sovrascrittura** e il pulsante **Forza import**.
- Un piano con **Prenotazioni create** non si sostituisce: usa prima **Annulla generazione** (§8.9).
- Se l'email del foglio Anagrafica non corrisponde a nessun utente, compare «Email non trovata»: crea l'utente o correggi l'email.

Il piano importato entra **In attesa**, con il badge **importata** nell'elenco e il riquadro **Origine** nel dettaglio (data e nome del file). Poi lo tratti come gli altri: assegni le aule e approvi (§8.9).

### 8.12 Richieste di variazione

Dopo l'approvazione il docente cambia il piano solo con una richiesta di variazione. Una richiesta può contenere più modifiche: cancellare una lezione, aggiungerla nel calendario, cambiare orario o aula, spostarla o aggiungere una nuova data. Il piano resta valido fino alla tua decisione.

Nella scheda **Richieste variazioni** (filtro: in attesa o tutte) la tabella mostra **Docente**, **Tipo**, **Cella**, **Note**, **Stato** e **Azioni**. Per le richieste decise vedi anche se l'email al docente è stata inviata al server SMTP o se l'invio è fallito.

Le azioni sono:

- **Rivedi / modifica** — mostra la **Richiesta originale** e ti permette di cambiare le modifiche prima di approvarle (orario, aula, destinazione, cancellazioni, recuperi e aggiunte). Se cambi qualcosa, la motivazione è obbligatoria: premi **Modifica e approva**. Originale e soluzione finale restano nello storico.
- **Approva** — applica la richiesta. Per una vecchia richiesta di nuovo giorno scegli prima l'**Aula assegnata**.
- **Rifiuta** — lascia il piano invariato. Scrivi sempre una motivazione: viene mostrata al docente e senza motivazione il rifiuto non viene accettato.

La soluzione finale deve rispettare le ore del contratto, il calendario e i conflitti. Decisione, date, prenotazioni ed email al docente vengono salvate insieme: se qualcosa va storto la richiesta resta in attesa. Una richiesta basata su una versione superata del piano non si può approvare: rifiutala motivando e chiedi al docente di inviarne una nuova. Negli anni archiviati le richieste non si decidono.

Il docente vede quante richieste ha già usato rispetto al massimo annuale (§8.6).

### 8.13 Rivalidazione e storico

Un piano operativo viene segnato **da rivalidare** quando:

- una modifica al calendario tocca le sue date (§8.6);
- cambi contratto, ore o esenzione del docente (§3.5).

Il docente vede il motivo e, finché il piano non è rivalidato, non può chiedere variazioni. Apri il piano e usa **Rivalida piano e comunica al docente**: inserisci le modifiche necessarie e la motivazione. La rettifica amministrativa non consuma le richieste del docente.

I piani approvati prima della 1.17 conservano la soglia di ore in vigore allora fino alla rivalidazione; prenotazioni e decisioni non vengono cancellate.

Le email al docente passano dalla coda della posta con nuovi tentativi automatici. In **Impostazioni Server → Servizi → Coda email** controlli i messaggi accodati, inviati o falliti e li reinvii se serve (§12.2).

## 9. Inventario strumenti

URL: `/admin/instruments` (con scheda `?tab=inventory|all_loans|overdue|expiring|rules`)

Pagina con **5 tab**: Inventario · Tutti i prestiti · Scaduti · In scadenza (entro 2 giorni) · Regole prestito.

### 9.1 Tab "Inventario"

![Tab Inventario — catalogo strumenti con filtri famiglia/condizione, foto, bulk bar](screenshots/instruments-overview.png)

In header: **Esporta CSV** · **Importa CSV** · **+ Nuovo strumento**.

I filtri permettono di restringere per **famiglia** (archi, fiati legni/ottoni, tastiere, percussioni, voce, elettronica…), **condizione** (ottimo, buono, discreto, da_riparare, fuori_uso) e **prestabilità** (sì/no).

Le colonne mostrano: foto thumbnail + nome + marca/modello, famiglia, codice, condizione, "Prestabile" sì/no, stato del prestito attuale, e le azioni ✎/🗑.

Selezionando più righe, in basso compare la barra ambra con i bottoni: **Deseleziona**, **Abilita prestito**, **Disabilita prestito**, **Elimina**.

#### Form Strumento

| Campo           | Descrizione                                              |
| --------------- | -------------------------------------------------------- |
| Nome            | Es. `Violino tradizionale`                               |
| Codice          | Codice inventario (es. `INV-0042`)                       |
| Famiglia        | archi · fiati legni · fiati ottoni · ecc.                |
| Condizione      | ottimo · buono · discreto · da_riparare · fuori_uso      |
| Marca / Modello | Stradivari · Yamaha · ecc.                               |
| Numero seriale  | Facoltativo                                              |
| Note            | Testo libero                                             |
| Foto            | Immagine 16:9; default uno strumento generico            |
| Prestabile      | Disattivando, lo strumento sparisce dalla lista prestiti |

### 9.2 Tab "Tutti i prestiti"

![Tab Tutti i prestiti — utenti, strumento, periodo, stato e azioni PDF](screenshots/instruments-loans-all.png)

Tabella di tutti i prestiti con qualunque stato (`richiesto`, `attivo`, `scaduto`, `restituito`, `rifiutato`).

Colonne: utente, strumento, periodo (dal/al), stato (badge colore), azioni dipendenti dallo stato:

| Stato                | Azioni disponibili                              |
| -------------------- | ----------------------------------------------- |
| `richiesto`          | ✓ Approva (verde) · ✗ Rifiuta (rosso)           |
| `attivo` o `scaduto` | 📄 Stampa consegna (PDF) · ✓ Forza restituzione |
| `restituito`         | 📄 Stampa restituzione (PDF)                    |

### 9.3 Tab "Scaduti" e "In scadenza"

![Tab Scaduti — prestiti oltre la data di restituzione, con bottone Solleva](screenshots/instruments-overdue.png)

Liste filtrate dei prestiti a rischio. Bottone **"Solleva"** → invia mail di reminder all'utente. Tutti i prestiti scaduti generano automaticamente reminder ogni 7 giorni.

Workflow di un prestito:

```
richiesta → (admin approva) → attivo → (utente restituisce) → restituito
                                  ↓
                                scaduto (auto se oltre la data prevista)
```

Ogni cambio stato genera una mail automatica all'interessato.

### 9.4 Tab "Regole prestito"

![Tab Regole prestito — mappa strumento ↔ corsi autorizzati](screenshots/instruments-loan-rules.png)

Tabella che mappa ogni strumento ai **corsi autorizzati** a richiederlo in prestito. Per ogni riga: foto + nome + codice + famiglia + chip dei corsi (oppure "Tutto permesso").

Click **Modifica** → dialog con: ricerca corsi, bottoni `Seleziona tutto` / `Deseleziona tutto`, griglia checkbox 2 colonne dei corsi attivi.

> Le **quote prestito** numeriche (max prestiti simultanei, max giorni anno) sono separate e si configurano in §6.2bis (Tab "Quote prestiti" delle Regole).

---

## 10. Statistiche / Analytics

URL: `/admin/analytics`

![Pagina Analytics — KPI grid (4 card), heatmap settimanale, top aule/utenti, no-show](screenshots/analytics-overview.png)

### 10.1 Layout

In alto: bottoni **Esporta CSV** ed **Esporta PDF** e il filtro per date. Sotto: 4 indicatori, la mappa **Occupazione per fascia oraria**, il **Trend ultime 8 settimane**, la **Top 10 aule per ore** e la **Top 10 utenti per ore**.

### 10.2 Filtri

| Elemento        | Default         |
| --------------- | --------------- |
| **Data inizio** | Oggi − 30 gg    |
| **Data fine**   | Oggi            |
| **Aggiorna**    | Ricarica i dati |

Giorni e settimane si contano secondo il fuso orario dell'istituto.

### 10.3 Indicatori (4 card)

- **Prenotazioni confermate** — prenotazioni confermate nel periodo
- **Auto-cancellate (no-show)** — prenotazioni annullate in automatico per mancato check-in
- **Tasso no-show** — auto-cancellate / (confermate + auto-cancellate) × 100
- **Totale create** — tutte le richieste, indipendentemente dallo stato finale

Le prenotazioni eliminate non entrano nel conteggio delle auto-cancellate né nel totale.

### 10.4 Visualizzazioni

- **Occupazione per fascia oraria**: griglia giorno × ora di inizio, cella più scura = più prenotazioni (ti dice quando il Conservatorio è davvero pieno).
- **Trend ultime 8 settimane**: ore prenotate per settimana.
- **Top 10 aule per ore**: le aule più richieste.
- **Top 10 utenti per ore**: dati visibili solo agli amministratori, da non condividere all'esterno.

### 10.5 Export

- **Esporta CSV** — file con i dati del periodo
- **Esporta PDF** — formato A4 orizzontale, pronto da archiviare

Se la sessione è scaduta, l'export ti riporta al login invece di mostrare un errore.

---

## 11. Annunci

URL: `/admin/announcements`

Gli utenti leggono gli annunci a loro destinati nella pagina **Annunci** (`/announcements`) del menu principale e, se lo scegli, ricevono anche un'email.

![Pagina Annunci — griglia di card con badge audience e azioni inline](screenshots/announcements-overview.png)

In header: bottone **+ Nuovo annuncio**. Sotto, una griglia di card animate. Ogni card mostra:

- Badge contestuali in alto: **Pinnato** · **Audience: tutti/role/corso/edificio** · **Inattivo** o **Scaduto** · **Email inviata**
- Titolo + corpo (max 2 righe troncate)
- Data pubblicazione e scadenza
- Azioni inline: **📤 Rinvia email** · **✎ Modifica** · **🗑 Elimina**

### 11.1 Form Annuncio

| Campo          | Descrizione                                                     |
| -------------- | --------------------------------------------------------------- |
| Titolo         | Massimo 200 caratteri                                           |
| Corpo          | Testo lungo, supporta Markdown semplice                         |
| Pubblicato il  | Default = adesso. Date future = bozze automatiche               |
| Scadenza       | Dopo questa data l'annuncio sparisce dal feed                   |
| Audience kind  | Tutti · Per ruolo · Per corso · Per edificio                    |
| Audience value | Necessario se diverso da "Tutti" (dropdown ruoli/corsi/edifici) |
| Pin            | L'annuncio resta sempre in cima alla lista                      |
| Attivo         | Disattivando lo nascondi senza cancellarlo                      |
| Invia email    | Spunta se vuoi mandare anche un'email broadcast all'audience    |

> **Modifica annuncio**: la modifica **non rimanda** automaticamente l'email. Se vuoi notificare di nuovo, usa l'azione **📤 Rinvia email** sulla card.

### 11.2 Audience targeting

| Tipo     | Esempio               | Visibilità                                            |
| -------- | --------------------- | ----------------------------------------------------- |
| Tutti    | —                     | Tutti gli utenti + Infopoint                          |
| Ruolo    | `docente`             | Solo docenti                                          |
| Corso    | `DCPL34 (Pianoforte)` | Studenti del corso indicato                           |
| Edificio | `Edificio centrale`   | Solo Infopoint dell'edificio (non nel feed personale) |

Gli annunci finiscono anche nella rotazione dell'Infopoint; puoi limitarla ai soli annunci pinnati (vedi §12.7).

---

## 12. Impostazioni Server

URL: `/admin/server-settings`

### 12.0 Hub di navigazione macro/sub-tab

La pagina è organizzata in schede in alto, con sotto-schede nella scheda **Servizi**:

```
Impostazioni Server
├─ Servizi   ├─ Servizio Posta · Coda email · Bot messaging · Backup · Export Excel
├─ Aspetto
├─ QR Code
├─ Infopoint
├─ Registro Log
└─ Moduli
```

| Scheda       | Sotto-schede                                                        | Sezione manuale                          |
| ------------ | ------------------------------------------------------------------- | ---------------------------------------- |
| Servizi      | Servizio Posta · Coda email · Bot messaging · Backup · Export Excel | §12.1 · §12.2 · §12.3 · §12.4 · §12.4bis |
| Aspetto      | —                                                                   | §12.5                                    |
| QR Code      | —                                                                   | §12.6                                    |
| Infopoint    | —                                                                   | §12.7                                    |
| Registro Log | —                                                                   | §12.8                                    |
| Moduli       | —                                                                   | §12.9                                    |

### 12.1 Servizi → Servizio Posta (SMTP)

![Sotto-tab Servizi → Mail](screenshots/server-settings-servizi-mail.png)

In alto compare il badge di stato della configurazione: **Configurato (DB)** · **Disabilitato** · **Non configurato**. Se sono attive variabili d'ambiente SMTP, un alert blu informa che salvare la form prenderà il loro posto.

#### Card "Server SMTP"

| Campo                           | Descrizione                                                                                                |
| ------------------------------- | ---------------------------------------------------------------------------------------------------------- |
| Abilitato                       | Interruttore per accendere/spegnere l'invio mail                                                           |
| Host                            | Es. `smtp.gmail.com`                                                                                       |
| Porta                           | Tipicamente 465 (TLS) o 587 (STARTTLS)                                                                     |
| Connessione sicura (TLS)        | TLS implicito (porta 465) vs STARTTLS (porta 587)                                                          |
| Username                        | Account autenticato                                                                                        |
| Password                        | Mai pre-compilata (lascia vuoto = nessun cambio). Bottone occhio per mostrare                              |
| From address                    | Es. `noreply@conservatorio.it`                                                                             |
| From name                       | Es. `Conservatorio · Cadenza`                                                                              |
| Reply-to                        | Indirizzo a cui arrivano le risposte                                                                       |
| Throttle per destinatario / ora | 0–1000. `0` = disabilitato. Mette un tetto al numero di mail per ora allo stesso indirizzo (anti-flapping) |

#### Banner di aiuto

- **Mismatch porta/sicura** (ambra): porta 465 senza TLS, oppure 587/25 con TLS
- **Typo nell'host** (ambra): `smpt.` rilevato → suggerisce auto-correct in `smtp.`
- **Password salvata**: badge verde accanto al label password se è già presente nel database

#### Card "Modelli email"

Dropdown per selezionare un template della libreria (badge `OFF` se disabilitato) → apre l'editor con preview e bottone Salva.

#### Card "Test invio"

Compili destinatario e tipo email (Generica · uno specifico template), clicchi **Invia test** e vedi il risultato sotto: ✅ verde se il messaggio è partito, ❌ rosso con dettaglio se ha fallito.

### 12.2 Servizi → Coda email

![Sotto-tab Servizi → Coda email — coda email, banner salute SMTP, retry e cleanup](screenshots/mail-outbox-overview.png)

#### Banner di salute SMTP

In alto, banner con 4 colori:

- 🟢 **Verde** — SMTP attivo, coda pulita
- 🟡 **Ambra** — SMTP non configurato
- 🔴 **Rossa** — SMTP non raggiungibile + dettaglio errore
- 🔴 **Rossa** — Email fallite oltre il numero massimo di tentativi

Aggiornato ogni 30 secondi automaticamente.

#### Filtri e tabella

- **Pillole stato**: Tutti · In attesa · Inviate · Fallite (dead)
- **Ricerca**: cerca su email destinatario / oggetto
- **Paginazione** prev/next

Le colonne sono: stato, tipo template, destinatario, oggetto, tentativi (`N / max`), quando (data inviata o prossimo tentativo), azioni: 🔄 **Riprova** (solo se "fallite") e 🗑 **Elimina**.

### 12.3 Servizi → Bot messaging

![Sotto-tab Servizi → Bot messaging — adapter Telegram/WhatsApp/Signal/Email IMAP](screenshots/server-settings-servizi-messaging.png)

Una card per ogni canale (**Telegram · WhatsApp · Signal · Email/IMAP**). Ognuna ha:

- Toggle abilita/disabilita
- Le impostazioni non-secret (host, ID, ecc.)
- Le credenziali secret (mostrate come `••••••` se già salvate)
- Una guida di setup contestuale (alert info)
- Eventuale risultato dell'ultimo test (alert info/error)
- Bottoni **Test** + **Salva**

#### Telegram: configurazione guidata

La card Telegram mostra i **Passaggi per attivare il bot**, con lo stato di ciascuno:

1. Incolla il bot token ottenuto da @BotFather (`/newbot`). Un token scritto male blocca il salvataggio con un messaggio.
2. **Salva** le impostazioni. Il webhook secret non si scrive a mano: Cadenza lo genera e lo gestisce da solo.
3. Premi **Configura automaticamente**: Cadenza verifica il token, registra il collegamento con Telegram, pubblica i comandi (/help, /book, /list, /cancel, /check) e le descrizioni del bot. Il pulsante resta disattivato finché ci sono modifiche non salvate.
4. Attiva il canale.

**Verifica webhook** interroga Telegram e mostra lo stato reale: «Webhook attivo e allineato», oppure un avviso se manca o punta a un indirizzo diverso. Ogni volta che cambi il token, salva e ripeti **Configura automaticamente**.

### 12.4 Servizi → Backup

![Sotto-tab Servizi → Backup — backup automatico, elenco dei backup e caricamento](screenshots/server-settings-backups.png)

#### Card "Backup automatico"

Mostra: **Stato** (Attivo/Disabilitato), **Orario pianificato**, **Prossimo run** e l'esito dell'**ultimo run** (✓ con file e dimensione, oppure ✗ con il dettaglio dell'errore).

Con **Modifica** apri le impostazioni:

| Campo                              | Descrizione                                       |
| ---------------------------------- | ------------------------------------------------- |
| **Backup automatico**              | Accendi/spegni lo snapshot all'orario pianificato |
| **Ora (0–23)** · **Minuto (0–59)** | A che ora parte                                   |
| **Backup giornalieri**             | Quanti tenerne (1–365)                            |
| **Backup settimanali**             | Quanti tenerne (1–104)                            |
| **Backup mensili**                 | Quanti tenerne (1–60)                             |

#### Card "Backup disponibili"

Tabella con **File**, **Creato**, **Dimensione** e le azioni:

- 📥 **Scarica** — scarica l'archivio del backup
- 🗑 **Elimina** (con conferma)

Nella 2.0 l’archivio include normalmente il database e i file caricati, come loghi e foto. Se il personale tecnico ha escluso i file dai backup, questi vanno conservati a parte. Il backup automatico è impostato alle 02:30 per default e Cadenza verifica gli archivi generati.

Nella barra in alto trovi **Backup adesso** e **Carica backup esterno**.

- **Backup adesso**: se è già in corso un backup, attendi che termini e riprova. Non parte una seconda operazione.
- **Carica backup esterno**: seleziona un archivio `.tar.gz` creato da Cadenza. Se il file è illeggibile o contiene elementi non ammessi, il caricamento viene rifiutato. Usa una copia integra generata dall’applicazione.

> **Ripristino**: non parte dal pannello. Comunica al personale tecnico il nome e la data del backup e concorda una finestra di manutenzione. In **2.0 self-hosted** il tecnico usa `docker compose run --rm cli restore <file>`; l’opzione `-verifica` controlla l’archivio senza ripristinarlo. Durante il ripristino l’istituto è temporaneamente indisponibile anche se il servizio resta attivo. Cadenza salva lo stato attuale prima di sostituire i dati e, se inclusi, i file caricati. Sulle vecchie installazioni 1.x il ripristino richiede di fermare il servizio. Nella 2.0 non c’è un comando per riavviare il servizio dal pannello.

### 12.4bis Servizi → Export Excel (business continuity)

Sotto-tab dentro **Servizi** che permette di **continuare a operare anche se Cadenza è giù**: il sistema scrive periodicamente un file `.xlsx` su disco, e una sync separata via `rclone` lo carica su un cloud personale (OneDrive, Dropbox, pCloud, iCloud, Google Drive). Se il server crasha, la portineria apre l'ultima copia del foglio dall'app cloud del telefono e sa subito chi ha l'aula 12 alle 14:30.

#### Cosa contiene il file

- **Tab "Prenotazioni"** — lista flat di tutte le prenotazioni confermate dei prossimi N giorni (default 30): ID, Aula, Edificio, Utente, Ruolo, Inizio, Fine, Tipo, Stato.
- **Tab "Griglia · `<nome sede>`"** — **una tab per ogni edificio**, replica fedele dell'Infopoint: matrice aule × slot 30 minuti dalle 08:00 alle 21:00 del giorno corrente. Aule ordinate per piano e poi per nome (numeric-aware: "Aula 9" prima di "Aula 10"). Celle **colorate per tipo** (`studio_individuale` verde · `lezione` azzurro · `prova` ambra · `concerto` rosa · `altro` viola) e i blocchi che coprono più slot consecutivi appaiono come **una sola cella fusa** (proprio come i rettangoli dell'Infopoint).
- **Tab "Info sync"** — quando è stato fatto l'ultimo export, durata, conteggio righe, finestra coperta.

#### Pannello admin

Apri **Impostazioni server → Servizi → Export Excel**. Vedi:

- Badge stato (Disattivato · In attesa primo export · Attivo · Errore)
- Tre metriche: ultimo export (con durata), record sincronizzati, dimensione file
- Path del file su disco (esempio: `/data/exports/cadenza-prenotazioni.xlsx`)
- Bottone **"Rigenera ora"** — forza un export immediato fuori dal tick automatico
- Bottone **"Scarica ora"** — scarica il file `.xlsx` direttamente nel browser, senza passare dal cloud (utile per verifica)

#### Attivazione (server-side, una volta sola)

Il modulo è **disattivato di default**. Per attivarlo il personale tecnico, sul server, avvia il servizio facoltativo `processor` (profilo `excel` di Docker Compose) e imposta nel file `.env` della cartella di installazione (le impostazioni qui sono a livello di server, non nel database):

```bash
EXCEL_EXPORT_ENABLED=true
EXCEL_EXPORT_TICK_MIN=10            # ogni quanti minuti generare il file (1–60)
EXCEL_EXPORT_LOOKAHEAD_DAYS=30      # finestra di prenotazioni da esportare
```

Poi si riavvia con `docker compose --profile excel up -d`: il modulo è attivo e il primo export parte entro `EXCEL_EXPORT_TICK_MIN` minuti.

#### Sync verso il cloud (rclone)

Il sistema scrive solo su disco, nel volume `exports` del server. Per averlo sul telefono della portineria serve un sync separato gestito dal sistema operativo:

1. Installa `rclone` sul server (`curl https://rclone.org/install.sh | sudo bash`).
2. Configura un remote con `rclone config` — scegli OneDrive/Dropbox/pCloud (account personali bastano, non serve abbonamento aziendale).
3. Pianifica un `rclone sync` (con `cron` del server, ogni 10 minuti) dalla cartella del volume `exports` (`docker volume inspect cadenza_exports` ne mostra il percorso) verso il remote scelto.
4. La portineria apre l'app OneDrive/Dropbox sul telefono e vede il file aggiornato.

> La configurazione di `rclone` sul server è compito del personale tecnico.

#### Direzione **volutamente** unidirezionale

Le modifiche fatte al foglio dal telefono **NON tornano in Cadenza** al ripristino. Questa è una scelta deliberata per evitare conflict resolution complessa (chi vince? il foglio o il DB?). Procedura raccomandata durante un downtime esteso:

1. Crea un foglio separato chiamato "**Prenotazioni manuali (offline)**" e annota lì le nuove prenotazioni urgenti.
2. Quando Cadenza torna online, trascrivi a mano le righe annotate dentro l'app.
3. Niente automatismi, niente sorprese.

### 12.5 Aspetto

![Sotto-tab Aspetto — logo, icona app, copyright](screenshots/server-settings-aspetto.png)

Due card:

- **Icona dell'app** — upload del logo brand (PNG/SVG). Il logo appare nella sidebar, sul login e sull'Infopoint.
- **Copyright** — testi che compaiono nel footer di tutte le pagine pubbliche e sull'Infopoint.

### 12.6 QR Code

![Scheda QR Code — sicurezza check-in IP, generazione QR per aula](screenshots/server-settings-qrcodes.png)

#### Card "Sicurezza check-in"

Permette di restringere il check-in (la "presentazione" all'aula tramite QR) **solo agli IP della rete interna del Conservatorio**. Configura:

- **Restringi alla rete interna** (interruttore on/off)
- **Lista CIDR**: gli intervalli IP autorizzati (es. `192.168.1.0/24`, `10.0.0.0/8`)
- Bottone **"Aggiungi mio IP corrente"** (utile dal browser per capire quale è il tuo IP pubblico)

Banner di aiuto:

- **Loopback warning**: avvisa se l'IP rilevato è `::1` o `127.x.x.x` (sei in localhost, non in rete vera)
- **Rete vuota + restringi attivo**: configurazione pericolosa, **nessuno** potrebbe fare check-in. Allerta rossa.

#### Card "Check-in per edificio (impostazione generale)" ⭐

<!-- TODO screenshot: card "Check-in per edificio" con tabella edifici e switch on/off -->

Sostituisce il vecchio toggle "Richiedi check-in" presente su ogni singola aula con un'impostazione **a cascata**: ogni edificio ha un proprio default che si propaga a tutte le aule contenute, e la singola aula può eventualmente derogare. Al primo rollout di questa funzione **tutte le aule partono senza check-in** (`requireCheckIn = NULL`, edifici a `checkInDefault = false`): l'admin riattiva le sedi dove serve, una alla volta.

La card mostra una tabella con:

| Colonna              | Contenuto                                                                                                   |
| -------------------- | ----------------------------------------------------------------------------------------------------------- |
| Edificio             | Nome + codice + dot color                                                                                   |
| Aule                 | Conteggio totale aule dell'edificio                                                                         |
| Override individuali | N. di aule che hanno un valore esplicito (`Forza ON` / `Forza OFF`) — il resto eredita dal default edificio |
| **Check-in attivo**  | Switch on/off: applicato a tutte le aule **che non hanno override**                                         |

Lo stato di una singola aula è quindi **a 3 valori** (vedi anche la colonna nel Form Aula in §5.4):

- **Eredita dall'edificio** (`null`, default) — segue il toggle di sede; cambia "automagicamente" quando l'admin tocca lo switch dell'edificio.
- **Forza ON** (`true`) — check-in obbligatorio anche se l'edificio è OFF.
- **Forza OFF** (`false`) — niente check-in anche se l'edificio è ON.

La cascata è applicata in modo uniforme da tutto il backend:

- **Ghost-cancel scheduler**: prende solo le aule con check-in effettivamente attivo (override del building incluso), salta quelle a cascata OFF.
- **Email di richiamo "Ti aspettiamo, fai check-in"**: stesso filtro.
- **Badge "check-in mancato"** in `/my-bookings` e nel dialog di dettaglio prenotazione: compare solo se l'aula richiede check-in via cascata.
- **Bottone "Stampa QR aula"** e pagina `/check-in/room/:id`: il banner "Check-in non richiesto" appare quando la cascata risulta OFF.

> **Idiomatica operativa**: per la fase di transizione dal vecchio sistema (tutte aule ON) al nuovo, il consiglio è "accendi per edificio, lascia ereditare alle aule": evita override individuali finché possibile, così quando un giorno l'edificio cambia regime non devi toccare 60 aule a mano.

#### Card "QR-code per aula"

Lista delle aule con anteprima del cartello e i bottoni:

- **Anteprima** — clicca sul cartello per ingrandirlo e controllare logo, sede, aula e codice.
- 📥 **Scarica** — cartello PNG ad alta risoluzione (1400×2000 pixel, 300 dpi), pronto da stampare e affiggere in aula
- 🔄 **Rigenera** — genera un nuovo QR (i fogli stampati vecchi diventano inutili)

![Cartello QR di un'aula, pronto per la stampa](screenshots/qr-code-aula.png)

Il cartello include la cornice con angoli arrotondati, il logo caricato e la denominazione del Conservatorio. Sotto al QR compaiono sede, aula, codice e un avviso con triangolo: il check-in va effettuato entro l’intervallo configurato dalla piattaforma (`GHOST_GRACE_MINUTES`, attualmente 15 minuti di default) dall’inizio della prenotazione. Se si cambia questo intervallo, scarica e ristampa i cartelli per aggiornare l’avviso.

In header:

- **Scarica tutti (ZIP)** — un unico file `qr-aule-AAAA-MM-GG.zip` con i cartelli PNG di tutte le aule, in una cartella per sede (nome file: nome aula e, se presente, codice tra parentesi). Se un'aula non ha ancora un QR, ne viene creato uno; i QR già esistenti **non** vengono rigenerati, quindi i cartelli già affissi restano validi. Se non ci sono aule configurate il download risponde con errore «Nessuna aula configurata». Dalla singola aula resta disponibile **Scarica PNG per la stampa**.
- **Rigenera tutti** — operazione di emergenza (es. dopo un incidente di sicurezza): invalida tutti i cartelli stampati.

### 12.7 Infopoint (display kiosk)

![Scheda Infopoint — rotazione edifici, concerti, annunci](screenshots/server-settings-display.png)

Scheda **Infopoint**: configurazione globale dello schermo pubblico `/display` esposto nei corridoi.

#### Card "Rotazione prenotazioni"

Master toggle on/off + tabella edifici. Per ogni edificio: dot color + nome, conteggio aule, switch abilita/disabilita, l'**intervallo di rotazione** (5–600 secondi) e la **modalità di vista** della tabella prenotazioni:

| Modalità                | Descrizione                                                                                                                                                                                                                                                                                           |
| ----------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **Settimana** (default) | Matrice aule × giorni Lun-Sab. Utile per la pianificazione settimanale.                                                                                                                                                                                                                               |
| **Giorno corrente**     | Matrice aule (righe) × slot 30 min 08:00–21:00 (colonne) del giorno corrente, con celle colorate per tipo prenotazione e blocchi multi-slot fusi. Replica fedele della "Griglia oggi" del foglio Excel. Più informativa per la portineria che vuole sapere a colpo d'occhio chi ha quale aula adesso. |

La modalità è **per-edificio**: la sede principale può mostrare la settimana e una sede più piccola solo l'oggi. Disattivando il master della rotazione, l'intera tabella diventa opaca.

#### Card "Link diretti per sede"

Tabelloni di ingresso che mostrano **solo una sede** invece della rotazione completa. L'admin trova in questa card l'URL pronto da copiare per ogni edificio.

Sintassi accettate dal parser URL (priorità decrescente):

| URL                        | Comportamento                                                                                                                                                                                                           |
| -------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `/display`                 | Rotazione completa di tutti gli edifici abilitati (default).                                                                                                                                                            |
| `/display?b=<codice>`      | Match esatto sul `code` dell'edificio (es. `/display?b=CENT`). Più stabile perché il code non cambia se l'admin rinomina la sede.                                                                                       |
| `/display?building=<slug>` | Alias verboso, identico a `?b=`.                                                                                                                                                                                        |
| `/display?<slug>`          | Scorciatoia "key-boolean": una sola chiave senza valore (es. `/display?centrale`, `/display?radar`). Matcha contro `code` esatto, poi `name` esatto, poi `name` come substring (es. `centrale` matcha "Sede Centrale"). |

La card mostra una riga per ogni edificio con:

- **Apri** — apre il kiosk in una nuova scheda (utile per testare prima di passare l'URL al monitor)
- **Copia** — copia l'URL completo negli appunti (con feedback "Copiato!" 2s)

Se lo slug non matcha alcun edificio (es. typo nell'URL), Cadenza ricade automaticamente sulla rotazione completa per non lasciare lo schermo vuoto.

> **Suggerimento operativo**: assegna un `code` breve a ogni edificio in Struttura (es. `CENT`, `RADAR`, `STORICO`). I link basati su code sono più robusti dei link basati su name, perché il nome può cambiare nel tempo. Gli URL `/display?<slug>` funzionano comunque grazie al fallback substring.

#### Card "Concerti"

| Campo             | Descrizione             |
| ----------------- | ----------------------- |
| Giorni look-ahead | Da 0 a 365              |
| Numero massimo    | Da 0 a 50 (`0` = tutti) |
| Intervallo (sec)  | Da 5 a 600              |

Le slide concerto mostrano un chip colorato per **tipologia evento** (concerto/saggio/masterclass/conferenza/lezione aperta), **sub-headline descrittiva** sotto al titolo e **bandierina lingua** per eventi internazionali. Vedi §7.4 per la gestione della scheda concerto e l'elenco delle tipologie con i relativi colori chip.

#### Card "Annunci"

| Campo            | Descrizione                             |
| ---------------- | --------------------------------------- |
| Numero massimo   | Da 0 a 30 (`0` = tutti)                 |
| Intervallo (sec) | Da 5 a 600                              |
| Solo pinnati     | Mostra solo gli annunci con badge "Pin" |

In fondo: bottone **Salva** (disabilitato se non hai modificato nulla).

> **Anteprima**: il pulsante in header apre `/display` in nuova scheda — utile per verificare la rotazione in tempo reale dopo aver salvato.

### 12.8 Registro Log

![Scheda Registro Log — tabella eventi con filtri action/target/actor/date](screenshots/server-settings-audit-log.png)

URL: `/admin/audit-log` — scheda **Registro Log** di Impostazioni Server, da non confondere con il **Registro attività** operativo di §7.2. Le voci non sono modificabili: ognuna è agganciata alla precedente, così una manomissione si può scoprire. Dalla 1.23.2 la catena resta corretta anche con molte operazioni contemporanee.

#### Filtri

- **Azione**: tutte · POST (creazione) · PUT / PATCH (modifica) · DELETE (eliminazione)
- **Entità**: tipo di oggetto interessato (utente, prenotazione, regola, ecc.)
- **ID utente**: l'utente che ha fatto l'operazione
- **Da / A**: intervallo di date
- **Path**: testo libero sull'indirizzo dell'operazione

Bottoni **Applica** / **Reset** (Reset visibile solo se ci sono filtri attivi).

#### Tabella

50 righe per pagina. Colonne: **Quando**, **Utente** (nome + email), **Azione**, **Entità**, **Path**, **Status** (verde se l'operazione è riuscita, rosso se è fallita).

**Click sulla riga** → si espande mostrando il payload, la risposta, l'IP e lo User-Agent.

#### Conservazione e prune

Per conformità GDPR i record dell'audit log oltre i **730 giorni** vengono rimossi automaticamente dal sistema. Prima del prune, Cadenza esegue un **export firmato** in `backups/audit/` (file `.gz` + sidecar `.hmac` con la chiave HMAC), così gli archivi storici restano disponibili per audit forensic. Solo se l'export riesce, il prune procede; in caso contrario i dati vengono preservati per il prossimo tentativo.

### 12.9 Moduli

![Sotto-tab Moduli — interruttori Monte Ore e Prestito strumenti](screenshots/server-settings-moduli.png)

Card **Moduli attivabili** con un interruttore per modulo:

| Modulo                 | Cosa succede quando lo disattivi                                                                                               |
| ---------------------- | ------------------------------------------------------------------------------------------------------------------------------ |
| **Monte Ore docenti**  | Spariscono le voci **Monte ore** e **Gestione Monte Ore**; le pagine del Monte Ore mostrano «Monte Ore — non attivo»           |
| **Prestito strumenti** | Spariscono **Strumenti**, **I miei prestiti** e **Inventario strumenti**; le pagine mostrano «Prestito strumenti — non attivo» |

La modifica vale subito, senza salvare altro. Disattivare un modulo **blocca davvero le sue funzioni**, non solo i link: un utente che apre una pagina del modulo, anche da un segnalibro, vede l'avviso che la Direzione l'ha disattivato.

> I dati esistenti **non vengono mai cancellati**. Riattivando il modulo, link e pagine tornano subito disponibili con tutti i dati.

## 12bis. Stato sistema

URL: `/admin/ops` — voce di sidebar **Stato sistema**.

È la pagina da aprire per prima quando «qualcosa non va»: riassume lo stato del server e si aggiorna da sola ogni 10 secondi (oppure con **Aggiorna**). Le card sono:

- **VPS** — CPU, RAM, disco, da quanto tempo sono accesi la macchina e il processo, ambiente di esecuzione (Runtime: Go nella 2.0, Node nella 1.x).
- **Database** — connessioni (attive, inattive, ferme in una transazione, con l'avviso «Possibile lock»), dimensione del database e tabelle con più righe.
- **Coda email** — email in attesa, fallite, inviate e da rivedere (vedi §12.2).
- **Backup** — ultimo backup, dimensione e numero di backup presenti (vedi §12.4).
- **Scheduler interni** — i lavori automatici (promemoria di prenotazioni e prestiti, pulizia dei dati scaduti, invio della posta, backup, export Excel) con lo stato **OK**, **In ritardo**, **Disabilitato** o **Errore** e l'ultimo errore.
- **Query lente** — le richieste al database più lente delle ultime 24 ore. «Nessuna query lenta registrata. Buon segno.»

Se una card è rossa o un lavoro è «In ritardo» da tempo, avvisa il personale tecnico.

---

---

## 13. Integrazioni Isidata

URL: `/admin/integrations/isidata` — oppure dialog modale dalla scheda **Importa anagrafica** della pagina Utenti (§3.1).

### 13.1 Layout a 3 step

#### Step 1: Upload

Trascini il file `.xlsx`, `.xls` o `.csv` nella drop area (oppure clicchi per scegliere). Se i nomi delle colonne del file sono diversi da quelli standard, nell'anteprima puoi correggere il riconoscimento delle colonne (vedi §13.3).

#### Step 2: Anteprima (preview)

Cadenza fa il parsing del file e mostra **4 KPI tile** in alto:

- **Da creare** (verde) — nuovi utenti che entreranno in Cadenza
- **Da aggiornare** (blu) — utenti già presenti i cui dati cambieranno
- **Da disattivare** (ambra) — utenti che erano stati linkati a Isidata ma non sono più nel nuovo export
- **Letti totali** — quante righe sono state effettivamente lette dal file

Sotto le KPI, 3 sezioni filtrabili con i dettagli di ogni cambio + eventuali warning. **Nessuna modifica viene scritta** in questa fase.

#### Step 3: Done

Card "Importazione completata" con i numeri finali e il bottone "Importa un altro".

### 13.2 Flusso a 2 step (preview → apply)

L'import è in **due fasi distinte**, per dare a chi lo lancia il tempo di rivedere ciò che cambierà prima di confermare:

1. **Preview**: il file viene caricato e analizzato. Cadenza memorizza temporaneamente il file (per max 10 minuti) e ne calcola un'impronta digitale.
2. **Apply**: confermi l'import. Cadenza riapre il file, ricontrolla l'impronta digitale e — se il file è stato sostituito nel frattempo — rifiuta l'apply per evitare confusione. Esegue create / update / disattivazione in transazione: o tutto va a buon fine, o nulla viene scritto.

I nuovi utenti nascono in stato **`pending`** (vanno approvati esplicitamente dalla pagina Approvazioni). Gli utenti orfani non vengono mai cancellati fisicamente: solo `isActive=false` con nota "Non più presente nell'export Isidata del YYYY-MM-DD". Riapparire in un export futuro li riattiva.

### 13.3 Mapping guidato delle colonne

Quando carichi un file Isidata, Cadenza tenta un **auto-mapping** confrontando gli header del file con i nomi noti (`Numero Matricola → externalId`, `Email Istituzionale → email`, ecc.). Sopra la preview compare ora una card **"Mapping colonne"** con:

- Una riga per ogni colonna del file caricato (es. "Qualifica", "Indirizzo Studi", ...).
- Una **dropdown** accanto a ciascuna colonna con i target Cadenza disponibili: `externalId`, `email`, `firstName`, `lastName`, `role`, `matricola`, `courseCode`, `courseName`, `status`, `birthDate`, `contractType` ⭐, _Ignora colonna_.
- Un'icona ✓ verde se il target è stato auto-riconosciuto correttamente, ⚠ ambra se Cadenza ha indovinato a senso ma vuole conferma.

Sotto la card 3 bottoni:

| Bottone                                   | Cosa fa                                                                                                                                     |
| ----------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------- |
| **Ricarica anteprima con questo mapping** | Riparses il file con il mapping corretto e ricalcola le 4 KPI tile + le sezioni filtrabili                                                  |
| **Ripristina mapping automatico**         | Torna all'auto-mapping iniziale (utile dopo aver fatto pasticci)                                                                            |
| **Salva mapping come predefinito**        | Persiste il mapping in `localStorage` (per browser, per istituto). Al prossimo upload con file dello stesso layout, parte già pre-compilato |

> **Nota**: il mapping salvato vive nel **browser dell'admin che l'ha creato**, non sul server. Se più admin lavorano su Isidata da PC diversi, conviene allinearsi sul layout del file Isidata.

### 13.4 Soglie di sicurezza prima dell'applicazione

Prima di permetterti di premere _Applica import_, Cadenza calcola il **rapporto tra utenti che verranno disattivati e utenti totali collegati a Isidata** e mostra un banner sopra il diff:

| Soglia                | Banner              | Comportamento                                                                                                                                                                                                                                                                      |
| --------------------- | ------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| < 10 % disattivazioni | _(nessuno)_         | Apply abilitato normalmente                                                                                                                                                                                                                                                        |
| ≥ 10 % e < 20 %       | ⚠ Ambra (warning)   | Mostrato testo "Attenzione: questo import disattiverà il `N%` degli utenti collegati a Isidata. Verifica che il file sia corretto". Apply abilitato                                                                                                                                |
| ≥ 20 %                | 🛑 Rosso (critical) | Mostrato testo "Soglia critica superata: disattivazioni `N%` ≥ 20%. Confermo che il file Isidata è aggiornato e corretto". Compare una **seconda checkbox** "Confermo i warning critici" che va spuntata insieme al consueto checkbox di conferma prima di poter premere _Applica_ |

> **Perché serve**: scenario tipico → la segretaria esporta da Isidata solo un anno accademico per errore (es. solo i biennali), e il file contiene il 60% in meno di studenti rispetto al precedente. Senza soglia, l'apply avrebbe disattivato 400 studenti regolari in transazione. Con la soglia, l'admin vede il banner rosso, riapre il file, ricarica quello corretto.

<!-- TODO screenshot: banner rosso critical "Soglia disattivazioni > 20%" con seconda checkbox -->

### 13.5 Riconoscimento automatico di contratto e corso

#### 13.5.1 Tipo contratto docenti → `User.contractType`

Il campo Isidata "Qualifica" / "Ruolo" / "Tipo Contratto" viene mappato automaticamente sul campo Cadenza `User.contractType`, con i seguenti valori:

| Testo nel file (maiuscole indifferenti)                       | Tipologia in Cadenza | Ore Monte Ore               |
| ------------------------------------------------------------- | -------------------- | --------------------------- |
| contiene `tempo definito` (anche «titolare a tempo definito») | Tempo definito       | fino a **162 h**            |
| contiene `collabora`, `co.co.co.` o `cococo`                  | Collaborazione       | da inserire nel form utente |
| contiene `titolare`, `ordinario` o `cattedra`                 | Titolare             | **324 h**                   |
| contiene `orario` o `a contratto`                             | Contratto orario     | da inserire nel form utente |
| comincia con `supp` o contiene `supplen`                      | Supplente            | da inserire nel form utente |

Le regole si applicano in quest'ordine: «titolare a tempo definito» diventa quindi Tempo definito. Un testo che non corrisponde a nessuna riga lascia il contratto invariato. Per Collaborazione, Contratto orario e Supplente inserisci poi le ore individuali dal form utente (sezione «Monte Ore — Tipo contratto e override individuale», vedi §3.5 e §8.3): finché mancano, il Monte Ore del docente lo segnala.

> Gli **amministratori** non vengono mai modificati dall'import, nemmeno se email o matricola corrispondono a una riga del file: la riga compare fra gli avvisi. Se alcune righe non si possono salvare (per esempio l'email di un utente cancellato), l'import salva tutte le altre e ti mostra quali righe ha scartato e perché.

#### 13.5.2 Lookup `courseCode` → `Course`

Se la colonna `courseCode` del file Isidata contiene un codice corso esistente in Cadenza (`Course.code`), lo studente viene assegnato automaticamente a quel `courseId` durante l'import.

- **Codice riconosciuto** (es. `DCPL34` = Pianoforte): assegnazione automatica, nessun warning.
- **Codice sconosciuto** (es. `XXX99`): nel diff compare un **soft warning** ambra accanto alla riga ("Codice corso non riconosciuto, lo studente verrà creato senza assegnazione corso"). **Non blocca** l'apply: lo studente entra in Cadenza con `courseId=null` e l'admin potrà assegnarlo manualmente dopo dalla pagina Utenti.
- **Codice presente in più corsi** (raro, ma capita con i Conservatorio che riusano codici tra dipartimenti): preferisce il corso `active=true` più recente. Riporta il match nel diff per trasparenza.

### 13.6 Confronto con l'import precedente

Nella **cronologia dei run** di import Isidata (sezione bassa della pagina), ogni run ha ora un bottone **Confronta con precedente** (icona ⟷ _GitCompare_). Cliccandolo si apre un dialog che confronta riga per riga gli utenti coinvolti nei due ultimi run, raggruppando le differenze in 4 sezioni colorate:

| Sezione                     | Colore badge | Cosa contiene                                                                                                                                                       |
| --------------------------- | ------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 🟢 **Nuovi rientri**        | Verde        | Utenti che il run precedente aveva creato come nuovi, ora ancora attivi (cresce la base dati)                                                                       |
| 🔴 **Nuove disattivazioni** | Rosso        | Utenti che il run precedente aveva linkato, ora marcati come `isActive=false` (cessati)                                                                             |
| 🟡 **Cambi ripetuti**       | Ambra        | Utenti con **lo stesso campo** modificato in entrambi i run (es. email cambiata 2 volte) — potenziale errore di battitura della segretaria che alterna due varianti |
| 🟣 **Utenti rientrati**     | Viola        | Utenti già marcati `isActive=false` in passato che ricompaiono nell'export attuale (riattivati automaticamente)                                                     |

Usi tipici:

- **Audit retrospettivo**: "Perché lunedì scorso 30 studenti sono spariti?" → confronto run di lunedì vs run di martedì, sezione 🔴 Nuove disattivazioni.
- **Caccia agli errori di battitura**: la sezione 🟡 evidenzia i cambi ripetuti, tipo "Mario Rossi email mariorossi@conservatorio.it → mariorossi83@conservatorio.it → mariorossi@conservatorio.it". Spesso la segretaria sta correggendo qualcosa che era a posto.
- **Ripristino post-blocchi**: se la sezione 🟣 Utenti rientrati è grande, vuol dire che un run precedente aveva disattivato erroneamente persone che andavano lasciate attive (ora rientrate automaticamente).

<!-- TODO screenshot: dialog "Confronta con precedente" con 4 sezioni colorate e badge counter per sezione -->

---

## 14. Operazioni periodiche e best practice

### 14.1 All'inizio dell'anno accademico (settembre)

1. Monte Ore: controlla l'anno accademico che Cadenza ha preparato in **Bozza** (oppure creane uno con **Crea nuovo anno accademico…**), verifica date e finestra di invio e premi **Pubblica anno** (§8.4, §8.6).
2. Completa le sospensioni (ferie, ponti, feste locali) e le sessioni d'esame (§8.7, §8.8).
3. Controlla il contratto di ogni docente nel form utente, soprattutto le collaborazioni (§3.5, §8.3).
4. Se serve, usa **Avvia** perché i docenti vedano subito il nuovo anno (§8.5). Notifica i docenti con un Annuncio.
5. Importa anagrafica studenti aggiornata (Isidata o CSV manuale).
6. Verifica che le aule in ristrutturazione siano marcate come non prenotabili.
7. Aggiorna le quote stagionali (es. orario serale 18–22).

### 14.2 Settimanale

- **Lunedì mattina**: controlla _Approvazioni_ (badge sidebar) → approva/rifiuta in batch.
- **Mercoledì mattina**: controlla le _Richieste variazioni_ del Monte Ore e i piani da rivalidare (§8.12, §8.13).
- **Venerdì pomeriggio**: controlla _Statistiche_ → individua aule sotto-utilizzate o utenti con no-show seriali.
- **Giornaliero**: occhio al banner SMTP nella _Coda email_ e alla pagina _Stato sistema_ (§12bis) — se diventano rossi, controlla posta e scheduler.

### 14.3 Mensile

- Scarica un backup recente e conservane una copia fuori dal server (per esempio su un disco in cassaforte).
- Controlla il _Registro Log_ (filtra eliminazioni e cambi di ruolo del mese) e che tutti gli amministratori abbiano la verifica in due passaggi attiva (§3.8bis).
- Aggiornamento policy se cambia normativa (Garante / AgID).

### 14.4 Annuale

- Rivedi le quote (le abitudini di prenotazione cambiano).
- A fine anno accademico archivia l'anno concluso (**Archivia anno**, §8.4).
- Chiedi al personale tecnico una prova di ripristino da backup su un server di prova (§12.4).

---

## 15. Troubleshooting

### "L'utente dice di non poter prenotare ma la regola sembra OK"

Il messaggio di errore che riceve l'utente indica esattamente quale regola è stata violata. Chiedi che ti faccia uno screenshot dell'errore o di leggerti il testo. I casi tipici:

- "Hai superato le ore settimanali consentite" → vedi le quote in §6.2 e la regola del ruolo in §6.1
- "Aula non prenotabile in questa fascia oraria" → potrebbe esserci un'eccezione `block` attiva (§6.3)
- "Hai un'altra prenotazione in corso in un'altra aula" → un docente non può essere in due posti, è normale

### "Le prenotazioni Monte Ore non appaiono nel calendario"

1. Apri il piano in **Gestione Monte Ore → Proposte** e controlla lo stato.
2. Se è **In attesa**, non è ancora stato approvato: usa **Verifica aule e approva** (§8.9).
3. Se è **Approvata**, le prenotazioni non sono state create: usa **Crea prenotazioni dal monte ore**. Ogni fascia deve avere un'aula.
4. Se è **Prenotazioni create** ma mancano alcune date, controlla le sospensioni e le sessioni d'esame (§8.7, §8.8): le date sospese non hanno prenotazioni.

### "Il backup notturno non parte"

1. `Impostazioni Server → Servizi → Backup` → verifica l'ultimo run (oppure la card Backup di **Stato sistema**).
2. Se errore, leggi il dettaglio (Storage Box raggiungibile? Spazio sufficiente?).
3. Esegui un backup manuale per validare il setup.

### "Voglio annullare massivamente le prenotazioni di un'aula in ristrutturazione"

1. Vai su **`/admin/activity-log`** (Registro attività, vedi §7.2).
2. Cerca per nome aula + filtra per range date.
3. Selezione multipla → **Cancella selezionate** con motivo broadcast → email automatica a tutti gli utenti coinvolti.

> Per chiusure pianificate (ristrutturazione di settimane), valuta invece di creare un'eccezione `block` da §6.3 — Cadenza ti propone direttamente la lista delle prenotazioni da cancellare con badge "Monte Ore" per quelle collegate al piano didattico.

### "Voglio scambiare aula tra 2 prenotazioni"

1. `/admin/activity-log` (Registro attività).
2. Seleziona **esattamente 2** prenotazioni future → bottone **"Scambia"**.
3. Lo scambio è atomico (vedi §7.2): se nel frattempo è entrata un'altra prenotazione in mezzo, l'operazione si annulla e ritenti.

### "Errore 'intervallo minimo violato' su prenotazioni back-to-back"

C'è un cooldown configurato sul ruolo dell'utente (§6.1). Se è troppo alto per il caso d'uso (es. masterclass docente con lezioni back-to-back), abbassalo o crea un'eccezione mirata in §6.3.

### "Errore 'conflitto logico utente' per uno studente che però era libero"

Lo studente ha un'altra prenotazione confermata in **un'altra aula** in quella fascia oraria. È normale che Cadenza lo blocchi (un utente non può essere in due posti). Cerca tra le sue prenotazioni nel registro, cancella quella "fantasma" e la nuova si sblocca.

### "Banner Coda email rosso — SMTP non raggiungibile"

1. `Impostazioni Server → Servizi → Servizio Posta` → riapri il **Test invio** e leggi il dettaglio dell'errore.
2. Verifica se c'è un typo nell'host (Cadenza segnala automaticamente `smpt.` come ambra).
3. Se ancora fallisce, controlla firewall / credenziali.
4. Le mail accumulate restano nella coda con stato "fallite": dopo aver sistemato SMTP, vai in **Coda email** e clicca **Riprova** su ogni riga.

### "Ho cancellato un corso AFAM per errore — al riavvio del servizio non torna"

È il comportamento corretto: il sistema rispetta le cancellazioni admin (non rigenera al riavvio del servizio). Per ricreare il corso:

1. `/admin/courses` → bottone **+ Nuovo corso**.
2. Inserisci codice, nome, livelli.
3. Salva.

### "Un docente non riesce a inviare il piano Monte Ore"

Il docente vede sulla sua pagina cosa blocca l'invio. I casi tipici:

- **Ore diverse da quelle del contratto**: controlla il contratto nel form utente (§3.5). Per una collaborazione o un contratto orario servono le ore individuali; per un titolare il totale deve essere esattamente 324.
- **Fuori dalla finestra di invio**: controlla **Apertura / Chiusura invio docenti** nel calendario didattico (§8.6).
- **Anno in Bozza o archiviato**: pubblicalo (§8.4).
- **Vincoli giornalieri o 2-4 giorni a settimana**: il docente deve correggere il piano, oppure lo esenti dal form utente se il contratto lo giustifica.

### "Un docente non può più chiedere variazioni"

Controlla se il piano è **da rivalidare** (§8.13): finché non lo rivalidi, le variazioni sono bloccate. Altrimenti il docente ha esaurito il **Max richieste variazione / anno** (§8.6): puoi alzarlo nel calendario didattico.

### "Un amministratore non riesce più a usare le funzioni di amministrazione"

- Se il messaggio parla di **verifica in due passaggi**, l'admin deve attivarla da **Profilo** (§3.8bis).
- Se il messaggio è «Account in attesa di approvazione» o «rifiutato», un altro admin deve approvarlo dalla pagina **Utenti** (§3.9).

---

## Documenti correlati

- [`docs/ARCHITECTURE.md`](ARCHITECTURE.md) — architettura tecnica per il personale IT
- [`docs/install.md`](install.md) — installazione e deploy
- [`docs/ANNI_ACCADEMICI.md`](ANNI_ACCADEMICI.md) — preparazione degli anni accademici
- [`docs/AUDIT_QUALITA_PRODUZIONE.md`](AUDIT_QUALITA_PRODUZIONE.md) — note tecniche di rilascio
- [`CHANGELOG.md`](../CHANGELOG.md) — elenco completo delle modifiche per versione
- [`docs/screenshots/README.md`](screenshots/README.md) — istruzioni per generare gli screenshot del manuale

---

_Cadenza · Manuale Amministratore v2.0 · 11 dicembre 2026 · Danilo Russo, docente del Conservatorio._
