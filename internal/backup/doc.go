// Package backup esegue i backup di un istituto (database e file caricati):
// dump con pg_dump, archivio, rotazione, elenco, verifica d'integrità,
// pianificazione per istituto (job del worker) e ripristino offline
// (comando del control-plane, cadenza restore e import-1x). È il porting di
// scripts/backup.js, services/backupScheduler.js,
// services/backupVerifyScheduler.js e services/backupRestore.js della 1.x.
//
// # Formato
//
// Un backup è backup-YYYY-MM-DD-HHmm.tar.gz, con l'orario nel fuso
// dell'istituto, che contiene come nella 1.x:
//
//	./manifest.json   {version:1, createdAt, dialect:"postgres", contents, appVersion, uploads:{files, bytes}, …}
//	./database.sql    pg_dump in SQL semplice con --no-owner --no-acl --clean --if-exists
//	./uploads/<nome>  i file caricati dell'istituto (<UPLOADS_DIR>/<id>/), se BACKUP_INCLUDE_UPLOADS
//
// Gli archivi della 1.x (anche con uploads/) restano leggibili e
// ripristinabili, e quelli della 2.0 passano i controlli della 1.x (tar di
// sistema, validateTarball). Il ripristino di un archivio con uploads/
// sostituisce la cartella dei file dell'istituto (estrazione in una
// cartella temporanea accanto, poi rename); senza uploads/ i file attuali
// restano. Dettagli in uploads.go.
//
// # Isolamento
//
// I file di un istituto stanno in <BACKUP_DIR>/<id istituto>/ e ogni
// funzione riceve l'id dal contesto del tenant, mai dalla richiesta: un
// admin vede, scarica, cancella e crea solo i backup del proprio istituto. I
// nomi dei file passano sempre dall'espressione regolare della 1.x, quindi
// non possono contenere separatori di percorso; si accettano solo file
// regolari (niente link simbolici).
//
// # Concorrenza
//
// Un backup per istituto alla volta, fra core (backup «adesso») e worker
// (backup pianificato), anche su macchine diverse: un advisory lock di
// sessione sul database dell'istituto, tenuto per tutta la durata del dump.
// «Backup in corso» nello stato dello scheduler legge lo stesso lock in
// pg_locks.
//
// # Ripristino
//
// Il core non ripristina mai: il database è in uso. POST .../restore
// risponde 409 RESTORE_OFFLINE_REQUIRED con le istruzioni, come la 1.x. Il
// ripristino è Restorer, usato dal comando «control-plane ripristina»:
// sospende l'istituto nel registro, attende che core e worker smettano di
// servirlo, chiude le connessioni residue, salva uno snapshot del database
// attuale, carica il dump in una sola transazione e riattiva l'istituto.
package backup
