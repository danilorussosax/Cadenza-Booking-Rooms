import { existsSync, readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import GithubSlugger from 'github-slugger';
import { describe, expect, it } from 'vitest';
import { prepareManual } from '@/lib/manualMarkdown';

// I manuali in docs/ sono la sorgente sia della pagina Aiuto sia dei PDF: le
// immagini citate devono esistere e ogni link interno (#…) deve puntare a un
// titolo, calcolato come fa la pagina (rehype-slug = github-slugger, dopo
// prepareManual). Typst rifiuterebbe comunque un'ancora inesistente.
const DOCS = resolve(__dirname, '../../../docs');
const MANUALI = ['MANUALE_ADMIN.md', 'MANUALE_DOCENTE.md', 'MANUALE_STUDENTE.md'];

const senzaCodice = (md: string) => md.replace(/```[\s\S]*?```/g, '');

describe.each(MANUALI)('%s', (file) => {
  const raw = readFileSync(resolve(DOCS, file), 'utf8');

  it('le immagini e i file di screenshots/ citati esistono', () => {
    const citati = [...senzaCodice(raw).matchAll(/\]\((?:\.\/)?screenshots\/([^)\s]+)\)/g)].map(
      (m) => m[1],
    );
    expect(citati.length).toBeGreaterThan(0);
    const mancanti = [...new Set(citati)].filter(
      (f) => !existsSync(resolve(DOCS, 'screenshots', f)),
    );
    expect(mancanti).toEqual([]);
  });

  it('i link interni puntano a un titolo esistente', () => {
    const md = senzaCodice(prepareManual(raw, (f) => f));
    const slugger = new GithubSlugger();
    const ancore = new Set(
      [...md.matchAll(/^#{1,6}\s+(.+?)\s*#*$/gm)].map((m) => slugger.slug(m[1])),
    );
    const link = [...md.matchAll(/\]\(\s*#([^)\s]+)\s*\)/g)].map((m) => decodeURIComponent(m[1]));
    expect(link.length).toBeGreaterThan(0);
    expect([...new Set(link)].filter((a) => !ancore.has(a))).toEqual([]);
  });
});
