// Package messaging è il bot conversazionale della 2.0 (Telegram, WhatsApp
// Cloud, Signal), con le stesse risposte di backend/services/messaging/*
// della 1.x:
//
//   - canali (channels.go): firma dei webhook e lettura degli update, puri;
//     invio dei messaggi e prove di connessione dietro l'interfaccia Channel
//     (HTTPChannels parla con le API vere, i test con un server finto);
//   - configurazione automatica del bot Telegram (telegramsetup.go) dietro
//     TelegramAPI;
//   - Bot (bot.go): collegamento della chat a un utente con il codice OTP
//     generato dal profilo, limiti di messaggi per chat, audit di ogni
//     messaggio nella catena di audit_log, comandi (commands.go) e wizard di
//     /book (wizard.go) con lo stato in chat_sessions (session.go);
//   - le prenotazioni e gli annulli passano dal ciclo di vita
//     (internal/booking/lifecycle), quindi regole, quote, approvazioni, mail
//     in outbox e lista d'attesa sono quelle di /api/bookings.
//
// Multi-istituto: tutto lavora sulla connessione al database dell'istituto
// che ha ricevuto il webhook; limiti e lock in memoria hanno l'istituto nella
// chiave. I messaggi della stessa chat sono serializzati con un mutex nel
// processo e un advisory lock di sessione su PostgreSQL con la chiave della
// 1.x (hashtext('cadenza-chat:<canale>:<chat>')), che vale anche fra più
// istanze del core e fra 1.x e 2.0.
//
// Differenze volute rispetto alla 1.x:
//
//   - parseDayQuery: "constructor" e "__proto__" sono date non valide. Nella
//     1.x i nomi dei giorni sono chiavi di un oggetto JavaScript che eredita
//     Object.prototype: "/agenda constructor" (o /libere, /check, /book) fa
//     girare un ciclo per ~2,5 s bloccando l'intero processo Node e finisce
//     in un'eccezione senza risposta; un utente collegato può ripeterlo 30
//     volte al minuto;
//   - audit dei messaggi: una risposta senza intent si registra senza la
//     chiave intent sia nel payload sia nell'hash. La 1.x calcola l'hash con
//     "intent": null (stableStringify di undefined) ma salva il payload senza
//     la chiave, quindi la sua stessa verifica della catena segnala come
//     manomesse tutte le risposte dei passi del wizard e il "Non ho capito";
//     le righe hanno lo stesso contenuto, cambia solo rowHash;
//   - un codice di collegamento si consuma con un UPDATE condizionato alla
//     sfida verificata: due chat che mandano insieme lo stesso codice non si
//     collegano entrambe (nella 1.x sì);
//   - findRoom: un codice o un nome esatto vince su una corrispondenza
//     parziale, a parità l'id più basso. Nella 1.x "/book A1" può prenotare
//     l'aula A12 (LIKE '%A1%' senza ordine: vince la prima riga fisica);
//   - "/cancel <id>" con un id oltre l'intervallo di INTEGER risponde "non
//     trovata" (la 1.x va in errore sulla query e non risponde);
//   - un errore interno non manda il testo dell'errore in chat: nessuna
//     risposta, come la 1.x quando la pipeline fallisce; i soli errori
//     mostrati sono quelli di dominio del ciclo di vita e i controlli su
//     utente e aula;
//   - le ricerche ordinano anche per id a parità di nome o di orario (la 1.x
//     lascia l'ordine al piano di PostgreSQL);
//   - il limite dei messaggi è per istituto e per processo, come nella 1.x è
//     per processo: con più istanze del core i contatori non sono condivisi;
//   - il controllo di utente e aula del wizard (il "before" della 1.x) gira
//     nella transazione della prenotazione a ogni tentativo, aprendola con
//     un TxBeginner che lo esegue subito dopo il BEGIN.
//
// Il canale email_imap resta uno stub come nella 1.x (nessun poller IMAP):
// si configura e si prova, ma non riceve messaggi.
package messaging
