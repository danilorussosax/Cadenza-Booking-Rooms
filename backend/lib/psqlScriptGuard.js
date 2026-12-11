'use strict';

/**
 * Controllo di un dump SQL prima di passarlo a `psql` nel ripristino.
 *
 * Il `database.sql` di un archivio di backup può arrivare da un upload: psql
 * esegue i propri meta-comandi (righe o frammenti che iniziano con `\`)
 * ovunque nel testo SQL fuori da stringhe, identificatori, dollar-quote e
 * commenti, anche a metà riga, e alcuni agiscono sull'host. Un dump prodotto
 * da pg_dump non ne contiene, salvo `\restrict` / `\unrestrict` (pg_dump
 * recente) e il terminatore `\.` dei blocchi `COPY … FROM stdin`.
 *
 * Il controllo è un lexer conservativo che segue gli stati di psql:
 *   - righe dei blocchi `COPY … FROM stdin;` fino a `\.`: dati, non guardati;
 *   - testo SQL: qualunque `\` fuori da identificatori tra virgolette doppie,
 *     dollar-quote e commenti fa rifiutare il dump (anche dentro le stringhe
 *     '…': lì il significato di `\` dipende da standard_conforming_strings e
 *     dal prefisso E, e un disallineamento col lexer di psql non è ammesso);
 *   - costrutti in cui psql e questo lexer potrebbero dividersi in modo
 *     diverso (dollar-quote attaccato a un identificatore, variabili psql
 *     `:nome`, byte NUL) fanno rifiutare il dump invece di essere indovinati;
 *   - un blocco COPY si riconosce solo su una riga che contiene un'unica
 *     istruzione `COPY … FROM stdin;`, iniziata a inizio istruzione.
 * Nel dubbio rifiuta: il ripristino di un dump di pg_dump non ne risente.
 */

const fs = require('fs');
const { domainError } = require('./domainError');

const RESTRICT_RE = /^\\(restrict|unrestrict) ([A-Za-z0-9]+)$/;
const COPY_RE = /^COPY\s.*\sFROM\s+stdin;$/;
// Delimitatore dollar-quote come lo riconosce psql: $$ o $tag$.
const DOLLAR_RE = /^\$([A-Za-z_\u0080-\u00ff][A-Za-z0-9_\u0080-\u00ff]*)?\$/;
const IDENT_CHAR_RE = /[A-Za-z0-9_$\u0080-\u00ff]/;
const VARIABLE_START_RE = /[A-Za-z_\u0080-\u00ff'"{]/;

function unsafe(message, lineNo) {
  return domainError(
    'BACKUP_UNSAFE_SQL',
    `database.sql rifiutato (riga ${lineNo}): ${message}. Il ripristino non viene eseguito.`,
    { status: 400, params: { line: lineNo } },
  );
}

/**
 * Scanner incrementale: `line()` per ogni riga (senza `\n`, decodificata
 * latin1 così ogni carattere è un byte), `finish()` alla fine.
 */
function createScanner() {
  let lineNo = 0;
  let inCopy = false;
  let state = 'normal'; // normal | squote | dquote | dollar | block
  let dollarTag = '';
  let blockDepth = 0;
  let stmtEmpty = true; // nessun token dall'ultimo `;`
  let restrictKey = null;
  let unrestricted = false;

  function lexLine(text) {
    let semicolons = 0;
    let i = 0;
    const n = text.length;
    while (i < n) {
      const c = text[i];
      if (state === 'squote') {
        if (c === '\\') throw unsafe('barra rovesciata in una stringa', lineNo);
        if (c === "'") {
          if (text[i + 1] === "'") i += 2;
          else {
            state = 'normal';
            i += 1;
          }
        } else i += 1;
        continue;
      }
      if (state === 'dquote') {
        if (c === '"') {
          if (text[i + 1] === '"') i += 2;
          else {
            state = 'normal';
            i += 1;
          }
        } else i += 1;
        continue;
      }
      if (state === 'dollar') {
        const end = text.indexOf(`$${dollarTag}$`, i);
        if (end === -1) return semicolons;
        i = end + dollarTag.length + 2;
        state = 'normal';
        continue;
      }
      if (state === 'block') {
        if (c === '/' && text[i + 1] === '*') {
          blockDepth += 1;
          i += 2;
        } else if (c === '*' && text[i + 1] === '/') {
          blockDepth -= 1;
          i += 2;
          if (blockDepth === 0) state = 'normal';
        } else i += 1;
        continue;
      }
      // state === 'normal'
      if (c === '\\') throw unsafe('meta-comando psql', lineNo);
      if (c === '-' && text[i + 1] === '-') {
        // Il commento di psql termina a \n o \r.
        const cr = text.indexOf('\r', i);
        if (cr === -1) return semicolons;
        i = cr + 1;
        continue;
      }
      if (c === '/' && text[i + 1] === '*') {
        state = 'block';
        blockDepth = 1;
        i += 2;
        continue;
      }
      if (c === "'") {
        state = 'squote';
        stmtEmpty = false;
        i += 1;
        continue;
      }
      if (c === '"') {
        state = 'dquote';
        stmtEmpty = false;
        i += 1;
        continue;
      }
      if (c === '$') {
        const m = DOLLAR_RE.exec(text.slice(i, i + 130));
        if (m) {
          if (i > 0 && IDENT_CHAR_RE.test(text[i - 1])) {
            throw unsafe('dollar-quote ambiguo', lineNo);
          }
          state = 'dollar';
          dollarTag = m[1] || '';
          stmtEmpty = false;
          i += m[0].length;
          continue;
        }
        stmtEmpty = false;
        i += 1;
        continue;
      }
      if (c === ':') {
        if (text[i + 1] === ':') {
          stmtEmpty = false;
          i += 2;
          continue;
        }
        if (i + 1 < n && VARIABLE_START_RE.test(text[i + 1])) {
          throw unsafe('variabile psql', lineNo);
        }
        stmtEmpty = false;
        i += 1;
        continue;
      }
      if (c === ';') {
        stmtEmpty = true;
        semicolons += 1;
        i += 1;
        continue;
      }
      if (c !== ' ' && c !== '\t' && c !== '\r' && c !== '\f' && c !== '\v') stmtEmpty = false;
      i += 1;
    }
    return semicolons;
  }

  function line(raw) {
    lineNo += 1;
    if (inCopy) {
      if (raw === '\\.' || raw === '\\.\r') inCopy = false;
      else if (raw.startsWith('\\.')) throw unsafe('fine COPY non valida', lineNo);
      return;
    }
    if (raw.includes('\0')) throw unsafe('byte NUL', lineNo);
    const text = raw.endsWith('\r') ? raw.slice(0, -1) : raw;
    const atStatementStart = state === 'normal' && stmtEmpty;

    if (unrestricted) {
      // pg_dump non scrive nulla dopo \unrestrict, che riabilita i meta-comandi.
      const t = text.trim();
      if (t === '' || (t.startsWith('--') && !t.includes('\r'))) return;
      throw unsafe('contenuto dopo \\unrestrict', lineNo);
    }

    if (atStatementStart && text.startsWith('\\')) {
      const m = RESTRICT_RE.exec(text);
      if (m && m[1] === 'restrict' && restrictKey === null) {
        restrictKey = m[2];
        return;
      }
      if (m && m[1] === 'unrestrict' && restrictKey !== null && m[2] === restrictKey) {
        unrestricted = true;
        return;
      }
      throw unsafe('meta-comando psql', lineNo);
    }

    const semicolons = lexLine(text);
    if (
      atStatementStart &&
      state === 'normal' &&
      stmtEmpty &&
      semicolons === 1 &&
      COPY_RE.test(text)
    ) {
      inCopy = true;
    }
  }

  function finish() {
    if (inCopy) throw unsafe('blocco COPY non terminato (dump troncato)', lineNo);
    if (state !== 'normal') throw unsafe('stringa o commento non chiuso', lineNo);
    if (restrictKey !== null && !unrestricted) {
      throw unsafe('\\restrict senza \\unrestrict (dump troncato)', lineNo);
    }
  }

  return { line, finish };
}

/** Controlla un dump già in memoria (usato dai test e per dump piccoli). */
function assertSafeSqlText(sql) {
  const scanner = createScanner();
  const buf = Buffer.isBuffer(sql) ? sql : Buffer.from(sql, 'utf8');
  const lines = buf.toString('latin1').split('\n');
  // Un `\n` finale non apre una riga in più.
  if (lines.length > 1 && lines[lines.length - 1] === '') lines.pop();
  for (const l of lines) scanner.line(l);
  scanner.finish();
}

/** Controlla un dump su disco leggendolo a blocchi (memoria = riga più lunga). */
async function assertSafeSqlFile(filePath) {
  const scanner = createScanner();
  let pending = [];
  let sawData = false;
  for await (const chunk of fs.createReadStream(filePath)) {
    sawData = true;
    let start = 0;
    let nl = chunk.indexOf(10, start);
    while (nl !== -1) {
      pending.push(chunk.subarray(start, nl));
      scanner.line(Buffer.concat(pending).toString('latin1'));
      pending = [];
      start = nl + 1;
      nl = chunk.indexOf(10, start);
    }
    if (start < chunk.length) pending.push(Buffer.from(chunk.subarray(start)));
  }
  if (pending.length > 0 || !sawData) {
    const last = Buffer.concat(pending).toString('latin1');
    if (last !== '' || !sawData) scanner.line(last);
  }
  scanner.finish();
}

module.exports = { assertSafeSqlText, assertSafeSqlFile };
