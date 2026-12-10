'use strict';

/**
 * Ogni azione scritta nel registro attività deve entrare in
 * `audit_log.action` (VARCHAR(16)). In produzione `DB_SYNC_MODE=safe` non
 * allarga le colonne esistenti: un codice più lungo fa fallire l'INSERT su
 * PostgreSQL (su SQLite, usato dai test, passerebbe in silenzio) e l'evento
 * non viene registrato. Qui si controllano:
 *  - le costanti di lib/auditActions (metodi HTTP del middleware, azioni GDPR);
 *  - ogni valore letterale passato come `action:` nel codice del backend.
 */
const fs = require('fs');
const path = require('path');
const { AuditLog } = require('../../models');

const BACKEND_ROOT = path.resolve(__dirname, '..', '..');
const SKIP_DIRS = new Set(['node_modules', 'tests', 'data', 'coverage', 'migrations']);
const MAX = AuditLog.rawAttributes.action.type.options.length;

function sourceFiles(dir) {
  const out = [];
  for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
    if (entry.isDirectory()) {
      if (!SKIP_DIRS.has(entry.name)) out.push(...sourceFiles(path.join(dir, entry.name)));
    } else if (entry.name.endsWith('.js')) {
      out.push(path.join(dir, entry.name));
    }
  }
  return out;
}

// `action: 'X'`, anche in un ternario (`action: cond ? 'POST' : 'PUT'`).
function literalActions() {
  const found = [];
  for (const file of sourceFiles(BACKEND_ROOT)) {
    const src = fs.readFileSync(file, 'utf8');
    for (const m of src.matchAll(/\baction\s*:\s*([^,\n}]+)/g)) {
      for (const lit of m[1].matchAll(/'([A-Za-z0-9_]+)'/g)) {
        found.push({ file: path.relative(BACKEND_ROOT, file), action: lit[1] });
      }
    }
  }
  return found;
}

describe('azioni del registro attività', () => {
  it('la colonna audit_log.action è VARCHAR(16)', () => {
    expect(MAX).toBe(16);
  });

  it('nessuna azione letterale nel codice supera la colonna', () => {
    const found = literalActions();
    expect(found.length).toBeGreaterThan(0);
    const tooLong = found.filter((f) => f.action.length > MAX);
    expect(tooLong, `Azioni oltre ${MAX} caratteri`).toEqual([]);
  });

  it('le costanti di lib/auditActions stanno nella colonna', () => {
    const {
      AUDIT_ACTIONS,
      HTTP_AUDIT_ACTIONS,
      GDPR_AUDIT_ACTIONS,
    } = require('../../lib/auditActions');
    expect(HTTP_AUDIT_ACTIONS).toEqual(['POST', 'PUT', 'PATCH', 'DELETE']);
    expect(Object.values(GDPR_AUDIT_ACTIONS).sort()).toEqual(
      ['GDPR_DEL_DENIED', 'GDPR_DELETE_OK', 'GDPR_EXPORT'].sort(),
    );
    expect(AUDIT_ACTIONS).toEqual([...HTTP_AUDIT_ACTIONS, ...Object.values(GDPR_AUDIT_ACTIONS)]);
    for (const action of AUDIT_ACTIONS) {
      expect(action.length, action).toBeLessThanOrEqual(MAX);
      expect(action, action).toMatch(/^[A-Z_]+$/);
    }
  });
});
