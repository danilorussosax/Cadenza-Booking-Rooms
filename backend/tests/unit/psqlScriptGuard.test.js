'use strict';

const fs = require('fs');
const os = require('os');
const path = require('path');
const { assertSafeSqlText, assertSafeSqlFile } = require('../../lib/psqlScriptGuard');

// Forma di un dump di pg_dump recente: \restrict in testa, \unrestrict in coda,
// dati COPY che possono contenere qualunque cosa fino a "\.".
const GOOD = [
  '--',
  '-- PostgreSQL database dump',
  '--',
  '',
  '\\restrict K1abc',
  '',
  "SET client_encoding = 'UTF8';",
  "SELECT pg_catalog.set_config('search_path', '', false);",
  'CREATE TABLE public.users (',
  '    id integer NOT NULL,',
  "    note text DEFAULT ''::text,",
  '    "we""ird\\name" text',
  ');',
  'CREATE FUNCTION public.f() RETURNS text LANGUAGE sql AS $_$SELECT $x$\\d+$x$ || $1$_$;',
  '/* commento \\ con /* annidato */ e barra */',
  '-- commento con \\! che psql ignora',
  'COPY public.users (id, note) FROM stdin;',
  '1\t\\N',
  '\\! dati di una cella, non un comando',
  "2\tO'Brien ; COPY",
  '\\.',
  '',
  'ALTER TABLE ONLY public.users ADD CONSTRAINT users_pkey PRIMARY KEY (id);',
  '',
  '\\unrestrict K1abc',
  '',
].join('\n');

const BAD = {
  'meta-comando a inizio riga': 'SET x = 1;\n\\! id\n',
  'meta-comando dopo spazi': 'SET x = 1;\n   \\! id\n',
  'meta-comando a metà riga': 'SELECT 1 \\! id\n;\n',
  'meta-comando dopo una stringa': "SELECT 'x' \\g |id\n",
  'copy da programma': "\\copy t from program 'id'\n",
  'output su pipe': '\\o |id\nSELECT 1;\n',
  'include di file': '\\i /etc/passwd\n',
  'include relativo': '\\ir x.sql\n',
  setenv: '\\setenv PAGER id\n',
  'cambio database': '\\c altro\n',
  'chiave restrict diversa': '\\restrict A\nSET x=1;\n\\unrestrict B\n',
  'contenuto dopo unrestrict': '\\restrict A\n\\unrestrict A\nDROP TABLE x;\n',
  'restrict senza chiusura': '\\restrict A\nSET x=1;\n',
  'copy troncato': 'COPY public.t (a) FROM stdin;\n1\n',
  'fine copy con coda': 'COPY public.t (a) FROM stdin;\n1\n\\. x\n\\! id\n\\.\n',
  // Una riga "COPY … FROM stdin;" dentro una stringa non apre un blocco di dati.
  'copy dentro una stringa': "SELECT '\nCOPY t (a) FROM stdin;\n';\n\\! id\n\\.\n",
  // Più istruzioni sulla riga: l'ultima potrebbe non essere un COPY.
  'copy seguito da altra istruzione': 'COPY t TO stdout; SELECT * FROM stdin;\n\\! id\n\\.\n',
  'copy non a inizio istruzione': 'SELECT 1\nCOPY t (a) FROM stdin;\n\\! id\n\\.\n',
  'barra in una stringa': "SET standard_conforming_strings = off;\nSELECT 'a\\'' \\! id\n",
  'dollar-quote ambiguo': "SELECT 1$a$ E' $a$ \\! id\n",
  'variabile psql': 'SELECT :DBNAME;\n',
  'variabile psql quotata': "SELECT :'VERSION';\n",
  'stringa non chiusa': "SELECT 'abc\n",
  'byte NUL': 'SELECT 1;\u0000\\! id\n',
  'commento chiuso da CR': 'SELECT 1; -- x\r\\! id\n',
};

describe('psqlScriptGuard', () => {
  it('accetta un dump di pg_dump (restrict, COPY con dati arbitrari, dollar-quote)', () => {
    expect(() => assertSafeSqlText(GOOD)).not.toThrow();
    // anche con fine riga CRLF e senza \restrict (pg_dump meno recente)
    const crlf = GOOD.replace(/^\\(un)?restrict.*$/gm, '').replace(/\n/g, '\r\n');
    expect(() => assertSafeSqlText(crlf)).not.toThrow();
    expect(() => assertSafeSqlText('SELECT 1::int, arr[1:2] FROM t;\n')).not.toThrow();
  });

  it.each(Object.entries(BAD))('rifiuta: %s', (_name, sql) => {
    expect(() => assertSafeSqlText(sql)).toThrow(
      expect.objectContaining({ code: 'BACKUP_UNSAFE_SQL', status: 400 }),
    );
  });

  it('assertSafeSqlFile legge a blocchi, anche righe di dati molto lunghe', async () => {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'cadenza-sqlguard-'));
    try {
      const ok = path.join(dir, 'ok.sql');
      fs.writeFileSync(
        ok,
        `COPY public.t (a) FROM stdin;\n${'a'.repeat(3 << 20)}\n\\.\n${GOOD}\n-- fine senza a capo`,
      );
      await expect(assertSafeSqlFile(ok)).resolves.toBeUndefined();
      const bad = path.join(dir, 'bad.sql');
      fs.writeFileSync(bad, `${'-- riempitivo\n'.repeat(20000)}SELECT 1 \\! id\n`);
      await expect(assertSafeSqlFile(bad)).rejects.toMatchObject({
        code: 'BACKUP_UNSAFE_SQL',
        params: { line: 20001 },
      });
    } finally {
      fs.rmSync(dir, { recursive: true, force: true });
    }
  });
});
