# Changelog

Tutte le modifiche significative al progetto Cadenza sono documentate in
questo file. Il formato segue il principio "human readable" (non strict
Keep-a-Changelog) per leggibilità a clienti e direttori di Conservatorio.

Le versioni seguono [Semantic Versioning](https://semver.org/lang/it/):

- **MAJOR**: cambi incompatibili con installazioni esistenti
- **MINOR**: nuove feature backward-compatible
- **PATCH**: bug fix e ottimizzazioni interne

## [2.0.0-beta.1] — 11 dicembre 2026

Prima versione di prova di **Cadenza 2.0**: lo stesso Cadenza, con il backend riscritto in Go, multi-istituto e installabile con Docker. L'interfaccia, le funzioni e i dati sono quelli della 1.23.3. È in rodaggio in produzione dall'11 dicembre.

**Cosa cambia**

- **Backend in Go.** Tutte le 323 funzioni del server della 1.x sono state riscritte, con risposte identiche: oltre 40 confronti automatici sul codice della 1.x, 33 test di contratto e la prova sui dati reali danno 0 differenze.
- **Molte meno risorse.** A riposo il servizio usa circa 165 MB di memoria in tutto, database compreso, contro circa 460 MB dei soli processi Node della 1.x.
- **Due modalità dallo stesso codice:**
  - **self-hosted**: ogni conservatorio installa Cadenza sul proprio server con Docker Compose, con PostgreSQL 18 incluso o esterno e HTTPS automatico opzionale (guida in `docs/selfhost/`);
  - **servizio gestito per più istituti**: ogni istituto ha il proprio database, con creazione automatica degli istituti e moduli per istituto. Il pannello di gestione arriverà con le prossime versioni.
- **Migrazione dalla 1.x in un comando:** `cadenza import-1x` importa un backup della 1.x, database e file caricati. Gli utenti mantengono le loro password.
- **Backup completi:** database e file caricati in un solo archivio, nello stesso formato della 1.x. Il ripristino è sicuro e avviene a servizio fermo.
- **Aggiornamenti semplici:** le migrazioni del database partono da sole all'avvio.

**Note**

- È una **pre-release**: le installazioni in produzione vanno fatte solo dopo il rodaggio.
- La licenza per l'installazione presso terzi non è ancora definita.
- Rispetto alla 1.x: l'icona dell'istituto che puntava a un file del vecchio marchio ora usa il marchio canonico.

### English

First beta of **Cadenza 2.0**: the same Cadenza, with the backend rewritten in Go, multi-institute and installable with Docker. The interface, features and data are those of 1.23.3. It has been running in production as a trial since 11 December.

**What changes**

- **Go backend.** All 323 server functions of 1.x have been rewritten with identical responses: 40+ automated comparisons against the 1.x code, 33 contract tests and the trial on real data show 0 differences.
- **Far fewer resources.** At rest the service uses about 165 MB of memory in total, database included, versus about 460 MB for the 1.x Node processes alone.
- **Two modes from the same code:**
  - **self-hosted**: each conservatory installs Cadenza on its own server with Docker Compose, with PostgreSQL 18 included or external and optional automatic HTTPS (guide in `docs/selfhost/`);
  - **managed multi-institute service**: each institute has its own database, with automatic institute creation and per-institute modules. The management panel will come in later versions.
- **Migration from 1.x in one command:** `cadenza import-1x` imports a 1.x backup, database and uploaded files. Users keep their passwords.
- **Complete backups:** database and uploaded files in one archive, in the same format as 1.x. Restore is safe and runs with the service stopped.
- **Simple upgrades:** database migrations run automatically at startup.

**Notes**

- This is a **pre-release**: production installations should wait until after the trial.
- The license for third-party installations is not yet defined.
- Compared to 1.x: an institute icon pointing to a file of the old brand now uses the canonical brand.

## [1.23.3] — 11 dicembre 2026

Correzioni di sicurezza e di affidabilità, emerse portando Cadenza alla versione 2.0 e riscrivendo i manuali, e manuali aggiornati con i PDF generati in automatico.

**Sicurezza**

- **Check-in solo col QR.** La presenza si conferma inquadrando il QR fuori dall'aula. Il riquadro «Check-in richiesto» della Dashboard ora è solo un promemoria e non permette più di confermare a distanza.
- **Accesso con Google e Microsoft.** Il login verifica che la risposta del provider appartenga allo stesso browser che l'ha avviato. Chi ha attivato la verifica in due passaggi inserisce il codice anche dopo l'accesso con Google o Microsoft. Con Microsoft configurato per più organizzazioni, l'email da sola non basta più a collegare o creare un account.
- **Ultimo amministratore.** Il riallineamento dei ruoli dai gruppi Microsoft 365 al login non toglie più il ruolo all'ultimo amministratore attivo.
- **Ripristino dei backup.** Il ripristino e il caricamento di un backup accettano solo archivi di Cadenza integri: un archivio manomesso viene rifiutato prima di toccare il database.
- **Bot di messaggistica.** Alcuni comandi con un giorno non valido potevano rallentare il servizio per qualche secondo; ora rispondono subito «data non valida».
- **Amministratori non approvati.** Un account amministratore in attesa o rifiutato non vede più l'area di amministrazione, coerentemente con quanto già fa il server dalla 1.23.2.

**Correzioni**

- **Prenotazioni:**
  - le richieste in attesa di approvazione compaiono fra le Future in «Le mie prenotazioni» e si possono ritirare;
  - «Ripeti» compare solo se la regola del ruolo consente le ricorrenze.
- **Import Isidata ed ESSE3:**
  - se alcune righe non si possono salvare, le altre vengono salvate e vedi quali righe sono state scartate e perché (prima l'import poteva risultare riuscito senza esserlo);
  - le tipologie Tempo definito e Collaborazione vengono riconosciute;
  - gli amministratori non vengono mai modificati dall'import;
  - un file non ammesso o troppo grande dà un messaggio chiaro.
- **Monte Ore:**
  - l'import Excel accetta solo docenti e controlla i giorni di lezione prima di salvare;
  - niente domenica nelle fasce orarie;
  - il motivo del rifiuto di una variazione è obbligatorio;
  - etichetta corretta del limite di ore giornaliere;
  - la card «Variazioni Monte Ore» apre la scheda giusta.
- **Backup:**
  - un backup alla volta, scritto in modo atomico: due backup nello stesso minuto non si sovrascrivono più;
  - valori di conservazione non validi vengono segnalati all'avvio;
  - salvare un'impostazione non riaccende più il backup automatico spento;
  - «Ripristina» mostra la procedura di ripristino offline.
- **Password:** i moduli chiedono la stessa regola del server (almeno 10 caratteri, una maiuscola e un numero). Modificare un utente senza cambiarne la password non dà più errore.
- **Avvisi:** il testo formattato (grassetto, elenchi, link) è mostrato correttamente.
- **GDPR:** il rifiuto della cancellazione self-service di un amministratore viene registrato nel registro attività.
- **Traduzioni:** limiti del ruolo, profilo e finestre di annullamento sono tradotti nelle 5 lingue.

**Manuali**

- Manuali studente, docente e amministratore riscritti sull'app attuale, con nuovi screenshot.
- I PDF si generano dal testo dei manuali con lo stesso stile del manuale di StaffScore (Typst).
- Un controllo automatico verifica immagini e collegamenti interni.

**Note di operatività e compatibilità**

- Nessuna modifica allo schema del database.
- `BACKUP_KEEP_DAILY`, `BACKUP_KEEP_WEEKLY` e `BACKUP_KEEP_MONTHLY`, se impostate, devono essere numeri validi, altrimenti il servizio non parte.
- Per escludere dalla copia off-site gli archivi ancora in scrittura, rilancia `scripts/setup-rclone-backups.sh`.
- I test automatici ora girano su PostgreSQL 18, la versione di produzione.

Verifiche: 2.900 e più test backend in Europe/Rome e in UTC, 825 test frontend, test su PostgreSQL 18, 23 test E2E; CI verde su tutti i job; già in produzione dall'11 dicembre.

### English

Security and reliability fixes found while porting Cadenza to version 2.0 and rewriting the manuals, plus updated manuals with automatically generated PDFs.

**Security**

- **Check-in only with the QR code.** Attendance is confirmed by scanning the QR code outside the room. The “Check-in required” card on the Dashboard is now only a reminder and no longer allows confirming remotely.
- **Google and Microsoft sign-in.** Sign-in checks that the provider's response belongs to the same browser that started it. Users with two-step verification enter the code after Google or Microsoft sign-in too. With Microsoft set up for multiple organisations, an email address alone no longer links or creates an account.
- **Last administrator.** Role realignment from Microsoft 365 groups at sign-in no longer removes the role from the last active administrator.
- **Backup restore.** Restoring and uploading a backup accept only intact Cadenza archives: a tampered archive is rejected before the database is touched.
- **Messaging bot.** Some commands with an invalid day could slow the service down for a few seconds; they now reply “invalid date” immediately.
- **Unapproved administrators.** A pending or rejected administrator account no longer sees the administration area, consistent with what the server already does since 1.23.2.

**Fixes**

- **Bookings:**
  - requests awaiting approval appear among Upcoming in “My bookings” and can be withdrawn;
  - “Repeat” appears only when the role's rule allows recurring bookings.
- **Isidata and ESSE3 import:**
  - when some rows cannot be saved, the others are saved and you see which rows were discarded and why (before, an import could look successful without being so);
  - the Fixed-term and Collaboration contract types are recognised;
  - administrators are never changed by the import;
  - a file that is not allowed or too large gives a clear message.
- **Monte Ore:**
  - the Excel import accepts teachers only and checks teaching days before saving;
  - no Sunday in time slots;
  - the reason for rejecting a change request is required;
  - correct label for the daily hours limit;
  - the “Monte Ore changes” card opens the right tab.
- **Backups:**
  - one backup at a time, written atomically: two backups in the same minute no longer overwrite each other;
  - invalid retention values are reported at startup;
  - saving a setting no longer turns automatic backup back on;
  - “Restore” shows the offline restore procedure.
- **Passwords:** forms ask for the same rule as the server (at least 10 characters, one capital letter and one digit). Editing a user without changing their password no longer fails.
- **Announcements:** formatted text (bold, lists, links) is displayed correctly.
- **GDPR:** an administrator's refused self-service deletion is recorded in the activity log.
- **Translations:** role limits, profile and cancellation dialogs are translated into all 5 languages.

**Manuals**

- Student, teacher and administrator manuals rewritten against the current app, with new screenshots.
- PDFs are generated from the manuals' text in the same style as the StaffScore manual (Typst).
- An automatic check verifies images and internal links.

**Operations and compatibility notes**

- No database schema changes.
- `BACKUP_KEEP_DAILY`, `BACKUP_KEEP_WEEKLY` and `BACKUP_KEEP_MONTHLY`, if set, must be valid numbers, otherwise the service does not start.
- To exclude archives still being written from the off-site copy, rerun `scripts/setup-rclone-backups.sh`.
- Automated tests now run on PostgreSQL 18, the production version.

Checks: 2,900+ backend tests in Europe/Rome and UTC, 825 frontend tests, PostgreSQL 18 tests, 23 E2E tests; CI green on every job; in production since 11 December.

## [1.23.2] — 10 dicembre 2026

Correzioni di sicurezza e di affidabilità, emerse confrontando la 1.x con la versione 2.0 in sviluppo, e una regola nuova sugli account amministratore.

**Sicurezza**

- Password: una password che cominciava con `$2` veniva scambiata per una password già cifrata e salvata così com'era. Ora ogni password viene sempre cifrata.
- Amministratori non approvati: un account con ruolo amministratore ma ancora «in attesa» o «rifiutato» poteva usare tutte le funzioni di amministrazione. Ora deve essere approvato; prima del rilascio è stato verificato che tutti gli amministratori in uso lo siano.
- Ultimo amministratore: due operazioni contemporanee (disattivazione, cambio di ruolo, cancellazione) potevano lasciare l'istituto senza amministratori; lo stesso poteva fare il riallineamento dei ruoli dai gruppi Microsoft 365. Ora il controllo vale in ogni caso, anche in contemporanea.
- Registro di audit: scritture contemporanee potevano spezzare la catena di verifica e far segnalare false anomalie. Ora ogni riga si aggancia alla precedente in modo atomico.

**Correzioni**

- Se il servizio che conta le richieste (limitazione degli accessi) non risponde, l'applicazione continua a funzionare invece di dare errore su tutte le pagine; il guasto resta nei log.
- Corsi: la creazione e la modifica accettano solo i campi del corso.
- Logo dell'istituto: non resta più un file orfano se l'istituto non esiste; un formato non ammesso o un file troppo grande danno un messaggio chiaro invece di un errore interno.
- Attrezzature e dotazioni: un tipo non valido dà un messaggio di validazione invece di un errore interno.
- Link di primo accesso: se la mail non parte, il link generato non resta valido.

**Note di operatività e compatibilità**

- Nessuna modifica a schema o configurazione. Le API cambiano solo dove indicato sopra (account amministratore non approvati, errori di validazione al posto di errori interni).

Verifiche: 2.776 test backend superati sia in Europe/Rome sia in UTC; test su PostgreSQL che riproducono le operazioni contemporanee (falliscono con il codice precedente, passano con quello nuovo); 23 test E2E; CI verde su tutti i job.

### English

Security and reliability fixes, found by comparing 1.x with the 2.0 version under development, and a new rule for administrator accounts.

**Security**

- Passwords: a password starting with `$2` was mistaken for an already encrypted password and stored as it was. Every password is now always encrypted.
- Unapproved administrators: an account with the administrator role but still “pending” or “rejected” could use every administration feature. It must now be approved; before release we checked that all administrators in use are approved.
- Last administrator: two simultaneous operations (deactivation, role change, deletion) could leave the institute without administrators; so could the role realignment from Microsoft 365 groups. The check now holds in every case, including simultaneous requests.
- Audit log: simultaneous writes could break the verification chain and report false anomalies. Each row is now linked to the previous one atomically.

**Fixes**

- If the service that counts requests (rate limiting) does not respond, the application keeps working instead of failing on every page; the failure stays in the logs.
- Courses: create and update accept only course fields.
- Institute logo: no orphan file is left when the institute does not exist; a format that is not allowed or a file that is too large gives a clear message instead of an internal error.
- Equipment and templates: an invalid type gives a validation message instead of an internal error.
- First-access link: if the email is not sent, the generated link does not stay valid.

**Operations and compatibility notes**

- No schema or configuration changes. The API changes only where noted above (unapproved administrator accounts, validation errors instead of internal errors).

Checks: 2,776 backend tests passed in both Europe/Rome and UTC; PostgreSQL tests that reproduce the simultaneous operations (they fail with the previous code and pass with the new one); 23 E2E tests; CI green on every job.

## [1.23.1] — 10 dicembre 2026

Correzioni di sicurezza e di affidabilità, emerse confrontando la 1.x con la nuova versione 2.0 in sviluppo. Le correzioni di sicurezza erano già in produzione prima di questa versione; le altre arrivano con il suo deploy.

**Sicurezza**

- Verifica in due passaggi: il codice temporaneo emesso dopo la password poteva essere usato come una sessione completa, quindi la sola password bastava per qualche minuto. Ora vale solo per completare la verifica.
- Admin senza verifica in due passaggi: l'eccezione che permette di attivarla lasciava raggiungibili anche altre pagine con un indirizzo simile. Ora riguarda solo profilo, logout, cambio password e attivazione.
- Check-in con QR: il codice segreto stampato nel QR di ogni aula era incluso nelle risposte dell'API a tutti gli utenti, che potevano confermare la presenza senza essere in aula. Ora il codice non esce mai; i QR già stampati restano validi.
- Errori imprevisti: in produzione mostravano all'utente il messaggio tecnico interno (per esempio del database). Ora l'utente vede un messaggio generico e il dettaglio resta nei log.

**Correzioni**

- Prenotazioni: annullare due volte la stessa prenotazione (doppio clic, ripetizione) mandava una seconda mail di annullo e riscriveva data e motivo. Ora il secondo annullo non cambia nulla.
- Prenotazioni da approvare: l'avviso arrivava a un solo amministratore, scelto a caso, e indicava come richiedente l'amministratore stesso. Ora lo riceve ogni amministratore, con il nome e l'email di chi ha prenotato (anche con i modelli personalizzati).
- Monte Ore: le pagine personali del Monte Ore accettavano anche gli studenti e ne creavano una proposta vuota; ora sono riservate a docenti e amministratori. Le pagine di approvazione facevano due volte il controllo di accesso.
- Messaggi d'errore: 25 messaggi (ripetizioni, verifica in due passaggi, quote, prestiti) comparivano solo in italiano; ora sono tradotti nelle 5 lingue. Il controllo automatico che impedisce messaggi senza traduzione ora li riconosce tutti (222 codici).
- Deploy: un falso allarme sulle versioni dei pacchetti di sviluppo bloccava il deploy; il confronto ora considera solo quelli installati in produzione.

**Note di operatività e compatibilità**

- Nessuna modifica a schema o configurazione; le API cambiano solo dove indicato sopra (campo del QR rimosso dalle risposte, errori imprevisti generici).
- Dipendenze di sviluppo aggiornate: `vitest` 5, `@vitest/coverage-v8` 5, Stryker 10. `@sentry/react` 11 con raccolta dati ristretta.
- Il README descrive ora i due rami: `main` (questa versione, in produzione) e `rewrite/go-v2` (Cadenza Cloud 2.0, in sviluppo).

Verifiche: 2.755 test backend superati sia in Europe/Rome sia in UTC; test frontend ed E2E dei flussi toccati (annullo, Monte Ore, verifica in due passaggi, check-in con QR, approvazioni); CI verde su tutti i job.

### English

Security and reliability fixes, found by comparing 1.x with the new 2.0 version under development. The security fixes were already in production before this version; the others ship with its deploy.

**Security**

- Two-step verification: the temporary code issued after the password could be used as a full session, so the password alone was enough for a few minutes. It now only completes the verification.
- Admins without two-step verification: the exception that lets them enable it also left other pages with a similar address reachable. It now covers only profile, logout, password change and activation.
- QR check-in: the secret code printed in each room's QR was included in API responses to every user, who could confirm their presence without being in the room. The code is never returned now; QR codes already printed remain valid.
- Unexpected errors: in production they showed the user the internal technical message (for example from the database). Users now see a generic message and the detail stays in the logs.

**Fixes**

- Bookings: cancelling the same booking twice (double click, retry) sent a second cancellation email and overwrote date and reason. The second cancellation now changes nothing.
- Bookings awaiting approval: the notice reached a single administrator, chosen at random, and named the administrator as the requester. Every administrator now receives it, with the name and email of the person who booked (custom templates included).
- Monte Ore: the personal Monte Ore pages also accepted students and created an empty proposal for them; they are now restricted to teachers and administrators. The approval pages ran the access check twice.
- Error messages: 25 messages (recurrences, two-step verification, quotas, loans) appeared only in Italian; they are now translated into the 5 languages. The automatic check that prevents untranslated messages now recognises all of them (222 codes).
- Deploy: a false alarm on development package versions blocked deploys; the comparison now considers only the packages installed in production.

**Operations and compatibility notes**

- No schema or configuration changes; the API changes only where noted above (QR field removed from responses, generic unexpected errors).
- Development dependencies updated: `vitest` 5, `@vitest/coverage-v8` 5, Stryker 10. `@sentry/react` 11 with restricted data collection.
- The README now describes the two branches: `main` (this version, in production) and `rewrite/go-v2` (Cadenza Cloud 2.0, in development).

Checks: 2,755 backend tests passed in both Europe/Rome and UTC; frontend and E2E tests of the affected flows (cancellation, Monte Ore, two-step verification, QR check-in, approvals); CI green on every job.

## [1.23.0] — 21 novembre 2026

Messaggi dell’interfaccia tradotti in 5 lingue, deploy con ritentativi e rollback, e un codice molto più modulare.

**Novità e correzioni visibili**

- Lingue: i messaggi di conferma e di errore (toast) e le finestre di conferma, finora in italiano in tutte le lingue, sono tradotti in italiano, inglese, spagnolo, tedesco e francese (87 chiamate in circa 55 file, 130 chiavi per lingua). Il testo italiano è identico a prima. Le traduzioni sono state scritte da un assistente e vanno riviste da un madrelingua prima di un uso fuori dall’Italia.
- Display: con la configurazione vuota o non ancora caricata la rotazione delle slide non avanzava mai; ora parte. Con la configurazione caricata il comportamento è invariato.
- Manuali e README allineati al codice, con correzioni di errori veri: l’export GDPR in autonomia è un file JSON (non uno ZIP) e non include il Monte Ore; ogni richiesta di variazione inviata consuma una unità del limite annuale; per titolari e collaborazioni le ore sono esatte (324), per il tempo definito sono un massimo; il requisito di Node è `^20.19.0 || ^22.13.0 || >=24.0.0`, non 18.

**Deploy e CI**

- `deploy.sh`: ritentativi automatici sugli errori di rete, tetto di tempo per ogni tentativo (`NET_TIMEOUT` 300 s, `NET_TIMEOUT_LONG` 900 s), snapshot del codice precedente sul server (ultimi 3, senza `.env`, `node_modules`, `uploads` e backup), rollback automatico se `/api/ready` fallisce e `./deploy.sh --rollback` manuale. Se un passo fallisce, lo script dice in che stato è rimasto il server. Il confronto delle versioni dei moduli ignora le dipendenze incorporate in un altro pacchetto (falso allarme). Simulazione locale con 126 controlli: `bash scripts/test-deploy-simulation.sh`.
- Dependabot ogni lunedì, con pausa di 14 giorni sulle versioni nuove (30 per le major), e un controllo settimanale di `npm audit` che fallisce solo su vulnerabilità alte o critiche di produzione.
- Actions aggiornate: `checkout@v7`, `setup-node@v7`, `cache@v6`, `gitleaks-action@v3` (runtime Node 24).

**Note di operatività e compatibilità**

- Nessuna modifica a schema, API o configurazione.
- Dipendenze: 57 dipendenze dirette aggiornate (tra cui `dotenv` 18, `typescript-eslint`, `eslint`, `prettier`, `@tanstack/react-query`), scegliendo per ciascuna una versione pubblicata da almeno 20-21 giorni. `nodemailer` resta alla 10.3.1. `npm audit` di produzione senza vulnerabilità critiche o alte.
- `dotenv` 18 scrive righe informative («injected env…») sul canale degli errori di PM2: non sono errori.
- Chi esegue gli E2E in locale deve installare il Chromium di Playwright 1.64 con `npx playwright install chromium`.

**Interno**

- Frontend: 16 file con più di 700 righe spezzati in sottocomponenti, hook e funzioni pure (per esempio `Rules.tsx` da 1341 a 119 righe e `MonteOreGrid.tsx` da 1167 a 262); le soppressioni di tipi e lint passano da 53 a 1, con motivazione; contesto e hook di autenticazione e tema separati dai provider; test che impedisce di reintrodurre toast con testo letterale.
- Backend: `routes/structure.js` da 1421 a 23 righe, in 11 sotto-router per risorsa; un test dimostra che le 48 route sono identiche a prima.

Verifiche: 2.738 test backend superati sia in Europe/Rome sia in UTC, con soglie di copertura rispettate; 773 test frontend; 26 test browser; CI verde su tutti i job, PostgreSQL ed E2E compresi.

### English

Interface messages translated into 5 languages, deploys with retries and rollback, and a much more modular codebase.

**User-visible changes and fixes**

- Languages: confirmation and error messages (toasts) and confirm dialogs, which used to appear in Italian in every language, are now translated into Italian, English, Spanish, German and French (87 calls in about 55 files, 130 keys per language). The Italian text is identical to before. The translations were written by an assistant and should be reviewed by a native speaker before use outside Italy.
- Display: with an empty or not-yet-loaded configuration the slide rotation never advanced; it now starts. With a loaded configuration nothing changes.
- Manuals and READMEs aligned with the code, fixing real errors: the self-service GDPR export is a JSON file (not a ZIP) and does not include Monte Ore; each amendment request sent consumes one unit of the yearly limit; for permanent staff and collaboration contracts the hours are exact (324), for part-time contracts they are a maximum; the Node requirement is `^20.19.0 || ^22.13.0 || >=24.0.0`, not 18.

**Deploy and CI**

- `deploy.sh`: automatic retries on network errors, a time cap on every attempt (`NET_TIMEOUT` 300 s, `NET_TIMEOUT_LONG` 900 s), a snapshot of the previous code on the server (last 3, excluding `.env`, `node_modules`, `uploads` and backups), automatic rollback if `/api/ready` fails, and a manual `./deploy.sh --rollback`. If a step fails, the script reports the exact state the server was left in. The module-version comparison ignores dependencies bundled inside another package (false alarm). Local simulation with 126 checks: `bash scripts/test-deploy-simulation.sh`.
- Dependabot every Monday, with a 14-day pause on new versions (30 for majors), and a weekly `npm audit` check that fails only on high or critical production vulnerabilities.
- Actions updated: `checkout@v7`, `setup-node@v7`, `cache@v6`, `gitleaks-action@v3` (Node 24 runtime).

**Operations and compatibility notes**

- No schema, API or configuration changes.
- Dependencies: 57 direct dependencies updated (including `dotenv` 18, `typescript-eslint`, `eslint`, `prettier`, `@tanstack/react-query`), choosing for each a version published at least 20-21 days ago. `nodemailer` stays at 10.3.1. Production `npm audit` reports no critical or high vulnerabilities.
- `dotenv` 18 writes informational lines ("injected env…") to PM2's error stream: they are not errors.
- Anyone running the E2E tests locally must install Playwright 1.64's Chromium with `npx playwright install chromium`.

**Internal**

- Frontend: 16 files over 700 lines split into subcomponents, hooks and pure functions (for example `Rules.tsx` from 1341 to 119 lines and `MonteOreGrid.tsx` from 1167 to 262); type and lint suppressions go from 53 to 1, with a justification; authentication and theme contexts and hooks separated from their providers; a test that prevents reintroducing literal-text toasts.
- Backend: `routes/structure.js` from 1421 to 23 lines, in 11 per-resource sub-routers; a test proves the 48 routes are identical to before.

Verification: 2,738 backend tests passing in both Europe/Rome and UTC with coverage thresholds met; 773 frontend tests; 26 browser tests; CI green on every job, PostgreSQL and E2E included.

## [1.22.2] — 20 novembre 2026

Aggiornamento di sicurezza delle dipendenze di produzione: nessuna vulnerabilità critica o alta nota.

- Backend: da 19 a 5 vulnerabilità segnalate da `npm audit` (2 critiche e 9 alte risolte). Aggiornati, fra gli altri, `proxy-addr` (IP spoofing con sottoreti IPv4-mapped IPv6), `tar`, `body-parser`, `multer`, `sharp`, `undici` e `nanoid`. `nodemailer` passa dalla 8 alla 10.3.1, scelta fra le versioni già assestate che includono la correzione.
- Frontend: da 5 a 2 vulnerabilità (2 alte risolte): `react-router` e `react-router-dom` 7.18.6 e `zod` 4.6.7.
- Restano solo vulnerabilità moderate in strumenti che non girano nell’applicazione in esecuzione: `sequelize-cli` (migrazioni da riga di comando) e `@tailwindcss/typography` (build).
- Corretto il `package-lock.json` del backend, che il primo aggiornamento aveva lasciato con una voce incompleta (`sharp-win32-ia32`) e faceva fallire `npm ci`.

**Compatibilità**

- Nessuna modifica a codice applicativo, schema o configurazione.
- `nodemailer` 9 valida i certificati TLS quando scarica contenuti remoti (allegati con URL, OAuth2, proxy): Cadenza non usa allegati remoti, quindi non ci sono effetti.
- Le dipendenze del server vanno reinstallate con `npm ci --omit=dev`; il deploy lo esegue in automatico quando il lockfile cambia.

Verifiche: 2.737 test backend superati sia in Europe/Rome sia in UTC, con soglie di copertura rispettate; 656 test frontend; 26 test browser; CI verde su tutti i job, PostgreSQL ed E2E compresi; `npm audit` sul server senza vulnerabilità critiche o alte.

### English

Security update of the production dependencies: no known critical or high vulnerabilities remain.

- Backend: from 19 to 5 vulnerabilities reported by `npm audit` (2 critical and 9 high resolved). Updated, among others, `proxy-addr` (IP spoofing through IPv4-mapped IPv6 subnets), `tar`, `body-parser`, `multer`, `sharp`, `undici` and `nanoid`. `nodemailer` moves from 8 to 10.3.1, chosen among the settled versions that include the fix.
- Frontend: from 5 to 2 vulnerabilities (2 high resolved): `react-router` and `react-router-dom` 7.18.6 and `zod` 4.6.7.
- Only moderate vulnerabilities remain, in tools that do not run in the live application: `sequelize-cli` (command-line migrations) and `@tailwindcss/typography` (build).
- Fixed the backend `package-lock.json`, which the first update had left with an incomplete entry (`sharp-win32-ia32`) that made `npm ci` fail.

**Compatibility**

- No application code, schema or configuration changes.
- `nodemailer` 9 validates TLS certificates when fetching remote content (URL attachments, OAuth2, proxies): Cadenza does not use remote attachments, so there is no effect.
- Server dependencies must be reinstalled with `npm ci --omit=dev`; the deploy does this automatically when the lockfile changes.

Verification: 2,737 backend tests passing in both Europe/Rome and UTC with coverage thresholds met; 656 frontend tests; 26 browser tests; CI green on all jobs, including PostgreSQL and E2E; `npm audit` on the server reports no critical or high vulnerabilities.

## [1.22.1] — 20 novembre 2026

Correzioni al Monte Ore e alla creazione degli edifici, con un consolidamento interno del 2FA e degli errori di validazione.

- Monte Ore: con un piano da rivalidare la griglia non offre più spostamenti, richieste di variazione, nuovi giorni e pannello budget che il server avrebbe rifiutato (`REVALIDATION_REQUIRED`); le celle non sono cliccabili e lo storico delle variazioni resta visibile. Le azioni della griglia e del dialogo admin arrivano dal server (`workflow.actions`) e non più da liste di stati nel frontend.
- Strutture: la creazione di un edificio con un istituto inesistente risponde 409 (`FK_VIOLATION`) invece di un errore 500 generico.
- Interno: emissione del codice 2FA e verifica del token temporaneo in un unico modulo (`twoFaFlow`) con il mailer iniettabile nei test; `ValidationError` estende `DomainError` e otto gestioni manuali sono sparite dalle route di strutture, tipi di prenotazione e utenti. Risposte, codici e messaggi dei flussi di login e 2FA sono invariati.

**Compatibilità**

- API additiva: `workflow.actions` aggiunge `teacher.viewAmendments`, `admin.reviewAmendments` e `admin.revalidate`.
- Se il server non invia `workflow`, il docente non vede nessuna azione sul piano (prima il frontend applicava un ripiego basato sullo stato). Il server lo invia sempre quando esiste un piano.
- Nessuna modifica allo schema e alla configurazione.

Verifiche: 2.737 test backend superati sia in Europe/Rome sia in UTC, con soglie di copertura rispettate; 656 test frontend; 26 test browser.

### English

Fixes to Monte Ore and building creation, with an internal consolidation of 2FA and validation errors.

- Monte Ore: when a plan needs revalidation the grid no longer offers moves, amendment requests, new days or the budget panel that the server would reject (`REVALIDATION_REQUIRED`); cells are not clickable and the amendment history stays visible. Grid and admin dialog actions now come from the server (`workflow.actions`) instead of status lists in the frontend.
- Structure: creating a building with a non-existent institute now returns 409 (`FK_VIOLATION`) instead of a generic 500 error.
- Internal: 2FA code issuing and temporary-token verification live in a single module (`twoFaFlow`) with an injectable mailer for tests; `ValidationError` extends `DomainError` and eight manual handlers are gone from the structure, booking-type and user routes. Responses, codes and messages of the login and 2FA flows are unchanged.

**Compatibility**

- Additive API: `workflow.actions` adds `teacher.viewAmendments`, `admin.reviewAmendments` and `admin.revalidate`.
- If the server sends no `workflow`, teachers see no actions on the plan (the frontend used to fall back on status lists). The server always sends it when a plan exists.
- No schema or configuration changes.

Verification: 2,737 backend tests passing in both Europe/Rome and UTC with coverage thresholds met; 656 frontend tests; 26 browser tests.

## [1.22.0] — 20 novembre 2026

Fuso orario dell’istituto ovunque, messaggi d’errore tradotti con i numeri e un consolidamento interno dei moduli principali.

**Novità e correzioni visibili**

- Fuso orario: giorno, settimana e mese per le quote, le statistiche pubbliche, le analytics, i promemoria, il bot Telegram e le mail di reset password seguono il fuso dell’istituto (`Institute.timezone`, default `Europe/Rome`, sovrascrivibile con `INSTITUTION_TZ`) e non più quello del server. Una prenotazione alle 00:30 di Roma conta sul giorno giusto, la scadenza nella mail di reset non è più sfasata di 1-2 ore e l’anteprima delle ricorrenze non sbaglia più di un giorno a est di UTC.
- Monte Ore: le prenotazioni generate dal piano non consumano le quote delle prenotazioni libere, ma occupano comunque aula e tempo del docente. Etichette passato/in corso/prossimo e pulsante «Avvia» per anno accademico. La stima delle ore in anteprima rifiuta le stesse variazioni del backend. Il generatore crea e annulla le prenotazioni senza una mail per ogni lezione.
- Messaggi d’errore: tornano i numeri nelle frasi tradotte (es. «al massimo 162 ore») e i codici d’errore sono tradotti in tutte e 5 le lingue.
- Cartelli QR: download di tutti i PNG delle aule in un unico file ZIP.
- Check-in: la Dashboard usa la finestra e la tolleranza reali restituite dall’API, non più valori fissi.
- Analytics: il tasso di no-show non conta più le prenotazioni cancellate (soft-delete).
- Download autenticati (export, backup, PDF, CSV): con la sessione scaduta si torna al login e gli errori sono tradotti.
- Le liste si aggiornano dopo modifiche a aule, edifici e attrezzature; l’eliminazione di un utente da admin rimuove anche la foto profilo; la prenotazione rapida da modello avvisa gli admin quando richiede approvazione.
- Display: il grafico per fascia oraria non conta più un’ora in più per le prenotazioni che finiscono a un’ora piena (09:00-10:00 occupa solo la fascia delle 9); gli avvisi con audience malformata si comportano allo stesso modo sul feed utente e sul kiosk.
- Strumenti: l’elenco segna «in prestito» anche gli strumenti con un prestito scaduto e non ancora restituito.

**Note di operatività e compatibilità**

- API (additive): `GET /api/bookings` aggiunge `checkInConfig`; le schede Monte Ore restituiscono `proposal.workflow`. **Cambia il formato** di `trend[].weekStart` in `/api/analytics`: ora `YYYY-MM-DD` invece di un timestamp ISO.
- Configurazione: una variabile di tuning presente ma non valida ferma l’avvio con un messaggio chiaro, invece del ripiego silenzioso. `TWO_FA_GRACE_DAYS=0` e `CHECKIN_EARLY_MINUTES=0` valgono ora 0, non il default; `JWT_EXPIRES_IN` è validata (es. `2h`). I valori di default sono invariati.
- Schema: solo aggiunte (colonna `bookings.origin`); le migrazioni duplicate delle pre-sync richiamano gli stessi passi. Nessun intervento manuale.
- Configurazione degli scheduler: le chiavi `BACKUP_*`, `BACKUP_VERIFY_*`, `AUTO_RESTART_ENABLED` ed `EXCEL_EXPORT_*` passano da `lib/config.js` con gli stessi default. `EXCEL_EXPORT_ENABLED=1` ora abilita l’export (prima lo disabilitava in silenzio), un valore vuoto vale il default e un valore non valido ferma l’avvio. Il riavvio da pannello admin legge `AUTO_RESTART_ENABLED` come lo scheduler.
- Paginazione: `limit` e `page` decimali sono arrotondati per difetto (prima `limit=2.7` dava errore 500 su SQLite) e `/verify-integrity` ha un tetto di 1.000.000 righe; senza `limit` la scansione resta completa.

**Interno**

- Un modulo unico per prenotare, spostare e annullare (`bookingLifecycle`), per le regole del piano Monte Ore, per il tempo istituzionale (`institutionTime`), per le autorizzazioni (`can()`), per check-in, rimozioni a cascata, contesto mail, sessione di login, prestiti strumento e immagini caricate.
- Sei scheduler su un esecutore comune con registro unico; circa 295 errori delle route su `domainError`; registro delle chiavi di cache e oltre 40 eventi di invalidazione nel frontend; importazione Isidata, analytics e bot Telegram divisi in moduli testabili.
- Calcolo delle statistiche del display in un modulo puro (`kioskStats`), parsing unico di `limit` e `page`, 145 chiavi di traduzione morte rimosse con un test che impedisce di aggiungerne altre.
- CI: il job E2E usa `ubuntu-24.04` perché Playwright non supporta ancora Ubuntu 26.04.

Verifiche: 2.708 test backend superati sia in Europe/Rome sia in UTC, con soglie di copertura rispettate; 649 test frontend; 26 test browser; job PostgreSQL ed E2E della CI verdi.

### English

Institution time zone everywhere, translated error messages with their numbers, and an internal consolidation of the core modules.

**User-visible changes and fixes**

- Time zone: day, week and month for quotas, public statistics, analytics, reminders, the Telegram bot and password-reset emails now follow the institution time zone (`Institute.timezone`, default `Europe/Rome`, overridable with `INSTITUTION_TZ`) instead of the server's. A booking at 00:30 Rome time counts toward the right day, the expiry time in the reset email is no longer off by 1-2 hours, and the recurrence preview no longer shows the wrong day east of UTC.
- Monte Ore: bookings generated from the plan no longer consume the quotas of free bookings, but still occupy the room and the teacher's time. Past/current/next labels and a "Start" button per academic year. The hours preview rejects the same amendments as the backend. The generator creates and cancels bookings without one email per lesson.
- Error messages: numbers are back in translated sentences (e.g. "at most 162 hours") and error codes are translated in all 5 languages.
- Room QR signs: download all room PNGs as a single ZIP file.
- Check-in: the Dashboard uses the real window and grace period returned by the API, not fixed values.
- Analytics: the no-show rate no longer counts soft-deleted bookings.
- Authenticated downloads (exports, backups, PDFs, CSVs): with an expired session you are sent back to login, and errors are translated.
- Lists refresh after changes to rooms, buildings and equipment; deleting a user as an admin also removes their profile photo; quick booking from a template notifies admins when approval is required.
- Display: the hourly chart no longer counts an extra hour for bookings that end on the hour (09:00-10:00 occupies only the 9 o’clock slot); announcements with a malformed audience behave the same on the user feed and on the kiosk.
- Instruments: the list shows an instrument as on loan also when its loan is overdue and not yet returned.

**Operations and compatibility notes**

- API (additive): `GET /api/bookings` adds `checkInConfig`; Monte Ore plan endpoints return `proposal.workflow`. **The format changes** for `trend[].weekStart` in `/api/analytics`: now `YYYY-MM-DD` instead of an ISO timestamp.
- Configuration: a tuning variable that is set but invalid now stops startup with a clear message, instead of silently falling back. `TWO_FA_GRACE_DAYS=0` and `CHECKIN_EARLY_MINUTES=0` now mean 0, not the default; `JWT_EXPIRES_IN` is validated (e.g. `2h`). Default values are unchanged.
- Schema: additions only (`bookings.origin` column); the duplicated pre-sync migrations now call the same steps. No manual action required.
- Scheduler configuration: the `BACKUP_*`, `BACKUP_VERIFY_*`, `AUTO_RESTART_ENABLED` and `EXCEL_EXPORT_*` keys now go through `lib/config.js` with the same defaults. `EXCEL_EXPORT_ENABLED=1` now enables the export (it used to disable it silently), an empty value means the default and an invalid value stops startup. The admin restart button reads `AUTO_RESTART_ENABLED` the same way the scheduler does.
- Pagination: decimal `limit` and `page` values are rounded down (`limit=2.7` used to return a 500 on SQLite) and `/verify-integrity` is capped at 1,000,000 rows; without `limit` the scan stays complete.

**Internal**

- One module each for booking, moving and cancelling (`bookingLifecycle`), Monte Ore plan rules, institution time (`institutionTime`), authorization (`can()`), check-in, cascading removals, mail context, login session, instrument loans and uploaded images.
- Six schedulers on a shared runner with a single registry; about 295 route errors moved to `domainError`; a cache-key registry and over 40 invalidation events in the frontend; the Isidata import, analytics and the Telegram bot split into testable modules.
- Display statistics computed in a pure module (`kioskStats`), a single parser for `limit` and `page`, and 145 dead translation keys removed together with a test that prevents adding more.
- CI: the E2E job uses `ubuntu-24.04` because Playwright does not yet support Ubuntu 26.04.

Verification: 2,708 backend tests passing in both Europe/Rome and UTC with coverage thresholds met; 649 frontend tests; 26 browser tests; PostgreSQL and E2E CI jobs green.

## [1.21.0] — 11 ottobre 2026

Semplificazione della preparazione e gestione degli anni accademici.

- Procedura guidata con anteprima del calendario, regole e sospensioni; copia selettiva da un anno precedente.
- Stati bozza, pubblicato e archiviato; pubblicazione separata dalla selezione dell’anno docente e dalla finestra di invio.
- Creazione uniforme, letture senza scritture, validazione delle date e conservazione dei calendari personalizzati ai riavvii.
- Copia delle date secondo la distanza fra gli anni, gestione dei bisestili e delle sessioni omonime, protezione dalle creazioni concorrenti.
- Corretto il cambio anno nel form e l’invalidazione delle cache; la rimozione di un vecchio override non disattiva un anno selezionato successivamente.
- Migrazione additiva e ripetibile: gli anni esistenti restano pubblicati. Compatibilità mantenuta per i piani legacy.
- Versionamento SemVer automatico dai commit convenzionali, con aggiornamento coordinato dei quattro pacchetti e lockfile.

Verifiche: 1.891 test backend superati sia in Europe/Rome sia in UTC; soglie di copertura rispettate; 281 test frontend e 25 test browser superati. Migrazione, workflow e concorrenza verificati anche su PostgreSQL.

Guida operativa: [gestione anni accademici](docs/ANNI_ACCADEMICI.md).

## [1.20.0] — 10 ottobre 2026

Correzioni del piano di debug e riattivazione della bacheca personale.

- Sessioni isolate tra account e schede; risposte tardive scartate e gestione degli errori temporanei di rete.
- Approvazioni coerenti per modifica prenotazioni, lista d’attesa e bot; quote prestiti e operazioni monouso protette dalla concorrenza.
- Lista d’attesa: pagina del link email, promozione dopo rinuncia/cancellazioni massive e controllo completo della disponibilità.
- Monte Ore: sospensioni sincronizzate con le regole ordinarie; sblocco delle date riaperte senza riattivare automaticamente lezioni cancellate.
- Export dati con date dei prestiti corrette; cancellazione delle prenotazioni in approvazione e delle foto personali.
- Ripristino backup consentito solo in manutenzione da CLI: l’API restituisce `RESTORE_OFFLINE_REQUIRED`. Snapshot preventivo, rispetto di `DB_STORAGE` e WAL/SHM, transazione PostgreSQL e blocco del riavvio in caso di errore.
- Limiti HTTP condivisi fra worker PostgreSQL, timeout readiness/SMTP e chiusura dei pool mail scaduti.
- Bacheca avvisi nella navigazione; traduzioni completate, proxy immagini in sviluppo e correzioni OAuth.
- Node supportato: `^20.19.0 || ^22.13.0 || >=24.0.0`. Nuova tabella `rate_limit_buckets`; gate formattazione CI e verifica dei sorgenti per deploy `--no-build`.
- Decisioni: login provider sufficiente per OAuth, una sola istituzione per installazione, quota contemporanea su tutte le richieste prestito aperte.

Dettagli, prove e procedura operativa: [esito del debug 1.20](docs/ESITO_DEBUG_RELEASE_1.20.md).

## [1.18.0] — 10 ottobre 2026

Cartelli QR per aula pronti per la stampa.

- PNG ad alta risoluzione (1400×2000 pixel, 300 dpi) con cornice rettangolare arrotondata, logo e denominazione del Conservatorio.
- Sotto al QR: sede, nome o numero dell’aula e codice aula.
- Avviso con triangolo: termine del check-in letto da `GHOST_GRACE_MINUTES`, lo stesso intervallo applicato dalla piattaforma.
- Anteprima ingrandibile nel pannello e download del cartello completo. Le immagini vengono aggiornate anche se cambia il logo o la configurazione senza rigenerare il token.
- Font Inter incluso con licenza SIL OFL, per una stampa coerente anche su server senza font di sistema; supporto ai loghi caricati e incorporati.
- Test su formato, risoluzione, dati del cartello, loghi e nomi lunghi; confronto di ogni pixel del QR e verifica in Playwright di anteprima, download e rigenerazione.

## [1.17.1] — 10 ottobre 2026

Ripristinata la gestione dei QR-code per aula.

- Corretto l’ordine delle rotte: l’elenco QR non viene più interpretato come ID aula, evitando l’errore 500 su PostgreSQL.
- Anteprima e download PNG usano richieste autenticate e URL blob locali; il token di sessione non compare nella URL.
- Errori visibili con possibilità di riprovare, rilascio delle risorse delle anteprime e risposta PNG senza cache dopo la rigenerazione.
- Test di regressione per elenco e permessi, PNG, sessione scaduta e download; percorso completo verificato in Playwright e aggiunto alla CI.
- L’assegnazione delle aule al Monte Ore attende il caricamento delle lezioni, evitando selezioni perse su connessioni lente.

## [1.17.0] — 10 ottobre 2026

Gestione Monte Ore con revisione obbligatoria del piano e delle variazioni.

- Contratti: cattedra intera 324 ore esatte, tempo definito fino a 162 ore, collaborazione con ore individuali obbligatorie alla creazione dell’utenza.
- Pianificazione sulle date effettive: selezione per periodo, rigenerazione che conserva le selezioni e controllo di vacanze e blocchi didattici.
- Approvazione con assegnazione definitiva delle aule, anteprima dei conflitti e creazione atomica delle prenotazioni.
- Richieste composte con limite annuale configurabile, contatore per docente/anno, controllo degli invii ripetuti e revisione obbligatoria per ogni operazione.
- Il revisore può approvare, rifiutare o modificare e approvare; originale e soluzione finale restano nello storico. Email accodata nella stessa transazione della decisione.
- Modifiche al calendario mostrano l’impatto e richiedono conferma; la rivalidazione amministrativa non consuma richieste del docente.
- Migrazione additiva e ripetibile, senza cancellare prenotazioni o storico. I piani operativi precedenti mantengono lo snapshot della vecchia soglia fino a rivalidazione esplicita. Il nuovo contatore parte da zero; quello precedente resta conservato.
- Test di integrazione, concorrenza PostgreSQL e percorso completo in Playwright.

## [1.16.0] — 9 giugno 2026

Minor release **Security hardening**: audit di sicurezza completo su
backend e frontend con 19 interventi puntuali, più la migrazione del
token iCal a **hash-only at rest** — un dump del database non espone più
URL di calendario funzionanti.

Tutto **backward-compatible**: nessuna azione richiesta agli utenti, i
calendari già sottoscritti continuano a funzionare.

### Token iCal: solo hash nel database

Il token di sottoscrizione calendario non viene più salvato in chiaro:

- al rest persiste solo lo SHA-256 (`icalTokenHash`); il valore in chiaro
  è mostrato **una sola volta**, alla generazione o rigenerazione
  (pattern API-key)
- migrazione automatica al boot: backfill dell'hash dai token legacy,
  azzeramento del plaintext, `DROP COLUMN` su Postgres
- `GET /api/auth/ical-token` ora risponde `{ token: null, hasToken: true }`
  se il token esiste già; il fallback di lookup in chiaro su
  `GET /api/bookings/ical` è stato rimosso
- UI: notice dedicata (nelle 5 lingue) quando il link non è più
  visualizzabile, con invito a rigenerare

### Hardening backend

- **JWT**: pinning esplicito dell'algoritmo `HS256` su tutte le verifiche
  (middleware, 2FA, passport) — chiude la classe "algorithm confusion"
- **Policy password uniforme** (10+ caratteri, maiuscola+cifra) anche su
  cambio password e rotte admin: prima era possibile il downgrade a 8
  caratteri
- **Reset password da admin** ora invalida tutte le sessioni attive
  dell'utente (bump `tokenVersion`)
- **Restore backup**: `manifest.dialect` validato contro whitelist
  (l'archivio caricato non è più fidato) + assert di containment
  esplicito sull'upload
- **Webhook Telegram/Signal**: confronto del secret a tempo costante
  reale (SHA-256 + `timingSafeEqual`, niente leak della lunghezza);
  `daemonUrl` signal-cli limitato a http/https
- **OAuth**: i callback URL ora accettano solo path relativi o URL
  http/https validi
- Rate-limit dedicato su `/api/csp-report`, whitelist `provider` sulle
  run integrazioni, sanitizzazione filename negli export analytics,
  `Content-Disposition: attachment` sui file in `/storage`
- **Dipendenze**: `js-cookie` (high), `tmp` (high), `qs` (moderate)
  aggiornate — `npm audit` pulito su backend e frontend

### Hardening frontend

- Link `javascript:` nel Markdown del manuale resi come testo semplice
  (stored XSS che aggirava la CSP)
- Guard anti open-redirect sul redirect post-login
- Sentry: nessun id utente inviato in produzione senza
  `VITE_SENTRY_USER_ID_SALT` configurato
- Sanitizzazione del filename nell'export GDPR, whitelist di schema su
  favicon dinamica, `referrerPolicy="no-referrer"` sull'anteprima email

### Test

- Backend: 1794+ ✓ (asserzioni iCal aggiornate al nuovo contratto)
- Frontend: 272/272 ✓ + typecheck strict
- `npm audit`: 0 vulnerabilità su entrambi i package

### Note di operatività

Al primo restart post-deploy:

```
✓ Backfill icalTokenHash per N utenti esistenti
✓ Colonna legacy users.icalToken droppata        (Postgres)
```

Gli utenti che riaprono la sezione "Sottoscrizione calendario" non
rivedono più l'URL salvato: per ri-copiarlo devono rigenerare il token
(i client già collegati non sono toccati).

---

EN — short summary

**Security release.** Full security audit with 19 fixes: JWT algorithm
pinning (HS256), uniform password policy on all routes, admin password
reset now revokes active sessions, backup manifest validation, true
constant-time webhook secret comparison, OAuth callback URL validation,
`javascript:` link neutralization in manual Markdown (stored XSS),
anti open-redirect guard after login, dependency updates (`js-cookie`,
`tmp`, `qs` — npm audit clean). Plus: the iCal subscription token is now
stored **hash-only at rest** (SHA-256) — the plaintext is shown once at
generation, a DB dump no longer exposes working calendar URLs. Automatic
boot-time migration; already-subscribed calendars keep working.

## [1.15.0] — 21 maggio 2026

Minor release **Concerti arricchiti sul kiosk**: la scheda concerto
(`ConcertInfo`) si estende per supportare tipologie di evento diverse
(concerto / saggio / masterclass / conferenza / lezione aperta) con
rendering differenziato sul kiosk, una sub-headline descrittiva e una
bandierina opzionale per la lingua di eventi internazionali.

Tutto **additivo e backward-compatible**: i concerti già in DB
renderizzano identici a prima (eventType default = 'concerto').

### Backend

**Modello `ConcertInfo`** — 3 nuovi campi nullable in `concert_info`:

| Campo         | Tipo                        | Note                                                            |
| ------------- | --------------------------- | --------------------------------------------------------------- |
| `eventType`   | STRING(40) ENUM applicativo | `concerto`/`saggio`/`masterclass`/`conferenza`/`lezione_aperta` |
| `description` | STRING(500)                 | Sub-headline sotto al title sulla slide kiosk                   |
| `language`    | STRING(2) ISO 639-1         | Bandierina opzionale (it/en/fr/de/es)                           |

**`PUT /api/bookings/:id/concert`** — valida i nuovi campi con error
codes specifici:

- `CONCERT_INVALID_TYPE` (eventType fuori enum) → 400
- `CONCERT_INVALID_LANG` (language non ISO 639-1) → 400

**`GET /api/public/concerts`** — il feed pubblico (usato dal kiosk)
espone i 3 nuovi campi con fallback safe: i concerti pre-v1.15 ricevono
`eventType: 'concerto'`, `description: null`, `language: null`.

**`preSyncMigrations.js`** — 3 chiamate `ensureNullableStringColumn`
idempotenti per i DB legacy. Pattern già provato su v1.13.1/v1.14.0.

### Frontend admin

`ConcertInfoDialog` aggiunge 3 nuovi controlli:

- **Select tipologia evento** (5 opzioni i18n)
- **Textarea descrizione** (max 500 char) come sub-headline
- **Select lingua** opzionale (— / IT / EN / FR / DE / ES)

Validazione client-side via zod. Il dialog mantiene il pattern dirty-close
esistente.

### Frontend kiosk

`ConcertSlide` in `Display.tsx`:

- **Chip eventType colorato** in alto-sinistra al posto della pill ambra
  fissa. Mappa colori:

| Tipologia      | Colore                  |
| -------------- | ----------------------- |
| concerto       | ambra (default storico) |
| saggio         | cyan                    |
| masterclass    | fucsia                  |
| conferenza     | grigio chiaro           |
| lezione aperta | smeraldo                |

- **Sub-headline** (description) sotto al title quando presente
- **Bandierina lingua** (🇮🇹🇬🇧🇫🇷🇩🇪🇪🇸) nella riga della data quando valorizzata

### i18n

Aggiornate 5 lingue (it/en/fr/de/es) con:

- `concert.event_type.*` (5 chiavi per le tipologie)
- `concert.field.event_type` / `description` / `description_placeholder` /
  `description_help` / `language` / `language_none`
- `concert.errors.lang_invalid`
- `display.concert.label.{saggio,masterclass,conferenza,lezione_aperta}`

### Verifica

- Backend: 1797/1797 ✓ (+4 nuovi test su PUT concert + feed pubblico)
- Frontend: 272/272 ✓ + typecheck strict + build OK
- E2E: 20/20 ✓ con `TZ=UTC`

### Note di operatività

Al primo restart post-deploy:

```
✓ Colonna concert_info.eventType aggiunta (kiosk slide)
✓ Colonna concert_info.description aggiunta (sub-headline)
✓ Colonna concert_info.language aggiunta (ISO 639-1)
```

Nessuna azione admin richiesta: i concerti esistenti restano "concerto"
con chip ambra. L'admin può iniziare a usare i nuovi campi sulla scheda
concerto direttamente.

---

EN — short summary

**New feature**: `ConcertInfo` extended with `eventType` (5 categories:
concert/student-recital/masterclass/conference/open-lesson),
`description` (kiosk sub-headline) and `language` (ISO 639-1 flag). Kiosk
slide renders a colored chip + sub-headline + flag emoji. 100%
backward-compatible — existing concerts default to 'concerto' (amber chip,
same as before).

## [1.14.1] — 20 maggio 2026

Patch release **Performance Monte Ore (Categoria A audit)**: 4 ottimizzazioni
backend + frontend identificate dall'audit di efficienza pre-v1.14. Nessun
cambio di comportamento funzionale.

### A1 — Indice composito su `monte_ore_slots`

Nuovo indice `(proposalId, isActive, isLocked)` (`monte_ore_slots_proposal_active_locked_idx`).
Hot-path di `generateBookingsForProposal` e `recomputeTotals` filtrano gli
slot proposta-per-proposta su questi 3 campi; senza indice composito
Postgres scansionava linearmente fino a ~15.000 righe per istituto.
Dichiarato nel modello (`backend/models/MonteOreSlot.js`) e aggiunto
idempotentemente in `preSyncMigrations.js` per DB legacy (CREATE INDEX
IF NOT EXISTS).

### A2 — `bulkCreate` nell'import schedule admin

`POST /api/admin/monte-ore/import` creava le righe schedule una per una in
un loop dentro la transazione (~5-10 INSERT sequenziali per import). Ora
costruisce il payload in memoria e fa un solo `MonteOreSchedule.bulkCreate`,
allineandosi al pattern già usato da `monteOreSlotService.regenerateSlotsFromPattern`.

### A3 — `React.memo` su `WeekRow` / `DayCell`

La griglia annuale `MonteOreGrid.tsx` rende ~52 settimane × 6 giorni ≈ 312
celle. Pre-v1.14.1 ogni toggle slot causava il re-render di tutte le righe
(le callback `onToggle`/`onRequestMove` erano arrow inline → identità cambia
ad ogni render del parent → memo inefficace). Fix:

- `WeekRow` e `DayCell` ora sono `React.memo(...)`.
- Le callback sono memoizzate con `useCallback` in `MonteOreGrid`.

Su un toggle isolato solo la riga interessata si ri-renderizza.

### A4 — Invalidation React Query granulare

7 mutation usavano `qc.invalidateQueries({ queryKey: ['monte-ore', 'me'] })`
che per prefix-matching ri-fetchava proposal + threshold + slots +
amendments + calendar simultaneamente. Ora ogni mutation invalida solo le
chiavi effettivamente impattate:

- `updateMine`, `submit` → solo proposal
- `removeSchedule`, `addSchedule`, `updateSchedule` → proposal + slots
- `regenerateSlots` → slots + proposal (escluso 'slots' via predicate)
- amendment slot (`change_time` / `change_room` / `move_to`) → slots + amendments

Risparmiate 2-4 query API per ogni mutation in stato normale.

### Backward compatibility

100% trasparente:

- L'indice è additivo (`IF NOT EXISTS`); i vecchi indici single-column
  restano in piedi senza danno.
- `bulkCreate` mantiene la stessa semantica del loop (`validate: true` per
  rispettare i validator del modello).
- `React.memo` è un'ottimizzazione interna senza impatto sul rendering
  finale.
- Le invalidation più strette possono solo _non_ ri-fetchare query che
  prima venivano comunque ri-fetchate inutilmente.

### Verifica

- Backend: 1793/1793 ✓
- Frontend: 272/272 ✓ (typecheck strict OK)
- E2E: 20/20 ✓ con `TZ=UTC`

### Note di operatività

Al primo restart post-deploy, log atteso (una sola volta su Postgres):

```
✓ Indice composito monte_ore_slots_proposal_active_locked_idx creato su monte_ore_slots
```

Nessuna azione admin richiesta.

---

EN — short summary

**Performance patch**: composite index on `monte_ore_slots`,
`bulkCreate` for admin schedule import, `React.memo` + `useCallback` on
the year grid (312 cells), and granular React Query invalidation
(7 mutations no longer over-invalidate). 100% transparent — no behaviour
change.

## [1.14.0] — 20 maggio 2026

Minor release **Vincoli giornalieri Monte Ore (Z2/Z3)**: il modulo Monte Ore
applica adesso i vincoli previsti dall'Art. 2 del Regolamento Conservatorio
(es. Delibera C.A. 163/2019 Tchaikovsky di Nocera Terinese) sul singolo
giorno di lezione. Le soglie sono **configurabili dall'admin per anno
accademico**, non hardcoded, perché i regolamenti variano tra istituti e
nel tempo.

### Z2 — Max ore consecutive in un giorno (Art. 2.2)

> _"In nessun caso si possono superare le nove ore giornaliere."_

Nuovo campo `MonteOreSettings.maxHoursPerDay` (FLOAT nullable, range 1-24).
Al submit della proposta, se valorizzato, il backend verifica che la somma
delle ore di TUTTE le schedules con lo stesso `dayOfWeek` non superi il
limite — altrimenti `400 DAILY_HOURS_EXCEEDED` con dettaglio del giorno.

### Z3 — Pausa obbligatoria dopo N ore consecutive (Art. 2.1)

> _"Ove il numero delle ore superi le 7 ore consecutive giornaliere, deve
> essere prevista una pausa di almeno mezz'ora."_

Due nuovi campi accoppiati: `dailyBreakAfterHours` (soglia ore) e
`dailyBreakMinutes` (durata minima della pausa che "spezza" il blocco).
Devono essere entrambi NULL o entrambi valorizzati — incoerenza rifiutata
dal modello con `400 INVALID_SETTINGS`. Al submit, se attivi, il
validatore riordina le schedules per `startTime`, identifica i "blocchi
consecutivi" (gap < `dailyBreakMinutes`) e segnala
`400 BREAK_REQUIRED` se un blocco supera `dailyBreakAfterHours`.

### UI admin — Schermata configurazione anno accademico

Nuova sezione "Vincoli giornalieri (opzionali)" in
`/admin/monte-ore/settings` con 3 input number. Campi vuoti = vincolo
disabilitato. Il pulsante "Salva" si disabilita se l'admin compila solo
uno dei due campi della pausa (warning UX prima del round-trip al server).
Helper text con esempio testuale del Regolamento Tchaikovsky 2019 a titolo
illustrativo.

### UI docente — Warning inline

La pagina docente `/monte-ore` mostra i vincoli giornalieri tra i
"blockers di submit" non appena il pattern li viola. Stesso algoritmo del
backend, replicato in TypeScript (`frontend/src/lib/monteOreDailyValidator.ts`)
per feedback reattivo senza round-trip. L'endpoint
`GET /api/monte-ore/me/threshold` espone le 3 soglie istituzionali sotto
`dailyConstraints` per consentire il rendering client-side.

### Backward compatibility

100% additivo:

- I 3 nuovi campi su `MonteOreSettings` sono aggiunti idempotentemente da
  `runPreSyncMigrations()` al primo boot. Le settings esistenti hanno
  tutti e 3 i campi NULL → vincoli disabilitati → comportamento identico
  a v1.13.1.
- Proposte già `approved` o `generated` non vengono ri-validate.
- L'API admin accetta i nuovi campi opzionalmente: client legacy
  continuano a funzionare.

### Test

- Backend: nuovo `tests/integration/monteOreDailyConstraints.test.js`
  (11 test, unit + integration). Totale backend: 1793/1793 ✓.
- Frontend: nuovo `tests/lib/monteOreDailyValidator.test.ts` (6 test).
  Totale frontend: 272/272 ✓.
- E2E: 20/20 ✓ con `TZ=UTC` (no regressioni — il seed E2E non valorizza
  le nuove soglie quindi i vincoli restano disabilitati).

### Note di operatività

Al primo restart post-deploy i log di boot mostreranno:

```
✓ Colonna monte_ore_settings.maxHoursPerDay aggiunta
✓ Colonna monte_ore_settings.dailyBreakAfterHours aggiunta
✓ Colonna monte_ore_settings.dailyBreakMinutes aggiunta
```

Per attivare i vincoli del Regolamento Tchaikovsky 2019:

1. `/admin/monte-ore/settings` → AA corrente
2. Max ore consecutive in un giorno: `9`
3. Pausa obbligatoria dopo `7` ore consecutive, durata almeno `30` min
4. Salva

---

EN — short summary

**New feature**: configurable daily constraints for the Monte Ore module,
implementing Z2 (max hours per day) and Z3 (mandatory break after N
consecutive hours) from Art. 2 of the Conservatory regulation. Thresholds
live in `MonteOreSettings` per academic year (NULL = disabled,
backward-compatible default). Validation enforced at proposal submit with
specific error codes (`DAILY_HOURS_EXCEEDED`, `BREAK_REQUIRED`,
`INVALID_SETTINGS`). New admin UI section and teacher-side inline
warnings driven by a TypeScript replica of the backend validator.

## [1.13.1] — 20 maggio 2026

Patch release **DB legacy + tooling test**: ripristina la portabilità GDPR
sui DB esistenti prima della v1.13 e chiude diversi gap di test infrastructure
emersi durante l'audit dei test skippati.

### Bug fix — `column "rowHash" does not exist` su /gdpr/export

Sintomo: scaricando il proprio archivio JSON dal profilo utente (GET
`/api/users/me/gdpr/export`) il backend ritornava 500 con errore Postgres
`column "rowHash" does not exist`.

Causa: la migration sequelize-cli `20260519100000-audit-log-hash-chain`
(v1.13.0) aggiungeva `rowHash`/`prevHash` alla tabella `audit_log` per la
hash-chain di integrità, ma `deploy.sh` non esegue `db:cli:migrate` — lo
schema in prod si allinea solo via `sequelize.sync()` in safe mode, che
NON aggiunge colonne a tabelle esistenti. Sui DB già popolati prima della
v1.13 le colonne restavano assenti e ogni `AuditLog.findAll()` esplodeva
(non solo l'export GDPR: tutte le route che leggono l'audit trail).

Fix: la logica idempotente è ora dentro `runPreSyncMigrations()` (gira
ad ogni boot prima di `sync()`). Stesso pattern usato per
`oauth_settings.allowedEmailDomains`, `password_reset_tokens.purpose`,
ecc. Le righe pre-esistenti restano con `rowHash=NULL` (classificate
come "legacy" dalla verifica integrità — comportamento previsto).

### Audit test skippati — categoria A+B chiuse

Tre test riattivati e due `test.fixme` E2E implementati:

- **`<HeatmapGrid />` skip duplicato** in `booking-helpers.test.tsx`
  rimosso: la copertura "dedicata" citata esisteva già in
  `Heatmap.test.tsx` (4 test).
- **`<ConsentGate />` skip → 2 smoke test reali** con `vi.mock` di
  `useAuth` e `useConsentGate` (i 2 hook richiedono provider runtime).
- **`approve + reject pending`** in `bookingsAdminCoverage.test.js`
  riattivato (fix: `Room.floor` era notNull e mancante nel setup).
- **E2E `flow completo approvazione coordinatore`** (monte-ore):
  implementati i §1-7 del workflow originale; il seed E2E è stato esteso
  con `MonteOreSettings` per l'AA corrente, `contractType='titolare'`
  sul docente e `moduleMonteOreEnabled` esplicito.
- **E2E `flusso completo` studente** (login → booking → cancella):
  popolamento diretto dei campi `datetime-local` invece di cliccare la
  cella oraria del calendar; cleanup deterministico via API.

Side effect del refactor seed E2E: pre-popolazione `UserConsent` per i
non-admin (studente/docente/pending) per evitare che il `ConsentGate`
modale intercetti i click negli E2E. Il `waitFor` del legal dialog in
`instrument-loan.spec.ts` è stato ridotto da 5000ms a 500ms (non scatta
più con i consensi pre-popolati).

### Note di operatività

- Al primo restart post-deploy, i log di boot mostrano
  `✓ Colonna audit_log.rowHash aggiunta` + `prevHash` (una sola volta —
  idempotente nei boot successivi).
- Nessuna data migration sulle righe esistenti: il valore NULL è
  semanticamente corretto ("riga pre-migration", esposto come `legacy`
  dalla verifica `/api/admin/audit-log/verify-integrity`).
- Test backend: 1781/1781 ✓ (+2 nuovi su `preSyncMigrations`).
- Test E2E: 20/20 ✓ con `TZ=UTC` (simula l'ambiente CI).

---

EN — short summary

**Bug fix**: `GET /api/users/me/gdpr/export` returned 500 (`column
"rowHash" does not exist`) on Postgres installations upgraded from
pre-v1.13. The audit-log hash-chain columns are now added idempotently
via `runPreSyncMigrations()` at boot, bypassing the unrun sequelize-cli
migration.

**Test infra**: 3 backend/frontend unit tests un-skipped, 2 Playwright
`test.fixme` converted into real specs (monte-ore approval workflow and
student booking flow). Seed E2E extended with `MonteOreSettings`,
contract type and GDPR consents to remove modal interceptions in
headless mode.

## [1.13.0] — 20 maggio 2026

Minor release **Robustezza runtime**: chiude 3 gap residui identificati
nell'audit suggerimenti pre-v1.13. Tutti gli interventi additivi e
backward-compatible.

### Feature A — `unhandledRejection` e `uncaughtException` inviati a Sentry

Pre-v1.13 i process error handler facevano solo `console.error`: bug del
runtime sfuggivano al monitoring esterno. Ora:

- **`backend/server.js`**: `process.on('unhandledRejection')` invia a
  Sentry con `level: 'warning'` + Pino structured log (no exit).
- `process.on('uncaughtException')` invia con `level: 'fatal'` + `flush(2s)`
  prima di `safeShutdown(1)`. In cluster mode PM2 riavvia il worker
  automaticamente.

Effort: ~½g.

### Feature B — Deep restore verification

Il test `backupRoundtrip` verificava già che il dump fosse apribile e
contenesse i record. Aggiunto un nuovo test che, dopo restore in DB
isolato:

- **FK integrity**: zero booking orfane (roomId/userId mancanti), zero
  rooms con buildingId mancante.
- **Hash-chain audit**: `verifyAuditIntegrity()` ritorna `ok: true` e
  `tamperingCount: 0` sul DB ripristinato — la catena resiste a una
  serializzazione tar + estrazione.

Garantisce che il backup non sia solo "presente" ma anche
**semanticamente integro**.

Effort: ~1g.

### Feature C — Mail outbox leader election dinamica

Pre-v1.13 il worker era gated da `NODE_APP_INSTANCE === 0`. Se l'istanza 0
PM2 cadeva, gli altri worker NON prendevano il relay → le email si
fermavano fino al restart manuale.

- **Nuovo modello** `SchedulerLease` (tabella `scheduler_leases`):
  `(name PK, holderId, acquiredAt, renewedAt, leaseUntil, lastReleaseReason)`.
- **Nuova lib** `backend/lib/leaderElection.js`: classe `LeaderLease` con
  `acquire/renew/release`. Atomicità garantita da `UPDATE WHERE holderId=me
OR leaseUntil < now` + UNIQUE(name) sulla INSERT iniziale. Codice
  identico SQLite/Postgres (niente advisory lock, niente Redis).
- **`mailOutboxScheduler.js`**: il `start()` ora avvia un loop
  `leaderAwareTick` che prima rinnova/acquisisce il lease e solo se è
  leader esegue `tick()`. TTL = 3× tick (45s): se il leader cade, dopo
  ~45s un'altra istanza rileva il lease scaduto e prende il relay
  automaticamente.
- **Backward-compat**: in fork mode (singola istanza) il lease è preso e
  rinnovato dalla stessa istanza — overhead ~1 query ogni 45s, non
  percepibile.

Test integration nuovo `leaderElection.test.js` (7 test): acquire iniziale,
contesa, takeover su lease scaduto, renew positivo/negativo, re-acquire
dopo perdita lease.

Effort: ~2g.

### Note di operatività

- La nuova tabella `scheduler_leases` viene creata al primo `sequelize.sync`
  (preSyncMigrations.js la copre via discovery automatica).
- Gli altri scheduler (`reminder`, `backup`, `retention`, `backupVerify`)
  restano sul vecchio `isSchedulerMaster()` per ora. Migrazione a
  `LeaderLease` prevista in v1.14 con stesso pattern.

---

## [1.12.0] — 20 maggio 2026

Minor release **Observability & Quality**: 3 interventi additivi indipendenti.

### Feature A — Slow query logging (osservabilità)

- **`backend/lib/slowQueryRecorder.js`** (nuovo): ring buffer in-memory di
  500 slot con normalizzazione SQL (params → `?`, no PII grezza),
  aggregati per route/model/pattern con p50/p95/p99. Threshold
  configurabile via `SLOW_QUERY_MS` (default 500ms). Snapshot disco
  opzionale via `SLOW_QUERY_SNAPSHOT_PATH`.
- **`backend/middleware/requestContext.js`** (nuovo): `AsyncLocalStorage`
  con `requestId`/`route`/`userId`, propagato all'hook `logging` di
  Sequelize che altrimenti non vede `req`.
- **`backend/config/database.js`**: `benchmark: true` sempre attivo (anche
  in prod, overhead trascurabile). Hook `logging` chiama
  `recorder.record({ sql, durationMs })` per ogni query che supera la soglia.
- **`backend/routes/ops.js`**: 2 endpoint admin-only nuovi
  `GET /api/admin/ops/slow-queries` (con filtri `limit`/`since`/`route`)
  `GET /api/admin/ops/slow-queries/aggregate?by=route|model|pattern`
- **`frontend/src/pages/admin/Ops.tsx`**: card "Slow queries" con tabella
  aggregata per route (p50/p95/max) + lista top 10 recenti, polling 60s.
- **Test**: 16 unit + 5 integration (RBAC, items+stats shape, limit cap,
  aggregate raggruppamento, by invalido).

### Feature B — N+1 audit mirato

Audit dei top endpoint via `slowQueryRecorder`: la maggior parte aveva
già include eager. L'unico hotspot puntuale era in
`backend/services/bookingSuggestions.js`: i 5 candidati chiamavano
`validateBooking` SENZA cache condivisa, generando 5 × ~6 query
identiche su `BookingRule + BookingQuota + BookingRuleException + Room`.

Fix: `createValidationCache()` condiviso tra i candidati, sourceRoom
pre-popolata. Query attese da ~30 a ~10 per `findAlternatives`.

### Feature C — Espansione suite E2E Playwright (4 nuove spec)

- **`e2e/tests/booking-suggestions.spec.ts`** — verifica contratto
  `409 BOOKING_CONFLICT` arricchito con `suggestions[]`; controlla shape
  (reason ∈ enum, roomId/startTime/endTime ISO) e privacy
  (`ownerLabel: null` per studenti).
- **`e2e/tests/2fa-login.spec.ts`** — primo step 2FA: form UI password →
  appare campo `#twofa-code`; verifica API che admin con `twoFaEnabled`
  riceve `needsTwoFa + tempToken`, admin senza 2FA riceve direttamente
  il JWT.
- **`e2e/tests/checkin-qr.spec.ts`** — flusso completo docente:
  `GET /api/bookings/checkin-candidates` → `POST /:id/checkin` con
  `qrToken` corretto → `409 ALREADY_CHECKED_IN` sul re-checkin.
- **`e2e/tests/monte-ore-approval.spec.ts`** — smoke su module gating;
  flow completo in `test.fixme()` documentato (richiede
  `moduleMonteOreEnabled` nel seed).

Seed E2E esteso con `docente@test.local` approvato, `admin2fa@test.local`
con 2FA attiva, Aula 101 con `qrToken` fisso e booking attiva del docente
nella finestra eleggibile per il check-in.

**Suite E2E**: 18 pass + 2 skipped (entrambi `test.fixme` preesistenti).

---

## [1.11.3] — 20 maggio 2026

Patch release operativa: nuovo script **`setup-pgbouncer.sh`** per abilitare
PgBouncer in transaction pooling davanti a Postgres — prerequisito per attivare
il PM2 cluster mode senza saturare `max_connections` del DB.

### Operations

#### `scripts/setup-pgbouncer.sh` (nuovo)

- Installer idempotente: `--dry-run`, `--rollback`, `--no-restart`.
- Configura `/etc/pgbouncer/pgbouncer.ini` in `pool_mode=transaction` con
  `max_client_conn=200`, `default_pool_size=APP_POOL_MAX+5`, timeout calibrati.
- Userlist `/etc/pgbouncer/userlist.txt` con perm `600`; listen solo su
  `127.0.0.1:6432` (nessuna esposizione di rete).
- Aggiorna `pg_hba.conf` per `127.0.0.1/32` md5 e `backend/.env` a `DB_PORT=6432`.
- Verifica prerequisito `pg-tune-4gb.sh` (warn se `max_connections < 40`).
- Riavvio automatico dell'app PM2 (`cadenza-backend --update-env`).
- Backup `.env.bak-pgbouncer` prima delle modifiche.

#### `backend/config/database.js`

- Guard-rail: quando `DB_PORT=6432` o `DB_PGBOUNCER=true`, imposta
  `dialectOptions.prepared_statements=false`. Documentazione esplicita del
  motivo (in transaction pooling ogni transazione può cadere su una
  connessione server diversa).

#### `backend/.env.example`

- Sezione PgBouncer documentata con note di compatibilità (FOR UPDATE SKIP
  LOCKED in `mailOutboxScheduler`, SERIALIZABLE in `withTransaction.js`).

#### `ecosystem.config.js`

- Cluster mode ora elenca `setup-pgbouncer.sh` come step 1 (prima di portare
  `instances` a `'max'` ed `exec_mode` a `'cluster'`). Spiega aritmeticamente
  perché serve: N istanze × pool 20 saturano `max_connections=50`.

### Fix bug critico nello script

- Sostituito `PGB_CONFIG_CONTENT=$(cat <<EOC ... EOC)` con scrittura via
  `mktemp` + `mv`. Causa: gli apostrofi italiani nei commenti dentro
  l'heredoc (`l'applicazione`, `dell'app`, `'cadenza'`) sono interpretati come
  shell-quote quando l'heredoc è dentro una command substitution — `bash -n`
  falliva prima dell'esecuzione, lo script originale **non sarebbe mai partito**.

### Note di compatibilità

Pattern incompatibili con `pool_mode=transaction` verificati e assenti dal
codebase: nessun `SET SESSION`, nessun `LISTEN/NOTIFY`, nessun
`pg_advisory_lock`. `FOR UPDATE SKIP LOCKED` (mailOutbox) e isolation level
`SERIALIZABLE` (validator booking) restano compatibili perché applicati
dentro transazioni.

---

## [1.11.2] — 20 maggio 2026

Patch release additiva: **slot alternativi su conflitto** (§2.11). Il
`409 BOOKING_CONFLICT` non è più un dead-end: il backend propone fino a 5
alternative ordinate per vicinanza all'intent originale, e il frontend le
presenta come chip cliccabili che pre-compilano il form. La risposta legacy
resta invariata (`error`, `code: 'BOOKING_CONFLICT'`): `suggestions` e
`conflictsWith` sono campi additivi — client legacy continuano a funzionare.

### Backend

#### Servizio `services/bookingSuggestions.js` (nuovo)

- 3 strategie deterministiche (A* shift stessa aula, B* aula simile stesso
  building/orario, C* stessa aula +1/+2 giorni) con cap totale 5, mix
  garantito (max 3 A* per lasciare spazio a B*/C*).
- Filtri: overlap check, `isBookable=true`, ruoli/corsi permessi, quote,
  fascia oraria della `BookingRule` — riusa `validateBooking` per non
  duplicare le regole.
- Hard timeout 200 ms in `findAlternativesWithTimeout`: se scade, la
  response 409 è inviata senza `suggestions` (fail-soft) e si logga.

#### Route `routes/bookings.js`

- `POST /api/bookings` arricchisce la response 409 (e 400 `BOOKING_CONFLICT`)
  con `suggestions[]` e `conflictsWith: { bookingId, ownerLabel }`.
- Privacy: `ownerLabel` valorizzato solo per docenti/admin; per gli studenti
  è `null` (nessun leak del proprietario della booking conflittuale).
- Gestito anche `SequelizeExclusionConstraintError` direttamente nel route
  (status 409 `BOOKING_CONFLICT`) per allineare il payload arricchito.

### Frontend

#### Componente `BookingSuggestionsPanel.tsx` (nuovo)

- Pannello accessibile (`role="list"`, `aria-label` per ogni chip, focus
  ring) con icona per ogni `reason` (orologio, edificio, calendario).
- Standalone, riusabile (utile per la futura §2.12 bulk-booking docenti).

#### `BookingFormDialog.tsx`

- Su `BOOKING_CONFLICT`: se il backend invia `suggestions[]`, il pannello
  appare INLINE sopra il form; il popup waitlist resta come fallback per
  il caso `suggestions: []`.
- `applySuggestion()` pre-compila `roomId`/`startTime`/`endTime` mantenendo
  `type` e `purpose`, e mostra toast info "Slot aggiornato, conferma per
  prenotare".

### i18n

- Nuovo namespace `booking.suggestions.*` con 14 chiavi tradotte in IT, EN,
  ES, DE, FR (titolo, sottotitolo, banner privacy, label per ogni `reason`
  code, messaggio "nessuna alternativa").

### Test

- `backend/tests/integration/bookingSuggestions.test.js` (14 test) — copre
  A*/B*/C\*, permessi, quote, finestre orarie, cap 5, privacy, backward-compat.
- `frontend/tests/components/BookingSuggestionsPanel.test.tsx` (6 test) —
  rendering, onPick, banner conflict owner, disabled, aria-label.

---

## [1.11.0] — 19 maggio 2026

Minor release di **hardening sicurezza, performance e qualità test**.
Origin dei lavori: analisi tecnica del documento `migliorie.md`, dopo aver
ricalibrato le proposte rispetto a ciò che era effettivamente assente nel
codebase (molte raccomandazioni si sono rivelate già implementate). Le
modifiche non sono breaking: i client esistenti continuano a funzionare
senza cambi.

### Sicurezza

#### originGuard middleware (CSRF-equivalent per modello Bearer)

- **`backend/middleware/originGuard.js`** (nuovo): controllo `Origin/Referer`
  su tutte le richieste mutanti (`POST/PUT/PATCH/DELETE`) verso `/api/*`.
  Whitelist: `FRONTEND_URL` + same-origin (+ `localhost:*` in dev).
  Defense-in-depth complementare a CORS — copre anche le "simple request"
  (`form-urlencoded`/`text/plain`) che il browser invia senza preflight.
- Bypassato in `NODE_ENV=test` (supertest non invia Origin) e sui webhook
  server-to-server (`/api/messaging/`, `/api/csp-report`).
- Risponde `403 ORIGIN_FORBIDDEN` con log strutturato per audit/SOC.
- Rationale per la scelta vs CSRF token classico: Cadenza usa JWT in
  `localStorage` + `Authorization: Bearer`, NON cookie di sessione. Un
  CSRF token via `csurf` con cookie non aggiunge sicurezza (l'attaccante
  cross-origin non può comunque leggere il Bearer) e introdurrebbe un
  cookie nuovo a scopo difensivo — controproducente.
- **14 unit test** che coprono safe methods, origin allowed/blocked,
  fallback su Referer, esenzioni di percorso, typosquatting,
  comportamento dev vs production.

#### Hash-chain di integrità su `audit_log` (tamper-evidence PA)

- **`backend/migrations/20260519100000-audit-log-hash-chain.js`**: aggiunge
  colonne `rowHash` e `prevHash` (`STRING(64)`, nullable per backward-compat
  con righe pre-migration).
- **`backend/models/AuditLog.js`**: hook `beforeCreate` calcola
  `rowHash = SHA-256(canonical(record) + '|' + prevHash della riga precedente)`.
  `canonicalString` usa ordering-stable JSON: l'hash non dipende
  dall'ordine delle chiavi nel payload.
- **`backend/services/auditIntegrity.js`**: `verifyAuditIntegrity()`
  ricalcola l'intera catena e categorizza issue (`legacy`,
  `hash_mismatch`, `chain_gap`). Cap `?limit=N` per spot-check rapidi.
- **`GET /api/admin/audit-log/verify-integrity`** (admin-only): endpoint
  per richiedere la verifica on-demand. Risponde
  `{ ok, scanned, tamperingCount, issues }`.
- Compatibilità: SQLite + Postgres. No trigger SQL (logica in JS).
- Test-only helper `flushPendingAuditWrites()`: il nuovo hook aggiunge una
  `findOne`, quindi la write audit non è più ~istantanea su SQLite. I 3
  test pre-esistenti del middleware sono stati aggiornati per awaitare il
  flush invece di assumere sync.

### Performance

#### Pagination su `GET /api/loans` (admin)

- **`backend/routes/instrumentLoans.js`**: il listing admin usava `findAll`
  senza limit — su un istituto con migliaia di prestiti storici il payload
  cresceva linearmente e drenava memoria del processo Node.
- Passa a `findAndCountAll` + `lib/pagination`, esponendo header
  `X-Total-Count` / `X-Limit` / `X-Offset`. Clamp lato server:
  `MAX_LIMIT=500` (anti-DoS via `?limit=999999`).
- Helper `loanAdminIncludes()` colocato col route: deduplica la lista
  `include` (instrument + user + approver) condivisa da 4 handler.
- **Backward-compatible**: i client che non passano `limit`/`offset`
  ricevono i primi 100 (default), come se fosse sempre stato così.

### Operations

#### `/api/ready` esteso con check multi-componente

- Prima `/api/ready` testava solo il DB (`SELECT 1`). Aggiunti:
  - **smtp** (`WARNING`): `transporter.verify()` se SMTP configurato.
    Un SMTP down NON blocca la readiness (`mail_outbox` fa retry), ma
    `checks.smtp.ok=false` viene esposto per i dashboard esterni.
  - **disk** (`WARNING/CRITICAL`): `statfsSync` su `uploads/`. ≥90% =
    warning, ≥95% = critico (503).
- Schema response uniforme `{ status, checks: { database, smtp, disk }, timestamp }`
  sia su 200 sia su 503: monitor esterni (UptimeRobot/Healthchecks) possono
  differenziare warning da critico senza parser custom.

### Testing

#### +5 spec Playwright E2E

In `e2e/tests/`, copertura di scenari critici prima senza test E2E:

- **`rbac-denial.spec.ts`**: uno studente riceve `403` su 5 rotte admin
  core (canary contro un `requireRole` dimenticato su nuove rotte).
- **`booking-cancel.spec.ts`**: owner cancella la propria prenotazione,
  `status` diventa `cancelled` e l'item sparisce dagli attivi.
- **`gdpr-export.spec.ts`**: art. 20 — il payload contiene
  profile/bookings/instrumentLoans/consents/auditTrail con i dati del
  richiedente.
- **`pending-user.spec.ts`**: docente appena registrato (`status=pending`)
  può loggarsi ma riceve `403 ACCOUNT_PENDING` su `POST /api/bookings` e
  `POST /api/loans`. Usa un utente fresco via `/register` per non
  dipendere dall'ordine di esecuzione vs `admin-approve.spec`.
- **`loans-pagination.spec.ts`**: chiude il loop con il refactor di
  `/api/loans` di questa release — verifica header
  `X-Total-Count`/`X-Limit`/`X-Offset` e clamp `MAX_LIMIT=500` lato server.

### Compatibilità & migrazione

- **Migration richiesta**: `20260519100000-audit-log-hash-chain.js`. Su DB
  esistenti, le righe pre-migration restano con `rowHash=NULL` (segnalate
  come `legacy` dalla verify, ma non rompono la catena per quelle nuove).
- Nessun cambio di contratto rotto: `/api/loans` ora pagina ma il default
  (100 record, ordinati come prima) mantiene il comportamento storico per
  client non aggiornati.

### Quality gates

- 1730 test backend (era 1721 a v1.10.6, +9 nuovi):
  - 14 unit test `originGuard`
  - 2 integration `instrumentLoans` pagination
  - 6 integration `auditIntegrity` (hash-chain)
  - 1 integration esteso su `/api/ready`
  - 3 test pre-esistenti audit aggiornati per `flushPendingAuditWrites`
- 12 E2E Playwright pass (era 7), 1 skip pre-esistente
- Lint: 0 errors, 0 warnings (backend)

---

## [1.10.6] — 16 maggio 2026

Patch release di **Developer Experience**: introduce ESLint sul
backend (prima coperto solo da prettier) e lo integra in CI +
lint-staged. Primo punto della roadmap "Fondamenta DX" derivata
dall'analisi strategica (`docs/analisi.md`). Nessun cambio
funzionale, nessuna migration: solo qualità del codice e
prevenzione di regressioni future.

### Tooling

#### ESLint backend (nuovo)

- **`backend/eslint.config.js`** (nuovo): flat config ESLint 10+
  basata su `@eslint/js` recommended + `eslint-plugin-n` (best
  practice Node.js) + `eslint-plugin-security` (pattern insicuri tipo
  eval, child_process, ReDoS, ecc.). Override mirati per `tests/**`
  (mock objects, fetch in Node 18+) e `scripts/**` (process.exit
  legittimo, hashbang documentale).
- **`backend/package.json`**: aggiunti script `lint` + `lint:fix` e
  dev-deps `eslint@^10`, `@eslint/js`, `eslint-plugin-n`,
  `eslint-plugin-security`, `globals`.
- **Root `package.json`**: `lint:backend` ora chiama lint reale (era
  un echo placeholder), `lint` raggruppa BE + FE, `lint-staged`
  estende `lint:fix` a tutti i file `backend/**/*.js` modificati →
  ogni commit toccante il backend passa per ESLint.
- **`.github/workflows/ci.yml`**: step ESLint nel job backend
  (`matrix.tz == 'Europe/Rome'`, l'analisi statica non dipende dal
  fuso). Lint precede i test, fallisce CI su qualsiasi errore.

### Bug fix scoperti dal primo lint

Per arrivare a baseline pulita (0 errors, 0 warnings) ho dovuto
correggere bug veri segnalati dal lint:

- **5× `no-dupe-keys`** in `tests/factories.js`: il pattern "set →
  spread → re-set" lasciava il primo set come dead code (sovrascritto
  dallo spread, poi ri-sovrascritto). Risistemato: chiave canonical
  SOLO dopo lo spread, con commento esplicativo sul perché.
- **6× `no-useless-assignment`** in `passport.js`, `appIcons.js`,
  `integrations.js`, `monteOreCalendarService.js`, `analytics.js`,
  `seeders/initial.js`: assegnazioni `let x = null;` immediatamente
  sovrascritte → declared without init. Rimosse anche `y += ...` come
  ultima riga di funzione (valore mai usato).
- **2× `no-irregular-whitespace`** in `routes/courses.js` e
  `tests/integration/analytics.test.js`: BOM letterale (U+FEFF)
  dentro regex → sostituito con escape `﻿`.
- **1× `no-control-regex`** in `scripts/build-manual-html.js`: `\x01`
  delimitatore intenzionale per restore di inline-code in markdown →
  preservato con `eslint-disable-next-line` motivato.
- **2× `no-empty`** in `diag-counts.js`: `catch {}` vuoti → aggiunto
  commento "best-effort" come body.
- **~13 import morti** rimossi in `routes/bookings.js` (ics),
  `routes/instruments.js` (3 import), `routes/integrations.js`
  (Institute), `routes/waitlist.js` (dayjs),
  `services/emailService.js` (baseStyles + 15 righe CSS legacy),
  `services/instrumentImporter.js` (Op),
  `services/messaging/index.js` (ChatSession), e altri.
- **`catch (err)` non usati** → `catch (_err)` per allinearsi alla
  convenzione `caughtErrorsIgnorePattern: '^_'`.
- **2 inline-disable su regola TS inesistente**
  (`@typescript-eslint/no-unused-vars` nei test JS backend) →
  corretti in `no-unused-vars`.
- **`preserve-caught-error` × 4** in `backupRestore.js`,
  `excelExporter.js`, `telegramSetup.js`: aggiunto `{ cause: err }`
  alle re-throw nei catch (chain di errori ora preservata, debug più
  ricco).
- **`ipaddr.js`**: era transitive di express ma richiesta direttamente
  da `lib/network.js` → promossa a direct dep (`^2.4.0`) per non
  rompere se express un giorno la droppa.

### Triage warning

Dopo audit caso-per-caso dei 136 warning del primo passaggio, 4
regole sono state disabilitate con motivazione esplicita in
`eslint.config.js` perché producevano solo rumore senza segnale:

| Regola                                    | Warning | Motivo                                                                                                                                                                                                                       |
| :---------------------------------------- | ------: | :--------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `n/no-process-exit`                       |      21 | Idiomatico Node in boot/CLI (validateConfig + script).                                                                                                                                                                       |
| `n/no-unsupported-features/node-builtins` |      18 | `engines.node` larga per compat CI/dev; produzione pinned via PM2/nvm supporta tutti i builtins usati (`fetch`, `fs.cpSync`, ecc.).                                                                                          |
| `security/detect-non-literal-fs-filename` |      68 | Tutti i path nel backend sono costruiti internamente; nessun input utente raggiunge `fs.*` direttamente.                                                                                                                     |
| `security/detect-unsafe-regex`            |      22 | Detector ReDoS sovra-aggressivo sui pattern URL con gruppi opzionali. Audit: tutte le 22 occorrenze sono regex `^`-anchored con character class esplicite e quantifier bounded — nessun catastrophic backtracking possibile. |

Le regole davvero utili (`detect-non-literal-regexp`, `detect-eval-*`,
`detect-child-process`, `detect-bidi-characters`,
`preserve-caught-error`, ecc.) restano attive: CI fa fallire il job
backend su qualsiasi nuovo warning.

### Risultato

- `npm run lint:backend` → **0 errors, 0 warnings**.
- Tutti i **1706 test backend** continuano a passare.
- Lint-staged runna ESLint solo sui file modificati al commit (fast).
- CI lint step prima dei test: niente test su codice con errori
  statici.

### Aggiornamenti pacchetti

- `backend/package.json`: `engines.node` invariato (>=18) ma
  `eslint`, `@eslint/js`, `eslint-plugin-n`, `eslint-plugin-security`,
  `globals` aggiunti come dev-deps; `ipaddr.js` come direct dep.

### English version

DX patch release: introduces ESLint to the backend (previously only
prettier), wired into CI and lint-staged. First item of the
"Fundamentals DX" roadmap from the strategic analysis. No functional
changes, no migrations: pure code quality and regression prevention.

#### ESLint backend (new)

- **`backend/eslint.config.js`**: flat config based on `@eslint/js`
  recommended + `eslint-plugin-n` (Node best practices) +
  `eslint-plugin-security` (insecure patterns). Targeted overrides
  for `tests/**` and `scripts/**`.
- **CI**: ESLint step in the backend job, runs before tests; failure
  blocks merges.
- **lint-staged**: `lint:fix` on every `backend/**/*.js` touched on
  commit.

#### Bug fixes uncovered by the first lint

5 `no-dupe-keys` in `tests/factories.js` (dead code from a "set →
spread → re-set" pattern), 6 `no-useless-assignment` in routes and
services, 2 `no-irregular-whitespace` (literal U+FEFF in regex), 13
dead imports cleaned, 4 `preserve-caught-error` fixed by adding
`{ cause: err }` to re-throws, and `ipaddr.js` promoted from
transitive to direct dependency.

#### Warning triage

After case-by-case audit, 4 noisy rules disabled with documented
rationale: `n/no-process-exit` (Node idiom), `n/no-unsupported-
features/node-builtins` (engines field doesn't reflect production
pinned Node), `security/detect-non-literal-fs-filename` (all paths
internally constructed, no user input), `security/detect-unsafe-regex`
(false positives on bounded URL patterns).

#### Result

Backend baseline: 0 errors, 0 warnings. All 1706 backend tests pass.
CI now blocks any new lint error.

## [1.10.5] — 15 maggio 2026

Patch release di bugfix esclusivamente sulla **UI mobile** (iOS PWA
standalone). Nessun cambio backend, nessuna migration. Le correzioni
nascono dalle sessioni di test sul portale del Conservatorio "Nino
Rota" e indirizzano problemi di layout, safe-area iOS e UX toccati
durante l'uso quotidiano da smartphone.

### Bug fix

#### PWA manifest — striscia "bianca" sotto il home indicator iOS

- **`frontend/public/manifest.webmanifest`**: `background_color` da
  `#fcefd6` (crema chiaro) a `#f6f7f9` (= `bg-background` light mode).
  Su iOS PWA standalone con `viewport-fit=cover`, quel valore è ciò
  che iOS dipinge nella safe-area del home indicator quando il
  contenuto della pagina non la copre. Era il vero responsabile della
  striscia "fuori schema" visibile in basso sul login.
- **Nota deploy**: per applicare il nuovo manifest occorre **rimuovere
  e re-installare la PWA dalla home screen iOS** (iOS legge il
  manifest solo al momento dell'install, force-quit non basta).

#### AppLayout — padding orizzontale azzerato da safe-pl/safe-pr

- **`frontend/src/components/layout/AppLayout.tsx`**: rimosse le
  utility `safe-pl` e `safe-pr` da `<header>` e `<main>`. Settavano
  `padding-left/right: env(safe-area-inset-*)` che su iPhone in
  portrait vale 0px e nella cascata CSS vinceva sul `px-5` voluto,
  azzerando di fatto il padding orizzontale → contenuto attaccato ai
  bordi schermo. Allineato anche il breakpoint `sm` (prima `px-4`,
  meno del mobile — regressione).
- Trade-off accettato: iPhone in landscape con notch laterale può
  avere contenuto leggermente sotto il notch (caso d'uso minoritario
  per il portale Conservatorio, prevalentemente portrait).

#### AuthLayout — brand istituto centrato + sotto i pulsanti, "Cadenza" più bold

- **`frontend/src/components/layout/AuthLayout.tsx`**: il blocco logo
  - nome dell'istituto su mobile è ora **dopo i pulsanti** "Accedi con
    email" / "Registrati" (nel flusso del motion.div), invece che in
    alto. Logo SOPRA il nome, entrambi centrati, sfondo trasparente
    (rimosso il container `bg-primary` che alterava i colori originali
    del logo dell'istituto).
- **`frontend/src/pages/auth/Login.tsx`**: wordmark "Cadenza" da
  `font-semibold` (600) a `font-black` (900) — peso visivamente più
  marcato in apertura. Inter è caricato fino al weight 900 in
  `index.html`.

#### Booking — date input non sfora più la Card su iOS Safari

- **`frontend/src/pages/Booking.tsx`**: aggiunto `overflow-hidden`
  sulla Card dei filtri e `min-w-0` su tutti i wrapper dei campi
  (Aula, Data, pulsanti freccia). Su iOS Safari `<input type="date">`
  ha una min-width intrinseca basata sul valore + icona calendario
  che su schermi stretti eccedeva la cella del grid → il riquadro
  data sforava il bordo della Card visibile sotto. `min-w-0` permette
  al box di stringersi entro i confini.

#### MyBookings — tab "Tutte" rimossa, fitting su mobile

- **`frontend/src/pages/MyBookings.tsx`**: rimossa la 4ª tab "Tutte"
  da `<TabsList>` e dai gruppi calcolati in `useMemo`. Le tre tab
  rimanenti (Prossime / Passate / Cancellate) coprono i casi d'uso
  effettivi senza overflow orizzontale del tab bar su mobile. La
  `TabsList` usa `grid grid-cols-3 w-full` su mobile e `inline-flex
w-auto` su sm+ per occupare la riga in modo equilibrato.

### Misc

- Versioni allineate: `package.json`, `backend/package.json`,
  `frontend/package.json` → `1.10.5`.

## [1.10.0] — 15 maggio 2026

Versione "High Availability — Livello 1 + 2": rende il backend
cluster-safe via PM2 (parallelismo HTTP + zero-downtime reload),
introduce off-site backup sync e PITR via WAL archiving, entrambi
appoggiati a rclone come fa già l'export Excel. **Nessun breaking
change**: in fork mode il backend gira esattamente come prima.

### Nuove feature

#### PM2 cluster mode + scheduler lock (§2.4 parziale)

- **Nuovo `backend/lib/clusterRole.js`**: helper `isSchedulerMaster()`
  che ritorna `true` quando `NODE_APP_INSTANCE === '0'` (cluster mode)
  o quando la env var non e' settata (fork mode / dev / test). Solo
  l'istanza master avvia gli scheduler.
- **Tutti i 6 scheduler** (`reminder`, `retention`, `mailOutbox`,
  `backup`, `backupVerify`, `excelExport`) ora chiamano
  `isSchedulerMaster()` in `start()`: se false, log + skip silenzioso.
  Le istanze non-master servono solo richieste HTTP.
- **Nuovo `ecosystem.config.js`** alla root del repo. Default `fork`
  con `instances: 1` (zero impatto sui deploy esistenti). Per attivare
  cluster mode: `instances: 'max'` + `exec_mode: 'cluster'` + restart
  PM2 da `pm2 start ecosystem.config.js`.
- **Override**: `SCHEDULER_FORCE_ALL_INSTANCES=1` forza tutte le
  istanze a runnare gli scheduler (debug / rollback).

#### Off-site backup sync via rclone (§2.13)

- **Nuovo `scripts/setup-rclone-backups.sh`**: cron giornaliero che
  copia la cartella backup locale su un remote rclone (OneDrive
  Personal/Business, Dropbox, Google Drive, S3, Hetzner Storage Box,
  Backblaze B2, …). Cleanup mensile con retention configurabile
  (default 90gg).
- **Pattern identico** a `setup-rclone-sync.sh` (Excel export): zero
  codice Cadenza, separazione pulita app/ops.
- **Multi-cloud agnostico**: cambia backend cambiando una riga rclone
  config, niente OAuth da rifare lato app, niente secret nel repo.
- **Scheduling consigliato**: 04:00 locali (dopo backup nightly delle
  02:30 e verify weekly delle 03:00 della v1.9.0).

#### PITR via WAL archiving (§2.14)

- **Nuovo `scripts/setup-wal-archiving.sh`**: configura Postgres
  `wal_level=replica` + `archive_mode=on` + `archive_command` che
  pusha ogni segmento WAL allo stesso remote rclone dei backup full
  (es. `cadenza-cloud:Cadenza/wal`). Combinato con §2.13 permette
  restore granulare al secondo invece che solo alla mezzanotte.
- **Procedura restore**: base = backup full vicino al target, poi
  apply dei WAL fino a `recovery_target_time`. Tool consigliati per
  setup mature: pgBackRest, Barman.

### Pulizia tecnica · sincronizzazione roadmap

- **`develop.md`**: §2.13, §2.14 marcate ✅ done in questa release.
  §2.4 marcata "partial" (PM2 cluster lock fatto, PgBouncer aperto).
  Tabella priorità rinumerata in §2.16 (era §2.13).
- **Tests**: 1721 passing (incluso 12 schedulers + 5 ops). I check
  cluster sono additivi: non interferiscono con la test suite.
- **Backward compat**: `ecosystem.config.js` ha `instances: 1` + fork
  mode di default. Per attivare cluster mode serve un'azione esplicita
  sulla VPS (vedi sotto).

### English version

Release "High Availability — Level 1 + 2": makes the backend
cluster-safe via PM2 (HTTP parallelism + zero-downtime reload),
introduces off-site backup sync and PITR via WAL archiving, both
leveraging rclone as the existing Excel export does. **No breaking
changes**: in fork mode the backend behaves exactly as before.

#### PM2 cluster mode + scheduler lock (§2.4 partial)

- **New `backend/lib/clusterRole.js`**: `isSchedulerMaster()` helper
  returning `true` when `NODE_APP_INSTANCE === '0'` (cluster mode)
  or when the env var is unset (fork mode / dev / test). Only the
  master instance starts the schedulers.
- **All 6 schedulers** (`reminder`, `retention`, `mailOutbox`,
  `backup`, `backupVerify`, `excelExport`) now call
  `isSchedulerMaster()` in `start()`: if false, log + silent skip.
  Non-master instances only serve HTTP traffic.
- **New `ecosystem.config.js`** at the repo root. Default `fork`
  with `instances: 1` (zero impact on existing deploys). To enable
  cluster mode: `instances: 'max'` + `exec_mode: 'cluster'` + PM2
  restart from `pm2 start ecosystem.config.js`.
- **Override**: `SCHEDULER_FORCE_ALL_INSTANCES=1` forces all
  instances to run the schedulers (debug / rollback).

#### Off-site backup sync via rclone (§2.13)

- **New `scripts/setup-rclone-backups.sh`**: daily cron copying the
  local backup folder to an rclone remote (OneDrive Personal/Business,
  Dropbox, Google Drive, S3, Hetzner Storage Box, Backblaze B2, …).
  Monthly cleanup with configurable retention (default 90 days).
- **Same pattern** as `setup-rclone-sync.sh` (Excel export): zero
  Cadenza code, clean app/ops separation.
- **Multi-cloud agnostic**: switch backend by changing one rclone
  config line — no OAuth to redo app-side, no secrets in the repo.
- **Recommended scheduling**: 04:00 local (after 02:30 nightly
  backup and 03:00 weekly verify from v1.9.0).

#### PITR via WAL archiving (§2.14)

- **New `scripts/setup-wal-archiving.sh`**: configures Postgres
  `wal_level=replica` + `archive_mode=on` + `archive_command` that
  pushes each WAL segment to the same rclone remote as the full
  backups (e.g., `cadenza-cloud:Cadenza/wal`). Combined with §2.13
  enables second-level granular restore instead of just midnight
  snapshots.
- **Restore procedure**: base = full backup near target, then apply
  WALs up to `recovery_target_time`. Recommended tools for mature
  setups: pgBackRest, Barman.

#### Technical cleanup · roadmap sync

- **`develop.md`**: §2.13, §2.14 marked ✅ done in this release.
  §2.4 marked "partial" (PM2 cluster lock done, PgBouncer open).
  Priority table renumbered as §2.16 (was §2.13).
- **Tests**: 1721 passing (including 12 schedulers + 5 ops). Cluster
  checks are additive: they don't interfere with the test suite.
- **Backward compat**: `ecosystem.config.js` ships with `instances: 1`
  and fork mode by default. Enabling cluster mode requires an explicit
  VPS action (see below).

## [1.9.0] — 15 maggio 2026

Versione "backup integrity & doc sync": aggiunge una verifica automatica
weekly dell'ultimo backup (catch precoce di file corrotti / dump
incompleti / schema drift), espone lo stato in `/admin/ops`, e
sincronizza `develop.md` con la realtà del codebase (§2.10 PWA era già
live, §2.6 e §2.8 ora marcate done). Nessun breaking change.

### Nuove feature

#### Backup verification automatica (§2.8)

- **Nuovo `backupVerifyScheduler.js`** che esegue weekly (default
  domenica 03:00 Europe/Rome) una verifica "shallow ma sostanziale"
  dell'ultimo backup. Approccio senza scratch DB / `CREATEDB` per
  ridurre footprint e privilegi richiesti.
- **Verifiche eseguite**:
  1. File backup recente esiste, età ≤ `BACKUP_VERIFY_MAX_AGE_HOURS` (default 36h)
  2. Tarball strutturalmente safe (no symlinks / path-traversal — riusa
     `validateTarball` di `backupRestore.js`, ora esportata)
  3. `manifest.json` parseabile + campo `contents` contiene "db"
  4. `database.sql` size ≥ `BACKUP_VERIFY_MIN_SQL_BYTES` (default 1024)
  5. Dump contiene `CREATE TABLE` per `Users`, `Bookings`, `Rooms`, `Buildings`
  6. Dump ha sezione dati (COPY o INSERT INTO)
  7. Numero `CREATE TABLE` nel dump entro ±2 vs `information_schema.tables`
     di prod
- **Alert email** (kind=security, priority=0) solo se almeno una
  verifica fallisce, con idempotency per giorno+reason (no spam).
  Silent-on-success.
- **Widget `/admin/ops`**: nuova sezione "Verifica integrità" sotto il
  widget Backup con esito ultima verifica (OK/FAIL + reason) e
  prossimo tick atteso.
- **Configurazione env-only** (no UI per ora): `BACKUP_VERIFY_ENABLED`,
  `BACKUP_VERIFY_DAY` (0=domenica), `BACKUP_VERIFY_HOUR`,
  `BACKUP_VERIFY_MINUTE`, `BACKUP_VERIFY_MAX_AGE_HOURS`,
  `BACKUP_VERIFY_MIN_SQL_BYTES`, `BACKUP_VERIFY_TABLE_TOLERANCE`.
- **Failure mode catturati**: backup mancante/vecchio, file corrotto,
  gzip/tar truncato, dump senza tabelle critiche, dump senza dati,
  schema disallineato. **Non catturati**: errori SQL logici nel dump
  (richiederebbero deep restore — futura estensione se serve).

### Pulizia tecnica · sincronizzazione roadmap

- **`develop.md`** allineato allo stato reale:
  - §2.6 Dashboard ops marcata ✅ done (era in v1.7.0)
  - §2.10 PWA installable + offline shell marcata ✅ done (era
    pre-1.8.0: `vite-plugin-pwa` + Workbox + manifest + install
    prompt già configurati ma non riconosciuti nel doc)
  - §2.8 marcata ✅ done in questa release
  - Tabella priorità complessiva rinumerata, ora 3 nuovi candidati 🎯
    in evidenza (§2.9 GDPR export, §2.11 Slot alternativi)
- **Test `ops.test.js`** aggiornato: ora attende 6 scheduler invece di 5.
- **`backupRestore.js`**: `validateTarball` esportata per riuso da
  `backupVerifyScheduler` (era interna).

### English version

Release "backup integrity & doc sync": adds a weekly automated check of
the latest backup (early catch of corrupted files / incomplete dumps /
schema drift), surfaces the status in `/admin/ops`, and synchronises
`develop.md` with the actual codebase state (§2.10 PWA was already
live, §2.6 and §2.8 now marked done). No breaking changes.

#### Automated backup verification (§2.8)

- **New `backupVerifyScheduler.js`** that runs weekly (default Sunday
  03:00 Europe/Rome) a "shallow but substantial" verification of the
  latest backup. No scratch DB / `CREATEDB` privilege required.
- **Checks performed**:
  1. Recent backup file exists, age ≤ `BACKUP_VERIFY_MAX_AGE_HOURS` (default 36h)
  2. Tarball structurally safe (no symlinks / path traversal — reuses
     `validateTarball` from `backupRestore.js`, now exported)
  3. `manifest.json` parseable + `contents` field includes "db"
  4. `database.sql` size ≥ `BACKUP_VERIFY_MIN_SQL_BYTES` (default 1024)
  5. Dump contains `CREATE TABLE` for `Users`, `Bookings`, `Rooms`, `Buildings`
  6. Dump has a data section (COPY or INSERT INTO)
  7. `CREATE TABLE` count in dump within ±2 vs `information_schema.tables`
     in prod
- **Alert email** (kind=security, priority=0) only when at least one
  check fails, with idempotency per day+reason (no spam).
  Silent-on-success.
- **`/admin/ops` widget**: new "Integrity check" subsection in the
  Backup widget showing the last check outcome (OK/FAIL + reason) and
  next scheduled tick.
- **Env-only configuration** (no UI yet): `BACKUP_VERIFY_ENABLED`,
  `BACKUP_VERIFY_DAY` (0=Sunday), `BACKUP_VERIFY_HOUR`,
  `BACKUP_VERIFY_MINUTE`, `BACKUP_VERIFY_MAX_AGE_HOURS`,
  `BACKUP_VERIFY_MIN_SQL_BYTES`, `BACKUP_VERIFY_TABLE_TOLERANCE`.
- **Failure modes caught**: missing/stale backup, corrupted file,
  truncated gzip/tar, dump without critical tables, dump without data,
  schema drift. **Not caught**: logical SQL errors in the dump
  (would require deep restore — future extension if needed).

#### Technical cleanup · roadmap sync

- **`develop.md`** aligned with actual state:
  - §2.6 Dashboard ops marked ✅ done (was in v1.7.0)
  - §2.10 PWA installable + offline shell marked ✅ done (was
    pre-1.8.0: `vite-plugin-pwa` + Workbox + manifest + install
    prompt already configured but not recognised in the doc)
  - §2.8 marked ✅ done in this release
  - Priority table renumbered, now 3 new 🎯 candidates highlighted
    (§2.9 GDPR export, §2.11 Alternative slots suggested)
- **`ops.test.js`** updated: now expects 6 schedulers instead of 5.
- **`backupRestore.js`**: `validateTarball` exported for reuse from
  `backupVerifyScheduler` (was internal).

## [1.8.0] — 15 maggio 2026

Versione "smartphone UX overhaul": ripensa l'esperienza mobile delle
quattro pagine cliente (Dashboard, Prenota, Le mie prenotazioni,
Profilo), con focus sul calendario aule del giorno reso navigabile da
telefono e su una compressione globale delle UI primitives. Nessun
breaking change: il desktop (>= 1024px) resta identico alla v1.7.0.

### Nuove feature

#### Dashboard mobile-first

- **Hero mobile compatto** che sostituisce il grosso H1 "Pronti per
  studiare oggi?": una riga "saluto + giorno" + bottone "Nuova
  prenotazione" piccolo. Risparmia ~80px verticali su iPhone.
- **Card "Prossima sessione"** prominente sopra le KPI: relativo
  tempo ("tra 5 ore") + giorno · orario · aula, l'info più
  actionable in primo piano.
- **KPI grid 2×2** invece di 4 card stacked: dimezza lo scroll.
  Card più dense (padding ridotto, icon h-8, value text-xl).
- **Nuova sezione "Aule e prenotazioni"** mobile-only con disclosure
  a 2 livelli (`<details>` HTML nativi, zero stato, zero
  dipendenze):
  - **Livello 1 (edificio)**: icona, nome, conteggio aule + badge
    "Tutte libere" (verde) o "N prenot." (totale aggregato).
    Auto-aperto se c'è un solo edificio.
  - **Livello 2 (aula)**: nome, piano, badge "Libera" o conteggio
    prenotazioni del giorno. Espande la lista oraria.
  - **Prenotazioni**: orario · tipo · utente. Le proprie hanno
    bordo primary + bg-primary/5 distinguibili a colpo d'occhio.
    Tap apre il dialog corretto (annulla se tua, info read-only
    se altrui, edit se admin).
  - Date navigator condiviso col timetable desktop, riusa
    `roomsQuery` + `calendarBookingsQuery`: zero fetch aggiuntivi.
- **Weekly Timetable desktop nascosto su mobile**: troppo denso, e
  l'utente ha ora il disclosure a discesa al suo posto.

#### Compressione globale UI

- **Card primitives responsive di default** (`CardHeader`, `CardTitle`,
  `CardContent`, `CardFooter`): padding `p-4 sm:p-6` (era `p-6` fisso),
  titoli `text-lg sm:text-xl`. Beneficio diffuso a tutte le card
  dell'app: Profile (7 sezioni) ~30% più dense su mobile.
- **H1 pagine cliente**: `text-2xl sm:text-3xl` (era `text-3xl` fisso)
  → niente più title-wrap su iPhone.
- **Sottotitoli descrittivi** ("Gestisci tutte le tue prenotazioni…",
  ecc.) nascosti < sm: erano rumore visivo su mobile.
- **AppLayout header**: "CONSERVATORIO DI …" nascosto < sm — il
  titolo pagina ora ha la riga intera, niente più troncamento.

#### Booking — `/booking`

- CTA "Nuova prenotazione" nascosta su mobile: il tap su slot libero
  crea direttamente, doppio CTA era rumore.
- Filtri card più compatta, day label più piccolo, helper text "Clicca
  su una fascia libera…" nascosto.
- Legenda colori del calendario (lezione / concerto / prova / studio)
  nascosta su mobile (illeggibile su schermo stretto).

#### MyBookings — `/my-bookings`

- Bottone "Esporta iCal" nascosto su mobile (azione rara, riduce
  CTA-rumore in cima alla pagina).
- Card prenotazione più dense (padding ridotto, dot bar più stretta).

#### Profile — `/profile`

- Card identità con avatar più piccolo su mobile (h-16 vs h-20).
- Caption "PNG · JPG · WEBP · max 2 MB" nascosta su mobile.

### Fix

- **Form accessibility su smartphone**: aggiunti `inputMode="numeric"`
  su input ricorrenza booking e matricola profilo, `autoComplete`
  given-name/family-name su nome/cognome profilo. Le tastiere
  iOS/Android si aprono ora corrette al primo tap.
- **Monte Ore desktop-only**: nascosto su < lg sia il link in sidebar
  (drawer mobile) sia il `to` del KPI tile docente. La pagina di
  planning richiede tabelle dense non gestibili da telefono — il
  valore KPI resta visibile, solo non cliccabile. Rotte e API restano
  attive: bookmark esistenti funzionano.

### Pulizia tecnica

- **Dashboard**: rimossa la card "Prossime prenotazioni" ridondante
  con `/my-bookings` (raggiungibile in 1 tap dalla bottom-nav). Il
  `upcomingQuery` resta attivo perché alimenta KPI, hero mobile
  "Prossima sessione" e check-in imminente.
- Tutte le modifiche sono `< lg`-only via Tailwind responsive: il
  desktop (>= 1024px) è bit-per-bit identico alla v1.7.0.

### English version

Release "smartphone UX overhaul": rethinks the mobile experience of
the four client pages (Dashboard, Booking, My Bookings, Profile), with
focus on a usable daily room calendar and a global tightening of UI
primitives. No breaking changes — desktop (>= 1024px) is unchanged.

#### Mobile-first Dashboard

- **Compact mobile hero** replacing the large "Ready to study today?"
  H1: a single "greeting + day" line + small "New booking" button.
  Saves ~80px vertical on iPhone.
- **"Next session" card** prominent above the KPIs: relative time
  ("in 5 hours") + day · time · room, the most actionable info on top.
- **KPI grid 2×2** instead of 4 stacked cards: halves the scroll.
  Denser cards (reduced padding, h-8 icon, text-xl value).
- **New "Rooms and bookings" mobile-only section** with 2-level
  disclosure (native `<details>`, zero state, zero deps):
  - **Level 1 (building)**: icon, name, room count + "All free"
    (green) or "N bookings" badge (aggregated). Auto-opened if only
    one building.
  - **Level 2 (room)**: name, floor, "Free" badge or per-day booking
    count. Expands to time list.
  - **Bookings**: time · type · user. Own bookings have primary
    border + bg-primary/5 highlight. Tap opens the right dialog
    (cancel if mine, info read-only if others', edit if admin).
  - Date navigator shared with desktop timetable, reuses
    `roomsQuery` + `calendarBookingsQuery`: zero extra fetches.
- **Desktop Weekly Timetable hidden on mobile**: too dense, replaced
  by the disclosure list.

#### Global UI compression

- **Responsive Card primitives** (`CardHeader`, `CardTitle`,
  `CardContent`, `CardFooter`): `p-4 sm:p-6` (was fixed `p-6`),
  titles `text-lg sm:text-xl`. App-wide benefit: Profile (7 sections)
  ~30% denser on mobile.
- **Client page H1**: `text-2xl sm:text-3xl` (was fixed `text-3xl`)
  → no more title-wrap on iPhone.
- **Decorative subtitles** ("Manage all your bookings…", etc.) hidden
  < sm: visual noise on mobile.
- **AppLayout header**: "CONSERVATORIO DI …" hidden < sm — page
  title now gets a full line, no more truncation.

#### Booking — `/booking`

- "New booking" CTA hidden on mobile: tapping a free slot creates
  directly, double CTA was noise.
- More compact filters card, smaller day label, "Click on a free
  slot…" helper text hidden.
- Calendar color legend (lesson / concert / rehearsal / study) hidden
  on mobile (illegible on narrow screens).

#### My Bookings — `/my-bookings`

- "Export iCal" button hidden on mobile (rare action, reduces CTA
  noise at the top of the page).
- Denser booking cards (reduced padding, slimmer dot bar).

#### Profile — `/profile`

- Identity card with smaller avatar on mobile (h-16 vs h-20).
- "PNG · JPG · WEBP · max 2 MB" caption hidden on mobile.

#### Fix

- **Mobile form accessibility**: added `inputMode="numeric"` on
  booking recurrence and profile student ID, `autoComplete`
  given-name/family-name on profile name/surname. iOS/Android
  keyboards now open correctly on first tap.
- **Monte Ore desktop-only**: hidden on < lg both the sidebar link
  (mobile drawer) and the `to` of the teacher KPI tile. The planning
  page requires dense tables not usable from phone — the KPI value
  remains visible, just not clickable. Routes and APIs remain active:
  existing bookmarks still work.

#### Technical cleanup

- **Dashboard**: removed the "Upcoming bookings" card redundant with
  `/my-bookings` (1 tap from bottom-nav). `upcomingQuery` stays
  active because it feeds KPIs, mobile "Next session" hero, and
  imminent check-in card.
- All changes are `< lg`-only via Tailwind responsive: desktop
  (>= 1024px) is bit-identical to v1.7.0.

## [1.7.0] — 15 maggio 2026

Versione "stato sistema e hardening operativo": introduce una dashboard
admin at-a-glance per la diagnostica di VPS, database, code interne e
backup, e accompagna due strumenti di hardening pronti all'uso per le
VPS piccole (tuning Postgres + restrizione IP del kiosk).

### Nuove feature

#### Dashboard ops — `/admin/ops`

- **Nuova pagina admin "Stato sistema"** con 5 widget aggiornati ogni 10s:
  - **VPS** — CPU (load 1m / numero core), RAM, disco, uptime macchina
    e processo, versione Node, con semafori verde/giallo/rosso su soglie
    (70/90% per CPU, 75/90% per RAM e disco).
  - **Database** — connessioni totali / attive / idle / idle in
    transazione (con warning sui possibili lock), dimensione DB, top
    5 tabelle per righe.
  - **Coda email** — `pending` con età del più vecchio messaggio,
    `dead` con badge "da rivedere", totale inviati.
  - **Backup** — ultimo backup con età relativa (verde <24h, giallo
    24–36h, rosso >36h), dimensione, conteggio totale.
  - **Scheduler interni** — 5 worker (`reminder`, `retention`,
    `mailOutbox`, `backup`, `excelExport`) con badge OK / in-ritardo
    / disabilitato / errore e timestamp dell'ultimo tick.
- **Nuovo endpoint `GET /api/admin/ops/snapshot`** admin-only, con
  cache in-memory 5s e collapsing delle chiamate concorrenti — più
  admin connessi insieme non moltiplicano le query. Parametro `?force=1`
  bypassa la cache (uso debug).
- **Strumentazione scheduler**: `getStatus()` aggiunto in modo
  additivo a `reminderScheduler`, `retentionScheduler`,
  `mailOutboxScheduler`, `excelExportScheduler` (`backupScheduler` lo
  aveva già). Espone `lastTickAt`, `lastError`, `intervalMs`,
  `nextTickAt` — base per la diagnosi di un worker bloccato.
- i18n IT + EN complete (`nav.admin_ops`, `admin.ops.*`).

### Hardening operativo

- **`scripts/pg-tune-4gb.sh`** — script idempotente che applica via
  `ALTER SYSTEM` un set di parametri Postgres calibrato per VPS
  **4 vCPU / 4 GB RAM / SSD**: `shared_buffers=1GB`,
  `effective_cache_size=2GB`, `work_mem=8MB`, `max_connections=50`,
  tuning checkpoint / WAL / parallel workers,
  `log_min_duration_statement=500`. Auto-rileva la major version di
  Postgres, salva snapshot pre-apply in `/var/backups/postgresql/`,
  riavvia Postgres + PM2 con polling fino a che il DB risponde. Flag
  `--dry-run`, `--no-restart`, `--rollback`.
- **`docs/KIOSK_IP_ALLOWLIST.md`** — guida nginx per restringere
  `/display` e gli endpoint pubblici `/api/public/*` ai soli IP
  dell'istituto. Pattern snippet condiviso
  `cadenza-display-allowlist.conf` (single source of truth), test e
  verifica da IP interno + IP esterno, monitoraggio dei 403, rollback
  in <1s. **Non blocca** `/api/auth/*` e `/api/admin/*`: admin, docenti
  e studenti continuano ad accedere da qualunque rete.

### Fix

- **Sidebar admin**: rimossa voce "Manuale Admin" duplicata; l'admin
  atterra direttamente sul proprio manuale dalla voce "Manuale" comune.

### Pulizia tecnica

- Tutti gli scheduler interni ora espongono uno stato uniforme — base
  per gli sviluppi successivi (monitor esterno, alert su tick mancanti).
- **Backlog post-1.6.0** consolidato in [`develop.md`](develop.md) §2
  con 7 voci ordinate per coerenza: device token kiosk mobili, PIN
  ruotabile via mail, monitor esterno con alert 403, PgBouncer + PM2
  cluster mode, slow query digest settimanale, dashboard ops (chiusa
  con questa release), QR code dinamico sul display.

### Documentazione

- **Nuovi**: [`docs/KIOSK_IP_ALLOWLIST.md`](docs/KIOSK_IP_ALLOWLIST.md),
  [`scripts/pg-tune-4gb.sh`](scripts/pg-tune-4gb.sh).
- **Aggiornati**: `README.md` (tabella docs + bullet "Display kiosk"
  con riferimento IP allowlist), `docs/install.md` (riferimento
  `pg-tune-4gb.sh` in §6.3 PostgreSQL, `KIOSK_IP_ALLOWLIST.md` in §10
  "Cose che NON sono in questa guida"), `develop.md` (nuova §2 con il
  backlog post-1.6.0).

### Numeri di copertina

```
+1.324 righe / 14 file in feat(observability): 5 widget + 1 endpoint + 5 smoke test
nuovo endpoint /api/admin/ops/snapshot — admin-only, cache 5s
1 nuova pagina admin · 4 scheduler strumentati · 2 doc + 1 script ops
0 breaking change — bump MINOR puro
```

---

### English version

Release "system status and operational hardening": introduces an
at-a-glance admin dashboard for VPS, database, internal queue and
backup diagnostics, and ships two ready-to-use hardening tools for
small VPS (Postgres tuning + kiosk IP restriction).

#### New features

##### Ops dashboard — `/admin/ops`

- **New admin page "System status"** with 5 widgets refreshed every 10s:
  - **VPS** — CPU (1m load / core count), RAM, disk, system and
    process uptime, Node version, with green / yellow / red threshold
    badges (70/90% for CPU, 75/90% for RAM and disk).
  - **Database** — total / active / idle / idle-in-transaction
    connections (with warning on possible locks), DB size, top 5
    tables by row count.
  - **Email queue** — `pending` with the oldest message's age,
    `dead` with a "needs review" badge, total sent.
  - **Backups** — last backup with relative age (green <24h, yellow
    24–36h, red >36h), size, total count.
  - **Internal schedulers** — 5 workers (`reminder`, `retention`,
    `mailOutbox`, `backup`, `excelExport`) with OK / stale / disabled
    / error badges and last-tick timestamp.
- **New `GET /api/admin/ops/snapshot` endpoint** admin-only, 5s
  in-memory cache with concurrent-call collapsing — multiple admins
  polling together don't multiply the queries. `?force=1` bypasses the
  cache (debug usage).
- **Scheduler instrumentation**: `getStatus()` additively added to
  `reminderScheduler`, `retentionScheduler`, `mailOutboxScheduler`,
  `excelExportScheduler` (`backupScheduler` already had one). Exposes
  `lastTickAt`, `lastError`, `intervalMs`, `nextTickAt` — foundation
  for diagnosing a stuck worker.
- Full IT + EN i18n (`nav.admin_ops`, `admin.ops.*`).

#### Operational hardening

- **`scripts/pg-tune-4gb.sh`** — idempotent script applying via
  `ALTER SYSTEM` a Postgres parameter set tuned for **4 vCPU / 4 GB
  RAM / SSD** VPS: `shared_buffers=1GB`,
  `effective_cache_size=2GB`, `work_mem=8MB`, `max_connections=50`,
  checkpoint / WAL / parallel workers tuning,
  `log_min_duration_statement=500`. Auto-detects the Postgres major
  version, saves a pre-apply snapshot in `/var/backups/postgresql/`,
  restarts Postgres + PM2 with polling until the DB responds. Flags
  `--dry-run`, `--no-restart`, `--rollback`.
- **`docs/KIOSK_IP_ALLOWLIST.md`** — nginx guide restricting
  `/display` and the public `/api/public/*` endpoints to the
  institute's IPs only. Shared snippet pattern
  `cadenza-display-allowlist.conf` (single source of truth), test and
  verification from internal + external IPs, 403 monitoring, rollback
  in <1s. Does **not** block `/api/auth/*` or `/api/admin/*`: admins,
  teachers and students keep accessing from any network.

#### Fixes

- **Admin sidebar**: removed duplicate "Admin manual" entry; admins
  land directly on their manual from the common "Manual" entry.

#### Technical cleanup

- All internal schedulers now expose a uniform status — foundation
  for follow-up work (external monitor, alerts on missed ticks).
- **Post-1.6.0 backlog** consolidated in [`develop.md`](develop.md) §2
  with 7 items: mobile-kiosk device token, mail-rotated PIN, external
  monitor with 403 alerts, PgBouncer + PM2 cluster mode, weekly slow
  query digest, ops dashboard (closed with this release), dynamic QR
  code on the display.

#### Documentation

- **New**: [`docs/KIOSK_IP_ALLOWLIST.md`](docs/KIOSK_IP_ALLOWLIST.md),
  [`scripts/pg-tune-4gb.sh`](scripts/pg-tune-4gb.sh).
- **Updated**: `README.md` (docs table + "Display kiosk" bullet with
  IP allowlist reference), `docs/install.md` (`pg-tune-4gb.sh`
  reference in §6.3 PostgreSQL, `KIOSK_IP_ALLOWLIST.md` in §10
  "Things NOT in this guide"), `develop.md` (new §2 with the
  post-1.6.0 backlog).

#### Headline numbers

```
+1,324 lines / 14 files in feat(observability): 5 widgets + 1 endpoint + 5 smoke tests
new endpoint /api/admin/ops/snapshot — admin-only, 5s cache
1 new admin page · 4 instrumented schedulers · 2 docs + 1 ops script
0 breaking changes — pure MINOR bump
```

---

## [1.6.0] — 14 maggio 2026

Versione "consolidamento e onboarding": chiude i pezzi mancanti per portare
un nuovo Conservatorio in produzione senza intervento manuale dell'amministratore,
e rinforza la robustezza del sistema su fusi orari e hosting diversi.

### Nuove feature

#### Onboarding studenti / docenti

- **Magic-link "primo accesso" dopo import Isidata** ([`#isidata`](docs/INTEGRATIONS-ISIDATA.md))
  Dopo l'apply dell'import Isidata, l'admin può inviare in bulk una mail di
  benvenuto a tutti i nuovi utenti con un link per impostare la propria
  password. Niente più CSV con password in chiaro, niente più "non riesco
  ad accedere" via Segreteria. Token monouso, scadenza configurabile
  (default 14 giorni, range 1-90).
- **Bulk-invio magic-link da pagina Utenti**
  Stessa azione disponibile come bulk action su righe selezionate
  (utile per rimandare il link a chi l'ha perso).
- **Pagina di login con CTA "Rinvia link di benvenuto"**
  Quando un utente Isidata prova a loggare prima di completare il setup
  (code `PASSWORD_NOT_SET`), vede un messaggio chiaro + bottone self-service
  per richiedere un nuovo link.
- **Manuale studente in-app** ([`docs/MANUALE_STUDENTE.md`](docs/MANUALE_STUDENTE.md))
  ~340 righe dedicate agli studenti. Guard per ruolo: docenti vedono solo
  il manuale docente, studenti solo il manuale studente, admin tutti e tre
  con switcher.

#### Import anagrafica multi-provider

- **Wizard import esteso a ESSE3 (Suite Studenti CINECA)**
  Stesso wizard di Isidata parametrizzato su `source`, con storico
  separato. Logo identitario per ogni provider (`IsidataLogo`, `Esse3Logo`)
  visibile in card, dialog e header.
- **Whitelist domini email** per il login OAuth Google/Microsoft.

#### Vista dashboard "tutti vedono"

- **Tutte le prenotazioni visibili a ogni ruolo** (admin, docente, studente)
  con distinzione visiva: proprie con anello oro, altrui senza.
- **Click su prenotazione altrui** → dialog read-only con informazioni
  non sensibili (chi, dove, quando), niente email/matricola.
- **Pagina /booking** allineata alla stessa logica.

#### Pagine pubbliche

- **Pagina "OAuth non disponibile"** stilizzata col logo del provider
  (Google a 4 colori o Microsoft a 4 quadrati) quando l'admin non ha
  ancora configurato la strategia. Sostituisce il vecchio JSON 503 nudo.

### Fix di sostanza

- **Audit timezone completo**: ~10 punti corretti dove il codice leggeva
  `hour/minute/day` senza convertire in `Europe/Rome`, con conseguenze su
  generazione ricorrenze Monte Ore, expander RRULE, scheduler reminder,
  analytics heatmap, widget kiosk, file backup, email. Su VPS UTC alcune
  date persistite nascevano sfasate di 1-2h; ora il sistema è
  TZ-coerente ovunque.
- **TZ-aware `exceptionOverlapService`** (filtro day-of-week e finestra
  oraria delle eccezioni in ora italiana).
- **`fix(booking)`**: Europe/Rome nel check finestra oraria delle regole
  (no off-by-2h su VPS UTC).
- **`fix(monte-ore)`**: le sospensioni inibiscono giorni e settimane
  qualunque sia il `kind`.

### Ottimizzazioni performance

- Eliminato N+1 in `GET /buildings/checkin-defaults` (era 2N+1 → 2 query).
- Refetch ridondante rimosso dal `reminderScheduler.tickLoans`.
- Bulk update degli orphan slots in `monteOreService` (singola query SQL).
- **Indici DB compositi**: `announcements_active_feed_idx`,
  `monte_ore_schedules_proposal_day_idx`, `integration_sync_runs_*`.
  Sostituiscono 8 indici single-column con 4 mirati alle query reali.

### Pulizia tecnica

- Rimosse dipendenze inutilizzate: `mysql2`, `express-session`,
  `passport.session()`. `SESSION_SECRET` non più richiesto in prod.
- Refactor degli import utenti in pipeline unificata (CSV admin +
  Isidata + ESSE3).
- Pagine Studente/Docente allineate a `max-w-7xl` (come Dashboard) per
  coerenza visiva su tutto il navigato non-admin.
- Documento "Audit Qualità / Stabilità / Sicurezza" riscritto in tono
  narrativo accessibile a un cliente non tecnico.

### CI / DevOps

- **Matrice TZ sul job backend**: ogni run gira la suite due volte, una
  con `TZ=Europe/Rome` e una con `TZ=UTC`. Regressioni TZ-naive vengono
  intercettate prima del merge.
- Gitleaks scan su ogni push e PR (era già attivo, confermato in matrice).

### Documentazione

- **Nuovo**: `docs/MANUALE_STUDENTE.md`, `CHANGELOG.md`.
- **Aggiornato**: `docs/AUDIT_QUALITA_PRODUZIONE.md` riscritto da zero
  in stile narrativo. Manuale Admin con sezione "Cosa c'è di nuovo in v1.6.0".
- **Piano**: `~/Desktop/import-isidata.md` documento operativo del flusso
  magic-link (lavoro completato).

### Numeri-cartolina

```
1.913 test unit+integration (1.698 backend + 258 frontend) — invariato come obiettivo
73 / 74 / 79 / 62 coverage backend — invariato sopra soglia
0 vulnerabilità npm audit · 0 errori lint/typecheck · TS strict end-to-end
TZ-coerente: identici i risultati su Europe/Rome e UTC
```

---

### English version

Release "consolidation and onboarding": closes the missing pieces required
to bring a new Conservatory into production without manual admin
intervention, and strengthens the system's robustness across time zones
and hosting environments.

#### New features

##### Student / teacher onboarding

- **Magic-link "first access" after Isidata import** ([`#isidata`](docs/INTEGRATIONS-ISIDATA.md))
  After applying the Isidata import, the admin can bulk-email all newly
  created users a welcome link to set their own password. No more CSV
  files with plaintext passwords, no more "I can't sign in" calls to the
  Registrar. One-time token with configurable expiry (default 14 days,
  range 1–90).
- **Bulk magic-link send from the Users page**
  Same action available as a bulk action on selected rows (useful for
  resending the link to users who lost it).
- **Login page with "Resend welcome link" CTA**
  When an Isidata user tries to sign in before completing the setup
  (`PASSWORD_NOT_SET` code), they see a clear message + self-service
  button to request a new link.
- **In-app student manual** ([`docs/MANUALE_STUDENTE.md`](docs/MANUALE_STUDENTE.md))
  ~340 lines dedicated to students. Role-based guard: teachers see only
  the teacher manual, students only the student manual, admins all three
  with a switcher.

##### Multi-provider roster import

- **Import wizard extended to ESSE3 (CINECA Student Suite)**
  Same Isidata wizard parameterized on `source`, with separate history.
  Identity logos per provider (`IsidataLogo`, `Esse3Logo`) visible in
  cards, dialogs and headers.
- **Email-domain allowlist** for Google/Microsoft OAuth login.

##### "Everyone sees everyone" dashboard

- **All bookings visible to every role** (admin, teacher, student) with
  visual distinction: own bookings ringed in gold, others without.
- **Click on a third-party booking** → read-only dialog with
  non-sensitive info (who, where, when), no email or matricola exposed.
- **/booking page** aligned to the same logic.

##### Public pages

- **"OAuth unavailable" page** styled with the provider's logo (Google
  4-color or Microsoft 4-square) when the admin hasn't configured the
  strategy yet. Replaces the old bare JSON 503 response.

#### Substantive fixes

- **Full timezone audit**: ~10 points fixed where the code was reading
  `hour/minute/day` without converting to `Europe/Rome`, with
  consequences on Monte Ore recurrence generation, RRULE expander,
  reminder schedulers, analytics heatmap, kiosk widget, backup
  filenames, emails. On UTC VPS some persisted dates were born offset
  by 1-2h; now the system is TZ-coherent across the board.
- **TZ-aware `exceptionOverlapService`** (day-of-week and time-window
  filter for exceptions read in Italian local time).
- **`fix(booking)`**: Europe/Rome in the time-window check of booking
  rules (no more off-by-2h on UTC VPS).
- **`fix(monte-ore)`**: suspensions inhibit days and weeks regardless
  of `kind`.

#### Performance optimizations

- N+1 eliminated in `GET /buildings/checkin-defaults` (was 2N+1 → 2 queries).
- Redundant refetch removed from `reminderScheduler.tickLoans`.
- Bulk update of orphan slots in `monteOreService` (single SQL statement).
- **Composite DB indexes**: `announcements_active_feed_idx`,
  `monte_ore_schedules_proposal_day_idx`, `integration_sync_runs_*`.
  Replace 8 single-column indexes with 4 targeted at real queries.

#### Technical cleanup

- Unused dependencies removed: `mysql2`, `express-session`,
  `passport.session()`. `SESSION_SECRET` no longer required in prod.
- User-import pipelines refactored into a unified flow (admin CSV +
  Isidata + ESSE3).
- Student/Teacher pages aligned to `max-w-7xl` (like the Dashboard) for
  visual consistency across the entire non-admin navigation.
- "Quality / Stability / Security Audit" document rewritten in a
  narrative tone accessible to a non-technical reader.

#### CI / DevOps

- **TZ matrix on the backend job**: every run executes the test suite
  twice, once with `TZ=Europe/Rome` and once with `TZ=UTC`. TZ-naive
  regressions are caught before merge.
- Gitleaks scan on every push and PR (already active, confirmed in
  matrix).

#### Documentation

- **New**: `docs/MANUALE_STUDENTE.md`, `CHANGELOG.md`.
- **Updated**: `docs/AUDIT_QUALITA_PRODUZIONE.md` rewritten from
  scratch in narrative style. Admin manual with "What's new in v1.6.0"
  section.
- **Plan**: `~/Desktop/import-isidata.md` operational document of the
  magic-link flow (work completed).

#### Headline numbers

```
1.913 unit+integration tests (1.698 backend + 258 frontend) — target unchanged
73 / 74 / 79 / 62 backend coverage — unchanged above threshold
0 npm audit vulnerabilities · 0 lint/typecheck errors · TS strict end-to-end
TZ-coherent: identical results on Europe/Rome and UTC
```

## [1.5.1] — pre-changelog (audit del 14 maggio 2026)

Versione storica documentata in [`docs/AUDIT_QUALITA_PRODUZIONE.md`](docs/AUDIT_QUALITA_PRODUZIONE.md)
e nella sezione "Cosa c'è di nuovo" del manuale admin.

Tra le feature consolidate prima del versionamento changelog:

- Macro pagina admin "Gestione prenotazioni" (3 tab: Regole / Tipi /
  Approvazioni) con redirect dai vecchi URL.
- Isidata con mapping UI guidata, soglie di sicurezza pre-apply,
  import `contractType`, diff "ultimi 2 run".
- Eccezioni con scope per aula (BookingRuleException).
- 2FA email mandatory per ruoli admin.
- Audit log append-only con retention configurabile + archivio gzip.
- AES-256-GCM su credenziali in DB.
- Backup giornaliero + DR drill non distruttivo.
- 5 lingue UI (IT/EN/ES/DE/FR).
- PWA mobile-first con service worker offline.
- iCal export utente con token rotabile.
- Display kiosk pubblico per ingressi edificio.
- Bot Telegram/WhatsApp/Email.
- 36 screenshot admin indicizzati per onboarding.

Licenza: da v1.5.1 il software è **proprietary closed-source** (LICENSE
all rights reserved). Distribuibile in self-host on-prem oppure SaaS hosted.

---

_Cambiamenti tracciati a partire da v1.6.0. Per la cronologia git completa:
[github.com/danilorussosax/Cadenza-Booking-Rooms](https://github.com/danilorussosax/Cadenza-Booking-Rooms/commits/main)._
