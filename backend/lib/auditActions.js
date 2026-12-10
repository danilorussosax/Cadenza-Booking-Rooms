'use strict';

/**
 * Azioni scritte in `audit_log.action` (registro attività).
 *
 * La colonna è VARCHAR(16) e in produzione `DB_SYNC_MODE=safe` non allarga le
 * colonne esistenti: ogni codice deve stare in 16 caratteri, altrimenti
 * l'INSERT fallisce su PostgreSQL e l'evento non viene registrato.
 * `tests/unit/auditActions.test.js` lo verifica per queste costanti e per ogni
 * `action: '…'` letterale del backend.
 */

// Metodi HTTP registrati dal middleware di audit (azione = req.method).
const HTTP_AUDIT_ACTIONS = Object.freeze(['POST', 'PUT', 'PATCH', 'DELETE']);

// Richieste GDPR dell'interessato (routes/gdpr.js, targetType 'gdpr').
const GDPR_AUDIT_ACTIONS = Object.freeze({
  EXPORT: 'GDPR_EXPORT',
  DELETE_OK: 'GDPR_DELETE_OK',
  DELETE_DENIED: 'GDPR_DEL_DENIED',
});

const AUDIT_ACTIONS = Object.freeze([...HTTP_AUDIT_ACTIONS, ...Object.values(GDPR_AUDIT_ACTIONS)]);

module.exports = { HTTP_AUDIT_ACTIONS, GDPR_AUDIT_ACTIONS, AUDIT_ACTIONS };
