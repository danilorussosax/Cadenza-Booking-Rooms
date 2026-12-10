'use strict';

const fs = require('fs');
const path = require('path');

const BACKEND_ROOT = path.resolve(__dirname, '..', '..');
const SKIP_DIRS = new Set([
  'node_modules',
  'tests',
  'data',
  'coverage',
  'scripts',
  'seeders',
  'migrations',
]);

// Codice d'errore: MAIUSCOLO con almeno un underscore (BOOKING_CONFLICT).
const CODE = "'([A-Z][A-Z0-9]*(?:_[A-Z0-9]+)+)'";

// Forme con cui il backend emette un codice:
//  - `code: 'X'`, `.code = 'X'` (anche senza underscore, es. 'FORBIDDEN');
//  - `domainError('X', …)`;
//  - argomento di funzione dopo una virgola: `fail(msg, 'X', 409)`,
//    `push(msg, 'X')`, `error(400, 'X', msg)`, `new RecurrenceError(msg, 'X')`,
//    anche su più righe e dopo template con `${}` annidati;
//  - ternario fra due codici: `cond ? 'X' : 'Y'` (entrambi).
// Non si leggono i valori di proprietà generici (`reason: 'X'`, `action: 'X'`):
// sono motivi interni e azioni di audit, non codici restituiti al client.
const PATTERNS = [
  /\bcode\s*[:=]\s*'([A-Z][A-Z0-9]*(?:_[A-Z0-9]+)*)'/g,
  /\bdomainError\(\s*'([A-Z][A-Z0-9_]+)'/g,
  new RegExp(`,\\s*${CODE}\\s*[,)]`, 'g'),
  new RegExp(`\\?\\s*${CODE}\\s*:\\s*${CODE}`, 'g'),
];

// Tabelle di codici per ambito: `const SCOPE_TO_CODE = { room: 'X', … }`.
const CODE_TABLE = /\bconst\s+[A-Z_]*CODES?[A-Z_]*\s*=\s*\{([^}]*)\}/g;

// File che contengono nomi MAIUSCOLI che non sono codici d'errore.
const SKIP_FILES = new Set([
  path.join(BACKEND_ROOT, 'lib', 'config.js'), // nomi delle variabili d'ambiente
]);

function walk(dir, out = []) {
  for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
    if (SKIP_DIRS.has(entry.name)) continue;
    const full = path.join(dir, entry.name);
    if (entry.isDirectory()) walk(full, out);
    else if (entry.name.endsWith('.js') && !SKIP_FILES.has(full)) out.push(full);
  }
  return out;
}

/** Insieme ordinato dei codici letterali emessi dal codice backend di produzione. */
function scanEmittedCodes() {
  const codes = new Set();
  for (const file of walk(BACKEND_ROOT)) {
    const text = fs.readFileSync(file, 'utf8');
    for (const re of PATTERNS) {
      for (const m of text.matchAll(re)) for (const c of m.slice(1)) if (c) codes.add(c);
    }
    for (const table of text.matchAll(CODE_TABLE)) {
      for (const m of table[1].matchAll(new RegExp(CODE, 'g'))) codes.add(m[1]);
    }
  }
  return [...codes].sort();
}

module.exports = { scanEmittedCodes };
