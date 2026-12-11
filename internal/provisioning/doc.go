// Package provisioning crea e gestisce gli istituti (tenant) di Cadenza 2.0:
// porta un istituto da pending ad active creando ruolo e database, applicando
// le migrazioni del tenant con Goose e verificando il risultato; poi lo
// sospende, lo riattiva, ne assegna i moduli o, se non è mai stato attivo, lo
// abbandona con le compensazioni.
//
// Garanzie:
//
//   - macchina a stati e checkpoint sono quelli di internal/platform
//     (state.go, provision.go): ogni step è idempotente e un nuovo tentativo
//     riparte dal primo step non riuscito;
//   - un solo provisioning alla volta per istituto, anche fra processi: il
//     lock è un lease nel registro (provisioning_runs), rinnovato mentre si
//     lavora e recuperabile alla scadenza se il processo muore;
//   - un errore lascia l'istituto nello stato raggiunto, con l'esecuzione
//     «failed», lo step e la causa nel registro: si riprova con Provision o
//     StartProvision;
//   - nessuna transizione cancella dati. La sola compensazione distruttiva è
//     Abandon, esplicita, ammessa solo per un istituto mai stato attivo (quindi
//     senza dati applicativi): elimina database e ruolo e archivia.
//
// Runner esegue gli effetti su PostgreSQL; Service orchestra lock, esito e
// transizioni ed è ciò che usa il control-plane (internal/api/controlapi).
package provisioning
