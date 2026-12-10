// Package audit registra le richieste che modificano dati nel registro di
// audit (audit_log) del database dell'istituto, con la stessa catena di hash
// della 1.x: una catena scritta in parte dalla 1.x e in parte dal Go è
// valida per la verifica di entrambe.
//
// Fonti nella 1.x: backend/middleware/audit.js (rotte registrate, redazione,
// riassunto della risposta), backend/models/AuditLog.js (canonicalString,
// computeRowHash, stableStringify) e backend/services/auditIntegrity.js
// (verifica).
//
// La compatibilità dell'hash dipende dalla serializzazione di JavaScript:
// jsjson.go ne contiene un modello (numeri, stringhe UTF-16, ordine delle
// chiavi), verificato contro Node nei test di confronto.
//
// Differenze volute rispetto alla 1.x:
//
//   - le scritture della catena sono serializzate con un advisory lock nella
//     transazione dell'INSERT: nella 1.x due scritture concorrenti possono
//     leggere la stessa ultima riga e la verifica segnala un chain_gap;
//   - createdAt non precede mai l'ultima riga della catena, così l'ordine
//     della verifica ("createdAt", id) coincide con quello di scrittura;
//   - la riga si scrive prima che la risposta lasci il server, non dopo.
//
// Comportamenti della 1.x replicati anche se discutibili (vedi il report del
// confronto): le espressioni delle rotte non sono ancorate alla fine, quindi
// /api/structure/equipment-templates/… è registrato come "equipment" senza
// id; le prenotazioni (/api/bookings) non sono registrate.
package audit
