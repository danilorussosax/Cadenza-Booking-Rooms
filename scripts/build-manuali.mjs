#!/usr/bin/env node
/**
 * Genera i PDF dei manuali dal Markdown, con Typst.
 *
 *   node scripts/build-manuali.mjs              # tutti e tre
 *   node scripts/build-manuali.mjs admin        # solo alcuni: admin, docente, studente
 *
 * La sorgente resta docs/MANUALE_*.md: è lo stesso testo che l'app mostra
 * nella pagina Aiuto (GET /api/docs/:slug). Il Markdown viene preparato come
 * fa frontend/src/pages/Help.tsx (via l'intestazione YAML e i blocchi
 * <style>, via gli emoji dai titoli, così ancore e link coincidono col web),
 * pandoc lo converte in Typst e docs/manuale/manuale.typ lo impagina con lo
 * stile di docs/manuale/stile.typ (lo stesso del manuale di StaffScore).
 *
 * Richiede pandoc e typst nel PATH (macOS: brew install pandoc typst).
 * Uscita: docs/manuale/output/Cadenza-manuale-<slug>.pdf (non versionata).
 */
import { execFileSync } from 'node:child_process';
import { existsSync, mkdirSync, readFileSync, writeFileSync } from 'node:fs';
import { dirname, join, relative, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

const ROOT = resolve(dirname(fileURLToPath(import.meta.url)), '..');
const DOCS = join(ROOT, 'docs');
const BUILD = join(DOCS, 'manuale', 'build');
const OUT = join(DOCS, 'manuale', 'output');

export const MANUALI = {
  admin: { file: 'MANUALE_ADMIN.md', titolo: 'Manuale amministratore' },
  docente: { file: 'MANUALE_DOCENTE.md', titolo: 'Manuale docente' },
  studente: { file: 'MANUALE_STUDENTE.md', titolo: 'Manuale studente' },
};

// Stessi intervalli di Help.tsx: simboli ed emoji tolti dai titoli.
const EMOJI =
  /[☀-➿⬀-⯿\u{1F300}-\u{1F5FF}\u{1F600}-\u{1F64F}\u{1F680}-\u{1F6FF}\u{1F900}-\u{1F9FF}\u{1FA70}-\u{1FAFF}]/gu;

/** Legge i campi semplici (`chiave: 'valore'`) dell'intestazione YAML. */
function frontMatter(md) {
  if (!md.startsWith('---')) return { meta: {}, body: md };
  const end = md.indexOf('\n---', 3);
  if (end < 0) return { meta: {}, body: md };
  const meta = {};
  for (const line of md.slice(3, end).split('\n')) {
    const m = /^(\w+):\s*'?(.*?)'?\s*$/.exec(line);
    if (m && m[2] !== '') meta[m[1]] = m[2];
  }
  return { meta, body: md.slice(end + 4).replace(/^\s*\n/, '') };
}

/** Prepara il Markdown come la pagina Aiuto e porta le immagini alla radice. */
export function prepara(md) {
  const { meta, body } = frontMatter(md);
  let out = body.replace(/<style>[\s\S]*?<\/style>/g, '');
  out = out.replace(/^(#{1,6}\s+)(.*)$/gm, (_m, hashes, rest) => {
    const pulito = rest
      .replace(EMOJI, '')
      .replace(/\s{2,}/g, ' ')
      .trim();
    return `${hashes}${pulito}`;
  });
  // Il titolo (#) va in copertina: il corpo parte dai capitoli (##).
  let titolo = meta.title ?? null;
  out = out.replace(/^#\s+(.+)\n/m, (_m, t) => {
    titolo ??= t;
    return '';
  });
  // Solo le immagini: i link ad altri file di screenshots/ restano com'erano.
  out = out.replace(/(!\[[^\]]*\]\()(?:\.\/)?screenshots\//g, '$1/docs/screenshots/');
  return { md: out, titolo, sottotitolo: meta.subtitle ?? null };
}

/** Testo semplice di un campo del riquadro iniziale (senza ** e backtick). */
function campo(pre, nome) {
  const m = new RegExp(`\\*\\*${nome}\\*\\*:\\s*([^\\n]+)`).exec(pre);
  return m ? m[1].replace(/[*`]/g, '').trim() : null;
}

/**
 * Solo per il PDF: la parte prima del primo capitolo (il riquadro con
 * versione, destinatari e prerequisiti) va in copertina, e l'indice scritto a
 * mano per il web lascia il posto a quello di Typst, con i numeri di pagina.
 */
export function perPdf(md) {
  const i = md.search(/^## /m);
  const pre = i >= 0 ? md.slice(0, i) : '';
  let corpo = i >= 0 ? md.slice(i) : md;
  corpo = corpo.replace(/^## Indice\s*\n[\s\S]*?(?=^## )/m, '');
  return {
    corpo,
    destinatari: campo(pre, 'Destinatari'),
    prerequisiti: campo(pre, 'Prerequisiti'),
  };
}

function dataItaliana(d = new Date()) {
  return new Intl.DateTimeFormat('it-IT', {
    timeZone: 'Europe/Rome',
    day: 'numeric',
    month: 'long',
    year: 'numeric',
  }).format(d);
}

function esegui(cmd, args) {
  try {
    execFileSync(cmd, args, { cwd: ROOT, stdio: ['ignore', 'inherit', 'inherit'] });
  } catch (err) {
    if (err.code === 'ENOENT') {
      throw new Error(`${cmd} non trovato: installalo (macOS: brew install ${cmd})`);
    }
    throw new Error(`${cmd} è terminato con errore`);
  }
}

function main() {
  const richiesti = process.argv.slice(2);
  for (const s of richiesti) {
    if (!MANUALI[s])
      throw new Error(`manuale sconosciuto: ${s} (ammessi: ${Object.keys(MANUALI).join(', ')})`);
  }
  const slugs = richiesti.length ? richiesti : Object.keys(MANUALI);
  const versione = JSON.parse(readFileSync(join(ROOT, 'package.json'), 'utf8')).version;
  mkdirSync(BUILD, { recursive: true });
  mkdirSync(OUT, { recursive: true });

  for (const slug of slugs) {
    const def = MANUALI[slug];
    const { md, sottotitolo } = prepara(readFileSync(join(DOCS, def.file), 'utf8'));
    const { corpo: mdCorpo, destinatari, prerequisiti } = perPdf(md);
    const mdFile = join(BUILD, `${slug}.md`);
    const corpo = join(BUILD, `${slug}-corpo.typ`);
    writeFileSync(mdFile, mdCorpo);
    esegui('pandoc', ['-f', 'gfm', '-t', 'typst', '--wrap=none', '-o', corpo, mdFile]);
    // Un file incluso non vede le definizioni del documento principale: le
    // funzioni di supporto che pandoc si aspetta arrivano dallo stile.
    // pandoc centra le tabelle con align(center), che si eredita fino alle
    // celle: nei manuali le tabelle si leggono meglio allineate a sinistra.
    const typ = readFileSync(corpo, 'utf8').replace(
      /align\(center\)\[#table\(/g,
      'align(left)[#table(',
    );
    writeFileSync(corpo, '#import "/docs/manuale/stile.typ": horizontalrule\n' + typ);
    const pdf = join(OUT, `Cadenza-manuale-${slug}.pdf`);
    const input = (k, v) => ['--input', `${k}=${v}`];
    esegui('typst', [
      'compile',
      '--root',
      ROOT,
      '--font-path',
      join(DOCS, 'manuale', 'fonts'),
      '--font-path',
      join(ROOT, 'backend', 'assets', 'fonts'),
      '--ignore-system-fonts',
      ...input('corpo', '/' + relative(ROOT, corpo)),
      ...input('titolo', def.titolo),
      ...(sottotitolo ? input('sottotitolo', sottotitolo) : []),
      ...(destinatari ? input('destinatari', destinatari) : []),
      ...(prerequisiti ? input('prerequisiti', prerequisiti) : []),
      ...input('versione', `Cadenza ${versione} · ${dataItaliana()}`),
      join(DOCS, 'manuale', 'manuale.typ'),
      pdf,
    ]);
    console.log(`✓ ${relative(ROOT, pdf)}`);
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  try {
    main();
  } catch (err) {
    console.error(`✗ ${err.message}`);
    process.exit(1);
  }
}
