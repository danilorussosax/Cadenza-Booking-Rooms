# ADR-001: permessi granulari e ruoli configurabili

**Stato:** accettato e completo (fasi 0-3 fatte) · **Data:** 2026-12-15 · **Decisori:** il titolare del progetto

Riguarda solo la 2.0 (`rewrite/go-v2`). La 1.x riceve soltanto correzioni di sicurezza e non cambia.

## Contesto

Oggi l'autorizzazione della 2.0 è una convenzione ripetuta, non un modulo:

- il ruolo è uno di tre valori fissi (`admin`, `docente`, `studente`), salvato in `users.role` e nel claim `role` del JWT (compatibile con la 1.x);
- le rotte si proteggono con `auth.RequireRole(...)`, chiamato in 12 punti di montaggio, ciascuno con un proprio helper locale (`adminOnly`, `admin`, `teacher`, `route`, `configkit.Routes.Admin`). Quegli helper proteggono centinaia di rotte (solo `configkit.Routes.Admin` ha 84 usi);
- altri controlli sono sparsi nel dominio: `IsAdmin()` (proprietà o admin), `Role == RoleAdmin`, regole e quote per ruolo;
- il 2FA obbligatorio vale solo per `admin`.

Il risultato è che quasi tutto ciò che è amministrativo dipende da un unico interruttore. Un conservatorio ha invece figure diverse: la direzione, chi autorizza il Monte Ore, la segreteria. Aggiungere un ruolo significherebbe toccare tutte le rotte.

## Decisione

Creare il modulo profondo `internal/access`, unico possessore delle decisioni di autorizzazione per rotta. Le rotte smettono di conoscere i ruoli e dichiarano solo il **permesso** richiesto.

**Interfaccia (piccola).**

| Funzione                 | Uso                                                             |
| ------------------------ | --------------------------------------------------------------- |
| `access.Require(perm)`   | middleware per le rotte, dopo `Authenticate`                    |
| `access.Can(user, perm)` | per i servizi e i controlli dentro un handler (fasi successive) |
| `access.RolesFor(perm)`  | l'insieme dei ruoli che hanno il permesso (fase 0)              |

**Dietro l'interfaccia:** catalogo chiuso dei permessi, ruoli e assegnazioni, regola sul livello, deny by default, audit.

**Il seam** è `Require`/`Can`. Una sola implementazione oggi (tabella ruolo → permessi nel codice); dalla fase 1 la tabella viene dal database dell'istituto.

### Modello

1. **Permessi fissi nel codice**, elenco chiuso, versionato, con un testo tradotto per ciascuno nelle 5 lingue (da fase 2).
2. **Ruoli come insiemi di permessi**, salvati nel database di ciascun istituto e gestiti dall'amministratore dall'interfaccia (da fase 1).
3. **Studente e docente restano ruoli base.** Le differenze fra loro (più ripetizioni, più ore) restano nelle regole e quote di prenotazione, non diventano permessi.
4. **Compatibilità con la 1.x:** `users.role` e il claim `role` del JWT restano. I permessi non stanno nel token: si leggono dal database con cache breve, così una revoca vale subito.

### Ruoli

| Ruolo                      | Tipo                                       | Chi                                                |
| -------------------------- | ------------------------------------------ | -------------------------------------------------- |
| Studente                   | base                                       | studenti                                           |
| Docente                    | base                                       | docenti                                            |
| Segreteria                 | di sistema, modificabile                   | impiegati amministrativi                           |
| Delegato della direzione   | di sistema, modificabile                   | chi autorizza il Monte Ore                         |
| Amministratore piattaforma | di sistema, mantiene sempre `roles.manage` | Direttore, DSGA, Responsabile Didattico o delegato |

Un utente può avere più ruoli.

### Catalogo dei permessi

| Gruppo         | Permesso                    | Significato                                                    |
| -------------- | --------------------------- | -------------------------------------------------------------- |
| Prenotazioni   | `bookings.create`           | prenotare, con le quote del proprio ruolo                      |
|                | `bookings.manage`           | modificare, spostare, annullare, approvare prenotazioni altrui |
| Prestiti       | `loans.manage`              | gestire strumenti e prestiti                                   |
| Monte Ore      | `monteore.propose`          | preparare, importare e inviare il proprio piano                |
|                | `monteore.approve`          | approvare, rifiutare, sbloccare, decidere le variazioni        |
| Utenti         | `users.manage`              | anagrafica di docenti e studenti                               |
|                | `roles.assign`              | assegnare ruoli entro il proprio livello                       |
|                | `roles.manage`              | creare e modificare i ruoli                                    |
| Struttura      | `structure.manage`          | sedi, aule, foto e QR                                          |
| Sistema        | `settings.system`           | SMTP, SSO, backup, regole, quote, avvisi, messaggistica        |
| Dati personali | `gdpr.export`, `gdpr.erase` | esportare e cancellare dati personali                          |
| Controllo      | `audit.view`                | consultare l'audit                                             |

`structure.manage` non era nel piano iniziale: l'ho aggiunto perché sedi e aule sono un'area distinta, che la segreteria potrebbe dover gestire.

### Matrice a regime (dalla fase 1)

| Permesso                    | Studente |       Docente        |       Segreteria        |        Delegato         | Amministratore  |
| --------------------------- | :------: | :------------------: | :---------------------: | :---------------------: | :-------------: |
| `bookings.create`           |    sì    |          sì          |           sì            |           sì            |       sì        |
| `bookings.manage`           |    no    |          no          |           sì            |           sì            |       sì        |
| `loans.manage`              |    no    |          no          |           sì            |           sì            |       sì        |
| `monteore.propose`          |    no    | sì (solo il proprio) |           no            |     solo se docente     | solo se docente |
| `monteore.approve`          |    no    |          no          |           no            |           sì            |       sì        |
| `users.manage`              |    no    |          no          | sì (docenti e studenti) |           sì            |       sì        |
| `roles.assign`              |    no    |          no          |           no            | fino al proprio livello |       sì        |
| `roles.manage`              |    no    |          no          |           no            |           no            |       sì        |
| `structure.manage`          |    no    |          no          |       da decidere       |           no            |       sì        |
| `settings.system`           |    no    |          no          |           no            |           no            |       sì        |
| `gdpr.export`, `gdpr.erase` |    no    |          no          |           no            |           no            |       sì        |
| `audit.view`                |    no    |          no          |           no            |           sì            |       sì        |

### Regole che il server fa rispettare (fase 1 e seguenti)

1. Nessuno assegna o modifica oltre il proprio livello: la Segreteria non tocca account amministrativi, il Delegato assegna fino al proprio livello.
2. Nessuno approva il proprio piano Monte Ore, anche se ha entrambi i permessi (il Direttore può anche insegnare).
3. Le prenotazioni con origine `monte_ore` (`lifecycle.OriginMonteOre`) sono visibili alla Segreteria ma si cambiano solo con `monteore.approve` o con la richiesta di variazione.
4. Non si modifica il proprio ruolo e non si toglie `roles.manage` all'ultimo Amministratore.
5. Il 2FA diventa obbligatorio per chi ha `users.manage`, `monteore.approve`, `roles.*` o `settings.system`.
6. Operazioni su utenti, ruoli e approvazioni finiscono nell'audit (chi, su chi, cosa, quando).
7. Deny by default: una rotta senza permesso dichiarato risponde 403.

## Opzioni considerate

|                                  | A: permessi liberi per utente | **B: catalogo chiuso + ruoli (scelta)** | C: qualche ruolo fisso in più |
| -------------------------------- | ----------------------------- | --------------------------------------- | ----------------------------- |
| Complessità                      | alta                          | media                                   | bassa                         |
| Verificabilità                   | scarsa                        | buona                                   | ottima                        |
| Flessibilità                     | massima                       | alta                                    | bassa                         |
| Rischio di configurazione errata | alto                          | medio                                   | basso                         |

La C è la più semplice, ma ogni richiesta nuova diventa una modifica al codice. La A rende impossibile dimostrare chi può fare che cosa.

## Conseguenze

- **Più facile:** nuovi ruoli senza toccare il codice; audit uniforme; rotte che dichiarano un permesso e non un ruolo.
- **Più difficile:** ogni rotta nuova deve dichiarare un permesso; una tabella in più nelle migrazioni dei tenant.
- **Da tenere sotto controllo:** escalation di privilegi (regola 1), revoca (permessi fuori dal token), auto-esclusione (regola 4).

## Piano a fasi

| Fase  | Contenuto                                                                                                                                                                                                                              | Cambia il comportamento? |
| ----- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------ |
| **0** | `internal/access` con catalogo e tabella ruolo → permessi 1:1 con i tre ruoli di oggi; i 12 punti di `auth.RequireRole` passano a `access.Require`; test di equivalenza e test che vieta `auth.RequireRole` fuori da `auth` e `access` | no                       |
| 1     | tabelle `access_roles`, `access_role_perms`, `access_user_roles`; API di gestione dei ruoli; regola sul livello; permessi `monteore.propose`/`approve` separati; blocco delle prenotazioni `monte_ore`; audit                          | sì                       |
| 2     | interfaccia admin dei ruoli; `Granted()` in `/api/auth/me`; pulsanti abilitati dal server; testi nelle 5 lingue; 2FA esteso                                                                                                            | sì                       |
| 3     | il mapping SSO punta anche ai ruoli personalizzati, con unione dei permessi                                                                                                                                                            | sì                       |

### Fase 0: come si assegnano i permessi

Per non cambiare il comportamento, ogni punto di montaggio prende il permesso più vicino al suo significato, ma l'insieme dei ruoli ammessi resta identico a quello di prima.

| Punto di montaggio                                                                               | Permesso                        | Ruoli ammessi (come prima) |
| ------------------------------------------------------------------------------------------------ | ------------------------------- | -------------------------- |
| `bookingsapi` (approva, rifiuta), `bookingsextraapi` (in attesa, annullamento multiplo, scambio) | `bookings.manage`               | admin                      |
| `loansapi` (strumenti: export, import, eliminazione e stato di gruppo)                           | `loans.manage`                  | admin                      |
| `usersapi`                                                                                       | `users.manage`                  | admin                      |
| `auditapi`                                                                                       | `audit.view`                    | admin                      |
| `monteoreadminapi`                                                                               | `monteore.approve`              | admin                      |
| `monteoreapi` (rotte del docente)                                                                | `monteore.propose`              | docente, admin             |
| `structureapi` (scrittura, immagini, letture extra)                                              | `structure.manage`              | admin                      |
| `configkit.Routes.Admin` (regole, quote, avvisi, messaggistica, SSO, posta, analisi, tipi)       | `settings.system` (provvisorio) | admin                      |

Il permesso di `configkit.Routes.Admin` è provvisorio: raggruppa aree che nella fase 1 vanno separate (per esempio gli avvisi potrebbero spettare alla Segreteria). Finché esiste un solo ruolo amministrativo la scelta non cambia nulla.

Nella fase 0 l'`admin` ha anche `monteore.propose` perché oggi `RequireRole(docente, admin)` lo ammette. La regola «solo se docente» arriva con la fase 1.

### Verifiche

| Test                                | Cosa dimostra                                                                                                                                                             | Fase                                           |
| ----------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------- |
| Equivalenza                         | per ogni punto di montaggio, i ruoli ammessi da `access.Require` coincidono con quelli di `RequireRole` di prima, compresi 401 e il caso dell'admin in attesa o rifiutato | 0                                              |
| Nessun `auth.RequireRole` nelle API | un test analizza il sorgente di `internal/api` e fallisce se un pacchetto bypassa `access`                                                                                | 0                                              |
| Contratto con la 1.x                | i test `confronto` già esistenti restano verdi                                                                                                                            | 0                                              |
| Copertura delle rotte               | tutte le rotte registrate dichiarano un permesso o sono pubbliche dichiarate                                                                                              | 1 (serve un registro delle rotte nel `Router`) |
| Escalation, Monte Ore, revoca       | vedi le regole 1-4                                                                                                                                                        | 1                                              |

## Rischi

| Rischio                                                          | Mitigazione                                                                                                                                                 |
| ---------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Una rotta resta scoperta dopo la migrazione                      | test «nessun `RequireRole` nelle API» in fase 0, copertura delle rotte in fase 1                                                                            |
| Un ruolo configurato male dà troppi permessi                     | ruoli di sistema predefiniti, `roles.manage` solo all'Amministratore, audit                                                                                 |
| Prenotazioni del Monte Ore modificabili dalla Segreteria         | regola 3, con test dedicato                                                                                                                                 |
| Controlli sparsi (`IsAdmin()` e simili) restano fuori dal modulo | censiti in fase 1; la proprietà della risorsa («solo il proprietario o l'admin») resta nel dominio, i permessi dell'amministrazione passano da `access.Can` |

## Fuori ambito

- L'ambito per sede o per struttura (resta alla fase 3, solo se serve).
- Un livello di piattaforma sopra l'istituto, per il SaaS.
- La 1.x.

## Decisioni ancora aperte

| Domanda                                                   | Proposta                                                 |
| --------------------------------------------------------- | -------------------------------------------------------- |
| Il Delegato può creare altri Delegati, o solo Segreteria? | solo Segreteria; altri Delegati li crea l'Amministratore |
| 2FA obbligatorio anche per la Segreteria?                 | sì                                                       |
| Il Delegato vede l'audit?                                 | sì                                                       |
| La Segreteria gestisce `structure.manage`?                | da decidere con la segreteria                            |

## Stato di avanzamento

### Fase 0 (fatta)

`internal/access` con catalogo e tabella ruolo → permessi; i 12 punti di `auth.RequireRole` passano a `access.Require`; test di equivalenza con `RequireRole` e test che vieta `RequireRole` fuori da `auth` e `access`.

### Fase 1 (fatta)

| Cosa                                                                                                                                                                                 | Dove                                                  |
| ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | ----------------------------------------------------- |
| Tabelle `access_roles`, `access_role_perms`, `access_user_roles` e ruoli di sistema Segreteria e Delegato                                                                            | migrazione `00004_ruoli_permessi.sql`                 |
| I permessi dei ruoli assegnati arrivano in `auth.User.Perms` a ogni richiesta (non stanno nel JWT: la revoca vale subito)                                                            | `authstore`, `access.Can`                             |
| API dei ruoli e della loro assegnazione                                                                                                                                              | `internal/api/accessapi`                              |
| Regola 1, nessuno oltre il proprio livello: `MayManage` e `CanGrant`, applicati a modifica, approvazione, eliminazione, operazioni in blocco, import, creazione e riallineamento SSO | `access`, `usersapi/level.go`                         |
| Regola 2, nessuno decide il proprio piano Monte Ore (approva, rifiuta, rettifica)                                                                                                    | `monteore/errors.go` (`notOwnPlan`)                   |
| Regola 3, le lezioni con origine `monte_ore` le cambia solo chi ha `monteore.approve` (o il proprietario), anche in blocco                                                           | `lifecycle.MonteOreLocked`, `EnsureNotMonteOreLocked` |
| Regola 4, nessuno cambia i propri ruoli; l'ultimo admin non si toglie (già in `usersapi`)                                                                                            | `accessapi`, `usersapi`                               |
| Segreteria e Delegato gestiscono prenotazioni (`bookings.manage`) e prestiti (`loans.manage`)                                                                                        | ciclo di vita, letture, prestiti                      |
| Il Delegato decide il Monte Ore (`monteore.approve`)                                                                                                                                 | `monteore`, `monteoreapi`                             |

Il ruolo Amministratore piattaforma è il ruolo base `admin`, non una riga di `access_roles`. Segreteria e Delegato sono utenti con ruolo base `docente` e un ruolo configurabile; i ruoli di sistema si modificano ma non si eliminano.

Scelte fatte sulle domande aperte (cambiabili): il Delegato assegna solo ruoli che non lo coprono per intero, quindi la Segreteria e non un altro Delegato; la Segreteria non ha `structure.manage`; il Delegato ha `audit.view`.

### Fase 2 (fatta)

| Cosa                                                                                                                                                                                                                                                                                                                                                                                                                  | Dove                                                                     |
| --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------ |
| `GET /api/auth/permissions`: i permessi dell'utente e se gli serve il 2FA. Non tocca `/api/auth/me`, che resta identico alla 1.x                                                                                                                                                                                                                                                                                      | `authapi/permissions.go`, `access.Granted`                               |
| 2FA obbligatorio anche per chi ha `users.manage`, `monteore.approve`, `roles.*` o `settings.system` da un ruolo. La grazia parte dal giorno dell'assegnazione, non dalla creazione dell'account                                                                                                                                                                                                                       | `auth.Config.TwoFARequired`, `access.RequiresTwoFA`, `User.PermsSince`   |
| Interfaccia: «Ruoli e permessi» come prima scheda della pagina Utenti (non una voce di menu a parte; `/admin/roles` rimanda lì), assegnazione dei ruoli dalle righe degli utenti, voci di menu e rotte admin legate al permesso, tab SSO/import e Regole/Tipi nascosti a chi non ha `settings.system`, «Prenota a nome di» legato a `bookings.manage` + `users.manage`, il ruolo admin non si offre a chi non è admin | `frontend/src` (`usePermissions`, `RequirePermission`, `RolesPanel.tsx`) |
| Testi in italiano, inglese, spagnolo, tedesco e francese                                                                                                                                                                                                                                                                                                                                                              | `i18n/locales/*.json` (`admin.roles.*`, `nav.admin_roles`)               |

L'interfaccia non riscrive le regole: l'admin approvato ha tutti i permessi (come `access.Can`), per gli altri legge l'elenco dal server e aspetta la risposta prima di rimandare altrove.

### Fase 3 (fatta)

| Cosa                                                                                                                                                                                                            | Dove                                                                                         |
| --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------- |
| Un gruppo SSO dà, oltre al ruolo base, uno o più ruoli configurabili. Le assegnazioni dal gruppo (`source = 'sso'`) si riallineano a ogni accesso; quelle dell'amministratore (`manual`) il gruppo non le tocca | migrazione `00005`, `internal/accessstore`, `authapi/oauth.go`, riallineamento in `usersapi` |
| API `GET/PUT /api/admin/access/group-roles` (solo `roles.manage`) e sezione «Ruoli dai gruppi SSO» nella scheda Ruoli e permessi; nell'assegnazione ai singoli utenti si vede quali ruoli vengono dal gruppo    | `accessapi`, `GroupRolesSection.tsx`                                                         |

### Punti chiusi

| Punto                                     | Esito                                                                                                                                                                                                                                                                                                                                                                                                                                                               |
| ----------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Copertura delle rotte                     | `cmd/core/routes_policy_integration_test.go` prova ogni rotta del core con nessuna identità, uno studente, un docente senza ruoli, un utente per ciascun permesso e l'admin, e confronta chi passa la guardia con `cmd/core/testdata/routes_policy.txt`. Una rotta nuova o una guardia cambiata fa fallire il test finché il file non si aggiorna di proposito (`UPDATE_ROUTES_POLICY=1`). Nessuna rotta di amministrazione può risultare pubblica o aperta a tutti |
| `monteore.propose` «solo se docente»      | **Non si fa.** Il ruolo base è uno solo: un direttore che insegna è `admin` e deve poter proporre il proprio piano, come nella 1.x. Il conflitto che si voleva evitare lo copre la regola 2 (nessuno decide il proprio piano)                                                                                                                                                                                                                                       |
| `gdpr.export` e `gdpr.erase`              | **Non servono.** Le rotte GDPR della 2.0 sono tutte dell'utente sui propri dati. Cancellare un utente è `users.manage` con la regola 1 (livello); un admin non si cancella da solo, come prima                                                                                                                                                                                                                                                                      |
| Controlli `IsAdmin()` rimasti nel dominio | Quelli sulle impostazioni diventano `settings.system` (tipi di contratto inattivi, eccezioni alle regole). Gli altri restano perché riguardano **chi è l'utente**, non un potere di gestione: scorciatoie per l'admin quando prenota o chiede un prestito per sé (quote, corsi), conferma del check-in senza QR, sincronizzazioni che non toccano mai gli admin (import, SSO), stato dell'account dell'admin                                                        |
| Manuale dell'amministratore               | §3.10 «Ruoli e permessi del personale»; chi ha un permesso di amministrazione lo legge dal menu Manuale                                                                                                                                                                                                                                                                                                                                                             |
